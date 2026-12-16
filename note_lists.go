package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/slzatz/vimango/internal/store"
)

// What a program that works on the notes is shown of them: --list-notes,
// --search-notes, --note-info, --list-contexts, --list-folders. Headless and
// read-only, for the callers of --read-note and the flags that change
// things (note_text.go, note_changes.go): this is how such a program finds
// the note a person means, and learns the names those flags take.
//
// A list is lines of tab-separated fields under a line naming them, on
// stdout: read easily by a person, a model or cut(1). Its first field is the
// number that names the note to the other flags, its tid. A note that has
// not synced has none and is shown as "local:12": the other flags take it as
// 12 with --local-id. Deleted and archived notes are in no list.

// The most notes a list shows when --limit does not say: enough to be
// useful, and not a database's worth because a flag was left off. A list
// that was cut short says so on stderr, with the number there are.
const (
	listLimit   = 50
	searchLimit = 20
)

const listHeader = "tid\tmodified (UTC)\tstar\tcontext\tfolder\ttitle\n"

// flagGiven reports whether flag is in args as a flag, and not as the value
// of another.
func flagGiven(args []string, flag string) bool {
	return len(flagsGiven(args[1:], []string{flag})) == 1
}

// limitGiven is --limit's number, or otherwise when the flag is absent; ok
// is false, with the reason on stderr, when it is not a number of notes.
func limitGiven(args []string, otherwise int, stderr io.Writer) (limit int, ok bool) {
	value, given := flagValue(args, "--limit")
	if !given {
		return otherwise, true
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 0 {
		fmt.Fprintf(stderr, "Error: --limit takes a number of notes, or 0 for all of them, not %q\n", value)
		return 0, false
	}
	return limit, true
}

// RunListFlag is whichever of the flags of this file args holds: it returns
// a process exit code, and ok false when args holds none.
func RunListFlag(args []string) (code int, ok bool) {
	context, _ := flagValue(args, "--context")
	folder, _ := flagValue(args, "--folder")
	query, searching := flagValue(args, "--search-notes")
	switch {
	case flagGiven(args, "--list-notes"):
		limit, ok := limitGiven(args, listLimit, os.Stderr)
		if !ok {
			return 2, true
		}
		return listNotes(context, folder, limit, os.Stdout, os.Stderr), true
	case searching:
		if context != "" || folder != "" {
			fmt.Fprintf(os.Stderr, "Error: --context and --folder go with --list-notes; a search is of every note\n")
			return 2, true
		}
		limit, ok := limitGiven(args, searchLimit, os.Stderr)
		if !ok {
			return 2, true
		}
		return searchNotes(query, limit, os.Stdout, os.Stderr), true
	case noteIDFlag(args, "--note-info") != -1:
		return noteInfo(noteIDFlag(args, "--note-info"), DetermineLocalID(args), os.Stdout, os.Stderr), true
	case flagGiven(args, "--list-contexts"):
		return listContainers(store.Context, os.Stdout, os.Stderr), true
	case flagGiven(args, "--list-folders"):
		return listContainers(store.Folder, os.Stdout, os.Stderr), true
	}
	return 0, false
}

// oneLine is text as a field of a list: a tab or a line end in it would be
// read as the end of the field.
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\t' || r == '\n' || r == '\r' }), " ")
}

func writeList(stdout io.Writer, notes []store.Listed) {
	fmt.Fprint(stdout, listHeader)
	for _, n := range notes {
		name := fmt.Sprintf("local:%d", n.ID)
		if n.TID > 0 {
			name = strconv.Itoa(n.TID)
		}
		star := "-"
		if n.Star {
			star = "*"
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%s\t%s\n", name, n.Modified, star, oneLine(n.Context), oneLine(n.Folder), oneLine(n.Title))
	}
}

// listNotes is --list-notes: the notes in a context and a folder (either
// may be empty, for any), last modified first, at most limit of them (0:
// all). When there are more than were shown, stderr says how many there
// are: a program about to act on "the notes in a folder" must not take
// the first fifty for all of them. A context or folder that does not exist
// is an error, exit 1, and not an empty list.
func listNotes(context, folder string, limit int, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	for kind, title := range map[store.Kind]string{store.Context: context, store.Folder: folder} {
		if title == "" {
			continue
		}
		if _, err := notes.ContainerUUID(kind, title); err != nil {
			fmt.Fprintf(stderr, "Error: there is no %s titled %q\n", kind, title)
			return 1
		}
	}
	listed, total, err := notes.List(context, folder, limit)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not list the notes: %v\n", err)
		return 1
	}
	writeList(stdout, listed)
	if len(listed) < total {
		fmt.Fprintf(stderr, "%d of %d notes shown, the last modified: --limit %d shows them all\n", len(listed), total, total)
	}
	return 0
}

// searchNotes is --search-notes: the notes a full-text query matches, best
// match first, at most limit of them (0: all). The query is FTS5's, so
// phrases, AND, OR, NOT and prefix* work; text FTS5 cannot read as a query
// (foo-bar, c++) is searched for as a phrase, and stderr says so. When the
// list is as long as the limit, stderr says there may be more.
func searchNotes(query string, limit int, stdout, stderr io.Writer) int {
	if strings.TrimSpace(query) == "" {
		fmt.Fprintf(stderr, "Error: --search-notes needs something to search for\n")
		return 1
	}
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	found, err := notes.Find(query, limit)
	if err != nil {
		// not a query FTS5 can read: the words, then, as a phrase
		var again error
		if found, again = notes.Find(store.Phrase(query), limit); again != nil {
			fmt.Fprintf(stderr, "Error: could not search for %q: %v\n", query, err)
			return 1
		}
		fmt.Fprintf(stderr, "searched for %q as a phrase: it is not a query FTS5 can read\n", query)
	}
	writeList(stdout, found)
	if limit > 0 && len(found) == limit {
		fmt.Fprintf(stderr, "the %d best matches are shown; there may be more: --limit 0 shows them all\n", limit)
	}
	return 0
}

// noteInfo is --note-info: what a note is, less its text, a "name: value"
// line each. The version is the one --read-note would say, so a program
// can tell whether the text it holds is still the note's.
func noteInfo(n int, local bool, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()
	id, ok := noteNamed(notes, n, local, stderr)
	if !ok {
		return 1
	}

	info, err := notes.Info(id)
	text, err2 := notes.Note(id)
	if err != nil || err2 != nil {
		fmt.Fprintf(stderr, "Error: could not read note %d: %v\n", n, firstError(err, err2))
		return 1
	}
	context, _ := notes.ContextOf(id)
	folder, _ := notes.FolderOf(id)
	keywords, _ := notes.KeywordsOf(id)

	tid := "none (not synced yet: name it by its local id, with --local-id)"
	if info.TID > 0 {
		tid = strconv.Itoa(info.TID)
	}
	yes := map[bool]string{true: "yes", false: "no"}
	for _, line := range [][2]string{
		{"tid", tid},
		{"local id", strconv.Itoa(info.ID)},
		{"title", oneLine(info.Title)},
		{"context", oneLine(context)},
		{"folder", oneLine(folder)},
		{"keywords", oneLine(strings.Join(keywords, ", "))},
		{"star", yes[info.Star]},
		{"archived", yes[info.Archived]},
		{"deleted", yes[info.Deleted]},
		{"added", info.Added + " UTC"},
		{"modified", info.Modified + " UTC"},
		{"text", fmt.Sprintf("%d lines, version %s", lineCount(text), noteVersion(text))},
	} {
		fmt.Fprintf(stdout, "%s: %s\n", line[0], line[1])
	}
	return 0
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// lineCount is how many lines a note's text is; none when it has no text.
func lineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

// listContainers is --list-contexts and --list-folders: every context or
// folder by title, with the number of notes --list-notes would show in it.
func listContainers(kind store.Kind, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	used, err := notes.ContainersInUse(kind)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not list the %ss: %v\n", kind, err)
		return 1
	}
	fmt.Fprintf(stdout, "notes\t%s\n", kind)
	for _, u := range used {
		fmt.Fprintf(stdout, "%d\t%s\n", u.Notes, oneLine(u.Title))
	}
	return 0
}

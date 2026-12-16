package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/slzatz/vimango/internal/localdb"
	"github.com/slzatz/vimango/internal/store"
)

// What a program changes besides a note's text, and taking a change back:
// --set-title, --set-context, --set-folder, --set-star, --set-archived,
// --set-deleted, --rename-context, --rename-folder, --undo-change. Headless,
// like --write-note, and for the same callers (note_text.go, which has the
// rules they share: a note is named by its tid, and a change is recorded
// under a label). What a program makes is note_new.go.
//
// Each of these is one value of one row, set with store.Change, which keeps
// what the value was. So one record covers everything such a program does,
// and --undo-change takes back whatever was done under a label, a note's
// text included, with one rule: a value is put back only where the row still
// holds what the change left there. Something written since -- by a person,
// a sync, a later change -- is left alone and said so, since it is not this
// change's to take back.

// The --set flags, and what each sets.
var setFlags = map[string]store.Column{
	"--set-title":    store.NoteTitle,
	"--set-context":  store.NoteContext,
	"--set-folder":   store.NoteFolder,
	"--set-star":     store.NoteStar, // these three --to yes or no
	"--set-archived": store.NoteArchived,
	"--set-deleted":  store.NoteDeleted,
}

// flagWords is what a note is when a flag is on, and when it is off.
var flagWords = map[string][2]string{
	"star":     {"starred", "unstarred"},
	"archived": {"archived", "unarchived"},
	"deleted":  {"deleted", "restored"},
}

// flagWord is a row with a flag at a value, in a word: "starred",
// "restored".
func flagWord(column store.Column, value string) string {
	words := flagWords[column.String()]
	if value == store.On {
		return words[0]
	}
	return words[1]
}

// The --rename flags, and the kind of container each renames.
var renameFlags = map[string]store.Kind{
	"--rename-context": store.Context,
	"--rename-folder":  store.Folder,
}

// RunSetFlag is whichever --set flag args holds, and RunRenameFlag whichever
// --rename flag: each returns a process exit code, and ok false when args
// holds none.
func RunSetFlag(args []string) (code int, ok bool) {
	for flag, column := range setFlags {
		n := noteIDFlag(args, flag)
		if n == -1 {
			continue
		}
		to, given := flagValue(args, "--to")
		if !given {
			fmt.Fprintf(os.Stderr, "Error: %s needs --to <the new %s>\n", flag, column)
			return 2, true
		}
		return setNoteValue(n, DetermineLocalID(args), column, to, os.Getenv(changeLabelEnv), defaultRecoveryDir, os.Stdout, os.Stderr), true
	}
	return 0, false
}

func RunRenameFlag(args []string) (code int, ok bool) {
	for flag, kind := range renameFlags {
		from, given := flagValue(args, flag)
		if !given {
			continue
		}
		to, given := flagValue(args, "--to")
		if !given {
			fmt.Fprintf(os.Stderr, "Error: %s needs --to <the new title>\n", flag)
			return 2, true
		}
		return renameContainer(kind, from, to, os.Getenv(changeLabelEnv), os.Stdout, os.Stderr), true
	}
	return 0, false
}

// RunUndoChange is --undo-change <label>.
func RunUndoChange(label string) int {
	return undoChange(label, os.Getenv(changeLabelEnv), defaultRecoveryDir, os.Stdout, os.Stderr)
}

// setNoteValue is the --set flags: a note's title, the context or folder it
// is in, which are given by their titles, or one of its flags, given as yes
// or no. Stdout: "note 5 title set (change c12)", "note 5 starred (change
// c12)", or "note 5 unchanged". Exit 1 with the reason on stderr, and the
// note as it was, when it cannot be done.
//
// None of these waits for an editor but a deletion: the title, context,
// folder and flags are not in an editor's buffer, and vimango_hybrid changes
// them while one is open. A note with unsaved changes in an editor is not
// deleted, since those changes would be saved into a note that is gone, or
// lost with it.
//
// A deleted note stays in the database, and can be restored, until the next
// sync, which tells the server and removes the row.
func setNoteValue(n int, local bool, column store.Column, to, label, recoveryDir string, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()
	id, ok := noteNamed(notes, n, local, stderr)
	if !ok {
		return 1
	}

	value := to
	switch column {
	case store.NoteTitle:
		if why := badTitle(to); why != "" {
			fmt.Fprintf(stderr, "Error: a note's title %s; nothing was changed\n", why)
			return 1
		}
	case store.NoteContext, store.NoteFolder:
		kind := store.Context
		if column == store.NoteFolder {
			kind = store.Folder
		}
		// not into a deleted one, which keeps its title until a sync
		into, err := notes.Titled(kind, to)
		if err != nil || into.Deleted {
			fmt.Fprintf(stderr, "Error: there is no %s titled %q; nothing was changed\n", kind, to)
			return 1
		}
		value = into.UUID
	case store.NoteStar, store.NoteArchived, store.NoteDeleted:
		switch to {
		case "yes":
			value = store.On
		case "no":
			value = store.Off
		default:
			fmt.Fprintf(stderr, "Error: --set-%s takes --to yes or --to no, not %q; nothing was changed\n", column, to)
			return 1
		}
		if column == store.NoteDeleted && value == store.On {
			if why := unsavedIn(recoveryDir, id, n); why != "" {
				fmt.Fprintf(stderr, "Error: %s; nothing was changed\n", why)
				return 1
			}
		}
	}

	changed, err := notes.Change(label, column, id, value)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not set the %s of note %d: %v\n", column, n, err)
		return 1
	}
	switch {
	case changed == "":
		fmt.Fprintf(stdout, "note %d unchanged\n", n)
	case column.Flag():
		fmt.Fprintf(stdout, "note %d %s (change %s)\n", n, flagWord(column, value), changed)
	default:
		fmt.Fprintf(stdout, "note %d %s set (change %s)\n", n, column, changed)
	}
	return 0
}

// badTitle says what is wrong with a title, for a note or a container, or
// nothing when it will do.
func badTitle(title string) string {
	switch {
	case strings.TrimSpace(title) == "":
		return "cannot be empty"
	case strings.ContainsAny(title, "\n\r"):
		return "is one line"
	}
	return ""
}

// renameContainer is --rename-context and --rename-folder: the container
// titled from is titled to. Its notes stay in it -- they hold its uuid, not
// its title. Stdout: "folder plans renamed projects (change c12)".
//
// The two containers titled "none" are not renamed: they are where a note is
// until it is put somewhere, the same on every machine and the server.
func renameContainer(kind store.Kind, from, to, label string, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	uuid, err := notes.ContainerUUID(kind, from)
	if err != nil {
		fmt.Fprintf(stderr, "Error: there is no %s titled %q; nothing was changed\n", kind, from)
		return 1
	}
	if uuid == localdb.DefaultContextUUID || uuid == localdb.DefaultFolderUUID {
		fmt.Fprintf(stderr, "Error: the %s %q is the one every note starts in, and is not renamed\n", kind, from)
		return 1
	}
	if why := badTitle(to); why != "" {
		fmt.Fprintf(stderr, "Error: a %s's title %s; nothing was changed\n", kind, why)
		return 1
	}
	if from == to {
		fmt.Fprintf(stdout, "%s %s unchanged\n", kind, from)
		return 0
	}
	if _, err := notes.ContainerUUID(kind, to); err == nil {
		fmt.Fprintf(stderr, "Error: there is a %s titled %q already; nothing was changed\n", kind, to)
		return 1
	}
	id, err := notes.ContainerID(kind, from)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not rename the %s %q: %v\n", kind, from, err)
		return 1
	}

	column := store.ContextTitle
	if kind == store.Folder {
		column = store.FolderTitle
	}
	changed, err := notes.Change(label, column, id, to)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not rename the %s %q: %v\n", kind, from, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s %s renamed %s (change %s)\n", kind, from, to, changed)
	return 0
}

// undoChange is --undo-change: everything done under label is taken back,
// last change first. Stdout has a line for each value -- "note 5: text put
// back", "note 5: unstarred", or "note 5: title left alone (changed since)"
// -- and a last line that says how it came out, with the label the undo is
// itself recorded under: undoing that one does the change again. A value
// that is already what it was is said too, and is no failure. Exit 0 when
// none of it was left alone, 1 when any was or nothing is on record.
//
// A note's text is left alone while an editor holds unsaved changes to it,
// as --write-note would leave it, and so is a note that taking back would
// delete, as --set-deleted would leave it. What the change made is deleted
// (store.Changed.Made): a note whatever has been done to it since, which
// restoring it brings back, and a context or folder only while no note is
// in it.
func undoChange(label, undoLabel, recoveryDir string, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	changes, err := notes.Changes(label)
	if errors.Is(err, store.ErrNotFound) {
		fmt.Fprintf(stderr, "Error: nothing is on record under %q (a change is kept for 30 days)\n", label)
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not read change %s: %v\n", label, err)
		return 1
	}

	back, left := 0, 0
	for _, c := range changes {
		// named as it is before this puts anything back: a folder by the
		// title the change gave it
		name := rowNamed(notes, c.Column.Kind(), c.ID)
		what := fmt.Sprintf("%s: %s", name, c.Column)
		putBack, asItWas := what+" put back", what+" already as it was"
		if c.Column.Flag() {
			// a flag is said by what the row is once it is back
			what = name + ":"
			putBack, asItWas = what+" "+flagWord(c.Column, c.Was), what+" already "+flagWord(c.Column, c.Was)
			if c.Made {
				putBack += " (this change made it)"
			}
		}
		deletes := c.Column.Flag() && c.Column.String() == "deleted" && c.Was == store.On
		if c.Column == store.NoteText || (deletes && c.Column == store.NoteDeleted) {
			if n, _ := notes.Info(c.ID); len(unsavedIn(recoveryDir, c.ID, n.TID)) > 0 {
				fmt.Fprintf(stdout, "%s left alone (an editor holds unsaved changes to it)\n", what)
				left++
				continue
			}
		}
		if deletes && c.Column != store.NoteDeleted {
			if n, err := notes.NotesIn(c.Column.Kind(), c.ID); err == nil && n > 0 {
				fmt.Fprintf(stdout, "%s left alone (%s in it)\n", what, countOf(n, "note is", "notes are"))
				left++
				continue
			}
		}
		did, err := notes.ChangeIf(undoLabel, c.Column, c.ID, c.Was, c.Became)
		switch {
		case errors.Is(err, store.ErrChanged):
			fmt.Fprintf(stdout, "%s left alone (changed since)\n", what)
			left++
		case errors.Is(err, store.ErrNotFound):
			fmt.Fprintf(stdout, "%s left alone (no longer in the database)\n", what)
			left++
		case err != nil:
			fmt.Fprintf(stdout, "%s left alone (%v)\n", what, err)
			left++
		case did == "":
			// nothing to do, and nothing wrong: an earlier undo put it
			// back, or it was set back by hand
			fmt.Fprintln(stdout, asItWas)
		default:
			back++
			fmt.Fprintln(stdout, putBack)
			undoLabel = did // the rest of the undo goes under the same label
		}
	}

	recorded := ""
	if back > 0 {
		recorded = fmt.Sprintf(" (change %s)", undoLabel)
	}
	switch {
	case left > 0:
		fmt.Fprintf(stdout, "change %s: %d of %d taken back%s\n", label, back, len(changes), recorded)
		return 1
	case back == 0:
		fmt.Fprintf(stdout, "change %s: nothing to take back, all of it is as it was\n", label)
	default:
		fmt.Fprintf(stdout, "change %s taken back%s\n", label, recorded)
	}
	return 0
}

// countOf is a number of things: "1 note is", "3 notes are".
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// rowNamed is a row as a person would name it: a note by its tid, or as a
// list names one that has none, "note local:12", and a container by its
// title.
func rowNamed(notes *store.Store, kind store.Kind, id int) string {
	if kind == store.Task {
		if info, err := notes.Info(id); err == nil && info.TID > 0 {
			return fmt.Sprintf("note %d", info.TID)
		}
		return fmt.Sprintf("note local:%d", id)
	}
	if c, err := notes.Container(kind, id); err == nil {
		return fmt.Sprintf("%s %s", kind, c.Title)
	}
	return fmt.Sprintf("%s %d", kind, id)
}

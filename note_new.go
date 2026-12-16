package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/slzatz/vimango/internal/localdb"
	"github.com/slzatz/vimango/internal/store"
)

// What a program makes: --new-note, --new-context, --new-folder. Headless,
// and for the callers of --write-note and the --set flags (note_text.go,
// note_changes.go), with their rule: what is made is recorded under a label,
// and --undo-change takes it back.
//
// Taking back a row that was made deletes it, which is all it can be: a
// note or a container is removed from the database by a sync, once the
// server has been told, and by nothing else. So what was made and taken
// back is restored by taking that back in turn, until the next sync.

// The --new flags that make a container, and the kind each makes.
var newContainerFlags = map[string]store.Kind{
	"--new-context": store.Context,
	"--new-folder":  store.Folder,
}

// RunNewFlag is whichever --new flag args holds: it returns a process exit
// code, and ok false when args holds none.
func RunNewFlag(args []string) (code int, ok bool) {
	label := os.Getenv(changeLabelEnv)
	if title, given := flagValue(args, "--new-note"); given {
		context, _ := flagValue(args, "--context")
		folder, _ := flagValue(args, "--folder")
		var text io.Reader
		if flagGiven(args, "--text-from-stdin") {
			text = os.Stdin
		}
		return newNote(title, context, folder, text, label, os.Stdout, os.Stderr), true
	}
	for flag, kind := range newContainerFlags {
		if title, given := flagValue(args, flag); given {
			return newContainer(kind, title, label, os.Stdout, os.Stderr), true
		}
	}
	return 0, false
}

// newNote is --new-note: a note with a title, in the context and folder
// titled context and folder, or in "none" for one that is "". Its text is
// what text holds (--text-from-stdin), read as --write-note reads it, or
// nothing when text is nil. Stdout: "note local:812 made (change c12)": a
// new note has no tid until it syncs, and local:N is how a list names it,
// --local-id how the other flags are told. Exit 1 with the reason on stderr,
// and nothing made, when it cannot be done.
func newNote(title, context, folder string, text io.Reader, label string, stdout, stderr io.Writer) int {
	if why := badTitle(title); why != "" {
		fmt.Fprintf(stderr, "Error: a note's title %s; nothing was made\n", why)
		return 1
	}
	body := ""
	if text != nil {
		data, err := io.ReadAll(text)
		if err != nil {
			fmt.Fprintf(stderr, "Error: could not read the text for the note: %v; nothing was made\n", err)
			return 1
		}
		if !utf8.Valid(data) {
			fmt.Fprintf(stderr, "Error: the text for the note is not UTF-8; nothing was made\n")
			return 1
		}
		body = strings.TrimSuffix(string(data), lineEnd)
	}

	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	in := map[store.Kind]string{store.Context: localdb.DefaultContextUUID, store.Folder: localdb.DefaultFolderUUID}
	for kind, named := range map[store.Kind]string{store.Context: context, store.Folder: folder} {
		if named == "" {
			continue
		}
		c, err := notes.Titled(kind, named)
		if err != nil || c.Deleted {
			fmt.Fprintf(stderr, "Error: there is no %s titled %q; nothing was made\n", kind, named)
			return 1
		}
		in[kind] = c.UUID
	}

	id, change, err := notes.AddNote(label, title, body, in[store.Context], in[store.Folder])
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not make the note: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "note local:%d made (change %s)\n", id, change)
	return 0
}

// newContainer is --new-context and --new-folder: a context or folder with
// a title no other has. Stdout: "folder trips made (change c12)". Exit 1,
// and nothing made, when there is one already or the title will not do.
//
// A deleted container keeps its row and its title until a sync removes it,
// and titles are unique: one that holds the title is restored and is the
// new one, as vimango_hybrid's :newfolder does it.
func newContainer(kind store.Kind, title, label string, stdout, stderr io.Writer) int {
	if why := badTitle(title); why != "" {
		fmt.Fprintf(stderr, "Error: a %s's title %s; nothing was made\n", kind, why)
		return 1
	}
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()

	var change string
	held, err := notes.Titled(kind, title)
	switch {
	case err == nil && !held.Deleted:
		fmt.Fprintf(stderr, "Error: there is a %s titled %q already; nothing was made\n", kind, title)
		return 1
	case err == nil:
		change, err = notes.Change(label, store.DeletedOf(kind), held.ID, store.Off)
	default:
		_, change, err = notes.AddContainerAs(label, kind, title)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not make the %s %q: %v\n", kind, title, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s %s made (change %s)\n", kind, title, change)
	return 0
}

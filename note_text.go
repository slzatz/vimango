package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/slzatz/vimango/internal/editor"
	"github.com/slzatz/vimango/internal/store"
)

// A note's text for a program: --read-note and --write-note.
//
// These are how something that is not a person at an editor reads a note and
// changes it -- vimango_hybrid's agent, a script. They are headless, as
// --render-html is: no terminal, no vim, no App. A note's text is a row, and
// reading or replacing the whole of it needs no editor; vim is for editing.
// What else such a program changes -- a note's title, context and folder, a
// container's name -- and taking any of it back, is note_changes.go.
//
// What makes them more than SELECT and UPDATE is the three things a writer
// that is not an editor has to be kept from:
//
//   - Writing under an editor's unsaved changes. An editor's buffer is its
//     process's memory. Replace the row while one holds changes and there are
//     two versions and no way to have both: the editor's :w puts its text
//     over the new row. So a write is refused while an editor holds unsaved
//     text for the note (editor.UnsavedText, from the recovery files), and
//     the person saves or drops their changes first. An editor with no
//     changes is no obstacle: its host tells it to look again (:checkstale),
//     and it reloads.
//   - Writing over text it never saw. A program reads a note, takes its time,
//     and writes; a save made in an editor in between would be replaced by
//     text worked out from the note as it was before. So a read says which
//     version of the text it gave (noteVersion, on stderr), a write has to
//     say which version it is replacing (--if-version), and a note that is
//     not that version any more is not written.
//   - Leaving no way back. An editor's write replaces text its user was
//     looking at, and vim can undo. This one replaces text nobody may have
//     looked at, so the text replaced is kept (store.Change), and
//     --undo-change puts it back.
//
// The number after each flag is the note's tid, its id on the server: the
// number a note has on every machine, the one a [[tid:N]] link holds and the
// one a person sees. A note that has not synced has none, and --local-id says
// the number is this database's own id (task.id), which is what the other
// flags take (--open, --render-html): those are for a host that read the id
// from the database itself. What is said back names the note by the number
// that was given.
//
// Every change is recorded under a label, and --undo-change <label> takes
// back all that was done under one. A program that makes several changes for
// one request gives them one label in the environment, VIMANGO_CHANGE --
// vimango_hybrid sets it for its agent, so the agent's every command carries
// it with nothing to remember; without it each command's change has a label
// of its own, which the command prints.

// The text on stdout and stdin is a text file's: the note, then one line end.
// --write-note takes one line end off the end of what it reads, so what
// --read-note printed goes back as the same note, and a file written the
// usual way, ending in a line end, is not a note with an empty last line.
const lineEnd = "\n"

func DetermineReadNote(args []string) int  { return noteIDFlag(args, "--read-note") }
func DetermineWriteNote(args []string) int { return noteIDFlag(args, "--write-note") }

// changeLabelEnv names the environment variable that labels this process's
// changes, so that those of several commands are one thing to take back.
const changeLabelEnv = "VIMANGO_CHANGE"

// noteVersion names a note's text, so that a write can say which text it
// means to replace: the start of its SHA-256. It tells two texts apart and
// is not a secret.
func noteVersion(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:12]
}

// flagValue is the argument that follows flag, and whether flag was given
// with one.
func flagValue(args []string, flag string) (string, bool) {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// DetermineLocalID reports whether --local-id was given: the number that
// names a note for --read-note, --write-note and the --set flags is the
// note's local id.
func DetermineLocalID(args []string) bool {
	for _, arg := range args {
		if arg == "--local-id" {
			return true
		}
	}
	return false
}

// namesANoteByTID reports whether one of the flags that take a tid was
// given: the ones --local-id goes with.
func namesANoteByTID(args []string) bool {
	for _, flag := range tidFlags {
		if noteIDFlag(args, flag) != -1 {
			return true
		}
	}
	return false
}

// RunReadNote and RunWriteNote are the two flags, each returning a process
// exit code.
func RunReadNote(n int, local bool) int {
	return readNoteText(n, local, defaultRecoveryDir, os.Stdout, os.Stderr)
}

func RunWriteNote(args []string, n int, local bool) int {
	version, ok := flagValue(args, "--if-version")
	if !ok {
		fmt.Fprintf(os.Stderr, "Error: --write-note needs --if-version <version>, the version --read-note said the note was: a note changed since it was read is not replaced\n")
		return 2
	}
	return writeNoteText(n, local, version, os.Getenv(changeLabelEnv), defaultRecoveryDir, os.Stdin, os.Stdout, os.Stderr)
}

// noteNamed is the local id of the note a caller named with n: the note
// whose tid is n, or with local the note whose id is n. When there is no
// such note it says so on stderr and ok is false.
func noteNamed(notes *store.Store, n int, local bool, stderr io.Writer) (id int, ok bool) {
	if local {
		exists, err := notes.Exists(n)
		if err != nil || !exists {
			fmt.Fprintf(stderr, "Error: no note with local id %d\n", n)
			return 0, false
		}
		return n, true
	}
	id, err := notes.IDForTID(n)
	if err != nil || n < 1 {
		fmt.Fprintf(stderr, "Error: no note with tid %d (a note that has not synced has no tid: --local-id names it by its local id)\n", n)
		return 0, false
	}
	return id, true
}

// openNotes is the store config.json names, or nil with the reason on stderr.
func openNotes(stderr io.Writer) *store.Store {
	config, err := loadConfig("config.json")
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not open databases: %v\n", err)
		return nil
	}
	notes, err := openStore(config)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not open databases: %v\n", err)
		return nil
	}
	return notes
}

// unsavedIn says why note id's text may not be replaced now, in words for
// whoever asked: an editor holds text for it that the database does not.
// Empty when none does. id is the note's local id, which is what an editor
// knows it by; n is the number the caller named it with, for the words.
func unsavedIn(recoveryDir string, id, n int) string {
	var stopped *editor.Unsaved
	for _, u := range editor.UnsavedText(recoveryDir, id) {
		if u.Running {
			return fmt.Sprintf("note %d is open in an editor with unsaved changes (process %d): save them (:w) or drop them (:q!) first", n, u.PID)
		}
		stopped = &u
	}
	if stopped != nil {
		return fmt.Sprintf("an editor of note %d stopped without saving its changes (%s UTC): open the note to keep or drop them first", n, stopped.Written)
	}
	return ""
}

// readNoteText is --read-note: the note's text on stdout as the database
// holds it -- no Drive images fetched, nothing rewritten -- and a line end.
// Stderr says which version of the text that is, "note 5 version
// 9f86d081884c", for the --write-note that follows. Exit 1, and nothing on
// stdout, when the note cannot be read.
//
// An editor with unsaved changes does not stop a read, but what is read is
// then not what the person is looking at, and stderr says so.
func readNoteText(n int, local bool, recoveryDir string, stdout, stderr io.Writer) int {
	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()
	id, ok := noteNamed(notes, n, local, stderr)
	if !ok {
		return 1
	}

	text, err := notes.Note(id)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not read note %d: %v\n", n, err)
		return 1
	}
	fmt.Fprintf(stderr, "note %d version %s\n", n, noteVersion(text))
	if why := unsavedIn(recoveryDir, id, n); why != "" {
		fmt.Fprintf(stderr, "Warning: this is the note as last saved; %s\n", why)
	}
	fmt.Fprint(stdout, text, lineEnd)
	return 0
}

// writeNoteText is --write-note: the note's text becomes what stdin holds,
// if the note is still the version the caller read, and the text it had is
// kept under the change's label. Stdout says what was done, one line: "note
// 5 written (change c12)", or "note 5 unchanged" when it held that text
// already, which writes nothing. Exit 1 with the reason on stderr, and the
// note as it was, when the write is refused or fails.
func writeNoteText(n int, local bool, version, label, recoveryDir string, stdin io.Reader, stdout, stderr io.Writer) int {
	data, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not read the text for note %d: %v\n", n, err)
		return 1
	}
	if !utf8.Valid(data) {
		fmt.Fprintf(stderr, "Error: the text for note %d is not UTF-8; nothing was written\n", n)
		return 1
	}
	text := strings.TrimSuffix(string(data), lineEnd)

	notes := openNotes(stderr)
	if notes == nil {
		return 1
	}
	defer notes.Close()
	id, ok := noteNamed(notes, n, local, stderr)
	if !ok {
		return 1
	}

	if why := unsavedIn(recoveryDir, id, n); why != "" {
		fmt.Fprintf(stderr, "Error: %s; nothing was written\n", why)
		return 1
	}
	held, err := notes.Note(id)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not read note %d: %v\n", n, err)
		return 1
	}
	if now := noteVersion(held); now != version && held != text {
		fmt.Fprintf(stderr, "Error: note %d has changed since it was read (it is version %s now, not %s): read it again; nothing was written\n", n, now, version)
		return 1
	}
	// held, and not the version, is what the store is given to compare: the
	// note is replaced only if it is still this very text at the write
	changed, err := notes.ChangeIf(label, store.NoteText, id, text, held)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not write note %d: %v; nothing was written\n", n, err)
		return 1
	}
	if changed == "" {
		fmt.Fprintf(stdout, "note %d unchanged\n", n)
		return 0
	}
	fmt.Fprintf(stdout, "note %d written (change %s)\n", n, changed)
	return 0
}

package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/editor"
	"github.com/slzatz/vimango/internal/localdb"
)

// run is what a caller of one of the headless flags for a program sees.
type run struct {
	code     int
	out, err string
}

const testRecoveryDir = "recovery"

// tid is the server id of the note renderWorkspace makes, which is how these
// flags name a note; its local id is what renderWorkspace returns.
const tid = 77

func readNoteRun(tid int) run {
	var stdout, stderr bytes.Buffer
	code := readNoteText(tid, false, testRecoveryDir, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// writeNoteRun writes over the version given, under no label of the
// caller's.
func writeNoteRun(tid int, version, text string) run {
	var stdout, stderr bytes.Buffer
	code := writeNoteText(tid, false, version, "", testRecoveryDir, strings.NewReader(text), &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// versionRead is the version --read-note says the note is.
func versionRead(t *testing.T, tid int) string {
	t.Helper()
	r := readNoteRun(tid)
	m := regexp.MustCompile(fmt.Sprintf(`(?m)^note %d version ([0-9a-f]{12})$`, tid)).FindStringSubmatch(r.err)
	if r.code != 0 || m == nil {
		t.Fatalf("--read-note %d: exit %d, stderr %q; want its version", tid, r.code, r.err)
	}
	return m[1]
}

// rewrite reads the note and writes text over what it read, as a program
// does, and returns the label of the change.
func rewrite(t *testing.T, tid int, text string) (label string) {
	t.Helper()
	w := writeNoteRun(tid, versionRead(t, tid), text)
	if w.code != 0 || w.err != "" {
		t.Fatalf("--write-note %d: exit %d, stdout %q, stderr %q", tid, w.code, w.out, w.err)
	}
	return labelIn(t, w.out)
}

// labelIn is the label a command said its change has.
func labelIn(t *testing.T, out string) string {
	t.Helper()
	m := regexp.MustCompile(`\(change (\S+)\)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no change's label in %q", out)
	}
	return m[1]
}

// storedNote is the note's text in the workspace's database, and whether the
// row holds NULL.
func storedNote(t *testing.T, id int) (text string, null bool) {
	t.Helper()
	db, err := localdb.Open("vimango.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var note sql.NullString
	if err := db.QueryRow("SELECT note FROM task WHERE id=?;", id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	return note.String, !note.Valid
}

// inWorkspace runs a statement on the workspace's database, as another
// program would: an editor saving, a sync.
func inWorkspace(t *testing.T, stmt string, args ...any) {
	t.Helper()
	db, err := localdb.Open("vimango.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(stmt, args...); err != nil {
		t.Fatal(err)
	}
}

// editorHolding leaves the recovery file an editor of the note in process pid
// would have: with unsaved changes, or without.
func editorHolding(t *testing.T, id, pid int, modified bool) {
	t.Helper()
	if err := os.MkdirAll(testRecoveryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := ""
	if modified {
		text = "typed and not saved"
	}
	file := fmt.Sprintf(`{"id": %d, "pid": %d, "written": "2026-12-16 10:00:00", "modified": %v, "text": %q}`, id, pid, modified, text)
	if err := os.WriteFile(editor.RecoveryPath(testRecoveryDir, id, pid), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What is read is the note as stored and a line end, with its version on
// stderr; written back over that version it is the same note, and nothing
// is done. Like --render-html, none of it makes an App.
func TestReadNoteIsTheNoteAsStored(t *testing.T) {
	const note = "# Heading\n\n![a photo](gdrive:aaaaAAAAaaaaAAAAaaaaAAAAaaaa01)\n\nlast line, and an empty one after it\n"
	id := renderWorkspace(t, "", "A title", note)
	prev := app
	app = nil
	t.Cleanup(func() { app = prev })

	read := readNoteRun(tid)
	if read.code != 0 || read.out != note+"\n" || read.err != fmt.Sprintf("note %d version %s\n", tid, noteVersion(note)) {
		t.Fatalf("--read-note: exit %d, stdout %q, stderr %q; want the note and a line end, and its version", read.code, read.out, read.err)
	}
	if w := writeNoteRun(tid, versionRead(t, tid), read.out); w.code != 0 || w.out != fmt.Sprintf("note %d unchanged\n", tid) || w.err != "" {
		t.Errorf("writing back what was read: exit %d, stdout %q, stderr %q", w.code, w.out, w.err)
	}
	if text, _ := storedNote(t, id); text != note {
		t.Errorf("the note is %q", text)
	}
	if app != nil {
		t.Error("reading and writing a note made an App")
	}
}

// --write-note replaces the text, less the one line end a text file ends in,
// and says the label its change can be taken back by.
func TestWriteNote(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")

	w := writeNoteRun(tid, versionRead(t, tid), "| a | b |\n|---|---|\n| 1 | 2 |\n")
	if w.code != 0 || w.err != "" || w.out != fmt.Sprintf("note %d written (change %s)\n", tid, labelIn(t, w.out)) {
		t.Fatalf("--write-note: exit %d, stdout %q, stderr %q", w.code, w.out, w.err)
	}
	if text, _ := storedNote(t, id); text != "| a | b |\n|---|---|\n| 1 | 2 |" {
		t.Errorf("the note is %q; want the table with no line end after it", text)
	}
}

// A note saved since it was read -- in an editor, by a sync -- is not
// written: the new text was worked out from the old. Read again, it is.
func TestWriteNoteRefusesANoteChangedSinceItWasRead(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	read := versionRead(t, tid)
	inWorkspace(t, "UPDATE task SET note='saved in an editor meanwhile' WHERE id=?;", id)

	w := writeNoteRun(tid, read, "the first text, with a table added")
	if w.code != 1 || w.out != "" || !strings.Contains(w.err, "has changed since it was read") || !strings.Contains(w.err, read) {
		t.Errorf("--write-note over a note saved since: exit %d, stdout %q, stderr %q", w.code, w.out, w.err)
	}
	if w := writeNoteRun(tid, "not-a-version", "anything"); w.code != 1 || !strings.Contains(w.err, "has changed since it was read") {
		t.Errorf("--write-note with a version the note never was: exit %d, stderr %q", w.code, w.err)
	}
	if text, _ := storedNote(t, id); text != "saved in an editor meanwhile" {
		t.Errorf("the note is %q; want it left alone", text)
	}

	rewrite(t, tid, "worked out from the note as it is now")
	if text, _ := storedNote(t, id); text != "worked out from the note as it is now" {
		t.Errorf("read again and written, the note is %q", text)
	}
}

// Only one line end is taken off, so a note can end in empty lines; text
// with none at its end is taken whole; and no text at all empties the note,
// which the row holds as NULL.
func TestWriteNoteTakesOneLineEndOff(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "to begin with")
	for given, want := range map[string]string{
		"one\ntwo\n\n\n": "one\ntwo\n\n",
		"no line end":    "no line end",
		"\n\n":           "\n",
	} {
		rewrite(t, tid, given)
		if text, _ := storedNote(t, id); text != want {
			t.Errorf("wrote %q: the note is %q, want %q", given, text, want)
		}
		if read := readNoteRun(tid); read.out != want+"\n" {
			t.Errorf("wrote %q: read back %q", given, read.out)
		}
	}
	for _, given := range []string{"\n", ""} {
		rewrite(t, tid, "text again")
		rewrite(t, tid, given)
		if text, null := storedNote(t, id); text != "" || !null {
			t.Errorf("wrote %q: the note is %q, NULL %v; want an empty note", given, text, null)
		}
	}
	if read := readNoteRun(tid); read.code != 0 || read.out != "\n" {
		t.Errorf("reading an empty note: exit %d, stdout %q", read.code, read.out)
	}
}

// While an editor holds unsaved changes to the note, nothing is written
// under it: the editor's :w would put its text over the new row. A read is
// let through, and told that what it has is not what the person sees. An
// editor with no changes stops nothing, and neither does an editor of
// another note.
func TestWriteNoteRefusesUnderUnsavedChanges(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	rewrite(t, tid, "the second text")

	editorHolding(t, id, os.Getpid(), false) // open, nothing unsaved
	editorHolding(t, id+1, os.Getpid(), true)
	rewrite(t, tid, "the third text")

	editorHolding(t, id, os.Getpid(), true)
	read := readNoteRun(tid)
	if read.code != 0 || read.out != "the third text\n" || !strings.Contains(read.err, "as last saved") {
		t.Errorf("--read-note under unsaved changes: exit %d, stdout %q, stderr %q", read.code, read.out, read.err)
	}
	w := writeNoteRun(tid, noteVersion("the third text"), "the fourth text")
	if w.code != 1 || w.out != "" || !strings.Contains(w.err, fmt.Sprintf("note %d is open in an editor with unsaved changes", tid)) || !strings.Contains(w.err, fmt.Sprint("process ", os.Getpid())) {
		t.Errorf("--write-note under unsaved changes: exit %d, stdout %q, stderr %q", w.code, w.out, w.err)
	}
	if text, _ := storedNote(t, id); text != "the third text" {
		t.Errorf("the note is %q; want it as it was", text)
	}
}

// An editor that stopped without saving left its text in its recovery file,
// for the next editor opened on the note. That is unsaved text too, and a
// write is refused until the note has been opened and the text kept or
// dropped.
func TestWriteNoteRefusesUnderChangesAStoppedEditorLeft(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	editorHolding(t, id, gone.Process.Pid, true)

	w := writeNoteRun(tid, noteVersion("the first text"), "the second text")
	if w.code != 1 || !strings.Contains(w.err, "stopped without saving") || !strings.Contains(w.err, "open the note") {
		t.Errorf("exit %d, stderr %q", w.code, w.err)
	}
	if text, _ := storedNote(t, id); text != "the first text" {
		t.Errorf("the note is %q; want it as it was", text)
	}
}

// What goes wrong is on stderr and in the exit code, with nothing on stdout
// and nothing written.
func TestNoteTextFailures(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the text")
	version := noteVersion("the text")

	if r := readNoteRun(tid + 1000); r.code != 1 || r.out != "" || !strings.Contains(r.err, "no note with tid") {
		t.Errorf("--read-note of no note: %+v", r)
	}
	if r := writeNoteRun(tid+1000, version, "text"); r.code != 1 || r.out != "" || !strings.Contains(r.err, "no note with tid") {
		t.Errorf("--write-note of no note: %+v", r)
	}
	if r := writeNoteRun(tid, version, "a photo, not text: \xff\xd8\xff"); r.code != 1 || r.out != "" || !strings.Contains(r.err, "not UTF-8") {
		t.Errorf("--write-note of bytes that are not text: %+v", r)
	}
	if text, _ := storedNote(t, id); text != "the text" {
		t.Errorf("the note is %q; want it as it was", text)
	}

	if err := os.Rename("vimango.db", "elsewhere.db"); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]run{
		"read":   readNoteRun(tid),
		"write":  writeNoteRun(tid, version, "text"),
		"set":    setRun(tid, "--set-title", "a title"),
		"rename": renameRun("--rename-folder", "none", "some"),
		"undo":   undoRun("c1"),
	} {
		if r.code != 1 || r.out != "" || !strings.Contains(r.err, "could not open databases") {
			t.Errorf("%s with no database: %+v", name, r)
		}
	}
	if _, err := os.Stat("vimango.db"); err == nil {
		t.Error("an empty vimango.db was created")
	}
}

// The number is a tid: the one a note has on every machine, and the one a
// person sees. A number that is only a note's local id names nothing, and a
// note that has not synced, which has no tid, is named with --local-id.
func TestNotesAreNamedByTheirTID(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the synced note") // local id 1, tid 77
	db, err := localdb.Open("vimango.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var unsynced int
	err = db.QueryRow("INSERT INTO task (title, note, added) VALUES ('new', 'not synced yet', datetime('now')) RETURNING id;").Scan(&unsynced)
	if err != nil {
		t.Fatal(err)
	}
	local := func(do func(stdout, stderr *bytes.Buffer) int) run {
		var stdout, stderr bytes.Buffer
		code := do(&stdout, &stderr)
		return run{code, stdout.String(), stderr.String()}
	}

	for _, n := range []int{id, unsynced, 0, -1} {
		if r := readNoteRun(n); r.code != 1 || r.out != "" || !strings.Contains(r.err, fmt.Sprintf("no note with tid %d", n)) || !strings.Contains(r.err, "--local-id") {
			t.Errorf("--read-note %d, which is no note's tid: %+v", n, r)
		}
		if w := writeNoteRun(n, noteVersion("the synced note"), "text"); w.code != 1 {
			t.Errorf("--write-note %d, which is no note's tid: %+v", n, w)
		}
		if s := setRun(n, "--set-title", "renamed"); s.code != 1 {
			t.Errorf("--set-title %d, which is no note's tid: %+v", n, s)
		}
	}
	if text, _ := storedNote(t, id); text != "the synced note" {
		t.Errorf("the synced note is %q; want it as it was", text)
	}

	if r := local(func(o, e *bytes.Buffer) int { return readNoteText(unsynced, true, testRecoveryDir, o, e) }); r.code != 0 || r.out != "not synced yet\n" {
		t.Errorf("--read-note --local-id: %+v", r)
	}
	w := local(func(o, e *bytes.Buffer) int {
		return writeNoteText(unsynced, true, noteVersion("not synced yet"), "", testRecoveryDir, strings.NewReader("written by local id\n"), o, e)
	})
	if w.code != 0 || !strings.HasPrefix(w.out, fmt.Sprintf("note %d written (change ", unsynced)) {
		t.Errorf("--write-note --local-id: %+v", w)
	}
	if text, _ := storedNote(t, unsynced); text != "written by local id" {
		t.Errorf("the unsynced note is %q", text)
	}
	// taken back, it is named as it can be: it has no tid
	if u := undoRun(labelIn(t, w.out)); u.code != 0 || !strings.Contains(u.out, fmt.Sprintf("note local:%d: text put back", unsynced)) {
		t.Errorf("--undo-change of an unsynced note's text: %+v", u)
	}
	if r := local(func(o, e *bytes.Buffer) int { return readNoteText(tid, true, testRecoveryDir, o, e) }); r.code != 1 || r.out != "" || !strings.Contains(r.err, fmt.Sprintf("no note with local id %d", tid)) {
		t.Errorf("--read-note --local-id with a tid: %+v", r)
	}
}

// What is on the command line: which flag names the note, what comes with
// it, and which arguments are flags at all -- a title may look like one.
func TestFlagsForAProgram(t *testing.T) {
	for _, flag := range append([]string{"--local-id", "--to", "--if-version"}, headlessFlags...) {
		if !validFlags[flag] {
			t.Errorf("%s is not a valid flag", flag)
		}
	}
	args := []string{"vimango", "--write-note", "5", "--if-version", "9f86d081884c", "--local-id"}
	if got := DetermineWriteNote(args); got != 5 || DetermineReadNote(args) != -1 {
		t.Errorf("--write-note 5: note %d, and --read-note %d", got, DetermineReadNote(args))
	}
	if version, ok := flagValue(args, "--if-version"); !ok || version != "9f86d081884c" {
		t.Errorf("--if-version: %q, %v", version, ok)
	}
	if _, ok := flagValue(args, "--to"); ok {
		t.Error("--to was read where there is none")
	}
	if !DetermineLocalID(args) || !namesANoteByTID(args) || namesANoteByTID([]string{"vimango", "--render-html", "5"}) {
		t.Error("--local-id, and the flags it goes with, are not read as given")
	}

	rest := []string{"--rename-folder", "--undo-change", "--to", "--set-title"}
	if given := flagsGiven(rest, headlessFlags); len(given) != 1 || given[0] != "--rename-folder" {
		t.Errorf("flagsGiven(%q) = %q; want the rename alone, the rest being values", rest, given)
	}
	rest = []string{"--set-folder", "5", "--to", "plans", "--read-note", "5"}
	if given := flagsGiven(rest, headlessFlags); len(given) != 2 {
		t.Errorf("flagsGiven(%q) = %q; want two, which is one too many", rest, given)
	}
}

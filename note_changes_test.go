package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/localdb"
	"github.com/slzatz/vimango/internal/store"
)

func setRunAs(label string, tid int, flag, to string) run {
	var stdout, stderr bytes.Buffer
	code := setNoteValue(tid, false, setFlags[flag], to, label, testRecoveryDir, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

func setRun(tid int, flag, to string) run { return setRunAs("", tid, flag, to) }

func renameRunAs(label, flag, from, to string) run {
	var stdout, stderr bytes.Buffer
	code := renameContainer(renameFlags[flag], from, to, label, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

func renameRun(flag, from, to string) run { return renameRunAs("", flag, from, to) }

func undoRun(label string) run {
	var stdout, stderr bytes.Buffer
	code := undoChange(label, "", testRecoveryDir, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// workspaceStore is the workspace's database as the application reads it.
func workspaceStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := localdb.Open("vimango.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return store.New(db)
}

// where is a note's title, context and folder.
func where(t *testing.T, notes *store.Store, id int) string {
	t.Helper()
	title, err := notes.Title(id)
	if err != nil {
		t.Fatal(err)
	}
	context, _ := notes.ContextOf(id)
	folder, _ := notes.FolderOf(id)
	return title + " | " + context + " | " + folder
}

// A note's title, context and folder are set by name, each a change that
// says its label; a value the note already has is no change.
func TestSetFlags(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)
	for kind, title := range map[store.Kind]string{store.Context: "work", store.Folder: "plans"} {
		if _, err := notes.AddContainer(kind, title, false); err != nil {
			t.Fatal(err)
		}
	}

	for flag, to := range map[string]string{"--set-title": "A better title", "--set-context": "work", "--set-folder": "plans"} {
		r := setRun(tid, flag, to)
		word := strings.TrimPrefix(flag, "--set-")
		if r.code != 0 || r.err != "" || r.out != fmt.Sprintf("note %d %s set (change %s)\n", tid, word, labelIn(t, r.out)) {
			t.Errorf("%s: %+v", flag, r)
		}
		if again := setRun(tid, flag, to); again.code != 0 || again.out != fmt.Sprintf("note %d unchanged\n", tid) {
			t.Errorf("%s a second time: %+v", flag, again)
		}
	}
	if got := where(t, notes, id); got != "A better title | work | plans" {
		t.Errorf("the note is %q", got)
	}

	// and none of it waits for an editor: these are not in its buffer
	editorHolding(t, id, os.Getpid(), true)
	if r := setRun(tid, "--set-title", "Renamed while being edited"); r.code != 0 {
		t.Errorf("--set-title while an editor has unsaved changes: %+v", r)
	}
}

func TestSetFlagsThatCannotBeDone(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)

	for flag, to := range map[string]string{
		"--set-title":   "  ",
		"--set-context": "no such context",
		"--set-folder":  "no such folder",
	} {
		if r := setRun(tid, flag, to); r.code != 1 || r.out != "" || !strings.Contains(r.err, "nothing was changed") {
			t.Errorf("%s --to %q: %+v", flag, to, r)
		}
	}
	if r := setRun(tid, "--set-title", "two\nlines"); r.code != 1 || !strings.Contains(r.err, "one line") {
		t.Errorf("--set-title of two lines: %+v", r)
	}
	if got := where(t, notes, id); got != "A title | none | none" {
		t.Errorf("the note is %q; want it as it was", got)
	}
}

// A container is renamed by its title, and its notes stay in it. Not to a
// title another has, not to nothing, and never one of the two "none".
func TestRenameFlags(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)
	for _, title := range []string{"plans", "taken"} {
		if _, err := notes.AddContainer(store.Folder, title, false); err != nil {
			t.Fatal(err)
		}
	}
	if r := setRun(tid, "--set-folder", "plans"); r.code != 0 {
		t.Fatal(r.err)
	}

	r := renameRun("--rename-folder", "plans", "projects")
	if r.code != 0 || r.err != "" || r.out != fmt.Sprintf("folder plans renamed projects (change %s)\n", labelIn(t, r.out)) {
		t.Fatalf("--rename-folder: %+v", r)
	}
	if got := where(t, notes, id); got != "A title | none | projects" {
		t.Errorf("the note is %q; want it in the renamed folder", got)
	}

	for name, refused := range map[string]run{
		"to a title another folder has": renameRun("--rename-folder", "projects", "taken"),
		"to nothing":                    renameRun("--rename-folder", "projects", ""),
		"of a folder that is not there": renameRun("--rename-folder", "plans", "anything"),
		"of the folder none":            renameRun("--rename-folder", "none", "inbox"),
		"of the context none":           renameRun("--rename-context", "none", "inbox"),
	} {
		if refused.code != 1 || refused.out != "" || refused.err == "" {
			t.Errorf("a rename %s: %+v", name, refused)
		}
	}
	if same := renameRun("--rename-folder", "projects", "projects"); same.code != 0 || same.out != "folder projects unchanged\n" {
		t.Errorf("a rename to the same title: %+v", same)
	}
	if got := where(t, notes, id); got != "A title | none | projects" {
		t.Errorf("after the refusals the note is %q", got)
	}
}

// Everything done under one label -- a folder renamed, a note moved,
// retitled and rewritten -- is taken back by one --undo-change, and the undo
// has a label that does it all again.
func TestUndoChangeTakesBackEverythingUnderALabel(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	notes := workspaceStore(t)
	if _, err := notes.AddContainer(store.Folder, "plans", false); err != nil {
		t.Fatal(err)
	}
	const label = "one-request"

	for _, r := range []run{
		renameRunAs(label, "--rename-folder", "plans", "projects"),
		setRunAs(label, tid, "--set-folder", "projects"),
		setRunAs(label, tid, "--set-title", "A better title"),
	} {
		if r.code != 0 || labelIn(t, r.out) != label {
			t.Fatalf("under the label: %+v", r)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := writeNoteText(tid, false, noteVersion("the first text"), label, testRecoveryDir, strings.NewReader("the second text\n"), &stdout, &stderr); code != 0 || labelIn(t, stdout.String()) != label {
		t.Fatalf("--write-note under the label: %d, %q, %q", code, stdout.String(), stderr.String())
	}

	u := undoRun(label)
	if u.code != 0 || u.err != "" {
		t.Fatalf("--undo-change: %+v", u)
	}
	for _, line := range []string{
		fmt.Sprintf("note %d: text put back\n", tid),
		fmt.Sprintf("note %d: title put back\n", tid),
		fmt.Sprintf("note %d: folder put back\n", tid),
		"folder projects: title put back\n", // named as the change left it
		fmt.Sprintf("change %s taken back (change ", label),
	} {
		if !strings.Contains(u.out, line) {
			t.Errorf("--undo-change said %q; want %q in it", u.out, line)
		}
	}
	if text, _ := storedNote(t, id); text != "the first text" || where(t, notes, id) != "A title | none | none" {
		t.Errorf("taken back: text %q, and %q", text, where(t, notes, id))
	}
	if _, err := notes.ContainerUUID(store.Folder, "plans"); err != nil {
		t.Errorf("taken back, the folder is not titled plans: %v", err)
	}

	// a second undo of the same change has nothing to do, and is no failure
	if again := undoRun(label); again.code != 0 || !strings.Contains(again.out, "nothing to take back") {
		t.Errorf("--undo-change of a change already taken back: %+v", again)
	}

	// the undo is a change: taking it back does the first one again
	if redo := undoRun(labelIn(t, u.out)); redo.code != 0 {
		t.Fatalf("undoing the undo: %+v", redo)
	}
	if text, _ := storedNote(t, id); text != "the second text" || where(t, notes, id) != "A better title | none | projects" {
		t.Errorf("done again: text %q, and %q", text, where(t, notes, id))
	}
}

// A value changed since by something else is not this change's to take
// back: it is left alone and said, the rest is taken back, and the exit
// status says not all of it was.
func TestUndoChangeLeavesAloneWhatWasChangedSince(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	notes := workspaceStore(t)
	const label = "one-request"
	if r := setRunAs(label, tid, "--set-title", "A better title"); r.code != 0 {
		t.Fatal(r.err)
	}
	var stdout, stderr bytes.Buffer
	if code := writeNoteText(tid, false, noteVersion("the first text"), label, testRecoveryDir, strings.NewReader("the second text"), &stdout, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	inWorkspace(t, "UPDATE task SET note='saved in an editor since' WHERE id=?;", id)

	u := undoRun(label)
	if u.code != 1 ||
		!strings.Contains(u.out, fmt.Sprintf("note %d: text left alone (changed since)\n", tid)) ||
		!strings.Contains(u.out, fmt.Sprintf("note %d: title put back\n", tid)) ||
		!strings.Contains(u.out, fmt.Sprintf("change %s: 1 of 2 taken back", label)) {
		t.Errorf("--undo-change: %+v", u)
	}
	if text, _ := storedNote(t, id); text != "saved in an editor since" || where(t, notes, id) != "A title | none | none" {
		t.Errorf("after the undo: text %q, and %q", text, where(t, notes, id))
	}

	// a second try finds the title back already, and the text still not
	// its to take back
	again := undoRun(label)
	if again.code != 1 || !strings.Contains(again.out, "title already as it was") || !strings.Contains(again.out, "0 of 2 taken back\n") {
		t.Errorf("--undo-change a second time: %+v", again)
	}
	if none := undoRun("never-used"); none.code != 1 || none.out != "" || !strings.Contains(none.err, "nothing is on record") {
		t.Errorf("--undo-change of a label nothing was done under: %+v", none)
	}
}

// A note's text is not put back under an editor's unsaved changes, any more
// than it is written under them; the note's title is, being no part of the
// editor's buffer.
func TestUndoChangeLeavesTextUnderUnsavedChangesAlone(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "the first text")
	const label = "one-request"
	if r := setRunAs(label, tid, "--set-title", "A better title"); r.code != 0 {
		t.Fatal(r.err)
	}
	var stdout, stderr bytes.Buffer
	if code := writeNoteText(tid, false, noteVersion("the first text"), label, testRecoveryDir, strings.NewReader("the second text"), &stdout, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	editorHolding(t, id, os.Getpid(), true)

	u := undoRun(label)
	if u.code != 1 || !strings.Contains(u.out, fmt.Sprintf("note %d: text left alone (an editor holds unsaved changes to it)\n", tid)) || !strings.Contains(u.out, "title put back") {
		t.Errorf("--undo-change under unsaved changes: %+v", u)
	}
	if text, _ := storedNote(t, id); text != "the second text" {
		t.Errorf("the note is %q; want it left alone", text)
	}
}

func newNoteRunAs(label, title, context, folder string, text *string) run {
	var stdout, stderr bytes.Buffer
	var from io.Reader
	if text != nil {
		from = strings.NewReader(*text)
	}
	code := newNote(title, context, folder, from, label, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

func newContainerRunAs(label, flag, title string) run {
	var stdout, stderr bytes.Buffer
	code := newContainer(newContainerFlags[flag], title, label, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// localIn is the local id in "note local:12 made (change c3)".
func localIn(t *testing.T, out string) (id int) {
	t.Helper()
	if _, err := fmt.Sscanf(out, "note local:%d made", &id); err != nil {
		t.Fatalf("no new note's id in %q", out)
	}
	return id
}

// A note is starred, archived and deleted with yes, and the opposite with
// no, each said in a word; and a note with unsaved changes in an editor is
// not deleted, though it is starred.
func TestSetFlagsOfANote(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)

	for _, step := range []struct{ flag, to, word string }{
		{"--set-star", "yes", "starred"},
		{"--set-archived", "yes", "archived"},
		{"--set-deleted", "yes", "deleted"},
		{"--set-deleted", "no", "restored"},
		{"--set-archived", "no", "unarchived"},
		{"--set-star", "no", "unstarred"},
	} {
		r := setRun(tid, step.flag, step.to)
		if r.code != 0 || r.err != "" || r.out != fmt.Sprintf("note %d %s (change %s)\n", tid, step.word, labelIn(t, r.out)) {
			t.Errorf("%s --to %s: %+v", step.flag, step.to, r)
		}
		if again := setRun(tid, step.flag, step.to); again.code != 0 || again.out != fmt.Sprintf("note %d unchanged\n", tid) {
			t.Errorf("%s --to %s a second time: %+v", step.flag, step.to, again)
		}
	}
	if r := setRun(tid, "--set-star", "on"); r.code != 1 || r.out != "" || !strings.Contains(r.err, "--to yes or --to no") {
		t.Errorf("--set-star --to on: %+v", r)
	}

	editorHolding(t, id, os.Getpid(), true)
	if r := setRun(tid, "--set-deleted", "yes"); r.code != 1 || r.out != "" || !strings.Contains(r.err, "unsaved changes") {
		t.Errorf("--set-deleted under an editor's unsaved changes: %+v", r)
	}
	if r := setRun(tid, "--set-star", "yes"); r.code != 0 {
		t.Errorf("--set-star under an editor's unsaved changes: %+v", r)
	}
	if info, _ := notes.Info(id); info.Deleted || !info.Star || info.Archived {
		t.Errorf("the note is %+v; want it starred and nothing else", info)
	}
}

// A note is made with a title, in the containers named, with text from
// stdin or none, and named by its local id; not in a container that is not
// there, and not without a title.
func TestNewNote(t *testing.T) {
	renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)
	for kind, title := range map[store.Kind]string{store.Context: "work", store.Folder: "plans"} {
		if _, err := notes.AddContainer(kind, title, false); err != nil {
			t.Fatal(err)
		}
	}

	text := "- socks\n- a map\n"
	r := newNoteRunAs("", "Packing list", "work", "plans", &text)
	if r.code != 0 || r.err != "" || !strings.HasSuffix(r.out, fmt.Sprintf(" made (change %s)\n", labelIn(t, r.out))) {
		t.Fatalf("--new-note: %+v", r)
	}
	id := localIn(t, r.out)
	if got, _ := storedNote(t, id); got != "- socks\n- a map" || where(t, notes, id) != "Packing list | work | plans" {
		t.Errorf("the new note: text %q, and %q", got, where(t, notes, id))
	}
	if info, _ := notes.Info(id); info.TID != 0 || info.Deleted {
		t.Errorf("the new note is %+v; want it unsynced and live", info)
	}

	plain := newNoteRunAs("", "No text, nowhere", "", "", nil)
	if plain.code != 0 {
		t.Fatalf("--new-note with a title alone: %+v", plain)
	}
	if _, null := storedNote(t, localIn(t, plain.out)); !null || where(t, notes, localIn(t, plain.out)) != "No text, nowhere | none | none" {
		t.Errorf("a note made with a title alone is %q, its text NULL: %v", where(t, notes, localIn(t, plain.out)), null)
	}

	notUTF8 := "\xff\xfe"
	for name, refused := range map[string]run{
		"with no title":                  newNoteRunAs("", "  ", "", "", nil),
		"with a title of two lines":      newNoteRunAs("", "two\nlines", "", "", nil),
		"in a folder that is not there":  newNoteRunAs("", "A note", "", "no such folder", nil),
		"in a context that is not there": newNoteRunAs("", "A note", "no such context", "", nil),
		"with text that is not UTF-8":    newNoteRunAs("", "A note", "", "", &notUTF8),
	} {
		if refused.code != 1 || refused.out != "" || !strings.Contains(refused.err, "nothing was made") {
			t.Errorf("--new-note %s: %+v", name, refused)
		}
	}
	var n int
	if err := notes.DB().QueryRow("SELECT count(*) FROM task;").Scan(&n); err != nil || n != 3 {
		t.Errorf("there are %d notes, %v; want the first and the two made", n, err)
	}
}

// A folder, a note in it, and a star, made under one label, are taken back
// by one --undo-change, the note first so that the folder is empty by then;
// and done again by taking that back.
func TestUndoChangeTakesBackWhatWasMade(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)
	const label = "one-request"

	text := "packed\n"
	made := newNoteRunAs(label, "Packing list", "", "", &text)
	for _, r := range []run{
		newContainerRunAs(label, "--new-folder", "trips"),
		made,
		setRunAs(label, tid, "--set-star", "yes"),
	} {
		if r.code != 0 || labelIn(t, r.out) != label {
			t.Fatalf("under the label: %+v", r)
		}
	}
	newID := localIn(t, made.out)
	var stdout, stderr bytes.Buffer
	if code := setNoteValue(newID, true, store.NoteFolder, "trips", label, testRecoveryDir, &stdout, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	if taken := newContainerRunAs("", "--new-folder", "trips"); taken.code != 1 || !strings.Contains(taken.err, "already") {
		t.Errorf("--new-folder with a title a folder has: %+v", taken)
	}

	u := undoRun(label)
	if u.code != 0 || u.err != "" {
		t.Fatalf("--undo-change: %+v", u)
	}
	for _, line := range []string{
		fmt.Sprintf("note local:%d: folder put back\n", newID),
		fmt.Sprintf("note %d: unstarred\n", tid),
		fmt.Sprintf("note local:%d: deleted (this change made it)\n", newID),
		"folder trips: deleted (this change made it)\n",
		fmt.Sprintf("change %s taken back (change ", label),
	} {
		if !strings.Contains(u.out, line) {
			t.Errorf("--undo-change said %q; want %q in it", u.out, line)
		}
	}
	if info, _ := notes.Info(newID); !info.Deleted {
		t.Error("taken back, the note that was made is not deleted")
	}
	if info, _ := notes.Info(id); info.Star {
		t.Error("taken back, the note is still starred")
	}
	if trips, err := notes.Titled(store.Folder, "trips"); err != nil || !trips.Deleted {
		t.Errorf("taken back, the folder is %+v, %v; want it deleted", trips, err)
	}
	// ...and a deleted folder is no folder to put a note in, though its row
	// is there until a sync
	if r := setRun(tid, "--set-folder", "trips"); r.code != 1 || !strings.Contains(r.err, "there is no folder titled") {
		t.Errorf("--set-folder to a deleted folder: %+v", r)
	}
	if again := undoRun(label); again.code != 0 || !strings.Contains(again.out, "nothing to take back") ||
		!strings.Contains(again.out, "folder trips: already deleted\n") {
		t.Errorf("--undo-change a second time: %+v", again)
	}

	if redo := undoRun(labelIn(t, u.out)); redo.code != 0 || !strings.Contains(redo.out, "folder trips: restored\n") ||
		!strings.Contains(redo.out, fmt.Sprintf("note %d: starred\n", tid)) {
		t.Fatalf("undoing the undo: %+v", redo)
	}
	if info, _ := notes.Info(newID); info.Deleted || where(t, notes, newID) != "Packing list | none | trips" {
		t.Errorf("done again, the note is %+v in %q", info, where(t, notes, newID))
	}

	// a folder made, deleted, and made again is the same row restored
	if u := undoRun(label); u.code != 0 {
		t.Fatalf("--undo-change again: %+v", u)
	}
	again := newContainerRunAs("", "--new-folder", "trips")
	if again.code != 0 || again.out != fmt.Sprintf("folder trips made (change %s)\n", labelIn(t, again.out)) {
		t.Fatalf("--new-folder with the title of a deleted folder: %+v", again)
	}
	if trips, _ := notes.Titled(store.Folder, "trips"); trips.Deleted {
		t.Error("the folder made again is still deleted")
	}
	if u := undoRun(labelIn(t, again.out)); u.code != 0 || !strings.Contains(u.out, "folder trips: deleted\n") {
		t.Errorf("taking back the folder made again: %+v", u)
	}
}

// What taking back would delete is left alone where deleting it would lose
// something: a made folder that someone has since put a note in, and a made
// note an editor holds unsaved changes to.
func TestUndoChangeLeavesAloneWhatIsInUse(t *testing.T) {
	renderWorkspace(t, "", "A title", "text")
	notes := workspaceStore(t)
	const label = "one-request"
	made := newNoteRunAs(label, "Packing list", "", "", nil)
	if r := newContainerRunAs(label, "--new-folder", "trips"); r.code != 0 || made.code != 0 {
		t.Fatalf("%+v, %+v", r, made)
	}
	newID := localIn(t, made.out)
	// moved there by the person, under no label of this change's
	if r := setRun(tid, "--set-folder", "trips"); r.code != 0 {
		t.Fatal(r.err)
	}
	editorHolding(t, newID, os.Getpid(), true)

	u := undoRun(label)
	if u.code != 1 ||
		!strings.Contains(u.out, "folder trips: left alone (1 note is in it)\n") ||
		!strings.Contains(u.out, fmt.Sprintf("note local:%d: left alone (an editor holds unsaved changes to it)\n", newID)) ||
		!strings.Contains(u.out, fmt.Sprintf("change %s: 0 of 2 taken back\n", label)) {
		t.Errorf("--undo-change: %+v", u)
	}
	if info, _ := notes.Info(newID); info.Deleted {
		t.Error("the note was deleted under an editor's unsaved changes")
	}
	if trips, _ := notes.Titled(store.Folder, "trips"); trips.Deleted {
		t.Error("the folder was deleted with a note in it")
	}
}

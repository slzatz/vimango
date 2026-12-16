package store

import (
	"errors"
	"testing"

	"github.com/slzatz/vimango/internal/localdb"
)

// logged is how many entries the change log holds for a row.
func logged(t *testing.T, s *Store, kind Kind, id int) (n int) {
	t.Helper()
	if err := s.DB().QueryRow("SELECT count(*) FROM change_log WHERE tbl=? AND row_id=?;", string(kind), id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// longAgo sets a note's modified time to one long past, so that a test can
// tell whether a write moved it (the stamp is to the second).
func longAgo(t *testing.T, s *Store, id int) {
	t.Helper()
	if _, err := s.DB().Exec("UPDATE task SET modified='2020-01-01 00:00:00' WHERE id=?;", id); err != nil {
		t.Fatal(err)
	}
}

func modified(t *testing.T, s *Store, id int) (stamp string) {
	t.Helper()
	if err := s.DB().QueryRow("SELECT modified FROM task WHERE id=?;", id).Scan(&stamp); err != nil {
		t.Fatal(err)
	}
	return stamp
}

// takeBack undoes everything under a label the way --undo-change does: each
// entry, last first, put back if the row still holds what the change left.
func takeBack(t *testing.T, s *Store, label string) (undo string, errs []error) {
	t.Helper()
	changes, err := s.Changes(label)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		l, err := s.ChangeIf(undo, c.Column, c.ID, c.Was, c.Became)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		undo = l
	}
	return undo, errs
}

// A change keeps what it replaced, under a label of its own when it is given
// none, and moves modified so that a sync carries it. Taken back, the note
// is as it was; and the taking back is a change too, which can be taken back.
func TestChangeKeepsWhatItReplaced(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "the first text")
	longAgo(t, s, id)

	label, err := s.Change("", NoteText, id, "the second text")
	if err != nil || label == "" {
		t.Fatalf("Change = %q, %v; want a label", label, err)
	}
	if text, _ := s.Note(id); text != "the second text" {
		t.Errorf("the note is %q", text)
	}
	if got := modified(t, s, id); got == "2020-01-01 00:00:00" {
		t.Error("the change did not move modified, so no sync would carry it")
	}
	changes, err := s.Changes(label)
	if err != nil || len(changes) != 1 || changes[0].Column != NoteText || changes[0].ID != id ||
		changes[0].Was != "the first text" || changes[0].Became != "the second text" {
		t.Fatalf("Changes(%q) = %+v, %v", label, changes, err)
	}

	undo, errs := takeBack(t, s, label)
	if len(errs) != 0 || undo == "" || undo == label {
		t.Fatalf("taking it back: label %q, %v; want a label of its own", undo, errs)
	}
	if text, _ := s.Note(id); text != "the first text" {
		t.Errorf("taken back, the note is %q", text)
	}
	if _, errs := takeBack(t, s, undo); len(errs) != 0 {
		t.Fatal(errs)
	}
	if text, _ := s.Note(id); text != "the second text" {
		t.Errorf("taken back twice, the note is %q", text)
	}
}

// Everything done under one label is one thing to take back: a folder
// renamed, a note moved and retitled and rewritten twice. It comes back last
// change first, so the two writes of the one note unwind to the first text.
func TestChangesUnderOneLabelAreTakenBackTogether(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "the first text")
	folder, err := s.AddContainer(Folder, "plans", false)
	if err != nil {
		t.Fatal(err)
	}
	folderUUID, _ := s.ContainerUUID(Folder, "plans")
	const label = "one request"

	for _, step := range []struct {
		c     Column
		id    int
		value string
	}{
		{FolderTitle, folder, "projects"},
		{NoteFolder, id, folderUUID},
		{NoteTitle, id, "a better title"},
		{NoteText, id, "the second text"},
		{NoteText, id, "the third text"},
	} {
		if got, err := s.Change(label, step.c, step.id, step.value); err != nil || got != label {
			t.Fatalf("Change(%s of %d) = %q, %v", step.c, step.id, got, err)
		}
	}
	if folderNow, _ := s.FolderOf(id); folderNow != "projects" {
		t.Fatalf("the note is in %q", folderNow)
	}

	if _, errs := takeBack(t, s, label); len(errs) != 0 {
		t.Fatal(errs)
	}
	title, text, _ := s.TitleAndNote(id)
	folderNow, _ := s.FolderOf(id)
	if title != "a title" || text != "the first text" || folderNow != "none" {
		t.Errorf("taken back: title %q, text %q, folder %q", title, text, folderNow)
	}
	if c, err := s.Container(Folder, folder); err != nil || c.Title != "plans" {
		t.Errorf("taken back, the folder is %q, %v", c.Title, err)
	}
}

// Setting a value a row already holds is not a change: nothing to take
// back, and the row does not become one for the next sync.
func TestChangeToTheSameValueDoesNothing(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "the text")
	empty := add(t, s, "another", "")
	longAgo(t, s, id)
	longAgo(t, s, empty)

	for _, same := range []struct {
		c     Column
		id    int
		value string
	}{
		{NoteText, id, "the text"},
		{NoteText, empty, ""},
		{NoteTitle, id, "a title"},
		{NoteFolder, id, localdb.DefaultFolderUUID},
	} {
		if label, err := s.Change("a label", same.c, same.id, same.value); err != nil || label != "" {
			t.Errorf("Change(%s of %d, %q) = %q, %v; want no change", same.c, same.id, same.value, label, err)
		}
	}
	for _, note := range []int{id, empty} {
		if logged(t, s, Task, note) != 0 || modified(t, s, note) != "2020-01-01 00:00:00" {
			t.Errorf("note %d: %d entries, modified %s; want it untouched", note, logged(t, s, Task, note), modified(t, s, note))
		}
	}
}

// An empty note is NULL in the row, and in the record: emptied and taken
// back, a note comes back as it was, and the empty one comes back as NULL.
func TestChangeAndTheEmptyNote(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "some text")
	isNull := func() (null bool) {
		t.Helper()
		if err := s.DB().QueryRow("SELECT note IS NULL FROM task WHERE id=?;", id).Scan(&null); err != nil {
			t.Fatal(err)
		}
		return null
	}

	emptied, err := s.Change("", NoteText, id, "")
	if err != nil || emptied == "" || !isNull() {
		t.Fatalf("emptying the note: label %q, %v, NULL %v", emptied, err, isNull())
	}
	filled, errs := takeBack(t, s, emptied)
	if text, _ := s.Note(id); len(errs) != 0 || text != "some text" {
		t.Errorf("taken back, the note is %q, %v", text, errs)
	}
	if _, errs := takeBack(t, s, filled); len(errs) != 0 || !isNull() {
		t.Errorf("taken back again: %v, NULL %v; want the empty note back, as NULL", errs, isNull())
	}
}

// ChangeIf is for a row that still holds what its caller saw. One written in
// between -- an editor's :w, a sync -- is left alone, and nothing is
// recorded: that is what keeps a note read a while ago from being replaced
// over a save, and a change from being taken back over one.
func TestChangeIfRefusesARowWrittenSince(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "the first text")
	label, err := s.Change("", NoteText, id, "the second text")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(id, "typed in an editor"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ChangeIf("", NoteText, id, "a third text", "the second text"); !errors.Is(err, ErrChanged) {
		t.Errorf("ChangeIf over a note written since = %v; want ErrChanged", err)
	}
	if _, errs := takeBack(t, s, label); len(errs) != 1 || !errors.Is(errs[0], ErrChanged) {
		t.Errorf("taking back a change written over = %v; want ErrChanged", errs)
	}
	if text, _ := s.Note(id); text != "typed in an editor" {
		t.Errorf("the note is %q; want it left alone", text)
	}
	if n := logged(t, s, Task, id); n != 1 {
		t.Errorf("%d entries; want the one, a refusal adding none", n)
	}

	// what the caller saw is still there: the change goes through
	if l, err := s.ChangeIf("", NoteText, id, "a third text", "typed in an editor"); err != nil || l == "" {
		t.Errorf("ChangeIf over the text its caller read = %q, %v", l, err)
	}
	// and a row that already holds the value is no refusal, whatever was seen
	if l, err := s.ChangeIf("", NoteText, id, "a third text", "something else"); err != nil || l != "" {
		t.Errorf("ChangeIf to the value already there = %q, %v; want no change", l, err)
	}
}

func TestChangesThatCannotBeMade(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "text")
	if _, err := s.AddContainer(Folder, "plans", false); err != nil {
		t.Fatal(err)
	}
	projects, err := s.AddContainer(Folder, "projects", false)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Change("", NoteText, id+100, "text"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Change of no note = %v; want ErrNotFound", err)
	}
	if _, err := s.Changes("nothing under this"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Changes of a label nothing was done under = %v; want ErrNotFound", err)
	}
	if _, err := s.Change("", Column{}, id, "text"); err == nil {
		t.Error("Change of no column went through")
	}
	// two folders cannot have one title: the rename fails, and leaves no record
	if _, err := s.Change("", FolderTitle, projects, "plans"); err == nil {
		t.Error("a folder was renamed to the title of another")
	}
	if c, _ := s.Container(Folder, projects); c.Title != "projects" || logged(t, s, Folder, projects) != 0 {
		t.Errorf("after the failed rename: title %q, %d entries", c.Title, logged(t, s, Folder, projects))
	}
	if got, err := s.ContainerID(Folder, "projects"); err != nil || got != projects {
		t.Errorf("ContainerID = %d, %v; want %d", got, err, projects)
	}
	if _, err := s.ContainerID(Folder, "no such folder"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ContainerID of no folder = %v; want ErrNotFound", err)
	}
}

// A record written by a build that changes more than this one is not taken
// back in part.
func TestChangesOfAColumnThisBuildDoesNotKnow(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "text")
	if _, err := s.Change("a label", NoteTitle, id, "renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("INSERT INTO change_log (change, tbl, row_id, col, was, became) VALUES ('a label', 'task', ?, 'taskwarrior_uuid', NULL, 'abc');", id); err != nil {
		t.Fatal(err)
	}
	if changes, err := s.Changes("a label"); err == nil {
		t.Errorf("Changes = %+v; want an error", changes)
	}
}

// Entries older than changesKept days go when the next change is made,
// whichever row they were of.
func TestOldChangesArePruned(t *testing.T) {
	s := newStore(t)
	id, other := add(t, s, "a title", "one"), add(t, s, "another", "one")
	if _, err := s.Change("", NoteText, other, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change("", NoteText, id, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("UPDATE change_log SET written=datetime('now', '-31 days') WHERE row_id=?;", other); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Change("", NoteText, id, "three"); err != nil {
		t.Fatal(err)
	}
	if logged(t, s, Task, other) != 0 || logged(t, s, Task, id) != 2 {
		t.Errorf("entries: %d of the old note, %d of this one; want 0 and 2", logged(t, s, Task, other), logged(t, s, Task, id))
	}
}

// A flag is changed and taken back as any value is: On or Off, kept as the
// record keeps text, and a flag that is already so is no change.
func TestFlagsAreChangedAndTakenBack(t *testing.T) {
	s := newStore(t)
	id := add(t, s, "a title", "text")
	longAgo(t, s, id)
	const label = "flags"

	for _, c := range []Column{NoteStar, NoteArchived, NoteDeleted} {
		if got, err := s.Change(label, c, id, On); err != nil || got != label {
			t.Fatalf("Change(%s, On) = %q, %v", c, got, err)
		}
		if got, err := s.Change(label, c, id, On); err != nil || got != "" {
			t.Errorf("Change(%s, On) a second time = %q, %v; want no change", c, got, err)
		}
	}
	info, _ := s.Info(id)
	if !info.Star || !info.Archived || !info.Deleted || info.Modified == "2020-01-01 00:00:00" {
		t.Errorf("the note is %+v; want it starred, archived, deleted and its modified moved", info)
	}
	changes, err := s.Changes(label)
	if err != nil || len(changes) != 3 {
		t.Fatalf("Changes = %+v, %v; want three", changes, err)
	}
	for _, c := range changes {
		if c.Was != Off || c.Became != On || c.Made {
			t.Errorf("the entry for %s is %+v; want Off become On", c.Column, c)
		}
	}

	undo, errs := takeBack(t, s, label)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if info, _ := s.Info(id); info.Star || info.Archived || info.Deleted {
		t.Errorf("taken back, the note is %+v", info)
	}
	if _, errs := takeBack(t, s, undo); len(errs) != 0 {
		t.Fatal(errs)
	}
	if info, _ := s.Info(id); !info.Star || !info.Archived || !info.Deleted {
		t.Errorf("taken back twice, the note is %+v", info)
	}

	if _, err := s.Change("", NoteStar, id, "yes"); err == nil {
		t.Error("a flag was set to something that is neither On nor Off")
	}
	// a row whose flag is NULL, as a database older than the column's
	// default may hold, is one whose flag is off
	if _, err := s.DB().Exec("UPDATE task SET star=NULL WHERE id=?;", id); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Change("", NoteStar, id, Off); err != nil || got != "" {
		t.Errorf("Change(star, Off) of a NULL star = %q, %v; want no change", got, err)
	}
	if got, err := s.ChangeIf("", NoteStar, id, On, Off); err != nil || got == "" {
		t.Errorf("ChangeIf(star, On, was Off) of a NULL star = %q, %v; want a change", got, err)
	}
}

// A note that is made is on record as made, whatever it was made with, and
// taking that back deletes it: the row stays, for a sync to remove and for
// taking back the taking back.
func TestAMadeNoteIsTakenBackByDeletingIt(t *testing.T) {
	s := newStore(t)
	if _, err := s.AddContainer(Folder, "plans", false); err != nil {
		t.Fatal(err)
	}
	plans, err := s.Titled(Folder, "plans")
	if err != nil {
		t.Fatal(err)
	}

	id, label, err := s.AddNote("", "a new note", "with text", localdb.DefaultContextUUID, plans.UUID)
	if err != nil || label == "" {
		t.Fatalf("AddNote = %d, %q, %v", id, label, err)
	}
	if text, _ := s.Note(id); text != "with text" {
		t.Errorf("the note's text is %q", text)
	}
	if in, _ := s.FolderOf(id); in != "plans" {
		t.Errorf("the note is in %q", in)
	}
	if modified(t, s, id) == "" {
		t.Error("the note has no modified, so no sync would carry it")
	}
	empty, _, err := s.AddNote(label, "another", "", localdb.DefaultContextUUID, localdb.DefaultFolderUUID)
	if err != nil {
		t.Fatal(err)
	}
	var null bool
	if err := s.DB().QueryRow("SELECT note IS NULL FROM task WHERE id=?;", empty).Scan(&null); err != nil || !null {
		t.Errorf("a note made with no text holds NULL: %v, %v", null, err)
	}

	changes, err := s.Changes(label)
	if err != nil || len(changes) != 2 {
		t.Fatalf("Changes = %+v, %v; want the two notes", changes, err)
	}
	for _, c := range changes {
		if c.Column != NoteDeleted || !c.Made || c.Was != On || c.Became != Off {
			t.Errorf("the entry is %+v; want a note made", c)
		}
	}
	// what has been done to it since does not keep it
	if _, err := s.Change("", NoteText, id, "edited since"); err != nil {
		t.Fatal(err)
	}

	undo, errs := takeBack(t, s, label)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, n := range []int{id, empty} {
		if info, err := s.Info(n); err != nil || !info.Deleted {
			t.Errorf("taken back, note %d is %+v, %v; want it deleted and still a row", n, info, err)
		}
	}
	back, err := s.Changes(undo)
	if err != nil || len(back) != 2 || back[0].Made || back[0].Was != Off || back[0].Became != On {
		t.Fatalf("the undo is on record as %+v, %v; want two deletions", back, err)
	}
	if _, errs := takeBack(t, s, undo); len(errs) != 0 {
		t.Fatal(errs)
	}
	if info, _ := s.Info(id); info.Deleted {
		t.Error("taken back twice, the note is still deleted")
	}
	if text, _ := s.Note(id); text != "edited since" {
		t.Errorf("restored, the note's text is %q", text)
	}
}

// A container that is made is on record the same way. Titled finds one by
// its title, deleted or not, and NotesIn counts what is in it.
func TestAMadeContainer(t *testing.T) {
	s := newStore(t)
	id, label, err := s.AddContainerAs("", Folder, "trips")
	if err != nil || label == "" {
		t.Fatalf("AddContainerAs = %d, %q, %v", id, label, err)
	}
	trips, err := s.Titled(Folder, "trips")
	if err != nil || trips.ID != id || trips.UUID == "" || trips.Deleted {
		t.Fatalf("Titled = %+v, %v", trips, err)
	}
	if _, _, err := s.AddContainerAs("", Folder, "trips"); err == nil {
		t.Error("a second folder was made with the title of the first")
	}
	if _, err := s.Titled(Context, "trips"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Titled for a context nobody made: %v", err)
	}
	if _, _, err := s.AddContainerAs("", Task, "a note"); err == nil {
		t.Error("a note was made as a container")
	}

	note, _, err := s.AddNote("", "in it", "", localdb.DefaultContextUUID, trips.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.NotesIn(Folder, id); err != nil || n != 1 {
		t.Errorf("NotesIn = %d, %v; want 1", n, err)
	}
	if _, err := s.Change("", NoteDeleted, note, On); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.NotesIn(Folder, id); n != 0 {
		t.Errorf("NotesIn = %d with its one note deleted", n)
	}

	changes, err := s.Changes(label)
	if err != nil || len(changes) != 1 || changes[0].Column != FolderDeleted || !changes[0].Made {
		t.Fatalf("Changes = %+v, %v; want a folder made", changes, err)
	}
	if _, errs := takeBack(t, s, label); len(errs) != 0 {
		t.Fatal(errs)
	}
	if trips, err := s.Titled(Folder, "trips"); err != nil || !trips.Deleted {
		t.Errorf("taken back, the folder is %+v, %v; want it deleted and still a row", trips, err)
	}
}

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/store"
	"github.com/slzatz/vimango/vim"
)

// unsavedRows is the titles of the rows the organizer holds as not yet saved.
func unsavedRows(o *Organizer) string {
	var rows []string
	for _, r := range o.rows {
		if r.dirty {
			rows = append(rows, r.title)
		}
	}
	return strings.Join(rows, " ")
}

// A row is saved when the database has taken its title, and not before. Enter
// used to call the row saved whatever the save had answered, and the answer
// itself was wrong where the note was gone: an UPDATE that matches no row is
// a success to SQLite. The row looked saved, the title was nowhere, and :q
// had nothing to warn of.
func TestATitleThatWasNotSavedIsStillToBeSaved(t *testing.T) {
	// a note deleted underneath (a sync, another window), by each way a title is saved
	for name, keys := range map[string]string{
		"Enter in NORMAL": "x\r",
		"Enter in INSERT": "iZ\r",
		":w":              "x:w\r",
	} {
		o, ids := newDBOrganizer(t, "alpha", "bravo")
		if _, err := o.Store.DB().Exec("DELETE FROM task WHERE id=?;", ids[0]); err != nil {
			t.Fatal(err)
		}
		out := o.typeKeys(t, keys)
		if !o.rows[0].dirty {
			t.Errorf("%s: the row of a note that is gone was called saved", name)
		}
		if !strings.Contains(out, "ot saved") {
			t.Errorf("%s: nothing said the title was not saved: %q", name, out)
		}
		if o.mode != NORMAL && o.mode != NORMAL_BUSY { // (busy: what vim calls NORMAL just after a command)
			t.Errorf("%s: the mode is %v", name, o.mode)
		}
		// and :q still has something to warn of
		o.ex(t, "q")
		if !app.Run {
			t.Errorf("%s: :q ended the organizer with a title not saved", name)
		}
		vim.SendKey("<esc>")
	}

	// a context renamed to a title another has: refused by the database, and
	// saved once the title is one that is free
	o, _ := newDBOrganizer(t, "alpha")
	if _, err := o.Store.AddContainer(store.Context, "work", false); err != nil {
		t.Fatal(err)
	}
	contexts := func() string {
		t.Helper()
		titles, err := o.Store.ContainerTitles(store.Context)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(titles)
		return strings.Join(titles, " ")
	}
	o.ex(t, "contexts")
	out := o.typeKeys(t, "jccnone\r") // the row of "work"
	if got := contexts(); got != "none work" || unsavedRows(o) != "none" {
		t.Errorf("after renaming work to none the contexts are %q, and to be saved %q", got, unsavedRows(o))
	}
	if !strings.Contains(out, "in use") {
		t.Errorf("the refused rename did not say why: %q", out)
	}
	o.typeKeys(t, "ccplay\r")
	if got := contexts(); got != "none play" || unsavedRows(o) != "" {
		t.Errorf("after renaming it play the contexts are %q, and to be saved %q", got, unsavedRows(o))
	}

	// a new note the database would not take keeps its row as it was: new
	o, _ = newDBOrganizer(t, "alpha")
	o.ex(t, "new")
	o.typeKeys(t, "fresh")
	o.Store.Close()
	out = o.typeKeys(t, "\r")
	if o.rows[0].id != -1 || !o.rows[0].dirty || o.rows[0].title != "fresh" || !strings.Contains(out, "ot saved") {
		t.Errorf("the new row is %+v after a save that failed; said %q", o.rows[0], out)
	}
}

// :w saves every row that is to be saved and says which it could not; in a
// list of contexts or folders too, where it used to do nothing and say
// nothing.
func TestWriteSavesWhatItCanAndSaysTheRest(t *testing.T) {
	o, ids := newDBOrganizer(t, "alpha", "bravo", "charlie")
	if _, err := o.Store.DB().Exec("DELETE FROM task WHERE id=?;", ids[1]); err != nil {
		t.Fatal(err)
	}
	o.typeKeys(t, "g~G")
	out := o.ex(t, "w")
	if got := unsavedRows(o); got != "BRAVO" {
		t.Errorf("after :w the rows still to be saved are %q, want the one whose note is gone", got)
	}
	for _, id := range []int{ids[0], ids[2]} {
		if title, err := o.Store.Title(id); err != nil || title != strings.ToUpper(title) {
			t.Errorf("note %d is titled %q (%v)", id, title, err)
		}
	}
	if !strings.Contains(out, "1 not saved") {
		t.Errorf(":w did not say a row was not saved: %q", out)
	}

	o, _ = newDBOrganizer(t, "alpha")
	workID, err := o.Store.AddContainer(store.Context, "work", false)
	if err != nil {
		t.Fatal(err)
	}
	o.ex(t, "contexts")
	o.typeKeys(t, "jccoffice\x1b")
	o.ex(t, "w")
	if c, err := o.Store.Container(store.Context, workID); err != nil || c.Title != "office" || unsavedRows(o) != "" {
		t.Errorf("after :w in the list of contexts the context is %q (%v); to be saved %q", c.Title, err, unsavedRows(o))
	}
}

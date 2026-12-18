package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/store"
	"github.com/slzatz/vimango/vim"
)

// In a list of contexts or folders the current row is a container and its id
// is the container's. Notes and containers each count from 1, so what was
// meant for a note found the note that had the container's number: Ctrl-X on
// the first context archived note 1, and ":set folder" moved it. Nothing meant
// for a note may touch one from there.
func TestNoteActionsDoNothingInAContainerView(t *testing.T) {
	o, ids := newDBOrganizer(t, "alpha", "bravo")
	for kind, title := range map[store.Kind]string{store.Context: "work", store.Folder: "plans"} {
		if _, err := o.Store.AddContainer(kind, title, false); err != nil {
			t.Fatal(err)
		}
	}
	notes := func() string {
		t.Helper()
		var parts []string
		for _, id := range ids {
			info, err := o.Store.Info(id)
			if err != nil {
				t.Fatal(err)
			}
			parts = append(parts, fmt.Sprintf("%s in %s/%s archived=%t deleted=%t star=%t",
				info.Title, o.contextOf(id), o.folderOf(id), info.Archived, info.Deleted, info.Star))
		}
		return strings.Join(parts, "; ")
	}
	key := func(c int) string {
		return captureStdout(t, func() { o.organizerProcessKey(c) })
	}
	// the picker's list is by title: 2 is "work" among the contexts and
	// "plans" among the folders
	pick := func(open func() string) func() string {
		return func() string {
			out := open()
			if o.mode == CONTAINER {
				out += key('2') + key('\r')
			}
			return out
		}
	}
	actions := []struct {
		name string
		do   func() string
	}{
		{"Ctrl-X", func() string { return key(ctrlKey('x')) }},
		{":set context work", func() string { return o.ex(t, "set context work") }},
		{":set folder plans", func() string { return o.ex(t, "set folder plans") }},
		{"Ctrl-C, 2, Enter", pick(func() string { return key(ctrlKey('c')) })},
		{"Ctrl-F, 2, Enter", pick(func() string { return key(ctrlKey('f')) })},
		{":newc, 2, Enter", pick(func() string { return o.ex(t, "newc") })},
		{":newf, 2, Enter", pick(func() string { return o.ex(t, "newf") })},
		{"m", func() string { return key('m') }},
		{":e", func() string { return o.ex(t, "e") }},
		{":copy", func() string { return o.ex(t, "copy") }},
		{":convertgdrive", func() string { return o.ex(t, "convertgdrive") }},
		{":refreshimageinfo", func() string { return o.ex(t, "refreshimageinfo") }},
	}

	before := notes()
	for list, view := range map[string]View{"contexts": CONTEXT, "folders": FOLDER} {
		o.ex(t, list)
		for r := range o.rows {
			o.fr = r
			vim.SetCursorPosition(r+1, 0)
			if !slices.Contains(ids, o.rows[r].id) {
				t.Fatalf("the premise of this test is wrong: no note has the id of the %s %q (%d)", view, o.rows[r].title, o.rows[r].id)
			}
			for _, action := range actions {
				out := action.do()
				if got := notes(); got != before {
					t.Fatalf("%s on the %s %q changed a note:\n was %s\n now %s", action.name, view, o.rows[r].title, before, got)
				}
				if !strings.Contains(out, "cannot") {
					t.Errorf("%s on the %s %q did not say why nothing happened: %q", action.name, view, o.rows[r].title, out)
				}
				if o.view != view || o.mode != NORMAL || o.fr != r || len(o.marked_entries) != 0 || o.Session.editor != nil {
					t.Errorf("%s on the %s %q left view %v, mode %v, row %d, %d marks, editor %v",
						action.name, view, o.rows[r].title, o.view, o.mode, o.fr, len(o.marked_entries), o.Session.editor)
				}
			}
		}
	}

	// and in the list of notes each of them still works
	o.ex(t, "recent")
	row := slices.IndexFunc(o.rows, func(r Row) bool { return r.title == "alpha" })
	o.fr = row
	vim.SetCursorPosition(row+1, 0)
	key(ctrlKey('x'))
	o.ex(t, "set context work")
	key(ctrlKey('f'))
	key('2')
	key('\r')
	if got, want := notes(), "alpha in work/plans archived=true deleted=false star=false; bravo in none/none archived=false deleted=false star=false"; got != want {
		t.Errorf("in the list of notes:\n got  %s\n want %s", got, want)
	}
}

// A mark is on a note of the list it was made in. The list of contexts used
// to keep the marks, and drew the context with a marked note's number as
// marked.
func TestMarksDoNotFollowIntoAContainerView(t *testing.T) {
	o, ids := newDBOrganizer(t, "alpha", "bravo")
	captureStdout(t, func() { o.organizerProcessKey('m') })
	if _, marked := o.marked_entries[ids[0]]; !marked {
		t.Fatal("the premise of this test is wrong: m did not mark the note")
	}
	for _, list := range []string{"contexts", "folders"} {
		o.marked_entries[ids[0]] = struct{}{}
		o.ex(t, list)
		if len(o.marked_entries) != 0 {
			t.Errorf(":%s kept the marks %v", list, o.marked_entries)
		}
	}
}

// The right pane of a container view is the container's details. The commands
// that draw the note again (the image ones) rendered the note that had the
// container's number, to erase the pane and then drop the result.
func TestContainerViewDrawsNoNote(t *testing.T) {
	o, _ := newDBOrganizer(t, "alpha")
	o.ex(t, "contexts")
	for _, cmd := range []string{"toggleimages", "showimageinfo", "toggleimages", "showimageinfo"} {
		o.note = nil
		out := o.ex(t, cmd)
		if o.note != nil || strings.Contains(out, "text of alpha") {
			t.Errorf(":%s in the list of contexts drew a note: %q", cmd, o.note)
		}
	}
}

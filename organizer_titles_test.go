package main

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// typeKeys gives the organizer keys as typed; "<DEL>" is the Delete key.
func (o *Organizer) typeKeys(t *testing.T, keys string) string {
	t.Helper()
	return captureStdout(t, func() {
		for keys != "" {
			if rest, found := strings.CutPrefix(keys, "<DEL>"); found {
				o.organizerProcessKey(DEL_KEY)
				keys = rest
				continue
			}
			o.organizerProcessKey(int(keys[0]))
			keys = keys[1:]
		}
	})
}

// titlesIn is the titles the database holds for the notes, in the order given.
func titlesIn(t *testing.T, o *Organizer, ids []int) string {
	t.Helper()
	var titles []string
	for _, id := range ids {
		info, err := o.Store.Info(id)
		if err != nil {
			t.Fatal(err)
		}
		titles = append(titles, info.Title)
	}
	return strings.Join(titles, " ")
}

// The titles are lines of a vim buffer, and vim will delete a line, put one
// in, split one and join two. The rows are notes, and stay: after dd the row
// used to take the next note's title, and Enter saved that over its own; a
// line put in under the last row was a row that is not there, and the next
// thing to look at it took the organizer down. A key that adds or takes away
// a line is taken back, whatever key it is.
func TestTitleListKeepsItsLines(t *testing.T) {
	for _, keys := range []string{
		"dd", "jdd", "Gdd", "dj", "dG", "jdk", "cj", // a line less
		"yyp", "yyP", "Gyyp", "jyyp", "r\r", "yyvp", // a line more
		"ddjp", "ddP", // each key of the pair
		"jI\x7f", "jI\x08", "A<DEL>", "jA<DEL>", // in an insert: the line end deleted
	} {
		o, ids := newDBOrganizer(t, "alpha", "bravo", "charlie")
		row := strings.Count(keys[:1], "j") + 2*strings.Count(keys[:1], "G") // where the cursor is when the line count changes
		out := o.typeKeys(t, keys)

		if got := strings.Join(o.listed(t), " "); got != "alpha bravo charlie" {
			t.Errorf("%q left the rows %q", keys, got)
		}
		if !strings.Contains(out, "one line each") {
			t.Errorf("%q did not say what was undone: %q", keys, out)
		}
		for i, r := range o.rows {
			if r.dirty {
				t.Errorf("%q left row %d (%q) to be saved", keys, i, r.title)
			}
		}
		inserting := strings.ContainsAny(keys, "IA")
		// (vim calls NORMAL "busy" for as long as a command's key is the last it had)
		vimMode := vim.GetCurrentMode()
		if inserting && (o.mode != INSERT || vimMode != vim.ModeInsert) ||
			!inserting && (o.mode != NORMAL || vimMode != vim.ModeNormal && vimMode != vim.ModeNormalBusy) {
			t.Errorf("%q left the organizer in %v and vim in mode %d", keys, o.mode, vimMode)
		}
		if !strings.HasPrefix(keys, "dd") { // (dd undone leaves the cursor where it was, and the pair's second key moves it)
			if pos := vim.GetCursorPosition(); o.fr != row || pos[0] != row+1 {
				t.Errorf("%q left the cursor on row %d (vim's line %d), want row %d", keys, o.fr, pos[0], row)
			}
		}

		// and the title is still the row's own to edit and save
		if inserting {
			o.typeKeys(t, "Z\r")
		} else {
			o.typeKeys(t, "\x1bxiZ\r")
		}
		want := map[int]string{0: "Zlpha bravo charlie", 1: "alpha Zravo charlie", 2: "alpha bravo Zharlie"}
		switch keys {
		case "jI\x7f", "jI\x08":
			want[1] = "alpha Zbravo charlie"
		case "A<DEL>":
			want[0] = "alphaZ bravo charlie"
		case "jA<DEL>":
			want[1] = "alpha bravoZ charlie"
		}
		if got := titlesIn(t, o, ids); got != want[o.fr] {
			t.Errorf("after %q and an edit of row %d the database holds %q, want %q", keys, o.fr, got, want[o.fr])
		}
		vim.SendKey("<esc>")
	}
}

// What a row holds is read back from vim's buffer after every key, so a key
// that changes more than the line under the cursor, or another line, leaves
// rows that say so.
func TestRowsFollowVimsBuffer(t *testing.T) {
	unsaved := func(o *Organizer) string {
		var rows []string
		for _, r := range o.rows {
			if r.dirty {
				rows = append(rows, r.title)
			}
		}
		return strings.Join(rows, " ")
	}

	// every line an operator changed
	o, ids := newDBOrganizer(t, "alpha", "bravo", "charlie")
	o.typeKeys(t, "g~G")
	if got := strings.Join(o.listed(t), " "); got != "ALPHA BRAVO CHARLIE" || unsaved(o) != got {
		t.Errorf("after g~G the rows are %q, and to be saved %q", got, unsaved(o))
	}
	o.ex(t, "w")
	if got := titlesIn(t, o, ids); got != "ALPHA BRAVO CHARLIE" || unsaved(o) != "" {
		t.Errorf("after g~G and :w the database holds %q; still to be saved %q", got, unsaved(o))
	}

	// a change made in VISUAL: it was never marked, so neither Enter nor :w saved it
	o, ids = newDBOrganizer(t, "alpha", "bravo", "charlie")
	o.typeKeys(t, "jvld")
	if got := strings.Join(o.listed(t), " "); got != "alpha avo charlie" || unsaved(o) != "avo" {
		t.Errorf("after vld the rows are %q, and to be saved %q", got, unsaved(o))
	}
	o.typeKeys(t, "\r")
	if got := titlesIn(t, o, ids); got != "alpha avo charlie" {
		t.Errorf("after vld and Enter the database holds %q", got)
	}

	// an undo goes to the row whose title it changes
	o, _ = newDBOrganizer(t, "alpha", "bravo", "charlie")
	o.typeKeys(t, "ix\x1bjju")
	if got := strings.Join(o.listed(t), " "); got != "alpha bravo charlie" || o.fr != 0 || vim.GetCursorPosition()[0] != 1 {
		t.Errorf("after ix<esc>jju the rows are %q and the cursor is on row %d (vim's line %d)", got, o.fr, vim.GetCursorPosition()[0])
	}

	// an insert with a count is carried out by the <esc>
	o, _ = newDBOrganizer(t, "alpha", "bravo", "charlie")
	o.typeKeys(t, "3ix\x1b")
	if got := strings.Join(o.listed(t), " "); got != "xxxalpha bravo charlie" || unsaved(o) != "xxxalpha" {
		t.Errorf("after 3ix<esc> the rows are %q, and to be saved %q", got, unsaved(o))
	}
}

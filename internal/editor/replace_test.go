package editor

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// Replace mode -- "R", and "gR", which types over screen columns -- is an
// insert of another kind, to the editor as to vim: the message line says
// which, and everything that asks whether an insert is going on is told yes.
// Until 2026-12-17 the editor's mode for both was OTHER and the line said
// nothing. What the line is expected to say is what vim 9.1's said.

func TestReplaceModeIsSaid(t *testing.T) {
	for _, tc := range []struct {
		keys, want string
		kind       vim.Mode
	}{
		{"R", "-- REPLACE --", vim.ModeReplace},
		{"gR", "-- VREPLACE --", vim.ModeVReplace},
		{"i", "-- INSERT --", vim.ModeInsert},
		// one kind of insert after another
		{"Rx\x1bi", "-- INSERT --", vim.ModeInsert},
		{"ix\x1bR", "-- REPLACE --", vim.ModeReplace},
		{"Rx\x1bgR", "-- VREPLACE --", vim.ModeVReplace},
		// back from the one command CTRL-O lets through
		{"R\x0fl", "-- REPLACE --", vim.ModeReplace},
		{"gR\x0fl", "-- VREPLACE --", vim.ModeVReplace},
		// an <esc> that ends something else: a CTRL-R waiting for its
		// register, the expression typed for one
		{"R\x12\x1b", "-- REPLACE --", vim.ModeReplace},
		{"R\x12=1+1\x1b", "-- REPLACE --", vim.ModeReplace},
	} {
		e := visualTestEditor(t)
		out := captureStdout(t, func() { e.sendKeys(tc.keys) })
		got, written := lastMessageIn(out, e)
		if !written || got != tc.want {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		if !strings.Contains(out, "\x1b[1m"+tc.want+"\x1b[0m") {
			t.Errorf("%q: %q is not written bold", tc.keys, tc.want)
		}
		if e.mode != INSERT || e.imode != tc.kind || vim.GetCurrentMode() != tc.kind {
			t.Errorf("%q: the editor is in %v (kind %d), vim in %d; want INSERT, and %d for both", tc.keys, e.mode, e.imode, vim.GetCurrentMode(), tc.kind)
		}
		// a redraw says it again: a resize clears the screen
		if got, written := messageLineOf(t, e); !written || got != tc.want {
			t.Errorf("a redraw after %q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		captureStdout(t, func() { e.ProcessKey(esc) })
	}
}

// Said when it starts, not for each key typed over the text; and gone when
// the <esc> ends it.
func TestReplaceModeIsSaidOnce(t *testing.T) {
	for _, start := range []string{"R", "gR"} {
		e := visualTestEditor(t)
		captureStdout(t, func() { e.sendKeys(start) })
		for _, keys := range []string{"x", "y", "\x7f", " ", "z"} {
			if got, written := messageAfter(t, e, keys); written {
				t.Errorf("%q after %s wrote %q on the message line", keys, start, got)
			}
		}
		got, written := lastMessageIn(captureStdout(t, func() { e.ProcessKey(esc) }), e)
		if !written || got != "" || e.mode != NORMAL {
			t.Errorf("<esc> after %s left %q on the message line (written: %v), in %v", start, got, written, e.mode)
		}
		assertLines(t, e, "x zha bravo", "charlie delta", "echo foxtrot", "golf hotel")
	}
}

// A mapping ends Replace as it ends an insert, the message goes with it, and
// the key vim holds meanwhile is drawn at the cursor.
func TestReplaceModeEndedByAMapping(t *testing.T) {
	e := newMappingEditor(t, "alpha", "inoremap jk <Esc>")
	captureStdout(t, func() { e.sendKeys("Rx") })

	out := captureStdout(t, func() { e.DrawAfterKey(e.ProcessKey('j'), 'j') })
	if !e.heldKeyShown || !strings.HasSuffix(out, "j") {
		t.Errorf("held j not drawn in Replace: shown=%v, output ends %q", e.heldKeyShown, out[max(0, len(out)-12):])
	}
	got, written := messageAfter(t, e, "k")
	if !written || got != "" {
		t.Errorf("jk left %q on the message line (written: %v), want it cleared", got, written)
	}
	if e.mode != NORMAL || vim.InputPending() != 0 {
		t.Errorf("after jk: mode %v, %d bytes held", e.mode, vim.InputPending())
	}
	assertLines(t, e, "xlpha")
}

// The word being typed over is not marked as misspelled until Replace ends,
// as in an insert.
func TestReplaceLeavesTheWordAtTheCursorUnmarked(t *testing.T) {
	e := newSpellEditor(t, "Hello wrold here.")
	vim.SetCursorPosition(1, 8)
	marked := func() bool {
		var b strings.Builder
		e.drawSpellErrors(&b)
		return strings.Contains(b.String(), "wrold")
	}
	captureStdout(t, func() { e.sendKeys("l") })
	if !marked() {
		t.Fatal("the misspelled word is not marked in NORMAL")
	}
	captureStdout(t, func() { e.sendKeys("R") })
	if marked() {
		t.Error("the word under the cursor is marked while it is typed over")
	}
	var redraw bool
	captureStdout(t, func() { redraw = e.ProcessKey(esc) })
	if !redraw || !marked() {
		t.Errorf("after <esc>: redraw %v, marked %v; want the word marked again", redraw, marked())
	}
}

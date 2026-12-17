package editor

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// Select mode is a selection that what is typed replaces. vim gets there by
// CTRL-G in VISUAL, and so does libvim ("gh" and "gH", vim's other ways in,
// do nothing in libvim). To the editor it is VISUAL of another kind: the
// selection is drawn, and the message line says SELECT where it says VISUAL.
// Until 2026-12-17 the editor's mode for it was OTHER: the selection went
// from the screen and the line said nothing. What is expected is what vim
// 9.1 showed and did.

func TestSelectModeIsSaid(t *testing.T) {
	for _, tc := range []struct {
		keys, want string
		selecting  bool
	}{
		{"v\x07", "-- SELECT --", true},
		{"V\x07", "-- SELECT LINE --", true},
		{"\x16\x07", "-- SELECT BLOCK --", true},
		{"vej\x07", "-- SELECT --", true},
		// and back, by the same key
		{"ve\x07\x07", "-- VISUAL --", false},
		{"V\x07\x07", "-- VISUAL LINE --", false},
		// in the one command CTRL-O lets through in an insert
		{"i\x0fve\x07", "-- (insert) SELECT --", true},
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
		wantMode := vim.ModeVisual
		if tc.selecting {
			wantMode = vim.ModeSelect
		}
		if e.mode != VISUAL || e.selecting != tc.selecting || vim.GetCurrentMode() != wantMode {
			t.Errorf("%q: the editor is in %v (selecting %v), vim in %d; want VISUAL, %v and %d", tc.keys, e.mode, e.selecting, vim.GetCurrentMode(), tc.selecting, wantMode)
		}
		// a redraw says it again: a resize clears the screen
		if got, written := messageLineOf(t, e); !written || got != tc.want {
			t.Errorf("a redraw after %q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		for i := 0; i < 3; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
	}
}

// The selection is on the screen in Select mode as it was in VISUAL: the
// key that changes the mode changes nothing else that is drawn.
func TestSelectionIsDrawnInSelectMode(t *testing.T) {
	for _, keys := range []string{"vej", "Vj", "\x16jll"} {
		e := visualTestEditor(t)
		captureStdout(t, func() { e.sendKeys(keys) })
		visual := captureStdout(t, e.drawText)
		if !strings.Contains(visual, shadedStyle) {
			t.Fatalf("%q: no selection is drawn in VISUAL", keys)
		}
		var redraw bool
		captureStdout(t, func() { redraw = e.ProcessKey('\x07') })
		if !e.selecting {
			t.Fatalf("%q, CTRL-G: not in Select mode", keys)
		}
		if selected := captureStdout(t, e.drawText); selected != visual || !redraw {
			t.Errorf("%q, CTRL-G: the text is drawn otherwise than in VISUAL (redraw asked: %v)", keys, redraw)
		}
		for i := 0; i < 3; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
	}
}

// What is typed replaces the selection and is the start of an insert; a
// backspace deletes it; <esc> leaves it alone. The message goes with the
// selection each time.
func TestSelectModeEnds(t *testing.T) {
	for _, tc := range []struct {
		keys, message string
		mode          Mode
		rows          []string
	}{
		{"ve\x07X", "-- INSERT --", INSERT, []string{"X bravo", "charlie delta"}},
		{"ve\x07Xy", "-- INSERT --", INSERT, []string{"Xy bravo", "charlie delta"}},
		{"ve\x07:", "-- INSERT --", INSERT, []string{": bravo", "charlie delta"}},
		{"Vj\x07X", "-- INSERT --", INSERT, []string{"Xecho foxtrot", "golf hotel"}},
		{"\x16jl\x07X", "-- INSERT --", INSERT, []string{"Xpha bravo", "arlie delta"}},
		{"i\x0fve\x07X", "-- INSERT --", INSERT, []string{"X bravo", "charlie delta"}},
		{"ve\x07\x7f", "", NORMAL, []string{" bravo", "charlie delta"}},
		{"ve\x07\x1b", "", NORMAL, []string{"alpha bravo", "charlie delta"}},
	} {
		e := visualTestEditor(t)
		got, written := messageAfter(t, e, tc.keys)
		if !written || got != tc.message {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.message)
		}
		if e.mode != tc.mode {
			t.Errorf("%q: the editor is in %v, want %v", tc.keys, e.mode, tc.mode)
		}
		if rows := e.vbuf.Lines(); len(rows) < 2 || rows[0] != tc.rows[0] || rows[1] != tc.rows[1] {
			t.Errorf("%q left %q, want it to start %q", tc.keys, rows, tc.rows)
		}
		for i := 0; i < 3; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
	}
}

// A paste replaces the selection, as it does in VISUAL, and is not typed
// over it a character at a time.
func TestPasteOverTheSelectionInSelectMode(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("ve\x07") })
	got, written := lastMessageIn(captureStdout(t, func() { e.PasteText("one\ntwo") }), e)
	if !written || got != "" || e.mode != NORMAL {
		t.Errorf("a paste in Select mode left %q on the message line (written: %v), in %v", got, written, e.mode)
	}
	assertLines(t, e, "one", "two bravo", "charlie delta", "echo foxtrot", "golf hotel")
}

package editor

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// The message line says which mode the editor is in where vim's does: in an
// insert, and in VISUAL, by the kind of selection. Until 2026-12-17 it said
// so for INSERT alone. What is expected here is what vim 9.1 showed on its
// last line for the same keys, with 'showmode' on, which is its default.

// messageAfter types keys and returns what that left on the message line,
// and whether the line was written at all.
func messageAfter(t *testing.T, e *Editor, keys string) (text string, written bool) {
	t.Helper()
	return lastMessageIn(captureStdout(t, func() { e.sendKeys(keys) }), e)
}

func visualTestEditor(t *testing.T) *Editor {
	return newTestEditor(t, "alpha bravo", "charlie delta", "echo foxtrot", "golf hotel")
}

func TestVisualModeIsSaid(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"v", "-- VISUAL --"},
		{"V", "-- VISUAL LINE --"},
		{"\x16", "-- VISUAL BLOCK --"},
		// one kind of selection made another
		{"vV", "-- VISUAL LINE --"},
		{"v\x16", "-- VISUAL BLOCK --"},
		{"Vv", "-- VISUAL --"},
		{"\x16V", "-- VISUAL LINE --"},
		// the selection there was last
		{"vl\x1bgv", "-- VISUAL --"},
		{"Vj\x1bgv", "-- VISUAL LINE --"},
		// a search typed in VISUAL comes back to it, found or given up
		{"v/delta\r", "-- VISUAL --"},
		{"v/del\x1b", "-- VISUAL --"},
		// an <esc> that ends something else: a register half named
		{"v\"\x1b", "-- VISUAL --"},
	} {
		e := visualTestEditor(t)
		out := captureStdout(t, func() { e.sendKeys(tc.keys) })
		got, written := lastMessageIn(out, e)
		if !written || got != tc.want {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		if !strings.Contains(out, "\x1b[1m"+tc.want+"\x1b[0m") {
			t.Errorf("%q: %q is not written bold, as -- INSERT -- is", tc.keys, tc.want)
		}
		if e.mode != VISUAL || vim.GetCurrentMode() != vim.ModeVisual {
			t.Errorf("%q: the editor is in %v", tc.keys, e.mode)
		}
	}
}

// The mode is said when it starts, and not again for each key typed in it.
func TestVisualModeIsSaidOnce(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("v") })
	for _, keys := range []string{"l", "j", "w", "o", "iw", "3", "l", "\"", "a"} {
		if got, written := messageAfter(t, e, keys); written {
			t.Errorf("%q in VISUAL wrote %q on the message line", keys, got)
		}
	}
}

// When the selection ends, so does the message, whichever key ended it; and
// what the key went on to is on the line in its place.
func TestVisualModeMessageEndsWithTheSelection(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"v\x1b", ""},
		{"vv", ""},
		{"VV", ""},
		{"vly", ""},
		{"vld", ""},
		{"Vj>", ""},
		{"V2jy", "3 lines yanked"},
		{"V2jd", "3 fewer lines"},
		{"vlc", "-- INSERT --"},
		{"\x16jIx", "-- INSERT --"},
		{"\x16j$A", "-- INSERT --"},
		{"vl:", ":'<,'>"},
		{"vl:\x1b", ""},
	} {
		e := visualTestEditor(t)
		got, written := messageAfter(t, e, tc.keys)
		if !written || got != tc.want {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		if e.mode == VISUAL {
			t.Errorf("%q: the editor is still in VISUAL", tc.keys)
		}
		for i := 0; i < 3 && e.mode != NORMAL; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
	}
}

// What vim says about a key typed in VISUAL replaces the mode on the line,
// and stays there while the selection is moved: vim does not say the mode
// again until something clears the line.
func TestVimsMessageReplacesTheVisualMode(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"v/nowhere\r", "E486: Pattern not found: nowhere"},
		{"v'z", "E20: Mark not set"},
		{"vj/alpha\r", "search hit BOTTOM, continuing at TOP"},
	} {
		e := visualTestEditor(t)
		if got, _ := messageAfter(t, e, tc.keys); got != tc.want {
			t.Errorf("%q left %q on the message line, want %q", tc.keys, got, tc.want)
		}
		if e.mode != VISUAL {
			t.Fatalf("%q: the editor is in %v", tc.keys, e.mode)
		}
		if got, written := messageAfter(t, e, "l"); written {
			t.Errorf("after %q, l wrote %q on the message line", tc.keys, got)
		}
		// an <esc> that ends nothing but a count clears it, and the mode
		// is said again
		if got, _ := messageAfter(t, e, "2\x1b"); e.mode == VISUAL && got != "-- VISUAL --" {
			t.Errorf("after %q, 2<esc> left %q on the message line", tc.keys, got)
		}
	}
}

// A paste over the selection ends it, and no key did.
func TestPasteOverTheSelectionEndsTheMessage(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("vl") })
	got, written := lastMessageIn(captureStdout(t, func() { e.PasteText("x") }), e)
	if !written || got != "" || e.mode != NORMAL {
		t.Errorf("a paste in VISUAL left %q on the message line (written: %v), in %v", got, written, e.mode)
	}
	assertLines(t, e, "xpha bravo", "charlie delta", "echo foxtrot", "golf hotel")
}

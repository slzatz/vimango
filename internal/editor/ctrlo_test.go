package editor

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// CTRL-O in an insert lets one NORMAL command through, and for as long as
// that command lasts vim's message line says which insert is waiting:
// "-- (insert) --", "-- (replace) --", "-- (vreplace) --", and the kind of
// selection after it if one is made. Until 2026-12-17 the line was empty
// until the command was done. What is expected is what vim 9.1's line said.

func TestInsertWaitingIsSaid(t *testing.T) {
	for _, tc := range []struct {
		keys, want string
		mode       Mode
	}{
		{"i\x0f", "-- (insert) --", NORMAL},
		{"A\x0f", "-- (insert) --", NORMAL},
		{"R\x0f", "-- (replace) --", NORMAL},
		{"gR\x0f", "-- (vreplace) --", NORMAL},
		// a selection made with the one command
		{"i\x0fv", "-- (insert) VISUAL --", VISUAL},
		{"i\x0fV", "-- (insert) VISUAL LINE --", VISUAL},
		{"i\x0f\x16", "-- (insert) VISUAL BLOCK --", VISUAL},
		{"i\x0fvV", "-- (insert) VISUAL LINE --", VISUAL},
		{"R\x0fv", "-- (replace) VISUAL --", VISUAL},
		{"gR\x0fV", "-- (vreplace) VISUAL LINE --", VISUAL},
		{"i\x0fv/delta\r", "-- (insert) VISUAL --", VISUAL},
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
		if e.mode != tc.mode {
			t.Errorf("%q: the editor is in %v, want %v", tc.keys, e.mode, tc.mode)
		}
		// a redraw says it again: a resize clears the screen
		if got, written := messageLineOf(t, e); !written || got != tc.want {
			t.Errorf("a redraw after %q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		// twice: the first <esc> gives the command up, and the insert goes on
		for i := 0; i < 3; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
	}
}

// It stays as it is while the command is typed -- a count, a register, half
// an operator -- and the insert is said again when the command is done.
func TestInsertWaitingIsSaidOnce(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("i\x0f") })
	for _, keys := range []string{"\"", "a", "2", "d"} {
		if got, written := messageAfter(t, e, keys); written {
			t.Errorf("%q after CTRL-O wrote %q on the message line", keys, got)
		}
	}
	if e.mode != PENDING {
		t.Fatalf("with half an operator typed the editor is in %v", e.mode)
	}
	if got, written := messageAfter(t, e, "w"); !written || got != "-- INSERT --" || e.mode != INSERT {
		t.Errorf("the command done left %q on the message line (written: %v), in %v", got, written, e.mode)
	}
	assertLines(t, e, "", "charlie delta", "echo foxtrot", "golf hotel")
	captureStdout(t, func() { e.ProcessKey(esc) })
}

// When the command is done, or given up, the insert goes on and says so;
// and what vim said about the command is on the line in its place.
func TestInsertIsSaidAgainAfterTheCommand(t *testing.T) {
	for _, tc := range []struct {
		keys, want string
		kind       vim.Mode
	}{
		{"i\x0fl", "-- INSERT --", vim.ModeInsert},
		{"R\x0fl", "-- REPLACE --", vim.ModeReplace},
		{"gR\x0fl", "-- VREPLACE --", vim.ModeVReplace},
		{"i\x0f\x1b", "-- INSERT --", vim.ModeInsert},
		{"i\x0fvly", "-- INSERT --", vim.ModeInsert},
		{"i\x0fvl\x1b", "-- INSERT --", vim.ModeInsert},
		{"R\x0fvl\x1b", "-- REPLACE --", vim.ModeReplace},
		{"i\x0f/delta\r", "-- INSERT --", vim.ModeInsert},
		{"i\x0f/del\x1b", "-- INSERT --", vim.ModeInsert},
		{"i\x0f:\x1b", "-- INSERT --", vim.ModeInsert},
		// the command is an insert of another kind
		{"i\x0fR", "-- REPLACE --", vim.ModeReplace},
		// what vim said about the command
		{"i\x0f'z", "E20: Mark not set", vim.ModeInsert},
		{"i\x0f3yy", "3 lines yanked", vim.ModeInsert},
		{"i\x0f/nowhere\r", "E486: Pattern not found: nowhere", vim.ModeInsert},
	} {
		e := visualTestEditor(t)
		got, written := messageAfter(t, e, tc.keys)
		if !written || got != tc.want {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.want)
		}
		if e.mode != INSERT || e.imode != tc.kind || vim.GetCurrentMode() != tc.kind || vim.InsertToResume() != 0 {
			t.Errorf("%q: the editor is in %v (kind %d), vim in %d with %d waiting; want INSERT, %d and nothing waiting",
				tc.keys, e.mode, e.imode, vim.GetCurrentMode(), vim.InsertToResume(), tc.kind)
		}
		captureStdout(t, func() { e.ProcessKey(esc) })
	}
}

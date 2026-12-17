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

// The one command can be an ex command: the line is carried out and the
// insert goes on, as in vim. Until 2026-12-17 a line that was vim's to carry
// out (":s", ":noh", ":2") was typed into the note as text, and after one of
// vimango's own (":w") the editor took vim for being in NORMAL until the
// next key. Then a key is typed, to see where the insert goes on: the rows
// and the line are what vim 9.1 gave.
func TestExLineAfterCtrlO(t *testing.T) {
	const same = "alpha bravo"
	for _, tc := range []struct {
		keys    string
		message string // on the message line afterwards; "" for whatever the command said
		kind    vim.Mode
		row     int    // the row a Q typed next lands on
		want    string // and what it then holds
	}{
		{"i\x0f:noh\r", "-- INSERT --", vim.ModeInsert, 0, "Q" + same},
		{"A\x0f:noh\r", "-- INSERT --", vim.ModeInsert, 0, same + "Q"},
		{"ea\x0f:noh\r", "-- INSERT --", vim.ModeInsert, 0, "alphaQ bravo"},
		{"i\x0f:s/alpha/x/\r", "-- INSERT --", vim.ModeInsert, 0, "Qx bravo"},
		{"R\x0f:s/alpha/x/\r", "-- REPLACE --", vim.ModeReplace, 0, "Q bravo"},
		{"gR\x0f:noh\r", "-- VREPLACE --", vim.ModeVReplace, 0, "Qlpha bravo"},
		{"i\x0f:2\r", "-- INSERT --", vim.ModeInsert, 1, "Qcharlie delta"},
		{"i\x0f:normal x\r", "-- INSERT --", vim.ModeInsert, 0, "Qlpha bravo"},
		{"i\x0fvj:s/a/b/\r", "-- INSERT --", vim.ModeInsert, 1, "Qchbrlie delta"},
		// an empty line
		{"i\x0f:\r", "-- INSERT --", vim.ModeInsert, 0, "Q" + same},
		// what the command said stays on the line
		{"i\x0f:echo 5\r", "5", vim.ModeInsert, 0, "Q" + same},
		{"i\x0f:nosuch\r", "E492: Not an editor command: nosuch", vim.ModeInsert, 0, "Q" + same},
		// vimango's own, and one it refuses: vim is given neither
		{"i\x0f:number\r", "", vim.ModeInsert, 0, "Q" + same},
		{"R\x0f:number\r", "", vim.ModeReplace, 0, "Qlpha bravo"},
		{"i\x0f:startreplace\r", "", vim.ModeInsert, 0, "Q" + same},
	} {
		e := visualTestEditor(t)
		got, written := messageAfter(t, e, tc.keys)
		if !written || (tc.message != "" && got != tc.message) || (tc.message == "" && (got == "" || strings.Contains(got, "-- "))) {
			t.Errorf("%q left %q on the message line (written: %v), want %q", tc.keys, got, written, tc.message)
		}
		if e.mode != INSERT || e.imode != tc.kind || vim.GetCurrentMode() != tc.kind || vim.InsertToResume() != 0 {
			t.Errorf("%q: the editor is in %v (kind %d), vim in %d with %d waiting; want INSERT, %d and nothing waiting",
				tc.keys, e.mode, e.imode, vim.GetCurrentMode(), vim.InsertToResume(), tc.kind)
		}
		captureStdout(t, func() { e.sendKeys("Q") })
		if got := e.vbuf.Lines()[tc.row]; got != tc.want {
			t.Errorf("%q, then Q: row %d is %q, want %q", tc.keys, tc.row+1, got, tc.want)
		}
		if text := strings.Join(e.vbuf.Lines(), "\n"); strings.Contains(text, ":") || len(e.vbuf.Lines()) != 4 {
			t.Errorf("%q put the command in the note: %q", tc.keys, e.vbuf.Lines())
		}
		for i := 0; i < 3; i++ {
			captureStdout(t, func() { e.ProcessKey(esc) })
		}
		if e.numberLines {
			captureStdout(t, func() { e.exCommand("number") })
		}
	}
}

// A listing goes up as a notice, over the insert vim has gone back into.
// The <esc> that takes it down ends the insert too, as an <esc> at vim's
// "Press ENTER" does. ':' there starts a command line from NORMAL, as from
// any notice.
func TestListingAfterCtrlO(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("i\x0f:marks\r") })
	if e.mode != HELP {
		t.Fatalf(":marks after CTRL-O: the editor is in %v, want HELP", e.mode)
	}
	out := captureStdout(t, func() { e.ProcessKey(esc) })
	if got, _ := lastMessageIn(out, e); got != "" || e.mode != NORMAL || vim.GetCurrentMode() != vim.ModeNormal || vim.InsertToResume() != 0 {
		t.Errorf("<esc> on the notice left %q on the message line, the editor in %v and vim in %d", got, e.mode, vim.GetCurrentMode())
	}

	captureStdout(t, func() { e.sendKeys("i\x0f:marks\r:") })
	if e.mode != EX_COMMAND || vim.GetCurrentMode() != vim.ModeCmdline || vim.InsertToResume() != 0 {
		t.Errorf("':' on the notice: the editor is in %v, vim in %d with %d waiting", e.mode, vim.GetCurrentMode(), vim.InsertToResume())
	}
	captureStdout(t, func() { e.ProcessKey(esc) })
	assertLines(t, e, "alpha bravo", "charlie delta", "echo foxtrot", "golf hotel")
}

// The note closed from there leaves vim in NORMAL with nothing waiting: in
// the TUI the next keys are the organizer's.
func TestCloseAfterCtrlO(t *testing.T) {
	e := visualTestEditor(t)
	captureStdout(t, func() { e.sendKeys("i\x0f:q!\r") })
	if closed := e.Notices.(*testHost).closed; closed != 1 {
		t.Fatalf(":q! after CTRL-O closed the note %d times", closed)
	}
	if m := vim.GetCurrentMode(); (m != vim.ModeNormal && m != vim.ModeNormalBusy) || vim.InsertToResume() != 0 {
		t.Errorf("vim is left in %d with %d waiting", m, vim.InsertToResume())
	}
}

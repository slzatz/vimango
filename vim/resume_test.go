package vim

import "testing"

// After CTRL-O in an insert vim is in NORMAL for one command, and
// InsertToResume is the insert it goes back to: which the mode does not say.
func TestInsertToResume(t *testing.T) {
	start := func() {
		InitializeVim(0)
		b := NewBuffer(0)
		SetCurrentBuffer(b)
		b.SetLines(0, -1, []string{"alpha one", "bravo two", "charlie three"})
		SendKey("<esc>")
		SendMultiInput("gg0")
	}
	for _, tc := range []struct {
		name   string
		keys   []string // a name in <> is a key, anything else is typed
		resume Mode
		mode   Mode
	}{
		{"NORMAL", nil, 0, ModeNormalBusy},
		{"an insert", []string{"i"}, 0, ModeInsert},
		{"CTRL-O in an insert", []string{"i", "<c-o>"}, ModeInsert, ModeNormal},
		{"at the end of a line", []string{"A", "<c-o>"}, ModeInsert, ModeNormal},
		{"in Replace", []string{"R", "<c-o>"}, ModeReplace, ModeNormal},
		{"in Virtual Replace", []string{"gR", "<c-o>"}, ModeVReplace, ModeNormal},
		{"half an operator", []string{"i", "<c-o>", "d"}, ModeInsert, ModeOpPending},
		{"a selection", []string{"R", "<c-o>", "v"}, ModeReplace, ModeVisual},
		{"a command line", []string{"i", "<c-o>", ":"}, ModeInsert, ModeCmdline},
		{"the command done", []string{"i", "<c-o>", "l"}, 0, ModeInsert},
		{"the command done, in Replace", []string{"R", "<c-o>", "l"}, 0, ModeReplace},
		{"the selection used", []string{"i", "<c-o>", "v", "y"}, 0, ModeInsert},
		{"the selection given up", []string{"i", "<c-o>", "v", "<esc>"}, 0, ModeInsert},
		{"given up", []string{"i", "<c-o>", "<esc>"}, 0, ModeInsert},
		{"the insert ended", []string{"i", "<c-o>", "<esc>", "<esc>"}, 0, ModeNormal},
	} {
		start()
		for _, k := range tc.keys {
			if len(k) > 2 && k[0] == '<' {
				SendKey(k)
			} else {
				SendMultiInput(k)
			}
		}
		if got := InsertToResume(); got != tc.resume {
			t.Errorf("%s: InsertToResume() = %d, want %d", tc.name, got, tc.resume)
		}
		if got := GetCurrentMode(); got != tc.mode && !(tc.mode == ModeNormal && got == ModeNormalBusy) {
			t.Errorf("%s: mode %d, want %d", tc.name, got, tc.mode)
		}
		SendKey("<esc>")
		SendKey("<esc>")
	}
}

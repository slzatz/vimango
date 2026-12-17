package editor

import "github.com/slzatz/vimango/vim"

// Mode is what the editor is doing with the keys it is given. Most of the
// time that is vim's own mode, under the editor's name for it (modeMap); the
// rest are the editor's: a ':' line whose Enter it takes for itself
// (EX_COMMAND), the list a spelling suggestion is picked from (SPELLING), a
// notice over the text (HELP), and a question vim asks in the middle of a
// command (CONFIRM), which no key handed to the editor ever meets: the
// editor is inside the command, and takes the answer itself.
//
// The organizer has modes of its own, in a type of its own: until 2026-11-14
// the two shared one.
type Mode int

const (
	NORMAL Mode = iota
	INSERT
	EX_COMMAND // a ':' command line
	VISUAL_LINE
	VISUAL
	VISUAL_BLOCK
	SEARCH   // any other command line: '/', '?', an expression
	SPELLING // choosing a z= suggestion by number (spellcheck.go)
	HELP     // a notice is up: :help, or what a vim command listed
	PENDING  // half of an operator (the "d" of "d3w")
	CONFIRM  // ":s" with the c flag is asking about a match (confirm.go)
	OTHER    // Just in case
)

// Replace is INSERT here, as it is to vim: an insert that types over the
// text. Which kind of insert it is, is Editor.imode, as the kind of a
// selection is Editor.vmode. Until 2026-12-17 the two Replace modes were
// OTHER, so nothing that asks whether an insert is going on knew of them.
//
// Select mode is VISUAL in the same way: a selection, which what is typed
// replaces, and Editor.selecting says it is that. OTHER until 2026-12-17
// too, so the selection was not drawn.
var modeMap = map[vim.Mode]Mode{
	// vim has two names for NORMAL and the editor one. libvim reports
	// ModeNormalBusy after almost every key typed there and ModeNormal only
	// after an <esc>, and nothing here could tell them apart to any purpose.
	vim.ModeNormal:     NORMAL,
	vim.ModeNormalBusy: NORMAL,
	vim.ModeVisual:     VISUAL,
	vim.ModeSelect:     VISUAL,
	vim.ModeOpPending:  PENDING,
	vim.ModeCmdline:    SEARCH, // also EX_COMMAND: syncCmdline says which
	vim.ModeInsert:     INSERT,
	vim.ModeReplace:    INSERT,
	vim.ModeVReplace:   INSERT,
}

// visualModeMap is the kind of selection, from what vim.GetVisualType reports:
// the character of the key that starts it (v, V, Ctrl-V).
var visualModeMap = map[int]Mode{
	22:  VISUAL_BLOCK,
	86:  VISUAL_LINE,
	118: VISUAL,
}

func (m Mode) String() string {
	return [...]string{
		"NORMAL",
		"INSERT",
		"EX COMMAND",
		"VISUAL LINE",
		"VISUAL",
		"VISUAL BLOCK",
		"SEARCH",
		"SPELLING",
		"HELP",
		"PENDING",
		"CONFIRM",
		"OTHER",
	}[m]
}

package editor

import (
	"errors"
	"fmt"
	"strings"

	"github.com/slzatz/vimango/internal/pane"
	"github.com/slzatz/vimango/internal/store"
	"github.com/slzatz/vimango/vim"
)

// editorCommands is vimango's own ex commands in the editor, with what :help
// says of each. Every other command is vim's (ex_forward.go).
func editorCommands() *pane.CommandRegistry[func(*Editor)] {
	registry := pane.NewCommandRegistry[func(*Editor)]()

	// File Operations commands
	registry.Register("write", (*Editor).writeNote, pane.CommandInfo{
		Aliases:     []string{"w"},
		Description: "Save current note to database",
		Usage:       "write",
		Category:    "File Operations",
		Examples:    []string{":write", ":w"},
	})

	registry.Register("sync", (*Editor).noSync, pane.CommandInfo{
		Aliases:     []string{"test", "sync?"},
		Description: "Not run from the editor: close the note and sync from the organizer",
		Usage:       "sync",
		Category:    "Data Management",
		Examples:    []string{":x, then :sync in the organizer"},
	})

	registry.Register("read", (*Editor).readFile, pane.CommandInfo{
		Aliases:     []string{"r"},
		Description: "Read contents from file into current note; Tab completes the file name",
		Usage:       "read <filename>",
		Category:    "File Operations",
		Examples:    []string{":read todo.txt", ":r /tmp/notes.md"},
	})

	registry.Register("checkstale", (*Editor).checkStale, pane.CommandInfo{
		Description: "Reload this note if the database changed underneath it (a clean buffer only; " +
			"warns instead when you have unsaved changes). Injected by the host app after a sync",
		Usage:    "checkstale",
		Category: "File Operations",
		Examples: []string{":checkstale"},
	})

	// Editing commands
	registry.Register("syntax", (*Editor).syntax, pane.CommandInfo{
		Aliases:     []string{"md", "markdown"},
		Description: "Markdown highlighting: on, off, or toggle with no argument",
		Usage:       "syntax [on|off]",
		Category:    "Editing",
		Examples:    []string{":syntax", ":syntax off", ":md", ":md on"},
	})

	registry.Register("number", (*Editor).number, pane.CommandInfo{
		Aliases:     []string{"num"},
		Description: "Toggle line numbers on/off",
		Usage:       "number",
		Category:    "Editing",
		Examples:    []string{":number", ":num"},
	})

	registry.Register("paste", (*Editor).paste, pane.CommandInfo{
		//Aliases:     []string{"num"},
		Description: "Autoindent off - good for pasting content",
		Usage:       "paste",
		Category:    "Editing",
		Examples:    []string{":paste"},
	})

	registry.Register("nopaste", (*Editor).nopaste, pane.CommandInfo{
		//Aliases:     []string{"num"},
		Description: "Autoindent on - not good for pasting content",
		Usage:       "nopaste",
		Category:    "Editing",
		Examples:    []string{":nopaste"},
	})
	// Utility commands
	registry.Register("spell", (*Editor).toggleSpell, pane.CommandInfo{
		Description: "Toggle spell checking (misspellings are highlighted as you edit)",
		Usage:       "spell",
		Category:    "Utility",
		Examples:    []string{":spell"},
	})

	registry.Register("suggest", (*Editor).spellSuggest, pane.CommandInfo{
		Description: "Pick a spelling correction for the word under the cursor (same as z=)",
		Usage:       "suggest",
		Category:    "Utility",
		Examples:    []string{":suggest"},
	})

	// System commands
	registry.Register("quit", (*Editor).quitActions, pane.CommandInfo{
		Aliases:     []string{"q", "quit!", "q!"},
		Description: "Close current editor (q!/quit! forces without saving)",
		Usage:       "quit",
		Category:    "System",
		Examples:    []string{":quit", ":q", ":q!", ":x"},
	})

	registry.Register("exit", (*Editor).exit, pane.CommandInfo{
		Aliases:     []string{"x"},
		Description: "Save and exit the current file",
		Usage:       "x",
		Category:    "System",
		Examples:    []string{":exit", ":x"},
	})

	// Help command
	registry.Register("help", (*Editor).help, pane.CommandInfo{
		Aliases:     []string{"h"},
		Description: "Show help for editor commands",
		Usage:       "help [command|category]",
		Category:    "Help",
		Examples:    []string{":help", ":help write", ":help File Operations", ":h"},
	})

	return registry
}

// help displays help information for editor commands
func (e *Editor) help() {
	if e.commandRegistry == nil {
		e.ShowMessage("Help system not available")
		return
	}

	var helpText string
	pos := strings.Index(e.command_line, " ")

	if pos == -1 {
		// No arguments - show all ex commands
		helpText = e.commandRegistry.FormatAllHelp() + editorVimExHelp
	} else {
		arg := e.command_line[pos+1:]
		categories := e.commandRegistry.GetAllCommands()
		if arg == "normal" {
			helpText = editorNormalModeHelp
		} else if _, exists := e.commandRegistry.GetCommandInfo(arg); exists {
			helpText = e.commandRegistry.FormatCommandHelp(arg)
		} else if _, exists := categories[arg]; exists {
			helpText = e.commandRegistry.FormatCategoryHelp(arg)
		} else if suggestions := e.commandRegistry.SuggestCommand(arg); len(suggestions) > 0 {
			helpText = fmt.Sprintf("Command or category '%s' not found.\nDid you mean: %s", arg, strings.Join(suggestions, ", "))
		} else {
			helpText = fmt.Sprintf("Command or category '%s' not found.\nUse ':help' for ex commands or ':help normal' for normal mode.", arg)
		}
	}
	e.showNotice(helpText, 16)
	e.command_line = ""
}

// editorVimExHelp follows the list of vimango's own commands in ":help". What
// is and is not forwarded is decided in ex_forward.go; keep this in step.
const editorVimExHelp = "\n## vim's ex commands\n\n" +
	"Any other command is vim's and goes to vim, with ranges and `|` as usual:\n" +
	"`:s` `:g` `:v` `:d` `:m` `:t` `:j` `:>` `:<` `:normal` `:sort` `:u` `:red` `:noh`\n" +
	"`:set` `:let` `:echo` `:map` `:marks` `:source`, and a line number (`:42`).\n" +
	"What vim says back is shown on the message line; what it lists (`:registers`,\n" +
	"`:marks`, `:history`, `:messages`, `:map`, `:print`) is shown here.\n\n" +
	"`:w` `:up` `:wq` `:x` `:q` `:q!` save and close the note in the database, in\n" +
	"any spelling vim accepts (`:wri`, `:exi`, `:clo`).\n\n" +
	"Not available: commands that write or open files (`:w name`, `:sav`, `:e`,\n" +
	"`:cd`), that need another window or buffer (`:sp`, `:bn`, `:tabnew`), that\n" +
	"run programs (`:!`, `:r !cmd`, `system()`), or that take more lines typed after\n" +
	"them (`:append`).\n\n" +
	"`:s/old/new/c` asks about each match, which is marked: `y` changes it, `n`\n" +
	"leaves it, `a` changes it and all the rest, `l` changes it and stops, `q` or\n" +
	"Esc stops. One `u` undoes them all.\n"

// editorNormalModeHelp is ":help normal" in the editor. The editor intercepts
// no normal-mode keys, so there is no registry to list: normal mode is vim's,
// plus the mappings in vimango.vim -- keep this list in step with that file.
const editorNormalModeHelp = "Normal Mode:\n\n" +
	"Normal and visual mode are vim's own: vimango intercepts no keys, so vim's\n" +
	"commands work as they do in vim.\n\n" +
	"## vimango.vim mappings:\n" +
	"`  <Leader>b      ` - bold (**): the word under the cursor, or the selection\n" +
	"`  <Leader>i      ` - italic (*)\n" +
	"`  <Leader>c      ` - code (`)\n" +
	"`  - (visual)     ` - toggle the selected lines as a bulleted list\n" +
	"`  # (visual)     ` - toggle the selected lines as a numbered list\n" +
	"`  Enter (insert) ` - on a list item, start the next one with the same marker\n" +
	"`  o  O           ` - on a list item, open the new line as an item too\n" +
	"`  !n !i !q !t !w ` - callout: `> [!NOTE]` above the text; IMPORTANT, QUESTION, TIP, WARNING\n" +
	"`  !!             ` - the callout with no label, `> [!]`\n" +
	"`  Enter (insert) ` - on a quoted line, start the next one with `> `\n\n" +
	"The same key again removes a decoration, list or callout; another one swaps it.\n" +
	"Enter, `o` or `O` on an empty list item ends the list: the marker goes.\n" +
	"Enter on a quoted line with nothing on it ends the quote the same way.\n" +
	"A callout is made of the line the cursor is on, or of the selected lines. In\n" +
	"a quote the key works on the whole quote. On an empty line it begins one.\n" +
	"Lines of text under `> [!NOTE]` need no `>`: the callout goes on to the next\n" +
	"blank line. With a blank line, a list or a heading in it every line is quoted.\n" +
	"There is no hurry between the `!` and the letter.\n" +
	"\nA yank (`y` `yy` `Y`, not a delete) is also on the system clipboard, so it can\n" +
	"be put in another note or pasted into another program. `\"+p` puts what is on\n" +
	"the clipboard, as lines if it was copied as lines; `\"+dd` cuts to it.\n" +
	"\nPasted text goes in as it is, in any mode: no mapping sees it and it is not\n" +
	"re-indented. In NORMAL mode it is put after the cursor; in VISUAL it replaces\n" +
	"the selection; on a command line it is put on the line and not run.\n" +
	"\nSearch with `/` `?` `n` `N` `*` `#`: the matches are highlighted until `:noh`\n" +
	"(`set nohlsearch` in vimango.vim turns that off).\n" +
	"Mappings live in vimango.vim, next to config.json.\n"

// save writes the buffer to the database. Once the note is in, the buffer is
// clean and its text is the baseline :checkstale compares against (noteIs).
// On an error the database does not hold this text, and the buffer stays
// modified so nothing treats it as safe to discard.
func (e *Editor) save() error {
	// vim's text, not the editor's copy of it: what is saved is what the
	// tick noteIs takes says is saved
	text := strings.Join(e.vbuf.Lines(), "\n")
	if err := e.Store.SetNote(e.id, text); err != nil {
		return err
	}
	e.noteIs(text)
	e.stale = false   // the row is this text now, whatever it was
	e.WriteRecovery() // which holds no text now: there is nothing to recover
	return nil
}

func (e *Editor) writeNote() {
	if err := e.save(); err != nil {
		e.ShowAside("Note %d NOT saved: %v", e.id, err)
		return
	}
	e.ShowAside("Saved note %d", e.id)
	e.drawStatusBar() //need this since now refresh won't do it unless redraw =true
}

// readFile is :read, vim's own: the lines of a file, inserted below the cursor.
func (e *Editor) readFile() {
	e.forwardEx(e.exLine)
}

func (e *Editor) paste() {
	vim.SendInput(":set paste\r")
}

func (e *Editor) nopaste() {
	vim.SendInput(":set nopaste\r")
}

// syntax is :syntax, :md and :markdown: the markdown highlighting on or off
// (vim's own ":syntax on" and ":syntax off"), or, with no argument, the
// other way round.
func (e *Editor) syntax() {
	name, arg, _ := strings.Cut(e.command_line, " ")
	switch strings.TrimSpace(arg) {
	case "":
		e.highlightSyntax = !e.highlightSyntax
	case "on":
		e.highlightSyntax = true
	case "off":
		e.highlightSyntax = false
	default:
		e.ShowMessage("\x1b[41mUsage: :%s [on|off]\x1b[0m", name)
		return
	}
	e.drawText()
	// no need to call drawFrame or drawStatusBar
	e.ShowMessage("Markdown highlighting is %v", e.highlightSyntax)
}

// exit and quitActions are the registry's entries for :x and :q. runExLine
// reaches closeNote directly for every spelling of them, so these run only
// if something calls the registry's functions by name.
func (e *Editor) exit() {
	e.closeNote(true, false)
}

func (e *Editor) quitActions() {
	e.closeNote(false, strings.HasSuffix(e.command_line, "!"))
}

// closeNote closes the editor: :q (save and force both false), :q! (force),
// :x and :wq (save). The rule for all of them: the editor closes only when
// the buffer's text is in the database or the user has said to throw it away.
//
// A host app leans on this. vimango_hybrid cannot see the buffer, so it
// injects ":q" or ":x" and watches whether the process exits: an editor still
// running means "not saved", and the host keeps the window open on it. Until
// 2026-11-10 :x reported a failed write and quit anyway, which the host read
// as "saved" -- the edits were gone with nothing to show for it.
func (e *Editor) closeNote(save, force bool) {
	switch {
	case save:
		// As in vim, :x writes only a modified buffer. Writing a clean one
		// would bump the note's modified time -- reordering the list and
		// queuing a sync push for nothing -- and, if a sync had changed the
		// row since it was read, overwrite the newer text with the old.
		// :wq does the same here, for the same reason.
		if e.isModified() {
			if err := e.save(); err != nil {
				e.command_line = ""
				e.ShowMessage("\x1b[41mNote %d NOT saved: %v\x1b[0m", e.id, err)
				return
			}
		}
	case force:
		// the user's call: close without saving
	case e.isModified():
		e.command_line = ""
		e.ShowMessage("No write since last change")
		return
	}

	// The note is closed as it should be: its recovery file goes, and with
	// it what tells a host the editor stopped some other way.
	e.endRecovery()
	// ":x" can be the one command of a CTRL-O, typed in an insert that vim
	// would now go back to: in the organizer's titles, in the TUI.
	vimToNormal()
	// back to the organizer in the TUI; in --editor mode, the end of the process
	e.OnClose()
}

func (e *Editor) checkStale() {
	title, dbText, err := e.Store.TitleAndNote(e.id)
	if errors.Is(err, store.ErrNotFound) {
		e.stale = true
		e.ShowMessage("Note %d was deleted elsewhere — :w will not bring it back", e.id)
		return
	}
	if err != nil {
		// Not knowing is not the same as "it changed": a clean buffer is
		// reloaded with what was read, and nothing was.
		e.ShowMessage("Could not check note %d against the database: %v", e.id, err)
		return
	}
	if dbText == e.dbText {
		// Silence is the point: this runs after every sync, and most
		// syncs don't touch the note you happen to have open. So the line
		// the host typed goes too: left there, ":checkstale" looked like a
		// command waiting for an Enter.
		e.stale = false
		e.ShowMessage("")
		return
	}

	if e.isModified() {
		// Both sides changed. Reloading would discard the user's edits and
		// `:w` will discard the database's — only they can choose, so
		// say so and touch nothing.
		e.stale = true
		e.ShowMessage("Note %d changed in the database and you have unsaved changes — :w will overwrite it", e.id)
		return
	}

	e.title = title
	e.stale = false
	e.vbuf.SetLines(0, -1, strings.Split(dbText, "\n"))
	// The cursor stays where the user left it, inside the new text, which
	// can be shorter. libvim sees to that itself now (SetLines); a libvim.a
	// from before 7f2ad2af7 links all the same and leaves the cursor on a row
	// that may be gone, so it is still put there.
	vim.SetCursorPosition(e.fr+1, e.fc)
	e.resyncFromVim()
	// The reload is not an edit: the buffer is clean, so the quit guard and
	// `:w` see it for what it is.
	e.noteIs(dbText)
	e.followCursor()

	// the new text, and the title, which a sync can change too
	e.Draw()
	e.ShowMessage("Note %d reloaded — it changed in the database since you opened it", e.id)
}

func (e *Editor) number() {
	e.numberLines = !e.numberLines
	if e.numberLines {
		e.left_margin_offset = lineNumberCols
	} else {
		e.left_margin_offset = 0
	}
	e.drawText()
	e.ShowMessage("Line numbering is %t", e.numberLines)
}

// noSync is :sync, :test and :sync? typed in the editor: sync is not the
// editor's to run, and the answer says whose it is. The names stay registered
// so that they get this answer and not vim's (":sync" is vim's :syncbind).
//
// Whose it is, is for whoever opened the editor to say (Host.SyncAnswer). Until
// 2026-11-13 the TUI's editor handed over to the organizer with the note
// still open: the organizer's :q then quit with the note's unsaved edits and
// no warning, and :test and :sync?, the dry runs, ran a real sync.
func (e *Editor) noSync() {
	e.ShowMessage("%s", e.SyncAnswer)
}

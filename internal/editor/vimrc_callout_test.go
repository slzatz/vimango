package editor

import (
	"strings"
	"testing"

	"github.com/slzatz/vimango/vim"
)

// ---- ! and a letter: callouts (VimangoCallout in vimango.vim) ----

// vimIsInNormal: NORMAL, or NORMAL just after a key.
func vimIsInNormal() bool {
	m := vim.GetCurrentMode()
	return m == vim.ModeNormal || m == vim.ModeNormalBusy
}

const escKey = "\x1b"

// Each kind has its letter, and !! is the callout with no label.
func TestVimrcCalloutKinds(t *testing.T) {
	for key, head := range map[string]string{
		"n": "> [!NOTE]",
		"i": "> [!IMPORTANT]",
		"q": "> [!QUESTION]",
		"t": "> [!TIP]",
		"w": "> [!WARNING]",
		"!": "> [!]",
	} {
		t.Run(head, func(t *testing.T) {
			e := newVimrcEditor(t, "above", "", "alpha", "", "below")
			e.sendKeys("jj!" + key)
			assertBuffer(t, e, "above", "", head, "alpha", "", "below")

			e2 := newVimrcEditor(t, "above", "", "alpha", "", "bravo", "", "below")
			e2.sendKeys("jjVjj!" + key)
			assertBuffer(t, e2, "above", "", head, "> alpha", ">", "> bravo", "", "below")
		})
	}
}

// In normal mode the callout is the line the cursor is on: a paragraph is one
// line of a note. The line needs no > of its own. The editor is left in
// NORMAL with its copy of the text current, the cursor on the line it was
// on, and one u takes it back.
func TestVimrcCalloutOnTheCursorLine(t *testing.T) {
	e := newVimrcEditor(t, "alpha", "", "bravo", "", "charlie")

	e.sendKeys("jj!n")
	assertBuffer(t, e, "alpha", "", "> [!NOTE]", "bravo", "", "charlie")
	if e.mode != NORMAL || !vimIsInNormal() {
		t.Errorf("mode %v, vim %v, want NORMAL", e.mode, vim.GetCurrentMode())
	}
	if len(e.ss) != 6 || e.ss[2] != "> [!NOTE]" {
		t.Errorf("e.ss = %q, the change would not be drawn", e.ss)
	}
	if got := vim.GetCursorPosition()[0]; got != 4 {
		t.Errorf("cursor on line %d, want 4, the line it was on", got)
	}

	e.sendKeys("u")
	assertBuffer(t, e, "alpha", "", "bravo", "", "charlie")
}

// Lines of text one after the other are left as they are: markdown reads
// them into the quote. Anything else and every line is quoted.
func TestVimrcCalloutOnASelection(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		keys  string
		want  []string
	}{
		{"lines of text get only the first line",
			[]string{"alpha", "bravo", "charlie", "", "after"}, "Vjj!i",
			[]string{"> [!IMPORTANT]", "alpha", "bravo", "charlie", "", "after"}},
		{"text that begins with a decoration is text",
			[]string{"*alpha* bravo", "**charlie**", "`delta`", "[[tid:5]]", "3.14 is pi", "-5 degrees"}, "VG!n",
			[]string{"> [!NOTE]", "*alpha* bravo", "**charlie**", "`delta`", "[[tid:5]]", "3.14 is pi", "-5 degrees"}},
		{"blank lines at the ends are not in it",
			[]string{"", "alpha", "bravo", "", "after"}, "Vjjj!n",
			[]string{"", "> [!NOTE]", "alpha", "bravo", "", "after"}},
		{"characterwise", []string{"alpha", "bravo"}, "lvj!q",
			[]string{"> [!QUESTION]", "alpha", "bravo"}},
		{"blockwise", []string{"alpha", "bravo"}, "\x16j!q",
			[]string{"> [!QUESTION]", "alpha", "bravo"}},
		{"selected upwards", []string{"alpha", "bravo"}, "jVk!n",
			[]string{"> [!NOTE]", "alpha", "bravo"}},
		{"the last line of the note", []string{"alpha", "", "bravo"}, "GV!w",
			[]string{"alpha", "", "> [!WARNING]", "bravo"}},
		{"under a list item, after its indentation",
			[]string{"- item", "", "  alpha", "  bravo"}, "jjVj!n",
			[]string{"- item", "", "  > [!NOTE]", "  alpha", "  bravo"}},

		{"a blank line among them: every line is quoted",
			[]string{"alpha", "", "bravo", "after"}, "Vjj!i",
			[]string{"> [!IMPORTANT]", "> alpha", ">", "> bravo", "after"}},
		{"a line of blanks among them",
			[]string{"alpha", "  ", "bravo"}, "Vjj!n",
			[]string{"> [!NOTE]", "> alpha", ">", "> bravo"}},
		{"a list", []string{"- alpha", "  - bravo"}, "Vj!n",
			[]string{"> [!NOTE]", "> - alpha", ">   - bravo"}},
		{"a list under text", []string{"alpha", "- bravo"}, "Vj!n",
			[]string{"> [!NOTE]", "> alpha", "> - bravo"}},
		{"a numbered list under text", []string{"alpha", "2. bravo"}, "Vj!n",
			[]string{"> [!NOTE]", "> alpha", "> 2. bravo"}},
		{"a heading", []string{"# alpha", "bravo"}, "Vj!n",
			[]string{"> [!NOTE]", "> # alpha", "> bravo"}},
		{"a heading by its underline", []string{"alpha", "==="}, "Vj!n",
			[]string{"> [!NOTE]", "> alpha", "> ==="}},
		{"a rule", []string{"alpha", "---", "bravo"}, "Vjj!n",
			[]string{"> [!NOTE]", "> alpha", "> ---", "> bravo"}},
		{"code", []string{"alpha", "```", "bravo", "```"}, "VG!n",
			[]string{"> [!NOTE]", "> alpha", "> ```", "> bravo", "> ```"}},
		{"a table", []string{"| a | b |", "|---|---|", "| 1 | 2 |"}, "VG!n",
			[]string{"> [!NOTE]", "> | a | b |", "> |---|---|", "> | 1 | 2 |"}},
		{"HTML", []string{"alpha", "<br>"}, "Vj!n",
			[]string{"> [!NOTE]", "> alpha", "> <br>"}},
		{"indented unlike each other, after the least indentation",
			[]string{"    alpha", "  bravo", "", "\tcharlie"}, "Vj!n",
			[]string{"  > [!NOTE]", "  >   alpha", "  > bravo", "", "\tcharlie"}},
		{"text and a quote: the quote is quoted again",
			[]string{"alpha", "", "> bravo"}, "Vjj!n",
			[]string{"> [!NOTE]", "> alpha", ">", "> > bravo"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newVimrcEditor(t, c.lines...)
			e.sendKeys(c.keys)
			assertBuffer(t, e, c.want...)
			if e.mode != NORMAL {
				t.Errorf("mode = %v, want NORMAL", e.mode)
			}
			e.sendKeys("u")
			assertBuffer(t, e, c.lines...)
		})
	}
}

// In a quote the key works on the whole of it, wherever in it the cursor is:
// the same kind's key takes the callout away, another's changes the kind, and
// a quote with no kind is given one. The quote is the lines with a > and the
// lines of text markdown reads into it without one.
func TestVimrcCalloutInAQuote(t *testing.T) {
	quoted := []string{"above", "", "> [!NOTE]", "> alpha", ">", "> bravo", "", "> other"}
	text := []string{"above", "", "> [!NOTE]", "alpha", "bravo", "", "after"}
	cases := []struct {
		name  string
		lines []string
		keys  string
		want  []string
	}{
		{"the same key, on the first line", quoted, "jj!n",
			[]string{"above", "", "alpha", "", "bravo", "", "> other"}},
		{"the same key, in the middle", quoted, "4j!n",
			[]string{"above", "", "alpha", "", "bravo", "", "> other"}},
		{"the same key, on the last line", quoted, "5j!n",
			[]string{"above", "", "alpha", "", "bravo", "", "> other"}},
		{"another key changes the kind", quoted, "3j!q",
			[]string{"above", "", "> [!QUESTION]", "> alpha", ">", "> bravo", "", "> other"}},
		{"to no label", quoted, "3j!!",
			[]string{"above", "", "> [!]", "> alpha", ">", "> bravo", "", "> other"}},
		{"a selection inside it", quoted, "4jVj!n",
			[]string{"above", "", "alpha", "", "bravo", "", "> other"}},
		{"a selection inside it, another kind", quoted, "3jVj!t",
			[]string{"above", "", "> [!TIP]", "> alpha", ">", "> bravo", "", "> other"}},
		{"a quote with no kind gets one", quoted, "G!i",
			[]string{"above", "", "> [!NOTE]", "> alpha", ">", "> bravo", "", "> [!IMPORTANT]", "> other"}},

		{"text under the first line: the same key, on the first line", text, "jj!n",
			[]string{"above", "", "alpha", "bravo", "", "after"}},
		{"text under the first line: the same key, on the text", text, "3j!n",
			[]string{"above", "", "alpha", "bravo", "", "after"}},
		{"text under the first line: the same key, on its last line", text, "4j!n",
			[]string{"above", "", "alpha", "bravo", "", "after"}},
		{"text under the first line: another key, on the text", text, "4j!q",
			[]string{"above", "", "> [!QUESTION]", "alpha", "bravo", "", "after"}},
		{"text under the first line: a selection of it", text, "3jVj!n",
			[]string{"above", "", "alpha", "bravo", "", "after"}},
		{"the text after the blank line is not in it", text, "G!n",
			[]string{"above", "", "> [!NOTE]", "alpha", "bravo", "", "> [!NOTE]", "after"}},
		{"nor the text above it", text, "!q",
			[]string{"> [!QUESTION]", "above", "", "> [!NOTE]", "alpha", "bravo", "", "after"}},
		{"lines with a > and without", []string{"> [!NOTE]", "alpha", "> bravo", "charlie"}, "G!n",
			[]string{"alpha", "bravo", "charlie"}},
		{"text right under a quoted line is in the quote", []string{"> [!NOTE]", "> one", "out"}, "G!q",
			[]string{"> [!QUESTION]", "> one", "out"}},
		{"text under a list item in a quote", []string{"> [!TIP]", "> - item", "more"}, "G!t",
			[]string{"- item", "more"}},
		{"a list under a callout is not in it", []string{"> [!NOTE]", "alpha", "- item"}, "G!n",
			[]string{"> [!NOTE]", "alpha", "", "> [!NOTE]", "> - item"}},
		{"text under a blank quoted line is not in it either", []string{"> alpha", ">", "bravo"}, "G!n",
			[]string{"> alpha", ">", "", "> [!NOTE]", "bravo"}},
		{"nor text under that list", []string{"> [!NOTE]", "alpha", "", "- item", "more"}, "G!q",
			[]string{"> [!NOTE]", "alpha", "", "- item", "> [!QUESTION]", "more"}},

		{"no label, taken away", []string{"> [!]", "> alpha"}, "!!",
			[]string{"alpha"}},
		{"the kind in small letters", []string{"> [!note]", "alpha"}, "j!n",
			[]string{"alpha"}},
		{"a kind the preview does not know", []string{"> [!CAUTION]", "alpha"}, "j!w",
			[]string{"> [!WARNING]", "alpha"}},
		{"the indentation stays", []string{"- item", "", "  > [!NOTE]", "  > alpha", "  >   bravo"}, "3j!n",
			[]string{"- item", "", "  alpha", "    bravo"}},
		{"an indented quote with no kind", []string{"- item", "", "  > alpha"}, "jj!n",
			[]string{"- item", "", "  > [!NOTE]", "  > alpha"}},
		{"no space after the >", []string{">[!NOTE]", ">alpha"}, "j!n",
			[]string{"alpha"}},
		{"only the first line", []string{"above", "", "> [!NOTE]", "", "below"}, "jj!n",
			[]string{"above", "", "", "below"}},
		{"only the first line, and nothing else in the note", []string{"> [!NOTE]"}, "!n",
			[]string{""}},
		{"a quote in the callout loses one >", []string{"> [!NOTE]", "> > alpha"}, "!n",
			[]string{"> alpha"}},
		{"a kind further down is text", []string{"> alpha", "> [!NOTE]"}, "j!n",
			[]string{"> [!NOTE]", "> alpha", "> [!NOTE]"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newVimrcEditor(t, c.lines...)
			e.sendKeys(c.keys)
			assertBuffer(t, e, c.want...)
			if e.mode != NORMAL {
				t.Errorf("mode = %v, want NORMAL", e.mode)
			}
			e.sendKeys("u")
			assertBuffer(t, e, c.lines...)
		})
	}
}

// The key, the key again: the text as it was. And a second kind's key after
// the first changes the kind, since the cursor is left in the callout.
func TestVimrcCalloutTwice(t *testing.T) {
	e := newVimrcEditor(t, "alpha", "", "bravo", "after")
	e.sendKeys("Vjj!n")
	assertBuffer(t, e, "> [!NOTE]", "> alpha", ">", "> bravo", "after")
	e.sendKeys("!i")
	assertBuffer(t, e, "> [!IMPORTANT]", "> alpha", ">", "> bravo", "after")
	e.sendKeys("!i")
	assertBuffer(t, e, "alpha", "", "bravo", "after")

	e2 := newVimrcEditor(t, "alpha", "bravo", "", "after")
	e2.sendKeys("Vj!q")
	assertBuffer(t, e2, "> [!QUESTION]", "alpha", "bravo", "", "after")
	e2.sendKeys("!t")
	assertBuffer(t, e2, "> [!TIP]", "alpha", "bravo", "", "after")
	e2.sendKeys("!t")
	assertBuffer(t, e2, "alpha", "bravo", "", "after")
}

// Taking a callout away deletes its first line, which must not replace what
// was yanked, nor the pattern n searches for.
func TestVimrcCalloutKeepsRegisters(t *testing.T) {
	e := newVimrcEditor(t, "kept", "", "> [!NOTE]", "> alpha")
	vim.ExecuteCommand("let @/ = 'kept'")
	e.sendKeys("yyG!n")
	assertBuffer(t, e, "kept", "", "alpha")
	if got := vim.EvaluateExpression(`@"`); got != "kept\n" {
		t.Errorf(`@" = %q after a callout was taken away, want what was yanked`, got)
	}
	if got := vim.EvaluateExpression("@/"); got != "kept" {
		t.Errorf("@/ = %q, want %q", got, "kept")
	}
}

// On an empty line there is nothing to make a callout of: it is begun, and
// the insert that writes it, on an empty line under the one that says the
// kind. What is typed needs no >, Enter is Enter, and a blank line ends it.
func TestVimrcCalloutBegunOnAnEmptyLine(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		keys  string
	}{
		{"an empty line", []string{"above", "", "", "below"}, "j!n"},
		{"a line of blanks", []string{"above", "   ", "", "below"}, "j!n"},
		{"selected", []string{"above", "", "", "below"}, "jV!n"},
		// with text right under the line, markdown would read that text
		// into the callout too: an empty line is put between them
		{"text right under it", []string{"above", "", "below"}, "j!n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newVimrcEditor(t, c.lines...)
			t.Cleanup(func() { vim.SendKey("<esc>") })
			e.sendKeys(c.keys)
			assertBuffer(t, e, "above", "> [!NOTE]", "", "", "below")
			if e.mode != INSERT || vim.GetCurrentMode() != vim.ModeInsert {
				t.Fatalf("mode %v, vim %v, want INSERT", e.mode, vim.GetCurrentMode())
			}
			if got := vim.GetCursorPosition(); got != [2]int{3, 0} {
				t.Errorf("cursor = %v, want [3 0], the line under the kind", got)
			}

			e.sendKeys("one\rtwo\r\rout" + escKey)
			assertBuffer(t, e, "above", "> [!NOTE]", "one", "two", "", "out", "", "below")
		})
	}

	// right under a quote the line saying the kind would be read into that
	// quote: the empty line stays between them
	e1 := newVimrcEditor(t, "> [!NOTE]", "alpha", "")
	e1.sendKeys("G!q")
	assertBuffer(t, e1, "> [!NOTE]", "alpha", "", "> [!QUESTION]", "")
	if got := vim.GetCursorPosition(); e1.mode != INSERT || got != [2]int{5, 0} {
		t.Errorf("mode %v, cursor %v, want INSERT at [5 0]", e1.mode, got)
	}
	e1.sendKeys("bravo" + escKey)
	assertBuffer(t, e1, "> [!NOTE]", "alpha", "", "> [!QUESTION]", "bravo")

	// at the end of the note there is nothing to keep it apart from
	e0 := newVimrcEditor(t, "above", "")
	e0.sendKeys("j!itext" + escKey)
	assertBuffer(t, e0, "above", "> [!IMPORTANT]", "text")

	// what was begun and not written is taken away by the same key, or made
	// another kind by another
	e := newVimrcEditor(t, "")
	e.sendKeys("!!" + escKey)
	assertBuffer(t, e, "> [!]", "")
	e.sendKeys("!q")
	assertBuffer(t, e, "> [!QUESTION]", "")
	e.sendKeys("!q")
	assertBuffer(t, e, "")

	// and u undoes the beginning, after the text typed into it
	e2 := newVimrcEditor(t, "above", "")
	e2.sendKeys("j!wtext" + escKey)
	assertBuffer(t, e2, "above", "> [!WARNING]", "text")
	for i := 0; i < 5 && len(e2.vbuf.Lines()) > 2; i++ {
		e2.sendKeys("u")
	}
	assertBuffer(t, e2, "above", "")
}

// A ! that no kind's letter follows does nothing, in either mode.
func TestVimrcCalloutMistyped(t *testing.T) {
	note := []string{"alpha", "bravo", "charlie"}
	for _, keys := range []string{"!x", "!d", "!j", "!G", "!" + escKey, "V!x", "Vj!d", "Vj!j", "v!p", "Vj!" + escKey} {
		t.Run(keys, func(t *testing.T) {
			e := newVimrcEditor(t, note...)
			e.sendKeys(keys)
			e.sendKeys(escKey)
			assertBuffer(t, e, note...)
			if e.mode != NORMAL || !vimIsInNormal() {
				t.Errorf("mode %v, vim %v, want NORMAL", e.mode, vim.GetCurrentMode())
			}
		})
	}
}

// There is no time limit between the ! and the letter: nothing is held for
// 'timeoutlen' to run out on. With the pairs mapped ("nnoremap !n") a letter
// that came after a second was vim's: !n said "E35: No previous regular
// expression", which is what Steve got at his first try.
func TestVimrcCalloutKeysHaveNoTimeLimit(t *testing.T) {
	for _, c := range []struct {
		first, letter string
		want          []string
	}{
		{"!", "n", []string{"> [!NOTE]", "alpha", "bravo"}},
		{"Vj!", "q", []string{"> [!QUESTION]", "alpha", "", "bravo"}},
		{"!", "!", []string{"> [!]", "alpha", "bravo"}},
	} {
		t.Run(c.first+c.letter, func(t *testing.T) {
			e := newVimrcEditor(t, "alpha", "", "bravo")
			if c.first == "!" {
				e = newVimrcEditor(t, "alpha", "bravo")
			}
			e.sendKeys(c.first)
			if n := vim.InputPending(); n != 0 {
				t.Errorf("after %q vim holds %d keys for a mapping, which 'timeoutlen' would end", c.first, n)
			}
			if _, waiting := MappingWait(); waiting {
				t.Errorf("after %q the event loop would time a mapping", c.first)
			}
			// and if the time ran out all the same, nothing would come of it
			e.MappingTimeout()
			e.sendKeys(c.letter)
			assertBuffer(t, e, c.want...)
		})
	}

	// a selection made earlier is not the callout's: the ! was typed in NORMAL
	e := newVimrcEditor(t, "alpha", "bravo", "charlie")
	e.sendKeys("Vj!" + escKey + "G!n")
	assertBuffer(t, e, "alpha", "bravo", "> [!NOTE]", "charlie")
}

// The letters are mapped where vim reads a motion, and after any operator
// but ! they are the letters they were: each command does what it does with
// those mappings taken away.
func TestVimrcCalloutLettersAreVimsAfterOtherOperators(t *testing.T) {
	note := []string{"alpha bravo, charlie. delta", "echo (foxtrot golf) hotel", "", "india juliet"}
	state := func(keys string, unmapped bool) (lines []string, cursor [2]int, unnamed string) {
		e := newVimrcEditor(t, note...)
		if unmapped {
			vim.ExecuteCommand("omapclear")
		}
		vim.ExecuteCommand("let @/ = 'golf'")
		e.sendKeys(keys)
		e.sendKeys(escKey)
		return e.vbuf.Lines(), vim.GetCursorPosition(), vim.EvaluateExpression(`@"`)
	}
	for _, keys := range []string{
		"dw", "d2w", "2dw", "dw.", "cwX", "wcwX" + escKey + "w.", "yw$p", "wdiw", "wciwX", "wyiwP", "wdaw",
		"gUiw", "g~w", "wgUw", "dt,", "ct.X", "df,", "jdi(", "jci(X", "jwwdib", "dn", "cnX", "yn", "dip", "yip", "jjdip",
		">ip", "\"adw\"ap", "dwu", "d!", "dq", "qadwqj0@a", "vwd", "viwd", "vipd",
	} {
		t.Run(keys, func(t *testing.T) {
			lines, cursor, unnamed := state(keys, false)
			wantLines, wantCursor, wantUnnamed := state(keys, true)
			if strings.Join(lines, "\n") != strings.Join(wantLines, "\n") {
				t.Errorf("buffer = %q, and with no letters mapped %q", lines, wantLines)
			}
			if cursor != wantCursor {
				t.Errorf("cursor = %v, and with no letters mapped %v", cursor, wantCursor)
			}
			if unnamed != wantUnnamed {
				t.Errorf(`@" = %q, and with no letters mapped %q`, unnamed, wantUnnamed)
			}
		})
	}
}

// The help lists what vimango.vim maps.
func TestHelpNamesTheCalloutKeys(t *testing.T) {
	for _, k := range []string{"!n", "!i", "!q", "!t", "!w", "!!"} {
		if !strings.Contains(editorNormalModeHelp, k) {
			t.Errorf(":help normal does not name %s", k)
		}
	}
}

# Vim commands in the editor: what to try

A list for hands-on testing, in the vimango TUI and in vimango_hybrid's
pop-out editor (the same binary, `vimango --editor`). Three parts:

1. **What works** — vim's own commands, forwarded to libvim.
2. **What is blocked on purpose**, and the message you should get.
3. **What is still missing or wrong.**

It is not exhaustive. 138 of vim's 558 ex commands are forwarded; the
authoritative list is `exAllowed` in `internal/editor/ex_forward.go`, and the reasons for the
rest are `exReasons` in the same file. Written 2026-11-11, after the libvim
work of that day (multi-key mappings, listings, typed search, Ctrl-R, no more
freezes); scrolling added 2026-11-15. `docs/HISTORY.md` has the account of each.

## Before you start

- **`libvim.a` must be current.** Several of these changes link against an old
  library without complaint and are simply missing — or, for `"=` and
  `:echo input('x')`, freeze the editor. Check:

  ```bash
  git -C ~/libvim merge-base --is-ancestor 44d4a6c10 HEAD && echo "libvim is new enough"
  ```

  If not: `./scripts/build-libvim.sh && CGO_ENABLED=1 go build --tags=fts5`.
- **Use a scratch note.** The expected results below are for a note holding
  exactly these five lines, with the cursor on line 1:

  ```
  alpha one
  bravo two
  charlie three
  delta four
  echo five
  ```

  `u` after each command puts it back.
- **Where output goes.** One line of output goes on the message line. More
  than that opens the overlay `:help` uses: Space / `b` page it, Esc closes it.
- **hybrid** drives the same editor. Two differences: `:q` / `:x` end the
  pop-out (the process exiting is how hybrid knows the note was saved), and
  what `:sync` answers. The editor does not sync in either: in hybrid it says
  "sync is handled by the app — use the Sync menu", in the TUI "sync is the
  organizer's: close the note (:x or :q), then :sync". `:test` and `:sync?`
  get the same answer.

## 1. What works

### Editing

| Try | Expect |
|---|---|
| `:s/alpha/ALPHA/` | line 1 changes; nothing is said for one line |
| `:%s/o/0/g` | `5 substitutions on 4 lines` |
| `:g/two/d` and `:v/a/d` | the matching (or non-matching) lines go |
| `:%s/o/0/gc` (refused before 2026-11-21) | the first `o` is marked in orange, the rest in the search colour, and the message line asks `replace with 0 (y/n/a/q/l)?` with the cursor after it. `y` changes it and goes to the next, which shows the change; `n` leaves it; `a` changes all the rest (`… substitutions on … lines`); `l` changes this one and stops; `q`, Esc or Ctrl-C stops. Any other key asks again |
| the same, then `u` | one `u` takes back everything that was accepted |
| `:%s/o/0/gc`, answer `n` to every match | the text is as it was, no mark is left, and the note is not modified |
| `:g/two/s/o/0/gc`, `:%s/o/0/gc \| echo 'done'`, and `:&&` after either | each asks; `done` is said after the last answer |
| `:nnoremap Q :%s/o/0/gc<CR>`, then `Q` | asks; with `<CR>yn` on the end of the mapping, the first two are answered by it |
| resize the window while it asks | the match, the changes so far and the question are all still there |
| `:2,4d` | `3 fewer lines` |
| `:2m0`, `:1t$`, `:1,3j` | move line 2 to the top; copy line 1 to the end; join three lines |
| `:2,3>` | lines 2–3 indented |
| `:%sort!` / `:sort u` | reverse sort; sort and drop duplicates |
| `:%normal A;` | a `;` on the end of every line |
| `:2,3normal Ix` | an `x` at the start of lines 2 and 3 |
| `:u`, `:red`, `:earlier 10s`, `:later 10s` | undo, redo, and by time |
| `:retab`, `:center`, `:left`, `:right` | as in vim |
| `V` then `:` | the line starts with `'<,'>` and the selection is no longer drawn, as in vim; any command above takes it. `<esc>` leaves nothing selected |

### Moving and marking

| Try | Expect |
|---|---|
| `:3`, `:$`, `:42` | the cursor goes to that line (the last, if there are fewer) |
| `:ka` or `:mark a`, then `:'a` | set a mark, return to it |
| `:delmarks a` | the mark is gone from `:marks` |
| `:noh` | search highlighting off until the next search |
| `gj`, `gk` on a row that wraps | down or up one screen line, in the same screen column; `3gj` three. A shorter screen line in between does not lose the column. After `$`, the end of each screen line. `dgj` deletes to there (before 2026-11-11 these did nothing) |
| `g0`, `g$` on a row that wraps | the start and the end of the screen line the cursor is on, not of the row. The end is the last character drawn on that line, which is the space the row is wrapped after. `dg$` deletes to there, `vg$` selects to there; `j` after `g$` keeps that column. `3g$`: the end of the screen line two further down (before 2026-11-15 these went to columns of an 80-wide window nobody sees) |
| `g^`, `gm` | the first non-blank of the screen line; the character half the pane's width along it, or its last when the line is shorter |
| `v`, `V`, Ctrl-V (since 2026-12-17) | the message line says `-- VISUAL --`, `-- VISUAL LINE --` or `-- VISUAL BLOCK --`, bold, as it says `-- INSERT --`. `vV` changes it to the new kind; `gv` says the kind of the selection it brings back. It goes when the selection does: Esc, `y`, `d`, `:`; after `V2jy` the line says `3 lines yanked`, after `c` or a block `I`, `-- INSERT --` |
| `R`, `gR` (since 2026-12-17) | the message line says `-- REPLACE --` or `-- VREPLACE --`, until Esc. The misspelled word being typed over is not marked until then, as in INSERT |
| `i` Ctrl-O, `R` Ctrl-O, `gR` Ctrl-O (since 2026-12-17) | `-- (insert) --`, `-- (replace) --`, `-- (vreplace) --` for the one command, also while it is half typed (`d`, a count); then the mode again, `-- INSERT --`. `i` Ctrl-O `v` says `-- (insert) VISUAL --`, and `V` after it `-- (insert) VISUAL LINE --`. Esc gives the command up and the insert goes on |
| `i` Ctrl-O `:s/a/b/` Enter, `:noh`, `:2`, `:w` (fixed 2026-12-17) | the command is carried out and the insert goes on, `-- INSERT --` on the message line, or what the command said (`E492`, `Line numbering is true`). Before, `:s/a/b/` was typed into the note as text. After a listing (`:marks`) Esc takes the overlay down and ends the insert, as Esc at vim's "Press ENTER" does |
| `ve` Ctrl-G (Select mode; since 2026-12-17) | the selection stays drawn and the message line says `-- SELECT --` (`-- SELECT LINE --` from `V`, `-- SELECT BLOCK --` from Ctrl-V). What is typed next replaces the selection and INSERT begins; Backspace deletes it; a paste replaces it; Ctrl-G again is VISUAL; Esc ends it. Before, the selection went from the screen and the line said nothing |
| `v/word` Enter, or Esc in the middle of typing it | the selection reaches the match (or stays), and the line says `-- VISUAL --` again |
| `v/nowhere` Enter, then `l` | `E486: Pattern not found` in place of the mode, and it stays while the selection moves, as in vim |
| `H`, `M`, `L` | the first, middle and last row on screen, counting only rows shown whole; `3H` the third from the top |
| `$` then `0` (or `^`, `gg`), then `j` | column 1 of the next line. `$j` goes to the end of the next line, also when `$` is the first key typed in the note. `gj` on a row that wraps, then `gg`, then `j`: column 1 (before 2026-11-16 each of these went to the end, or to the column `gj` had been in; on the scratch note try `0$0j`) |

### Scrolling (did nothing before 2026-11-15)

A "row" is a line of the note, however many screen lines it wraps onto. The
view always starts at the top of a row, and moves by whole rows.

| Try | Expect |
|---|---|
| `zt`, `zz`, `zb` | the cursor's row goes to the top, the middle or the bottom of the pane; the cursor does not move |
| `z<CR>`, `z.`, `z-` | the same, and the cursor goes to the first non-blank |
| `50zt` | line 50 at the top, with the cursor on it |
| Ctrl-E, `3` Ctrl-E | the text moves up a row, or three; the cursor stays on its row until that would leave the pane, and then is on the first row shown |
| Ctrl-Y, `3` Ctrl-Y | the text moves down a row, or three; the cursor stays on its row until that would leave the pane, and then is on the last row shown whole |
| Ctrl-D, Ctrl-U | the view moves half a pane, and the cursor as far, so it stays on the same line of the pane; it ends on the first non-blank of its row |
| `5` Ctrl-D, then Ctrl-D and Ctrl-U | five screen lines, and five again: the count is kept |
| Ctrl-D with the end of the note showing | the view stays and the cursor goes half a pane on, to the last row at most; the same with Ctrl-U at the top |
| Ctrl-F or PageDown | a pane on, less two screen lines; the cursor on the top row. With the end of the note showing, its last row goes to the top |
| Ctrl-B or PageUp | a pane back, the cursor on the bottom row |
| PageDown in INSERT | pages, and INSERT goes on |
| `V` Ctrl-D | the selection goes with the cursor |
| `:set nostartofline`, then Ctrl-D | the cursor keeps its column |
| `G` on a long note, a search, `` ` `` to a mark | the last row at the bottom; a row found more than about half a pane away is shown in the middle of the pane, not on its last line |
| `j` onto a paragraph at the bottom of the pane | the view moves until the whole paragraph is shown |

Ctrl-I (or Tab, the same key to a terminal) after Ctrl-O jumps forward
again, as in vim.

| Try | Expect |
|---|---|
| space `b`, space `i`, space `c` on a word | bold, italic, code; the same keys again take it off |
| `ve`, then space `b` | the selection is bold |
| space on its own | after 'timeoutlen' (1 second), the cursor moves right |

### Listings (silent before 2026-11-11)

| Try | Expect |
|---|---|
| `yy` then `:registers` (or `:reg a`, `:display`) | overlay: `--- Registers ---` and a line per register |
| `:marks`, `:jumps`, `:changes` | overlay |
| `:history`, `:history /` | overlay: the commands, or searches, typed so far |
| `:messages` | what vim has said; `:messages clear` empties it |
| `:version` | overlay: `VIM - Vi IMproved 8.1` and the feature list |
| `:map`, `:nmap`, `:imap`, `:abbreviate`, `:command` | what is defined, or `No mapping found` and the like |
| `:1print` / `:1,3print` | line 1 on the message line / three lines in the overlay |
| `:2,3#` and `:1list` | lines with numbers; a line with `$` at its end |
| `:g/a/p` | every line with an `a` |
| `:=` / `:3=` | `5` / `3` |
| `:ascii` (cursor on `a`) | `<a>  97,  Hex 61,  Octal 141` |
| `:set` / `:set ts?` | overlay of options that differ from the default / `tabstop=8` |
| `:let` / `:let g:x` (after `:let g:x = 5`) | overlay of every variable / `g:x  #5` — these used to freeze the editor |
| `:pwd`, `:ls`, `:undolist`, `:autocmd`, `:scriptnames` | as in vim |

`:2,3number` is **not** vim's: `:number` is vimango's own command and toggles
line numbers. Use `:2,3#`.

### Settings, expressions, script

| Try | Expect |
|---|---|
| `:set ignorecase`, `:set nohlsearch`, `:set ts=4` | as in vim |
| `:let g:x = 5 \| echo g:x * 2` | `10` |
| `:echo strftime('%F')` | today's date |
| `:echo 'a' \| echo 'b'` | `a; b` |
| `:echomsg 'kept'` then `:messages` | `kept`, and it is in the list |
| `:call setline(1, 'set by call')` | line 1 replaced |
| `:execute 'normal ggdd'` | line 1 deleted |
| `:silent s/alpha/A/`, `:keeppatterns s/alpha/A/`, `:verbose set ts?` | the modifier is accepted |
| `:zzz` | `E492: Not an editor command: zzz` — vim answers for itself |

### Mappings, abbreviations, commands

Typed at the `:` line they last until the editor closes; put them in
`vimango.vim` to keep them.

| Try | Expect |
|---|---|
| `:nnoremap ,d dd` then `,d` | the line is deleted. `,` alone, then a pause of a second, is vim's `,` |
| `:inoremap jk <Esc>` then `ijk` | back in NORMAL. `j` shows at once; `j` then a pause, or another letter, is a `j` |
| `:inoremap ,d <C-r>=strftime('%F')<CR>` then `i,d` | today's date is inserted |
| `:nnoremap ,s :%s/` then `,s` | the `:` line opens holding `%s/` |
| `:iabbrev teh the` then type `teh ` in INSERT | `the ` |
| `i- one` Enter `two` Enter Enter (from `vimango.vim`) | `- one`, `- two`, then an empty line with no marker: the list is over. The same with `1. ` |
| On `- one`: `otwo` Esc, then `Ozero` Esc, then `.` (from `vimango.vim`) | `- two` below, `- zero` above it, and `.` another `- zero`. On a line that is no list item `o` and `O` open an empty line |
| On an empty item (`- ` and nothing more): `o` or `O` (from `vimango.vim`) | the marker goes and INSERT begins on that line, as Enter there: the list is over, and no line is opened |
| On a line of text: `!n` (from `vimango.vim`) | `> [!NOTE]` above it, and the line as it was: the preview shows it in the callout. `!i` IMPORTANT, `!q` QUESTION, `!t` TIP, `!w` WARNING, `!!` no label (`> [!]`) |
| `Vjj!n` over three lines of text with no blank line among them | `> [!NOTE]` above them and nothing else: text right under a quote is in it, up to the next blank line |
| `Vjj!i` over lines with a blank one among them, or a list, a heading, code | one callout with `> ` in front of every line, and the blank line `>`: markdown needs them there. Blank lines at the ends of the selection are left out |
| With the cursor anywhere in a callout, on a line with a `>` or on the text under it: the same key, then `u`, then another kind's key | the callout is gone, its first line and every `> `; back; the kind is changed. On a quote with no kind the key adds the line that says one |
| On an empty line: `!q`, then `one` Enter `two` Enter Enter `out` | `> [!QUESTION]`, `one`, `two`, an empty line, `out`: the blank line ended the callout. With text right under the empty line the key leaves an empty line before it, and right under another callout one before the new one |
| On `> text`: `A` Enter `more` Enter Enter | `> more` under it, then an empty line: Enter goes on with a quoted line, and on a quoted line with nothing on it ends the quote |
| `!`, wait as long as you like, `n` | the callout: there is no time limit between the two keys, as there is after the leader |
| `!x` in NORMAL, `V!x` | nothing: a `!` with no kind's letter after it does nothing, and the `x` is not carried out |
| `dw`, `diw`, `ct.`, `dn` | vim's, as ever: the kinds' letters are mapped only after a `!` |
| Paste (Cmd-V) a list, or indented code, in INSERT | the text as it was copied: no second marker, no added indentation |
| Paste in NORMAL, with the cursor in a line | the text goes in after the cursor and vim is still in NORMAL; `u` takes it all back, `.` repeats it. Nothing in it runs as a command |
| `viw`, then paste | the text replaces the selection |
| `:` or `/`, then paste something with a line break | it is on the command line as one line, and nothing has run |
| `:command! Hi echo 'hi there'` then `:Hi` | `hi there` |
| `:source vimango.vim` | re-reads it |
| `:r somefile.txt` | the file's text is read *into* the note (reading is allowed; writing is not) |
| `:execute 'while 1 \| endwhile'`, then Ctrl-C | the editor stops being busy, `Interrupted` on the message line, and the next key works. (A `:while` typed on its own is refused: it needs more than one line) |
| `:nmap Q jkQ`, then `Q`, then Ctrl-C | the same: the mapping that types itself again stops |
| `:execute 'cq'` | nothing happens: the editor stays open (it used to end the process without saving) |
| Ctrl-C in NORMAL, with nothing running | nothing is said (vim says "Type :qa! and press <Enter> to abandon all changes", which in vimango would close the note); `3d` then Ctrl-C cancels the `3d` |

### Keys that changed with the same work

| Try | Expect |
|---|---|
| `i` Ctrl-R `0` (after a `yy` or `yiw`) | the yanked text is inserted |
| `i` Ctrl-R `=6*7` Enter | an `=` line opens for the expression; `42` is inserted. Esc there cancels it and INSERT goes on |
| `:s/` Ctrl-R Ctrl-W | the word under the cursor is put on the line |
| `:echo '` Ctrl-R `=6*7` Enter `'` Enter | the `:` line comes back with `42` on it; then `42` |
| `/` Ctrl-R `0` | the yanked text becomes the pattern |
| `"=6*7` Enter `p` | `42` is put — `"=` used to freeze the editor |
| `/one` Enter from the last line | found on line 1, with `search hit BOTTOM, continuing at TOP`, once |
| `/alpha/e` Enter | the cursor on the last `a` of `alpha`; no error |
| `gg`, `/o` Enter, then `/` Enter | the first `o` of line 1, then the next one, on line 2: an empty pattern repeats the last |
| `/two` Enter, then ` `` ` | back where the search started |
| `:set nowrapscan`, `G`, `/alpha` Enter | `E385`, and the cursor has not moved |

### Listings fit the pane (2026-11-20)

| Try | Expect |
|---|---|
| `:digraphs` | as many entries to a line as the pane holds, and none wrapped; narrow the window and run it again: fewer |
| `:let @a = repeat('x', 200)`, then `:registers a` | the register runs to the edge of the box, not to 74 characters |
| `:echo &columns` | the width the box gives a listing, not 80 |

### Keys in INSERT that used to type a control character (fixed 2026-11-20)

| Try | Expect |
|---|---|
| `i` Ctrl-K `a:` | `ä`; Ctrl-K `e'` is `é`, Ctrl-K `Eu` is `€`, Ctrl-K `->` is `→`. `:digraphs` lists them all |
| `:echo '` Ctrl-K `a:` `'` Enter | `ä`: Ctrl-K works on the `:` line too |
| `i` Ctrl-K Esc | the Ctrl-K is cancelled and INSERT goes on |
| `:set digraph`, then `i` `a` Backspace `:` | `ä` |
| `ix` Ctrl-\ Ctrl-N | back in NORMAL, as with Esc |
| `A` Ctrl-N | nothing is inserted; `Completion is not available` |

### Yanks and the clipboard (2026-11-22, macOS)

A yank is also on the system clipboard, and `"+` (or `"*`) is the clipboard.
In vimango_hybrid, try these with two notes open in two pop-outs.

| Try | Expect |
|---|---|
| `yy` in one note, `"+p` in another that was already open | the line is put under the cursor's line |
| `yiw` in one note, `"+p` in the other | the word is put after the cursor |
| `3yy`, then Cmd-V in another program | the three lines, with no line numbers and no frame |
| copy text in another program, then `"+p` | it is put: as lines if it ends in a line end, after the cursor if not |
| `yy`, then `dd` or `x` elsewhere, then `"+p` | what was yanked: a delete does not go to the clipboard |
| `"ayy`, then Cmd-V in another program | what was there before: a yank into a named register stays in vim |
| `"+dd` | the line is cut to the clipboard |
| `i` Ctrl-R `+` | the clipboard's text is inserted |
| copy text in another program, then `p` | vim's own last yank or delete, not the clipboard |

### Saving and closing — vimango's meaning, in any spelling vim accepts

| Try | Expect |
|---|---|
| `:w`, `:wri`, `:up`, `:wa` | the note is written to the database (`:up` only if changed) |
| `:x`, `:wq`, `:exi` | written if changed, then closed |
| `:q`, `:clo`, `:qa` | closed; with unsaved changes, `No write since last change` and it stays open |
| `:q!` | closed without saving |
| `x`, `u`, then `:q` | closed: the note is as saved, and `:x` there writes nothing. So is a word deleted and typed again. Before 2026-11-16 any change, undone or not, left the note modified |
| `x`, `:w`, `u`, then `:q` | `No write since last change`: the undo went back past the save, to a text the database does not hold. Ctrl-R, and `:q` closes |
| `ma` on a line, then a sync that changes the note (`Note N reloaded`), then `'a` | the same line: a reload leaves marks where they were. A mark on a line the new text does not have says `E20: Mark not set` (before 2026-11-21, `E19: Mark has invalid line number`) |
| `x`, `:w`, then a sync that changes the note (`Note N reloaded`), then `u` | nothing changes: the reloaded text is not an edit to undo, and what was done before it is forgotten. Before 2026-11-16 `u` put a line of the old text over the new, and `:x` saved the mixture. What is typed after the reload is undone as usual |

### vimango's own commands

`:spell`, `:suggest` (the same as `z=`), `:number`, `:syntax` (also `:md`
and `:markdown`; `on` or `off`, or a toggle with neither), `:paste` /
`:nopaste`, `:checkstale`, `:help`, `:help normal`. `:sync` is refused, with
where to sync from instead.

## 2. Blocked on purpose

These are refused before vim sees them. The message is
`:<command> is not available in vimango: <reason>` unless shown otherwise.

| Try | Reason given |
|---|---|
| `:w notes.txt` | `:write takes no file name in vimango: it saves the note to the database` |
| `:1,5w` | `:write takes no range in vimango: it saves or closes the whole note` |
| `:noh \| w` | `:write cannot follow another command in vimango; give it on its own` |
| `:sav copy.md`, `:e other.md`, `:e!`, `:file x`, `:mksession`, `:redir > x`, `:wundo x`, `:recover` | it works on files, and a note lives in the database |
| `:sp`, `:vs`, `:new`, `:tabnew`, `:only`, `:bn`, `:b2`, `:bd`, `:wincmd w`, `:diffthis`, `:copen` | vimango shows one note in one window |
| `:vertical …`, `:tab …`, `:browse …`, `:confirm …` | the same: modifiers that ask for a window or a dialog |
| `:cd /tmp`, `:lcd ..` | vimango finds its database and settings relative to the working directory |
| `:!ls`, `:sh`, `:make`, `:grep`, `:vimgrep`, `:terminal` | running other programs from the editor is not supported |
| `:append`, `:insert`, `:change`, `:if 1`, `:while 1`, `:function Foo()`, `:debug …` | it needs more input than one command line |
| `:startinsert`, `:colorscheme x`, `:highlight`, `:fold`, `:sign list`, `:menu`, `:lua …`, `:python …` | libvim has no use for it here |

**Two things vim itself refuses, by whatever route** — typed, in a mapping, in
a sourced file, inside `:execute`:

| Try | Expect |
|---|---|
| `:r !ls`, `:echo system('ls')`, `:execute '!ls'` | `E145: Shell commands and some functionality not allowed in rvim` — vim starts no program |
| `:execute 'w name.txt'`, `:call writefile(['x'], 'name.txt')` | `Writing files is not allowed here`, and no file appears — vim writes no file |

The one file vim does write is the spelling word list (`zg`, `zw`,
`:spellgood`).

### Not blocked, and that is intended

The check reads what you typed. It does not look inside vimscript: `:execute`,
`:normal` and `:call` run what they are given. It guards against habit
(`:w notes.txt`), not against intent. Behind it:

| Try | Expect |
|---|---|
| `:execute 'e other'` | `that command left the note's buffer; vimango went back to it` |
| `:execute 'cd /tmp'` | `that command changed the working directory; vimango changed it back` |
| Ctrl-^ | nothing visible: vim is brought straight back to the note |

## 3. Still missing or wrong

Worth confirming that these fail the way described, and not some other way.

| What | What happens now |
|---|---|
| Ctrl-E, Ctrl-Y at `:s///c`'s question | the question is asked again; in vim they scroll |
| `:echo input('name: ')`, `inputlist()`, `inputsecret()` | returns at once with nothing (`''`, or `0`). It no longer freezes, but a script cannot ask you anything |
| Listings with characters of unusual width | vim pads `:digraphs` by its own count of each character's width, and the columns drift a little where a wide or combining character is drawn otherwise; real vim does the same |
| `:filter /pat/ registers` | refused, with the "one window" reason, which is wrong: libvim could do it now |
| `:highlight`, `:function` (to list) | refused; libvim could list them now |
| `:2,3number` | toggles line numbering (vimango's `:number`) instead of printing lines |
| `:set` | each option arrives as its own message, so the overlay has a `--- Options ---` line followed by them |
| Function keys (F1–F12) | never reach vim: a mapping on `<F5>` can be defined and cannot be triggered. Use a letter or a two-key sequence |
| Ctrl-N, Ctrl-P (completion) in INSERT | nothing is inserted, and the message line says `Completion is not available`: libvim has no completion. Ctrl-X and the Ctrl-X command after it do the same |
| `r` Ctrl-K `a:` in NORMAL | digraphs are read in INSERT and on the `:` line, not after `r`, `f` or `t` |
| Ctrl-\ e on the `:` line | the Ctrl-\ is dropped and `e` is typed |
| `i` Ctrl-V Ctrl-O `.` Esc, then `.` | **freezes the editor** (do not try it on a note with unsaved changes; the recovery file keeps them). vim inserts `^O.` again. A control character typed after Ctrl-V is replayed by `.` as the command it is |
| `feedkeys('…', 'x')` in a script | does nothing; without the `x` the keys are run afterwards |
| `3"ap`, `3"+p` | puts once: a count typed before a register is dropped. `"a3p` and `"+3p` put three times |
| `v$y` in one note, `"+p` in another | put as a whole line: the clipboard holds text and no register type, and text that ends in a line end is taken as lines. A block yanked with Ctrl-V comes back as characters |
| `set clipboard=unnamed` | does nothing: libvim has no 'clipboard' option. Plain `p` never reads the clipboard |
| `gh`, `gH`, `g` Ctrl-H | do nothing; in vim they start Select mode from NORMAL. Not planned for now (2026-12-17). `v`, `V` or Ctrl-V and then Ctrl-G gets there |
| Ctrl-O in Select mode, then a command | the selection stays VISUAL's afterwards; vim goes back to Select mode |
| A register name after Ctrl-R is not shown | vim draws a `"` while it waits; here nothing is drawn until the name is typed |
| After a search, `/pattern` stays on the message line | harmless; vim leaves it there too until something else is said |
| The search match under the cursor | highlighted like the others, not differently |
| `z+`, `z^` | `z+` puts line 41 at the top and `z^` goes to line 1: they are worked out from libvim's own window of 40 lines, not the pane |
| A count to Ctrl-U on the first line, or Ctrl-D on the last | not remembered for the next Ctrl-D: libvim refuses the key there before the editor hears of it |
| Ctrl-D ending two or more screen lines into a wrapped row | on purpose: the cursor goes exactly as far as the view. vim 9.1 moves it one screen line further, so it can be a row lower there |
| `:set scroll=5`, `:set scrolloff=3` | not consulted: give Ctrl-D the count itself; the cursor may be on the first or last row of the pane |
| `H`/`L` and `'scrolloff'` | `H` and `L` go to the top and bottom row exactly, as with `'scrolloff'` 0 |
| Editing a title in the organizer (TUI) | shows none of vim's messages, and expands no mappings |

If something on this page does not behave as written, that is the thing to
report: the command, what the note held, and what was shown.

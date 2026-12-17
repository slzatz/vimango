" vimango.vim -- vimango's vimrc, sourced into libvim at startup.
"
" Mappings here apply to keys typed in the note editor only. A left-hand side
" can be several keys ("inoremap jk <Esc>"); the first waits 'timeoutlen' for
" the rest, as in vim. <C-r> works in an insert-mode right-hand side:
" "inoremap <F5> <C-r>=strftime('%F')<CR>". See vimrc.go.

" The leader: the key that begins vimango's own commands (<Leader>b for bold
" and so on, below). Change it here, and keep it above every mapping that uses
" it: <Leader> is replaced when a mapping is defined, so a mapleader set after
" a mapping does not change that mapping. A space on its own still moves the
" cursor, after waiting 'timeoutlen' to see whether a mapping follows. Use the
" leader only in normal and visual mode: an insert-mode <Leader> mapping would
" make every space typed wait.
let mapleader = " "

" Markdown list markers, by kind: what is recognized after a line's
" indentation, and what is written. Every numbered line gets "1. " -- markdown
" renders 1, 2, 3, and reordering lines never needs renumbering. "*" only counts
" as a bullet with a space after it, so *italic* text is not mistaken for one.
let s:list_pattern = {'bullet': '[-*+] ', 'number': '\d\+[.)] '}
let s:list_marker = {'bullet': '- ', 'number': '1. '}

" Toggle lines first..last as a list of kind ('bullet' or 'number'):
"   - every non-blank line already that kind: the markers come off
"   - otherwise each non-blank line becomes that kind: a line of the other kind
"     has its marker swapped, a plain line gets one, a line already that kind
"     is left as it is
" Blank lines are left alone and indentation is kept. One setline call, so one
" u undoes it.
function! VimangoToggleList(first, last, kind) abort
  let other = a:kind ==# 'bullet' ? 'number' : 'bullet'
  let mine = '^\s*\zs' . s:list_pattern[a:kind]
  let theirs = '^\s*\zs' . s:list_pattern[other]
  let marker = s:list_marker[a:kind]

  let lines = getline(a:first, a:last)
  let all_mine = 1
  let any_content = 0
  for l in lines
    if l =~ '\S'
      let any_content = 1
      if l !~ mine
        let all_mine = 0
      endif
    endif
  endfor
  if !any_content
    return
  endif

  let out = []
  for l in lines
    if l !~ '\S'
      call add(out, l)
    elseif all_mine
      call add(out, substitute(l, mine, '', ''))
    elseif l =~ mine
      call add(out, l)
    elseif l =~ theirs
      call add(out, substitute(l, theirs, marker, ''))
    else
      call add(out, substitute(l, '^\s*\zs', marker, ''))
    endif
  endfor
  if out !=# lines
    call setline(a:first, out)
  endif
endfunction

" Visual mode: toggle the selected lines as a bulleted (-) or numbered (#) list.
xnoremap - :<C-u>call VimangoToggleList(line("'<"), line("'>"), 'bullet')<CR>
xnoremap # :<C-u>call VimangoToggleList(line("'<"), line("'>"), 'number')<CR>

" The start of a quoted line: its indentation, and each > with the space after
" it (a quote in a quote has two).
let s:quote_lead = '^\s*\%(> \?\)\+'

" A line as a list item of either kind: [all that matched, the indentation, the
" marker with its space], or [] if the line is not one.
function! s:ListItem(line) abort
  let m = matchlist(a:line, '^\(\s*\)\(' . s:list_pattern.bullet . '\|' . s:list_pattern.number . '\)')
  return empty(m) ? [] : m[0:2]
endfunction

" Insert mode: Enter on a list item starts the next item, with the same marker
" after the same indentation ('autoindent' supplies the indentation when it is
" set). Enter on an item with nothing in it ends the list: the marker goes and
" the line is left empty. With the cursor inside the marker, or on a line that
" is not a list item, Enter is just Enter.
"
" The marker is repeated as it is written, so a list numbered "1. " throughout
" stays that way.
"
" A quoted line is continued the same way: Enter on "> text" starts the next
" line with "> ", and Enter on a quoted line with nothing on it ends the
" quote, leaving the line empty. A list item in a quote ("> - text") is both:
" the next line is an item in the quote, and an empty item ends the list and
" stays in the quote. The line that says a callout's kind ("> [!NOTE]", below)
" is the exception: the text under it needs no >, so Enter there is Enter.
"
" Pasted text is not typed, so this does not see it: vimango asks the terminal
" to mark a paste (bracketed paste; paste.go) and puts the text in as it is.
" Only in a terminal that cannot mark one does a pasted list get a second
" marker on every line, and there :paste, which turns mappings off, avoids it.
function! VimangoEnter() abort
  let line = getline('.')
  if line =~ s:callout_head
    return "\<CR>"
  endif
  let quote = matchstr(line, s:quote_lead)
  let m = s:ListItem(strpart(line, strlen(quote)))
  " what the next line begins with: the quote, and the item's marker
  let lead = quote . (empty(m) ? '' : m[0])
  if lead ==# '' || col('.') <= strlen(lead)
    return "\<CR>"
  endif
  if strpart(line, strlen(lead)) !~ '\S'
    return "\<C-o>0\<C-o>D" . (empty(m) ? '' : quote)
  endif
  return "\<CR>" . (&autoindent ? substitute(lead, '^\s*', '', '') : lead)
endfunction
inoremap <expr> <CR> VimangoEnter()

" Normal mode: o and O on a list item do what Enter does at the end of one.
" They open the new line as an item, with the same marker after the same
" indentation; on an item with nothing in it they end the list instead: no
" line is opened, the marker goes, and the insert begins on the emptied line.
" On any other line they are vim's o and O.
"
" The marker is typed text of the insert o begins, so a count gives that many
" items (3o), . repeats the item, and one u takes it back.
"
" Ending the list is <Home> and then C into the black hole register: <Home>
" and not 0, which after a count would be one more digit of it (3o would be
" 30C), where <Home> takes the count and ignores it; and "_ so that the marker
" does not replace what was yanked.
function! VimangoListOpen(key) abort
  let line = getline('.')
  let m = s:ListItem(line)
  if empty(m)
    return a:key
  endif
  if strpart(line, strlen(m[0])) !~ '\S'
    return "\<Home>\"_C"
  endif
  return a:key . (&autoindent ? m[2] : m[0])
endfunction
nnoremap <expr> o VimangoListOpen('o')
nnoremap <expr> O VimangoListOpen('O')

" ---------------------------------------------------------------------------
" Callouts.
"
" A callout is a quote whose first line says what kind it is, which the
" preview shows as a tinted box with that label:
"
"   > [!NOTE]
"   The text, which needs no > while it is one run of lines of text.
"
" ! and the kind's letter make one: !n NOTE, !i IMPORTANT, !q QUESTION, !t TIP,
" !w WARNING, and !! the one with no label, "> [!]". There is no hurry between
" the two keys (how they are read is at the end of this section).
"
"   - on text, in normal mode the line the cursor is on and in visual mode the
"     selected lines: a line saying the kind goes in above. Lines of text one
"     after the other are left as they are, since markdown reads them into the
"     quote (below). Anything else -- a blank line among them, a list, a
"     heading, code -- and every line is quoted, after the indentation the
"     lines share, a blank line too: the quote would end there otherwise.
"   - in a quote, wherever in it the cursor or the selection is, the whole
"     quote: the same key again takes the callout away, its first line and
"     any > of the others; another kind's key changes the kind; a quote that
"     says no kind gets the line that says one.
"   - on an empty line: the callout is begun, "> [!NOTE]" and an empty line
"     under it, and the insert that writes it. A blank line ends it.
"
" One u undoes any of them.
"
" What markdown reads into a quote without a >: a line of text right under a
" line of the quote that is text itself ("lazy continuation"). So a quote goes
" on to the next blank line, or to a line that begins something else. The
" rules here are a little stricter than markdown's, so that a line left
" without its > is never one markdown would leave out.

" A quoted line, up to its text; and a callout's first line, whose kind is \1
" (nothing for "> [!]"). Any word counts as a kind here, so that one the
" preview does not know can be changed to one it does.
let s:quote = '^\s*> \?'
let s:callout_head = '^\s*> \?\[!\(\a*\)\]\s*$'

" What a line begins with, after its indentation, when it is not the text of
" a paragraph: a heading, a list item, a quote, a code fence, HTML, a table,
" a rule, the line under a heading. (Any numbered item: goldmark ends a quote
" at "2." too, where CommonMark asks for "1.".) And those of them that no
" text can run on from.
let s:rule = '\%([-_*]\s*\)\{3,}$\|=\+\s*$'
let s:not_text = '^\%(#\{1,6}\%(\s\|$\)\|[-+*]\%(\s\|$\)\|\d\+[.)]\%(\s\|$\)\|>\|```\|\~\~\~\|<\||\|' . s:rule . '\)'
let s:no_paragraph = '^\%(#\{1,6}\%(\s\|$\)\|```\|\~\~\~\|' . s:rule . '\)'

function! s:IsText(line) abort
  return a:line =~ '\S' && substitute(a:line, '^\s*', '', '') !~ s:not_text
endfunction

" Whether text on the next line, with no > of its own, is in the quote this
" line is in: the line has text that a paragraph can go on from.
function! s:GoesOn(line) abort
  let text = substitute(substitute(a:line, s:quote, '', ''), '^\s*', '', '')
  return text =~ '\S' && text !~ s:no_paragraph
endfunction

" The quote line lnum is in, as [its first line, its last], or [] if the line
" is in none. A line with no > is in the quote above it when it is text and
" text runs on to it from a line with one.
function! s:QuoteAround(lnum) abort
  let line = getline(a:lnum)
  if line !~ s:quote && !s:IsText(line)
    return []
  endif
  let top = line =~ s:quote ? a:lnum : 0
  let i = a:lnum
  while i > 1
    let above = getline(i - 1)
    if above =~ s:quote
      if getline(i) !~ s:quote && !s:GoesOn(above)
        break
      endif
      let top = i - 1
    elseif !s:IsText(above)
      break
    endif
    let i -= 1
  endwhile
  if top == 0
    return []
  endif
  let last = a:lnum
  while last < line('$')
    let below = getline(last + 1)
    if below !~ s:quote && !(s:IsText(below) && s:GoesOn(getline(last)))
      break
    endif
    let last += 1
  endwhile
  return [top, last]
endfunction

function! s:InAQuote(lnum) abort
  return a:lnum >= 1 && !empty(s:QuoteAround(a:lnum))
endfunction

" The quote first..last is given the kind, or loses it.
function! s:CalloutOfQuote(first, last, marker, kind) abort
  let head = getline(a:first)
  let m = matchlist(head, s:callout_head)
  if empty(m)
    call append(a:first - 1, matchstr(head, '^\s*') . '> ' . a:marker)
  elseif m[1] !=? a:kind
    call setline(a:first, substitute(head, '\[!\a*\]', a:marker, ''))
  else
    let body = []
    for l in getline(a:first + 1, a:last)
      call add(body, substitute(l, s:quote, matchstr(l, '^\s*'), ''))
    endfor
    silent execute a:first . 'delete _'
    if !empty(body)
      call setline(a:first, body)
    endif
  endif
endfunction

function! VimangoCallout(first, last, kind) abort
  let marker = '[!' . a:kind . ']'

  if match(getline(a:first, a:last), '\S') < 0
    " under a callout that was begun and not written, the key is that
    " callout's: the same one takes it away again
    if a:first == a:last && a:first > 1 && getline(a:first - 1) =~ s:callout_head
      call s:CalloutOfQuote(a:first - 1, a:first - 1, marker, a:kind)
      return
    endif
    " an empty line: the callout is begun, and kept apart from text under
    " it, and from a quote right above it, which it would be read into
    let at = a:first
    if s:InAQuote(at - 1)
      call append(at, '')
      let at += 1
    endif
    call setline(at, '> ' . marker)
    call append(at, getline(at + 1) =~ '\S' ? ['', ''] : [''])
    call cursor(at + 1, 1)
    startinsert
    return
  endif

  " blank lines at either end of a selection are not part of it
  let [first, last] = [a:first, a:last]
  while getline(first) !~ '\S'
    let first += 1
  endwhile
  while getline(last) !~ '\S'
    let last -= 1
  endwhile

  let quote = s:QuoteAround(first)
  if !empty(quote)
    call s:CalloutOfQuote(quote[0], quote[1], marker, a:kind)
    return
  endif

  " the indentation the lines share: the least any of them has
  let lines = getline(first, last)
  let indent = matchstr(lines[0], '^\s*')
  for l in lines
    let w = matchstr(l, '^\s*')
    if l =~ '\S' && strlen(w) < strlen(indent)
      let indent = w
    endif
  endfor

  " lines of text, one after the other and indented alike, need no >
  let text = 1
  for l in lines
    if !s:IsText(l) || matchstr(l, '^\s*') !=# indent
      let text = 0
    endif
  endfor
  if !text
    let out = []
    for l in lines
      call add(out, l =~ '\S' ? indent . '> ' . strpart(l, strlen(indent)) : indent . '>')
    endfor
    call setline(first, out)
  endif
  " right under a quote the line saying the kind would be read into that
  " quote: a blank line keeps the two apart
  call append(first - 1, (s:InAQuote(first - 1) ? [''] : []) + [indent . '> ' . marker])
endfunction

" How the two keys are read: with no time limit between them. Mappings of the
" pairs ("nnoremap !n") gave the letter 'timeoutlen', a second, to follow the
" !, which is a shifted key with the letter to find after it. Too slow, and vim
" took both for its own: !n is "filter as far as the next match", and said
" "E35: No previous regular expression".
"
" So the ! is left to be vim's operator, which waits for its motion as long
" as it takes, and the letters are mapped where a motion is read: after a !
" (v:operator) the letter gives the operator up and makes the callout, and
" after any other operator it is the letter it always was (dw, diw, ct.). In
" visual mode the ! ends the selection first, and the callout is made of the
" lines that were selected. A ! with any other key after it does nothing:
" vim's ! filters lines through a program, which vimango does not do.
let s:callout_of_selection = 0
function! VimangoCalloutBang(visual) abort
  let s:callout_of_selection = a:visual
  return a:visual ? "\<Esc>!" : '!'
endfunction
nnoremap <expr> ! VimangoCalloutBang(0)
xnoremap <expr> ! VimangoCalloutBang(1)

function! VimangoCalloutLetter(key, kind) abort
  if v:operator !=# '!'
    return a:key
  endif
  let lines = s:callout_of_selection ? 'line("''<"), line("''>")' : 'line("."), line(".")'
  return "\<Esc>:call VimangoCallout(" . lines . ", '" . a:kind . "')\<CR>"
endfunction
onoremap <expr> n VimangoCalloutLetter('n', 'NOTE')
onoremap <expr> i VimangoCalloutLetter('i', 'IMPORTANT')
onoremap <expr> q VimangoCalloutLetter('q', 'QUESTION')
onoremap <expr> t VimangoCalloutLetter('t', 'TIP')
onoremap <expr> w VimangoCalloutLetter('w', 'WARNING')
onoremap <expr> ! VimangoCalloutLetter('!', '')

" ---------------------------------------------------------------------------
" Bold, italic, code.
"
" <Leader>b (bold **), <Leader>i (italic *), <Leader>c (code `): in normal
" mode they act on the word under the cursor, in visual mode on the selection
" (one line). Pressing the same keys again takes the decoration off; a
" different decoration replaces it (<Leader>i on **word** gives *word*).
"
" This is plain string editing on the line -- never iw or gv. After a
" decoration the text has moved, so vim's word motions and the '< '> marks no
" longer describe it; computing the span here is what makes toggling back off
" work.

" A word for decoration runs up to whitespace or sentence punctuation. * and `
" are deliberately not breaks, so with the cursor anywhere on **word** the word
" is the whole **word** -- markers included -- and the key toggles it off.
let s:word_break = '[[:space:].,;:!?()\[\]{}"<>/\\|]'
let s:is_marker = '[*`]'

" The marker t is wrapped in, if any. ** is tried before *, which is its prefix.
function! s:WrappedIn(t) abort
  for m in ['**', '*', '`']
    let n = len(m)
    if len(a:t) > 2 * n && strpart(a:t, 0, n) ==# m && strpart(a:t, len(a:t) - n) ==# m
      return m
    endif
  endfor
  return ''
endfunction

" Toggle marker on bytes [b, e) of line lnum, then put the cursor on the first
" character of the text, so pressing the key again finds it.
function! s:DecorateSpan(lnum, b, e, marker) abort
  let s = getline(a:lnum)
  let [b, e] = [a:b, a:e]
  " widen across markers just outside the span, in matched pairs, so a word
  " selected or found without its decoration still toggles
  while b > 0 && e < len(s) && s[b - 1] =~ s:is_marker && s[e] =~ s:is_marker
    let b -= 1
    let e += 1
  endwhile

  let t = strpart(s, b, e - b)
  let had = s:WrappedIn(t)
  let inner = substitute(t, '^[*`]*\|[*`]*$', '', 'g')
  if inner ==# ''
    return
  endif
  let new = had ==# a:marker ? inner : a:marker . inner . a:marker
  call setline(a:lnum, strpart(s, 0, b) . new . strpart(s, e))
  call cursor(a:lnum, b + 1 + (had ==# a:marker ? 0 : len(a:marker)))
endfunction

" mode: 'n' for the word under the cursor, or visualmode() for the selection.
function! VimangoDecorate(marker, mode) abort
  if a:mode ==# 'n'
    let lnum = line('.')
    let s = getline(lnum)
    let c = col('.') - 1
    if c >= len(s) || s[c] =~ s:word_break
      return
    endif
    let b = c
    while b > 0 && s[b - 1] !~ s:word_break
      let b -= 1
    endwhile
    let e = c + 1
    while e < len(s) && s[e] !~ s:word_break
      let e += 1
    endwhile
    call s:DecorateSpan(lnum, b, e, a:marker)
    return
  endif

  let lnum = line("'<")
  if line("'>") != lnum
    return
  endif
  let s = getline(lnum)
  if a:mode ==# 'V'
    " the whole line, less its indentation and trailing blanks
    let b = match(s, '\S')
    let e = len(substitute(s, '\s*$', '', ''))
  else
    let b = col("'<") - 1
    " '> is the first byte of the last character; take all of its bytes
    let e = col("'>") - 1 + len(matchstr(strpart(s, col("'>") - 1), '^.'))
    let e = min([e, len(s)])
  endif
  if b < 0 || e <= b
    return
  endif
  call s:DecorateSpan(lnum, b, e, a:marker)
endfunction

nnoremap <Leader>b :<C-u>call VimangoDecorate('**', 'n')<CR>
nnoremap <Leader>i :<C-u>call VimangoDecorate('*', 'n')<CR>
nnoremap <Leader>c :<C-u>call VimangoDecorate('`', 'n')<CR>
xnoremap <Leader>b :<C-u>call VimangoDecorate('**', visualmode())<CR>
xnoremap <Leader>i :<C-u>call VimangoDecorate('*', visualmode())<CR>
xnoremap <Leader>c :<C-u>call VimangoDecorate('`', visualmode())<CR>

" ---------------------------------------------------------------------------
" Spell checking (:spell toggles it; see spellcheck.go).
"
" No capital check: vim otherwise flags a lowercase first word after a blank
" line or a sentence end, which notes are full of. Misspellings are still
" highlighted.
set spellcapcheck=

" Unknown words written with capitals are names, not misspellings: not
" highlighted, and ]s [s skip them.
"   noallcaps    capitals only: NASA, MP3
"   nomixedcase  a capital after the first letter: iOS, GitHub, NASA's, PDFs
" A word capitalized only at its start (Smith) is still checked; zg adds it.
" Both values are the libvim fork's own; :syntax and @NoSpell are not available
" (libvim has no syntax engine).
set spelloptions=noallcaps,nomixedcase

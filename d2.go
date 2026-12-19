package main

import (
	"fmt"
	"html/template"
	"io"
	"os"

	"github.com/slzatz/vimango/internal/frontmatter"
)

// A D2 diagram: a note whose text is D2 (https://d2lang.com), the language a
// diagram is written in, and not markdown. What makes a note one is a "d2"
// key at the top level of its frontmatter,
//
//	---
//	d2: true
//	---
//	user -> app: asks
//	app -> db: reads
//
// and everything after the frontmatter is the diagram, as typed. Only
// "d2: false" says no. The diagram's own settings are D2's and are written
// in D2 (vars.d2-config: its theme, layout, sketch), so the key holds none.
//
// vimango draws no diagram. As for a Marp deck (marp.go) and a markmap
// (markmap.go), the note's --render-html page says what it is, in its head,
// and the host (vimango_hybrid) shows the diagram in place of the page, drawn
// by the d2 command from the text --d2-source gives it. Three things here
// follow from the text not being markdown:
//
//   - The page shows it as code, one block, where markdown would run its
//     lines together and make a heading of each "#" comment. That page is
//     what the host shows when asked for the text, and what a PDF prints.
//   - No Google Drive image is looked for in it.
//   - The editor opens such a note with its markdown highlighting off
//     (internal/editor, plainAtOpen), for the same reason.
//
// A note is shown one way: one with "marp: true" is a deck and one with a
// "markmap" key a map, whatever else its frontmatter says.

// d2Meta is in the <head> of a --render-html page whose note is a D2
// diagram, and in no other page. Ahead of <title>, as marpDeckMeta is and
// for its reason: nothing from the note comes before it, so a host looks in
// the head only and a note quoting the tag is not mistaken for a diagram.
const d2Meta = `<meta name="vimango-d2" content="true">`

// isD2 reports whether a block frontmatter.Split returned makes its note a
// D2 diagram.
func isD2(block string) bool {
	return frontmatter.HasKey(block, "d2")
}

// d2Source is the D2 in a note: its text after the frontmatter, or all of
// it if it has none. Asked of any note, marked as a diagram or not, since a
// host may be told to draw one that is not (an image that names it); what
// is not D2 is d2's to refuse.
func d2Source(note string) string {
	if _, rest, ok := frontmatter.Split(note); ok {
		return rest
	}
	return note
}

// d2CodeHTML is a diagram's text in a --render-html page: one block of code,
// in the class goldmark gives a fenced block that names its language.
func d2CodeHTML(source string) string {
	return `<pre><code class="language-d2">` + template.HTMLEscapeString(source) + "</code></pre>\n"
}

// DetermineD2Source returns the note id passed to --d2-source, or -1 if the
// flag is absent.
func DetermineD2Source(args []string) int {
	return noteIDFlag(args, "--d2-source")
}

// RunD2Source prints the D2 of note <id> (d2Source) and returns a process
// exit code. Headless, as --render-markdown is, and for the same kind of
// host: one that hands the text to a tool of its own, here the d2 command.
// Printed here and not worked out by the host so that what frontmatter is
// stays one rule, internal/frontmatter's.
func RunD2Source(id int) int {
	return printD2Source(id, os.Stdout, os.Stderr)
}

// printD2Source is --d2-source itself. It builds no App and asks nothing of
// Google Drive: the text is the row's.
func printD2Source(id int, stdout, stderr io.Writer) int {
	config, err := loadConfig("config.json")
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not open databases: %v\n", err)
		return 1
	}
	notes, err := openStore(config)
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not open databases: %v\n", err)
		return 1
	}
	defer notes.Close()

	_, note, err := notes.TitleAndNote(id)
	if err != nil {
		fmt.Fprintf(stderr, "Error: no note with id %d: %v\n", id, err)
		return 1
	}
	fmt.Fprint(stdout, d2Source(note))
	return 0
}

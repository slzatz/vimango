package main

import "github.com/slzatz/vimango/internal/frontmatter"

// A markmap: a note meant to be read as a mind map, drawn from its headings
// and list items by markmap (https://markmap.js.org). What makes a note one
// is a "markmap" key at the top level of its frontmatter, which is where
// markmap itself reads a map's options:
//
//	---
//	markmap:
//	  foldLevel: 2
//	---
//
// or "markmap: true" for a map with none. Only "markmap: false" says no.
//
// vimango draws no map. Like a Marp deck (marp.go), the note's --render-html
// page says what it is, in its head, and the host (vimango_hybrid) shows the
// map in place of the page. The page itself is the note as text, which is
// what the host shows when asked for the text, and what a PDF export prints.

// markmapMeta is in the <head> of a --render-html page whose note is a
// markmap, and in no other page. Ahead of <title>, as marpDeckMeta is and for
// its reason: nothing from the note comes before it, so a host looks in the
// head only and a note quoting the tag is not mistaken for a map.
const markmapMeta = `<meta name="vimango-markmap" content="true">`

// isMarkmap reports whether a block frontmatter.Split returned makes its
// note a markmap: a "markmap" key at its top level, with any value but
// "false" (frontmatter.HasKey, which says why it is a rule about lines and
// not asked of frontmatter.Parse).
func isMarkmap(block string) bool {
	return frontmatter.HasKey(block, "markmap")
}

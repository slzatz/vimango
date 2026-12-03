package main

import (
	"strings"
	"testing"
)

func TestIsMarkmap(t *testing.T) {
	for fm, want := range map[string]bool{
		"---\nmarkmap: true\n---\n":                                        true,
		"---\nmarkmap:\n  foldLevel: 2\n---\n":                             true,
		"---\nmarkmap:\n---\n":                                             true,
		"---\ntitle: x\nmarkmap:   # options below\n  theme: cards\n---\n": true,
		"---\r\nmarkmap:\r\n  foldLevel: 2\r\n---\r\n":                     true,
		"---\nmarkmap: true # a map\n---\n":                                true,
		"---\n# a comment Parse declines\nmarkmap: true\n---":              true,
		"---\nmarkmap: false\n---\n":                                       false,
		"---\nmarkmap: false  # not yet\n---\n":                            false,
		"---\nname: x\nmetadata:\n  markmap: true\n---\n":                  false,
		"---\ndescription: put markmap: true at the top\n---\n":            false,
		"---\nmarkmaps: true\n---\n":                                       false,
		"---\nmarkmap:true\n---\n":                                         false,
	} {
		if got := isMarkmap(fm); got != want {
			t.Errorf("isMarkmap(%q) = %v, want %v", fm, got, want)
		}
	}
}

// A markmap's page says so in its head, for the host (markmapMeta); no other
// page does, whatever its text holds, and a deck is a deck.
func TestMarkmapMeta(t *testing.T) {
	quoted := "`" + markmapMeta + "`\n\n" + markmapMeta + "\n"
	for note, want := range map[string]bool{
		"---\nmarkmap: true\n---\n# Root\n":                     true,
		"---\nmarkmap:\n  foldLevel: 2\n---\n# Root\n":          true,
		"---\nmarkmap: false\n---\n# Root\n":                    false,
		"---\nmetadata:\n  markmap: true\n---\n":                false,
		"markmap: true\n\n# Not frontmatter\n":                  false,
		"# A note about maps\n\n" + quoted:                      false,
		"---\nmarkmap: true\n---\n" + quoted:                    true,
		"---\nmarp: true\nmarkmap:\n  foldLevel: 2\n---\n# S\n": false,
	} {
		out, err := htmlRenderer{}.render("t", note)
		if err != nil {
			t.Fatal(err)
		}
		head := out[:strings.Index(out, "</head>")]
		if got := strings.Contains(head, markmapMeta); got != want {
			t.Errorf("%q: markmap meta in head = %v, want %v", note, got, want)
		}
		if n := strings.Count(head, "vimango-markmap"); n > 1 {
			t.Errorf("%q: markmap meta %d times in head", note, n)
		}
	}
	// The note that is both is a deck, and says only that.
	out, err := htmlRenderer{}.render("t", "---\nmarp: true\nmarkmap: true\n---\n# S\n")
	if err != nil {
		t.Fatal(err)
	}
	if head := out[:strings.Index(out, "</head>")]; !strings.Contains(head, marpDeckMeta) {
		t.Errorf("a deck with a markmap key lost its deck meta")
	}
}

package frontmatter

import "testing"

func TestHasKey(t *testing.T) {
	for _, tc := range []struct {
		block, key string
		want       bool
	}{
		{"---\nd2: true\n---\n", "d2", true},
		{"---\nd2:\n---\n", "d2", true},
		{"---\nd2:\n  layout: elk\n---\n", "d2", true},
		{"---\ntitle: x\nd2: true # a diagram\n---\n", "d2", true},
		{"---\r\nd2: true\r\n---\r\n", "d2", true},
		{"---\n# a comment Parse declines\nd2: true\n---", "d2", true},
		{"---\nd2: false\n---\n", "d2", false},
		{"---\nd2: false  # not yet\n---\n", "d2", false},
		{"---\nmetadata:\n  d2: true\n---\n", "d2", false},
		{"---\ndescription: put d2: true at the top\n---\n", "d2", false},
		{"---\nd2s: true\n---\n", "d2", false},
		{"---\nd2:true\n---\n", "d2", false},
		{"---\nxd2: true\n---\n", "d2", false},
		// a key is taken as written, whatever it means to a regexp
		{"---\na.b: true\n---\n", "a.b", true},
		{"---\naxb: true\n---\n", "a.b", false},
	} {
		if got := HasKey(tc.block, tc.key); got != tc.want {
			t.Errorf("HasKey(%q, %q) = %v, want %v", tc.block, tc.key, got, tc.want)
		}
	}
}

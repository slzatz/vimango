package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestIsD2(t *testing.T) {
	for fm, want := range map[string]bool{
		"---\nd2: true\n---\n":                       true,
		"---\nd2:\n---\n":                            true,
		"---\ntitle: x\nd2: true # a diagram\n---\n": true,
		"---\nd2: false\n---\n":                      false,
		"---\nmetadata:\n  d2: true\n---\n":          false,
		"---\nd2s: true\n---\n":                      false,
	} {
		if got := isD2(fm); got != want {
			t.Errorf("isD2(%q) = %v, want %v", fm, got, want)
		}
	}
}

// A diagram's page says so in its head, for the host (d2Meta); no other page
// does, whatever its text holds. A note that is also a deck or a map is that.
func TestD2Meta(t *testing.T) {
	quoted := "`" + d2Meta + "`\n\n" + d2Meta + "\n"
	for note, want := range map[string]bool{
		"---\nd2: true\n---\nx -> y\n":                true,
		"---\nd2:\n---\nx -> y\n":                     true,
		"---\nd2: false\n---\nx -> y\n":               false,
		"---\nmetadata:\n  d2: true\n---\n":           false,
		"d2: true\n\nx -> y\n":                        false,
		"# A note about diagrams\n\n" + quoted:        false,
		"---\nmarp: true\nd2: true\n---\n# S\n":       false,
		"---\nmarkmap: true\nd2: true\n---\n# Root\n": false,
	} {
		out, err := htmlRenderer{}.render("t", note)
		if err != nil {
			t.Fatal(err)
		}
		head := out[:strings.Index(out, "</head>")]
		if got := strings.Contains(head, d2Meta); got != want {
			t.Errorf("%q: d2 meta in head = %v, want %v", note, got, want)
		}
		if n := strings.Count(head, "vimango-d2"); n > 1 {
			t.Errorf("%q: d2 meta %d times in head", note, n)
		}
	}
	// The note that is a deck too is a deck, and one that is a map too a map.
	out, err := htmlRenderer{}.render("t", "---\nmarp: true\nd2: true\n---\n# S\n")
	if err != nil {
		t.Fatal(err)
	}
	if head := out[:strings.Index(out, "</head>")]; !strings.Contains(head, marpDeckMeta) {
		t.Errorf("a deck with a d2 key lost its deck meta")
	}
	out, err = htmlRenderer{}.render("t", "---\nmarkmap: true\nd2: true\n---\n# Root\n")
	if err != nil {
		t.Fatal(err)
	}
	if head := out[:strings.Index(out, "</head>")]; !strings.Contains(head, markmapMeta) {
		t.Errorf("a map with a d2 key lost its map meta")
	}
}

// A diagram's text is D2 and is shown as code: its lines kept, a "#" comment
// no heading, "*" no emphasis, a gdrive: address no image, and what HTML
// would read as a tag written out. The frontmatter is still the card.
func TestD2PageShowsTheTextAsCode(t *testing.T) {
	const d2 = "# the people\nuser -> app: *asks*\napp -> db: <reads> & waits\nimg: ![x](gdrive:abcABCabcABCabcABCabcABCabc01)\n"
	out, err := htmlRenderer{}.render("t", "---\nd2: true\n---\n"+d2)
	if err != nil {
		t.Fatal(err)
	}
	want := `<pre><code class="language-d2"># the people
user -&gt; app: *asks*
app -&gt; db: &lt;reads&gt; &amp; waits
img: ![x](gdrive:abcABCabcABCabcABCabcABCabc01)
</code></pre>`
	if !strings.Contains(out, want) {
		t.Errorf("the page lacks the text as code:\n%s", out[strings.Index(out, "<body>"):])
	}
	for _, not := range []string{"<h1", "<em>", "img-placeholder", "<img"} {
		if strings.Contains(out[strings.Index(out, "<body>"):], not) {
			t.Errorf("the page has %q: the text was read as markdown", not)
		}
	}
	if !strings.Contains(out, `class="frontmatter"`) {
		t.Error("the frontmatter is not shown as its card")
	}

	// the same text in a note that is not a diagram is markdown, as ever
	out, err = htmlRenderer{}.render("t", d2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<h1") || strings.Contains(out, "language-d2") {
		t.Error("a note with no d2 key was not rendered as markdown")
	}
}

func TestD2Source(t *testing.T) {
	for note, want := range map[string]string{
		"---\nd2: true\n---\nx -> y\n": "x -> y\n",
		"---\nd2: true\n---\n":         "",
		"---\ntitle: t\n---\nx -> y":   "x -> y",
		"x -> y\n":                     "x -> y\n",
		"---\nx -> y\n":                "---\nx -> y\n", // a rule and no frontmatter
		"":                             "",
	} {
		if got := d2Source(note); got != want {
			t.Errorf("d2Source(%q) = %q, want %q", note, got, want)
		}
	}
}

// --d2-source prints the D2 in a note and nothing else; what goes wrong is
// said on stderr and in the exit code. It builds no App.
func TestPrintD2Source(t *testing.T) {
	id := renderWorkspace(t, "", "A diagram", "---\nd2: true\n---\nuser -> app\n# a comment\n")
	prev := app
	app = nil
	t.Cleanup(func() { app = prev })

	var stdout, stderr bytes.Buffer
	if code := printD2Source(id, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d; stderr: %s", code, stderr.String())
	}
	if got, want := stdout.String(), "user -> app\n# a comment\n"; got != want {
		t.Errorf("the source: %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr: %q", stderr.String())
	}
	if app != nil {
		t.Error("printing the source made an App")
	}

	if got := DetermineD2Source([]string{"vimango", "--d2-source", "5"}); got != 5 {
		t.Errorf("--d2-source 5: note %d", got)
	}
	if got := DetermineD2Source([]string{"vimango", "--render-html", "5"}); got != -1 {
		t.Errorf("--render-html read as --d2-source %d", got)
	}
	if !validFlags["--d2-source"] {
		t.Error("--d2-source is not a valid flag")
	}

	stdout.Reset()
	if code := printD2Source(id+1000, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no note with id") {
		t.Errorf("a note that is not there: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if err := os.Remove("config.json"); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := printD2Source(id, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "could not open databases") {
		t.Errorf("no config.json: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

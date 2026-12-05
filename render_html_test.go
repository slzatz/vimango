package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/localdb"
)

// renderWorkspace is a directory as --render-html finds one: a config.json
// naming a vimango.db that holds one note with this text, and no Drive
// sign-in. The test runs in it, and gets the note's id.
func renderWorkspace(t *testing.T, config, title, text string) (id int) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	if config == "" {
		config = `{"sqlite3": {"db": "vimango.db"}}`
	}
	if err := os.WriteFile("config.json", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := localdb.Open(filepath.Join(dir, "vimango.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := localdb.Create(db); err != nil {
		t.Fatal(err)
	}
	err = db.QueryRow("INSERT INTO task (tid, title, note, added) VALUES (77, ?, ?, datetime('now')) RETURNING id;", title, text).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// --render-html needs no App: no organizer, no terminal, none of what the TUI
// builds at startup. It used to make a whole one to get at the database, two
// colours and the Drive sign-in, and the renderer reached them through the
// global.
func TestRenderHTMLBuildsNoApp(t *testing.T) {
	const note = "---\nstatus: draft\n---\n\n# Heading\n\nSee [[tid:77]] and [[Another note]].\n\n> [!NOTE]\n> A callout.\n\n- [x] done\n"
	id := renderWorkspace(t, "", "The <title>", note)
	prev := app
	app = nil
	t.Cleanup(func() { app = prev })

	var stdout, stderr bytes.Buffer
	if code := renderNote(id, true, false, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d; stderr: %s", code, stderr.String())
	}
	if app != nil {
		t.Error("rendering made an App")
	}
	html := stdout.String()
	for _, want := range []string{
		"<!DOCTYPE html>",
		"<title>The &lt;title&gt;</title>",
		`class="frontmatter"`,     // the YAML block became its card
		`id="heading"`,            // goldmark's heading ids
		`href="vimango://tid/77"`, // a tid link, resolved through the store...
		">The &lt;title&gt;</a>",  // ...to the note's current title
		`href="vimango://note/Another%20note"`,
		"callout",
		`type="checkbox"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(html, "<h1>The") {
		t.Error("the title is on the page without --title")
	}
	// the one warning expected: nobody is signed in to Drive here
	if got := stderr.String(); !strings.Contains(got, "Google Drive unavailable") || strings.Contains(got, "Error") {
		t.Errorf("stderr: %q", got)
	}
}

func TestRenderHTMLFlags(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "See [[Another note]].\n")
	page := func(linkNotes, showTitle bool) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := renderNote(id, linkNotes, showTitle, &stdout, &stderr); code != 0 {
			t.Fatalf("exit code %d; stderr: %s", code, stderr.String())
		}
		return stdout.String()
	}
	if html := page(false, false); strings.Contains(html, "<h1>") || strings.Contains(html, "vimango://note/") || !strings.Contains(html, `<span class="wikilink"`) {
		t.Error("without flags: want no <h1>, and the reference as a span")
	}
	if html := page(false, true); !strings.Contains(html, "<h1>A title</h1>") {
		t.Error("--title did not put the title on the page")
	}
	if html := page(true, false); !strings.Contains(html, `<a class="wikilink" href="vimango://note/Another%20note"`) {
		t.Error("--wiki-links did not make the reference an anchor")
	}
}

// What goes wrong is said on stderr and in the exit code, and nothing is
// written to stdout, which the host reads as the page.
func TestRenderHTMLFailures(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	run := func(id int) (code int, out, errs string) {
		var stdout, stderr bytes.Buffer
		code = renderNote(id, false, false, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	if code, out, errs := run(id + 1000); code != 1 || out != "" || !strings.Contains(errs, "no note with id") {
		t.Errorf("a note that is not there: exit %d, stdout %q, stderr %q", code, out, errs)
	}

	if err := os.Rename("vimango.db", "elsewhere.db"); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run(id); code != 1 || out != "" || !strings.Contains(errs, "could not open databases") {
		t.Errorf("no database: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if _, err := os.Stat("vimango.db"); err == nil {
		t.Error("rendering created an empty vimango.db")
	}

	if err := os.Remove("config.json"); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run(id); code != 1 || out != "" || !strings.Contains(errs, "could not open databases") {
		t.Errorf("no config.json: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

// config.json's two colours reach the stylesheet, and only as colours.
func TestRenderHTMLAccents(t *testing.T) {
	for _, tc := range []struct{ accent, code, wantAccent, wantCode string }{
		{"", "", defaultAccent, defaultAccent},
		{"#ff8800", "", "#ff8800", "#ff8800"},        // code follows the accent
		{"#ff8800", "#00aa00", "#ff8800", "#00aa00"}, // unless it has its own
		{"none", "#abc", "currentColor", "#abc"},
		{"red; } body { display: none", "expression(1)", defaultAccent, defaultAccent}, // not a colour: the default
	} {
		accent, code := accents(tc.accent, tc.code)
		if accent != tc.wantAccent || code != tc.wantCode {
			t.Errorf("accents(%q, %q) = %q, %q; want %q, %q", tc.accent, tc.code, accent, code, tc.wantAccent, tc.wantCode)
		}
		// a renderer built by hand with the raw values is no less safe
		html, err := htmlRenderer{accent: tc.accent, codeAccent: tc.code}.render("t", "text")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html, "--accent: "+tc.wantAccent+";") || !strings.Contains(html, "--code-accent: "+tc.wantCode+";") {
			t.Errorf("accent %q, code %q: the stylesheet does not have %s and %s", tc.accent, tc.code, tc.wantAccent, tc.wantCode)
		}
		if strings.Contains(html, "body { display: none") || strings.Contains(html, "expression(") {
			t.Errorf("accent %q reached the stylesheet as written", tc.accent)
		}
	}

	// and from config.json, through --render-html
	id := renderWorkspace(t, `{"sqlite3": {"db": "vimango.db"}, "webview": {"accent": "#123456", "code_accent": "off"}}`, "t", "text")
	var stdout, stderr bytes.Buffer
	if code := renderNote(id, false, false, &stdout, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	if html := stdout.String(); !strings.Contains(html, "--accent: #123456;") || !strings.Contains(html, "--code-accent: currentColor;") {
		t.Error("config.json's webview colours are not in the stylesheet")
	}
}

// A Google Drive image is put in the page itself: from the cache when it is
// there, in either form the cache holds. With nobody signed in, one that is
// not cached becomes a placeholder that says what to do, and the rest of the
// note still renders.
func TestRenderHTMLDriveImages(t *testing.T) {
	const pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	const raw, uri, missing = "gdrive:rawRAWrawRAWrawRAWrawRAWraw01", "gdrive:uriURIuriURIuriURIuriURIuri02", "gdrive:goneGONEgoneGONEgoneGONEgon03"
	cache := newTestImageCache(t)
	// the TUI stores bare base64; --render-html stores the data URI it made
	if err := cache.StoreCachedImage(raw, pngBase64); err != nil {
		t.Fatal(err)
	}
	if err := cache.StoreCachedImage(uri, "data:image/jpeg;base64,/9j/abc"); err != nil {
		t.Fatal(err)
	}

	note := "Before.\n\n![one](" + raw + ")\n\n![two](" + uri + ")\n\n![three <b>](" + missing + ")\n\nAfter.\n"
	html, err := htmlRenderer{cache: cache}.render("t", note)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<img src="data:image/png;base64,` + pngBase64 + `" alt="one"`,
		`<img src="data:image/jpeg;base64,/9j/abc" alt="two"`,
		`<span class="img-placeholder"`,
		"three &lt;b&gt;",
		"vimango --gdrive-auth",
		"<p>Before.</p>", "<p>After.</p>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(html, "gdrive:") {
		t.Error("a gdrive: address was left in the page")
	}

	// with no cache at all it is the same answer for all three
	html, err = htmlRenderer{}.render("t", note)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(html, `<span class="img-placeholder"`); n != 3 {
		t.Errorf("with no cache and no sign-in, %d placeholders; want 3", n)
	}
}

// --render-markdown prints the note as it is stored, but for its Google Drive
// images: each one the image itself, still as ![alt](...), so that the alt
// text keeps what it means to whatever reads the output (Marp's image
// keywords). It builds no App, and takes its images from ./image_cache as
// --render-html does.
func TestRenderMarkdown(t *testing.T) {
	const pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	const raw, uri, missing = "gdrive:rawRAWrawRAWrawRAWrawRAWraw01", "gdrive:uriURIuriURIuriURIuriURIuri02", "gdrive:goneGONEgoneGONEgoneGONEgon03"
	const front = "---\nmarp: true\npaginate: true\n---\n\n# A slide\n\n"
	const rest = "\n\n---\n\nSee [[Another note]] and ![web](https://example.com/a.png).\n\n" + "```" + "\ncode\n" + "```" + "\n"
	note := front + "![bg right:40%](" + raw + ")\n\n![w:300](" + uri + ")\n\n![a *b* <c>](" + missing + ")" + rest
	id := renderWorkspace(t, "", "A deck", note)
	prev := app
	app = nil
	t.Cleanup(func() { app = prev })

	// the cache as another vimango process left it, in the two forms it holds
	cache, err := NewImageCache()
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.StoreCachedImage(raw, pngBase64); err != nil {
		t.Fatal(err)
	}
	if err := cache.StoreCachedImage(uri, "data:image/jpeg;base64,/9j/abc"); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := renderNoteMarkdown(id, false, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d; stderr: %s", code, stderr.String())
	}
	if app != nil {
		t.Error("rendering made an App")
	}
	want := front +
		"![bg right:40%](data:image/png;base64," + pngBase64 + ")\n\n" +
		"![w:300](data:image/jpeg;base64,/9j/abc)\n\n" +
		"🖼️ a \\*b\\* \\<c> — sign in to Google Drive to view it (run `vimango --gdrive-auth` in a terminal)" +
		rest
	if got := stdout.String(); got != want {
		t.Errorf("the markdown:\n%s\nwant:\n%s", got, want)
	}
	if got := stderr.String(); !strings.Contains(got, "Google Drive unavailable") || strings.Contains(got, "Error") {
		t.Errorf("stderr: %q", got)
	}

	// a note with no text is no error, and no output
	stdout.Reset()
	if code := renderNoteMarkdown(renderWorkspace(t, "", "Empty", ""), false, &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Errorf("an empty note: exit %d, stdout %q", code, stdout.String())
	}
}

// As for --render-html: what goes wrong is said on stderr and in the exit
// code, and nothing is written to stdout, which the host reads as the note.
func TestRenderMarkdownFailures(t *testing.T) {
	id := renderWorkspace(t, "", "A title", "text")
	run := func(id int) (code int, out, errs string) {
		var stdout, stderr bytes.Buffer
		code = renderNoteMarkdown(id, false, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	if code, out, errs := run(id + 1000); code != 1 || out != "" || !strings.Contains(errs, "no note with id") {
		t.Errorf("a note that is not there: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if err := os.Remove("config.json"); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run(id); code != 1 || out != "" || !strings.Contains(errs, "could not open databases") {
		t.Errorf("no config.json: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

// --render-markdown --image-tags is the same text with each Drive image an
// <img> tag that says how large it is drawn, for a page that lays itself out
// before its images load (markmap's, in WebKit). The size is the alt text's,
// in Marp's words, or 240 wide; the height follows the image's shape.
func TestRenderMarkdownImageTags(t *testing.T) {
	pngURI := func(width, height int) string {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
			t.Fatal(err)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	wide, small := pngURI(800, 600), pngURI(64, 48)
	const unreadable = "data:image/jpeg;base64,/9j/abc"

	for _, c := range []struct{ alt, uri, want string }{
		{"a photo", wide, `width="240" height="180" alt="a photo"`},
		{"", wide, `width="240" height="180" alt=""`},
		{"an icon", small, `width="64" height="48" alt="an icon"`},
		{"w:100", wide, `width="100" height="75" alt=""`},
		{"the w:100px office", wide, `width="100" height="75" alt="the office"`},
		{"width:1000", wide, `width="1000" height="750" alt=""`},
		{"h:60 tall", wide, `width="80" height="60" alt="tall"`},
		{"height:60px", wide, `width="80" height="60" alt=""`},
		{"w:50 h:50", wide, `width="50" height="50" alt=""`},
		{"w:100 w:300", wide, `width="300" height="225" alt=""`},
		{"w:1", wide, `width="1" height="1" alt=""`},
		// not sizes: they stay in the alt text
		{"w:auto h:50% bg right:40%", wide, `width="240" height="180" alt="w:auto h:50% bg right:40%"`},
		{`a "b" <c> & d`, wide, `width="240" height="180" alt="a &#34;b&#34; &lt;c&gt; &amp; d"`},
		// an image whose size cannot be read: the width alone, or what was asked
		{"x", unreadable, `width="240" alt="x"`},
		{"w:90", unreadable, `width="90" alt=""`},
		{"h:90", unreadable, `height="90" alt=""`},
	} {
		want := `<img src="` + c.uri + `" ` + c.want + `>`
		if got := imageTag(c.alt, c.uri); got != want {
			t.Errorf("imageTag(%q): %s; want %s", c.alt, strings.Replace(got, c.uri, "…", 1), strings.Replace(want, c.uri, "…", 1))
		}
	}

	// the whole mode: frontmatter and text as stored, an image that cannot be
	// had as the line of text it is without the flag, one in code as typed
	const cached, missing = "gdrive:rawRAWrawRAWrawRAWrawRAWraw01", "gdrive:goneGONEgoneGONEgoneGONEgon03"
	const front = "---\nmarkmap:\n  foldLevel: 2\n---\n\n# Root\n\n"
	note := front + "- ![w:120 the office](" + cached + ")\n- ![lost](" + missing + ")\n- `![typed](" + cached + ")`\n"
	id := renderWorkspace(t, "", "A map", note)
	cache, err := NewImageCache()
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.StoreCachedImage(cached, wide); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := renderNoteMarkdown(id, true, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d; stderr: %s", code, stderr.String())
	}
	want := front +
		`- <img src="` + wide + `" width="120" height="90" alt="the office">` + "\n" +
		"- 🖼️ lost — sign in to Google Drive to view it (run `vimango --gdrive-auth` in a terminal)\n" +
		"- `![typed](" + cached + ")`\n"
	if got := stdout.String(); got != want {
		t.Errorf("the markdown:\n%s\nwant:\n%s", strings.ReplaceAll(got, wide, "…"), strings.ReplaceAll(want, wide, "…"))
	}

	if !DetermineImageTags([]string{"vimango", "--render-markdown", "5", "--image-tags"}) {
		t.Error("--image-tags not seen")
	}
	if DetermineImageTags([]string{"vimango", "--render-markdown", "5"}) {
		t.Error("--image-tags seen where it is not")
	}
	if !validFlags["--image-tags"] {
		t.Error("--image-tags is not a valid flag")
	}
}

func TestRenderFlagsNameTheirNote(t *testing.T) {
	args := []string{"vimango", "--render-markdown", "5"}
	if got := DetermineRenderMarkdown(args); got != 5 {
		t.Errorf("--render-markdown 5: note %d", got)
	}
	if got := DetermineRenderHTML(args); got != -1 {
		t.Errorf("--render-markdown read as --render-html %d", got)
	}
	if got := DetermineRenderMarkdown([]string{"vimango", "--render-html", "5"}); got != -1 {
		t.Errorf("--render-html read as --render-markdown %d", got)
	}
}

// A Drive image that markdown shows as text -- in a code span, a code block,
// raw HTML -- is left as typed: inlined, its base64 was the text, and a photo
// in backticks was a line of millions of characters (2026-11-26). Each real
// image is replaced where it stands, even when the same address appears as
// text before it.
func TestRenderHTMLDriveImagesInCodeStayText(t *testing.T) {
	const pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	const img = "gdrive:rawRAWrawRAWrawRAWrawRAWraw01"
	cache := newTestImageCache(t)
	if err := cache.StoreCachedImage(img, pngBase64); err != nil {
		t.Fatal(err)
	}
	fetched := 0
	r := htmlRenderer{cache: cache, download: func(string) (string, error) {
		fetched++
		return "data:image/png;base64," + pngBase64, nil
	}}

	tick := "`![bg right:70%](" + img + ")`"
	note := "# Slide\n" + tick + "\n![bg](" + img + ")\n\n" +
		"```\n![in fence](" + img + ")\n```\n\n" +
		"    ![indented](" + img + ")\n\n" +
		"<div>\n![in html](" + img + ")\n</div>\n\n" +
		"Text <!-- ![in comment](" + img + ") --> more.\n"
	got, err := r.inlineImages(note, markdownImage, imagePlaceholderHTML)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(note, "\n![bg]("+img+")", "\n![bg](data:image/png;base64,"+pngBase64+")", 1)
	if got != want {
		t.Errorf("inlined:\n%s\nwant:\n%s", got, want)
	}
	if fetched != 0 {
		t.Errorf("%d downloads; the one real image is cached", fetched)
	}

	html, err := r.render("t", note)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(html, "base64,"); n != 1 {
		t.Errorf("%d images inlined in the page; want 1", n)
	}
	if !strings.Contains(html, "<code>![bg right:70%]("+img+")</code>") {
		t.Error("the code span does not show the image as typed")
	}

	// and in --render-markdown's form, frontmatter ahead of it
	md, err := r.markdown("---\nmarp: true\n---\n"+note, false)
	if err != nil {
		t.Fatal(err)
	}
	if md != "---\nmarp: true\n---\n"+want {
		t.Errorf("--render-markdown:\n%s", md)
	}
}

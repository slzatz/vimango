package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
)

// validFlags lists every command-line flag the application accepts.
// Keep this in sync with ShowHelp and the Determine*/CheckFor* functions.
var validFlags = map[string]bool{
	"--help":        true,
	"-h":            true,
	"--init":        true,
	"--editor":      true,
	"--open":        true, // takes a value: --open <id>; requires --editor
	"--render-html": true, // takes a value: --render-html <id>; headless, prints HTML and exits
	// takes a value: --render-markdown <id>; headless, prints the note's
	// markdown with its Google Drive images inlined, and exits
	"--render-markdown": true,
	// takes a value: --refresh-images <id>; headless, downloads the note's
	// Google Drive images again into the image cache, and exits
	"--refresh-images": true,
	"--gdrive-auth":    true, // sign in to Google Drive (create/refresh token.json) and exit
	"--migrate":        true, // bring this machine's vimango.db up to date, report, and exit
	"--wiki-links":     true, // with --render-html: emit [[refs]] as clickable anchors
	"--title":          true, // with --render-html: put the note's title at the top as an <h1>
	"--image-tags":     true, // with --render-markdown: each Drive image as an <img> with its size
}

// ValidateArgs checks that every argument in args[1:] is a recognized flag.
// On the first unknown argument it prints an error and the help text to
// stderr, then exits with status 2.
func ValidateArgs(args []string) {
	rest := args[1:]
	skipNext := false
	for i, arg := range rest {
		if skipNext {
			skipNext = false
			continue
		}
		if arg == "--open" || arg == "--render-html" || arg == "--render-markdown" || arg == "--refresh-images" {
			if i+1 >= len(rest) {
				fmt.Fprintf(os.Stderr, "Error: %s requires a note id\n\n", arg)
				ShowHelp()
				os.Exit(2)
			}
			if _, err := strconv.Atoi(rest[i+1]); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %s requires a numeric note id, got %q\n\n", arg, rest[i+1])
				ShowHelp()
				os.Exit(2)
			}
			skipNext = true
			continue
		}
		if !validFlags[arg] {
			fmt.Fprintf(os.Stderr, "Error: unrecognized command-line argument %q\n\n", arg)
			ShowHelp()
			os.Exit(2)
		}
	}
	headless := 0
	for _, id := range []int{DetermineRenderHTML(args), DetermineRenderMarkdown(args), DetermineRefreshImages(args)} {
		if id != -1 {
			headless++
		}
	}
	if headless > 1 {
		fmt.Fprintf(os.Stderr, "Error: --render-html, --render-markdown and --refresh-images are one at a time\n\n")
		ShowHelp()
		os.Exit(2)
	}
	if editorOnly, openId := DetermineEditorBoot(args); openId != -1 && !editorOnly {
		fmt.Fprintf(os.Stderr, "Error: --open requires --editor\n\n")
		ShowHelp()
		os.Exit(2)
	}
}

// DetermineEditorBoot reports whether --editor was given and the note id
// passed to --open (-1 if absent). ValidateArgs has already guaranteed the
// --open value is present and numeric.
func DetermineEditorBoot(args []string) (editorOnly bool, openId int) {
	openId = -1
	for i, arg := range args {
		switch arg {
		case "--editor":
			editorOnly = true
		case "--open":
			if i+1 < len(args) {
				if id, err := strconv.Atoi(args[i+1]); err == nil {
					openId = id
				}
			}
		}
	}
	return editorOnly, openId
}

// ShowHelp displays the help message for vimango
func ShowHelp() {
	helpText := `vimango - A vim-based note-taking application with SQLite storage

USAGE:
    vimango [OPTIONS]

DESCRIPTION:
    vimango is a terminal-based note-taking application that combines vim editing
    capabilities with SQLite database storage. It supports full-text search, markdown
    formatting, and an organizer interface for managing notes, contexts, folders, and
    keywords.

OPTIONS:
    --help, -h
        Display this help message and exit

    --init
        Run first-time setup. Creates config.json with default settings and
        initializes the SQLite database (vimango.db).
        Use this when running vimango for the first time after cloning.

    --editor
        Boot directly into the editor, full-width; the organizer is never
        rendered. Intended for host applications embedding vimango as an
        editor pane, but works in any terminal. One note per process:
        --open <id> picks it, and :q quits the application.

    --open <id>
        With --editor, load the note with the given database id into the
        boot editor window. Without --open, the most recently modified
        note in the configured startup view is opened. Requires --editor.

    --render-html <id>
        Render the note with the given database id as a standalone HTML
        document on stdout and exit. Headless (no terminal UI); intended
        for host applications embedding a preview pane. Google Drive
        images are inlined as data URIs when Drive is configured. A Marp
        deck (frontmatter with marp: true) has
        <meta name="vimango-marp-deck" content="true"> in its <head>, and
        a markmap (frontmatter with a markmap: key) has
        <meta name="vimango-markmap" content="true">.

    --render-markdown <id>
        Print the markdown of the note with the given database id on
        stdout and exit, with each Google Drive image replaced by the
        image itself (a data URI). Headless; for a host that gives the
        note to a markdown tool of its own (slides made with Marp), which
        cannot read a gdrive: address. An image that cannot be had
        becomes a line of text saying so.

    --image-tags
        With --render-markdown, write each Google Drive image as an HTML
        tag that gives its size, <img src="..." width="240" height="180"
        alt="...">, instead of as ![alt](...). For a reader that lays its
        page out before its images load (a mind map made with markmap).
        The size is the alt text's, as Marp writes one: w:300 or h:200,
        the other side following the image's shape. With neither, 240
        wide, or the image's own width if that is less.

    --refresh-images <id>
        Download the Google Drive images of the note with the given
        database id again, replacing their copies in the image cache, and
        exit. The cache never asks Drive whether a file has changed, so an
        image edited there after it was cached (rotated, say) shows as it
        was until this is run. Prints "refreshed N of M", then a line for
        each image that could not be downloaded; that image keeps its
        cached copy. Headless.

    --wiki-links
        With --render-html, emit [[note-name]] cross references as
        anchors with a vimango://note/ href instead of inert spans. Only
        for a host that intercepts that scheme: without one the links are
        dead, so this is off unless asked for.

    --title
        With --render-html, put the note's title at the top of the page
        as a heading. Off by default: a host pane shows the title in its
        own header. For exports (a PDF has nothing else to name it).

    --migrate
        Bring this machine's vimango.db up to date with the way this build
        stores it, report what changed, and exit. Every start does the same
        quietly, so this is optional; use it to see the result. Safe to run
        again.

    --gdrive-auth
        Sign in to Google Drive and exit: runs the OAuth flow (prints a
        URL to open in a browser, accepts the code) and saves token.json
        next to the binary. Verifies an existing token with a live API
        call and re-runs the flow if it no longer works. Google Drive
        images (gdrive:) need this; requires go_credentials.json (see
        README.md, Google Drive Setup).

EXAMPLES:
    # First-time setup (creates config.json and databases)
    ./vimango --init

    # Run with default settings
    ./vimango

    # Editor-only mode (e.g. embedded in a host app), opening note 5
    ./vimango --editor --open 5

    # Print note 5 as HTML (e.g. for a host app's preview pane)
    ./vimango --render-html 5

    # Print note 5 as markdown with its Google Drive images inlined
    ./vimango --render-markdown 5 | marp -o deck.html

    # Sign in to Google Drive (creates/refreshes token.json)
    ./vimango --gdrive-auth

BUILD INFORMATION:
    Platform: %s
    Architecture: %s
    Go Version: %s

    Build (macOS and Linux; CGO is required — vim editing is libvim):
        ./scripts/build-libvim.sh            # libvim.a from the slzatz/libvim fork
        CGO_ENABLED=1 go build --tags=fts5

FEATURES:
    - Vim-based text editing with normal and insert modes
    - SQLite database for note storage with FTS5 full-text search
    - Organizer mode for browsing and managing notes
    - Markdown rendering
    - Context, folder, and keyword organization
    - Spell checking (vim's own, via libvim)

For more information, see the readme file in the project directory.
`

	fmt.Printf(helpText, runtime.GOOS, runtime.GOARCH, runtime.Version())
}

// CheckForHelp checks if --help or -h flag is present in arguments
// Returns true if help was requested
func CheckForHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			ShowHelp()
			return true
		}
	}
	return false
}

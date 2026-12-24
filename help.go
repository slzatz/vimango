package main

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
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
	// takes a value: --d2-source <id>; headless, prints the D2 in the note
	// (its text after the frontmatter), and exits (d2.go)
	"--d2-source": true,
	// Headless, for a program that works on the notes (note_text.go,
	// note_changes.go). Each of the first five takes a note's tid.
	"--read-note":       true, // print the note's text
	"--write-note":      true, // replace it from stdin; needs --if-version
	"--set-title":       true, // the --set flags need --to
	"--set-context":     true,
	"--set-folder":      true,
	"--set-star":        true, // these three --to yes or no
	"--set-archived":    true,
	"--set-deleted":     true,
	"--rename-context":  true, // takes the context's title; needs --to
	"--rename-folder":   true,
	"--new-note":        true, // takes the title; with --context, --folder, --text-from-stdin (note_new.go)
	"--new-context":     true, // takes the title
	"--new-folder":      true,
	"--text-from-stdin": true, // with --new-note: its text is read from stdin
	"--undo-change":     true, // takes a change's label
	"--upload-image":    true, // takes a file: put it on Google Drive and print its id (image_upload.go)
	"--drive-folder":    true, // takes a value, with --upload-image: the Drive folder, in place of the year's
	"--name":            true, // takes a value, with --upload-image: the picture's name, in place of the day's next
	"--to":              true, // takes a value: what a --set or --rename flag sets
	"--if-version":      true, // takes a value: the version --read-note printed
	"--local-id":        true, // the number that names the note is its local id, not its tid
	// ...and what such a program is shown of the notes (note_lists.go)
	"--list-notes":    true, // with --context, --folder, --limit
	"--search-notes":  true, // takes a value, the query; with --limit
	"--note-info":     true, // takes a note's tid
	"--list-contexts": true,
	"--list-folders":  true,
	"--context":       true, // takes a value: a context's title, for --list-notes and --new-note
	"--folder":        true, // takes a value: a folder's title, for the same two
	"--limit":         true, // takes a value: the most notes to list, 0 for all
	"--gdrive-auth":   true, // sign in to Google Drive (create/refresh token.json) and exit
	"--migrate":       true, // bring this machine's vimango.db up to date, report, and exit
	"--wiki-links":    true, // with --render-html: emit [[refs]] as clickable anchors
	"--title":         true, // with --render-html: put the note's title at the top as an <h1>
	"--image-tags":    true, // with --render-markdown: each Drive image as an <img> with its size
}

// tidFlags are the flags followed by a note's tid (or, with --local-id, its
// local id): the ones for a program that works on the notes.
var tidFlags = []string{"--read-note", "--write-note", "--set-title", "--set-context", "--set-folder",
	"--set-star", "--set-archived", "--set-deleted", "--note-info"}

// noteIDFlags are the flags followed by a number that names a note: its
// local id, or for tidFlags its tid.
var noteIDFlags = append([]string{"--open", "--render-html", "--render-markdown", "--refresh-images", "--d2-source"}, tidFlags...)

// valueFlags are the flags followed by a value that is not a note's number.
var valueFlags = []string{"--rename-context", "--rename-folder", "--new-note", "--new-context", "--new-folder", "--undo-change", "--upload-image",
	"--to", "--if-version", "--search-notes", "--context", "--folder", "--limit", "--drive-folder", "--name"}

// headlessFlags are the flags that each do one thing and exit, so that only
// one of them may be given.
var headlessFlags = append([]string{"--render-html", "--render-markdown", "--refresh-images", "--d2-source", "--rename-context", "--rename-folder",
	"--new-note", "--new-context", "--new-folder", "--undo-change", "--upload-image",
	"--list-notes", "--search-notes", "--list-contexts", "--list-folders"}, tidFlags...)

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
		if slices.Contains(noteIDFlags, arg) {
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
		if slices.Contains(valueFlags, arg) {
			if i+1 >= len(rest) {
				fmt.Fprintf(os.Stderr, "Error: %s requires a value\n\n", arg)
				ShowHelp()
				os.Exit(2)
			}
			skipNext = true // whatever it is: a title may begin with a dash
			continue
		}
		if !validFlags[arg] {
			fmt.Fprintf(os.Stderr, "Error: unrecognized command-line argument %q\n\n", arg)
			ShowHelp()
			os.Exit(2)
		}
	}
	if given := flagsGiven(rest, headlessFlags); len(given) > 1 {
		fmt.Fprintf(os.Stderr, "Error: %s are one at a time\n\n", strings.Join(given, " and "))
		ShowHelp()
		os.Exit(2)
	}
	if DetermineLocalID(args) && !namesANoteByTID(args) {
		fmt.Fprintf(os.Stderr, "Error: --local-id goes with a flag that names a note by its tid (%s)\n\n", strings.Join(tidFlags, ", "))
		ShowHelp()
		os.Exit(2)
	}
	if len(flagsGiven(rest, []string{"--text-from-stdin"})) > 0 && len(flagsGiven(rest, []string{"--new-note"})) == 0 {
		fmt.Fprintf(os.Stderr, "Error: --text-from-stdin goes with --new-note\n\n")
		ShowHelp()
		os.Exit(2)
	}
	if editorOnly, openId := DetermineEditorBoot(args); openId != -1 && !editorOnly {
		fmt.Fprintf(os.Stderr, "Error: --open requires --editor\n\n")
		ShowHelp()
		os.Exit(2)
	}
}

// flagsGiven is which of flags are in rest as flags: an argument that is
// the value of the flag before it is not one, whatever it looks like.
func flagsGiven(rest, flags []string) (given []string) {
	for i := 0; i < len(rest); i++ {
		if slices.Contains(flags, rest[i]) {
			given = append(given, rest[i])
		}
		if slices.Contains(noteIDFlags, rest[i]) || slices.Contains(valueFlags, rest[i]) {
			i++
		}
	}
	return given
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
    formatting, and an organizer interface for managing notes, contexts and folders.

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
        <meta name="vimango-marp-deck" content="true"> in its <head>, a
        markmap (frontmatter with a markmap: key) has
        <meta name="vimango-markmap" content="true">, and a D2 diagram
        (frontmatter with a d2: key) has
        <meta name="vimango-d2" content="true">, with its text shown as
        code and not as markdown.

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

    --d2-source <id>
        Print the D2 in the note with the given database id on stdout and
        exit: its text after the frontmatter, or all of it if it has
        none. Headless; for a host that draws the diagram with the d2
        command (a note whose frontmatter has a d2: key is a diagram).

    --refresh-images <id>
        Download the Google Drive images of the note with the given
        database id again, replacing their copies in the image cache, and
        exit. The cache never asks Drive whether a file has changed, so an
        image edited there after it was cached (rotated, say) shows as it
        was until this is run. Prints "refreshed N of M", then a line for
        each image that could not be downloaded; that image keeps its
        cached copy. Headless.

    --read-note <tid>
        Print the text of the note with the given tid on stdout, exactly
        as stored, followed by one line end, and exit. Headless; for a
        program that works on the notes. The tid is the note's id on the
        server, the same on every machine and the number in a [[tid:N]]
        link -- not the database id the flags above take. Unlike
        --render-markdown it fetches nothing: a Google Drive image stays
        the gdrive: address it is written as. Stderr says which version
        of the text this is ("note <tid> version 9f86d081884c"), which
        --write-note has to be given.

    --write-note <tid> --if-version <version>
        Replace the text of the note with the given tid with what is read
        from stdin (one line end at its end is not part of the note), and
        exit. Headless. Prints "note <tid> written (change <label>)", or
        "note <tid> unchanged" if the note held that text already.
        Refused, with the note left as it was:
          - if the note is no longer the version --read-note said it was:
            it has been saved since, and the text being written was
            worked out from the older one. Read it again.
          - while an editor holds unsaved changes to the note: save or
            drop them first.
        An editor open on the note with no changes shows the new text
        after :checkstale.

    --set-title <tid> --to <title>
    --set-context <tid> --to <context>
    --set-folder <tid> --to <folder>
        Give the note with the given tid a new title, or move it to the
        context or folder with that title, which must exist. Headless.
        Prints "note <tid> folder set (change <label>)", or "note <tid>
        unchanged".

    --set-star <tid> --to yes|no
    --set-archived <tid> --to yes|no
    --set-deleted <tid> --to yes|no
        Star, archive or delete the note with the given tid, or with
        --to no undo that. Headless. Prints "note <tid> starred (change
        <label>)" (unstarred, archived, unarchived, deleted, restored),
        or "note <tid> unchanged". A note is not deleted while an editor
        holds unsaved changes to it. A deleted note stays in the
        database, to be restored, until the next sync removes it.

    --rename-context <title> --to <new title>
    --rename-folder <title> --to <new title>
        Rename a context or a folder. Its notes stay in it. Headless.
        The two titled "none" are not renamed.

    --new-note <title> [--context <title>] [--folder <title>] [--text-from-stdin]
        Make a note, in the context and the folder named (which must
        exist; "none" for one not named), with what is read from stdin
        as its text if --text-from-stdin says so, as --write-note reads
        it. Headless. Prints "note local:<id> made (change <label>)": the
        note has no tid until it syncs, and --local-id names it till then.

    --new-context <title>
    --new-folder <title>
        Make a context or a folder, with a title no other has. Headless.
        Prints "folder <title> made (change <label>)".

    --undo-change <label>
        Take back everything done under a change's label by --write-note
        and the --set, --rename and --new flags, last first: each value
        is put back as it was. A value that has been changed since by
        something else is left alone, and so is the text of a note an
        editor holds unsaved changes to; each is said, and the exit
        status is then 1. A note that was made is deleted, and so is a
        context or folder that was made, unless a note is in it. The
        undo is a change with a label of its own, so undoing that does
        the change again. A change is kept for 30 days, and a deleted
        note or container until the next sync.

        A command's change has a label of its own unless the environment
        variable VIMANGO_CHANGE gives one: every command run with the
        same VIMANGO_CHANGE is one change, taken back together.

    --upload-image <file> [--drive-folder <name>] [--name <name>]
        Put a picture that is on this machine on Google Drive, and exit.
        Headless. JPEG or PNG. It goes in the Drive folder named for the
        year (photos_2026, made if it is not there) under the day's next
        name (2026-12-16_003.jpg), and what is printed ends with what a
        note shows it by: "image 2026-12-16_003.jpg uploaded to
        photos_2026: gdrive:<id>". Needs the Drive sign-in
        (--gdrive-auth). An upload is not a change to the notes:
        --undo-change does not remove it.
        --drive-folder puts it in the Drive folder with that name, which
        has to be there (it is never made). --name is its name there, in
        place of the day's next: the extension is that of what the file
        is, whatever was typed, and a name the folder already has gets
        _2 (said on stderr, like a changed extension).

    --local-id
        With --read-note, --write-note, --note-info or a --set flag, the
        number is the note's id in this machine's database, not its tid.
        For a note that has not synced yet, which has no tid.

    --list-notes [--context <title>] [--folder <title>] [--limit <n>]
        List the notes, last modified first: all of them, or those in a
        context, in a folder, or in both. Headless. One note a line under
        a line of headings, the fields separated by tabs: tid, modified,
        star (* or -), context, folder, title. A note not synced yet is
        shown as local:<id> and named with --local-id. Deleted and
        archived notes are not listed. At most 50 are shown unless
        --limit says otherwise (0: all); when there are more, stderr says
        how many.

    --search-notes <query> [--limit <n>]
        List the notes matching a full-text search of titles, text and
        keywords, best match first, in the form of --list-notes. Headless.
        The query is SQLite FTS5's: words, "a phrase", AND, OR, NOT,
        prefix*. A word finds its other forms (slides, slide). Text that
        is not such a query (foo-bar, c++) is searched for as a phrase. At
        most 20 unless --limit says otherwise.

    --note-info <tid>
        Print what the note with the given tid is, less its text: tid,
        local id, title, context, folder, keywords, star, archived,
        deleted, added, modified, and the number of lines and the version
        of its text. Headless.

    --list-contexts
    --list-folders
        List the contexts or the folders by title, each with the number
        of notes --list-notes would show in it. Headless.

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

    # Change the text of the note with tid 6776 with another program, and
    # take the change back
    ./vimango --read-note 6776 > note.md      # says: note 6776 version 9f86d081884c
    ./vimango --write-note 6776 --if-version 9f86d081884c < note.md
    ./vimango --undo-change c12               # the label --write-note printed

    # Find notes: by folder, by what they say, and what one of them is
    ./vimango --list-folders
    ./vimango --list-notes --folder plans --limit 0
    ./vimango --search-notes "harbour tides"
    ./vimango --note-info 6776

    # Rename a folder and move a note, as one change to take back
    VIMANGO_CHANGE=tidying ./vimango --rename-folder plans --to projects
    VIMANGO_CHANGE=tidying ./vimango --set-folder 6776 --to projects
    ./vimango --undo-change tidying

    # Make a folder and a note in it, and star another note
    ./vimango --new-folder trips
    ./vimango --new-note "Packing list" --folder trips --text-from-stdin < list.md
    ./vimango --set-star 6776 --to yes

    # Put a picture on Google Drive, for a note's ![](gdrive:ID)
    ./vimango --upload-image ~/Pictures/harbour.jpg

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
    - Context and folder organization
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

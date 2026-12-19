package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"

	"github.com/slzatz/vimango/auth"
	"github.com/slzatz/vimango/internal/clipboard"
	"github.com/slzatz/vimango/internal/editor"
	"github.com/slzatz/vimango/rawmode"
	"github.com/slzatz/vimango/terminal"
	"github.com/slzatz/vimango/vim"
)

// Global app struct
var app *App

func main() {
	// Check for help flag first, before any initialization
	if CheckForHelp(os.Args) {
		os.Exit(0)
	}

	// Reject unknown flags before doing any other work
	ValidateArgs(os.Args)

	// Check for --init flag for first-time setup
	if CheckForInit(os.Args) {
		os.Exit(0)
	}

	// --render-html <id> is headless: print the note as HTML and exit,
	// before any terminal probing / vim / raw-mode setup.
	if id := DetermineRenderHTML(os.Args); id != -1 {
		os.Exit(RunRenderHTML(id, DetermineWikiLinks(os.Args), DetermineTitle(os.Args)))
	}

	// --render-markdown <id>, headless too: print the note's markdown with
	// its Google Drive images inlined, and exit.
	if id := DetermineRenderMarkdown(os.Args); id != -1 {
		os.Exit(RunRenderMarkdown(id, DetermineImageTags(os.Args)))
	}

	// --d2-source <id>, headless: print the D2 in the note, its text after
	// the frontmatter, and exit (d2.go).
	if id := DetermineD2Source(os.Args); id != -1 {
		os.Exit(RunD2Source(id))
	}

	// --refresh-images <id>, headless: download the note's Drive images
	// into the image cache again, report, and exit.
	if id := DetermineRefreshImages(os.Args); id != -1 {
		os.Exit(RunRefreshImages(id))
	}

	// Headless, for a program that works on the notes: a note's text
	// (note_text.go), its title, context and folder, a container's name,
	// and taking any of that back (note_changes.go). A note is named by
	// its tid, or with --local-id by its local id.
	if n := DetermineReadNote(os.Args); n != -1 {
		os.Exit(RunReadNote(n, DetermineLocalID(os.Args)))
	}
	if n := DetermineWriteNote(os.Args); n != -1 {
		os.Exit(RunWriteNote(os.Args, n, DetermineLocalID(os.Args)))
	}
	if code, ok := RunListFlag(os.Args); ok { // what it is shown (note_lists.go)
		os.Exit(code)
	}
	if code, ok := RunSetFlag(os.Args); ok {
		os.Exit(code)
	}
	if code, ok := RunRenameFlag(os.Args); ok {
		os.Exit(code)
	}
	if code, ok := RunNewFlag(os.Args); ok { // what it makes (note_new.go)
		os.Exit(code)
	}
	if label, ok := flagValue(os.Args, "--undo-change"); ok {
		os.Exit(RunUndoChange(label))
	}
	// --upload-image: a picture on this machine, to Google Drive (image_upload.go)
	if path, ok := flagValue(os.Args, "--upload-image"); ok {
		folder, _ := flagValue(os.Args, "--drive-folder")
		name, _ := flagValue(os.Args, "--name")
		os.Exit(RunUploadImage(path, folder, name))
	}

	// --migrate: bring vimango.db up to date, report, and exit (migrate.go)
	if CheckForMigrate(os.Args) {
		os.Exit(RunMigrate())
	}

	// --gdrive-auth: sign in to Google Drive (create/refresh token.json)
	// and exit. No terminal UI.
	if CheckForGDriveAuth(os.Args) {
		os.Exit(RunGDriveAuth())
	}

	// --editor boots straight into a full-width editor (host-embedding mode)
	editorOnly, openId := DetermineEditorBoot(os.Args)

	app = CreateApp()
	app.Session.editorOnly = editorOnly
	app.recoveryDir = defaultRecoveryDir // unsaved text and crash logs (crash.go)

	// Load user preferences (before DetectKittyCapabilities so we can override imageScale)
	prefs := app.LoadPreferences("preferences.json")

	// Detect kitty terminal capabilities (sets default imageScale=45)
	app.DetectKittyCapabilities()

	// Override defaults with user preferences
	app.imageScale = prefs.ImageScale
	app.imageCacheMaxWidth = prefs.ImageCacheMaxWidth

	// Google Drive is optional - initialize if credentials are available.
	// In host-embedded editor mode stdio is a hidden pty, so a missing
	// token must fail quietly (images degrade with a message) instead of
	// wedging the editor on the interactive OAuth prompt; sign in with
	// `vimango --gdrive-auth` in a real terminal.
	getDriveService := auth.GetDriveService
	if editorOnly {
		getDriveService = auth.GetDriveServiceHeadless
	}
	srv, err := getDriveService()
	if err != nil {
		// Google Drive not configured - this is OK, the app will work without it
		// Users with gdrive: images will see a message explaining how to set it up
		app.Session.googleDrive = nil
	} else {
		app.Session.googleDrive = srv
	}

	// Initialize image cache
	initImageCache()

	// Initialize Vim (libvim via CGO — the only implementation)
	vim.InitializeVim(0)

	// Initialize database connections
	err = app.InitDatabases("config.json")
	if err != nil {
		// Distinguish "config.json itself is missing" from "config references a missing file"
		if _, statErr := os.Stat("config.json"); os.IsNotExist(statErr) {
			fmt.Println("Error: config.json not found.")
			fmt.Println()
			fmt.Println("If this is a new installation, run:")
			fmt.Println("  ./vimango --init")
			fmt.Println()
			fmt.Println("This will create config.json and initialize the SQLite databases.")
			os.Exit(1)
		}
		// Check if database files are missing
		if errors.Is(err, ErrDatabaseNotFound) {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
		// Some other file referenced by config.json is missing, or another failure
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) && os.IsNotExist(pathErr) {
			fmt.Printf("Error: file referenced by config.json not found: %s\n", pathErr.Path)
			fmt.Println("Check paths in config.json (e.g., postgres SSL cert, sqlite DB).")
			os.Exit(1)
		}
		log.Fatal(err)
	}

	// Validate database schema exists
	if err := app.Store.Validate(); err != nil {
		fmt.Printf("Error: Database schema is missing or incomplete.\n")
		fmt.Printf("Details: %v\n", err)
		fmt.Println()
		fmt.Println("Run './vimango --init' to initialize the databases.")
		fmt.Println("(You may need to remove existing .db files first if they are corrupted)")
		os.Exit(1)
	}

	// Which note --editor opens, settled while we can still print to a
	// cooked terminal: the one --open names, or else the one modified last.
	if exists, _ := app.Store.Exists(openId); openId != -1 && !exists {
		fmt.Printf("Error: no note with id %d\n", openId)
		os.Exit(1)
	}
	if editorOnly && openId == -1 {
		recent, ok := app.mostRecentNote()
		if !ok {
			fmt.Println("Error: no note to open (database has no saved entries)")
			os.Exit(1)
		}
		openId = recent
	}

	// Validate glamour style file exists
	if err := validateGlamourStyle(); err != nil {
		log.Fatalf("Error: %v", err)
	}

	// Set up platform-specific signal handling
	setupSignalHandling(app)
	app.keepNoteOnSignal() // the open note's recovery file, and the heic_worker (crash.go)

	// Configure Vim settings
	vim.ExecuteCommand("set iskeyword+=*")
	vim.ExecuteCommand("set iskeyword+=`")
	// Highlight search matches (searchhl.go). vim's default is off; here there
	// is no other way to see where the matches are. vimango.vim can turn it
	// back off with "set nohlsearch".
	vim.ExecuteCommand("set hlsearch")

	// Registers saved by the previous run (see registers.go)
	editor.RestoreRegisters()

	// The system clipboard, where there is one: a yank goes to it, and "+
	// and "* are it (internal/editor/clipboard.go). It is how text gets from
	// one note to another that is open in a process of its own.
	if board := clipboard.System(); board != nil {
		editor.UseClipboard(board)
	}

	// Spell checking: dictionary in spell/ (see spellcheck.go). Before
	// vimango.vim so the user can override the spell options there.
	editor.InitSpell()

	// vimango.vim: user mappings and functions (see vimrc.go)
	editor.SourceVimrc()

	// Enable raw mode
	origCfg, err := rawmode.Enable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error enabling raw mode: %v", err)
		os.Exit(1)
	}

	app.origTermCfg = origCfg

	// Get window size
	err = app.Screen.GetWindowSize()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting window size: %v", err)
		os.Exit(1)
	}
	//os.Exit(0) //debugging

	app.InitApp()

	// Set edPct BEFORE LoadInitialData() so it uses the correct value
	// LoadInitialData() will calculate divider and totaleditorcols based on this
	app.Screen.edPct = prefs.EdPct
	if editorOnly {
		// full-width editor; organizer never rendered (divider = 1)
		app.Screen.edPct = 100
	}

	app.LoadInitialData()

	if editorOnly {
		// There is no organizer in this mode: the editor opens the note
		// from the database itself.
		if err := app.openEditor(openId, ""); err != nil {
			rawmode.Restore(app.origTermCfg)
			fmt.Printf("Error: could not open note %d: %v\n", openId, err)
			os.Exit(1)
		}
		// openEditor's draw ends wherever its last cell was — the bottom
		// of the right border — and nothing places the cursor until the
		// first key or resize. A host that spawns an editor and shows it
		// at once (a VimangoHybrid pop-out) would show it there.
		app.returnCursor()
	}

	// Pasted text is to arrive marked as a paste, not as typed keys
	// (paste.go). quitApp turns this off again.
	fmt.Print(terminal.BracketedPasteOn)

	app.Run = true
	app.MainLoop()
}

package main

import (
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/slzatz/vimango/internal/localdb"
)

// CheckForMigrate reports whether --migrate was given.
func CheckForMigrate(args []string) bool {
	for _, arg := range args {
		if arg == "--migrate" {
			return true
		}
	}
	return false
}

// RunMigrate is `vimango --migrate`: bring this machine's vimango.db up to
// date (internal/localdb), say what changed, and return an exit code.
//
// Every start of vimango and vimango-sync runs localdb.Migrate quietly, so for
// those steps this is never required. One step is only here, rebuildTask. It
// is also for doing it deliberately -- after pulling a
// build that changes how the database is stored -- and seeing the result, or
// the reason it could not be done (another program in the middle of a write).
func RunMigrate() int {
	cfg, err := loadConfig("config.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: reading config.json: %v\n", err)
		return 1
	}
	path := cfg.Sqlite3.DB
	if _, err := os.Stat(path); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s not found (run './vimango --init' for a new installation)\n", path)
		return 1
	}
	db, err := localdb.Open(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: opening %s: %v\n", path, err)
		return 1
	}
	defer db.Close()

	rebuilt, err := rebuildTask(db, path)
	for _, c := range rebuilt {
		fmt.Printf("%s: %s\n", path, c)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s: %v\n", path, err)
		return 1
	}

	changes, err := localdb.Migrate(db)
	for _, c := range changes {
		fmt.Printf("%s: %s\n", path, c)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s: %v\nNothing was left half-done; run --migrate again.\n", path, err)
		return 1
	}
	if len(changes)+len(rebuilt) == 0 {
		fmt.Printf("%s: already up to date\n", path)
	}
	return 0
}

// rebuildTask is the one step only --migrate does (localdb.RebuildTask): it
// writes every note again, so the whole database is copied beside itself
// first, and the copy is left there.
func rebuildTask(db *sql.DB, path string) (changes []string, err error) {
	needed, err := localdb.NeedsTaskRebuild(db)
	if err != nil || !needed {
		return nil, err
	}
	backup := path + ".before-rebuild-" + time.Now().Format("20060102-150405") + ".bak" // gitignored: it is every note
	if _, err := db.Exec("VACUUM INTO ?", backup); err != nil {
		return nil, fmt.Errorf("backing up, so nothing was changed: %w", err)
	}
	changes, err = localdb.RebuildTask(db)
	return append([]string{"copied to " + backup}, changes...), err
}

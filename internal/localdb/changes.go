package localdb

import "database/sql"

// ChangeTable is the record of what a program that is no editor changed in
// the notes (store.Change: `vimango --write-note`, `--set-title` and the
// rest), kept so that the change can be taken back (`--undo-change`).
//
// One row is one value of one row replaced: which table, row and column, what
// the column held (was) and what it was given (became). change is the label
// that makes several rows one thing to take back -- everything an agent did
// for one request. was and became are NULL where the column was: task.note is
// NULL for a note with no text. A flag (star, archived, deleted) is '1' or
// '0'.
//
// A row that such a program made is one entry too (store.AddNote): its
// deleted flag, become '0', with was NULL, since there was no row. Taking
// that back sets the flag, which is how a row goes out of use here; a sync
// is what removes it.
//
// It is this machine's alone: sync carries the notes as they are now, and not
// what they were. row_id is the local id, with no foreign key: sync removes a
// note's row when the server says it is gone, and the record of it can
// outlive that until it is pruned by age.
const ChangeTable = "change_log"

const changeSchema = `CREATE TABLE IF NOT EXISTS change_log (
	id INTEGER PRIMARY KEY,
	change TEXT NOT NULL,
	written TEXT NOT NULL DEFAULT (datetime('now')),
	tbl TEXT NOT NULL,
	row_id INTEGER NOT NULL,
	col TEXT NOT NULL,
	was TEXT,
	became TEXT
)`

// ensureChangeLog makes the change log if the database has none.
func ensureChangeLog(db *sql.DB) (created bool, err error) {
	var n int
	err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", ChangeTable).Scan(&n)
	if err != nil || n > 0 {
		return false, err
	}
	// IF NOT EXISTS: another program starting at the same moment may have
	// made it since the question was asked
	if _, err := db.Exec(changeSchema); err != nil {
		return false, err
	}
	return true, nil
}

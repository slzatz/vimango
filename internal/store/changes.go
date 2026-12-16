package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// The notes are changed in two ways. A person changes them at an editor or
// in an organizer, with the methods of store.go: they are looking at what
// they replace, and vim can undo. A program that is no editor -- an agent
// asked to rewrite a note, or to move forty of them -- changes them with
// Change, which keeps what each value was, under a label, so that everything
// done under the label can be taken back (Changes, and ChangeIf with what
// each entry holds). The table is internal/localdb's (ChangeTable).

// ErrChanged means a row no longer holds the value something was about to
// act on: it was written in between.
var ErrChanged = errors.New("changed since")

// changesKept is how long the record of a change is kept, in days. It is
// pruned by every Change.
const changesKept = 30

// Column is one value of a row that Change can set. The ones there are are
// the variables below; the zero Column is none of them.
type Column struct {
	kind Kind
	name string // the column, as the table names it
	word string // ...and as a person does
	flag bool   // one of the yes-or-no columns, whose values are On and Off
}

var (
	NoteText     = Column{Task, "note", "text", false}
	NoteTitle    = Column{Task, "title", "title", false}
	NoteContext  = Column{Task, "context_uuid", "context", false} // by the context's uuid
	NoteFolder   = Column{Task, "folder_uuid", "folder", false}   // by the folder's uuid
	ContextTitle = Column{Context, "title", "title", false}
	FolderTitle  = Column{Folder, "title", "title", false}

	// The flags. A row that is deleted is still a row until a sync has told
	// the server and removes it, which is what lets a deletion be taken
	// back, and what taking back the making of a row comes to (Changed.Made).
	NoteStar       = Column{Task, "star", "star", true}
	NoteArchived   = Column{Task, "archived", "archived", true}
	NoteDeleted    = Column{Task, "deleted", "deleted", true}
	ContextDeleted = Column{Context, "deleted", "deleted", true}
	FolderDeleted  = Column{Folder, "deleted", "deleted", true}
)

var columns = []Column{NoteText, NoteTitle, NoteContext, NoteFolder, ContextTitle, FolderTitle,
	NoteStar, NoteArchived, NoteDeleted, ContextDeleted, FolderDeleted}

// On and Off are the two values of a flag.
const (
	On  = "1"
	Off = "0"
)

// DeletedOf is the deleted flag of a kind of row.
func DeletedOf(kind Kind) Column {
	switch kind {
	case Context:
		return ContextDeleted
	case Folder:
		return FolderDeleted
	}
	return NoteDeleted
}

// Kind is the kind of row the value is on.
func (c Column) Kind() Kind { return c.kind }

// String is the value's name in a sentence: "text", "title", "folder".
func (c Column) String() string { return c.word }

// Flag reports whether the column is a flag.
func (c Column) Flag() bool { return c.flag }

// stored is a value as this column holds it: an empty note is NULL, and a
// flag is 1 or 0.
func (c Column) stored(value string) any {
	switch {
	case c == NoteText:
		return nullable(value)
	case c.flag:
		return value == On
	}
	return value
}

// held is SQL for the column's value as Change is given it and the record
// keeps it: text, with ” for a note that has none, and '1' or '0' for a
// flag (cast, since the integer 1 and the text '1' are not equal in SQLite).
func (c Column) held() string {
	if c.flag {
		return "cast(coalesce(" + c.name + ", 0) AS TEXT)"
	}
	return "coalesce(" + c.name + ", '')"
}

// Change sets one value of the row with an id and records what it replaced
// under label, which it returns. With no label the change gets one of its
// own ("c12"). A row that already holds the value is left as it is --
// nothing recorded, modified not moved -- and the label returned is "".
// ErrNotFound when there is no such row.
func (s *Store) Change(label string, c Column, id int, value string) (string, error) {
	return s.change(label, c, id, value, nil)
}

// ChangeIf is Change for a row that still holds was, and ErrChanged, with
// the row left alone, for one that does not: it was written in between. It
// is how a note read a while ago is replaced, and how a change is taken
// back, since an entry of Changes says what the change left.
func (s *Store) ChangeIf(label string, c Column, id int, value, was string) (string, error) {
	return s.change(label, c, id, value, &was)
}

// change is the two above. The record and the row are one transaction, whose
// first statement is the record's INSERT ... SELECT of the value now: so
// what is kept is what was replaced, whatever another process wrote a moment
// before, and nothing is read first under a lock that would then have to
// become a writer's.
func (s *Store) change(label string, c Column, id int, value string, was *string) (string, error) {
	if c == (Column{}) {
		return "", errors.New("store: no column to change")
	}
	if c.flag && value != On && value != Off {
		return "", fmt.Errorf("store: %q is no value for a flag", value)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	now := c.held()
	insert := fmt.Sprintf("INSERT INTO change_log (change, tbl, row_id, col, was, became) "+
		"SELECT ?, ?, id, ?, %s, ? FROM %s WHERE id=? AND %s <> ?", c.name, c.kind, now)
	args := []any{label, string(c.kind), c.name, c.stored(value), id, value}
	if was != nil {
		insert += " AND " + now + " = ?"
		args = append(args, *was)
	}
	res, err := tx.Exec(insert+";", args...)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// nothing was replaced: say which of the three reasons it is
		var held sql.NullString
		if err := tx.QueryRow(fmt.Sprintf("SELECT %s FROM %s WHERE id=?;", now, c.kind), id).Scan(&held); err != nil {
			return "", notFound(err, "%s %d", c.kind, id)
		}
		if held.String == value {
			return "", nil
		}
		return "", fmt.Errorf("the %s of %s %d: %w", c, c.kind, id, ErrChanged)
	}
	if label, err = labelled(tx, label, res); err != nil {
		return "", err
	}
	if _, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s=?, modified=datetime('now') WHERE id=?;", c.kind, c.name), c.stored(value), id); err != nil {
		return "", err
	}
	if err := prune(tx); err != nil {
		return "", err
	}
	return label, tx.Commit()
}

// labelled is the label of the entry res wrote: the one it was written
// with, or with none one of its own, "c12", from the entry's id.
func labelled(tx *sql.Tx, label string, res sql.Result) (string, error) {
	if label != "" {
		return label, nil
	}
	entry, err := res.LastInsertId()
	if err != nil {
		return "", err
	}
	label = fmt.Sprintf("c%d", entry)
	_, err = tx.Exec("UPDATE change_log SET change=? WHERE id=?;", label, entry)
	return label, err
}

// prune drops the entries that have been kept long enough.
func prune(tx *sql.Tx) error {
	_, err := tx.Exec("DELETE FROM change_log WHERE written < datetime('now', ?);", fmt.Sprintf("-%d days", changesKept))
	return err
}

// AddNote makes a new note, with text or none, in a context and a folder (by
// uuid), and records that it was made, under label as Change would. It
// returns the note's id and the label.
//
// What is recorded is one entry, whatever the note was made with: its
// deleted flag, which was nothing and became Off. Taking that back deletes
// the note, text and all (Changed.Made).
func (s *Store) AddNote(label, title, text, contextUUID, folderUUID string) (id int, change string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	err = tx.QueryRow("INSERT INTO task (title, note, folder_uuid, context_uuid, added) "+
		"VALUES (?, ?, ?, ?, datetime('now')) RETURNING id;",
		title, nullable(text), folderUUID, contextUUID).Scan(&id)
	if err != nil {
		return 0, "", err
	}
	if change, err = made(tx, label, Task, id); err != nil {
		return 0, "", err
	}
	return id, change, tx.Commit()
}

// AddContainerAs is AddContainer for a program: the container is made, and
// that it was is recorded under label, as AddNote records a note. A title
// some row of the kind already has, deleted or not, is an error (Titled
// says which; the title is unique).
func (s *Store) AddContainerAs(label string, kind Kind, title string) (id int, change string, err error) {
	if err := kind.check(true); err != nil {
		return 0, "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	stmt := fmt.Sprintf("INSERT INTO %s (title, uuid, star, deleted, modified) "+
		"VALUES (?, ?, False, False, datetime('now')) RETURNING id;", kind)
	if err = tx.QueryRow(stmt, title, uuid.New().String()).Scan(&id); err != nil {
		return 0, "", err
	}
	if change, err = made(tx, label, kind, id); err != nil {
		return 0, "", err
	}
	return id, change, tx.Commit()
}

// made records that a row was made: its deleted flag, with no value before.
func made(tx *sql.Tx, label string, kind Kind, id int) (string, error) {
	res, err := tx.Exec("INSERT INTO change_log (change, tbl, row_id, col, was, became) VALUES (?, ?, ?, 'deleted', NULL, 0);",
		label, string(kind), id)
	if err != nil {
		return "", err
	}
	if label, err = labelled(tx, label, res); err != nil {
		return "", err
	}
	return label, prune(tx)
}

// Changed is one entry of the record: a value of a row, what it was and what
// the change left there.
//
// Made is the entry of a row the change made (AddNote, AddContainerAs). There
// was no row before, and a row cannot be taken back to nothing here: the
// server may know it by now, and a sync is what removes rows. So Was is On
// for it, deleted, which is as near as a row comes and is what a sync then
// carries out.
type Changed struct {
	Column  Column
	ID      int    // the row's
	Was     string // "" for a note that had no text
	Became  string
	Made    bool
	Written string // UTC, SQLite's format
}

// Changes is what was changed under a label, last change first, which is the
// order to take it back in. ErrNotFound when nothing is on record under it.
func (s *Store) Changes(label string) ([]Changed, error) {
	rows, err := s.db.Query("SELECT tbl, col, row_id, was, became, written FROM change_log WHERE change=? ORDER BY id DESC;", label)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var changes []Changed
	for rows.Next() {
		var c Changed
		var tbl, col string
		var was, became sql.NullString
		if err := rows.Scan(&tbl, &col, &c.ID, &was, &became, &c.Written); err != nil {
			return nil, err
		}
		for _, known := range columns {
			if string(known.kind) == tbl && known.name == col {
				c.Column = known
			}
		}
		if c.Column == (Column{}) {
			// written by a build that changes more than this one does:
			// taking back the rest of it would be half an undo
			return nil, fmt.Errorf("change %s holds %s.%s, which this build cannot take back", label, tbl, col)
		}
		c.Was, c.Became = was.String, became.String
		if c.Column.flag && !was.Valid {
			c.Made, c.Was = true, On
		}
		changes = append(changes, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, fmt.Errorf("a change labelled %q: %w", label, ErrNotFound)
	}
	return changes, nil
}

// ContainerID is the id of the container of a kind with a title. ErrNotFound
// when there is none.
func (s *Store) ContainerID(kind Kind, title string) (id int, err error) {
	if err := kind.check(true); err != nil {
		return 0, err
	}
	err = s.db.QueryRow(fmt.Sprintf("SELECT id FROM %s WHERE title=?;", kind), title).Scan(&id)
	return id, notFound(err, "a %s titled %q", kind, title)
}

// Titled is the container of a kind with a title, which may be a deleted one:
// a deleted container keeps its row, and its title, until a sync removes it.
type Titled struct {
	ID      int
	UUID    string
	Deleted bool
}

// Titled finds a container by its title. ErrNotFound when no row has it.
func (s *Store) Titled(kind Kind, title string) (t Titled, err error) {
	if err := kind.check(true); err != nil {
		return t, err
	}
	err = s.db.QueryRow(fmt.Sprintf("SELECT id, uuid, coalesce(deleted, 0) FROM %s WHERE title=?;", kind), title).
		Scan(&t.ID, &t.UUID, &t.Deleted)
	return t, notFound(err, "a %s titled %q", kind, title)
}

// NotesIn is how many notes are in the container with an id, archived ones
// counted and deleted ones not.
func (s *Store) NotesIn(kind Kind, id int) (n int, err error) {
	if err := kind.check(true); err != nil {
		return 0, err
	}
	err = s.db.QueryRow(fmt.Sprintf("SELECT count(*) FROM task WHERE %s_uuid = (SELECT uuid FROM %s WHERE id=?) "+
		"AND coalesce(deleted, 0) = 0;", kind, kind), id).Scan(&n)
	return n, err
}

// nullable is a note's text as the database holds it: an empty note is NULL.
func nullable(text string) sql.NullString {
	return sql.NullString{String: text, Valid: text != ""}
}

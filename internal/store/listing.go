package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// What a program that works on the notes is shown of them (`vimango
// --list-notes`, `--search-notes`, `--note-info`, `--list-contexts`,
// `--list-folders`): each note with the titles of its context and folder,
// which is how such a program names them. The lists the organizer draws are
// Entries and Search, above, which carry the note's text and no containers.

// Listed is a note as such a list shows it.
type Listed struct {
	ID       int
	TID      int // 0 until the note has synced
	Title    string
	Star     bool
	Context  string // its context's title; "" if that row is gone
	Folder   string
	Modified string // UTC, SQLite's format
}

const listedColumns = "task.id, task.tid, task.title, task.star, coalesce(context.title, ''), coalesce(folder.title, ''), coalesce(task.modified, '')"

const listedJoins = " LEFT JOIN context ON context.uuid = task.context_uuid LEFT JOIN folder ON folder.uuid = task.folder_uuid"

// live is the notes a list is of: not deleted, not archived.
const live = "task.deleted = false AND task.archived = false"

// List is the live notes in a context and a folder, both by title and
// either left empty for "any", last modified first. limit is the most to
// return, 0 for all of them; total is how many there are.
func (s *Store) List(context, folder string, limit int) (notes []Listed, total int, err error) {
	where, args := live, []any{}
	if context != "" {
		where += " AND context.title = ?"
		args = append(args, context)
	}
	if folder != "" {
		where += " AND folder.title = ?"
		args = append(args, folder)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM task"+listedJoins+" WHERE "+where+";", args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	notes, err = s.listed("SELECT "+listedColumns+" FROM task"+listedJoins+" WHERE "+where+
		" ORDER BY task.modified DESC, task.id DESC LIMIT ?;", append(args, sqlLimit(limit))...)
	return notes, total, err
}

// Find is the live notes matching a full-text query, best match first, as
// Search ranks them. limit is the most to return, 0 for all. The query is
// FTS5's syntax, and one it cannot parse is an error: Phrase makes any text
// a query that parses.
func (s *Store) Find(query string, limit int) ([]Listed, error) {
	return s.listed("SELECT "+listedColumns+" FROM task_fts JOIN task ON task.id = task_fts.rowid"+listedJoins+
		" WHERE task_fts MATCH ? AND "+live+" ORDER BY "+searchRank+" LIMIT ?;", query, sqlLimit(limit))
}

// Phrase is text as an FTS5 query for those words in that order. FTS5's
// query language gives meaning to punctuation, so ordinary text -- foo-bar,
// c++, @theme -- is a syntax error as a query; as a phrase it always parses.
// The index drops punctuation when it stores words, so the phrase finds the
// words alone.
func Phrase(text string) string {
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}

func (s *Store) listed(query string, args ...any) ([]Listed, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notes []Listed
	for rows.Next() {
		var n Listed
		var tid sql.NullInt64
		if err := rows.Scan(&n.ID, &tid, &n.Title, &n.Star, &n.Context, &n.Folder, &n.Modified); err != nil {
			return nil, err
		}
		n.TID = int(tid.Int64)
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

// sqlLimit is a limit as SQLite takes one: a negative LIMIT is no limit.
func sqlLimit(limit int) int {
	if limit <= 0 {
		return -1
	}
	return limit
}

// Used is a context or a folder, and how many live notes are in it.
type Used struct {
	Title string
	Star  bool
	Notes int
}

// ContainersInUse lists the contexts or the folders that have not been
// deleted, by title, each with the number of live notes in it: the number
// List would return for it.
func (s *Store) ContainersInUse(kind Kind) ([]Used, error) {
	if kind != Context && kind != Folder {
		return nil, fmt.Errorf("store: notes are not counted by %q", string(kind))
	}
	rows, err := s.db.Query(fmt.Sprintf("SELECT c.title, c.star, count(task.id) FROM %[1]s c "+
		"LEFT JOIN task ON task.%[1]s_uuid = c.uuid AND "+live+
		" WHERE c.deleted = false GROUP BY c.id ORDER BY c.title COLLATE NOCASE ASC;", kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var used []Used
	for rows.Next() {
		var u Used
		if err := rows.Scan(&u.Title, &u.Star, &u.Notes); err != nil {
			return nil, err
		}
		used = append(used, u)
	}
	return used, rows.Err()
}

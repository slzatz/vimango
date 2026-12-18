package sync

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
)

// A database whose answer to one query breaks off after its first row, as a
// connection lost in the middle of a result does: the driver's Next returns
// the error, database/sql ends the loop as it does at the last row, and the
// error is in rows.Err() for whoever asks. Every other query has no rows. The
// data source name is the text that picks the query. It needs no server, so
// these tests run with the rest of the suite.
type cutDriver struct{}

var errCut = errors.New("connection lost")

func init() { sql.Register("cutrows", cutDriver{}) }

func (cutDriver) Open(pick string) (driver.Conn, error) { return cutConn{pick}, nil }

type cutConn struct{ pick string }

func (c cutConn) Prepare(query string) (driver.Stmt, error) { return cutStmt{c.pick, query}, nil }
func (cutConn) Close() error                                { return nil }
func (cutConn) Begin() (driver.Tx, error)                   { return nil, errors.New("cutrows: no transactions") }

type cutStmt struct{ pick, query string }

func (cutStmt) Close() error  { return nil }
func (cutStmt) NumInput() int { return -1 }
func (cutStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("cutrows: nothing is written")
}
func (s cutStmt) Query([]driver.Value) (driver.Rows, error) {
	return &cutRows{cols: selected(s.query), cut: strings.Contains(s.query, s.pick)}, nil
}

type cutRows struct {
	cols []string
	cut  bool
	read int
}

func (r *cutRows) Columns() []string { return r.cols }
func (r *cutRows) Close() error      { return nil }
func (r *cutRows) Next(dest []driver.Value) error {
	if !r.cut {
		return io.EOF
	}
	if r.read++; r.read > 1 {
		return errCut
	}
	for i := range dest {
		dest[i] = int64(1) // scans into every type sync reads a column as
	}
	return nil
}

// selected names one column for each expression between SELECT and FROM.
func selected(query string) []string {
	list := strings.TrimPrefix(query, "SELECT ")
	if i := strings.Index(list, " FROM "); i >= 0 {
		list = list[:i]
	}
	cols, depth := []string{"c"}, 0
	for _, r := range list {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == ',' && depth == 0:
			cols = append(cols, "c")
		}
	}
	return cols
}

// A result that breaks off part way is not the whole result. Until 2026-12-18
// the loops that read what changed ended at the first Next that said no and
// never asked why: a connection lost in the middle of the server's changes
// left a sync that applied the rows it had, called itself a success and moved
// the watermark past the rows it had not read, which no later sync asks for.
func TestFetchSaysWhenAResultBreaksOff(t *testing.T) {
	const never = "\x00"
	for _, tc := range []struct{ name, server, client string }{
		{"the server's contexts", "FROM context WHERE modified", never},
		{"the server's keywords", "FROM keyword WHERE modified", never},
		{"the server's notes", "taskwarrior_uuid FROM task WHERE modified", never},
		{"the server's deleted notes", "SELECT tid, title FROM task", never},
		{"this client's folders", never, "FROM folder WHERE substr"},
		{"this client's notes", never, "taskwarrior_uuid FROM task WHERE substr"},
		{"this client's deleted notes", never, "SELECT id, tid, title, modified, server_modified FROM task"},
	} {
		pg, err := sql.Open("cutrows", tc.server)
		if err != nil {
			t.Fatal(err)
		}
		client, err := sql.Open("cutrows", tc.client)
		if err != nil {
			t.Fatal(err)
		}
		s := New(client, pg, "test", "test")
		changes, err := s.fetchAllChanges("1970-01-01 00:00:00", "1970-01-01 00:00:00", io.Discard)
		switch {
		case err == nil:
			t.Errorf("%s broke off after one row: fetchAllChanges returned %d changes and no error", tc.name, changes.reportChanges(io.Discard))
		case !strings.Contains(err.Error(), errCut.Error()):
			t.Errorf("%s broke off after one row: the error does not say why: %v", tc.name, err)
		}
		pg.Close()
		client.Close()
	}
}

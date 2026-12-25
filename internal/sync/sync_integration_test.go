package sync

// Integration tests: two or more simulated clients (each its own SQLite
// pair in a temp dir) syncing through one throwaway Postgres database.
//
// They need a Postgres the tests may create databases on, e.g.
//
//	VIMANGO_TEST_PG='host=127.0.0.1 port=54329 user=postgres sslmode=disable' \
//	  CGO_ENABLED=1 go test --tags=fts5 ./internal/sync/
//
// and are skipped when VIMANGO_TEST_PG is unset. Every test gets a fresh
// database built from schema/postgres.sql.

import (
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slzatz/vimango/internal/localdb"

	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
)

// clientSchema mirrors sqliteSchema in ~/vimango/init.go, minus
// server_modified and taskwarrior_uuid, so every test also exercises
// ensureSyncColumns.
const clientSchema = `
CREATE TABLE context (id INTEGER PRIMARY KEY, tid INTEGER UNIQUE, uuid TEXT NOT NULL UNIQUE, title TEXT NOT NULL UNIQUE,
	star BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, modified TEXT DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE folder (id INTEGER PRIMARY KEY, tid INTEGER UNIQUE, uuid TEXT NOT NULL UNIQUE, title TEXT NOT NULL UNIQUE,
	star BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, modified TEXT DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE keyword (id INTEGER PRIMARY KEY, tid INTEGER UNIQUE, uuid TEXT NOT NULL UNIQUE, title TEXT NOT NULL UNIQUE,
	star BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, modified TEXT DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE task (
	id INTEGER PRIMARY KEY, tid INTEGER UNIQUE, star BOOLEAN DEFAULT FALSE, title TEXT NOT NULL,
	folder_tid INTEGER %[1]s, context_tid INTEGER %[1]s,
	folder_uuid TEXT NOT NULL DEFAULT '00000000-0000-0000-0000-000000000002',
	context_uuid TEXT NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
	note TEXT, archived BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, added TEXT NOT NULL,
	modified TEXT DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY(folder_uuid) REFERENCES folder (uuid), FOREIGN KEY(context_uuid) REFERENCES context (uuid));
CREATE TABLE sync (id INTEGER PRIMARY KEY, machine TEXT NOT NULL UNIQUE, timestamp TEXT DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE task_keyword (task_tid INTEGER NOT NULL, keyword_tid INTEGER, keyword_uuid TEXT NOT NULL,
	PRIMARY KEY (task_tid, keyword_uuid), FOREIGN KEY(task_tid) REFERENCES task (tid),
	FOREIGN KEY(keyword_uuid) REFERENCES keyword (uuid));
INSERT INTO context (title, tid, uuid) VALUES ('none', 1, '00000000-0000-0000-0000-000000000001');
INSERT INTO folder (title, tid, uuid) VALUES ('none', 1, '00000000-0000-0000-0000-000000000002');
INSERT INTO sync (machine, timestamp) VALUES ('server', '1970-01-01 00:00:00'), ('client', '1970-01-01 00:00:00');
`

type testClient struct {
	t    *testing.T
	name string
	s    *Syncer
}

// newServer creates a fresh Postgres database and returns a handle to it.
func newServer(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("VIMANGO_TEST_PG")
	if dsn == "" {
		t.Skip("VIMANGO_TEST_PG not set")
	}
	admin, err := sql.Open("postgres", dsn+" dbname=postgres")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("vimango_test_%d", rand.Int63())
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatalf("creating test database: %v", err)
	}
	t.Cleanup(func() {
		admin, err := sql.Open("postgres", dsn+" dbname=postgres")
		if err == nil {
			admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
			admin.Close()
		}
	})

	pg, err := sql.Open("postgres", dsn+" dbname="+name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pg.Close() })
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema", "postgres.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Exec(string(schema)); err != nil {
		t.Fatalf("loading postgres schema: %v", err)
	}
	return pg
}

// newClient creates a client database pair. tidDefault is the DEFAULT
// clause for task.context_tid/folder_tid ("" reproduces issue 7).
func newClient(t *testing.T, name string, pg *sql.DB, tidDefault string) *testClient {
	t.Helper()
	dir := t.TempDir()
	mainDB, err := sql.Open("sqlite3", filepath.Join(dir, "vimango.db"))
	if err != nil {
		t.Fatal(err)
	}
	mainDB.SetMaxOpenConns(1)
	t.Cleanup(func() { mainDB.Close() })
	if _, err := mainDB.Exec(fmt.Sprintf(clientSchema, tidDefault)); err != nil {
		t.Fatalf("client schema: %v", err)
	}
	if _, err := mainDB.Exec("PRAGMA foreign_keys=ON;"); err != nil {
		t.Fatal(err)
	}
	// the search index and its triggers, as every client database has them
	if _, err := localdb.Migrate(mainDB); err != nil {
		t.Fatalf("migrating client: %v", err)
	}
	return &testClient{t: t, name: name, s: New(mainDB, pg, "test", "test")}
}

func (c *testClient) exec(query string, args ...interface{}) sql.Result {
	c.t.Helper()
	res, err := c.s.MainDB.Exec(query, args...)
	if err != nil {
		c.t.Fatalf("%s: %s: %v", c.name, query, err)
	}
	return res
}

func (c *testClient) sync() string {
	c.t.Helper()
	log, err := c.s.Synchronize(false)
	if err != nil {
		c.t.Fatalf("%s sync failed: %v\n%s", c.name, err, log)
	}
	return log
}

func (c *testClient) addNote(title, note string) int {
	c.t.Helper()
	res := c.exec("INSERT INTO task (title, note, added) VALUES (?, ?, datetime('now'));", title, note)
	id, _ := res.LastInsertId()
	return int(id)
}

func (c *testClient) edit(id int, note string) {
	c.t.Helper()
	c.exec("UPDATE task SET note=?, modified=datetime('now') WHERE id=?;", note, id)
}

func (c *testClient) remove(id int) {
	c.t.Helper()
	c.exec("UPDATE task SET deleted=true, modified=datetime('now') WHERE id=?;", id)
}

func (c *testClient) tidOf(id int) int {
	c.t.Helper()
	var tid sql.NullInt64
	if err := c.s.MainDB.QueryRow("SELECT tid FROM task WHERE id=?;", id).Scan(&tid); err != nil {
		c.t.Fatalf("%s: tid of id %d: %v", c.name, id, err)
	}
	return int(tid.Int64)
}

func (c *testClient) idOf(tid int) int {
	c.t.Helper()
	var id int
	if err := c.s.MainDB.QueryRow("SELECT id FROM task WHERE tid=?;", tid).Scan(&id); err != nil {
		c.t.Fatalf("%s: id of tid %d: %v", c.name, tid, err)
	}
	return id
}

// notes returns title -> note for every live local task.
func (c *testClient) notes() map[string]string {
	c.t.Helper()
	rows, err := c.s.MainDB.Query("SELECT title, COALESCE(note, '') FROM task WHERE deleted=false;")
	if err != nil {
		c.t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var title, note string
		rows.Scan(&title, &note)
		m[title] = note
	}
	return m
}

func (c *testClient) count(db *sql.DB, query string, args ...interface{}) int {
	c.t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		c.t.Fatalf("%s: %s: %v", c.name, query, err)
	}
	return n
}

func (c *testClient) probe() int {
	c.t.Helper()
	n, err := c.s.Probe()
	if err != nil {
		c.t.Fatalf("%s probe: %v", c.name, err)
	}
	return n
}

func serverNote(t *testing.T, pg *sql.DB, tid int) (note string, deleted bool, modified string) {
	t.Helper()
	if err := pg.QueryRow("SELECT COALESCE(note, ''), deleted, modified::text FROM task WHERE tid=$1;", tid).
		Scan(&note, &deleted, &modified); err != nil {
		t.Fatalf("server tid %d: %v", tid, err)
	}
	return
}

func conflictTitle(title string) string {
	return fmt.Sprintf("%s (conflict %s)", title, time.Now().Format("2006-01-02"))
}

// The basic round trip, and no ping-pong: a sync with nothing new to do
// must not push anything, or every client would bounce rows forever.
func TestRoundTripWithoutChurn(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("shopping", "milk")
	a.sync()
	tid := a.tidOf(id)
	if tid < 1 {
		t.Fatal("A's note got no tid")
	}

	if n := b.probe(); n == 0 {
		t.Error("B's probe saw nothing to pull")
	}
	b.sync()
	if got := b.notes()["shopping"]; got != "milk" {
		t.Fatalf("B has %q, want milk", got)
	}
	if n := b.probe(); n != 0 {
		t.Errorf("B's probe after syncing = %d, want 0", n)
	}

	b.edit(b.idOf(tid), "milk, eggs")
	b.sync()
	a.sync()
	if got := a.notes()["shopping"]; got != "milk, eggs" {
		t.Fatalf("A has %q after B's edit", got)
	}

	_, _, before := serverNote(t, pg, tid)
	for i := 0; i < 2; i++ {
		for _, c := range []*testClient{a, b} {
			// hybrid shows this count; our own pushes coming back through
			// the watermark overlap must not be in it.
			if log := c.sync(); !strings.Contains(log, "is: **0**") {
				t.Errorf("%s: idle sync reported changes:\n%s", c.name, log)
			}
		}
	}
	if _, _, after := serverNote(t, pg, tid); after != before {
		t.Errorf("idle syncs re-pushed the note: server modified %s -> %s", before, after)
	}
	if n := a.probe(); n != 0 {
		t.Errorf("A's probe after idle syncs = %d, want 0 (own pushes counted as changes?)", n)
	}
}

// Issue 3: the losing edit is kept, not discarded.
func TestConflictKeepsLosingEdit(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("plan", "v1")
	a.sync()
	tid := a.tidOf(id)
	b.sync()

	a.edit(id, "A's edit")
	a.sync()
	b.edit(b.idOf(tid), "B's edit")
	log := b.sync()

	// hybrid opens the sync log on this marker, so a conflict copy is seen.
	if !strings.Contains(log, "Server won:") {
		t.Errorf("conflict not reported with the marker hybrid looks for:\n%s", log)
	}
	notes := b.notes()
	if notes["plan"] != "A's edit" {
		t.Errorf("B's plan = %q, want the server's (A's) edit\n%s", notes["plan"], log)
	}
	if notes[conflictTitle("plan")] != "B's edit" {
		t.Errorf("B lost its edit; notes = %v\n%s", notes, log)
	}

	a.sync()
	if got := a.notes()[conflictTitle("plan")]; got != "B's edit" {
		t.Errorf("the conflict copy did not reach A; A has %v", a.notes())
	}
}

// Both sides making the same change is not a conflict.
func TestIdenticalEditsAreNotAConflict(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("same", "v1")
	a.sync()
	b.sync()
	a.edit(id, "v2")
	b.edit(b.idOf(a.tidOf(id)), "v2")
	a.sync()
	b.sync()
	if len(b.notes()) != 1 {
		t.Errorf("identical edits produced a conflict copy: %v", b.notes())
	}
}

// Issue 1: a server row committed while another client's sync was running
// carries a modified earlier than that sync's end; it must still be pulled.
func TestServerWriteDuringSyncIsPulled(t *testing.T) {
	pg := newServer(t)
	a := newClient(t, "A", pg, "DEFAULT 1")
	a.sync()

	// What a write landing mid-sync looks like afterwards: stamped before
	// the sync finished.
	if _, err := pg.Exec("INSERT INTO task (title, note, added, modified) VALUES ('late', 'x', now(), now() - interval '1 minute');"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if _, ok := a.notes()["late"]; !ok {
		t.Error("a server row stamped inside the last sync's window was never pulled")
	}
}

// Missed issue A: a local write landing while a sync runs is stamped before
// that sync's end; it must still be pushed.
func TestLocalWriteDuringSyncIsPushed(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
	a.sync()

	a.exec("INSERT INTO task (title, note, added, modified) VALUES ('mid-sync', 'x', datetime('now'), datetime('now', '-1 second'));")
	a.sync()
	b.sync()
	if _, ok := b.notes()["mid-sync"]; !ok {
		t.Error("a local row stamped inside the last sync's window was never pushed")
	}
}

// Issue 2, push side: a row that fails to push is retried.
func TestFailedPushIsRetried(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
	if _, err := pg.Exec("ALTER TABLE task ADD CONSTRAINT no_boom CHECK (title <> 'boom');"); err != nil {
		t.Fatal(err)
	}
	a.addNote("boom", "x")
	a.addNote("fine", "y")
	log := a.sync()
	if !strings.Contains(log, "failed to push (retried next sync): 1") {
		t.Errorf("push failure not reported:\n%s", log)
	}

	if _, err := pg.Exec("ALTER TABLE task DROP CONSTRAINT no_boom;"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	b.sync()
	if _, ok := b.notes()["boom"]; !ok {
		t.Errorf("the failed row was never retried; B has %v", b.notes())
	}
}

// Issue 2, pull side: a row that fails to apply is pulled again.
func TestFailedPullIsRetried(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
	b.exec("CREATE TRIGGER boom BEFORE INSERT ON task WHEN NEW.title='boom' BEGIN SELECT RAISE(ABORT, 'boom'); END;")

	a.addNote("boom", "x")
	a.sync()
	log := b.sync()
	if !strings.Contains(log, "not advanced") {
		t.Errorf("server watermark advanced past a failed pull:\n%s", log)
	}

	b.exec("DROP TRIGGER boom;")
	b.sync()
	if _, ok := b.notes()["boom"]; !ok {
		t.Error("the failed pull was never retried")
	}
}

// Keywords are not synced, in either direction, and a sync leaves the links a
// note has alone: this client's when the note is pulled, the server's when it
// is pushed. The server's two tables are away for every sync here, so one that
// asked for either would fail. Until 2026-12-18 a pull deleted the links of
// each note it updated and read them again from the server; when that query
// failed the sync was a success and the links were gone, and the note's next
// push removed them from the server, and so from every client.
func TestKeywordsAreNotSynced(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
	server := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := pg.Exec(query, args...); err != nil {
			t.Fatalf("server: %s: %v", query, err)
		}
	}

	id := a.addNote("heron", "wading bird")
	a.sync()
	b.sync()
	tid := a.tidOf(id)

	// a keyword and a link to it, on A and on the server, as years of use left them
	a.exec("INSERT INTO keyword (title, uuid, tid) VALUES ('wetland', 'kw-wetland', 7);")
	a.exec("INSERT INTO task_keyword (task_tid, keyword_tid, keyword_uuid) VALUES (?, 7, 'kw-wetland');", tid)
	server("INSERT INTO keyword (tid, uuid, title) VALUES (7, 'kw-wetland', 'wetland');")
	server("INSERT INTO task_keyword (task_tid, keyword_tid, keyword_uuid) VALUES ($1, 7, 'kw-wetland');", tid)
	if n := a.probe(); n != 0 {
		t.Errorf("A's probe counts %d changes for a keyword on the server, which no sync applies", n)
	}
	server("ALTER TABLE task_keyword RENAME TO task_keyword_away;")
	server("ALTER TABLE keyword RENAME TO keyword_away;")

	links := func(c *testClient) int {
		return c.count(c.s.MainDB, "SELECT COUNT(*) FROM task_keyword WHERE task_tid=?;", tid)
	}
	clean := func(c *testClient, when string) {
		t.Helper()
		if log := c.sync(); strings.Contains(log, "rror") {
			t.Errorf("%s's sync %s:\n%s", c.name, when, log)
		}
	}

	// the note pushed from A, pulled and pushed back by B, and pulled by A
	a.edit(id, "long legs")
	clean(a, "pushing the note")
	clean(b, "pulling the note")
	b.edit(b.idOf(tid), "longer legs")
	clean(b, "pushing the note back")
	clean(a, "pulling the note back")
	if got := a.notes()["heron"]; got != "longer legs" {
		t.Errorf("A has %q, want B's edit", got)
	}
	if n := links(a); n != 1 {
		t.Errorf("A has %d keyword links on the note after pulling it, want the 1 it had", n)
	}
	if n := b.count(b.s.MainDB, "SELECT (SELECT COUNT(*) FROM keyword) + (SELECT COUNT(*) FROM task_keyword);"); n != 0 {
		t.Errorf("B was given %d keyword rows", n)
	}

	// the note deleted on B: A's links go with A's row, which they refer to
	b.remove(b.idOf(tid))
	clean(b, "pushing the delete")
	clean(a, "pulling the delete")
	if _, there := a.notes()["heron"]; there {
		t.Error("A still has the note B deleted")
	}
	if n := links(a); n != 0 {
		t.Errorf("A has %d keyword links to a note it no longer has", n)
	}

	server("ALTER TABLE keyword_away RENAME TO keyword;")
	server("ALTER TABLE task_keyword_away RENAME TO task_keyword;")
	if n := a.count(pg, "SELECT COUNT(*) FROM task_keyword WHERE task_tid=$1;", tid); n != 1 {
		t.Errorf("the server has %d keyword links on the note, want the 1 it had", n)
	}
}

// The client's search index is not sync's job any more: triggers in the client
// database follow what sync writes. This runs a note through its life on two
// clients and checks each one's index at every step. (Issue 6 was sync leaving
// index rows behind for deleted notes, back when it maintained the index.)
func TestSearchIndexFollowsSync(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
	hits := func(c *testClient, q string) int {
		return c.count(c.s.MainDB, "SELECT COUNT(*) FROM task_fts WHERE task_fts MATCH ?;", q)
	}
	want := func(c *testClient, q string, n int, when string) {
		t.Helper()
		if got := hits(c, q); got != n {
			t.Errorf("%s, %s: search %q finds %d notes, want %d", c.name, when, q, got, n)
		}
	}

	id := a.addNote("heron", "wading bird")
	want(a, "wading", 1, "before the note has synced")

	a.sync()
	b.sync()
	want(a, "heron", 1, "after pushing")
	want(b, "heron", 1, "after pulling a new note")
	want(b, "wading", 1, "after pulling a new note")

	a.edit(id, "long legs")
	a.sync()
	b.sync()
	want(b, "wading", 0, "after pulling an edit")
	want(b, "legs", 1, "after pulling an edit")

	// a keyword, which is the index's tag column: A's own, since keywords are
	// not synced, and still what A finds the note by after a sync
	a.exec("INSERT INTO keyword (title, uuid) VALUES ('wetland', 'kw-wetland');")
	a.exec("INSERT INTO task_keyword (task_tid, keyword_tid, keyword_uuid) VALUES (?, NULL, 'kw-wetland');", a.tidOf(id))
	a.exec("UPDATE task SET modified=datetime('now') WHERE id=?;", id)
	want(a, "wetland", 1, "after attaching a keyword")
	a.sync()
	b.sync()
	want(a, "wetland", 1, "after pushing a note with a keyword")
	want(b, "wetland", 0, "after pulling a note with a keyword on another client")

	a.remove(id)
	a.sync()
	b.sync()
	for _, c := range []*testClient{a, b} {
		want(c, "heron", 0, "after the delete")
		want(c, "wetland", 0, "after the delete")
		if n := c.count(c.s.MainDB, "SELECT (SELECT COUNT(*) FROM task_fts WHERE rowid NOT IN (SELECT id FROM task)) + (SELECT COUNT(*) FROM task WHERE id NOT IN (SELECT rowid FROM task_fts));"); n != 0 {
			t.Errorf("%s: %d index rows without a note, or notes without an index row", c.name, n)
		}
		if _, err := c.s.MainDB.Exec("INSERT INTO task_fts(task_fts) VALUES ('integrity-check');"); err != nil {
			t.Errorf("%s: index integrity check: %v", c.name, err)
		}
	}
}

// Issue 7: a database with no DEFAULT on the *_tid columns can push.
func TestPushFromInitSchemaWithoutTidDefaults(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, ""), newClient(t, "B", pg, "DEFAULT 1")

	a.addNote("fresh install", "x")
	log := a.sync()
	b.sync()
	if _, ok := b.notes()["fresh install"]; !ok {
		t.Errorf("note with NULL context_tid/folder_tid never reached the server\n%s", log)
	}
	var ctx string
	pg.QueryRow("SELECT context_uuid FROM task WHERE title='fresh install';").Scan(&ctx)
	if ctx != DefaultContextUUID {
		t.Errorf("server context_uuid = %q, want the 'none' uuid", ctx)
	}
}

// Missed issue D: an edit to a note deleted elsewhere is kept.
func TestEditOfNoteDeletedElsewhereIsKept(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("doomed", "v1")
	a.sync()
	tid := a.tidOf(id)
	b.sync()

	b.remove(b.idOf(tid))
	b.sync()
	a.edit(id, "A's edit")
	a.sync()

	notes := a.notes()
	if _, ok := notes["doomed"]; ok {
		t.Error("the deleted note is still live on A")
	}
	if notes[conflictTitle("doomed")] != "A's edit" {
		t.Errorf("A's edit to a note B deleted was lost; A has %v", notes)
	}
}

// A local delete loses to a server edit: nothing is lost, the note returns.
func TestDeleteOfNoteEditedElsewhereRestoresIt(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("keep", "v1")
	a.sync()
	tid := a.tidOf(id)
	b.sync()

	a.edit(id, "A's edit")
	a.sync()
	b.remove(b.idOf(tid))
	b.sync()

	if got := b.notes()["keep"]; got != "A's edit" {
		t.Errorf("B's notes = %v, want keep restored with A's edit", b.notes())
	}
	if _, deleted, _ := serverNote(t, pg, tid); deleted {
		t.Error("server row was deleted over A's newer edit")
	}
}

// Data finding: a task pointing at a context that doesn't exist is filed
// under "none" instead of failing every run.
func TestMissingContainerFallsBackToNone(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	a.exec("PRAGMA foreign_keys=OFF;")
	a.exec("INSERT INTO task (title, added, context_uuid) VALUES ('orphan', datetime('now'), 'no-such-context');")
	a.exec("PRAGMA foreign_keys=ON;")
	if _, err := pg.Exec("INSERT INTO task (title, added, context_uuid) VALUES ('server orphan', now(), 'also-missing');"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	b.sync()

	notes := b.notes()
	for _, title := range []string{"orphan", "server orphan"} {
		if _, ok := notes[title]; !ok {
			t.Errorf("%q never reached B; B has %v", title, notes)
		}
	}
	var ctx string
	pg.QueryRow("SELECT context_uuid FROM task WHERE title='orphan';").Scan(&ctx)
	if ctx != DefaultContextUUID {
		t.Errorf("server context_uuid for the local orphan = %q, want 'none'", ctx)
	}
}

// hideServerChanges moves a client's server watermark to now, so its next
// pull misses everything already on the server and a clash surfaces on the
// push side instead — what a create racing another client's sync sees.
func (c *testClient) hideServerChanges() {
	c.t.Helper()
	var now string
	if err := c.s.PG.QueryRow("SELECT localtimestamp::text;").Scan(&now); err != nil {
		c.t.Fatal(err)
	}
	c.exec("UPDATE sync SET timestamp=? WHERE machine='server';", now)
}

func (c *testClient) contextUUIDOf(title string) string {
	c.t.Helper()
	var uuid string
	if err := c.s.MainDB.QueryRow("SELECT context_uuid FROM task WHERE title=?;", title).Scan(&uuid); err != nil {
		c.t.Fatalf("%s: context of %q: %v", c.name, title, err)
	}
	return uuid
}

func serverContexts(t *testing.T, pg *sql.DB) map[string]string {
	t.Helper()
	rows, err := pg.Query("SELECT title, uuid FROM context WHERE deleted=false;")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var title, uuid string
		rows.Scan(&title, &uuid)
		m[title] = uuid
	}
	return m
}

// Issue 8: the same title created on two clients is one container. Both
// the pull side (B sees A's container first) and the push side (B's insert
// collides) must merge, and B's notes must follow.
func TestSameTitleCreatedOnTwoClientsMerges(t *testing.T) {
	for _, side := range []string{"pull", "push"} {
		t.Run(side, func(t *testing.T) {
			pg := newServer(t)
			a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
			b.sync()

			a.exec("INSERT INTO context (title, uuid) VALUES ('work', 'work-from-A');")
			a.exec("INSERT INTO task (title, added, context_uuid) VALUES ('A note', datetime('now'), 'work-from-A');")
			a.sync()

			if side == "push" {
				b.hideServerChanges()
			}
			b.exec("INSERT INTO context (title, uuid) VALUES ('work', 'work-from-B');")
			b.exec("INSERT INTO task (title, added, context_uuid) VALUES ('B note', datetime('now'), 'work-from-B');")
			log := b.sync()
			if strings.Contains(log, "**Error**") || strings.Contains(log, "not advanced") {
				t.Fatalf("B's sync failed on the clash:\n%s", log)
			}

			if got := b.contextUUIDOf("B note"); got != "work-from-A" {
				t.Errorf("B's note is in context %q, want A's 'work'\n%s", got, log)
			}
			if n := b.count(b.s.MainDB, "SELECT COUNT(*) FROM context WHERE title='work';"); n != 1 {
				t.Errorf("B has %d 'work' contexts", n)
			}
			if got := serverContexts(t, pg)["work"]; got != "work-from-A" {
				t.Errorf("server 'work' uuid = %q", got)
			}

			a.sync()
			if got := a.contextUUIDOf("B note"); got != "work-from-A" {
				t.Errorf("on A, B's note is in context %q", got)
			}
			if log := b.sync(); strings.Contains(log, "**Error**") {
				t.Errorf("the merge left something failing:\n%s", log)
			}
		})
	}
}

// Issue 8, tombstones: a deleted container's title can be used again,
// whether by creating a container or by renaming one.
func TestDeletedTitleCanBeReused(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	a.exec("INSERT INTO context (title, uuid) VALUES ('cpp', 'cpp-1'), ('rust', 'rust-1'), ('home', 'home-1');")
	a.sync()
	a.exec("UPDATE context SET deleted=true, modified=datetime('now') WHERE title IN ('cpp', 'rust');")
	a.sync()

	a.exec("INSERT INTO context (title, uuid) VALUES ('cpp', 'cpp-2');")
	a.exec("INSERT INTO task (title, added, context_uuid) VALUES ('new cpp note', datetime('now'), 'cpp-2');")
	a.exec("UPDATE context SET title='rust', modified=datetime('now') WHERE title='home';")
	if log := a.sync(); strings.Contains(log, "**Error**") {
		t.Fatalf("reusing deleted titles failed:\n%s", log)
	}

	ctx := serverContexts(t, pg)
	if ctx["cpp"] != "cpp-2" {
		t.Errorf("server 'cpp' = %q, want the new container", ctx["cpp"])
	}
	if ctx["rust"] != "home-1" {
		t.Errorf("server 'rust' = %q, want the renamed 'home'", ctx["rust"])
	}
	b.sync()
	if got := b.contextUUIDOf("new cpp note"); got != "cpp-2" {
		t.Errorf("on B the note is in %q", got)
	}
}

// Issue 8, renames: renaming onto a title another live container has is
// undone, on whichever side the clash shows up.
func TestRenameOntoExistingTitleIsRejected(t *testing.T) {
	for _, side := range []string{"pull", "push"} {
		t.Run(side, func(t *testing.T) {
			pg := newServer(t)
			a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

			a.exec("INSERT INTO context (title, uuid) VALUES ('home', 'home-1');")
			a.sync()
			b.sync()
			a.exec("INSERT INTO context (title, uuid) VALUES ('work', 'work-1');")
			a.sync()

			if side == "push" {
				b.hideServerChanges()
			}
			b.exec("UPDATE context SET title='work', modified=datetime('now') WHERE uuid='home-1';")
			log := b.sync()
			if !strings.Contains(log, "Server won:") {
				t.Errorf("the rejected rename was not reported with the marker hybrid looks for:\n%s", log)
			}
			if strings.Contains(log, "**Error**") || strings.Contains(log, "not advanced") {
				t.Errorf("the clash failed the sync:\n%s", log)
			}

			var title string
			b.s.MainDB.QueryRow("SELECT title FROM context WHERE uuid='home-1';").Scan(&title)
			if title != "home" {
				t.Errorf("B's renamed context is %q, want it back to 'home'", title)
			}
			ctx := serverContexts(t, pg)
			if ctx["home"] != "home-1" || ctx["work"] != "work-1" {
				t.Errorf("server contexts changed: %v", ctx)
			}
		})
	}
}

// legacyTidForeignKeys rebuilds the client's (empty) task table with the
// foreign keys on the deprecated tid columns that databases created before
// the uuid migration still carry.
func (c *testClient) legacyTidForeignKeys() {
	c.t.Helper()
	c.exec("PRAGMA foreign_keys=OFF;")
	c.exec("DROP TABLE task;")
	c.exec(`CREATE TABLE task (
	id INTEGER PRIMARY KEY, tid INTEGER UNIQUE, star BOOLEAN DEFAULT FALSE, title TEXT NOT NULL,
	folder_tid INTEGER DEFAULT 1, context_tid INTEGER DEFAULT 1,
	folder_uuid TEXT NOT NULL DEFAULT '00000000-0000-0000-0000-000000000002',
	context_uuid TEXT NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
	note TEXT, archived BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, added TEXT NOT NULL,
	modified TEXT DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY(folder_tid) REFERENCES folder (tid), FOREIGN KEY(context_tid) REFERENCES context (tid),
	FOREIGN KEY(folder_uuid) REFERENCES folder (uuid), FOREIGN KEY(context_uuid) REFERENCES context (uuid));`)
	c.exec("PRAGMA foreign_keys=ON;")
	// dropping the table dropped the search index's triggers on it
	if _, err := localdb.Migrate(c.s.MainDB); err != nil {
		c.t.Fatal(err)
	}
}

// A container delete must not be blocked by a task whose stale context_tid
// still names the container after the task moved out of it by uuid — on a
// client schema with the legacy tid foreign key, the local DELETE failed
// and the delete was retried, and failed, on every sync.
func TestContainerDeleteWithStaleTidReference(t *testing.T) {
	for _, side := range []string{"server", "client"} {
		t.Run(side, func(t *testing.T) {
			pg := newServer(t)
			a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")
			a.legacyTidForeignKeys()
			b.legacyTidForeignKeys()

			a.exec("INSERT INTO context (title, uuid) VALUES ('old', 'old-1'), ('other', 'other-1');")
			a.exec("INSERT INTO task (title, added, context_uuid) VALUES ('moved', datetime('now'), 'other-1');")
			a.sync()
			b.sync()

			// The deleting side is the one holding the stale tid.
			deleter, stale := a, a
			if side == "server" {
				stale = b
			}
			var oldTid int
			stale.s.MainDB.QueryRow("SELECT tid FROM context WHERE uuid='old-1';").Scan(&oldTid)
			stale.exec("UPDATE task SET context_tid=? WHERE title='moved';", oldTid)

			deleter.exec("UPDATE context SET deleted=true, modified=datetime('now') WHERE uuid='old-1';")
			log := deleter.sync()
			if side == "server" {
				log = stale.sync()
			}
			if strings.Contains(log, "**Error**") || strings.Contains(log, "not advanced") {
				t.Fatalf("the delete failed on the stale tid:\n%s", log)
			}

			if n := stale.count(stale.s.MainDB, "SELECT COUNT(*) FROM context WHERE uuid='old-1';"); n != 0 {
				t.Errorf("the deleted context is still on the client")
			}
			var ctxUUID string
			stale.s.MainDB.QueryRow("SELECT context_uuid FROM task WHERE title='moved';").Scan(&ctxUUID)
			if ctxUUID != "other-1" {
				t.Errorf("the note is in context %q, want 'other-1'", ctxUUID)
			}
			var deleted bool
			pg.QueryRow("SELECT deleted FROM context WHERE uuid='old-1';").Scan(&deleted)
			if !deleted {
				t.Errorf("the server context was not marked deleted")
			}
			if log := stale.sync(); strings.Contains(log, "**Error**") {
				t.Errorf("a later sync still fails:\n%s", log)
			}
		})
	}
}

// A server that still has the old tid columns holds a stale one for a note
// VimNotes moved, since VimNotes writes the uuid alone. Once that context is
// deleted, a client whose table has the old foreign keys was refused the
// note at its next edit, and at every sync after that.
func TestPullOfANoteMovedByUUIDOutOfADeletedContext(t *testing.T) {
	pg := newServer(t)
	server := func(query string) {
		t.Helper()
		if _, err := pg.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	server("ALTER TABLE task ADD COLUMN folder_tid integer DEFAULT 1 REFERENCES folder(tid), ADD COLUMN context_tid integer DEFAULT 1 REFERENCES context(tid);")
	a := newClient(t, "A", pg, "DEFAULT 1")
	a.legacyTidForeignKeys()

	a.exec("INSERT INTO context (title, uuid) VALUES ('old', 'old-1'), ('other', 'other-1');")
	a.exec("INSERT INTO task (title, note, added, context_uuid) VALUES ('moved', 'v1', datetime('now'), 'old-1');")
	a.sync()
	server("UPDATE task SET context_tid=(SELECT tid FROM context WHERE uuid='old-1') WHERE title='moved';") // as older builds push it

	server("UPDATE task SET context_uuid='other-1', modified=now() WHERE title='moved';")
	a.sync()
	a.exec("UPDATE context SET deleted=true, modified=datetime('now') WHERE uuid='old-1';")
	a.sync()
	server("UPDATE task SET note='from the phone', modified=now() WHERE title='moved';")
	log := a.sync()
	if strings.Contains(log, "**Error**") || a.notes()["moved"] != "from the phone" {
		t.Errorf("the edit did not arrive; A has %v\n%s", a.notes(), log)
	}
}

// link sets a note's Taskwarrior link the way hybrid and VimNotes do: as a
// local change, so it is pushed.
func (c *testClient) link(id int, uuid string) {
	c.t.Helper()
	c.exec("UPDATE task SET taskwarrior_uuid=?, modified=datetime('now') WHERE id=?;", uuid, id)
}

// linkOf returns a local note's link, "" for none.
func (c *testClient) linkOf(id int) string {
	c.t.Helper()
	var uuid sql.NullString
	if err := c.s.MainDB.QueryRow("SELECT taskwarrior_uuid FROM task WHERE id=?;", id).Scan(&uuid); err != nil {
		c.t.Fatalf("%s: link of id %d: %v", c.name, id, err)
	}
	return uuid.String
}

func serverLink(t *testing.T, pg *sql.DB, tid int) string {
	t.Helper()
	var uuid sql.NullString
	if err := pg.QueryRow("SELECT taskwarrior_uuid FROM task WHERE tid=$1;", tid).Scan(&uuid); err != nil {
		t.Fatalf("server link of tid %d: %v", tid, err)
	}
	return uuid.String
}

const twUUID = "0f8e7d6c-5b4a-4392-8170-6f5e4d3c2b1a"

// A note created with a link carries it to the server and to other
// clients, and editing the body elsewhere leaves it alone.
func TestLinkRoundTrips(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	a.sync() // adds the column
	id := a.addNote("task note", "")
	a.link(id, twUUID)
	a.sync()
	tid := a.tidOf(id)
	if got := serverLink(t, pg, tid); got != twUUID {
		t.Fatalf("server link = %q, want %q", got, twUUID)
	}

	b.sync()
	bid := b.idOf(tid)
	if got := b.linkOf(bid); got != twUUID {
		t.Fatalf("B link = %q, want %q", got, twUUID)
	}

	b.edit(bid, "some notes")
	b.sync()
	a.sync()
	if got := a.notes()["task note"]; got != "some notes" {
		t.Fatalf("A has %q after B's edit", got)
	}
	if got, sl := a.linkOf(id), serverLink(t, pg, tid); got != twUUID || sl != twUUID {
		t.Errorf("after B's edit: A link %q, server link %q, want %q", got, sl, twUUID)
	}

	_, _, before := serverNote(t, pg, tid)
	for i := 0; i < 2; i++ {
		a.sync()
		b.sync()
	}
	if _, _, after := serverNote(t, pg, tid); after != before {
		t.Errorf("idle syncs re-pushed the linked note: server modified %s -> %s", before, after)
	}
}

// A push without a link must not clear the server's. The edit is made on a
// row that lacks the link locally, as on a machine that pulled the row while
// still running a build without the column. The pushed copy is read before
// the backfill runs, so only the push's COALESCE protects the link.
func TestPushNeverClearsLink(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	a.sync()
	id := a.addNote("task note", "")
	a.link(id, twUUID)
	a.sync()
	tid := a.tidOf(id)
	b.sync()
	bid := b.idOf(tid)

	b.exec("UPDATE task SET taskwarrior_uuid=NULL WHERE id=?;", bid)
	b.edit(bid, "edited without the link")
	b.sync()

	if got := serverLink(t, pg, tid); got != twUUID {
		t.Fatalf("B's push cleared the server link: %q", got)
	}
	if note, _, _ := serverNote(t, pg, tid); note != "edited without the link" {
		t.Errorf("B's edit did not reach the server: %q", note)
	}
	if got := b.linkOf(bid); got != twUUID {
		t.Errorf("backfill did not restore B's link: %q", got)
	}
}

// A link already on the server when a client gains the column reaches it
// through the backfill (a pull alone would never bring an unmodified row),
// without making the row a local change. --report-only doesn't backfill.
func TestBackfillFillsLinkWithoutPushing(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("task note", "body")
	a.sync()
	tid := a.tidOf(id)
	b.sync()
	bid := b.idOf(tid)

	// As step 1's ALTER plus a link set without touching modified.
	if _, err := pg.Exec("UPDATE task SET taskwarrior_uuid=$1 WHERE tid=$2;", twUUID, tid); err != nil {
		t.Fatal(err)
	}
	_, _, before := serverNote(t, pg, tid)

	if _, err := b.s.Synchronize(true); err != nil {
		t.Fatal(err)
	}
	if got := b.linkOf(bid); got != "" {
		t.Errorf("--report-only backfilled the link: %q", got)
	}

	log := b.sync()
	if got := b.linkOf(bid); got != twUUID {
		t.Fatalf("B link after sync = %q, want %q\n%s", got, twUUID, log)
	}
	if !strings.Contains(log, "Backfilled the Taskwarrior link on 1 local entries") {
		t.Errorf("backfill not logged:\n%s", log)
	}
	if log := b.sync(); !strings.Contains(log, "is: **0**") {
		t.Errorf("the backfilled row became a local change:\n%s", log)
	}
	if _, _, after := serverNote(t, pg, tid); after != before {
		t.Errorf("backfill pushed the row: server modified %s -> %s", before, after)
	}
}

// A note linked here while it was edited elsewhere: the server's version
// (no link) wins the body, but the link is kept and goes up a sync later.
// The conflict copy doesn't inherit it.
func TestPullKeepsLocalLink(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("plan", "v1")
	a.sync()
	tid := a.tidOf(id)
	b.sync()
	bid := b.idOf(tid)

	b.link(bid, twUUID)
	b.edit(bid, "B's edit")
	a.edit(id, "A's edit")
	a.sync()

	log := b.sync()
	if !strings.Contains(log, "Kept the local Taskwarrior link") {
		t.Errorf("kept link not logged:\n%s", log)
	}
	notes := b.notes()
	if notes["plan"] != "A's edit" || notes[conflictTitle("plan")] != "B's edit" {
		t.Fatalf("conflict not resolved as usual: %v\n%s", notes, log)
	}
	if got := b.linkOf(bid); got != twUUID {
		t.Fatalf("the pull dropped B's link: %q\n%s", got, log)
	}
	if b.count(b.s.MainDB, "SELECT COUNT(*) FROM task WHERE title=? AND taskwarrior_uuid IS NOT NULL;", conflictTitle("plan")) != 0 {
		t.Errorf("the conflict copy inherited the link")
	}

	b.sync()
	if got := serverLink(t, pg, tid); got != twUUID {
		t.Fatalf("B's kept link never reached the server: %q", got)
	}
	a.sync()
	if got := a.linkOf(id); got != twUUID {
		t.Errorf("A link = %q, want %q", got, twUUID)
	}
	if got := a.notes()["plan"]; got != "A's edit" {
		t.Errorf("pushing the link changed the body: %q", got)
	}
}

// A row whose only difference from the server is the link isn't a
// conflict: no copy, and the link still goes up.
func TestLinkOnlyDifferenceIsNotAConflict(t *testing.T) {
	pg := newServer(t)
	a, b := newClient(t, "A", pg, "DEFAULT 1"), newClient(t, "B", pg, "DEFAULT 1")

	id := a.addNote("plan", "v1")
	a.sync()
	tid := a.tidOf(id)
	b.sync()
	bid := b.idOf(tid)

	b.link(bid, twUUID)
	a.edit(id, "v1") // a new server version with the same content
	a.sync()

	b.sync()
	if n := len(b.notes()); n != 1 {
		t.Fatalf("a link-only difference made a conflict copy: %v", b.notes())
	}
	b.sync()
	if got := serverLink(t, pg, tid); got != twUUID {
		t.Errorf("server link = %q, want %q", got, twUUID)
	}
}

func (c *testClient) addedOf(id int) string {
	c.t.Helper()
	var added string
	if err := c.s.MainDB.QueryRow("SELECT added FROM task WHERE id=?;", id).Scan(&added); err != nil {
		c.t.Fatalf("%s: added of id %d: %v", c.name, id, err)
	}
	return added
}

// A pulled note's added is stored in SQLite's format, the one local writers
// use, not the RFC 3339 database/sql makes of a scanned timestamp — mixed,
// ORDER BY added sorted pulled notes after same-day local ones.
func TestPulledAddedUsesSQLiteFormat(t *testing.T) {
	pg := newServer(t)
	a := newClient(t, "A", pg, "DEFAULT 1")
	a.sync()

	var tid int
	if err := pg.QueryRow("INSERT INTO task (title, note, added, modified) " +
		"VALUES ('from server', 'x', '2026-08-26 21:53:09.03212', now()) RETURNING tid;").Scan(&tid); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if got := a.addedOf(a.idOf(tid)); got != "2026-08-26 21:53:09" {
		t.Errorf("pulled added = %q, want %q", got, "2026-08-26 21:53:09")
	}
}

// Values pulled before that fix are rewritten by the next sync, without
// touching modified (nothing to push) or a value strftime can't parse
// (added is NOT NULL; nulling it would fail every sync).
func TestSyncNormalizesISOAdded(t *testing.T) {
	pg := newServer(t)
	a := newClient(t, "A", pg, "DEFAULT 1")
	ids := map[string]int{}
	for _, raw := range []string{"2021-03-14T00:00:00Z", "2026-08-26T21:53:10.006246Z",
		"2026-08-18T10:30:37.0671Z", "2026-13-45T99:99:99Z", "2022-01-28 01:15:33"} {
		ids[raw] = a.addNote(raw, "x")
	}
	a.sync()
	for raw, id := range ids {
		a.exec("UPDATE task SET added=? WHERE id=?;", raw, id)
	}
	var before string
	if err := a.s.MainDB.QueryRow("SELECT group_concat(modified) FROM task ORDER BY id;").Scan(&before); err != nil {
		t.Fatal(err)
	}

	a.sync()
	for raw, want := range map[string]string{
		"2021-03-14T00:00:00Z":        "2021-03-14 00:00:00",
		"2026-08-26T21:53:10.006246Z": "2026-08-26 21:53:10",
		"2026-08-18T10:30:37.0671Z":   "2026-08-18 10:30:37",
		"2026-13-45T99:99:99Z":        "2026-13-45T99:99:99Z",
		"2022-01-28 01:15:33":         "2022-01-28 01:15:33",
	} {
		if got := a.addedOf(ids[raw]); got != want {
			t.Errorf("added %q after sync = %q, want %q", raw, got, want)
		}
	}
	var after string
	if err := a.s.MainDB.QueryRow("SELECT group_concat(modified) FROM task ORDER BY id;").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("normalizing added changed modified:\nbefore %s\nafter  %s", before, after)
	}
}

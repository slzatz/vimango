package localdb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// oldDB is a database as it was made before the uuids: the tid columns with
// their foreign keys, and context and folder uuids added later, so not UNIQUE.
func oldDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vimango.db")
	db := open(t, path)
	db.SetMaxOpenConns(1)
	container := "(id INTEGER NOT NULL, tid INTEGER, title TEXT NOT NULL, star BOOLEAN DEFAULT FALSE, deleted BOOLEAN DEFAULT FALSE, modified TEXT DEFAULT CURRENT_TIMESTAMP, uuid TEXT, PRIMARY KEY (id), UNIQUE (tid), UNIQUE (title));"
	_, err := db.Exec("CREATE TABLE context " + container + "CREATE TABLE folder " + container + "CREATE TABLE keyword " + container + `
CREATE TABLE task (id INTEGER NOT NULL, tid INTEGER, star BOOLEAN DEFAULT FALSE, title TEXT NOT NULL,
	folder_tid INTEGER DEFAULT 1, context_tid INTEGER DEFAULT 1, note TEXT, archived BOOLEAN DEFAULT FALSE,
	deleted BOOLEAN DEFAULT FALSE, added TEXT NOT NULL, modified TEXT DEFAULT CURRENT_TIMESTAMP,
	context_uuid TEXT DEFAULT '00000000-0000-0000-0000-000000000001', folder_uuid TEXT DEFAULT '00000000-0000-0000-0000-000000000002',
	PRIMARY KEY (id), FOREIGN KEY(folder_tid) REFERENCES folder (tid), FOREIGN KEY(context_tid) REFERENCES context (tid), UNIQUE (tid));
CREATE TABLE task_keyword (task_tid INTEGER NOT NULL, keyword_tid INTEGER NOT NULL, keyword_uuid TEXT, PRIMARY KEY (task_tid, keyword_tid),
	FOREIGN KEY(task_tid) REFERENCES task (tid), FOREIGN KEY(keyword_tid) REFERENCES keyword (tid));
INSERT INTO context (tid, title, uuid) VALUES (1, 'none', '00000000-0000-0000-0000-000000000001'), (2, 'work', 'w');
INSERT INTO folder (tid, title, uuid) VALUES (1, 'none', '00000000-0000-0000-0000-000000000002');
INSERT INTO keyword (tid, title, uuid) VALUES (1, 'heron', 'h');
INSERT INTO task (id, tid, title, note, added, modified, context_uuid) VALUES
	(3, 30, 'kept', 'wetland', '2020-01-01 00:00:00', '2020-01-02 00:00:00', 'w'),
	(7, NULL, 'unsynced', NULL, '2020-01-01 00:00:00', '2020-01-02 00:00:00', 'w'),
	(9, 90, 'orphan', '', '2020-01-01 00:00:00', '2020-01-02 00:00:00', 'gone');
INSERT INTO task_keyword VALUES (30, 1, 'h');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	return db, path
}

func text(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRow(query).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s.String
}

const everyNote = "SELECT group_concat(id || '|' || coalesce(tid, 'NULL') || '|' || title || '|' || coalesce(note, 'NULL') || '|' || modified || '|' || context_uuid, ';') FROM (SELECT * FROM task ORDER BY id)"

func TestRebuildTask(t *testing.T) {
	db, _ := oldDB(t)
	if needed, err := NeedsTaskRebuild(db); err != nil || !needed {
		t.Fatalf("NeedsTaskRebuild = %v, %v on an old database", needed, err)
	}
	changes, err := RebuildTask(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 {
		t.Errorf("changes = %q, want the rebuild and the note that was refiled", changes)
	}
	if _, err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	want := "3|30|kept|wetland|2020-01-02 00:00:00|w;7|NULL|unsynced|NULL|2020-01-02 00:00:00|w;9|90|orphan||2020-01-02 00:00:00|" + DefaultContextUUID
	if got := text(t, db, everyNote); got != want {
		t.Errorf("notes are\n%s\nwant\n%s", got, want)
	}
	if needed, _ := NeedsTaskRebuild(db); needed {
		t.Error("the old columns are still there")
	}
	if got := text(t, db, "SELECT group_concat(rowid) FROM task_fts WHERE task_fts MATCH 'wetland AND heron'"); got != "3" {
		t.Errorf("search finds %q, want note 3 by its text and its keyword", got)
	}
	if got := text(t, db, "PRAGMA foreign_keys"); got != "1" {
		t.Error("foreign keys were left off")
	}
	if _, err := db.Exec("INSERT INTO task (title, added, context_uuid) VALUES ('x', 'now', 'no-such')"); err == nil {
		t.Error("a note in a context that does not exist was let in")
	}
	if _, err := db.Exec("INSERT INTO task (title, note, added) VALUES ('new', 'egret', 'now')"); err != nil {
		t.Error(err)
	}
	if got := text(t, db, "SELECT count(*) FROM task_fts WHERE task_fts MATCH 'egret'"); got != "1" {
		t.Error("a new note is not indexed: the triggers are not back")
	}
	if again, err := RebuildTask(db); err != nil || again != nil {
		t.Errorf("a second rebuild: %q, %v; want nothing to do", again, err)
	}
}

// A rebuilt table is the one a new database has.
func TestRebuiltTaskIsTheNewSchema(t *testing.T) {
	old, _ := oldDB(t)
	if _, err := RebuildTask(old); err != nil {
		t.Fatal(err)
	}
	fresh := open(t, filepath.Join(t.TempDir(), "new.db"))
	if err := Create(fresh); err != nil {
		t.Fatal(err)
	}
	const q = "SELECT sql FROM sqlite_master WHERE name = 'task'"
	if a, b := strings.ReplaceAll(text(t, old, q), "\"", ""), text(t, fresh, q); a != b {
		t.Errorf("rebuilt:\n%s\nnew:\n%s", a, b)
	}
}

// What it cannot do whole it does not begin.
func TestRebuildTaskLeavesWhatItCannotDo(t *testing.T) {
	t.Run("a column it does not know", func(t *testing.T) {
		db, _ := oldDB(t)
		db.Exec("ALTER TABLE task ADD COLUMN duedate TEXT")
		before := text(t, db, everyNote)
		if _, err := RebuildTask(db); err == nil || !strings.Contains(err.Error(), "duedate") {
			t.Errorf("err = %v, want one that names the column", err)
		}
		if text(t, db, everyNote) != before || text(t, db, "SELECT count(*) FROM sqlite_master WHERE name = 'task_rebuilt'") != "0" {
			t.Error("something was changed")
		}
		if text(t, db, "PRAGMA foreign_keys") != "1" {
			t.Error("foreign keys were left off")
		}
	})
	t.Run("another program is writing", func(t *testing.T) {
		db, path := oldDB(t)
		other := open(t, path)
		other.SetMaxOpenConns(1)
		if _, err := other.Exec("BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		if _, err := RebuildTask(db); err == nil {
			t.Error("it went ahead")
		}
		other.Exec("ROLLBACK")
		if needed, _ := NeedsTaskRebuild(db); !needed {
			t.Error("something was changed")
		}
		if _, err := RebuildTask(db); err != nil {
			t.Errorf("and then, with the database free: %v", err)
		}
	})
}

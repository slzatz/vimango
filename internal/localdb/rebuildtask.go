package localdb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// oldTaskColumns named a note's folder and context by the server's id, until
// the uuids did. Nothing reads or writes them.
var oldTaskColumns = []string{"folder_tid", "context_tid"}

// NeedsTaskRebuild reports whether the task table still has the old columns.
func NeedsTaskRebuild(db *sql.DB) (bool, error) {
	var n int
	err := db.QueryRow("SELECT count(*) FROM pragma_table_info('task') WHERE name IN ('folder_tid', 'context_tid')").Scan(&n)
	return n > 0, err
}

// RebuildTask makes the task table again as Schema has it, without the old
// tid columns, every note kept with its id. SQLite cannot drop them: foreign
// keys name them. It returns one line per thing it did.
//
// It is no part of Migrate, which every start of vimango runs, a preview's
// render included: this writes every note again, so it is asked for
// (`vimango --migrate`), after a backup.
//
// One transaction, and what it wrote is compared with what was there before
// the old table goes; any difference, and any column it does not know, stops
// it with nothing changed. The search index's triggers go with the old table:
// Migrate, which must be run next, puts them and the index back.
func RebuildTask(db *sql.DB) (changes []string, err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// Dropping a table that others refer to is refused with foreign keys on,
	// and the setting cannot be changed inside a transaction.
	var enforced int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enforced); err != nil {
		return nil, err
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return nil, err
	}
	defer conn.ExecContext(ctx, fmt.Sprintf("PRAGMA foreign_keys=%d", enforced))

	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			conn.ExecContext(ctx, "ROLLBACK")
			changes = nil
		}
	}()
	run := func(query string) (n int64) {
		if err != nil {
			return 0
		}
		var res sql.Result
		if res, err = conn.ExecContext(ctx, query); err != nil {
			err = fmt.Errorf("%s: %w", strings.SplitN(strings.TrimSpace(query), "\n", 2)[0], err)
			return 0
		}
		n, _ = res.RowsAffected()
		return n
	}
	count := func(query string) (n int) {
		if err == nil {
			err = conn.QueryRowContext(ctx, query).Scan(&n)
		}
		return n
	}

	if run("CREATE TABLE task_rebuilt " + taskColumns); err != nil {
		return nil, err
	}
	have, err := columnsOf(ctx, conn, "task")
	if err != nil {
		return nil, err
	}
	want, err := columnsOf(ctx, conn, "task_rebuilt")
	if err != nil {
		return nil, err
	}
	old := 0
	for name := range have {
		if name == oldTaskColumns[0] || name == oldTaskColumns[1] {
			old++
		} else if !want[name] {
			return nil, fmt.Errorf("task has a column %q this vimango does not know; nothing was changed", name)
		}
	}
	if old == 0 {
		_, err = conn.ExecContext(ctx, "ROLLBACK")
		return nil, err
	}

	// The uuids are foreign keys now, and a foreign key's other end has to be
	// UNIQUE, which a database that gained its uuids later does not say.
	for _, table := range []string{"context", "folder"} {
		if count("SELECT count(*) FROM pragma_index_list('"+table+"') l, pragma_index_info(l.name) i WHERE l.\"unique\" AND i.name = 'uuid'") == 0 {
			run("CREATE UNIQUE INDEX " + table + "_uuid_idx ON " + table + " (uuid)")
		}
	}

	// A note in a context or folder that has no row here goes to "none", as
	// sync files one it pulls. modified is left alone: nobody edited it.
	var names, values []string
	for name := range want {
		if !have[name] {
			continue // server_modified or taskwarrior_uuid, not added yet
		}
		value := name
		switch name {
		case "context_uuid":
			value = "CASE WHEN context_uuid IN (SELECT uuid FROM context) THEN context_uuid ELSE '" + DefaultContextUUID + "' END"
		case "folder_uuid":
			value = "CASE WHEN folder_uuid IN (SELECT uuid FROM folder) THEN folder_uuid ELSE '" + DefaultFolderUUID + "' END"
		}
		names, values = append(names, name), append(values, value)
	}
	notes := count("SELECT count(*) FROM task")
	run("INSERT INTO task_rebuilt (" + strings.Join(names, ", ") + ") SELECT " + strings.Join(values, ", ") + " FROM task")

	refiled := count("SELECT count(*) FROM task t JOIN task_rebuilt r ON r.id = t.id WHERE r.context_uuid IS NOT t.context_uuid OR r.folder_uuid IS NOT t.folder_uuid")
	var same []string
	for _, name := range names {
		if name != "context_uuid" && name != "folder_uuid" {
			// typeof too: a value that changed its type compares equal
			same = append(same, "r."+name+" IS t."+name+" AND typeof(r."+name+") = typeof(t."+name+")")
		}
	}
	kept := count("SELECT count(*) FROM task t JOIN task_rebuilt r ON r.id = t.id WHERE " + strings.Join(same, " AND "))
	if err == nil && kept != notes {
		err = fmt.Errorf("%d of %d notes came out the same; nothing was changed", kept, notes)
	}
	if err != nil {
		return nil, err
	}

	// Triggers on other tables name task, and SQLite refuses the rename
	// while there is no table of that name.
	found, err := existingSearchObjects(ctx, conn)
	if err != nil {
		return nil, err
	}
	for name := range found {
		if name != SearchTable {
			run("DROP TRIGGER " + name)
		}
	}
	run("DROP TABLE task")
	run("ALTER TABLE task_rebuilt RENAME TO task")
	run(taskIndex)
	if n := count("SELECT count(*) FROM pragma_foreign_key_check('task')"); err == nil && n > 0 {
		err = fmt.Errorf("%d notes refer to rows that are not there; nothing was changed", n)
	}
	run("COMMIT")
	if err != nil {
		return nil, err
	}

	changes = append(changes, fmt.Sprintf("notes: made the task table again without folder_tid and context_tid, all %d notes the same", notes))
	if refiled > 0 {
		changes = append(changes, fmt.Sprintf("notes: %d in a context or folder that does not exist are in \"none\" now", refiled))
	}
	return changes, nil
}

func columnsOf(ctx context.Context, q execQuerier, table string) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	return names, rows.Err()
}

# Backing up and restoring the sync server

## The daily backup on the server

Since 2026-11-18 the server backs itself up once a day, at about 09:30 UTC: a
systemd user timer (`~/.config/systemd/user/vimango-backup.timer`, with
lingering on, so it runs with nobody logged in) runs `~/bin/vimango-backup`,
which writes `~/backups/vimango/vimango-YYYYMMDD-HHMM.dump` (`pg_dump -Fc`,
about 2 MB), checks the dump lists its tables' data, and keeps the newest 30.
It connects over the local socket as the login user, by peer authentication,
so no password is stored. A run missed while the server was down happens at
the next boot.

The local SQLite databases already cover losing the server. These dumps
cover what they do not: a mass delete or a bad edit that sync carries to
every client, since the local copies keep no deleted notes and no history.

```bash
ssh <host> 'journalctl --user -u vimango-backup -n 5'     # the last runs
ssh <host> 'systemctl --user list-timers vimango-backup.timer'
ssh <host> 'ls -lt ~/backups/vimango | head'
scp <host>:backups/vimango/vimango-YYYYMMDD-HHMM.dump ~/backups/   # to restore from a Mac
```

To restore one, copy it to a Mac and follow "Restore" below, or run
`pg_restore` on the server itself. To stop it:
`systemctl --user disable --now vimango-backup.timer`.

### Installing it

The three files are in `scripts/server/`; the copies on the server are
these. On a new server, or after changing one here:

```bash
scp scripts/server/vimango-backup <host>:bin/
scp scripts/server/vimango-backup.{service,timer} <host>:.config/systemd/user/
ssh <host> 'chmod 755 ~/bin/vimango-backup && systemctl --user daemon-reload &&
  systemctl --user enable --now vimango-backup.timer &&
  systemctl --user start vimango-backup.service &&
  journalctl --user -u vimango-backup -n 3'
```

(`mkdir -p ~/bin ~/.config/systemd/user` first on a new server.) What it
needs there:
- `pg_dump` and `pg_restore` of the server's major version (the `postgresql`
  package).
- A Postgres role with the login user's name that can read every table, and
  `local` connections by `peer` in `pg_hba.conf`: `psql -d vimango -c 'select
  1'` must work with no password.
- Lingering, so the user's timers run with nobody logged in:
  `loginctl show-user $USER -p Linger` says `yes`; if not,
  `sudo loginctl enable-linger $USER`.

The last line of the install runs a backup at once; it should say
`vimango-backup: .../vimango-....dump, 2.3M, 5 tables`.

## By hand, from a Mac

Every client — the TUI, vimango_hybrid (through `vimango-sync`) and the iOS
app — syncs against one Postgres database. These commands run from a Mac over
the same TLS connection the clients use, so no SSH access to the server is
needed.

Connection values are in the `postgres` section of `config.json`. This repo is
public, so they are placeholders here: `<host>`, `<db user>` and the database
name (`vimango`).

### Setup (once)

```bash
brew install libpq    # pg_dump / pg_restore / psql; must be >= the server's major version (18)
```

Homebrew does not put libpq on `PATH`. Set up the shell for each session:

```bash
export PATH="/opt/homebrew/opt/libpq/bin:$PATH"
export PGHOST=<host> PGPORT=5432 PGDATABASE=vimango PGUSER=<db user>
export PGSSLMODE=verify-ca PGSSLROOTCERT="$HOME/vimango_ios/VimNotes/VimNotes/ca.crt"
```

Each command then prompts for the database password. To skip the prompt, add
it to `~/.pgpass` with `chmod 600`.

### Back up

```bash
mkdir -p ~/backups
pg_dump -Fc -f ~/backups/vimango-$(date +%Y%m%d-%H%M).dump
```

The result is about 2 MB, compressed from about 20 MB. Check that the dump is
complete by counting each table's rows:

```bash
F=~/backups/vimango-YYYYMMDD-HHMM.dump
for t in task context folder keyword task_keyword; do
  printf '%s: ' $t
  pg_restore -a -t $t -f - $F | awk '/^COPY /{on=1;next} /^\\\.$/{on=0} on' | wc -l
done
```

`task` includes tombstones (`deleted = true`), so it counts more rows than any
client shows.

Backups so far:

| File | Taken | task | context | folder | keyword | task_keyword |
|---|---|---|---|---|---|---|
| `vimango-20261004-1825.dump` | 2026-10-04, before the iOS app's first two-way sync | 5,935 | 32 | 18 | 139 | 852 |
| `vimango-20261016-0752.dump` | 2026-10-16, before adding `task.taskwarrior_uuid` | 5,954 | 33 | 19 | 139 | 849 |
| `vimango-20261016-0847.dump` | 2026-10-16, before migrating task links into the column | 5,954 | 33 | 19 | 139 | 849 |

## Restore

A restore **replaces** the five vimango tables with the dump's contents.
Everything written to the server after the dump was taken is lost, so read
"After a restore" before you start.

**1. Back up the current state first**, even a broken one. It costs a few
seconds and makes the restore reversible.

```bash
pg_dump -Fc -f ~/backups/vimango-before-restore-$(date +%Y%m%d-%H%M).dump
```

**2. Restore only the vimango tables, as one transaction.**

```bash
F=~/backups/vimango-YYYYMMDD-HHMM.dump
pg_restore --list $F | grep -vE ' (EXTENSION|SCHEMA) ' > /tmp/vimango-restore.list
pg_restore --clean --if-exists --no-owner --single-transaction \
  -L /tmp/vimango-restore.list -d vimango $F
```

Why it is filtered rather than a plain `pg_restore --clean`:

- **The dump holds entries the database user does not own.** These are the
  `uuid-ossp` extension and `ALTER SCHEMA public OWNER TO postgres`, and
  dropping or re-owning them needs a superuser.
- **Under `--single-transaction` that error aborts everything.** The database
  would be left untouched, but nothing would be restored.
- **The filtered list keeps only the needed objects:** DROP/CREATE of the five
  tables and four `tid` sequences, their data, constraints and sequence
  values.
- **The extension stays in place.** Leaving it out is safe because nothing
  drops it.
- **A failure changes nothing.** Any error rolls the whole restore back.

This was checked by rendering the SQL offline (`pg_restore … -f -`). As of
2026-10-04 it has not been run against the live server.

**3. Move the `tid` sequences past anything a client might still hold.**

The restore sets each sequence back to its value at dump time. A desktop that
synced after the dump holds tids issued since then, and the server would now
hand those numbers to *different* new notes. The desktop's push is
`UPDATE task … WHERE tid=$1` with no version check, so it would then overwrite
the wrong note. Jump the sequences well clear:

```bash
psql <<'SQL'
SELECT setval('task_tid_seq',    (SELECT max(tid) FROM task)    + 100000);
SELECT setval('context_tid_seq', (SELECT max(tid) FROM context) + 1000);
SELECT setval('folder_tid_seq',  (SELECT max(tid) FROM folder)  + 1000);
SELECT setval('keyword_tid_seq', (SELECT max(tid) FROM keyword) + 1000);
SQL
```

**4. Spot-check:** `psql -c 'SELECT count(*) FROM task'` should match the
dump's `task` row count.

**A dump from before `schema/drop-container-tids.sql` was run brings
`task.folder_tid` and `task.context_tid` back.** Nothing minds: sync does not
name them. Run the file again when convenient.

## After a restore: the clients

Each client keeps its own copy and its own sync watermark. A restore rolls the
server back but leaves every client where it was.

- **iOS:** Settings → Reset Local Data. This erases the phone's copy and
  re-downloads it. Edits the phone has not synced are lost, and the dialog
  says how many there are.
  - Even without a reset, the iOS push only updates a row whose `modified`
    still equals the version it last saw. Its stale edits are therefore
    refused rather than written over restored notes.
- **TUI / vimango_hybrid:** there is **no tested rebuild procedure yet**.
  - A desktop that has not synced since the dump was taken is unaffected.
  - A desktop that has synced since then has two problems:
    1. Its watermark is newer than the restored rows, so it will not pull them.
    2. Notes it created after the dump carry tids the server no longer has.
       Their pushes match no row and are silently dropped; step 3 is what
       keeps them from hitting other notes instead.
  - `./vimango --init` is not a safe rebuild path. It refuses to run while
    `config.json` exists, and its schema has the NULL `*_tid` problem in
    `SYNC_ISSUES.md` §7, which breaks pushing new notes.
  - Until there is a procedure, stop using such a desktop and work out its
    rebuild deliberately.
    - Setting its watermark back makes the next sync re-pull everything:
      `UPDATE sync SET timestamp='1970-01-01 00:00:00' WHERE machine='server'`
      in its `vimango.db`. Do not delete the row, because `sync.go:1150` fails
      on a missing row.
    - Any notes it alone holds would need to be copied out first.

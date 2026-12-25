-- Drops the old task.folder_tid and task.context_tid from the server, and the
-- foreign keys on them. A note's folder and context are its uuids.
--
-- Only when every machine's vimango-sync is a build that does not name them:
-- an older one fails at its first query, before it changes anything.
-- Back the server up first (BACKUP_RESTORE.md).
BEGIN;
SET LOCAL lock_timeout = '5s';
ALTER TABLE task DROP COLUMN folder_tid, DROP COLUMN context_tid;
COMMIT;

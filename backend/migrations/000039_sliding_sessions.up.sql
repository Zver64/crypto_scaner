-- A session ends only after a period without use: every use moves its expiry,
-- and no absolute expiry ends a session that is still used.
ALTER TABLE app.sessions DROP COLUMN absolute_expires_at;
ALTER TABLE app.sessions RENAME COLUMN idle_expires_at TO expires_at;
ALTER INDEX app.sessions_idle_expires_at_idx RENAME TO sessions_expires_at_idx;

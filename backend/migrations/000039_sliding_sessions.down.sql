ALTER INDEX app.sessions_expires_at_idx RENAME TO sessions_idle_expires_at_idx;
ALTER TABLE app.sessions RENAME COLUMN expires_at TO idle_expires_at;
ALTER TABLE app.sessions ADD COLUMN absolute_expires_at TIMESTAMPTZ;
UPDATE app.sessions SET absolute_expires_at = idle_expires_at;
ALTER TABLE app.sessions
    ALTER COLUMN absolute_expires_at SET NOT NULL,
    ADD CHECK (idle_expires_at <= absolute_expires_at);

-- How a session was signed in: from Mini App init data or in a browser. A user
-- keeps one session of each kind. Existing sessions count as browser ones, so
-- that nobody has to sign in to a browser again.
ALTER TABLE app.sessions
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'browser' CONSTRAINT sessions_kind_check CHECK (kind IN ('telegram', 'browser'));
ALTER TABLE app.sessions ALTER COLUMN kind DROP DEFAULT;

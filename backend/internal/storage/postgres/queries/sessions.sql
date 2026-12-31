-- name: DeleteUserSessions :exec
DELETE FROM app.sessions
WHERE user_id = $1 AND kind = $2;

-- name: CreateSession :exec
INSERT INTO app.sessions (token_hash, user_id, kind, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: FindSession :one
SELECT sqlc.embed(u), s.expires_at
FROM app.sessions AS s
JOIN app.users AS u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- name: ExtendSession :exec
-- The predicate keeps concurrent requests to one write per minimum extension
-- and never moves the expiry back.
UPDATE app.sessions
SET expires_at = @expires_at
WHERE token_hash = @token_hash AND expires_at <= @extend_before;

-- name: DeleteSession :exec
DELETE FROM app.sessions
WHERE token_hash = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM app.sessions
WHERE expires_at <= $1;

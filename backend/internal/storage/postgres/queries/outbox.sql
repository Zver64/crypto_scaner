-- name: InsertOutboxMessages :exec
-- Ids ascend in the order of the arrays, which is the order of delivery.
INSERT INTO app.outbox_messages (telegram_id, text)
SELECT v.telegram_id, v.text
FROM (
    SELECT unnest(@telegram_ids::BIGINT[]) AS telegram_id, unnest(@texts::TEXT[]) AS text,
           generate_subscripts(@telegram_ids::BIGINT[], 1) AS position
) AS v
ORDER BY v.position;

-- name: ListOutboxRecipients :many
SELECT DISTINCT telegram_id FROM app.outbox_messages ORDER BY telegram_id;

-- name: GetNextOutboxMessage :one
SELECT * FROM app.outbox_messages WHERE telegram_id = $1 ORDER BY id LIMIT 1;

-- name: DeleteOutboxMessage :exec
DELETE FROM app.outbox_messages WHERE id = $1;

-- Telegram messages stored in the transaction of the event they announce and
-- deleted once delivered. The recipient is not a foreign key: a message to a
-- deleted user is rejected when it is sent.
CREATE TABLE app.outbox_messages (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    telegram_id BIGINT NOT NULL,
    text        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX outbox_messages_recipient_idx ON app.outbox_messages (telegram_id, id);

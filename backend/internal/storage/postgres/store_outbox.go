package postgres

import (
	"context"
	"errors"
	"fmt"

	"crypto-scanner/internal/outbox"
	generated "crypto-scanner/internal/storage/postgres/sqlc"

	"github.com/jackc/pgx/v5"
)

// queueMessages stores messages in the transaction of queries, that of the
// event they announce.
func queueMessages(ctx context.Context, queries *generated.Queries, messages []outbox.Message) error {
	if len(messages) == 0 {
		return nil
	}
	var params generated.InsertOutboxMessagesParams
	for _, message := range messages {
		params.TelegramIds = append(params.TelegramIds, message.TelegramID)
		params.Texts = append(params.Texts, message.Text)
	}
	if err := queries.InsertOutboxMessages(ctx, params); err != nil {
		return fmt.Errorf("queue messages: %w", err)
	}
	return nil
}

func (store *Store) ListMessageRecipients(ctx context.Context) ([]int64, error) {
	recipients, err := store.queries.ListOutboxRecipients(ctx)
	if err != nil {
		return nil, fmt.Errorf("list message recipients: %w", err)
	}
	return recipients, nil
}

func (store *Store) NextMessage(ctx context.Context, telegramID int64) (outbox.Message, bool, error) {
	row, err := store.queries.GetNextOutboxMessage(ctx, telegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return outbox.Message{}, false, nil
	}
	if err != nil {
		return outbox.Message{}, false, fmt.Errorf("get next message: %w", err)
	}
	return outbox.Message{ID: row.ID, TelegramID: row.TelegramID, Text: row.Text, CreatedAt: row.CreatedAt.Time.UTC()}, true, nil
}

func (store *Store) DeleteMessage(ctx context.Context, id int64) error {
	if err := store.queries.DeleteOutboxMessage(ctx, id); err != nil {
		return fmt.Errorf("delete message: %w", err)
	}
	return nil
}

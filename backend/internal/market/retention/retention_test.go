package retention_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/retention"
	"crypto-scanner/internal/platform/logging"
)

// Removing an instrument deletes its history for good, so the log names it.
func TestPruneLogsTheRemovedInstruments(t *testing.T) {
	var logs bytes.Buffer
	if err := retention.New(delistingStore{}, logging.New(&logs, "info", logging.Options{}), 1, 1).Prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "LUNAUSDT, FTTUSDT") {
		t.Fatalf("logged %q, want the removed instruments", logs.String())
	}
}

type delistingStore struct{}

func (delistingStore) PruneCandles(context.Context, market.CandleInterval, int, int) (int64, error) {
	return 0, nil
}

func (delistingStore) DeleteDelistedInstruments(context.Context, time.Time) ([]string, error) {
	return []string{"LUNAUSDT", "FTTUSDT"}, nil
}

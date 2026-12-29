package marketsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"crypto-scanner/internal/market"
)

// olderHistory is the history of one instrument still to load: up to
// remaining candles before oldest.
type olderHistory struct {
	instrument market.Instrument
	oldest     time.Time
	remaining  int
}

// loadOlder loads older page by page until nothing remains or the exchange
// runs out; exhausted reports the latter, as loadOlderPage.
func (loader candleLoader) loadOlder(ctx context.Context, older olderHistory, startedAt time.Time, live bool) (result instrumentResult, exhausted bool) {
	for older.remaining > 0 && result.err == nil {
		var page instrumentResult
		page, exhausted = loader.loadOlderPage(ctx, &older, startedAt, live)
		result = mergeInstrumentResults(result, page)
	}
	return result, exhausted
}

// loadOlderPage loads the newest page of older with one request and moves
// older past it. When the exchange has nothing older, nothing remains, and
// exhausted reports it once it is recorded as coverage. live tells whether
// the candles belong to the live history, as loadRange.
func (loader candleLoader) loadOlderPage(ctx context.Context, older *olderHistory, startedAt time.Time, live bool) (page instrumentResult, exhausted bool) {
	limit := min(older.remaining, exchangePageLimit)
	page = loader.loadRange(ctx, older.instrument, market.CandleRequest{
		Symbol: older.instrument.Symbol, Interval: loader.profile.Interval, Limit: limit,
		ClosedBefore: older.oldest, HistoryRepair: true,
	}, false, live)
	if page.err != nil {
		return page, false
	}
	if page.rowsRequested < limit || page.oldestOpenTime == nil {
		older.remaining = 0
		verifiedOldest := *earlierOf(&older.oldest, page.oldestOpenTime)
		page.err = loader.saveExhaustedHistory(ctx, older.instrument, verifiedOldest, startedAt)
		return page, page.err == nil
	}
	older.remaining -= page.rowsRequested
	older.oldest = *page.oldestOpenTime
	return page, false
}

// backfill is the older history the instruments of one interval still lack,
// as their last synchronization found it.
type backfill struct {
	// pending is loaded in order, by descending market cap.
	pending []olderHistory
	// failed are the instruments whose backfill failed since they were last
	// synchronized.
	failed []failedBackfill
	// unreported reports committed candles since the interval was last
	// reported synced.
	unreported bool
	// The rest counts the work since pending was last empty.
	instruments, exchangeRequests, rowsWritten int
}

type failedBackfill struct {
	instrumentID int64
	err          error
}

// plan replaces what the synchronized instruments lack with older, keeping
// the rest, and drops the instruments that are no longer among active, whose
// order it follows. The run that plans reports the interval synced.
func (backfill *backfill) plan(active []market.Instrument, older map[int64]olderHistory, synchronized func(id int64) bool) {
	for _, item := range backfill.pending {
		id := item.instrument.ID
		if _, found := older[id]; !found && !synchronized(id) {
			older[id] = item
		}
	}
	backfill.pending, backfill.unreported = nil, false
	for _, instrument := range active {
		if item, ok := older[instrument.ID]; ok {
			backfill.pending = append(backfill.pending, item)
		}
	}
	backfill.failed = slices.DeleteFunc(backfill.failed, func(item failedBackfill) bool {
		return synchronized(item.instrumentID) || !slices.ContainsFunc(active, func(instrument market.Instrument) bool { return instrument.ID == item.instrumentID })
	})
}

// takeFailure forgets the failed instruments and returns ErrInstrumentsFailed
// with them, nil without any.
func (backfill *backfill) takeFailure() error {
	if len(backfill.failed) == 0 {
		return nil
	}
	var causes []error
	for _, item := range backfill.failed[:min(len(backfill.failed), maxReportedFailures)] {
		causes = append(causes, item.err)
	}
	err := fmt.Errorf("%w: older history of %d: %w", ErrInstrumentsFailed, len(backfill.failed), errors.Join(causes...))
	backfill.failed = nil
	return err
}

// Backfill loads, with one exchange request, a page of the older history that
// Sync found missing, and reports whether more is left. It reports the
// interval synced after the last page of each instrument, so consumers process
// the older candles too. A failed instrument does not stop the others: after
// the last one Backfill fails with ErrInstrumentsFailed, and the next run of
// Sync before another candle closes synchronizes only the failed ones.
func (synchronizer *Synchronizer) Backfill(ctx context.Context) (more bool, err error) {
	synchronizer.runLock.Lock()
	defer synchronizer.runLock.Unlock()
	work := &synchronizer.backfill
	if len(work.pending) == 0 {
		return false, nil
	}
	older := &work.pending[0]
	page, _ := synchronizer.loadOlderPage(ctx, older, time.Now().UTC(), true)
	work.unreported = work.unreported || page.rowsChanged > 0
	work.exchangeRequests += page.exchangeRequests
	work.rowsWritten += page.rowsWritten
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if page.err == nil && older.remaining > 0 {
		return true, nil
	}
	if page.err != nil {
		synchronizer.retryIDs[older.instrument.ID] = struct{}{}
		work.failed = append(work.failed, failedBackfill{instrumentID: older.instrument.ID, err: page.err})
	}
	work.instruments++
	work.pending = work.pending[1:]
	if work.unreported {
		work.unreported = false
		synchronizer.store.synced(synchronizer.profile.Interval)
	}
	if len(work.pending) > 0 {
		return true, nil
	}
	synchronizer.logger.InfoContext(ctx, "market history backfill completed",
		"module", "market_sync", "operation", "backfill", "profile", synchronizer.profile.Key(),
		"instruments_total", work.instruments, "instruments_failed", len(work.failed),
		"exchange_requests", work.exchangeRequests, "candle_rows_written", work.rowsWritten)
	work.instruments, work.exchangeRequests, work.rowsWritten = 0, 0, 0
	return false, work.takeFailure()
}

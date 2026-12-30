package marketsync_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/marketsync"
)

func TestNextDailyRunTargetsFiveSecondsAfterUTCMidnight(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{
			name: "during prior UTC day",
			now:  time.Date(2026, time.August, 5, 5, 59, 59, 0, time.FixedZone("ICT", 7*60*60)),
			want: time.Date(2026, time.August, 5, 0, 0, 5, 0, time.UTC),
		},
		{
			name: "after today's boundary",
			now:  time.Date(2026, time.August, 5, 0, 0, 6, 0, time.UTC),
			want: time.Date(2026, time.August, 6, 0, 0, 5, 0, time.UTC),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := marketsync.NextRun(market.IntervalDay, test.now); !got.Equal(test.want) {
				t.Fatalf("NextDailyRun(%s) = %s, want %s", test.now, got, test.want)
			}
		})
	}
}

func TestNextHourlyRunTargetsFiveSecondsAfterUTCClockHour(t *testing.T) {
	now := time.Date(2026, time.August, 5, 5, 59, 59, 0, time.FixedZone("ICT", 7*60*60))
	want := time.Date(2026, time.August, 4, 23, 0, 5, 0, time.UTC)
	if got := marketsync.NextRun(market.IntervalHour, now); !got.Equal(want) {
		t.Fatalf("NextHourlyRun(%s) = %s, want %s", now, got, want)
	}
}

func TestNextWeeklyAndMonthlyRunsUseUTCCalendarBoundaries(t *testing.T) {
	weeklyNow := time.Date(2026, time.August, 5, 12, 0, 0, 0, time.UTC)
	if got, want := marketsync.NextRun(market.IntervalWeek, weeklyNow), time.Date(2026, time.August, 10, 0, 0, 5, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("NextWeeklyRun() = %s, want %s", got, want)
	}
	monthlyNow := time.Date(2024, time.February, 20, 0, 0, 0, 0, time.UTC)
	if got, want := marketsync.NextRun(market.IntervalMonth, monthlyNow), time.Date(2024, time.March, 1, 0, 0, 5, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("NextMonthlyRun() = %s, want %s", got, want)
	}
}

func TestSchedulerStartsCatchUpAsynchronouslyAndCancelsItOnShutdown(t *testing.T) {
	runner := &blockingSyncRunner{started: make(chan struct{}), stopped: make(chan struct{})}
	scheduler := marketsync.NewScheduler(map[market.CandleInterval]marketsync.Runner{market.IntervalDay: runner}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- scheduler.Run(ctx) }()

	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("startup catch-up synchronization did not start")
	}
	cancel()
	select {
	case <-runner.stopped:
	case <-time.After(time.Second):
		t.Fatal("active synchronization was not cancelled")
	}
	if err := <-result; err != nil {
		t.Fatalf("Scheduler.Run() error = %v", err)
	}
}

func TestHourlySchedulerStartsAndCancelsWithoutWaitGroupRace(t *testing.T) {
	daily := &blockingSyncRunner{started: make(chan struct{}), stopped: make(chan struct{}), release: make(chan struct{})}
	hourly := &blockingSyncRunner{started: make(chan struct{}), stopped: make(chan struct{})}
	scheduler := marketsync.NewScheduler(map[market.CandleInterval]marketsync.Runner{market.IntervalDay: daily, market.IntervalHour: hourly}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- scheduler.Run(ctx) }()

	for _, started := range []chan struct{}{daily.started, hourly.started} {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("scheduled synchronization did not start")
		}
		if started == daily.started {
			close(daily.release)
		}
	}
	cancel()
	for _, stopped := range []chan struct{}{daily.stopped, hourly.stopped} {
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("scheduled synchronization was not cancelled")
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("Scheduler.Run() error = %v", err)
	}
}

func TestSchedulerDiscardsQueuedHourlyRunOnCancellation(t *testing.T) {
	daily := &blockingSyncRunner{started: make(chan struct{}), stopped: make(chan struct{})}
	hourly := &blockingSyncRunner{started: make(chan struct{}), stopped: make(chan struct{})}
	scheduler := marketsync.NewScheduler(map[market.CandleInterval]marketsync.Runner{market.IntervalDay: daily, market.IntervalHour: hourly}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- scheduler.Run(ctx) }()

	select {
	case <-daily.started:
	case <-time.After(time.Second):
		t.Fatal("daily synchronization did not start")
	}
	cancel()
	select {
	case <-daily.stopped:
	case <-time.After(time.Second):
		t.Fatal("active daily synchronization was not cancelled")
	}
	select {
	case <-hourly.started:
		t.Fatal("queued hourly synchronization started after cancellation")
	case <-time.After(50 * time.Millisecond):
	}
	if err := <-result; err != nil {
		t.Fatalf("Scheduler.Run() error = %v", err)
	}
}

// Rounds due at the same boundary run in interval order, although startup runs
// the daily one first.
func TestSchedulerRunsRoundsDueTogetherInIntervalOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Every interval opens on Monday the first of a month.
		boundary := time.Date(2000, time.May, 1, 0, 0, 0, 0, time.UTC)
		time.Sleep(time.Until(boundary))
		var rounds []market.CandleInterval
		profiles := map[market.CandleInterval]marketsync.Runner{}
		for _, interval := range market.CandleIntervals() {
			profiles[interval] = syncFunc(func() {
				if time.Now().After(boundary) {
					rounds = append(rounds, interval)
				}
			})
		}
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- marketsync.NewScheduler(profiles, slog.New(slog.DiscardHandler)).Run(ctx) }()
		time.Sleep(time.Minute)
		cancel()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if want := market.CandleIntervals(); !slices.Equal(rounds, want) {
			t.Fatalf("rounds = %v, want %v", rounds, want)
		}
	})
}

// syncFunc is a runner whose synchronization calls it and leaves no backfill.
type syncFunc func()

func (sync syncFunc) Sync(context.Context) error { sync(); return nil }

func (syncFunc) Backfill(context.Context) (bool, error) { return false, nil }

// Older history waits until every interval has its new candles and reported
// them, gives way to a synchronization due meanwhile after one request, and
// reports the candles it loads.
func TestSchedulerLoadsOlderHistoryAfterEverySynchronization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const depth, requestDuration = 2500, time.Minute
		active := []market.Instrument{{ID: 1, Symbol: "BTCUSDT", Active: true}, {ID: 2, Symbol: "ETHUSDT", Active: true}}
		exchange := &endlessExchange{active: active, repairDuration: requestDuration}
		store := &fakeMarketStore{active: active}
		observable := marketsync.NewObservableStore(store)
		type round struct {
			interval market.CandleInterval
			at       time.Time
			repairs  int
		}
		var rounds []round
		unreported := map[market.CandleInterval]bool{}
		observable.OnCandlesChanged(func(candles []market.Candle) { unreported[candles[0].Interval] = true })
		observable.OnHistorySynced(func(interval market.CandleInterval) {
			delete(unreported, interval)
			rounds = append(rounds, round{interval, time.Now(), int(exchange.repairs.Load())})
		})
		profiles := map[market.CandleInterval]marketsync.Runner{}
		for _, interval := range []market.CandleInterval{market.IntervalDay, market.IntervalHour} {
			profiles[interval] = marketsync.New(exchange, observable, slog.New(slog.DiscardHandler), 1, depth, market.BinanceSpotSyncProfile(interval))
		}
		// The hourly run at 01:00:05 falls into the backfill.
		time.Sleep(58 * time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- marketsync.NewScheduler(profiles, slog.New(slog.DiscardHandler)).Run(ctx) }()
		time.Sleep(30 * time.Minute)
		cancel()
		if err := <-result; err != nil {
			t.Fatal(err)
		}

		if len(rounds) < 2 || rounds[0].interval != market.IntervalDay || rounds[1].interval != market.IntervalHour || rounds[1].repairs != 0 {
			t.Fatalf("first rounds = %+v, want both intervals before any older history", rounds[:min(len(rounds), 2)])
		}
		due := time.Date(2000, time.January, 1, 1, 0, 5, 0, time.UTC)
		if index := slices.IndexFunc(rounds, func(round round) bool { return round.interval == market.IntervalHour && !round.at.Before(due) }); rounds[index].at.Sub(due) > requestDuration {
			t.Fatalf("hourly run due at %s ended at %s, want at most one request later", due, rounds[index].at)
		}
		if len(unreported) != 0 {
			t.Fatalf("changes of %v were not reported synced", unreported)
		}
		for interval := range profiles {
			histories, err := store.SummarizeCandleHistory(t.Context(), []int64{1, 2}, interval, 2*depth)
			if err != nil {
				t.Fatal(err)
			}
			for id := range int64(2) {
				if history := histories[id+1]; history.Count < depth || len(history.Gaps) != 0 {
					t.Fatalf("%s history of %d = %+v, want %d candles without gaps", interval, id+1, history, depth)
				}
			}
		}
	})
}

// endlessExchange has candles of any age for every instrument; its history
// repair requests take repairDuration and fail for the symbol failing.
type endlessExchange struct {
	active         []market.Instrument
	repairDuration time.Duration
	failing        string
	repairs        atomic.Int64
}

var errRepair = errors.New("history repair failed")

func (exchange *endlessExchange) ListInstruments(context.Context) ([]market.Instrument, error) {
	return exchange.active, nil
}

func (*endlessExchange) RetryCount() uint64 { return 0 }

func (exchange *endlessExchange) ListClosedCandles(_ context.Context, request market.CandleRequest) ([]market.Candle, error) {
	if request.HistoryRepair {
		exchange.repairs.Add(1)
		time.Sleep(exchange.repairDuration)
		if request.Symbol == exchange.failing {
			return nil, errRepair
		}
	}
	var candles []market.Candle
	for open := request.Interval.LastClosedOpenTime(request.ClosedBefore); len(candles) < request.Limit && (request.AfterOpenTime == nil || open.After(*request.AfterOpenTime)); open = request.Interval.PreviousOpenTime(open) {
		candles = append(candles, market.Candle{OpenTime: open, CloseTime: request.Interval.NextOpenTime(open).Add(-time.Millisecond), Open: 1, High: 1, Low: 1, Close: 1})
	}
	slices.Reverse(candles)
	return candles, nil
}

type blockingSyncRunner struct {
	started chan struct{}
	stopped chan struct{}
	release chan struct{}
}

func (runner *blockingSyncRunner) Sync(ctx context.Context) error {
	close(runner.started)
	if runner.release == nil {
		<-ctx.Done()
	} else {
		select {
		case <-runner.release:
		case <-ctx.Done():
		}
	}
	close(runner.stopped)
	return ctx.Err()
}

func (*blockingSyncRunner) Backfill(context.Context) (bool, error) { return false, nil }

var _ marketsync.Runner = (*blockingSyncRunner)(nil)

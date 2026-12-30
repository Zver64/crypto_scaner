// Package strategy holds the administrator's strategies, CEL expressions over
// indicator and candle field calls, and alerts when a monitored instrument starts
// matching one of them.
package strategy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/closedindicator"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/outbox"
	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/platform/numeric"
	"crypto-scanner/internal/scannerindicator"
	"crypto-scanner/internal/strategy/language"

	"github.com/google/uuid"
)

const (
	maxNameLength = 64
	// maxMessageLength keeps alerts, which repeat the message under each
	// title, well below Telegram's 4096-character message limit.
	maxMessageLength = 1000
)

var (
	ErrInvalidArgument = errors.New("invalid strategy")
	ErrNotFound        = errors.New("strategy not found")
	// ErrConflict means another strategy already has the name.
	ErrConflict = errors.New("strategy name already exists")
	// ErrBacktestBusy means that maxBacktests backtests already run.
	ErrBacktestBusy = errors.New("too many backtests run")
)

// Direction is the price move a strategy trades or a signal expects after
// its entry signals: up, down, or, for a signal only, sideways or none in
// particular (simple).
type Direction string

const (
	DirectionSimple   Direction = "simple"
	DirectionLong     Direction = "long"
	DirectionShort    Direction = "short"
	DirectionSideways Direction = "sideways"
)

// gross is the fractional return of a position in direction opened at entry
// and closed at exit, before fees. A short one loses at most everything, as
// if liquidated, however far the price rose.
func (direction Direction) gross(entry, exit float64) float64 {
	if direction == DirectionShort {
		return max(1-exit/entry, -1)
	}
	return exit/entry - 1
}

// Strategy is one stored strategy. Signal makes it a signal that only
// announces its entry signals, expecting the move of Direction; otherwise it
// trades in Direction, long or short. Expression is the entry rule;
// ExitExpression, when not empty, the exit rule; TakeProfitExpression and
// StopLossExpression, when not empty, the prices a trade closes at,
// evaluated when its entry signals. A trading strategy with any of these
// exits holds one buy per trade; one without buys at every entry signal and
// never sells. A short strategy always has a take profit and a stop loss. A
// signal has none of them.
type Strategy struct {
	ID                   uuid.UUID
	Name                 string
	Signal               bool
	Direction            Direction
	Expression           string
	ExitExpression       string
	TakeProfitExpression string
	StopLossExpression   string
	// Coins are the symbols of the coins chosen for the strategy, ascending,
	// which it evaluates when CoinSource is CoinsSelected; otherwise Coins
	// is empty.
	Coins      []string
	CoinSource CoinSource
	// MarketCap, a signal's only, limits the coins a running signal
	// announces; backtests ignore it.
	MarketCap MarketCapRange
	// TargetRatio and Window, a signal's only, tell how backtests judge its
	// signals: the target lies TargetRatio stops away, and both are watched
	// over the Window candles after the signal. A simple signal, which is
	// not judged, and a trading strategy have 0 for both.
	TargetRatio, Window int
	// Message, when not empty, follows each title of the strategy's alerts.
	Message string
	Enabled bool
	// BaselinePending reports, as loaded, that the trading states still have
	// to start afresh, such as after a restart right after a change.
	BaselinePending bool
	// Revision grows with every change of how the strategy trades and with
	// every enabled change; state writes apply only to the revision that was
	// evaluated.
	Revision int64
}

// SignalTargetRatios are the target distances, in stops, a signal may have.
var SignalTargetRatios = []int{2, 3, 4, 5}

// SignalWindows are the windows, in candles of its interval, a signal may
// have.
var SignalWindows = []int{3, 6, 12, 24}

// CoinSource tells which coins a strategy evaluates.
type CoinSource string

const (
	// CoinsSelected evaluates the coins chosen for the strategy.
	CoinsSelected CoinSource = "selected"
	// CoinsFavorites, a signal's only, evaluates the administrator's active
	// favorites, whatever they are at the time.
	CoinsFavorites CoinSource = "favorites"
	// CoinsAll, a signal's only, evaluates every active coin.
	CoinsAll CoinSource = "all"
)

// MarketCapRange is a range of market caps in USD; a nil bound is open.
type MarketCapRange struct {
	MinUSD, MaxUSD *float64
}

// Contains reports whether a coin of the market cap, nil when unknown, lies
// within the range. Without bounds every coin does; with any, only coins of a
// known market cap.
func (bounds MarketCapRange) Contains(usd *float64) bool {
	if bounds.MinUSD == nil && bounds.MaxUSD == nil {
		return true
	}
	return usd != nil && (bounds.MinUSD == nil || *usd >= *bounds.MinUSD) && (bounds.MaxUSD == nil || *usd <= *bounds.MaxUSD)
}

// String writes the range as "$10M – $500M", "≥ $1B", or "≤ $500M", and
// as nothing without bounds.
func (bounds MarketCapRange) String() string {
	switch {
	case bounds.MinUSD != nil && bounds.MaxUSD != nil:
		return formatUSD(*bounds.MinUSD) + " – " + formatUSD(*bounds.MaxUSD)
	case bounds.MinUSD != nil:
		return "≥ " + formatUSD(*bounds.MinUSD)
	case bounds.MaxUSD != nil:
		return "≤ " + formatUSD(*bounds.MaxUSD)
	}
	return ""
}

// formatUSD writes an amount compactly, such as $150M or $1.5B.
func formatUSD(usd float64) string {
	for _, scale := range []struct {
		suffix string
		size   float64
	}{{"T", 1e12}, {"B", 1e9}, {"M", 1e6}, {"K", 1e3}} {
		// Rounding first lets 999,995,000 read $1B rather than $1000M.
		if rounded := math.Round(usd/scale.size*100) / 100; rounded >= 1 {
			return "$" + strconv.FormatFloat(rounded, 'f', -1, 64) + scale.suffix
		}
	}
	return "$" + strconv.FormatFloat(usd, 'f', -1, 64)
}

// validate rejects bounds that are not positive and finite, and a minimum
// above the maximum.
func (bounds MarketCapRange) validate() error {
	for _, bound := range []*float64{bounds.MinUSD, bounds.MaxUSD} {
		if bound != nil && !(*bound > 0 && numeric.Finite(*bound)) {
			return invalid("market cap bounds must be positive")
		}
	}
	if bounds.MinUSD != nil && bounds.MaxUSD != nil && *bounds.MinUSD > *bounds.MaxUSD {
		return invalid("the minimum market cap must not exceed the maximum")
	}
	return nil
}

// trades reports whether other, of the same kind and direction, differs from
// strategy in how it trades or signals or in the coins it evaluates.
func (strategy Strategy) trades(other Strategy) bool {
	return strategy.Expression != other.Expression || strategy.ExitExpression != other.ExitExpression ||
		strategy.TakeProfitExpression != other.TakeProfitExpression || strategy.StopLossExpression != other.StopLossExpression ||
		strategy.CoinSource != other.CoinSource || !slices.Equal(strategy.Coins, other.Coins)
}

// Entry is a strategy with its compiled expressions. Compiled, the entry
// rule, is nil when a stored source no longer compiles, and such a strategy
// is not evaluated; Exit, TakeProfit, and StopLoss are nil without their
// source.
type Entry struct {
	Strategy
	Compiled             *language.Expression
	Exit                 *language.Expression
	TakeProfit, StopLoss *language.Expression
	// Interval is the finest interval the expressions read, whose candles
	// the strategy trades on.
	Interval market.CandleInterval
	// Problem is why a stored source no longer compiles, nil otherwise.
	Problem error
	// reads lists what the expressions read, each read once, and symbols
	// the other instruments they read through Of, ascending.
	reads   []language.Read
	symbols []string
	// favorites are the symbols of the administrator's favorites,
	// ascending, whose active coins a strategy of CoinsFavorites evaluates;
	// only replace sets them.
	favorites []string
}

// evaluated reports whether the monitor evaluates the strategy.
func (entry Entry) evaluated() bool { return entry.Enabled && entry.Compiled != nil }

// instruments lists the instruments among active that entry evaluates.
func (entry Entry) instruments(active []Instrument) []Instrument {
	coins := entry.Coins
	switch entry.CoinSource {
	case CoinsAll:
		return active
	case CoinsFavorites:
		coins = entry.favorites
	}
	return slices.DeleteFunc(slices.Clone(active), func(instrument Instrument) bool {
		_, found := slices.BinarySearch(coins, instrument.Symbol)
		return !found
	})
}

// Exits reports whether the strategy sells: through its exit rule, take
// profit, or stop loss.
func (entry Entry) Exits() bool {
	return entry.Exit != nil || entry.TakeProfit != nil || entry.StopLoss != nil
}

type Store interface {
	ListStrategies(context.Context) ([]Strategy, error)
	// CreateStrategy stores the strategy, at revision 1, and returns its id.
	// It fails with ErrConflict for a taken name.
	CreateStrategy(ctx context.Context, item Strategy) (uuid.UUID, error)
	// UpdateStrategy replaces the name, rules, coins, trading settings, and
	// message and returns the revision; retrade starts a new revision, and
	// baseline marks the trading states for a fresh start. It fails like
	// CreateStrategy, or with ErrNotFound.
	UpdateStrategy(ctx context.Context, item Strategy, retrade, baseline bool) (int64, error)
	// SetStrategyEnabled returns the revision and fails with ErrNotFound.
	// Enabling marks the trading states for a fresh start; disabling
	// forgets them.
	SetStrategyEnabled(context.Context, uuid.UUID, bool) (int64, error)
	// DisableStrategyAtRevision disables the strategy like
	// SetStrategyEnabled only while it is enabled at revision, stores
	// messages with it, and returns the new revision; otherwise disabled is
	// false and nothing changes.
	DisableStrategyAtRevision(ctx context.Context, id uuid.UUID, revision int64, messages []outbox.Message) (next int64, disabled bool, err error)
	DeleteStrategy(context.Context, uuid.UUID) error
	// ListStrategyInstruments returns the active instruments.
	ListStrategyInstruments(context.Context) ([]Instrument, error)
	// ListStrategyFavorites returns the symbols of the user's favorites,
	// ascending.
	ListStrategyFavorites(ctx context.Context, userID int64) ([]string, error)
	// GetActiveInstrumentBySymbol fails with market.ErrInstrumentNotFound.
	GetActiveInstrumentBySymbol(context.Context, string) (market.Instrument, error)
	// ListLatestCandles returns up to limit latest closed candles per
	// instrument in chronological order.
	ListLatestCandles(context.Context, []int64, market.CandleInterval, int) (map[int64][]market.Candle, error)
}

// Indicators supplies the configured indicators, which the catalog offers.
type Indicators interface {
	List() []scannerindicator.Entry
	// Preview derives the entry of a selection that is not configured.
	Preview(indicator.Selection) (scannerindicator.Entry, error)
}

// ChartDrawing draws the indicators of backtest charts as live charts do.
type ChartDrawing interface {
	Draw(candles []market.Candle, indicators []chart.Calculated, from int) (chart.Drawing, error)
}

// Service keeps the strategies in memory and persists every change.
type Service struct {
	store      Store
	indicators Indicators
	// registry checks that the history kept covers what expressions read.
	registry *indicator.Registry
	charts   ChartDrawing
	tracker  Tracker
	logger   *slog.Logger
	// administratorUserID is the user id, not the Telegram id, of the
	// administrator, whose favorites signals of CoinsFavorites evaluate.
	administratorUserID int64

	// writes serializes changes, so name checks see every earlier change.
	writes sync.Mutex
	mu     sync.RWMutex
	// listener receives the ids of strategies whose trading states must
	// start afresh after each change; nil until Listen sets it.
	listener func(baselines []uuid.UUID)
	entries  []Entry
	// active are the active instruments, as the catalog last reported them,
	// without market caps.
	active []Instrument
	// plan is what the tracker is subscribed to; subscribe rebuilds it.
	plan Plan
	// favorites are the symbols of the administrator's favorites, as last
	// read, ascending.
	favorites []string
	// favoritesStale reports that favorites may miss a committed change, so
	// Reload rereads them.
	favoritesStale atomic.Bool
	// favoritesFailure logs the recovery of reads of favorites after a failure.
	favoritesFailure *logging.Failure
	// strategiesStale reports that entries may miss a committed change, so
	// Reload rereads them.
	strategiesStale atomic.Bool
	// strategiesFailure logs the recovery of reads of strategies after a
	// failure.
	strategiesFailure *logging.Failure
	// backtests holds a slot per running backtest.
	backtests chan struct{}
}

// Tracker keeps the values subscribers read current in the background.
type Tracker interface {
	// Subscribe replaces the values subscriber reads; it never blocks.
	Subscribe(subscriber string, subscriptions []closedindicator.Subscription)
}

// trackerSubscriber names the subscription of strategies and signals.
const trackerSubscriber = "strategies"

// NewService creates an empty service; Load reads the stored strategies.
// Every change subscribes tracker to the values the enabled strategies and
// signals read. administratorUserID is the user id of the administrator,
// whose favorites signals of CoinsFavorites evaluate. registry must calculate
// the ATR that judges signals in backtests.
func NewService(store Store, indicators Indicators, registry *indicator.Registry, charts ChartDrawing, tracker Tracker, logger *slog.Logger, administratorUserID int64) (*Service, error) {
	if store == nil || indicators == nil || registry == nil || charts == nil || tracker == nil || logger == nil {
		return nil, errors.New("strategy store, indicators, registry, chart drawing, tracker, and logger are required")
	}
	atr := signalATR(market.IntervalHour)
	if _, err := registry.Normalize(atr.Selection()); err != nil {
		return nil, fmt.Errorf("signal ATR: %w", err)
	}
	if _, err := closedindicator.Depth(registry, atr, 1); err != nil {
		return nil, fmt.Errorf("signal ATR: %w", err)
	}
	logger = logger.With("module", "strategy")
	return &Service{store: store, indicators: indicators, registry: registry, charts: charts, tracker: tracker, logger: logger, administratorUserID: administratorUserID, favoritesFailure: logging.NewFailure(logger), strategiesFailure: logging.NewFailure(logger), backtests: make(chan struct{}, maxBacktests)}, nil
}

// Listen sets the consumer of changes, replacing any earlier one. It
// receives the ids of strategies whose trading states must start afresh
// after each change, mostly under the service lock, and must not block;
// changes before it is set reach nobody.
func (service *Service) Listen(listener func(baselines []uuid.UUID)) {
	service.mu.Lock()
	service.listener = listener
	service.mu.Unlock()
}

// compile compiles source as a rule of kind and checks that the synchronized
// history covers its deepest reads, so a strategy never waits for values that
// cannot exist.
func (service *Service) compile(source string, kind language.RuleKind) (*language.Expression, error) {
	compiled, err := language.Compile(source, service.registry, kind)
	if err != nil {
		return nil, err
	}
	deepest := map[string]language.Read{}
	for _, read := range compiled.Reads() {
		key := read.Variable.Target.Key()
		if current, ok := deepest[key]; !ok || read.Shift > current.Shift {
			deepest[key] = read
		}
	}
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(deepest)) {
		read := deepest[key]
		depth, err := closedindicator.Depth(service.registry, read.Variable.Target, read.Shift+1)
		if err != nil {
			return nil, err
		}
		if depth > market.SyncDepth {
			problems = append(problems, fmt.Sprintf("%s needs %d closed candles, %d are synchronized", read.Variable.Name, depth, market.SyncDepth))
		}
	}
	if len(problems) > 0 {
		return nil, &language.InvalidExpressionError{Problems: problems}
	}
	return compiled, nil
}

// InvalidError is ErrInvalidArgument with the problems that reject a
// strategy: every problem of its rules, or the one of its other settings.
type InvalidError struct {
	Problems []string
	// cause, when not nil, is the error the only problem reads.
	cause error
}

func (err *InvalidError) Error() string {
	return ErrInvalidArgument.Error() + ": " + strings.Join(err.Problems, "; ")
}

func (err *InvalidError) Unwrap() []error { return []error{ErrInvalidArgument, err.cause} }

// invalid rejects a strategy for one problem.
func invalid(problem string) error {
	return &InvalidError{Problems: []string{problem}}
}

// invalidBy rejects a strategy for the problem err reads.
func invalidBy(err error) error {
	return &InvalidError{Problems: []string{err.Error()}, cause: err}
}

// IndicatorCall is an indicator as calls write it: Arguments are its
// parameters as they follow the period, such as ["20", "2.5"] for
// bbands_upperband("1h", 20, 2.5).
type IndicatorCall struct {
	scannerindicator.Entry
	Arguments []string
}

// indicatorCall spells the arguments of entry, which has no nested source:
// the call of one names a period, and these arguments fit any.
func (service *Service) indicatorCall(entry scannerindicator.Entry) (IndicatorCall, error) {
	arguments, err := language.CallArguments(service.registry, entry.Selection, "")
	if err != nil {
		return IndicatorCall{}, err
	}
	return IndicatorCall{Entry: entry, Arguments: arguments}, nil
}

// Catalog is what expressions read: the configured indicators, in display
// order, every indicator type calls may name, the candle fields, and the
// position variables of exit rules, each on any interval but the position
// variables.
type Catalog struct {
	Indicators     []IndicatorCall
	IndicatorTypes []indicator.Descriptor
	CandleFields   []string
	Intervals      []market.CandleInterval
	Positions      []language.Variable
}

// Catalog lists what expressions can read; indicators that are not
// configured are read all the same.
func (service *Service) Catalog() (Catalog, error) {
	catalog := Catalog{
		IndicatorTypes: service.registry.Descriptors(), CandleFields: slices.Clone(indicator.CandleFields),
		Intervals: market.CandleIntervals(), Positions: language.PositionVariables(),
	}
	for _, entry := range service.indicators.List() {
		call, err := service.indicatorCall(entry)
		if err != nil {
			return Catalog{}, err
		}
		catalog.Indicators = append(catalog.Indicators, call)
	}
	return catalog, nil
}

// Validation is the result of checking an expression.
type Validation struct {
	// Problems would reject the expression.
	Problems []string
	// Expression is the expression with every call that resolves spelled
	// canonically.
	Expression string
	// Indicators are the indicators the expression calls, once each, in
	// source order, without those of another indicator: their arguments
	// name a period.
	Indicators []IndicatorCall
}

// Validate lists every problem that would reject expression as a rule of
// kind: the problems of compiling it, and the coins it reads through Of that
// are not active. It respells the expression canonically and lists the
// indicators it calls that the indicator service describes, whatever its
// problems.
func (service *Service) Validate(ctx context.Context, expression string, kind language.RuleKind) (Validation, error) {
	canonical, targets := language.Canonical(expression, service.registry)
	validation := Validation{Problems: []string{}, Expression: canonical, Indicators: []IndicatorCall{}}
	for _, target := range targets {
		if indicator.NestedSource(target.Selection()) || slices.ContainsFunc(validation.Indicators, func(call IndicatorCall) bool { return call.HasSelection(target.Selection()) }) {
			continue
		}
		// An indicator the service cannot describe, such as one past the
		// chart lookback, is left out; compiling reports its problem.
		entry, err := service.indicators.Preview(target.Selection())
		if err != nil {
			continue
		}
		call, err := service.indicatorCall(entry)
		if err != nil {
			return Validation{}, err
		}
		validation.Indicators = append(validation.Indicators, call)
	}
	compiled, err := service.compile(expression, kind)
	var invalid *language.InvalidExpressionError
	if errors.As(err, &invalid) {
		validation.Problems = invalid.Problems
		return validation, nil
	}
	if err != nil {
		return Validation{}, err
	}
	if absent := inactive(service.activeInstruments(), compiled.Symbols()); len(absent) > 0 {
		validation.Problems = append(validation.Problems, notActive(absent))
	}
	return validation, nil
}

// compileEntry compiles the expressions of item and finds the interval it
// trades on. It rejects item with the problems of every expression that does
// not compile; those of the other expressions than the entry rule name them.
func (service *Service) compileEntry(item Strategy) (Entry, error) {
	entry := Entry{Strategy: item}
	var problems []string
	compile := func(source, name string, kind language.RuleKind) (*language.Expression, error) {
		if source == "" && kind != language.EntryRule {
			return nil, nil
		}
		expression, err := service.compile(source, kind)
		var invalid *language.InvalidExpressionError
		if !errors.As(err, &invalid) {
			return expression, err
		}
		for _, problem := range invalid.Problems {
			if name != "" {
				problem = name + ": " + problem
			}
			problems = append(problems, problem)
		}
		return nil, nil
	}
	compiled, err := compile(item.Expression, "", language.EntryRule)
	if err != nil {
		return entry, err
	}
	if entry.Exit, err = compile(item.ExitExpression, "exit rule", language.ExitRule); err != nil {
		return entry, err
	}
	if entry.TakeProfit, err = compile(item.TakeProfitExpression, "take profit", language.PriceRule); err != nil {
		return entry, err
	}
	if entry.StopLoss, err = compile(item.StopLossExpression, "stop loss", language.PriceRule); err != nil {
		return entry, err
	}
	if len(problems) > 0 {
		return entry, &InvalidError{Problems: problems}
	}
	entry.Compiled = compiled
	entry.reads = mergeReads(compiled, entry.Exit, entry.TakeProfit, entry.StopLoss)
	for _, read := range entry.reads {
		if read.Symbol != "" && !slices.Contains(entry.symbols, read.Symbol) {
			entry.symbols = append(entry.symbols, read.Symbol)
		}
	}
	slices.Sort(entry.symbols)
	// The entry rule reads at least one interval.
	for _, interval := range market.CandleIntervals() {
		if slices.ContainsFunc(entry.reads, func(read language.Read) bool { return read.Variable.Target.Interval() == interval }) {
			entry.Interval = interval
			break
		}
	}
	return entry, nil
}

// mergeReads lists what the entry rule and the other expressions, which may
// be nil, read, each read once.
func mergeReads(compiled *language.Expression, others ...*language.Expression) []language.Read {
	reads := compiled.Reads()
	type key struct {
		name, symbol string
		shift        int
	}
	seen := make(map[key]struct{}, len(reads))
	for _, read := range reads {
		seen[key{read.Variable.Name, read.Symbol, read.Shift}] = struct{}{}
	}
	for _, other := range others {
		if other == nil {
			continue
		}
		for _, read := range other.Reads() {
			if _, ok := seen[key{read.Variable.Name, read.Symbol, read.Shift}]; !ok {
				seen[key{read.Variable.Name, read.Symbol, read.Shift}] = struct{}{}
				reads = append(reads, read)
			}
		}
	}
	return reads
}

// Load replaces the strategies, the active instruments, and the
// administrator's favorites with the stored ones. A strategy that no longer
// compiles is kept but not evaluated, and the monitor disables an enabled
// one.
func (service *Service) Load(ctx context.Context) error {
	entries, err := service.storedEntries(ctx)
	if err != nil {
		return err
	}
	instruments, err := service.store.ListStrategyInstruments(ctx)
	if err != nil {
		return fmt.Errorf("load active instruments: %w", err)
	}
	active := make([]Instrument, len(instruments))
	for i, instrument := range instruments {
		active[i] = Instrument{ID: instrument.ID, Symbol: instrument.Symbol}
	}
	favorites, err := service.store.ListStrategyFavorites(ctx, service.administratorUserID)
	if err != nil {
		return fmt.Errorf("load favorites: %w", err)
	}
	service.writes.Lock()
	defer service.writes.Unlock()
	service.mu.Lock()
	service.active, service.favorites = active, favorites
	service.mu.Unlock()
	service.replace(entries, nil)
	return nil
}

// storedEntries reads and compiles the stored strategies.
func (service *Service) storedEntries(ctx context.Context) ([]Entry, error) {
	stored, err := service.store.ListStrategies(ctx)
	if err != nil {
		return nil, fmt.Errorf("load strategies: %w", err)
	}
	entries := make([]Entry, len(stored))
	for i, item := range stored {
		entry, err := service.compileEntry(item)
		if err != nil {
			service.logger.WarnContext(ctx, "skip invalid strategy", "strategy_id", item.ID.String(), "error", err)
			entry.Problem = err
		}
		entries[i] = entry
	}
	return entries, nil
}

// FavoritesChanged marks the administrator's favorites stale after the
// favorites of the user userID changed, and wakes the monitor, whose next
// round rereads them; other users' favorites play no part. It never blocks.
func (service *Service) FavoritesChanged(userID int64) {
	if userID != service.administratorUserID {
		return
	}
	service.favoritesStale.Store(true)
	service.wakeMonitor()
}

func (service *Service) wakeMonitor() {
	service.mu.RLock()
	listener := service.listener
	service.mu.RUnlock()
	if listener != nil {
		listener(nil)
	}
}

// MarkStale makes the next Reload reread the strategies and wakes the monitor,
// which calls it, after a change that failed but may have committed, or when
// the store holds another state than expected. It never blocks.
func (service *Service) MarkStale() {
	service.strategiesStale.Store(true)
	service.wakeMonitor()
}

// Reload rereads the strategies after MarkStale, and reports whether it did,
// and the administrator's favorites after a change. A failed read is logged
// here and repeated by the next call. Only the monitor calls it, one call at
// a time.
func (service *Service) Reload(ctx context.Context) (bool, error) {
	reread, err := service.reloadStrategies(ctx)
	return reread, errors.Join(err, service.reloadFavorites(ctx))
}

func (service *Service) reloadStrategies(ctx context.Context) (bool, error) {
	// Cleared before the read, so a mark during it is not lost.
	if !service.strategiesStale.Swap(false) {
		return false, nil
	}
	service.writes.Lock()
	defer service.writes.Unlock()
	entries, err := service.storedEntries(ctx)
	if err != nil {
		service.strategiesStale.Store(true)
		service.strategiesFailure.Error(ctx, "reload strategies failed", "error", err)
		return false, err
	}
	service.strategiesFailure.Recover(ctx, "reload strategies recovered")
	var baselines []uuid.UUID
	for _, entry := range entries {
		if entry.Enabled && entry.BaselinePending {
			baselines = append(baselines, entry.ID)
		}
	}
	service.replace(entries, baselines)
	return true, nil
}

// reloadFavorites lets signals of CoinsFavorites evaluate the changed
// favorites from now on.
func (service *Service) reloadFavorites(ctx context.Context) error {
	// Cleared before the read, so a change during it is read again.
	if !service.favoritesStale.Swap(false) {
		return nil
	}
	service.writes.Lock()
	defer service.writes.Unlock()
	favorites, err := service.store.ListStrategyFavorites(ctx, service.administratorUserID)
	if err != nil {
		service.favoritesStale.Store(true)
		err = fmt.Errorf("load favorites: %w", err)
		service.favoritesFailure.Error(ctx, "load favorites failed", "error", err)
		return err
	}
	service.favoritesFailure.Recover(ctx, "load favorites recovered")
	service.mu.Lock()
	unchanged := slices.Equal(service.favorites, favorites)
	service.favorites = favorites
	service.mu.Unlock()
	if !unchanged {
		service.replace(service.List(), nil)
	}
	return nil
}

// InstrumentsChanged replaces the active instruments after the catalog
// changed, so signals of all coins evaluate new listings. It never blocks.
func (service *Service) InstrumentsChanged(instruments []market.Instrument) {
	active := make([]Instrument, len(instruments))
	for i, instrument := range instruments {
		active[i] = Instrument{ID: instrument.ID, Symbol: instrument.Symbol}
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	service.active = active
	service.subscribe()
}

// activeInstruments returns the active instruments.
func (service *Service) activeInstruments() []Instrument {
	service.mu.RLock()
	defer service.mu.RUnlock()
	return service.active
}

// List returns the strategies ordered by creation.
func (service *Service) List() []Entry {
	service.mu.RLock()
	defer service.mu.RUnlock()
	return slices.Clone(service.entries)
}

// Get returns the strategy id, or ErrNotFound.
func (service *Service) Get(id uuid.UUID) (Entry, error) {
	service.mu.RLock()
	defer service.mu.RUnlock()
	index := slices.IndexFunc(service.entries, func(entry Entry) bool { return entry.ID == id })
	if index < 0 {
		return Entry{}, ErrNotFound
	}
	return service.entries[index], nil
}

// Plan is what the enabled strategies and signals read, as the tracker is
// subscribed to it: the strategies evaluated, the active instruments they
// evaluate theirs among, and the reads of both. It also names the enabled
// strategies that no longer compile, which the monitor disables.
type Plan struct {
	entries     []Entry
	broken      []Entry
	instruments []Instrument
	reads       reads
}

// Plan returns the plan the tracker is subscribed to, so the monitor
// evaluates exactly what the tracker calculates.
func (service *Service) Plan() Plan {
	service.mu.RLock()
	defer service.mu.RUnlock()
	return service.plan
}

// subscribe plans and subscribes the tracker to the values the enabled
// strategies and signals read: each value of the evaluated instrument on
// every instrument they evaluate, and each value read through Of only on the
// instrument it names. It must be called with mu held.
func (service *Service) subscribe() {
	var evaluated, broken []Entry
	for _, entry := range service.entries {
		switch {
		case entry.evaluated():
			evaluated = append(evaluated, entry)
		case entry.Enabled:
			broken = append(broken, entry)
		}
	}
	service.plan = Plan{entries: evaluated, broken: broken, instruments: service.active, reads: readsOf(evaluated, Entry.instruments, service.active)}
	service.tracker.Subscribe(trackerSubscriber, service.plan.reads.subscriptions)
}

// Create validates and stores a strategy.
func (service *Service) Create(ctx context.Context, item Strategy) (Entry, error) {
	entry, err := service.entry(item)
	if err != nil {
		return Entry{}, err
	}
	if err := service.checkCoins(entry); err != nil {
		return Entry{}, err
	}
	service.writes.Lock()
	defer service.writes.Unlock()
	entry.ID, err = service.store.CreateStrategy(ctx, entry.Strategy)
	if err != nil {
		service.MarkStale()
		return Entry{}, err
	}
	entry.Revision = 1
	var baselines []uuid.UUID
	if entry.Enabled {
		baselines = []uuid.UUID{entry.ID}
	}
	service.replace(append(service.List(), entry), baselines)
	return entry, nil
}

// Update changes the name, rules, coins, trading settings, and message of the
// strategy item.ID; its enabled state stays. A change of how an enabled
// strategy trades or of its coins starts it afresh, forgetting its open
// trades.
func (service *Service) Update(ctx context.Context, item Strategy) (Entry, error) {
	service.writes.Lock()
	defer service.writes.Unlock()
	current := service.List()
	index := slices.IndexFunc(current, func(entry Entry) bool { return entry.ID == item.ID })
	if index < 0 {
		return Entry{}, ErrNotFound
	}
	previous := current[index]
	if item.Signal != previous.Signal || item.Direction != previous.Direction {
		return Entry{}, invalid("a saved strategy or signal keeps its kind and direction; create a new one")
	}
	item.Enabled = previous.Enabled
	entry, err := service.entry(item)
	if err != nil {
		return Entry{}, err
	}
	if err := service.checkCoins(entry); err != nil {
		return Entry{}, err
	}
	retrade := previous.trades(entry.Strategy)
	var baselines []uuid.UUID
	if entry.Enabled && (retrade || previous.Compiled == nil) {
		baselines = []uuid.UUID{item.ID}
	}
	entry.Revision, err = service.store.UpdateStrategy(ctx, entry.Strategy, retrade, len(baselines) > 0)
	if err != nil {
		service.MarkStale()
		return Entry{}, err
	}
	current[index] = entry
	service.replace(current, baselines)
	return entry, nil
}

// SetEnabled turns evaluation on or off. Enabling starts the trading states
// afresh and fails with ErrInvalidArgument without coins chosen, while a rule
// does not compile, or while a coin is not active.
func (service *Service) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) (Entry, error) {
	service.writes.Lock()
	defer service.writes.Unlock()
	current := service.List()
	index := slices.IndexFunc(current, func(entry Entry) bool { return entry.ID == id })
	if index < 0 {
		return Entry{}, ErrNotFound
	}
	if current[index].Enabled == enabled {
		return current[index], nil
	}
	if enabled {
		if current[index].CoinSource == CoinsSelected && len(current[index].Coins) == 0 {
			return Entry{}, invalid("choose at least one coin before enabling it")
		}
		if err := current[index].Problem; err != nil {
			return Entry{}, err
		}
		if err := service.checkCoins(current[index]); err != nil {
			return Entry{}, err
		}
	}
	revision, err := service.store.SetStrategyEnabled(ctx, id, enabled)
	if err != nil {
		service.MarkStale()
		return Entry{}, err
	}
	current[index].Revision = revision
	var baselines []uuid.UUID
	if enabled {
		baselines = []uuid.UUID{id}
	}
	current[index].Enabled = enabled
	service.replace(current, baselines)
	return current[index], nil
}

// DisableAtRevision disables the strategy only while it is enabled at
// revision, which the writes lock and the store both check, so a strategy
// changed meanwhile stays as it is. It reports whether it disabled it, and
// messages are stored only then.
func (service *Service) DisableAtRevision(ctx context.Context, id uuid.UUID, revision int64, messages []outbox.Message) (bool, error) {
	service.writes.Lock()
	defer service.writes.Unlock()
	current := service.List()
	index := slices.IndexFunc(current, func(entry Entry) bool { return entry.ID == id })
	if index < 0 || !current[index].Enabled || current[index].Revision != revision {
		return false, nil
	}
	next, disabled, err := service.store.DisableStrategyAtRevision(ctx, id, revision, messages)
	if err != nil || !disabled {
		service.MarkStale()
		return false, err
	}
	current[index].Revision, current[index].Enabled = next, false
	service.replace(current, nil)
	return true, nil
}

// Delete removes the strategy and its trading states.
func (service *Service) Delete(ctx context.Context, id uuid.UUID) error {
	service.writes.Lock()
	defer service.writes.Unlock()
	current := service.List()
	index := slices.IndexFunc(current, func(entry Entry) bool { return entry.ID == id })
	if index < 0 {
		return ErrNotFound
	}
	if err := service.store.DeleteStrategy(ctx, id); err != nil {
		service.MarkStale()
		return err
	}
	service.replace(slices.Delete(current, index, index+1), nil)
	return nil
}

// replace must be called with writes held. The listener runs under the
// lock, so whoever lists a changed strategy finds its baseline requested.
func (service *Service) replace(entries []Entry, baselines []uuid.UUID) {
	service.mu.Lock()
	defer service.mu.Unlock()
	for i := range entries {
		entries[i].favorites = nil
		if entries[i].CoinSource == CoinsFavorites {
			entries[i].favorites = service.favorites
		}
	}
	service.entries = entries
	service.subscribe()
	if service.listener != nil {
		service.listener(baselines)
	}
}

func (service *Service) entry(item Strategy) (Entry, error) {
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" || utf8.RuneCountInString(item.Name) > maxNameLength {
		return Entry{}, invalid(fmt.Sprintf("the name must have 1 to %d characters", maxNameLength))
	}
	item.Message = strings.TrimSpace(item.Message)
	if utf8.RuneCountInString(item.Message) > maxMessageLength {
		return Entry{}, invalid(fmt.Sprintf("the message must have at most %d characters", maxMessageLength))
	}
	if err := item.MarketCap.validate(); err != nil {
		return Entry{}, err
	}
	coins := make([]string, 0, len(item.Coins))
	for _, coin := range item.Coins {
		if coin = market.NormalizeSymbol(coin); coin != "" {
			coins = append(coins, coin)
		}
	}
	slices.Sort(coins)
	item.Coins = slices.Compact(coins)
	switch item.CoinSource {
	case CoinsSelected, CoinsFavorites, CoinsAll:
	default:
		return Entry{}, invalid("the coin source must be selected, favorites, or all")
	}
	switch {
	case !item.Signal && (item.MarketCap.MinUSD != nil || item.MarketCap.MaxUSD != nil):
		return Entry{}, invalid("only a signal has a market cap range")
	case !item.Signal && item.CoinSource != CoinsSelected:
		return Entry{}, invalid("only a signal evaluates the favorites or all coins; choose the coins of a strategy")
	case item.CoinSource != CoinsSelected && len(item.Coins) > 0:
		return Entry{}, invalid("a signal of the favorites or all coins has no coins chosen")
	case item.CoinSource == CoinsSelected && len(item.Coins) == 0:
		return Entry{}, invalid("choose at least one coin")
	}
	return service.trading(item)
}

// checkCoins rejects entry while a coin it evaluates or reads through Of is
// not active, such as a delisted one; the monitor disables it then.
func (service *Service) checkCoins(entry Entry) error {
	if absent := entry.inactive(service.activeInstruments()); len(absent) > 0 {
		return invalid(notActive(absent))
	}
	return nil
}

// inactive lists the coins entry evaluates or reads through Of that are not
// among active, ascending.
func (entry Entry) inactive(active []Instrument) []string {
	return inactive(active, append(slices.Clone(entry.Coins), entry.symbols...))
}

// inactive lists the symbols, once each and ascending, that are not among
// active.
func inactive(active []Instrument, symbols []string) []string {
	var absent []string
	for _, symbol := range symbols {
		if !slices.ContainsFunc(active, func(instrument Instrument) bool { return instrument.Symbol == symbol }) {
			absent = append(absent, symbol)
		}
	}
	slices.Sort(absent)
	return slices.Compact(absent)
}

// notActive names the absent coins, such as "not an active coin: LUNAUSDT".
func notActive(absent []string) string {
	return "not an active coin: " + strings.Join(absent, ", ")
}

// trading checks how item trades or what it signals and compiles its rules,
// all that a backtest reads.
func (service *Service) trading(item Strategy) (Entry, error) {
	item.Expression = strings.TrimSpace(item.Expression)
	item.ExitExpression = strings.TrimSpace(item.ExitExpression)
	item.TakeProfitExpression = strings.TrimSpace(item.TakeProfitExpression)
	item.StopLossExpression = strings.TrimSpace(item.StopLossExpression)
	switch {
	case !slices.Contains([]Direction{DirectionSimple, DirectionLong, DirectionShort, DirectionSideways}, item.Direction):
		return Entry{}, invalid("the direction must be simple, long, short, or sideways")
	case item.Signal:
		if item.ExitExpression != "" || item.TakeProfitExpression != "" || item.StopLossExpression != "" {
			return Entry{}, invalid("a signal has no exit rule, take profit, or stop loss")
		}
		if item.Direction == DirectionSimple {
			if item.TargetRatio != 0 || item.Window != 0 {
				return Entry{}, invalid("a simple signal has no target ratio or window")
			}
			break
		}
		if !slices.Contains(SignalTargetRatios, item.TargetRatio) {
			return Entry{}, invalid("a signal's target ratio must be 2, 3, 4, or 5")
		}
		if !slices.Contains(SignalWindows, item.Window) {
			return Entry{}, invalid("a signal's window must be 3, 6, 12, or 24 candles")
		}
	case item.TargetRatio != 0 || item.Window != 0:
		return Entry{}, invalid("only a signal has a target ratio and a window")
	case item.Direction == DirectionSimple || item.Direction == DirectionSideways:
		return Entry{}, invalid("a strategy trades long or short; only a signal may be simple or expect a sideways move")
	case item.Direction == DirectionShort && (item.TakeProfitExpression == "" || item.StopLossExpression == ""):
		return Entry{}, invalid("a short strategy needs a take profit and a stop loss")
	}
	return service.compileEntry(item)
}

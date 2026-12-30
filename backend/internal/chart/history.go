package chart

import (
	"slices"
	"time"

	"crypto-scanner/internal/market"
)

// history is the closed candles of a chart in one list, oldest first. A live
// session keeps the list between frames and appends to it in place, so
// whatever leaves the session holds copies of its candles. The candles in the
// list never change: a correction makes a new list.
type history struct {
	instrument market.Instrument
	// candles are the closed candles indicators need to settle, which clients
	// never get, followed by the range of the chart.
	candles []market.Candle
	// warmup is how many of candles precede the range.
	warmup int
	// origin is the index of the oldest candle the range has had. Indicators
	// settle on the candles before it, so a candle leaving the range does not
	// change where they start.
	origin int
	// limit is the range the client asked for.
	limit int
	// olderStored reports that storage holds candles older than candles.
	olderStored bool
}

// shown are the candles of the range.
func (history *history) shown() []market.Candle { return history.candles[history.warmup:] }

// hasMore reports closed candles older than the range.
func (history *history) hasMore() bool { return history.warmup > 0 || history.olderStored }

// keepNewest moves candles of the range beyond the newest count into the
// warm-up.
func (history *history) keepNewest(count int) {
	history.warmup = max(history.warmup, len(history.candles)-count)
}

// index returns the index of the first candle opened at or after open, and
// whether it opened then.
func (history *history) index(open time.Time) (int, bool) {
	return slices.BinarySearchFunc(history.candles, open, func(candle market.Candle, target time.Time) int {
		return candle.OpenTime.Compare(target)
	})
}

// meets reports whether the history starts within older, the history of the
// chart so far, or right after it. Otherwise storage may hold candles between
// them that neither has.
func (history *history) meets(older *history, interval market.CandleInterval) bool {
	if len(history.candles) == 0 {
		return true
	}
	first := history.candles[0].OpenTime
	index, found := older.index(first)
	return found || index == 0 || interval.NextOpenTime(older.candles[index-1].OpenTime).Equal(first)
}

// extend starts the range where that of older, the history of the chart so far,
// does: candles that closed since then moved the newest ones storage returns,
// and storage may have deleted the oldest. A range the client has since asked
// to be longer, or one that was too short, starts earlier if it can. The
// history must meet older.
func (history *history) extend(older *history) {
	if len(older.shown()) == 0 || len(history.candles) == 0 {
		return
	}
	if kept, _ := older.index(history.candles[0].OpenTime); kept > 0 {
		history.candles = slices.Concat(older.candles[:kept], history.candles)
		history.warmup += kept
		history.olderStored = older.olderStored
	}
	oldest, _ := history.index(older.shown()[0].OpenTime)
	if len(older.shown()) < history.limit {
		oldest = min(oldest, history.warmup)
	}
	origin, _ := history.index(older.candles[older.origin].OpenTime)
	history.warmup, history.origin = oldest, min(oldest, origin)
}

// replaceTail replaces the candles from the open time of the first of tail
// with tail. It returns false, changing nothing, when the range has no candle
// opened at that time.
func (history *history) replaceTail(tail []market.Candle) bool {
	if len(tail) == 0 {
		return false
	}
	index, found := history.index(tail[0].OpenTime)
	if !found || index < history.warmup {
		return false
	}
	history.candles = slices.Concat(history.candles[:index], tail)
	return true
}

// withForming returns the candles followed by the forming one, which stays
// outside the history: the next forming or closed candle takes its place in
// the list. Without a forming candle it returns the candles alone.
func (history *history) withForming(forming *market.Candle) []market.Candle {
	if forming == nil {
		return history.candles
	}
	candles := append(history.candles, *forming)
	// Keep the list append may have grown, so the next forming candle does
	// not grow it again.
	history.candles = candles[:len(history.candles)]
	return candles
}

// contiguous reports whether the candles have no gaps.
func (history *history) contiguous(interval market.CandleInterval) bool {
	for i := 1; i < len(history.candles); i++ {
		if !interval.NextOpenTime(history.candles[i-1].OpenTime).Equal(history.candles[i].OpenTime) {
			return false
		}
	}
	return true
}

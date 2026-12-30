package chart

import (
	"slices"
	"time"

	"crypto-scanner/internal/market"
)

// history is the closed candles of a chart in one list, oldest first. A live
// session keeps the list between frames and changes it in place, so whatever
// leaves the session holds copies of its candles.
type history struct {
	instrument market.Instrument
	// candles are the closed candles indicators need to settle, which clients
	// never get, followed by the range of the chart.
	candles []market.Candle
	// warmup is how many of candles precede the range.
	warmup int
	// hasMore reports closed candles older than the range.
	hasMore bool
}

// shown are the candles of the range.
func (history *history) shown() []market.Candle { return history.candles[history.warmup:] }

// keepNewest moves candles of the range beyond the newest count into the
// warm-up, since candles leaving the range still warm up the indicators.
func (history *history) keepNewest(count int) {
	if first := len(history.candles) - count; first > history.warmup {
		history.warmup, history.hasMore = first, true
	}
}

// trimWarmup drops the oldest candles of a warm-up longer than count.
func (history *history) trimWarmup(count int) {
	if extra := history.warmup - count; extra > 0 {
		history.candles, history.warmup = history.candles[extra:], count
	}
}

// replaceTail replaces the candles from the open time of the first of tail
// with tail. It returns false, changing nothing, when the range has no candle
// opened at that time.
func (history *history) replaceTail(tail []market.Candle) bool {
	if len(tail) == 0 {
		return false
	}
	index, found := slices.BinarySearchFunc(history.shown(), tail[0].OpenTime, func(candle market.Candle, target time.Time) int {
		return candle.OpenTime.Compare(target)
	})
	if found {
		history.candles = append(history.candles[:history.warmup+index], tail...)
	}
	return found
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

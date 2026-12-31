package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"crypto-scanner/internal/drawings"
	"crypto-scanner/internal/market"
	generated "crypto-scanner/internal/storage/postgres/sqlc"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// drawingPoint is the stored JSON of a drawings.Point.
type drawingPoint struct {
	Time  time.Time `json:"time"`
	Price float64   `json:"price"`
}

func (store *Store) ListDrawings(ctx context.Context, userID int64, symbol string) ([]drawings.Drawing, error) {
	rows, err := store.queries.ListChartDrawings(ctx, generated.ListChartDrawingsParams{UserID: userID, Symbol: symbol})
	if err != nil {
		return nil, fmt.Errorf("list chart drawings: %w", err)
	}
	items := make([]drawings.Drawing, 0, len(rows))
	for _, row := range rows {
		item, err := drawingFromRow(row.AppChartDrawing)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (store *Store) SaveDrawing(ctx context.Context, userID int64, symbol string, drawing drawings.Drawing) error {
	points := make([]drawingPoint, len(drawing.Points))
	for i, point := range drawing.Points {
		points[i] = drawingPoint{Time: point.Time.UTC(), Price: point.Price}
	}
	encoded, err := json.Marshal(points)
	if err != nil {
		return fmt.Errorf("encode chart drawing points: %w", err)
	}
	intervals := make([]string, len(drawing.Intervals))
	for i, interval := range drawing.Intervals {
		intervals[i] = string(interval)
	}
	return store.inTx(ctx, "chart drawing save", func(q *generated.Queries) error {
		if _, err := lockUser(ctx, q, userID); err != nil {
			return err
		}
		instrumentID, err := activeInstrumentID(ctx, q, symbol)
		if err != nil {
			return err
		}
		if err := checkDrawingPlace(ctx, q, userID, instrumentID, drawing.ID); err != nil {
			return err
		}
		if err := q.SaveChartDrawing(ctx, generated.SaveChartDrawingParams{
			UserID: userID, ID: drawing.ID, InstrumentID: instrumentID, Kind: string(drawing.Kind), Points: encoded,
			Color: string(drawing.Color), Width: int32(drawing.Width), Intervals: intervals,
			Extended: drawing.Extended,
		}); err != nil {
			return fmt.Errorf("save chart drawing: %w", err)
		}
		return nil
	})
}

// checkDrawingPlace checks that the user's drawing id is on the instrument,
// or that the instrument has room for it as a new one. The user must be
// locked.
func checkDrawingPlace(ctx context.Context, q *generated.Queries, userID, instrumentID int64, id uuid.UUID) error {
	current, err := q.GetChartDrawingInstrumentID(ctx, generated.GetChartDrawingInstrumentIDParams{UserID: userID, ID: id})
	switch {
	case err == nil && current != instrumentID:
		return drawings.ErrIDTaken
	case err == nil:
		return nil
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("get chart drawing: %w", err)
	}
	count, err := q.CountChartDrawings(ctx, generated.CountChartDrawingsParams{UserID: userID, InstrumentID: instrumentID})
	if err != nil {
		return fmt.Errorf("count chart drawings: %w", err)
	}
	if count >= drawings.MaxPerInstrument {
		return drawings.ErrLimit
	}
	return nil
}

func (store *Store) DeleteDrawing(ctx context.Context, userID int64, symbol string, id uuid.UUID) error {
	if err := store.queries.DeleteChartDrawing(ctx, generated.DeleteChartDrawingParams{UserID: userID, ID: id, Symbol: symbol}); err != nil {
		return fmt.Errorf("delete chart drawing: %w", err)
	}
	return nil
}

func drawingFromRow(row generated.AppChartDrawing) (drawings.Drawing, error) {
	var stored []drawingPoint
	if err := json.Unmarshal(row.Points, &stored); err != nil {
		return drawings.Drawing{}, fmt.Errorf("decode points of chart drawing %s: %w", row.ID, err)
	}
	points := make([]drawings.Point, len(stored))
	for i, point := range stored {
		points[i] = drawings.Point(point)
	}
	intervals := make([]market.CandleInterval, len(row.Intervals))
	for i, interval := range row.Intervals {
		intervals[i] = market.CandleInterval(interval)
	}
	return drawings.Drawing{
		ID: row.ID, Kind: drawings.Kind(row.Kind), Points: points, Color: drawings.Color(row.Color), Width: int(row.Width),
		Intervals: intervals, Extended: row.Extended,
	}, nil
}

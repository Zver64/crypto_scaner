package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"crypto-scanner/internal/drawings"
	"crypto-scanner/internal/market"

	"github.com/google/uuid"
)

type Drawings interface {
	List(ctx context.Context, userID int64, symbol string) ([]drawings.Drawing, error)
	Save(ctx context.Context, userID int64, symbol string, drawing drawings.Drawing) (drawings.Drawing, error)
	Delete(ctx context.Context, userID int64, symbol string, id uuid.UUID) error
}

func drawingDTO(drawing drawings.Drawing) ChartDrawing {
	points := make([]ChartDrawingPoint, len(drawing.Points))
	for i, point := range drawing.Points {
		points[i] = ChartDrawingPoint{Time: point.Time.UTC(), Price: point.Price}
	}
	intervals := make([]CandleInterval, len(drawing.Intervals))
	for i, interval := range drawing.Intervals {
		intervals[i] = CandleInterval(interval)
	}
	return ChartDrawing{
		Id: drawing.ID, Kind: ChartDrawingKind(drawing.Kind), Points: points, Color: ChartDrawingColor(drawing.Color),
		Width: drawing.Width, Intervals: intervals, Extended: drawing.Extended,
	}
}

func drawingFromInput(id uuid.UUID, input ChartDrawingInput) drawings.Drawing {
	points := make([]drawings.Point, len(input.Points))
	for i, point := range input.Points {
		points[i] = drawings.Point{Time: point.Time, Price: point.Price}
	}
	intervals := make([]market.CandleInterval, len(input.Intervals))
	for i, interval := range input.Intervals {
		intervals[i] = market.CandleInterval(interval)
	}
	return drawings.Drawing{
		ID: id, Kind: drawings.Kind(input.Kind), Points: points, Color: drawings.Color(input.Color),
		Width: input.Width, Intervals: intervals, Extended: input.Extended,
	}
}

func (api *api) ListChartDrawings(ctx context.Context, request ListChartDrawingsRequestObject) (ListChartDrawingsResponseObject, error) {
	items, err := api.Drawings.List(ctx, currentUserID(ctx), request.Symbol)
	if err != nil {
		return ListChartDrawings500JSONResponse{api.internalError(ctx, "list_chart_drawings", err)}, nil
	}
	result := make([]ChartDrawing, len(items))
	for i, item := range items {
		result[i] = drawingDTO(item)
	}
	return ListChartDrawings200JSONResponse{Items: result}, nil
}

func (api *api) SaveChartDrawing(ctx context.Context, request SaveChartDrawingRequestObject) (SaveChartDrawingResponseObject, error) {
	saved, err := api.Drawings.Save(ctx, currentUserID(ctx), request.Symbol, drawingFromInput(request.DrawingId, *request.Body))
	var invalid *drawings.InvalidError
	switch {
	case err == nil:
		return SaveChartDrawing200JSONResponse(drawingDTO(saved)), nil
	case errors.As(err, &invalid):
		return SaveChartDrawing400JSONResponse{invalidArgument(ctx, "Invalid drawing: "+invalid.Reason).badRequest()}, nil
	case errors.Is(err, market.ErrInstrumentNotFound):
		return SaveChartDrawing404JSONResponse{symbolNotFound(ctx).symbolNotFound()}, nil
	case errors.Is(err, drawings.ErrIDTaken):
		return SaveChartDrawing409JSONResponse{ChartDrawingConflictJSONResponse(newAPIError(ctx, http.StatusConflict, APIErrorCodeDrawingIdTaken, "The id belongs to a drawing on another instrument", nil).body)}, nil
	case errors.Is(err, drawings.ErrLimit):
		return SaveChartDrawing409JSONResponse{ChartDrawingConflictJSONResponse(newAPIError(ctx, http.StatusConflict, APIErrorCodeDrawingLimit, fmt.Sprintf("At most %d drawings are allowed per instrument", drawings.MaxPerInstrument), map[string]any{"limit": drawings.MaxPerInstrument}).body)}, nil
	default:
		return SaveChartDrawing500JSONResponse{api.internalError(ctx, "save_chart_drawing", err)}, nil
	}
}

func (api *api) DeleteChartDrawing(ctx context.Context, request DeleteChartDrawingRequestObject) (DeleteChartDrawingResponseObject, error) {
	if err := api.Drawings.Delete(ctx, currentUserID(ctx), request.Symbol, request.DrawingId); err != nil {
		return DeleteChartDrawing500JSONResponse{api.internalError(ctx, "delete_chart_drawing", err)}, nil
	}
	return DeleteChartDrawing204Response{}, nil
}

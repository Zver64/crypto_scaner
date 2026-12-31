-- name: ListChartDrawings :many
SELECT sqlc.embed(d)
FROM app.chart_drawings d
JOIN binance_spot.instruments i ON i.id = d.instrument_id
WHERE d.user_id = $1 AND i.symbol = $2
ORDER BY d.created_at, d.id;

-- name: GetChartDrawingInstrumentID :one
SELECT instrument_id FROM app.chart_drawings WHERE user_id = $1 AND id = $2;

-- name: CountChartDrawings :one
SELECT count(*) FROM app.chart_drawings WHERE user_id = $1 AND instrument_id = $2;

-- name: SaveChartDrawing :exec
-- Replacing a drawing keeps its instrument and its place in creation order.
INSERT INTO app.chart_drawings (user_id, id, instrument_id, kind, points, color, width, intervals, extended)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id, id) DO UPDATE SET
    kind = EXCLUDED.kind,
    points = EXCLUDED.points,
    color = EXCLUDED.color,
    width = EXCLUDED.width,
    intervals = EXCLUDED.intervals,
    extended = EXCLUDED.extended,
    updated_at = now();

-- name: DeleteChartDrawing :exec
DELETE FROM app.chart_drawings d
USING binance_spot.instruments i
WHERE d.user_id = $1 AND d.id = $2 AND i.id = d.instrument_id AND i.symbol = $3;

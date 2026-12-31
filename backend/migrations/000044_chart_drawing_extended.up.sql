-- Whether a drawing continues to the right edge of the chart. Existing drawings
-- do.
ALTER TABLE app.chart_drawings ADD COLUMN extended BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE app.chart_drawings ALTER COLUMN extended DROP DEFAULT;

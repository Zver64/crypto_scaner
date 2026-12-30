-- The timeframes on whose charts a drawing is visible. Existing drawings stay
-- visible on all of them.
ALTER TABLE app.chart_drawings ADD COLUMN intervals TEXT[] NOT NULL DEFAULT ARRAY['1h', '1d', '1w', '1M'];
ALTER TABLE app.chart_drawings ALTER COLUMN intervals DROP DEFAULT;

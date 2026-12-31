-- The code before this column does not know Fibonacci retracements, so they go.
DELETE FROM app.chart_drawings WHERE kind = 'fib_retracement';

ALTER TABLE app.chart_drawings DROP COLUMN extended;

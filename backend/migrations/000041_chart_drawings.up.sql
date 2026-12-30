-- Shapes users draw on the charts of instruments. Clients choose the ids, so
-- an id is unique only among the drawings of its user. The drawings do not
-- keep a delisted instrument: they are deleted with it.
CREATE TABLE app.chart_drawings (
    user_id       BIGINT NOT NULL REFERENCES app.users(id) ON DELETE CASCADE,
    id            UUID NOT NULL,
    instrument_id BIGINT NOT NULL REFERENCES binance_spot.instruments(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL,
    points        JSONB NOT NULL,
    color         TEXT NOT NULL,
    width         INTEGER NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id)
);

-- Lists a user's drawings of an instrument in creation order, and finds the
-- drawings of a deleted instrument.
CREATE INDEX chart_drawings_instrument_idx ON app.chart_drawings (instrument_id, user_id, created_at, id);

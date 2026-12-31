package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"crypto-scanner/internal/drawings"
	"crypto-scanner/internal/httpapi"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/logging"

	"github.com/google/uuid"
)

const (
	drawingPath = "/api/v1/instruments/BTCUSDT/drawings/01890a5d-ac96-774b-bcce-b302099a8057"
	segmentBody = `{"kind":"segment","points":[{"time":"2026-03-01T03:00:00+03:00","price":0.1},{"time":"2026-03-02T00:00:00Z","price":-2}],"color":"blue","width":2,"intervals":["1M","1h"],"extended":true}`
)

func TestChartDrawingsRoundTripAndDelete(t *testing.T) {
	store := &drawingStore{}
	handler := newDrawingHandler(t, store)
	const want = `{"id":"01890a5d-ac96-774b-bcce-b302099a8057","kind":"segment","points":[{"time":"2026-03-01T00:00:00Z","price":0.1},{"time":"2026-03-02T00:00:00Z","price":-2}],"color":"blue","width":2,"intervals":["1h","1M"],"extended":true}`

	saved := call(t, handler, http.MethodPut, drawingPath, "user", segmentBody)
	if saved.Code != http.StatusOK {
		t.Fatalf("save = %d %s", saved.Code, saved.Body.String())
	}
	assertSameJSON(t, saved.Body.String(), want)
	listed := call(t, handler, http.MethodGet, "/api/v1/instruments/BTCUSDT/drawings", "user", "")
	if listed.Code != http.StatusOK {
		t.Fatalf("list = %d %s", listed.Code, listed.Body.String())
	}
	assertSameJSON(t, listed.Body.String(), `{"items":[`+want+`]}`)
	for range 2 {
		if deleted := call(t, handler, http.MethodDelete, drawingPath, "user", ""); deleted.Code != http.StatusNoContent {
			t.Fatalf("delete = %d %s", deleted.Code, deleted.Body.String())
		}
	}
	emptied := call(t, handler, http.MethodGet, "/api/v1/instruments/BTCUSDT/drawings", "user", "")
	assertSameJSON(t, emptied.Body.String(), `{"items":[]}`)
	// The user behind the token "user" of roleAuthenticator.
	if store.userID != 2 {
		t.Fatalf("drawings of user %d were used, want 2", store.userID)
	}
}

func TestSaveChartDrawingAcceptsTheLongestDrawing(t *testing.T) {
	const body = `{"kind":"triangle_pattern","points":[{"time":"2026-03-01T00:00:00Z","price":9},{"time":"2026-03-02T00:00:00Z","price":1},{"time":"2026-03-03T00:00:00Z","price":7},{"time":"2026-03-04T00:00:00Z","price":2}],"color":"blue","width":2,"intervals":["1h","1d","1w","1M"],"extended":false}`
	saved := call(t, newDrawingHandler(t, &drawingStore{}), http.MethodPut, drawingPath, "user", body)
	if saved.Code != http.StatusOK {
		t.Fatalf("save = %d %s", saved.Code, saved.Body.String())
	}
}

func TestSaveChartDrawingReportsWhyItFails(t *testing.T) {
	for _, test := range []struct {
		name, body string
		err        error
		status     int
		code       string
	}{
		{"wrong number of points", strings.Replace(segmentBody, "segment", "triangle_pattern", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"unknown kind", strings.Replace(segmentBody, "segment", "circle", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"price beyond a double", strings.Replace(segmentBody, "0.1", "1e400", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"no intervals", strings.Replace(segmentBody, `"1M","1h"`, "", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"unknown interval", strings.Replace(segmentBody, "1M", "4h", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"repeated interval", strings.Replace(segmentBody, "1M", "1h", 1), nil, http.StatusBadRequest, "invalid_argument"},
		{"unknown symbol", segmentBody, market.ErrInstrumentNotFound, http.StatusNotFound, "symbol_not_found"},
		{"limit", segmentBody, drawings.ErrLimit, http.StatusConflict, "drawing_limit"},
		{"id on another instrument", segmentBody, drawings.ErrIDTaken, http.StatusConflict, "drawing_id_taken"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &drawingStore{err: test.err}
			assertErrorResponse(t, call(t, newDrawingHandler(t, store), http.MethodPut, drawingPath, "user", test.body), test.status, test.code)
			if len(store.items) != 0 {
				t.Fatalf("a rejected drawing was stored: %+v", store.items)
			}
		})
	}
}

func newDrawingHandler(t *testing.T, store drawings.Store) http.Handler {
	t.Helper()
	service, err := drawings.New(store)
	if err != nil {
		t.Fatal(err)
	}
	return newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{Authenticator: roleAuthenticator{}, Drawings: service}, httpapi.Options{})
}

func assertSameJSON(t *testing.T, got, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal([]byte(got), &gotValue); err != nil {
		t.Fatalf("decode %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Fatalf("JSON = %s, want %s", got, want)
	}
}

// drawingStore keeps the drawings of one instrument, or fails to save with err.
type drawingStore struct {
	items  []drawings.Drawing
	userID int64
	err    error
}

func (store *drawingStore) ListDrawings(_ context.Context, userID int64, _ string) ([]drawings.Drawing, error) {
	store.userID = userID
	return store.items, nil
}

func (store *drawingStore) SaveDrawing(_ context.Context, _ int64, _ string, drawing drawings.Drawing) error {
	if store.err != nil {
		return store.err
	}
	store.items = append(store.items, drawing)
	return nil
}

func (store *drawingStore) DeleteDrawing(context.Context, int64, string, uuid.UUID) error {
	store.items = nil
	return nil
}

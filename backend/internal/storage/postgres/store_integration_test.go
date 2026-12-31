package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"crypto-scanner/internal/alerts"
	"crypto-scanner/internal/analysis"
	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/drawings"
	"crypto-scanner/internal/favorites"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/marketsync"
	"crypto-scanner/internal/outbox"
	"crypto-scanner/internal/scannerindicator"
	"crypto-scanner/internal/storage/postgres"
	"crypto-scanner/internal/strategy"

	"github.com/google/uuid"
)

func TestPostgresStoreContracts(t *testing.T) {
	databaseURL := os.Getenv("CRYPTO_SCANNER_TEST_DATABASE_URL")
	if databaseURL == "" || os.Getenv("CRYPTO_SCANNER_TEST_DATABASE_RESET_OK") != "1" {
		t.Skip("set CRYPTO_SCANNER_TEST_DATABASE_URL to a disposable empty database and CRYPTO_SCANNER_TEST_DATABASE_RESET_OK=1")
	}
	ctx := context.Background()
	db, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open disposable PostgreSQL: %v", err)
	}
	t.Cleanup(db.Close)
	lockDisposablePostgres(t, db)
	var appSchema, marketSchema bool
	if err := db.QueryRow(ctx, `SELECT to_regnamespace('app') IS NOT NULL, to_regnamespace('binance_spot') IS NOT NULL`).Scan(&appSchema, &marketSchema); err != nil {
		t.Fatalf("inspect disposable database: %v", err)
	}
	if appSchema || marketSchema {
		t.Fatalf("integration database is not empty: app=%t binance_spot=%t", appSchema, marketSchema)
	}
	unmigratedStore := postgres.NewStore(db)
	if !unmigratedStore.DatabaseReady(ctx) || unmigratedStore.MigrationsReady(ctx) || unmigratedStore.SuccessfulMarketSyncExists(ctx) {
		t.Fatal("unmigrated database readiness checks did not distinguish connectivity from schema and synchronization")
	}
	if err := postgres.Migrate(ctx, databaseURL, postgres.DirectionUp); err != nil {
		t.Fatalf("migrate disposable PostgreSQL: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(context.Background(), `DROP SCHEMA IF EXISTS app CASCADE; DROP SCHEMA IF EXISTS binance_spot CASCADE; DROP TABLE IF EXISTS public.crypto_scanner_schema_versions`); err != nil {
			t.Errorf("reset disposable PostgreSQL: %v", err)
		}
	})
	store := postgres.NewStore(db)
	if !store.DatabaseReady(ctx) || !store.MigrationsReady(ctx) || store.SuccessfulMarketSyncExists(ctx) {
		t.Fatal("fresh migrated database should be reachable and current but have no successful sync")
	}

	t.Run("administrator bootstrap inserts once and preserves existing rows", func(t *testing.T) {
		const adminID int64 = 301
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.users WHERE telegram_id = $1`, adminID); err != nil {
				t.Errorf("clean administrator fixture: %v", err)
			}
		})
		// Concurrent starts must create only one administrator.
		results := make(chan error, 8)
		for range cap(results) {
			go func() { results <- store.BootstrapAdministrator(ctx, adminID) }()
		}
		for range cap(results) {
			if err := <-results; err != nil {
				t.Errorf("bootstrap administrator: %v", err)
			}
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM app.users WHERE telegram_id = $1`, adminID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("created administrators = %d, error = %v", count, err)
		}
		if _, err := db.Exec(ctx, `UPDATE app.users SET username = 'existing-admin', display_name = 'Existing Admin', created_at = '2024-01-01', updated_at = '2024-02-01' WHERE telegram_id = $1`, adminID); err != nil {
			t.Fatal(err)
		}
		var before, after string
		if err := db.QueryRow(ctx, `SELECT row_to_json(u)::text FROM app.users u WHERE telegram_id = $1`, adminID).Scan(&before); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := store.BootstrapAdministrator(ctx, adminID); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.QueryRow(ctx, `SELECT row_to_json(u)::text FROM app.users u WHERE telegram_id = $1`, adminID).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Errorf("bootstrap changed existing administrator: before=%s after=%s", before, after)
		}
	})

	t.Run("user lookup", func(t *testing.T) {
		if _, err := db.Exec(ctx, `INSERT INTO app.users (telegram_id, username, display_name) VALUES (101, 'alice', 'Alice')`); err != nil {
			t.Fatalf("seed users: %v", err)
		}
		user, err := store.FindByTelegramID(ctx, 101)
		if err != nil {
			t.Fatalf("FindByTelegramID() error = %v", err)
		}
		if user.TelegramID != 101 || user.Username != "alice" || user.DisplayName != "Alice" {
			t.Fatalf("user = %#v", user)
		}
		if _, err := store.FindByTelegramID(ctx, 999); !errors.Is(err, auth.ErrUserNotFound) {
			t.Fatalf("unknown user error = %v, want ErrUserNotFound", err)
		}
	})

	t.Run("access management grants lists and deletes users", func(t *testing.T) {
		granted, changed, err := store.GrantAccess(ctx, 201, "ada", "Ada")
		if err != nil || !changed || granted.TelegramID != 201 {
			t.Fatalf("GrantAccess() = %#v, %t, %v", granted, changed, err)
		}
		again, changed, err := store.GrantAccess(ctx, 201, "different", "Different")
		if err != nil || changed || again.ID != granted.ID || again.Username != "ada" {
			t.Fatalf("idempotent GrantAccess() = %#v, %t, %v", again, changed, err)
		}
		if _, changed, err = store.GrantAccess(ctx, 202, "", "Same Name"); err != nil || !changed {
			t.Fatalf("second GrantAccess() changed=%t error=%v", changed, err)
		}
		users, err := store.ListUsers(ctx)
		if err != nil || len(users) < 3 {
			t.Fatalf("ListUsers() = %#v, %v", users, err)
		}
		deleted, err := store.DeleteUser(ctx, granted.TelegramID)
		if err != nil || !deleted {
			t.Fatalf("DeleteUser() = %t, %v", deleted, err)
		}
		if _, err := store.FindByTelegramID(ctx, 201); !errors.Is(err, auth.ErrUserNotFound) {
			t.Fatalf("deleted user still has access: %v", err)
		}
		fresh, changed, err := store.GrantAccess(ctx, 201, "ada", "Ada")
		if err != nil || !changed || fresh.ID == granted.ID {
			t.Fatalf("grant after deletion = %#v, %t, %v", fresh, changed, err)
		}
		if deleted, err := store.DeleteUser(ctx, granted.TelegramID); err != nil || !deleted {
			t.Fatalf("second deletion = %t, %v", deleted, err)
		}
		if deleted, err := store.DeleteUser(ctx, granted.TelegramID); err != nil || deleted {
			t.Fatalf("deletion of a missing user = %t, %v", deleted, err)
		}
	})

	t.Run("API tokens belong to their user, record use sparingly, and cascade from users", func(t *testing.T) {
		owner, _, err := store.GrantAccess(ctx, 301, "owner", "Owner")
		if err != nil {
			t.Fatalf("GrantAccess(owner) error = %v", err)
		}
		other, _, err := store.GrantAccess(ctx, 302, "other", "Other")
		if err != nil {
			t.Fatalf("GrantAccess(other) error = %v", err)
		}
		hash := make([]byte, 32)
		hash[0] = 1
		created := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
		id, err := store.CreateAPIToken(ctx, auth.NewAPIToken{UserID: owner.ID, Name: "cli", TokenHash: hash, CreatedAt: created})
		if err != nil {
			t.Fatalf("CreateAPIToken() error = %v", err)
		}
		if _, err := store.CreateAPIToken(ctx, auth.NewAPIToken{UserID: owner.ID, Name: "", TokenHash: make([]byte, 32), CreatedAt: created}); err == nil {
			t.Fatal("empty API token name was stored")
		}
		found, err := store.FindAPIToken(ctx, hash)
		if err != nil || found.ID != id || found.User.TelegramID != 301 || !found.LastUsedAt.IsZero() {
			t.Fatalf("FindAPIToken() = %#v, %v", found, err)
		}
		used := created.Add(time.Hour)
		if err := store.TouchAPIToken(ctx, id, used, time.Minute); err != nil {
			t.Fatalf("TouchAPIToken() error = %v", err)
		}
		if err := store.TouchAPIToken(ctx, id, used.Add(30*time.Second), time.Minute); err != nil {
			t.Fatalf("early TouchAPIToken() error = %v", err)
		}
		tokens, err := store.ListAPITokens(ctx, owner.ID)
		if err != nil || len(tokens) != 1 || tokens[0].Name != "cli" || !tokens[0].LastUsedAt.Equal(used) || !tokens[0].CreatedAt.Equal(created) {
			t.Fatalf("ListAPITokens() = %#v, %v; want one token last used at %s", tokens, err, used)
		}
		if err := store.DeleteAPIToken(ctx, other.ID, id); !errors.Is(err, auth.ErrAPITokenNotFound) {
			t.Fatalf("DeleteAPIToken() by another user error = %v, want ErrAPITokenNotFound", err)
		}
		if _, err := store.DeleteUser(ctx, owner.TelegramID); err != nil {
			t.Fatalf("DeleteUser() error = %v", err)
		}
		if _, err := store.FindAPIToken(ctx, hash); !errors.Is(err, auth.ErrAPITokenNotFound) {
			t.Fatalf("token of a deleted user error = %v, want ErrAPITokenNotFound", err)
		}
	})

	t.Run("a session replaces only its user's session of the same kind", func(t *testing.T) {
		user, _, err := store.GrantAccess(ctx, 212, "", "")
		if err != nil {
			t.Fatal(err)
		}
		other, _, err := store.GrantAccess(ctx, 213, "", "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, telegramID := range []int64{user.TelegramID, other.TelegramID} {
				if _, err := store.DeleteUser(ctx, telegramID); err != nil {
					t.Errorf("clean session fixture: %v", err)
				}
			}
		})
		now := time.Now()
		create := func(id byte, userID int64, kind auth.SessionKind) error {
			return store.CreateSession(ctx, auth.NewSession{TokenHash: bytes.Repeat([]byte{id}, 32), UserID: userID, Kind: kind, CreatedAt: now, ExpiresAt: now.Add(time.Hour)})
		}
		// live returns which of the sessions 1 to 30 are stored.
		live := func() []byte {
			t.Helper()
			var ids []byte
			for id := byte(1); id <= 30; id++ {
				_, err := store.FindSession(ctx, bytes.Repeat([]byte{id}, 32))
				if err == nil {
					ids = append(ids, id)
				} else if !errors.Is(err, auth.ErrSessionNotFound) {
					t.Fatalf("FindSession(%d) error = %v", id, err)
				}
			}
			return ids
		}
		for _, session := range []struct {
			id     byte
			userID int64
			kind   auth.SessionKind
		}{{1, user.ID, auth.SessionBrowser}, {2, other.ID, auth.SessionBrowser}, {3, other.ID, auth.SessionTelegram}} {
			if err := create(session.id, session.userID, session.kind); err != nil {
				t.Fatalf("CreateSession(%d) error = %v", session.id, err)
			}
		}
		for id := byte(4); id <= 15; id++ {
			if err := create(id, user.ID, auth.SessionTelegram); err != nil {
				t.Fatalf("CreateSession(%d) error = %v", id, err)
			}
		}
		if got := live(); !slices.Equal(got, []byte{1, 2, 3, 15}) {
			t.Fatalf("sessions after 12 Mini App sign-ins = %v, want the browser session, the last Mini App one, and those of the other user", got)
		}
		if err := create(16, user.ID, auth.SessionBrowser); err != nil {
			t.Fatal(err)
		}
		if got := live(); !slices.Equal(got, []byte{2, 3, 15, 16}) {
			t.Fatalf("sessions after another browser sign-in = %v, want [2 3 15 16]", got)
		}
		results := make(chan error, 8)
		for i := range cap(results) {
			go func() { results <- create(byte(20+i), user.ID, auth.SessionTelegram) }()
		}
		for range cap(results) {
			if err := <-results; err != nil {
				t.Errorf("concurrent CreateSession() error = %v", err)
			}
		}
		if got := live(); len(got) != 4 || !slices.Equal(got[:3], []byte{2, 3, 16}) || got[3] < 20 {
			t.Fatalf("sessions after concurrent Mini App sign-ins = %v, want [2 3 16] and one of them", got)
		}
	})

	t.Run("instrument snapshots deactivate and reactivate atomically", func(t *testing.T) {
		btc := market.Instrument{Symbol: "BTCUSDT", BaseAsset: "BTC", QuoteAsset: "USDT", Status: "TRADING", Active: true}
		eth := market.Instrument{Symbol: "ETHUSDT", BaseAsset: "ETH", QuoteAsset: "USDT", Status: "TRADING", Active: true}
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{btc, eth}); err != nil {
			t.Fatalf("apply initial snapshot: %v", err)
		}
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{btc, {Symbol: "", BaseAsset: "BAD", QuoteAsset: "USDT", Status: "TRADING", Active: true}}); err == nil {
			t.Fatal("invalid snapshot unexpectedly succeeded")
		}
		active, err := store.ListActiveInstruments(ctx)
		if err != nil || len(active) != 2 {
			t.Fatalf("failed snapshot changed the previous active set: instruments = %#v, error = %v", active, err)
		}
		originalIDs := map[string]int64{active[0].Symbol: active[0].ID, active[1].Symbol: active[1].ID}
		btc.Status = "BREAK"
		btc.Active = false
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{btc, eth}); err != nil {
			t.Fatalf("apply status change snapshot: %v", err)
		}
		active, err = store.ListActiveInstruments(ctx)
		if err != nil || len(active) != 1 || active[0].Symbol != "ETHUSDT" {
			t.Fatalf("active instruments after status change = %#v, error = %v", active, err)
		}
		var btcStatus string
		var btcActive bool
		if err := db.QueryRow(ctx, `SELECT exchange_status, is_active FROM binance_spot.instruments WHERE symbol = 'BTCUSDT'`).Scan(&btcStatus, &btcActive); err != nil {
			t.Fatalf("inspect inactive status change: %v", err)
		}
		if btcStatus != "BREAK" || btcActive {
			t.Fatalf("persisted BTC status = %q, active = %t", btcStatus, btcActive)
		}
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{eth}); err != nil {
			t.Fatalf("apply reduced snapshot: %v", err)
		}
		active, err = store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatalf("list reduced snapshot: %v", err)
		}
		if len(active) != 1 || active[0].Symbol != "ETHUSDT" {
			t.Fatalf("active instruments = %#v, want only ETHUSDT", active)
		}
		btc.Status = "TRADING"
		btc.Active = true
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{btc, eth}); err != nil {
			t.Fatalf("reactivate instrument: %v", err)
		}
		active, err = store.ListActiveInstruments(ctx)
		if err != nil || len(active) != 2 || active[0].ID != originalIDs[active[0].Symbol] || active[1].ID != originalIDs[active[1].Symbol] {
			t.Fatalf("reactivated instruments = %#v, error = %v", active, err)
		}
	})

	t.Run("favorites and alerts preserve ownership and transactional invariants", func(t *testing.T) {
		owner, err := store.FindByTelegramID(ctx, 202)
		if err != nil {
			t.Fatalf("find alert owner: %v", err)
		}
		favorite, err := store.AddFavorite(ctx, owner.ID, "BTCUSDT")
		if err != nil || favorite.Symbol != "BTCUSDT" || favorite.AlertCount != 0 {
			t.Fatalf("AddFavorite() = %#v, %v", favorite, err)
		}
		listed, err := store.ListFavorites(ctx, owner.ID)
		if err != nil || len(listed) != 1 || listed[0].Symbol != "BTCUSDT" || !listed[0].Active {
			t.Fatalf("ListFavorites() = %#v, %v", listed, err)
		}
		first, favoriteAdded, err := store.CreateAlert(ctx, owner.ID, "BTCUSDT", "1")
		if err != nil || favoriteAdded || first.Target != "1" || first.Version != 1 || first.TelegramID != owner.TelegramID {
			t.Fatalf("CreateAlert() = %#v, %v", first, err)
		}
		updated, err := store.UpdateAlert(ctx, owner.ID, first.ID, "1.5")
		if err != nil || updated.TelegramID != owner.TelegramID || updated.Target != "1.5" || updated.Version != 2 {
			t.Fatalf("UpdateAlert() = %#v, %v", updated, err)
		}
		if _, err := store.UpdateAlert(ctx, owner.ID, first.ID, "1"); err != nil {
			t.Fatalf("restore first alert target: %v", err)
		}
		if _, _, err := store.CreateAlert(ctx, owner.ID, "BTCUSDT", "1.0"); !errors.Is(err, alerts.ErrDuplicate) {
			t.Fatalf("numeric duplicate error = %v", err)
		}
		for target := 2; target <= alerts.MaxPerInstrument; target++ {
			if _, _, err := store.CreateAlert(ctx, owner.ID, "BTCUSDT", strconv.Itoa(target)); err != nil {
				t.Fatalf("create alert %d: %v", target, err)
			}
		}
		if _, _, err := store.CreateAlert(ctx, owner.ID, "BTCUSDT", "11"); !errors.Is(err, alerts.ErrLimit) {
			t.Fatalf("eleventh alert error = %v", err)
		}
		if count, err := store.RemoveFavorite(ctx, owner.ID, "BTCUSDT", false); !errors.Is(err, favorites.ErrAlertsExist) || count != alerts.MaxPerInstrument {
			t.Fatalf("unconfirmed RemoveFavorite() = %d, %v", count, err)
		}
		items, err := store.ListAlerts(ctx, owner.ID, "BTCUSDT")
		if err != nil || len(items) != alerts.MaxPerInstrument {
			t.Fatalf("alerts after rejected removal = %d, %v", len(items), err)
		}
		if count, err := store.RemoveFavorite(ctx, owner.ID, "BTCUSDT", true); err != nil || count != alerts.MaxPerInstrument {
			t.Fatalf("confirmed RemoveFavorite() = %d, %v", count, err)
		}
		if items, err = store.ListAlerts(ctx, owner.ID, "BTCUSDT"); err != nil || len(items) != 0 {
			t.Fatalf("alerts after cascade = %d, %v", len(items), err)
		}

		if _, _, err := store.CreateAlert(ctx, owner.ID, "ETHUSDT", "999999999999999999999"); err == nil {
			t.Fatal("oversized target unexpectedly succeeded")
		}
		favoritesList, err := store.ListFavorites(ctx, owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range favoritesList {
			if item.Symbol == "ETHUSDT" {
				t.Fatal("failed alert creation left an auto-added favorite")
			}
		}

		var wait sync.WaitGroup
		results := make(chan error, alerts.MaxPerInstrument+1)
		for target := 1; target <= alerts.MaxPerInstrument+1; target++ {
			wait.Add(1)
			go func(target int) {
				defer wait.Done()
				_, _, createErr := store.CreateAlert(ctx, owner.ID, "ETHUSDT", strconv.Itoa(target))
				results <- createErr
			}(target)
		}
		wait.Wait()
		close(results)
		var succeeded, limited int
		for createErr := range results {
			switch {
			case createErr == nil:
				succeeded++
			case errors.Is(createErr, alerts.ErrLimit):
				limited++
			default:
				t.Fatalf("concurrent create error = %v", createErr)
			}
		}
		if succeeded != alerts.MaxPerInstrument || limited != 1 {
			t.Fatalf("concurrent creates succeeded=%d limited=%d", succeeded, limited)
		}
		if _, err := store.RemoveFavorite(ctx, owner.ID, "ETHUSDT", true); err != nil {
			t.Fatalf("clean concurrent alerts: %v", err)
		}
	})

	t.Run("drawings belong to their user and instrument, keep their order, and are limited", func(t *testing.T) {
		owner, _, err := store.GrantAccess(ctx, 301, "", "Owner")
		if err != nil {
			t.Fatal(err)
		}
		other, _, err := store.GrantAccess(ctx, 302, "", "Other")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.users WHERE telegram_id IN (301, 302)`); err != nil {
				t.Errorf("clean drawing owners: %v", err)
			}
		})
		assertDrawings := func(userID int64, symbol string, want ...drawings.Drawing) {
			t.Helper()
			got, err := store.ListDrawings(ctx, userID, symbol)
			if err != nil || len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
				t.Fatalf("ListDrawings(%d, %s) = %+v, %v; want %+v", userID, symbol, got, err, want)
			}
		}

		first, second := segment(), segment()
		for _, drawing := range []drawings.Drawing{first, second} {
			if err := store.SaveDrawing(ctx, owner.ID, "BTCUSDT", drawing); err != nil {
				t.Fatal(err)
			}
		}
		first.Kind, first.Points, first.Color, first.Width = drawings.HorizontalLine, first.Points[:1], drawings.Red, 4
		first.Intervals = []market.CandleInterval{market.IntervalDay, market.IntervalMonth}
		first.Extended = false
		if err := store.SaveDrawing(ctx, owner.ID, "BTCUSDT", first); err != nil {
			t.Fatal(err)
		}
		assertDrawings(owner.ID, "BTCUSDT", first, second)

		if err := store.SaveDrawing(ctx, owner.ID, "ETHUSDT", first); !errors.Is(err, drawings.ErrIDTaken) {
			t.Fatalf("save of an id used on another instrument = %v, want ErrIDTaken", err)
		}
		if err := store.SaveDrawing(ctx, owner.ID, "MISSINGUSDT", segment()); !errors.Is(err, market.ErrInstrumentNotFound) {
			t.Fatalf("save on an unknown instrument = %v, want ErrInstrumentNotFound", err)
		}

		// Another user may use the same id, and changes only their own drawing.
		foreign := segment()
		foreign.ID = first.ID
		if err := store.SaveDrawing(ctx, other.ID, "ETHUSDT", foreign); err != nil {
			t.Fatal(err)
		}
		assertDrawings(other.ID, "BTCUSDT")
		assertDrawings(other.ID, "ETHUSDT", foreign)
		if err := store.DeleteDrawing(ctx, other.ID, "BTCUSDT", second.ID); err != nil {
			t.Fatal(err)
		}
		if err := store.DeleteDrawing(ctx, owner.ID, "ETHUSDT", first.ID); err != nil {
			t.Fatal(err)
		}
		assertDrawings(owner.ID, "BTCUSDT", first, second)
		for range 2 {
			if err := store.DeleteDrawing(ctx, owner.ID, "BTCUSDT", second.ID); err != nil {
				t.Fatalf("DeleteDrawing() = %v", err)
			}
		}
		assertDrawings(owner.ID, "BTCUSDT", first)

		for range drawings.MaxPerInstrument - 2 {
			if err := store.SaveDrawing(ctx, owner.ID, "BTCUSDT", segment()); err != nil {
				t.Fatal(err)
			}
		}
		const concurrent = 5
		results := make(chan error, concurrent)
		for range concurrent {
			go func() { results <- store.SaveDrawing(ctx, owner.ID, "BTCUSDT", segment()) }()
		}
		var succeeded, limited int
		for range concurrent {
			switch err := <-results; {
			case err == nil:
				succeeded++
			case errors.Is(err, drawings.ErrLimit):
				limited++
			default:
				t.Errorf("concurrent save = %v", err)
			}
		}
		if succeeded != 1 || limited != concurrent-1 {
			t.Fatalf("concurrent saves at the last free place: %d succeeded and %d limited", succeeded, limited)
		}
		first.Color = drawings.Green
		if err := store.SaveDrawing(ctx, owner.ID, "BTCUSDT", first); err != nil {
			t.Fatalf("replacement at the limit = %v", err)
		}
		if err := store.SaveDrawing(ctx, owner.ID, "ETHUSDT", segment()); err != nil {
			t.Fatalf("save on another instrument = %v", err)
		}

		if _, err := store.DeleteUser(ctx, owner.TelegramID); err != nil {
			t.Fatal(err)
		}
		assertDrawings(owner.ID, "BTCUSDT")
		assertDrawings(other.ID, "ETHUSDT", foreign)
	})

	t.Run("database selection excludes stablecoins before ranking and limit", func(t *testing.T) {
		now := time.Now().UTC()
		if err := store.ApplyInstrumentSnapshot(ctx, []market.Instrument{
			{Symbol: "BTCUSDT", BaseAsset: "BTC", QuoteAsset: "USDT", Status: "TRADING", Active: true},
			{Symbol: "ETHUSDT", BaseAsset: "ETH", QuoteAsset: "USDT", Status: "TRADING", Active: true},
			{Symbol: "USDCUSDT", BaseAsset: "USDC", QuoteAsset: "USDT", Status: "TRADING", Active: true},
			{Symbol: "USDSUSDT", BaseAsset: "USDS", QuoteAsset: "USDT", Status: "TRADING", Active: true},
			{Symbol: "MISSINGUSDT", BaseAsset: "MISSING", QuoteAsset: "USDT", Status: "TRADING", Active: true},
		}); err != nil {
			t.Fatal(err)
		}
		for _, fixture := range []struct {
			base, coin string
			cap        int
		}{{"BTC", "bitcoin", 200}, {"ETH", "ethereum", 200}, {"USDC", "usd-coin", 1_000}, {"USDS", "usds", 1_000}} {
			if _, err := db.Exec(ctx, `INSERT INTO app.coingecko_asset_mappings (base_asset, coin_id, quote_asset, source_symbol, status, observed_at)
				VALUES ($1, $2, 'USDT', $1, 'resolved', $3) ON CONFLICT (base_asset) DO UPDATE SET coin_id = EXCLUDED.coin_id, status = EXCLUDED.status, observed_at = EXCLUDED.observed_at`, fixture.base, fixture.coin, now); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `INSERT INTO app.coingecko_market_caps (coin_id, market_cap_usd, fetched_at, observed_at)
				VALUES ($1, $2, $3, $3) ON CONFLICT (coin_id) DO UPDATE SET market_cap_usd = EXCLUDED.market_cap_usd, fetched_at = EXCLUDED.fetched_at, observed_at = EXCLUDED.observed_at`, fixture.coin, fixture.cap, now); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.ReplaceStablecoinClassifications(ctx, []string{"usd-coin", "usds"}); err != nil {
			t.Fatal(err)
		}
		stablecoinDefault := []analysis.SelectionConstraint{{Fact: analysis.SelectionFactStablecoin, Operator: analysis.SelectionEqual, Boolean: false}}
		onlyOne, err := store.SelectActiveInstruments(ctx, analysis.Selection{Constraints: stablecoinDefault, Limit: 1, SortFact: analysis.SelectionFactMarketCapUSD, SortDirection: "desc"})
		if err != nil || len(onlyOne) != 1 || onlyOne[0].Symbol != "BTCUSDT" || onlyOne[0].MarketCapUSD == nil || *onlyOne[0].MarketCapUSD != 200 {
			t.Fatalf("stablecoin exclusion before limit = %+v, %v", onlyOne, err)
		}
		ascending, err := store.SelectActiveInstruments(ctx, analysis.Selection{Constraints: stablecoinDefault, SortFact: analysis.SelectionFactMarketCapUSD, SortDirection: "asc"})
		if err != nil || len(ascending) != 3 || ascending[0].Symbol != "BTCUSDT" || ascending[1].Symbol != "ETHUSDT" || ascending[2].Symbol != "MISSINGUSDT" {
			t.Fatalf("ascending NULLS LAST/ties = %+v, %v", ascending, err)
		}
		filtered, err := store.SelectActiveInstruments(ctx, analysis.Selection{Constraints: []analysis.SelectionConstraint{
			{Fact: analysis.SelectionFactStablecoin, Operator: analysis.SelectionEqual, Boolean: false},
			{Fact: analysis.SelectionFactMarketCapUSD, Operator: analysis.SelectionAtLeast, Number: 200},
		}, SortFact: analysis.SelectionFactMarketCapUSD, SortDirection: "desc"})
		if err != nil || len(filtered) != 2 || filtered[0].Symbol != "BTCUSDT" || filtered[1].Symbol != "ETHUSDT" {
			t.Fatalf("persisted cap filtering/ties = %+v, %v", filtered, err)
		}
		active, err := store.ListActiveInstruments(ctx)
		if err != nil || len(active) != 5 {
			t.Fatalf("stablecoin instruments must remain exchange-active: %+v, %v", active, err)
		}
	})

	t.Run("price history is bounded by instruments, hourly interval and closed window", func(t *testing.T) {
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
		end := start.Add(168 * time.Hour)
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM binance_spot.candles WHERE open_time BETWEEN $1 AND $2`, start.Add(-time.Hour), end.Add(time.Hour)); err != nil {
				t.Errorf("clean price history fixture: %v", err)
			}
		})
		for _, instrument := range instruments {
			for _, hour := range []int{-1, 0, 168, 169} {
				open := start.Add(time.Duration(hour) * time.Hour)
				candle := market.Candle{InstrumentID: instrument.ID, Interval: "1h", OpenTime: open, CloseTime: open.Add(time.Hour - time.Millisecond), Open: 10, High: 12, Low: 9, Close: 10.12345678}
				if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle, candle}); err != nil {
					t.Fatal(err)
				}
				candle.Interval = "1d"
				candle.CloseTime = open.Add(24*time.Hour - time.Millisecond)
				if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle}); err != nil {
					t.Fatal(err)
				}
			}
		}
		prices, err := store.ListClosePrices(ctx, []int64{instruments[0].ID}, market.IntervalHour, start, end)
		if err != nil {
			t.Fatal(err)
		}
		if len(prices) != 2 || !prices[0].OpenTime.Equal(start) || !prices[1].OpenTime.Equal(end) || prices[0].Close != 10.12345678 || prices[1].InstrumentID != instruments[0].ID {
			t.Fatalf("wrong bounded prices: %+v", prices)
		}
		before := end.Add(time.Hour)
		page, err := store.ListCandlePage(ctx, instruments[0].ID, market.IntervalHour, &before, 2)
		if err != nil || !page.HasMore || len(page.Candles) != 2 || !page.Candles[0].OpenTime.Equal(start) || !page.Candles[1].OpenTime.Equal(end) {
			t.Fatalf("first candle page = %+v / %v", page, err)
		}
		before = page.Candles[0].OpenTime
		page, err = store.ListCandlePage(ctx, instruments[0].ID, market.IntervalHour, &before, 2)
		if err != nil || page.HasMore || len(page.Candles) != 1 || !page.Candles[0].OpenTime.Equal(start.Add(-time.Hour)) {
			t.Fatalf("older candle page = %+v / %v", page, err)
		}
		empty, err := store.ListClosePrices(ctx, nil, market.IntervalHour, start, end)
		if err != nil || len(empty) != 0 {
			t.Fatalf("empty instrument selection: %+v / %v", empty, err)
		}
	})

	t.Run("candle upsert is idempotent and numerics are checked", func(t *testing.T) {
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatalf("list active instruments: %v", err)
		}
		instrumentID := instruments[0].ID
		openTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
		candle := market.Candle{InstrumentID: instrumentID, Interval: "1d", OpenTime: openTime, CloseTime: openTime.Add(24*time.Hour - time.Millisecond), Open: 100.125, High: 110.5, Low: 90.25, Close: 105.75, Volume: 1234.5, QuoteAssetVolume: 130000.25, TradeCount: 42}
		if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle}); err != nil {
			t.Fatalf("first candle upsert: %v", err)
		}
		candle.Close = 106.25
		if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle}); err != nil {
			t.Fatalf("second candle upsert: %v", err)
		}
		batch, err := store.ListLatestCandles(ctx, []int64{instrumentID}, market.IntervalDay, 30)
		if err != nil {
			t.Fatalf("ListLatestCandles() error = %v", err)
		}
		if candles := batch[instrumentID]; len(candles) != 1 || candles[0].Close != 106.25 || candles[0].Open != 100.125 {
			t.Fatalf("candles = %#v, want one updated precision-preserving value", candles)
		}

		next := make([]market.Candle, 2)
		for i := range next {
			next[i] = candle
			next[i].OpenTime = openTime.AddDate(0, 0, i+1)
			next[i].CloseTime = next[i].OpenTime.Add(24*time.Hour - time.Millisecond)
			next[i].Close = float64(101 + i)
		}
		if _, err := store.UpsertCandlesWithChanges(ctx, next); err != nil {
			t.Fatalf("consecutive candle upsert: %v", err)
		}
		latest, err := store.ListLatestCandles(ctx, []int64{instrumentID}, market.IntervalDay, 2)
		if err != nil {
			t.Fatalf("ListLatestCandles(limit 2) error = %v", err)
		}
		if candles := latest[instrumentID]; len(candles) != 2 ||
			!candles[0].OpenTime.Equal(next[0].OpenTime) || !candles[1].OpenTime.Equal(next[1].OpenTime) ||
			candles[0].Close != 101 || candles[1].Close != 102 {
			t.Fatalf("latest candles = %#v, want the two newest in ascending open time", candles)
		}

	})

	t.Run("candle history summary reports bounds, gaps, empty gaps and coverage", func(t *testing.T) {
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		instrumentID := instruments[0].ID
		t.Cleanup(func() {
			for _, statement := range []string{
				`DELETE FROM binance_spot.candles WHERE instrument_id = $1 AND interval = '1w'`,
				`DELETE FROM binance_spot.empty_candle_gaps WHERE instrument_id = $1`,
				`DELETE FROM binance_spot.candle_history_coverage WHERE instrument_id = $1`,
			} {
				if _, err := db.Exec(ctx, statement, instrumentID); err != nil {
					t.Errorf("clean candle history fixture: %v", err)
				}
			}
		})
		week := func(index int) time.Time {
			return time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 7*index)
		}
		for _, index := range []int{0, 1, 3, 5, 6} {
			open := week(index)
			candle := market.Candle{InstrumentID: instrumentID, Interval: market.IntervalWeek, OpenTime: open, CloseTime: week(index + 1).Add(-time.Millisecond), Open: 1, High: 2, Low: 1, Close: 1}
			if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle}); err != nil {
				t.Fatal(err)
			}
		}
		retry := week(9)
		for _, gap := range []marketsync.HistoryGap{{From: week(2), To: week(3), RetryAfter: retry}, {From: week(4), To: week(6), RetryAfter: retry}} {
			if err := store.SaveEmptyCandleGap(ctx, instrumentID, market.IntervalWeek, gap); err != nil {
				t.Fatal(err)
			}
		}
		histories, err := store.SummarizeCandleHistory(ctx, []int64{instrumentID, instrumentID + 1000}, market.IntervalWeek, 10)
		if err != nil {
			t.Fatal(err)
		}
		// The second saved gap no longer matches the stored candles.
		want := marketsync.HistorySummary{Count: 5, Oldest: week(0), Latest: week(6), Gaps: []marketsync.HistoryGap{
			{From: week(2), To: week(3), RetryAfter: retry}, {From: week(4), To: week(5)},
		}}
		if len(histories) != 1 || !reflect.DeepEqual(histories[instrumentID], want) {
			t.Fatalf("summary = %+v, want %+v", histories, want)
		}
		histories, err = store.SummarizeCandleHistory(ctx, []int64{instrumentID}, market.IntervalWeek, 3)
		want = marketsync.HistorySummary{Count: 3, Oldest: week(3), Latest: week(6), Gaps: []marketsync.HistoryGap{{From: week(4), To: week(5)}}}
		if err != nil || !reflect.DeepEqual(histories[instrumentID], want) {
			t.Fatalf("bounded summary = %+v / %v, want %+v", histories, err, want)
		}

		coverage := market.HistoryCoverage{InstrumentID: instrumentID, Interval: market.IntervalWeek, VerifiedOldestOpenTime: week(0), TargetDepth: 2000, PolicyVersion: 1, RetryAfter: retry}
		if err := store.SaveCandleHistoryCoverage(ctx, coverage); err != nil {
			t.Fatal(err)
		}
		coverages, err := store.ListCandleHistoryCoverage(ctx, []int64{instrumentID, instrumentID + 1000}, market.IntervalWeek)
		if err != nil || len(coverages) != 1 || coverages[instrumentID] != coverage {
			t.Fatalf("coverage = %+v / %v, want %+v", coverages, err, coverage)
		}
	})

	t.Run("sync state round trips independently of the latest outcome", func(t *testing.T) {
		started := time.Date(2026, time.August, 4, 1, 2, 3, 0, time.UTC)
		succeeded := started.Add(time.Minute)
		closed := time.Date(2026, time.August, 3, 0, 0, 0, 0, time.UTC)
		profile := market.SyncProfile{Exchange: "binance", Market: "spot", QuoteAsset: "USDT", Interval: "1d", TimeZone: "UTC"}
		neverRun, err := store.GetSyncState(ctx, profile)
		if err != nil || neverRun.Status != market.SyncStatusNeverRun {
			t.Fatalf("initial sync state = %#v, error = %v", neverRun, err)
		}
		state := market.SyncState{Profile: profile, LastStartedAt: &started, LastSucceededAt: &succeeded, LastClosedOpenTime: &closed, Status: market.SyncStatusSucceeded}
		if err := store.SaveSyncState(ctx, state); err != nil {
			t.Fatalf("SaveSyncState() error = %v", err)
		}
		got, err := store.GetSyncState(ctx, profile)
		if err != nil {
			t.Fatalf("GetSyncState() error = %v", err)
		}
		if got.Status != market.SyncStatusSucceeded || got.LastSucceededAt == nil || !got.LastSucceededAt.Equal(succeeded) {
			t.Fatalf("sync state = %#v", got)
		}
		// Readiness requires all four independently synchronized datasets. A
		// partial set of successful profiles must not make the market ready.
		if _, err := db.Exec(ctx, `DELETE FROM binance_spot.sync_state WHERE profile_key = $1`, market.SyncProfile{Exchange: "binance", Market: "spot", QuoteAsset: "USDT", Interval: "1h", TimeZone: "UTC"}.Key()); err != nil {
			t.Fatalf("clear hourly state: %v", err)
		}
		if store.SuccessfulMarketSyncExists(ctx) {
			t.Fatal("SuccessfulMarketSyncExists() = true after only a daily sync")
		}
		hourly := market.SyncProfile{Exchange: "binance", Market: "spot", QuoteAsset: "USDT", Interval: "1h", TimeZone: "UTC"}
		if err := store.SaveSyncState(ctx, market.SyncState{Profile: hourly, LastSucceededAt: &succeeded, Status: market.SyncStatusSucceeded}); err != nil {
			t.Fatalf("save hourly success: %v", err)
		}
		if store.SuccessfulMarketSyncExists(ctx) {
			t.Fatal("SuccessfulMarketSyncExists() = true after only two profile syncs")
		}
		weekly := market.SyncProfile{Exchange: "binance", Market: "spot", QuoteAsset: "USDT", Interval: "1w", TimeZone: "UTC"}
		if err := store.SaveSyncState(ctx, market.SyncState{Profile: weekly, LastSucceededAt: &succeeded, Status: market.SyncStatusSucceeded}); err != nil {
			t.Fatalf("save weekly success: %v", err)
		}
		if store.SuccessfulMarketSyncExists(ctx) {
			t.Fatal("SuccessfulMarketSyncExists() = true after only three profile syncs")
		}
		monthly := market.SyncProfile{Exchange: "binance", Market: "spot", QuoteAsset: "USDT", Interval: "1M", TimeZone: "UTC"}
		if err := store.SaveSyncState(ctx, market.SyncState{Profile: monthly, LastSucceededAt: &succeeded, Status: market.SyncStatusSucceeded}); err != nil {
			t.Fatalf("save monthly success: %v", err)
		}
		if !store.SuccessfulMarketSyncExists(ctx) {
			t.Fatal("SuccessfulMarketSyncExists() = false after all four profile syncs succeeded")
		}
		failureMessage := "temporary exchange failure"
		state.Status = market.SyncStatusFailed
		state.ErrorMessage = failureMessage
		state.LastStartedAt = timePointer(started.Add(time.Hour))
		state.LastSucceededAt = nil
		state.LastClosedOpenTime = nil
		if err := store.SaveSyncState(ctx, state); err != nil {
			t.Fatalf("save later failed sync: %v", err)
		}
		if !store.SuccessfulMarketSyncExists(ctx) {
			t.Fatal("a later failure hid the previously successful dataset")
		}
		got, err = store.GetSyncState(ctx, profile)
		if err != nil || got.LastSucceededAt == nil || !got.LastSucceededAt.Equal(succeeded) || got.LastClosedOpenTime == nil || !got.LastClosedOpenTime.Equal(closed) {
			t.Fatalf("later failure discarded successful progress: state = %#v, error = %v", got, err)
		}
	})

	t.Run("scanner indicators keep their periods and reject duplicate selections", func(t *testing.T) {
		rsi := indicator.Selection{Type: "rsi", Parameters: indicator.Parameters{"period": 11}}
		id, err := store.CreateScannerIndicator(ctx, scannerindicator.Indicator{Selection: rsi, Periods: []scannerindicator.Period{
			{Interval: market.IntervalHour, ShowInTable: true}, {Interval: market.IntervalDay, ShowInChart: true},
		}})
		if err != nil {
			t.Fatalf("create indicator: %v", err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.scanner_indicators WHERE id = $1`, id); err != nil {
				t.Errorf("clean indicator fixture: %v", err)
			}
		})
		if _, err := store.CreateScannerIndicator(ctx, scannerindicator.Indicator{Selection: rsi}); !errors.Is(err, scannerindicator.ErrConflict) {
			t.Fatalf("duplicate selection error = %v, want ErrConflict", err)
		}
		periods := func() []scannerindicator.Period {
			items, err := store.ListScannerIndicators(ctx)
			if err != nil {
				t.Fatal(err)
			}
			index := slices.IndexFunc(items, func(item scannerindicator.Indicator) bool { return item.ID == id })
			if index < 0 {
				t.Fatal("created indicator not listed")
			}
			return items[index].Periods
		}
		if got := periods(); len(got) != 2 {
			t.Fatalf("periods = %+v, want both", got)
		}
		weekly := []scannerindicator.Period{{Interval: market.IntervalWeek, ShowInChart: true}}
		if err := store.UpdateScannerIndicator(ctx, scannerindicator.Indicator{ID: id, Selection: rsi, Periods: weekly}); err != nil {
			t.Fatalf("update indicator: %v", err)
		}
		if got := periods(); !reflect.DeepEqual(got, weekly) {
			t.Fatalf("periods after update = %+v, want %+v", got, weekly)
		}
	})

	t.Run("candle pruning keeps more of favorites and coins of strategies", func(t *testing.T) {
		active, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		symbols := []string{"PLAINUSDT", "SHORTUSDT", "FAVORITEUSDT", "STRATEGYUSDT"}
		listed := slices.Clone(active)
		for _, symbol := range symbols {
			listed = append(listed, market.Instrument{Symbol: symbol, BaseAsset: strings.TrimSuffix(symbol, "USDT"), QuoteAsset: "USDT", Status: "TRADING", Active: true})
		}
		if err := store.ApplyInstrumentSnapshot(ctx, listed); err != nil {
			t.Fatal(err)
		}
		owner, err := store.FindByTelegramID(ctx, 202)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, cleanup := range []string{
				`DELETE FROM app.strategies WHERE name = 'Pruning'`,
				`DELETE FROM app.favorites WHERE instrument_id IN (SELECT id FROM binance_spot.instruments WHERE symbol = 'FAVORITEUSDT')`,
				`DELETE FROM binance_spot.candles WHERE interval = '1M'`,
				`DELETE FROM binance_spot.instruments WHERE symbol IN ('PLAINUSDT', 'SHORTUSDT', 'FAVORITEUSDT', 'STRATEGYUSDT')`,
			} {
				if _, err := db.Exec(ctx, cleanup); err != nil {
					t.Errorf("clean pruning fixtures: %v", err)
				}
			}
		})
		if _, err := store.AddFavorite(ctx, owner.ID, "FAVORITEUSDT"); err != nil {
			t.Fatal(err)
		}
		// A created strategy is disabled.
		if _, err := store.CreateStrategy(ctx, strategy.Strategy{Name: "Pruning", Direction: strategy.DirectionLong, Expression: `close("1h") > 1`, Coins: []string{"STRATEGYUSDT"}, CoinSource: strategy.CoinsSelected}); err != nil {
			t.Fatal(err)
		}
		month := func(index int) time.Time {
			return time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, index, 0)
		}
		const stored = 6
		ids := make([]int64, len(symbols))
		for i, symbol := range symbols {
			instrument, err := store.GetActiveInstrumentBySymbol(ctx, symbol)
			if err != nil {
				t.Fatal(err)
			}
			ids[i] = instrument.ID
			first := 0
			if symbol == "SHORTUSDT" {
				first = stored - 2
			}
			for index := first; index < stored; index++ {
				candle := market.Candle{InstrumentID: instrument.ID, Interval: market.IntervalMonth, OpenTime: month(index), CloseTime: month(index + 1).Add(-time.Millisecond), Open: 1, High: 1, Low: 1, Close: 1}
				if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{candle}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := store.PruneCandles(ctx, market.IntervalMonth, 3, 5); err != nil {
			t.Fatal(err)
		}
		kept, err := store.ListLatestCandles(ctx, ids, market.IntervalMonth, stored)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []int{3, 2, 5, 5} {
			if candles := kept[ids[i]]; len(candles) != want || !candles[0].OpenTime.Equal(month(stored-want)) {
				t.Errorf("%s keeps %+v; want the %d newest", symbols[i], candles, want)
			}
		}
		var otherIntervals int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM binance_spot.candles WHERE interval <> '1M'`).Scan(&otherIntervals); err != nil || otherIntervals == 0 {
			t.Fatalf("other intervals = %d, %v; pruning must not touch them", otherIntervals, err)
		}
	})

	t.Run("delisted instruments are deleted after the grace period unless favorited", func(t *testing.T) {
		active, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		listed := make([]market.Instrument, len(active))
		for i, instrument := range active {
			listed[i] = market.Instrument{Symbol: instrument.Symbol, BaseAsset: instrument.BaseAsset, QuoteAsset: instrument.QuoteAsset, Status: "TRADING", Active: true}
		}
		delisted := market.Instrument{Symbol: "GONEUSDT", BaseAsset: "GONE", QuoteAsset: "USDT", Status: "TRADING", Active: true}
		kept := market.Instrument{Symbol: "KEPTUSDT", BaseAsset: "KEPT", QuoteAsset: "USDT", Status: "TRADING", Active: true}
		if err := store.ApplyInstrumentSnapshot(ctx, append(slices.Clone(listed), delisted, kept)); err != nil {
			t.Fatal(err)
		}
		owner, err := store.FindByTelegramID(ctx, 202)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.favorites WHERE user_id = $1`, owner.ID); err != nil {
				t.Errorf("clean favorite fixture: %v", err)
			}
			if _, err := db.Exec(ctx, `DELETE FROM binance_spot.instruments WHERE symbol IN ('GONEUSDT', 'KEPTUSDT')`); err != nil {
				t.Errorf("clean delisted instrument fixtures: %v", err)
			}
		})
		if _, err := store.AddFavorite(ctx, owner.ID, kept.Symbol); err != nil {
			t.Fatal(err)
		}
		var goneID int64
		if err := db.QueryRow(ctx, `SELECT id FROM binance_spot.instruments WHERE symbol = 'GONEUSDT'`).Scan(&goneID); err != nil {
			t.Fatal(err)
		}
		open := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
		if _, err := store.UpsertCandlesWithChanges(ctx, []market.Candle{{InstrumentID: goneID, Interval: market.IntervalDay, OpenTime: open, CloseTime: open.Add(24*time.Hour - time.Millisecond), Open: 1, High: 1, Low: 1, Close: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveDrawing(ctx, owner.ID, delisted.Symbol, segment()); err != nil {
			t.Fatal(err)
		}
		if err := store.ApplyInstrumentSnapshot(ctx, listed); err != nil {
			t.Fatal(err)
		}
		if symbols, err := store.DeleteDelistedInstruments(ctx, time.Now().Add(-time.Hour)); err != nil || len(symbols) != 0 {
			t.Fatalf("deletion within the grace period = %v, %v", symbols, err)
		}
		symbols, err := store.DeleteDelistedInstruments(ctx, time.Now().Add(time.Minute))
		if err != nil || !reflect.DeepEqual(symbols, []string{"GONEUSDT"}) {
			t.Fatalf("deletion after the grace period = %v, %v; want only GONEUSDT", symbols, err)
		}
		var remaining, candles, drawn int
		if err := db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE symbol = 'KEPTUSDT'), (SELECT count(*) FROM binance_spot.candles WHERE instrument_id = $1), (SELECT count(*) FROM app.chart_drawings WHERE instrument_id = $1) FROM binance_spot.instruments`, goneID).Scan(&remaining, &candles, &drawn); err != nil || remaining != 1 || candles != 0 || drawn != 0 {
			t.Fatalf("favorited instrument kept = %d, candles of the deleted one = %d, its drawings = %d, %v", remaining, candles, drawn, err)
		}
	})

	t.Run("strategy states are saved only for the current announced revision and later candles", func(t *testing.T) {
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		instrument := instruments[0]
		id, err := store.CreateStrategy(ctx, strategy.Strategy{Name: "States", Direction: strategy.DirectionLong, Expression: `close("1h") > 1`, Coins: []string{instrument.Symbol}, CoinSource: strategy.CoinsSelected})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.strategies WHERE id = $1`, id); err != nil {
				t.Errorf("clean strategy fixture: %v", err)
			}
		})
		revision, err := store.SetStrategyEnabled(ctx, id, true)
		if err != nil {
			t.Fatal(err)
		}
		at := func(hour int) map[int64]strategy.TradeState {
			return map[int64]strategy.TradeState{instrument.ID: {OpenTime: time.Date(2026, time.May, 1, hour, 0, 0, 0, time.UTC), Entry: true}}
		}
		message := func(text string) []outbox.Message { return []outbox.Message{{TelegramID: 700, Text: text}} }
		announce := func(stored []int64) []outbox.Message {
			if len(stored) == 0 {
				return nil
			}
			return append(message("saved 1"), message("saved 2")...)
		}
		if saved, err := store.SaveStrategyStates(ctx, id, revision, at(1), announce); err != nil || len(saved) != 0 {
			t.Fatalf("save while the baseline is pending = %v, %v", saved, err)
		}
		if replaced, err := store.ReplaceStrategyStates(ctx, id, revision, at(1), message("baseline")); err != nil || !replaced {
			t.Fatalf("ReplaceStrategyStates() = %t, %v", replaced, err)
		}
		if saved, err := store.SaveStrategyStates(ctx, id, revision-1, at(2), announce); err != nil || len(saved) != 0 {
			t.Fatalf("save of a stale revision = %v, %v", saved, err)
		}
		if saved, err := store.SaveStrategyStates(ctx, id, revision, at(3), announce); err != nil || !reflect.DeepEqual(saved, []int64{instrument.ID}) {
			t.Fatalf("save of a later candle = %v, %v", saved, err)
		}
		if saved, err := store.SaveStrategyStates(ctx, id, revision, at(2), announce); err != nil || len(saved) != 0 {
			t.Fatalf("save of an earlier candle = %v, %v", saved, err)
		}
		states, err := store.ListStrategyStates(ctx)
		if err != nil || !states[id][instrument.ID].OpenTime.Equal(at(3)[instrument.ID].OpenTime) {
			t.Fatalf("stored states = %+v, %v; want the later candle", states[id], err)
		}
		if _, disabled, err := store.DisableStrategyAtRevision(ctx, id, revision-1, message("stale")); err != nil || disabled {
			t.Fatalf("disable at a stale revision = %t, %v", disabled, err)
		}
		if _, disabled, err := store.DisableStrategyAtRevision(ctx, id, revision, message("disabled")); err != nil || !disabled {
			t.Fatalf("DisableStrategyAtRevision() = %t, %v", disabled, err)
		}
		// Only the stored changes have messages, in their order.
		if got, want := takeMessages(t, store, 700), []string{"baseline", "saved 1", "saved 2", "disabled"}; !slices.Equal(got, want) {
			t.Fatalf("stored messages = %q, want %q", got, want)
		}
	})

	t.Run("a fired alert is deleted together with storing its message", func(t *testing.T) {
		owner, err := store.FindByTelegramID(ctx, 202)
		if err != nil {
			t.Fatal(err)
		}
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		symbol := instruments[0].Symbol
		alert, _, err := store.CreateAlert(ctx, owner.ID, symbol, "123")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(ctx, `DELETE FROM app.favorites WHERE user_id = $1`, owner.ID); err != nil {
				t.Errorf("clean favorite fixture: %v", err)
			}
		})
		fired := outbox.Message{TelegramID: owner.TelegramID, Text: "fired"}
		if err := store.FireAlert(ctx, alert.ID, alert.Version+1, outbox.Message{TelegramID: owner.TelegramID, Text: "another version"}); err != nil {
			t.Fatal(err)
		}
		// PostgreSQL text holds no NUL, so storing this message fails.
		if err := store.FireAlert(ctx, alert.ID, alert.Version, outbox.Message{TelegramID: owner.TelegramID, Text: "\x00"}); err == nil {
			t.Fatal("fired with a message that cannot be stored")
		}
		if items, err := store.ListAlerts(ctx, owner.ID, symbol); err != nil || len(items) != 1 {
			t.Fatalf("alerts after a fire of another version and a failed one = %+v, %v; want the alert kept", items, err)
		}
		if err := store.FireAlert(ctx, alert.ID, alert.Version, fired); err != nil {
			t.Fatal(err)
		}
		if items, err := store.ListAlerts(ctx, owner.ID, symbol); err != nil || len(items) != 0 {
			t.Fatalf("alerts after the fire = %+v, %v", items, err)
		}
		if got := takeMessages(t, store, owner.TelegramID); !slices.Equal(got, []string{"fired"}) {
			t.Fatalf("stored messages = %q, want one", got)
		}
	})

	// Runs last: it migrates the schema down and up again.
	t.Run("strategy UUID migration round trip keeps strategies and their rows", func(t *testing.T) {
		if _, err := store.CreateScannerIndicator(ctx, scannerindicator.Indicator{Selection: indicator.Selection{Type: "rsi", Parameters: indicator.Parameters{"period": 21}}, Periods: []scannerindicator.Period{
			{Interval: market.IntervalHour, ShowInTable: true}, {Interval: market.IntervalDay, ShowInChart: true},
		}}); err != nil {
			t.Fatal(err)
		}
		instruments, err := store.ListActiveInstruments(ctx)
		if err != nil || len(instruments) < 2 {
			t.Fatalf("list active instruments = %v, %v", instruments, err)
		}
		id, err := store.CreateStrategy(ctx, strategy.Strategy{Name: "Round trip", Direction: strategy.DirectionLong, Expression: `rsi("1d", 21) > 1`,
			Coins: []string{instruments[0].Symbol, instruments[1].Symbol}, CoinSource: strategy.CoinsSelected})
		if err != nil {
			t.Fatal(err)
		}
		revision, err := store.SetStrategyEnabled(ctx, id, true)
		if err != nil {
			t.Fatal(err)
		}
		open := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)
		if replaced, err := store.ReplaceStrategyStates(ctx, id, revision, map[int64]strategy.TradeState{instruments[0].ID: {OpenTime: open}}, nil); err != nil || !replaced {
			t.Fatalf("ReplaceStrategyStates() = %t, %v", replaced, err)
		}
		// Each row is identified by the strategy name, since the round trip
		// gives the strategies new ids.
		const snapshot = `SELECT
			(SELECT string_agg(name || ':' || enabled || ':' || revision, ',' ORDER BY name) FROM app.strategies),
			(SELECT string_agg(s.name || ':' || c.instrument_id, ',' ORDER BY s.name, c.instrument_id) FROM app.strategy_coins c JOIN app.strategies s ON s.id = c.strategy_id),
			(SELECT string_agg(s.name || ':' || c.instrument_id || ':' || c.open_time, ',' ORDER BY s.name, c.instrument_id) FROM app.strategy_states c JOIN app.strategies s ON s.id = c.strategy_id)`
		read := func(stage string) [3]string {
			var rows [3]*string
			if err := db.QueryRow(ctx, snapshot+` -- `+stage).Scan(&rows[0], &rows[1], &rows[2]); err != nil {
				t.Fatalf("read strategies %s: %v", stage, err)
			}
			var values [3]string
			for i, row := range rows {
				if row != nil {
					values[i] = *row
				}
			}
			return values
		}
		before := read("before")
		if before[1] == "" || before[2] == "" {
			t.Fatalf("fixture has no child rows: %v", before)
		}
		// Each period of an indicator is a row of its own before migration
		// 35, which merges them back.
		const periods = `SELECT string_agg(i.indicator_type || i.parameters::TEXT || ':' || p.interval || ':' || p.show_in_table || ':' || p.show_in_chart, ',' ORDER BY p.interval)
			FROM app.scanner_indicators i JOIN app.scanner_indicator_intervals p ON p.indicator_id = i.id`
		var periodsBefore, periodsAfter, rowsDown string
		if err := db.QueryRow(ctx, periods).Scan(&periodsBefore); err != nil {
			t.Fatal(err)
		}
		version := func() int {
			var current int
			if err := db.QueryRow(ctx, `SELECT version FROM public.crypto_scanner_schema_versions`).Scan(&current); err != nil {
				t.Fatal(err)
			}
			return current
		}
		for version() >= 33 {
			if err := postgres.Migrate(ctx, databaseURL, postgres.DirectionDown); err != nil {
				t.Fatalf("migrate down: %v", err)
			}
		}
		if down := read("down"); down != before {
			t.Fatalf("strategies after migrating down = %v, want %v", down, before)
		}
		if err := db.QueryRow(ctx, `SELECT string_agg(indicator_type || parameters::TEXT || ':' || interval || ':' || show_in_table || ':' || show_in_chart, ',' ORDER BY interval) FROM app.scanner_indicators`).Scan(&rowsDown); err != nil || rowsDown != periodsBefore {
			t.Fatalf("indicator rows after migrating down = %q, %v; want %q", rowsDown, err, periodsBefore)
		}
		if err := postgres.Migrate(ctx, databaseURL, postgres.DirectionUp); err != nil {
			t.Fatalf("migrate up: %v", err)
		}
		if up := read("up"); up != before {
			t.Fatalf("strategies after migrating up again = %v, want %v", up, before)
		}
		if err := db.QueryRow(ctx, periods).Scan(&periodsAfter); err != nil || periodsAfter != periodsBefore {
			t.Fatalf("indicator periods after migrating up again = %q, %v; want %q", periodsAfter, err, periodsBefore)
		}
		var uuidIDs bool
		if err := db.QueryRow(ctx, `SELECT bool_and(pg_typeof(id) = 'uuid'::regtype) FROM app.strategies`).Scan(&uuidIDs); err != nil || !uuidIDs {
			t.Fatalf("strategy ids are UUIDs again = %t, %v", uuidIDs, err)
		}
	})
}

// takeMessages deletes the stored messages to telegramID, as delivery does,
// and returns their texts.
func takeMessages(t *testing.T, store *postgres.Store, telegramID int64) []string {
	t.Helper()
	if recipients, err := store.ListMessageRecipients(t.Context()); err != nil || !slices.Equal(recipients, []int64{telegramID}) {
		t.Fatalf("ListMessageRecipients() = %v, %v; want only %d", recipients, err, telegramID)
	}
	var texts []string
	for {
		message, found, err := store.NextMessage(t.Context(), telegramID)
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			return texts
		}
		if message.TelegramID != telegramID || time.Since(message.CreatedAt).Abs() > time.Hour {
			t.Fatalf("NextMessage() = %+v", message)
		}
		texts = append(texts, message.Text)
		if err := store.DeleteMessage(t.Context(), message.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func timePointer(value time.Time) *time.Time { return &value }

// segment is a new drawing with an id of its own.
func segment() drawings.Drawing {
	start := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	return drawings.Drawing{
		ID: uuid.New(), Kind: drawings.Segment, Color: drawings.Blue, Width: 2,
		Points:    []drawings.Point{{Time: start, Price: 0.1}, {Time: start.Add(time.Hour), Price: -2.5e-7}},
		Intervals: market.CandleIntervals(),
		Extended:  true,
	}
}

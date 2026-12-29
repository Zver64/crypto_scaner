package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeTarget(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{"1": "1", "1.0": "1", "0.0100": "0.01", "999.12000": "999.12", strings.Repeat("9", 20): strings.Repeat("9", 20)} {
		input, want := input, want
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeTarget(input)
			if err != nil || got != want {
				t.Fatalf("NormalizeTarget(%q)=(%q,%v), want %q", input, got, err, want)
			}
		})
	}
	for _, input := range []string{"0", "0.0", "-1", "+1", "1e3", "01", ".1", "1.", strings.Repeat("9", 21), strings.Repeat("9", 20) + "." + strings.Repeat("1", 19), strings.Repeat("9", 38) + ".1", strings.Repeat("9", 39)} {
		input := input
		t.Run("invalid_"+input, func(t *testing.T) {
			t.Parallel()
			if _, err := NormalizeTarget(input); !errors.Is(err, ErrInvalidTarget) {
				t.Fatalf("NormalizeTarget(%q) error=%v", input, err)
			}
		})
	}
}

func TestCompareUsesExactDecimals(t *testing.T) {
	t.Parallel()
	cmp, err := Compare("9007199254740993", "9007199254740992")
	if err != nil || cmp <= 0 {
		t.Fatalf("Compare()=(%d,%v)", cmp, err)
	}
	cmp, err = Compare("1.0", "1.00")
	if err != nil || cmp != 0 {
		t.Fatalf("equal Compare()=(%d,%v)", cmp, err)
	}
}

// A change that was committed although its answer was lost is watched too: the
// monitor reloads the alerts, and the favorite it may have added is reread.
func TestLostAnswersReloadTheMonitor(t *testing.T) {
	t.Parallel()
	live := &liveIndexFake{}
	service, err := New(lostAnswerStore{}, live)
	if err != nil {
		t.Fatal(err)
	}
	var favoritesOf []int64
	service.OnFavoritesChanged(func(userID int64) { favoritesOf = append(favoritesOf, userID) })
	if _, err := service.Create(t.Context(), 7, "BTCUSDT", "100"); err == nil || live.reloads != 1 || len(favoritesOf) != 1 || favoritesOf[0] != 7 {
		t.Fatalf("Create() = %v with %d reloads and favorites of %v reread", err, live.reloads, favoritesOf)
	}
	if _, err := service.Update(t.Context(), 7, 1, "100"); err == nil || live.reloads != 2 {
		t.Fatalf("Update() = %v with %d reloads, want 2", err, live.reloads)
	}
}

type lostAnswerStore struct{ CRUDStore }

func (lostAnswerStore) CreateAlert(context.Context, int64, string, string) (Alert, bool, error) {
	return Alert{}, false, errors.New("connection lost")
}
func (lostAnswerStore) UpdateAlert(context.Context, int64, int64, string) (Alert, error) {
	return Alert{}, errors.New("connection lost")
}

type liveIndexFake struct {
	LiveIndex
	reloads int
}

func (live *liveIndexFake) Changed() { live.reloads++ }

package strategy

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/strategy/language"
)

func validationTestService(t *testing.T) *Service {
	t.Helper()
	registry := testRegistry(t)
	indicators := testScannerIndicators(t, registry)
	service, err := NewService(newBacktestStore(market.IntervalHour, nil), indicators, registry, testDrawers(t, registry), noTracker{}, slog.New(slog.DiscardHandler), 0)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

// An indicator call the indicator service cannot describe, such as one past
// the chart limit, is a problem of the expression, not a failed validation.
func TestValidateListsProblemsOfIndicatorsItCannotDescribe(t *testing.T) {
	service := validationTestService(t)
	validation, err := service.Validate(context.Background(), `t3("1h", 1000) > 1 && rsi("1h") > 1`, language.EntryRule)
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if len(validation.Problems) == 0 || len(validation.Indicators) != 1 || validation.Indicators[0].Selection.Type != "rsi" {
		t.Fatalf("Validate() = %+v, want problems and only rsi described", validation)
	}
}

// Expressions that do not compile make an invalid strategy that lists the
// problems of every rule, those of other rules than the entry rule naming
// their rule.
func TestInvalidExpressionsAreInvalidStrategies(t *testing.T) {
	service := validationTestService(t)
	_, err := service.compileEntry(Strategy{Expression: `bar > 1`, ExitExpression: "foo > 1", StopLossExpression: `close("1h")`})
	var invalid *InvalidError
	if !errors.Is(err, ErrInvalidArgument) || !errors.As(err, &invalid) || len(invalid.Problems) != 2 ||
		!strings.HasPrefix(invalid.Problems[0], "unknown name bar") || !strings.HasPrefix(invalid.Problems[1], "exit rule: unknown name foo") {
		t.Fatalf("compileEntry() error = %v, want the problems of the entry and the exit rule", err)
	}
}

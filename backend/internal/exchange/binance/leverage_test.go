package binance

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"crypto-scanner/internal/market/gridlimits"
	"crypto-scanner/internal/platform/logging"
)

var testCredentials = Credentials{APIKey: "test-key", APISecret: "test-secret"}

func TestLeverageBracketsReadTheFirstBracketOfEveryContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if request.Header.Get("X-MBX-APIKEY") != testCredentials.APIKey || query.Get("signature") == "" || query.Get("timestamp") == "" {
			http.Error(writer, `{"code":-2014,"msg":"API-key format invalid."}`, http.StatusUnauthorized)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		payload := map[string]string{
			"/fapi/v1/leverageBracket": `[
				{"symbol":"BTCUSDT","brackets":[
					{"bracket":2,"initialLeverage":100,"notionalCap":800000,"notionalFloor":300000,"maintMarginRatio":0.005,"cum":300.0},
					{"bracket":1,"initialLeverage":150,"notionalCap":300000,"notionalFloor":0,"maintMarginRatio":0.004,"cum":0.0}]},
				{"symbol":"WLFIUSDT","notionalCoef":1.5,"brackets":[
					{"bracket":1,"initialLeverage":10,"notionalCap":5000,"notionalFloor":0,"maintMarginRatio":0.05,"cum":0.0}]}]`,
			"/dapi/v2/leverageBracket": `[{"symbol":"BTCUSD_PERP","brackets":[
				{"bracket":1,"initialLeverage":125,"qtyCap":5,"qtyFloor":0,"maintMarginRatio":0.004,"cum":0.0},
				{"bracket":2,"initialLeverage":100,"qtyCap":10,"qtyFloor":5,"maintMarginRatio":0.005,"cum":0.005}]}]`,
		}[request.URL.Path]
		_, _ = writer.Write([]byte(payload))
	}))
	defer server.Close()

	usdm, err := newUsdM(slog.New(slog.DiscardHandler), server.URL, testCredentials).LeverageBrackets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]gridlimits.LeverageBracket{
		"BTCUSDT":  {MaintenanceMarginRate: 0.004, MaxLeverage: 150},
		"WLFIUSDT": {MaintenanceMarginRate: 0.05, MaxLeverage: 10},
	}); !maps.Equal(usdm, want) {
		t.Fatalf("USD-M brackets = %+v, want %+v", usdm, want)
	}
	coinm, err := newCoinM(slog.New(slog.DiscardHandler), server.URL, testCredentials).LeverageBrackets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]gridlimits.LeverageBracket{"BTCUSD_PERP": {MaintenanceMarginRate: 0.004, MaxLeverage: 125}}); !maps.Equal(coinm, want) {
		t.Fatalf("COIN-M brackets = %+v, want %+v", coinm, want)
	}
}

func TestLeverageBracketErrorsHideCredentialsAndSignature(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	usdM, coinM := newUsdM(slog.New(slog.DiscardHandler), server.URL, testCredentials), newCoinM(slog.New(slog.DiscardHandler), server.URL, testCredentials)
	usdM.signed.RestApi.GetConfig().Retries = 0
	coinM.signed.RestApi.GetConfig().Retries = 0

	for name, read := range map[string]func(context.Context) (map[string]gridlimits.LeverageBracket, error){
		"USD-M": usdM.LeverageBrackets, "COIN-M": coinM.LeverageBrackets,
	} {
		_, err := read(context.Background())
		if err == nil || !strings.Contains(err.Error(), "leverageBracket") {
			t.Fatalf("%s error = %v, want a network error quoting the URL", name, err)
		}
		message := err.Error()
		if strings.Contains(message, testCredentials.APIKey) || strings.Contains(message, testCredentials.APISecret) ||
			regexp.MustCompile(`[0-9a-f]{64}`).MatchString(message) {
			t.Errorf("%s error leaks credentials or the signature: %s", name, message)
		}
	}
}

// leverageReaders reads the brackets of both futures markets from a server
// that answers every request with body.
func leverageReaders(t *testing.T, logger *slog.Logger, body string) map[string]func(context.Context) (map[string]gridlimits.LeverageBracket, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return map[string]func(context.Context) (map[string]gridlimits.LeverageBracket, error){
		"USD-M":  newUsdM(logger, server.URL, testCredentials).LeverageBrackets,
		"COIN-M": newCoinM(logger, server.URL, testCredentials).LeverageBrackets,
	}
}

func TestLeverageBracketsRejectAnAnswerWithoutValidContracts(t *testing.T) {
	for name, body := range map[string]string{
		"empty body":       ``,
		"empty list":       `[]`,
		"no first bracket": `[{"symbol":"A","brackets":[]}]`,
	} {
		for marketName, read := range leverageReaders(t, slog.New(slog.DiscardHandler), body) {
			if brackets, err := read(context.Background()); err == nil {
				t.Errorf("%s of %s = %v without an error", name, marketName, brackets)
			}
		}
	}
}

func TestLeverageBracketsSkipInvalidContractsAndLogThemOnce(t *testing.T) {
	var output bytes.Buffer
	for name, read := range leverageReaders(t, logging.New(&output, "info", logging.Options{}), `[
		{"symbol":"NOTIERS","brackets":[]},
		{"symbol":"SECONDONLY","brackets":[{"bracket":2,"initialLeverage":10,"maintMarginRatio":0.05}]},
		{"symbol":"NORATE","brackets":[{"bracket":1,"initialLeverage":10}]},
		{"symbol":"NOLEVERAGE","brackets":[{"bracket":1,"maintMarginRatio":0.05}]},
		{"symbol":"GOOD","brackets":[{"bracket":1,"initialLeverage":10,"maintMarginRatio":0.05}]}]`) {
		output.Reset()
		got, err := read(context.Background())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if want := (map[string]gridlimits.LeverageBracket{"GOOD": {MaintenanceMarginRate: 0.05, MaxLeverage: 10}}); !maps.Equal(got, want) {
			t.Errorf("%s brackets = %+v, want %+v", name, got, want)
		}
		logged := output.String()
		if strings.Count(logged, "\n") != 1 {
			t.Errorf("%s logged %q, want one record", name, logged)
		}
		for _, symbol := range []string{"NOTIERS", "SECONDONLY", "NORATE", "NOLEVERAGE"} {
			if !strings.Contains(logged, symbol) {
				t.Errorf("%s logged %q without %s", name, logged, symbol)
			}
		}
	}
}

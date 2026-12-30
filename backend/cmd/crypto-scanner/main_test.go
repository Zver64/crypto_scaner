package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"crypto-scanner/internal/platform/config"
	"crypto-scanner/internal/platform/logging"
)

func TestLogsHideConfiguredSecrets(t *testing.T) {
	cfg := config.ServerConfig{
		DatabaseURL: "postgres://scanner:pass%2Fword@db/scanner", TelegramBotToken: "bot-value",
		TelegramOIDCClientSecret: "oidc-value", CoinGeckoDemoAPIKey: "coingecko-value",
		BinanceAPIKey: "binance-key-value", BinanceAPISecret: "binance-secret-value",
	}
	for _, secret := range []string{cfg.DatabaseURL, "pass/word", "pass%2Fword", cfg.TelegramBotToken, cfg.TelegramOIDCClientSecret, cfg.CoinGeckoDemoAPIKey, cfg.BinanceAPIKey, cfg.BinanceAPISecret} {
		var output bytes.Buffer
		logging.New(&output, "info", logging.Options{}, logSecrets(cfg)...).Error("request failed", "error", errors.New("rejected "+secret))
		if strings.Contains(output.String(), secret) {
			t.Errorf("logged %q", output.String())
		}
	}
}

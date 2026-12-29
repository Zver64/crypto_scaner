package alerts

import (
	"html"
	"strings"

	"crypto-scanner/internal/telegramhtml"
)

// messageText names the symbol, the price that hit the alert, and its target,
// in Telegram HTML.
func messageText(coins telegramhtml.Coins, alert Alert, price string) string {
	return telegramhtml.Title("🔔 "+alert.Symbol+" · price alert") + "\n" +
		coins.Symbol(alert.Symbol) + " " + html.EscapeString(trimDecimal(price)) + " · target " + html.EscapeString(alert.Target)
}

// trimDecimal drops the trailing zeros Binance pads prices with, such as
// 65012.30000000 to 65012.3.
func trimDecimal(price string) string {
	if !strings.Contains(price, ".") {
		return price
	}
	trimmed := strings.TrimSuffix(strings.TrimRight(price, "0"), ".")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}

package binance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"crypto-scanner/internal/market/gridlimits"

	"github.com/binance/binance-connector-go/common/v2/common"
)

const (
	// firstBracket is the number of a contract's lowest notional bracket.
	firstBracket = 1
	// signedRequestWindow is how long Binance accepts a signed request, in
	// milliseconds. The connector signs a request once and resends it on
	// retries, so the window covers them.
	signedRequestWindow = 10_000
)

// Credentials are a Binance API key and its secret, which the signed leverage
// bracket endpoints need. Both are empty when none are configured.
type Credentials struct {
	APIKey    string
	APISecret string
}

func (credentials Credentials) empty() bool {
	return credentials.APIKey == "" || credentials.APISecret == ""
}

// futuresConfiguration configures requests to the official futures endpoint
// at basePath. Signed requests have a client of their own with the
// credentials, so a wrong key cannot affect public requests.
func futuresConfiguration(basePath string, options ...common.ConfigurationRestAPIOption) *common.ConfigurationRestAPI {
	return common.NewConfigurationRestAPI(append([]common.ConfigurationRestAPIOption{
		common.WithBasePath(basePath),
		common.WithTimeout(30 * time.Second),
	}, options...)...)
}

// signed adds the credentials to a configuration.
func (credentials Credentials) signed() []common.ConfigurationRestAPIOption {
	return []common.ConfigurationRestAPIOption{
		common.WithApiKey(credentials.APIKey),
		common.WithApiSecret(credentials.APISecret),
	}
}

var signatureParameter = regexp.MustCompile(`signature=[^&\s"]*`)

// hideSignature removes the request signature from an error of a signed
// request: the connector's network errors quote the whole request URL.
func hideSignature(err error) error {
	message := err.Error()
	if hidden := signatureParameter.ReplaceAllString(message, "signature=[REDACTED]"); hidden != message {
		return errors.New(hidden)
	}
	return err
}

// leverageTier is a leverage bracket of a contract, as either futures market
// models it.
type leverageTier[T any] interface {
	*T
	GetBracket() int64
	GetInitialLeverage() int64
	GetMaintMarginRatio() float64
}

// firstBrackets collects the first leverage brackets of a market's contracts.
type firstBrackets struct {
	bySymbol map[string]gridlimits.LeverageBracket
	// skipped are the symbols of the contracts without a valid first bracket.
	skipped []string
}

func newFirstBrackets(contracts int) *firstBrackets {
	return &firstBrackets{bySymbol: make(map[string]gridlimits.LeverageBracket, contracts)}
}

// addFirstBracket adds the first of a contract's tiers, or skips the contract
// when that tier is missing or invalid.
func addFirstBracket[T any, Tier leverageTier[T]](brackets *firstBrackets, symbol string, tiers []T) {
	for index := range tiers {
		tier := Tier(&tiers[index])
		rate, maxLeverage := tier.GetMaintMarginRatio(), tier.GetInitialLeverage()
		if tier.GetBracket() == firstBracket && rate > 0 && rate < 1 && maxLeverage >= 1 {
			brackets.bySymbol[symbol] = gridlimits.LeverageBracket{MaintenanceMarginRate: rate, MaxLeverage: int(maxLeverage)}
			return
		}
	}
	brackets.skipped = append(brackets.skipped, symbol)
}

// known returns the collected brackets and logs the skipped contracts in one
// record. It fails when no contract has a valid bracket, so that such an
// answer never replaces good brackets.
func (brackets *firstBrackets) known(ctx context.Context, logger *slog.Logger, marketName string) (map[string]gridlimits.LeverageBracket, error) {
	if len(brackets.bySymbol) == 0 {
		return nil, fmt.Errorf("list Binance %s leverage brackets: none of %d contracts has a valid first bracket", marketName, len(brackets.skipped))
	}
	if len(brackets.skipped) > 0 {
		logger.WarnContext(ctx, "contracts without a valid first leverage bracket skipped", "market", marketName, "count", len(brackets.skipped), "symbols", strings.Join(brackets.skipped, ", "))
	}
	return brackets.bySymbol, nil
}

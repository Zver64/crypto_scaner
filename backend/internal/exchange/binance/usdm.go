package binance

import (
	"context"
	"fmt"
	"log/slog"

	"crypto-scanner/internal/market/gridlimits"

	usdm "github.com/binance/binance-connector-go/clients/derivativestradingusdsfutures"
	usdmmodels "github.com/binance/binance-connector-go/clients/derivativestradingusdsfutures/src/restapi/models"
	"github.com/binance/binance-connector-go/common/v2/common"
)

// UsdM reads Binance USD-M perpetual contracts from the official endpoint.
type UsdM struct {
	client *usdm.BinanceDerivativesTradingUsdsFuturesClient
	// signed sends the requests that need credentials; nil without them.
	signed *usdm.BinanceDerivativesTradingUsdsFuturesClient
	logger *slog.Logger
}

// NewUsdM creates the USD-M reader served from the official Binance
// endpoint. Without credentials it knows no leverage brackets.
func NewUsdM(logger *slog.Logger, credentials Credentials) *UsdM {
	return newUsdM(logger, common.DerivativesTradingUsdsFuturesRestApiProdUrl, credentials)
}

func newUsdM(logger *slog.Logger, basePath string, credentials Credentials) *UsdM {
	newClient := func(options ...common.ConfigurationRestAPIOption) *usdm.BinanceDerivativesTradingUsdsFuturesClient {
		return usdm.NewBinanceDerivativesTradingUsdsFuturesClient(usdm.WithRestAPI(futuresConfiguration(basePath, options...)))
	}
	usdM := &UsdM{client: newClient(), logger: logger.With("module", "binance_futures")}
	if !credentials.empty() {
		usdM.signed = newClient(credentials.signed()...)
	}
	return usdM
}

// Contracts returns the trading USD-M USDT perpetual contracts keyed by base
// asset.
func (usdM *UsdM) Contracts(ctx context.Context) (map[string]gridlimits.UsdmContract, error) {
	response, err := usdM.client.RestApi.MarketDataAPI.ExchangeInformation(ctx).Execute()
	if err != nil {
		return nil, fmt.Errorf("list Binance USD-M exchange information: %w", err)
	}
	contracts, err := usdMContracts(response.Data.Symbols)
	if err != nil {
		return nil, fmt.Errorf("list Binance USD-M contracts: %w", err)
	}
	return contracts, nil
}

func usdMContracts(symbols []usdmmodels.ExchangeInformationResponseSymbolsInner) (map[string]gridlimits.UsdmContract, error) {
	contracts := make(map[string]gridlimits.UsdmContract)
	for _, symbol := range symbols {
		if symbol.GetContractType() != "PERPETUAL" || symbol.GetStatus() != "TRADING" ||
			symbol.GetQuoteAsset() != "USDT" || symbol.GetMarginAsset() != "USDT" {
			continue
		}
		if _, exists := contracts[symbol.GetBaseAsset()]; exists {
			return nil, fmt.Errorf("duplicate perpetual of base asset %q", symbol.GetBaseAsset())
		}
		contract := gridlimits.UsdmContract{Symbol: symbol.GetSymbol()}
		for _, filter := range symbol.Filters {
			var fields []filterField
			switch filter.GetFilterType() {
			case "PRICE_FILTER":
				fields = []filterField{{filter.GetTickSize(), &contract.TickSize}}
			case "LOT_SIZE":
				fields = []filterField{{filter.GetMinQty(), &contract.MinQty}, {filter.GetStepSize(), &contract.StepSize}}
			case "MIN_NOTIONAL":
				fields = []filterField{{filter.GetNotional(), &contract.MinNotional}}
			}
			if err := parseFilter(filter.GetFilterType(), fields); err != nil {
				return nil, fmt.Errorf("%s: %w", symbol.GetSymbol(), err)
			}
		}
		contracts[symbol.GetBaseAsset()] = contract
	}
	return contracts, nil
}

// LeverageBrackets returns the first leverage bracket of every USD-M contract
// keyed by contract symbol, or none without credentials. A contract without a
// valid one is skipped; an answer without any valid one is an error.
func (usdM *UsdM) LeverageBrackets(ctx context.Context) (map[string]gridlimits.LeverageBracket, error) {
	if usdM.signed == nil {
		return nil, nil
	}
	response, err := usdM.signed.RestApi.AccountAPI.NotionalAndLeverageBrackets(ctx).RecvWindow(signedRequestWindow).Execute()
	if err != nil {
		return nil, fmt.Errorf("list Binance USD-M leverage brackets: %w", hideSignature(err))
	}
	// The other response is of a request for one symbol.
	contracts := response.Data.NotionalAndLeverageBracketsResponse1
	if contracts == nil {
		return nil, fmt.Errorf("list Binance USD-M leverage brackets: the response is not a list")
	}
	brackets := newFirstBrackets(len(contracts.Items))
	for _, contract := range contracts.Items {
		addFirstBracket(brackets, contract.GetSymbol(), contract.Brackets)
	}
	return brackets.known(ctx, usdM.logger, "USD-M")
}

// MarkPrice returns the mark price of a USD-M contract.
func (usdM *UsdM) MarkPrice(ctx context.Context, symbol string) (float64, error) {
	response, err := usdM.client.RestApi.MarketDataAPI.MarkPrice(ctx).Symbol(symbol).Execute()
	if err != nil {
		return 0, fmt.Errorf("get Binance USD-M mark price for %s: %w", symbol, err)
	}
	item := response.Data.MarkPriceResponse1
	if item == nil || item.GetSymbol() != symbol {
		return 0, fmt.Errorf("get Binance USD-M mark price for %s: symbol missing from the response", symbol)
	}
	return parseMarkPrice("USD-M", symbol, item.GetMarkPrice())
}

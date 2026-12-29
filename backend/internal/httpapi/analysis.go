package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"crypto-scanner/internal/analysis"
	marketcapcriterion "crypto-scanner/internal/analysis/criteria/marketcap"
	"crypto-scanner/internal/analysis/criteria/volatility"
	"crypto-scanner/internal/markettable"
)

func marketSearchRequest(request MarketAnalysisRequest) (analysis.SearchRequest, error) {
	criteria, err := criterionInstances(request.Criteria)
	if err != nil {
		return analysis.SearchRequest{}, err
	}
	result := analysis.SearchRequest{Criteria: criteria}
	if request.Limit != nil {
		result.Limit = *request.Limit
	}
	if request.Sort != nil {
		result.Sort = &analysis.SearchSort{Field: string(request.Sort.Field), Direction: string(request.Sort.Direction)}
	}
	return result, nil
}

// criterionInstances builds the criteria of a request. It fails with a
// bodyFieldError for a criterion that cannot be decoded and with
// analysis.ErrInvalidArgument for parameters that the criterion refuses.
func criterionInstances(requests []CriterionRequest) ([]analysis.CriterionInstance, error) {
	instances := make([]analysis.CriterionInstance, len(requests))
	for i, request := range requests {
		value, err := request.ValueByDiscriminator()
		if err != nil {
			return nil, &bodyFieldError{field: fmt.Sprintf("criteria/%d", i), err: err}
		}
		switch criterion := value.(type) {
		case VolatilityCriterionRequest:
			instances[i].Key, instances[i].Label = criterion.Key, criterion.Label
			instances[i].Criterion, err = volatility.New(volatility.Parameters{
				Unit: analysis.Unit(criterion.Parameters.Unit), Period: criterion.Parameters.Period,
				Percentile: criterion.Parameters.Percentile, MinimumRangePercent: criterion.Parameters.MinimumRangePercent,
			})
		case MarketCapCriterionRequest:
			instances[i].Key, instances[i].Label = criterion.Key, criterion.Label
			instances[i].Criterion, err = marketcapcriterion.New(criterion.Parameters.MinMarketCapUsd)
		default:
			err = fmt.Errorf("criterion %T is not supported", criterion)
		}
		if err != nil {
			return nil, err
		}
	}
	return instances, nil
}

func (api *api) AnalyzeInstrument(ctx context.Context, request AnalyzeInstrumentRequestObject) (AnalyzeInstrumentResponseObject, error) {
	body := InstrumentAnalysisRequest{}
	if request.Body != nil {
		body = *request.Body
	}
	criteria, err := criterionInstances(body.Criteria)
	if err != nil {
		return api.analyzeInstrumentError(ctx, err, request.Symbol), nil
	}
	result, err := api.Analysis.AnalyzeSymbol(ctx, analysis.SymbolRequest{Symbol: request.Symbol, Criteria: criteria})
	if err != nil {
		return api.analyzeInstrumentError(ctx, err, request.Symbol), nil
	}
	return AnalyzeInstrument200JSONResponse{
		Symbol: result.Symbol, Matched: result.Matched,
		Evaluations: responseEvaluations(result.Evaluations),
	}, nil
}

func (api *api) AnalyzeMarket(ctx context.Context, request AnalyzeMarketRequestObject) (AnalyzeMarketResponseObject, error) {
	body := MarketAnalysisRequest{}
	if request.Body != nil {
		body = *request.Body
	}
	universe := markettable.UniverseSpot
	if body.Universe != nil {
		universe = markettable.Universe(*body.Universe)
	}
	search, err := marketSearchRequest(body)
	if err != nil {
		return api.analyzeMarketError(ctx, err), nil
	}
	result, err := api.MarketTables.Analyze(ctx, currentUserID(ctx), universe, search)
	if err != nil {
		return api.analyzeMarketError(ctx, err), nil
	}
	return AnalyzeMarket200JSONResponse(marketAnalysisResponse(result)), nil
}

func marketAnalysisResponse(analyzed markettable.Result) MarketAnalysisResponse {
	result := analyzed.Search
	items := make([]MarketAnalysisItem, len(result.Items))
	for i, item := range result.Items {
		items[i] = MarketAnalysisItem{Symbol: item.Symbol, Matched: item.Matched, Evaluations: responseEvaluations(item.Evaluations)}
	}
	unresolved := make([]UnresolvedInstrument, len(result.Unresolved))
	for i, item := range result.Unresolved {
		unresolved[i] = UnresolvedInstrument{Symbol: item.Symbol, Code: UnresolvedInstrumentCode(item.Code), Message: item.Message}
	}
	insufficient := make([]InsufficientDataInstrument, len(result.InsufficientData))
	for i, item := range result.InsufficientData {
		insufficient[i] = InsufficientDataInstrument{Symbol: item.Symbol, Unit: AnalysisUnit(item.Unit), Required: item.Required, Available: item.Available}
	}
	return MarketAnalysisResponse{
		MatchedCount: result.MatchedCount, AnalyzedCount: result.AnalyzedCount, InsufficientDataCount: result.InsufficientDataCount,
		InsufficientData: insufficient,
		Items:            items, Unresolved: unresolved,
		Table: marketTableResponse(analyzed.Table),
	}
}

func marketTableResponse(table markettable.Table) MarketTable {
	columns := make([]TableColumn, len(table.Columns))
	for i, column := range table.Columns {
		columns[i] = TableColumn{Id: column.ID, Title: column.Title, Kind: TableColumnKind(column.Kind), Sortable: column.Sortable}
		if column.Window != nil {
			columns[i].Window = &PriceHistoryWindow{From: column.Window.From, To: column.Window.To}
		}
	}
	rows := make([]TableRow, len(table.Rows))
	for i, row := range table.Rows {
		cells := make(map[string]TableCell, len(row.Cells))
		for id, cell := range row.Cells {
			response := TableCell{Value: cell.Value, Url: cell.URL}
			if cell.Series != nil {
				response.Series = &cell.Series
			}
			cells[id] = response
		}
		markets := make([]Market, len(row.Markets))
		for j, market := range row.Markets {
			markets[j] = Market(market)
		}
		rows[i] = TableRow{Symbol: row.Symbol, Markets: markets, Cells: cells}
	}
	return MarketTable{
		Columns:     columns,
		DefaultSort: TableSort{Column: table.DefaultSort.Column, Direction: TableSortDirection(table.DefaultSort.Direction)},
		Rows:        rows,
	}
}

func (api *api) analyzeInstrumentError(ctx context.Context, err error, symbol string) AnalyzeInstrumentResponseObject {
	mapped, ok := analysisError(ctx, err, symbol)
	if !ok {
		return AnalyzeInstrument500JSONResponse{api.internalError(ctx, "analyze_instrument", err)}
	}
	switch mapped.status {
	case http.StatusBadRequest:
		return AnalyzeInstrument400JSONResponse{mapped.badRequest()}
	case http.StatusNotFound:
		return AnalyzeInstrument404JSONResponse{mapped.symbolNotFound()}
	case http.StatusConflict:
		return AnalyzeInstrument409JSONResponse{mapped.insufficientData()}
	case http.StatusUnprocessableEntity:
		return AnalyzeInstrument422JSONResponse{mapped.unprocessable()}
	default:
		return AnalyzeInstrument503JSONResponse{mapped.unavailable()}
	}
}

func (api *api) analyzeMarketError(ctx context.Context, err error) AnalyzeMarketResponseObject {
	mapped, ok := analysisError(ctx, err, "")
	switch {
	case !ok:
		return AnalyzeMarket500JSONResponse{api.internalError(ctx, "analyze_market", err)}
	case mapped.status == http.StatusBadRequest:
		return AnalyzeMarket400JSONResponse{mapped.badRequest()}
	case mapped.status == http.StatusServiceUnavailable:
		return AnalyzeMarket503JSONResponse{mapped.unavailable()}
	default:
		return AnalyzeMarket500JSONResponse{api.internalError(ctx, "analyze_market", err)}
	}
}

func responseEvaluations(evaluations []analysis.Evaluation) []Evaluation {
	items := make([]Evaluation, len(evaluations))
	for i, evaluation := range evaluations {
		items[i] = Evaluation{Key: evaluation.Key, Name: evaluation.Name, Label: evaluation.Label, Matched: evaluation.Matched, Metrics: responseMetrics(evaluation.Metrics), CandleCount: evaluation.CandleCount, From: evaluation.From.UTC(), To: evaluation.To.UTC()}
	}
	return items
}

func responseMetrics(metrics map[string]float64) EvaluationMetrics {
	var response EvaluationMetrics
	if value, ok := metrics[volatility.RangePercentMetric]; ok {
		response.RangePercent = &value
	}
	if value, ok := metrics[marketcapcriterion.USDMetric]; ok {
		response.MarketCapUsd = &value
	}
	return response
}

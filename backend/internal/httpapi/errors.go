package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"crypto-scanner/internal/analysis"
	marketcapcriterion "crypto-scanner/internal/analysis/criteria/marketcap"
)

// apiError is an error body with its HTTP status. The helpers below convert
// it into the generated response components; the request middleware sets
// X-Request-ID on every response, and the body carries it as request_id.
type apiError struct {
	status int
	body   ErrorResponse
}

func newAPIError(ctx context.Context, status int, code APIErrorCode, message string, details any) apiError {
	return apiError{status: status, body: ErrorResponse{Error: APIError{Code: code, Message: message, Details: details}, RequestId: RequestIdentifier(ctx)}}
}

func (e apiError) badRequest() BadRequestJSONResponse { return BadRequestJSONResponse(e.body) }

func (e apiError) symbolNotFound() SymbolNotFoundJSONResponse {
	return SymbolNotFoundJSONResponse(e.body)
}

func (e apiError) insufficientData() InsufficientDataJSONResponse {
	return InsufficientDataJSONResponse(e.body)
}

func (e apiError) unprocessable() UnprocessableAnalysisJSONResponse {
	return UnprocessableAnalysisJSONResponse(e.body)
}

func (e apiError) unavailable() AnalysisUnavailableJSONResponse {
	return AnalysisUnavailableJSONResponse(e.body)
}

func (e apiError) internal() InternalErrorJSONResponse { return InternalErrorJSONResponse(e.body) }

func invalidArgument(ctx context.Context, message string) apiError {
	return newAPIError(ctx, http.StatusBadRequest, APIErrorCodeInvalidArgument, message, nil)
}

func symbolNotFound(ctx context.Context) apiError {
	return newAPIError(ctx, http.StatusNotFound, APIErrorCodeSymbolNotFound, "Symbol is unknown or inactive", nil)
}

// internalError logs the cause, which never reaches the client, and returns
// the generic 500 body.
func (api *api) internalError(ctx context.Context, operation string, err error) InternalErrorJSONResponse {
	attributes := append([]any{"module", "httpapi", "operation", operation}, requestAttributes(ctx)...)
	attributes = append(attributes, "error", err)
	if clientGone(ctx, err) {
		api.logger.InfoContext(ctx, "HTTP operation canceled by the client", attributes...)
	} else {
		api.logger.ErrorContext(ctx, "HTTP operation failed", attributes...)
	}
	return newAPIError(ctx, http.StatusInternalServerError, APIErrorCodeInternalError, "Internal server error", nil).internal()
}

// analysisError maps analysis use-case errors; ok is false for unexpected
// errors, which callers report through internalError.
func analysisError(ctx context.Context, err error, symbol string) (apiError, bool) {
	var insufficient *analysis.InsufficientHistoryError
	var unresolved *analysis.UnresolvedError
	var undecoded *bodyFieldError
	switch {
	case errors.As(err, &undecoded):
		return invalidArgument(ctx, requestErrorMessage(err)), true
	case errors.Is(err, analysis.ErrInvalidArgument):
		return invalidArgument(ctx, "Invalid analysis argument"), true
	case errors.Is(err, analysis.ErrSymbolNotFound):
		return symbolNotFound(ctx), true
	case errors.As(err, &insufficient):
		return newAPIError(ctx, http.StatusConflict, APIErrorCodeInsufficientData, "Not enough closed candles for the requested period", map[string]any{"symbol": symbol, "criterion": insufficient.Criterion, "required": insufficient.Required, "available": insufficient.Available}), true
	case errors.Is(err, analysis.ErrMarketDataUnavailable):
		return newAPIError(ctx, http.StatusServiceUnavailable, APIErrorCodeMarketDataUnavailable, "Market data is unavailable", nil), true
	case errors.As(err, &unresolved) && unresolved.Code == marketcapcriterion.MissingCode:
		return newAPIError(ctx, http.StatusUnprocessableEntity, APIErrorCodeMarketCapMissing, unresolved.Message, map[string]any{"symbol": symbol}), true
	default:
		return apiError{}, false
	}
}

func writeAPIError(response http.ResponseWriter, status int, code APIErrorCode, message string, details any) {
	writeJSON(response, status, ErrorResponse{Error: APIError{Code: code, Message: message, Details: details}, RequestId: response.Header().Get("X-Request-ID")})
}

func writeJSON(response http.ResponseWriter, status int, body any) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(body)
}

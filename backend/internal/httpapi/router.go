package httpapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"crypto-scanner/internal/alerts"
	"crypto-scanner/internal/analysis"
	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/favorites"
	"crypto-scanner/internal/markettable"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/oapi-codegen/nethttp-middleware"
)

// Readiness exposes only the operational checks required by the health route.
type Readiness interface {
	DatabaseReady(context.Context) bool
	MigrationsReady(context.Context) bool
	SuccessfulMarketSyncExists(context.Context) bool
}

// Analysis exposes the application use cases served by the HTTP API.
type Analysis interface {
	AnalyzeSymbol(context.Context, analysis.SymbolRequest) (analysis.SymbolResult, error)
}

// MarketTables runs the analyses of market universes and presents them as
// tables.
type MarketTables interface {
	Analyze(ctx context.Context, userID int64, universe markettable.Universe, request analysis.SearchRequest) (markettable.Result, error)
	Symbols(ctx context.Context, userID int64, universe markettable.Universe) ([]string, error)
}

type Favorites interface {
	List(context.Context, int64) ([]favorites.Favorite, error)
	Add(context.Context, int64, string) (favorites.Favorite, error)
	Remove(context.Context, int64, string, bool) (int, error)
}

type PriceAlerts interface {
	List(context.Context, int64, string) ([]alerts.Alert, error)
	Create(context.Context, int64, string, string) (alerts.Alert, error)
	Update(context.Context, int64, int64, string) (alerts.Alert, error)
	Delete(context.Context, int64, int64) error
}

const maxRequestBody = 1 << 20

// Dependencies are the use cases served by the API. All are required.
type Dependencies struct {
	Readiness    Readiness
	Analysis     Analysis
	MarketTables MarketTables
	History      CandleHistory
	GridLimits   GridLimits
	// Sessions issues and revokes session tokens.
	Sessions Sessions
	// TelegramLogin signs browsers in with Telegram.
	TelegramLogin TelegramLogin
	// Authenticator authenticates HTTP and WebSocket requests.
	Authenticator Authenticator
	// APITokens serves the administrator's API tokens.
	APITokens   APITokens
	Chart       ChartService
	LiveCandles chart.LiveCandles
	Favorites   Favorites
	Alerts      PriceAlerts
	// ScannerIndicators and IndicatorTypes serve the administrator settings.
	ScannerIndicators ScannerIndicators
	IndicatorTypes    IndicatorTypes
	// Users serves the administrator's user management.
	Users Users
	// Strategies serves the administrator's strategies.
	Strategies Strategies
	// HistoryLoads loads deeper candle history for backtests.
	HistoryLoads HistoryLoads
}

// check names the first dependency that is missing.
func (dependencies Dependencies) check() error {
	value := reflect.ValueOf(dependencies)
	for i := range value.NumField() {
		if value.Field(i).IsNil() {
			return fmt.Errorf("HTTP API dependency %s is required", value.Type().Field(i).Name)
		}
	}
	return nil
}

type Options struct {
	APIDocsEnabled bool
}

// api serves the operations of the contract with the dependencies.
type api struct {
	Dependencies
	logger *slog.Logger
}

var _ StrictServerInterface = (*api)(nil)

// New returns the service HTTP handler with process-wide middleware applied.
// It fails when a dependency is missing.
func New(logger *slog.Logger, dependencies Dependencies, options Options) (http.Handler, error) {
	if err := dependencies.check(); err != nil {
		return nil, err
	}
	return newHandler(logger, dependencies, options, requireSession(dependencies.Authenticator, logger)), nil
}

func newHandler(logger *slog.Logger, dependencies Dependencies, options Options, authenticate func(http.Handler) http.Handler) http.Handler {
	operations := http.NewServeMux()
	handlers := &api{Dependencies: dependencies, logger: logger}
	strict := NewStrictHandlerWithOptions(handlers, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: openAPIRequestError,
		ResponseErrorHandlerFunc: func(response http.ResponseWriter, request *http.Request, err error) {
			logger.ErrorContext(request.Context(), "HTTP response failed", "module", "httpapi", "request_id", RequestIdentifier(request.Context()), "error", err)
			writeAPIError(response, http.StatusInternalServerError, APIErrorCodeInternalError, "Internal server error", nil)
		},
	})
	HandlerWithOptions(strict, StdHTTPServerOptions{BaseRouter: operations, ErrorHandlerFunc: openAPIRequestError})

	spec, err := GetSpec()
	if err != nil {
		panic(fmt.Sprintf("load OpenAPI contract: %v", err))
	}
	validated := openAPIValidator(spec)(plainWholeNumbers(operations))

	router := http.NewServeMux()
	router.Handle("/health/", operations)
	router.Handle("POST /api/v1/auth/session", requireInitData(limitRequestBody(validated)))
	router.Handle("GET /api/v1/auth/telegram/login", limitRequestBody(validated))
	router.Handle("GET "+TelegramCallbackPath, limitRequestBody(validated))
	if err := registerSecuredOperations(router, spec, authenticate, defaultJSONContentType(limitRequestBody(validated))); err != nil {
		panic(fmt.Sprintf("route OpenAPI contract: %v", err))
	}
	router.Handle("GET /api/v1/live/candles", newLiveCandleHandler(dependencies.Authenticator, dependencies.LiveCandles, dependencies.Chart, logger))
	if options.APIDocsEnabled {
		registerDocs(router)
	}
	return requestMiddleware(logger, router)
}

func openAPIValidator(spec *openapi3.T) func(http.Handler) http.Handler {
	spec.Servers = nil
	return nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		Options: openapi3filter.Options{
			AuthenticationFunc:      func(context.Context, *openapi3filter.AuthenticationInput) error { return nil },
			SchemaValidationOptions: []openapi3.SchemaValidationOption{openapi3.WithStringFormatValidator("date-time", openapi3.NewCallbackValidator(checkDateTime))},
		},
		ErrorHandlerWithOpts: openAPIValidationError,
	})
}

// checkDateTime accepts what the generated types decode, so an impossible date
// fails validation, which names its field.
func checkDateTime(value string) error {
	return new(time.Time).UnmarshalText([]byte(value))
}

// Values of the x-access extension of operations secured by sessionToken.
const (
	accessUser          = "user"
	accessAdministrator = "administrator"
)

// registerSecuredOperations registers every operation the contract secures
// with sessionToken under its method-specific pattern, so unsupported methods
// and unknown paths are rejected before authentication. Each runs behind
// authentication, then the administrator check its x-access asks for, then
// the API token refusal its x-session-only asks for. A missing or unknown
// access value is an error, never an open route.
func registerSecuredOperations(router *http.ServeMux, spec *openapi3.T, authenticate func(http.Handler) http.Handler, next http.Handler) error {
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			security := spec.Security
			if operation.Security != nil {
				security = *operation.Security
			}
			if !slices.ContainsFunc(security, func(requirement openapi3.SecurityRequirement) bool { _, ok := requirement["sessionToken"]; return ok }) {
				if _, ok := operation.Extensions["x-access"]; ok {
					return fmt.Errorf("%s %s declares x-access without sessionToken security", method, path)
				}
				if _, ok := operation.Extensions["x-session-only"]; ok {
					return fmt.Errorf("%s %s declares x-session-only without sessionToken security", method, path)
				}
				continue
			}
			handler := next
			if value, ok := operation.Extensions["x-session-only"]; ok {
				message, _ := value.(string)
				if message == "" {
					return fmt.Errorf("%s %s: x-session-only must be the refusal message", method, path)
				}
				handler = refuseAPITokens(message)(handler)
			}
			switch access, _ := operation.Extensions["x-access"].(string); access {
			case accessUser:
			case accessAdministrator:
				handler = requireAdministrator(handler)
			default:
				return fmt.Errorf("%s %s: x-access is %q, want %q or %q", method, path, access, accessUser, accessAdministrator)
			}
			router.Handle(method+" "+path, authenticate(handler))
		}
	}
	return nil
}

func openAPIValidationError(_ context.Context, err error, response http.ResponseWriter, _ *http.Request, options nethttpmiddleware.ErrorHandlerOpts) {
	status := options.StatusCode
	// Access is checked before validation, whose security step only reads the
	// body: its failure is a body that cannot be read, never a missing session.
	var security *openapi3filter.SecurityRequirementsError
	if errors.As(err, &security) {
		status = http.StatusBadRequest
	}
	writeAPIError(response, status, APIErrorCodeInvalidArgument, requestErrorMessage(err), nil)
}

// bodyFieldError is a failure to decode the value of a body field.
type bodyFieldError struct {
	field string
	err   error
}

func (e *bodyFieldError) Error() string { return e.field + ": " + e.err.Error() }
func (e *bodyFieldError) Unwrap() error { return e.err }

// invalidFormat is the reason of a value that does not match its format or
// pattern, which are not shown.
const invalidFormat = "invalid format"

// requestErrorMessage names the parameter or body field a request fails
// validation on and why, without the schema and value dumps of kin-openapi
// errors.
func requestErrorMessage(err error) string {
	// The generated handlers reject parameters that only look valid to the
	// validator, such as the date-time of a February 30.
	var format *InvalidParamFormatError
	if errors.As(err, &format) {
		return fmt.Sprintf("Invalid parameter %q: %s", format.ParamName, invalidFormat)
	}
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		return fmt.Sprintf("Invalid request body: must not exceed %d bytes", oversized.Limit)
	}
	if path := undecodedField(err); path != "" {
		return fmt.Sprintf("Invalid request body field %q: invalid value", path)
	}
	var failure *openapi3filter.RequestError
	if !errors.As(err, &failure) {
		return "Invalid request"
	}
	reason, field := failure.Reason, ""
	var schema *openapi3.SchemaError
	var parsing *openapi3filter.ParseError
	if errors.As(failure.Err, &schema) {
		// A failed oneOf only says that no schema matches; the error of the
		// one its discriminator chose says why.
		for schema.SchemaField == "oneOf" && errors.As(schema.Origin, &schema) {
		}
		reason = schemaErrorReason(schema)
		path := schema.JSONPointer()
		if schema.SchemaField == "discriminator" {
			path = append(path, schema.Schema.Discriminator.PropertyName)
		}
		field = strings.Join(path, "/")
	} else if errors.As(failure.Err, &parsing) {
		// Error() includes the complete input value and nested causes.
		// The typed reason explains the failure without echoing that input.
		reason = cmp.Or(parsing.Reason, reason, invalidFormat)
	} else if failure.Err != nil {
		reason = cmp.Or(reason, failure.Err.Error())
	}
	reason = cmp.Or(conciseReason(reason), "invalid value")
	switch {
	case failure.Parameter != nil:
		return fmt.Sprintf("Invalid %s parameter %q: %s", failure.Parameter.In, failure.Parameter.Name, reason)
	case field != "":
		return fmt.Sprintf("Invalid request body field %q: %s", field, reason)
	case failure.RequestBody != nil:
		return "Invalid request body: " + reason
	}
	return "Invalid request: " + reason
}

// undecodedField is the path of the body field that a decoding error names,
// empty for other errors.
func undecodedField(err error) string {
	var path []string
	var field *bodyFieldError
	if errors.As(err, &field) {
		path = append(path, field.field)
	}
	var mismatch *json.UnmarshalTypeError
	if errors.As(err, &mismatch) && mismatch.Field != "" {
		path = append(path, strings.Split(mismatch.Field, ".")...)
	}
	return strings.Join(path, "/")
}

func schemaErrorReason(err *openapi3.SchemaError) string {
	_, text := err.Value.(string)
	if text && (err.SchemaField == "pattern" || err.SchemaField == "format") {
		return invalidFormat
	}
	return cmp.Or(err.Reason, "does not match the schema")
}

// maxReasonLength bounds the reason of a validation message.
const maxReasonLength = 200

// formatFinding is the finding of a value that does not match its format or
// pattern, which quotes the value and the pattern. The value may itself hold
// quotes, not always escaped.
var formatFinding = regexp.MustCompile(`^(at '[^']*': )?'.*' (?:is not valid|does not match pattern) .*$`)

// conciseReason keeps the findings of a JSON Schema 2020 validation error
// (OpenAPI 3.1 parameters), whose first line only names the schema, on one
// line.
func conciseReason(reason string) string {
	if header, findings, found := strings.Cut(reason, "\n"); found && strings.HasPrefix(header, "jsonschema validation failed") {
		reason = findings
	}
	var parts []string
	for line := range strings.Lines(reason) {
		line = strings.TrimPrefix(strings.TrimSpace(line), "- ")
		line = formatFinding.ReplaceAllString(line, "${1}"+invalidFormat)
		if line = strings.TrimPrefix(line, "at '': "); line != "" {
			parts = append(parts, line)
		}
	}
	reason = strings.Join(parts, "; ")
	if len(reason) > maxReasonLength {
		reason = strings.ToValidUTF8(reason[:maxReasonLength], "") + "…"
	}
	return reason
}

// limitRequestBody bounds the body of every request, whatever its method.
func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(response, request.Body, maxRequestBody)
		next.ServeHTTP(response, request)
	})
}

func defaultJSONContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost && request.Header.Get("Content-Type") == "" {
			request.Header.Set("Content-Type", "application/json")
		}
		next.ServeHTTP(response, request)
	})
}

func openAPIRequestError(response http.ResponseWriter, _ *http.Request, err error) {
	writeAPIError(response, http.StatusBadRequest, APIErrorCodeInvalidArgument, requestErrorMessage(err), nil)
}

func (api *api) GetLiveness(_ context.Context, _ GetLivenessRequestObject) (GetLivenessResponseObject, error) {
	return GetLiveness200JSONResponse{Status: LivenessResponseStatusOk}, nil
}

func (api *api) GetReadiness(ctx context.Context, _ GetReadinessRequestObject) (GetReadinessResponseObject, error) {
	checks := struct {
		Database   ReadinessCheck `json:"database"`
		MarketSync ReadinessCheck `json:"market_sync"`
		Migrations ReadinessCheck `json:"migrations"`
	}{Database: "unavailable", Migrations: "unavailable", MarketSync: "unavailable"}
	status := http.StatusServiceUnavailable
	state := NotReady
	if api.Readiness.DatabaseReady(ctx) {
		checks.Database = "ok"
		if api.Readiness.MigrationsReady(ctx) {
			checks.Migrations = "ok"
			if api.Readiness.SuccessfulMarketSyncExists(ctx) {
				checks.MarketSync = "ok"
				status = http.StatusOK
				state = Ready
			} else {
				checks.MarketSync = "missing"
			}
		}
	}
	body := ReadinessResponse{Status: state}
	body.Checks = checks
	if status == http.StatusOK {
		return GetReadiness200JSONResponse(body), nil
	}
	return GetReadiness503JSONResponse(body), nil
}

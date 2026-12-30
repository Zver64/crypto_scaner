package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"

	"github.com/gorilla/websocket"
	"golang.org/x/time/rate"
)

const (
	maxLiveConnections        = 128
	maxLiveConnectionsPerUser = 8
	// liveCandleProtocol is the WebSocket subprotocol of live candles. The
	// client offers it followed by its session token, or alone to use the
	// session cookie, and the handshake authenticates the session, so no
	// unauthenticated socket is ever upgraded and the token never appears in
	// the URL. The server selects only this protocol.
	liveCandleProtocol = "crypto-scanner.live.v1"
	// clientWriteTimeout bounds the write of any one message. A snapshot may
	// hold the whole stored history, and a small message after it waits until
	// the network has taken it.
	clientWriteTimeout = 30 * time.Second
	clientPingPeriod   = 25 * time.Second
	// clientPongTimeout must exceed clientPingPeriod and two of
	// clientWriteTimeout together: a ping waits for the message being written
	// and may be as slow itself, and its pong comes after that.
	clientPongTimeout = 120 * time.Second
	// clientQueueSize holds the updates of a coin and its comparison, about
	// one a second, while the snapshots of both are written.
	clientQueueSize = 128
	// sessionCheckPeriod bounds how long a connection outlives its session,
	// for example after the user is deleted.
	sessionCheckPeriod  = time.Minute
	sessionCheckTimeout = 5 * time.Second
	maxClientMessage    = 16 << 10
	maxSymbolLength     = 32
)

// errSessionRequired rejects an API token: live candles need a Mini App
// session.
var errSessionRequired = errors.New("live candles need a Mini App session")

type liveCandleHandler struct {
	authenticator Authenticator
	service       chart.LiveCandles
	charts        ChartService
	logger        *slog.Logger
	upgrader      websocket.Upgrader
	// connectionsMu guards connections and userConnections, the slots
	// reserved before an upgrade and released when its handler returns.
	connectionsMu   sync.Mutex
	connections     int
	userConnections map[int64]int
}

func newLiveCandleHandler(authenticator Authenticator, service chart.LiveCandles, charts ChartService, logger *slog.Logger) http.Handler {
	handler := &liveCandleHandler{authenticator: authenticator, service: service, charts: charts, logger: logger, userConnections: make(map[int64]int)}
	// Chart snapshots are large, repetitive JSON; compressing them saves round
	// trips on high-latency links, where TCP slow start dominates delivery.
	handler.upgrader = websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: sameOrigin, EnableCompression: true, Subprotocols: []string{liveCandleProtocol}}
	return handler
}

func (handler *liveCandleHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	token, ok := liveCandleToken(request)
	if !ok {
		writeAPIError(response, http.StatusUnauthorized, APIErrorCodeUnauthenticated, authenticationRequiredMessage, nil)
		return
	}
	user, err := handler.authenticate(request.Context(), token)
	if errors.Is(err, errSessionRequired) {
		writeAPIError(response, http.StatusForbidden, APIErrorCodeSessionRequired, "Live candles need a Mini App session, not an API token", nil)
		return
	}
	if err != nil {
		writeAuthenticationError(response, request, handler.logger, err)
		return
	}
	// Limits are checked before the upgrade, so a client at a limit sees a
	// failed handshake instead of an open socket that closes at once.
	switch handler.reserve(user.ID) {
	case reservedUserLimit:
		writeAPIError(response, http.StatusTooManyRequests, APIErrorCodeRateLimited, "Live connection limit exceeded", nil)
		return
	case reservedServerLimit:
		writeAPIError(response, http.StatusServiceUnavailable, APIErrorCodeUnavailable, "Live connection limit reached", nil)
		return
	}
	defer handler.release(user.ID)
	connection, err := handler.upgrader.Upgrade(response, request, nil)
	if err != nil {
		return
	}
	connection.SetReadLimit(maxClientMessage)
	client := newLiveSocketClient(newRequestID(), connection, handler.logger)
	defer client.Close()
	charts, ok := handler.charts.NewLiveClient(handler.service, client)
	if !ok {
		return
	}
	defer charts.End()
	_ = connection.SetReadDeadline(time.Now().Add(clientPongTimeout))
	connection.SetPongHandler(func(string) error { return connection.SetReadDeadline(time.Now().Add(clientPongTimeout)) })
	go client.writeLoop()
	// A hijacked request's context lives until the handler returns, so the
	// watch gets its own context to cancel an in-flight check on disconnect.
	watchCtx, cancelWatch := context.WithCancel(request.Context())
	sessionWatched := make(chan struct{})
	go func() {
		defer close(sessionWatched)
		handler.watchSession(watchCtx, client, token)
	}()
	// Closing the client unblocks the read loop; cancelling stops the watch.
	defer func() { client.Close(); cancelWatch(); <-sessionWatched }()
	limiter := rate.NewLimiter(rate.Limit(10), 20)
	for {
		if !limiter.Allow() {
			client.writeError(LiveCandleServerMessageCodeRateLimited, "Too many WebSocket messages")
			return
		}
		message, err := readLiveClientMessage(connection)
		if err != nil {
			return
		}
		if message.Symbol == nil || message.Interval == nil || strings.TrimSpace(*message.Symbol) == "" || len(*message.Symbol) > maxSymbolLength || !market.CandleInterval(*message.Interval).Valid() {
			client.enqueueError(LiveCandleServerMessageCodeInvalidArgument, "A valid symbol and interval are required")
			continue
		}
		key := kline.Key{Symbol: market.NormalizeSymbol(*message.Symbol), Interval: market.CandleInterval(*message.Interval)}
		switch message.Type {
		case Subscribe:
			limit := chart.DefaultRange
			if message.Limit != nil {
				limit = *message.Limit
			}
			if limit < 1 {
				client.enqueueKeyError(key, LiveCandleServerMessageCodeInvalidArgument, "Invalid chart range")
				continue
			}
			var configs []indicator.Selection
			if message.Indicators != nil {
				for _, item := range *message.Indicators {
					configs = append(configs, indicator.Selection{Type: indicator.Type(item.Type), Parameters: indicator.Parameters(item.Parameters)})
				}
			}
			if handler.charts.Validate(configs) != nil {
				client.enqueueKeyError(key, LiveCandleServerMessageCodeInvalidArgument, "Invalid indicator selection")
				continue
			}
			err := charts.Subscribe(request.Context(), key, limit, configs)
			switch {
			case errors.Is(err, marketlive.ErrInactiveSymbol):
				client.enqueueKeyError(key, LiveCandleServerMessageCodeSymbolNotFound, "Symbol is unknown or inactive")
			case errors.Is(err, marketlive.ErrTooManyClientSubscriptions):
				client.enqueueKeyError(key, LiveCandleServerMessageCodeSubscriptionLimit, "Subscription limit exceeded")
			case err != nil:
				handler.logger.ErrorContext(request.Context(), "live candle subscription failed", "module", "httpapi", "operation", "subscribe", "error", err)
				client.enqueueKeyError(key, LiveCandleServerMessageCodeUnavailable, "Live candles are temporarily unavailable")
			}
		case Unsubscribe:
			charts.Unsubscribe(key)
			interval := CandleInterval(key.Interval)
			symbol := key.Symbol
			if !client.enqueueWire(LiveCandleServerMessage{Type: Unsubscribed, Symbol: &symbol, Interval: &interval}) {
				return
			}
		default:
			client.enqueueError(LiveCandleServerMessageCodeInvalidMessage, "Unsupported WebSocket message")
		}
	}
}

// liveCandleToken reads the session token the client offers after
// liveCandleProtocol in Sec-WebSocket-Protocol or, when it offers only
// liveCandleProtocol, the session in sessionCookie. The upgrader's origin
// check keeps other sites from using the cookie.
func liveCandleToken(request *http.Request) (string, bool) {
	protocols := websocket.Subprotocols(request)
	switch {
	case len(protocols) == 1 && protocols[0] == liveCandleProtocol:
		presented, ok := sessionCookieCredential(request)
		return presented.value, ok
	case len(protocols) == 2 && protocols[0] == liveCandleProtocol && protocols[1] != "":
		return protocols[1], true
	}
	return "", false
}

// authenticate returns the user of a session token; it fails with
// errSessionRequired for an API token.
func (handler *liveCandleHandler) authenticate(ctx context.Context, token string) (auth.User, error) {
	user, err := handler.authenticator.Authenticate(ctx, token)
	if err == nil && user.APIToken {
		return auth.User{}, errSessionRequired
	}
	return user, err
}

// watchSession closes the connection once its session is no longer valid. It
// returns when the client closes or ctx is cancelled.
func (handler *liveCandleHandler) watchSession(ctx context.Context, client *liveSocketClient, token string) {
	ticker := time.NewTicker(sessionCheckPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-client.done:
			return
		case <-ticker.C:
			checkCtx, cancel := context.WithTimeout(ctx, sessionCheckTimeout)
			_, err := handler.authenticate(checkCtx, token)
			cancel()
			if ctx.Err() != nil {
				return
			}
			switch {
			case errors.Is(err, auth.ErrUnauthenticated), errors.Is(err, errSessionRequired):
				client.writeError(LiveCandleServerMessageCodeUnauthenticated, sessionInvalidMessage)
				client.Close()
				return
			case err != nil:
				// A failed check, such as a database outage, is retried on
				// the next tick instead of closing every live chart.
				handler.logger.InfoContext(ctx, "live candle session check failed", "module", "httpapi", "operation", "authenticate", "error", err)
			}
		}
	}
}

type reservation int

const (
	reserved reservation = iota
	reservedUserLimit
	reservedServerLimit
)

// reserve takes a connection slot of the user unless the user or the server
// is at its limit.
func (handler *liveCandleHandler) reserve(userID int64) reservation {
	handler.connectionsMu.Lock()
	defer handler.connectionsMu.Unlock()
	switch {
	case handler.userConnections[userID] >= maxLiveConnectionsPerUser:
		return reservedUserLimit
	case handler.connections >= maxLiveConnections:
		return reservedServerLimit
	}
	handler.connections++
	handler.userConnections[userID]++
	return reserved
}

func (handler *liveCandleHandler) release(userID int64) {
	handler.connectionsMu.Lock()
	defer handler.connectionsMu.Unlock()
	handler.connections--
	if handler.userConnections[userID] <= 1 {
		delete(handler.userConnections, userID)
		return
	}
	handler.userConnections[userID]--
}

func readLiveClientMessage(connection *websocket.Conn) (LiveCandleClientMessage, error) {
	_, reader, err := connection.NextReader()
	if err != nil {
		return LiveCandleClientMessage{}, err
	}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var message LiveCandleClientMessage
	if err := decoder.Decode(&message); err != nil || !message.Type.Valid() {
		return LiveCandleClientMessage{}, errors.New("invalid client message")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return LiveCandleClientMessage{}, errors.New("invalid trailing JSON data")
	}
	return message, nil
}

type liveSocketClient struct {
	id         string
	connection *websocket.Conn
	logger     *slog.Logger
	queue      chan LiveCandleServerMessage
	done       chan struct{}
	once       sync.Once
	writeMu    sync.Mutex
}

func newLiveSocketClient(id string, connection *websocket.Conn, logger *slog.Logger) *liveSocketClient {
	return &liveSocketClient{id: id, connection: connection, logger: logger, queue: make(chan LiveCandleServerMessage, clientQueueSize), done: make(chan struct{})}
}
func (client *liveSocketClient) ID() string { return client.id }
func (client *liveSocketClient) enqueueWire(message LiveCandleServerMessage) bool {
	select {
	case <-client.done:
		return false
	case client.queue <- message:
		return true
	default:
		client.Close()
		return false
	}
}
func (client *liveSocketClient) Close() {
	client.once.Do(func() {
		close(client.done)
		_ = client.connection.Close()
	})
}
func (client *liveSocketClient) enqueueError(code LiveCandleServerMessageCode, message string) {
	client.enqueueWire(LiveCandleServerMessage{Type: Error, Code: &code, Message: &message})
}
func (client *liveSocketClient) enqueueKeyError(key kline.Key, code LiveCandleServerMessageCode, message string) {
	client.enqueueWire(keyErrorMessage(key, code, message))
}
func keyErrorMessage(key kline.Key, code LiveCandleServerMessageCode, message string) LiveCandleServerMessage {
	symbol, interval := key.Symbol, CandleInterval(key.Interval)
	return LiveCandleServerMessage{Type: Error, Code: &code, Message: &message, Symbol: &symbol, Interval: &interval}
}
func (client *liveSocketClient) writeError(code LiveCandleServerMessageCode, message string) {
	client.writeMu.Lock()
	defer client.writeMu.Unlock()
	deadline := time.Now().Add(clientWriteTimeout)
	_ = client.connection.SetWriteDeadline(deadline)
	_ = client.connection.WriteJSON(LiveCandleServerMessage{Type: Error, Code: &code, Message: &message})
	_ = client.connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, message), deadline)
}
func (client *liveSocketClient) writeLoop() {
	ticker := time.NewTicker(clientPingPeriod)
	defer ticker.Stop()
	defer client.Close()
	for {
		// A ping that is due goes before the queued messages, so slow ones in
		// a row do not hold it back.
		select {
		case <-ticker.C:
			if !client.ping() {
				return
			}
		default:
		}
		select {
		case <-client.done:
			return
		case message := <-client.queue:
			if !client.write(message) {
				return
			}
		case <-ticker.C:
			if !client.ping() {
				return
			}
		}
	}
}
func (client *liveSocketClient) ping() bool {
	client.writeMu.Lock()
	defer client.writeMu.Unlock()
	return client.connection.WriteControl(websocket.PingMessage, nil, time.Now().Add(clientWriteTimeout)) == nil
}
func (client *liveSocketClient) write(message LiveCandleServerMessage) bool {
	client.writeMu.Lock()
	defer client.writeMu.Unlock()
	_ = client.connection.SetWriteDeadline(time.Now().Add(clientWriteTimeout))
	return client.connection.WriteJSON(message) == nil
}

func liveWireMessage(message marketlive.Message) LiveCandleServerMessage {
	symbol := message.Key.Symbol
	interval := CandleInterval(message.Key.Interval)
	result := LiveCandleServerMessage{Type: LiveCandleServerMessageType(message.Kind), Symbol: &symbol, Interval: &interval}
	if message.Freshness != "" {
		value := LiveCandleServerMessageFreshness(message.Freshness)
		result.Freshness = &value
	}
	if message.Reason != "" {
		result.Message = &message.Reason
	}
	return result
}

// Hijack preserves WebSocket upgrades through request logging middleware.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	r.status = http.StatusSwitchingProtocols
	r.wroteHeader = true
	return hijacker.Hijack()
}

package httpapi

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"

	"github.com/gorilla/websocket"
)

func TestSameOrigin(t *testing.T) {
	tests := []struct {
		name   string
		host   string
		origin string
		want   bool
	}{
		{name: "same HTTPS origin", host: "scanner.example", origin: "https://scanner.example", want: true},
		{name: "same development origin", host: "127.0.0.1:3000", origin: "http://127.0.0.1:3000", want: true},
		{name: "foreign origin", host: "scanner.example", origin: "https://attacker.example", want: false},
		{name: "missing origin", host: "scanner.example", want: false},
		{name: "non HTTP scheme", host: "scanner.example", origin: "file://scanner.example", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "http://"+test.host+"/api/v1/live/candles", nil)
			request.Host = test.host
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if got := sameOrigin(request); got != test.want {
				t.Fatalf("sameOrigin() = %t, want %t", got, test.want)
			}
		})
	}
}

type liveTestAuthenticator struct{}

func (liveTestAuthenticator) Authenticate(_ context.Context, token string) (auth.User, error) {
	switch token {
	case "valid":
		return auth.User{ID: 1}, nil
	case "cst_valid":
		return auth.User{ID: 1, APIToken: true}, nil
	}
	return auth.User{}, auth.ErrUnauthenticated
}

// liveTestService accepts every client and never sends anything.
type liveTestService struct{ chart.LiveCandles }

func (liveTestService) RegisterClient(marketlive.Client) bool { return true }
func (liveTestService) RemoveClient(string)                   {}

// liveTestCharts runs live charts without subscriptions.
type liveTestCharts struct{ ChartService }

func (liveTestCharts) NewLiveClient(live chart.LiveCandles, transport chart.LiveTransport) (*chart.LiveClient, bool) {
	return new(chart.Service).NewLiveClient(live, transport)
}

// A frame reaches the socket as the snapshot or update message of its key.
func TestDeliverWritesFramesOfAKey(t *testing.T) {
	client := newLiveSocketClient("test", nil, slog.New(slog.DiscardHandler))
	key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	for version, want := range []LiveCandleServerMessageType{Snapshot, Update} {
		output := chart.Output{Frame: &chart.Frame{Snapshot: want == Snapshot}, Version: int64(version), Freshness: marketlive.FreshnessFresh}
		if !client.Deliver(key, output) {
			t.Fatal("Deliver() = false")
		}
		got := <-client.queue
		if got.Type != want || *got.Symbol != key.Symbol || *got.Interval != CandleInterval(key.Interval) || *got.Version != int64(version) || *got.Freshness != Fresh || got.Chart == nil {
			t.Fatalf("message = %+v, want %s version %d", got, want, version)
		}
	}
}

// slowConn reads bytesPerSecond.
type slowConn struct {
	net.Conn
	bytesPerSecond int
}

func (connection *slowConn) Read(buffer []byte) (int, error) {
	count, err := connection.Conn.Read(buffer)
	if connection.bytesPerSecond > 0 {
		time.Sleep(time.Duration(count) * time.Second / time.Duration(connection.bytesPerSecond))
	}
	return count, err
}

// pipeResponse hands the handler its end of a pipe.
type pipeResponse struct {
	http.ResponseWriter
	connection net.Conn
}

func (response pipeResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return response.connection, bufio.NewReadWriter(bufio.NewReader(response.connection), bufio.NewWriter(response.connection)), nil
}

// capturedCharts hands the transport of a connection to the test.
type capturedCharts struct {
	liveTestCharts
	transports chan chart.LiveTransport
}

func (charts capturedCharts) NewLiveClient(live chart.LiveCandles, transport chart.LiveTransport) (*chart.LiveClient, bool) {
	charts.transports <- transport
	return charts.liveTestCharts.NewLiveClient(live, transport)
}

// A slow client gets the long charts of a coin and its comparison and every
// update that came meanwhile, and keeps its connection, also when the ping and
// the updates after the charts wait for the network.
func TestLiveCandlesReachASlowClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const snapshots, updates, snapshotSeconds, stall = 3, 80, 25, 20 * time.Second
		charts := capturedCharts{transports: make(chan chart.LiveTransport, 1)}
		handler := newLiveCandleHandler(liveTestAuthenticator{}, liveTestService{}, charts, slog.New(slog.DiscardHandler))
		serverEnd, clientEnd := net.Pipe()
		served := make(chan struct{})
		go func() {
			defer close(served)
			request, err := http.ReadRequest(bufio.NewReader(serverEnd))
			if err != nil {
				t.Errorf("read the handshake: %v", err)
				return
			}
			handler.ServeHTTP(pipeResponse{ResponseWriter: httptest.NewRecorder(), connection: serverEnd}, request)
		}()
		slow := &slowConn{Conn: clientEnd}
		dialer := websocket.Dialer{Subprotocols: []string{liveCandleProtocol, "valid"}, NetDial: func(string, string) (net.Conn, error) { return slow, nil }}
		connection, _, err := dialer.Dial("ws://scanner.example", http.Header{"Origin": {"https://scanner.example"}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { connection.Close(); <-served }()
		transport := <-charts.transports

		key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
		candles := make([]market.Candle, 2000)
		for index := range candles {
			candles[index] = market.Candle{OpenTime: time.Now().Add(time.Duration(index) * time.Hour), Open: 1, High: 1, Low: 1, Close: 1}
		}
		page, err := chartWirePage(chart.Page{Symbol: key.Symbol, Candles: candles}, key.Interval)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		slow.bytesPerSecond = len(encoded) / snapshotSeconds
		go func() {
			for range snapshots {
				transport.Deliver(key, chart.Output{Frame: &chart.Frame{Snapshot: true, Page: chart.Page{Symbol: key.Symbol, Candles: candles}}})
			}
			for range updates {
				time.Sleep(time.Second)
				transport.Deliver(key, chart.Output{Frame: &chart.Frame{Page: chart.Page{Symbol: key.Symbol, Candles: candles[:1]}}})
			}
		}()
		started := time.Now()
		for index := range snapshots + updates {
			if index == snapshots {
				time.Sleep(stall)
			}
			// ReadJSON may leave the end of a message unread, and the stall
			// must come after the whole of it.
			_, data, err := connection.ReadMessage()
			if err != nil {
				t.Fatalf("message %d after %v: %v", index, time.Since(started), err)
			}
			var message LiveCandleServerMessage
			if err := json.Unmarshal(data, &message); err != nil {
				t.Fatal(err)
			}
			if snapshot := message.Type == Snapshot; snapshot != (index < snapshots) {
				t.Fatalf("message %d is %s", index, message.Type)
			}
		}
	})
}

// The handshake authenticates the session token offered after the live
// protocol, or the session cookie when only the live protocol is offered, so
// no unauthenticated or API token socket is ever upgraded, and other sites
// cannot use the cookie.
func TestLiveCandleHandshakeAuthenticatesSession(t *testing.T) {
	server := httptest.NewServer(newLiveCandleHandler(liveTestAuthenticator{}, liveTestService{}, liveTestCharts{}, slog.New(slog.DiscardHandler)))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	tests := []struct {
		name      string
		protocols []string
		cookie    string
		origin    string
		status    int
	}{
		{name: "session", protocols: []string{liveCandleProtocol, "valid"}, status: http.StatusSwitchingProtocols},
		{name: "missing token", protocols: []string{liveCandleProtocol}, status: http.StatusUnauthorized},
		{name: "session cookie", protocols: []string{liveCandleProtocol}, cookie: "valid", status: http.StatusSwitchingProtocols},
		{name: "offered token wins over cookie", protocols: []string{liveCandleProtocol, "expired"}, cookie: "valid", status: http.StatusUnauthorized},
		{name: "invalid session cookie", protocols: []string{liveCandleProtocol}, cookie: "expired", status: http.StatusUnauthorized},
		{name: "session cookie from another site", protocols: []string{liveCandleProtocol}, cookie: "valid", origin: "https://attacker.example", status: http.StatusForbidden},
		{name: "unknown protocol", protocols: []string{"other", "valid"}, status: http.StatusUnauthorized},
		{name: "invalid token", protocols: []string{liveCandleProtocol, "expired"}, status: http.StatusUnauthorized},
		{name: "API token", protocols: []string{liveCandleProtocol, "cst_valid"}, status: http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dialer := websocket.Dialer{Subprotocols: test.protocols, HandshakeTimeout: 2 * time.Second}
			header := http.Header{"Origin": {cmp.Or(test.origin, server.URL)}}
			if test.cookie != "" {
				header.Set("Cookie", sessionCookie+"="+test.cookie)
			}
			connection, response, err := dialer.Dial(url, header)
			if response == nil {
				t.Fatalf("Dial() error = %v", err)
			}
			if response.StatusCode != test.status {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.status)
			}
			if connection != nil {
				defer connection.Close()
				if connection.Subprotocol() != liveCandleProtocol {
					t.Fatalf("subprotocol = %q, want %q", connection.Subprotocol(), liveCandleProtocol)
				}
			}
		})
	}
}

// Connection limits reject the handshake, so a client at a limit never sees
// an open socket, and a rejected or failed upgrade keeps no slot.
func TestLiveCandleHandshakeEnforcesConnectionLimits(t *testing.T) {
	tests := []struct {
		name        string
		connections int
		user        int
		origin      bool
		status      int
	}{
		{name: "user limit", connections: maxLiveConnectionsPerUser, user: maxLiveConnectionsPerUser, origin: true, status: http.StatusTooManyRequests},
		{name: "server limit", connections: maxLiveConnections, origin: true, status: http.StatusServiceUnavailable},
		{name: "failed upgrade", status: http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := newLiveCandleHandler(liveTestAuthenticator{}, liveTestService{}, liveTestCharts{}, slog.New(slog.DiscardHandler)).(*liveCandleHandler)
			handler.connections = test.connections
			if test.user > 0 {
				handler.userConnections[1] = test.user
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			header := http.Header{}
			if test.origin {
				header.Set("Origin", server.URL)
			}
			dialer := websocket.Dialer{Subprotocols: []string{liveCandleProtocol, "valid"}, HandshakeTimeout: 2 * time.Second}
			connection, response, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
			if connection != nil {
				connection.Close()
			}
			if response == nil {
				t.Fatalf("Dial() error = %v", err)
			}
			if response.StatusCode != test.status {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.status)
			}
			// Close waits for the handler, which releases its slot on return.
			server.Close()
			handler.connectionsMu.Lock()
			defer handler.connectionsMu.Unlock()
			if handler.connections != test.connections || handler.userConnections[1] != test.user {
				t.Fatalf("slots = %d (user %d), want %d (user %d)", handler.connections, handler.userConnections[1], test.connections, test.user)
			}
		})
	}
}

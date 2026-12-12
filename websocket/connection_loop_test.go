package websocket_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/auth"
	"github.com/sillen102/simba/simbaTest/assert"
	simbawebsocket "github.com/sillen102/simba/websocket"

	"github.com/coder/websocket"
)

// loopHooks describes callbacks independently of the handler variant, so the
// same connection-loop scenarios run against both Handler and AuthHandler.
type loopHooks struct {
	onConnect    func() error     // nil: no OnConnect callback
	onMessage    func() error     // required
	onError      func(error) bool // nil: no OnError callback
	onDisconnect func(error)      // required
}

func plainLoopHandler(h loopHooks) http.Handler {
	cb := simbawebsocket.Callbacks[simba.NoParams]{
		OnMessage: func(context.Context, *simbawebsocket.Connection, []byte) error { return h.onMessage() },
		OnDisconnect: func(_ context.Context, _ string, _ simba.NoParams, err error) {
			h.onDisconnect(err)
		},
	}
	if h.onConnect != nil {
		cb.OnConnect = func(context.Context, *simbawebsocket.Connection, simba.NoParams) error { return h.onConnect() }
	}
	if h.onError != nil {
		cb.OnError = func(_ context.Context, _ *simbawebsocket.Connection, err error) bool { return h.onError(err) }
	}
	return simbawebsocket.Handler(func() simbawebsocket.Callbacks[simba.NoParams] { return cb })
}

func authLoopHandler(h loopHooks) http.Handler {
	cb := simbawebsocket.AuthCallbacks[simba.NoParams, WSAuthModel]{
		OnMessage: func(context.Context, *simbawebsocket.Connection, []byte, WSAuthModel) error { return h.onMessage() },
		OnDisconnect: func(_ context.Context, _ string, _ simba.NoParams, _ WSAuthModel, err error) {
			h.onDisconnect(err)
		},
	}
	if h.onConnect != nil {
		cb.OnConnect = func(context.Context, *simbawebsocket.Connection, simba.NoParams, WSAuthModel) error {
			return h.onConnect()
		}
	}
	if h.onError != nil {
		cb.OnError = func(_ context.Context, _ *simbawebsocket.Connection, err error) bool { return h.onError(err) }
	}
	bearer := auth.BearerAuth(
		func(context.Context, string) (WSAuthModel, error) { return WSAuthModel{UserID: 1}, nil },
		auth.BearerAuthConfig{Name: "BearerAuth"},
	)
	return simbawebsocket.AuthHandler(func() simbawebsocket.AuthCallbacks[simba.NoParams, WSAuthModel] { return cb }, bearer)
}

func TestConnectionLoop(t *testing.T) {
	t.Parallel()

	errConnect := errors.New("connect failed")
	errMessage := errors.New("message failed")

	scenarios := []struct {
		name        string
		connectErr  error
		messageErr  error
		withOnError bool
		client      func(ctx context.Context, conn *websocket.Conn)
		check       func(t *testing.T, onErrorCalls []error, disconnectErr error)
	}{
		{
			name:        "normal closure ends the connection without error",
			withOnError: true,
			client: func(_ context.Context, conn *websocket.Conn) {
				_ = conn.Close(websocket.StatusNormalClosure, "")
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.Equal(t, 0, len(onErrorCalls))
				assert.NoError(t, disconnectErr)
			},
		},
		{
			name:        "abnormal closure is reported to OnError and OnDisconnect",
			withOnError: true,
			client: func(_ context.Context, conn *websocket.Conn) {
				_ = conn.Close(websocket.StatusGoingAway, "bye")
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.Equal(t, 1, len(onErrorCalls))
				assert.Equal(t, websocket.StatusGoingAway, websocket.CloseStatus(onErrorCalls[0]))
				assert.Equal(t, websocket.StatusGoingAway, websocket.CloseStatus(disconnectErr))
			},
		},
		{
			name: "abnormal closure without OnError is reported to OnDisconnect",
			client: func(_ context.Context, conn *websocket.Conn) {
				_ = conn.Close(websocket.StatusGoingAway, "bye")
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.Equal(t, websocket.StatusGoingAway, websocket.CloseStatus(disconnectErr))
			},
		},
		{
			name:        "OnConnect error closes the connection before any message",
			connectErr:  errConnect,
			withOnError: true,
			client: func(ctx context.Context, conn *websocket.Conn) {
				_ = conn.Write(ctx, websocket.MessageText, []byte("hello"))
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.Equal(t, 0, len(onErrorCalls))
				assert.True(t, errors.Is(disconnectErr, errConnect), "want connect error, got %v", disconnectErr)
			},
		},
		{
			name:        "OnMessage error is passed to OnError and ends the connection",
			messageErr:  errMessage,
			withOnError: true,
			client: func(ctx context.Context, conn *websocket.Conn) {
				_ = conn.Write(ctx, websocket.MessageText, []byte("hello"))
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.Equal(t, 1, len(onErrorCalls))
				assert.True(t, errors.Is(onErrorCalls[0], errMessage), "want message error, got %v", onErrorCalls[0])
				assert.True(t, errors.Is(disconnectErr, errMessage), "want message error, got %v", disconnectErr)
			},
		},
		{
			name:       "OnMessage error without OnError ends the connection",
			messageErr: errMessage,
			client: func(ctx context.Context, conn *websocket.Conn) {
				_ = conn.Write(ctx, websocket.MessageText, []byte("hello"))
			},
			check: func(t *testing.T, onErrorCalls []error, disconnectErr error) {
				assert.True(t, errors.Is(disconnectErr, errMessage), "want message error, got %v", disconnectErr)
			},
		},
	}

	variants := map[string]func(loopHooks) http.Handler{
		"Handler":     plainLoopHandler,
		"AuthHandler": authLoopHandler,
	}

	for variantName, newHandler := range variants {
		for _, sc := range scenarios {
			t.Run(variantName+"/"+sc.name, func(t *testing.T) {
				t.Parallel()

				var mu sync.Mutex
				var onErrorCalls []error
				disconnected := make(chan error, 1)

				hooks := loopHooks{
					onMessage:    func() error { return sc.messageErr },
					onDisconnect: func(err error) { disconnected <- err },
				}
				if sc.connectErr != nil {
					hooks.onConnect = func() error { return sc.connectErr }
				}
				if sc.withOnError {
					hooks.onError = func(err error) bool {
						mu.Lock()
						defer mu.Unlock()
						onErrorCalls = append(onErrorCalls, err)
						return false
					}
				}

				server := httptest.NewServer(newHandler(hooks))
				defer server.Close()

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				conn, _, err := websocket.Dial(ctx, "ws"+server.URL[4:], &websocket.DialOptions{
					HTTPHeader: http.Header{"Authorization": {"Bearer token"}},
				})
				assert.NoError(t, err)
				defer conn.CloseNow()

				sc.client(ctx, conn)

				select {
				case disconnectErr := <-disconnected:
					mu.Lock()
					defer mu.Unlock()
					sc.check(t, onErrorCalls, disconnectErr)
				case <-ctx.Done():
					t.Fatal("OnDisconnect was not called")
				}
			})
		}
	}
}

package simba_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/settings"
	"github.com/sillen102/simba/simbaContext"
	"github.com/sillen102/simba/simbaTest/assert"
)

func TestDefaultApplication(t *testing.T) {
	t.Parallel()

	handler := func(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
		return &simba.Response[simba.NoBody]{Status: http.StatusOK}, nil
	}

	app := simba.Default()
	app.Router.GET("/test", simba.Handle(handler))

	t.Run("creates default application", func(t *testing.T) {
		assert.Assert(t, app != nil)
		assert.Assert(t, app.Server != nil)
		assert.Assert(t, app.Router != nil)
		assert.Assert(t, app.Settings != nil)
	})

	t.Run("adds default endpoints", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		w := httptest.NewRecorder()

		app.Router.Mux.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
		assert.Equal(t, "{\"status\":\"ok\"}", w.Body.String())
	})

	t.Run("applies default middleware", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()

		app.Router.Mux.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		// Check if the middleware is applied by verifying the presence of a request ID header
		assert.Assert(t, w.Header().Get(simbaContext.TraceIDHeader) != "")
	})
}

func TestNewApplication(t *testing.T) {
	t.Parallel()

	t.Run("creates new application with provided Simba", func(t *testing.T) {
		opts := []settings.Option{
			settings.WithServerHost("localhost"),
			settings.WithServerPort(8080),
		}
		app := simba.New(opts...)

		assert.Assert(t, app != nil)
		assert.Assert(t, app.Server != nil)
		assert.Assert(t, app.Router != nil)
		assert.Assert(t, app.Settings != nil)
		assert.Equal(t, "localhost:8080", app.Server.Addr)
	})
}

func TestApplicationRegisterShutdownHook(t *testing.T) {
	t.Parallel()

	t.Run("runs registered hooks during stop", func(t *testing.T) {
		app := simba.New()

		var order []string
		app.RegisterShutdownHook(func(ctx context.Context) error {
			order = append(order, "first")
			return nil
		})
		app.RegisterShutdownHook(func(ctx context.Context) error {
			order = append(order, "second")
			return nil
		})

		err := app.Stop()
		assert.Nil(t, err)
		assert.Equal(t, 2, len(order))
		assert.Equal(t, "first", order[0])
		assert.Equal(t, "second", order[1])
	})

	t.Run("returns hook errors", func(t *testing.T) {
		app := simba.New()
		expectedErr := errors.New("shutdown failed")

		app.RegisterShutdownHook(func(ctx context.Context) error {
			return expectedErr
		})

		err := app.Stop()
		assert.Assert(t, err != nil)
		assert.Assert(t, errors.Is(err, expectedErr))
	})

	t.Run("accepts function without context and error", func(t *testing.T) {
		app := simba.New()
		called := false

		app.RegisterShutdownHook(func() {
			called = true
		})

		err := app.Stop()
		assert.Nil(t, err)
		assert.Assert(t, called)
	})

	t.Run("accepts function with context only", func(t *testing.T) {
		app := simba.New()
		called := false

		app.RegisterShutdownHook(func(ctx context.Context) {
			called = ctx != nil
		})

		err := app.Stop()
		assert.Nil(t, err)
		assert.Assert(t, called)
	})

	t.Run("accepts function with arbitrary parameters", func(t *testing.T) {
		app := simba.New()
		var got int

		app.RegisterShutdownHook(func(v int) {
			got = v
		})

		err := app.Stop()
		assert.Nil(t, err)
		assert.Equal(t, 0, got)
	})

	t.Run("panics when hook is not a function", func(t *testing.T) {
		app := simba.New()

		defer func() {
			assert.Assert(t, recover() != nil)
		}()

		app.RegisterShutdownHook("invalid")
	})
}

type fakeTelemetry struct {
	simba.NoOpTelemetryProvider
	err    error
	called bool
}

func (f *fakeTelemetry) Shutdown(context.Context) error {
	f.called = true
	return f.err
}

// closeErrListener reports err when it is closed.
type closeErrListener struct {
	net.Listener
	err error
}

func (l closeErrListener) Close() error {
	_ = l.Listener.Close()
	return l.err
}

func TestStop(t *testing.T) {
	t.Parallel()

	t.Run("shuts down the telemetry provider", func(t *testing.T) {
		app := simba.New()
		tp := &fakeTelemetry{}
		app.SetTelemetryProvider(tp)

		assert.NoError(t, app.Stop())
		assert.True(t, tp.called)
	})

	t.Run("returns the telemetry shutdown error", func(t *testing.T) {
		app := simba.New()
		tpErr := errors.New("telemetry down")
		app.SetTelemetryProvider(&fakeTelemetry{err: tpErr})

		assert.True(t, errors.Is(app.Stop(), tpErr))
	})

	t.Run("skips a nil telemetry provider", func(t *testing.T) {
		app := simba.New()
		app.SetTelemetryProvider(nil)

		assert.NoError(t, app.Stop())
	})

	t.Run("waits for in-flight requests", func(t *testing.T) {
		app := simba.New()
		started, release := make(chan struct{}), make(chan struct{})
		app.Router.HandleHTTP(http.MethodGet, "/slow", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			w.WriteHeader(http.StatusOK)
		}))
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		go func() { _ = app.Server.Serve(ln) }()

		status := make(chan int, 1)
		go func() {
			resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
			if err != nil {
				status <- 0
				return
			}
			_ = resp.Body.Close()
			status <- resp.StatusCode
		}()
		<-started
		time.AfterFunc(50*time.Millisecond, func() { close(release) })

		assert.NoError(t, app.Stop())
		assert.Equal(t, http.StatusOK, <-status)
	})

	t.Run("returns the server shutdown error", func(t *testing.T) {
		app := simba.New()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		closeErr := errors.New("listener close failed")
		served := make(chan error, 1)
		go func() { served <- app.Server.Serve(closeErrListener{Listener: ln, err: closeErr}) }()

		// A served request proves Serve is tracking the listener before Stop runs.
		resp, err := http.Get("http://" + ln.Addr().String() + "/health")
		assert.NoError(t, err)
		_ = resp.Body.Close()

		assert.True(t, errors.Is(app.Stop(), closeErr))
		assert.True(t, errors.Is(<-served, http.ErrServerClosed))
	})
}

// syncBuffer is a bytes.Buffer safe for the concurrent writes of a logger.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRun(t *testing.T) {
	t.Parallel()

	newApp := func(logs *syncBuffer) *simba.Application {
		app := simba.New(settings.WithLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
		app.Server.Addr = "127.0.0.1:0"
		return app
	}

	t.Run("serves until the context is cancelled, then shuts down", func(t *testing.T) {
		logs := &syncBuffer{}
		app := newApp(logs)
		tp := &fakeTelemetry{}
		app.SetTelemetryProvider(tp)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			app.Run(ctx)
			close(done)
		}()

		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(logs.String(), "OpenAPI documentation generated") && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		cancel()
		<-done

		assert.True(t, strings.Contains(logs.String(), "OpenAPI documentation generated"))
		assert.True(t, strings.Contains(logs.String(), "shutting down server..."))
		assert.True(t, tp.called)
	})

	t.Run("panics when shutdown fails", func(t *testing.T) {
		logs := &syncBuffer{}
		app := newApp(logs)
		tpErr := errors.New("telemetry down")
		app.SetTelemetryProvider(&fakeTelemetry{err: tpErr})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		defer func() {
			err, _ := recover().(error)
			assert.True(t, errors.Is(err, tpErr))
			assert.True(t, strings.Contains(logs.String(), "error shutting down server"))
		}()
		app.Run(ctx)
	})
}

// TestRunPanicsWhenServerCannotListen runs itself in a subprocess, because the failed listen panics in
// a goroutine and so takes the whole process down.
func TestRunPanicsWhenServerCannotListen(t *testing.T) {
	if os.Getenv("SIMBA_LISTEN_FAIL") == "1" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		app := simba.New()
		app.Server.Addr = ln.Addr().String() // already in use
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Run(ctx) // returns, instead of panicking, only if the listen error is swallowed
		return
	}
	t.Parallel()

	cmd := exec.Command(os.Args[0], "-test.run=^TestRunPanicsWhenServerCannotListen$")
	cmd.Env = append(os.Environ(), "SIMBA_LISTEN_FAIL=1")
	out, err := cmd.CombinedOutput()

	var exitErr *exec.ExitError
	assert.True(t, errors.As(err, &exitErr))
	assert.True(t, strings.Contains(string(out), "error starting server"))
}

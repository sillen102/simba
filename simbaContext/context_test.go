package simbaContext_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/sillen102/simba/simbaContext"
)

func TestNewContextCopier(t *testing.T) {
	t.Parallel()

	type testKey string
	src := context.WithValue(context.Background(), testKey("key"), "value")
	copier := simbaContext.NewContextCopier(src)

	if copier == nil {
		t.Fatal("NewContextCopier returned nil")
	}
}

func TestContextCopier_WithTraceID(t *testing.T) {
	t.Parallel()

	src := simbaContext.WithTraceID(context.Background(), "test-trace-123")
	copier := simbaContext.NewContextCopier(src).WithTraceID()
	dst := copier.Build()

	if got := simbaContext.GetTraceID(dst); got != "test-trace-123" {
		t.Errorf("GetTraceID() = %q, want %q", got, "test-trace-123")
	}
}

func TestContextCopier_WithLogger(t *testing.T) {
	t.Parallel()

	logger := slog.Default()
	src := context.WithValue(context.Background(), simbaContext.LoggerKey, logger)
	copier := simbaContext.NewContextCopier(src).WithLogger()
	dst := copier.Build()

	if got, ok := dst.Value(simbaContext.LoggerKey).(*slog.Logger); !ok || got != logger {
		t.Errorf("logger was not copied correctly")
	}
}

func TestContextCopier_WithTimeout(t *testing.T) {
	t.Parallel()

	t.Run("context cancels after timeout", func(t *testing.T) {
		src := context.Background()
		ctx := simbaContext.NewContextCopier(src).
			WithTimeout(50 * time.Millisecond).
			Build()

		// Context should not be cancelled immediately
		select {
		case <-ctx.Done():
			t.Error("context cancelled immediately")
		default:
		}

		// Wait for timeout to expire
		time.Sleep(100 * time.Millisecond)

		// Context should now be cancelled
		select {
		case <-ctx.Done():
			if err := ctx.Err(); err != context.DeadlineExceeded {
				t.Errorf("expected context.DeadlineExceeded, got %v", err)
			}
		default:
			t.Error("context not cancelled after timeout")
		}
	})
}

func TestCopyDefault(t *testing.T) {
	t.Parallel()

	t.Run("copies trace ID and logger", func(t *testing.T) {
		// Create source context with trace ID and logger
		logger := slog.Default()
		src := simbaContext.WithTraceID(context.Background(), "test-trace-123")
		src = context.WithValue(src, simbaContext.LoggerKey, logger)

		// Copy the context
		copied := simbaContext.CopyDefault(src)

		// Verify trace ID was copied
		if got := simbaContext.GetTraceID(copied); got != "test-trace-123" {
			t.Errorf("GetTraceID() = %q, want %q", got, "test-trace-123")
		}

		// Verify logger was copied
		if got, ok := copied.Value(simbaContext.LoggerKey).(*slog.Logger); !ok || got != logger {
			t.Errorf("logger was not copied correctly")
		}
	})

	t.Run("returns background context when source has no values", func(t *testing.T) {
		src := context.Background()
		copied := simbaContext.CopyDefault(src)

		// Verify trace ID is empty
		if got := simbaContext.GetTraceID(copied); got != "" {
			t.Errorf("GetTraceID() = %q, want empty string", got)
		}
	})
}

func TestContextCopier_WithValue(t *testing.T) {
	t.Parallel()

	type testKey string
	src := context.WithValue(context.Background(), testKey("key"), "value")
	dst := simbaContext.NewContextCopier(src).WithValue(testKey("key")).Build()

	if got := dst.Value(testKey("key")); got != "value" {
		t.Errorf("Value() = %v, want %q", got, "value")
	}
}

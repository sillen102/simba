package middleware

import (
	"log/slog"
	"testing"
	"time"

	"github.com/sillen102/simba/simbaTest/assert"
)

func TestRoundDuration(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 1.235, roundDuration(1234567*time.Nanosecond))
	assert.Equal(t, 2000.0, roundDuration(2*time.Second))
}

// Not parallel: pathLogLevels is a package-level map read by other tests.
func TestSetPathLogLevel(t *testing.T) {
	const path = "/internal-test-level"

	SetPathLogLevel(path, slog.LevelDebug)
	assert.Equal(t, slog.LevelDebug, pathLogLevels[path])

	SetPathLogLevel(path, slog.LevelInfo)
	_, ok := pathLogLevels[path]
	assert.False(t, ok)
}

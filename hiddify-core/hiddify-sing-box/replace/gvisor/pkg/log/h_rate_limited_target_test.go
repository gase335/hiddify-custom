package log

import (
	"testing"
	"time"
)

type countingEmitter struct{ n int }

func (c *countingEmitter) Emit(int, Level, time.Time, string, ...any) { c.n++ }

// A rate-limited logger made before SetTarget, as the package-level ones in
// tcpip are, must write to the new target and not to stderr.
func TestBasicRateLimitedLoggerFollowsSetTarget(t *testing.T) {
	old := Log()
	defer log.Store(old)

	rl := BasicRateLimitedLogger(time.Minute)
	target := &countingEmitter{}
	SetTarget(target)
	rl.Infof("martian")
	if target.n != 1 {
		t.Fatalf("new target got %d messages, want 1", target.n)
	}
}

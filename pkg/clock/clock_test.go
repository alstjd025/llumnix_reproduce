package clock

import (
	"testing"
	"time"
)

func TestDefaultIsWallClockAndSetNilRestoresIt(t *testing.T) {
	check := func(when string) {
		before := time.Now()
		got := Now()
		after := time.Now()
		if got.Before(before) || got.After(after) {
			t.Fatalf("%s: Now() = %v, not between %v and %v", when, got, before, after)
		}
	}
	check("default")

	fixed := time.UnixMilli(1_700_000_123_456)
	Set(func() time.Time { return fixed })
	if Now() != fixed || NowMillis() != 1_700_000_123_456 {
		t.Fatalf("injected clock not used: %v", Now())
	}
	Set(nil)
	check("after Set(nil)")
}

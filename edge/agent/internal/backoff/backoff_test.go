package backoff

import (
	"testing"
	"time"
)

func TestGrowsToMaxWithJitter(t *testing.T) {
	b := Default()
	if d := b.Next(); d < 800*time.Millisecond || d > 1200*time.Millisecond {
		t.Fatalf("first delay %v", d)
	}
	for range 30 {
		b.Next()
	}
	if d := b.Next(); d < 240*time.Second || d > 360*time.Second {
		t.Fatalf("capped delay %v", d)
	}
	b.Reset()
	if d := b.Next(); d > 1200*time.Millisecond {
		t.Fatalf("after reset %v", d)
	}
}

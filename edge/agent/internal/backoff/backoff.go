// Package backoff gives exponential reconnect delays with jitter.
package backoff

import (
	"math/rand/v2"
	"time"
)

// Backoff doubles from Base up to Max; each delay is scaled by 0.8-1.2.
type Backoff struct {
	Base, Max time.Duration
	attempt   int
}

// Default is the protocol's reconnect schedule: 1 s to 5 min.
func Default() *Backoff { return &Backoff{Base: time.Second, Max: 5 * time.Minute} }

func (b *Backoff) Next() time.Duration {
	d := b.Base
	for i := 0; i < b.attempt && d < b.Max; i++ {
		d *= 2
	}
	d = min(d, b.Max)
	b.attempt++
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

func (b *Backoff) Reset() { b.attempt = 0 }

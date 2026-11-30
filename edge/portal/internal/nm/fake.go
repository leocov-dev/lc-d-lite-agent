package nm

import (
	"context"
	"sync"
	"time"
)

// Fake is an in-memory WiFi for tests and -dev-fake-network.
type Fake struct {
	mu         sync.Mutex
	Networks   []Network
	ConnectErr error         // returned by ConnectCandidate
	Delay      time.Duration // simulated time per ConnectCandidate
	Calls      []string
	APUp       bool
	APSSID     string
	Candidate  *Credentials
	Client     *Credentials // promoted profile
}

func (f *Fake) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, s)
}

func (f *Fake) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Calls...)
}

func (f *Fake) Scan(context.Context) ([]Network, error) {
	f.record("scan")
	return append([]Network(nil), f.Networks...), nil
}

func (f *Fake) StartAP(_ context.Context, ssid string) error {
	f.record("start-ap")
	f.mu.Lock()
	f.APUp, f.APSSID = true, ssid
	f.mu.Unlock()
	return nil
}

func (f *Fake) StopAP(context.Context) error {
	f.record("stop-ap")
	f.mu.Lock()
	f.APUp = false
	f.mu.Unlock()
	return nil
}

func (f *Fake) DeleteAP(context.Context) error {
	f.record("delete-ap")
	f.mu.Lock()
	f.APUp = false
	f.mu.Unlock()
	return nil
}

func (f *Fake) ConnectCandidate(ctx context.Context, c Credentials, _ time.Duration) error {
	f.record("connect-candidate")
	if err := ValidateCredentials(c); err != nil {
		return err
	}
	select {
	case <-time.After(f.Delay):
	case <-ctx.Done():
		return ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Candidate = &c
	return f.ConnectErr
}

func (f *Fake) DeleteCandidate(context.Context) error {
	f.record("delete-candidate")
	f.mu.Lock()
	f.Candidate = nil
	f.mu.Unlock()
	return nil
}

func (f *Fake) PromoteCandidate(context.Context) error {
	f.record("promote-candidate")
	f.mu.Lock()
	f.Client, f.Candidate = f.Candidate, nil
	f.mu.Unlock()
	return nil
}

package network

import (
	"context"
	"crypto/tls"
	"net/http/httptrace"
	"net/netip"
	"sync"
	"time"
)

// Timings explains where a check spent its time. DNS, connect and TLS are the
// durations of those phases; FirstByteMs is cumulative from the start of the
// check, so it includes them. Total duration lives on Result. A nil field means
// the phase did not apply (DNS for a literal IP, TLS for plain HTTP) or was not
// reached before the check ended. Scheduler delay and worker startup are
// excluded because timing starts inside the probe.
type Timings struct {
	DNSMs       *int `json:"dnsMs,omitempty"`
	ConnectMs   *int `json:"connectMs,omitempty"`
	TLSMs       *int `json:"tlsMs,omitempty"`
	FirstByteMs *int `json:"firstByteMs,omitempty"`
}

type recorder struct {
	addresses                              []netip.Addr
	mu                                     sync.Mutex
	start                                  time.Time
	dnsStart, dnsDone, connStart, connDone time.Time
	tlsStart, tlsDone, firstByte           time.Time
}

type recorderKey struct{}

type tlsState = tls.ConnectionState

func withRecorder(ctx context.Context, start time.Time) (context.Context, *recorder) {
	r := &recorder{start: start}
	ctx = context.WithValue(ctx, recorderKey{}, r)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeStart:    func() { r.mark(&r.tlsStart) },
		TLSHandshakeDone:     func(_ tlsState, _ error) { r.mark(&r.tlsDone) },
		GotFirstResponseByte: func() { r.mark(&r.firstByte) },
	}), r
}

// mark is a no-op without a recorder, so webhook deliveries are unaffected.
func mark(ctx context.Context, field func(*recorder) *time.Time) {
	if r, ok := ctx.Value(recorderKey{}).(*recorder); ok {
		r.mark(field(r))
	}
}

func (r *recorder) mark(t *time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t.IsZero() {
		*t = time.Now()
	}
}

func span(from, to time.Time) *int {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return nil
	}
	ms := int(to.Sub(from).Round(time.Millisecond).Milliseconds())
	return &ms
}

func (r *recorder) timings() *Timings {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := Timings{
		DNSMs:       span(r.dnsStart, r.dnsDone),
		ConnectMs:   span(r.connStart, r.connDone),
		TLSMs:       span(r.tlsStart, r.tlsDone),
		FirstByteMs: span(r.start, r.firstByte),
	}
	if t == (Timings{}) {
		return nil
	}
	return &t
}

// Valid reports whether every phase fits inside the total duration.
func (t *Timings) Valid(total int) bool {
	for _, v := range []*int{t.DNSMs, t.ConnectMs, t.TLSMs, t.FirstByteMs} {
		if v != nil && (*v < 0 || *v > total) {
			return false
		}
	}
	return true
}

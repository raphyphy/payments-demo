package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Test card numbers understood by the simulator (modelled on Stripe's).
const (
	PANOK                = "4242424242424242" // always succeeds
	PANDoNotHonor        = "4000000000000002" // authorize -> declined do_not_honor
	PANInsufficientFunds = "4000000000009995" // authorize -> declined insufficient_funds
	PANStolen            = "4000000000009987" // authorize -> declined stolen_card
	PANExpiredAtGateway  = "4000000000000069" // authorize -> declined expired_card
	PANUnknownOutcome    = "4000000000000259" // first authorize per key: effect recorded, caller sees a timeout
)

type simCard struct {
	pan      string
	expMonth int
	expYear  int
}

type simResult struct {
	ref string
	err error
}

// Sim is an in-memory gateway for local runs and tests. It is safe for
// concurrent use and honours idempotency keys.
type Sim struct {
	mu      sync.Mutex
	now     func() time.Time
	tokens  map[string]simCard
	results map[string]simResult // idempotency key -> outcome
	calls   map[string]int       // op -> number of calls that actually moved money
	seq     int

	// BeforeAuthorize, if set, runs before each Authorize (tests use it to block).
	BeforeAuthorize func(ctx context.Context)
}

// NewSim returns a simulator. now may be nil.
func NewSim(now func() time.Time) *Sim {
	if now == nil {
		now = time.Now
	}
	return &Sim{now: now, tokens: map[string]simCard{}, results: map[string]simResult{}, calls: map[string]int{}}
}

// Calls returns how many times op ("authorize", "capture", "refund") actually
// took effect, ignoring idempotent replays.
func (s *Sim) Calls(op string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[op]
}

// VaultContains reports whether the simulator vault holds the PAN. Tests use
// it to prove the number went to the vault.
func (s *Sim) VaultContains(pan string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.tokens {
		if c.pan == pan {
			return true
		}
	}
	return false
}

func (s *Sim) newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	s.seq++
	return fmt.Sprintf("%s_%s%d", prefix, hex.EncodeToString(b), s.seq)
}

func (s *Sim) Tokenize(_ context.Context, c CardData) (Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID("tok")
	s.tokens[id] = simCard{pan: c.Number, expMonth: c.ExpMonth, expYear: c.ExpYear}
	last4 := c.Number[len(c.Number)-4:]
	return Token{ID: id, Last4: last4, ExpMonth: c.ExpMonth, ExpYear: c.ExpYear}, nil
}

func (s *Sim) DeleteToken(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, id)
	return nil
}

func (s *Sim) Authorize(ctx context.Context, r AuthorizeRequest) (string, error) {
	if s.BeforeAuthorize != nil {
		s.BeforeAuthorize(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if res, ok := s.results[r.IdempotencyKey]; ok {
		return res.ref, res.err
	}
	card, ok := s.tokens[r.Token]
	if !ok {
		return "", &DeclineError{Code: "invalid_token"}
	}
	var res simResult
	switch {
	case card.pan == PANDoNotHonor:
		res.err = &DeclineError{Code: "do_not_honor"}
	case card.pan == PANInsufficientFunds:
		res.err = &DeclineError{Code: "insufficient_funds"}
	case card.pan == PANStolen:
		res.err = &DeclineError{Code: "stolen_card"}
	case card.pan == PANExpiredAtGateway || cardExpired(card, s.now()):
		res.err = &DeclineError{Code: "expired_card"}
	default:
		res.ref = s.newID("auth")
		s.calls["authorize"]++
	}
	s.results[r.IdempotencyKey] = res
	if card.pan == PANUnknownOutcome && res.err == nil {
		// The charge took effect, but the caller never hears back. A retry with
		// the same key hits the replay path above and gets the recorded result.
		return "", ErrUnknownOutcome
	}
	return res.ref, res.err
}

func cardExpired(c simCard, now time.Time) bool {
	n := now.UTC()
	if c.expYear != n.Year() {
		return c.expYear < n.Year()
	}
	return c.expMonth < int(n.Month())
}

func (s *Sim) Capture(_ context.Context, r CaptureRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res, ok := s.results[r.IdempotencyKey]; ok {
		return res.err
	}
	s.results[r.IdempotencyKey] = simResult{}
	s.calls["capture"]++
	return nil
}

func (s *Sim) Refund(_ context.Context, r RefundRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res, ok := s.results[r.IdempotencyKey]; ok {
		return res.ref, res.err
	}
	res := simResult{ref: s.newID("re")}
	s.results[r.IdempotencyKey] = res
	s.calls["refund"]++
	return res.ref, nil
}

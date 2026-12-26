// Package gateway defines the payment gateway port. The card number goes to
// the gateway vault and comes back as a token; we never persist it.
package gateway

import (
	"context"
	"errors"
	"fmt"
)

// ErrUnknownOutcome means the call may or may not have taken effect (timeout,
// connection reset). Callers must retry with the same idempotency key.
var ErrUnknownOutcome = errors.New("gateway: unknown outcome")

// DeclineError is a definitive refusal from the gateway.
type DeclineError struct{ Code string }

func (e *DeclineError) Error() string { return fmt.Sprintf("gateway declined: %s", e.Code) }

// CardData is raw card data, passed straight to the vault.
type CardData struct {
	Number   string
	ExpMonth int
	ExpYear  int
	CVC      string
}

// Token is what the vault gives back for a card.
type Token struct {
	ID       string
	Brand    string
	Last4    string
	ExpMonth int
	ExpYear  int
}

type AuthorizeRequest struct {
	IdempotencyKey string
	Token          string
	Amount         int64
	Currency       string
}

type CaptureRequest struct {
	IdempotencyKey string
	Ref            string
	Amount         int64
	Currency       string
}

type RefundRequest struct {
	IdempotencyKey string
	Ref            string
	Amount         int64
	Currency       string
}

// Gateway is the port to the card network. Every money-moving call takes an
// idempotency key; repeating a call with the same key must not move money twice.
type Gateway interface {
	Tokenize(ctx context.Context, c CardData) (Token, error)
	DeleteToken(ctx context.Context, tokenID string) error
	Authorize(ctx context.Context, r AuthorizeRequest) (ref string, err error)
	Capture(ctx context.Context, r CaptureRequest) error
	Refund(ctx context.Context, r RefundRequest) (ref string, err error)
}

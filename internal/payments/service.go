package payments

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"payments-demo/internal/gateway"
	"payments-demo/internal/ledger"
	"payments-demo/internal/money"
)

var (
	ErrInvalidInput    = errors.New("payments: invalid input")
	ErrCardInvalid     = errors.New("payments: invalid card")
	ErrCardExpired     = errors.New("payments: card expired")
	ErrCardDuplicate   = errors.New("payments: card already saved")
	ErrCardNotFound    = errors.New("payments: card not found")
	ErrPaymentNotFound = errors.New("payments: payment not found")
	ErrInvalidState    = errors.New("payments: invalid state for this operation")
	ErrRefundExceeds   = errors.New("payments: refund exceeds captured amount")
	ErrDeclined        = errors.New("payments: declined")
	ErrUnknownOutcome  = gateway.ErrUnknownOutcome
)

// DuplicateCardError carries the ID of the card that is already saved.
type DuplicateCardError struct{ ExistingID string }

func (e *DuplicateCardError) Error() string {
	return fmt.Sprintf("%v (card %s)", ErrCardDuplicate, e.ExistingID)
}
func (e *DuplicateCardError) Is(t error) bool { return t == ErrCardDuplicate }

// DeclinedError is a gateway decline that did not produce a FAILED payment
// (e.g. a capture decline).
type DeclinedError struct{ Reason FailureReason }

func (e *DeclinedError) Error() string   { return fmt.Sprintf("%v: %s", ErrDeclined, e.Reason) }
func (e *DeclinedError) Is(t error) bool { return t == ErrDeclined }

// Card is a saved card as exposed to clients. It has no number and no token.
type Card struct {
	ID         string    `json:"id"`
	CustomerID string    `json:"customer_id"`
	Brand      string    `json:"brand"`
	Last4      string    `json:"last4"`
	ExpMonth   int       `json:"exp_month"`
	ExpYear    int       `json:"exp_year"`
	CreatedAt  time.Time `json:"created_at"`
}

// CardInput is what a client submits to save a card.
type CardInput struct {
	Number   PAN    `json:"number"`
	ExpMonth int    `json:"exp_month"`
	ExpYear  int    `json:"exp_year"`
	CVC      string `json:"cvc"`
}

// Payment is a payment as exposed to clients.
type Payment struct {
	ID            string `json:"id"`
	CustomerID    string `json:"customer_id"`
	CardID        string `json:"card_id"`
	AmountMinor   int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	Status        Status `json:"status"`
	FailureReason string `json:"failure_reason,omitempty"`
	Version       int    `json:"version"`
	CapturedMinor int64  `json:"captured_minor"`
	// RefundedMinor counts succeeded refunds plus pending ones (reserved).
	RefundedMinor int64     `json:"refunded_minor"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	Refunds       []Refund  `json:"refunds,omitempty"`

	gatewayRef string
}

// Refund is a refund as exposed to clients.
type Refund struct {
	ID            string    `json:"id"`
	PaymentID     string    `json:"payment_id"`
	AmountMinor   int64     `json:"amount_minor"`
	Status        string    `json:"status"`
	FailureReason string    `json:"failure_reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// CreatePaymentInput describes a new payment. ID is chosen by the caller
// (derived from the idempotency key) so a retry resumes the same payment.
type CreatePaymentInput struct {
	ID         string
	CustomerID string
	CardID     string
	Amount     int64
	Currency   string
}

// Config configures a Service.
type Config struct {
	Pool           *pgxpool.Pool
	Ledger         *ledger.Store
	Gateway        gateway.Gateway
	GatewayName    string
	FingerprintKey []byte // HMAC key for card fingerprints, from the environment
	Now            func() time.Time
}

// Service is the payments application layer.
type Service struct {
	cfg Config
}

// NewService validates cfg and returns a Service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Pool == nil || cfg.Ledger == nil || cfg.Gateway == nil {
		return nil, fmt.Errorf("%w: pool, ledger and gateway are required", ErrInvalidInput)
	}
	if len(cfg.FingerprintKey) < 32 {
		return nil, fmt.Errorf("%w: fingerprint key must be at least 32 bytes", ErrInvalidInput)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.GatewayName == "" {
		cfg.GatewayName = "sim"
	}
	return &Service{cfg: cfg}, nil
}

// FingerprintOf returns the fingerprint of a card number, or false if the
// number is not a plausible PAN.
func (s *Service) FingerprintOf(p PAN) (string, bool) {
	n, ok := NormalisePAN(p.Reveal())
	if !ok {
		return "", false
	}
	return Fingerprint(s.cfg.FingerprintKey, n), true
}

// ---- cards ----------------------------------------------------------------

// SaveCard validates a card, sends it to the gateway vault, and stores only
// the token, display data and fingerprint.
func (s *Service) SaveCard(ctx context.Context, merchant, customer string, in CardInput) (Card, error) {
	if merchant == "" || customer == "" {
		return Card{}, fmt.Errorf("%w: customer is required", ErrInvalidInput)
	}
	num, ok := NormalisePAN(in.Number.Reveal())
	if !ok || !Luhn(num) {
		return Card{}, fmt.Errorf("%w: number", ErrCardInvalid)
	}
	if !validCVC(in.CVC) {
		return Card{}, fmt.Errorf("%w: cvc", ErrCardInvalid)
	}
	expired, err := Expired(in.ExpMonth, in.ExpYear, s.cfg.Now())
	if err != nil {
		return Card{}, fmt.Errorf("%w: %v", ErrCardInvalid, err)
	}
	if expired {
		return Card{}, ErrCardExpired
	}
	fp := Fingerprint(s.cfg.FingerprintKey, num)

	if id, found, err := s.liveCardByFingerprint(ctx, merchant, customer, fp); err != nil {
		return Card{}, err
	} else if found {
		return Card{}, &DuplicateCardError{ExistingID: id}
	}

	tok, err := s.cfg.Gateway.Tokenize(ctx, gateway.CardData{
		Number: num, ExpMonth: in.ExpMonth, ExpYear: in.ExpYear, CVC: in.CVC})
	if err != nil {
		return Card{}, fmt.Errorf("tokenize card: %w", err)
	}
	brand := Brand(num)

	tx, err := s.cfg.Pool.Begin(ctx)
	if err != nil {
		return Card{}, fmt.Errorf("begin save card: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	c := Card{CustomerID: customer, Brand: brand, Last4: tok.Last4, ExpMonth: in.ExpMonth, ExpYear: in.ExpYear}
	err = tx.QueryRow(ctx,
		`INSERT INTO cards (merchant_id, customer_id, gateway, gateway_token, brand, last4, exp_month, exp_year, fingerprint)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id, created_at`,
		merchant, customer, s.cfg.GatewayName, tok.ID, brand, tok.Last4, in.ExpMonth, in.ExpYear, fp).
		Scan(&c.ID, &c.CreatedAt)
	if isUniqueViolation(err) {
		// Lost a race with a concurrent save of the same card.
		_ = s.cfg.Gateway.DeleteToken(context.WithoutCancel(ctx), tok.ID)
		id, _, lerr := s.liveCardByFingerprint(ctx, merchant, customer, fp)
		if lerr != nil {
			return Card{}, lerr
		}
		return Card{}, &DuplicateCardError{ExistingID: id}
	}
	if err != nil {
		return Card{}, fmt.Errorf("insert card: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO card_sightings (merchant_id, fingerprint, customer_id) VALUES ($1,$2,$3)
		 ON CONFLICT DO NOTHING`, merchant, fp, customer); err != nil {
		return Card{}, fmt.Errorf("record card sighting: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Card{}, fmt.Errorf("commit save card: %w", err)
	}
	return c, nil
}

func validCVC(s string) bool {
	if len(s) < 3 || len(s) > 4 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *Service) liveCardByFingerprint(ctx context.Context, merchant, customer, fp string) (string, bool, error) {
	var id string
	err := s.cfg.Pool.QueryRow(ctx,
		`SELECT id FROM cards WHERE merchant_id=$1 AND customer_id=$2 AND fingerprint=$3 AND deleted_at IS NULL`,
		merchant, customer, fp).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("look up card by fingerprint: %w", err)
	}
	return id, true, nil
}

// ListCards returns a customer's live cards.
func (s *Service) ListCards(ctx context.Context, merchant, customer string) ([]Card, error) {
	rows, err := s.cfg.Pool.Query(ctx,
		`SELECT id, customer_id, brand, last4, exp_month, exp_year, created_at
		   FROM cards WHERE merchant_id=$1 AND customer_id=$2 AND deleted_at IS NULL
		  ORDER BY created_at, id`, merchant, customer)
	if err != nil {
		return nil, fmt.Errorf("list cards: %w", err)
	}
	defer rows.Close()
	out := []Card{}
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.ID, &c.CustomerID, &c.Brand, &c.Last4, &c.ExpMonth, &c.ExpYear, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan card: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cards: %w", err)
	}
	return out, nil
}

// DeleteCard soft-deletes a card. Payments made with it keep their history.
func (s *Service) DeleteCard(ctx context.Context, merchant, customer, cardID string) error {
	tag, err := s.cfg.Pool.Exec(ctx,
		`UPDATE cards SET deleted_at = now()
		  WHERE id=$1 AND merchant_id=$2 AND customer_id=$3 AND deleted_at IS NULL`,
		cardID, merchant, customer)
	if err != nil {
		if isInvalidUUID(err) {
			return ErrCardNotFound
		}
		return fmt.Errorf("delete card: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrCardNotFound
	}
	return nil
}

// ---- payments -------------------------------------------------------------

const paymentCols = `id, customer_id, card_id, amount_minor, currency, status, COALESCE(failure_reason,''),
	version, COALESCE(gateway_ref,''), captured_minor, refunded_minor, created_at, updated_at`

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scanPayment(row pgx.Row) (Payment, error) {
	var p Payment
	var status string
	err := row.Scan(&p.ID, &p.CustomerID, &p.CardID, &p.AmountMinor, &p.Currency, &status, &p.FailureReason,
		&p.Version, &p.gatewayRef, &p.CapturedMinor, &p.RefundedMinor, &p.CreatedAt, &p.UpdatedAt)
	p.Status = Status(status)
	return p, err
}

func (s *Service) loadPayment(ctx context.Context, q queryRower, merchant, id string) (Payment, error) {
	p, err := scanPayment(q.QueryRow(ctx,
		`SELECT `+paymentCols+` FROM payments WHERE id=$1 AND merchant_id=$2`, id, merchant))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return Payment{}, ErrPaymentNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("load payment: %w", err)
	}
	return p, nil
}

// GetPayment returns a payment with its refunds.
func (s *Service) GetPayment(ctx context.Context, merchant, id string) (Payment, error) {
	p, err := s.loadPayment(ctx, s.cfg.Pool, merchant, id)
	if err != nil {
		return Payment{}, err
	}
	rows, err := s.cfg.Pool.Query(ctx,
		`SELECT id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at
		   FROM refunds WHERE payment_id=$1 ORDER BY created_at, id`, id)
	if err != nil {
		return Payment{}, fmt.Errorf("load refunds: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r Refund
		if err := rows.Scan(&r.ID, &r.PaymentID, &r.AmountMinor, &r.Status, &r.FailureReason, &r.CreatedAt); err != nil {
			return Payment{}, fmt.Errorf("scan refund: %w", err)
		}
		p.Refunds = append(p.Refunds, r)
	}
	return p, rows.Err()
}

// CreatePayment authorises a payment with a saved card. The gateway call is
// made with no DB transaction open: the CREATED row is committed first (the
// intent), the call uses an idempotency key derived from the payment ID, and
// the result is recorded afterwards. A crash in between leaves a CREATED
// payment that a retry (same payment ID) resumes without a second charge.
//
// If the gateway declines, the payment is FAILED and returned with a nil error.
// If the outcome is unknown, the CREATED payment is returned with
// ErrUnknownOutcome.
func (s *Service) CreatePayment(ctx context.Context, merchant string, in CreatePaymentInput) (Payment, error) {
	p, err := s.loadPayment(ctx, s.cfg.Pool, merchant, in.ID)
	switch {
	case err == nil:
		if p.Status != Created {
			return p, nil // already finished: replay
		}
	case errors.Is(err, ErrPaymentNotFound):
		if p, err = s.insertPayment(ctx, merchant, in); err != nil {
			return Payment{}, err
		}
	default:
		return Payment{}, err
	}

	var token string
	var expMonth, expYear int
	if err := s.cfg.Pool.QueryRow(ctx,
		`SELECT gateway_token, exp_month, exp_year FROM cards WHERE id=$1 AND merchant_id=$2`,
		p.CardID, merchant).Scan(&token, &expMonth, &expYear); err != nil {
		return Payment{}, fmt.Errorf("load card for payment: %w", err)
	}

	// Check expiry again at charge time: the card may have expired since it was saved.
	if expired, err := Expired(expMonth, expYear, s.cfg.Now()); err != nil || expired {
		return s.transition(ctx, p.ID, Created, Failed, ReasonCardExpired, "")
	}

	ref, err := s.cfg.Gateway.Authorize(ctx, gateway.AuthorizeRequest{
		IdempotencyKey: "auth:" + p.ID, Token: token, Amount: p.AmountMinor, Currency: p.Currency})
	var decl *gateway.DeclineError
	switch {
	case errors.As(err, &decl):
		return s.transition(ctx, p.ID, Created, Failed, MapDecline(decl.Code), "")
	case errors.Is(err, gateway.ErrUnknownOutcome):
		return p, ErrUnknownOutcome
	case err != nil:
		return Payment{}, fmt.Errorf("gateway authorize: %w", err)
	}
	return s.transition(ctx, p.ID, Created, Authorized, "", ref)
}

func (s *Service) insertPayment(ctx context.Context, merchant string, in CreatePaymentInput) (Payment, error) {
	if in.Amount <= 0 || !money.ValidCurrency(in.Currency) || in.CustomerID == "" {
		return Payment{}, fmt.Errorf("%w: amount, currency and customer are required", ErrInvalidInput)
	}
	var cardOK bool
	err := s.cfg.Pool.QueryRow(ctx,
		`SELECT true FROM cards WHERE id=$1 AND merchant_id=$2 AND customer_id=$3 AND deleted_at IS NULL`,
		in.CardID, merchant, in.CustomerID).Scan(&cardOK)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return Payment{}, ErrCardNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("check card: %w", err)
	}
	if _, err := s.cfg.Pool.Exec(ctx,
		`INSERT INTO payments (id, merchant_id, customer_id, card_id, amount_minor, currency, status)
		 VALUES ($1,$2,$3,$4,$5,$6,'CREATED') ON CONFLICT (id) DO NOTHING`,
		in.ID, merchant, in.CustomerID, in.CardID, in.Amount, in.Currency); err != nil {
		return Payment{}, fmt.Errorf("insert payment: %w", err)
	}
	return s.loadPayment(ctx, s.cfg.Pool, merchant, in.ID)
}

// transition moves a payment from -> to if it is still in from. If another
// request already moved it to the same target, that result is returned.
func (s *Service) transition(ctx context.Context, id string, from, to Status, reason FailureReason, ref string) (Payment, error) {
	if !CanTransition(from, to) {
		return Payment{}, fmt.Errorf("%w: %s -> %s", ErrInvalidState, from, to)
	}
	p, err := scanPayment(s.cfg.Pool.QueryRow(ctx,
		`UPDATE payments SET status=$3, failure_reason=NULLIF($4,''),
		        gateway_ref=COALESCE(NULLIF($5,''), gateway_ref), version=version+1, updated_at=now()
		  WHERE id=$1 AND status=$2 RETURNING `+paymentCols, id, string(from), string(to), string(reason), ref))
	if errors.Is(err, pgx.ErrNoRows) {
		var cur Payment
		cur, err = scanPayment(s.cfg.Pool.QueryRow(ctx, `SELECT `+paymentCols+` FROM payments WHERE id=$1`, id))
		if err != nil {
			return Payment{}, fmt.Errorf("reload payment: %w", err)
		}
		if cur.Status == to {
			return cur, nil
		}
		return Payment{}, fmt.Errorf("%w: payment is %s", ErrInvalidState, cur.Status)
	}
	if err != nil {
		return Payment{}, fmt.Errorf("transition payment: %w", err)
	}
	return p, nil
}

// Capture captures the full authorised amount. It is safe to call twice.
func (s *Service) Capture(ctx context.Context, merchant, id string) (Payment, error) {
	p, err := s.loadPayment(ctx, s.cfg.Pool, merchant, id)
	if err != nil {
		return Payment{}, err
	}
	switch p.Status {
	case Captured, Settled:
		return p, nil
	case Authorized:
	default:
		return Payment{}, fmt.Errorf("%w: cannot capture a %s payment", ErrInvalidState, p.Status)
	}

	err = s.cfg.Gateway.Capture(ctx, gateway.CaptureRequest{
		IdempotencyKey: "capture:" + p.ID, Ref: p.gatewayRef, Amount: p.AmountMinor, Currency: p.Currency})
	var decl *gateway.DeclineError
	switch {
	case errors.As(err, &decl):
		return p, &DeclinedError{Reason: MapDecline(decl.Code)}
	case errors.Is(err, gateway.ErrUnknownOutcome):
		return p, ErrUnknownOutcome
	case err != nil:
		return Payment{}, fmt.Errorf("gateway capture: %w", err)
	}

	tx, err := s.cfg.Pool.Begin(ctx)
	if err != nil {
		return Payment{}, fmt.Errorf("begin capture: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	captured, err := scanPayment(tx.QueryRow(ctx,
		`UPDATE payments SET status='CAPTURED', captured_minor=amount_minor, version=version+1, updated_at=now()
		  WHERE id=$1 AND merchant_id=$2 AND status='AUTHORIZED' RETURNING `+paymentCols, id, merchant))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		return s.loadPayment(ctx, s.cfg.Pool, merchant, id) // a concurrent capture won
	}
	if err != nil {
		return Payment{}, fmt.Errorf("mark captured: %w", err)
	}
	if _, err := ledger.PostTx(ctx, tx, ledger.Txn{
		PaymentID: id, Kind: "capture", SourceRef: id,
		Entries: []ledger.Entry{
			{Account: AccountGatewayReceivable, Direction: ledger.Debit, Amount: captured.AmountMinor, Currency: captured.Currency},
			{Account: AccountMerchantPayable(merchant), Direction: ledger.Credit, Amount: captured.AmountMinor, Currency: captured.Currency},
		}}); err != nil {
		return Payment{}, fmt.Errorf("post capture to ledger: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, ledger.MapError("commit capture", err)
	}
	return captured, nil
}

// Ledger accounts used by payments.
const AccountGatewayReceivable = "gateway_receivable"

// AccountMerchantPayable is what we owe a merchant.
func AccountMerchantPayable(merchant string) string { return "merchant_payable:" + merchant }

// Refund refunds part or all of the captured amount.
//
// The refunded amount is reserved in the payments row (under a row lock)
// before the gateway is called, so concurrent refunds can never exceed the
// captured amount. If the gateway declines, the reservation is released.
func (s *Service) Refund(ctx context.Context, merchant, paymentID, refundID string, amount int64) (Refund, error) {
	r, p, err := s.reserveRefund(ctx, merchant, paymentID, refundID, amount)
	if err != nil || r.Status != "PENDING" {
		return r, err
	}

	ref, err := s.cfg.Gateway.Refund(ctx, gateway.RefundRequest{
		IdempotencyKey: "refund:" + r.ID, Ref: p.gatewayRef, Amount: r.AmountMinor, Currency: p.Currency})
	var decl *gateway.DeclineError
	switch {
	case errors.As(err, &decl):
		return s.failRefund(ctx, r, MapDecline(decl.Code))
	case errors.Is(err, gateway.ErrUnknownOutcome):
		return r, ErrUnknownOutcome
	case err != nil:
		return Refund{}, fmt.Errorf("gateway refund: %w", err)
	}
	return s.completeRefund(ctx, merchant, p, r, ref)
}

func (s *Service) reserveRefund(ctx context.Context, merchant, paymentID, refundID string, amount int64) (Refund, Payment, error) {
	tx, err := s.cfg.Pool.Begin(ctx)
	if err != nil {
		return Refund{}, Payment{}, fmt.Errorf("begin refund: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	p, err := scanPayment(tx.QueryRow(ctx,
		`SELECT `+paymentCols+` FROM payments WHERE id=$1 AND merchant_id=$2 FOR UPDATE`, paymentID, merchant))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return Refund{}, Payment{}, ErrPaymentNotFound
	}
	if err != nil {
		return Refund{}, Payment{}, fmt.Errorf("lock payment: %w", err)
	}

	var r Refund
	err = tx.QueryRow(ctx,
		`SELECT id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at
		   FROM refunds WHERE id=$1 AND payment_id=$2`, refundID, paymentID).
		Scan(&r.ID, &r.PaymentID, &r.AmountMinor, &r.Status, &r.FailureReason, &r.CreatedAt)
	if err == nil {
		return r, p, nil // resume or replay of an earlier request
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Refund{}, Payment{}, fmt.Errorf("load refund: %w", err)
	}

	if amount <= 0 {
		return Refund{}, Payment{}, fmt.Errorf("%w: amount must be positive", ErrInvalidInput)
	}
	if !p.Status.Refundable() {
		return Refund{}, Payment{}, fmt.Errorf("%w: cannot refund a %s payment", ErrInvalidState, p.Status)
	}
	if amount > p.CapturedMinor-p.RefundedMinor { // refunded <= captured, so no overflow
		return Refund{}, Payment{}, fmt.Errorf("%w: %d requested, %d refundable",
			ErrRefundExceeds, amount, p.CapturedMinor-p.RefundedMinor)
	}
	err = tx.QueryRow(ctx,
		`INSERT INTO refunds (id, payment_id, amount_minor, status) VALUES ($1,$2,$3,'PENDING')
		 RETURNING id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at`,
		refundID, paymentID, amount).
		Scan(&r.ID, &r.PaymentID, &r.AmountMinor, &r.Status, &r.FailureReason, &r.CreatedAt)
	if err != nil {
		return Refund{}, Payment{}, fmt.Errorf("insert refund: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE payments SET refunded_minor = refunded_minor + $2, version = version + 1, updated_at = now()
		  WHERE id = $1`, paymentID, amount); err != nil {
		return Refund{}, Payment{}, fmt.Errorf("reserve refund amount: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Refund{}, Payment{}, fmt.Errorf("commit refund reservation: %w", err)
	}
	return r, p, nil
}

func (s *Service) failRefund(ctx context.Context, r Refund, reason FailureReason) (Refund, error) {
	tx, err := s.cfg.Pool.Begin(ctx)
	if err != nil {
		return Refund{}, fmt.Errorf("begin fail refund: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var out Refund
	err = tx.QueryRow(ctx,
		`UPDATE refunds SET status='FAILED', failure_reason=$2, updated_at=now()
		  WHERE id=$1 AND status='PENDING'
		RETURNING id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at`,
		r.ID, string(reason)).Scan(&out.ID, &out.PaymentID, &out.AmountMinor, &out.Status, &out.FailureReason, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return Refund{}, fmt.Errorf("mark refund failed: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE payments SET refunded_minor = refunded_minor - $2, version = version + 1, updated_at = now()
		  WHERE id = $1`, r.PaymentID, r.AmountMinor); err != nil {
		return Refund{}, fmt.Errorf("release refund reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Refund{}, fmt.Errorf("commit failed refund: %w", err)
	}
	return out, nil
}

func (s *Service) completeRefund(ctx context.Context, merchant string, p Payment, r Refund, gwRef string) (Refund, error) {
	tx, err := s.cfg.Pool.Begin(ctx)
	if err != nil {
		return Refund{}, fmt.Errorf("begin complete refund: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var out Refund
	err = tx.QueryRow(ctx,
		`UPDATE refunds SET status='SUCCEEDED', gateway_ref=$2, updated_at=now()
		  WHERE id=$1 AND status='PENDING'
		RETURNING id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at`,
		r.ID, gwRef).Scan(&out.ID, &out.PaymentID, &out.AmountMinor, &out.Status, &out.FailureReason, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		cur, lerr := s.refundByID(ctx, r.ID)
		return cur, lerr
	}
	if err != nil {
		return Refund{}, fmt.Errorf("mark refund succeeded: %w", err)
	}
	if _, err := ledger.PostTx(ctx, tx, ledger.Txn{
		PaymentID: p.ID, Kind: "refund", SourceRef: r.ID,
		Entries: []ledger.Entry{
			{Account: AccountMerchantPayable(merchant), Direction: ledger.Debit, Amount: r.AmountMinor, Currency: p.Currency},
			{Account: AccountGatewayReceivable, Direction: ledger.Credit, Amount: r.AmountMinor, Currency: p.Currency},
		}}); err != nil {
		return Refund{}, fmt.Errorf("post refund to ledger: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Refund{}, ledger.MapError("commit refund", err)
	}
	return out, nil
}

func (s *Service) refundByID(ctx context.Context, id string) (Refund, error) {
	var r Refund
	err := s.cfg.Pool.QueryRow(ctx,
		`SELECT id, payment_id, amount_minor, status, COALESCE(failure_reason,''), created_at FROM refunds WHERE id=$1`, id).
		Scan(&r.ID, &r.PaymentID, &r.AmountMinor, &r.Status, &r.FailureReason, &r.CreatedAt)
	if err != nil {
		return Refund{}, fmt.Errorf("reload refund: %w", err)
	}
	return r, nil
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// isInvalidUUID reports a malformed UUID in a path parameter, which we treat as "not found".
func isInvalidUUID(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "22P02"
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Custom SQLSTATEs raised by the migration triggers.
const (
	sqlStateUnbalanced    = "LD001"
	sqlStateTooFewEntries = "LD002"
)

// Store persists ledger transactions. It only ever INSERTs and SELECTs.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store using pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// PostResult says which transaction was written (or already existed).
type PostResult struct {
	TxnID    string
	Replayed bool
}

// Post writes t atomically in its own DB transaction. Posting the same
// (kind, source_ref) again returns the existing transaction if the content
// matches, ErrSourceRefConflict if not.
func (s *Store) Post(ctx context.Context, t Txn) (PostResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PostResult{}, fmt.Errorf("begin ledger tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	res, err := PostTx(ctx, tx, t)
	if err != nil {
		return PostResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PostResult{}, MapError("commit ledger tx", err) // deferred triggers fire here
	}
	return res, nil
}

// PostTx writes t inside the caller's transaction so a ledger posting can be
// atomic with other changes (e.g. a payment status update). The caller owns
// Commit and should pass its error through MapError, because the balance
// triggers fire at COMMIT.
func PostTx(ctx context.Context, tx pgx.Tx, t Txn) (PostResult, error) {
	if err := t.Validate(); err != nil {
		return PostResult{}, err
	}
	var id string
	err := tx.QueryRow(ctx,
		`INSERT INTO ledger_txns (payment_id, kind, source_ref) VALUES ($1, $2, $3)
		 ON CONFLICT (kind, source_ref) DO NOTHING RETURNING id`,
		t.PaymentID, t.Kind, t.SourceRef).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return replay(ctx, tx, t)
	}
	if err != nil {
		return PostResult{}, MapError("insert ledger txn", err)
	}

	batch := &pgx.Batch{}
	for _, e := range t.Entries {
		batch.Queue(`INSERT INTO ledger_entries (txn_id, account, direction, amount_minor, currency)
			VALUES ($1, $2, $3, $4, $5)`, id, e.Account, string(e.Direction), e.Amount, e.Currency)
	}
	br := tx.SendBatch(ctx, batch)
	for range t.Entries {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return PostResult{}, MapError("insert ledger entry", err)
		}
	}
	if err := br.Close(); err != nil {
		return PostResult{}, MapError("close ledger batch", err)
	}
	return PostResult{TxnID: id}, nil
}

func replay(ctx context.Context, q pgx.Tx, want Txn) (PostResult, error) {
	var id, paymentID string
	err := q.QueryRow(ctx,
		`SELECT id, payment_id FROM ledger_txns WHERE kind = $1 AND source_ref = $2`,
		want.Kind, want.SourceRef).Scan(&id, &paymentID)
	if err != nil {
		return PostResult{}, fmt.Errorf("load existing ledger txn: %w", err)
	}
	rows, err := q.Query(ctx,
		`SELECT account, direction, amount_minor, currency FROM ledger_entries WHERE txn_id = $1`, id)
	if err != nil {
		return PostResult{}, fmt.Errorf("load existing entries: %w", err)
	}
	defer rows.Close()
	var got []Entry
	for rows.Next() {
		var e Entry
		var d string
		if err := rows.Scan(&e.Account, &d, &e.Amount, &e.Currency); err != nil {
			return PostResult{}, fmt.Errorf("scan entry: %w", err)
		}
		e.Direction = Direction(d)
		got = append(got, e)
	}
	if err := rows.Err(); err != nil {
		return PostResult{}, fmt.Errorf("iterate entries: %w", err)
	}
	if paymentID != want.PaymentID || !sameEntries(got, want.Entries) {
		return PostResult{}, fmt.Errorf("%w: %s/%s", ErrSourceRefConflict, want.Kind, want.SourceRef)
	}
	return PostResult{TxnID: id, Replayed: true}, nil
}

func sameEntries(a, b []Entry) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(e Entry) string {
		return fmt.Sprintf("%s|%s|%d|%s", e.Account, e.Direction, e.Amount, e.Currency)
	}
	ak, bk := make([]string, len(a)), make([]string, len(b))
	for i := range a {
		ak[i], bk[i] = key(a[i]), key(b[i])
	}
	sort.Strings(ak)
	sort.Strings(bk)
	for i := range ak {
		if ak[i] != bk[i] {
			return false
		}
	}
	return true
}

// Balance returns debits minus credits for an account and currency. It
// returns ErrOverflow if the result does not fit in int64.
func (s *Store) Balance(ctx context.Context, account, currency string) (int64, error) {
	var txt string
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(CASE WHEN direction = 'D' THEN amount_minor::numeric
		                          ELSE -amount_minor::numeric END), 0)::text
		   FROM ledger_entries WHERE account = $1 AND currency = $2`,
		account, currency).Scan(&txt)
	if err != nil {
		return 0, fmt.Errorf("balance %s/%s: %w", account, currency, err)
	}
	v, err := strconv.ParseInt(txt, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("balance %s/%s = %s: %w", account, currency, txt, ErrOverflow)
	}
	return v, nil
}

// MapError wraps err with op and translates the ledger trigger SQLSTATEs into
// ErrUnbalanced / ErrTooFewEntries.
func MapError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case sqlStateUnbalanced:
			return fmt.Errorf("%s: %w: %s", op, ErrUnbalanced, pgErr.Message)
		case sqlStateTooFewEntries:
			return fmt.Errorf("%s: %w: %s", op, ErrTooFewEntries, pgErr.Message)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

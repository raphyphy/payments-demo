package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"pgregory.net/rapid"

	"payments-demo/internal/ledger"
	"payments-demo/internal/testdb"
)

const payID = "11111111-1111-1111-1111-111111111111"

var seq atomic.Int64

// fataler is satisfied by *testing.T and *rapid.T.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func ref() string { return fmt.Sprintf("ref-%d", seq.Add(1)) }

func simpleTxn(source string, amt int64) ledger.Txn {
	return ledger.Txn{PaymentID: payID, Kind: "capture", SourceRef: source, Entries: []ledger.Entry{
		{Account: "gateway_receivable", Direction: ledger.Debit, Amount: amt, Currency: "USD"},
		{Account: "merchant_payable", Direction: ledger.Credit, Amount: amt, Currency: "USD"},
	}}
}

// trialBalance returns sum(debits)-sum(credits) per currency over the whole ledger.
func trialBalance(t fataler, d *testdb.DB) map[string]string {
	t.Helper()
	rows, err := d.Owner.Query(context.Background(),
		`SELECT currency, SUM(CASE WHEN direction='D' THEN amount_minor::numeric ELSE -amount_minor::numeric END)::text
		   FROM ledger_entries GROUP BY currency`)
	if err != nil {
		t.Fatalf("trial balance: %v", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var c, s string
		if err := rows.Scan(&c, &s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out[c] = s
	}
	return out
}

func count(t fataler, d *testdb.DB, table string) int {
	t.Helper()
	var n int
	if err := d.Owner.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func newDB(t *testing.T) *testdb.DB {
	t.Helper()
	d := testdb.New(t)
	ctx := context.Background()
	var cardID string
	if err := d.Owner.QueryRow(ctx,
		`INSERT INTO cards (merchant_id, customer_id, gateway, gateway_token, brand, last4, exp_month, exp_year, fingerprint)
		 VALUES ('m1','c1','sim','tok_test','visa','4242',12,2030,'fp_test') RETURNING id`).Scan(&cardID); err != nil {
		t.Fatalf("seed card: %v", err)
	}
	if _, err := d.Owner.Exec(ctx,
		`INSERT INTO payments (id, merchant_id, customer_id, card_id, amount_minor, currency, status)
		 VALUES ($1,'m1','c1',$2,1000,'USD','CAPTURED')`, payID, cardID); err != nil {
		t.Fatalf("seed payment: %v", err)
	}
	return d
}

func TestPostReplayAndConflict(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	ctx := context.Background()

	first, err := s.Post(ctx, simpleTxn("r1", 500))
	if err != nil || first.Replayed {
		t.Fatalf("first post: %+v, %v", first, err)
	}
	again, err := s.Post(ctx, simpleTxn("r1", 500))
	if err != nil || !again.Replayed || again.TxnID != first.TxnID {
		t.Fatalf("replay: %+v, %v (want txn %s)", again, err, first.TxnID)
	}
	if _, err := s.Post(ctx, simpleTxn("r1", 501)); !errors.Is(err, ledger.ErrSourceRefConflict) {
		t.Fatalf("different content: err = %v, want ErrSourceRefConflict", err)
	}
	if n := count(t, d, "ledger_txns"); n != 1 {
		t.Fatalf("txns = %d, want 1", n)
	}
	bal, err := s.Balance(ctx, "gateway_receivable", "USD")
	if err != nil || bal != 500 {
		t.Fatalf("balance = %d, %v; want 500", bal, err)
	}
}

func TestDatabaseRejectsUnbalancedRawSQL(t *testing.T) {
	d := newDB(t)
	ctx := context.Background()

	tests := []struct {
		name     string
		entries  []string // SQL value tuples
		wantCode string
	}{
		{"unbalanced", []string{"('a','D',100,'USD')", "('b','C',99,'USD')"}, "LD001"},
		{"cross currency", []string{"('a','D',100,'USD')", "('b','C',100,'EUR')"}, "LD001"},
		{"one entry", []string{"('a','D',100,'USD')"}, "LD002"},
		{"no entries", nil, "LD002"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := d.App.Begin(ctx) // even the restricted role goes through raw SQL here
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO ledger_txns (payment_id, kind, source_ref)
				VALUES ($1, 'raw', $2) RETURNING id`, payID, ref()).Scan(&id); err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.entries {
				if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (txn_id, account, direction, amount_minor, currency)
					SELECT $1::uuid, v.* FROM (VALUES `+e+`) AS v(a,d,m,c)`, id); err != nil {
					t.Fatalf("insert entry: %v", err)
				}
			}
			err = tx.Commit(ctx)
			if got := pgCode(err); got != tc.wantCode {
				t.Fatalf("commit err = %v (code %q), want code %s", err, got, tc.wantCode)
			}
		})
	}
	if n := count(t, d, "ledger_txns"); n != 0 {
		t.Fatalf("txns persisted = %d, want 0", n)
	}
}

func TestPostMapsUnbalancedErrors(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	bad := simpleTxn("bad", 10)
	bad.Entries[1].Amount = 9
	if _, err := s.Post(context.Background(), bad); !errors.Is(err, ledger.ErrUnbalanced) {
		t.Fatalf("err = %v, want ErrUnbalanced", err)
	}
	if n := count(t, d, "ledger_txns"); n != 0 {
		t.Fatalf("txns = %d, want 0", n)
	}
}

func TestLedgerIsAppendOnly(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	ctx := context.Background()
	if _, err := s.Post(ctx, simpleTxn("ao", 100)); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		"UPDATE ledger_entries SET amount_minor = 1",
		"DELETE FROM ledger_entries",
		"UPDATE ledger_txns SET kind = 'x'",
		"DELETE FROM ledger_txns",
		"TRUNCATE ledger_entries",
	}
	tests := []struct {
		role string
		pool func() interface {
			Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
		}
		wantCode string
	}{
		{"app role", func() interface {
			Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
		} {
			return d.App
		}, "42501"}, // insufficient_privilege
		{"owner", func() interface {
			Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
		} {
			return d.Owner
		}, "LD003"}, // trigger
	}
	for _, tc := range tests {
		for _, q := range stmts {
			t.Run(tc.role+"/"+q, func(t *testing.T) {
				_, err := tc.pool().Exec(ctx, q)
				if got := pgCode(err); got != tc.wantCode {
					t.Fatalf("err = %v (code %q), want %s", err, got, tc.wantCode)
				}
			})
		}
	}
	if n := count(t, d, "ledger_entries"); n != 2 {
		t.Fatalf("entries = %d, want 2", n)
	}
}

func TestConcurrentSameSourceRefPostsOnce(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	const workers = 40
	var wg sync.WaitGroup
	var created, replayed atomic.Int64
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.Post(context.Background(), simpleTxn("same-event", 250))
			if err != nil {
				errs <- err
				return
			}
			if res.Replayed {
				replayed.Add(1)
			} else {
				created.Add(1)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("post: %v", err)
	}
	if created.Load() != 1 || replayed.Load() != workers-1 {
		t.Fatalf("created=%d replayed=%d, want 1 and %d", created.Load(), replayed.Load(), workers-1)
	}
	if n := count(t, d, "ledger_txns"); n != 1 {
		t.Fatalf("txns = %d, want 1", n)
	}
}

func TestConcurrentDistinctPostsStayBalanced(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	const workers, perWorker = 20, 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := s.Post(context.Background(), simpleTxn(ref(), int64(i+1))); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("post: %v", err)
	}
	if n := count(t, d, "ledger_txns"); n != workers*perWorker {
		t.Fatalf("txns = %d, want %d", n, workers*perWorker)
	}
	if tb := trialBalance(t, d); tb["USD"] != "0" {
		t.Fatalf("trial balance = %v, want USD 0", tb)
	}
}

// balancedTxn draws a random balanced transaction over 1-2 currencies.
func balancedTxn(t *rapid.T) ledger.Txn {
	curs := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"USD", "EUR", "JPY"}), 1, 2, rapid.ID[string]).Draw(t, "currencies")
	txn := ledger.Txn{PaymentID: payID, Kind: "prop", SourceRef: ref()}
	accts := []string{"cash", "revenue", "fees", "refunds", "reserve"}
	for _, cur := range curs {
		nd := rapid.IntRange(1, 4).Draw(t, "ndebits")
		var total int64
		for i := 0; i < nd; i++ {
			a := rapid.Int64Range(1, 1_000_000_000_000).Draw(t, "debit")
			total += a
			txn.Entries = append(txn.Entries, ledger.Entry{
				Account: rapid.SampledFrom(accts).Draw(t, "dacct"), Direction: ledger.Debit, Amount: a, Currency: cur})
		}
		k := int64(rapid.IntRange(1, 4).Draw(t, "ncredits"))
		if k > total {
			k = total
		}
		remaining := total
		for i := int64(0); i < k-1; i++ {
			a := rapid.Int64Range(1, remaining-(k-1-i)).Draw(t, "credit")
			remaining -= a
			txn.Entries = append(txn.Entries, ledger.Entry{
				Account: rapid.SampledFrom(accts).Draw(t, "cacct"), Direction: ledger.Credit, Amount: a, Currency: cur})
		}
		txn.Entries = append(txn.Entries, ledger.Entry{
			Account: rapid.SampledFrom(accts).Draw(t, "cacct"), Direction: ledger.Credit, Amount: remaining, Currency: cur})
	}
	return txn
}

func TestPropertyBalancedTxnsPostAndLedgerNetsToZero(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		txn := balancedTxn(rt)
		if err := txn.Validate(); err != nil {
			rt.Fatalf("generator produced invalid txn: %v", err)
		}
		if _, err := s.Post(ctx, txn); err != nil {
			rt.Fatalf("post balanced txn: %v", err)
		}
		for cur, sum := range trialBalance(rt, d) {
			if sum != "0" {
				rt.Fatalf("trial balance %s = %s, want 0", cur, sum)
			}
		}
	})
}

func TestPropertyUnbalancedNeverPersists(t *testing.T) {
	d := newDB(t)
	s := ledger.NewStore(d.App)
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		before := count(rt, d, "ledger_txns")
		txn := balancedTxn(rt)
		i := rapid.IntRange(0, len(txn.Entries)-1).Draw(rt, "which")
		delta := rapid.Int64Range(1, 1000).Draw(rt, "delta")
		txn.Entries[i].Amount += delta // now unbalanced
		if _, err := s.Post(ctx, txn); !errors.Is(err, ledger.ErrUnbalanced) {
			rt.Fatalf("err = %v, want ErrUnbalanced", err)
		}
		if after := count(rt, d, "ledger_txns"); after != before {
			rt.Fatalf("txns %d -> %d, unbalanced txn persisted", before, after)
		}
	})
}

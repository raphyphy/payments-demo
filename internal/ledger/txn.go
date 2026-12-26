// Package ledger is an append-only double-entry ledger. It must stay free of
// AI/LLM imports (enforced by internal/archtest).
package ledger

import (
	"errors"
	"fmt"

	"payments-demo/internal/money"
)

var (
	ErrUnbalanced        = errors.New("ledger: transaction does not balance")
	ErrTooFewEntries     = errors.New("ledger: transaction needs at least 2 entries")
	ErrInvalidEntry      = errors.New("ledger: invalid entry")
	ErrInvalidTxn        = errors.New("ledger: invalid transaction")
	ErrSourceRefConflict = errors.New("ledger: source_ref already used with different content")
	ErrOverflow          = money.ErrOverflow
)

// Direction of an entry.
type Direction string

const (
	Debit  Direction = "D"
	Credit Direction = "C"
)

// Entry is one leg of a transaction. Amount is in minor units and positive.
type Entry struct {
	Account   string
	Direction Direction
	Amount    int64
	Currency  string
}

// Txn is a set of entries that must balance per currency.
type Txn struct {
	PaymentID string
	Kind      string
	SourceRef string
	Entries   []Entry
}

// Validate checks invariants L1-L3 in application code. The database trigger
// remains the authority.
func (t Txn) Validate() error {
	if t.Kind == "" || t.SourceRef == "" {
		return fmt.Errorf("%w: kind and source_ref are required", ErrInvalidTxn)
	}
	if len(t.Entries) < 2 {
		return fmt.Errorf("%w: got %d", ErrTooFewEntries, len(t.Entries))
	}
	debits := map[string]money.Money{}
	credits := map[string]money.Money{}
	for i, e := range t.Entries {
		if e.Account == "" {
			return fmt.Errorf("%w: entry %d has empty account", ErrInvalidEntry, i)
		}
		if e.Direction != Debit && e.Direction != Credit {
			return fmt.Errorf("%w: entry %d direction %q", ErrInvalidEntry, i, e.Direction)
		}
		if e.Amount <= 0 {
			return fmt.Errorf("%w: entry %d amount %d must be positive", ErrInvalidEntry, i, e.Amount)
		}
		if !money.ValidCurrency(e.Currency) {
			return fmt.Errorf("%w: entry %d currency %q", ErrInvalidEntry, i, e.Currency)
		}
		side := debits
		if e.Direction == Credit {
			side = credits
		}
		cur, ok := side[e.Currency]
		if !ok {
			cur = money.Money{Currency: e.Currency}
		}
		sum, err := cur.Add(money.Money{Amount: e.Amount, Currency: e.Currency})
		if err != nil {
			return fmt.Errorf("summing %s entries: %w", e.Currency, err)
		}
		side[e.Currency] = sum
	}
	for cur, d := range debits {
		if credits[cur].Amount != d.Amount {
			return fmt.Errorf("%w: %s debits %d credits %d", ErrUnbalanced, cur, d.Amount, credits[cur].Amount)
		}
	}
	for cur, c := range credits {
		if debits[cur].Amount != c.Amount {
			return fmt.Errorf("%w: %s debits %d credits %d", ErrUnbalanced, cur, debits[cur].Amount, c.Amount)
		}
	}
	return nil
}

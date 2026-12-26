// Package money provides checked int64 minor-unit arithmetic. No floats.
package money

import (
	"errors"
	"fmt"
	"math"
)

var (
	ErrOverflow         = errors.New("money: integer overflow")
	ErrCurrencyMismatch = errors.New("money: currency mismatch")
	ErrInvalidCurrency  = errors.New("money: invalid currency code")
)

// Money is an amount in minor units (e.g. cents) plus an ISO-4217 code.
type Money struct {
	Amount   int64
	Currency string
}

// ValidCurrency reports whether c is three upper-case ASCII letters.
func ValidCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}

// New validates the currency code and returns a Money.
func New(amount int64, currency string) (Money, error) {
	if !ValidCurrency(currency) {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidCurrency, currency)
	}
	return Money{Amount: amount, Currency: currency}, nil
}

// Add returns m+o, or an error on currency mismatch or overflow.
func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	if (o.Amount > 0 && m.Amount > math.MaxInt64-o.Amount) ||
		(o.Amount < 0 && m.Amount < math.MinInt64-o.Amount) {
		return Money{}, fmt.Errorf("add %d + %d: %w", m.Amount, o.Amount, ErrOverflow)
	}
	return Money{Amount: m.Amount + o.Amount, Currency: m.Currency}, nil
}

// Sub returns m-o, or an error on currency mismatch or overflow.
func (m Money) Sub(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	if (o.Amount < 0 && m.Amount > math.MaxInt64+o.Amount) ||
		(o.Amount > 0 && m.Amount < math.MinInt64+o.Amount) {
		return Money{}, fmt.Errorf("sub %d - %d: %w", m.Amount, o.Amount, ErrOverflow)
	}
	return Money{Amount: m.Amount - o.Amount, Currency: m.Currency}, nil
}

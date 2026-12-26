package money

import (
	"errors"
	"math"
	"testing"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name     string
		amount   int64
		currency string
		wantErr  error
	}{
		{"ok", 100, "USD", nil},
		{"zero ok", 0, "EUR", nil},
		{"negative ok (signed balances)", -5, "GBP", nil},
		{"lowercase", 100, "usd", ErrInvalidCurrency},
		{"too short", 100, "US", ErrInvalidCurrency},
		{"empty", 100, "", ErrInvalidCurrency},
		{"digits", 100, "U5D", ErrInvalidCurrency},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.amount, tc.currency)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestAddSub(t *testing.T) {
	usd := func(a int64) Money { return Money{Amount: a, Currency: "USD"} }
	tests := []struct {
		name    string
		op      string
		a, b    Money
		want    int64
		wantErr error
	}{
		{"add", "add", usd(1), usd(2), 3, nil},
		{"sub", "sub", usd(5), usd(7), -2, nil},
		{"add overflow", "add", usd(math.MaxInt64), usd(1), 0, ErrOverflow},
		{"add negative overflow", "add", usd(math.MinInt64), usd(-1), 0, ErrOverflow},
		{"sub overflow", "sub", usd(math.MinInt64), usd(1), 0, ErrOverflow},
		{"sub of MinInt64 overflows", "sub", usd(0), usd(math.MinInt64), 0, ErrOverflow},
		{"currency mismatch", "add", usd(1), Money{Amount: 1, Currency: "EUR"}, 0, ErrCurrencyMismatch},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got Money
			var err error
			if tc.op == "add" {
				got, err = tc.a.Add(tc.b)
			} else {
				got, err = tc.a.Sub(tc.b)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if err == nil && got.Amount != tc.want {
				t.Fatalf("got %d, want %d", got.Amount, tc.want)
			}
		})
	}
}

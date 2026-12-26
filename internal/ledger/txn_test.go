package ledger

import (
	"errors"
	"math"
	"testing"
)

func e(acct string, d Direction, amt int64, cur string) Entry {
	return Entry{Account: acct, Direction: d, Amount: amt, Currency: cur}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		txn     Txn
		wantErr error
	}{
		{"balanced", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD"), e("revenue", Credit, 100, "USD")}}, nil},
		{"balanced multi-currency", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD"), e("revenue", Credit, 100, "USD"),
			e("cash", Debit, 50, "EUR"), e("revenue", Credit, 50, "EUR")}}, nil},
		{"split entries balance", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD"), e("revenue", Credit, 70, "USD"), e("fees", Credit, 30, "USD")}}, nil},
		{"unbalanced", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD"), e("revenue", Credit, 99, "USD")}}, ErrUnbalanced},
		{"balanced in total but not per currency", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD"), e("revenue", Credit, 100, "EUR")}}, ErrUnbalanced},
		{"single entry", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 100, "USD")}}, ErrTooFewEntries},
		{"no entries", Txn{Kind: "capture", SourceRef: "r1"}, ErrTooFewEntries},
		{"zero amount", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 0, "USD"), e("revenue", Credit, 0, "USD")}}, ErrInvalidEntry},
		{"negative amount", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, -1, "USD"), e("revenue", Credit, -1, "USD")}}, ErrInvalidEntry},
		{"bad direction", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", "X", 1, "USD"), e("revenue", Credit, 1, "USD")}}, ErrInvalidEntry},
		{"bad currency", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 1, "usd"), e("revenue", Credit, 1, "usd")}}, ErrInvalidEntry},
		{"empty account", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("", Debit, 1, "USD"), e("revenue", Credit, 1, "USD")}}, ErrInvalidEntry},
		{"missing kind", Txn{SourceRef: "r1", Entries: []Entry{
			e("cash", Debit, 1, "USD"), e("revenue", Credit, 1, "USD")}}, ErrInvalidTxn},
		{"missing source ref", Txn{Kind: "capture", Entries: []Entry{
			e("cash", Debit, 1, "USD"), e("revenue", Credit, 1, "USD")}}, ErrInvalidTxn},
		{"sum overflow", Txn{Kind: "capture", SourceRef: "r1", Entries: []Entry{
			e("a", Debit, math.MaxInt64, "USD"), e("b", Debit, 1, "USD"), e("c", Credit, 1, "USD")}}, ErrOverflow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.txn.Validate()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

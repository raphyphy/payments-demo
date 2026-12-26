package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeReader struct{}

func (fakeReader) GetTransactionTrace(_ context.Context, paymentID string) (TransactionTrace, error) {
	return TransactionTrace{
		PaymentID:   paymentID,
		CustomerID:  "cust_1",
		AmountMinor: 2500,
		Currency:    "GBP",
		Status:      "CAPTURED",
		CreatedAt:   time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
	}, nil
}

func (fakeReader) FetchCustomerHistory(_ context.Context, customerID string) (CustomerHistory, error) {
	return CustomerHistory{CustomerID: customerID, TotalPayments: 3, DisputeCount: 0}, nil
}

func (fakeReader) CheckVelocitySignals(_ context.Context, customerID string) (VelocitySignals, error) {
	return VelocitySignals{CustomerID: customerID, PaymentsLast24h: 2, HighRisk: false}, nil
}

func TestServerTools(t *testing.T) {
	srv := NewServer(fakeReader{})
	tools := srv.Tools()
	if len(tools) != 3 {
		t.Fatalf("len(Tools()) = %d, want 3", len(tools))
	}
}

func TestServerCall(t *testing.T) {
	srv := NewServer(fakeReader{})

	tests := []struct {
		name    string
		tool    string
		args    string
		wantErr error
	}{
		{
			name: "get_transaction_trace ok",
			tool: "get_transaction_trace",
			args: `{"payment_id":"pay_123"}`,
		},
		{
			name:    "get_transaction_trace missing id",
			tool:    "get_transaction_trace",
			args:    `{}`,
			wantErr: ErrInvalidInput,
		},
		{
			name: "fetch_customer_history ok",
			tool: "fetch_customer_history",
			args: `{"customer_id":"cust_1"}`,
		},
		{
			name: "check_velocity_signals ok",
			tool: "check_velocity_signals",
			args: `{"customer_id":"cust_1"}`,
		},
		{
			name:    "unknown tool",
			tool:    "delete_payment",
			args:    `{"payment_id":"pay_123"}`,
			wantErr: ErrInvalidInput,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.Call(context.Background(), tc.tool, json.RawMessage(tc.args))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Call(%q) error = %v, want %v", tc.tool, err, tc.wantErr)
			}
		})
	}
}

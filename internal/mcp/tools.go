// Package mcp exposes strictly read-only payment, ledger, and velocity tools
// for AI agents and the MCP stdio adapter. It never mutates state and never
// returns raw card numbers.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidInput is returned when a tool call is missing required arguments.
var ErrInvalidInput = errors.New("mcp: invalid tool input")

// ToolDefinition describes a read-only MCP tool.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// TransactionTrace is returned by get_transaction_trace.
type TransactionTrace struct {
	PaymentID     string       `json:"payment_id"`
	CustomerID    string       `json:"customer_id"`
	AmountMinor   int64        `json:"amount_minor"`
	Currency      string       `json:"currency"`
	Status        string       `json:"status"`
	CapturedMinor int64        `json:"captured_minor"`
	RefundedMinor int64        `json:"refunded_minor"`
	FailureReason string       `json:"failure_reason,omitempty"`
	LedgerEntries []LedgerLine `json:"ledger_entries"`
	CreatedAt     time.Time    `json:"created_at"`
}

// LedgerLine is a single immutable double-entry posting summary.
type LedgerLine struct {
	TxnID       string `json:"txn_id"`
	Kind        string `json:"kind"`
	Account     string `json:"account"`
	Direction   string `json:"direction"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

// CustomerHistory is returned by fetch_customer_history.
type CustomerHistory struct {
	CustomerID    string           `json:"customer_id"`
	TotalPayments int              `json:"total_payments"`
	DisputeCount  int              `json:"dispute_count"`
	Recent        []PaymentSummary `json:"recent"`
}

// PaymentSummary is a redacted summary of one payment.
type PaymentSummary struct {
	ID          string    `json:"id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// VelocitySignals is returned by check_velocity_signals.
type VelocitySignals struct {
	CustomerID           string `json:"customer_id"`
	PaymentsLast24h      int    `json:"payments_last_24h"`
	FailedAttemptsLast1h int    `json:"failed_attempts_last_1h"`
	SharedCardCustomers  int    `json:"shared_card_customers"`
	HighRisk             bool   `json:"high_risk"`
}

// Reader is the strictly read-only data boundary backing the MCP tools.
type Reader interface {
	GetTransactionTrace(ctx context.Context, paymentID string) (TransactionTrace, error)
	FetchCustomerHistory(ctx context.Context, customerID string) (CustomerHistory, error)
	CheckVelocitySignals(ctx context.Context, customerID string) (VelocitySignals, error)
}

// Server dispatches read-only MCP tool calls against a Reader.
type Server struct {
	reader Reader
}

// NewServer returns a read-only MCP Server.
func NewServer(reader Reader) *Server {
	return &Server{reader: reader}
}

// Tools returns the catalog of available read-only tools.
func (s *Server) Tools() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "get_transaction_trace",
			Description: "Read-only trace of a payment and its balanced ledger postings.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"payment_id": map[string]any{"type": "string"},
				},
				"required": []string{"payment_id"},
			},
		},
		{
			Name:        "fetch_customer_history",
			Description: "Read-only summary of a customer's recent payments and dispute count.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"customer_id": map[string]any{"type": "string"},
				},
				"required": []string{"customer_id"},
			},
		},
		{
			Name:        "check_velocity_signals",
			Description: "Read-only fraud/velocity signals for a customer.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"customer_id": map[string]any{"type": "string"},
				},
				"required": []string{"customer_id"},
			},
		},
	}
}

// Call invokes a read-only tool by name with JSON arguments.
func (s *Server) Call(ctx context.Context, name string, args json.RawMessage) (any, error) {
	switch name {
	case "get_transaction_trace":
		var in struct {
			PaymentID string `json:"payment_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		if in.PaymentID == "" {
			return nil, fmt.Errorf("%w: payment_id is required", ErrInvalidInput)
		}
		return s.reader.GetTransactionTrace(ctx, in.PaymentID)
	case "fetch_customer_history":
		var in struct {
			CustomerID string `json:"customer_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		if in.CustomerID == "" {
			return nil, fmt.Errorf("%w: customer_id is required", ErrInvalidInput)
		}
		return s.reader.FetchCustomerHistory(ctx, in.CustomerID)
	case "check_velocity_signals":
		var in struct {
			CustomerID string `json:"customer_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		if in.CustomerID == "" {
			return nil, fmt.Errorf("%w: customer_id is required", ErrInvalidInput)
		}
		return s.reader.CheckVelocitySignals(ctx, in.CustomerID)
	default:
		return nil, fmt.Errorf("%w: unknown tool %q", ErrInvalidInput, name)
	}
}

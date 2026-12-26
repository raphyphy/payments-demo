package disputes

import (
	"errors"
	"strings"
	"testing"
)

func TestTransition(t *testing.T) {
	tests := []struct {
		name       string
		from       Status
		to         Status
		approvedBy string
		wantErr    error
	}{
		{name: "open to drafted", from: StatusOpen, to: StatusDrafted},
		{name: "drafted to approved with human", from: StatusDrafted, to: StatusApproved, approvedBy: "alice@bank.example"},
		{name: "drafted to approved without human", from: StatusDrafted, to: StatusApproved, wantErr: ErrApprovalRequired},
		{name: "skip approved forbidden", from: StatusDrafted, to: StatusSubmitted, approvedBy: "alice@bank.example", wantErr: ErrInvalidTransition},
		{name: "approved to submitted with human", from: StatusApproved, to: StatusSubmitted, approvedBy: "alice@bank.example"},
		{name: "approved to submitted without human", from: StatusApproved, to: StatusSubmitted, wantErr: ErrApprovalRequired},
		{name: "submitted to won", from: StatusSubmitted, to: StatusWon},
		{name: "submitted to lost", from: StatusSubmitted, to: StatusLost},
		{name: "won cannot reopen", from: StatusWon, to: StatusOpen, wantErr: ErrInvalidTransition},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Transition(tc.from, tc.to, tc.approvedBy)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Transition(%s -> %s, %q) = %v, want %v", tc.from, tc.to, tc.approvedBy, err, tc.wantErr)
			}
		})
	}
}

func TestValidateDraft(t *testing.T) {
	ev := []Evidence{
		{ID: "ev_1", Kind: "ledger", Content: "captured 2500 GBP"},
		{ID: "ev_2", Kind: "receipt", Content: "delivered"},
	}

	tests := []struct {
		name    string
		draft   Draft
		wantErr error
	}{
		{
			name:  "valid grounded draft",
			draft: Draft{Summary: "Item delivered and captured.", CitedEvidence: []string{"ev_1", "ev_2"}},
		},
		{
			name:    "empty summary",
			draft:   Draft{Summary: "   ", CitedEvidence: []string{"ev_1"}},
			wantErr: ErrInvalidDraft,
		},
		{
			name:    "no citations",
			draft:   Draft{Summary: "Item delivered."},
			wantErr: ErrInvalidDraft,
		},
		{
			name:    "invented evidence id",
			draft:   Draft{Summary: "Item delivered.", CitedEvidence: []string{"ev_1", "ev_999"}},
			wantErr: ErrInventedCitation,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDraft(tc.draft, ev)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateDraft() = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestRedactPII(t *testing.T) {
	raw := "Customer alice@example.com used card 4242 4242 4242 4242 for order #123."
	got := RedactPII(raw)
	if strings.Contains(got, "alice@example.com") {
		t.Fatalf("email leaked: %s", got)
	}
	if strings.Contains(got, "4242") {
		t.Fatalf("PAN leaked: %s", got)
	}
	if !strings.Contains(got, "[REDACTED_EMAIL]") || !strings.Contains(got, "[REDACTED_PAN]") {
		t.Fatalf("missing redaction markers: %s", got)
	}
}

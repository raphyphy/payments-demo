// Package disputes implements the dispute state machine, evidence citation
// validation, PII redaction, and human approval gate. It does not import any
// AI/LLM SDK; model calls sit behind the Drafter interface.
package disputes

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Status represents a dispute lifecycle state.
type Status string

const (
	StatusOpen      Status = "OPEN"
	StatusDrafted   Status = "DRAFTED"
	StatusApproved  Status = "APPROVED"
	StatusSubmitted Status = "SUBMITTED"
	StatusWon       Status = "WON"
	StatusLost      Status = "LOST"
)

var (
	ErrInvalidTransition = errors.New("disputes: invalid status transition")
	ErrApprovalRequired  = errors.New("disputes: human approval required")
	ErrInventedCitation  = errors.New("disputes: draft cites unknown evidence id")
	ErrInvalidDraft      = errors.New("disputes: invalid draft")
)

var allowedTransitions = map[Status]map[Status]bool{
	StatusOpen:      {StatusDrafted: true},
	StatusDrafted:   {StatusApproved: true},
	StatusApproved:  {StatusSubmitted: true},
	StatusSubmitted: {StatusWon: true, StatusLost: true},
}

// CanTransition reports whether moving from -> to is permitted.
func CanTransition(from, to Status) bool {
	return allowedTransitions[from][to]
}

// Transition validates a state change. Moving to APPROVED or SUBMITTED
// requires a non-empty approvedBy human identity.
func Transition(from, to Status, approvedBy string) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, from, to)
	}
	if (to == StatusApproved || to == StatusSubmitted) && strings.TrimSpace(approvedBy) == "" {
		return fmt.Errorf("%w: cannot move to %s without approved_by", ErrApprovalRequired, to)
	}
	return nil
}

// Evidence is a single immutable item gathered from read-only sources.
type Evidence struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// Draft is a structured rebuttal produced by a Drafter.
type Draft struct {
	Summary       string   `json:"summary"`
	CitedEvidence []string `json:"cited_evidence"`
}

// ValidateDraft checks that the draft is non-empty and that every cited
// evidence ID exists in the provided evidence slice.
func ValidateDraft(d Draft, available []Evidence) error {
	if strings.TrimSpace(d.Summary) == "" {
		return fmt.Errorf("%w: summary is required", ErrInvalidDraft)
	}
	if len(d.CitedEvidence) == 0 {
		return fmt.Errorf("%w: at least one cited evidence id is required", ErrInvalidDraft)
	}
	known := make(map[string]struct{}, len(available))
	for _, e := range available {
		known[e.ID] = struct{}{}
	}
	for _, id := range d.CitedEvidence {
		if _, ok := known[id]; !ok {
			return fmt.Errorf("%w: %q", ErrInventedCitation, id)
		}
	}
	return nil
}

// Drafter abstracts the LLM call so unit tests and offline mode need no SDK.
type Drafter interface {
	Draft(ctx context.Context, disputeID string, evidence []Evidence) (Draft, error)
}

var (
	panPattern   = regexp.MustCompile(`\b(?:\d[ -]?){13,19}\b`)
	emailPattern = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
)

// RedactPII masks PAN-like digit sequences and email addresses before sending
// text to any external model or log sink.
func RedactPII(s string) string {
	s = panPattern.ReplaceAllString(s, "[REDACTED_PAN]")
	s = emailPattern.ReplaceAllString(s, "[REDACTED_EMAIL]")
	return s
}

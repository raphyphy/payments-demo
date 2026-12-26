package payments

import "testing"

func TestCanTransition(t *testing.T) {
	all := []Status{Created, Authorized, Captured, Settled, Failed, Voided}
	allowed := map[[2]Status]bool{
		{Created, Authorized}:  true,
		{Created, Failed}:      true,
		{Authorized, Captured}: true,
		{Authorized, Voided}:   true,
		{Captured, Settled}:    true,
	}
	for _, from := range all {
		for _, to := range all {
			want := allowed[[2]Status{from, to}]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s,%s) = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestStatusRefundable(t *testing.T) {
	tests := map[Status]bool{
		Created: false, Authorized: false, Captured: true, Settled: true, Failed: false, Voided: false,
	}
	for s, want := range tests {
		if got := s.Refundable(); got != want {
			t.Errorf("%s.Refundable() = %v, want %v", s, got, want)
		}
	}
}

func TestMapDecline(t *testing.T) {
	tests := map[string]FailureReason{
		"expired_card":       ReasonExpiredCard,
		"insufficient_funds": ReasonInsufficientFunds,
		"do_not_honor":       ReasonDoNotHonor,
		"stolen_card":        ReasonStolenCard,
		"something_new":      ReasonDoNotHonor, // unknown codes are generic declines
	}
	for in, want := range tests {
		if got := MapDecline(in); got != want {
			t.Errorf("MapDecline(%q) = %s, want %s", in, got, want)
		}
	}
}

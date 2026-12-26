package payments

// Status is a payment's state.
type Status string

const (
	Created    Status = "CREATED"
	Authorized Status = "AUTHORIZED"
	Captured   Status = "CAPTURED"
	Settled    Status = "SETTLED"
	Failed     Status = "FAILED"
	Voided     Status = "VOIDED"
)

var transitions = map[Status][]Status{
	Created:    {Authorized, Failed},
	Authorized: {Captured, Voided},
	Captured:   {Settled},
}

// CanTransition reports whether from -> to is allowed.
func CanTransition(from, to Status) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Refundable reports whether refunds are allowed in this state.
func (s Status) Refundable() bool { return s == Captured || s == Settled }

// FailureReason explains why a payment is FAILED.
type FailureReason string

const (
	ReasonCardExpired       FailureReason = "card_expired" // our own check at charge time
	ReasonExpiredCard       FailureReason = "expired_card" // gateway said so
	ReasonInsufficientFunds FailureReason = "insufficient_funds"
	ReasonDoNotHonor        FailureReason = "do_not_honor"
	ReasonStolenCard        FailureReason = "stolen_card"
)

// MapDecline maps a gateway decline code to a FailureReason. Unknown codes
// become a generic decline.
func MapDecline(code string) FailureReason {
	switch FailureReason(code) {
	case ReasonExpiredCard, ReasonInsufficientFunds, ReasonDoNotHonor, ReasonStolenCard:
		return FailureReason(code)
	}
	return ReasonDoNotHonor
}

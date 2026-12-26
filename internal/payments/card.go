// Package payments holds the payment state machine, saved cards and the
// payment service. It must stay free of AI/LLM imports (internal/archtest).
package payments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

var ErrInvalidExpiry = errors.New("payments: invalid expiry")

// PAN is a card number. It never prints: every formatting verb, JSON
// marshalling and slog render it as [REDACTED]. Use Reveal at the one place
// that must hand it to the gateway.
type PAN string

const redacted = "[REDACTED]"

func (PAN) String() string             { return redacted }
func (PAN) GoString() string           { return redacted }
func (PAN) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }
func (PAN) LogValue() slog.Value       { return slog.StringValue(redacted) }
func (PAN) MarshalJSON() ([]byte, error) {
	return []byte(`"` + redacted + `"`), nil
}
func (p *PAN) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("pan must be a string: %w", err)
	}
	*p = PAN(s)
	return nil
}

// Reveal returns the raw number. Call it only when talking to the gateway.
func (p PAN) Reveal() string { return string(p) }

// NormalisePAN strips spaces and dashes and checks the length (12-19 digits).
func NormalisePAN(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-':
		default:
			return "", false
		}
	}
	out := b.String()
	if len(out) < 12 || len(out) > 19 {
		return "", false
	}
	return out, true
}

// Luhn reports whether s (digits only) passes the Luhn checksum.
func Luhn(s string) bool {
	if len(s) < 12 {
		return false
	}
	sum, double := 0, false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// Brand guesses the card brand from the leading digits.
func Brand(pan string) string {
	switch {
	case strings.HasPrefix(pan, "4"):
		return "visa"
	case len(pan) >= 2 && pan[:2] >= "51" && pan[:2] <= "55":
		return "mastercard"
	case len(pan) >= 4 && pan[:4] >= "2221" && pan[:4] <= "2720":
		return "mastercard"
	case strings.HasPrefix(pan, "34"), strings.HasPrefix(pan, "37"):
		return "amex"
	}
	return "unknown"
}

// Expired reports whether a card with the given 4-digit expiry year is expired
// at now. A card is valid through the last day of its expiry month.
func Expired(month, year int, now time.Time) (bool, error) {
	if month < 1 || month > 12 || year < 2000 || year > 2099 {
		return false, fmt.Errorf("%w: %02d/%d", ErrInvalidExpiry, month, year)
	}
	n := now.UTC()
	if year != n.Year() {
		return year < n.Year(), nil
	}
	return month < int(n.Month()), nil
}

// Fingerprint is HMAC-SHA256(key, pan) in hex. It is stable for one key so we
// can spot duplicate cards without storing the number.
func Fingerprint(key []byte, pan string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(pan))
	return hex.EncodeToString(m.Sum(nil))
}

package payments

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLuhn(t *testing.T) {
	tests := []struct {
		pan  string
		want bool
	}{
		{"4242424242424242", true},
		{"4000000000000002", true},
		{"5555555555554444", true},
		{"378282246310005", true},
		{"4242424242424241", false},
		{"", false},
		{"4242 4242 4242 4242", false}, // callers normalise first
		{"abcd", false},
		{"42", false},
	}
	for _, tc := range tests {
		t.Run(tc.pan, func(t *testing.T) {
			if got := Luhn(tc.pan); got != tc.want {
				t.Fatalf("Luhn(%q) = %v, want %v", tc.pan, got, tc.want)
			}
		})
	}
}

func TestNormalisePAN(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"4242 4242 4242 4242", "4242424242424242", true},
		{"4242-4242-4242-4242", "4242424242424242", true},
		{" 4242424242424242 ", "4242424242424242", true},
		{"4242x424242424242", "", false},
		{"", "", false},
		{"12345678901", "", false},          // too short
		{"12345678901234567890", "", false}, // too long
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, ok := NormalisePAN(tc.in)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("NormalisePAN(%q) = %q,%v want %q,%v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestBrand(t *testing.T) {
	tests := map[string]string{
		"4242424242424242": "visa",
		"5555555555554444": "mastercard",
		"2223003122003222": "mastercard",
		"378282246310005":  "amex",
		"6011111111111117": "unknown",
	}
	for pan, want := range tests {
		if got := Brand(pan); got != want {
			t.Errorf("Brand(%s) = %s, want %s", pan, got, want)
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		month, year int
		want        bool
		wantInvalid bool
	}{
		{"same month is still valid", 12, 2026, false, false},
		{"last month", 11, 2026, true, false},
		{"next month", 1, 2027, false, false},
		{"last year", 12, 2025, true, false},
		{"far future", 1, 2040, false, false},
		{"month 0", 0, 2030, false, true},
		{"month 13", 13, 2030, false, true},
		{"two digit year", 12, 30, false, true},
		{"too far future", 1, 2100, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Expired(tc.month, tc.year, now)
			if (err != nil) != tc.wantInvalid {
				t.Fatalf("err = %v, wantInvalid %v", err, tc.wantInvalid)
			}
			if err == nil && got != tc.want {
				t.Fatalf("Expired = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFingerprint(t *testing.T) {
	k1, k2 := []byte("key-one-key-one-key-one-key-one!"), []byte("key-two-key-two-key-two-key-two!")
	a := Fingerprint(k1, "4242424242424242")
	if a != Fingerprint(k1, "4242424242424242") {
		t.Error("fingerprint must be deterministic")
	}
	if a == Fingerprint(k1, "4000000000000002") {
		t.Error("different PANs must differ")
	}
	if a == Fingerprint(k2, "4242424242424242") {
		t.Error("different keys must differ")
	}
	if strings.Contains(a, "4242424242424242") {
		t.Error("fingerprint leaks PAN")
	}
}

func TestPANNeverPrints(t *testing.T) {
	const raw = "4242424242424242"
	p := PAN(raw)
	var buf strings.Builder
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("saving card", "pan", p, "struct", struct{ N PAN }{p})
	b, err := json.Marshal(struct{ N PAN }{p})
	if err != nil {
		t.Fatal(err)
	}
	outputs := []string{
		buf.String(), string(b),
		fmt.Sprint(p), fmt.Sprintf("%v", p), fmt.Sprintf("%+v", p), fmt.Sprintf("%#v", p), fmt.Sprintf("%s", p),
		fmt.Sprintf("%v", struct{ N PAN }{p}),
	}
	for _, o := range outputs {
		if strings.Contains(o, raw) {
			t.Errorf("output leaks PAN: %s", o)
		}
	}
	var dec struct{ N PAN }
	if err := json.Unmarshal([]byte(`{"N":"`+raw+`"}`), &dec); err != nil || dec.N.Reveal() != raw {
		t.Fatalf("PAN must still decode from JSON: %v", err)
	}
}

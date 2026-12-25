package jsquery

import (
	"errors"
	"testing"
)

// Giá trị đo bằng Prisma.Decimal của dist Nest 3ed244e (Node v24.15.0).
func TestDecimalJS(t *testing.T) {
	for s, muon := range map[string]string{
		"100000": "100000", "1e3": "1000", "0x10": "16", "0b11": "3", "1_000": "1000",
		"-1": "-1", "1.5": "1.5", "0": "0", "+5": "5", "Infinity": "Infinity", "-Infinity": "-Infinity", "NaN": "NaN",
	} {
		if got, err := DecimalJS(s); err != nil || got != muon {
			t.Errorf("DecimalJS(%q) = %q, %v; muốn %q", s, got, err, muon)
		}
	}
	for _, s := range []string{"abc", " 5", "5 ", "", "1,5", "--1"} {
		if got, err := DecimalJS(s); !errors.Is(err, ErrDecimalJS) {
			t.Errorf("DecimalJS(%q) = %q, %v; muốn ErrDecimalJS", s, got, err)
		}
	}
}

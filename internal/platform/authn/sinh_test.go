package authn

import (
	"encoding/hex"
	"regexp"
	"testing"

	"github.com/google/uuid"
)

// sid = crypto.randomUUID() của Nest (spec SP2 A41): UUID v4 chữ thường,
// variant RFC 4122. Không v7.
func TestSIDNgauNhien_UUIDv4(t *testing.T) {
	mau := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	da := map[string]bool{}
	for range 1000 {
		s := SIDNgauNhien()
		if !mau.MatchString(s) {
			t.Fatalf("SIDNgauNhien() = %q, muốn UUID v4 chữ thường", s)
		}
		u, err := uuid.Parse(s)
		if err != nil || u.Version() != 4 || u.Variant() != uuid.RFC4122 {
			t.Fatalf("SIDNgauNhien() = %q: version %v, variant %v, err %v", s, u.Version(), u.Variant(), err)
		}
		if da[s] {
			t.Fatalf("SIDNgauNhien() lặp %q", s)
		}
		da[s] = true
	}
}

// XSRF-TOKEN = crypto.randomBytes(32).toString('hex') của Nest (spec SP2 A41):
// 64 ký tự hex chữ thường, giải ra đúng 32 byte.
func TestHex32NgauNhien_64HexThuong(t *testing.T) {
	mau := regexp.MustCompile(`^[0-9a-f]{64}$`)
	da := map[string]bool{}
	for range 1000 {
		s := Hex32NgauNhien()
		if !mau.MatchString(s) {
			t.Fatalf("Hex32NgauNhien() = %q, muốn 64 hex chữ thường", s)
		}
		if b, err := hex.DecodeString(s); err != nil || len(b) != 32 {
			t.Fatalf("Hex32NgauNhien() = %q giải ra %d byte (%v), muốn 32", s, len(b), err)
		}
		if da[s] {
			t.Fatalf("Hex32NgauNhien() lặp %q", s)
		}
		da[s] = true
	}
}

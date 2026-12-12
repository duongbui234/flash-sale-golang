package uuidv7

import (
	"testing"
	"time"
)

// Vector chụp từ app Nest offline (p-offline.mjs, rng đếm ở byte 11..15, đồng
// hồ giả 1794625445678): POST /products đầu tiên.
func TestMoi1_KhopNest(t *testing.T) {
	dem := 0
	s := Moi(func() time.Time { return time.UnixMilli(1794625445678) }, func(b *[16]byte) {
		*b = [16]byte{}
		dem++
		for i, n := 15, dem; i >= 11 && n > 0; i, n = i-1, n>>8 {
			b[i] = byte(n)
		}
	})
	if got := s.Moi1().String(); got != "01a1d803-1f2e-7000-8000-000000000001" {
		t.Fatalf("lần 1 = %s", got)
	}
	// cùng mili giây ⇒ seq + 1 (byte 10 = seq<<2)
	if got := s.Moi1().String(); got != "01a1d803-1f2e-7000-8000-040000000002" {
		t.Fatalf("lần 2 = %s", got)
	}
}

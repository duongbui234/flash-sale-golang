package testauth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// MintAccess phải ra đúng payload của Nest — cùng key, cùng THỨ TỰ (KS1b mảng
// golden JWT §1.2: sub, role, sid, tokenType, iat, exp) — và chữ ký HS256 mà
// thư viện jwt của chính Verifier (golang-jwt) nhận.
func TestMintAccess_PayloadVaChuKy(t *testing.T) {
	now := time.Date(2026, 9, 20, 3, 4, 5, 678_000_000, time.UTC)
	raw, err := MintAccess("bi-mat-thu", "u-1", "USER", "sid-1", now, 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	phan := strings.Split(raw, ".")
	if len(phan) != 3 {
		t.Fatalf("token có %d phần, muốn 3", len(phan))
	}
	for i, muon := range []string{
		`{"alg":"HS256","typ":"JWT"}`,
		`{"sub":"u-1","role":"USER","sid":"sid-1","tokenType":"access","iat":1789873445,"exp":1789873745}`,
	} {
		got, err := base64.RawURLEncoding.DecodeString(phan[i])
		if err != nil {
			t.Fatalf("phần %d không phải base64url không đệm: %v", i, err)
		}
		if string(got) != muon {
			t.Errorf("phần %d = %s\n   muốn %s", i, got, muon)
		}
	}

	parse := func(secret string, luc time.Time) error {
		_, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return []byte(secret), nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return luc }))
		return err
	}
	if err := parse("bi-mat-thu", now.Add(299*time.Second)); err != nil {
		t.Errorf("token hợp lệ bị từ chối: %v", err)
	}
	if err := parse("bi-mat-khac", now); err == nil {
		t.Error("sai secret mà vẫn verify được")
	}
	if err := parse("bi-mat-thu", now.Add(301*time.Second)); err == nil {
		t.Error("quá exp mà vẫn verify được")
	}
}

// ttl âm cho token ĐÃ hết hạn (ca 401 "Token không hợp lệ").
func TestMintAccess_TTLAmLaTokenHetHan(t *testing.T) {
	now := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	raw, err := MintAccess("bi-mat-thu", "u-1", "USER", "sid-1", now, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = jwt.Parse(raw, func(*jwt.Token) (any, error) { return []byte("bi-mat-thu"), nil },
		jwt.WithTimeFunc(func() time.Time { return now }))
	if err == nil {
		t.Error("token exp < now mà vẫn verify được")
	}
}

// Giá trị session:<sid> đúng dạng Nest ghi (KS1b mảng golden JWT §1.3): 5 key,
// thời gian là mili giây.
func TestGiaTriPhien(t *testing.T) {
	now := time.Date(2026, 9, 20, 3, 4, 5, 678_000_000, time.UTC)
	got, err := giaTriPhien("u-1", "USER", now)
	if err != nil {
		t.Fatal(err)
	}
	muon := `{"userId":"u-1","role":"USER","createdAt":1789873445678,"lastAuthAt":1789873445678,"lastSeenAt":1789873445678}`
	if got != muon {
		t.Errorf("giá trị phiên = %s\n           muốn %s", got, muon)
	}
}

// MintRefresh: payload refresh của Nest (auth.service.ts:203; KS2 M2 §1.1):
// sub, sid, tokenType "refresh", iat, exp — không role; chữ ký HS256.
func TestMintRefresh_PayloadVaChuKy(t *testing.T) {
	now := time.Date(2026, 10, 1, 0, 0, 0, 123_000_000, time.UTC)
	raw, err := MintRefresh("bi-mat-refresh", "u-1", "sid-1", now, 604800*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	phan := strings.Split(raw, ".")
	if len(phan) != 3 {
		t.Fatalf("token có %d phần, muốn 3", len(phan))
	}
	for i, muon := range []string{
		`{"alg":"HS256","typ":"JWT"}`,
		`{"sub":"u-1","sid":"sid-1","tokenType":"refresh","iat":1790812800,"exp":1791417600}`,
	} {
		got, err := base64.RawURLEncoding.DecodeString(phan[i])
		if err != nil {
			t.Fatalf("phần %d không phải base64url không đệm: %v", i, err)
		}
		if string(got) != muon {
			t.Errorf("phần %d = %s\n   muốn %s", i, got, muon)
		}
	}
	_, err = jwt.Parse(raw, func(*jwt.Token) (any, error) { return []byte("bi-mat-refresh"), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil {
		t.Errorf("token hợp lệ bị từ chối: %v", err)
	}
}

// KyTho: alg chọn thuật toán của chữ ký, độc lập với header; byte header,
// payload đi nguyên văn (kể cả không phải JSON); "none" ⇒ chữ ký rỗng.
func TestKyTho_ThuatToanVaNone(t *testing.T) {
	h := []byte(`{"alg":"HS512","typ":"JWT"}`)
	p := []byte("khong-phai-json\xff")
	for _, ca := range []struct {
		alg    string
		method jwt.SigningMethod
		doDai  int // độ dài phần chữ ký base64url
	}{
		{"HS256", jwt.SigningMethodHS256, 43},
		{"HS384", jwt.SigningMethodHS384, 64},
		{"HS512", jwt.SigningMethodHS512, 86},
	} {
		raw, err := KyTho(ca.alg, "k", h, p)
		if err != nil {
			t.Fatalf("%s: %v", ca.alg, err)
		}
		phan := strings.Split(raw, ".")
		if len(phan) != 3 || len(phan[2]) != ca.doDai {
			t.Fatalf("%s: token %d đoạn, chữ ký dài %d, muốn 3 đoạn và %d", ca.alg, len(phan), len(phan[len(phan)-1]), ca.doDai)
		}
		goc, _ := base64.RawURLEncoding.DecodeString(phan[1])
		if string(goc) != string(p) {
			t.Errorf("%s: payload %q, muốn %q", ca.alg, goc, p)
		}
		chuKy, _ := base64.RawURLEncoding.DecodeString(phan[2])
		if err := ca.method.Verify(phan[0]+"."+phan[1], chuKy, []byte("k")); err != nil {
			t.Errorf("%s: chữ ký không phải %s: %v", ca.alg, ca.alg, err)
		}
	}
	raw, err := KyTho("none", "k", h, p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(raw, ".") || strings.Count(raw, ".") != 2 {
		t.Errorf("none: %q, muốn kết thúc bằng dấu chấm, chữ ký rỗng", raw)
	}
	if _, err := KyTho("RS256", "k", h, p); err == nil {
		t.Error("alg RS256 phải lỗi")
	}
}

package ratelimit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// byteCao nối các phần của một lệnh bằng dấu cách, in mọi byte ≥ 0x80 (và
// byte điều khiển) dạng \xNN: thấy rõ byte thô E9 khác cặp UTF-8 C3 A9, và
// không in ký tự lạ hay escape unicode vào output của test.
func byteCao(phan []string) string {
	var b strings.Builder
	for i, s := range phan {
		if i > 0 {
			b.WriteByte(' ')
		}
		for j := 0; j < len(s); j++ {
			if c := s[j]; c >= 0x80 || c < 0x20 {
				fmt.Fprintf(&b, "\\x%02x", c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// traRLVaTB trả lời cả pipeline RateLimit (ZCARD = 0) lẫn EVALSHA của
// TokenBucket (cho qua, còn 4 token) trên Redis giả.
func traRLVaTB(lenh []string) string {
	if strings.EqualFold(lenh[0], "evalsha") {
		return traMang(1, 4, 0)
	}
	return traTheoTen(lenh)
}

// Subject IP của RateLimit và TokenBucket đọc theo latin1 như req.ip của
// Node (spec SP2 §12.1 M2; Node offline của §12 mục 8): Node đọc byte header
// theo latin1, ioredis ghi key bằng UTF-8, nên byte E9 trong XFF thành
// U+00E9 rồi C3 A9 trong key. Go trước đây ghi byte thô E9. Không XFF ⇒ địa
// chỉ socket, như cũ (ID-005: Nest ghi dạng ::ffff:…). Bản trên Redis thật:
// TestRateLimit_SubjectLatin1.
func TestRateLimit_SubjectLatin1_RedisGia(t *testing.T) {
	const ms = int64(1790675283159)
	const path = "/api/v1/auth/login"
	for _, tc := range []struct {
		ten, xff, subject string
	}{
		{"byte E9 ⇒ C3 A9", "198.51.100.\xe9", "198.51.100.\xc3\xa9"},
		{"phần tử phải nhất có 80 và FF", "10.0.0.1, 203.0.113.\x80\xff", "203.0.113.\xc2\x80\xc3\xbf"},
		{"byte cao chỉ ở phần tử bên trái", "\xe9\xe9, 192.0.2.7", "192.0.2.7"},
		{"đã là UTF-8 vẫn đọc từng byte", "192.0.2.\xc3\xa9", "192.0.2.\xc3\x83\xc2\xa9"},
		{"không XFF ⇒ địa chỉ socket (ID-005)", "", "10.0.0.1"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			g, rdb := moRedisGia(t, traRLVaTB)
			l := New(rdb, 100, time.Minute, nil, dongHoDay(ms))
			tb := NewTokenBucket(rdb, TokenBucketConfig{FailOpen: true, Buckets: map[string]Bucket{
				"login": {Anon: HanMuc{Capacity: 5, Rate: 0.083}},
			}}, nil, dongHoDay(ms))
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.RemoteAddr = "10.0.0.1:5555"
			if tc.xff != "" {
				req.Header["X-Forwarded-For"] = []string{tc.xff}
			}
			rec, goi := goiMw(func(next http.Handler) http.Handler { return l.Voi(5, time.Minute)(tb.Middleware("login")(next)) }, req)
			if rec.Code != http.StatusOK || !goi {
				t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
			}
			keyRL := "rate_limit:" + tc.subject + ":" + path
			muon := [][]string{
				{"zremrangebyscore", keyRL}, {"zcard", keyRL}, {"zadd", keyRL}, {"expire", keyRL},
				{"evalsha", ShaLuaTokenBucket, "1", "tb:login:" + tc.subject},
			}
			lenh := g.cacLenh()
			if len(lenh) != len(muon) {
				t.Fatalf("có %d lệnh Redis, muốn %d", len(lenh), len(muon))
			}
			for i, m := range muon {
				if got := lenh[i]; len(got) < len(m) || strings.Join(got[:len(m)], " ") != strings.Join(m, " ") {
					t.Errorf("lệnh %d = [%s], muốn bắt đầu bằng [%s]", i+1, byteCao(got), byteCao(m))
				}
			}
		})
	}
}

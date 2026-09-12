package authn

import "testing"

// Double-submit: cookie XSRF-TOKEN phải khớp header X-XSRF-TOKEN,
// so sánh constant-time (csrf.service.ts dùng crypto.timingSafeEqual).
func TestCSRFMatch(t *testing.T) {
	tests := []struct {
		name           string
		cookie, header string
		want           bool
	}{
		{"khớp", "abc123", "abc123", true},
		{"lệch", "abc123", "abc124", false},
		{"cookie rỗng", "", "abc123", false},
		{"header rỗng", "abc123", "", false},
		{"cả hai rỗng", "", "", false},
		{"khác độ dài", "abc", "abcd", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := csrfMatch(tc.cookie, tc.header); got != tc.want {
				t.Errorf("csrfMatch(%q,%q) = %v, want %v", tc.cookie, tc.header, got, tc.want)
			}
		})
	}
}

// GET/HEAD/OPTIONS đi qua không cần CSRF (csrf.guard.ts).
func TestCSRFRequired(t *testing.T) {
	safe := []string{"GET", "HEAD", "OPTIONS"}
	for _, m := range safe {
		if csrfRequired(m) {
			t.Errorf("%s không được yêu cầu CSRF", m)
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !csrfRequired(m) {
			t.Errorf("%s phải yêu cầu CSRF", m)
		}
	}
}

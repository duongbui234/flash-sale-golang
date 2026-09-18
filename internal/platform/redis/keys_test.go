package redis

import "testing"

// Key phải TRÙNG TUYỆT ĐỐI với NestJS — hai backend dùng chung Redis trong
// cửa sổ strangler. Sai một ký tự là session không nhìn thấy nhau.
// Nguồn: src/modules/auth/auth.service.ts:139-145,171-178,225-226,273-275
func TestKeys_KhopNestJS(t *testing.T) {
	tests := []struct{ got, want string }{
		{Keys.Session("abc"), "session:abc"},
		{Keys.RefreshToken("abc"), "refresh_token:abc"},
		{Keys.BlocklistSID("abc"), "blocklist:sid:abc"},
		{Keys.UserSessions("u1"), "user_sessions:u1"},
		{Keys.RateLimit("u1", "/api/v1/cart"), "rate_limit:u1:/api/v1/cart"},
		{Keys.TokenBucket("login", "u1"), "tb:login:u1"},
		{Keys.LoginAttemptsEmail("a@b.c"), "login_attempts:email:a@b.c"},
		{Keys.LoginAttemptsIP("1.2.3.4"), "login_attempts:ip:1.2.3.4"},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

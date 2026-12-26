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
		// Search (spec SP1 §13.2): v1 là key chung với Nest
		// (search-popular.service.ts:33); hai key suggest là v2 riêng của Go
		// (S4, S51); lock như search-cache.service.ts:71. q đi nguyên văn,
		// kể cả khoảng trắng và chữ ngoài ASCII.
		{Keys.SearchPopularV1(), "search:popular:v1:top20"},
		{Keys.SearchV2SuggestResult("  sản phẩm  "), "search:v2:suggest:result:  sản phẩm  "},
		{Keys.SearchV2SuggestQueries("ας"), "search:v2:suggest:queries:ας"},
		{Keys.Lock("search:v2:suggest:result:ab"), "lock:search:v2:suggest:result:ab"},
		// Cache /search (spec SP1 §13.B "Cache v2", S51): Nest dùng
		// search:result:<h>, Go dùng v2 cùng <h>; khoá là lock:<key>.
		{Keys.SearchV2Result("9bea9796bbaf0939920ab201a8bb6402"), "search:v2:result:9bea9796bbaf0939920ab201a8bb6402"},
		{Keys.Lock(Keys.SearchV2Result("9bea9796bbaf0939920ab201a8bb6402")), "lock:search:v2:result:9bea9796bbaf0939920ab201a8bb6402"},
		// Cache quyền theo role (spec SP2 §4.3, §8.1): `${CACHE_PREFIX}:${role}`
		// với CACHE_PREFIX = 'perms' (authz.service.ts:7, 33, 49).
		{Keys.Perms("USER"), "perms:USER"},
		{Keys.Perms("SELLER"), "perms:SELLER"},
		{Keys.Perms("ADMIN"), "perms:ADMIN"},
		// Flash sale (flash-sale/helpers/flash-sale-redis-keys.ts).
		{Keys.FlashStock("c1", "s1"), "flash:stock:c1:s1"},
		{Keys.FlashCampaign("c1"), "flash:campaign:c1"},
		{Keys.FlashQueue("c1"), "flash:queue:c1"},
		{Keys.FlashCheckout("c1", "u1"), "flash:checkout:c1:u1"},
		{Keys.FlashUserLimit("c1", "u1", "s1"), "flash:user_limit:c1:u1:s1"},
		// Chỉ Go dùng; khớp mẫu dọn flash:*:{cid}* của cả hai bên.
		{Keys.FlashNhip("c1", 7), "flash:nhip:c1:7"},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

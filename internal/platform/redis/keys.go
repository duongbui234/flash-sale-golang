package redis

import (
	"fmt"
	"strconv"
)

type keyBuilder struct{}

// Keys là nơi DUY NHẤT được ghép key Redis. Mọi key ở đây phải khớp tuyệt đối
// với NestJS (auth.service.ts, rate-limit.guard.ts, throttler/).
var Keys = keyBuilder{}

func (keyBuilder) Session(sid string) string         { return "session:" + sid }
func (keyBuilder) RefreshToken(sid string) string    { return "refresh_token:" + sid }
func (keyBuilder) BlocklistSID(sid string) string    { return "blocklist:sid:" + sid }
func (keyBuilder) UserSessions(userID string) string { return "user_sessions:" + userID }

func (keyBuilder) RateLimit(subject, path string) string {
	return fmt.Sprintf("rate_limit:%s:%s", subject, path)
}
func (keyBuilder) TokenBucket(name, subject string) string {
	return fmt.Sprintf("tb:%s:%s", name, subject)
}
func (keyBuilder) LoginAttemptsEmail(email string) string {
	return "login_attempts:email:" + email
}
func (keyBuilder) LoginAttemptsIP(ip string) string { return "login_attempts:ip:" + ip }

// Perms là cache quyền của một role, CHUNG với NestJS (spec SP2 §4.3, §8.1):
// `${CACHE_PREFIX}:${role}` với CACHE_PREFIX = 'perms' (authz.service.ts:7,
// 33, 49). Set (listpack), TTL 3600.
func (keyBuilder) Perms(role string) string { return "perms:" + role }

// SearchPopularV1 là key danh sách popular CHUNG với NestJS
// (search-popular.service.ts:33): Go đọc/ghi đúng key này, không v2 (S33).
func (keyBuilder) SearchPopularV1() string { return "search:popular:v1:top20" }

// SearchV2SuggestResult / SearchV2SuggestQueries: cache suggest của Go, theo
// namespace v2 (S4, S51) — Nest dùng search:suggest:result:<lc> và
// search:suggest:queries:<lc> (search-suggest.service.ts:41,78). lc là q đã
// hạ chữ theo JS (jsquery.ToLowerJS), giữ nguyên mọi ký tự khác.
func (keyBuilder) SearchV2SuggestResult(lc string) string  { return "search:v2:suggest:result:" + lc }
func (keyBuilder) SearchV2SuggestQueries(lc string) string { return "search:v2:suggest:queries:" + lc }

// SearchV2Result: cache kết quả GET /api/v1/search của Go, theo namespace v2
// (S4, S51) — Nest dùng search:result:<h> (search.service.ts:72). h là 32 hex
// của hashKey trên cả DTO (search-cache.service.ts:52-58; khoaCacheTimKiem
// của internal/search).
func (keyBuilder) SearchV2Result(h string) string { return "search:v2:result:" + h }

// StatsSeller là cache thống kê đơn của chủ shop, CHUNG với NestJS
// (order-stats.service.ts:36, TTL 60 s): Nest DEL key này khi đơn đổi trạng
// thái, nên Go đọc và ghi đúng key và đúng JSON của Nest.
func (keyBuilder) StatsSeller(ownerID string) string { return "stats:seller:" + ownerID }

// FlashStock là số suất còn lại của một SKU trong chiến dịch đang bán, CHUNG với
// NestJS (flash-sale/helpers/flash-sale-redis-keys.ts).
func (keyBuilder) FlashStock(campaignID, skuID string) string {
	return "flash:stock:" + campaignID + ":" + skuID
}

// Các khoá flash sale còn lại, CHUNG với NestJS như FlashStock.
func (keyBuilder) FlashCampaign(campaignID string) string { return "flash:campaign:" + campaignID }
func (keyBuilder) FlashQueue(campaignID string) string    { return "flash:queue:" + campaignID }
func (keyBuilder) FlashCheckout(campaignID, userID string) string {
	return "flash:checkout:" + campaignID + ":" + userID
}
func (keyBuilder) FlashUserLimit(campaignID, userID, skuID string) string {
	return "flash:user_limit:" + campaignID + ":" + userID + ":" + skuID
}

// FlashNhip giữ một lượt phát vé cho đúng một process Go (Nest không dùng). Cùng mẫu
// flash:*:{campaignID}* nên lượt dọn của Nest hay Go đều xoá.
func (keyBuilder) FlashNhip(campaignID string, luot int64) string {
	return "flash:nhip:" + campaignID + ":" + strconv.FormatInt(luot, 10)
}

// Lock là khoá chống stampede của cache search: "lock:" + key
// (search-cache.service.ts:71).
func (keyBuilder) Lock(key string) string { return "lock:" + key }

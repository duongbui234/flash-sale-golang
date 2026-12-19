// internal/platform/authn/phien.go
package authn

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Hằng của phiên, đúng auth.service.ts: REFRESH_TOKEN_TTL_SECONDS (:16),
// ACCESS_TOKEN_TTL_SECONDS (:17; TTL blocklist khi thu hồi, đuổi phiên),
// maxSessions (:235).
const (
	HanPhienGiay     int64 = 604800
	HanBlocklistGiay int64 = 900
	TranPhien              = 5
)

// SessionMeta là phần của session:<sid> mà Nest đọc lại: ĐỊNH NGHĨA DUY NHẤT
// (SP3 RequireRecentAuth dùng lại). Theo parseSessionMetadata
// (auth.service.ts:262-269; spec SP2 A38): giá trị vắng hay rỗng, JSON hỏng,
// JSON không phải object ⇒ mọi field nil. Field nil ⇔ key vắng hay giá trị
// null (`??` của JS chỉ rơi ở hai ca đó); khác nil là giá trị JSON nguyên
// dạng đã qua jsjson.Normalize — đúng byte JSON.stringify ghi lại (chuỗi do
// người khác ghi giữ là chuỗi; 1e400 là Infinity, ghi lại thành null).
type SessionMeta struct {
	CreatedAt  json.RawMessage
	LastAuthAt json.RawMessage
	LastSeenAt json.RawMessage
}

// NguoiDung là user lấy từ DB lúc phát: ID dạng chuẩn, Role ∈ {ADMIN, SELLER,
// USER} (spec SP2 A21: role luôn từ DB).
type NguoiDung struct{ ID, Role string }

// BoToken là kết quả một lượt phát: hai token và sid của chúng.
type BoToken struct{ Access, Refresh, SID string }

// BoPhien gửi các chuỗi lệnh phiên của AuthService lên CÙNG Redis mà Nest
// dùng, ĐÚNG thứ tự Nest gửi (spec SP2 §4.3 "Vết lệnh theo thứ tự", A18):
// mỗi bước một lệnh rời, chờ xong mới gửi lệnh sau, không MULTI, không Lua,
// không pipeline. Lệnh lỗi ⇒ trả lỗi ngay, không gửi lệnh sau (Nest ném ⇒
// 500). Không gọi DB, không ghi audit, không trả permissions (việc của
// iam/auth, iam/rbac). Đồng hồ đọc đúng chỗ Nest đọc Date.now (A34).
type BoPhien struct {
	rdb           *goredis.Client
	secretAccess  string
	secretRefresh string
	now           func() time.Time
	sinhSID       func() string
	ngat          NgatPhien
}

// NgatPhien là RealtimeSessionRegistry.disconnectSession của Nest 475ac71
// (commit 4c6c34b): ngắt socket realtime của phiên vừa bị thu hồi. Không chặn,
// không trả lỗi (realtime.BoNgat). Không nằm trên client của lệnh phiên: Nest
// gửi qua pubClient riêng của Socket.IO adapter, ngoài vết ioredis.
type NgatPhien interface {
	NgatPhien(ctx context.Context, sid string)
}

// VoiNgat gắn bộ ngắt socket (nil ⇒ không ngắt) và trả lại b.
func (b *BoPhien) VoiNgat(n NgatPhien) *BoPhien {
	b.ngat = n
	return b
}

func (b *BoPhien) ngatPhien(ctx context.Context, sid string) {
	if b.ngat != nil {
		b.ngat.NgatPhien(ctx, sid)
	}
}

// NewBoPhien: secret lấy từ cfg.JWTSecret, cfg.JWTRefreshSecret; now nil ⇒
// clock.NowUTC; sinhSID nil ⇒ SIDNgauNhien.
func NewBoPhien(rdb *goredis.Client, cfg *config.Config, now func() time.Time, sinhSID func() string) *BoPhien {
	if now == nil {
		now = clock.NowUTC
	}
	if sinhSID == nil {
		sinhSID = SIDNgauNhien
	}
	return &BoPhien{rdb: rdb, secretAccess: cfg.JWTSecret, secretRefresh: cfg.JWTRefreshSecret, now: now, sinhSID: sinhSID}
}

// PhatHanh = generateTokens (auth.service.ts:199-246), phần ký và Redis:
//
//	sid = sidCu; sidCu rỗng (login, register — 2b) ⇒ sinhSID();
//	Access = KyAccess(now() lần 1), Refresh = KyRefresh(now() lần 2),
//	ts = now() lần 3 (mili giây);
//	sidCu khác rỗng ⇒ DocPhien: GET session:<sid>;
//	SET session:<sid> <JSON.stringify {userId, role, createdAt, lastAuthAt, lastSeenAt}> EX 604800
//	  (createdAt = cũ ?? ts; lastAuthAt = cũ.lastAuthAt ?? cũ.createdAt ?? ts; lastSeenAt = ts);
//	ZADD user_sessions:<u.ID> ts sid;
//	SET refresh_token:<sid> <sha256 hex thường của Refresh> EX 604800;
//	ZCARD user_sessions:<u.ID>; n > 5 ⇒ ZRANGE user_sessions:<u.ID> 0 n−6, rồi
//	  với từng sid cũ, tuần tự: ZREM; DEL session:<cũ> refresh_token:<cũ>;
//	  SET blocklist:sid:<cũ> 1 EX 900.
//
// Mốc là số nguyên ms, score bằng lastSeenAt (spec SP2 §4.3 "Mốc phải là số
// ms"). Hai lượt cùng sid trong cùng giây iat ra token trùng byte (NB-032).
// Không đọc blocklist: phiên "ma" (phiên + blocklist) vẫn phát được (NB-031).
func (b *BoPhien) PhatHanh(ctx context.Context, u NguoiDung, sidCu string) (BoToken, error) {
	sid := sidCu
	if sid == "" {
		sid = b.sinhSID()
	}
	access := KyAccess(b.secretAccess, u.ID, u.Role, sid, b.now())
	refresh := KyRefresh(b.secretRefresh, u.ID, sid, b.now())
	ts := b.now().UnixMilli()
	var cu SessionMeta
	if sidCu != "" {
		var err error
		if cu, err = b.DocPhien(ctx, sid); err != nil {
			return BoToken{}, err
		}
	}
	giaTri, err := jsonPhien(u, cu, ts)
	if err != nil {
		return BoToken{}, err
	}
	khoaZ := appredis.Keys.UserSessions(u.ID)
	if err := b.setEX(ctx, appredis.Keys.Session(sid), string(giaTri), strconv.FormatInt(HanPhienGiay, 10)); err != nil {
		return BoToken{}, err
	}
	if err := b.rdb.ZAdd(ctx, khoaZ, goredis.Z{Score: float64(ts), Member: sid}).Err(); err != nil {
		return BoToken{}, err
	}
	bam := sha256.Sum256([]byte(refresh))
	if err := b.setEX(ctx, appredis.Keys.RefreshToken(sid), hex.EncodeToString(bam[:]), strconv.FormatInt(HanPhienGiay, 10)); err != nil {
		return BoToken{}, err
	}
	n, err := b.rdb.ZCard(ctx, khoaZ).Result()
	if err != nil {
		return BoToken{}, err
	}
	if n > TranPhien {
		cuNhat, err := b.rdb.ZRange(ctx, khoaZ, 0, n-TranPhien-1).Result()
		if err != nil {
			return BoToken{}, err
		}
		for _, s := range cuNhat {
			if err := b.rdb.ZRem(ctx, khoaZ, s).Err(); err != nil {
				return BoToken{}, err
			}
			if err := b.rdb.Del(ctx, appredis.Keys.Session(s), appredis.Keys.RefreshToken(s)).Err(); err != nil {
				return BoToken{}, err
			}
			if err := b.setEX(ctx, appredis.Keys.BlocklistSID(s), "1", strconv.FormatInt(HanBlocklistGiay, 10)); err != nil {
				return BoToken{}, err
			}
			b.ngatPhien(ctx, s) // auth.service.ts:248 @475ac71
		}
	}
	return BoToken{Access: access, Refresh: refresh, SID: sid}, nil
}

// setEX gửi "SET <khoá> <giá trị> EX <giây>" đúng từng tham số ioredis gửi cho
// redisClient.set(k, v, 'EX', n) — từ khoá EX viết hoa, giây là String(n) của
// JS — nên vết lệnh trùng byte Nest, không cần chuẩn hoá từ khoá.
func (b *BoPhien) setEX(ctx context.Context, khoa, giaTri, giay string) error {
	return b.rdb.Do(ctx, "SET", khoa, giaTri, "EX", giay).Err()
}

// phienJS: object literal của auth.service.ts:216-222, đúng thứ tự key.
type phienJS struct {
	UserID     string          `json:"userId"`
	Role       string          `json:"role"`
	CreatedAt  json.RawMessage `json:"createdAt"`
	LastAuthAt json.RawMessage `json:"lastAuthAt"`
	LastSeenAt int64           `json:"lastSeenAt"`
}

// jsonPhien: JSON.stringify(sessionMetadata) với cu là phiên đã đọc (rỗng khi
// login) và ts là mốc ms của lượt phát.
func jsonPhien(u NguoiDung, cu SessionMeta, ts int64) ([]byte, error) {
	moc := json.RawMessage(strconv.FormatInt(ts, 10))
	return jsonJS(phienJS{
		UserID:     u.ID,
		Role:       u.Role,
		CreatedAt:  hoac(cu.CreatedAt, moc),
		LastAuthAt: hoac(cu.LastAuthAt, hoac(cu.CreatedAt, moc)),
		LastSeenAt: ts,
	})
}

// hoac = toán tử `??` trên field của SessionMeta (nil ⇔ undefined hay null).
func hoac(a, b json.RawMessage) json.RawMessage {
	if a != nil {
		return a
	}
	return b
}

// CoPhien = `const session = await redisClient.get(session:<sid>); if
// (!session)` của refreshTokens (auth.service.ts:171-172): GET; nil hay ""
// ⇒ false.
func (b *BoPhien) CoPhien(ctx context.Context, sid string) (bool, error) {
	v, err := b.rdb.Get(ctx, appredis.Keys.Session(sid)).Result()
	if errors.Is(err, goredis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v != "", nil
}

// DocPhien = parseSessionMetadata(await redisClient.get(session:<sid>))
// (auth.service.ts:214, 262-269): GET rồi phanTichPhien.
func (b *BoPhien) DocPhien(ctx context.Context, sid string) (SessionMeta, error) {
	v, err := b.rdb.Get(ctx, appredis.Keys.Session(sid)).Result()
	if errors.Is(err, goredis.Nil) {
		return SessionMeta{}, nil
	}
	if err != nil {
		return SessionMeta{}, err
	}
	return phanTichPhien(v), nil
}

// phanTichPhien: giá trị GET (byte thô) qua ioredis thành chuỗi UTF-8 (byte
// hỏng ⇒ U+FFFD), rồi `if (!value)` và JSON.parse; lấy ba mốc như
// `existingSession?.<mốc>`: chỉ object mới có field (mảng, chuỗi, số, null
// ⇒ vắng). Key trùng: giá trị sau thắng.
func phanTichPhien(tho string) SessionMeta {
	if tho == "" {
		return SessionMeta{}
	}
	v, ok := docJSONJS([]byte(chuoiUTF8Node([]byte(tho))))
	if !ok || v.kieu != kieuObject {
		return SessionMeta{}
	}
	return SessionMeta{
		CreatedAt:  mocPhien(v.truong["createdAt"]),
		LastAuthAt: mocPhien(v.truong["lastAuthAt"]),
		LastSeenAt: mocPhien(v.truong["lastSeenAt"]),
	}
}

// mocPhien: nil khi vắng hay đúng literal null; còn lại là dạng
// JSON.stringify của giá trị JSON.parse ra.
func mocPhien(raw json.RawMessage) json.RawMessage {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	n, err := jsjson.Normalize(raw)
	if err != nil {
		return nil // không tới được: raw là một giá trị của văn bản docJSONJS đã nhận
	}
	return n
}

// LayVaXoaRefresh = `const storedToken = await redisClient.getdel(
// refresh_token:<sid>); if (!storedToken || !isRefreshTokenMatch(storedToken,
// refresh_token))` (auth.service.ts:178-179): GETDEL; nil ⇒ false; còn lại so
// như khopRefresh. true ⇔ Nest đi tiếp (không thu hồi).
func (b *BoPhien) LayVaXoaRefresh(ctx context.Context, sid, cookie string) (bool, error) {
	v, err := b.rdb.GetDel(ctx, appredis.Keys.RefreshToken(sid)).Result()
	if errors.Is(err, goredis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return khopRefresh(v, cookie), nil
}

// khopRefresh = isRefreshTokenMatch (auth.service.ts:255-260; spec SP2 A38):
// Buffer.from(luu, 'hex') và Buffer.from(sha256hex(cookie), 'hex'); khác độ
// dài ⇒ false, cùng độ dài ⇒ timingSafeEqual. Hex chữ hoa vẫn khớp; giá trị
// rỗng ra 0 byte nên không khớp (cũng là `!storedToken` của Nest).
func khopRefresh(luu, cookie string) bool {
	bam := sha256.Sum256([]byte(cookie))
	a := giaiHexNode(luu)
	b := giaiHexNode(hex.EncodeToString(bam[:]))
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

// giaiHexNode giải như Buffer.from(s, 'hex') của Node khi s là ASCII: từng cặp
// ký tự hex (hoa hay thường), dừng ở cặp hỏng đầu tiên; ký tự lẻ cuối bị bỏ.
// Giới hạn: Go đọc theo byte UTF-8, còn Node ép từng đơn vị UTF-16 của chuỗi
// về uint8 — ký tự ngoài ASCII có thể thành chữ số hex bên Node (U+0161 ⇒
// 0x61 'a') nhưng làm Go dừng. Giá trị như vậy chỉ có khi ghi Redis tay; Go
// chặt hơn: Nest có thể khớp, Go thì không (ID-033).
func giaiHexNode(s string) []byte {
	ra := make([]byte, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		cao, ok1 := soHex(s[i])
		thap, ok2 := soHex(s[i+1])
		if !ok1 || !ok2 {
			break
		}
		ra = append(ra, cao<<4|thap)
	}
	return ra
}

func soHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// ThuHoi = revokeSession (auth.service.ts:271-276): DEL session:<sid>
// refresh_token:<sid>; ZREM user_sessions:<uid> <sid>; SET blocklist:sid:<sid>
// 1 EX 900; rồi ngắt socket của sid (NgatPhien). uid là sub THÔ của refresh
// token (key Redis theo chuỗi đó). TTL 900 ghi đè TTL blocklist của logout
// (NB-034). Không đọc đồng hồ, không audit (iam/auth ghi).
func (b *BoPhien) ThuHoi(ctx context.Context, sid, uid string) error {
	if err := b.rdb.Del(ctx, appredis.Keys.Session(sid), appredis.Keys.RefreshToken(sid)).Err(); err != nil {
		return err
	}
	if err := b.rdb.ZRem(ctx, appredis.Keys.UserSessions(uid), sid).Err(); err != nil {
		return err
	}
	if err := b.setEX(ctx, appredis.Keys.BlocklistSID(sid), "1", strconv.FormatInt(HanBlocklistGiay, 10)); err != nil {
		return err
	}
	b.ngatPhien(ctx, sid) // auth.service.ts:281 @475ac71
	return nil
}

// DangXuat = logout (auth.service.ts:136-146): DEL session:<sid>
// refresh_token:<sid>; ZREM user_sessions:<uid> <sid>; ngắt socket của sid
// (NgatPhien); rồi đọc đồng hồ MỘT lần,
// ttl = exp − floor(now/1000); exp nil (claim vắng: NaN của JS) hay ttl ≤ 0 ⇒
// không ghi; ngược lại "SET blocklist:sid:<sid> 1 EX <String(ttl)>" — ttl là
// số JS nguyên văn: lẻ giây hay vượt int64 thì Redis trả lỗi và DangXuat trả
// lỗi đó (Nest 500). Không audit.
func (b *BoPhien) DangXuat(ctx context.Context, sid, uid string, exp *float64) error {
	if err := b.rdb.Del(ctx, appredis.Keys.Session(sid), appredis.Keys.RefreshToken(sid)).Err(); err != nil {
		return err
	}
	if err := b.rdb.ZRem(ctx, appredis.Keys.UserSessions(uid), sid).Err(); err != nil {
		return err
	}
	b.ngatPhien(ctx, sid) // auth.service.ts:144 @475ac71, trước khi đọc đồng hồ
	giay := float64(b.now().Unix())
	if exp == nil {
		return nil
	}
	ttl := *exp - giay
	if !(ttl > 0) {
		return nil
	}
	return b.setEX(ctx, appredis.Keys.BlocklistSID(sid), "1", soJS(ttl))
}

// soJS = String(x) của JS cho số dương (Number::toString: 840, 839.5,
// 999999999998209200000, 1e+21; Infinity).
func soJS(x float64) string {
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	b, err := jsonJS(x)
	if err != nil {
		return strconv.FormatFloat(x, 'g', -1, 64) // không tới được: x hữu hạn
	}
	return string(b)
}

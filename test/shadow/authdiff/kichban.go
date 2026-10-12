package authdiff

// Kịch bản, chạy một cặp và báo cáo của authdiff V3 (spec SP2 §10.4, §11.5
// bảng "authdiff", §12.5.5; A7, A44; hợp đồng 2a §2 "Task 12", hợp đồng 2b §2
// "Task 11", hợp đồng 2c §2 "Task 10"). Chuẩn hoá ở chuanhoa.go, dòng
// iam.users ở nguoidung.go, andanh.go; hai bên (Ben) ở ben.go; kịch bản 2b ở
// kichban2b.go, 2c (anonymize) ở kichban2c.go; test chạy thật ở
// cmd/api/authdiff_test.go (RUN_AUTHDIFF=1).
//
// Một CẶP = một lần bước đích của kịch bản chạy ở N (app Nest offline) và ở G
// (router Go; bước của route chưa cắt — BenGo.RouteNest — gửi app Nest offline
// trên database của G, A44; từ lát 2b RouteNest rỗng: mọi bước đi Go) với cùng
// đồng hồ ảo, cùng hàng đợi uuid/hex32, cùng X-Correlation-ID, cùng
// X-Forwarded-For. Mỗi lượt bắt đầu bằng Ben.Xoa (FLUSHDB Redis DB 15, đặt lại
// database test), rồi chạy MỌI bước; sau mỗi bước so response, vết lệnh Redis,
// dump Redis và dòng audit của bước; sau bước đích so thêm dòng iam.users của
// email của cặp và email trong thân (spec §10.3 "DB"), và ở route anonymize
// dòng iam.users của nạn nhân theo id cùng dòng audit user.anonymized theo
// entity_id (spec §13.4.4).

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// YeuCau là một request HTTP của kịch bản. Giá trị header, thân và tham số
// của bước dựng có thể chứa dấu thay («…»): ChayCap thay theo cặp và theo
// lượt trước khi gửi, trừ «matkhau» do Ben thay lúc gửi (mật khẩu của lượt
// không bao giờ nằm trong kịch bản hay báo cáo).
type YeuCau struct {
	Method, Path string
	Header       map[string][]string
	Than         []byte
}

// RedisSet: bước dựng ghi thẳng một key string vào Redis DB 15 (Ex > 0 ⇒ EX
// giây). Hợp đồng ghi RedisSet là chuỗi; cần cả giá trị và TTL nên là struct.
type RedisSet struct {
	Key, Value string
	Ex         int64
}

// SuaUser: bước dựng sửa một dòng iam.users của database bên đang chạy (cùng
// ngữ nghĩa với suaUser của golden offline, hợp đồng 2b §2 Task 10). Ít nhất
// một cột; Password chỉ nhận chuỗi giữ chỗ ASCII không khoảng trắng, không phải
// hash bcrypt.
type SuaUser struct {
	ID              string
	Status, Deleted *int
	Password        *string
}

// Buoc là một bước của kịch bản: request HTTP (YeuCau.Method khác rỗng) hay
// đúng MỘT thao tác dựng thẳng (RedisSet, RedisDel, XoaUser, RedisLenh,
// SuaUser, IDUserMoi).
type Buoc struct {
	Ten        string
	Dich       bool
	YeuCau     YeuCau
	TienDongHo int64 // ms cộng vào đồng hồ ảo TRƯỚC bước
	RedisSet   *RedisSet
	RedisDel   string
	XoaUser    string // id user xoá khỏi iam.users của database bên đang chạy
	// RedisLenh: MỘT lệnh trên Redis DB 15, [tên, đối số…], tên thuộc
	// LenhRedisDuoc — lệnh khác là lỗi trước khi gửi (vd SET
	// login_attempts:email:«email» 5 EX 900; HSET tb:login:«ip» tokens 0 updated
	// «ms»). Redis trả lỗi ⇒ lỗi hạ tầng.
	RedisLenh []string
	SuaUser   *SuaUser
	// IDUserMoi: ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT
	// '<uuid>'::uuid trên database bên đang chạy, tới Ben.Xoa của lượt sau —
	// user do register tạo có id tất định («uid-moi» = IDUserMoiCap).
	IDUserMoi string
	// Lap: gửi YeuCau Lap lần liền (0 ⇒ 1); vết, dump, audit lấy sau lần cuối,
	// status so từng lần.
	Lap int
	// SoUUID, SoHex32: số giá trị hàng đợi MỖI lần gửi phải dùng hết (sid của
	// login; XSRF của login và refresh 201). Dùng thiếu hay thừa là lệch.
	SoUUID, SoHex32 int
}

// KichBan là một biến thể của §11.5 (2a), §12.5.5 (2b) hay §13.4.4 (2c) trên
// một route.
type KichBan struct {
	Route   string // "refresh" | "logout" (2a) | "login" | "register" (2b) | "anonymize" (2c)
	BienThe string
	Buoc    []Buoc // bước dựng + đúng MỘT bước đích
	// MuonStatus: status Nest của bước đích mà biến thể khai. Khác ⇒ kịch bản
	// không thử điều nó nói (báo cáo đỏ, tách khỏi diff).
	MuonStatus int
	// Email: tài khoản «email»; rỗng ⇒ xoay vòng user_049941…049970 (route
	// register: email mới sp2-dk-<octet a>-<cặp>@flashsale.test, trừ khi
	// EmailSeed).
	Email string
	// EmailSeed: route register dùng email seed xoay vòng như login (biến thể
	// trùng email, email khác hoa) thay email mới.
	EmailSeed bool
	// ThuTu: số thứ tự (từ 1) của biến thể trong route — octet thứ ba của XFF.
	ThuTu int
	// NanNhan (route anonymize): cách chọn nạn nhân của cặp — NanNhanTheoCap,
	// NanNhanDuTru, NanNhanTrungEmail, NanNhanSeed, NanNhanKhongCo
	// (kichban2c.go; NanNhanCap). Dấu «nan-nhan», «nan-nhan-hoa»,
	// «email-nan-nhan»; sau bước đích so dòng iam.users của nạn nhân theo id.
	NanNhan string
	// SoAuditAnDanh (route anonymize): số dòng audit user.anonymized theo
	// entity_id (userId thô của bước đích) mà N phải có sau bước đích. Khác ⇒
	// kịch bản sai kỳ vọng (như MuonStatus).
	SoAuditAnDanh int
}

// Dấu thay.
const (
	DauEmail   = "«email»"   // tài khoản của cặp
	DauMatKhau = "«matkhau»" // Ben thay bằng mật khẩu của lượt
	// «matkhau-dai» (DauMatKhauDai): Ben thay bằng MatKhauDai(mật khẩu lượt).
	// «email-seed»: email seed xoay vòng của cặp (= «email» khi route không
	// phải register); «email-hoa»: «email» viết hoa chữ đầu (NB-041);
	// «email-quoted»: «email» dạng `"a@<phần user>"@<domain>` — nháy kép đã
	// escape cho chuỗi JSON (dấu chỉ dùng trong thân JSON); «ip»: XFF của cặp;
	// «ms»: đồng hồ ảo của bước (ms); «uid-moi»: IDUserMoiCap của cặp.
	// «nan-nhan», «nan-nhan-hoa», «email-nan-nhan» (route anonymize): uuid
	// chuẩn của nạn nhân của cặp (NanNhanCap), uuid đó viết hoa cả chuỗi, email
	// của nạn nhân; cặp không có ⇒ lỗi.
	// «uid», «sid», «access», «refresh», «xsrf»: lấy từ lần phát (login,
	// refresh hay register 201) gần nhất của lượt; thêm "@<tên bước>" để lấy
	// lần phát của bước đó (vd «refresh@login»).
	// «refresh-loai-access»: token ký bằng secret refresh, tokenType "access"
	// (sub, sid của lần phát gần nhất; iat = giây của đồng hồ bước; exp = iat +
	// 604800). «access-khong-exp»: access token hợp lệ thiếu claim exp.
)

// Secret CI công khai (.github/workflows/ci.yml): authdiff không bao giờ dùng
// secret dev (hợp đồng 2a §0 "Secret").
const (
	SecretCIAccess  = "ci-secret"
	SecretCIRefresh = "ci-refresh-secret"
)

const (
	pathLogin    = "/api/v1/auth/login"
	pathRefresh  = "/api/v1/auth/refresh"
	pathLogout   = "/api/v1/auth/logout"
	pathRegister = "/api/v1/auth/register"
)

// CostMatKhauSeed: cost bcrypt của mật khẩu seed và của register ở cả hai bên
// — PROBE_BCRYPT_ROUNDS mà MoAppNest đặt cho app N, BenGo.Xoa dùng cho
// DatMatKhauSeed và cmd/api đặt cho cfg.BcryptRounds của G (spec SP2 §12.5.5).
const CostMatKhauSeed = 10

// MocAuthdiff: mốc đồng hồ ảo của cặp 0 (2026-10-05T06:00:00Z); cặp k bắt đầu
// sau k giờ, lệch thêm lechGiay[k % 8] ms so với ranh giới giây.
const MocAuthdiff int64 = 1791180000000

var lechGiay = []int64{0, 1, 137, 499, 500, 501, 998, 999}

// ── KichBan2a ───────────────────────────────────────────────────────────────

func hdr(kv ...string) map[string][]string {
	h := map[string][]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		h[kv[i]] = append(h[kv[i]], kv[i+1])
	}
	return h
}

func ghep(a, b map[string][]string) map[string][]string {
	h := map[string][]string{}
	for _, m := range []map[string][]string{a, b} {
		for k, v := range m {
			h[k] = append(h[k], v...)
		}
	}
	return h
}

func buocLogin(ten string) Buoc {
	return Buoc{Ten: ten, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogin,
		Header: hdr("Content-Type", "application/json"),
		Than:   []byte(`{"email":"` + DauEmail + `","password":"` + DauMatKhau + `"}`)}, SoUUID: 1, SoHex32: 1}
}

func gzipCo(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

// KichBan2a trả các biến thể authdiff của lát 2a (spec SP2 §11.5 bảng
// "authdiff"): 19 của refresh, 16 của logout. Lát 2a chạy bước login trên app
// Nest offline ở cả hai lượt (A44); từ lát 2b (route login đã có ở Go) lượt G
// chạy mọi bước trên router Go — hồi quy (spec §12.5.5).
func KichBan2a() []KichBan {
	var ra []KichBan
	for i, kb := range kichBanRefresh() {
		kb.Route, kb.ThuTu = "refresh", i+1
		ra = append(ra, kb)
	}
	for i, kb := range kichBanLogout() {
		kb.Route, kb.ThuTu = "logout", i+1
		ra = append(ra, kb)
	}
	return ra
}

func kichBanRefresh() []KichBan {
	login := buocLogin("login")
	dich := func(tien int64, h map[string][]string, than []byte, hex32 int) Buoc {
		return Buoc{Ten: "dich", Dich: true, TienDongHo: tien,
			YeuCau: YeuCau{Method: http.MethodPost, Path: pathRefresh, Header: h, Than: than}, SoHex32: hex32}
	}
	ck := hdr("Cookie", "refreshToken=«refresh»")
	ct := hdr("Content-Type", "application/json")
	logout := Buoc{Ten: "logout", TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogout,
		Header: hdr("Authorization", "Bearer «access»", "Cookie", "XSRF-TOKEN=«xsrf»", "X-XSRF-TOKEN", "«xsrf»")}}
	return []KichBan{
		{BienThe: "ok-khac-giay", MuonStatus: 201, Buoc: []Buoc{login, dich(1000, ck, nil, 1)}},
		{BienThe: "ok-cung-giay", MuonStatus: 201, Buoc: []Buoc{login, dich(0, ck, nil, 1)}},
		{BienThe: "khong-cookie", MuonStatus: 401, Buoc: []Buoc{login, dich(1000, nil, nil, 0)}},
		{BienThe: "cookie-rong", MuonStatus: 401, Buoc: []Buoc{login, dich(1000, hdr("Cookie", "refreshToken="), nil, 0)}},
		{BienThe: "cookie-rac", MuonStatus: 500, Buoc: []Buoc{login,
			dich(1000, hdr("Cookie", "refreshToken=rac.khong-phai.jwt"), nil, 0)}},
		{BienThe: "access-lam-cookie", MuonStatus: 500, Buoc: []Buoc{login,
			dich(1000, hdr("Cookie", "refreshToken=«access»"), nil, 0)}},
		{BienThe: "het-han", MuonStatus: 500, Buoc: []Buoc{login, dich(604801000, ck, nil, 0)}},
		{BienThe: "tokentype-sai", MuonStatus: 401, Buoc: []Buoc{login,
			dich(1000, hdr("Cookie", "refreshToken=«refresh-loai-access»"), nil, 0)}},
		{BienThe: "dung-lai", MuonStatus: 401, Buoc: []Buoc{login,
			{Ten: "refresh", TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost, Path: pathRefresh, Header: ck}, SoHex32: 1},
			dich(1000, hdr("Cookie", "refreshToken=«refresh@login»"), nil, 0)}},
		{BienThe: "sau-logout", MuonStatus: 401, Buoc: []Buoc{login, logout, dich(1000, ck, nil, 0)}},
		{BienThe: "user-xoa", MuonStatus: 401, Buoc: []Buoc{login, {Ten: "xoa-user", XoaUser: "«uid»"}, dich(1000, ck, nil, 0)}},
		// zset chỉ ≤ 5 sau mỗi login: xoá zset của s0, 5 login sau 61 s
		// (RateLimit login 5/60 s, TokenBucket đủ lại), refresh s0 ⇒ 6 sid ⇒
		// đuổi s1 (spec §11.5 "Golden offline", cách dựng của Task 11).
		{BienThe: "duoi-phien", MuonStatus: 201, Buoc: []Buoc{buocLogin("login-0"),
			{Ten: "xoa-zset", RedisDel: "user_sessions:«uid»"},
			func() Buoc { b := buocLogin("login-1-5"); b.TienDongHo, b.Lap = 61000, 5; return b }(),
			dich(1000, hdr("Cookie", "refreshToken=«refresh@login-0»"), nil, 1)}},
		{BienThe: "perms-vang", MuonStatus: 201, Buoc: []Buoc{login, {Ten: "xoa-perms", RedisDel: "perms:USER"}, dich(1000, ck, nil, 1)}},
		{BienThe: "seller", MuonStatus: 201, Email: "sp2-seller@flashsale.test",
			Buoc: []Buoc{login, {Ten: "xoa-perms", RedisDel: "perms:SELLER"}, dich(1000, ck, nil, 1)}},
		{BienThe: "admin", MuonStatus: 201, Email: "sp2-admin@flashsale.test",
			Buoc: []Buoc{login, {Ten: "xoa-perms", RedisDel: "perms:ADMIN"}, dich(1000, ck, nil, 1)}},
		{BienThe: "than-hong", MuonStatus: 400, Buoc: []Buoc{login, dich(1000, ghep(ck, ct), []byte("{"), 0)}},
		{BienThe: "than-110kb", MuonStatus: 500, Buoc: []Buoc{login,
			dich(1000, ghep(ck, ct), []byte(`{"a":"`+strings.Repeat("x", 110*1024)+`"}`), 0)}},
		{BienThe: "gzip-hop-le", MuonStatus: 201, Buoc: []Buoc{login,
			dich(1000, ghep(ck, hdr("Content-Type", "application/json", "Content-Encoding", "gzip")), gzipCo(`{"a":1}`), 1)}},
		{BienThe: "429", MuonStatus: 429, Buoc: []Buoc{
			{Ten: "refresh-x20", YeuCau: YeuCau{Method: http.MethodPost, Path: pathRefresh}, Lap: 20},
			dich(0, nil, nil, 0)}},
	}
}

func kichBanLogout() []KichBan {
	login := buocLogin("login")
	dich := func(tien int64, h map[string][]string, than []byte) Buoc {
		return Buoc{Ten: "dich", Dich: true, TienDongHo: tien,
			YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogout, Header: h, Than: than}}
	}
	bearer := hdr("Authorization", "Bearer «access»")
	csrf := hdr("Cookie", "XSRF-TOKEN=«xsrf»", "X-XSRF-TOKEN", "«xsrf»")
	du := ghep(bearer, csrf)
	return []KichBan{
		{BienThe: "ok", MuonStatus: 201, Buoc: []Buoc{login, dich(1000, du, nil)}},
		// 600 s sau login: exp − now = 300 ⇒ blocklist EX 300.
		{BienThe: "token-cu", MuonStatus: 201, Buoc: []Buoc{login, dich(600000, du, nil)}},
		{BienThe: "khong-token", MuonStatus: 401, Buoc: []Buoc{login, dich(1000, csrf, nil)}},
		{BienThe: "bearer-rac", MuonStatus: 401, Buoc: []Buoc{login,
			dich(1000, ghep(hdr("Authorization", "Bearer rac.khong-phai.jwt"), csrf), nil)}},
		{BienThe: "refresh-lam-bearer", MuonStatus: 401, Buoc: []Buoc{login,
			dich(1000, ghep(hdr("Authorization", "Bearer «refresh»"), csrf), nil)}},
		{BienThe: "lan-hai", MuonStatus: 401, Buoc: []Buoc{login,
			{Ten: "logout", TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogout, Header: du}},
			dich(1000, du, nil)}},
		{BienThe: "phien-ma", MuonStatus: 401, Buoc: []Buoc{login,
			{Ten: "blocklist", RedisSet: &RedisSet{Key: "blocklist:sid:«sid»", Value: "1", Ex: 900}}, dich(1000, du, nil)}},
		{BienThe: "thieu-csrf", MuonStatus: 403, Buoc: []Buoc{login, dich(1000, bearer, nil)}},
		{BienThe: "cookie-khac-header", MuonStatus: 403, Buoc: []Buoc{login,
			dich(1000, ghep(bearer, hdr("Cookie", "XSRF-TOKEN=«xsrf»", "X-XSRF-TOKEN", "khong-khop-cookie")), nil)}},
		{BienThe: "chi-header", MuonStatus: 403, Buoc: []Buoc{login, dich(1000, ghep(bearer, hdr("X-XSRF-TOKEN", "«xsrf»")), nil)}},
		{BienThe: "cap-phan-tram", MuonStatus: 403, Buoc: []Buoc{login,
			dich(1000, ghep(bearer, hdr("Cookie", "XSRF-TOKEN=%61%62%63", "X-XSRF-TOKEN", "%61%62%63")), nil)}},
		// Hai dòng X-XSRF-TOKEN: Node nối ", " (req.headers) — cookie mang đúng
		// chuỗi đã nối thì qua (201); nối khác hay lấy một dòng là 403.
		{BienThe: "hai-header-xsrf", MuonStatus: 201, Buoc: []Buoc{login,
			dich(1000, ghep(bearer, hdr("Cookie", "XSRF-TOKEN=«xsrf», «xsrf»", "X-XSRF-TOKEN", "«xsrf»", "X-XSRF-TOKEN", "«xsrf»")), nil)}},
		{BienThe: "cap-tu-sinh", MuonStatus: 201, Buoc: []Buoc{login,
			dich(1000, ghep(bearer, hdr("Cookie", "XSRF-TOKEN=x", "X-XSRF-TOKEN", "x")), nil)}},
		{BienThe: "than-hong", MuonStatus: 400, Buoc: []Buoc{login,
			dich(1000, ghep(du, hdr("Content-Type", "application/json")), []byte("{"))}},
		// 100 logout không cặp CSRF (qua JWT, ZADD rate_limit:<uid>, rồi 403) ⇒
		// lượt 101 có CSRF ⇒ 429 (RateLimit mặc định 100/60 s đứng trước CSRF).
		{BienThe: "429", MuonStatus: 429, Buoc: []Buoc{login,
			{Ten: "logout-x100", TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogout, Header: bearer}, Lap: 100},
			dich(0, du, nil)}},
		{BienThe: "token-khong-exp", MuonStatus: 201, Buoc: []Buoc{login,
			dich(1000, ghep(hdr("Authorization", "Bearer «access-khong-exp»"), csrf), nil)}},
	}
}

// ── Thông số của cặp ────────────────────────────────────────────────────────

// octetA: octet thứ ba của XFF 10.121.<a>.<b> (hợp đồng 2b §0 "XFF"): refresh
// 1…, logout 101…, login 41…, register 141…; anonymize 70 + ThuTu (71…99,
// hợp đồng 2c §0 "XFF").
func octetA(kb KichBan) int {
	switch kb.Route {
	case "logout":
		return 100 + kb.ThuTu
	case "login":
		return 40 + kb.ThuTu
	case "register":
		return 140 + kb.ThuTu
	case routeAnDanh:
		return 70 + kb.ThuTu
	}
	return kb.ThuTu
}

// soSeedCap: hai chữ số cuối (41…70) của tài khoản seed xoay vòng của cặp.
func soSeedCap(kb KichBan, cap int) int { return 41 + (kb.ThuTu*7+cap)%30 }

// emailSeedCap: tài khoản seed xoay vòng user_049941…049970 của cặp.
func emailSeedCap(kb KichBan, cap int) string {
	return fmt.Sprintf("user_0499%02d@flashsale.com", soSeedCap(kb, cap))
}

// ThongSoCap: tài khoản, XFF và mốc đồng hồ đầu của cặp (cap từ 0). Route
// register (trừ biến thể EmailSeed hay Email khai sẵn) dùng email mới
// sp2-dk-<octet a>-<cặp>@flashsale.test (hợp đồng 2b §2 Task 11).
func ThongSoCap(kb KichBan, cap int) (email, xff string, dongHo int64) {
	email = kb.Email
	if email == "" {
		email = emailSeedCap(kb, cap)
		if kb.Route == "register" && !kb.EmailSeed {
			email = fmt.Sprintf("sp2-dk-%d-%d@flashsale.test", octetA(kb), cap)
		}
	}
	xff = fmt.Sprintf("10.121.%d.%d", octetA(kb), cap+1)
	dongHo = MocAuthdiff + int64(cap)*3600000 + lechGiay[cap%len(lechGiay)]
	return email, xff, dongHo
}

// IDUserMoiCap: id của user mới mà bước IDUserMoi đặt làm default của cột id
// (dấu «uid-moi») — uuid tất định, khác nhau theo (route, biến thể, cặp), cùng
// giá trị ở N và G, không trùng id seed (5b2c0000-0000-…).
func IDUserMoiCap(kb KichBan, cap int) string {
	return fmt.Sprintf("5b2c%04x-%04x-7000-8000-ad1f00000000", octetA(kb), cap)
}

// hangDoiBuoc: n uuid (dạng v4) và m hex32 tất định của một bước.
func hangDoiBuoc(kb KichBan, cap, buoc, n, m int) (uuid, hex32 []string) {
	for k := range n {
		uuid = append(uuid, fmt.Sprintf("ad1f%04x-%04x-4000-8%03x-%012x", octetA(kb), cap, buoc, k))
	}
	for k := range m {
		b := sha256.Sum256(fmt.Appendf(nil, "authdiff:%d:%d:%d:%d", octetA(kb), cap, buoc, k))
		hex32 = append(hex32, hex.EncodeToString(b[:]))
	}
	return uuid, hex32
}

// ── Dấu thay ────────────────────────────────────────────────────────────────

var mauDau = regexp.MustCompile(`«([a-z-]+)(?:@([a-z0-9-]+))?»`)

// tokenPhat: một lần phát (login hay refresh 201) của lượt.
type tokenPhat struct {
	access, refresh, xsrf string
	sub, role, sid        string
}

type nguCanh struct {
	email        string
	emailSeed    string // «email-seed»
	xff          string // «ip»
	idMoi        string // «uid-moi»
	nanNhan      string // «nan-nhan» (route anonymize)
	emailNanNhan string // «email-nan-nhan»
	theoTen      map[string]tokenPhat
	moiNhat      *tokenPhat
}

// ghiPhat đọc access token (data.accessToken), cookie refreshToken và
// XSRF-TOKEN của một response 201 phát phiên (login, refresh, register).
func (nc *nguCanh) ghiPhat(ten string, ph PhanHoi) error {
	var env struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(ph.Than, &env); err != nil || env.Data.AccessToken == "" {
		return fmt.Errorf("response phát phiên không có data.accessToken: %.200s", ph.Than)
	}
	t := tokenPhat{access: env.Data.AccessToken}
	for _, d := range ph.Header.Values("Set-Cookie") {
		dau, _, _ := strings.Cut(d, ";")
		if v, ok := strings.CutPrefix(dau, "refreshToken="); ok {
			t.refresh = v
		}
		if v, ok := strings.CutPrefix(dau, "XSRF-TOKEN="); ok {
			t.xsrf = v
		}
	}
	_, p, ok := tachJWT(t.access)
	m, la := p.(map[string]any)
	if !ok || !la {
		return errors.New("access token phát ra không đọc được payload")
	}
	t.sub, _ = m["sub"].(string)
	t.role, _ = m["role"].(string)
	t.sid, _ = m["sid"].(string)
	if nc.theoTen == nil {
		nc.theoTen = map[string]tokenPhat{}
	}
	nc.theoTen[ten] = t
	nc.moiNhat = &t
	return nil
}

func (nc *nguCanh) phat(ref string) (tokenPhat, error) {
	if ref == "" {
		if nc.moiNhat == nil {
			return tokenPhat{}, errors.New("chưa có lần phát nào trong lượt")
		}
		return *nc.moiNhat, nil
	}
	t, co := nc.theoTen[ref]
	if !co {
		return tokenPhat{}, fmt.Errorf("bước %q chưa phát phiên trong lượt", ref)
	}
	return t, nil
}

// kyHS256: JWT HS256 trên đúng byte header/payload cho trước (oracle ký riêng
// của authdiff; không gọi bộ ký production — A33).
func kyHS256(secret string, header, payload []byte) string {
	tren := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(tren))
	return tren + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

const headerKyHS256 = `{"alg":"HS256","typ":"JWT"}`

// emailQuoted: `\"a@<user>\"@<domain>` của email (nháy kép escape cho chuỗi
// JSON): isEmail nhận phần user trong nháy kép; maskPiiDeep tách theo '@' lấy
// hai phần đầu (spec SP2 §12.1 M6).
func emailQuoted(email string) string {
	i := strings.LastIndexByte(email, '@')
	if i < 0 {
		return email
	}
	return `\"a@` + email[:i] + `\"@` + email[i+1:]
}

// thayDau thay mọi dấu của s (trừ «matkhau», «matkhau-dai» — Ben thay lúc
// gửi); dongHo là đồng hồ ảo của bước.
func (nc *nguCanh) thayDau(s string, dongHo int64) (string, error) {
	var loi error
	ra := mauDau.ReplaceAllStringFunc(s, func(d string) string {
		m := mauDau.FindStringSubmatch(d)
		ten, ref := m[1], m[2]
		switch ten {
		case "matkhau", "matkhau-dai":
			return d
		case "email":
			return nc.email
		case "email-seed":
			return nc.emailSeed
		case "email-hoa":
			if nc.email == "" {
				return ""
			}
			return strings.ToUpper(nc.email[:1]) + nc.email[1:]
		case "email-quoted":
			return emailQuoted(nc.email)
		case "ip":
			return nc.xff
		case "ms":
			return strconv.FormatInt(dongHo, 10)
		case "uid-moi":
			return nc.idMoi
		case "nan-nhan", "nan-nhan-hoa", "email-nan-nhan":
			v := map[string]string{"nan-nhan": nc.nanNhan, "nan-nhan-hoa": strings.ToUpper(nc.nanNhan),
				"email-nan-nhan": nc.emailNanNhan}[ten]
			if v == "" {
				loi = errors.Join(loi, fmt.Errorf("%s: cặp không có nạn nhân", d))
				return d
			}
			return v
		}
		t, err := nc.phat(ref)
		if err != nil {
			loi = errors.Join(loi, fmt.Errorf("%s: %w", d, err))
			return d
		}
		iat := dongHo / 1000
		switch ten {
		case "uid":
			return t.sub
		case "sid":
			return t.sid
		case "access":
			return t.access
		case "refresh":
			return t.refresh
		case "xsrf":
			return t.xsrf
		case "refresh-loai-access":
			p := fmt.Sprintf(`{"sub":%q,"sid":%q,"tokenType":"access","iat":%d,"exp":%d}`, t.sub, t.sid, iat, iat+604800)
			return kyHS256(SecretCIRefresh, []byte(headerKyHS256), []byte(p))
		case "access-khong-exp":
			p := fmt.Sprintf(`{"sub":%q,"role":%q,"sid":%q,"tokenType":"access","iat":%d}`, t.sub, t.role, t.sid, iat)
			return kyHS256(SecretCIAccess, []byte(headerKyHS256), []byte(p))
		}
		loi = errors.Join(loi, fmt.Errorf("dấu lạ %s", d))
		return d
	})
	return ra, loi
}

// ── Chạy một cặp ────────────────────────────────────────────────────────────

// PhanHoi là response của một lần gửi.
type PhanHoi struct {
	Status int
	Header http.Header
	Than   []byte
}

// TrangThai là state sau một bước: dump Redis DB 15, dòng audit theo
// correlation id của bước, lỗi dùng hàng đợi (thiếu/thừa) của bên, và (chỉ
// sau bước đích) dòng iam.users của email của cặp và email trong thân; ở route
// anonymize thêm dòng iam.users của nạn nhân theo id (UserAD) và dòng audit
// user.anonymized theo entity_id (AuditAnDanh — anonymize ghi correlation_id
// NULL nên Audit không thấy nó).
type TrangThai struct {
	Redis       []KhoaRedis
	Audit       []DongAudit
	LoiHang     []string
	User        []DongUser
	UserAD      []DongUserAD
	AuditAnDanh []DongAudit
	// SoDongAudit: count(*) toàn platform.audit_logs của bên sau bước (B2-M2).
	SoDongAudit int
}

// Ben là một bên của cặp. N: app Nest offline qua HTTP (BenNest); G: router
// Go, cộng app Nest offline trên database của G cho route chưa cắt (BenGo).
// DatDongHo, DatHangDoi chỉ ghi nhớ; Gui đưa chúng tới backend nhận request.
// Hợp đồng 2a §2 chốt năm method đầu; Task 12 thêm ThaoTac (bước dựng không
// HTTP) và TrangThai (state sau bước để so); lát 2b thêm UserTheoEmail (dòng
// iam.users trên database của bên, spec §12.5.5 "Dump DB"); lát 2c thêm
// UserTheoID và AuditAnDanh (nạn nhân và audit của anonymize, spec §13.4.4).
type Ben interface {
	Gui(ctx context.Context, y YeuCau) (PhanHoi, error)
	DatDongHo(ms int64)
	DatHangDoi(uuid, hex32 []string)
	Xoa(ctx context.Context) error
	Vet() [][]string // vết lệnh Redis từ lần gọi trước, rồi xoá
	ThaoTac(ctx context.Context, b Buoc) error
	TrangThai(ctx context.Context, correlationID string) (TrangThai, error)
	// UserTheoEmail: DocUser trên database của bên; matKhauThu có thể mang
	// dấu «matkhau», «matkhau-dai» (bên thay bằng mật khẩu của lượt).
	UserTheoEmail(ctx context.Context, email, matKhauThu string) ([]DongUser, error)
	// UserTheoID: DocUserTheoID trên database của bên (nạn nhân anonymize theo
	// id); dấu mật khẩu của matKhauThu như UserTheoEmail.
	UserTheoID(ctx context.Context, id, matKhauThu string) ([]DongUserAD, error)
	// AuditAnDanh: DocAuditAnDanh trên database của bên (dòng audit
	// user.anonymized có entity_id = userId thô).
	AuditAnDanh(ctx context.Context, entityID string) ([]DongAudit, error)
}

// ketQuaBuoc là kết quả một bước ở một bên.
type ketQuaBuoc struct {
	ten     string
	http    bool
	status  []int
	phanHoi PhanHoi
	vet     [][]string
	tt      TrangThai
}

// KetQuaCap là kết quả so một cặp.
type KetQuaCap struct {
	Route, BienThe       string
	Cap                  int
	MuonStatus           int
	StatusNest, StatusGo int // status của bước đích
	Lech                 []string
	// SaiKyVong: status Nest của bước đích khác MuonStatus (kịch bản sai).
	SaiKyVong string
	// DaSo: số thứ đã so ở lượt N (bước, request, lệnh Redis, key Redis, dòng
	// audit) — 0 diff mà DaSo rỗng thì không chứng minh gì.
	DaSo DaSo
}

// DaSo đếm những gì một cặp (hay cả báo cáo) đã so. DongUserAD,
// DongAuditAnDanh: dòng iam.users của nạn nhân và dòng audit user.anonymized
// (route anonymize, sau bước đích).
type DaSo struct {
	Buoc, Request, LenhRedis, KhoaRedis, DongAudit, DongUser int
	DongUserAD, DongAuditAnDanh                              int
}

func (a *DaSo) cong(b DaSo) {
	a.Buoc += b.Buoc
	a.Request += b.Request
	a.LenhRedis += b.LenhRedis
	a.KhoaRedis += b.KhoaRedis
	a.DongAudit += b.DongAudit
	a.DongUser += b.DongUser
	a.DongUserAD += b.DongUserAD
	a.DongAuditAnDanh += b.DongAuditAnDanh
}

// loiDung: không dựng được request của một bước (dấu thay không giải được).
type loiDung struct{ err error }

func (e loiDung) Error() string { return e.err.Error() }

// chayLuot chạy mọi bước của kb ở một bên. Trả các bước đã chạy; lỗi hạ tầng
// (HTTP, Redis, DB) là error; dấu thay không giải được là loiDung (các bước
// đã chạy vẫn trả).
func chayLuot(ctx context.Context, kb KichBan, cap int, b Ben) ([]ketQuaBuoc, error) {
	email, xff, dongHo := ThongSoCap(kb, cap)
	if err := b.Xoa(ctx); err != nil {
		return nil, err
	}
	nc := &nguCanh{email: email, emailSeed: emailSeedCap(kb, cap), xff: xff, idMoi: IDUserMoiCap(kb, cap)}
	nc.nanNhan, nc.emailNanNhan = NanNhanCap(kb, cap)
	var ra []ketQuaBuoc
	for i, bc := range kb.Buoc {
		dongHo += bc.TienDongHo
		corr := fmt.Sprintf("authdiff-%s-%s-%d-%d", kb.Route, kb.BienThe, cap, i)
		kq := ketQuaBuoc{ten: bc.Ten}
		// loiPhat: response 201 phát phiên mà không đọc được token — bước vẫn
		// được ghi (để so), lượt dừng sau bước.
		var loiPhat error
		var y YeuCau
		if bc.YeuCau.Method != "" {
			var err error
			y, err = dungYeuCau(nc, bc.YeuCau, dongHo, xff, corr)
			if err != nil {
				return ra, loiDung{fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)}
			}
			lap := max(bc.Lap, 1)
			b.DatDongHo(dongHo)
			b.DatHangDoi(hangDoiBuoc(kb, cap, i, bc.SoUUID*lap, bc.SoHex32*lap))
			kq.http = true
			for range lap {
				ph, err := b.Gui(ctx, y)
				if err != nil {
					return ra, fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)
				}
				kq.status = append(kq.status, ph.Status)
				kq.phanHoi = ph
				if ph.Status == http.StatusCreated && (y.Path == pathLogin || y.Path == pathRefresh ||
					y.Path == pathRegister) && loiPhat == nil {
					loiPhat = nc.ghiPhat(bc.Ten, ph)
				}
			}
			kq.vet = b.Vet()
		} else {
			tt, err := dungThaoTac(nc, bc, dongHo)
			if err != nil {
				return ra, loiDung{fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)}
			}
			if err := b.ThaoTac(ctx, tt); err != nil {
				return ra, fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)
			}
		}
		tt, err := b.TrangThai(ctx, corr)
		if err != nil {
			return ra, fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)
		}
		if bc.Dich {
			for _, e := range emailDump(nc.email, y.Than) {
				ds, err := b.UserTheoEmail(ctx, e[0], e[1])
				if err != nil {
					return ra, fmt.Errorf("bước %d %s: dòng iam.users: %w", i, bc.Ten, err)
				}
				tt.User = append(tt.User, ds...)
			}
			if kb.Route == routeAnDanh {
				if err := docAnDanh(ctx, b, nc.nanNhan, y.Path, &tt); err != nil {
					return ra, fmt.Errorf("bước %d %s: %w", i, bc.Ten, err)
				}
			}
		}
		kq.tt = tt
		ra = append(ra, kq)
		if loiPhat != nil {
			return ra, loiDung{fmt.Errorf("bước %d %s: %w", i, bc.Ten, loiPhat)}
		}
	}
	return ra, nil
}

// emailDump: các cặp (email, mật khẩu thử) mà bước đích đọc dòng iam.users
// (spec SP2 §10.3 "DB", §12.5.5 "Dump DB"): email của cặp, rồi trường email
// (chuỗi) của thân JSON object nếu khác. Mật khẩu thử = trường password (chuỗi)
// của thân — còn dấu «matkhau…», Ben thay — không có ⇒ «matkhau»: cùng luật
// với dbSau của golden offline (hợp đồng 2b §2 Task 10).
func emailDump(email string, than []byte) [][2]string {
	thu, emailThan := DauMatKhau, ""
	var m map[string]any
	if json.Unmarshal(than, &m) == nil {
		if s, ok := m["password"].(string); ok {
			thu = s
		}
		if s, ok := m["email"].(string); ok {
			emailThan = s
		}
	}
	ra := [][2]string{{email, thu}}
	if emailThan != "" && emailThan != email {
		ra = append(ra, [2]string{emailThan, thu})
	}
	return ra
}

// dungYeuCau thay dấu (path, header, thân) và thêm header chung của cặp:
// X-Forwarded-For, X-Correlation-ID của bước, User-Agent. Thân sau khi thay là
// ca treo NB-058 ⇒ lỗi (chốt lần hai sau kiemTruocCap).
func dungYeuCau(nc *nguCanh, y YeuCau, dongHo int64, xff, corr string) (YeuCau, error) {
	path, loi := nc.thayDau(y.Path, dongHo)
	ra := YeuCau{Method: y.Method, Path: path, Header: map[string][]string{
		"X-Forwarded-For": {xff}, "X-Correlation-ID": {corr}, "User-Agent": {"authdiff-2a"}}}
	for k, vs := range y.Header {
		for _, v := range vs {
			s, err := nc.thayDau(v, dongHo)
			loi = errors.Join(loi, err)
			ra.Header[k] = append(ra.Header[k], s)
		}
	}
	if y.Than != nil {
		if bytes.Contains(y.Than, []byte("«")) {
			s, err := nc.thayDau(string(y.Than), dongHo)
			loi = errors.Join(loi, err)
			ra.Than = []byte(s)
		} else {
			ra.Than = slices.Clone(y.Than)
		}
	}
	if thanTreoNB058(ra) {
		loi = errors.Join(loi, errCaTreoNB058)
	}
	return ra, loi
}

// dungThaoTac thay dấu trong RedisSet, RedisDel, XoaUser, RedisLenh, SuaUser
// (ID), IDUserMoi; đúng một trường.
func dungThaoTac(nc *nguCanh, bc Buoc, dongHo int64) (Buoc, error) {
	n := 0
	ra := Buoc{Ten: bc.Ten}
	var loi, err error
	if bc.RedisSet != nil {
		n++
		s := *bc.RedisSet
		if s.Key, err = nc.thayDau(s.Key, dongHo); err == nil {
			s.Value, err = nc.thayDau(s.Value, dongHo)
		}
		loi = errors.Join(loi, err)
		ra.RedisSet = &s
	}
	if bc.RedisDel != "" {
		n++
		ra.RedisDel, err = nc.thayDau(bc.RedisDel, dongHo)
		loi = errors.Join(loi, err)
	}
	if bc.XoaUser != "" {
		n++
		ra.XoaUser, err = nc.thayDau(bc.XoaUser, dongHo)
		loi = errors.Join(loi, err)
	}
	if len(bc.RedisLenh) > 0 {
		n++
		for _, s := range bc.RedisLenh {
			s, err = nc.thayDau(s, dongHo)
			loi = errors.Join(loi, err)
			ra.RedisLenh = append(ra.RedisLenh, s)
		}
	}
	if bc.SuaUser != nil {
		n++
		s := *bc.SuaUser
		s.ID, err = nc.thayDau(s.ID, dongHo)
		loi = errors.Join(loi, err)
		ra.SuaUser = &s
	}
	if bc.IDUserMoi != "" {
		n++
		ra.IDUserMoi, err = nc.thayDau(bc.IDUserMoi, dongHo)
		loi = errors.Join(loi, err)
	}
	if n != 1 {
		loi = errors.Join(loi, fmt.Errorf("bước dựng phải có đúng một thao tác, có %d", n))
	}
	return ra, loi
}

// ChayCap chạy kb ở N rồi ở G (cùng cap) và so từng bước (spec SP2 §10.3,
// §10.4). error chỉ khi hạ tầng hỏng hay kịch bản không dựng được ở N; mọi
// khác biệt giữa hai bên nằm ở KetQuaCap.Lech.
//
// Trước mọi thao tác ở hai bên: kiemTruocCap (ca treo NB-058 ở mọi thân; route
// anonymize: cặp và nạn nhân hợp lệ) — lỗi ⇒ error, không bên nào bị chạm.
func ChayCap(ctx context.Context, kb KichBan, cap int, n, g Ben) (KetQuaCap, error) {
	kq := KetQuaCap{Route: kb.Route, BienThe: kb.BienThe, Cap: cap, MuonStatus: kb.MuonStatus}
	if err := kiemTruocCap(kb, cap); err != nil {
		return kq, fmt.Errorf("%s/%s cặp %d: %w", kb.Route, kb.BienThe, cap, err)
	}
	bn, err := chayLuot(ctx, kb, cap, n)
	if err != nil {
		return kq, fmt.Errorf("%s/%s cặp %d, lượt N: %w", kb.Route, kb.BienThe, cap, err)
	}
	bg, err := chayLuot(ctx, kb, cap, g)
	var ld loiDung
	if errors.As(err, &ld) {
		kq.Lech = append(kq.Lech, "lượt G dừng: "+ld.Error())
	} else if err != nil {
		return kq, fmt.Errorf("%s/%s cặp %d, lượt G: %w", kb.Route, kb.BienThe, cap, err)
	}
	soAuditNest := 0
	for i := range bn {
		if bn[i].http && kb.Buoc[i].Dich {
			kq.StatusNest = bn[i].status[len(bn[i].status)-1]
			soAuditNest = len(bn[i].tt.AuditAnDanh)
		}
		if i >= len(bg) {
			kq.Lech = append(kq.Lech, fmt.Sprintf("bước %d %s: G không chạy tới", i, bn[i].ten))
			continue
		}
		if bg[i].http && kb.Buoc[i].Dich {
			kq.StatusGo = bg[i].status[len(bg[i].status)-1]
		}
		for _, l := range soBuoc(bn[i], bg[i]) {
			kq.Lech = append(kq.Lech, fmt.Sprintf("bước %d %s: %s", i, bn[i].ten, l))
		}
		kq.DaSo.cong(DaSo{Buoc: 1, Request: len(bn[i].status), LenhRedis: len(ChuanVet(bn[i].vet)),
			KhoaRedis: len(bn[i].tt.Redis), DongAudit: len(bn[i].tt.Audit), DongUser: len(bn[i].tt.User),
			DongUserAD: len(bn[i].tt.UserAD), DongAuditAnDanh: len(bn[i].tt.AuditAnDanh)})
	}
	var sai []string
	if kq.StatusNest != kb.MuonStatus {
		sai = append(sai, fmt.Sprintf("bước đích ở N ra %d, kịch bản khai %d", kq.StatusNest, kb.MuonStatus))
	}
	if kb.Route == routeAnDanh && soAuditNest != kb.SoAuditAnDanh {
		sai = append(sai, fmt.Sprintf("audit user.anonymized ở N %d dòng, kịch bản khai %d", soAuditNest, kb.SoAuditAnDanh))
	}
	kq.SaiKyVong = strings.Join(sai, "; ")
	return kq, nil
}

// headerVolatile: không so (spec §10.3 "Header"; ETag: ID-001 mở rộng cho route
// POST đã cắt — Nest có, Go không). Set-Cookie so riêng.
var headerVolatile = map[string]bool{"Date": true, "Connection": true, "Keep-Alive": true, "Content-Length": true,
	"Etag": true, "Transfer-Encoding": true, "Set-Cookie": true}

// soBuoc so một bước của N và G.
func soBuoc(n, g ketQuaBuoc) []string {
	var lech []string
	if n.http {
		if !slices.Equal(n.status, g.status) {
			lech = append(lech, fmt.Sprintf("status Nest %v, Go %v", n.status, g.status))
		}
		if !bytes.Equal(n.phanHoi.Than, g.phanHoi.Than) {
			lech = append(lech, fmt.Sprintf("thân Nest %s, Go %s", thanNgan(n.phanHoi.Than), thanNgan(g.phanHoi.Than)))
		}
		lech = append(lech, soHeader(n.phanHoi.Header, g.phanHoi.Header)...)
		lech = append(lech, SoSetCookie(ChuanSetCookie(n.phanHoi.Header.Values("Set-Cookie")),
			ChuanSetCookie(g.phanHoi.Header.Values("Set-Cookie")), false, time.Time{})...)
		if vn, vg := ChuanVet(n.vet), ChuanVet(g.vet); !reflect.DeepEqual(vn, vg) {
			lech = append(lech, "vết lệnh Redis lệch:\n"+soVet(vn, vg))
		}
	}
	lech = append(lech, SoDump(n.tt.Redis, g.tt.Redis, 3*time.Second)...)
	lech = append(lech, SoAudit(n.tt.Audit, g.tt.Audit)...)
	if n.tt.SoDongAudit != g.tt.SoDongAudit {
		lech = append(lech, fmt.Sprintf("platform.audit_logs toàn bảng: Nest %d dòng, Go %d dòng", n.tt.SoDongAudit,
			g.tt.SoDongAudit))
	}
	lech = append(lech, SoDongUser(n.tt.User, g.tt.User)...)
	for _, l := range SoDongUserAD(n.tt.UserAD, g.tt.UserAD) {
		lech = append(lech, "nạn nhân "+l)
	}
	for _, l := range SoAudit(n.tt.AuditAnDanh, g.tt.AuditAnDanh) {
		lech = append(lech, "user.anonymized "+l)
	}
	for _, l := range n.tt.LoiHang {
		lech = append(lech, "hàng đợi Nest: "+l)
	}
	for _, l := range g.tt.LoiHang {
		lech = append(lech, "hàng đợi Go: "+l)
	}
	return lech
}

// thanNgan: thân để in — JSON có JWT thì in dạng {"$jwt":…}, cắt 300 byte.
func thanNgan(b []byte) string {
	var v any
	if json.Unmarshal(b, &v) == nil {
		return jsonNgan(BieuDienJWT(v))
	}
	if len(b) > 300 {
		return fmt.Sprintf("%q…", b[:300])
	}
	return fmt.Sprintf("%q", b)
}

func soHeader(n, g http.Header) []string {
	var lech []string
	ten := map[string]bool{}
	for k := range n {
		ten[http.CanonicalHeaderKey(k)] = true
	}
	for k := range g {
		ten[http.CanonicalHeaderKey(k)] = true
	}
	ds := make([]string, 0, len(ten))
	for k := range ten {
		if !headerVolatile[k] {
			ds = append(ds, k)
		}
	}
	sort.Strings(ds)
	for _, k := range ds {
		vn, cn := n[k]
		vg, cg := g[k]
		if cn != cg || strings.Join(vn, ", ") != strings.Join(vg, ", ") {
			lech = append(lech, fmt.Sprintf("header %s: Nest %q, Go %q", k, vn, vg))
		}
	}
	return lech
}

// soVet: hai vết theo từng dòng, đánh dấu dòng lệch (tối đa 40 dòng quanh chỗ
// lệch đầu tiên).
func soVet(n, g [][]string) string {
	dau := 0
	for dau < min(len(n), len(g)) && slices.Equal(n[dau], g[dau]) {
		dau++
	}
	var b strings.Builder
	for i := max(0, dau-3); i < min(max(len(n), len(g)), dau+37); i++ {
		var dn, dg string
		if i < len(n) {
			dn = strings.Join(n[i], " ")
		}
		if i < len(g) {
			dg = strings.Join(g[i], " ")
		}
		dauDong := "    "
		if dn != dg {
			dauDong = "  ≠ "
		}
		fmt.Fprintf(&b, "%s%3d Nest: %.160s\n%s    Go:   %.160s\n", dauDong, i, dn, dauDong, dg)
	}
	return b.String()
}

// ── Báo cáo ─────────────────────────────────────────────────────────────────

type dongBaoCao struct {
	route, bienThe             string
	muonStatus                 int
	soCap, soDiff, soSaiKyVong int
	daSo                       DaSo // cộng DaSo của các cặp (Dat xét DongUser theo route)
}

// routeCoDongUser: route mà bước đích ghi hay đọc iam.users của email trong
// thân (login, register; spec SP2 §12.5.5 "Dump DB") — Dat đòi MỖI route này
// so được ≥ 1 dòng, để một route không lọt cổng nhờ dòng của route kia.
var routeCoDongUser = []string{"login", "register"}

// routeCoNanNhan: route mà bước đích ghi nạn nhân và audit user.anonymized
// (anonymize; spec SP2 §13.4.4) — Dat đòi route này so được ≥ 1 dòng nạn nhân
// VÀ ≥ 1 dòng audit user.anonymized.
var routeCoNanNhan = []string{routeAnDanh}

// BaoCao gom KetQuaCap theo route × biến thể × số cặp × số cặp có diff.
type BaoCao struct {
	dong []*dongBaoCao
	viDu []string
	daSo DaSo
}

// ViDuToiDa: số cặp có diff (hay sai kỳ vọng) in chi tiết.
const ViDuToiDa = 20

// Them ghi một cặp.
func (b *BaoCao) Them(k KetQuaCap) {
	var d *dongBaoCao
	for _, x := range b.dong {
		if x.route == k.Route && x.bienThe == k.BienThe {
			d = x
		}
	}
	if d == nil {
		d = &dongBaoCao{route: k.Route, bienThe: k.BienThe, muonStatus: k.MuonStatus}
		b.dong = append(b.dong, d)
	}
	d.soCap++
	d.daSo.cong(k.DaSo)
	b.daSo.cong(k.DaSo)
	if len(k.Lech) > 0 {
		d.soDiff++
	}
	if k.SaiKyVong != "" {
		d.soSaiKyVong++
	}
	if (len(k.Lech) > 0 || k.SaiKyVong != "") && len(b.viDu) < ViDuToiDa {
		ct := slices.Clone(k.Lech)
		if k.SaiKyVong != "" {
			ct = append([]string{"SAI KỲ VỌNG: " + k.SaiKyVong}, ct...)
		}
		b.viDu = append(b.viDu, fmt.Sprintf("%s/%s cặp %d (Nest %d, Go %d):\n  - %s", k.Route, k.BienThe, k.Cap,
			k.StatusNest, k.StatusGo, strings.Join(ct, "\n  - ")))
	}
}

// Markdown: bảng route × biến thể × số cặp × diff để dán vào PR, dòng tổng mỗi
// route, rồi chi tiết các cặp lệch đầu tiên.
func (b BaoCao) Markdown() string {
	var s strings.Builder
	s.WriteString("| Route | Biến thể | Status Nest | Số cặp | Diff |\n|---|---|---:|---:|---:|\n")
	tong := map[string][3]int{}
	var routes []string
	coNanNhan := false
	for _, d := range b.dong {
		if _, co := tong[d.route]; !co {
			routes = append(routes, d.route)
		}
		coNanNhan = coNanNhan || slices.Contains(routeCoNanNhan, d.route)
		t := tong[d.route]
		t[0]++
		t[1] += d.soCap
		t[2] += d.soDiff
		tong[d.route] = t
		sai := ""
		if d.soSaiKyVong > 0 {
			sai = fmt.Sprintf(" (SAI KỲ VỌNG ở %d cặp)", d.soSaiKyVong)
		}
		fmt.Fprintf(&s, "| %s | %s | %d%s | %d | %d |\n", d.route, d.bienThe, d.muonStatus, sai, d.soCap, d.soDiff)
	}
	for _, r := range routes {
		t := tong[r]
		fmt.Fprintf(&s, "| **%s** | **%d biến thể** | | **%d** | **%d** |\n", r, t[0], t[1], t[2])
	}
	fmt.Fprintf(&s, "\nĐã so (lượt N, mỗi bước của mọi cặp): %d bước, %d request, %d lệnh Redis (sau ChuanVet), "+
		"%d key Redis (dump sau bước), %d dòng audit, %d dòng iam.users (sau bước đích).\n", b.daSo.Buoc, b.daSo.Request,
		b.daSo.LenhRedis, b.daSo.KhoaRedis, b.daSo.DongAudit, b.daSo.DongUser)
	if coNanNhan {
		fmt.Fprintf(&s, "Anonymize (sau bước đích): %d dòng iam.users của nạn nhân (theo id), %d dòng audit "+
			"user.anonymized (theo entity_id).\n", b.daSo.DongUserAD, b.daSo.DongAuditAnDanh)
	}
	if len(b.viDu) > 0 {
		fmt.Fprintf(&s, "\nCặp lệch (tối đa %d):\n\n", ViDuToiDa)
		for _, v := range b.viDu {
			s.WriteString(v + "\n")
		}
	}
	return s.String()
}

// Dat: cổng QĐ7 (spec SP2 §10.6) — mỗi route ≥ nguongRoute cặp, mỗi biến thể
// ≥ nguongBienThe cặp, không cặp nào có diff hay sai kỳ vọng; cả báo cáo so
// được lệnh Redis, key Redis, dòng audit, dòng iam.users; mỗi route của
// routeCoDongUser so được dòng iam.users; mỗi route của routeCoNanNhan so được
// dòng nạn nhân và dòng audit user.anonymized.
func (b BaoCao) Dat(nguongRoute, nguongBienThe int) error {
	var loi []string
	tong := map[string]int{}
	dongUser := map[string]int{}
	nanNhan := map[string]DaSo{}
	var routes []string
	for _, d := range b.dong {
		if _, co := tong[d.route]; !co {
			routes = append(routes, d.route)
		}
		tong[d.route] += d.soCap
		dongUser[d.route] += d.daSo.DongUser
		nn := nanNhan[d.route]
		nn.cong(DaSo{DongUserAD: d.daSo.DongUserAD, DongAuditAnDanh: d.daSo.DongAuditAnDanh})
		nanNhan[d.route] = nn
		if d.soCap < nguongBienThe {
			loi = append(loi, fmt.Sprintf("%s/%s: %d cặp < %d", d.route, d.bienThe, d.soCap, nguongBienThe))
		}
		if d.soDiff > 0 {
			loi = append(loi, fmt.Sprintf("%s/%s: %d cặp có diff", d.route, d.bienThe, d.soDiff))
		}
		if d.soSaiKyVong > 0 {
			loi = append(loi, fmt.Sprintf("%s/%s: %d cặp sai kỳ vọng (kịch bản không thử điều nó khai)", d.route, d.bienThe, d.soSaiKyVong))
		}
	}
	if len(routes) == 0 {
		loi = append(loi, "báo cáo rỗng")
	}
	if b.daSo.LenhRedis == 0 || b.daSo.KhoaRedis == 0 || b.daSo.DongAudit == 0 || b.daSo.DongUser == 0 {
		loi = append(loi, fmt.Sprintf("không so được gì (lệnh Redis %d, key Redis %d, dòng audit %d, dòng iam.users %d)",
			b.daSo.LenhRedis, b.daSo.KhoaRedis, b.daSo.DongAudit, b.daSo.DongUser))
	}
	for _, r := range routes {
		if tong[r] < nguongRoute {
			loi = append(loi, fmt.Sprintf("%s: %d cặp < %d", r, tong[r], nguongRoute))
		}
		if slices.Contains(routeCoDongUser, r) && dongUser[r] == 0 {
			loi = append(loi, fmt.Sprintf("%s: không so được dòng iam.users nào", r))
		}
		if slices.Contains(routeCoNanNhan, r) && nanNhan[r].DongUserAD == 0 {
			loi = append(loi, fmt.Sprintf("%s: không so được dòng iam.users của nạn nhân nào", r))
		}
		if slices.Contains(routeCoNanNhan, r) && nanNhan[r].DongAuditAnDanh == 0 {
			loi = append(loi, fmt.Sprintf("%s: không so được dòng audit user.anonymized nào", r))
		}
	}
	if len(loi) > 0 {
		return errors.New("authdiff chưa đạt cổng QĐ7: " + strings.Join(loi, "; "))
	}
	return nil
}

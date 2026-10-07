package golden

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
)

// Golden `probe: auth-offline` (SP2 lát 2a Task 11, lát 2b Task 10; spec SP2
// §10.2(b), §11.5 và §12.5.3 bảng "Golden offline"; A2, A13, A42, A43): ca
// thành công và ca có tác dụng phụ của POST /api/v1/auth/refresh, /auth/logout,
// /auth/login, /auth/register mà Nest sống không cho chụp (đổi phiên, đổi bộ
// đếm login_attempts, tạo user). Response chụp từ app Nest OFFLINE
// scripts/probe/p-auth-offline.mjs (AuthController, AuthService, CsrfService,
// AuditService, AuthzService, 5 APP_GUARD THẬT của dist) trên database test và
// Redis DB 15, đồng hồ ảo, hàng đợi uuid/hex32; golden ghi "nguon":
// "probe:p-auth-offline".
//
// Trường của Request chỉ hợp lệ với probe này: DongHo, HangDoi, Truoc, Token.
// Thân văn bản (Body) được mang dấu thay «matkhau» và «matkhau-dai»
// (authdiff.DauMatKhau, authdiff.DauMatKhauDai): probe và replay thay bằng mật
// khẩu của lượt trước khi gửi; dấu ở chỗ khác (bodyB64, bodyLap, header, bước
// dựng) là lỗi. Record ghi thêm RedisTruoc (dump sau các bước dựng), DbTruoc
// (thao tác DB của bước dựng), VetRedis (lệnh Redis của request đích),
// RedisSau, Audit (dòng có correlation_id của request đích), SetCookie (đã
// chuẩn hoá), ThanSha256 (sha256 thân response thô của Nest), và từ lát 2b
// BcryptRounds (cost bcrypt của app lúc chụp) cùng DbSau (dòng iam.users của
// email trong thân sau request đích). Replay CI: cmd/api/golden_auth_test.go.
const (
	ProbeAuthOffline = "auth-offline"

	// TienToAuthOffline: id mọi golden offline auth; id mang tiền tố này mà
	// không có probe auth-offline là lỗi — LaGoldenAuthSong sẽ coi nó là golden
	// sống (đòi XFF 10.120.5.<n>, replay -short).
	TienToAuthOffline = "auth-off-"
	// TienToAuthOfflineProd: golden chụp với NODE_ENV=production ở app offline,
	// replay với cfg.Env = "production" (spec SP2 §11.5 dòng "production":
	// khoá vị trí Secure trong Set-Cookie).
	TienToAuthOfflineProd = "auth-off-prod-"

	// KhoaKyKhac: secret của TokenGia.Ky = "khac" — một khoá KHÔNG phải secret
	// của server (token sai chữ ký). Công khai, không phải bí mật. Cùng chuỗi với
	// KHOA_KY_KHAC của scripts/probe/p-auth-offline.mjs.
	KhoaKyKhac = "khoa-khac-golden-offline-sp2a"

	// HauToKhongXFF: hậu tố id của mục probe auth-offline DUY NHẤT được (và
	// phải) gửi không X-Forwarded-For — ca ID-005 (Go lấy 127.0.0.1, Nest
	// ::ffff:127.0.0.1; hợp đồng 2b §2 Task 10).
	HauToKhongXFF = "-khong-xff"

	// MatKhauSai: mật khẩu sai cố định của bước loginSai (công khai, qua
	// Matches, không thể trùng mật khẩu lượt "P<32 hex>1"; hợp đồng 2b §0
	// "Tài khoản"). Cùng chuỗi với MAT_KHAU_SAI của p-auth-offline.mjs.
	MatKhauSai = "SaiMatKhau1"
)

// Path bốn route mà mục probe auth-offline gửi tới: refresh, logout (lát 2a),
// login, register (lát 2b).
const (
	PathAuthRefresh  = "/api/v1/auth/refresh"
	PathAuthLogout   = "/api/v1/auth/logout"
	PathAuthLogin    = "/api/v1/auth/login"
	PathAuthRegister = "/api/v1/auth/register"
)

// LenhRedisDuoc: lệnh mà bước redisLenh được gửi — lệnh ghi đơn giản trên
// một key (chữ hoa, đúng như liệt kê): đủ cho 43 mục của lát 2b (SET, HSET,
// ZADD, EXPIRE) và test (INCR), cộng vài lệnh cùng loại. Không bao giờ lệnh
// đổi database, xoá cả database, đổi cấu hình hay chạy script (SELECT,
// FLUSHDB, FLUSHALL, SWAPDB, MOVE, CONFIG, EVAL…). Nguồn duy nhất là
// authdiff.LenhRedisDuoc (bước dựng RedisLenh của authdiff; golden import
// authdiff, chiều ngược lại không được) — biến này trỏ vào nó
// (TestLenhRedisDuoc_TroAuthdiff). Cùng danh sách với LENH_REDIS_DUOC của
// scripts/capture-golden.sh và p-auth-offline.mjs
// (TestHangSearch_KhopCaptureGoldenSh, TestHangAuthOffline_KhopProbe).
var LenhRedisDuoc = authdiff.LenhRedisDuoc

// NhomChupAuthOffline: tiền tố CHI_MUC để chụp lại golden offline id — đúng
// nhóm route của nó (auth-off-<route>- hay auth-off-prod-<route>-, route ∈
// refresh, logout, login, register); "" khi id không theo dạng đó. Không bao
// giờ CHI_MUC=auth-off- hay auth-off-prod- trơn: lượt đó chụp lại golden của
// mọi nhóm, cả của lát khác (ttlMs, hậu tố rate_limit đổi ở mọi file).
func NhomChupAuthOffline(id string) string {
	goc := TienToAuthOffline
	if strings.HasPrefix(id, TienToAuthOfflineProd) {
		goc = TienToAuthOfflineProd
	}
	sau, ok := strings.CutPrefix(id, goc)
	if !ok {
		return ""
	}
	route, _, co := strings.Cut(sau, "-")
	if !co || !slices.Contains([]string{"refresh", "logout", "login", "register"}, route) {
		return ""
	}
	return goc + route + "-"
}

// HangDoi: giá trị crypto.randomUUID (sid) và crypto.randomBytes(32) (XSRF, hex)
// cấp lần lượt cho một request — routerDeps.SinhSID, SinhHex32 ở phía Go.
type HangDoi struct {
	UUID  []string `json:"uuid" yaml:"uuid"`
	Hex32 []string `json:"hex32" yaml:"hex32"`
}

// BuocTruoc: một bước dựng trạng thái chạy trên app Nest offline TRƯỚC request
// đích; đúng MỘT trường khác rỗng. Replay Go không chạy lại các bước: nó nạp
// RedisTruoc và DbTruoc mà lượt chụp ghi.
type BuocTruoc struct {
	// Login: POST /api/v1/auth/login THẬT ở Nest offline (2a: route chưa cắt).
	Login *BuocLogin `json:"login" yaml:"login"`
	// Refresh: POST /api/v1/auth/refresh với cookie refreshToken của bước phát
	// gần nhất (vắng ⇒ không cookie).
	Refresh *BuocRefresh `json:"refresh" yaml:"refresh"`
	// Logout: POST /api/v1/auth/logout với Bearer access và cặp XSRF của bước
	// phát gần nhất.
	Logout *BuocLogout `json:"logout" yaml:"logout"`
	// RedisSet: SET key value [EX ex] thẳng vào Redis DB 15.
	RedisSet *BuocRedisSet `json:"redisSet" yaml:"redisSet"`
	// RedisDel: DEL key.
	RedisDel *BuocRedisDel `json:"redisDel" yaml:"redisDel"`
	// XoaUser: DELETE FROM iam.users WHERE id = … (ghi vào DbTruoc).
	XoaUser *BuocXoaUser `json:"xoaUser" yaml:"xoaUser"`
	// TienDongHo: đồng hồ ảo hiện hành tăng thêm n ms (bước gửi request không
	// khai dongHo thì dùng đồng hồ hiện hành).
	TienDongHo int64 `json:"tienDongHo" yaml:"tienDongHo"`

	// Năm bước của lát 2b (spec SP2 §12.5.3; hợp đồng 2b §2 Task 10). Mọi bước
	// chỉ chạy trên Redis DB 15 hay database test schema_selftest_<12 hex>.
	//
	// RedisLenh: MỘT lệnh tuỳ ý trên Redis DB 15 — [tên, đối số…] (HSET
	// tb:login:<ip> tokens 0 updated <ms>; SET login_attempts:email:<e> 5 EX
	// 900). Lệnh trả lỗi Redis ⇒ lượt chụp hỏng.
	RedisLenh []string `json:"redisLenh" yaml:"redisLenh"`
	// SuaUser: UPDATE iam.users đúng một dòng theo id (ghi vào DbTruoc).
	SuaUser *BuocSuaUser `json:"suaUser" yaml:"suaUser"`
	// IDUserMoi: ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT
	// '<uuid>'::uuid tới hết request đích (id user register tất định; ghi vào
	// DbTruoc). Đầu mục kế, default trả về public.uuid_generate_v7().
	IDUserMoi string `json:"idUserMoi" yaml:"idUserMoi"`
	// CommitLoi: tạo constraint trigger hoãn của spec SP2 §12.5.4 (COMMIT lỗi
	// P0001) tới hết request đích (ghi vào DbTruoc); đầu mục kế xoá.
	CommitLoi bool `json:"commitLoi" yaml:"commitLoi"`
	// LoginSai: POST /api/v1/auth/login thân {"email","password":MatKhauSai},
	// Lap lần (0 ⇒ 1); mỗi lần phải ra 401 "Email hoặc mật khẩu không chính
	// xác" (không thì lượt chụp hỏng).
	LoginSai *BuocLoginSai `json:"loginSai" yaml:"loginSai"`
}

// BuocSuaUser: các cột khai (nil ⇒ giữ) của dòng iam.users id. Password chỉ
// nhận chuỗi giữ chỗ ASCII in được không khoảng trắng, KHÔNG phải hash bcrypt
// (golden không mang hash; hợp đồng 2b §0).
type BuocSuaUser struct {
	ID       string  `json:"id" yaml:"id"`
	Status   *int    `json:"status" yaml:"status"`
	Deleted  *int    `json:"deleted" yaml:"deleted"`
	Password *string `json:"password" yaml:"password"`
}

// BuocLoginSai: email gửi nguyên văn; Lap 0 ⇒ 1.
type BuocLoginSai struct {
	Email string `json:"email" yaml:"email"`
	Lap   int    `json:"lap" yaml:"lap"`
}

// BuocLogin: email của một tài khoản trong auth-seed.sql; HangDoi.UUID đúng
// một sid; HangDoi.Hex32 nhiều nhất một XSRF (vắng ⇒ app offline tự cấp giá
// trị tất định).
type BuocLogin struct {
	Email   string   `json:"email" yaml:"email"`
	HangDoi *HangDoi `json:"hangDoi" yaml:"hangDoi"`
	DongHo  int64    `json:"dongHo" yaml:"dongHo"`
}

// BuocRefresh: Lap lần liên tiếp (0 ⇒ 1), mỗi lần dùng cookie mới nhất.
type BuocRefresh struct {
	DongHo int64 `json:"dongHo" yaml:"dongHo"`
	Lap    int   `json:"lap" yaml:"lap"`
}

// BuocLogout: Lap lần (0 ⇒ 1); KhongCSRF gửi không cặp XSRF — qua JWT và
// RateLimit (ZADD) rồi 403 ở CSRF, phiên không đổi (dựng 100 lượt cho ca 429).
type BuocLogout struct {
	DongHo    int64 `json:"dongHo" yaml:"dongHo"`
	Lap       int   `json:"lap" yaml:"lap"`
	KhongCSRF bool  `json:"khongCSRF" yaml:"khongCSRF"`
}

// BuocRedisSet: Ex > 0 ⇒ SET … EX Ex.
type BuocRedisSet struct {
	Key   string `json:"key" yaml:"key"`
	Value string `json:"value" yaml:"value"`
	Ex    int64  `json:"ex" yaml:"ex"`
}

type BuocRedisDel struct {
	Key string `json:"key" yaml:"key"`
}

type BuocXoaUser struct {
	ID string `json:"id" yaml:"id"`
}

// TokenGia thay cookie refreshToken (Noi "cookie") hay header Authorization
// "Bearer …" (Noi "bearer") THẬT của request đích: golden không mang token
// (A42). App offline và replay Go cùng dựng token từ các trường này — header
// {"alg":<Alg>,"typ":"JWT"}, payload theo thứ tự sub, role, sid, tokenType,
// iat, exp (chuỗi rỗng hay nil ⇒ claim vắng) — rồi ký HMAC bằng secret của Ky
// (access ⇒ JWT_SECRET, refresh ⇒ JWT_REFRESH_SECRET, khac ⇒ KhoaKyKhac), secret
// CI công khai. Sha256 do lượt chụp ghi (sha256 của token Nest đã nhận);
// replay kiểm trùng trước khi gửi.
type TokenGia struct {
	Noi       string `json:"noi" yaml:"noi"`
	Loai      string `json:"loai" yaml:"loai"`
	Sub       string `json:"sub" yaml:"sub"`
	Role      string `json:"role" yaml:"role"`
	SID       string `json:"sid" yaml:"sid"`
	TokenType string `json:"tokenType" yaml:"tokenType"`
	Ky        string `json:"ky" yaml:"ky"`
	Alg       string `json:"alg" yaml:"alg"`
	Iat       *int64 `json:"iat" yaml:"iat"`
	Exp       *int64 `json:"exp" yaml:"exp"`
	Sha256    string `json:"sha256" yaml:"sha256"`
}

// HeaderPayload trả byte header và payload của token (cùng byte với
// JSON.stringify của app offline; kiemTokenGia giới hạn chuỗi ở ASCII in được
// không có " và \, nên không chuỗi nào cần escape).
func (t TokenGia) HeaderPayload() (header, payload []byte) {
	header = []byte(`{"alg":"` + t.Alg + `","typ":"JWT"}`)
	var b bytes.Buffer
	b.WriteByte('{')
	them := func(k, v string) {
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + k + `":` + v)
	}
	for _, c := range []struct{ k, v string }{{"sub", t.Sub}, {"role", t.Role}, {"sid", t.SID}, {"tokenType", t.TokenType}} {
		if c.v != "" {
			them(c.k, `"`+c.v+`"`)
		}
	}
	if t.Iat != nil {
		them("iat", strconv.FormatInt(*t.Iat, 10))
	}
	if t.Exp != nil {
		them("exp", strconv.FormatInt(*t.Exp, 10))
	}
	b.WriteByte('}')
	return header, b.Bytes()
}

// Secret trả secret ký theo Ky: access ⇒ secretAccess, refresh ⇒ secretRefresh,
// khac ⇒ KhoaKyKhac.
func (t TokenGia) Secret(secretAccess, secretRefresh string) (string, error) {
	switch t.Ky {
	case "access":
		return secretAccess, nil
	case "refresh":
		return secretRefresh, nil
	case "khac":
		return KhoaKyKhac, nil
	}
	return "", fmt.Errorf("token.ky %q không hợp lệ", t.Ky)
}

// LaGoldenAuthOffline: r là golden offline auth (probe auth-offline).
func (r Request) LaGoldenAuthOffline() bool { return r.Probe == ProbeAuthOffline }

// MoiTruongProduction: golden chụp và replay với NODE_ENV / cfg.Env =
// "production" (TienToAuthOfflineProd).
func (r Request) MoiTruongProduction() bool {
	return r.LaGoldenAuthOffline() && strings.HasPrefix(r.ID, TienToAuthOfflineProd)
}

// KhongXFF: golden offline auth gửi không X-Forwarded-For (id hậu tố
// HauToKhongXFF; kiemXFF đòi vắng header đó).
func (r Request) KhongXFF() bool {
	return r.LaGoldenAuthOffline() && strings.HasSuffix(r.ID, HauToKhongXFF)
}

// LaRouteLat2b: request đích là login hay register — golden lát 2b, mang
// bcryptRounds và dbSau.
func (r Request) LaRouteLat2b() bool { return r.Path == PathAuthLogin || r.Path == PathAuthRegister }

var (
	// mauXFFAuthOff: X-Forwarded-For của golden offline auth — một IP
	// 10.121.0.<n>, n 1–254 (hợp đồng 2a §0 "XFF"). Cùng biểu thức với
	// MAU_XFF_AUTH_OFF của scripts/capture-golden.sh.
	mauXFFAuthOff = regexp.MustCompile(`^10\.121\.0\.([1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-4])$`)
	mauUUID       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	mauHex64      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// mauClaimGia: chuỗi claim của TokenGia — ASCII in được, không " và \.
	mauClaimGia = regexp.MustCompile(`^[\x20\x21\x23-\x5b\x5d-\x7e]*$`)
	// mauGiuCho: password của suaUser — ASCII in được, không khoảng trắng.
	mauGiuCho = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

// dauMatKhau: phần chung của hai dấu thay mật khẩu (authdiff.DauMatKhau,
// authdiff.DauMatKhauDai) — chỉ được nằm trong Body.
const dauMatKhau = "«matkhau"

// kiemProbeAuthOffline: luật của mục probe auth-offline — cùng luật với
// kiem_probe_auth_off của scripts/capture-golden.sh:
//   - id bắt đầu bằng TienToAuthOffline; POST PathAuthRefresh, PathAuthLogout,
//     PathAuthLogin hay PathAuthRegister;
//   - dongHo > 0; không special, auth, etagFrom, cursorFrom, es, redis, fixture;
//   - headers có đúng một X-Correlation-ID khác rỗng (randomUUID của app chỉ
//     cấp sid); X-Forwarded-For theo kiemXFF;
//   - dấu thay mật khẩu chỉ trong Body (không trong bodyB64, bodyLap, header,
//     bước dựng);
//   - hangDoi: uuid dạng UUID chữ thường, hex32 dạng 64 hex thường;
//   - truoc: mỗi bước đúng một trường (kiemBuoc); đồng hồ không lùi và không
//     vượt dongHo;
//   - token (kiemTokenGia).
func kiemProbeAuthOffline(r Request) error {
	if !strings.HasPrefix(r.ID, TienToAuthOffline) {
		return fmt.Errorf("probe %q: id phải bắt đầu bằng %q", ProbeAuthOffline, TienToAuthOffline)
	}
	if r.Method != "POST" || !slices.Contains([]string{PathAuthRefresh, PathAuthLogout, PathAuthLogin, PathAuthRegister}, r.Path) {
		return fmt.Errorf("probe %q chỉ chụp POST %s, %s, %s hay %s (có %s %q)", ProbeAuthOffline, PathAuthRefresh, PathAuthLogout,
			PathAuthLogin, PathAuthRegister, r.Method, r.Path)
	}
	if err := kiemDauMatKhau(r); err != nil {
		return err
	}
	if r.DongHo <= 0 {
		return fmt.Errorf("probe %q: dongHo (ms của đồng hồ ảo lúc gửi request đích) phải > 0", ProbeAuthOffline)
	}
	for _, c := range []struct {
		ten string
		co  bool
	}{
		{"special", r.Special != ""}, {"auth", r.Auth != ""}, {"etagFrom", r.EtagFrom != ""}, {"cursorFrom", r.CursorFrom != ""},
		{"es", r.ES != ""}, {"redis", r.Redis != nil}, {"fixture", len(r.Fixture) > 0},
	} {
		if c.co {
			return fmt.Errorf("probe %q: không được kèm %s", ProbeAuthOffline, c.ten)
		}
	}
	var corr []string
	for _, k := range slices.Sorted(maps.Keys(r.Headers)) {
		if strings.EqualFold(k, "X-Correlation-ID") {
			corr = append(corr, r.Headers[k])
		}
	}
	if len(corr) != 1 || corr[0] == "" {
		return fmt.Errorf("probe %q: cần đúng một header X-Correlation-ID khác rỗng (có %q)", ProbeAuthOffline, corr)
	}
	if err := kiemHangDoi("hangDoi", r.HangDoi); err != nil {
		return err
	}
	dongHo := int64(0)
	for i, b := range r.Truoc {
		var err error
		if dongHo, err = kiemBuoc(i, b, dongHo); err != nil {
			return err
		}
	}
	if r.DongHo < dongHo {
		return fmt.Errorf("probe %q: dongHo %d nhỏ hơn đồng hồ sau các bước dựng (%d)", ProbeAuthOffline, r.DongHo, dongHo)
	}
	if r.Token != nil {
		return kiemTokenGia(r)
	}
	return nil
}

// kiemDauMatKhau: dấu thay mật khẩu chỉ nằm trong Body (probe và replay chỉ
// thay ở đó; nằm chỗ khác thì gửi nguyên dấu — golden vô nghĩa).
func kiemDauMatKhau(r Request) error {
	cho := map[string]string{"bodyB64": "", "bodyLap": ""}
	if b, err := base64.StdEncoding.DecodeString(r.BodyB64); err == nil {
		cho["bodyB64"] = string(b)
	}
	if r.BodyLap != nil {
		cho["bodyLap"] = r.BodyLap.Mau
	}
	for k, v := range r.Headers {
		cho["header "+k] = k + v
	}
	if raw, err := json.Marshal(r.Truoc); err == nil {
		cho["truoc"] = string(raw)
	}
	for _, k := range slices.Sorted(maps.Keys(cho)) {
		if strings.Contains(cho[k], dauMatKhau) {
			return fmt.Errorf("probe %q: dấu thay mật khẩu (%s…») chỉ được nằm trong body văn bản, có trong %s", ProbeAuthOffline, dauMatKhau, k)
		}
	}
	return nil
}

// kiemTruongAuthOffline: dongHo, hangDoi, truoc, token chỉ đi cùng probe
// auth-offline; id tiền tố TienToAuthOffline bắt buộc có probe đó.
func kiemTruongAuthOffline(r Request) error {
	if r.Probe == ProbeAuthOffline {
		return kiemProbeAuthOffline(r)
	}
	if strings.HasPrefix(r.ID, TienToAuthOffline) {
		return fmt.Errorf("id tiền tố %q cần probe %q (không có thì là golden sống auth)", TienToAuthOffline, ProbeAuthOffline)
	}
	for _, c := range []struct {
		ten string
		co  bool
	}{
		{"dongHo", r.DongHo != 0}, {"hangDoi", r.HangDoi != nil}, {"truoc", r.Truoc != nil}, {"token", r.Token != nil},
	} {
		if c.co {
			return fmt.Errorf("%s chỉ đi cùng probe %q", c.ten, ProbeAuthOffline)
		}
	}
	return nil
}

func kiemHangDoi(ten string, h *HangDoi) error {
	if h == nil {
		return nil
	}
	for _, u := range h.UUID {
		if !mauUUID.MatchString(u) {
			return fmt.Errorf("%s.uuid %q không phải UUID chữ thường", ten, u)
		}
	}
	for _, x := range h.Hex32 {
		if !mauHex64.MatchString(x) {
			return fmt.Errorf("%s.hex32 %q không phải 64 hex thường", ten, x)
		}
	}
	return nil
}

// kiemBuoc kiểm bước thứ i với đồng hồ hiện hành dongHo; trả đồng hồ sau bước.
func kiemBuoc(i int, b BuocTruoc, dongHo int64) (int64, error) {
	ten := fmt.Sprintf("truoc[%d]", i)
	var co []string
	for _, c := range []struct {
		ten string
		co  bool
	}{
		{"login", b.Login != nil}, {"refresh", b.Refresh != nil}, {"logout", b.Logout != nil}, {"redisSet", b.RedisSet != nil},
		{"redisDel", b.RedisDel != nil}, {"xoaUser", b.XoaUser != nil}, {"tienDongHo", b.TienDongHo != 0},
		{"redisLenh", b.RedisLenh != nil}, {"suaUser", b.SuaUser != nil}, {"idUserMoi", b.IDUserMoi != ""},
		{"commitLoi", b.CommitLoi}, {"loginSai", b.LoginSai != nil},
	} {
		if c.co {
			co = append(co, c.ten)
		}
	}
	if len(co) != 1 {
		return 0, fmt.Errorf("%s: cần đúng một trường, có %q", ten, co)
	}
	gui := func(dh int64, lap int) (int64, error) {
		if lap < 0 {
			return 0, fmt.Errorf("%s: lap %d < 0", ten, lap)
		}
		if dh == 0 {
			dh = dongHo
		}
		if dh <= 0 || dh < dongHo {
			return 0, fmt.Errorf("%s: dongHo %d — phải > 0 và không lùi (đồng hồ hiện hành %d)", ten, dh, dongHo)
		}
		return dh, nil
	}
	switch {
	case b.Login != nil:
		if b.Login.Email == "" || b.Login.HangDoi == nil || len(b.Login.HangDoi.UUID) != 1 || len(b.Login.HangDoi.Hex32) > 1 {
			return 0, fmt.Errorf("%s.login: cần email, hangDoi.uuid đúng một sid, hangDoi.hex32 nhiều nhất một", ten)
		}
		if err := kiemHangDoi(ten+".login.hangDoi", b.Login.HangDoi); err != nil {
			return 0, err
		}
		return gui(b.Login.DongHo, 0)
	case b.Refresh != nil:
		return gui(b.Refresh.DongHo, b.Refresh.Lap)
	case b.Logout != nil:
		return gui(b.Logout.DongHo, b.Logout.Lap)
	case b.RedisSet != nil:
		if b.RedisSet.Key == "" || b.RedisSet.Ex < 0 {
			return 0, fmt.Errorf("%s.redisSet: cần key và ex ≥ 0", ten)
		}
	case b.RedisDel != nil:
		if b.RedisDel.Key == "" {
			return 0, fmt.Errorf("%s.redisDel: cần key", ten)
		}
	case b.XoaUser != nil:
		if !mauUUID.MatchString(b.XoaUser.ID) {
			return 0, fmt.Errorf("%s.xoaUser: id %q không phải UUID chữ thường", ten, b.XoaUser.ID)
		}
	case b.RedisLenh != nil:
		if len(b.RedisLenh) == 0 || b.RedisLenh[0] == "" {
			return 0, fmt.Errorf("%s.redisLenh: cần [tên lệnh, đối số…]", ten)
		}
		if !slices.Contains(LenhRedisDuoc, b.RedisLenh[0]) {
			return 0, fmt.Errorf("%s.redisLenh: lệnh %q không thuộc %q (chỉ lệnh ghi đơn giản trên một key)", ten, b.RedisLenh[0], LenhRedisDuoc)
		}
	case b.SuaUser != nil:
		s := b.SuaUser
		if !mauUUID.MatchString(s.ID) {
			return 0, fmt.Errorf("%s.suaUser: id %q không phải UUID chữ thường", ten, s.ID)
		}
		if s.Status == nil && s.Deleted == nil && s.Password == nil {
			return 0, fmt.Errorf("%s.suaUser: cần ít nhất một cột status, deleted, password", ten)
		}
		if s.Password != nil && (!mauGiuCho.MatchString(*s.Password) || strings.HasPrefix(*s.Password, "$")) {
			return 0, fmt.Errorf("%s.suaUser: password chỉ nhận chuỗi giữ chỗ ASCII in được, không khoảng trắng, không mở đầu bằng $", ten)
		}
	case b.IDUserMoi != "":
		if !mauUUID.MatchString(b.IDUserMoi) {
			return 0, fmt.Errorf("%s.idUserMoi: %q không phải UUID chữ thường", ten, b.IDUserMoi)
		}
	case b.CommitLoi:
	case b.LoginSai != nil:
		if b.LoginSai.Email == "" || b.LoginSai.Lap < 0 {
			return 0, fmt.Errorf("%s.loginSai: cần email và lap ≥ 0", ten)
		}
		// Gửi ở đồng hồ hiện hành: phải có bước đặt đồng hồ (> 0) trước.
		return gui(0, b.LoginSai.Lap)
	default:
		if b.TienDongHo < 0 {
			return 0, fmt.Errorf("%s: tienDongHo %d < 0", ten, b.TienDongHo)
		}
		return dongHo + b.TienDongHo, nil
	}
	return dongHo, nil
}

// kiemTokenGia: noi ∈ {cookie, bearer}, loai ∈ {access, refresh} (refresh
// không có role), ky ∈ {access, refresh, khac}, alg ∈ {HS256, HS384, HS512};
// chuỗi claim là ASCII in được không " và \; noi cookie ⇒ headers không khai
// Cookie, noi bearer ⇒ không khai Authorization (token là nguồn duy nhất của
// header đó); sha256 rỗng (requests.yaml) hay 64 hex (golden).
func kiemTokenGia(r Request) error {
	t := r.Token
	if !slices.Contains([]string{"cookie", "bearer"}, t.Noi) || !slices.Contains([]string{"access", "refresh"}, t.Loai) ||
		!slices.Contains([]string{"access", "refresh", "khac"}, t.Ky) || !slices.Contains([]string{"HS256", "HS384", "HS512"}, t.Alg) {
		return fmt.Errorf("token: noi %q (cookie|bearer), loai %q (access|refresh), ky %q (access|refresh|khac), alg %q (HS256|HS384|HS512)",
			t.Noi, t.Loai, t.Ky, t.Alg)
	}
	if t.Loai == "refresh" && t.Role != "" {
		return errors.New("token: loai refresh không có claim role")
	}
	for _, c := range []string{t.Sub, t.Role, t.SID, t.TokenType} {
		if !mauClaimGia.MatchString(c) {
			return fmt.Errorf("token: claim %q phải là ASCII in được, không \" và \\", c)
		}
	}
	tenHeader := map[string]string{"cookie": "Cookie", "bearer": "Authorization"}[t.Noi]
	for k := range r.Headers {
		if strings.EqualFold(k, tenHeader) {
			return fmt.Errorf("token noi %q: headers không được khai %s (token là nguồn duy nhất của header đó)", t.Noi, tenHeader)
		}
	}
	if t.Sha256 != "" && !mauHex64.MatchString(t.Sha256) {
		return fmt.Errorf("token.sha256 %q không phải 64 hex thường", t.Sha256)
	}
	return nil
}

// kiemYAMLAuthOffline: luật riêng của requests.yaml (không áp lên golden):
// token.sha256 do lượt chụp ghi, không khai tay.
func kiemYAMLAuthOffline(r Request) error {
	if r.Token != nil && r.Token.Sha256 != "" {
		return errors.New("token.sha256 do scripts/capture-golden.sh ghi vào golden — không khai trong requests.yaml")
	}
	return nil
}

// mauDbTruoc: một phần tử Record.DbTruoc — thao tác DB của bước dựng: 2a
// "xoaUser <uuid>"; 2b "suaUser <uuid> <cột>=<giá trị>…" (status, deleted,
// password theo thứ tự đó, mỗi cột nhiều nhất một lần), "idUserMoi <uuid>",
// "commitLoi". "suaUser <uuid>" không cột nào là sai (dungDbTruoc).
var mauDbTruoc = regexp.MustCompile(strings.ReplaceAll(
	`^(xoaUser @|suaUser @( status=-?[0-9]+)?( deleted=-?[0-9]+)?( password=[\x21-\x7e]+)?|idUserMoi @|commitLoi)$`,
	"@", `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`))

// dungDbTruoc: d đúng dạng mauDbTruoc và không phải "suaUser <uuid>" trơn.
func dungDbTruoc(d string) bool {
	ten, sau, _ := strings.Cut(d, " ")
	return mauDbTruoc.MatchString(d) && !(ten == "suaUser" && !strings.Contains(sau, "="))
}

// LoadAuthOffline đọc golden offline auth <id> ở chế độ STRICT (trường lạ là
// lỗi, kể cả trong request, dump, audit) rồi kiểm luật của bản ghi
// (kiemGoldenAuthOffline).
func LoadAuthOffline(id string) (Record, error) {
	raw, err := os.ReadFile(filepath.Join(ResponsesDir(), id+".json"))
	if err != nil {
		return Record{}, fmt.Errorf("đọc golden %q: %w", id, err)
	}
	return docAuthOffline(raw, id)
}

// docAuthOffline: thân của LoadAuthOffline trên nội dung file.
func docAuthOffline(raw []byte, id string) (Record, error) {
	var rec Record
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return rec, fmt.Errorf("golden %q (strict): %w", id, err)
	}
	if rec.Request.ID != id {
		return rec, fmt.Errorf("golden %q: request.id bên trong là %q", id, rec.Request.ID)
	}
	if err := kiemGoldenAuthOffline(rec); err != nil {
		return rec, fmt.Errorf("golden %q: %w", id, err)
	}
	return rec, nil
}

// kiemGoldenAuthOffline: luật của một golden offline auth đã ghi — request qua
// kiemProbeAuthOffline; nguon đúng; token (nếu có) mang sha256; dbTruoc đúng
// dạng; thanSha256 là 64 hex; Set-Cookie chỉ ở 201 (KS2 CS-C1).
func kiemGoldenAuthOffline(rec Record) error {
	r := rec.Request
	if r.Probe != ProbeAuthOffline {
		return fmt.Errorf("probe %q, muốn %q", r.Probe, ProbeAuthOffline)
	}
	if err := kiemProbeAuthOffline(r); err != nil {
		return err
	}
	if rec.Nguon != NguonCuaProbe(ProbeAuthOffline) {
		return fmt.Errorf("nguon %q, muốn %q", rec.Nguon, NguonCuaProbe(ProbeAuthOffline))
	}
	if r.Token != nil && !mauHex64.MatchString(r.Token.Sha256) {
		return errors.New("token.sha256 vắng — lượt chụp ghi sha256 của token Nest đã nhận")
	}
	for _, d := range rec.DbTruoc {
		if !dungDbTruoc(d) {
			return fmt.Errorf("dbTruoc %q sai dạng (muốn \"xoaUser <uuid>\", \"suaUser <uuid> <cột>=<giá trị>…\", \"idUserMoi <uuid>\" hay \"commitLoi\")", d)
		}
	}
	if r.LaRouteLat2b() && rec.BcryptRounds <= 0 {
		return fmt.Errorf("bcryptRounds %d — golden login/register ghi cost bcrypt của app lúc chụp (> 0)", rec.BcryptRounds)
	}
	if rec.BcryptRounds < 0 {
		return fmt.Errorf("bcryptRounds %d < 0", rec.BcryptRounds)
	}
	if !mauHex64.MatchString(rec.ThanSha256) {
		return fmt.Errorf("thanSha256 %q không phải 64 hex", rec.ThanSha256)
	}
	if (len(rec.SetCookie) > 0) != (rec.Status == 201) {
		return fmt.Errorf("status %d với %d dòng Set-Cookie — chỉ response 201 có Set-Cookie", rec.Status, len(rec.SetCookie))
	}
	return nil
}

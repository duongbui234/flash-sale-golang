package auth

// Test của route login ở mức package (spec SP2 §12.2, §5.6; hợp đồng 2b §2
// Task 7):
//   - -short: handler.login và service.DangNhap THẬT, authn.BoPhien THẬT trên
//     *goredis.Client có hook trả lời sẵn (redisThu, không mạng), kho user,
//     audit, quyền và phép so mật khẩu là MỘT bản giả ghi nhật ký theo thứ tự
//     (giaDangNhap) — thấy được bcrypt chạy ở đâu so với GET, SQL, INCR, DEL,
//     audit và lệnh phiên;
//   - REDIS DB 15 (skip -short): đăng nhập rồi làm mới trong cùng giây trên
//     Redis thật (NB-032).
//
// Vết lệnh Redis đầy đủ (kể cả RateLimit, TokenBucket), mốc đồng hồ, SQL thật
// và audit thật: cmd/api/auth_integration_test.go (TestAuthLogin_RouterThat_*).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Danh tính của test login: email user mẫu, IP (XFF) và mật khẩu sai cố định
// (hợp đồng 2b §0: SaiMatKhau1 — công khai, qua Matches). Mật khẩu ĐÚNG sinh
// mỗi lượt (matKhauDangNhapThu), hash lúc chạy, không vào repo.
const (
	emailDangNhapThu = "user-dang-nhap@auth.test"
	ipDangNhapThu    = "10.121.230.1"
	saiMatKhauThu    = "SaiMatKhau1"
	keyEmailThu      = "login_attempts:email:" + emailDangNhapThu
	keyIPThu         = "login_attempts:ip:" + ipDangNhapThu
)

var (
	onceMatKhauDangNhap sync.Once
	matKhauDangNhap     string
	hashDangNhap        string
)

// matKhauDangNhapThu trả (mật khẩu, hash cost 4 chữ phụ 2b) sinh một lần mỗi
// tiến trình test: "P" + 64 hex (authn.Hex32NgauNhien: 32 byte) + "1" — 66 ký
// tự, qua matKhauHopLe, không trùng SaiMatKhau1.
func matKhauDangNhapThu(t testing.TB) (string, string) {
	t.Helper()
	onceMatKhauDangNhap.Do(func() {
		pw := "P" + authn.Hex32NgauNhien() + "1"
		h, err := bamMatKhau(pw, 4)
		if err == nil {
			matKhauDangNhap, hashDangNhap = pw, h
		}
	})
	if hashDangNhap == "" {
		t.Fatal("không băm được mật khẩu thử")
	}
	return matKhauDangNhap, hashDangNhap
}

// giaDangNhap là kho user, bộ ghi audit, nguồn quyền và phép so mật khẩu giả
// của route login, ghi MỘT nhật ký chung theo thứ tự gọi; traLoiRedis là
// traLoi của redisThu trên cùng nhật ký. Nhật ký: "redis <lệnh> <key>",
// "sql <hàm>", "bcrypt dummy|user", "audit <action>", "quyen <role>".
type giaDangNhap struct {
	mu       sync.Mutex
	nk       []string
	dummy    string
	u        nguoiDungMK
	coUser   bool
	loiKho   error
	ds       []string
	loiQuyen error
	muc      []audit.Muc
	kv       map[string]string // giá trị Redis: GET đọc, INCR/SET ghi, DEL xoá
	loiRedis map[string]error  // "<lệnh> <key>" ⇒ lệnh đó lỗi
	daSo     []string          // hash của từng lời gọi khop, theo thứ tự (ID-037)
}

func (g *giaDangNhap) ghiNK(s string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.nk = append(g.nk, s)
}

func (g *giaDangNhap) nhatKy() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.nk)
}

func (g *giaDangNhap) userTheoID(_ context.Context, id string) (authn.NguoiDung, bool, error) {
	g.ghiNK("sql userTheoID")
	return g.u.NguoiDung, g.coUser && id == g.u.ID, g.loiKho
}

func (g *giaDangNhap) userTheoEmail(_ context.Context, email string) (nguoiDungMK, bool, error) {
	g.ghiNK("sql userTheoEmail")
	if g.loiKho != nil {
		return nguoiDungMK{}, false, g.loiKho
	}
	if !g.coUser || email != emailDangNhapThu {
		return nguoiDungMK{}, false, nil
	}
	return g.u, true, nil
}

func (g *giaDangNhap) batDauDangKy(context.Context, hanTx) (txDangKy, error) {
	return nil, errors.New("giaDangNhap: login không dùng batDauDangKy")
}

func (g *giaDangNhap) batDauAnDanh(context.Context) (txAnDanh, error) {
	return nil, errors.New("giaDangNhap: login không dùng batDauAnDanh")
}

func (g *giaDangNhap) Ghi(_ context.Context, m audit.Muc) {
	g.ghiNK("audit " + m.Action)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.muc = append(g.muc, m)
}

func (g *giaDangNhap) lay() []audit.Muc {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.muc)
}

func (g *giaDangNhap) QuyenCuaRole(_ context.Context, role string) ([]string, error) {
	g.ghiNK("quyen " + role)
	return g.ds, g.loiQuyen
}

// khop là service.khop: ghi hash nào được so (dummy hay của user) rồi so THẬT.
func (g *giaDangNhap) khop(hash, pw string) bool {
	g.mu.Lock()
	g.daSo = append(g.daSo, hash)
	g.mu.Unlock()
	if hash == g.dummy {
		g.ghiNK("bcrypt dummy")
	} else {
		g.ghiNK("bcrypt user")
	}
	return khopMatKhau(hash, pw)
}

// traLoiRedis trả lời như Redis cho các lệnh của login: GET (vắng ⇒ Nil),
// INCR (giá trị không phải số nguyên ⇒ lỗi như Redis), EXPIRE, DEL, SET, ZADD,
// ZCARD.
func (g *giaDangNhap) traLoiRedis(_ int, l []string) (any, error) {
	g.ghiNK("redis " + l[0] + " " + l[1])
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.loiRedis[l[0]+" "+l[1]]; err != nil {
		return nil, err
	}
	switch l[0] {
	case "get":
		if v, ok := g.kv[l[1]]; ok {
			return v, nil
		}
		return nil, goredis.Nil
	case "incr":
		n, err := strconv.ParseInt(cmp.Or(g.kv[l[1]], "0"), 10, 64)
		if err != nil {
			return nil, errors.New("ERR value is not an integer or out of range")
		}
		g.kv[l[1]] = strconv.FormatInt(n+1, 10)
		return n + 1, nil
	case "del":
		n := int64(0)
		for _, k := range l[1:] {
			if _, ok := g.kv[k]; ok {
				delete(g.kv, k)
				n++
			}
		}
		return n, nil
	case "set":
		g.kv[l[1]] = l[2]
		return "OK", nil
	case "expire", "zadd", "zcard":
		return int64(1), nil
	}
	return nil, fmt.Errorf("giaDangNhap: lệnh lạ %v", l)
}

// moiGiaDangNhap: user mẫu USER có hash của mật khẩu thử, dummy cost 4,
// quyền thử, Redis trống.
func moiGiaDangNhap(t *testing.T) *giaDangNhap {
	t.Helper()
	_, h := matKhauDangNhapThu(t)
	return &giaDangNhap{dummy: dummyThu(t), u: nguoiDungMK{NguoiDung: authn.NguoiDung{ID: uidThu, Role: "USER"}, MatKhau: h},
		coUser: true, ds: []string{"product:read", "cart:read"}, kv: map[string]string{}, loiRedis: map[string]error{}}
}

// moiRouteDangNhap: route login thật dựng tay — handler, service, BoPhien
// trên redisThu (sid cố định sidThu, đồng hồ dongHoThu) — sau
// middleware.CorrelationID và jsbody.Middleware như buildMux. Không RateLimit,
// không TokenBucket (cmd/api khoá phần đó).
func moiRouteDangNhap(t *testing.T, g *giaDangNhap, env string) (http.Handler, *ghiLog) {
	t.Helper()
	rdb, _ := moiRedisThu(t, g.traLoiRedis)
	cfg := cfgThu(env)
	lg := &ghiLog{}
	svc := &service{phien: authn.NewBoPhien(rdb, cfg, dongHoThu, func() string { return sidThu }), rdb: rdb, kho: g,
		audit: g, quyen: g, secretRefresh: secretRefreshThu, now: dongHoThu, log: slog.New(lg), dummy: g.dummy, khop: g.khop}
	h := &handler{svc: svc, now: dongHoThu, sinhHex32: func() string { return hexThu }, secure: env == "production"}
	r := chi.NewRouter()
	r.Use(middleware.CorrelationID, jsbody.Middleware(nil))
	r.Post("/api/v1/auth/login", h.login)
	return r, lg
}

func goiDangNhap(h http.Handler, email, pw string) *httptest.ResponseRecorder {
	than := fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ipDangNhapThu)
	req.Header.Set("X-Correlation-ID", "corr-thu-login")
	req.Header.Set("User-Agent", "ua-thu-login")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Spec SP2 §12.2 bước 5–8, §6.1 (A11, NB-040; hợp đồng 2b §4 dòng 2 và 4):
// khopMatKhau LUÔN chạy đúng một lần, sau GET email, GET ip và tra user, kể
// cả khi không có user (so với dummy) và khi email hay IP đã bị khoá (so với
// hash của user); khoá chỉ xét SAU bcrypt; email thắng IP; bị khoá thì không
// INCR, không audit, không DEL, không phiên. "0x14" ở IP là 20 (parseInt).
func TestDangNhap_DummyLuonChay(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	dau := []string{"redis get " + keyEmailThu, "redis get " + keyIPThu, "sql userTheoEmail"}
	tang := []string{"redis incr " + keyEmailThu, "redis expire " + keyEmailThu, "redis incr " + keyIPThu,
		"redis expire " + keyIPThu, "audit user.login.failed"}
	for _, ca := range []struct {
		ten     string
		coUser  bool
		kv      map[string]string
		pw, msg string
		bcrypt  string
		phanSau []string
		soAudit int
		lyDoSai string
	}{
		{"khong-user", false, nil, pw, msgSaiMatKhau, "bcrypt dummy", tang, 1, lyDoKhongCoUser},
		{"khong-user-khoa-email", false, map[string]string{keyEmailThu: "5"}, pw, msgKhoaEmail, "bcrypt dummy", nil, 0, ""},
		{"khong-user-khoa-ip", false, map[string]string{keyIPThu: "20"}, pw, msgKhoaIP, "bcrypt dummy", nil, 0, ""},
		{"user-sai", true, nil, saiMatKhauThu, msgSaiMatKhau, "bcrypt user", tang, 1, lyDoSaiMatKhau},
		{"user-dung-khoa-email", true, map[string]string{keyEmailThu: "5"}, pw, msgKhoaEmail, "bcrypt user", nil, 0, ""},
		{"user-dung-khoa-ip-hex", true, map[string]string{keyIPThu: "0x14"}, pw, msgKhoaIP, "bcrypt user", nil, 0, ""},
		{"user-sai-khoa-ca-hai", true, map[string]string{keyEmailThu: "7", keyIPThu: "25"}, saiMatKhauThu, msgKhoaEmail, "bcrypt user", nil, 0, ""},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			g := moiGiaDangNhap(t)
			g.coUser = ca.coUser
			for k, v := range ca.kv {
				g.kv[k] = v
			}
			h, _ := moiRouteDangNhap(t, g, "test")
			rec := goiDangNhap(h, emailDangNhapThu, ca.pw)
			if rec.Code != http.StatusUnauthorized || httpxtest.Cu(rec.Body.String()) != thanLoi(ca.msg) {
				t.Errorf("= %d %s, muốn 401 %s", rec.Code, rec.Body, thanLoi(ca.msg))
			}
			if muon := slices.Concat(dau, []string{ca.bcrypt}, ca.phanSau); !slices.Equal(g.nhatKy(), muon) {
				t.Errorf("nhật ký =\n  %s\nmuốn\n  %s", strings.Join(g.nhatKy(), "\n  "), strings.Join(muon, "\n  "))
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			ms := g.lay()
			if len(ms) != ca.soAudit {
				t.Fatalf("audit = %+v, muốn %d dòng", ms, ca.soAudit)
			}
			if ca.soAudit == 1 {
				muon := audit.Muc{UserID: "", Action: "user.login.failed", EntityType: "User", EntityID: emailDangNhapThu,
					NewValue: []byte(`{"ip":"` + ipDangNhapThu + `","reason":"` + ca.lyDoSai + `"}`),
					Nguon:    audit.Nguon{IP: ipDangNhapThu, UserAgent: "ua-thu-login", CorrelationID: "corr-thu-login"}}
				if fmt.Sprint(ms[0]) != fmt.Sprint(muon) {
					t.Errorf("audit = %+v\nmuốn %+v", ms[0], muon)
				}
			}
			for k, v := range ca.kv {
				if g.kv[k] != v {
					t.Errorf("%s = %q sau request, muốn giữ %q (bị khoá: không INCR, không DEL)", k, g.kv[k], v)
				}
			}
		})
	}
}

// ID-037 (NB-040 "kênh hai"; chủ dự án chốt 2026-10-12): đếm lời gọi so mật
// khẩu (khop), KHÔNG đo thời gian. Email vắng ⇒ đúng một lần với dummy; user có
// hash bcrypt chuẩn ⇒ đúng một lần với hash user, không lần nào với dummy;
// user có hash KHÔNG phải bcrypt chuẩn (laHashBcryptChuan false: "__anonymized__"
// của user đã anonymize, rỗng, chữ phụ "$2y$", hash cắt cụt) ⇒ so hash user
// (false tức thì như Nest) rồi THÊM đúng một lần với dummy (kết quả bỏ đi), kể
// cả khi đã bị khoá. HTTP và state giữ như Nest: 401 cùng thân, không
// Set-Cookie, cùng vết Redis/SQL/audit (reason wrong_password) như user sai mật
// khẩu; bị khoá thì không INCR, không audit. Mật khẩu gửi là mật khẩu ĐÚNG của
// hash gốc: "$2y$" và hash cắt cụt vẫn không khớp.
func TestDangNhap_ID037_HashLaSoThemDummy(t *testing.T) {
	pw, h := matKhauDangNhapThu(t)
	dau := []string{"redis get " + keyEmailThu, "redis get " + keyIPThu, "sql userTheoEmail"}
	tang := []string{"redis incr " + keyEmailThu, "redis expire " + keyEmailThu, "redis incr " + keyIPThu,
		"redis expire " + keyIPThu, "audit user.login.failed"}
	dummy := dummyThu(t)
	type ca struct {
		ten     string
		coUser  bool
		hash    string
		kv      map[string]string
		pw, msg string
		daSo    func(u string) []string // hash được so, theo thứ tự (u = hash của user)
		bcrypt  []string
		phanSau []string
		lyDo    string
	}
	chiDummy := func(string) []string { return []string{dummy} }
	chiUser := func(u string) []string { return []string{u} }
	userRoiDummy := func(u string) []string { return []string{u, dummy} }
	cas := []ca{
		{"email-vang", false, h, nil, pw, msgSaiMatKhau, chiDummy, []string{"bcrypt dummy"}, tang, lyDoKhongCoUser},
		{"bcrypt-sai", true, h, nil, saiMatKhauThu, msgSaiMatKhau, chiUser, []string{"bcrypt user"}, tang, lyDoSaiMatKhau},
		{"bcrypt-sai-khoa-email", true, h, map[string]string{keyEmailThu: "5"}, saiMatKhauThu, msgKhoaEmail, chiUser,
			[]string{"bcrypt user"}, nil, ""},
	}
	for _, hl := range []struct{ ten, hash string }{
		{"anonymized", "__anonymized__"},
		{"rong", ""},
		{"2y", "$2y$" + h[4:]},
		{"cat-cut", h[:59]},
	} {
		cas = append(cas,
			ca{"la-" + hl.ten, true, hl.hash, nil, pw, msgSaiMatKhau, userRoiDummy, []string{"bcrypt user", "bcrypt dummy"},
				tang, lyDoSaiMatKhau},
			ca{"la-" + hl.ten + "-khoa-email", true, hl.hash, map[string]string{keyEmailThu: "5"}, pw, msgKhoaEmail, userRoiDummy,
				[]string{"bcrypt user", "bcrypt dummy"}, nil, ""},
			ca{"la-" + hl.ten + "-khoa-ip", true, hl.hash, map[string]string{keyIPThu: "20"}, pw, msgKhoaIP, userRoiDummy,
				[]string{"bcrypt user", "bcrypt dummy"}, nil, ""},
		)
	}
	for _, c := range cas {
		t.Run(c.ten, func(t *testing.T) {
			if c.coUser && c.hash != h && laHashBcryptChuan(c.hash) {
				t.Fatalf("hash %q của ca lạ lại là bcrypt chuẩn", c.hash)
			}
			g := moiGiaDangNhap(t)
			g.coUser, g.u.MatKhau = c.coUser, c.hash
			for k, v := range c.kv {
				g.kv[k] = v
			}
			r, _ := moiRouteDangNhap(t, g, "test")
			rec := goiDangNhap(r, emailDangNhapThu, c.pw)
			if rec.Code != http.StatusUnauthorized || httpxtest.Cu(rec.Body.String()) != thanLoi(c.msg) {
				t.Errorf("= %d %s, muốn 401 %s", rec.Code, rec.Body, thanLoi(c.msg))
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			g.mu.Lock()
			daSo := slices.Clone(g.daSo)
			g.mu.Unlock()
			if muon := c.daSo(c.hash); !slices.Equal(daSo, muon) {
				t.Errorf("khop đã so %q, muốn %q", daSo, muon)
			}
			if muon := slices.Concat(dau, c.bcrypt, c.phanSau); !slices.Equal(g.nhatKy(), muon) {
				t.Errorf("nhật ký =\n  %s\nmuốn\n  %s", strings.Join(g.nhatKy(), "\n  "), strings.Join(muon, "\n  "))
			}
			ms := g.lay()
			if c.lyDo == "" {
				if len(ms) != 0 {
					t.Errorf("audit = %+v, muốn không dòng nào (bị khoá)", ms)
				}
			} else {
				muon := audit.Muc{UserID: "", Action: "user.login.failed", EntityType: "User", EntityID: emailDangNhapThu,
					NewValue: []byte(`{"ip":"` + ipDangNhapThu + `","reason":"` + c.lyDo + `"}`),
					Nguon:    audit.Nguon{IP: ipDangNhapThu, UserAgent: "ua-thu-login", CorrelationID: "corr-thu-login"}}
				if len(ms) != 1 || fmt.Sprint(ms[0]) != fmt.Sprint(muon) {
					t.Errorf("audit = %+v\nmuốn [%+v]", ms, muon)
				}
			}
			for k, v := range c.kv {
				if g.kv[k] != v {
					t.Errorf("%s = %q sau request, muốn giữ %q (bị khoá: không INCR, không DEL)", k, g.kv[k], v)
				}
			}
		})
	}
}

// Login thành công ở mức handler (spec SP2 §12.2 bước 5–11, §4.3 khối LOGIN):
// thứ tự GET email, GET ip, tra user, bcrypt (hash của user), DEL hai key của
// request, audit user.login.success {ip} TRƯỚC lệnh phiên đầu tiên (SET
// session), ZADD, SET refresh_token, ZCARD, rồi QuyenCuaRole với role TỪ DB.
// PhatHanh nhánh sid mới (không GET session cũ). 201 đúng byte, Set-Cookie
// refreshToken rồi XSRF-TOKEN (production: Secure); log auth.phat_phien
// {sid, userId}. Token so với oracle độc lập testauth.
func TestDangNhap_ThanhCong_ThuTuVaAudit(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			g := moiGiaDangNhap(t)
			g.u.Role = "SELLER"
			g.kv[keyEmailThu], g.kv[keyIPThu] = "3", "7"
			h, lg := moiRouteDangNhap(t, g, env)
			rec := goiDangNhap(h, emailDangNhapThu, pw)
			access, err := testauth.MintAccess(secretAccessThu, uidThu, "SELLER", sidThu, dongHoThu(), 900*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			refresh := refreshThu(t, uidThu, sidThu, dongHoThu())
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["product:read","cart:read"]},"msg":"Đăng nhập thành công"}`
			if rec.Code != http.StatusCreated || rec.Body.String() != than {
				t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			het := dongHoThu().Add(7 * 24 * time.Hour).Format(http.TimeFormat)
			muonCookie := []string{
				"refreshToken=" + refresh + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=" + het + "; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=" + hexThu + "; Max-Age=604800; Path=/; Expires=" + het + secure + "; SameSite=Strict",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			muonNK := []string{"redis get " + keyEmailThu, "redis get " + keyIPThu, "sql userTheoEmail", "bcrypt user",
				"redis del " + keyEmailThu, "audit user.login.success", "redis set session:" + sidThu,
				"redis zadd user_sessions:" + uidThu, "redis set refresh_token:" + sidThu, "redis zcard user_sessions:" + uidThu,
				"quyen SELLER"}
			if got := g.nhatKy(); !slices.Equal(got, muonNK) {
				t.Errorf("nhật ký =\n  %s\nmuốn\n  %s", strings.Join(got, "\n  "), strings.Join(muonNK, "\n  "))
			}
			if _, con := g.kv[keyEmailThu]; con || g.kv[keyIPThu] != "" {
				t.Errorf("bộ đếm còn sau login đúng: %v", g.kv)
			}
			phien := `{"userId":"` + uidThu + `","role":"SELLER","createdAt":1791170430500,"lastAuthAt":1791170430500,"lastSeenAt":1791170430500}`
			if g.kv["session:"+sidThu] != phien {
				t.Errorf("session = %s, muốn %s", g.kv["session:"+sidThu], phien)
			}
			muonAudit := []audit.Muc{{UserID: uidThu, Action: "user.login.success", EntityType: "User", EntityID: uidThu,
				NewValue: []byte(`{"ip":"` + ipDangNhapThu + `"}`),
				Nguon:    audit.Nguon{IP: ipDangNhapThu, UserAgent: "ua-thu-login", CorrelationID: "corr-thu-login"}}}
			if got := g.lay(); fmt.Sprint(got) != fmt.Sprint(muonAudit) {
				t.Errorf("audit = %+v\nmuốn %+v", got, muonAudit)
			}
			logs := lg.lay()
			if len(logs) != 1 || logs[0].msg != "auth.phat_phien" || logs[0].corr != "corr-thu-login" ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidThu, "userId": uidThu}) {
				t.Errorf("log = %+v, muốn một dòng auth.phat_phien {sid, userId} với correlation corr-thu-login", logs)
			}
		})
	}
}

// Spec SP2 §12.2 "Lỗi Redis hay PG ở bước nào trả 500 ở bước đó, không chạy
// bước sau" (Nest: await ném): 500 "Internal server error", không Set-Cookie.
// GET email lỗi thì GET ip vẫn gửi (Promise.all). INCR/EXPIRE lỗi ⇒ không
// audit (NB-042). DEL lỗi ⇒ không audit. Lỗi ở lệnh phiên hay QuyenCuaRole ⇒
// audit user.login.success ĐÃ gửi (trước PhatHanh, như auth.service.ts:115-123).
func TestDangNhap_LoiTungBuoc_500(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	loi := errors.New("hạ tầng sập")
	for _, ca := range []struct {
		ten     string
		pw      string
		loiTai  string // "<lệnh> <key>" của Redis; "sql" ⇒ kho lỗi; "quyen" ⇒ QuyenCuaRole lỗi
		cuoi    string // mục cuối của nhật ký
		soNK    int
		soAudit int
	}{
		{"get-email", pw, "get " + keyEmailThu, "redis get " + keyIPThu, 2, 0},
		{"get-ip", pw, "get " + keyIPThu, "redis get " + keyIPThu, 2, 0},
		{"sql", pw, "sql", "sql userTheoEmail", 3, 0},
		{"incr-email", saiMatKhauThu, "incr " + keyEmailThu, "redis incr " + keyEmailThu, 5, 0},
		{"expire-email", saiMatKhauThu, "expire " + keyEmailThu, "redis expire " + keyEmailThu, 6, 0},
		{"incr-ip", saiMatKhauThu, "incr " + keyIPThu, "redis incr " + keyIPThu, 7, 0},
		{"expire-ip", saiMatKhauThu, "expire " + keyIPThu, "redis expire " + keyIPThu, 8, 0},
		{"del", pw, "del " + keyEmailThu, "redis del " + keyEmailThu, 5, 0},
		{"set-session", pw, "set session:" + sidThu, "redis set session:" + sidThu, 7, 1},
		{"zcard", pw, "zcard user_sessions:" + uidThu, "redis zcard user_sessions:" + uidThu, 10, 1},
		{"quyen", pw, "quyen", "quyen USER", 11, 1},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			g := moiGiaDangNhap(t)
			switch ca.loiTai {
			case "sql":
				g.loiKho = loi
			case "quyen":
				g.loiQuyen = loi
			default:
				g.loiRedis[ca.loiTai] = loi
			}
			h, _ := moiRouteDangNhap(t, g, "test")
			rec := goiDangNhap(h, emailDangNhapThu, ca.pw)
			if rec.Code != http.StatusInternalServerError || httpxtest.Cu(rec.Body.String()) != thanLoi("Internal server error") {
				t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			nk := g.nhatKy()
			if len(nk) != ca.soNK || nk[len(nk)-1] != ca.cuoi {
				t.Errorf("nhật ký = %q, muốn %d mục, dừng ở %q", nk, ca.soNK, ca.cuoi)
			}
			if n := len(g.lay()); n != ca.soAudit {
				t.Errorf("số dòng audit = %d, muốn %d", n, ca.soAudit)
			}
		})
	}
}

// Spec SP2 §12.1 M7, §12.4 (hợp đồng 2b §2 Task 7): auth.New không trả error,
// nên Deps.DummyBcrypt rỗng là lỗi wiring — panic với thông điệp chỉ ra chỗ
// sửa (run() phải gọi auth.SinhDummy). Có dummy ⇒ service giữ đúng chuỗi đó.
func TestNew_DummyRong_Panic(t *testing.T) {
	rdb, _ := moiRedisThu(t, camRedis)
	gs := guard.Set{
		Verifier: authn.NewVerifier(cfgThu("test"), rdb, nil),
		Limiter:  ratelimit.New(nil, 100, time.Minute, slog.New(slog.DiscardHandler), nil),
		Quyen:    &checkerThu{},
	}
	func() {
		defer func() {
			if r := recover(); fmt.Sprint(r) != "auth: Deps.DummyBcrypt rỗng — run() phải gọi auth.SinhDummy" {
				t.Errorf("recover = %v, muốn panic Deps.DummyBcrypt rỗng", r)
			}
		}()
		New(Deps{Redis: rdb, Cfg: cfgThu("test"), Guards: gs})
	}()
	m := New(Deps{Redis: rdb, Cfg: cfgThu("test"), Guards: gs, DummyBcrypt: dummyThu(t)})
	if m.h.svc.dummy != dummyThu(t) || m.h.svc.khop != nil {
		t.Errorf("service.dummy chưa nhận Deps.DummyBcrypt, hay khop khác nil (production phải dùng khopMatKhau)")
	}
}

// dongHoDangNhap: đồng hồ tiêm đặt lại được giữa các lượt.
type dongHoDangNhap struct {
	mu sync.Mutex
	t  time.Time
}

func (d *dongHoDangNhap) now() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.t
}

func (d *dongHoDangNhap) dat(t time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.t = t
}

// NB-032 phần login (spec SP2 §9, §12.5.7; hợp đồng 2b §4 dòng 5), trên Redis
// DB 15 thật: login rồi refresh bằng cookie vừa nhận trong CÙNG giây iat ⇒
// access và refresh mới trùng TỪNG BYTE cái login phát (cùng sid, sub, role,
// iat), refresh_token giữ sha256 của cookie cũ; sang giây khác ⇒ token mới.
// Login lần hai trong cùng giây được sid mới (PhatHanh nhánh sidCu rỗng) ⇒
// token khác hẳn lần một: hai phiên song song.
func TestDangNhap_RoiLamMoiCungGiay_TrungByte(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	pw, _ := matKhauDangNhapThu(t)
	g := moiGiaDangNhap(t)
	dh := &dongHoDangNhap{}
	sids := []string{"0199f9b0-0000-4000-8000-0000000002a1", "0199f9b0-0000-4000-8000-0000000002a2"}
	var mu sync.Mutex
	sinh := func() string {
		mu.Lock()
		defer mu.Unlock()
		s := sids[0]
		sids = sids[1:]
		return s
	}
	cfg := cfgThu("test")
	svc := &service{phien: authn.NewBoPhien(rdb, cfg, dh.now, sinh), rdb: rdb, kho: g, audit: g, quyen: g,
		secretRefresh: secretRefreshThu, now: dh.now, log: slog.New(slog.DiscardHandler), dummy: g.dummy}
	ng := audit.Nguon{IP: ipDangNhapThu, UserAgent: "ua", CorrelationID: "corr-nb032-login"}
	t0 := dongHoThu() // …30.500

	dh.dat(t0)
	dn, err := svc.DangNhap(ctx, emailDangNhapThu, pw, ng)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	dh.dat(t0.Add(300 * time.Millisecond))
	lm, err := svc.LamMoi(ctx, dn.Refresh, ng)
	if err != nil {
		t.Fatalf("refresh cùng giây: %v", err)
	}
	if lm.Access != dn.Access || lm.Refresh != dn.Refresh {
		t.Errorf("refresh cùng giây iat: access trùng %v, refresh trùng %v; muốn trùng byte token của login (NB-032)",
			lm.Access == dn.Access, lm.Refresh == dn.Refresh)
	}
	if rt, err := rdb.Get(ctx, "refresh_token:"+"0199f9b0-0000-4000-8000-0000000002a1").Result(); err != nil || rt != bamHexDua(dn.Refresh) {
		t.Errorf("refresh_token sau refresh cùng giây = (%q, %v), muốn sha256 của cookie login", rt, err)
	}

	dh.dat(t0.Add(400 * time.Millisecond))
	dn2, err := svc.DangNhap(ctx, emailDangNhapThu, pw, ng)
	if err != nil {
		t.Fatalf("login lần hai: %v", err)
	}
	if dn2.Access == dn.Access || dn2.Refresh == dn.Refresh {
		t.Errorf("login lần hai cùng giây trùng token lần một: muốn sid mới mỗi lần login")
	}
	if n, err := rdb.ZCard(ctx, "user_sessions:"+uidThu).Result(); err != nil || n != 2 {
		t.Errorf("ZCARD user_sessions = (%d, %v), muốn 2 phiên", n, err)
	}

	dh.dat(t0.Add(time.Second))
	lm2, err := svc.LamMoi(ctx, dn.Refresh, ng)
	if err != nil {
		t.Fatalf("refresh sang giây khác: %v", err)
	}
	if lm2.Access == dn.Access || lm2.Refresh == dn.Refresh {
		t.Errorf("refresh sang giây khác vẫn trùng token của login")
	}
}

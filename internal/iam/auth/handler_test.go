package auth

// Unit test của route refresh, logout (-short, không hạ tầng): handler và
// service THẬT, authn.BoPhien THẬT trên một *goredis.Client có hook trả lời
// sẵn — tham số lệnh đi qua đúng đường mã hoá của go-redis nhưng hook không
// gọi tiếp nên không chạm mạng (mẫu internal/search/cache_test.go) — cộng kho
// user, audit và quyền giả. Luồng đầy đủ trên Redis DB 15 và Postgres thật,
// qua buildRouter, ở cmd/api/auth_integration_test.go. Anonymize (lát 2c):
// TestAnonymize_ThanVaThuTu_KhongHaTang ở đây (kho và tx giả); luồng thật ở
// andanh_integration_test.go và cmd/api/auth_anonymize_integration_test.go.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// Secret CI công khai (.github/workflows/ci.yml), danh tính và đồng hồ thử.
const (
	secretAccessThu  = "ci-secret"
	secretRefreshThu = "ci-refresh-secret"
	uidThu           = "0199f9b0-0000-7000-8000-000000000001"
	sidThu           = "0199f9b0-0000-4000-8000-0000000000a1"
	hexThu           = "3f1e6a0c9b8d7e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f"
	msThu            = int64(1791170430500) // 2026-10-05T03:20:30.500Z
	phienThu         = `{"userId":"0199f9b0-0000-7000-8000-000000000001","role":"USER","createdAt":1791170000000,"lastAuthAt":1791170000000,"lastSeenAt":1791170000000}`
)

func dongHoThu() time.Time { return time.UnixMilli(msThu).UTC() }

func cfgThu(env string) *config.Config {
	return &config.Config{Env: env, JWTSecret: secretAccessThu, JWTRefreshSecret: secretRefreshThu}
}

// redisThu: hook trả lời từng lệnh bằng traLoi(i, lệnh) — i là số thứ tự lệnh
// từ 0, lệnh là tên thường như go-redis gửi rồi tham số dạng chuỗi — và ghi
// nhật ký mọi lệnh. traLoi trả goredis.Nil cho giá trị vắng.
type redisThu struct {
	mu     sync.Mutex
	lenh   [][]string
	traLoi func(i int, l []string) (any, error)
}

func moiRedisThu(t *testing.T, traLoi func(i int, l []string) (any, error)) (*goredis.Client, *redisThu) {
	t.Helper()
	g := &redisThu{traLoi: traLoi}
	// Cổng 9 (discard): hook lỡ gọi tiếp thì lệnh lỗi, không chạm Redis thật.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisThu) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (g *redisThu) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error { return g.tra(cmd) }
}

func (g *redisThu) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		for _, c := range cmds {
			if err := g.tra(c); err != nil {
				return err
			}
		}
		return nil
	}
}

func (g *redisThu) tra(cmd goredis.Cmder) error {
	l := make([]string, len(cmd.Args()))
	for i, a := range cmd.Args() {
		switch x := a.(type) {
		case float64:
			l[i] = strconv.FormatFloat(x, 'f', -1, 64)
		default:
			l[i] = fmt.Sprint(x)
		}
	}
	l[0] = strings.ToLower(l[0])
	g.mu.Lock()
	i := len(g.lenh)
	g.lenh = append(g.lenh, l)
	g.mu.Unlock()
	v, err := g.traLoi(i, l)
	if err != nil {
		cmd.SetErr(err)
		return err
	}
	switch c := cmd.(type) {
	case *goredis.StringCmd:
		c.SetVal(v.(string))
	case *goredis.IntCmd:
		c.SetVal(v.(int64))
	case *goredis.StringSliceCmd:
		c.SetVal(v.([]string))
	case *goredis.Cmd:
		c.SetVal(v)
	default:
		err = fmt.Errorf("redisThu: kiểu lệnh chưa hỗ trợ %T", cmd)
		cmd.SetErr(err)
	}
	return err
}

func (g *redisThu) vet() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.lenh)
}

// camRedis: mọi lệnh lỗi — dùng để chứng minh nhánh không chạm Redis.
func camRedis(int, []string) (any, error) {
	return nil, errors.New("redisThu: không được gửi lệnh nào")
}

// traLoiLamMoi trả lời đúng chuỗi lệnh của một refresh thành công (spec SP2
// §4.3, phần BoPhien): GET session, GETDEL refresh_token (hash của cookie),
// GET session, SET, ZADD, SET, ZCARD.
func traLoiLamMoi(cookie string) func(int, []string) (any, error) {
	bam := sha256.Sum256([]byte(cookie))
	return func(_ int, l []string) (any, error) {
		switch l[0] {
		case "get":
			return phienThu, nil
		case "getdel":
			return hex.EncodeToString(bam[:]), nil
		case "set":
			return "OK", nil
		case "zadd", "zcard":
			return int64(1), nil
		}
		return nil, fmt.Errorf("lệnh lạ %v", l)
	}
}

type khoGia struct {
	mu  sync.Mutex
	u   authn.NguoiDung
	co  bool
	err error
	goi []string
}

func (k *khoGia) userTheoID(_ context.Context, id string) (authn.NguoiDung, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.goi = append(k.goi, id)
	return k.u, k.co, k.err
}

// userTheoEmail, batDauDangKy (khoUser lát 2b), batDauAnDanh (lát 2c): route
// refresh, logout không gọi; test 2a gọi nhầm thì nhận lỗi.
func (k *khoGia) userTheoEmail(context.Context, string) (nguoiDungMK, bool, error) {
	return nguoiDungMK{}, false, errors.New("khoGia: route 2a không dùng userTheoEmail")
}

func (k *khoGia) batDauDangKy(context.Context, hanTx) (txDangKy, error) {
	return nil, errors.New("khoGia: route 2a không dùng batDauDangKy")
}

func (k *khoGia) batDauAnDanh(context.Context) (txAnDanh, error) {
	return nil, errors.New("khoGia: route 2a/2b không dùng batDauAnDanh")
}

type auditGia struct {
	mu  sync.Mutex
	muc []audit.Muc
}

func (a *auditGia) Ghi(_ context.Context, m audit.Muc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.muc = append(a.muc, m)
}

func (a *auditGia) lay() []audit.Muc {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.muc)
}

type quyenGia struct {
	ds  []string
	err error
	goi []string
}

func (q *quyenGia) QuyenCuaRole(_ context.Context, role string) ([]string, error) {
	q.goi = append(q.goi, role)
	return q.ds, q.err
}

// checkerThu: authz.Checker giả tại chỗ cho mọi guard.Set dựng trong test của
// package này (lát 2c: Mount bọc anonymize bằng guard.Perm, panic khi
// Set.Quyen nil). ADMIN có mọi quyền, role khác không có quyền nào; ghi lời
// gọi "<role> <permission>". Không đọc snapshot permission (checkerGia của
// cmd/api ở package main, không dùng được ở đây).
type checkerThu struct {
	mu  sync.Mutex
	goi []string
}

func (c *checkerThu) CoQuyen(_ context.Context, role string, p authz.Permission) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.goi = append(c.goi, role+" "+string(p))
	return role == "ADMIN", nil
}

func (c *checkerThu) loiGoi() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.goi)
}

// ghiLog: slog.Handler giữ message, attr và correlation id của ctx (handler
// log của platform/log thêm correlationId từ đúng ctx này).
type ghiLog struct {
	mu   sync.Mutex
	dong []dongLog
}

type dongLog struct {
	msg, corr string
	attr      map[string]string
}

func (g *ghiLog) Enabled(context.Context, slog.Level) bool { return true }
func (g *ghiLog) WithAttrs([]slog.Attr) slog.Handler       { return g }
func (g *ghiLog) WithGroup(string) slog.Handler            { return g }
func (g *ghiLog) Handle(ctx context.Context, r slog.Record) error {
	d := dongLog{msg: r.Message, corr: middleware.CorrelationIDFrom(ctx), attr: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		d.attr[a.Key] = a.Value.String()
		return true
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dong = append(g.dong, d)
	return nil
}

func (g *ghiLog) lay() []dongLog {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.dong)
}

// thu: route thật của một module dựng tay — handler, service, BoPhien trên
// rdb — sau middleware.CorrelationID; logout qua Verifier THẬT (một lượt, cùng
// rdb) để có User trong context. Không RateLimit.
type thu struct {
	h     http.Handler
	kho   *khoGia
	audit *auditGia
	quyen *quyenGia
	log   *ghiLog
}

func moiThu(rdb *goredis.Client, env string) *thu {
	cfg := cfgThu(env)
	m := &thu{kho: &khoGia{u: authn.NguoiDung{ID: uidThu, Role: "USER"}, co: true}, audit: &auditGia{},
		quyen: &quyenGia{ds: []string{"product:read", "cart:read"}}, log: &ghiLog{}}
	svc := &service{phien: authn.NewBoPhien(rdb, cfg, dongHoThu, nil), kho: m.kho, audit: m.audit, quyen: m.quyen,
		secretRefresh: secretRefreshThu, now: dongHoThu, log: slog.New(m.log)}
	h := &handler{svc: svc, now: dongHoThu, sinhHex32: func() string { return hexThu }, secure: env == "production"}
	r := chi.NewRouter()
	r.Use(middleware.CorrelationID)
	r.Post("/api/v1/auth/refresh", h.refresh)
	r.With(authn.NewVerifier(cfg, rdb, dongHoThu).Middleware()).Post("/api/v1/auth/logout", h.logout)
	m.h = r
	return m
}

func (m *thu) goi(t *testing.T, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

func thanLoi(msg string) string { return `{"success":false,"data":null,"msg":"` + msg + `"}` }

func refreshThu(t *testing.T, sub, sid string, now time.Time) string {
	t.Helper()
	tok, err := testauth.MintRefresh(secretRefreshThu, sub, sid, now, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func kyThu(t *testing.T, alg, secret, header, payload string) string {
	t.Helper()
	tok, err := testauth.KyTho(alg, secret, []byte(header), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// Spec SP2 §5.4 bước 1, bảng lỗi dòng "không cookie…": cookie refreshToken
// vắng hay "" theo cookie-parser — không cookie, giá trị rỗng, "" trong nháy,
// chỉ khoảng trắng, cookie trùng tên mà cái ĐẦU rỗng, tên khác hoa, token để
// trong Bearer — đều 401 "Không có refresh token", không lệnh Redis nào,
// không audit, không đọc DB, không Set-Cookie.
func TestRefresh_KhongCookie_401TruocRedis(t *testing.T) {
	tok := refreshThu(t, uidThu, sidThu, dongHoThu())
	for _, ca := range []struct {
		ten string
		hdr map[string]string
	}{
		{"khong-cookie", nil},
		{"rong", map[string]string{"Cookie": "refreshToken="}},
		{"nhay-rong", map[string]string{"Cookie": `refreshToken=""`}},
		{"khoang-trang", map[string]string{"Cookie": "refreshToken=   "}},
		{"trung-ten-dau-rong", map[string]string{"Cookie": "refreshToken=; refreshToken=" + tok}},
		{"ten-khac-hoa", map[string]string{"Cookie": "RefreshToken=" + tok}},
		{"bearer", map[string]string{"Authorization": "Bearer " + tok}},
		{"cookie-khac-ten", map[string]string{"Cookie": "refresh_token=" + tok + "; XSRF-TOKEN=" + hexThu}},
		{"rong-giua-cookie-khac", map[string]string{"Cookie": "a=1; refreshToken=; b=2"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			rdb, g := moiRedisThu(t, camRedis)
			m := moiThu(rdb, "test")
			rec := m.goi(t, "/api/v1/auth/refresh", ca.hdr)
			if rec.Code != http.StatusUnauthorized || httpxtest.Cu(rec.Body.String()) != thanLoi(msgKhongCoRefresh) {
				t.Errorf("= %d %s, muốn 401 %s", rec.Code, rec.Body, thanLoi(msgKhongCoRefresh))
			}
			if v := g.vet(); len(v) != 0 || len(m.audit.lay()) != 0 || len(m.kho.goi) != 0 {
				t.Errorf("vết %v, audit %v, DB %v — muốn không chạm gì", v, m.audit.lay(), m.kho.goi)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
		})
	}
}

// Review Focus (4) của plan 2a ở mức route (spec SP2 §4.1 "Verify refresh",
// §4.2, §5.4 bước 2–3; A40, ID-028, NB-033): refresh token hỏng — không phải
// JWT, alg none, ký bằng secret access (access token làm cookie), hết hạn,
// nbf tương lai, exp không phải số, payload null, "j:{}" mà Go giữ nguyên
// (ID-027) — ⇒ 500 "Internal server error"; chữ ký đúng (kể cả HS384, HS512)
// mà tokenType thiếu, "access", "REFRESH" hay payload là mảng ⇒ 401 "Refresh
// token không hợp lệ"; tokenType đúng mà sid/sub vắng, rỗng hay không phải
// chuỗi ⇒ 401 "Phiên đăng nhập đã bị thu hồi". Mọi ca: không lệnh Redis nào,
// không audit, không đọc DB, không Set-Cookie.
func TestRefresh_TokenHayClaimLa_KhongChamRedis(t *testing.T) {
	const hs256 = `{"alg":"HS256","typ":"JWT"}`
	giay := dongHoThu().Unix()
	tp := func(phan string) string {
		return fmt.Sprintf(`{"sub":%q,"sid":%q,"tokenType":"refresh","iat":%d,"exp":%d%s}`, uidThu, sidThu, giay, giay+604800, phan)
	}
	access, err := testauth.MintAccess(secretAccessThu, uidThu, "USER", sidThu, dongHoThu(), 900*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, ca := range []struct {
		ten, cookie string
		status      int
		msg         string
	}{
		{"khong-phai-jwt", "abc", 500, "Internal server error"},
		{"a.b.c", "a.b.c", 500, "Internal server error"},
		{"alg-none", kyThu(t, "none", "", `{"alg":"none","typ":"JWT"}`, tp("")), 500, "Internal server error"},
		{"access-lam-cookie", access, 500, "Internal server error"},
		{"het-han", refreshThu(t, uidThu, sidThu, dongHoThu().Add(-8*24*time.Hour)), 500, "Internal server error"},
		{"nbf-tuong-lai", kyThu(t, "HS256", secretRefreshThu, hs256, tp(fmt.Sprintf(`,"nbf":%d`, giay+60))), 500, "Internal server error"},
		{"exp-chuoi", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sub":%q,"sid":%q,"tokenType":"refresh","exp":"%d"}`, uidThu, sidThu, giay+60)), 500, "Internal server error"},
		{"payload-null", kyThu(t, "HS256", secretRefreshThu, hs256, "null"), 500, "Internal server error"},
		{"j-object", "j:{}", 500, "Internal server error"},
		{"hs384-access", kyThu(t, "HS384", secretRefreshThu, `{"alg":"HS384","typ":"JWT"}`, strings.Replace(tp(""), `"refresh"`, `"access"`, 1)), 401, msgRefreshKhongHopLe},
		{"hs512-REFRESH", kyThu(t, "HS512", secretRefreshThu, `{"alg":"HS512","typ":"JWT"}`, strings.Replace(tp(""), `"refresh"`, `"REFRESH"`, 1)), 401, msgRefreshKhongHopLe},
		{"thieu-tokenType", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sub":%q,"sid":%q,"exp":%d}`, uidThu, sidThu, giay+60)), 401, msgRefreshKhongHopLe},
		{"payload-mang", kyThu(t, "HS256", secretRefreshThu, hs256, "[1]"), 401, msgRefreshKhongHopLe},
		{"thieu-sid", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sub":%q,"tokenType":"refresh","exp":%d}`, uidThu, giay+60)), 401, msgPhienThuHoi},
		{"thieu-sub", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sid":%q,"tokenType":"refresh","exp":%d}`, sidThu, giay+60)), 401, msgPhienThuHoi},
		{"sid-so", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sub":%q,"sid":5,"tokenType":"refresh","exp":%d}`, uidThu, giay+60)), 401, msgPhienThuHoi},
		{"sid-rong", kyThu(t, "HS256", secretRefreshThu, hs256, fmt.Sprintf(`{"sub":%q,"sid":"","tokenType":"refresh","exp":%d}`, uidThu, giay+60)), 401, msgPhienThuHoi},
		{"sub-object-hs512", kyThu(t, "HS512", secretRefreshThu, `{"alg":"HS512","typ":"JWT"}`, fmt.Sprintf(`{"sub":{},"sid":%q,"tokenType":"refresh"}`, sidThu)), 401, msgPhienThuHoi},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			rdb, g := moiRedisThu(t, camRedis)
			m := moiThu(rdb, "test")
			rec := m.goi(t, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + ca.cookie})
			if rec.Code != ca.status || httpxtest.Cu(rec.Body.String()) != thanLoi(ca.msg) {
				t.Errorf("= %d %s, muốn %d %s", rec.Code, rec.Body, ca.status, thanLoi(ca.msg))
			}
			if v := g.vet(); len(v) != 0 || len(m.audit.lay()) != 0 || len(m.kho.goi) != 0 {
				t.Errorf("vết %v, audit %v, DB %v — muốn không chạm gì", v, m.audit.lay(), m.kho.goi)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
		})
	}
}

// Refresh thành công ở mức handler (spec SP2 §5.4 bước 4–9): role và id lấy
// từ DB (kho trả SELLER dù phiên ghi USER — A21, NB-055) vào access token,
// JSON phiên và QuyenCuaRole; audit user.token.refreshed với user_id =
// entity_id = sub thô, cột chung từ request; log auth.phat_phien (sid,
// userId) với ctx mang correlation id; 201 đúng byte, Set-Cookie refreshToken
// rồi XSRF-TOKEN (production: Secure). Token so với oracle độc lập testauth.
func TestRefresh_ThanhCong_RoleTuDBVaAudit(t *testing.T) {
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			cu := refreshThu(t, uidThu, sidThu, dongHoThu().Add(-time.Hour))
			rdb, g := moiRedisThu(t, traLoiLamMoi(cu))
			m := moiThu(rdb, env)
			m.kho.u.Role = "SELLER"
			rec := m.goi(t, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu,
				"X-Correlation-ID": "corr-thu-refresh", "X-Forwarded-For": "10.121.9.1", "User-Agent": "ua-thu"})
			access, err := testauth.MintAccess(secretAccessThu, uidThu, "SELLER", sidThu, dongHoThu(), 900*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			moi := refreshThu(t, uidThu, sidThu, dongHoThu())
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["product:read","cart:read"]},"msg":"Làm mới token thành công"}`
			if rec.Code != http.StatusCreated || rec.Body.String() != than {
				t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			het := dongHoThu().Add(7 * 24 * time.Hour).Format(http.TimeFormat)
			muonCookie := []string{
				"refreshToken=" + moi + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=" + het + "; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=" + hexThu + "; Max-Age=604800; Path=/; Expires=" + het + secure + "; SameSite=Strict",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			v := g.vet()
			if len(v) != 7 || v[3][2] != `{"userId":"`+uidThu+`","role":"SELLER","createdAt":1791170000000,"lastAuthAt":1791170000000,"lastSeenAt":1791170430500}` {
				t.Errorf("vết = %q, muốn 7 lệnh, SET session role SELLER từ DB", v)
			}
			if !slices.Equal(m.kho.goi, []string{uidThu}) || !slices.Equal(m.quyen.goi, []string{"SELLER"}) {
				t.Errorf("DB %v, QuyenCuaRole %v; muốn [%s], [SELLER]", m.kho.goi, m.quyen.goi, uidThu)
			}
			muonAudit := []audit.Muc{{UserID: uidThu, Action: "user.token.refreshed", EntityType: "User", EntityID: uidThu,
				NewValue: []byte(`{"sid":"` + sidThu + `"}`), Nguon: audit.Nguon{IP: "10.121.9.1", UserAgent: "ua-thu", CorrelationID: "corr-thu-refresh"}}}
			if got := m.audit.lay(); fmt.Sprint(got) != fmt.Sprint(muonAudit) {
				t.Errorf("audit = %+v\nmuốn %+v", got, muonAudit)
			}
			logs := m.log.lay()
			if len(logs) != 1 || logs[0].msg != "auth.phat_phien" || logs[0].corr != "corr-thu-refresh" ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidThu, "userId": uidThu}) {
				t.Errorf("log = %+v, muốn một dòng auth.phat_phien {sid, userId} với ctx correlation corr-thu-refresh", logs)
			}
		})
	}
}

// Lỗi Redis hay DB ở bất kỳ bước nào của refresh ⇒ 500 "Internal server
// error", không Set-Cookie, không gửi lệnh sau bước lỗi (Nest: await ném).
// Audit refreshed chỉ có khi lỗi rơi SAU bước 6 (sau userTheoID); lỗi khi thu
// hồi (DEL của revokeSession) ⇒ không audit reuse.
func TestRefresh_LoiTungBuoc_500KhongSetCookie(t *testing.T) {
	cu := refreshThu(t, uidThu, sidThu, dongHoThu().Add(-time.Hour))
	loiRedis := errors.New("redis sập")
	for _, ca := range []struct {
		ten     string
		loiTai  int // số thứ tự lệnh Redis lỗi; -1 ⇒ không
		khoLoi  bool
		quyLoi  bool
		soLenh  int
		soAudit int
	}{
		{"get-session", 0, false, false, 1, 0},
		{"getdel", 1, false, false, 2, 0},
		{"db", -1, true, false, 2, 0},
		{"get-session-lan-hai", 2, false, false, 3, 1},
		{"set-session", 3, false, false, 4, 1},
		{"zadd", 4, false, false, 5, 1},
		{"set-refresh", 5, false, false, 6, 1},
		{"zcard", 6, false, false, 7, 1},
		{"quyen", -1, false, true, 7, 1},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			tl := traLoiLamMoi(cu)
			rdb, g := moiRedisThu(t, func(i int, l []string) (any, error) {
				if i == ca.loiTai {
					return nil, loiRedis
				}
				return tl(i, l)
			})
			m := moiThu(rdb, "test")
			if ca.khoLoi {
				m.kho.err = errors.New("ERROR: invalid input syntax for type uuid (SQLSTATE 22P02)")
			}
			if ca.quyLoi {
				m.quyen.err = errors.New("perms lỗi")
			}
			rec := m.goi(t, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu})
			if rec.Code != 500 || httpxtest.Cu(rec.Body.String()) != thanLoi("Internal server error") {
				t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			if n := len(g.vet()); n != ca.soLenh {
				t.Errorf("số lệnh Redis = %d, muốn %d (dừng ở bước lỗi)", n, ca.soLenh)
			}
			if n := len(m.audit.lay()); n != ca.soAudit {
				t.Errorf("số dòng audit = %d, muốn %d", n, ca.soAudit)
			}
		})
	}
	t.Run("del-khi-thu-hoi", func(t *testing.T) {
		rdb, g := moiRedisThu(t, func(_ int, l []string) (any, error) {
			if l[0] == "get" {
				return nil, goredis.Nil
			}
			return nil, loiRedis
		})
		m := moiThu(rdb, "test")
		rec := m.goi(t, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu})
		if rec.Code != 500 || len(m.audit.lay()) != 0 || len(g.vet()) != 2 {
			t.Errorf("= %d, audit %d, vết %v; muốn 500, không audit, GET rồi DEL", rec.Code, len(m.audit.lay()), g.vet())
		}
	})
}

// Logout ở mức handler (spec SP2 §5.5 bước 1–4): User của Verifier (sub, sid,
// exp) vào BoPhien.DangXuat — DEL, ZREM, SET blocklist EX exp − giây hiện tại
// — rồi audit user.logout {sid} với user_id = sub; 201 thân không có data,
// Set-Cookie xoá refreshToken (production: Secure) rồi xoá XSRF-TOKEN (không
// bao giờ Secure). Lỗi Redis ở DangXuat ⇒ 500, không Set-Cookie, không audit.
func TestLogout_ThanhCongVaLoiRedis(t *testing.T) {
	access, err := testauth.MintAccess(secretAccessThu, uidThu, "USER", sidThu, dongHoThu().Add(-100*time.Second), 900*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	hdr := map[string]string{"Authorization": "Bearer " + access, "X-Correlation-ID": "corr-thu-logout", "X-Forwarded-For": "10.121.9.2"}
	traLoi := func(loiDEL bool) func(int, []string) (any, error) {
		return func(_ int, l []string) (any, error) {
			switch {
			case l[0] == "get" && strings.HasPrefix(l[1], "session:"):
				return phienThu, nil
			case l[0] == "get":
				return nil, goredis.Nil
			case l[0] == "del" && loiDEL:
				return nil, errors.New("redis sập")
			case l[0] == "del":
				return int64(2), nil
			case l[0] == "zrem":
				return int64(1), nil
			case l[0] == "set":
				return "OK", nil
			}
			return nil, fmt.Errorf("lệnh lạ %v", l)
		}
	}
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			rdb, g := moiRedisThu(t, traLoi(false))
			m := moiThu(rdb, env)
			rec := m.goi(t, "/api/v1/auth/logout", hdr)
			if rec.Code != http.StatusCreated || rec.Body.String() != `{"success":true,"msg":"Đăng xuất thành công"}` {
				t.Fatalf("= %d %s, muốn 201 không data", rec.Code, rec.Body)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			muonCookie := []string{
				"refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			muonVet := [][]string{
				{"get", "session:" + sidThu}, {"get", "blocklist:sid:" + sidThu},
				{"del", "session:" + sidThu, "refresh_token:" + sidThu},
				{"zrem", "user_sessions:" + uidThu, sidThu},
				{"set", "blocklist:sid:" + sidThu, "1", "EX", "800"},
			}
			if v := g.vet(); !slices.EqualFunc(v, muonVet, slices.Equal[[]string]) {
				t.Errorf("vết = %q\nmuốn %q", v, muonVet)
			}
			muonAudit := []audit.Muc{{UserID: uidThu, Action: "user.logout", EntityType: "User", EntityID: uidThu,
				NewValue: []byte(`{"sid":"` + sidThu + `"}`), Nguon: audit.Nguon{IP: "10.121.9.2", UserAgent: "unknown", CorrelationID: "corr-thu-logout"}}}
			if got := m.audit.lay(); fmt.Sprint(got) != fmt.Sprint(muonAudit) {
				t.Errorf("audit = %+v\nmuốn %+v", got, muonAudit)
			}
		})
	}
	t.Run("loi-del", func(t *testing.T) {
		rdb, _ := moiRedisThu(t, traLoi(true))
		m := moiThu(rdb, "test")
		rec := m.goi(t, "/api/v1/auth/logout", hdr)
		if rec.Code != 500 || len(rec.Header().Values("Set-Cookie")) != 0 || len(m.audit.lay()) != 0 {
			t.Errorf("= %d, Set-Cookie %q, audit %d; muốn 500, không cookie, không audit", rec.Code, rec.Header().Values("Set-Cookie"), len(m.audit.lay()))
		}
	})
}

// txADThu: txAnDanh giả của unit test anonymize — userChoAnDanh trả giá trị
// đặt sẵn; UPDATE, INSERT, COMMIT trả lỗi (unit test không đi tới đó); ghi
// thao tác theo thứ tự.
type txADThu struct {
	email   string
	deleted int32
	co      bool
	goi     []string
}

func (x *txADThu) userChoAnDanh(_ context.Context, id string) (string, int32, bool, error) {
	x.goi = append(x.goi, "userChoAnDanh "+id)
	return x.email, x.deleted, x.co, nil
}

func (x *txADThu) anDanhUser(context.Context, string, string, time.Time) (int64, error) {
	x.goi = append(x.goi, "anDanhUser")
	return 0, errors.New("txADThu: unit test không UPDATE")
}

func (x *txADThu) ghiAuditAnDanh(context.Context, string, []byte, time.Time) error {
	x.goi = append(x.goi, "ghiAuditAnDanh")
	return errors.New("txADThu: unit test không INSERT")
}

func (x *txADThu) commit(context.Context) error {
	x.goi = append(x.goi, "commit")
	return errors.New("txADThu: unit test không COMMIT")
}

func (x *txADThu) rollback(context.Context) error {
	x.goi = append(x.goi, "rollback")
	return nil
}

// khoADThu: khoGia cộng batDauAnDanh đếm số lần mở tx và trả tx (nil ⇒ lỗi).
type khoADThu struct {
	khoGia
	tx *txADThu
	mo int
}

func (k *khoADThu) batDauAnDanh(context.Context) (txAnDanh, error) {
	k.mo++
	if k.tx == nil {
		return nil, errors.New("khoADThu: không có tx")
	}
	return k.tx, nil
}

// Spec SP2 §13.2 bước 2–4, §13.8 mục 1 (Review Focus dòng 4 của plan 2c), mức
// handler và service THẬT trên kho, tx giả, đồng hồ đếm, sau
// jsbody.Middleware, RoutePath và DecodePathParams như router thật:
//   - thân Undefined — không thân thật, text/plain, không Content-Type,
//     urlencoded (ID-023) — ⇒ 500 "Internal server error", KHÔNG mở
//     transaction (kể cả khi user không tồn tại: TypeError của controller
//     thắng 404);
//   - thân JSON — Content-Length: 0 (object rỗng), mảng, object — ⇒ vào
//     service: user vắng ⇒ 404 "User <userId thô> not found" (param decode một
//     lần: %2541 ⇒ %41); deleted = 1 ⇒ 201 {"message":"User <id> anonymized"},
//     msg mặc định, không Set-Cookie; reason làm bộ tuần tự Prisma ném ⇒ 500
//     SAU SELECT, TRƯỚC UPDATE. Ba nhánh đó ROLLBACK, không đọc đồng hồ.
func TestAnonymize_ThanVaThuTu_KhongHaTang(t *testing.T) {
	type caAD struct {
		ten, path, than, ct string
		coThan              bool
		tx                  *txADThu
		status              int
		body                string
		goi                 []string
	}
	loi500 := thanLoi("Internal server error")
	for _, ca := range []caAD{
		{ten: "khong-than", path: "/auth/khong-co/anonymize", status: 500, body: loi500},
		{ten: "text-plain", path: "/auth/khong-co/anonymize", than: `{"reason":"x"}`, ct: "text/plain", coThan: true,
			status: 500, body: loi500},
		{ten: "khong-content-type", path: "/auth/khong-co/anonymize", than: `{"reason":"x"}`, coThan: true, status: 500,
			body: loi500},
		{ten: "urlencoded", path: "/auth/khong-co/anonymize", than: "reason=x", ct: "application/x-www-form-urlencoded",
			coThan: true, status: 500, body: loi500},
		{ten: "cl0-404", path: "/auth/u%2541/anonymize", ct: "application/json", coThan: true, tx: &txADThu{},
			status: 404, body: thanLoi("User u%41 not found"), goi: []string{"userChoAnDanh u%41", "rollback"}},
		{ten: "mang-da-xoa-201", path: "/auth/u-2/anonymize", than: `[]`, ct: "application/json", coThan: true,
			tx: &txADThu{email: "a@b.c", deleted: 1, co: true}, status: 201,
			body: `{"success":true,"data":{"message":"User u-2 anonymized"},"msg":"Thao tác thành công"}`,
			goi:  []string{"userChoAnDanh u-2", "rollback"}},
		{ten: "reason-nem-truoc-update", path: "/auth/u-3/anonymize", than: `{"reason":{"$type":""}}`,
			ct: "application/json", coThan: true, tx: &txADThu{email: "a@b.c", co: true}, status: 500, body: loi500,
			goi: []string{"userChoAnDanh u-3", "rollback"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			kho := &khoADThu{tx: ca.tx}
			doc := 0
			svc := &service{kho: kho, now: func() time.Time { doc++; return dongHoThu() }, log: slog.New(slog.DiscardHandler)}
			h := &handler{svc: svc, now: dongHoThu}
			r := chi.NewRouter()
			r.Use(jsbody.Middleware(slog.New(slog.DiscardHandler)), middleware.RoutePath)
			r.With(middleware.DecodePathParams).Post("/auth/{userId}/anonymize", h.anonymize)
			var req *http.Request
			if ca.coThan {
				req = httptest.NewRequest(http.MethodPost, ca.path, strings.NewReader(ca.than))
				req.Header.Set("Content-Length", strconv.Itoa(len(ca.than)))
			} else {
				req = httptest.NewRequest(http.MethodPost, ca.path, nil)
			}
			if ca.ct != "" {
				req.Header.Set("Content-Type", ca.ct)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != ca.status || httpxtest.Cu(rec.Body.String()) != ca.body {
				t.Errorf("= %d %s, muốn %d %s", rec.Code, rec.Body, ca.status, ca.body)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie %q, muốn không có", sc)
			}
			muonMo := 0
			if ca.tx != nil {
				muonMo = 1
				if !slices.Equal(ca.tx.goi, ca.goi) {
					t.Errorf("thao tác tx %q, muốn %q", ca.tx.goi, ca.goi)
				}
			}
			if kho.mo != muonMo || doc != 0 {
				t.Errorf("mở tx %d lần, đọc đồng hồ %d lần; muốn %d, 0", kho.mo, doc, muonMo)
			}
		})
	}
	// Lỗi của nhánh 404 và các lỗi 500 riêng của anonymize qua httpx.StatusFor.
	if st, m := httpx.StatusFor(loi404(msgKhongThayUser("x"))); st != 404 || m != "User x not found" ||
		!errors.Is(loi404("y"), httpx.ErrNotFound) {
		t.Errorf("loi404 ⇒ (%d, %q), muốn (404, %q) và Is(httpx.ErrNotFound)", st, m, "User x not found")
	}
	for _, err := range []error{errThanUndefined, errAnDanhKhongDong, errAnDanhLogNem} {
		if st, m := httpx.StatusFor(err); st != 500 || m != "Internal server error" {
			t.Errorf("%v ⇒ (%d, %q), muốn 500", err, st, m)
		}
	}
}

// txADVet, khoADVet: tx và kho giả ghi vết CHUNG (mở tx, SQL, rollback) với lời gọi jsonLyDo của service;
// UPDATE trúng một dòng, INSERT audit ghi new_value, COMMIT trả lỗi (dừng trước khối Redis).
type txADVet struct {
	vet     *[]string
	email   string
	deleted int32
	co      bool
}

var errCommitADVet = errors.New("txADVet: COMMIT giả lỗi")

func (x *txADVet) userChoAnDanh(_ context.Context, id string) (string, int32, bool, error) {
	*x.vet = append(*x.vet, "userChoAnDanh "+id)
	return x.email, x.deleted, x.co, nil
}

func (x *txADVet) anDanhUser(context.Context, string, string, time.Time) (int64, error) {
	*x.vet = append(*x.vet, "anDanhUser")
	return 1, nil
}

func (x *txADVet) ghiAuditAnDanh(_ context.Context, _ string, nv []byte, _ time.Time) error {
	*x.vet = append(*x.vet, "ghiAuditAnDanh "+string(nv))
	return nil
}

func (x *txADVet) commit(context.Context) error {
	*x.vet = append(*x.vet, "commit")
	return errCommitADVet
}

func (x *txADVet) rollback(context.Context) error {
	*x.vet = append(*x.vet, "rollback")
	return nil
}

type khoADVet struct {
	khoGia
	tx *txADVet
}

func (k *khoADVet) batDauAnDanh(context.Context) (txAnDanh, error) {
	*k.tx.vet = append(*k.tx.vet, "batDauAnDanh")
	return k.tx, nil
}

// Đợt sửa cuối 2c (A-1, T7-m2): service.AnDanh tuần tự reason ĐÚNG MỘT lần (jsonLyDo — hàm thuần, không đọc
// đồng hồ) TRƯỚC khi mở transaction, nên thân xấu nhất không giữ kết nối hay khoá dòng; new_value của INSERT
// audit dựng từ đúng byte đó (không tuần tự reason lần hai); lỗi của nó chỉ trả sau ba nhánh SELECT (404,
// deleted = 1 thắng), trước UPDATE, không đọc đồng hồ. jsonLyDo thật thay bằng bản giả trả byte đánh dấu.
func TestAnDanh_JsonLyDoMotLanTruocTx(t *testing.T) {
	iso := dongHoThu().Format("2006-01-02T15:04:05.000Z")
	truoc := []string{"jsonLyDo", "batDauAnDanh", "userChoAnDanh u-1"}
	for _, ca := range []struct {
		ten     string
		tx      txADVet
		lyDo    []byte
		loiLyDo error
		laLoi   func(error) bool
		vet     []string
		doc     int
	}{
		{ten: "mot-lan-new-value-tu-byte-da-tinh", tx: txADVet{email: "a@b.c", co: true}, lyDo: []byte(`"danh-dau"`),
			laLoi: func(e error) bool { return errors.Is(e, errCommitADVet) },
			vet: append(slices.Clone(truoc), "anDanhUser", `ghiAuditAnDanh {"reason":"danh-dau","anonymizedAt":"`+iso+`"}`,
				"commit", "rollback"), doc: 3},
		{ten: "undefined-bo-key", tx: txADVet{email: "a@b.c", co: true},
			laLoi: func(e error) bool { return errors.Is(e, errCommitADVet) },
			vet:   append(slices.Clone(truoc), "anDanhUser", `ghiAuditAnDanh {"anonymizedAt":"`+iso+`"}`, "commit", "rollback"),
			doc:   3},
		{ten: "404-thang-loi-ly-do", tx: txADVet{}, loiLyDo: errLyDoNem,
			laLoi: func(e error) bool { return errors.Is(e, httpx.ErrNotFound) }, vet: append(slices.Clone(truoc), "rollback")},
		{ten: "da-xoa-thang-loi-ly-do", tx: txADVet{email: "a@b.c", deleted: 1, co: true}, loiLyDo: errLyDoQuaSau,
			laLoi: func(e error) bool { return e == nil }, vet: append(slices.Clone(truoc), "rollback")},
		{ten: "loi-ly-do-sau-select-truoc-update", tx: txADVet{email: "a@b.c", co: true}, loiLyDo: errLyDoID036,
			laLoi: func(e error) bool { return errors.Is(e, errLyDoID036) }, vet: append(slices.Clone(truoc), "rollback")},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			var vet []string
			tx := ca.tx
			tx.vet = &vet
			doc, goi := 0, 0
			svc := &service{kho: &khoADVet{tx: &tx}, now: func() time.Time { doc++; return dongHoThu() },
				log: slog.New(slog.DiscardHandler),
				lyDo: func(v jsbody.Value) ([]byte, error) {
					goi++
					if v.ChuoiWTF8() != "ly-do-that" {
						t.Errorf("jsonLyDo nhận %v, muốn reason của thân", v.Kieu())
					}
					vet = append(vet, "jsonLyDo")
					return ca.lyDo, ca.loiLyDo
				}}
			than, err := jsbody.Parse([]byte(`{"reason":"ly-do-that"}`))
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.AnDanh(context.Background(), "u-1", than); !ca.laLoi(err) {
				t.Errorf("AnDanh = %v", err)
			}
			if goi != 1 || !slices.Equal(vet, ca.vet) || doc != ca.doc {
				t.Errorf("jsonLyDo %d lần, đọc đồng hồ %d lần, vết\n  %q\nmuốn 1 lần, %d lần, vết\n  %q", goi, doc, vet, ca.doc, ca.vet)
			}
		})
	}
}

// loiAuth là UnauthorizedException(msg): httpx.StatusFor ⇒ (401, msg),
// errors.Is(…, httpx.ErrUnauthorized). Lỗi thường ⇒ 500.
func TestLoiAuth_401VaThongDiep(t *testing.T) {
	for _, msg := range []string{msgKhongCoRefresh, msgRefreshKhongHopLe, msgPhienThuHoi, msgUserKhongTonTai} {
		err := loi401(msg)
		if st, m := httpx.StatusFor(err); st != 401 || m != msg || !errors.Is(err, httpx.ErrUnauthorized) {
			t.Errorf("loi401(%q) ⇒ (%d, %q), Is=%v", msg, st, m, errors.Is(err, httpx.ErrUnauthorized))
		}
	}
	if st, m := httpx.StatusFor(authn.ErrRefreshHong); st != 500 || m != "Internal server error" {
		t.Errorf("ErrRefreshHong ⇒ (%d, %q), muốn 500", st, m)
	}
}

// new_value audit là byte JSON.stringify (spec SP2 A39): <, >, & và U+2028
// của sid (do người ký token đặt) giữ nguyên byte, không escape kiểu
// encoding/json (ID-009); thứ tự key sid rồi reason.
func TestJsonJS_NhuJSONStringify(t *testing.T) {
	sid := "<a>&\xe2\x80\xa8\"x"
	b, err := jsonJS(giaTriSIDLyDo{SID: sid, Reason: lyDoMatPhien})
	if err != nil || string(b) != `{"sid":"<a>&`+"\xe2\x80\xa8"+`\"x","reason":"missing_session"}` {
		t.Errorf("jsonJS = %s, %v", b, err)
	}
}

// New: đồng hồ, bộ sinh, logger nil ⇒ mặc định; secure theo cfg.Env ==
// "production"; store của anonymize dùng hạn Acquire mặc định (hanLayAnDanh
// zero ⇒ pg.HanLayKetNoi); Mount gắn đúng năm route POST (refresh, logout,
// login, register, anonymize — lát 2c) bằng đường dẫn đầy đủ. Không gửi lệnh
// Redis nào, không gọi Checker lúc dựng. Guards.Quyen nil ⇒ Mount panic
// (guard.Perm của anonymize), New thì không.
func TestNew_MacDinhVaMount(t *testing.T) {
	rdb, g := moiRedisThu(t, camRedis)
	ck := &checkerThu{}
	gs := guard.Set{
		Verifier: authn.NewVerifier(cfgThu("test"), rdb, nil),
		Limiter:  ratelimit.New(nil, 100, time.Minute, slog.New(slog.DiscardHandler), nil),
		TB:       ratelimit.NewTokenBucket(nil, ratelimit.CauHinhTokenBucket(cfgThu("test")), slog.New(slog.DiscardHandler), nil),
		Quyen:    ck,
	}
	for env, secure := range map[string]bool{"production": true, "development": false, "test": false} {
		m := New(Deps{Redis: rdb, Cfg: cfgThu(env), Guards: gs, DummyBcrypt: dummyThu(t)})
		if m.h.now == nil || m.h.sinhHex32 == nil || m.h.svc.now == nil || m.h.svc.log != slog.Default() || m.h.secure != secure {
			t.Errorf("%s: mặc định chưa đặt đủ (secure=%v, muốn %v)", env, m.h.secure, secure)
		}
		if k, ok := m.h.svc.kho.(*store); !ok || k.han != 10*time.Second || k.hanLayAnDanh != 0 {
			t.Errorf("%s: kho = %#v, muốn *store với hạn lấy kết nối 10 s, hanLayAnDanh 0", env, m.h.svc.kho)
		}
		if m.h.svc.secretRefresh != secretRefreshThu {
			t.Errorf("%s: secretRefresh sai", env)
		}
	}
	lg := slog.New(slog.DiscardHandler)
	m := New(Deps{Redis: rdb, Cfg: cfgThu("test"), Guards: gs, Logger: lg, Now: dongHoThu, SinhHex32: func() string { return "x" },
		DummyBcrypt: dummyThu(t)})
	if m.h.svc.log != lg || !m.h.now().Equal(dongHoThu()) || m.h.sinhHex32() != "x" {
		t.Errorf("New không giữ Logger, Now, SinhHex32 của Deps")
	}
	r := chi.NewRouter()
	m.Mount(r)
	var routes []string
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	})
	slices.Sort(routes)
	if !slices.Equal(routes, []string{"POST /auth/login", "POST /auth/logout", "POST /auth/refresh", "POST /auth/register",
		"POST /auth/{userId}/anonymize"}) {
		t.Errorf("Mount = %v", routes)
	}
	if v := g.vet(); len(v) != 0 {
		t.Errorf("New/Mount gửi lệnh Redis: %v", v)
	}
	if goi := ck.loiGoi(); len(goi) != 0 {
		t.Errorf("New/Mount gọi Checker: %v", goi)
	}
	khongQuyen := gs
	khongQuyen.Quyen = nil
	mk := New(Deps{Redis: rdb, Cfg: cfgThu("test"), Guards: khongQuyen, DummyBcrypt: dummyThu(t)})
	func() {
		defer func() {
			if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "guard: Perm cần Set.Quyen") {
				t.Errorf("Mount với Guards.Quyen nil: recover = %v, muốn panic của guard.Perm", r)
			}
		}()
		mk.Mount(chi.NewRouter())
	}()
}

package auth

// Test của route register ở mức package (spec SP2 §12.3, §5.7; hợp đồng 2b
// §2 Task 8):
//   - -short: handler.register và service.DangKy THẬT, authn.BoPhien THẬT trên
//     *goredis.Client có hook trả lời sẵn (redisThu, không mạng); kho user,
//     transaction đăng ký, audit, quyền và phép băm là MỘT bản giả ghi nhật ký
//     theo thứ tự (giaDangKy) — thấy được 409 trước băm, ROLLBACK ở mọi nhánh
//     lỗi, lệnh phiên và quyền TRƯỚC COMMIT, audit chỉ SAU khi commit trả nil;
//   - REDIS DB 15 (skip -short): đăng ký rồi làm mới trong cùng giây (NB-032).
//
// Transaction thật, đua P2002, thời hạn tx, COMMIT lỗi: dangky_integration_test.go.
// Vết Redis đầy đủ (kể cả RateLimit), mốc đồng hồ, SQL và audit thật qua
// router: cmd/api/auth_integration_test.go (TestAuthRegister_*).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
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

// Danh tính của test register: email mới, IP (XFF), tên và id DB "sinh" cho
// user mới (bản giả trả id này từ taoUser). Mật khẩu là mật khẩu thử của login
// (matKhauDangNhapThu: sinh mỗi lượt, qua Matches).
const (
	emailDangKyThu = "dang-ky@auth.test"
	ipDangKyThu    = "10.121.231.1"
	tenDangKyThu   = "Người Thử"
	uidDangKyThu   = "0199f9b0-0000-7000-8000-0000000000d1"
)

// giaDangKy là kho user, transaction đăng ký, bộ ghi audit, nguồn quyền và
// phép băm giả của route register, ghi MỘT nhật ký chung theo thứ tự gọi;
// traLoiRedis là traLoi của redisThu trên cùng nhật ký. Nhật ký: "tx batDau
// <cho>/<tong>", "tx userTheoEmail <email>", "bam <cost>", "tx taoUser
// <email>|<tên>|<ms>", "redis <lệnh> <key>", "quyen <role>", "tx commit",
// "tx rollback", "audit <action>", "sql userTheoID".
type giaDangKy struct {
	mu      sync.Mutex
	nk      []string
	coSan   bool             // email đã có ⇒ 409
	loi     map[string]error // "batDau", "userTheoEmail", "bam", "taoUser", "commit", "quyen", "<lệnh> <key>"
	ds      []string
	muc     []audit.Muc
	hash    string // hash taoUser nhận
	taoXong bool   // taoUser đã trả user mới (userTheoID thấy nó)
	// auditLucCommit: số dòng audit đã ghi lúc commit được gọi (-1: chưa gọi).
	auditLucCommit int
}

func (g *giaDangKy) ghiNK(s string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.nk = append(g.nk, s)
}

func (g *giaDangKy) nhatKy() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.nk)
}

func (g *giaDangKy) loiTai(k string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.loi[k]
}

func (g *giaDangKy) lay() []audit.Muc {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.muc)
}

// userTheoID: refresh sau register (NB-032) đọc lại user vừa tạo.
func (g *giaDangKy) userTheoID(_ context.Context, id string) (authn.NguoiDung, bool, error) {
	g.ghiNK("sql userTheoID")
	g.mu.Lock()
	defer g.mu.Unlock()
	return authn.NguoiDung{ID: uidDangKyThu, Role: "USER"}, g.taoXong && id == uidDangKyThu, nil
}

func (g *giaDangKy) userTheoEmail(context.Context, string) (nguoiDungMK, bool, error) {
	return nguoiDungMK{}, false, errors.New("giaDangKy: register không dùng userTheoEmail ngoài transaction")
}

func (g *giaDangKy) batDauAnDanh(context.Context) (txAnDanh, error) {
	return nil, errors.New("giaDangKy: register không dùng batDauAnDanh")
}

func (g *giaDangKy) batDauDangKy(_ context.Context, h hanTx) (txDangKy, error) {
	g.ghiNK(fmt.Sprintf("tx batDau %v/%v", h.cho, h.tong))
	if err := g.loiTai("batDau"); err != nil {
		return nil, err
	}
	return txGiaDangKy{g}, nil
}

// txGiaDangKy là transaction giả của giaDangKy (cùng nhật ký).
type txGiaDangKy struct{ g *giaDangKy }

func (x txGiaDangKy) userTheoEmail(_ context.Context, email string) (nguoiDungMK, bool, error) {
	x.g.ghiNK("tx userTheoEmail " + email)
	if err := x.g.loiTai("userTheoEmail"); err != nil {
		return nguoiDungMK{}, false, err
	}
	return nguoiDungMK{NguoiDung: authn.NguoiDung{ID: uidThu, Role: "USER"}, MatKhau: "khong-phai-bcrypt"}, x.g.coSan, nil
}

func (x txGiaDangKy) taoUser(_ context.Context, email, hash, ten string, luc time.Time) (authn.NguoiDung, error) {
	x.g.ghiNK(fmt.Sprintf("tx taoUser %s|%s|%d", email, ten, luc.UnixMilli()))
	if err := x.g.loiTai("taoUser"); err != nil {
		return authn.NguoiDung{}, err
	}
	x.g.mu.Lock()
	defer x.g.mu.Unlock()
	x.g.hash, x.g.taoXong = hash, true
	return authn.NguoiDung{ID: uidDangKyThu, Role: "USER"}, nil
}

func (x txGiaDangKy) commit(context.Context) error {
	x.g.ghiNK("tx commit")
	x.g.mu.Lock()
	x.g.auditLucCommit = len(x.g.muc)
	x.g.mu.Unlock()
	return x.g.loiTai("commit")
}

func (x txGiaDangKy) rollback(context.Context) error {
	x.g.ghiNK("tx rollback")
	return nil
}

// bam là service.bam: ghi cost rồi băm THẬT (bamMatKhau).
func (g *giaDangKy) bam(pw string, cost int) (string, error) {
	g.ghiNK(fmt.Sprintf("bam %d", cost))
	if err := g.loiTai("bam"); err != nil {
		return "", err
	}
	return bamMatKhau(pw, cost)
}

func (g *giaDangKy) Ghi(_ context.Context, m audit.Muc) {
	g.ghiNK("audit " + m.Action)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.muc = append(g.muc, m)
}

func (g *giaDangKy) QuyenCuaRole(_ context.Context, role string) ([]string, error) {
	g.ghiNK("quyen " + role)
	if err := g.loiTai("quyen"); err != nil {
		return nil, err
	}
	return g.ds, nil
}

// traLoiRedis trả lời các lệnh phiên của register: SET, ZADD, ZCARD (= 1:
// không đuổi phiên).
func (g *giaDangKy) traLoiRedis(_ int, l []string) (any, error) {
	g.ghiNK("redis " + l[0] + " " + l[1])
	if err := g.loiTai(l[0] + " " + l[1]); err != nil {
		return nil, err
	}
	switch l[0] {
	case "set":
		return "OK", nil
	case "zadd", "zcard":
		return int64(1), nil
	}
	return nil, fmt.Errorf("giaDangKy: lệnh lạ %v", l)
}

func moiGiaDangKy() *giaDangKy {
	return &giaDangKy{loi: map[string]error{}, ds: []string{"product:read", "cart:read"}, auditLucCommit: -1}
}

// moiServiceDangKy: service register thật trên Redis rdb, đồng hồ now, sid
// cố định sidThu, cost 4, hạn hanTxThu; mọi phụ thuộc khác là g.
func moiServiceDangKy(rdb *goredis.Client, g *giaDangKy, env string, now func() time.Time, lg *slog.Logger) *service {
	return &service{phien: authn.NewBoPhien(rdb, cfgThu(env), now, func() string { return sidThu }), rdb: rdb, kho: g,
		audit: g, quyen: g, secretRefresh: secretRefreshThu, now: now, log: lg, cost: 4, hanTx: hanTxThu, bam: g.bam}
}

// moiRouteDangKy: route register thật dựng tay — handler, service, BoPhien
// trên redisThu — sau middleware.CorrelationID và jsbody.Middleware như
// buildMux. Không RateLimit (cmd/api khoá phần đó).
func moiRouteDangKy(t *testing.T, g *giaDangKy, env string) (http.Handler, *ghiLog) {
	t.Helper()
	rdb, _ := moiRedisThu(t, g.traLoiRedis)
	lg := &ghiLog{}
	h := &handler{svc: moiServiceDangKy(rdb, g, env, dongHoThu, slog.New(lg)), now: dongHoThu,
		sinhHex32: func() string { return hexThu }, secure: env == "production"}
	r := chi.NewRouter()
	r.Use(middleware.CorrelationID, jsbody.Middleware(nil))
	r.Post("/api/v1/auth/register", h.register)
	return r, lg
}

func thanDangKy(email, pw, ten string) string {
	return fmt.Sprintf(`{"email":%q,"password":%q,"name":%q}`, email, pw, ten)
}

func goiDangKy(h http.Handler, than string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ipDangKyThu)
	req.Header.Set("X-Correlation-ID", "corr-thu-register")
	req.Header.Set("User-Agent", "ua-thu-register")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// nkDangKyDu: nhật ký của một register thành công tới quyền (trước COMMIT).
func nkDangKyDu() []string {
	return []string{"tx batDau 200ms/300ms", "tx userTheoEmail " + emailDangKyThu, "bam 4",
		fmt.Sprintf("tx taoUser %s|%s|%d", emailDangKyThu, tenDangKyThu, msThu),
		"redis set session:" + sidThu, "redis zadd user_sessions:" + uidDangKyThu, "redis set refresh_token:" + sidThu,
		"redis zcard user_sessions:" + uidDangKyThu, "quyen USER"}
}

// Register thành công ở mức handler (spec SP2 §12.3 bước 4–13, §4.3 khối
// REGISTER): BEGIN (hạn của service), tra email TRONG tx, băm với cost của
// BCRYPT_ROUNDS SAU khi tra, taoUser với email, tên như gửi và mốc đọc SAU
// băm, rồi lệnh phiên (sid mới: SET session, ZADD, SET refresh_token, ZCARD)
// và quyền theo role của INSERT — cả hai TRƯỚC COMMIT (NB-045) — rồi COMMIT,
// rồi audit user.registered {email} (ID-031), cuối cùng rollback hoãn (không
// làm gì sau COMMIT ở tx thật). 201 đúng byte, Set-Cookie refreshToken rồi
// XSRF-TOKEN (production: Secure); log auth.phat_phien {sid, userId}. Hash
// taoUser nhận: chữ phụ 2b, cost 4, khớp mật khẩu gửi.
func TestDangKy_ThanhCong_ThuTuVaAudit(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			g := moiGiaDangKy()
			h, lg := moiRouteDangKy(t, g, env)
			rec := goiDangKy(h, thanDangKy(emailDangKyThu, pw, tenDangKyThu))
			access, err := testauth.MintAccess(secretAccessThu, uidDangKyThu, "USER", sidThu, dongHoThu(), 900*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			refresh := refreshThu(t, uidDangKyThu, sidThu, dongHoThu())
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["product:read","cart:read"]},"msg":"Đăng ký thành công"}`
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
			muonNK := append(nkDangKyDu(), "tx commit", "audit user.registered", "tx rollback")
			if got := g.nhatKy(); !slices.Equal(got, muonNK) {
				t.Errorf("nhật ký =\n  %s\nmuốn\n  %s", strings.Join(got, "\n  "), strings.Join(muonNK, "\n  "))
			}
			muonAudit := []audit.Muc{{UserID: uidDangKyThu, Action: "user.registered", EntityType: "User", EntityID: uidDangKyThu,
				NewValue: []byte(`{"email":"` + emailDangKyThu + `"}`),
				Nguon:    audit.Nguon{IP: ipDangKyThu, UserAgent: "ua-thu-register", CorrelationID: "corr-thu-register"}}}
			if got := g.lay(); fmt.Sprint(got) != fmt.Sprint(muonAudit) {
				t.Errorf("audit = %+v\nmuốn %+v", got, muonAudit)
			}
			if len(g.hash) != 60 || g.hash[:4] != "$2b"+"$" || g.hash[4:7] != "04$" || !khopMatKhau(g.hash, pw) {
				t.Errorf("hash taoUser nhận: dài %d, chữ phụ/cost %q, khớp mật khẩu %v; muốn 60 ký tự, 2b cost 04, khớp",
					len(g.hash), g.hash[1:7], khopMatKhau(g.hash, pw))
			}
			logs := lg.lay()
			if len(logs) != 1 || logs[0].msg != "auth.phat_phien" || logs[0].corr != "corr-thu-register" ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidThu, "userId": uidDangKyThu}) {
				t.Errorf("log = %+v, muốn một dòng auth.phat_phien {sid, userId} với correlation corr-thu-register", logs)
			}
		})
	}
}

// 409 (spec SP2 §12.3 bước 5, §4.3 "REGISTER 409"; KS2 M5 §2.7): email đã có
// TRONG tx ⇒ ROLLBACK rồi 409 "Email đã tồn tại" — CHƯA băm, không lệnh Redis
// nào, không audit, không Set-Cookie.
func TestDangKy_409_KhongBamKhongRedis(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	g := moiGiaDangKy()
	g.coSan = true
	h, _ := moiRouteDangKy(t, g, "test")
	rec := goiDangKy(h, thanDangKy(emailDangKyThu, pw, tenDangKyThu))
	if rec.Code != http.StatusConflict || httpxtest.Cu(rec.Body.String()) != thanLoi("Email đã tồn tại") {
		t.Errorf("= %d %s, muốn 409 %s", rec.Code, rec.Body, thanLoi("Email đã tồn tại"))
	}
	muon := []string{"tx batDau 200ms/300ms", "tx userTheoEmail " + emailDangKyThu, "tx rollback"}
	if got := g.nhatKy(); !slices.Equal(got, muon) {
		t.Errorf("nhật ký = %q, muốn %q", got, muon)
	}
	if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Set-Cookie = %q, muốn không có", sc)
	}
	if n := len(g.lay()); n != 0 {
		t.Errorf("số dòng audit = %d, muốn 0", n)
	}
}

// Spec SP2 §12.3 bước 4–11 (Nest: lỗi trong callback $transaction ⇒ Prisma
// ROLLBACK ⇒ 500): lỗi ở từng bước ⇒ 500 "Internal server error", không
// Set-Cookie, không audit, ROLLBACK (hoãn) là việc cuối; không bước nào sau
// bước lỗi chạy. Lấy kết nối/BEGIN lỗi ⇒ chưa có tx để ROLLBACK. Lệnh Redis đã
// gửi trước lỗi giữ nguyên (NB-045). COMMIT lỗi ⇒ không audit (ID-031).
func TestDangKy_LoiTungBuoc_500(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	du := nkDangKyDu()
	for _, ca := range []struct {
		ten, loiTai string
		muon        []string
	}{
		{"bat-dau", "batDau", du[:1]},
		{"user-theo-email", "userTheoEmail", append(slices.Clone(du[:2]), "tx rollback")},
		{"bam", "bam", append(slices.Clone(du[:3]), "tx rollback")},
		{"tao-user", "taoUser", append(slices.Clone(du[:4]), "tx rollback")},
		{"set-session", "set session:" + sidThu, append(slices.Clone(du[:5]), "tx rollback")},
		{"zcard", "zcard user_sessions:" + uidDangKyThu, append(slices.Clone(du[:8]), "tx rollback")},
		{"quyen", "quyen", append(slices.Clone(du[:9]), "tx rollback")},
		{"commit", "commit", append(slices.Clone(du), "tx commit", "tx rollback")},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			g := moiGiaDangKy()
			g.loi[ca.loiTai] = errors.New("hạ tầng sập")
			h, _ := moiRouteDangKy(t, g, "test")
			rec := goiDangKy(h, thanDangKy(emailDangKyThu, pw, tenDangKyThu))
			if rec.Code != http.StatusInternalServerError || httpxtest.Cu(rec.Body.String()) != thanLoi("Internal server error") {
				t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			if got := g.nhatKy(); !slices.Equal(got, ca.muon) {
				t.Errorf("nhật ký =\n  %s\nmuốn\n  %s", strings.Join(got, "\n  "), strings.Join(ca.muon, "\n  "))
			}
			if n := len(g.lay()); n != 0 {
				t.Errorf("số dòng audit = %d, muốn 0", n)
			}
		})
	}
}

// Audit user.registered chỉ gửi SAU khi commit trả nil (spec SP2 §12.3 bước
// 12, §12.5.4; ID-031): lúc commit chạy chưa có dòng audit nào; commit nil ⇒
// đúng một dòng, đứng sau "tx commit" trong nhật ký; commit lỗi ⇒ không dòng
// nào (Nest có, vì gửi trước generateTokens).
func TestDangKy_AuditSauCommit(t *testing.T) {
	pw, _ := matKhauDangNhapThu(t)
	for _, ca := range []struct {
		ten     string
		loi     error
		soAudit int
	}{{"commit-nil", nil, 1}, {"commit-loi", errors.New("P0001"), 0}} {
		t.Run(ca.ten, func(t *testing.T) {
			g := moiGiaDangKy()
			if ca.loi != nil {
				g.loi["commit"] = ca.loi
			}
			h, _ := moiRouteDangKy(t, g, "test")
			goiDangKy(h, thanDangKy(emailDangKyThu, pw, tenDangKyThu))
			if g.auditLucCommit != 0 {
				t.Errorf("lúc commit đã có %d dòng audit, muốn 0 (audit chỉ sau commit)", g.auditLucCommit)
			}
			if n := len(g.lay()); n != ca.soAudit {
				t.Fatalf("số dòng audit = %d, muốn %d", n, ca.soAudit)
			}
			nk := g.nhatKy()
			if ca.soAudit == 1 && slices.Index(nk, "audit user.registered") != slices.Index(nk, "tx commit")+1 {
				t.Errorf("nhật ký = %q, muốn audit user.registered ngay sau tx commit", nk)
			}
		})
	}
}

// New (spec SP2 §12.1 M1, §12.3, §12.4): cost băm = phần nguyên của
// BCRYPT_ROUNDS như node-bcrypt (10.9 ⇒ 10, 14.9 ⇒ 14); hạn tx theo Cfg.Env
// (production ⇒ 2 s/5 s, khác ⇒ 10 s/300 s), Deps.HanTx khác zero thì đè;
// phép băm production là bamMatKhau (service.bam nil); store dùng Deps.Logger.
func TestNew_CostVaHanTx(t *testing.T) {
	rdb, _ := moiRedisThu(t, camRedis)
	gs := guard.Set{
		Verifier: authn.NewVerifier(cfgThu("test"), rdb, nil),
		Limiter:  ratelimit.New(nil, 100, time.Minute, slog.New(slog.DiscardHandler), nil),
		Quyen:    &checkerThu{},
	}
	for _, ca := range []struct {
		env    string
		rounds float64
		han    hanTx
		cost   int
		muon   hanTx
	}{
		{"development", 10.9, hanTx{}, 10, hanTx{cho: 10 * time.Second, tong: 300 * time.Second}},
		{"production", 12, hanTx{}, 12, hanTx{cho: 2 * time.Second, tong: 5 * time.Second}},
		{"test", 14.9, hanTx{}, 14, hanTx{cho: 10 * time.Second, tong: 300 * time.Second}},
		{"production", 10.5, hanTxThu, 10, hanTxThu},
	} {
		cfg := cfgThu(ca.env)
		cfg.BcryptRounds = ca.rounds
		m := New(Deps{Redis: rdb, Cfg: cfg, Guards: gs, DummyBcrypt: dummyThu(t), HanTx: ca.han})
		if m.h.svc.cost != ca.cost || m.h.svc.hanTx != ca.muon || m.h.svc.bam != nil {
			t.Errorf("%s, BCRYPT_ROUNDS %v, HanTx %+v: cost %d, hanTx %+v, bam nil %v; muốn %d, %+v, nil", ca.env, ca.rounds,
				ca.han, m.h.svc.cost, m.h.svc.hanTx, m.h.svc.bam == nil, ca.cost, ca.muon)
		}
		if ca.cost != int(math.Trunc(ca.rounds)) {
			t.Errorf("bảng ca sai: cost %d ≠ trunc(%v)", ca.cost, ca.rounds)
		}
	}
	// store nhận CÙNG logger với service (warn ROLLBACK lỗi của tx đăng ký).
	log := slog.New(slog.DiscardHandler)
	m := New(Deps{Redis: rdb, Cfg: cfgThu("test"), Guards: gs, DummyBcrypt: dummyThu(t), Logger: log})
	if kho, ok := m.h.svc.kho.(*store); !ok || kho.log != log || m.h.svc.log != log {
		t.Errorf("store.log chưa nhận Deps.Logger (kho %T)", m.h.svc.kho)
	}
}

// NB-032 phần register (spec SP2 §9, §12.5.7; hợp đồng 2b §4 dòng 5), trên
// Redis DB 15 thật: đăng ký rồi refresh bằng cookie vừa nhận trong CÙNG giây
// iat ⇒ access và refresh mới trùng TỪNG BYTE cái register phát (cùng sid,
// sub, role, iat); refresh_token giữ sha256 của cookie; sang giây khác ⇒
// token mới.
func TestDangKy_RoiLamMoiCungGiay_TrungByte(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	pw, _ := matKhauDangNhapThu(t)
	g := moiGiaDangKy()
	dh := &dongHoDangNhap{}
	svc := moiServiceDangKy(rdb, g, "test", dh.now, slog.New(slog.DiscardHandler))
	ng := audit.Nguon{IP: ipDangKyThu, UserAgent: "ua", CorrelationID: "corr-nb032-register"}
	t0 := dongHoThu() // …30.500

	dh.dat(t0)
	dk, err := svc.DangKy(ctx, emailDangKyThu, pw, tenDangKyThu, ng)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	dh.dat(t0.Add(400 * time.Millisecond))
	lm, err := svc.LamMoi(ctx, dk.Refresh, ng)
	if err != nil {
		t.Fatalf("refresh cùng giây: %v", err)
	}
	if lm.Access != dk.Access || lm.Refresh != dk.Refresh {
		t.Errorf("refresh cùng giây iat: access trùng %v, refresh trùng %v; muốn trùng byte token của register (NB-032)",
			lm.Access == dk.Access, lm.Refresh == dk.Refresh)
	}
	if rt, err := rdb.Get(ctx, "refresh_token:"+sidThu).Result(); err != nil || rt != bamHexDua(dk.Refresh) {
		t.Errorf("refresh_token sau refresh cùng giây = (%q, %v), muốn sha256 của cookie register", rt, err)
	}
	dh.dat(t0.Add(time.Second))
	lm2, err := svc.LamMoi(ctx, dk.Refresh, ng)
	if err != nil {
		t.Fatalf("refresh sang giây khác: %v", err)
	}
	if lm2.Access == dk.Access || lm2.Refresh == dk.Refresh {
		t.Errorf("refresh sang giây khác vẫn trùng token của register")
	}
}

// cmd/api/auth_xuyen_backend_test.go
//
// Ma trận xuyên backend V4 của lát 2a (spec SP2 §10.5, §10.6 cổng QĐ7; A7,
// A45; hợp đồng 2a §2 "Task 13"): X1, X3, X4, X6, X7 — tập con khả thi khi
// login còn ở Nest (X2, X5, X8 cần login ở Go, lát 2b).
//   - N: NestJS SỐNG ở NEST_UPSTREAM (:8100);
//   - G: buildRouter THẬT trong tiến trình (httptest), dùng .env: Postgres và
//     Redis dev (cùng DB index với Nest), secret dev, đồng hồ thật.
//
// GET ở Go: GET /api/v1/products/<id seed 5b1b…> (Protected). GET ở Nest:
// GET /api/v1/notifications/unread-count (cần JWT, ở lại Nest tới SP6). Mọi
// lượt phát (login, refresh 201) cách nhau ≥ 1,1 s trừ X4, để iat khác giây
// (NB-032). So theo chế độ X của authdiff (spec §10.3): token ký lại bằng
// secret .env qua oracle độc lập testauth.KyTho (A33) và so trùng byte;
// Set-Cookie bằng authdiff.SoSetCookie (cheDoX: Expires − Date = Max-Age
// ±1 s); state Redis bằng authdiff.DumpRedis + SoDump (TTL ±3 s); audit bằng
// authdiff.DocAudit + SoAudit (created_at trong khoảng của bước).
//
// Tài khoản (hợp đồng 2a §0 "Tài khoản", chốt ở hợp đồng): X1→user_049981,
// X3→049982, X4→049983, X6→049984, X7→049985; mật khẩu SEED_USER_PASSWORD,
// vắng thì SMOKE_USER_PASSWORD (không bao giờ tài khoản SMOKE). XFF
// 10.120.9.<n>: mỗi kịch bản một n chưa có key rate limit/TokenBucket/
// login_attempts trên Redis dev. Ghi trên dev chỉ qua request API thật (Nest,
// Go trong tiến trình) và DEL perms:USER của X7 (§10.7). Đọc DB dev bằng pool
// riêng default_transaction_read_only + statement_timeout.
//
// t.Cleanup của mỗi kịch bản: phiên nào còn thì logout ở Go (không được thì
// dùng lại refresh token cũ để kích thu hồi); sid còn trong zset
// user_sessions:<uid> mà không dọn được bằng token (kể cả phiên login@N đã tạo
// nhưng test Fatal trước khi ghi nhận) thì thu hồi bằng authn.BoPhien.ThuHoi;
// rồi kiểm ZCARD user_sessions:<uid> = 0 và không còn session:/refresh_token:
// của sid đã tạo.
//
// Bật bằng RUN_CROSS_BACKEND=1 (CI không bật: cần Nest sống). Cổng QĐ7: chạy
// 3 lần liên tiếp `go test ./cmd/api -run 'TestAuthXuyenBackend/X(1|3|4|6|7)$'
// -count=3 -v`, dán output vào PR lát và PR cắt. Không chạy song song (§14).
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// batXuyenBackend: công tắc opt-in. Tắt ⇒ Skip báo to (CI); bật mà thiếu cấu
// hình hay Nest chết ⇒ Fatal (R-22: skip êm không được đọc như PASS).
const batXuyenBackend = "RUN_CROSS_BACKEND"

// taiKhoanX: mỗi X một tài khoản dev (hợp đồng 2a §0, spec §10.7 dải
// 049981…049990; 2b dùng 049986…).
var taiKhoanX = map[string]string{
	"X1": "user_049981@flashsale.com",
	"X3": "user_049982@flashsale.com",
	"X4": "user_049983@flashsale.com",
	"X6": "user_049984@flashsale.com",
	"X7": "user_049985@flashsale.com",
}

const (
	pathLoginX   = "/api/v1/auth/login"
	pathRefreshX = "/api/v1/auth/refresh"
	pathLogoutX  = "/api/v1/auth/logout"
	// pathGetGoX: sản phẩm seed SP1 (golden products-detail-seed-du-bien-the).
	pathGetGoX   = "/api/v1/products/5b1b0000-0000-7000-8000-000000000205"
	pathGetNestX = "/api/v1/notifications/unread-count"
	uaX          = "flash-sale-golang ma-tran-x"
	// cachPhatX: hai lượt phát cách nhau ít nhất chừng này ⇒ iat khác giây.
	cachPhatX   = 1100 * time.Millisecond
	dungSaiTTLX = 3 * time.Second
	// soQuyenUSER: số quyền của USER sau khi dựng perms:USER (spec §8.1).
	soQuyenUSER = 22
	hanPhienMs  = 604800000
	hanBlockMs  = 900000
	hanPermsMs  = 3600000

	msgDangNhapX  = "Đăng nhập thành công"
	msgLamMoiX    = "Làm mới token thành công"
	msgDangXuatX  = "Đăng xuất thành công"
	msgPhienX     = "Phiên đăng nhập đã bị thu hồi"
	msgRefreshSai = "Refresh token không hợp lệ"
)

// setCookieXoaNest: hai dòng Set-Cookie của logout Nest ở NODE_ENV khác
// production (res.clearCookie của Express 5; KS2 M1 §2.1 SỐNG, spec §5.2,
// golden auth-off-logout-ok). Không phụ thuộc đồng hồ nên so tuyệt đối.
var setCookieXoaNest = []string{
	"refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; SameSite=Lax",
	"XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT",
}

var (
	mauSIDv4X = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	mauHex64X = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func TestAuthXuyenBackend(t *testing.T) {
	e := moTruongX(t)
	t.Run("X1", e.x1)
	t.Run("X3", e.x3)
	t.Run("X4", e.x4)
	t.Run("X6", e.x6)
	t.Run("X7", e.x7)
}

// X1: login@N → GET@G (A0) → refresh@G (R0) → GET@N (A1) → GET@G (A0 cũ) →
// logout@G (A1, XSRF của refresh@G) → GET@N (A1) → refresh@N (R1). Kỳ vọng
// 201, 200, 201 (cùng sid, giữ createdAt/lastAuthAt, TTL 604800,
// refresh_token = sha256(R1), audit user.token.refreshed), 200, 200, 201,
// 401 Phiên…, 401 Phiên… + audit missing_session; blocklist bị ghi đè về 900
// (NB-034).
func (e *moiTruongX) x1(t *testing.T) {
	k := e.kichBan(t, "X1")
	ph := k.dangNhap()
	k.kiemGet(k.get("G", ph.access), "GET@G A0")
	a0 := ph.access

	k.choPhat()
	p := k.refresh("G", ph.refresh)
	moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
	k.kiemSauPhat(p, ph, moi, true)
	ph.capNhat(moi)

	k.kiemGet(k.get("N", ph.access), "GET@N A1")
	k.kiemGet(k.get("G", a0), "GET@G A0 cũ")

	p = k.logout("G", ph.access, ph.xsrf)
	k.kiemDangXuat(p, ph)
	hanSauDangXuat := k.hanTuyetDoi(appredis.Keys.BlocklistSID(ph.sid))

	k.kiemLoi(k.get("N", ph.access), http.StatusUnauthorized, msgPhienX, "GET@N A1 sau logout")
	// Cách RESPONSE logout ≥ 1,1 s (kiemDangXuat đặt k.phatCuoi = mốc đó): hạn
	// blocklist sau logout = exp(A1) + phần lẻ giây của lúc logout ≤
	// floor(logout) + 900 + 1, hạn sau refresh@N = lúc refresh + 900 ≥
	// logout + 1,1 + 900 ⇒ cách ≥ 1,1 s > ngưỡng 1 s dưới đây. Đo từ lần phát
	// (refresh@G) thì phần lẻ giây của logout ăn mất tới gần 1 s.
	k.choPhat()
	p = k.refresh("N", ph.refresh)
	k.kiemLoi(p, http.StatusUnauthorized, msgPhienX, "refresh@N R1 sau logout")
	k.kiemThuHoi(p, ph, "missing_session")
	if hanMoi := k.hanTuyetDoi(appredis.Keys.BlocklistSID(ph.sid)); hanMoi.Sub(hanSauDangXuat) < time.Second {
		t.Errorf("NB-034: hạn blocklist sau refresh@N %s không muộn hơn hạn sau logout@G %s ≥ 1 s — refresh sau logout phải ghi đè TTL về 900",
			hanMoi.Format(time.RFC3339Nano), hanSauDangXuat.Format(time.RFC3339Nano))
	}
	k.xong()
}

// X3: login@N → refresh@G (R0→R1) → refresh@N (R0); và biến thể login@N →
// refresh@N (R0→R1) → refresh@G (R0). Kỳ vọng 401 Refresh token không hợp
// lệ, phiên bị xoá, blocklist 900, audit refresh_token_reuse_detected; GET
// bằng A1 ở bên kia ⇒ 401 Phiên….
func (e *moiTruongX) x3(t *testing.T) {
	k := e.kichBan(t, "X3")
	for _, ve := range []struct{ xoay, dungLai, getSau string }{{"G", "N", "G"}, {"N", "G", "N"}} {
		k.choPhat()
		ph := k.dangNhap()
		k.choPhat()
		p := k.refresh(ve.xoay, ph.refresh)
		moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
		k.kiemSauPhat(p, ph, moi, true)
		r0 := ph.refresh
		ph.capNhat(moi)

		p = k.refresh(ve.dungLai, r0)
		k.kiemLoi(p, http.StatusUnauthorized, msgRefreshSai, "refresh@"+ve.dungLai+" R0 đã xoay")
		k.kiemThuHoi(p, ph, "refresh_token_reuse_detected")
		k.kiemLoi(k.get(ve.getSau, ph.access), http.StatusUnauthorized, msgPhienX, "GET@"+ve.getSau+" A1 sau thu hồi")
	}
	k.xong()
}

// X4: login@N rồi refresh@G trong cùng giây iat (thử lại tới khi cùng giây):
// cookie và access mới TRÙNG BYTE cái cũ (NB-032), refresh_token giữ hash cũ.
func (e *moiTruongX) x4(t *testing.T) {
	k := e.kichBan(t, "X4")
	for lan := 1; ; lan++ {
		if lan > 5 {
			t.Fatalf("X4: 5 lần login@N rồi refresh@G mà không lần nào cùng giây iat")
		}
		choDauGiay()
		ph := k.dangNhap()
		p := k.refresh("G", ph.refresh)
		moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
		if moi.iat != ph.iat {
			t.Logf("X4: lần %d refresh@G sang giây kế (iat %d → %d), thử lại", lan, ph.iat, moi.iat)
			k.donPhien(ph)
			k.doiXFF()
			continue
		}
		if moi.access != ph.access || moi.refresh != ph.refresh {
			t.Errorf("NB-032: cùng giây iat mà token Go phát khác byte token Nest (access %s/%s, refresh %s/%s)",
				ngan(ph.access), ngan(moi.access), ngan(ph.refresh), ngan(moi.refresh))
		}
		if moi.xsrf == ph.xsrf {
			t.Errorf("XSRF-TOKEN của refresh@G trùng của login@N — mỗi lần phát phải sinh mới")
		}
		k.kiemSauPhat(p, ph, moi, true) // refresh_token = sha256(R1) = sha256(R0)
		ph.capNhat(moi)
		break
	}
	k.xong()
}

// X6: XSRF do N phát (login@N) ⇒ logout@G; XSRF do G phát (refresh@G) ⇒
// logout@N. 201 cả hai (CSRF double-submit không có state server); hai dòng
// Set-Cookie xoá của hai backend trùng nhau và trùng bản Nest đã chụp.
func (e *moiTruongX) x6(t *testing.T) {
	k := e.kichBan(t, "X6")
	ph := k.dangNhap()
	p := k.logout("G", ph.access, ph.xsrf)
	k.kiemDangXuat(p, ph)
	xoaGo := p

	k.choPhat()
	ph = k.dangNhap()
	k.choPhat()
	p = k.refresh("G", ph.refresh)
	moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
	k.kiemSauPhat(p, ph, moi, true)
	ph.capNhat(moi)
	p = k.logout("N", ph.access, ph.xsrf)
	k.kiemDangXuat(p, ph)
	k.daSo.setCookie++
	if lech := authdiff.SoSetCookie(authdiff.ChuanSetCookie(p.setCookie()), authdiff.ChuanSetCookie(xoaGo.setCookie()), false, time.Time{}); len(lech) > 0 {
		t.Errorf("Set-Cookie xoá: logout@N và logout@G lệch:\n  %s", strings.Join(lech, "\n  "))
	}
	k.xong()
}

// X7: DEL perms:USER → refresh@G (Go dựng lại) → login@N; rồi DEL perms:USER
// → login@N (Nest dựng lại) → refresh@G. Hai mảng permissions trùng thứ tự
// (22 phần tử, spec §8.1); TYPE, OBJECT ENCODING, TTL như nhau. DEL
// perms:USER là lệnh ghi Redis dev duy nhất test được làm bằng tay (§10.7).
func (e *moiTruongX) x7(t *testing.T) {
	k := e.kichBan(t, "X7")
	ph := k.dangNhap()

	k.choPhat()
	k.delPermsUSER()
	e.vetGo.Xoa()
	p := k.refresh("G", ph.refresh)
	moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
	k.kiemSauPhat(p, ph, moi, true)
	ph.capNhat(moi)
	k.kiemVetDungPerms(moi.perms, true)
	dumpGo, encGo := k.dumpPerms(moi.perms, "Go dựng lại")
	quyenGo := moi.perms

	k.choPhat()
	ph2 := k.dangNhap()
	if !slices.Equal(ph2.perms, quyenGo) {
		t.Errorf("login@N đọc perms:USER do Go dựng: %d quyền, khác thứ tự/nội dung %d quyền Go trả:\n  Nest %q\n  Go   %q",
			len(ph2.perms), len(quyenGo), ph2.perms, quyenGo)
	}

	k.delPermsUSER()
	k.choPhat()
	ph3 := k.dangNhap()
	dumpNest, encNest := k.dumpPerms(ph3.perms, "Nest dựng lại")
	k.daSo.khoaRedis++
	if lech := authdiff.SoDump(dumpNest, dumpGo, dungSaiTTLX); len(lech) > 0 {
		t.Errorf("perms:USER do Nest dựng và do Go dựng lệch (TYPE, thứ tự SMEMBERS, TTL):\n  %s", strings.Join(lech, "\n  "))
	}
	if encNest != encGo {
		t.Errorf("OBJECT ENCODING perms:USER: Nest dựng %q, Go dựng %q", encNest, encGo)
	}
	if !slices.Equal(ph3.perms, quyenGo) {
		t.Errorf("thứ tự permissions: Nest dựng lại %q, Go dựng lại %q", ph3.perms, quyenGo)
	}

	k.choPhat()
	e.vetGo.Xoa()
	p = k.refresh("G", ph3.refresh)
	moi = k.kiemPhat(p, msgLamMoiX, ph3.sid)
	k.kiemSauPhat(p, ph3, moi, true)
	ph3.capNhat(moi)
	k.kiemVetDungPerms(moi.perms, false)
	if !slices.Equal(moi.perms, ph3.perms) {
		t.Errorf("refresh@G đọc perms:USER do Nest dựng: %q, Nest trả %q", moi.perms, ph3.perms)
	}
	k.xong()
}

// ── Môi trường ──────────────────────────────────────────────────────────────

type moiTruongX struct {
	nest, goURL string
	matKhau     string
	cfg         *config.Config
	rdb         *goredis.Client // client riêng của test: lệnh đọc, DEL perms:USER (X7), ThuHoi khi dọn
	vetGo       *testredis.Vet  // vết lệnh của client Redis mà G dùng
	db          *pgxpool.Pool   // DB dev CHỈ ĐỌC
	cho         []func(context.Context) error
	log         *ghiLogX
	hc          *http.Client
	lan         string // mã lượt, trong X-Correlation-ID
	nXFF        int
	loginHong   bool
}

// moTruongX dựng N, G và các client đọc. Skip khi tắt công tắc hay -short.
func moTruongX(t *testing.T) *moiTruongX {
	t.Helper()
	if os.Getenv(batXuyenBackend) != "1" {
		t.Skipf("KHÔNG CHẠY — ma trận xuyên backend X (spec SP2 §10.5) chỉ chạy khi %s=1: cần NestJS sống ở "+
			"NEST_UPSTREAM và .env dev (secret khớp Nest, Postgres, Redis). CHƯA KIỂM: token, phiên, CSRF, "+
			"perms dùng chung giữa Nest và Go — cổng QĐ7 của PR cắt route auth cần output của lượt chạy này.",
			batXuyenBackend)
	}
	if testing.Short() {
		t.Skip("bỏ qua ma trận X ở chế độ -short")
	}
	nest := strings.TrimRight(os.Getenv("NEST_UPSTREAM"), "/")
	if nest == "" {
		t.Fatalf("%s=1 nhưng NEST_UPSTREAM chưa set — chạy: set -a && . ./.env && set +a", batXuyenBackend)
	}
	matKhau := os.Getenv("SEED_USER_PASSWORD")
	if matKhau == "" {
		matKhau = os.Getenv("SMOKE_USER_PASSWORD")
	}
	if matKhau == "" {
		t.Fatalf("%s=1 nhưng thiếu SEED_USER_PASSWORD (và SMOKE_USER_PASSWORD) — mật khẩu user seed nằm ở .env", batXuyenBackend)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	e := &moiTruongX{nest: nest, matKhau: matKhau, cfg: cfg, log: &ghiLogX{},
		hc: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}}
	e.lan = hex.EncodeToString(ngauNhien(t, 4))
	e.nXFF = int(soNgauNhien(t, 254))

	if resp, err := e.hc.Get(nest + "/api/v1/health/live"); err != nil {
		t.Fatalf("NestJS ở %s không trả lời (%v) — %s=1 cần Nest sống", nest, err, batXuyenBackend)
	} else {
		_ = resp.Body.Close()
	}

	pool, err := pg.New(ctx, cfg)
	if err != nil {
		t.Fatalf("pg.New: %v", err)
	}
	t.Cleanup(pool.Close)
	e.db = moPoolChiDoc(t, cfg)
	rdbGo := appredis.New(cfg)
	t.Cleanup(func() { _ = rdbGo.Close() })
	e.rdb = appredis.New(cfg)
	t.Cleanup(func() { _ = e.rdb.Close() })
	if err := e.rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("nối Redis: %v", err)
	}
	e.vetGo = testredis.GhiVet(rdbGo)

	d := voiObsMoi(testDeps())
	d.Cfg, d.Pool, d.Redis = cfg, pool, rdbGo
	d.Logger = slog.New(e.log)
	d.ChoPha2 = func(_ string, f func(context.Context) error) { e.cho = append(e.cho, f) }
	t.Cleanup(func() { e.choAudit(t) }) // chạy trước pool.Close
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	e.goURL = srv.URL
	return e
}

// moPoolChiDoc: pool vào DB dev (DIRECT_URL) mà mọi câu chạy trong giao dịch
// chỉ đọc có statement_timeout (hợp đồng 2a §0 "Ghi trên dev").
func moPoolChiDoc(t *testing.T, cfg *config.Config) *pgxpool.Pool {
	t.Helper()
	pc, err := pgxpool.ParseConfig(cfg.DirectURL)
	if err != nil {
		t.Fatalf("DIRECT_URL: %v", err)
	}
	pc.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pc.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	pc.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		t.Fatalf("pool chỉ đọc: %v", err)
	}
	t.Cleanup(pool.Close)
	var ro string
	if err := pool.QueryRow(context.Background(), "SHOW default_transaction_read_only").Scan(&ro); err != nil || ro != "on" {
		t.Fatalf("pool đọc DB dev không ở chế độ chỉ đọc (%q, %v)", ro, err)
	}
	return pool
}

func (e *moiTruongX) choAudit(t *testing.T) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	for _, f := range e.cho {
		if err := f(ctx); err != nil {
			t.Errorf("chờ bộ ghi audit của Go: %v", err)
		}
	}
}

// capXFF: 10.120.9.<n> kế tiếp mà Redis dev chưa có key rate limit (login,
// refresh), TokenBucket login hay login_attempts của IP đó (EXISTS, chỉ đọc).
func (e *moiTruongX) capXFF(t *testing.T) string {
	t.Helper()
	for range 254 {
		e.nXFF = e.nXFF%254 + 1
		ip := fmt.Sprintf("10.120.9.%d", e.nXFF)
		n, err := e.rdb.Exists(context.Background(), appredis.Keys.RateLimit(ip, pathLoginX),
			appredis.Keys.RateLimit(ip, pathRefreshX), appredis.Keys.TokenBucket("login", ip),
			appredis.Keys.LoginAttemptsIP(ip)).Result()
		if err != nil {
			t.Fatalf("EXISTS key của XFF %s: %v", ip, err)
		}
		if n == 0 {
			return ip
		}
	}
	t.Fatal("không còn XFF 10.120.9.<n> nào sạch key rate limit")
	return ""
}

// ── Kịch bản ────────────────────────────────────────────────────────────────

type kichBanX struct {
	t        *testing.T
	e        *moiTruongX
	ma       string
	email    string
	uid      string
	xff      string
	buoc     int
	nhan     []string // nhãn từng bước + status, in khi xong
	phatCuoi time.Time
	phien    []*phienX
	// dangDon: đang trong don (t.Cleanup) — lỗi mạng/Redis ở đó là Errorf
	// (hong), không Fatalf, để một lỗi không bỏ dở việc thu hồi.
	dangDon bool
	// cookie phát của lần Nest phát gần nhất: tham chiếu chế độ X cho Set-Cookie của G.
	cookieNest []authdiff.CookieChuan
	dateNest   time.Time
	daSo       daSoX
}

// daSoX đếm thứ kịch bản đã so (in khi xong).
type daSoX struct{ token, setCookie, khoaRedis, audit, logPhat int }

// phienX: một phiên do login@N tạo; token mới nhất của phiên.
type phienX struct {
	sid                   string
	access, refresh, xsrf string
	refreshDau            string // R0: dùng lại để kích thu hồi khi dọn
	iat                   int64  // iat của access mới nhất
	perms                 []string
	createdAt, lastAuthAt int64
}

type tokenPhat struct {
	access, refresh, xsrf string
	perms                 []string
	iat                   int64
	sid                   string
}

func (ph *phienX) capNhat(m tokenPhat) {
	ph.access, ph.refresh, ph.xsrf, ph.iat, ph.perms = m.access, m.refresh, m.xsrf, m.iat, m.perms
}

func (e *moiTruongX) kichBan(t *testing.T, ma string) *kichBanX {
	t.Helper()
	if e.loginHong {
		t.Fatal("login@N đã hỏng ở kịch bản trước — dừng để không cộng thêm login_attempts (khoá email sau 5 lần sai)")
	}
	k := &kichBanX{t: t, e: e, ma: ma, email: taiKhoanX[ma]}
	var role string
	if err := e.db.QueryRow(context.Background(), "SELECT id::text, role::text FROM iam.users WHERE email = $1",
		k.email).Scan(&k.uid, &role); err != nil {
		t.Fatalf("%s: đọc user %s trên DB dev: %v", ma, k.email, err)
	}
	if role != "USER" {
		t.Fatalf("%s: %s có role %s, ma trận X cần USER", ma, k.email, role)
	}
	if n := k.zcard(); n != 0 {
		t.Fatalf("%s: user_sessions:%s còn %d phiên từ trước — tài khoản X phải sạch phiên trước khi chạy (phiên cũ hết hạn sau 7 ngày)",
			ma, k.uid, n)
	}
	k.xff = e.capXFF(t)
	t.Cleanup(k.don)
	return k
}

func (k *kichBanX) doiXFF() { k.xff = k.e.capXFF(k.t) }

// hong báo lỗi hạ tầng (mạng, Redis): Fatalf trong kịch bản, Errorf trong
// đường dọn (k.dangDon) để don đi tiếp tới ThuHoi và các phép kiểm sạch.
func (k *kichBanX) hong(format string, args ...any) {
	k.t.Helper()
	if k.dangDon {
		k.t.Errorf(format, args...)
		return
	}
	k.t.Fatalf(format, args...)
}

// choPhat ngủ tới khi cách mốc k.phatCuoi ≥ 1,1 s: response của lượt phát
// trước (kiemPhat) hay của logout gần nhất (kiemDangXuat).
func (k *kichBanX) choPhat() {
	if !k.phatCuoi.IsZero() {
		time.Sleep(time.Until(k.phatCuoi.Add(cachPhatX)))
	}
}

// choDauGiay ngủ tới đầu giây kế (+20 ms): login@N rồi refresh@G ngay sau đó
// rơi vào cùng giây iat.
func choDauGiay() {
	bay := time.Now()
	time.Sleep(bay.Truncate(time.Second).Add(time.Second + 20*time.Millisecond).Sub(bay))
}

// ── HTTP ────────────────────────────────────────────────────────────────────

type phanHoiX struct {
	ben, nhanBuoc string
	cid           string
	status        int
	header        http.Header
	than          []byte
	tu, den       time.Time
}

func (p phanHoiX) setCookie() []string { return p.header.Values("Set-Cookie") }

func (p phanHoiX) date() time.Time {
	d, err := http.ParseTime(p.header.Get("Date"))
	if err != nil {
		return time.Time{}
	}
	return d
}

// giaTriCookie: giá trị thô của cookie ten trong Set-Cookie (không in ra).
func (p phanHoiX) giaTriCookie(ten string) (string, bool) {
	for _, d := range p.setCookie() {
		cap, _, _ := strings.Cut(d, ";")
		if tn, gt, ok := strings.Cut(cap, "="); ok && strings.TrimSpace(tn) == ten {
			return strings.TrimSpace(gt), true
		}
	}
	return "", false
}

// goi gửi một request tới N hay G với XFF, User-Agent và X-Correlation-ID của
// bước.
func (k *kichBanX) goi(ben, nhan, method, path string, hdr http.Header, than []byte) phanHoiX {
	k.t.Helper()
	k.buoc++
	goc := k.e.nest
	if ben == "G" {
		goc = k.e.goURL
	}
	cid := fmt.Sprintf("xm-%s-%s-%02d", k.e.lan, strings.ToLower(k.ma), k.buoc)
	req, err := http.NewRequest(method, goc+path, bytes.NewReader(than))
	if err != nil {
		k.t.Fatal(err)
	}
	if than == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	for kh, vs := range hdr {
		req.Header[kh] = vs
	}
	req.Header.Set("X-Forwarded-For", k.xff)
	req.Header.Set("User-Agent", uaX)
	req.Header.Set("X-Correlation-ID", cid)
	tu := time.Now()
	resp, err := k.e.hc.Do(req)
	if err != nil {
		k.hong("%s %s: %v", nhan, path, err)
		return phanHoiX{ben: ben, nhanBuoc: nhan, cid: cid, tu: tu, den: time.Now()} // status 0 (chỉ khi đang dọn)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	den := time.Now()
	if err != nil {
		k.hong("%s: đọc thân: %v", nhan, err)
		return phanHoiX{ben: ben, nhanBuoc: nhan, cid: cid, tu: tu, den: den} // status 0 (chỉ khi đang dọn)
	}
	p := phanHoiX{ben: ben, nhanBuoc: nhan, cid: cid, status: resp.StatusCode, header: resp.Header, than: b, tu: tu, den: den}
	if got := resp.Header.Get("X-Correlation-ID"); got != cid {
		k.t.Errorf("%s: X-Correlation-ID %q, muốn %q (echo)", nhan, got, cid)
	}
	k.nhan = append(k.nhan, fmt.Sprintf("%s %d", nhan, p.status))
	return p
}

func (k *kichBanX) dangNhapHTTP() phanHoiX {
	than, err := json.Marshal(map[string]string{"email": k.email, "password": k.e.matKhau})
	if err != nil {
		k.t.Fatal(err)
	}
	return k.goi("N", "login@N", http.MethodPost, pathLoginX, http.Header{"Content-Type": {"application/json"}}, than)
}

func (k *kichBanX) refresh(ben, cookie string) phanHoiX {
	return k.goi(ben, "refresh@"+ben, http.MethodPost, pathRefreshX, http.Header{"Cookie": {"refreshToken=" + cookie}}, nil)
}

func (k *kichBanX) logout(ben, access, xsrf string) phanHoiX {
	return k.goi(ben, "logout@"+ben, http.MethodPost, pathLogoutX, http.Header{
		"Authorization": {"Bearer " + access}, "Cookie": {"XSRF-TOKEN=" + xsrf}, "X-Xsrf-Token": {xsrf},
	}, nil)
}

func (k *kichBanX) get(ben, access string) phanHoiX {
	path := pathGetNestX
	if ben == "G" {
		path = pathGetGoX
	}
	return k.goi(ben, "GET@"+ben, http.MethodGet, path, http.Header{"Authorization": {"Bearer " + access}}, nil)
}

// ── Kiểm response ───────────────────────────────────────────────────────────

func (k *kichBanX) kiemGet(p phanHoiX, nhan string) {
	k.t.Helper()
	if p.status != http.StatusOK || !bytes.HasPrefix(p.than, []byte(`{"success":true,`)) {
		k.t.Errorf("%s: %d %s, muốn 200 success", nhan, p.status, p.than)
	}
}

// kiemLoi: status, envelope lỗi đúng byte, không Set-Cookie.
func (k *kichBanX) kiemLoi(p phanHoiX, status int, msg, nhan string) {
	k.t.Helper()
	m, _ := json.Marshal(msg)
	muon := `{"success":false,"data":null,"msg":` + string(m) + `}`
	if p.status != status || string(p.than) != muon {
		k.t.Errorf("%s (%s): %d %s, muốn %d %s", nhan, p.nhanBuoc, p.status, p.than, status, muon)
	}
	if sc := p.setCookie(); len(sc) > 0 {
		k.t.Errorf("%s: response lỗi có %d dòng Set-Cookie", nhan, len(sc))
	}
}

// dangNhap: login@N (cách lượt phát trước ≥ 1,1 s do bên gọi lo), kiểm 201,
// token, Set-Cookie (Expires − Date = Max-Age), phiên Nest ghi và audit
// user.login.success; thêm phiên vào danh sách dọn.
func (k *kichBanX) dangNhap() *phienX {
	k.t.Helper()
	p := k.dangNhapHTTP()
	if p.status != http.StatusCreated {
		k.e.loginHong = true
		k.t.Fatalf("login@N %s: %d %s — dừng (không thử lại: 5 lần sai khoá email 15 phút)", k.email, p.status, p.than)
	}
	m := k.kiemPhat(p, msgDangNhapX, "")
	ph := &phienX{sid: m.sid, refreshDau: m.refresh}
	ph.capNhat(m)
	k.phien = append(k.phien, ph)
	if len(m.perms) != soQuyenUSER {
		k.t.Errorf("login@N: %d quyền, USER có %d (spec §8.1)", len(m.perms), soQuyenUSER)
	}
	k.kiemSauPhat(p, ph, m, false)
	return ph
}

// kiemPhat: response phát token (login, refresh 201): thân đúng byte
// {"success":true,"data":{"accessToken","permissions"},"msg"}, hai token trùng
// byte oracle ký lại bằng secret .env, Set-Cookie refreshToken rồi XSRF-TOKEN;
// G so Set-Cookie với lần Nest phát gần nhất theo chế độ X (hai chiều).
func (k *kichBanX) kiemPhat(p phanHoiX, msg, sid string) tokenPhat {
	k.t.Helper()
	if p.status != http.StatusCreated {
		k.t.Fatalf("%s: %d %s, muốn 201", p.nhanBuoc, p.status, p.than)
	}
	var env struct {
		Data struct {
			AccessToken string   `json:"accessToken"`
			Permissions []string `json:"permissions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(p.than, &env); err != nil {
		k.t.Fatalf("%s: thân 201 không đọc được: %v", p.nhanBuoc, err)
	}
	quyen, _ := json.Marshal(env.Data.Permissions)
	m, _ := json.Marshal(msg)
	if muon := `{"success":true,"data":{"accessToken":"` + env.Data.AccessToken + `","permissions":` + string(quyen) +
		`},"msg":` + string(m) + `}`; string(p.than) != muon {
		k.t.Errorf("%s: thân 201 khác byte dạng Nest (%d byte, muốn %d byte, thứ tự key success, data{accessToken, permissions}, msg)",
			p.nhanBuoc, len(p.than), len(muon))
	}
	r, ok1 := p.giaTriCookie("refreshToken")
	x, ok2 := p.giaTriCookie("XSRF-TOKEN")
	if !ok1 || !ok2 || len(p.setCookie()) != 2 {
		k.t.Fatalf("%s: Set-Cookie %d dòng, muốn refreshToken rồi XSRF-TOKEN", p.nhanBuoc, len(p.setCookie()))
	}
	if !mauHex64X.MatchString(x) {
		k.t.Errorf("%s: XSRF-TOKEN không phải 64 hex thường (%d ký tự)", p.nhanBuoc, len(x))
	}
	ra := tokenPhat{access: env.Data.AccessToken, refresh: r, xsrf: x, perms: env.Data.Permissions}
	ra.sid, ra.iat = k.kiemToken(p, "access", ra.access, sid)
	if s, _ := k.kiemToken(p, "refresh", ra.refresh, ra.sid); s != ra.sid {
		k.t.Errorf("%s: sid của refresh token khác access", p.nhanBuoc)
	}
	if sid != "" && ra.sid != sid {
		k.t.Errorf("%s: sid %s, muốn giữ sid %s", p.nhanBuoc, ra.sid, sid)
	}
	cc := authdiff.ChuanSetCookie(p.setCookie())
	if p.ben == "N" {
		k.cookieNest, k.dateNest = cc, p.date()
	} else if k.cookieNest != nil {
		k.daSo.setCookie++
		lech := append(authdiff.SoSetCookie(k.cookieNest, cc, true, p.date()),
			authdiff.SoSetCookie(cc, k.cookieNest, true, k.dateNest)...)
		if len(lech) > 0 {
			k.t.Errorf("%s: Set-Cookie lệch lần Nest phát gần nhất (chế độ X):\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
		}
	}
	k.phatCuoi = p.den
	return ra
}

// kiemToken: tok phải TRÙNG BYTE token ký lại bằng testauth.KyTho (oracle
// độc lập, A33) với secret .env, header {"alg":"HS256","typ":"JWT"} và
// payload dựng lại đúng thứ tự key của Nest (spec §4.1): access sub, role,
// sid, tokenType, iat, exp (exp − iat = 900); refresh sub, sid, tokenType,
// iat, exp (604800). sub = id user trong DB, role USER, iat trong giây của
// bước. sid rỗng ⇒ lấy từ payload (phải là UUID v4). Trả sid, iat.
func (k *kichBanX) kiemToken(p phanHoiX, loai, tok, sid string) (string, int64) {
	k.t.Helper()
	phan := strings.Split(tok, ".")
	if len(phan) != 3 {
		k.t.Fatalf("%s: %s token không có 3 phần", p.nhanBuoc, loai)
	}
	raw, err := base64.RawURLEncoding.DecodeString(phan[1])
	if err != nil {
		k.t.Fatalf("%s: payload %s token: %v", p.nhanBuoc, loai, err)
	}
	var pl struct {
		SID string `json:"sid"`
		Iat int64  `json:"iat"`
	}
	if err := json.Unmarshal(raw, &pl); err != nil {
		k.t.Fatalf("%s: payload %s token: %v", p.nhanBuoc, loai, err)
	}
	if sid == "" {
		sid = pl.SID
		if !mauSIDv4X.MatchString(sid) {
			k.t.Errorf("%s: sid %q không phải UUID v4", p.nhanBuoc, sid)
		}
	}
	if pl.Iat < p.tu.Unix() || pl.Iat > p.den.Unix() {
		k.t.Errorf("%s: iat %d của %s token ngoài giây của bước [%d, %d]", p.nhanBuoc, pl.Iat, loai, p.tu.Unix(), p.den.Unix())
	}
	var payload, secret string
	if loai == "access" {
		payload = fmt.Sprintf(`{"sub":%q,"role":"USER","sid":%q,"tokenType":"access","iat":%d,"exp":%d}`, k.uid, sid, pl.Iat, pl.Iat+900)
		secret = k.e.cfg.JWTSecret
	} else {
		payload = fmt.Sprintf(`{"sub":%q,"sid":%q,"tokenType":"refresh","iat":%d,"exp":%d}`, k.uid, sid, pl.Iat, pl.Iat+604800)
		secret = k.e.cfg.JWTRefreshSecret
	}
	muon, err := testauth.KyTho("HS256", secret, []byte(`{"alg":"HS256","typ":"JWT"}`), []byte(payload))
	if err != nil {
		k.t.Fatal(err)
	}
	k.daSo.token++
	if tok != muon {
		k.t.Errorf("%s: %s token khác byte oracle ký lại bằng secret .env (sha256 %s, oracle %s; payload %s)",
			p.nhanBuoc, loai, ngan(tok), ngan(muon), raw)
	}
	return sid, pl.Iat
}

// kiemSauPhat: state Redis của phiên sau một lần phát (đọc ngay sau bước) và
// audit của bước. login (giuMoc=false): createdAt = lastAuthAt = lastSeenAt;
// refresh (giuMoc=true): createdAt, lastAuthAt giữ của phiên, lastSeenAt mới.
// JSON phiên đúng byte JSON.stringify, ba mốc là ms của bước, TTL 604800 s;
// refresh_token = sha256 hex thường của cookie mới; không blocklist; điểm
// zset = lastSeenAt, zset không TTL (NB-037). G: log auth.phat_phien.
func (k *kichBanX) kiemSauPhat(p phanHoiX, ph *phienX, m tokenPhat, giuMoc bool) {
	k.t.Helper()
	ds := k.dumpPhien(ph.sid)
	var thoPhien string
	for _, d := range ds {
		if d.Key == appredis.Keys.Session(ph.sid) {
			thoPhien, _ = d.GiaTri.(string)
		}
	}
	var phien struct{ CreatedAt, LastAuthAt, LastSeenAt int64 }
	if err := json.Unmarshal([]byte(thoPhien), &phien); err != nil {
		k.t.Fatalf("%s: session:%s không đọc được (%v)", p.nhanBuoc, ph.sid, err)
	}
	if phien.LastSeenAt < p.tu.UnixMilli() || phien.LastSeenAt > p.den.UnixMilli() {
		k.t.Errorf("%s: lastSeenAt %d ngoài khoảng của bước [%d, %d]", p.nhanBuoc, phien.LastSeenAt, p.tu.UnixMilli(), p.den.UnixMilli())
	}
	tao, xacThuc := phien.LastSeenAt, phien.LastSeenAt
	if giuMoc {
		tao, xacThuc = ph.createdAt, ph.lastAuthAt
	}
	troi := time.Since(p.tu).Milliseconds()
	h := sha256.Sum256([]byte(m.refresh))
	muon := []authdiff.KhoaRedis{
		{Key: appredis.Keys.RefreshToken(ph.sid), Kieu: "string", GiaTri: hex.EncodeToString(h[:]), TTLMs: hanPhienMs - troi},
		{Key: appredis.Keys.Session(ph.sid), Kieu: "string", TTLMs: hanPhienMs - troi, GiaTri: fmt.Sprintf(
			`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`, k.uid, tao, xacThuc, phien.LastSeenAt)},
	}
	k.daSo.khoaRedis += len(muon) + 1 // + zset
	if lech := authdiff.SoDump(muon, ds, dungSaiTTLX); len(lech) > 0 {
		k.t.Errorf("%s: state phiên sau khi phát lệch:\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
	}
	ph.createdAt, ph.lastAuthAt = tao, xacThuc
	k.kiemZset(p, ph.sid, float64(phien.LastSeenAt))

	nv := fmt.Sprintf(`{"sid":%q}`, ph.sid)
	hanhDong := "user.token.refreshed"
	if !giuMoc {
		nv, hanhDong = fmt.Sprintf(`{"ip":%q}`, k.xff), "user.login.success"
	}
	k.kiemAudit(p, hanhDong, nv)
	if p.ben == "G" {
		k.kiemLogPhat(p, ph.sid)
	}
}

// kiemDangXuat: logout 201 thân đúng byte, hai dòng Set-Cookie xoá trùng bản
// Nest, state: session, refresh_token mất, sid rời zset, blocklist "1" TTL
// exp − floor(now/1000) của access đã dùng; audit user.logout.
func (k *kichBanX) kiemDangXuat(p phanHoiX, ph *phienX) {
	k.t.Helper()
	// Mốc cho choPhat: bước sau "cách logout ≥ 1,1 s" (biên NB-034 của X1).
	k.phatCuoi = p.den
	muon := `{"success":true,"msg":"` + msgDangXuatX + `"}`
	if p.status != http.StatusCreated || string(p.than) != muon {
		k.t.Fatalf("%s: %d %s, muốn 201 %s", p.nhanBuoc, p.status, p.than, muon)
	}
	k.daSo.setCookie++
	if lech := authdiff.SoSetCookie(authdiff.ChuanSetCookie(setCookieXoaNest), authdiff.ChuanSetCookie(p.setCookie()), false, time.Time{}); len(lech) > 0 {
		k.t.Errorf("%s: Set-Cookie xoá lệch bản Nest:\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
	}
	exp := ph.iat + 900
	troi := time.Since(p.tu).Milliseconds()
	k.soPhienMat(p, ph.sid, (exp-p.tu.Unix())*1000-troi)
	k.kiemAudit(p, "user.logout", fmt.Sprintf(`{"sid":%q}`, ph.sid))
}

// kiemThuHoi: revokeSession đã chạy (spec §5.4 bước 4, 5): session,
// refresh_token mất, sid rời zset, blocklist "1" EX 900; audit
// user.refresh_token.reuse_detected {sid, reason}.
func (k *kichBanX) kiemThuHoi(p phanHoiX, ph *phienX, lyDo string) {
	k.t.Helper()
	k.soPhienMat(p, ph.sid, hanBlockMs-time.Since(p.tu).Milliseconds())
	k.kiemAudit(p, "user.refresh_token.reuse_detected", fmt.Sprintf(`{"sid":%q,"reason":%q}`, ph.sid, lyDo))
}

func (k *kichBanX) soPhienMat(p phanHoiX, sid string, ttlBlock int64) {
	k.t.Helper()
	muon := []authdiff.KhoaRedis{{Key: appredis.Keys.BlocklistSID(sid), Kieu: "string", GiaTri: "1", TTLMs: ttlBlock}}
	k.daSo.khoaRedis += 4 // blocklist; session, refresh_token, thành viên zset vắng
	if lech := authdiff.SoDump(muon, k.dumpPhien(sid), dungSaiTTLX); len(lech) > 0 {
		k.t.Errorf("%s: state sau khi phiên mất lệch:\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
	}
	if err := k.e.rdb.ZScore(context.Background(), appredis.Keys.UserSessions(k.uid), sid).Err(); !errors.Is(err, goredis.Nil) {
		k.t.Errorf("%s: sid %s còn trong user_sessions (%v)", p.nhanBuoc, sid, err)
	}
}

func (k *kichBanX) kiemZset(p phanHoiX, sid string, diem float64) {
	k.t.Helper()
	ctx := context.Background()
	key := appredis.Keys.UserSessions(k.uid)
	got, err := k.e.rdb.ZScore(ctx, key, sid).Result()
	if err != nil || got != diem {
		k.t.Errorf("%s: ZSCORE %s %s = (%v, %v), muốn %v (= lastSeenAt)", p.nhanBuoc, key, sid, got, err, diem)
	}
	// go-redis trả PTTL -1 (không hạn) nguyên văn: time.Duration(-1).
	if ttl, err := k.e.rdb.PTTL(ctx, key).Result(); err != nil || ttl != -1 {
		k.t.Errorf("%s: PTTL %s = (%v, %v), muốn không TTL (NB-037)", p.nhanBuoc, key, ttl, err)
	}
}

// kiemAudit: đúng một dòng audit của correlation id của bước, mọi cột như
// Nest ghi (spec §4.5), created_at trong khoảng của bước.
func (k *kichBanX) kiemAudit(p phanHoiX, hanhDong, newValue string) {
	k.t.Helper()
	if p.ben == "G" {
		k.e.choAudit(k.t)
	}
	ds, err := authdiff.DocAudit(context.Background(), k.e.db, p.cid, 2*time.Second)
	if err != nil {
		k.t.Fatalf("%s: đọc audit: %v", p.nhanBuoc, err)
	}
	ip, ua, cid, uid := k.xff, uaX, p.cid, k.uid
	muon := []authdiff.DongAudit{{UserID: &uid, Action: hanhDong, EntityType: "User", EntityID: k.uid,
		NewValue: json.RawMessage(newValue), IPAddress: &ip, UserAgent: &ua, CorrelationID: &cid}}
	if len(ds) == 1 {
		c := ds[0].CreatedAt
		if c.Before(p.tu.Truncate(time.Millisecond)) || c.After(p.den) {
			k.t.Errorf("%s: audit created_at %s ngoài khoảng của bước [%s, %s]", p.nhanBuoc,
				c.Format(time.RFC3339Nano), p.tu.UTC().Format(time.RFC3339Nano), p.den.UTC().Format(time.RFC3339Nano))
		}
		muon[0].CreatedAt = c
	}
	k.daSo.audit += len(ds)
	if lech := authdiff.SoAudit(muon, ds); len(lech) > 0 {
		k.t.Errorf("%s: audit lệch:\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
	}
}

// kiemLogPhat: G log info auth.phat_phien với sid, userId và correlation id
// của request (runbook rollback, spec §11.6, A47).
func (k *kichBanX) kiemLogPhat(p phanHoiX, sid string) {
	k.t.Helper()
	k.daSo.logPhat++
	if !k.e.log.co(dongLogX{sid: sid, userID: k.uid, cid: p.cid}) {
		k.t.Errorf("%s: không có log auth.phat_phien (sid %s, userId %s, correlationId %s)", p.nhanBuoc, sid, k.uid, p.cid)
	}
}

// kiemVetDungPerms: vết lệnh Redis của G ở bước refresh vừa rồi. dung=true:
// SMEMBERS rỗng ⇒ MULTI; DEL; một SADD đúng thứ tự permissions trả về;
// EXPIRE 3600; EXEC (ID-029) rồi SMEMBERS lại. dung=false: chỉ SMEMBERS.
func (k *kichBanX) kiemVetDungPerms(quyen []string, dung bool) {
	k.t.Helper()
	key := appredis.Keys.Perms("USER")
	var lenh [][]string
	for _, l := range k.e.vetGo.Lay() {
		if len(l) == 1 && (l[0] == "MULTI" || l[0] == "EXEC") || len(l) > 1 && l[1] == key {
			lenh = append(lenh, l)
		}
	}
	muon := [][]string{{"SMEMBERS", key}}
	if dung {
		sadd := append([]string{"SADD", key}, quyen...)
		muon = append(muon, []string{"MULTI"}, []string{"DEL", key}, sadd, []string{"EXPIRE", key, "3600"},
			[]string{"EXEC"}, []string{"SMEMBERS", key})
	}
	if !slices.EqualFunc(lenh, muon, slices.Equal[[]string]) {
		k.t.Errorf("vết perms:USER của G %q, muốn %q", lenh, muon)
	}
}

// dumpPerms: perms:USER ngay sau khi dựng: set, giá trị theo SMEMBERS đúng
// danh sách vừa trả, TTL 3600 s, OBJECT ENCODING listpack.
func (k *kichBanX) dumpPerms(quyen []string, ai string) ([]authdiff.KhoaRedis, string) {
	k.t.Helper()
	ctx := context.Background()
	key := appredis.Keys.Perms("USER")
	tu := time.Now()
	ds, err := authdiff.DumpRedis(ctx, k.e.rdb, key)
	if err != nil {
		k.t.Fatalf("dump %s: %v", key, err)
	}
	enc, err := k.e.rdb.ObjectEncoding(ctx, key).Result()
	if err != nil {
		k.t.Fatalf("OBJECT ENCODING %s: %v", key, err)
	}
	muon := []authdiff.KhoaRedis{{Key: key, Kieu: "set", GiaTri: quyen, TTLMs: hanPermsMs - time.Since(tu).Milliseconds()}}
	k.daSo.khoaRedis++
	if lech := authdiff.SoDump(muon, ds, dungSaiTTLX); len(lech) > 0 {
		k.t.Errorf("perms:USER (%s) lệch:\n  %s", ai, strings.Join(lech, "\n  "))
	}
	if enc != "listpack" {
		k.t.Errorf("OBJECT ENCODING perms:USER (%s) = %q, muốn listpack", ai, enc)
	}
	if len(quyen) != soQuyenUSER {
		k.t.Errorf("perms:USER (%s): %d quyền, muốn %d", ai, len(quyen), soQuyenUSER)
	}
	return ds, enc
}

// delPermsUSER: lệnh GHI Redis dev duy nhất test làm bằng tay (X7, spec §10.7):
// key dựng lại được, nội dung không đổi.
func (k *kichBanX) delPermsUSER() {
	k.t.Helper()
	if err := k.e.rdb.Del(context.Background(), appredis.Keys.Perms("USER")).Err(); err != nil {
		k.t.Fatalf("DEL perms:USER: %v", err)
	}
}

// hanTuyetDoi: thời điểm key hết hạn = lúc đo + PTTL.
func (k *kichBanX) hanTuyetDoi(key string) time.Time {
	k.t.Helper()
	tu := time.Now()
	ttl, err := k.e.rdb.PTTL(context.Background(), key).Result()
	if err != nil || ttl <= 0 {
		k.t.Fatalf("PTTL %s = (%v, %v)", key, ttl, err)
	}
	return tu.Add(ttl)
}

func (k *kichBanX) dumpPhien(sid string) []authdiff.KhoaRedis {
	k.t.Helper()
	ds, err := authdiff.DumpRedis(context.Background(), k.e.rdb, appredis.Keys.Session(sid),
		appredis.Keys.RefreshToken(sid), appredis.Keys.BlocklistSID(sid))
	if err != nil {
		k.t.Fatalf("dump phiên %s: %v", sid, err)
	}
	return ds
}

func (k *kichBanX) zcard() int64 {
	k.t.Helper()
	n, err := k.e.rdb.ZCard(context.Background(), appredis.Keys.UserSessions(k.uid)).Result()
	if err != nil {
		k.hong("ZCARD user_sessions:%s: %v", k.uid, err)
		return -1
	}
	return n
}

// sidTrongZset: ZRANGE user_sessions:<uid> 0 -1 (lệnh đọc).
func (k *kichBanX) sidTrongZset() []string {
	k.t.Helper()
	ds, err := k.e.rdb.ZRange(context.Background(), appredis.Keys.UserSessions(k.uid), 0, -1).Result()
	if err != nil {
		k.hong("ZRANGE user_sessions:%s: %v", k.uid, err)
	}
	return ds
}

// conPhien: session, refresh_token hay thành viên zset của sid còn. Lỗi Redis
// lúc dọn ⇒ coi như còn (đi tiếp đường thu hồi).
func (k *kichBanX) conPhien(sid string) bool {
	k.t.Helper()
	ctx := context.Background()
	n, err := k.e.rdb.Exists(ctx, appredis.Keys.Session(sid), appredis.Keys.RefreshToken(sid)).Result()
	if err != nil {
		k.hong("EXISTS phiên %s: %v", sid, err)
		return true
	}
	err = k.e.rdb.ZScore(ctx, appredis.Keys.UserSessions(k.uid), sid).Err()
	return n > 0 || err == nil
}

// donPhien: phiên còn thì logout@G bằng token mới nhất; vẫn còn thì dùng lại
// refresh token đã tiêu để kích thu hồi (xoay một lần trước nếu R0 chưa cũ).
func (k *kichBanX) donPhien(ph *phienX) {
	k.t.Helper()
	if !k.conPhien(ph.sid) {
		return
	}
	if p := k.logout("G", ph.access, ph.xsrf); p.status == http.StatusCreated && !k.conPhien(ph.sid) {
		return
	}
	cu := ph.refreshDau
	if cu == ph.refresh {
		k.choPhat()
		if p := k.refresh("G", ph.refresh); p.status == http.StatusCreated {
			if r, ok := p.giaTriCookie("refreshToken"); ok {
				ph.refresh = r
			}
			k.phatCuoi = p.den
		}
	}
	k.refresh("G", cu)
}

// don (t.Cleanup): dọn mọi phiên kịch bản đã tạo rồi kiểm sạch.
//
// Nguồn thật của "phiên kịch bản đã tạo" là zset user_sessions:<uid> trên
// Redis dev, không phải k.phien: kichBan đòi ZCARD = 0 rồi mới đăng ký don,
// và tài khoản X chỉ ma trận X dùng, nên mọi sid có trong zset lúc dọn đều do
// chính kịch bản tạo. k.phien chỉ có phiên đã qua hết kiemPhat; login@N trả
// 201 (Nest đã ghi phiên) mà kiemPhat Fatal (thân không parse được, Set-Cookie
// sai, token hỏng) thì phiên đó không có trong k.phien. Thứ tự:
//  1. gom sid: k.phien cộng mọi sid của zset (ZRANGE) — đọc TRƯỚC đường dọn
//     bằng token, để Nest/mạng hỏng ở (2) không làm mất đường dự phòng (3);
//  2. phiên có token (k.phien): donPhien — logout@G, không được thì dùng lại
//     refresh token cũ để kích thu hồi (đường API thật);
//  3. sid ở (1) mà vẫn còn session/refresh_token/thành viên zset:
//     authn.BoPhien.ThuHoi — đúng chuỗi revokeSession của Nest (DEL session
//     refresh_token, ZREM, SET blocklist "1" EX 900), cùng chuỗi `kiemphien
//     -thu-hoi` của runbook;
//  4. kiểm ZCARD = 0 và không còn session:/refresh_token: của mọi sid ở (1).
//
// Lỗi mạng hay Redis trong đường dọn là Errorf (k.dangDon ⇒ hong), không
// Fatalf: một lỗi không bỏ dở việc thu hồi phiên còn lại.
func (k *kichBanX) don() {
	k.dangDon = true
	var dsSid []string
	for _, ph := range k.phien {
		if ph.sid != "" && !slices.Contains(dsSid, ph.sid) {
			dsSid = append(dsSid, ph.sid)
		}
	}
	for _, sid := range k.sidTrongZset() {
		if !slices.Contains(dsSid, sid) {
			dsSid = append(dsSid, sid)
		}
	}
	for _, ph := range k.phien {
		k.donPhien(ph)
	}
	bo := authn.NewBoPhien(k.e.rdb, k.e.cfg, nil, nil)
	for _, sid := range dsSid {
		if !k.conPhien(sid) {
			continue
		}
		k.t.Logf("dọn %s: sid %s còn sau đường dọn bằng token (hay không có token) — thu hồi bằng authn.BoPhien.ThuHoi", k.ma, sid)
		if err := bo.ThuHoi(context.Background(), sid, k.uid); err != nil {
			k.t.Errorf("dọn %s: ThuHoi sid %s: %v", k.ma, sid, err)
		}
	}
	k.e.choAudit(k.t)
	if n := k.zcard(); n != 0 {
		k.t.Errorf("dọn %s: ZCARD user_sessions:%s = %d, muốn 0", k.ma, k.uid, n)
	}
	for _, sid := range dsSid {
		n, err := k.e.rdb.Exists(context.Background(), appredis.Keys.Session(sid), appredis.Keys.RefreshToken(sid)).Result()
		if err != nil || n != 0 {
			k.t.Errorf("dọn %s: còn session:/refresh_token: của sid %s (EXISTS = %d, %v)", k.ma, sid, n, err)
		}
	}
	if k.t.Failed() {
		for _, d := range k.e.log.canhBao() {
			k.t.Logf("log Go: %s", d)
		}
	}
}

func (k *kichBanX) xong() {
	k.t.Helper()
	d := k.daSo
	k.t.Logf("%s: %d bước — %s; đã so %d token (trùng byte oracle), %d lần Set-Cookie, %d key Redis, %d dòng audit, %d log auth.phat_phien",
		k.ma, len(k.nhan), strings.Join(k.nhan, ", "), d.token, d.setCookie, d.khoaRedis, d.audit, d.logPhat)
}

// ── Log ─────────────────────────────────────────────────────────────────────

type dongLogX struct{ sid, userID, cid string }

// ghiLogX: slog.Handler của G — giữ các bản ghi auth.phat_phien (sid, userId
// và correlation id lấy từ ctx như handler của platform/log) và mọi bản ghi
// từ WARN trở lên (in khi kịch bản đỏ).
type ghiLogX struct {
	mu   sync.Mutex
	phat []dongLogX
	canh []string
}

func (g *ghiLogX) Enabled(context.Context, slog.Level) bool { return true }

func (g *ghiLogX) Handle(ctx context.Context, r slog.Record) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Level >= slog.LevelWarn {
		var b strings.Builder
		r.Attrs(func(a slog.Attr) bool { fmt.Fprintf(&b, " %s=%v", a.Key, a.Value); return true })
		g.canh = append(g.canh, r.Level.String()+" "+r.Message+b.String())
	}
	if r.Message == "auth.phat_phien" {
		d := dongLogX{cid: middleware.CorrelationIDFrom(ctx)}
		r.Attrs(func(a slog.Attr) bool {
			switch a.Key {
			case "sid":
				d.sid = a.Value.String()
			case "userId":
				d.userID = a.Value.String()
			}
			return true
		})
		g.phat = append(g.phat, d)
	}
	return nil
}

func (g *ghiLogX) WithAttrs([]slog.Attr) slog.Handler { return g }
func (g *ghiLogX) WithGroup(string) slog.Handler      { return g }

func (g *ghiLogX) co(d dongLogX) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Contains(g.phat, d)
}

func (g *ghiLogX) canhBao() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.canh)
}

// ── Tiện ích ────────────────────────────────────────────────────────────────

// ngan: 12 hex đầu của sha256 — in token trong thông báo lỗi mà không lộ nó.
func ngan(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

func ngauNhien(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func soNgauNhien(t *testing.T, tran int64) int64 {
	t.Helper()
	n, err := rand.Int(rand.Reader, big.NewInt(tran))
	if err != nil {
		t.Fatal(err)
	}
	return n.Int64()
}

// cmd/api/auth_xuyen_backend_test.go
//
// Ma trận xuyên backend V4 (spec SP2 §10.5, §10.6 cổng QĐ7, §12.5.6; A7, A45;
// hợp đồng 2a §2 "Task 13", hợp đồng 2b §2 "Task 12"): X1…X8. Lát 2a có X1,
// X3, X4, X6, X7 (login còn ở Nest); lát 2b thêm X2, X5, X8 (cần login ở Go),
// phần thêm của X4 (login@G rồi refresh@N cùng giây) và của X7 (login dựng
// lại perms:USER), mỗi phần thêm nằm trong thân subtest của mã đó.
//   - N: NestJS SỐNG ở NEST_UPSTREAM (:8100);
//   - G: buildRouter THẬT trong tiến trình (httptest), dùng .env: Postgres và
//     Redis dev (cùng DB index với Nest), secret dev, BCRYPT_ROUNDS, đồng hồ
//     thật; hash dummy của login sinh bằng auth.SinhDummy (cost 12) một lần
//     mỗi tiến trình, như run().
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
// Tài khoản (hợp đồng 2b §0 "Tài khoản", chốt ở hợp đồng): X1→user_049981,
// X2→049986, X3→049982, X4→049983 (phần 2b: 049989), X5→049987 (login
// N,G,N,G,N,G) và 049988 (G,N,G,N,G,N), X6→049984, X7→049985, X8→tài khoản
// đầu tiên của 049971…049980 chưa có login_attempts:email (xoay vòng: mỗi
// lượt khoá một tài khoản 15 phút); mật khẩu SEED_USER_PASSWORD, vắng thì
// SMOKE_USER_PASSWORD (không bao giờ tài khoản SMOKE); mật khẩu sai của X8 là
// SaiMatKhau1 (hợp đồng 2b §0).
//
// XFF 10.120.9.<n> (spec §12.5.6 "XFF mỗi lần login"): MỖI request login, ở N
// hay G, đúng hay sai, lấy XFF mới bằng capXFF ngay trước khi gửi (X4 lấy
// trước choDauGiay) — một n chưa có key rate limit/TokenBucket/login_attempts
// trên Redis dev; GET, refresh, logout dùng XFF của lần login gần nhất. Ghi
// trên dev chỉ qua request API thật (Nest; Go trong tiến trình: phiên,
// login_attempts, audit user.login.*) và DEL perms:USER của X7 (§10.7). Đọc
// DB dev bằng pool riêng default_transaction_read_only + statement_timeout.
//
// t.Cleanup của mỗi kịch bản: phiên nào còn thì logout ở Go (không được thì
// dùng lại refresh token cũ để kích thu hồi); sid còn trong zset
// user_sessions:<uid> mà không dọn được bằng token (kể cả phiên login@N đã tạo
// nhưng test Fatal trước khi ghi nhận) thì thu hồi bằng authn.BoPhien.ThuHoi;
// rồi kiểm ZCARD user_sessions:<uid> = 0 và không còn session:/refresh_token:
// của sid đã tạo.
//
// Chốt anonymize (lát 2c, spec §13.4.5): harness cầm secret dev nên ký được
// token ADMIN, mà anonymize KHÔNG BAO GIỜ chạy trên DB dev (QĐ2, A32). Mọi
// request tới N hay G đi qua kiemPathKhongAnonymize trước khi gửi: path tới
// :userId/anonymize ⇒ t.Fatal, không gửi. Không thêm mã X cho anonymize.
//
// Bật bằng RUN_CROSS_BACKEND=1 (CI không bật: cần Nest sống). Cổng QĐ7: chạy
// 3 lần liên tiếp `go test ./cmd/api -run 'TestAuthXuyenBackend/X[1-8]$'
// -count=3 -v` — đạt khi có đúng 24 dòng `--- PASS: TestAuthXuyenBackend/X<n>`
// — dán output vào PR lát và PR cắt. Không chạy song song (§14).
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
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/iam/auth"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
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

// taiKhoanX: tài khoản dev chính của mỗi X (hợp đồng 2b §0, spec §10.7 dải
// 049981…049990). X5, phần thêm của X4 và X8 dùng các hằng dưới.
var taiKhoanX = map[string]string{
	"X1": "user_049981@flashsale.com",
	"X2": "user_049986@flashsale.com",
	"X3": "user_049982@flashsale.com",
	"X4": "user_049983@flashsale.com",
	"X6": "user_049984@flashsale.com",
	"X7": "user_049985@flashsale.com",
}

const (
	taiKhoanX4Go = "user_049989@flashsale.com" // phần thêm của X4: login@G rồi refresh@N
	taiKhoanX5NG = "user_049987@flashsale.com" // X5: login N,G,N,G,N,G
	taiKhoanX5GN = "user_049988@flashsale.com" // X5: login G,N,G,N,G,N
	// X8 xoay vòng trong dải user_049971…049980 (spec §10.7): mỗi lượt để lại
	// login_attempts:email = 5 (khoá 15 phút) trên tài khoản đã chọn.
	soDauX8, soCuoiX8 = 49971, 49980
	// matKhauSaiX: mật khẩu sai cố định (hợp đồng 2b §0): công khai, qua
	// Matches của LoginDto, không thể là mật khẩu tài khoản dev.
	matKhauSaiX = "SaiMatKhau1"
)

const (
	pathLoginX   = "/api/v1/auth/login"
	pathRefreshX = "/api/v1/auth/refresh"
	pathLogoutX  = "/api/v1/auth/logout"
	// pathGetGoX: sản phẩm seed SP1 (golden products-detail-seed-du-bien-the).
	pathGetGoX   = "/api/v1/products/5b1b0000-0000-7000-8000-000000000205"
	pathGetNestX = "/api/v1/notifications/unread-count"
	// pathSongNestX: kiểm Nest sống trước khi chạy (moTruongX).
	pathSongNestX = "/api/v1/health/live"
	uaX           = "flash-sale-golang ma-tran-x"
	// cachPhatX: hai lượt phát cách nhau ít nhất chừng này ⇒ iat khác giây.
	cachPhatX   = 1100 * time.Millisecond
	dungSaiTTLX = 3 * time.Second
	// soQuyenUSER: số quyền của USER sau khi dựng perms:USER (spec §8.1; 23 từ
	// Nest 48d6b38: thêm order:update, NB-048).
	soQuyenUSER = 23
	hanPhienMs  = 604800000
	hanBlockMs  = 900000
	hanPermsMs  = 3600000
	// hanDemEmailX, hanDemIPX: EXPIRE của login_attempts lúc INCR = 1
	// (auth.service.ts:130-137, spec §6.2).
	hanDemEmailX = 900 * time.Second
	hanDemIPX    = 3600 * time.Second

	msgDangNhapX   = "Đăng nhập thành công"
	msgLamMoiX     = "Làm mới token thành công"
	msgDangXuatX   = "Đăng xuất thành công"
	msgPhienX      = "Phiên đăng nhập đã bị thu hồi"
	msgRefreshSai  = "Refresh token không hợp lệ"
	msgSaiMatKhauX = "Email hoặc mật khẩu không chính xác"
	msgKhoaEmailX  = "Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút."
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
	t.Run("X2", e.x2)
	t.Run("X3", e.x3)
	t.Run("X4", e.x4)
	t.Run("X5", e.x5)
	t.Run("X6", e.x6)
	t.Run("X7", e.x7)
	t.Run("X8", e.x8)
}

// X1: login@N → GET@G (A0) → refresh@G (R0) → GET@N (A1) → GET@G (A0 cũ) →
// logout@G (A1, XSRF của refresh@G) → GET@N (A1) → refresh@N (R1). Kỳ vọng
// 201, 200, 201 (cùng sid, giữ createdAt/lastAuthAt, TTL 604800,
// refresh_token = sha256(R1), audit user.token.refreshed), 200, 200, 201,
// 401 Phiên…, 401 Phiên… + audit missing_session; blocklist bị ghi đè về 900
// (NB-034).
func (e *moiTruongX) x1(t *testing.T) { e.vongX1(t, "X1", "N", "G") }

// X2 (lát 2b, spec §12.5.6): đảo vai N↔G của X1 — login@G → GET@N (A0) →
// refresh@N (R0) → GET@G (A1) → GET@N (A0 cũ) → logout@N (A1, XSRF của
// refresh@N) → GET@G (A1) → refresh@G (R1). Kỳ vọng như X1; phiên, token và
// audit user.login.success (ip_address = XFF) do Go ghi (kiemSauPhat).
func (e *moiTruongX) x2(t *testing.T) { e.vongX1(t, "X2", "G", "N") }

// vongX1: thân chung của X1 (a = N, b = G) và X2 (a = G, b = N): login@a, rồi
// các bước của bảng §10.5 xen kẽ hai bên.
func (e *moiTruongX) vongX1(t *testing.T, ma, a, b string) {
	k := e.kichBan(t, ma)
	ph := k.dangNhap(a)
	k.kiemGet(k.get(b, ph.access), "GET@"+b+" A0")
	a0 := ph.access

	k.choPhat()
	p := k.refresh(b, ph.refresh)
	moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
	k.kiemSauPhat(p, ph, moi, true)
	ph.capNhat(moi)

	k.kiemGet(k.get(a, ph.access), "GET@"+a+" A1")
	k.kiemGet(k.get(b, a0), "GET@"+b+" A0 cũ")

	p = k.logout(b, ph.access, ph.xsrf)
	k.kiemDangXuat(p, ph)
	hanSauDangXuat := k.hanTuyetDoi(appredis.Keys.BlocklistSID(ph.sid))

	k.kiemLoi(k.get(a, ph.access), http.StatusUnauthorized, msgPhienX, "GET@"+a+" A1 sau logout")
	// Cách RESPONSE logout ≥ 1,1 s (kiemDangXuat đặt k.phatCuoi = mốc đó): hạn
	// blocklist sau logout = exp(A1) + phần lẻ giây của lúc logout ≤
	// floor(logout) + 900 + 1, hạn sau refresh@a = lúc refresh + 900 ≥
	// logout + 1,1 + 900 ⇒ cách ≥ 1,1 s > ngưỡng 1 s dưới đây. Đo từ lần phát
	// (refresh@b) thì phần lẻ giây của logout ăn mất tới gần 1 s.
	k.choPhat()
	p = k.refresh(a, ph.refresh)
	k.kiemLoi(p, http.StatusUnauthorized, msgPhienX, "refresh@"+a+" R1 sau logout")
	k.kiemThuHoi(p, ph, "missing_session")
	if hanMoi := k.hanTuyetDoi(appredis.Keys.BlocklistSID(ph.sid)); hanMoi.Sub(hanSauDangXuat) < time.Second {
		t.Errorf("NB-034: hạn blocklist sau refresh@%s %s không muộn hơn hạn sau logout@%s %s ≥ 1 s — refresh sau logout phải ghi đè TTL về 900",
			a, hanMoi.Format(time.RFC3339Nano), b, hanSauDangXuat.Format(time.RFC3339Nano))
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
		ph := k.dangNhap("N")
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
// Phần thêm của lát 2b (spec §12.5.6), cùng subtest, tài khoản user_049989:
// login@G rồi refresh@N cùng giây — NB-032 phần login.
func (e *moiTruongX) x4(t *testing.T) {
	e.vongX4(e.kichBan(t, "X4"), "N", "G")
	e.vongX4(e.kichBanTK(t, "X4-go", taiKhoanX4Go), "G", "N")
}

// vongX4: login@a rồi refresh@b trong cùng giây iat, tối đa 5 lần thử. XFF
// mới của mỗi lần login lấy TRƯỚC choDauGiay: EXISTS của capXFF không lấn vào
// giây iat.
func (e *moiTruongX) vongX4(k *kichBanX, a, b string) {
	t := k.t
	for lan := 1; ; lan++ {
		if lan > 5 {
			t.Fatalf("%s: 5 lần login@%s rồi refresh@%s mà không lần nào cùng giây iat", k.ma, a, b)
		}
		k.doiXFF()
		choDauGiay()
		ph, _ := k.dangNhapCungXFF(a)
		p := k.refresh(b, ph.refresh)
		moi := k.kiemPhat(p, msgLamMoiX, ph.sid)
		if moi.iat != ph.iat {
			t.Logf("%s: lần %d refresh@%s sang giây kế (iat %d → %d), thử lại", k.ma, lan, b, ph.iat, moi.iat)
			k.donPhien(ph)
			continue
		}
		if moi.access != ph.access || moi.refresh != ph.refresh {
			t.Errorf("NB-032: cùng giây iat mà token refresh@%s phát khác byte token login@%s phát (access %s/%s, refresh %s/%s)",
				b, a, ngan(ph.access), ngan(moi.access), ngan(ph.refresh), ngan(moi.refresh))
		}
		if moi.xsrf == ph.xsrf {
			t.Errorf("XSRF-TOKEN của refresh@%s trùng của login@%s — mỗi lần phát phải sinh mới", b, a)
		}
		k.kiemSauPhat(p, ph, moi, true) // refresh_token = sha256(R1) = sha256(R0)
		ph.capNhat(moi)
		break
	}
	k.xong()
}

// X5 (lát 2b, spec §12.5.6): sáu login cùng tài khoản, cách nhau ≥ 1,1 s, xen
// kẽ hai bên — user_049987 N,G,N,G,N,G rồi user_049988 G,N,G,N,G,N. Login thứ
// 6 vượt 5 phiên ⇒ backend của lượt đó đuổi phiên score nhỏ nhất (phiên của
// login đầu): ZREM, DEL session refresh_token, SET blocklist "1" EX 900
// (generateTokens, auth.service.ts; authn.BoPhien.PhatHanh); ZCARD = 5; access
// của phiên bị đuổi ⇒ 401 Phiên… ở cả N và G.
func (e *moiTruongX) x5(t *testing.T) {
	e.vongX5(e.kichBanTK(t, "X5-ng", taiKhoanX5NG), []string{"N", "G", "N", "G", "N", "G"})
	e.vongX5(e.kichBanTK(t, "X5-gn", taiKhoanX5GN), []string{"G", "N", "G", "N", "G", "N"})
}

func (e *moiTruongX) vongX5(k *kichBanX, thuTu []string) {
	t := k.t
	var ds []*phienX
	var p phanHoiX
	for i, ben := range thuTu {
		k.choPhat()
		if i == len(thuTu)-1 {
			e.vetGo.Xoa() // vết của G chỉ còn lệnh của login thứ 6
		}
		k.doiXFF()
		var ph *phienX
		ph, p = k.dangNhapCungXFF(ben)
		ds = append(ds, ph)
	}
	cu := ds[0]
	k.soPhienMat(p, cu.sid, hanBlockMs-time.Since(p.tu).Milliseconds())
	var muon []string
	for _, ph := range ds[1:] {
		muon = append(muon, ph.sid)
	}
	if con := k.sidTrongZset(); !slices.Equal(con, muon) {
		t.Errorf("%s: user_sessions sau login thứ 6 = %q, muốn đúng 5 phiên của login 2…6 theo thứ tự %q", k.ma, con, muon)
	}
	k.kiemVetDuoi(thuTu[len(thuTu)-1], cu.sid)
	k.kiemLoi(k.get("N", cu.access), http.StatusUnauthorized, msgPhienX, "GET@N access của phiên bị đuổi")
	k.kiemLoi(k.get("G", cu.access), http.StatusUnauthorized, msgPhienX, "GET@G access của phiên bị đuổi")
	k.xong()
}

// X6: XSRF do N phát (login@N) ⇒ logout@G; XSRF do G phát (refresh@G) ⇒
// logout@N. 201 cả hai (CSRF double-submit không có state server); hai dòng
// Set-Cookie xoá của hai backend trùng nhau và trùng bản Nest đã chụp.
func (e *moiTruongX) x6(t *testing.T) {
	k := e.kichBan(t, "X6")
	ph := k.dangNhap("N")
	p := k.logout("G", ph.access, ph.xsrf)
	k.kiemDangXuat(p, ph)
	xoaGo := p

	k.choPhat()
	ph = k.dangNhap("N")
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
// (23 phần tử, spec §8.1); TYPE, OBJECT ENCODING, TTL như nhau. DEL
// perms:USER là lệnh ghi Redis dev duy nhất test được làm bằng tay (§10.7).
// Phần thêm của lát 2b (spec §12.5.6), cùng subtest: DEL perms:USER →
// login@G (Go dựng lại) → login@N; rồi DEL perms:USER → login@N (Nest dựng
// lại) → login@G — cùng kỳ vọng. Ba phiên của phần 2a được logout@G trước
// phần thêm: 3 + 4 login vượt 5 phiên thì login thứ 6 đuổi phiên (X5 khoá
// việc đó), không thuộc kịch bản X7.
func (e *moiTruongX) x7(t *testing.T) {
	k := e.kichBan(t, "X7")
	ph := k.dangNhap("N")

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
	ph2 := k.dangNhap("N")
	if !slices.Equal(ph2.perms, quyenGo) {
		t.Errorf("login@N đọc perms:USER do Go dựng: %d quyền, khác thứ tự/nội dung %d quyền Go trả:\n  Nest %q\n  Go   %q",
			len(ph2.perms), len(quyenGo), ph2.perms, quyenGo)
	}

	k.delPermsUSER()
	k.choPhat()
	ph3 := k.dangNhap("N")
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

	// Phần thêm của lát 2b: login dựng lại perms:USER.
	for _, cu := range []*phienX{ph, ph2, ph3} {
		k.kiemDangXuat(k.logout("G", cu.access, cu.xsrf), cu)
	}
	k.choPhat()
	k.delPermsUSER()
	e.vetGo.Xoa()
	ph4 := k.dangNhap("G")
	k.kiemVetDungPerms(ph4.perms, true)
	dumpGo, encGo = k.dumpPerms(ph4.perms, "Go dựng lại ở login@G")
	if !slices.Equal(ph4.perms, quyenGo) {
		t.Errorf("login@G dựng lại perms:USER %q, refresh@G dựng lại %q", ph4.perms, quyenGo)
	}

	k.choPhat()
	ph5 := k.dangNhap("N")
	if !slices.Equal(ph5.perms, ph4.perms) {
		t.Errorf("login@N đọc perms:USER do login@G dựng: %q, Go trả %q", ph5.perms, ph4.perms)
	}

	k.delPermsUSER()
	k.choPhat()
	ph6 := k.dangNhap("N")
	dumpNest, encNest = k.dumpPerms(ph6.perms, "Nest dựng lại ở login@N")
	k.daSo.khoaRedis++
	if lech := authdiff.SoDump(dumpNest, dumpGo, dungSaiTTLX); len(lech) > 0 {
		t.Errorf("perms:USER do login@N dựng và do login@G dựng lệch (TYPE, thứ tự SMEMBERS, TTL):\n  %s", strings.Join(lech, "\n  "))
	}
	if encNest != encGo {
		t.Errorf("OBJECT ENCODING perms:USER: login@N dựng %q, login@G dựng %q", encNest, encGo)
	}
	if !slices.Equal(ph6.perms, ph4.perms) {
		t.Errorf("thứ tự permissions: login@N dựng lại %q, login@G dựng lại %q", ph6.perms, ph4.perms)
	}

	k.choPhat()
	e.vetGo.Xoa()
	ph7 := k.dangNhap("G")
	k.kiemVetDungPerms(ph7.perms, false)
	if !slices.Equal(ph7.perms, ph6.perms) {
		t.Errorf("login@G đọc perms:USER do login@N dựng: %q, Nest trả %q", ph7.perms, ph6.perms)
	}
	k.xong()
}

// X8 (lát 2b, spec §12.5.6): tài khoản đầu tiên của dải user_049971…049980
// chưa có login_attempts:email. sai@N, sai@G, sai@N, sai@G, sai@N — lượt 5 vẫn
// 401 Email hoặc mật khẩu… (khoá xét TRƯỚC khi đếm lượt đó) — rồi đúng mật
// khẩu@G ⇒ 401 Tài khoản bị tạm khóa…: khoá thắng mật khẩu đúng (không DEL,
// không INCR, không audit). Thứ tự bcrypt rồi mới xét khoá khoá ở
// TestDangNhap_DummyLuonChay (iam/auth), không ở đây: lượt sống chỉ thấy
// status, thân và state. Sau mỗi lượt sai: login_attempts:email = số
// lượt, TTL tính từ lần sai đầu (EXPIRE 900 chỉ khi INCR = 1, INCR sau không
// gia hạn: các lượt cách nhau ≥ 1,1 s để việc gia hạn lộ ra); key ip của XFF
// lượt đó = 1, TTL 3600; đúng một dòng audit user.login.failed (user_id NULL,
// entity_id = email, {"ip", "reason": "wrong_password"}). Không phiên nào:
// ZCARD = 0, Cleanup không logout; khoá 15 phút để nguyên (không ghi Redis dev
// ngoài API).
func (e *moiTruongX) x8(t *testing.T) {
	email, err := chonTaiKhoanX8(context.Background(), e.rdb, time.Now())
	if err != nil {
		t.Fatalf("X8: %v", err)
	}
	k := e.kichBanTK(t, "X8", email)
	khoaEmail := appredis.Keys.LoginAttemptsEmail(email)
	var dau phanHoiX
	for i, ben := range []string{"N", "G", "N", "G", "N"} {
		k.choPhat()
		k.doiXFF()
		p := k.goiLogin(ben, matKhauSaiX)
		k.phatCuoi = p.den
		if i == 0 {
			dau = p
		}
		k.kiemLoi(p, http.StatusUnauthorized, msgSaiMatKhauX, fmt.Sprintf("sai@%s lượt %d", ben, i+1))
		k.kiemDem(khoaEmail, i+1, hanDemEmailX, dau)
		k.kiemDem(appredis.Keys.LoginAttemptsIP(k.xff), 1, hanDemIPX, p)
		k.soAudit(p, authdiff.DongAudit{Action: "user.login.failed", EntityType: "User", EntityID: email,
			NewValue: json.RawMessage(fmt.Sprintf(`{"ip":%q,"reason":"wrong_password"}`, k.xff))})
	}

	k.choPhat()
	k.doiXFF()
	p := k.goiLogin("G", k.e.matKhau)
	if p.status == http.StatusCreated {
		// Go cho qua tài khoản đã khoá: ghi nhận phiên để Cleanup logout qua API.
		m := k.kiemPhat(p, msgDangNhapX, "")
		ph := &phienX{sid: m.sid, refreshDau: m.refresh}
		ph.capNhat(m)
		k.phien = append(k.phien, ph)
	}
	k.kiemLoi(p, http.StatusUnauthorized, msgKhoaEmailX, "đúng mật khẩu@G sau 5 lần sai")
	k.kiemDem(khoaEmail, 5, hanDemEmailX, dau)
	if n, err := k.e.rdb.Exists(context.Background(), appredis.Keys.LoginAttemptsIP(k.xff)).Result(); err != nil || n != 0 {
		t.Errorf("login bị khoá vẫn đếm IP: EXISTS %s = (%d, %v), muốn 0", appredis.Keys.LoginAttemptsIP(k.xff), n, err)
	}
	k.kiemKhongAudit(p)
	if n := k.zcard(); n != 0 {
		t.Errorf("X8: ZCARD user_sessions:%s = %d, muốn 0 (không login nào thành công)", k.uid, n)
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
	nXFF        int    // n của XFF 10.120.9.<n> cấp gần nhất (capXFF)
	// loginHong: một login đúng mật khẩu không ra 201 — các kịch bản sau dừng
	// để không cộng thêm login_attempts (5 lần sai khoá email 15 phút).
	loginHong bool
}

// moTruongX dựng N, G và các client đọc. Skip khi tắt công tắc hay -short.
func moTruongX(t *testing.T) *moiTruongX {
	t.Helper()
	if os.Getenv(batXuyenBackend) != "1" {
		t.Skipf("KHÔNG CHẠY — ma trận xuyên backend X (spec SP2 §10.5, §12.5.6) chỉ chạy khi %s=1: cần NestJS sống ở "+
			"NEST_UPSTREAM và .env dev (secret khớp Nest, Postgres, Redis). CHƯA KIỂM: token, phiên, CSRF, perms, "+
			"login_attempts dùng chung giữa Nest và Go — cổng QĐ7 của PR cắt route auth cần output của lượt chạy này.",
			batXuyenBackend)
	}
	if testing.Short() {
		t.Skip("bỏ qua ma trận X ở chế độ -short")
	}
	nest := strings.TrimRight(os.Getenv("NEST_UPSTREAM"), "/")
	if nest == "" {
		t.Fatalf("%s=1 nhưng NEST_UPSTREAM chưa set — chạy: set -a && . ./.env && set +a", batXuyenBackend)
	}
	if err := kiemNestUpstreamX(nest); err != nil {
		t.Fatal(err)
	}
	matKhau := os.Getenv("SEED_USER_PASSWORD")
	if matKhau == "" {
		matKhau = os.Getenv("SMOKE_USER_PASSWORD")
	}
	if matKhau == "" {
		t.Fatalf("%s=1 nhưng thiếu SEED_USER_PASSWORD (và SMOKE_USER_PASSWORD) — mật khẩu user seed nằm ở .env", batXuyenBackend)
	}
	if matKhau == matKhauSaiX {
		t.Fatalf("mật khẩu tài khoản dev trùng mật khẩu sai cố định của X8 — X8 không kiểm được gì")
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

	if err := kiemPathKhongAnonymize(http.MethodGet, pathSongNestX); err != nil {
		t.Fatal(err)
	}
	if resp, err := e.hc.Get(nest + pathSongNestX); err != nil {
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
	d.DummyBcrypt = dummyX(t)
	d.Logger = slog.New(e.log)
	d.ChoPha2 = func(_ string, f func(context.Context) error) { e.cho = append(e.cho, f) }
	t.Cleanup(func() { e.choAudit(t) }) // chạy trước pool.Close
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	e.goURL = srv.URL
	return e
}

var (
	onceDummyX   sync.Once
	giaTriDummyX string
	loiDummyX    error
)

// dummyX: hash dummy của G sinh như run() — auth.SinhDummy, bcrypt cost 12
// (spec SP2 §12.1 M7, NB-040) — một lần mỗi tiến trình (-count=3 dựng G ba
// lần). Không in, không ghi ra đâu.
func dummyX(t *testing.T) string {
	t.Helper()
	onceDummyX.Do(func() { giaTriDummyX, loiDummyX = auth.SinhDummy() })
	if loiDummyX != nil {
		t.Fatalf("auth.SinhDummy: %v", loiDummyX)
	}
	return giaTriDummyX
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
// Gọi trước MỖI request login (spec §12.5.6): mỗi XFF nhận một login (RateLimit
// 1/5, TokenBucket còn ≥ 4 token), ≤ 2 refresh và login_attempts:ip ≤ 1.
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
	// cookieBen: Set-Cookie (đã chuẩn hoá) và Date của lần phát gần nhất ở mỗi
	// bên: tham chiếu chế độ X cho Set-Cookie của lần phát kế ở bên kia.
	cookieBen map[string]cookiePhatX
	daSo      daSoX
}

type cookiePhatX struct {
	cc   []authdiff.CookieChuan
	date time.Time
}

// daSoX đếm thứ kịch bản đã so (in khi xong).
type daSoX struct{ token, setCookie, khoaRedis, audit, logPhat int }

// phienX: một phiên do một lần login tạo; token mới nhất của phiên.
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

// kichBan: kịch bản trên tài khoản chính của mã X (taiKhoanX).
func (e *moiTruongX) kichBan(t *testing.T, ma string) *kichBanX {
	t.Helper()
	return e.kichBanTK(t, ma, taiKhoanX[ma])
}

// kichBanTK: kịch bản trên tài khoản email; ma vào X-Correlation-ID nên mỗi
// kịch bản của một lượt có ma riêng (X4 và X4-go, X5-ng và X5-gn). Chưa cấp
// XFF: lần login đầu cấp.
func (e *moiTruongX) kichBanTK(t *testing.T, ma, email string) *kichBanX {
	t.Helper()
	if e.loginHong {
		t.Fatal("login đúng mật khẩu đã hỏng ở kịch bản trước — dừng để không cộng thêm login_attempts (khoá email sau 5 lần sai)")
	}
	k := &kichBanX{t: t, e: e, ma: ma, email: email, cookieBen: map[string]cookiePhatX{}}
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
	t.Cleanup(k.don)
	return k
}

// doiXFF: XFF mới cho request login sắp gửi; các bước sau dùng tiếp nó.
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
// bước. Chốt anonymize chạy trước mọi thứ: path tới :userId/anonymize ⇒
// t.Fatal, không gửi (cả trong đường dọn).
func (k *kichBanX) goi(ben, nhan, method, path string, hdr http.Header, than []byte) phanHoiX {
	k.t.Helper()
	if err := kiemPathKhongAnonymize(method, path); err != nil {
		k.t.Fatal(err)
	}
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
	// Path thật sau khi ghép gốc (T11-m1): gốc mang path thì path gửi khác path
	// vừa qua chốt.
	if err := kiemPathKhongAnonymize(method, req.URL.EscapedPath()); err != nil {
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

// goiLogin gửi POST /auth/login tới ben: email của kịch bản, mật khẩu cho
// trước, XFF hiện tại (bên gọi lấy XFF mới bằng doiXFF trước đó).
func (k *kichBanX) goiLogin(ben, matKhau string) phanHoiX {
	than, err := json.Marshal(map[string]string{"email": k.email, "password": matKhau})
	if err != nil {
		k.t.Fatal(err)
	}
	return k.goi(ben, "login@"+ben, http.MethodPost, pathLoginX, http.Header{"Content-Type": {"application/json"}}, than)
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
		k.t.Errorf("%s: %d %s, muốn 200 success", nhan, p.status, moTaThanX(p.status, p.than))
	}
}

// kiemLoi: status, envelope lỗi đúng byte, không Set-Cookie.
func (k *kichBanX) kiemLoi(p phanHoiX, status int, msg, nhan string) {
	k.t.Helper()
	if s := lechLoiX(p, status, msg, nhan); s != "" {
		k.t.Error(s)
	}
	if sc := p.setCookie(); len(sc) > 0 {
		k.t.Errorf("%s: response lỗi có %d dòng Set-Cookie", nhan, len(sc))
	}
}

// lechLoiX: "" khi p đúng status và đúng byte envelope lỗi msg; còn lại thông
// báo lệch của kiemLoi — thân qua moTaThanX (lượt hồi quy ra 201 thì không in
// token dev).
func lechLoiX(p phanHoiX, status int, msg, nhan string) string {
	m, _ := json.Marshal(msg)
	muon := `{"success":false,"data":null,"msg":` + string(m) + `}`
	if p.status == status && string(p.than) == muon {
		return ""
	}
	return fmt.Sprintf("%s (%s): %d %s, muốn %d %s", nhan, p.nhanBuoc, p.status, moTaThanX(p.status, p.than), status, muon)
}

// dangNhap: login@ben đúng mật khẩu với XFF MỚI (capXFF ngay trước khi gửi,
// spec §12.5.6); kiểm như dangNhapCungXFF.
func (k *kichBanX) dangNhap(ben string) *phienX {
	k.t.Helper()
	k.doiXFF()
	ph, _ := k.dangNhapCungXFF(ben)
	return ph
}

// dangNhapCungXFF: login@ben đúng mật khẩu với XFF hiện tại (cách lượt phát
// trước ≥ 1,1 s do bên gọi lo), kiểm 201, token, Set-Cookie (Expires − Date =
// Max-Age), phiên đã ghi và audit user.login.success (G: cộng log
// auth.phat_phien); thêm phiên vào danh sách dọn.
func (k *kichBanX) dangNhapCungXFF(ben string) (*phienX, phanHoiX) {
	k.t.Helper()
	p := k.goiLogin(ben, k.e.matKhau)
	if p.status != http.StatusCreated {
		k.e.loginHong = true
		k.t.Fatalf("login@%s %s: %d %s — dừng (không thử lại: 5 lần sai khoá email 15 phút)", ben, k.email, p.status,
			moTaThanX(p.status, p.than))
	}
	m := k.kiemPhat(p, msgDangNhapX, "")
	ph := &phienX{sid: m.sid, refreshDau: m.refresh}
	ph.capNhat(m)
	k.phien = append(k.phien, ph)
	if len(m.perms) != soQuyenUSER {
		k.t.Errorf("login@%s: %d quyền, USER có %d (spec §8.1)", ben, len(m.perms), soQuyenUSER)
	}
	k.kiemSauPhat(p, ph, m, false)
	return ph, p
}

// kiemPhat: response phát token (login, refresh 201): thân đúng byte
// {"success":true,"data":{"accessToken","permissions"},"msg"}, hai token trùng
// byte oracle ký lại bằng secret .env, Set-Cookie refreshToken rồi XSRF-TOKEN;
// Set-Cookie của mỗi lần phát so với lần phát gần nhất ở BÊN KIA theo chế độ X
// (hai chiều).
func (k *kichBanX) kiemPhat(p phanHoiX, msg, sid string) tokenPhat {
	k.t.Helper()
	if p.status != http.StatusCreated {
		k.t.Fatalf("%s: %d %s, muốn 201", p.nhanBuoc, p.status, moTaThanX(p.status, p.than))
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
	benKia := "N"
	if p.ben == "N" {
		benKia = "G"
	}
	if kia, ok := k.cookieBen[benKia]; ok {
		k.daSo.setCookie++
		lech := append(authdiff.SoSetCookie(kia.cc, cc, true, p.date()),
			authdiff.SoSetCookie(cc, kia.cc, true, kia.date)...)
		if len(lech) > 0 {
			k.t.Errorf("%s: Set-Cookie lệch lần %s phát gần nhất (chế độ X):\n  %s", p.nhanBuoc, benKia, strings.Join(lech, "\n  "))
		}
	}
	k.cookieBen[p.ben] = cookiePhatX{cc: cc, date: p.date()}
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
		k.t.Fatalf("%s: %d %s, muốn 201 %s", p.nhanBuoc, p.status, moTaThanX(p.status, p.than), muon)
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

// kiemAudit: đúng một dòng audit của user kịch bản (user_id = entity_id =
// id DB) cho correlation id của bước (soAudit).
func (k *kichBanX) kiemAudit(p phanHoiX, hanhDong, newValue string) {
	k.t.Helper()
	uid := k.uid
	k.soAudit(p, authdiff.DongAudit{UserID: &uid, Action: hanhDong, EntityType: "User", EntityID: k.uid,
		NewValue: json.RawMessage(newValue)})
}

// soAudit: đúng một dòng audit của correlation id của bước, mọi cột như Nest
// ghi (spec §4.5): muon cho user_id, action, entity_*, new_value; ip_address
// (XFF của bước), user_agent, correlation_id điền ở đây; created_at trong
// khoảng của bước.
func (k *kichBanX) soAudit(p phanHoiX, muon authdiff.DongAudit) {
	k.t.Helper()
	if p.ben == "G" {
		k.e.choAudit(k.t)
	}
	ds, err := authdiff.DocAudit(context.Background(), k.e.db, p.cid, 2*time.Second)
	if err != nil {
		k.t.Fatalf("%s: đọc audit: %v", p.nhanBuoc, err)
	}
	ip, ua, cid := k.xff, uaX, p.cid
	muon.IPAddress, muon.UserAgent, muon.CorrelationID = &ip, &ua, &cid
	if len(ds) == 1 {
		c := ds[0].CreatedAt
		if c.Before(p.tu.Truncate(time.Millisecond)) || c.After(p.den) {
			k.t.Errorf("%s: audit created_at %s ngoài khoảng của bước [%s, %s]", p.nhanBuoc,
				c.Format(time.RFC3339Nano), p.tu.UTC().Format(time.RFC3339Nano), p.den.UTC().Format(time.RFC3339Nano))
		}
		muon.CreatedAt = c
	}
	k.daSo.audit += len(ds)
	if lech := authdiff.SoAudit([]authdiff.DongAudit{muon}, ds); len(lech) > 0 {
		k.t.Errorf("%s: audit lệch:\n  %s", p.nhanBuoc, strings.Join(lech, "\n  "))
	}
}

// kiemKhongAudit: bước không được ghi audit (login bị khoá: Nest ném trước
// incrementLoginAttempts và auditServ.log). G: chờ bộ ghi audit của Go trước;
// đọc lại tới 2 s như soAudit.
func (k *kichBanX) kiemKhongAudit(p phanHoiX) {
	k.t.Helper()
	if p.ben == "G" {
		k.e.choAudit(k.t)
	}
	ds, err := authdiff.DocAudit(context.Background(), k.e.db, p.cid, 2*time.Second)
	if err != nil {
		k.t.Fatalf("%s: đọc audit: %v", p.nhanBuoc, err)
	}
	if len(ds) != 0 {
		k.t.Errorf("%s: %d dòng audit (action %q…), muốn không dòng nào", p.nhanBuoc, len(ds), ds[0].Action)
	}
}

// kiemDem: bộ đếm login_attempts sau một lượt (spec §6.2, auth.service.ts:
// 130-137): GET = muon; EXPIRE han chạy ĐÚNG MỘT lần, trong bước moc (lượt có
// INCR = 1), nên hạn tuyệt đối nằm trong [moc.tu, moc.den] + han: PTTL đo
// trong [truoc, sau] phải thuộc [moc.tu + han − sau − 3 s, moc.den + han −
// truoc + 50 ms]. INCR sau gia hạn lại thì PTTL vượt cận trên (các lượt cách
// nhau ≥ 1,1 s). Redis dev và tiến trình test cùng một máy, cùng đồng hồ.
func (k *kichBanX) kiemDem(key string, muon int, han time.Duration, moc phanHoiX) {
	k.t.Helper()
	ctx := context.Background()
	gt, err := k.e.rdb.Get(ctx, key).Result()
	if err != nil {
		k.t.Fatalf("GET %s: %v", key, err)
	}
	truoc := time.Now()
	ttl, err := k.e.rdb.PTTL(ctx, key).Result()
	sau := time.Now()
	if err != nil {
		k.t.Fatalf("PTTL %s: %v", key, err)
	}
	k.daSo.khoaRedis++
	if gt != strconv.Itoa(muon) {
		k.t.Errorf("%s = %q, muốn %d", key, gt, muon)
	}
	duoi := moc.tu.Add(han).Sub(sau) - dungSaiTTLX
	tren := moc.den.Add(han).Sub(truoc) + 50*time.Millisecond
	if ttl < duoi || ttl > tren {
		k.t.Errorf("PTTL %s = %v, muốn trong [%v, %v]: EXPIRE %v đúng một lần, ở bước %s (INCR = 1), không gia hạn",
			key, ttl, duoi.Round(time.Millisecond), tren.Round(time.Millisecond), han, moc.nhanBuoc)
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

// kiemVetDungPerms: vết lệnh Redis của G ở bước phát (refresh, login) vừa rồi
// (vết xoá ngay trước bước). dung=true:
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

// kiemVetDuoi: ai đuổi phiên sid ở login thứ 6 của X5 (vết của G xoá ngay
// trước login đó). ben = G: các lệnh G gửi chạm user_sessions:<uid> hay sid,
// trừ ZADD của phiên mới, đúng chuỗi đuổi của generateTokens — ZCARD, ZRANGE
// 0 0, ZREM, DEL session refresh_token, SET blocklist "1" EX 900. ben = N: G
// không gửi lệnh nào như vậy — kiểm này luôn rỗng khi login thứ 6 đi tới N
// (vết chỉ ghi lệnh của G), nên KHÔNG chứng minh Nest đuổi đúng phiên. Kết
// luận đó lấy từ bước trước ở vongX5: soPhienMat (session, refresh_token
// vắng; blocklist "1" với TTL ≈ 900 s tính từ login thứ 6; sid không còn
// trong user_sessions) và ZRANGE của sidTrongZset (đúng 5 phiên của login
// 2…6, đúng thứ tự).
func (k *kichBanX) kiemVetDuoi(ben, sid string) {
	k.t.Helper()
	key := appredis.Keys.UserSessions(k.uid)
	var lenh [][]string
	for _, l := range k.e.vetGo.Lay() {
		if l[0] != "ZADD" && len(l) > 1 && (l[1] == key || strings.Contains(strings.Join(l[1:], " "), sid)) {
			lenh = append(lenh, l)
		}
	}
	var muon [][]string
	if ben == "G" {
		muon = [][]string{{"ZCARD", key}, {"ZRANGE", key, "0", "0"}, {"ZREM", key, sid},
			{"DEL", appredis.Keys.Session(sid), appredis.Keys.RefreshToken(sid)},
			{"SET", appredis.Keys.BlocklistSID(sid), "1", "EX", "900"}}
	}
	k.daSo.khoaRedis++
	if !slices.EqualFunc(lenh, muon, slices.Equal[[]string]) {
		k.t.Errorf("%s: đuổi phiên ở login thứ 6 (login@%s): vết G %q, muốn %q", k.ma, ben, lenh, muon)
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

// moTaThanX: thân response để in trong thông báo lệch của ma trận X (output
// dán vào PR). Thân 2xx (login, refresh 201 mang access token dev; GET 200 mang
// dữ liệu user) hay thân có accessToken, refreshToken, eyJ ⇒ chỉ độ dài và tên
// key cấp 1, 2 của JSON (sắp theo chữ), không giá trị, không mảnh token; còn lại
// (envelope lỗi) in nguyên văn.
func moTaThanX(status int, than []byte) string {
	nhay := bytes.Contains(than, []byte("accessToken")) || bytes.Contains(than, []byte("refreshToken")) ||
		bytes.Contains(than, []byte("eyJ"))
	if !nhay && (status < 200 || status > 299) {
		return string(than)
	}
	var goc any
	if err := json.Unmarshal(than, &goc); err != nil {
		return fmt.Sprintf("<thân %d byte, không phải JSON>", len(than))
	}
	return fmt.Sprintf("<thân %d byte, JSON %s>", len(than), dangKeyX(goc, 2))
}

// dangKeyX: tên key tới tang cấp của v (object: "k1, k2{c1, c2}"; mảng: "mảng
// <n>"; giá trị vô hướng: "giá trị"), không giá trị nào.
func dangKeyX(v any, tang int) string {
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		ds := make([]string, 0, len(keys))
		for _, k := range keys {
			if con, la := x[k].(map[string]any); la && tang > 1 {
				k += "{" + dangKeyX(con, tang-1) + "}"
			}
			ds = append(ds, k)
		}
		return strings.Join(ds, ", ")
	case []any:
		return fmt.Sprintf("mảng %d", len(x))
	}
	return "giá trị"
}

// Thông báo lệch của ma trận X dán vào PR: thân 2xx (login, refresh 201 mang
// access token dev; GET 200 mang dữ liệu user) hay thân có accessToken,
// refreshToken, eyJ ⇒ chỉ độ dài và tên key cấp 1, 2 — không giá trị, không
// mảnh token. Envelope lỗi không token thì in nguyên văn (để chẩn đoán).
func TestMoTaThanX_KhongInGiaTri(t *testing.T) {
	t.Run("lechLoiX (kiemLoi): Go hồi quy 201 thay 401 — chỉ status, độ dài, key", func(t *testing.T) {
		jwt := "eyJ" + "hbGciOiJIUzI1NiJ9." + "eyJ" + "zdWIiOiJ1In0x.c2lnbmF0dXJlMDEy"
		p := phanHoiX{nhanBuoc: "login@G", status: 201,
			than: []byte(`{"success":true,"data":{"accessToken":"` + jwt + `","permissions":[]},"msg":"ok"}`)}
		got := lechLoiX(p, http.StatusUnauthorized, msgSaiMatKhauX, "sai@G lượt 6")
		if got == "" || !strings.Contains(got, "201") || !strings.Contains(got, "data{accessToken, permissions}") || strings.Contains(got, "eyJ") {
			t.Errorf("lechLoiX = %q, muốn báo 201 kèm tên key, không token", got)
		}
		p.status, p.than = 401, []byte(`{"success":false,"data":null,"msg":"`+msgSaiMatKhauX+`"}`)
		if got := lechLoiX(p, http.StatusUnauthorized, msgSaiMatKhauX, "sai@G"); got != "" {
			t.Errorf("lechLoiX trên response đúng = %q, muốn rỗng", got)
		}
	})
	jwt := "eyJ" + "hbGciOiJIUzI1NiJ9." + "eyJ" + "zdWIiOiJ1In0x.c2lnbmF0dXJlMDEy"
	for _, tc := range []struct {
		ten    string
		status int
		than   string
		co     []string // phải có
		khong  []string // không được có
	}{
		{"201 login mang access token", 201, `{"success":true,"data":{"accessToken":"` + jwt + `","permissions":["a:b"]},"msg":"Đăng nhập thành công"}`,
			[]string{"byte", "success", "data{accessToken, permissions}", "msg"}, []string{jwt, "eyJ", "a:b", "Đăng nhập thành công", "true"}},
		{"200 GET dữ liệu user", 200, `{"success":true,"data":{"email":"user_049981@flashsale.com"}}`,
			[]string{"data{email}"}, []string{"user_049981", "flashsale"}},
		{"401 thân có refreshToken", 401, `{"success":false,"data":{"refreshToken":"bi-mat-r"},"msg":"x"}`,
			[]string{"data{refreshToken}"}, []string{"bi-mat-r"}},
		{"400 thân có eyJ", 400, `{"success":false,"data":null,"msg":"` + jwt + `"}`,
			[]string{"msg"}, []string{"eyJ"}},
		{"201 không phải JSON", 201, "abc " + jwt, []string{"không phải JSON"}, []string{"eyJ", "abc"}},
		{"201 mảng", 201, `["` + jwt + `"]`, []string{"mảng 1"}, []string{"eyJ"}},
		{"401 envelope lỗi: in nguyên văn", 401, httpxtest.Loi(401, "Phiên đăng nhập đã bị thu hồi"),
			[]string{`"msg":"Phiên đăng nhập đã bị thu hồi"`}, nil},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			got := moTaThanX(tc.status, []byte(tc.than))
			for _, c := range tc.co {
				if !strings.Contains(got, c) {
					t.Errorf("moTaThanX = %q, thiếu %q", got, c)
				}
			}
			for _, k := range tc.khong {
				if strings.Contains(got, k) {
					t.Errorf("moTaThanX in %q — giá trị/mảnh token không được lọt", k)
				}
			}
		})
	}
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

// ── X8: chọn tài khoản ──────────────────────────────────────────────────────

// chonTaiKhoanX8: tài khoản đầu tiên của dải user_049971…049980 chưa có
// login_attempts:email (GET; chỉ đọc trên Redis dev, spec §12.5.6) — key còn
// thì bỏ, kể cả khi chưa tới ngưỡng khoá. PTTL −2 (key hết hạn giữa GET và
// PTTL) ⇒ tài khoản đó rảnh. Hết tài khoản ⇒ lỗi kèm giờ tài khoản rảnh sớm
// nhất (bay + PTTL nhỏ nhất) và danh sách key không TTL: key không TTL không
// bao giờ tự rảnh — báo chủ dự án (không tự xoá key trên dev).
func chonTaiKhoanX8(ctx context.Context, rdb *goredis.Client, bay time.Time) (string, error) {
	var som time.Time
	var khongTTL []string
	for so := soDauX8; so <= soCuoiX8; so++ {
		email := fmt.Sprintf("user_%06d@flashsale.com", so)
		key := appredis.Keys.LoginAttemptsEmail(email)
		err := rdb.Get(ctx, key).Err()
		if errors.Is(err, goredis.Nil) {
			return email, nil
		}
		if err != nil {
			return "", fmt.Errorf("GET %s: %w", key, err)
		}
		// go-redis trả nguyên −2 (key vắng), −1 (không TTL): time.Duration(-2), (-1).
		ttl, err := rdb.PTTL(ctx, key).Result()
		if err != nil {
			return "", fmt.Errorf("PTTL %s: %w", key, err)
		}
		switch {
		case ttl == -2:
			return email, nil
		case ttl < 0:
			khongTTL = append(khongTTL, email)
		case som.IsZero() || bay.Add(ttl).Before(som):
			som = bay.Add(ttl)
		}
	}
	if som.IsZero() {
		return "", fmt.Errorf("cả %d tài khoản user_%06d…%06d đều còn login_attempts:email không TTL — báo chủ dự án (không tự xoá key trên dev)",
			soCuoiX8-soDauX8+1, soDauX8, soCuoiX8)
	}
	baoKhongTTL := ""
	if len(khongTTL) > 0 {
		baoKhongTTL = fmt.Sprintf("; %d key login_attempts:email không TTL (%s) không bao giờ tự rảnh — báo chủ dự án "+
			"(không tự xoá key trên dev)", len(khongTTL), strings.Join(khongTTL, ", "))
	}
	return "", fmt.Errorf("cả %d tài khoản user_%06d…%06d đều còn login_attempts:email (khoá 15 phút sau mỗi lượt X8)%s; "+
		"tài khoản rảnh sớm nhất lúc %s", soCuoiX8-soDauX8+1, soDauX8, soCuoiX8, baoKhongTTL, som.Format(time.RFC3339))
}

// chonTaiKhoanX8 trên Redis DB 15: chọn tài khoản đầu tiên của dải chưa có
// login_attempts:email, bỏ tài khoản còn key dù chưa khoá; hết ⇒ lỗi kèm giờ
// rảnh sớm nhất; chỉ gửi GET và PTTL (trên Redis dev là lệnh đọc).
func TestChonTaiKhoanX8_RedisDB15(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	bay := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	vet := testredis.GhiVet(rdb)
	chon := func() (string, error) {
		vet.Xoa()
		email, err := chonTaiKhoanX8(ctx, rdb, bay)
		for _, l := range authdiff.ChuanVet(vet.Lay()) {
			if l[0] != "GET" && l[0] != "PTTL" {
				t.Errorf("chonTaiKhoanX8 gửi lệnh không phải GET/PTTL: %q", l)
			}
		}
		return email, err
	}
	dat := func(so int, gt string, ttl time.Duration) {
		t.Helper()
		if err := rdb.Set(ctx, fmt.Sprintf("login_attempts:email:user_%06d@flashsale.com", so), gt, ttl).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if email, err := chon(); err != nil || email != "user_049971@flashsale.com" {
		t.Fatalf("dải trống: (%q, %v), muốn user_049971@flashsale.com", email, err)
	}
	dat(49971, "5", 900*time.Second)
	dat(49972, "1", 300*time.Second)
	if email, err := chon(); err != nil || email != "user_049973@flashsale.com" {
		t.Fatalf("049971 khoá, 049972 đang đếm: (%q, %v), muốn user_049973@flashsale.com", email, err)
	}
	for so := 49973; so <= 49980; so++ {
		dat(so, "5", 900*time.Second)
	}
	dat(49976, "5", 120*time.Second)
	_, err := chon()
	// Giờ rảnh = bay + PTTL của 049976 (≤ 120 s, trừ thời gian từ SET tới PTTL): nằm trong (bay + 110 s, bay + 120 s].
	var luc time.Time
	if err != nil {
		if m := regexp.MustCompile(`rảnh sớm nhất lúc (\S+)$`).FindStringSubmatch(err.Error()); m != nil {
			luc, _ = time.Parse(time.RFC3339, m[1])
		}
	}
	if luc.IsZero() || !luc.After(bay.Add(110*time.Second)) || luc.After(bay.Add(120*time.Second)) {
		t.Fatalf("hết tài khoản: lỗi %v, muốn kèm giờ rảnh sớm nhất ≈ 2026-10-07T09:02:00Z (PTTL 120 s của 049976)", err)
	}
	for so := 49971; so <= 49980; so++ {
		dat(so, "5", 0)
	}
	if _, err := chon(); err == nil || !strings.Contains(err.Error(), "không TTL") {
		t.Fatalf("hết tài khoản, mọi key không TTL: lỗi %v, muốn nêu không TTL", err)
	}
}

// hookXoaSauGet: ngay sau GET key thì xoá key đó MỘT lần (giả key hết hạn
// giữa GET và PTTL). Gắn SAU testredis.GhiVet: DEL đi thẳng xuống lớp gửi
// (next của hook trong), vết của test không thấy nó.
type hookXoaSauGet struct {
	key string
	mot sync.Once
}

func (h *hookXoaSauGet) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *hookXoaSauGet) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		if a := cmd.Args(); strings.EqualFold(cmd.Name(), "get") && len(a) > 1 && a[1] == h.key {
			h.mot.Do(func() { _ = next(ctx, goredis.NewIntCmd(ctx, "DEL", h.key)) })
		}
		return err
	}
}

func (h *hookXoaSauGet) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// chonTaiKhoanX8 trên Redis DB 15, hai ca biên: (1) dải cạn lẫn key có TTL và
// key không TTL ⇒ lỗi nêu giờ rảnh sớm nhất VÀ liệt kê key không TTL (không
// bao giờ tự rảnh — báo chủ dự án); (2) key hết hạn giữa GET và PTTL (PTTL
// −2) ⇒ tài khoản đó rảnh, được chọn. Chỉ gửi GET và PTTL.
func TestChonTaiKhoanX8_KhongTTLVaHetHanGiuaChung_RedisDB15(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	bay := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	vet := testredis.GhiVet(rdb)
	email := func(so int) string { return fmt.Sprintf("user_%06d@flashsale.com", so) }
	dat := func(so int, ttl time.Duration) {
		t.Helper()
		if err := rdb.Set(ctx, "login_attempts:email:"+email(so), "5", ttl).Err(); err != nil {
			t.Fatal(err)
		}
	}
	for so := 49971; so <= 49980; so++ {
		dat(so, 900*time.Second)
	}
	dat(49972, 0)
	dat(49975, 0)
	dat(49978, 120*time.Second)
	_, err := chonTaiKhoanX8(ctx, rdb, bay)
	if err == nil || !strings.Contains(err.Error(), "2 key login_attempts:email không TTL ("+email(49972)+", "+email(49975)+")") ||
		!strings.Contains(err.Error(), "báo chủ dự án") || !regexp.MustCompile(`rảnh sớm nhất lúc 2026-10-07T09:0[12]:\d\dZ$`).MatchString(err.Error()) {
		t.Fatalf("dải cạn lẫn TTL và không TTL: lỗi %v; muốn nêu hai key không TTL và giờ rảnh ≈ 09:02:00Z", err)
	}

	rdb.AddHook(&hookXoaSauGet{key: "login_attempts:email:" + email(49971)})
	vet.Xoa()
	if got, err := chonTaiKhoanX8(ctx, rdb, bay); err != nil || got != email(49971) {
		t.Fatalf("key của 049971 hết hạn giữa GET và PTTL: (%q, %v), muốn %s (PTTL −2 ⇒ rảnh)", got, err, email(49971))
	}
	if v := authdiff.ChuanVet(vet.Lay()); len(v) != 2 || v[0][0] != "GET" || v[1][0] != "PTTL" {
		t.Errorf("vết %q, muốn đúng GET rồi PTTL của 049971", v)
	}
}

// ── Chốt anonymize (lát 2c) ─────────────────────────────────────────────────

// mauPathAnonymizeX: path (đã cắt ở "?" hay "#" đầu tiên) mà Express của Nest
// hay router Go khớp vào :userId/anonymize — không phân biệt hoa thường
// (router Express 5: caseSensitive tắt), nhận "/" cuối; userId là một segment
// THÔ khác rỗng, "%2F" trong đó không phải dấu phân cách (cả hai bên so route
// trên path thô). Nhận cả nhiều "/" cuối như mauRouteGhiAuth của lớp chốt 1
// golden sống (rộng hơn chữ hợp đồng "/?$": an toàn hơn).
var mauPathAnonymizeX = regexp.MustCompile(`(?i)^/api/v1/auth/[^/]+/anonymize/*$`)

// kiemPathKhongAnonymize: chốt anonymize của harness X (spec SP2 §13.4.5; hợp
// đồng 2c §2 Task 11; review-1 Minor 18). Lỗi khi path (cắt ở "?" hay "#")
// khớp mauPathAnonymizeX, với MỌI method; path không mở bằng "/" (URL đầy đủ,
// rỗng) cũng lỗi — chốt đóng khi không đọc được path. Gọi trước MỌI request
// gửi tới N hay G (goi, kiểm Nest sống ở moTruongX); lỗi ⇒ t.Fatal, không gửi.
func kiemPathKhongAnonymize(method, path string) error {
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("chốt anonymize của ma trận X: %s %q không mở bằng \"/\" — không xác định được route; không gửi", method, path)
	}
	p := path
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if mauPathAnonymizeX.MatchString(p) {
		return fmt.Errorf("chốt anonymize của ma trận X: %s %s tới route :userId/anonymize — anonymize không bao giờ chạy "+
			"trên DB dev (QĐ2, A32), harness X không gửi tới N hay G; không gửi", method, path)
	}
	return nil
}

// kiemNestUpstreamX: chốt gốc NEST_UPSTREAM của harness X (T11-m1 của review
// lát 2c) — chỉ nhận scheme://host[:port] (http hay https; path rỗng hay "/",
// không query, không fragment, không "?" hay "#" trơn). goi gửi tới gốc +
// path: gốc mang path hay query thì request thật đi tới đường khác path đã qua
// kiemPathKhongAnonymize. Gọi đầu moTruongX, trước mọi I/O; lỗi ⇒ t.Fatal.
func kiemNestUpstreamX(nest string) error {
	u, err := url.Parse(nest)
	switch {
	case err != nil:
		return fmt.Errorf("chốt anonymize của ma trận X: NEST_UPSTREAM %q không đọc được (%v); không gửi", nest, err)
	case (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Opaque != "":
		return fmt.Errorf("chốt anonymize của ma trận X: NEST_UPSTREAM %q không phải http(s)://host[:port]; không gửi", nest)
	case (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.ContainsAny(nest, "?#"):
		return fmt.Errorf("chốt anonymize của ma trận X: NEST_UPSTREAM %q có path, query hay fragment — harness ghép "+
			"gốc + path, request thật sẽ đi khác path đã qua chốt; chỉ nhận http(s)://host[:port]; không gửi", nest)
	}
	return nil
}

// Chốt anonymize của harness X (spec SP2 §13.4.5; hợp đồng 2c §2 Task 11):
// hàm thuần, không mạng. Chặn: mọi path mà Express của Nest hay router Go
// khớp vào :userId/anonymize — không phân biệt hoa thường, "/" cuối, sau khi
// cắt "?"/"#"; userId là một segment THÔ ("%2F" không phải dấu phân cách); mọi
// method; path không mở bằng "/" (URL đầy đủ, rỗng) thì chặn luôn. Qua: mọi
// path harness X gửi, và các path gần giống mà không route nào khớp.
func TestKiemPathKhongAnonymize(t *testing.T) {
	const dich = "/api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/anonymize"
	for _, tc := range []struct {
		ten, method, path string
		muonChan          bool
	}{
		{"uuid đích", http.MethodPost, dich, true},
		{"userId của tài khoản X", http.MethodPost, "/api/v1/auth/5b2c0000-0000-7000-8000-000000049981/anonymize", true},
		{"khong-phai-uuid", http.MethodPost, "/api/v1/auth/khong-phai-uuid/anonymize", true},
		{"hoa toàn bộ", http.MethodPost, strings.ToUpper(dich), true},
		{"hoa một phần", http.MethodPost, "/Api/v1/AUTH/x/AnOnYmIzE", true},
		{"/ cuối", http.MethodPost, dich + "/", true},
		{"hai / cuối", http.MethodPost, dich + "//", true},
		{"?x", http.MethodPost, dich + "?x=1", true},
		{"?x với path hoa và / cuối", http.MethodPost, strings.ToUpper(dich) + "/?a=b", true},
		{"#", http.MethodPost, dich + "#x", true},
		{"? rỗng", http.MethodPost, dich + "?", true},
		{"# chứa ?", http.MethodPost, dich + "#a?b", true},
		{"%2F trong userId không tính là dấu phân cách", http.MethodPost, "/api/v1/auth/a%2Fb/anonymize", true},
		{"%2f thường trong userId", http.MethodPost, "/api/v1/auth/%2f/anonymize", true},
		{"userId dạng %xx", http.MethodPost, "/api/v1/auth/%35b2c0000-0000-7000-8000-00000000dead/anonymize", true},
		{"GET cũng chặn", http.MethodGet, dich, true},
		{"HEAD cũng chặn", http.MethodHead, dich, true},
		{"method rỗng", "", dich, true},
		{"URL đầy đủ (không mở bằng /)", http.MethodPost, "http://127.0.0.1:8100" + dich, true},
		{"path rỗng", http.MethodGet, "", true},
		{"path tương đối", http.MethodPost, "api/v1/auth/x/anonymize", true},
		{"login", http.MethodPost, pathLoginX, false},
		{"refresh", http.MethodPost, pathRefreshX, false},
		{"logout", http.MethodPost, pathLogoutX, false},
		{"GET ở Go", http.MethodGet, pathGetGoX, false},
		{"GET ở Nest", http.MethodGet, pathGetNestX, false},
		{"health của Nest", http.MethodGet, pathSongNestX, false},
		// T11-m3 của review lát 2c. userId có ";" vẫn là một segment thô (cả
		// Express lẫn router Go khớp :userId) ⇒ chặn.
		{"userId x;y", http.MethodPost, "/api/v1/auth/x;y/anonymize", true},
		// Cho qua CÓ CHỦ ĐÍCH: router Express 5 (path-to-regexp) và router Go so
		// route trên path THÔ — "%61nonymize" không phải chữ "anonymize", và
		// ";x" sau segment cuối làm path khác route (không có quy ước tham số
		// ";" như matrix URI) ⇒ cả N lẫn G 404, không tới handler anonymize.
		{"%61nonymize (path thô không khớp)", http.MethodPost, "/api/v1/auth/x/%61nonymize", false},
		{"anonymize;x (path thô không khớp)", http.MethodPost, dich + ";x", false},
		{"anonymize chỉ trong query", http.MethodPost, pathLoginX + "?next=" + dich, false},
		{"anonymize chỉ sau #", http.MethodPost, pathLoginX + "#" + dich, false},
		{"thiếu segment userId", http.MethodPost, "/api/v1/auth/anonymize", false},
		{"segment userId rỗng", http.MethodPost, "/api/v1/auth//anonymize", false},
		{"hai segment trước anonymize", http.MethodPost, "/api/v1/auth/a/b/anonymize", false},
		{"%2F sau anonymize (không phải /)", http.MethodPost, dich + "%2F", false},
		{"đuôi anonymized", http.MethodPost, dich + "d", false},
		{"tiền tố v2", http.MethodPost, "/api/v2/auth/x/anonymize", false},
		{"thêm tiền tố", http.MethodPost, "/x/api/v1/auth/y/anonymize", false},
	} {
		err := kiemPathKhongAnonymize(tc.method, tc.path)
		if (err != nil) != tc.muonChan {
			t.Errorf("%s: kiemPathKhongAnonymize(%q, %q) = %v, muốn chặn = %v", tc.ten, tc.method, tc.path, err, tc.muonChan)
			continue
		}
		if err != nil && (!strings.Contains(err.Error(), "anonymize") || !strings.Contains(err.Error(), "không gửi")) {
			t.Errorf("%s: lỗi %q, muốn nêu anonymize và \"không gửi\"", tc.ten, err)
		}
	}
}

// Mọi chỗ harness X gửi request (client e.hc: Do, Get, Head, Post, PostForm)
// nằm trong hàm đã gọi kiemPathKhongAnonymize TRƯỚC lời gửi (theo vị trí
// trong mã nguồn); client không bị truyền đi nơi khác; không gửi qua client
// mặc định của net/http. Danh sách lời gửi chốt cứng: thêm đường gửi mới thì
// phải đặt chốt rồi sửa danh sách ở đây. Cây cú pháp của chính file này,
// không mạng.
func TestXuyenBackend_MoiRequestQuaChotAnonymize(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "auth_xuyen_backend_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := func(n ast.Node) string {
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	mauGui := regexp.MustCompile(`(^|\.)hc\.(Do|Get|Head|Post|PostForm)$`)
	macDinh := []string{"Get", "Head", "Post", "PostForm", "DefaultClient", "DefaultTransport"}
	var gui []string
	for _, dc := range f.Decls {
		fd, la := dc.(*ast.FuncDecl)
		if !la || fd.Body == nil {
			continue
		}
		var chot []token.Pos
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if c, la := n.(*ast.CallExpr); la && in(c.Fun) == "kiemPathKhongAnonymize" {
				chot = append(chot, c.Pos())
			}
			return true
		})
		client := map[ast.Node]bool{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, la := n.(*ast.CallExpr)
			if !la || !mauGui.MatchString(in(c.Fun)) {
				return true
			}
			client[c.Fun.(*ast.SelectorExpr).X] = true
			gui = append(gui, fd.Name.Name+": "+in(c.Fun))
			if !slices.ContainsFunc(chot, func(p token.Pos) bool { return p < c.Pos() }) {
				t.Errorf("%s: %s gửi request mà trước đó trong %s không gọi kiemPathKhongAnonymize",
					fset.Position(c.Pos()), in(c.Fun), fd.Name.Name)
			}
			return true
		})
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			s, la := n.(*ast.SelectorExpr)
			switch {
			case !la:
			case s.Sel.Name == "hc" && !client[s]:
				t.Errorf("%s: client %s dùng ngoài lời gửi Do/Get/Head/Post/PostForm — truyền đi nơi khác thì chốt anonymize không theo được",
					fset.Position(s.Pos()), in(s))
			case in(s.X) == "http" && slices.Contains(macDinh, s.Sel.Name):
				t.Errorf("%s: %s gửi qua client mặc định của net/http, ngoài chốt anonymize", fset.Position(s.Pos()), in(s))
			}
			return true
		})
	}
	if muon := []string{"moTruongX: e.hc.Get", "goi: k.e.hc.Do"}; !slices.Equal(gui, muon) {
		t.Errorf("lời gửi request của harness X (hàm: lời gọi) = %q, muốn %q — đường gửi mới phải đặt chốt "+
			"kiemPathKhongAnonymize rồi mới thêm vào danh sách", gui, muon)
	}
}

// T11-m1 của review lát 2c: NEST_UPSTREAM của harness X chỉ là gốc
// scheme://host[:port] — goi ghép gốc + path, nên path, query hay fragment của
// gốc (kể cả "?" hay "#" trơn) làm request thật tới đường khác path đã qua chốt
// anonymize (vd gốc …/api/v1/auth/x + path /anonymize). Hàm thuần, không mạng.
func TestKiemNestUpstreamX(t *testing.T) {
	for _, tc := range []struct {
		nest string
		qua  bool
	}{
		{"http://localhost:8100", true},
		{"http://127.0.0.1:8100", true},
		{"https://nest.example", true},
		{"http://127.0.0.1:8100/", true},
		{"http://127.0.0.1:8100/api/v1/auth/x", false},
		{"http://127.0.0.1:8100/x", false},
		{"http://127.0.0.1:8100/%2F", false},
		{"http://127.0.0.1:8100?a=1", false},
		{"http://127.0.0.1:8100?", false},
		{"http://127.0.0.1:8100#x", false},
		{"http://127.0.0.1:8100#", false},
		{"http://127.0.0.1:8100/api/v1/auth/x/anonymize?", false},
		{"localhost:8100", false},
		{"127.0.0.1:8100", false},
		{"ftp://127.0.0.1:8100", false},
		{"http://", false},
		{"", false},
		{"http://[::1", false},
	} {
		err := kiemNestUpstreamX(tc.nest)
		if (err == nil) != tc.qua {
			t.Errorf("kiemNestUpstreamX(%q) = %v, muốn qua = %v", tc.nest, err, tc.qua)
		}
		if err != nil && !strings.Contains(err.Error(), "không gửi") {
			t.Errorf("kiemNestUpstreamX(%q): lỗi %q, muốn nêu \"không gửi\"", tc.nest, err)
		}
	}
}

// T11-m2 (phần) của review lát 2c: mỗi lời dựng request của harness X
// (http.NewRequest, http.NewRequestWithContext, hc.Get) đứng sau chốt ở ĐÚNG
// dạng `if err := kiemPathKhongAnonymize(<method>, <path>); err != nil {
// ….Fatal(…) }` với CÙNG định danh method và path mà lời dựng dùng (URL là
// <gốc> + <path>), hai định danh đó không bị gán lại trong hàm; và request dựng
// bằng NewRequest được kiểm lại trên req.URL.EscapedPath() (path thật sau ghép
// gốc, T11-m1) trước lời gửi Do. Cây cú pháp của chính file này, không mạng.
func TestXuyenBackend_ChotDangIfCungDinhDanh(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "auth_xuyen_backend_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := func(n ast.Node) string {
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	// chot: (method, path) của mọi `if err := kiemPathKhongAnonymize(m, p);
	// err != nil { …Fatal(…) }` trong thân, kèm vị trí.
	type chotIf struct {
		m, p string
		pos  token.Pos
	}
	gan := func(body *ast.BlockStmt) map[string]bool {
		g := map[string]bool{}
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for _, l := range x.Lhs {
					if id, la := l.(*ast.Ident); la {
						g[id.Name] = true
					}
				}
			case *ast.IncDecStmt:
				g[in(x.X)] = true
			}
			return true
		})
		return g
	}
	dem := map[string]int{}
	for _, dc := range f.Decls {
		fd, la := dc.(*ast.FuncDecl)
		if !la || fd.Body == nil {
			continue
		}
		var chot []chotIf
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			is, la := n.(*ast.IfStmt)
			if !la {
				return true
			}
			as, la := is.Init.(*ast.AssignStmt)
			if !la || as.Tok != token.DEFINE || len(as.Lhs) != 1 || in(as.Lhs[0]) != "err" || len(as.Rhs) != 1 {
				return true
			}
			c, la := as.Rhs[0].(*ast.CallExpr)
			if !la || in(c.Fun) != "kiemPathKhongAnonymize" || len(c.Args) != 2 || in(is.Cond) != "err != nil" {
				return true
			}
			fatal := false
			ast.Inspect(is.Body, func(n ast.Node) bool {
				if c, la := n.(*ast.CallExpr); la && strings.HasSuffix(in(c.Fun), ".Fatal") {
					fatal = true
				}
				return true
			})
			if fatal {
				chot = append(chot, chotIf{in(c.Args[0]), in(c.Args[1]), is.Pos()})
			}
			return true
		})
		daGan := gan(fd.Body)
		coChot := func(m, p string, truoc token.Pos) bool {
			return slices.ContainsFunc(chot, func(c chotIf) bool { return c.m == m && c.p == p && c.pos < truoc })
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, la := n.(*ast.CallExpr)
			if !la {
				return true
			}
			var m, u ast.Expr
			switch ten := in(c.Fun); {
			case ten == "http.NewRequest" && len(c.Args) == 3:
				m, u = c.Args[0], c.Args[1]
			case ten == "http.NewRequestWithContext" && len(c.Args) == 4:
				m, u = c.Args[1], c.Args[2]
			case regexp.MustCompile(`(^|\.)hc\.Get$`).MatchString(ten) && len(c.Args) == 1:
				u = c.Args[0]
			default:
				return true
			}
			dem[fd.Name.Name]++
			viTri := fset.Position(c.Pos())
			cong, la := u.(*ast.BinaryExpr)
			pid, laId := ast.Expr(nil), false
			if la && cong.Op == token.ADD {
				pid = cong.Y
				_, laId = cong.Y.(*ast.Ident)
			}
			if !laId {
				t.Errorf("%s: URL %s của lời dựng request không có dạng <gốc> + <định danh path>", viTri, in(u))
				return true
			}
			ms := "http.MethodGet"
			if m != nil {
				ms = in(m)
			}
			if !coChot(ms, in(pid), c.Pos()) {
				t.Errorf("%s: %s(%s, %s…) không đứng sau `if err := kiemPathKhongAnonymize(%s, %s); err != nil "+
					"{ ….Fatal(…) }` trong %s", viTri, in(c.Fun), ms, in(u), ms, in(pid), fd.Name.Name)
			}
			for _, id := range []string{ms, in(pid)} {
				if daGan[id] {
					t.Errorf("%s: %s bị gán lại trong %s — giá trị qua chốt có thể khác giá trị gửi", viTri, id, fd.Name.Name)
				}
			}
			if m == nil {
				return true
			}
			// NewRequest: kiểm lại path thật (sau ghép gốc) trước Do.
			var bienReq string
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if as, la := n.(*ast.AssignStmt); la && len(as.Rhs) == 1 && as.Rhs[0] == c && len(as.Lhs) == 2 {
					bienReq = in(as.Lhs[0])
				}
				return true
			})
			var do token.Pos
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if d, la := n.(*ast.CallExpr); la && do == token.NoPos && regexp.MustCompile(`(^|\.)hc\.Do$`).MatchString(in(d.Fun)) {
					do = d.Pos()
				}
				return true
			})
			if bienReq == "" || do == token.NoPos || !slices.ContainsFunc(chot, func(k chotIf) bool {
				return k.m == ms && k.p == bienReq+".URL.EscapedPath()" && k.pos > c.Pos() && k.pos < do
			}) {
				t.Errorf("%s: request dựng bằng %s không được kiểm lại `if err := kiemPathKhongAnonymize(%s, "+
					"%s.URL.EscapedPath()); err != nil { ….Fatal(…) }` giữa lời dựng và hc.Do", viTri, in(c.Fun), ms, bienReq)
			}
			return true
		})
	}
	if muon := map[string]int{"moTruongX": 1, "goi": 1}; !maps.Equal(dem, muon) {
		t.Errorf("lời dựng request theo hàm = %v, muốn %v", dem, muon)
	}
	// moTruongX: chốt gốc NEST_UPSTREAM (T11-m1) ở dạng if/Fatal trên chính
	// biến nest, trước lời gửi đầu tiên.
	for _, dc := range f.Decls {
		fd, la := dc.(*ast.FuncDecl)
		if !la || fd.Name.Name != "moTruongX" {
			continue
		}
		var chotGoc, gui token.Pos
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.IfStmt:
				if as, la := x.Init.(*ast.AssignStmt); la && len(as.Rhs) == 1 && in(as.Rhs[0]) == "kiemNestUpstreamX(nest)" &&
					in(x.Cond) == "err != nil" && strings.Contains(in(x.Body), "t.Fatal(") && chotGoc == token.NoPos {
					chotGoc = x.Pos()
				}
			case *ast.CallExpr:
				if regexp.MustCompile(`(^|\.)hc\.`).MatchString(in(x.Fun)) && gui == token.NoPos {
					gui = x.Pos()
				}
			}
			return true
		})
		if chotGoc == token.NoPos || gui == token.NoPos || chotGoc > gui {
			t.Errorf("moTruongX: thiếu `if err := kiemNestUpstreamX(nest); err != nil { t.Fatal(…) }` trước lời gửi đầu tiên")
		}
		soGanNest := 0
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if as, la := n.(*ast.AssignStmt); la {
				for _, l := range as.Lhs {
					if in(l) == "nest" {
						soGanNest++
					}
				}
			}
			return true
		})
		if soGanNest != 1 {
			t.Errorf("moTruongX: nest được gán %d lần, muốn đúng một (khai báo) — giá trị qua chốt có thể khác gốc gửi", soGanNest)
		}
	}
}

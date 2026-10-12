// internal/iam/auth/handler.go
package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Cookie refreshToken của setRefreshTokenCookie (auth.controller.ts:35-43) và
// clearCookie ở logout (:108-113): HttpOnly, SameSite Lax, Path chỉ route
// refresh, hạn 7 ngày. refresh, login và register đặt nó qua ghiPhat.
const (
	tenCookieRefresh   = "refreshToken"
	pathCookieRefresh  = "/api/v1/auth/refresh"
	hanCookieRefreshMs = 604800000
)

// errKhongCoUser: logout tới handler mà context không có User — không tới
// được khi route bọc guard.ProtectedCSRF(guard.JWTLai()); Nest đọc
// req.user.id của undefined ⇒ TypeError ⇒ 500.
var errKhongCoUser = errors.New("auth: logout không có user trong context")

// handler chỉ làm HTTP (spec SP2 §11.3, §12.4): đọc cookie hay thân (jsbody,
// schema thân của dto.go), gọi service, ghi cookie và envelope. Lỗi đi qua
// httpx.Fail: loiAuth ⇒ 401 với chuỗi đã chụp, lỗi 400 của schema thân ⇒ 400,
// loiKhongThay ⇒ 404 (anonymize), lỗi khác ⇒ 500 "Internal server error".
// Response lỗi không có Set-Cookie (KS2 CS-C1): cookie chỉ ghi sau khi service
// xong.
type handler struct {
	svc       *service
	now       func() time.Time
	sinhHex32 func() string
	secure    bool // cfg.Env == "production" (spec SP2 A51)
}

// refresh = AuthController.refreshTokens (auth.controller.ts:85-93; spec SP2
// §5.4): cookie refreshToken đọc như req.cookies của cookie-parser
// (httpx.DocCookie, tên phân biệt hoa thường, cookie đầu thắng); vắng hay ""
// ⇒ 401 "Không có refresh token" trước mọi lệnh Redis. Thân và Authorization
// bị bỏ qua. audit.NguonTu đọc TRƯỚC khi service chạy dưới
// context.WithoutCancel (A37).
//
// 201: Set-Cookie refreshToken (httpx.DatCookie, Expires từ một lần đọc đồng
// hồ) rồi XSRF-TOKEN mới (authn.PhatCSRF, một lần đọc đồng hồ nữa) — đúng
// thứ tự res.cookie của Nest, sau ba lần đọc của PhatHanh — rồi
// {"success":true,"data":{"accessToken","permissions"},"msg":"Làm mới token thành công"}.
func (h *handler) refresh(w http.ResponseWriter, r *http.Request) {
	cookie, _ := httpx.DocCookie(r, tenCookieRefresh)
	if cookie == "" {
		httpx.Fail(w, r, loi401(msgKhongCoRefresh))
		return
	}
	ng := audit.NguonTu(r)
	kq, err := h.svc.LamMoi(context.WithoutCancel(r.Context()), cookie, ng)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.ghiPhat(w, kq, msgLamMoi)
}

// login = AuthController.login (auth.controller.ts:60-74; spec SP2 §12.2
// bước 3–11): thân của jsbody.From (dựng lười, SAU chuỗi guard) qua
// schemaDangNhap — lỗi ⇒ httpx.Fail: 400 với msg[0] của ValidationPipe (có thể
// WTF-8, envelope như JSON.stringify), ErrEmailURI hay ErrThanQuaSau ⇒ 500 —
// trước mọi lệnh Redis của service. audit.NguonTu đọc TRƯỚC khi service chạy
// dưới context.WithoutCancel (A37). email, password lấy bằng ChuoiUTF8: đã qua
// IsEmail và Matches nên không có surrogate lẻ (password chỉ ASCII). 201 qua
// ghiPhat với "Đăng nhập thành công". Response lỗi không có Set-Cookie.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	than, err := schemaDangNhap.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ng := audit.NguonTu(r)
	kq, err := h.svc.DangNhap(context.WithoutCancel(r.Context()), than.Lay("email").ChuoiUTF8(),
		than.Lay("password").ChuoiUTF8(), ng)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.ghiPhat(w, kq, msgDangNhap)
}

// register = AuthController.register (auth.controller.ts:45-58; spec SP2
// §12.3 bước 2–13): thân của jsbody.From qua schemaDangKy (thứ tự field email
// → password → name) — lỗi ⇒ httpx.Fail: 400 với msg[0] của ValidationPipe,
// ErrEmailURI hay ErrThanQuaSau ⇒ 500 — trước mọi câu SQL. audit.NguonTu đọc
// TRƯỚC khi service chạy dưới context.WithoutCancel (A37: client ngắt không
// cắt ngang transaction, vẫn COMMIT). email, password, name lấy bằng
// ChuoiUTF8: email, password đã qua IsEmail và Matches nên không có surrogate
// lẻ; name có thể có, ghi DB thành U+FFFD như pg của Nest. 409 "Email đã tồn
// tại" là loiXungDot. 201 qua ghiPhat với "Đăng ký thành công" (tự đăng nhập).
// Response lỗi không có Set-Cookie.
func (h *handler) register(w http.ResponseWriter, r *http.Request) {
	than, err := schemaDangKy.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ng := audit.NguonTu(r)
	kq, err := h.svc.DangKy(context.WithoutCancel(r.Context()), than.Lay("email").ChuoiUTF8(),
		than.Lay("password").ChuoiUTF8(), than.Lay("name").ChuoiUTF8(), ng)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.ghiPhat(w, kq, msgDangKy)
}

// ghiPhat là phần 201 chung của refresh, login và register: Set-Cookie
// refreshToken (httpx.DatCookie, Expires từ MỘT lần đọc đồng hồ) rồi
// XSRF-TOKEN mới (authn.PhatCSRF, một lần đọc nữa) — đúng thứ tự
// setRefreshTokenCookie rồi csrf.issueToken của controller, sau mọi lần đọc
// của service — rồi {"success":true,"data":{"accessToken","permissions"},"msg":msg}.
func (h *handler) ghiPhat(w http.ResponseWriter, kq ketQuaPhat, msg string) {
	httpx.DatCookie(w, tenCookieRefresh, kq.Refresh, httpx.TuyChonCookie{
		MaxAgeMs: hanCookieRefreshMs,
		Path:     pathCookieRefresh,
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: "Lax",
	}, h.now())
	authn.PhatCSRF(w, h.secure, h.now(), h.sinhHex32)
	httpx.WriteCreated(w, duLieuPhat{AccessToken: kq.Access, Permissions: kq.Permissions}, msg)
}

// logout = AuthController.logout (auth.controller.ts:101-117; spec SP2 §5.5):
// user là của lượt JWT thứ hai. 201: xoá cookie refreshToken như
// res.clearCookie của Express 5 (giữ Path, HttpOnly, Secure, SameSite), xoá
// XSRF-TOKEN (authn.XoaCSRF), rồi {"success":true,"msg":"Đăng xuất thành công"}
// — không key data (handler Nest trả undefined).
func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	u, ok := authn.UserFrom(r.Context())
	if !ok {
		httpx.Fail(w, r, errKhongCoUser)
		return
	}
	ng := audit.NguonTu(r)
	if err := h.svc.DangXuat(context.WithoutCancel(r.Context()), u, ng); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.XoaCookie(w, tenCookieRefresh, httpx.TuyChonCookie{
		Path:     pathCookieRefresh,
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: "Lax",
	})
	authn.XoaCSRF(w)
	httpx.WriteCreatedKhongData(w, msgDangXuat)
}

// anonymize = AuthController.anonymizeUser (auth.controller.ts:118-128; spec SP2
// §13.2 bước 2–9), sau chuỗi guard ProtectedCSRF(JWTLai, Perm(user:anonymize)):
// idTho là param userId đã decode đúng một lần (DecodePathParams đầu chuỗi
// guard). Thân Undefined (không thân thật, Content-Type không phải JSON,
// urlencoded — ID-023) ⇒ 500 errThanUndefined như TypeError của `dto.reason`:
// sau mọi guard, trước SQL, thắng cả 404. Không thì service.AnDanh dưới
// context.WithoutCancel (A37); lỗi ⇒ httpx.Fail (404 loiKhongThay, còn lại
// 500). nil ⇒ 201 {"success":true,"data":{"message":"User <idTho>
// anonymized"},"msg":"Thao tác thành công"}. Không Set-Cookie; không
// X-RateLimit-* (RateLimit mặc định không ghi header).
func (h *handler) anonymize(w http.ResponseWriter, r *http.Request) {
	idTho := chi.URLParam(r, "userId")
	than := jsbody.From(r.Context())
	if than.Kieu() == jsbody.KieuUndefined {
		httpx.Fail(w, r, errThanUndefined)
		return
	}
	if err := h.svc.AnDanh(context.WithoutCancel(r.Context()), idTho, than); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, duLieuAnDanh{Message: msgDaAnDanh(idTho)}, httpx.DefaultOKMessage)
}

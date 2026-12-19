package authn

import (
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

const (
	// CSRFCookieName: csrf.constants.ts:1; httpOnly=false — frontend JS phải
	// đọc được (csrf.service.ts:15).
	CSRFCookieName = "XSRF-TOKEN"
	// CSRFHeaderName: csrf.constants.ts:2 ('x-xsrf-token'; HeaderNode không
	// phân biệt hoa thường).
	CSRFHeaderName = "X-XSRF-TOKEN"
	// MsgCSRF là message của ForbiddenException ở csrf.guard.ts:33 (corpus
	// testdata/csrf-node.jsonl và thân 403 sống của KS2 M4 §1.3). Message này
	// user-visible: 6 call site FE render e.response?.data?.msg qua toast.error
	// cho mọi lỗi không phải 401 (interceptors.ts).
	MsgCSRF = "CSRF token invalid or missing"
	// HanCSRFMs = CSRF_COOKIE_MAX_AGE_MS (csrf.constants.ts:4): 7 ngày, bằng
	// hạn refresh token.
	HanCSRFMs = 604800000
)

// csrfRequired khớp SAFE_METHODS của csrf.guard.ts:8 — GET/HEAD/OPTIONS
// (đọc, không đổi state) bỏ qua kiểm CSRF hoàn toàn. So đúng chữ như
// Set.has(req.method).
func csrfRequired(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// csrfMatch = CsrfService.verify (csrf.service.ts:29-37): rỗng ⇒ false; độ dài
// tính theo đơn vị UTF-16 (.length của chuỗi JS) khác ⇒ false; còn lại so
// constant-time byte UTF-8 (timingSafeEqual(Buffer.from(…)); byte dài khác
// nhau thì nó ném lỗi ⇒ false, ConstantTimeCompare trả 0). Hai chuỗi đọc từ
// HeaderNode/DocCookie luôn là UTF-8 hợp lệ không có surrogate, nên
// Buffer.from trùng byte Go. Bước so độ dài chỉ giữ hồ sơ thời gian như Nest
// (byte bằng nhau thì độ dài UTF-16 cũng bằng).
func csrfMatch(cookie, header string) bool {
	if cookie == "" || header == "" || doDaiUTF16(cookie) != doDaiUTF16(header) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie), []byte(header)) == 1
}

// doDaiUTF16 là .length của chuỗi JS: ký tự ngoài BMP tính 2.
func doDaiUTF16(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// CSRF thay CsrfGuard (csrf.guard.ts:16-35; spec SP2 §7.3, A24, A52):
// method ngoài GET/HEAD/OPTIONS thì
//   - cookie = httpx.DocCookie(r, "XSRF-TOKEN"): req.cookies của cookie-parser
//     (cookie đầu thắng, trim, bỏ nháy, decodeURIComponent khi có "%"), trừ
//     "j:<JSON>" mà Go giữ thô (ID-027); vắng ⇒ "";
//   - header = httpx.HeaderNode(r, "X-XSRF-TOKEN"): mọi dòng nối ", ", đọc
//     latin1 như req.headers của Node; vắng ⇒ "";
//   - qua khi csrfMatch; không qua ⇒ 403 MsgCSRF.
//
// Double-submit KHÔNG trạng thái (KS2 CS-C2): không gắn phiên hay user, cặp tự
// sinh khớp nhau vẫn qua. Vị trí trong chain (SAU JwtAuth và RateLimit, cuối 5
// guard toàn cục) do ADR-001 quyết định — xem
// docs/adr/001-thu-tu-middleware-chain.md, KHÔNG đổi vị trí ở đây mà không cập
// nhật ADR đó (đảo thứ tự đổi 401 thành 403 khi thiếu cả JWT lẫn CSRF).
func (v *Verifier) CSRF() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !csrfRequired(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			cookie, _ := httpx.DocCookie(r, CSRFCookieName)
			header, _ := httpx.HeaderNode(r, CSRFHeaderName)
			if !csrfMatch(cookie, header) {
				httpx.WriteErr(w, r, http.StatusForbidden, MsgCSRF)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// PhatCSRF = CsrfService.issueToken (csrf.service.ts:12-22): tok = sinh()
// (nil ⇒ Hex32NgauNhien: 32 byte crypto/rand, hex thường) rồi Set-Cookie
// "XSRF-TOKEN=<tok>; Max-Age=604800; Path=/; Expires=<now+7d>; [Secure; ]
// SameSite=Strict", không HttpOnly. secure = cfg.Env == "production" (A51).
// Gọi SAU Set-Cookie của refreshToken (auth.controller.ts:55-56, 71-72,
// 90-91); now do bên gọi đọc ngay trước — một lần đọc đồng hồ riêng, như
// Date.now() của res.cookie thứ hai.
func PhatCSRF(w http.ResponseWriter, secure bool, now time.Time, sinh func() string) {
	if sinh == nil {
		sinh = Hex32NgauNhien
	}
	httpx.DatCookie(w, CSRFCookieName, sinh(), httpx.TuyChonCookie{
		MaxAgeMs: HanCSRFMs,
		Path:     "/",
		Secure:   secure,
		SameSite: "Strict",
	}, now)
}

// XoaCSRF = CsrfService.clearToken (csrf.service.ts:24-26):
// "XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT" ở mọi môi
// trường — clearCookie chỉ nhận {path: '/'}, nên không Secure, không SameSite
// kể cả production.
func XoaCSRF(w http.ResponseWriter) {
	httpx.XoaCookie(w, CSRFCookieName, httpx.TuyChonCookie{Path: "/"})
}

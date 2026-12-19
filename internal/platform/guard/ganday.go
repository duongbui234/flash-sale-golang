package guard

import (
	"fmt"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// RecentAuth là RequireRecentAuthGuard cục bộ của Nest (lát 3e: mọi route ghi
// product, @UseGuards(JwtAuthGuard, RequireRecentAuthGuard, PoliciesGuard…)),
// kiểu Buoc, đặt SAU JWTLai và TRƯỚC Perm: GET session:<sid> lần thứ ba (sau
// hai lượt JwtAuthGuard), rồi authn.Verifier.KiemGanDay. Thu hồi ⇒ 401
// authn.MsgPhienThuHoi; quá 15 phút ⇒ 401 authn.MsgCanDangNhapLai; lỗi Redis
// hay phiên null ⇒ 500 qua httpx.Fail. User vắng (không tới được: luôn sau
// JWT) ⇒ 401 authn.MsgPhienKhongHopLe.
func RecentAuth() Buoc {
	return func(s Set) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, ok := authn.UserFrom(r.Context())
				if !ok || u == nil || u.SID == "" {
					httpx.WriteErr(w, r, http.StatusUnauthorized, authn.MsgPhienKhongHopLe)
					return
				}
				kq, err := s.Verifier.KiemGanDay(r.Context(), u.SID)
				if err != nil {
					httpx.Fail(w, r, fmt.Errorf("guard: RecentAuth: %w", err))
					return
				}
				switch kq {
				case authn.GanDayThuHoi:
					httpx.WriteErr(w, r, http.StatusUnauthorized, authn.MsgPhienThuHoi)
					return
				case authn.GanDayCanDangNhap:
					httpx.WriteErr(w, r, http.StatusUnauthorized, authn.MsgCanDangNhapLai)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
}

package guard

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Ownership là OwnershipGuard cục bộ của Nest + @CheckOwnership(loai)
// (ownership.guard.ts:18-59; lát 3e), kiểu Buoc, đặt SAU Perm: user vắng ⇒
// 403 MsgChuaDangNhapChu; role ADMIN (claim của token) ⇒ qua, không đọc DB;
// param "id" (đã decode) rỗng ⇒ 403 MsgThieuIDChu; s.Chu.LaChu lỗi ⇒ 500;
// false ⇒ 403 MsgKhongPhaiChu. Lúc dựng route: s.Chu nil ⇒ panic.
func Ownership(loai authz.LoaiTaiNguyen) Buoc {
	return func(s Set) func(http.Handler) http.Handler {
		if s.Chu == nil {
			panic("guard: Ownership cần Set.Chu (authz.KiemChu) — nối rbac.Module")
		}
		ck := s.Chu
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, ok := authn.UserFrom(r.Context())
				if !ok || u == nil {
					httpx.Fail(w, r, loiQuyen{authz.MsgChuaDangNhapChu})
					return
				}
				if u.Role == "ADMIN" {
					next.ServeHTTP(w, r)
					return
				}
				id := chi.URLParam(r, "id")
				if id == "" {
					httpx.Fail(w, r, loiQuyen{authz.MsgThieuIDChu})
					return
				}
				co, err := ck.LaChu(r.Context(), loai, u.ID, id)
				if err != nil {
					httpx.Fail(w, r, fmt.Errorf("guard: Ownership %s: %w", loai, err))
					return
				}
				if !co {
					httpx.Fail(w, r, loiQuyen{authz.MsgKhongPhaiChu})
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
}

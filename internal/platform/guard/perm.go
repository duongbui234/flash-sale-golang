package guard

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// errRoleNgoaiEnum: role của token không thuộc enum iam."Role" (ID-025). Chữ
// cố định, không mang role của token vào log.
var errRoleNgoaiEnum = errors.New("guard: Perm: role của token ngoài enum ADMIN/SELLER/USER (ID-025)")

// loiQuyen là 403 của PoliciesGuard (ForbiddenException(msg)) qua httpx.Fail:
// status từ httpx.ErrForbidden, msg là chuỗi đã chụp.
type loiQuyen struct{ msg string }

func (e loiQuyen) Error() string       { return "guard: Perm: " + e.msg }
func (e loiQuyen) Is(muc error) bool   { return muc == httpx.ErrForbidden }
func (e loiQuyen) UserMessage() string { return e.msg }

// Perm là PoliciesGuard cục bộ của Nest (@UseGuards(…, PoliciesGuard) +
// @RequirePermissions(ps…), policies.guard.ts:15-33; spec SP2 §8.2, §8.3,
// §13.1 M3; A21, ID-025), kiểu Buoc: ProtectedCSRF chạy nó SAU CSRF và sau
// JWTLai, nên 403 CSRF thắng lỗi quyền (không gọi Checker) và request bị 403
// Policies đã ZADD.
//
// Lúc dựng route: len(ps) == 0 ⇒ panic (Nest coi metadata rỗng là cho qua;
// route Go khai Perm() rỗng là lỗi nối dây); s.Quyen == nil ⇒ panic.
//
// Lúc chạy, với user của context (lượt JWT gần nhất):
//   - vắng ⇒ 403 authz.MsgChuaXacThuc (không route nào đạt được: Perm luôn
//     sau JWT);
//   - !authz.RoleHopLe(role) (claim vắng hay null thành "", chuỗi ngoài
//     enum) ⇒ 500 qua httpx.Fail, KHÔNG gọi Checker (ID-025: Nest gửi
//     SISMEMBER perms:<chuỗi> rồi 500, hay chạy tiếp khi role khuyết, NB-050);
//   - với từng p theo thứ tự khai: Checker lỗi ⇒ 500 (httpx.Fail, lỗi vào
//     slot cho AccessLog); false ⇒ 403 authz.MsgThieuQuyen(role, p), dừng
//     (AND, dừng ở quyền thiếu đầu tiên); đủ ⇒ next.
//
// 403 đi qua httpx.Fail với loiQuyen (Is(httpx.ErrForbidden), UserMessage()
// = msg): có X-Correlation-ID của middleware, không X-RateLimit-*. Role lấy
// từ token, không từ DB (NB-055).
func Perm(ps ...authz.Permission) Buoc {
	if len(ps) == 0 {
		panic("guard: Perm cần ít nhất một permission")
	}
	ps = append([]authz.Permission(nil), ps...)
	return func(s Set) func(http.Handler) http.Handler {
		if s.Quyen == nil {
			panic("guard: Perm cần Set.Quyen (authz.Checker) — nối routerDeps.Quyen hay rbac.Module")
		}
		ck := s.Quyen
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, ok := authn.UserFrom(r.Context())
				if !ok || u == nil {
					httpx.Fail(w, r, loiQuyen{authz.MsgChuaXacThuc})
					return
				}
				if !authz.RoleHopLe(u.Role) {
					httpx.Fail(w, r, errRoleNgoaiEnum)
					return
				}
				for _, p := range ps {
					co, err := ck.CoQuyen(r.Context(), u.Role, p)
					if err != nil {
						httpx.Fail(w, r, fmt.Errorf("guard: Perm %s: %w", p, err))
						return
					}
					if !co {
						httpx.Fail(w, r, loiQuyen{authz.MsgThieuQuyen(u.Role, p)})
						return
					}
				}
				next.ServeHTTP(w, r)
			})
		}
	}
}

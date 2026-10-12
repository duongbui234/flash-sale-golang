// internal/iam/rbac/coquyen.go
package rbac

import (
	"context"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Module là phần dữ liệu của PoliciesGuard: guard.Perm gọi CoQuyen qua
// authz.Checker (spec SP2 §8.2, §13.1 M2; ADR-004 §4).
var _ authz.Checker = (*Module)(nil)

// CoQuyen = enforcePermission (authz.service.ts:31-42; spec SP2 §8.2, §13.1
// M2, A25 phần kiểm quyền, A29):
//  1. SISMEMBER perms:<role> <p>; = 1 ⇒ true (không SQL, không ghi, không đặt
//     lại TTL).
//  2. = 0 — thiếu quyền HAY key vắng (hết hạn, bị DEL) — ⇒ m.dungLai(role):
//     MULTI; DEL; SADD k1 … kn; EXPIRE 3600; EXEC (ID-029; danh sách rỗng ⇒
//     không ghi), rồi SISMEMBER lần hai và trả kết quả lần đó.
//
// Hệ quả port nguyên (NB-049): mỗi lần role thiếu quyền (mỗi 403) đều dựng
// lại perms:<role> và đặt TTL về 3600. Không cache âm, không cache trong tiến
// trình: mỗi lần gọi đều hỏi Redis.
//
// Lỗi Redis hay SQL trả nguyên (bên gọi trả 500; Nest: await ném lên filter);
// lỗi ở bước dựng lại thì không SISMEMBER lần hai. Bên gọi bảo đảm
// authz.RoleHopLe(role) (guard.Perm trả 500 trước khi gọi, ID-025).
func (m *Module) CoQuyen(ctx context.Context, role string, p authz.Permission) (bool, error) {
	khoa := appredis.Keys.Perms(role)
	co, err := m.rdb.SIsMember(ctx, khoa, string(p)).Result()
	if err != nil {
		return false, err
	}
	if co {
		return true, nil
	}
	if err := m.dungLai(ctx, role, khoa); err != nil {
		return false, err
	}
	return m.rdb.SIsMember(ctx, khoa, string(p)).Result()
}

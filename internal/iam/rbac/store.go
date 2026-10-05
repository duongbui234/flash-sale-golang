// internal/iam/rbac/store.go
//
// Module iam/rbac là phần DỮ LIỆU của phân quyền (ADR-004 §4: authz →
// platform/authz cơ chế + iam/rbac dữ liệu): chủ iam.permissions,
// iam.role_permissions (db/ownership.yaml) và cache Redis perms:<role> dùng
// CHUNG với NestJS (AuthzService, authz.service.ts). Go chỉ đọc RBAC, không
// đồng bộ (spec SP2 A28): Nest vẫn ghi hai bảng và warm cache lúc boot.
//
// Lát 2a: QuyenCuaRole (= getPermissionsForRole; spec SP2 §8.1, A25, A29)
// cho mảng permissions của refresh. Phần kiểm quyền (CoQuyen, PoliciesGuard)
// ở lát 2c.
package rbac

import (
	"context"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
)

// khoQuyen là phần của iamdb.Queries mà rbac dùng — interface nhỏ không
// export (ADR-004 §5): unit test thay bằng kho giả để khoá thứ tự gọi theo
// chuỗi BFS mà không cần Postgres.
//
// KhoaQuyenCuaRole (db/query/iam/rbac.sql): khoá quyền trực tiếp của MỘT role
// theo rp.id; role ngoài enum iam."Role" ⇒ lỗi 22P02; 0 dòng ⇒ nil, không lỗi.
type khoQuyen interface {
	KhoaQuyenCuaRole(ctx context.Context, role string) ([]string, error)
}

var _ khoQuyen = (*iamdb.Queries)(nil)

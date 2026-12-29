// internal/iam/rbac/store.go
//
// Module iam/rbac là phần DỮ LIỆU của phân quyền (ADR-004 §4: authz →
// platform/authz cơ chế + iam/rbac dữ liệu): chủ iam.permissions,
// iam.role_permissions (db/ownership.yaml) và cache Redis perms:<role> dùng
// CHUNG với NestJS (AuthzService, authz.service.ts). Từ SP6 lát 4 Go tự đồng bộ
// hai bảng và làm nóng cache lúc boot (dongbo.go), thay spec SP2 A28.
//
// Lát 2a: QuyenCuaRole (= getPermissionsForRole; spec SP2 §8.1, A25, A29)
// cho mảng permissions của refresh. Phần kiểm quyền (CoQuyen, PoliciesGuard)
// ở lát 2c.
package rbac

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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

var (
	_ khoQuyen = (*iamdb.Queries)(nil)
	_ khoQuyen = khoCoHan{}
)

// khoCoHan là khoQuyen của production (New): lấy một kết nối từ pool, chờ lấy
// tối đa han (pg.HanLayKetNoi) như pg.Pool{connectionTimeoutMillis: 10_000}
// của Nest (prisma.service.ts:14-19) — pg-pool áp hạn đó cho mọi câu Prisma,
// kể cả hai câu của cacheRolePermissions — rồi chạy KhoaQuyenCuaRole trên kết
// nối đó dưới ctx gốc. Bên gọi (iam/auth, lát 2a Task 9) chạy dưới
// context.WithoutCancel (spec SP2 A37), nên không có hạn này thì request chờ
// pool cạn mãi; mở kết nối mới đã có ConnectTimeout của pool (pg.New). Hạn
// chỉ bọc Acquire, câu không hạn (như poolCoHan của search, spec SP1 §13.A2).
type khoCoHan struct {
	pool *pgxpool.Pool
	han  time.Duration
}

func (k khoCoHan) KhoaQuyenCuaRole(ctx context.Context, role string) ([]string, error) {
	ctxHan, huy := context.WithTimeout(ctx, k.han)
	c, err := k.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return nil, err
	}
	defer c.Release()
	return iamdb.New(c).KhoaQuyenCuaRole(ctx, role)
}

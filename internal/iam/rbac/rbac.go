// internal/iam/rbac/rbac.go
package rbac

import (
	"context"
	"log/slog"
	"slices"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// hanCachePerms = CACHE_TTL của AuthzService (60 * 60 giây,
// authz.service.ts:8): EXPIRE perms:<role> 3600 sau mỗi lần dựng lại.
const hanCachePerms = time.Hour

// capBac = ROLE_HIERARCHY của @flash-sale/shared-types (permissions.ts:280-283):
// cặp [cha, con], cha thừa hưởng mọi quyền của con.
var capBac = [][2]string{{"ADMIN", "SELLER"}, {"SELLER", "USER"}}

// QuyenCuaRole trả mảng permissions của role như getPermissionsForRole
// (authz.service.ts:47-57; spec SP2 §8.1, A25):
//  1. SMEMBERS perms:<role>; khác rỗng ⇒ trả đúng thứ tự Redis trả (set nhỏ
//     mã hoá listpack giữ thứ tự chèn).
//  2. Rỗng (vắng, hết hạn, hay bị DEL) ⇒ dựng lại (dungLai), rồi SMEMBERS lần
//     nữa và trả kết quả lần đó, kể cả khi nó rỗng.
//
// Không tắt dựng lại khi request là mirror (A29): nội dung giống Nest, lệnh
// idempotent. Kết quả không bao giờ nil: rỗng ⇒ []string{} (JSON "[]"). Lỗi
// Redis hay SQL trả nguyên (Nest: lỗi ném lên filter ⇒ 500); lỗi ở bước dựng
// lại thì không SMEMBERS lần hai, như await ném ở Nest.
func (m *Module) QuyenCuaRole(ctx context.Context, role string) ([]string, error) {
	khoa := appredis.Keys.Perms(role)
	ds, err := m.rdb.SMembers(ctx, khoa).Result()
	if err != nil {
		return nil, err
	}
	if len(ds) > 0 {
		return ds, nil
	}
	if err := m.dungLai(ctx, role, khoa); err != nil {
		return nil, err
	}
	ds, err = m.rdb.SMembers(ctx, khoa).Result()
	if err != nil {
		return nil, err
	}
	if ds == nil {
		ds = []string{}
	}
	return ds, nil
}

// dungLai = cacheRolePermissions (authz.service.ts:172-202; A29):
//   - mỗi role trong chuoiKeThua(role), theo thứ tự, chạy KhoaQuyenCuaRole
//     (ORDER BY rp.id, ID-030), gom vào một danh sách, trùng thì giữ lần gặp
//     đầu (như new Set(…) rồi Array.from);
//   - danh sách rỗng ⇒ không ghi gì (Nest không cache âm);
//   - khác rỗng ⇒ MULTI; DEL perms:<role>; SADD perms:<role> k1 … kn (một
//     lệnh); EXPIRE perms:<role> 3600; EXEC. Nest gửi DEL, SADD, EXPIRE rời
//     (ID-029): MULTI để Go không tự sinh khe DEL→SADD làm request khác thấy
//     key rỗng (NB-049). Nội dung, thứ tự chèn và TTL như Nest.
func (m *Module) dungLai(ctx context.Context, role, khoa string) error {
	var ds []string
	for _, r := range chuoiKeThua(role) {
		ks, err := m.kho.KhoaQuyenCuaRole(ctx, r)
		if err != nil {
			return err
		}
		for _, k := range ks {
			if !slices.Contains(ds, k) {
				ds = append(ds, k)
			}
		}
	}
	m.log.LogAttrs(ctx, slog.LevelDebug, "rbac.dung_lai_perms", slog.String("role", role), slog.Int("soQuyen", len(ds)))
	if len(ds) == 0 {
		return nil
	}
	thanhVien := make([]any, len(ds))
	for i, k := range ds {
		thanhVien[i] = k
	}
	_, err := m.rdb.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Del(ctx, khoa)
		p.SAdd(ctx, khoa, thanhVien...)
		p.Expire(ctx, khoa, hanCachePerms)
		return nil
	})
	return err
}

// chuoiKeThua trả role rồi các role con theo BFS trên capBac, như
// getInheritedRoles (authz.service.ts:221-236) nối sau role trực tiếp: ADMIN
// ⇒ ADMIN, SELLER, USER; SELLER ⇒ SELLER, USER; USER ⇒ USER; role khác ⇒ chỉ
// chính nó. Mỗi role con chỉ thêm một lần.
func chuoiKeThua(role string) []string {
	var keThua []string
	hang := []string{role}
	for len(hang) > 0 {
		hienTai := hang[0]
		hang = hang[1:]
		for _, c := range capBac {
			if c[0] == hienTai && !slices.Contains(keThua, c[1]) {
				keThua = append(keThua, c[1])
				hang = append(hang, c[1])
			}
		}
	}
	return append([]string{role}, keThua...)
}

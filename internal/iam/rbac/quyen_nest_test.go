package rbac

import "slices"

// quyenNest: mảng permissions của ba role theo NestJS, đúng thứ tự — oracle
// chung của fixture_test.go (fixture), store_integration_test.go (SQL) và
// test cache.
//
// Nguồn (KS2 M3 §1.2, §1.4; AZ-C5): AuthzService.getPermissionsForRole của
// dist (build 2026-10-03) chạy offline trên Prisma 7.8 thật, dòng trả theo thứ
// tự vật lý của DB dev (bằng chứng thô authz/probe-authz.out,
// db-rbac-physical-order.txt). USER còn trùng mảng chụp sống (spec SP2 §8.1;
// SMEMBERS perms:USER ở authz/redis-perms-before.txt). SELLER = 17 khoá của
// SELLER theo rp.id rồi 17 khoá USER chưa có, theo thứ tự USER. ADMIN = 63
// khoá theo rp.id của ADMIN.
//
// Nest 48d6b38 (NB-047, NB-048): AuthzService.onModuleInit của dist đã sửa chạy
// trên fixture cũ (sequence đặt ở max id như DB đã chạy) cấp id 125 cho
// payment:read-all, rp.id 203 cho ADMIN→payment:read-all và 204 cho
// USER→order:update — nên hai khoá này đứng CUỐI mảng ADMIN và USER (thứ tự
// rp.id), không ở vị trí trong PERMISSIONS hay ROLE_PERMISSIONS. SELLER không
// đổi: order:update vốn là quyền trực tiếp của SELLER.
var quyenNest = map[string][]string{
	"USER": {
		"product:read", "cart:read", "cart:create", "cart:update", "cart:delete", "order:read",
		"order:create", "payment:read", "payment:create", "flash-sale:join", "flash-sale:purchase",
		"notification:read", "notification:update", "notification_preference:manage",
		"review:create", "review:read:own", "review:update:own", "review:delete:own",
		"review:vote", "review:report", "voucher:read", "voucher:claim", "order:update",
	},
	"SELLER": {
		"product:read", "product:create", "product:update", "product:delete", "product:manage-sub",
		"product:image:manage", "shop:read", "shop:update", "upload:create", "order:update",
		"notification:read", "notification:update", "notification_preference:manage", "review:reply",
		"voucher:read", "voucher:create:shop", "voucher:manage:shop",
		"cart:read", "cart:create", "cart:update", "cart:delete", "order:read", "order:create",
		"payment:read", "payment:create", "flash-sale:join", "flash-sale:purchase", "review:create",
		"review:read:own", "review:update:own", "review:delete:own", "review:vote", "review:report",
		"voucher:claim",
	},
	"ADMIN": {
		"product:read", "product:create", "product:update", "product:delete", "product:manage-sub",
		"product:image:manage", "order:read", "order:create", "order:update", "order:delete",
		"cart:read", "cart:create", "cart:update", "cart:delete", "shop:read", "shop:create",
		"shop:update", "shop:delete", "category:read", "category:create", "category:update",
		"category:delete", "seller_application:read", "seller_application:create",
		"seller_application:update", "seller_application:delete", "upload:create", "payment:read",
		"payment:create", "payment:refund", "payment:audit", "refund:manage", "flash-sale:read",
		"flash-sale:create", "flash-sale:update", "flash-sale:delete", "flash-sale:schedule",
		"flash-sale:reconcile", "flash-sale:join", "flash-sale:purchase", "notification:read",
		"notification:update", "notification_preference:manage", "product-view:rebuild",
		"search:admin", "review:create", "review:read:own", "review:update:own", "review:delete:own",
		"review:report", "review:moderate", "review:vote", "review:reply", "voucher:read",
		"voucher:claim", "voucher:create:platform", "voucher:create:shop", "voucher:manage:shop",
		"voucher:manage:platform", "voucher:audit", "feature_flag:manage", "user:anonymize",
		"payment:read-all",
	},
}

// soQuyenTrucTiep: số dòng iam.role_permissions của mỗi role trên dev (KS2 M3
// §1.1: ADMIN 62, SELLER 17, USER 22; 101 dòng) sau khi Nest 48d6b38 đồng bộ
// thêm ADMIN→payment:read-all, USER→order:update: 63, 17, 23; 103 dòng.
var soQuyenTrucTiep = map[string]int{"ADMIN": 63, "SELLER": 17, "USER": 23}

// khoaThemSau: khoá của shared-types có SAU lần đồng bộ đầu của dev (Nest
// 48d6b38). syncPermissions upsert theo thứ tự PERMISSION_DEFS nhưng khoá cũ đã
// có id, nên khoá mới nhận id sau mọi id cũ (125). Thứ tự id trên dev = thứ tự
// PERMISSIONS với các khoá này chuyển xuống cuối.
var khoaThemSau = []string{"payment:read-all"}

// quyenThemSau: quyền trực tiếp (ROLE_PERMISSIONS) có SAU lần đồng bộ đầu của
// dev (Nest 48d6b38); syncAllRolePermissions chèn dòng còn thiếu sau mọi rp.id
// cũ. ADMIN ("__ALL__") theo thứ tự id của iam.permissions nên không khai ở
// đây; SELLER có order:update từ đầu.
var quyenThemSau = map[string][]string{"USER": {"order:update"}}

// theoThuTuNangCap: ds (thứ tự nguồn) với phần tử thuộc them chuyển xuống cuối,
// giữ thứ tự tương đối — thứ tự id mà đồng bộ của Nest cấp trên DB đã có dữ liệu.
func theoThuTuNangCap(ds, them []string) []string {
	var dau, cuoi []string
	for _, k := range ds {
		if slices.Contains(them, k) {
			cuoi = append(cuoi, k)
		} else {
			dau = append(dau, k)
		}
	}
	return append(dau, cuoi...)
}

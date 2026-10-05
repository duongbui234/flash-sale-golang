package rbac

// quyenNest: mảng permissions của ba role theo NestJS, đúng thứ tự — oracle
// chung của fixture_test.go (fixture), store_integration_test.go (SQL) và
// test cache.
//
// Nguồn (KS2 M3 §1.2, §1.4; AZ-C5): AuthzService.getPermissionsForRole của
// dist (build 2026-10-03) chạy offline trên Prisma 7.8 thật, dòng trả theo thứ
// tự vật lý của DB dev (bằng chứng thô authz/probe-authz.out,
// db-rbac-physical-order.txt). USER còn trùng mảng chụp sống (spec SP2 §8.1;
// SMEMBERS perms:USER ở authz/redis-perms-before.txt). SELLER = 17 khoá của
// SELLER theo rp.id rồi 17 khoá USER chưa có, theo thứ tự USER. ADMIN = 62
// khoá theo rp.id của ADMIN.
var quyenNest = map[string][]string{
	"USER": {
		"product:read", "cart:read", "cart:create", "cart:update", "cart:delete", "order:read",
		"order:create", "payment:read", "payment:create", "flash-sale:join", "flash-sale:purchase",
		"notification:read", "notification:update", "notification_preference:manage",
		"review:create", "review:read:own", "review:update:own", "review:delete:own",
		"review:vote", "review:report", "voucher:read", "voucher:claim",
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
	},
}

// soQuyenTrucTiep: số dòng iam.role_permissions của mỗi role trên dev (KS2 M3
// §1.1: ADMIN 62, SELLER 17, USER 22; 101 dòng).
var soQuyenTrucTiep = map[string]int{"ADMIN": 62, "SELLER": 17, "USER": 22}

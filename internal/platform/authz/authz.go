// Package authz là phần cơ chế của PoliciesGuard (spec SP2 §3.1, §8.2,
// §13.1 M1; ADR-004 §4: "auth · authz" = iam/auth · platform/authz (cơ chế)
// + iam/rbac (dữ liệu)): kiểu Permission với 63 hằng của
// @flash-sale/shared-types, RoleHopLe (enum iam."Role"), interface Checker mà
// iam/rbac cài, và hai thông điệp 403 của PoliciesGuard. Bước guard.Perm
// (platform/guard) dùng package này. Không SQL, không import bounded context.
//
// Hằng viết tay như shared-types của Nest (D14), đối chiếu bằng snapshot
// testdata/permissions-node.json do scripts/probe/p-permissions.mjs sinh từ
// dist của shared-types (TestPermission_KhopSharedTypes): tên hằng là đường
// dẫn trong PERMISSIONS viết CamelCase (PRODUCT_IMAGE.MANAGE ⇒
// ProductImageManage, REVIEW.READ_OWN ⇒ ReviewReadOwn), thứ tự khai = thứ tự
// PERMISSIONS = thứ tự id của iam.permissions. Shared-types đổi thì
// TestProbePermissions_TaiTaoSnapshot đỏ: sinh lại snapshot rồi sửa hằng.
package authz

import "context"

// Permission là một khoá quyền của shared-types (AppPermission), cũng là
// member của set perms:<role> trong Redis.
type Permission string

// 63 hằng, đúng thứ tự PERMISSIONS = extractKeys(PERMISSION_DEFS)
// (permissions.ts:29-200, :220).
const (
	ProductRead                  Permission = "product:read"
	ProductCreate                Permission = "product:create"
	ProductUpdate                Permission = "product:update"
	ProductDelete                Permission = "product:delete"
	ProductManageSub             Permission = "product:manage-sub"
	ProductImageManage           Permission = "product:image:manage"
	OrderRead                    Permission = "order:read"
	OrderCreate                  Permission = "order:create"
	OrderUpdate                  Permission = "order:update"
	OrderDelete                  Permission = "order:delete"
	CartRead                     Permission = "cart:read"
	CartCreate                   Permission = "cart:create"
	CartUpdate                   Permission = "cart:update"
	CartDelete                   Permission = "cart:delete"
	ShopRead                     Permission = "shop:read"
	ShopCreate                   Permission = "shop:create"
	ShopUpdate                   Permission = "shop:update"
	ShopDelete                   Permission = "shop:delete"
	CategoryRead                 Permission = "category:read"
	CategoryCreate               Permission = "category:create"
	CategoryUpdate               Permission = "category:update"
	CategoryDelete               Permission = "category:delete"
	SellerApplicationRead        Permission = "seller_application:read"
	SellerApplicationCreate      Permission = "seller_application:create"
	SellerApplicationUpdate      Permission = "seller_application:update"
	SellerApplicationDelete      Permission = "seller_application:delete"
	UploadCreate                 Permission = "upload:create"
	PaymentRead                  Permission = "payment:read"
	PaymentCreate                Permission = "payment:create"
	PaymentRefund                Permission = "payment:refund"
	PaymentAudit                 Permission = "payment:audit"
	PaymentReadAll               Permission = "payment:read-all" // NB-047, Nest 48d6b38
	RefundManage                 Permission = "refund:manage"
	FlashSaleRead                Permission = "flash-sale:read"
	FlashSaleCreate              Permission = "flash-sale:create"
	FlashSaleUpdate              Permission = "flash-sale:update"
	FlashSaleDelete              Permission = "flash-sale:delete"
	FlashSaleSchedule            Permission = "flash-sale:schedule"
	FlashSaleReconcile           Permission = "flash-sale:reconcile"
	FlashSaleJoin                Permission = "flash-sale:join"
	FlashSalePurchase            Permission = "flash-sale:purchase"
	NotificationRead             Permission = "notification:read"
	NotificationUpdate           Permission = "notification:update"
	NotificationPreferenceManage Permission = "notification_preference:manage"
	ProductViewRebuild           Permission = "product-view:rebuild"
	SearchAdmin                  Permission = "search:admin"
	ReviewCreate                 Permission = "review:create"
	ReviewReadOwn                Permission = "review:read:own"
	ReviewUpdateOwn              Permission = "review:update:own"
	ReviewDeleteOwn              Permission = "review:delete:own"
	ReviewReport                 Permission = "review:report"
	ReviewModerate               Permission = "review:moderate"
	ReviewVote                   Permission = "review:vote"
	ReviewReply                  Permission = "review:reply"
	VoucherRead                  Permission = "voucher:read"
	VoucherClaim                 Permission = "voucher:claim"
	VoucherCreatePlatform        Permission = "voucher:create:platform"
	VoucherCreateShop            Permission = "voucher:create:shop"
	VoucherManageShop            Permission = "voucher:manage:shop"
	VoucherManagePlatform        Permission = "voucher:manage:platform"
	VoucherAudit                 Permission = "voucher:audit"
	FeatureFlagManage            Permission = "feature_flag:manage"
	UserAnonymize                Permission = "user:anonymize" // permissions.ts:194-199
)

// TatCa: 63 hằng trên, đúng thứ tự PERMISSIONS. Trên DB dựng mới đây cũng là
// thứ tự id của iam.permissions; DB nâng cấp (dev, fixture rbac.sql) cấp id
// cho khoá thêm sau (payment:read-all, Nest 48d6b38) sau mọi id cũ —
// TestFixtureRBAC_KhopSharedTypes của iam/rbac khoá phía fixture.
var TatCa = []Permission{
	ProductRead, ProductCreate, ProductUpdate, ProductDelete, ProductManageSub, ProductImageManage,
	OrderRead, OrderCreate, OrderUpdate, OrderDelete, CartRead, CartCreate, CartUpdate, CartDelete, ShopRead,
	ShopCreate, ShopUpdate, ShopDelete, CategoryRead, CategoryCreate, CategoryUpdate, CategoryDelete,
	SellerApplicationRead, SellerApplicationCreate, SellerApplicationUpdate, SellerApplicationDelete,
	UploadCreate, PaymentRead, PaymentCreate, PaymentRefund, PaymentAudit, PaymentReadAll, RefundManage,
	FlashSaleRead, FlashSaleCreate, FlashSaleUpdate, FlashSaleDelete, FlashSaleSchedule, FlashSaleReconcile,
	FlashSaleJoin, FlashSalePurchase, NotificationRead, NotificationUpdate, NotificationPreferenceManage,
	ProductViewRebuild, SearchAdmin, ReviewCreate, ReviewReadOwn, ReviewUpdateOwn, ReviewDeleteOwn,
	ReviewReport, ReviewModerate, ReviewVote, ReviewReply, VoucherRead, VoucherClaim, VoucherCreatePlatform,
	VoucherCreateShop, VoucherManageShop, VoucherManagePlatform, VoucherAudit, FeatureFlagManage,
	UserAnonymize,
}

// RoleHopLe: role ∈ enum iam."Role" {ADMIN, SELLER, USER}, so đúng chữ
// (không gập hoa thường, không cắt khoảng trắng). guard.Perm xét trước khi
// gọi Checker: ngoài enum (kể cả claim role vắng hay null, Go đọc thành "")
// ⇒ 500, không SISMEMBER (spec SP2 §8.3, A21, ID-025).
func RoleHopLe(role string) bool {
	switch role {
	case "ADMIN", "SELLER", "USER":
		return true
	}
	return false
}

// Checker là phần dữ liệu của PoliciesGuard = AuthzService.enforcePermission
// (authz.service.ts:31-42): role có quyền p không. iam/rbac cài (CoQuyen,
// lát 2c Task 3); lỗi Redis hay SQL ⇒ error (guard.Perm trả 500). Bên gọi bảo
// đảm RoleHopLe(role).
type Checker interface {
	CoQuyen(ctx context.Context, role string, p Permission) (bool, error)
}

// MsgThieuQuyen là thông điệp 403 khi role thiếu p (policies.guard.ts:29:
// `Permission denied: ${user.role} lacks '${permission}'`).
func MsgThieuQuyen(role string, p Permission) string {
	return "Permission denied: " + role + " lacks '" + string(p) + "'"
}

// MsgChuaXacThuc là thông điệp 403 khi route có permission mà request không
// có user (policies.guard.ts:24). Không route nào đạt được: guard.Perm luôn
// đứng sau JWT.
const MsgChuaXacThuc = "User not authenticated"

// LoaiTaiNguyen là đối số của @CheckOwnership(...) (check-ownership.decorator.ts):
// OwnershipGuard chọn strategy theo nó (ownership.guard.ts:62-80).
type LoaiTaiNguyen string

// TaiNguyenSanPham: @CheckOwnership('product') ⇒ ProductOwnershipStrategy.
const TaiNguyenSanPham LoaiTaiNguyen = "product"

// KiemChu là strategy của OwnershipGuard: userID có sở hữu tài nguyên id
// không (checkOwnership(user.id, resourceId)). id là param THÔ đã decode.
// iam/rbac hiện thực (đọc chéo catalog, db/ownership.yaml).
type KiemChu interface {
	LaChu(ctx context.Context, loai LoaiTaiNguyen, userID, id string) (bool, error)
}

// Thông điệp 403 của OwnershipGuard (ownership.guard.ts).
const (
	MsgChuaDangNhapChu = "Tài khoản chưa đăng nhập"
	MsgThieuIDChu      = "Thiếu ID tài nguyên để kiểm tra ownership"
	MsgKhongPhaiChu    = "Bạn không có quyền sở hữu tài nguyên này"
)

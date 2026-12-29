package notification

// loaiTatCa, kenhTatCa theo thứ tự Object.values của enum Prisma: GET tuỳ chọn trả đủ
// 17 × 3 theo thứ tự này.
var (
	loaiTatCa = []string{"ORDER_PLACED", "ORDER_PAID", "ORDER_SHIPPED", "ORDER_DELIVERED", "ORDER_CANCELLED", "PAYMENT_FAILED",
		"REFUND_REQUESTED", "REFUND_APPROVED", "SELLER_APPLICATION_APPROVED", "SELLER_APPLICATION_REJECTED", "SELLER_NEW_ORDER",
		"FLASH_SALE_REMINDER", "FLASH_SALE_CHECKOUT_READY", "REVIEW_REMINDER", "REVIEW_CREATED_SELLER", "REVIEW_REPLIED_BUYER",
		"REVIEW_FLAGGED_ADMIN"}
	kenhTatCa = []string{kenhTrongApp, kenhEmail, kenhSocket}
)

const (
	kenhTrongApp = "IN_APP"
	kenhEmail    = "EMAIL"
	kenhSocket   = "SOCKET"
)

// macDinhBat là defaultEnabled (mappings/default-preferences.ts): mọi kênh bật, trừ email
// của hai loại nhắc.
func macDinhBat(loai, kenh string) bool {
	return kenh != kenhEmail || (loai != "FLASH_SALE_REMINDER" && loai != "REVIEW_REMINDER")
}

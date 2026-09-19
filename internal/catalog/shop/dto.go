// internal/catalog/shop/dto.go
package shop

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Shop là data của GET /api/v1/shops/{id} (spec SP1 §11.A): getPublicShop trả
// NGUYÊN dòng Prisma (shop.service.ts:125-129), nên 9 field theo ĐÚNG thứ tự
// model Prisma (prisma/models/catalog/shop.prisma).
//
//   - OwnerID lộ ra ngoài: hợp đồng đóng băng, không tự ẩn.
//   - Description, LogoURL: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - Status, Deleted: số nguyên (Prisma Int), không phải boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Shop struct {
	ID          uuid.UUID  `json:"id"`
	OwnerID     uuid.UUID  `json:"ownerId"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	LogoURL     *string    `json:"logoUrl"`
	Status      int32      `json:"status"`
	Deleted     int32      `json:"deleted"`
	CreatedAt   httpx.Time `json:"createdAt"`
	UpdatedAt   httpx.Time `json:"updatedAt"`
}

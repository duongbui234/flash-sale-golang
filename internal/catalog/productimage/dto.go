// internal/catalog/productimage/dto.go
package productimage

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Image là một phần tử data của GET /api/v1/products/{productId}/images (spec
// SP1 §11.A): list() trả NGUYÊN dòng Prisma (product-image.service.ts:35-41),
// nên 8 field theo ĐÚNG thứ tự model Prisma (KS1b mảng images §2).
//
//   - Alt: KHÔNG omitempty — Prisma String? trả null, key vẫn có mặt.
//   - Position: số nguyên (Prisma Int); IsMain: boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Image struct {
	ID        uuid.UUID  `json:"id"`
	ProductID uuid.UUID  `json:"productId"`
	URL       string     `json:"url"`
	Alt       *string    `json:"alt"`
	Position  int32      `json:"position"`
	IsMain    bool       `json:"isMain"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}

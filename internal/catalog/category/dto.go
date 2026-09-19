// internal/catalog/category/dto.go
package category

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Node là một category trong cây của GET /api/v1/categories/tree (spec SP1
// §9.1): 10 field theo ĐÚNG thứ tự model Prisma (prisma/models/catalog/
// category.prisma) — `{ ...row, children: [] }` của category.service.ts giữ
// thứ tự đó — rồi children.
//
//   - IconURL, ParentID: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - CreatedAt, UpdatedAt: httpx.Time (spec gốc §5.2 ①) — TIMESTAMP(3) hiểu
//     là UTC, in "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
//   - Children: luôn khởi tạo []*Node{} nên lá ra [] chứ không phải null.
//     Con trỏ giữ ngữ nghĩa tham chiếu của JS: node đã gắn vào cha vẫn nhận
//     thêm con ở các vòng sau.
type Node struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	IconURL   *string    `json:"iconUrl"`
	Level     int32      `json:"level"`
	Position  int32      `json:"position"`
	ParentID  *uuid.UUID `json:"parentId"`
	IsActive  bool       `json:"isActive"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
	Children  []*Node    `json:"children"`
}

// Category là một phần tử của GET /api/v1/categories/{id}/breadcrumb (spec
// SP1 §11.A): getBreadcrumb trả NGUYÊN dòng Prisma `c.ancestor`
// (category.service.ts:119), nên đúng 10 field của Node — cùng thứ tự, cùng
// tag, cùng quy ước null/httpx.Time — và KHÔNG có children. Breadcrumb là
// []*Category: phần tử nil ra null như ancestor undefined của Nest.
type Category struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	IconURL   *string    `json:"iconUrl"`
	Level     int32      `json:"level"`
	Position  int32      `json:"position"`
	ParentID  *uuid.UUID `json:"parentId"`
	IsActive  bool       `json:"isActive"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}

// Descendant là một phần tử của GET /api/v1/categories/{id}/descendants (spec
// SP1 §11.A): `{ ...c.descendant, depth: c.depth }` của category.service.ts:99
// — 10 field của Category rồi depth ở CUỐI. Embed CON TRỎ: descendant mất ở
// Q2 (bị xoá giữa hai query) thì Category nil và encoding/json bỏ qua mọi
// field nhúng, ra đúng {"depth":n} như spread undefined của Nest (KS1b §6.3,
// đã probe).
type Descendant struct {
	*Category
	Depth int32 `json:"depth"`
}

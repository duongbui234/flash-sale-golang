// internal/catalog/category/service.go
package category

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
type store interface {
	ListCategoriesForTree(ctx context.Context) ([]catalogdb.CatalogCategory, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// Tree port nguyên CategoryService.getTree() (category.service.ts:69-91).
// Lỗi query đi thẳng lên (Prisma ném lỗi thô ⇒ 500).
func (s *service) Tree(ctx context.Context) ([]*Node, error) {
	rows, err := s.q.ListCategoriesForTree(ctx)
	if err != nil {
		return nil, fmt.Errorf("liệt kê category cho cây: %w", err)
	}
	return dungCay(rows), nil
}

// dungCay: đúng thuật toán 2 lượt của Nest.
//   - Lượt 1: map id → node (children rỗng) cho MỌI dòng.
//   - Lượt 2: duyệt THEO THỨ TỰ HÀNG; có parentId và cha tồn tại thì gắn vào
//     children của cha, còn lại (kể cả cha không tồn tại) thành root.
//
// Hệ quả đã kiểm bằng probe (scripts/probe/p-category-tree.mjs): node trong
// chu trình cha–con luôn có cha nên không bao giờ thành root, và từ root không
// đi tới được chu trình — chu trình cùng nhánh treo dưới nó biến mất khỏi
// kết quả, không lỗi. Không đệ quy, nên dữ liệu hỏng cũng không làm tràn stack.
func dungCay(rows []catalogdb.CatalogCategory) []*Node {
	theoID := make(map[uuid.UUID]*Node, len(rows))
	for _, r := range rows {
		theoID[r.ID] = &Node{
			ID: r.ID, Name: r.Name, Slug: r.Slug, IconURL: r.IconUrl,
			Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
			CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
			Children: []*Node{},
		}
	}
	roots := []*Node{}
	for _, r := range rows {
		n := theoID[r.ID]
		if r.ParentID != nil {
			if cha, co := theoID[*r.ParentID]; co {
				cha.Children = append(cha.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	return roots
}

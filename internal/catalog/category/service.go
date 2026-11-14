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
	ListBreadcrumbClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
	ListDescendantClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
	ListCategoriesByIDs(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogCategory, error)
}

type service struct {
	q   store
	ghi *cauHinhGhi // đường ghi (SP3 lát 3a); nil ở test chỉ đọc
}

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

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errCategoryKhongTonTai: NotFoundException('Category không tồn tại') của
// category.service.ts:118 (KS1b bản sửa C4, đã probe).
const errCategoryKhongTonTai = loiKhongTimThay("Category không tồn tại")

// Breadcrumb port CategoryService.getBreadcrumb (category.service.ts:112-120),
// đúng hai query như Prisma `include` (KS1b mảng Category §2, bản sửa C1):
//   - Q1 closure theo descendant_id, depth DESC. id là chuỗi NGUYÊN (đã decode
//     một lần bởi DecodePathParams): PG uuid_in quyết định hợp lệ, id rác ra
//     22P02 ⇒ 500 như Nest (spec §11.A — không uuid.Parse).
//   - Q1 rỗng ⇒ 404 "Category không tồn tại". Nest vẫn chạy Q2 `IN (NULL)`
//     trước khi ném; Go bỏ Q2 vì không quan sát được qua HTTP.
//   - Q2 lấy category theo các ancestor id; thứ tự output lấy từ Q1 (Nest map
//     theo closures), KHÔNG sort trong Go. Ancestor có ở Q1 mà mất ở Q2 (bị
//     xoá giữa hai query — Nest không chạy chung transaction) ⇒ phần tử nil,
//     JSON null như Nest.
func (s *service) Breadcrumb(ctx context.Context, id string) ([]*Category, error) {
	closures, err := s.q.ListBreadcrumbClosures(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("closure của breadcrumb: %w", err)
	}
	if len(closures) == 0 {
		return nil, errCategoryKhongTonTai
	}
	ids := make([]uuid.UUID, len(closures))
	for i, c := range closures {
		ids[i] = c.AncestorID
	}
	rows, err := s.q.ListCategoriesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("category của breadcrumb: %w", err)
	}
	theoID := make(map[uuid.UUID]*Category, len(rows))
	for _, r := range rows {
		theoID[r.ID] = taoCategory(r)
	}
	out := make([]*Category, len(closures))
	for i, c := range closures {
		out[i] = theoID[c.AncestorID]
	}
	return out, nil
}

// Descendants port CategoryService.getDescendants (category.service.ts:93-100;
// controller không truyền includeSelf nên depth > 0), đúng hai query như
// Prisma `include` (KS1b mảng Category §2, bản sửa C1):
//   - Q1 closure theo ancestor_id, depth ASC, id là chuỗi NGUYÊN như
//     Breadcrumb. Thứ tự các dòng cùng depth do PG quyết định (quicksort trên
//     seq scan) và output giữ NGUYÊN thứ tự đó: KHÔNG sort, KHÔNG tie-break
//     trong Go (KS1b C3 — cùng dạng SQL thì ra y hệt Nest trên cùng DB).
//   - Q1 rỗng (lá, hoặc id không có closure) ⇒ 200 với [] — không 404. Nest
//     vẫn chạy Q2 `IN (NULL)`; Go bỏ Q2 vì không quan sát được qua HTTP. Luôn
//     trả slice khác nil để JSON ra [] chứ không phải null.
//   - Q2 lấy category theo các descendant id; descendant có ở Q1 mà mất ở Q2
//     ⇒ Category nil, JSON chỉ còn {"depth":n} như Nest.
func (s *service) Descendants(ctx context.Context, id string) ([]Descendant, error) {
	closures, err := s.q.ListDescendantClosures(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("closure của descendants: %w", err)
	}
	if len(closures) == 0 {
		return []Descendant{}, nil
	}
	ids := make([]uuid.UUID, len(closures))
	for i, c := range closures {
		ids[i] = c.DescendantID
	}
	rows, err := s.q.ListCategoriesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("category của descendants: %w", err)
	}
	theoID := make(map[uuid.UUID]*Category, len(rows))
	for _, r := range rows {
		theoID[r.ID] = taoCategory(r)
	}
	out := make([]Descendant, len(closures))
	for i, c := range closures {
		out[i] = Descendant{Category: theoID[c.DescendantID], Depth: c.Depth}
	}
	return out, nil
}

// taoCategory đổi một dòng sqlc sang DTO 10 field.
func taoCategory(r catalogdb.CatalogCategory) *Category {
	return &Category{
		ID: r.ID, Name: r.Name, Slug: r.Slug, IconURL: r.IconUrl,
		Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}
}

// internal/catalog/category/service_ghi.go
//
// Bốn thao tác ghi của category (SP3 lát 3a, spec SP3 §5–§6): port
// CategoryService.create/update/move/delete (category.service.ts:26-66,
// 122-224), cùng thứ tự kiểm, cùng message, cùng câu SQL. Ngoại lệ có chủ
// đích duy nhất: ID-038 — khoá cây category trong transaction của create và
// move rồi kiểm lại bên trong (spec SP3 §6.4).
package category

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// khoaCayCategory: chuỗi literal của khoá advisory toàn cây (ID-038), hash
// phía server.
const khoaCayCategory = "catalog.category_tree"

// Message nguyên văn của category.service.ts (KS3 M1 §1.4).
const (
	errSlugTonTai        = loiXungDot("Slug đã tồn tại")
	errParentKhongTonTai = loiKhongTimThay("Parent category không tồn tại")
	errChaMoiKhongTonTai = loiKhongTimThay("Parent mới không tồn tại")
	errChaLaChinhNo      = loiYeuCauSai("Không thể chuyển category thành parent của chính nó")
	errChaTrongCayCon    = loiYeuCauSai("New parent nằm trong subtree của category này")
	errConCategoryCon    = loiXungDot("Category còn category con, xoá chúng trước")
)

// loiXungDot là ConflictException (409) kèm message nguyên văn.
type loiXungDot string

func (e loiXungDot) Error() string        { return string(e) }
func (e loiXungDot) Is(target error) bool { return target == httpx.ErrConflict }
func (e loiXungDot) UserMessage() string  { return string(e) }

// loiYeuCauSai là BadRequestException (400) kèm message nguyên văn.
type loiYeuCauSai string

func (e loiYeuCauSai) Error() string        { return string(e) }
func (e loiYeuCauSai) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiYeuCauSai) UserMessage() string  { return string(e) }

// Truong là một field thân sau ValidationPipe: vắng (Co false), null (Co và
// Null), hay có giá trị V.
type Truong[T any] struct {
	Co, Null bool
	V        T
}

// coGiaTri: field có mặt và khác null (JS: `!== undefined && !== null`).
func (t Truong[T]) coGiaTri() bool { return t.Co && !t.Null }

// conTro: nil khi vắng hay null, &V khi có giá trị — cột nullable của Prisma
// (undefined bỏ qua, null ghi NULL đều ra NULL ở INSERT).
func (t Truong[T]) conTro() *T {
	if !t.coGiaTri() {
		return nil
	}
	v := t.V
	return &v
}

// TaoCategory là CreateCategoryDto đã qua schemaTao.
type TaoCategory struct {
	Name, Slug        string
	ParentID, IconURL Truong[string]
	Position          Truong[int64]
	IsActive          Truong[bool]
}

// SuaCategory là UpdateCategoryDto đã qua schemaSua.
type SuaCategory struct {
	Name, Slug, IconURL Truong[string]
	Position            Truong[int64]
	IsActive            Truong[bool]
}

func (in SuaCategory) rong() bool {
	return !in.Name.Co && !in.Slug.Co && !in.IconURL.Co && !in.Position.Co && !in.IsActive.Co
}

// cauHinhGhi là phụ thuộc của đường ghi: pool (transaction có hạn), đồng hồ
// (Prisma @default(now())/@updatedAt), hạn transaction theo NODE_ENV (ID-035).
type cauHinhGhi struct {
	pool *pgxpool.Pool
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
}

// luc: đồng hồ tiêm, UTC, cắt về ms (Prisma gửi Date ms; cột timestamp(3)
// của PG làm tròn phần dư).
func (g *cauHinhGhi) luc() time.Time { return g.now().UTC().Truncate(time.Millisecond) }

// voiKetNoi chạy f trên một kết nối của pool, chờ lấy tối đa pg.HanLayKetNoi
// (connectionTimeoutMillis 10 s của pool Nest): các câu ngoài transaction.
func (g *cauHinhGhi) voiKetNoi(ctx context.Context, f func(q *catalogdb.Queries) error) error {
	ctxHan, huy := context.WithTimeout(ctx, pg.HanLayKetNoi)
	c, err := g.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return err
	}
	defer c.Release()
	return f(catalogdb.New(c))
}

// trongTx chạy f trong transaction có hạn (ID-035), câu đầu là khoá cây
// (ID-038). f nhận ctx có hạn của transaction (dùng nó cho MỌI câu). f lỗi
// ⇒ ROLLBACK; không lỗi ⇒ COMMIT.
func (g *cauHinhGhi) trongTx(ctx context.Context, f func(ctx context.Context, q *catalogdb.Queries) error) error {
	return g.trongTxC(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error { return f(ctx, q) })
}

// trongTxC như trongTx nhưng f nhận thêm pgx.Tx (outbox.Ghi cần DBTX của tx).
func (g *cauHinhGhi) trongTxC(ctx context.Context, f func(ctx context.Context, q *catalogdb.Queries, c pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, g.pool, g.han, g.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, func(ctxHan context.Context, c pgx.Tx) error {
		if err := pg.AdvisoryXactLock(ctxHan, c, khoaCayCategory); err != nil {
			return err
		}
		return f(ctxHan, catalogdb.New(c), c)
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tim: findUnique — (dòng, true, nil) hay (_, false, nil) khi không có.
func tim(ctx context.Context, q *catalogdb.Queries, id string) (catalogdb.CatalogCategory, bool, error) {
	r, err := q.GetCategoryByIDText(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// Create port create (category.service.ts:26-66). Thứ tự: slug (409), parent
// truthy (404), rồi transaction: khoá cây, kiểm lại parent (ID-038), INSERT
// (level = level parent + 1, đọc sau khoá), closure tự trỏ, chép closure của
// parent. parentId "" (falsy) không đi nhánh parent mà vào INSERT ⇒ 22P02.
// position null ⇒ 0, isActive null ⇒ true (`??` của JS).
func (s *service) Create(ctx context.Context, in TaoCategory) (*Category, error) {
	g := s.ghi
	coParent := in.ParentID.coGiaTri() && in.ParentID.V != ""
	if err := g.voiKetNoi(ctx, func(q *catalogdb.Queries) error {
		if _, err := q.GetCategoryBySlug(ctx, in.Slug); err == nil {
			return errSlugTonTai
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if coParent {
			if _, co, err := tim(ctx, q, in.ParentID.V); err != nil {
				return err
			} else if !co {
				return errParentKhongTonTai
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var pos int64
	if in.Position.coGiaTri() {
		pos = in.Position.V
	}
	active := true
	if in.IsActive.coGiaTri() {
		active = in.IsActive.V
	}
	var row catalogdb.CatalogCategory
	err := g.trongTx(ctx, func(ctx context.Context, q *catalogdb.Queries) error {
		level := int32(0)
		if coParent {
			p, co, err := tim(ctx, q, in.ParentID.V)
			if err != nil {
				return err
			}
			if !co {
				return errParentKhongTonTai
			}
			level = p.Level + 1
		}
		var err error
		row, err = q.InsertCategory(ctx, catalogdb.InsertCategoryParams{
			Name: in.Name, Slug: in.Slug, IconUrl: in.IconURL.conTro(), Position: pos, IsActive: active,
			ParentID: in.ParentID.conTro(), Level: level, Luc: g.luc(),
		})
		if err != nil {
			return err
		}
		id := row.ID.String()
		if err := q.InsertSelfClosure(ctx, id); err != nil {
			return err
		}
		if coParent {
			return q.CopyParentClosures(ctx, catalogdb.CopyParentClosuresParams{NewID: id, ParentID: in.ParentID.V})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return taoCategory(row), nil
}

// Update port update (category.service.ts:122-133): tồn tại (404), slug
// truthy khác slug hiện tại thì kiểm trùng (409), rồi một UPDATE chỉ các cột
// có trong thân. Thân rỗng ⇒ không UPDATE, trả dòng hiện có (Prisma).
func (s *service) Update(ctx context.Context, id string, in SuaCategory) (*Category, error) {
	g := s.ghi
	var row catalogdb.CatalogCategory
	err := g.voiKetNoi(ctx, func(q *catalogdb.Queries) error {
		cur, co, err := tim(ctx, q, id)
		if err != nil {
			return err
		}
		if !co {
			return errCategoryKhongTonTai
		}
		if in.Slug.coGiaTri() && in.Slug.V != "" && in.Slug.V != cur.Slug {
			if _, err := q.GetCategoryBySlug(ctx, in.Slug.V); err == nil {
				return errSlugTonTai
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if in.rong() {
			row = cur
			return nil
		}
		row, err = q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{
			SetName: in.Name.Co, Name: in.Name.conTro(),
			SetSlug: in.Slug.Co, Slug: in.Slug.conTro(),
			SetIconUrl: in.IconURL.Co, IconUrl: in.IconURL.conTro(),
			SetPosition: in.Position.Co, Position: in.Position.conTro(),
			SetIsActive: in.IsActive.Co, IsActive: in.IsActive.conTro(),
			Luc: g.luc(), ID: id,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return taoCategory(row), nil
}

// kiemChuyen là chuỗi kiểm của move (category.service.ts:136-149): node tồn
// tại, newParentId === id (so chuỗi, phân biệt hoa thường — NB ứng viên f),
// rồi khi newParentId truthy: không nằm trong cây con, parent mới tồn tại.
// Chạy hai lần: ngoài transaction như Nest, và lại sau khoá cây (ID-038).
func kiemChuyen(ctx context.Context, q *catalogdb.Queries, id string, cha Truong[string]) error {
	if _, co, err := tim(ctx, q, id); err != nil {
		return err
	} else if !co {
		return errCategoryKhongTonTai
	}
	if cha.coGiaTri() && cha.V == id {
		return errChaLaChinhNo
	}
	if cha.coGiaTri() && cha.V != "" {
		con, err := q.IsDescendant(ctx, catalogdb.IsDescendantParams{Ancestor: id, Descendant: cha.V})
		if err != nil {
			return err
		}
		if con {
			return errChaTrongCayCon
		}
		if _, co, err := tim(ctx, q, cha.V); err != nil {
			return err
		} else if !co {
			return errChaMoiKhongTonTai
		}
	}
	return nil
}

// Move port move (category.service.ts:135-221 tại Nest 475ac71). Thân rỗng
// hay null ⇒ chuyển thành root; newParentId "" bỏ qua các kiểm (falsy) nhưng
// parentId "" vào UPDATE ⇒ 22P02 ⇒ ROLLBACK ⇒ 500. updated_at của cây con =
// NOW() server (MoveRecomputeLevels), của node = đồng hồ client
// (MoveSetParent). Sau đó (commit ab2a4b5) dựng lại product_view.category_path
// của cây con và ghi một event outbox SearchSync/category.moved cho cả cây,
// cùng tx.
func (s *service) Move(ctx context.Context, id string, cha Truong[string]) (*Category, error) {
	g := s.ghi
	if err := g.voiKetNoi(ctx, func(q *catalogdb.Queries) error { return kiemChuyen(ctx, q, id, cha) }); err != nil {
		return nil, err
	}
	var row catalogdb.CatalogCategory
	err := g.trongTxC(ctx, func(ctx context.Context, q *catalogdb.Queries, c pgx.Tx) error {
		if err := kiemChuyen(ctx, q, id, cha); err != nil {
			return err
		}
		if err := q.MoveDeleteOuterClosures(ctx, id); err != nil {
			return err
		}
		if cha.coGiaTri() && cha.V != "" {
			if err := q.MoveInsertCrossClosures(ctx, catalogdb.MoveInsertCrossClosuresParams{NewParentID: cha.V, ID: id}); err != nil {
				return err
			}
		}
		if err := q.MoveRecomputeLevels(ctx, id); err != nil {
			return err
		}
		if err := q.MoveSetParent(ctx, catalogdb.MoveSetParentParams{ParentID: cha.conTro(), Luc: g.luc(), ID: id}); err != nil {
			return err
		}
		if err := q.MoveRebuildCategoryPath(ctx, id); err != nil {
			return err
		}
		if err := outbox.Ghi(ctx, c, suKienCategoryMoved(id), g.luc()); err != nil {
			return err
		}
		var err error
		row, err = q.GetCategoryByIDText(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return taoCategory(row), nil
}

// Delete port delete (category.service.ts:196-224): tồn tại (404), product
// sống (409 kèm số), con (409), DELETE — không transaction như Nest. Trả id
// THÔ từ path (`return { id }`, NB ứng viên h).
func (s *service) Delete(ctx context.Context, id string) (string, error) {
	err := s.ghi.voiKetNoi(ctx, func(q *catalogdb.Queries) error {
		if _, co, err := tim(ctx, q, id); err != nil {
			return err
		} else if !co {
			return errCategoryKhongTonTai
		}
		n, err := q.CountLiveProducts(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return loiXungDot(fmt.Sprintf("Category còn %d sản phẩm, không thể xoá", n))
		}
		con, err := q.CountDescendants(ctx, id)
		if err != nil {
			return err
		}
		if con > 0 {
			return errConCategoryCon
		}
		return q.DeleteCategory(ctx, id)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// suKienCategoryMoved là event của move (category.service.ts:215-220 tại Nest
// 475ac71): aggregateType SearchSync (OUTBOX_AGGREGATE_TYPES.SEARCH_SYNC),
// aggregateId và categoryId là id THÔ từ path, eventType category.moved
// (SEARCH_ROUTING_KEYS.CATEGORY_MOVED), cursor null = lô đầu. Payload là
// JSON.stringify({categoryId, cursor}); cột jsonb tự chuẩn hoá thứ tự key.
func suKienCategoryMoved(id string) outbox.SuKien {
	pl, _ := json.Marshal(struct {
		CategoryID string  `json:"categoryId"`
		Cursor     *string `json:"cursor"`
	}{CategoryID: id})
	return outbox.SuKien{AggregateType: "SearchSync", AggregateID: id, EventType: "category.moved", Payload: pl}
}

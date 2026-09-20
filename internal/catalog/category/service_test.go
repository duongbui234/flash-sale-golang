package category

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// caProbe là một ca trong testdata/nest-gettree.json: các dòng query trả (đúng
// thứ tự) và JSON.stringify(roots) mà CategoryService.getTree() THẬT của NestJS
// cho ra — chụp bằng `node scripts/probe/p-category-tree.mjs --ghi`, không sửa
// tay.
type caProbe struct {
	Ten    string `json:"ten"`
	GhiChu string `json:"ghiChu"`
	Rows   []struct {
		ID        uuid.UUID  `json:"id"`
		Name      string     `json:"name"`
		Slug      string     `json:"slug"`
		IconURL   *string    `json:"iconUrl"`
		Level     int32      `json:"level"`
		Position  int32      `json:"position"`
		ParentID  *uuid.UUID `json:"parentId"`
		IsActive  bool       `json:"isActive"`
		CreatedAt time.Time  `json:"createdAt"`
		UpdatedAt time.Time  `json:"updatedAt"`
	} `json:"rows"`
	NestJSON string `json:"nestJSON"`
}

func docCaProbe(t *testing.T) []caProbe {
	t.Helper()
	raw, err := os.ReadFile("testdata/nest-gettree.json")
	if err != nil {
		t.Fatalf("đọc testdata (chạy node scripts/probe/p-category-tree.mjs --ghi): %v", err)
	}
	var doc struct {
		Ca []caProbe `json:"ca"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("testdata hỏng: %v", err)
	}
	if len(doc.Ca) == 0 {
		t.Fatal("testdata không có ca nào")
	}
	return doc.Ca
}

// dongSqlc đổi dòng của probe sang đúng kiểu sqlc sinh. pgx đọc timestamp
// (không múi giờ) ra time.Time location UTC — giống ở đây.
func (c caProbe) dongSqlc() []catalogdb.CatalogCategory {
	out := make([]catalogdb.CatalogCategory, 0, len(c.Rows))
	for _, r := range c.Rows {
		out = append(out, catalogdb.CatalogCategory{
			ID: r.ID, Name: r.Name, Slug: r.Slug, IconUrl: r.IconURL,
			Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
			CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		})
	}
	return out
}

// storeGia thay catalogdb.Queries: trả đúng các dòng cho sẵn, hoặc lỗi.
//   - ListCategoriesForTree và ListCategoriesByIDs (Q2) trả rows/err;
//   - ListBreadcrumbClosures và ListDescendantClosures (Q1) trả closures/errQ1;
//   - goi (nếu khác nil) ghi lại tham số của từng query theo thứ tự gọi — Q1
//     của breadcrumb vào q1, Q1 của descendants vào q1Con, để test bắt được
//     service gọi nhầm Q1.
type storeGia struct {
	rows []catalogdb.CatalogCategory
	err  error

	closures []catalogdb.CatalogCategoryClosure
	errQ1    error
	goi      *nhatKyGoi
}

type nhatKyGoi struct {
	q1    []string
	q1Con []string
	q2    [][]uuid.UUID
}

func (s storeGia) ListCategoriesForTree(context.Context) ([]catalogdb.CatalogCategory, error) {
	return s.rows, s.err
}

func (s storeGia) ListBreadcrumbClosures(_ context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error) {
	if s.goi != nil {
		s.goi.q1 = append(s.goi.q1, id)
	}
	return s.closures, s.errQ1
}

func (s storeGia) ListDescendantClosures(_ context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error) {
	if s.goi != nil {
		s.goi.q1Con = append(s.goi.q1Con, id)
	}
	return s.closures, s.errQ1
}

func (s storeGia) ListCategoriesByIDs(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogCategory, error) {
	if s.goi != nil {
		s.goi.q2 = append(s.goi.q2, ids)
	}
	return s.rows, s.err
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy; so có cấu trúc thì hai dạng bằng
// nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null, định dạng
// thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// Mọi ca biên của spec §9.4 tầng unit (thứ tự anh em, cha không tồn tại, bảng
// rỗng, chu trình) — và thêm "con đứng trước cha", "đủ cột" — so BYTE với
// output của getTree() thật. Ca chu trình: spec §9.4 đoán Nest trả 500, probe
// cho thấy Nest trả 200 và chu trình biến mất (xem scripts/probe/
// p-category-tree.mjs); Go port nguyên thuật toán nên cho đúng như vậy.
func TestTree_KhopGetTreeNestJS(t *testing.T) {
	for _, ca := range docCaProbe(t) {
		t.Run(ca.Ten, func(t *testing.T) {
			nodes, err := newService(storeGia{rows: ca.dongSqlc()}).Tree(context.Background())
			if err != nil {
				t.Fatalf("Tree: %v", err)
			}
			if got := jsonNest(t, nodes); got != ca.NestJSON {
				t.Errorf("%s\n  Go   = %s\n  Nest = %s", ca.GhiChu, got, ca.NestJSON)
			}
		})
	}
}

// Bảng rỗng: sqlc trả slice nil (không có dòng nào thì không append), vẫn
// phải ra [] chứ không phải null.
func TestTree_BangRong_SliceRongKhongNil(t *testing.T) {
	nodes, err := newService(storeGia{rows: nil}).Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if nodes == nil || len(nodes) != 0 {
		t.Fatalf("Tree() = %#v, muốn slice rỗng khác nil", nodes)
	}
	if got := jsonNest(t, nodes); got != "[]" {
		t.Errorf("JSON = %s, muốn []", got)
	}
}

// Lỗi DB đi thẳng lên (bọc %w) để handler trả 500 như Prisma ném lỗi thô.
func TestTree_LoiStoreDiLen(t *testing.T) {
	goc := errors.New("pg sập")
	_, err := newService(storeGia{err: goc}).Tree(context.Background())
	if !errors.Is(err, goc) {
		t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
	}
}

// Con trỏ giữ ngữ nghĩa tham chiếu như JS: node đã gắn vào cha vẫn nhận thêm
// con ở các vòng sau (cháu đứng SAU con trong thứ tự hàng).
func TestTree_NodeDaGanVanNhanThemCon(t *testing.T) {
	id := func(n byte) uuid.UUID { return uuid.UUID{15: n} }
	p := func(u uuid.UUID) *uuid.UUID { return &u }
	rows := []catalogdb.CatalogCategory{
		{ID: id(1), Name: "gốc"},
		{ID: id(2), Name: "con", ParentID: p(id(1))},
		{ID: id(3), Name: "cháu", ParentID: p(id(2))},
	}
	nodes, err := newService(storeGia{rows: rows}).Tree(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || len(nodes[0].Children) != 1 || len(nodes[0].Children[0].Children) != 1 ||
		nodes[0].Children[0].Children[0].Name != "cháu" {
		t.Fatalf("cây = %s, muốn gốc → con → cháu", jsonNest(t, nodes))
	}
}

// ---------------------------------------------------------------------------
// Breadcrumb (spec SP1 §11.A; KS1b mảng Category §2, §6.2, bản sửa C1).

// dongCat dựng một dòng catalog.categories cho store giả: id theo byte cuối,
// thời gian có mili giây để khoá định dạng httpx.Time.
func dongCat(n byte, ten string, cha *uuid.UUID) catalogdb.CatalogCategory {
	return catalogdb.CatalogCategory{
		ID: uuid.UUID{0: 0x5b, 15: n}, Name: ten, Slug: "slug-" + ten, Level: int32(n),
		ParentID: cha, IsActive: true,
		CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, int(n)*1_000_000, time.UTC),
		UpdatedAt: time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
	}
}

// Thứ tự output là thứ tự Q1 (depth DESC: root → chính node), KHÔNG phải thứ
// tự Q2: getBreadcrumb map theo closures (category.service.ts:119), còn Q2
// của Prisma không ORDER BY. Q1 nhận NGUYÊN chuỗi id (PG quyết định hợp lệ),
// Q2 nhận ancestor id theo đúng thứ tự Q1.
func TestBreadcrumb_ThuTuTheoQ1KhongTheoQ2(t *testing.T) {
	a := dongCat(1, "a", nil)
	b := dongCat(2, "b", &a.ID)
	c := dongCat(3, "c", &b.ID)
	goi := &nhatKyGoi{}
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: a.ID, DescendantID: c.ID, Depth: 2},
			{AncestorID: b.ID, DescendantID: c.ID, Depth: 1},
			{AncestorID: c.ID, DescendantID: c.ID, Depth: 0},
		},
		rows: []catalogdb.CatalogCategory{c, a, b}, // Q2 trả lộn thứ tự
		goi:  goi,
	}
	const id = "{5B000000-0000-0000-0000-000000000003}"
	out, err := newService(st).Breadcrumb(context.Background(), id)
	if err != nil {
		t.Fatalf("Breadcrumb: %v", err)
	}
	var ten []string
	for _, n := range out {
		ten = append(ten, n.Name)
	}
	if strings.Join(ten, ",") != "a,b,c" {
		t.Errorf("thứ tự = %v, muốn [a b c] theo Q1", ten)
	}
	if len(goi.q1) != 1 || goi.q1[0] != id {
		t.Errorf("Q1 nhận %q, muốn đúng một lần %q", goi.q1, id)
	}
	if len(goi.q2) != 1 || !slices.Equal(goi.q2[0], []uuid.UUID{a.ID, b.ID, c.ID}) {
		t.Errorf("Q2 nhận %v, muốn một lần [a b c] theo thứ tự Q1", goi.q2)
	}
	want := `{"id":"5b000000-0000-0000-0000-000000000002","name":"b","slug":"slug-b","iconUrl":null,"level":2,` +
		`"position":0,"parentId":"5b000000-0000-0000-0000-000000000001","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.002Z","updatedAt":"2026-09-19T09:00:01.000Z"}`
	if got := jsonNest(t, out[1]); got != want {
		t.Errorf("node b:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Q1 rỗng (uuid hợp lệ nhưng không có closure) ⇒ NotFoundException('Category
// không tồn tại') của category.service.ts:118 ⇒ 404 đúng msg. Nest vẫn chạy Q2
// `IN (NULL)` rồi mới ném; Go bỏ Q2 vì không quan sát được qua HTTP.
func TestBreadcrumb_Q1Rong_404CategoryKhongTonTai(t *testing.T) {
	goi := &nhatKyGoi{}
	out, err := newService(storeGia{goi: goi}).Breadcrumb(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err == nil {
		t.Fatalf("Breadcrumb = %v, muốn lỗi 404", out)
	}
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Category không tồn tại" {
		t.Errorf("StatusFor = %d %q, muốn 404 \"Category không tồn tại\"", status, msg)
	}
	if len(goi.q2) != 0 {
		t.Errorf("Q2 được gọi %d lần khi Q1 rỗng", len(goi.q2))
	}
}

// Ancestor có trong Q1 mà mất ở Q2 (category bị xoá giữa hai query — Nest
// không chạy chung transaction) ⇒ phần tử null, như `closures.map(c =>
// c.ancestor)` với ancestor undefined (KS1b bản sửa C1, C2).
func TestBreadcrumb_AncestorMatOQ2_PhanTuNull(t *testing.T) {
	a := dongCat(1, "a", nil)
	b := dongCat(2, "b", &a.ID)
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: a.ID, DescendantID: b.ID, Depth: 1},
			{AncestorID: b.ID, DescendantID: b.ID, Depth: 0},
		},
		rows: []catalogdb.CatalogCategory{b},
	}
	out, err := newService(st).Breadcrumb(context.Background(), b.ID.String())
	if err != nil {
		t.Fatalf("Breadcrumb: %v", err)
	}
	if got := jsonNest(t, out); !strings.HasPrefix(got, `[null,{"id":"5b000000-0000-0000-0000-000000000002",`) {
		t.Errorf("JSON = %s, muốn [null,{b}]", got)
	}
}

// Lỗi của Q1 (vd 22P02 khi id không phải uuid) hay Q2 đi thẳng lên (bọc %w):
// không phải sentinel nào ⇒ 500 "Internal server error" như Prisma ném lỗi thô.
func TestBreadcrumb_LoiStoreDiLen500(t *testing.T) {
	goc := errors.New("pg sập")
	a := dongCat(1, "a", nil)
	q1 := []catalogdb.CatalogCategoryClosure{{AncestorID: a.ID, DescendantID: a.ID}}
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: goc},
		"Q2": {closures: q1, err: goc},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).Breadcrumb(context.Background(), "abc")
			if !errors.Is(err, goc) {
				t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Descendants (spec SP1 §11.A; KS1b mảng Category §2, §6.2, bản sửa C1–C3).

// Thứ tự output là thứ tự Q1 (depth ASC; tie giữ đúng thứ tự dòng PG trả),
// KHÔNG phải thứ tự Q2 và KHÔNG sort lại trong Go: getDescendants map theo
// closures (category.service.ts:99). Q1 nhận NGUYÊN chuỗi id, Q2 nhận
// descendant id theo đúng thứ tự Q1. Mỗi phần tử là 10 key như breadcrumb rồi
// depth ở CUỐI (`{ ...c.descendant, depth: c.depth }`).
func TestDescendants_ThuTuTheoQ1KhongTheoQ2(t *testing.T) {
	goc := dongCat(1, "gốc", nil)
	x := dongCat(4, "x", &goc.ID)
	y := dongCat(2, "y", &goc.ID)
	z := dongCat(3, "z", &y.ID)
	goi := &nhatKyGoi{}
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{ // tie depth 1: x trước y dù id x lớn hơn
			{AncestorID: goc.ID, DescendantID: x.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: y.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: z.ID, Depth: 2},
		},
		rows: []catalogdb.CatalogCategory{z, y, x}, // Q2 trả lộn thứ tự
		goi:  goi,
	}
	const id = "{5B000000-0000-0000-0000-000000000001}"
	out, err := newService(st).Descendants(context.Background(), id)
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	var ten []string
	for _, d := range out {
		ten = append(ten, d.Name)
	}
	if strings.Join(ten, ",") != "x,y,z" {
		t.Errorf("thứ tự = %v, muốn [x y z] theo Q1", ten)
	}
	if len(goi.q1Con) != 1 || goi.q1Con[0] != id || len(goi.q1) != 0 {
		t.Errorf("Q1 descendants nhận %q, Q1 breadcrumb nhận %q; muốn đúng một lần %q ở Q1 descendants", goi.q1Con, goi.q1, id)
	}
	if len(goi.q2) != 1 || !slices.Equal(goi.q2[0], []uuid.UUID{x.ID, y.ID, z.ID}) {
		t.Errorf("Q2 nhận %v, muốn một lần [x y z] theo thứ tự Q1", goi.q2)
	}
	want := `{"id":"5b000000-0000-0000-0000-000000000003","name":"z","slug":"slug-z","iconUrl":null,"level":3,` +
		`"position":0,"parentId":"5b000000-0000-0000-0000-000000000002","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.003Z","updatedAt":"2026-09-19T09:00:01.000Z","depth":2}`
	if got := jsonNest(t, out[2]); got != want {
		t.Errorf("phần tử z:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Q1 rỗng (lá, hoặc uuid hợp lệ không có closure) ⇒ 200 với data [] — KHÔNG
// phải 404 như breadcrumb, và không phải null (sqlc trả slice nil). Nest vẫn
// chạy Q2 `IN (NULL)`; Go bỏ Q2 vì không quan sát được qua HTTP.
func TestDescendants_Q1Rong_MangRongKhongNil(t *testing.T) {
	goi := &nhatKyGoi{}
	out, err := newService(storeGia{goi: goi}).Descendants(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	if out == nil || len(out) != 0 {
		t.Fatalf("Descendants = %#v, muốn slice rỗng khác nil", out)
	}
	if got := jsonNest(t, out); got != "[]" {
		t.Errorf("JSON = %s, muốn []", got)
	}
	if len(goi.q2) != 0 {
		t.Errorf("Q2 được gọi %d lần khi Q1 rỗng", len(goi.q2))
	}
}

// Descendant có trong Q1 mà mất ở Q2 (bị xoá giữa hai query — Nest không chạy
// chung transaction) ⇒ phần tử chỉ còn key depth: `{ ...undefined, depth }`
// của Nest (KS1b bản sửa C1, C2). Embed *Category nil cho đúng dạng đó.
func TestDescendants_DescendantMatOQ2_ChiConDepth(t *testing.T) {
	goc := dongCat(1, "gốc", nil)
	a := dongCat(2, "a", &goc.ID)
	b := dongCat(3, "b", &a.ID)
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: goc.ID, DescendantID: a.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: b.ID, Depth: 2},
		},
		rows: []catalogdb.CatalogCategory{b},
	}
	out, err := newService(st).Descendants(context.Background(), goc.ID.String())
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	if got := jsonNest(t, out); !strings.HasPrefix(got, `[{"depth":1},{"id":"5b000000-0000-0000-0000-000000000003",`) ||
		!strings.HasSuffix(got, `,"depth":2}]`) {
		t.Errorf("JSON = %s, muốn [{\"depth\":1},{b…,\"depth\":2}]", got)
	}
}

// Lỗi của Q1 (vd 22P02 khi id không phải uuid) hay Q2 đi thẳng lên (bọc %w)
// ⇒ 500 "Internal server error" như Prisma ném lỗi thô.
func TestDescendants_LoiStoreDiLen500(t *testing.T) {
	goc := errors.New("pg sập")
	a := dongCat(1, "a", nil)
	q1 := []catalogdb.CatalogCategoryClosure{{AncestorID: a.ID, DescendantID: a.ID, Depth: 1}}
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: goc},
		"Q2": {closures: q1, err: goc},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).Descendants(context.Background(), "abc")
			if !errors.Is(err, goc) {
				t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}

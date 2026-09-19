package category

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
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
type storeGia struct {
	rows []catalogdb.CatalogCategory
	err  error
}

func (s storeGia) ListCategoriesForTree(context.Context) ([]catalogdb.CatalogCategory, error) {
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

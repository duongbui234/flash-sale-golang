package category

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// Bảng rỗng trên DB thật: sqlc trả slice nil, cây vẫn là [] (spec §9.4).
func TestStore_BangRong_CayRong(t *testing.T) {
	pool := poolTrang(t)
	nodes, err := newService(catalogdb.New(pool)).Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if got := jsonNest(t, nodes); got != "[]" {
		t.Errorf("cây = %s, muốn []", got)
	}
}

// Tên tiếng Việt cùng level/position (spec §9.4): thứ tự anh em do PG quyết
// định theo collation của database — Go KHÔNG tự sort. Kỳ vọng lấy từ chính
// PG (ORDER BY trên một mảng tên, độc lập với bảng và với query sqlc), vì
// collation khác nhau giữa môi trường: Postgres dev là Alpine/musl (en_US.utf8
// ở đó xếp theo byte), CI là Debian/glibc (en_US.utf8 thật: "an toàn" đứng
// trước "Zalo"). Kèm kiểm đọc/ghi đủ 10 cột: NULL, false, mili giây.
func TestStore_TenTiengViet_ThuTuTheoCollationPG(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()

	goc := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
		(id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at)
		VALUES ($1, 'Gốc', 'goc', 'https://cdn.example/goc.png', 0, 0, NULL, false,
		        '2026-06-08 15:43:43.51', '2026-06-09 01:02:03.004')`, goc); err != nil {
		t.Fatalf("chèn gốc: %v", err)
	}
	ten := []string{"Đồ chơi", "Áo khoác", "Bếp", "an toàn", "Zalo", "Ổ cứng", "Ô tô", "Dép", "Điện thoại"}
	for i, n := range ten {
		// Cùng level 1, position 0: chỉ name quyết định thứ tự.
		if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
			(id, name, slug, level, "position", parent_id, updated_at)
			VALUES ($1, $2, $3, 1, 0, $4, '2026-06-08 15:43:43.445')`,
			uuid.New(), n, "con-"+string(rune('a'+i)), goc); err != nil {
			t.Fatalf("chèn %q: %v", n, err)
		}
	}

	var muon []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(n ORDER BY n) FROM unnest($1::text[]) AS n`, ten).Scan(&muon); err != nil {
		t.Fatalf("hỏi thứ tự của PG: %v", err)
	}
	var collate string
	if err := pool.QueryRow(ctx, `SELECT datcollate FROM pg_database WHERE datname = current_database()`).Scan(&collate); err != nil {
		t.Fatal(err)
	}
	theoByte := slices.Clone(ten)
	slices.Sort(theoByte)
	t.Logf("datcollate=%s; thứ tự PG %s thứ tự byte của Go: %q", collate,
		map[bool]string{true: "TRÙNG", false: "KHÁC"}[slices.Equal(muon, theoByte)], muon)

	nodes, err := newService(catalogdb.New(pool)).Tree(ctx)
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("có %d root, muốn 1: %s", len(nodes), jsonNest(t, nodes))
	}
	var got []string
	for _, c := range nodes[0].Children {
		got = append(got, c.Name)
		if c.IconURL != nil || c.ParentID == nil || *c.ParentID != goc || !c.IsActive {
			t.Errorf("con %q: iconUrl=%v parentId=%v isActive=%v, muốn nil, %s, true", c.Name, c.IconURL, c.ParentID, c.IsActive, goc)
		}
	}
	if !slices.Equal(got, muon) {
		t.Errorf("thứ tự anh em:\n  Go = %q\n  PG = %q", got, muon)
	}

	g := nodes[0]
	b := jsonNest(t, &Node{ID: g.ID, Name: g.Name, Slug: g.Slug, IconURL: g.IconURL, Level: g.Level,
		Position: g.Position, ParentID: g.ParentID, IsActive: g.IsActive, CreatedAt: g.CreatedAt,
		UpdatedAt: g.UpdatedAt, Children: []*Node{}})
	want := `{"id":"` + goc.String() + `","name":"Gốc","slug":"goc","iconUrl":"https://cdn.example/goc.png",` +
		`"level":0,"position":0,"parentId":null,"isActive":false,"createdAt":"2026-06-08T15:43:43.510Z",` +
		`"updatedAt":"2026-06-09T01:02:03.004Z","children":[]}`
	if b != want {
		t.Errorf("node gốc:\n  Go   = %s\n  muốn = %s", b, want)
	}
}

// chenNhanh chèn một category con của cha (uuid.Nil ⇒ root) kèm đủ dòng
// catalog.category_closures như CategoryService.create (category.service.ts:
// 51-58): self depth 0 và mỗi tổ tiên của cha với depth + 1.
func chenNhanh(t *testing.T, pool *pgxpool.Pool, id, cha uuid.UUID, ten string, level int32) {
	t.Helper()
	ctx := context.Background()
	var chaID *uuid.UUID
	if cha != uuid.Nil {
		chaID = &cha
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
		(id, name, slug, level, "position", parent_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 0, $5, '2026-09-19 09:00:00.12', '2026-09-19 09:00:01')`,
		id, ten, "slug-"+id.String()[:8]+"-"+string(rune('a'+level)), level, chaID); err != nil {
		t.Fatalf("chèn %q: %v", ten, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
		SELECT $1::uuid, $1::uuid, 0
		UNION ALL
		SELECT ancestor_id, $1::uuid, depth + 1 FROM catalog.category_closures WHERE descendant_id = $2::uuid`,
		id, chaID); err != nil {
		t.Fatalf("closure của %q: %v", ten, err)
	}
}

// Breadcrumb trên PG thật (spec SP1 §11.A): chuỗi 4 tầng ra root → chính node
// (Q1 depth DESC), []uuid.UUID của Q2 mã hoá được sang uuid[] (pgxuuid của
// pg.New), và id đi dạng text để PG uuid_in quyết định: HOA, {…}, 32 hex liền
// đều hợp lệ như Nest (KS1b bản sửa C5).
func TestStore_Breadcrumb_ChuoiBonTangVaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	cha := uuid.Nil
	for i, id := range ids {
		chenNhanh(t, pool, id, cha, "Tầng "+string(rune('1'+i)), int32(i))
		cha = id
	}
	// Nhánh khác cùng gốc: không được lọt vào breadcrumb của lá.
	chenNhanh(t, pool, uuid.New(), ids[0], "Nhánh khác", 1)

	la := ids[3].String()
	for _, tc := range []struct{ ten, id string }{
		{"thuong", la},
		{"HOA", strings.ToUpper(la)},
		{"ngoac-nhon", "{" + la + "}"},
		{"hex32-lien", strings.ReplaceAll(la, "-", "")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			out, err := svc.Breadcrumb(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("Breadcrumb(%q): %v", tc.id, err)
			}
			var got []uuid.UUID
			for _, n := range out {
				if n == nil {
					t.Fatalf("phần tử nil trong %s", jsonNest(t, out))
				}
				got = append(got, n.ID)
			}
			if !slices.Equal(got, ids) {
				t.Errorf("breadcrumb = %v, muốn %v (root → lá)", got, ids)
			}
		})
	}

	out, err := svc.Breadcrumb(context.Background(), la)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + ids[1].String() + `","name":"Tầng 2","slug":"slug-` + ids[1].String()[:8] + `-b","iconUrl":null,` +
		`"level":1,"position":0,"parentId":"` + ids[0].String() + `","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.120Z","updatedAt":"2026-09-19T09:00:01.000Z"}`
	if got := jsonNest(t, out[1]); got != want {
		t.Errorf("node tầng 2:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// uuid hợp lệ nhưng không có closure (kể cả nil uuid) ⇒ 404 "Category không
// tồn tại"; id PG không nhận ("abc", "tree", "urn:uuid:…", khoảng trắng) ⇒
// lỗi 22P02 của Q1 đi lên thành 500 (KS1b bản sửa C1, C5).
func TestStore_Breadcrumb_404Va22P02(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	for _, id := range []string{uuid.New().String(), "00000000-0000-0000-0000-000000000000"} {
		_, err := svc.Breadcrumb(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Category không tồn tại" {
			t.Errorf("Breadcrumb(%q): err=%v ⇒ %d %q, muốn 404 \"Category không tồn tại\"", id, err, status, msg)
		}
	}
	for _, id := range []string{"abc", "tree", "urn:uuid:" + uuid.New().String(), " " + uuid.New().String()} {
		_, err := svc.Breadcrumb(context.Background(), id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("Breadcrumb(%q): err=%v, muốn PgError 22P02", id, err)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("Breadcrumb(%q): %d %q, muốn 500", id, status, msg)
		}
	}
}

// Descendants trên PG thật (spec SP1 §11.A; KS1b C3): thứ tự là thứ tự dòng
// của CHÍNH Q1 trên PG (depth ASC, tie trong cùng depth do quicksort của PG
// quyết định) — kỳ vọng lấy từ PG, không ghim cứng, vì Go không được sort
// lại. Không lọc is_active; id đi dạng text để PG uuid_in quyết định: HOA,
// {…}, 32 hex liền đều hợp lệ như Nest (KS1b bản sửa C5).
func TestStore_Descendants_ThuTuTheoPGVaDangID(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	svc := newService(catalogdb.New(pool))
	goc := uuid.New()
	chenNhanh(t, pool, goc, uuid.Nil, "Gốc", 0)
	// Ba con cùng depth 1 (tie), hai cháu depth 2, một chắt depth 3; chèn xen
	// kẽ để thứ tự vật lý khác thứ tự depth.
	con := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	chau := []uuid.UUID{uuid.New(), uuid.New()}
	chat := uuid.New()
	chenNhanh(t, pool, con[0], goc, "Con 1", 1)
	chenNhanh(t, pool, chau[0], con[0], "Cháu 1", 2)
	chenNhanh(t, pool, con[1], goc, "Con 2", 1)
	chenNhanh(t, pool, chat, chau[0], "Chắt", 3)
	chenNhanh(t, pool, chau[1], con[1], "Cháu 2", 2)
	chenNhanh(t, pool, con[2], goc, "Con 3", 1)
	// Nhánh khác: không được lọt vào descendants của gốc.
	chenNhanh(t, pool, uuid.New(), uuid.Nil, "Gốc khác", 0)
	if _, err := pool.Exec(ctx, `UPDATE catalog.categories SET is_active = false,
		icon_url = 'https://cdn.example/tat.png' WHERE id = $1`, con[1]); err != nil {
		t.Fatal(err)
	}

	type dong struct {
		id    uuid.UUID
		depth int32
	}
	var muon []dong
	rows, err := pool.Query(ctx, `SELECT descendant_id, depth FROM catalog.category_closures
		WHERE ancestor_id = $1 AND depth > 0 ORDER BY depth ASC`, goc)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d dong
		if err := rows.Scan(&d.id, &d.depth); err != nil {
			t.Fatal(err)
		}
		muon = append(muon, d)
	}
	if rows.Err() != nil || len(muon) != 6 {
		t.Fatalf("PG trả %d dòng (err %v), muốn 6", len(muon), rows.Err())
	}

	s := goc.String()
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", strings.ReplaceAll(s, "-", "")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			out, err := svc.Descendants(ctx, tc.id)
			if err != nil {
				t.Fatalf("Descendants(%q): %v", tc.id, err)
			}
			var got []dong
			for _, d := range out {
				if d.Category == nil {
					t.Fatalf("phần tử thiếu Category trong %s", jsonNest(t, out))
				}
				got = append(got, dong{d.ID, d.Depth})
			}
			if !slices.Equal(got, muon) {
				t.Errorf("descendants = %v, muốn đúng thứ tự PG %v", got, muon)
			}
		})
	}

	out, err := svc.Descendants(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(out, func(d Descendant) bool { return d.ID == con[1] })
	want := `{"id":"` + con[1].String() + `","name":"Con 2","slug":"slug-` + con[1].String()[:8] + `-b",` +
		`"iconUrl":"https://cdn.example/tat.png","level":1,"position":0,"parentId":"` + s + `","isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.120Z","updatedAt":"2026-09-19T09:00:01.000Z","depth":1}`
	if i < 0 || jsonNest(t, out[i]) != want {
		t.Errorf("phần tử Con 2 (tắt, có icon):\n  Go   = %s\n  muốn = %s", jsonNest(t, out), want)
	}
}

// Lá, uuid hợp lệ không có closure (kể cả nil uuid) ⇒ [] (không 404 như
// breadcrumb); id PG không nhận ("abc", "tree", "urn:uuid:…", khoảng trắng)
// ⇒ lỗi 22P02 của Q1 đi lên thành 500 (KS1b bản sửa C1, C4, C5).
func TestStore_Descendants_RongVa22P02(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	goc, la := uuid.New(), uuid.New()
	chenNhanh(t, pool, goc, uuid.Nil, "Gốc", 0)
	chenNhanh(t, pool, la, goc, "Lá", 1)
	for _, id := range []string{la.String(), uuid.New().String(), "00000000-0000-0000-0000-000000000000"} {
		out, err := svc.Descendants(context.Background(), id)
		if err != nil || out == nil || len(out) != 0 {
			t.Errorf("Descendants(%q) = %#v, %v; muốn slice rỗng khác nil", id, out, err)
		}
	}
	for _, id := range []string{"abc", "tree", "urn:uuid:" + uuid.New().String(), " " + uuid.New().String()} {
		_, err := svc.Descendants(context.Background(), id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("Descendants(%q): err=%v, muốn PgError 22P02", id, err)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("Descendants(%q): %d %q, muốn 500", id, status, msg)
		}
	}
}

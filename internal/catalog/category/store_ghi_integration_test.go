package category

// Integration của các câu ghi (plan sp3a Task 5) trên cây seed KS3
// (test/testdb/seed/category-ks3.sql).

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Nhãn id của cây seed KS3.
var idKS3 = map[string]string{
	"A": "01900000-0000-7000-8000-00000000000a", "A1": "01900000-0000-7000-8000-0000000000a1",
	"A1a": "01900000-0000-7000-8000-000000000a1a", "A2": "01900000-0000-7000-8000-0000000000a2",
	"B": "01900000-0000-7000-8000-00000000000b", "C": "01900000-0000-7000-8000-00000000000c",
	"D": "01900000-0000-7000-8000-00000000000d", "VANG": "01900000-0000-7000-8000-0000000000ff",
}

func nhanKS3(id string) string {
	for k, v := range idKS3 {
		if v == id {
			return k
		}
	}
	return id
}

// poolKS3: database id tất định + auth-seed + cây KS3, pool của production.
func poolKS3(t *testing.T) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	db := testdb.TaoDatabaseIDTatDinh(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	testdb.NapSeed(t, db, "category-ks3.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, db
}

// closureKS3: closure dạng "anc>desc:depth" đã sort, id thay nhãn (id lạ giữ nguyên).
func closureKS3(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT ancestor_id::text, descendant_id::text, depth FROM catalog.category_closures`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []string
	for rows.Next() {
		var a, d string
		var n int
		if err := rows.Scan(&a, &d, &n); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, nhanKS3(a)+">"+nhanKS3(d)+":"+string(rune('0'+n)))
	}
	slices.Sort(ra)
	return ra
}

func maPG(err error) string {
	var e *pgconn.PgError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestStore_CopyParentClosures_GiongNest(t *testing.T) {
	pool, _ := poolKS3(t)
	ctx := context.Background()
	q := catalogdb.New(pool)
	luc := time.Date(2026, 11, 14, 1, 2, 3, 456_000_000, time.UTC)
	row, err := q.InsertCategory(ctx, catalogdb.InsertCategoryParams{
		Name: "Con", Slug: "con", Position: 0, IsActive: true, ParentID: ptr(idKS3["A1"]), Level: 2, Luc: luc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if row.ID.String() != "01a00000-0000-7000-8000-000000000001" || !row.CreatedAt.Equal(luc) || !row.UpdatedAt.Equal(luc) {
		t.Fatalf("dòng mới %+v", row)
	}
	moi := row.ID.String()
	if err := q.InsertSelfClosure(ctx, moi); err != nil {
		t.Fatal(err)
	}
	if err := q.CopyParentClosures(ctx, catalogdb.CopyParentClosuresParams{NewID: moi, ParentID: idKS3["A1"]}); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(closureKS3(t, pool), " ")
	for _, muon := range []string{"A>" + moi + ":2", "A1>" + moi + ":1", moi + ">" + moi + ":0"} {
		if !strings.Contains(got, muon) {
			t.Errorf("thiếu %s trong %s", muon, got)
		}
	}
}

// Ba câu move của Nest, A1 → B: đúng closure của ca m-ok (KS3 M1 §1.4).
func TestStore_MoveBaCau_GiongNest(t *testing.T) {
	pool, _ := poolKS3(t)
	ctx := context.Background()
	q := catalogdb.New(pool)
	id, cha := idKS3["A1"], idKS3["B"]
	if err := q.MoveDeleteOuterClosures(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := q.MoveInsertCrossClosures(ctx, catalogdb.MoveInsertCrossClosuresParams{ID: id, NewParentID: cha}); err != nil {
		t.Fatal(err)
	}
	if err := q.MoveRecomputeLevels(ctx, id); err != nil {
		t.Fatal(err)
	}
	luc := time.Date(2026, 11, 14, 1, 2, 3, 0, time.UTC)
	if err := q.MoveSetParent(ctx, catalogdb.MoveSetParentParams{ID: id, ParentID: &cha, Luc: luc}); err != nil {
		t.Fatal(err)
	}
	muon := "A1>A1:0 A1>A1a:1 A1a>A1a:0 A2>A2:0 A>A2:1 A>A:0 B>A1:1 B>A1a:2 B>B:0 C>C:0 D>D:0"
	if got := strings.Join(closureKS3(t, pool), " "); got != muon {
		t.Errorf("closure\n got %s\nmuốn %s", got, muon)
	}
	var lv1, lv2 int
	_ = pool.QueryRow(ctx, `SELECT (SELECT level FROM catalog.categories WHERE id=$1::uuid),(SELECT level FROM catalog.categories WHERE id=$2::uuid)`, id, idKS3["A1a"]).Scan(&lv1, &lv2)
	if lv1 != 1 || lv2 != 2 {
		t.Errorf("level A1=%d A1a=%d, muốn 1, 2", lv1, lv2)
	}
}

// NOW() của câu level ghi giờ theo TimeZone của phiên: UTC ⇒ trong cửa sổ giờ
// thật UTC; Asia/Ho_Chi_Minh ⇒ lệch +7 h (vì thế self-test TimeZone của pg.New
// là điều kiện cần — nguy cơ #6, spec SP3 §6.2).
func TestStore_MoveRecomputeLevels_NowUTC(t *testing.T) {
	pool, db := poolKS3(t)
	ctx := context.Background()
	truoc := time.Now().UTC().Add(-time.Second)
	if err := catalogdb.New(pool).MoveRecomputeLevels(ctx, idKS3["A1"]); err != nil {
		t.Fatal(err)
	}
	sau := time.Now().UTC().Add(time.Second)
	var u time.Time
	if err := pool.QueryRow(ctx, `SELECT updated_at FROM catalog.categories WHERE id=$1::uuid`, idKS3["A1a"]).Scan(&u); err != nil {
		t.Fatal(err)
	}
	if u.Before(truoc) || u.After(sau) {
		t.Errorf("updated_at %v ngoài [%v, %v]", u, truoc, sau)
	}
	// Phiên +07: cùng câu ghi lệch 7 giờ.
	if _, err := db.Conn.Exec(ctx, "SET TimeZone = 'Asia/Ho_Chi_Minh'"); err != nil {
		t.Fatal(err)
	}
	if err := catalogdb.New(db.Conn).MoveRecomputeLevels(ctx, idKS3["A1"]); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT updated_at FROM catalog.categories WHERE id=$1::uuid`, idKS3["A1a"]).Scan(&u); err != nil {
		t.Fatal(err)
	}
	if d := u.Sub(time.Now().UTC()); d < 6*time.Hour {
		t.Errorf("phiên +07 phải ghi lệch ≈ 7 h, lệch %v", d)
	}
}

func TestStore_InsertPositionTran_22003(t *testing.T) {
	pool, _ := poolKS3(t)
	_, err := catalogdb.New(pool).InsertCategory(context.Background(), catalogdb.InsertCategoryParams{
		Name: "x", Slug: "x", Position: 2147483648, IsActive: true, Luc: time.Now().UTC(),
	})
	if maPG(err) != "22003" {
		t.Fatalf("lỗi %v, muốn 22003", err)
	}
}

func TestStore_InsertParentRong_22P02(t *testing.T) {
	pool, _ := poolKS3(t)
	_, err := catalogdb.New(pool).InsertCategory(context.Background(), catalogdb.InsertCategoryParams{
		Name: "x", Slug: "x", IsActive: true, ParentID: ptr(""), Luc: time.Now().UTC(),
	})
	if maPG(err) != "22P02" {
		t.Fatalf("lỗi %v, muốn 22P02", err)
	}
}

func TestStore_DeleteProductDaXoa_23503(t *testing.T) {
	pool, _ := poolKS3(t)
	q := catalogdb.New(pool)
	ctx := context.Background()
	n, err := q.CountLiveProducts(ctx, idKS3["D"])
	if err != nil || n != 0 {
		t.Fatalf("CountLiveProducts(D) = %d, %v", n, err)
	}
	if err := q.DeleteCategory(ctx, idKS3["D"]); maPG(err) != "23503" {
		t.Fatalf("lỗi %v, muốn 23503", err)
	}
	if n, _ := q.CountLiveProducts(ctx, idKS3["C"]); n != 1 {
		t.Errorf("CountLiveProducts(C) = %d", n)
	}
	if n, _ := q.CountDescendants(ctx, idKS3["A"]); n != 3 {
		t.Errorf("CountDescendants(A) = %d", n)
	}
}

func TestStore_IsDescendant_VaIDHoa(t *testing.T) {
	pool, _ := poolKS3(t)
	q := catalogdb.New(pool)
	ctx := context.Background()
	co, err := q.IsDescendant(ctx, catalogdb.IsDescendantParams{Ancestor: idKS3["A"], Descendant: strings.ToUpper(idKS3["A1a"])})
	if err != nil || !co {
		t.Fatalf("A ⊃ A1a(HOA) = %v, %v", co, err)
	}
	if co, _ := q.IsDescendant(ctx, catalogdb.IsDescendantParams{Ancestor: idKS3["A1"], Descendant: idKS3["A1"]}); co {
		t.Error("depth 0 không tính là con")
	}
	if _, err := q.GetCategoryByIDText(ctx, "abc"); maPG(err) != "22P02" {
		t.Errorf("GetCategoryByIDText(abc) = %v", err)
	}
}

// UpdateCategory: chỉ cột có cờ set đổi; name NULL ⇒ 23502; position tràn ⇒ 22003.
func TestStore_UpdateCategory_ChiCotCoCo(t *testing.T) {
	pool, _ := poolKS3(t)
	q := catalogdb.New(pool)
	ctx := context.Background()
	luc := time.Date(2026, 11, 14, 5, 0, 0, 0, time.UTC)
	row, err := q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: idKS3["A2"], SetPosition: true, Position: ptr(int64(9)), Luc: luc})
	if err != nil {
		t.Fatal(err)
	}
	if row.Name != "A2" || row.Slug != "a2" || row.Position != 9 || !row.UpdatedAt.Equal(luc) {
		t.Errorf("dòng %+v", row)
	}
	if _, err := q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: idKS3["A2"], SetName: true, Name: nil, Luc: luc}); maPG(err) != "23502" {
		t.Errorf("name NULL ⇒ %v", err)
	}
	if _, err := q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: idKS3["A2"], SetPosition: true, Position: ptr(int64(1 << 31)), Luc: luc}); maPG(err) != "22003" {
		t.Errorf("position tràn ⇒ %v", err)
	}
	row, err = q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: idKS3["A2"], SetIconUrl: true, IconUrl: nil, SetIsActive: true, IsActive: ptr(false), Luc: luc})
	if err != nil || row.IconUrl != nil || row.IsActive {
		t.Errorf("icon/active: %+v %v", row, err)
	}
}


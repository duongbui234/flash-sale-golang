package productview

// Integration test của phần đọc cho worker search-sync / search-category-moved
// (SP4a Task 11, spec SP4 §4.5–§4.6) trên seed search-dongbo.sql, đối chiếu
// với kết quả Nest 475ac71 chụp bằng p-offline --module
// worker-search-category-moved (findAllCursor {categoryId, cursor, limit 200,
// includeHidden: true}) và findById của upsertProduct. Skip khi -short.

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	tienToSD = "01900000-0000-7000-8000-"
	catSD    = tienToSD + "0000000c3101"
)

func dbDongBo(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	pool, db := dbTrang(t)
	testdb.NapSeed(t, db, "search-dongbo.sql")
	return pool
}

func TestChoIndexTheoID(t *testing.T) {
	pool := dbDongBo(t)
	r := NewReader(pool)
	ctx := context.Background()

	v, co, err := r.ChoIndexTheoID(ctx, tienToSD+"000000600006")
	if err != nil || !co {
		t.Fatalf("600006: co=%v err=%v", co, err)
	}
	// avg_rating NaN đọc được (decimal.Decimal thì không); numeric dạng văn
	// bản của Postgres.
	if v.AvgRating == nil || *v.AvgRating != "NaN" || v.MinPrice == nil || *v.MinPrice != "999999999999999.9999" ||
		v.MaxPrice == nil || *v.MaxPrice != "0.0001" {
		t.Errorf("numeric = %v %v %v", v.AvgRating, v.MinPrice, v.MaxPrice)
	}
	if v.ID != tienToSD+"000000600006" || v.ShopID != tienToSD+"0000000c0093" || v.CategoryID == nil ||
		*v.CategoryID != tienToSD+"0000000c3011" || !slices.Equal(v.CategoryPath, []string{tienToSD + "0000000c3011"}) {
		t.Errorf("id/shop/category = %+v", v)
	}
	if v.ReviewCount != 2147483647 || v.SoldCount != 2147483647 || v.Deleted != 0 || v.Status != 1 {
		t.Errorf("số nguyên = %+v", v)
	}
	if want := time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC); !v.CreatedAt.Equal(want) {
		t.Errorf("CreatedAt = %v, muốn %v", v.CreatedAt, want)
	}

	v, co, err = r.ChoIndexTheoID(ctx, tienToSD+"000000600002")
	if err != nil || !co || v.CategoryID != nil || v.MinPrice != nil || v.AvgRating != nil || v.Slug != nil ||
		v.SkuAttributes != nil || v.CategoryPath == nil || len(v.CategoryPath) != 0 {
		t.Errorf("600002 (NULL) = %+v co=%v err=%v", v, co, err)
	}

	// Chữ HOA và {uuid}: Postgres tự parse như Prisma gửi nguyên văn.
	for _, id := range []string{"01900000-0000-7000-8000-000000600001", "{01900000-0000-7000-8000-000000600001}",
		"01900000-0000-7000-8000-00000060000A"} {
		if _, co, err := r.ChoIndexTheoID(ctx, id); err != nil || co != (id[len(id)-1] != 'A') {
			t.Errorf("%s: co=%v err=%v", id, co, err)
		}
	}
	if _, co, err := r.ChoIndexTheoID(ctx, tienToSD+"000000600099"); err != nil || co {
		t.Errorf("600099: co=%v err=%v, muốn không có", co, err)
	}
	var pe *pgconn.PgError
	if _, _, err := r.ChoIndexTheoID(ctx, "abc"); !errors.As(err, &pe) || pe.Code != "22P02" {
		t.Errorf("id hỏng: err=%v, muốn 22P02", err)
	}
}

func idsCua(vs []ViewChoIndex) []string {
	ra := make([]string, len(vs))
	for i, v := range vs {
		ra[i] = v.ID
	}
	return ra
}

func TestFindAllCursorChoIndex_NhuNest(t *testing.T) {
	pool := dbDongBo(t)
	r := NewReader(pool)
	ctx := context.Background()
	lo := func(cat, cursor *string) []ViewChoIndex {
		t.Helper()
		vs, err := r.FindAllCursorChoIndex(ctx, BoLocDanhSach{CategoryID: cat, CursorID: cursor, SapXep: SapXepRecent,
			Take: 201, BaoGomAn: true})
		if err != nil {
			t.Fatalf("cat %v cursor %v: %v", cat, cursor, err)
		}
		return vs
	}
	s := func(x string) *string { return &x }

	// Lô đầu của c3101: 201 dòng (take), dòng ẩn vẫn có, dòng xoá thì không;
	// dòng 200 (cursor lô sau của Nest) là 610182.
	vs := lo(s(catSD), nil)
	if len(vs) != 201 || vs[0].ID != tienToSD+"000000610401" || vs[199].ID != tienToSD+"000000610182" {
		t.Fatalf("lô đầu: %d dòng, đầu %s, dòng 200 %s", len(vs), vs[0].ID, vs[199].ID)
	}
	if !slices.Contains(idsCua(vs), tienToSD+"000000610399") { // 399 % 7 = 0: ẩn
		t.Error("lô đầu thiếu dòng ẩn 610399")
	}
	if slices.Contains(idsCua(vs), tienToSD+"000000610396") { // 396 % 11 = 0: xoá
		t.Error("lô đầu có dòng đã xoá 610396")
	}
	// Cursor 610250 (chung created_at với 610251): lô bắt đầu ở 610249.
	if vs := lo(s(catSD), s(tienToSD+"000000610250")); len(vs) == 0 || vs[0].ID != tienToSD+"000000610249" {
		t.Errorf("cursor 610250: đầu lô %v", idsCua(vs)[:min(1, len(vs))])
	}
	// Cursor là dòng đã xoá 610011: vẫn làm mốc, OFFSET 1 nuốt 610010.
	if vs := lo(s(catSD), s(tienToSD+"000000610011")); len(vs) == 0 || vs[0].ID != tienToSD+"000000610009" {
		t.Errorf("cursor xoá 610011: đầu lô %v", idsCua(vs)[:min(1, len(vs))])
	}
	// Cursor không tồn tại: không dòng nào.
	if vs := lo(s(catSD), s(tienToSD+"000000699999")); len(vs) != 0 {
		t.Errorf("cursor không tồn tại: %d dòng", len(vs))
	}
	// Không lọc danh mục: mọi dòng chưa xoá, bắt đầu bằng sản phẩm lẻ mới nhất.
	if vs := lo(nil, nil); len(vs) != 201 || vs[0].ID != tienToSD+"000000600001" {
		t.Errorf("không lọc: %d dòng, đầu %v", len(vs), idsCua(vs)[:min(1, len(vs))])
	}
	// c3401: 3 dòng (640002 ẩn, 640003 chỉ khớp qua category_path).
	if got := idsCua(lo(s(tienToSD+"0000000C3401"), nil)); !slices.Equal(got,
		[]string{tienToSD + "000000640003", tienToSD + "000000640002", tienToSD + "000000640001"}) {
		t.Errorf("c3401 (chữ HOA) = %v", got)
	}
}

// BaoGomAn false giữ nguyên GET /products: status = 1.
func TestFindAllCursorChoIndex_KhongBaoGomAn(t *testing.T) {
	pool := dbDongBo(t)
	cat := tienToSD + "0000000c3401"
	vs, err := NewReader(pool).FindAllCursorChoIndex(context.Background(), BoLocDanhSach{CategoryID: &cat,
		SapXep: SapXepRecent, Take: 201})
	if err != nil || !slices.Equal(idsCua(vs), []string{tienToSD + "000000640003", tienToSD + "000000640001"}) {
		t.Errorf("= %v (err %v), muốn bỏ dòng ẩn 640002", idsCua(vs), err)
	}
}

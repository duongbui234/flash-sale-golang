package search

// Integration của nhánh FTS trên Postgres THẬT (spec SP1 §13.B "FTS",
// "Integration test"; S45; KS1d Sr §5, C6): database trắng riêng của test
// (test/testdb) dựng từ db/schema.sql (search_vector là cột GENERATED, tự
// dựng khi chèn), pool dựng bằng CHÍNH pg.New của production, dữ liệu là 34
// dòng của testdata/fts-dong.json chèn bằng đúng chữ text của file. `make
// test-int` phủ ./internal/...; skip khi -short.
//
// Mốc so sánh là câu Prisma NGUYÊN VĂN (testdata/fts-prisma.jsonl, output của
// scripts/probe/p-search-fts-sql.mjs) chạy như node-pg chạy: giao thức mở
// rộng, tham số dạng text KHÔNG khai kiểu (Postgres tự suy như với Nest),
// kết quả dạng text (chayNodePG).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// tienToFTS: tiền tố id của dữ liệu thử (fts-dong.json).
const tienToFTS = "5b1f0000-0000-7000-8000-"

// maFTS: id của dữ liệu thử ⇒ số dòng (dễ đọc khi báo lệch); id khác giữ nguyên.
func maFTS(id string) string {
	if s, ok := strings.CutPrefix(id, tienToFTS+"0000000000"); ok {
		return strings.TrimLeft(s, "0")
	}
	return id
}

// dbFTS: database trắng + 34 dòng của fts-dong.json, pool của production
// (thamSo thêm vào URL của pool, vd. pool_max_conns) và database của testdb
// (connection quản trị riêng).
func dbFTS(t *testing.T, thamSo url.Values) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, v := range thamSo {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: u.String()})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	for _, d := range docDongFTS(t) {
		// Chuỗi Go gửi dạng text: Postgres parse đúng chữ của file ('NaN', 't').
		if _, err := db.Conn.Exec(context.Background(), `INSERT INTO catalog.product_view
			(id, name, shop_name, status, deleted, shop_id, category_id, min_price, max_price, avg_rating,
			 review_count, is_flash_sale, slug, thumbnail_url, sold_count, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			        '2026-09-30 10:00:00', '2026-09-30 10:00:00')`,
			d.ID, d.Name, d.ShopName, d.Status, d.Deleted, d.ShopID, d.CategoryID, d.MinPrice, d.MaxPrice,
			d.AvgRating, d.ReviewCount, d.IsFlashSale, d.Slug, d.ThumbnailURL, d.SoldCount); err != nil {
			t.Fatalf("chèn %s: %v", d.ID, err)
		}
	}
	return pool, db
}

// ketQuaNodePG là kết quả một câu chạy như node-pg: cột (tên, OID) và dòng
// dạng text (nil ⇒ NULL), hoặc SQLSTATE khi câu lỗi.
type ketQuaNodePG struct {
	cot  []pgconn.FieldDescription
	dong [][]*string
	ma   string
}

// chayNodePG chạy sql như node-pg 8.20 dưới adapter-pg: Parse không khai kiểu
// tham số, Bind mọi tham số ở dạng text, kết quả dạng text.
func chayNodePG(t *testing.T, pool *pgxpool.Pool, sql string, thamSo []*string) ketQuaNodePG {
	t.Helper()
	c, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	gt := make([][]byte, len(thamSo))
	for i, s := range thamSo {
		if s != nil {
			gt[i] = []byte(*s)
		}
	}
	kq := c.Conn().PgConn().ExecParams(context.Background(), sql, gt, nil, nil, nil).Read()
	if kq.Err != nil {
		var pgErr *pgconn.PgError
		if !errors.As(kq.Err, &pgErr) {
			t.Fatalf("lỗi không phải của Postgres: %v", kq.Err)
		}
		return ketQuaNodePG{ma: pgErr.Code}
	}
	ra := ketQuaNodePG{cot: kq.FieldDescriptions}
	for _, r := range kq.Rows {
		dong := make([]*string, len(r))
		for i, b := range r {
			if b != nil {
				s := string(b)
				dong[i] = &s
			}
		}
		ra.dong = append(ra.dong, dong)
	}
	return ra
}

// chuoiTuCon: giá trị của con trỏ chuỗi, nil ⇒ "NULL" (để so và in).
func chuoiTuCon(ds []*string) []string {
	var ra []string
	for _, s := range ds {
		if s == nil {
			ra = append(ra, "NULL")
		} else {
			ra = append(ra, *s)
		}
	}
	return ra
}

// oidCotFTS: OID Postgres trả cho 11 cột của câu FTS — đúng OID mà probe khai
// cho adapter (COT của p-search-fts-sql.mjs).
var oidCotFTS = []uint32{2950, 2950, 25, 25, 25, 23, 1700, 1700, 1700, 23, 16}

// Postgres trả 34 dòng của fts-dong.json ĐÚNG từng chữ text của file, với
// đúng OID mà probe khai: dòng mà probe đưa qua adapter + mapping của Nest
// (mục anhXa) chính là dòng mà Nest nhận từ database này.
func TestFTS_DongTextCuaPostgres_KhopFileDong(t *testing.T) {
	pool, _ := dbFTS(t, nil)
	kq := chayNodePG(t, pool, `SELECT "id", "shop_id", "name", "slug", "thumbnail_url", "sold_count", "min_price",
		"max_price", "avg_rating", "review_count", "is_flash_sale" FROM "catalog"."product_view" ORDER BY "id"`, nil)
	if kq.ma != "" {
		t.Fatalf("SQLSTATE %s", kq.ma)
	}
	var oid []uint32
	for _, c := range kq.cot {
		oid = append(oid, c.DataTypeOID)
	}
	if !slices.Equal(oid, oidCotFTS) {
		t.Errorf("OID cột = %v, muốn %v", oid, oidCotFTS)
	}
	ds := docDongFTS(t)
	if len(kq.dong) != len(ds) {
		t.Fatalf("%d dòng, muốn %d", len(kq.dong), len(ds))
	}
	for i, d := range ds {
		if got, muon := chuoiTuCon(kq.dong[i]), chuoiTuCon(d.cotText()); !slices.Equal(got, muon) {
			t.Errorf("dòng %s:\n Postgres %q\n file     %q", maFTS(d.ID), got, muon)
		}
	}
}

// itemNest: item mà Nest dựng cho từng dòng (mục anhXa một dòng), theo id.
func itemNest(t *testing.T, anhXas []mucProbeFTS) map[string]string {
	t.Helper()
	ra := map[string]string{}
	for _, m := range anhXas {
		if len(m.Dong) != 1 {
			continue
		}
		var d struct{ Items []json.RawMessage }
		if err := json.Unmarshal([]byte(m.DuLieu), &d); err != nil || len(d.Items) != 1 {
			t.Fatalf("%s: %v", m.Ten, err)
		}
		ra[m.Dong[0]] = string(d.Items[0])
	}
	return ra
}

// kqFTS: dãy mã dòng theo thứ tự trả về, hoặc SQLSTATE khi câu lỗi.
type kqFTS struct {
	ids []string
	ma  string
}

func (k kqFTS) String() string {
	if k.ma != "" {
		return "lỗi " + k.ma
	}
	return "[" + strings.Join(k.ids, " ") + "]"
}

// chayGoFTS chạy timFTS của store production trên pool cho query thô raw;
// trả kết quả, các dòng và data (nil khi lỗi).
func chayGoFTS(t *testing.T, s *storeFTS, raw string) (kqFTS, []itemFTS, json.RawMessage) {
	t.Helper()
	items, err := s.timFTS(context.Background(), dtoThu(t, raw))
	if err != nil {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) {
			t.Fatalf("%s: lỗi không phải của Postgres: %v", raw, err)
		}
		return kqFTS{ma: pgErr.Code}, nil, nil
	}
	if items == nil {
		t.Fatalf("%s: timFTS trả slice nil, muốn slice rỗng khi không có dòng", raw)
	}
	var k kqFTS
	for _, it := range items {
		k.ids = append(k.ids, maFTS(it.ID.String()))
	}
	data, soItem, err := duLieuFTS(items)
	if err != nil || soItem != len(items) {
		t.Fatalf("%s: duLieuFTS = %d item (%v), muốn %d", raw, soItem, err, len(items))
	}
	return k, items, data
}

// Cả 229 query có câu của p-search-fts-sql.mjs trên cùng database: dãy id
// của Go trùng câu Prisma nguyên văn chạy như node-pg (hoặc cùng SQLSTATE:
// category/shopId "abc" ⇒ 22P02); dòng Prisma nhận trùng chữ của file; item Go
// trùng TỪNG BYTE item mà Nest dựng cho cùng dòng (mục anhXa).
func TestTimFTS_KhopCauPrismaNguyenVan_TrenCungDB(t *testing.T) {
	pool, _ := dbFTS(t, nil)
	s := newStoreFTS(pool)
	sqls, _, anhXas := docProbeFTS(t)
	nest := itemNest(t, anhXas)
	theoID := map[string]dongFTS{}
	for _, d := range docDongFTS(t) {
		theoID[d.ID] = d
	}
	var soCa, soCoDong, soDu24, soLoi int
	for _, m := range sqls {
		if m.SQL == nil {
			continue
		}
		soCa++
		p := chayNodePG(t, pool, *m.SQL, m.ThamSo)
		pk := kqFTS{ma: p.ma}
		for _, r := range p.dong {
			d, co := theoID[*r[0]]
			if !co || !slices.Equal(chuoiTuCon(r), chuoiTuCon(d.cotText())) {
				t.Fatalf("%s: dòng Prisma %q khác file", m.Ten, chuoiTuCon(r))
			}
			pk.ids = append(pk.ids, maFTS(*r[0]))
		}
		g, items, data := chayGoFTS(t, s, m.Query)
		if !slices.Equal(g.ids, pk.ids) || g.ma != pk.ma {
			t.Errorf("%s (%s):\n Go     %v\n Prisma %v", m.Ten, m.Query, g, pk)
			continue
		}
		switch {
		case g.ma != "":
			soLoi++
			continue
		case len(g.ids) == 24:
			soDu24++
		}
		if len(g.ids) > 0 {
			soCoDong++
		}
		var d struct{ Items []json.RawMessage }
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		for i, it := range items {
			if got, muon := string(d.Items[i]), nest[it.ID.String()]; got != muon {
				t.Errorf("%s, dòng %s:\n Go   %s\n Nest %s", m.Ten, maFTS(it.ID.String()), got, muon)
			}
		}
	}
	t.Logf("%d câu, %d có dòng (%d đủ 24 dòng), %d lỗi Postgres", soCa, soCoDong, soDu24, soLoi)
	if soCa != 229 || soCoDong != 184 || soDu24 != 69 || soLoi != 2 {
		t.Errorf("phủ khác lần chạy mốc: %d câu, %d có dòng, %d đủ 24, %d lỗi", soCa, soCoDong, soDu24, soLoi)
	}
}

// Ca của spec §13.B trên dữ liệu thử, kết quả chép từ lần chạy thật (hai
// phía trùng nhau ở TestTimFTS_KhopCauPrismaNguyenVan_TrenCungDB):
//   - LIMIT = min(limit, 24): 31 dòng khớp "seed"; limit=5 ⇒ 5, limit=100 ⇒ 24;
//   - ts_rank giảm dần rồi id tăng dần: dòng 4 ("Seed seed seed") rồi 12
//     ("Seed bronze" của "Seed Shop") đứng đầu;
//   - dòng giá NULL (2) bị loại khi có minPrice (kể cả minPrice=0), dòng NaN
//     (9) lọt minPrice và bị loại bởi maxPrice; 120000.5 (3) bị loại khi
//     maxPrice=120000 (so min_price, NB-006);
//   - tsquery có dấu ra 0 dòng (NB-008), bản không dấu ra dòng 7;
//   - dòng ẩn (5) và đã xoá (6) không bao giờ ra.
func TestTimFTS_CaSpec(t *testing.T) {
	pool, _ := dbFTS(t, nil)
	s := newStoreFTS(pool)
	for _, ca := range []struct{ raw, muon string }{
		{"q=seed", "[4 12 1 2 3 7 8 9 10 11 13 14 15 16 17 18 19 20 21 22 23 24 25 26]"},
		{"q=seed&limit=5", "[4 12 1 2 3]"},
		{"q=seed&limit=100", "[4 12 1 2 3 7 8 9 10 11 13 14 15 16 17 18 19 20 21 22 23 24 25 26]"},
		{"q=seed&minPrice=0", "[4 12 1 3 7 8 9 10 11 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27]"},
		{"q=seed&maxPrice=120000", "[4 7 8 11]"},
		{"q=seed&minPrice=100000&maxPrice=200000", "[12 1 3 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33]"},
		{"q=s%E1%BA%A3n%20ph%E1%BA%A9m", "[]"},
		{"q=san%20pham", "[7]"},
		// @ToBoolean() (Nest 475ac71): false ⇒ false, 1 ⇒ true.
		{"q=seed&isFlashSale=false", "[4 1 2 8 9 11 15 17 19 21 23 25 27 29 31 33]"},
		{"q=seed&isFlashSale=1", "[12 3 7 10 13 14 16 18 20 22 24 26 28 30 32]"},
		{"q=seed&shopId=abc", "lỗi 22P02"},
		{"q=seed&category=abc", "lỗi 22P02"},
		{"q=...&shopId=abc", "[]"},
	} {
		if g, _, _ := chayGoFTS(t, s, ca.raw); g.String() != ca.muon {
			t.Errorf("%s: = %v, muốn %s", ca.raw, g, ca.muon)
		}
	}
}

// category/shopId không phải UUID ⇒ lỗi Postgres 22P02 đi lên nguyên, và
// httpx map thành 500 `Internal server error` như Nest (NB-009).
func TestTimFTS_KhongPhaiUUID_500(t *testing.T) {
	pool, _ := dbFTS(t, nil)
	s := newStoreFTS(pool)
	for _, raw := range []string{"q=seed&shopId=abc", "q=seed&category=abc", "q=seed&shopId=%7Babc%7D"} {
		_, err := s.timFTS(context.Background(), dtoThu(t, raw))
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("%s: err = %v, muốn SQLSTATE 22P02", raw, err)
			continue
		}
		if status, msg := httpx.StatusFor(err); status != http.StatusInternalServerError || msg != "Internal server error" {
			t.Errorf("%s: StatusFor = %d %q, muốn 500", raw, status, msg)
		}
	}
}

// Hết hạn câu truy vấn (S30, mở rộng ID-015; hạn tiêm được: 300 ms thay 8 s)
// khi Postgres đang chạy câu: pgx trả lỗi khớp context.DeadlineExceeded ngay
// (⇒ 500) và gửi CancelRequest, nên backend thôi chờ, không treo tới khi câu
// xong. ctx gốc KHÔNG hạn (service chạy dưới context.WithoutCancel, S53). Câu
// bị giữ bằng khoá ACCESS EXCLUSIVE trên bảng từ connection khác; câu có
// shopId chưa được describe trên connection đó, nên khoá chặn từ bước describe.
func TestTimFTS_HetHan_HuyTruyVanPhiaPostgres(t *testing.T) {
	pool, db := dbFTS(t, nil)
	const han = 300 * time.Millisecond
	s := &storeFTS{nguon: poolCoHan{pool: pool, han: pg.HanLayKetNoi}, han: han}
	ctx := context.Background()
	if _, err := s.timFTS(ctx, dtoThu(t, "q=seed")); err != nil { // mở sẵn connection
		t.Fatal(err)
	}
	tx, err := db.Conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE catalog.product_view IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	err, troi := trongTran(t, 5*time.Second, func() error {
		_, err := s.timFTS(ctx, dtoThu(t, "q=seed&shopId="+tienToFTS+"00000000a001"))
		return err
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, muốn context.DeadlineExceeded", err)
	}
	if troi < han || troi > 3*time.Second {
		t.Errorf("trả lỗi sau %v, muốn ngay khi hết hạn %v", troi, han)
	}
	if status, _ := httpx.StatusFor(err); status != http.StatusInternalServerError {
		t.Errorf("StatusFor = %d, muốn 500", status)
	}
	var cho int
	for i := 0; i < 50; i++ {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&cho); err != nil {
			t.Fatal(err)
		}
		if cho == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if cho != 0 {
		t.Errorf("sau 5 giây vẫn còn %d backend chờ khoá: câu không bị huỷ phía Postgres", cho)
	}
}

// poolCanFTS: pool thật MaxConns 1 trên dữ liệu FTS, kết nối duy nhất bị test
// giữ. nha trả kết nối (gọi nhiều lần được, kể cả từ goroutine khác); Cleanup
// cũng gọi nó, TRƯỚC pool.Close (Close chờ mọi kết nối được trả).
func poolCanFTS(t *testing.T) (*pgxpool.Pool, func()) {
	t.Helper()
	pool, _ := dbFTS(t, url.Values{"pool_max_conns": {"1"}})
	giu, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var mot sync.Once
	nha := func() { mot.Do(giu.Release) }
	t.Cleanup(nha)
	return pool, nha
}

// Pool cạn: timFTS chờ lấy kết nối đúng hạn của nguon rồi trả lỗi khớp
// context.DeadlineExceeded (Nest: pool Prisma chờ connectionTimeoutMillis
// 10 s rồi ném ⇒ 500); nhả kết nối ⇒ lần sau chạy được.
func TestTimFTS_PoolCan_HetHanLayKetNoi(t *testing.T) {
	pool, nha := poolCanFTS(t)
	const han = 300 * time.Millisecond
	s := &storeFTS{nguon: poolCoHan{pool: pool, han: han}, han: pg.TimeoutTruyVanDong}
	chay := func() error { _, err := s.timFTS(context.Background(), dtoThu(t, "q=seed")); return err }

	err, troi := trongTran(t, 3*time.Second, chay)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("pool cạn: err = %v, muốn context.DeadlineExceeded", err)
	}
	if troi < han || troi > 2*time.Second {
		t.Errorf("pool cạn: trả sau %v, muốn khoảng %v", troi, han)
	}
	nha()
	if err, _ := trongTran(t, 3*time.Second, chay); err != nil {
		t.Errorf("sau khi nhả: %v", err)
	}
}

// Hạn của câu (s.han, S30) tính từ lúc CÓ kết nối, không gồm thời gian chờ
// pool (hạn chờ là của nguon, 10 s như Nest): pool cạn 600 ms rồi được nhả,
// hạn câu 300 ms, hạn chờ 3 s ⇒ timFTS vẫn chạy xong và trả đủ 24 dòng.
func TestTimFTS_HanCauTinhTuLucCoKetNoi(t *testing.T) {
	pool, nha := poolCanFTS(t)
	s := &storeFTS{nguon: poolCoHan{pool: pool, han: 3 * time.Second}, han: 300 * time.Millisecond}
	go func() {
		time.Sleep(600 * time.Millisecond)
		nha()
	}()
	type kq struct {
		ds  []itemFTS
		err error
	}
	r, troi := trongTran(t, 5*time.Second, func() kq {
		ds, err := s.timFTS(context.Background(), dtoThu(t, "q=seed"))
		return kq{ds, err}
	})
	if r.err != nil || len(r.ds) != 24 {
		t.Errorf("= %d dòng (%v), muốn 24 dòng, không lỗi", len(r.ds), r.err)
	}
	if troi < 600*time.Millisecond {
		t.Errorf("trả sau %v, muốn sau khi pool được nhả (600ms)", troi)
	}
}

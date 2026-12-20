package review

// Integration test consumer review.aggregation (SP4a Task 9) trên Postgres
// THẬT: database trắng (test/testdb) + rbac/auth-seed + seed replay
// review-tonghop.sql, message chạy qua CHÍNH inbox.XuLy (tx, khử trùng, Nack)
// như broker giao. Giá trị kỳ vọng tính tay từ review-aggregation.service.ts
// (ghi ở từng test) và khớp dòng Nest ghi trong replay
// worker-review-aggregation. Skip khi -short (testdb).

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	spRong  = "01900000-0000-7000-8000-000000400001" // avg NULL, count 0
	spBay   = "01900000-0000-7000-8000-000000400002" // avg 4.00, count 7, {3:1,4:5,5:1}
	spMot   = "01900000-0000-7000-8000-000000400004" // avg 1.00, count 1, {1:1}
	spSatTr = "01900000-0000-7000-8000-000000400008" // avg 9.99, count 1
)

var lucTongHop = time.Date(2026, 11, 14, 3, 4, 5, 678000000, time.UTC)

type moiTruongTongHop struct {
	pool *pgxpool.Pool
	cs   map[string]inbox.Consumer
}

func moiTongHop(t *testing.T) moiTruongTongHop {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "review-tonghop.sql"} {
		testdb.NapSeed(t, db, s)
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New: %v", err)
	}
	t.Cleanup(pool.Close)
	m := New(Deps{DB: pool, Now: func() time.Time { return lucTongHop }, Logger: slog.New(slog.DiscardHandler)})
	cs := map[string]inbox.Consumer{}
	for _, c := range ConsumerTongHop(m) {
		cs[c.Queue] = c
	}
	return moiTruongTongHop{pool: pool, cs: cs}
}

func (m moiTruongTongHop) gui(t *testing.T, queue, id, body string) inbox.KetQua {
	t.Helper()
	c, ok := m.cs[queue]
	if !ok {
		t.Fatalf("không có consumer cho %s", queue)
	}
	return inbox.XuLy(context.Background(), m.pool, c, inbox.TinNhanDen{Body: []byte(body), MessageID: id},
		pg.HanTxTheoEnv("test"), slog.New(slog.DiscardHandler))
}

// dongRating: các cột rating của sản phẩm dạng Postgres in ra (::text).
type dongRating struct {
	avg                   *string
	count                 int
	dist                  string
	ratingLuc, capNhatLuc time.Time
}

func (m moiTruongTongHop) rating(t *testing.T, id string) dongRating {
	t.Helper()
	var d dongRating
	err := m.pool.QueryRow(context.Background(), `SELECT avg_rating::text, review_count, star_distribution::text,
		COALESCE(rating_updated_at, 'epoch'), updated_at FROM catalog.products WHERE id = $1`, id).
		Scan(&d.avg, &d.count, &d.dist, &d.ratingLuc, &d.capNhatLuc)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (m moiTruongTongHop) dem(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := m.pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func chuoiHayNull(p *string) string {
	if p == nil {
		return "NULL"
	}
	return *p
}

func (m moiTruongTongHop) kiemRating(t *testing.T, id string, avg string, count int, dist string) {
	t.Helper()
	d := m.rating(t, id)
	if chuoiHayNull(d.avg) != avg || d.count != count || d.dist != dist {
		t.Errorf("%s: avg %s count %d dist %s; muốn avg %s count %d dist %s", id[len(id)-2:],
			chuoiHayNull(d.avg), d.count, d.dist, avg, count, dist)
	}
	if !d.ratingLuc.Equal(lucTongHop) || !d.capNhatLuc.Equal(lucTongHop) {
		t.Errorf("%s: rating_updated_at %v, updated_at %v; muốn cả hai %v (new Date() và @updatedAt)",
			id[len(id)-2:], d.ratingLuc, d.capNhatLuc, lucTongHop)
	}
}

// applyCreate rating 5 trên sản phẩm rỗng: newAvg = (0·0 + 5)/1 = 5 ⇒
// avg_rating 5.00 (numeric(3,2)), count 1, dist["5"]++; outbox
// rating.aggregated (aggregateType Product, aggregateId productId) payload
// { productId, avgRating: 5, reviewCount: 1 } (review-event.dispatcher.ts:135),
// created_at = đồng hồ app, PENDING, max_retries 5; dòng khử trùng của
// consumer "review.aggregation".
func TestTongHop_TaoMoi_SanPhamRong(t *testing.T) {
	m := moiTongHop(t)
	if kq := m.gui(t, "review.aggregation.created.q", "e1", `{"productId":"`+spRong+`","rating":5}`); kq != inbox.Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spRong, "5.00", 1, `{"1": 0, "2": 0, "3": 0, "4": 0, "5": 1}`)

	var loai, agg, ev, payload, status string
	var tao time.Time
	var maxRetries int
	err := m.pool.QueryRow(context.Background(), `SELECT aggregate_type, aggregate_id, event_type, payload::text, status::text,
		created_at, max_retries FROM platform.outbox_events`).Scan(&loai, &agg, &ev, &payload, &status, &tao, &maxRetries)
	if err != nil {
		t.Fatalf("đọc outbox (muốn đúng 1 dòng): %v", err)
	}
	muon := `{"avgRating": 5, "productId": "` + spRong + `", "reviewCount": 1}`
	if loai != "Product" || agg != spRong || ev != "rating.aggregated" || payload != muon || status != "PENDING" ||
		!tao.Equal(lucTongHop) || maxRetries != 5 {
		t.Errorf("outbox = %s %s %s %s %s %v %d; muốn Product %s rating.aggregated %s PENDING %v 5",
			loai, agg, ev, payload, status, tao, maxRetries, spRong, muon, lucTongHop)
	}
	if n := m.dem(t, `SELECT count(*) FROM platform.processed_events WHERE event_id = 'e1' AND consumer = 'review.aggregation'`); n != 1 {
		t.Errorf("processed_events e1 = %d dòng, muốn 1", n)
	}
	// Gửi lại cùng id: khử trùng, không gộp lần hai.
	if kq := m.gui(t, "review.aggregation.created.q", "e1", `{"productId":"`+spRong+`","rating":5}`); kq != inbox.Ack {
		t.Fatalf("lần hai KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spRong, "5.00", 1, `{"1": 0, "2": 0, "3": 0, "4": 0, "5": 1}`)
}

// toFixed của JS: (4·7 + 5)/8 = 4.125 đúng nhị phân ⇒ "4.13" (hoà lấy lên);
// payload giữ 4.125 chưa làm tròn.
func TestTongHop_TaoMoi_HoaToFixed(t *testing.T) {
	m := moiTongHop(t)
	if kq := m.gui(t, "review.aggregation.created.q", "e2", `{"productId":"`+spBay+`","rating":5}`); kq != inbox.Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spBay, "4.13", 8, `{"1": 0, "2": 0, "3": 1, "4": 5, "5": 2}`)
	var payload string
	if err := m.pool.QueryRow(context.Background(), `SELECT payload::text FROM platform.outbox_events`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if muon := `{"avgRating": 4.125, "productId": "` + spBay + `", "reviewCount": 8}`; payload != muon {
		t.Errorf("payload = %s, muốn %s", payload, muon)
	}
}

// onEdited in→in (PUBLISHED→FLAGGED) 3→5: avg = (4·7 − 3 + 5)/7 = 4.2857… ⇒
// 4.29, count giữ 7, dist[3]−−, dist[5]++; không ghi outbox.
func TestTongHop_Sua_InIn(t *testing.T) {
	m := moiTongHop(t)
	body := `{"productId":"` + spBay + `","oldRating":3,"newRating":5,"prevStatus":"PUBLISHED","nextStatus":"FLAGGED"}`
	if kq := m.gui(t, "review.aggregation.edited.q", "e3", body); kq != inbox.Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spBay, "4.29", 7, `{"1": 0, "2": 0, "3": 0, "4": 5, "5": 2}`)
	if n := m.dem(t, `SELECT count(*) FROM platform.outbox_events`); n != 0 {
		t.Errorf("outbox %d dòng, muốn 0 (chỉ onCreated emit)", n)
	}
}

// onRemoved rating 1 trên sản phẩm count 1: count về 0 ⇒ avg NULL, dist[1]
// = max(1 − 1, 0).
func TestTongHop_Xoa_VeKhong(t *testing.T) {
	m := moiTongHop(t)
	if kq := m.gui(t, "review.aggregation.removed.q", "e4", `{"productId":"`+spMot+`","rating":1,"prevStatus":"PUBLISHED"}`); kq != inbox.Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spMot, "NULL", 0, `{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}`)
}

// applyStatusChange HIDDEN→FLAGGED rating 2 ⇒ applyCreate: (28 + 2)/8 =
// 3.75, count 8, dist[2]++ (không emit); PUBLISHED→FLAGGED (in→in) không
// đụng dòng.
func TestTongHop_TrangThai(t *testing.T) {
	m := moiTongHop(t)
	if kq := m.gui(t, "review.aggregation.status.q", "e5",
		`{"productId":"`+spBay+`","rating":2,"prevStatus":"HIDDEN","nextStatus":"FLAGGED"}`); kq != inbox.Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	m.kiemRating(t, spBay, "3.75", 8, `{"1": 0, "2": 1, "3": 1, "4": 5, "5": 1}`)
	if kq := m.gui(t, "review.aggregation.status.q", "e6",
		`{"productId":"`+spMot+`","rating":1,"prevStatus":"PUBLISHED","nextStatus":"FLAGGED"}`); kq != inbox.Ack {
		t.Fatalf("in→in KetQua = %v, muốn Ack", kq)
	}
	if d := m.rating(t, spMot); chuoiHayNull(d.avg) != "1.00" || d.capNhatLuc.Equal(lucTongHop) {
		t.Errorf("in→in đã đụng dòng: avg %s updated_at %v", chuoiHayNull(d.avg), d.capNhatLuc)
	}
	if n := m.dem(t, `SELECT count(*) FROM platform.outbox_events`); n != 0 {
		t.Errorf("outbox %d dòng, muốn 0", n)
	}
}

// Lỗi giữa chừng: (9.99 + 50)/2 = 29.995 ⇒ "30.00" tràn numeric(3,2) ⇒
// rollback cả dòng khử trùng, Nack; productId không tồn tại ⇒
// findUniqueOrThrow ném ⇒ Nack; DB không đổi.
func TestTongHop_LoiGiuaChung_Nack(t *testing.T) {
	m := moiTongHop(t)
	truoc := m.rating(t, spSatTr)
	if kq := m.gui(t, "review.aggregation.created.q", "e7", `{"productId":"`+spSatTr+`","rating":50}`); kq != inbox.Nack {
		t.Fatalf("tràn numeric: KetQua = %v, muốn Nack", kq)
	}
	if kq := m.gui(t, "review.aggregation.created.q", "e8",
		`{"productId":"01900000-0000-7000-8000-000000409999","rating":5}`); kq != inbox.Nack {
		t.Fatalf("id không tồn tại: KetQua = %v, muốn Nack", kq)
	}
	if sau := m.rating(t, spSatTr); chuoiHayNull(sau.avg) != chuoiHayNull(truoc.avg) || sau.count != truoc.count ||
		sau.dist != truoc.dist || !sau.capNhatLuc.Equal(truoc.capNhatLuc) {
		t.Errorf("dòng đổi sau Nack: %+v ⇒ %+v", truoc, sau)
	}
	if n := m.dem(t, `SELECT (SELECT count(*) FROM platform.outbox_events) + (SELECT count(*) FROM platform.processed_events)`); n != 0 {
		t.Errorf("outbox + processed_events = %d dòng sau Nack, muốn 0", n)
	}
}

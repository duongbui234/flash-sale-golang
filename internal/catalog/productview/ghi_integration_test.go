package productview

// Integration test phía ghi + consumer product-view (SP4a Task 10) trên
// Postgres THẬT: database trắng (test/testdb) + rbac/auth-seed + seed replay
// product-view.sql; message chạy qua CHÍNH inbox.XuLy (tx, khử trùng, Nack)
// như broker giao. Kỳ vọng lấy từ Nest 475ac71: dòng view của rebuild là dump
// p-offline (testdata/rebuild-nest.json), còn lại ghi kèm từng test và khớp
// replay worker-product-view. Skip khi -short (testdb).

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	spDu      = "01900000-0000-7000-8000-000000500001" // đủ, view cũ có sẵn
	spFlash   = "01900000-0000-7000-8000-000000500002" // flash, CHƯA có view
	spXoa     = "01900000-0000-7000-8000-000000500004" // đã xoá mềm, view deleted 0
	spCampA   = "01900000-0000-7000-8000-000000500008" // campaign c2003, có view
	spCampB   = "01900000-0000-7000-8000-000000500009" // campaign c2003, chưa view
	spSlug    = "01900000-0000-7000-8000-000000500010" // slug trùng view mồ côi ⇒ 23505
	viewMoCoi = "01900000-0000-7000-8000-000000500099" // view không có product
	khongCo   = "01900000-0000-7000-8000-000000509999"
)

var lucGhi = time.Date(2026, 11, 14, 3, 4, 5, 678000000, time.UTC)

const qCampaign = "product-view.flash-campaign-activated.q"

type moiTruongGhi struct {
	pool *pgxpool.Pool
	g    *Ghi
	cs   map[string]inbox.Consumer
}

func moiGhi(t *testing.T) moiTruongGhi {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "product-view.sql"} {
		testdb.NapSeed(t, db, s)
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New: %v", err)
	}
	t.Cleanup(pool.Close)
	g := NewGhi(pool, hanTest, func() time.Time { return lucGhi }, slog.New(slog.DiscardHandler))
	cs := map[string]inbox.Consumer{}
	for _, c := range Consumers(g) {
		cs[c.Queue] = c
	}
	return moiTruongGhi{pool: pool, g: g, cs: cs}
}

func (m moiTruongGhi) gui(t *testing.T, queue, id, body string) inbox.KetQua {
	t.Helper()
	c, ok := m.cs[queue]
	if !ok {
		t.Fatalf("không có consumer cho %s", queue)
	}
	return inbox.XuLy(context.Background(), m.pool, c, inbox.TinNhanDen{Body: []byte(body), MessageID: id},
		hanTest, slog.New(slog.DiscardHandler))
}

// trongTx chạy f trong một tx rồi commit.
func (m moiTruongGhi) trongTx(t *testing.T, f func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// view: mọi cột của dòng catalog.product_view dạng ::text (như dump replay);
// nil khi không có dòng.
func (m moiTruongGhi) view(t *testing.T, id string) map[string]*string {
	t.Helper()
	rows, err := m.pool.Query(context.Background(), `SELECT * FROM catalog.product_view WHERE id = $1::uuid`, id)
	if err != nil {
		t.Fatal(err)
	}
	cot := rows.FieldDescriptions()
	rows.Close()
	chon := make([]string, len(cot))
	for i, c := range cot {
		q := pgx.Identifier{c.Name}.Sanitize()
		chon[i] = q + "::text"
	}
	gt := make([]*string, len(cot))
	dich := make([]any, len(cot))
	for i := range gt {
		dich[i] = &gt[i]
	}
	err = m.pool.QueryRow(context.Background(), `SELECT `+strings.Join(chon, ", ")+` FROM catalog.product_view WHERE id = $1::uuid`, id).Scan(dich...)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	ra := map[string]*string{}
	for i, c := range cot {
		ra[c.Name] = gt[i]
	}
	return ra
}

func s(p *string) string {
	if p == nil {
		return "<NULL>"
	}
	return *p
}

type suKienOutbox struct{ loai, id, su, payload string }

func (m moiTruongGhi) outbox(t *testing.T) []suKienOutbox {
	t.Helper()
	rows, err := m.pool.Query(context.Background(), `SELECT aggregate_type, aggregate_id, event_type, payload::text, created_at
		FROM platform.outbox_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []suKienOutbox
	for rows.Next() {
		var e suKienOutbox
		var luc time.Time
		if err := rows.Scan(&e.loai, &e.id, &e.su, &e.payload, &luc); err != nil {
			t.Fatal(err)
		}
		if !luc.Equal(lucGhi) {
			t.Errorf("outbox created_at %v, muốn đồng hồ app %v", luc, lucGhi)
		}
		ra = append(ra, e)
	}
	return ra
}

func (m moiTruongGhi) dem(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := m.pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func suKien(id string) suKienOutbox {
	return suKienOutbox{"ProductView", id, "product-view.updated", `{"productId": "` + id + `"}`}
}

func soSuKien(t *testing.T, got []suKienOutbox, muon ...suKienOutbox) {
	t.Helper()
	if len(got) != len(muon) {
		t.Fatalf("outbox %v, muốn %v", got, muon)
	}
	for i := range muon {
		if got[i] != muon[i] {
			t.Errorf("outbox[%d] = %+v, muốn %+v", i, got[i], muon[i])
		}
	}
}

// TestRebuild_KhopNest: RebuildTx từng sản phẩm của golden ⇒ dòng view (mọi
// cột ::text, kể cả search_vector GENERATED) bằng dòng Nest ghi; viewed_at là
// NOW() của tx (Nest: "<now-server>").
func TestRebuild_KhopNest(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	raw, err := os.ReadFile("testdata/rebuild-nest.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Dong []map[string]*string `json:"dong"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Dong) != 6 {
		t.Fatalf("golden có %d dòng, muốn 6", len(g.Dong))
	}
	var now time.Time
	m.trongTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT NOW()`).Scan(&now); err != nil {
			return err
		}
		for _, d := range g.Dong {
			if err := m.g.RebuildTx(ctx, tx, *d["id"]); err != nil {
				return err
			}
		}
		return nil
	})
	for _, muon := range g.Dong {
		got := m.view(t, *muon["id"])
		if got == nil {
			t.Fatalf("%s: không có dòng view sau rebuild", *muon["id"])
		}
		if len(got) != len(muon) {
			t.Errorf("%s: %d cột, golden %d", *muon["id"], len(got), len(muon))
		}
		for c, v := range muon {
			if c == "viewed_at" {
				var luc time.Time
				if err := m.pool.QueryRow(context.Background(), `SELECT viewed_at FROM catalog.product_view WHERE id = $1::uuid`, *muon["id"]).Scan(&luc); err != nil {
					t.Fatal(err)
				}
				if !luc.Equal(now.UTC().Truncate(time.Millisecond)) && luc.Sub(now.UTC()).Abs() > time.Millisecond {
					t.Errorf("%s: viewed_at %v, muốn NOW() của tx %v", *muon["id"], luc, now)
				}
				continue
			}
			if s(got[c]) != s(v) {
				t.Errorf("%s.%s = %s, Nest %s", *muon["id"], c, s(got[c]), s(v))
			}
		}
	}
}

// TestRebuild_SanPhamDaXoaHayKhongCo: WHERE p.deleted = 0 ⇒ 0 dòng, không lỗi;
// view cũ của sản phẩm đã xoá giữ nguyên (Nest giống hệt).
func TestRebuild_SanPhamDaXoaHayKhongCo(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	truoc := m.view(t, spXoa)
	m.trongTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if err := m.g.RebuildTx(ctx, tx, spXoa); err != nil {
			return err
		}
		return m.g.RebuildTx(ctx, tx, khongCo)
	})
	if sau := m.view(t, spXoa); s(sau["deleted"]) != "0" || s(sau["viewed_at"]) != s(truoc["viewed_at"]) {
		t.Errorf("view sản phẩm đã xoá bị đổi: deleted %s viewed_at %s", s(sau["deleted"]), s(sau["viewed_at"]))
	}
	if m.view(t, khongCo) != nil {
		t.Error("có view cho id không tồn tại")
	}
}

// TestRebuild_GhiOutboxProductViewUpdated: product.created ⇒ rebuild +
// product-view.updated vào outbox CÙNG tx dispatch (product-view.consumer.ts:
// 94-102): aggregateType ProductView, aggregateId = productId nguyên văn,
// payload {productId}, created_at đồng hồ app; dòng khử trùng consumer
// product-view; gửi lại cùng id ⇒ bỏ qua.
func TestRebuild_GhiOutboxProductViewUpdated(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	if kq := m.gui(t, "product-view.product-created.q", "e1", `{"productId":"`+spFlash+`"}`); kq != inbox.Ack {
		t.Fatalf("KetQua %v, muốn Ack", kq)
	}
	v := m.view(t, spFlash)
	if v == nil || s(v["is_flash_sale"]) != "true" || s(v["flash_sale_price"]) != "50.0000" || s(v["flash_sale_stock"]) != "7" {
		t.Fatalf("view sau rebuild: %v", v)
	}
	soSuKien(t, m.outbox(t), suKien(spFlash))
	if n := m.dem(t, `SELECT count(*) FROM platform.processed_events WHERE event_id = 'e1' AND consumer = 'product-view'`); n != 1 {
		t.Fatalf("processed_events e1/product-view: %d dòng", n)
	}
	if kq := m.gui(t, "product-view.product-created.q", "e1", `{"productId":"`+spFlash+`"}`); kq != inbox.Ack {
		t.Fatalf("gửi lại: KetQua %v, muốn Ack", kq)
	}
	if n := len(m.outbox(t)); n != 1 {
		t.Fatalf("gửi lại ghi thêm outbox: %d sự kiện", n)
	}
	// Chuỗi uuid dạng ngoặc nhọn: Postgres nhận, outbox giữ nguyên văn.
	ngoac := "{01900000000070008000000000500003}"
	if kq := m.gui(t, "product-view.product-updated.q", "e2", `{"productId":"`+ngoac+`"}`); kq != inbox.Ack {
		t.Fatalf("ngoặc nhọn: KetQua %v, muốn Ack", kq)
	}
	soSuKien(t, m.outbox(t), suKien(spFlash), suKien(ngoac))
}

// TestRebuild_LoiThiNack: productId null/số/chuỗi hỏng, slug trùng (23505)
// ⇒ Nack, không dòng nào đổi (Nest: nack cả 4).
func TestRebuild_LoiThiNack(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	for i, body := range []string{`{"productId":null}`, `{}`, `{"productId":5}`, `{"productId":"abc"}`,
		`{"productId":"` + spSlug + `"}`, `null`} {
		if kq := m.gui(t, "product-view.flash-item-added.q", "e"+string(rune('a'+i)), body); kq != inbox.Nack {
			t.Errorf("%s: KetQua %v, muốn Nack", body, kq)
		}
	}
	if n := len(m.outbox(t)); n != 0 {
		t.Errorf("outbox có %d sự kiện, muốn 0", n)
	}
	if n := m.dem(t, `SELECT count(*) FROM platform.processed_events`); n != 0 {
		t.Errorf("processed_events có %d dòng, muốn 0", n)
	}
}

// TestCampaignActivated_RebuildMoiProduct: rebuild từng sản phẩm theo thứ tự
// mảng, mỗi cái một sự kiện (kể cả trùng, đã xoá, không tồn tại); phần tử
// null: lỗi kiểm tra của Prisma (không SQL) bị nuốt, vòng chạy tiếp.
func TestCampaignActivated_RebuildMoiProduct(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	body := `{"campaignId":"c","affectedProductIds":["` + spCampA + `",null,"` + spCampB + `","` + spXoa + `","` + spCampA + `"]}`
	if kq := m.gui(t, qCampaign, "e1", body); kq != inbox.Ack {
		t.Fatalf("KetQua %v, muốn Ack", kq)
	}
	for _, id := range []string{spCampA, spCampB} {
		if v := m.view(t, id); v == nil || s(v["is_flash_sale"]) != "true" {
			t.Errorf("%s: view sau rebuild %v", id, v)
		}
	}
	soSuKien(t, m.outbox(t), suKien(spCampA), suKien(spCampB), suKien(spXoa), suKien(spCampA))
	if n := m.dem(t, `SELECT count(*) FROM platform.processed_events`); n != 1 {
		t.Errorf("processed_events %d dòng, muốn 1", n)
	}
}

// TestCampaign_LoiSQLGiuaChung_AckKhongGhiGi: lỗi SQL của một sản phẩm bị
// nuốt nhưng làm hỏng tx; mọi câu sau lỗi 25P02 (cũng bị nuốt); COMMIT thành
// ROLLBACK, Prisma không ném ⇒ Ack, KHÔNG ghi gì (kể cả dòng khử trùng).
// Đo trên Nest: replay biến thể campaign-*-loi-*.
func TestCampaign_LoiSQLGiuaChung_AckKhongGhiGi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	for i, loi := range []string{`"abc"`, `"` + spSlug + `"`, `5`, `{}`, `[]`} {
		m := moiGhi(t)
		body := `{"campaignId":"c","affectedProductIds":["` + spCampA + `",` + loi + `,"` + spCampB + `"]}`
		if kq := m.gui(t, qCampaign, "e"+string(rune('a'+i)), body); kq != inbox.Ack {
			t.Fatalf("%s: KetQua %v, muốn Ack", loi, kq)
		}
		if n := len(m.outbox(t)); n != 0 {
			t.Errorf("%s: outbox %d sự kiện, muốn 0", loi, n)
		}
		if m.view(t, spCampB) != nil {
			t.Errorf("%s: có view %s (tx phải rollback)", loi, spCampB)
		}
		if n := m.dem(t, `SELECT count(*) FROM platform.processed_events`); n != 0 {
			t.Errorf("%s: processed_events %d dòng, muốn 0", loi, n)
		}
	}
}

// TestCampaign_KhongLapDuoc_Nack: affectedProductIds thiếu, null, số, object
// ⇒ for…of ném TypeError ⇒ Nack; chuỗi rỗng / mảng rỗng ⇒ Ack, chỉ dòng khử
// trùng; chuỗi khác rỗng ⇒ lặp từng ký tự (uuid hỏng) ⇒ tx hỏng ⇒ Ack rỗng.
func TestCampaign_KhongLapDuoc_Nack(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	for i, ids := range []string{``, `,"affectedProductIds":null`, `,"affectedProductIds":5`, `,"affectedProductIds":{}`} {
		if kq := m.gui(t, qCampaign, "n"+string(rune('a'+i)), `{"campaignId":"c"`+ids+`}`); kq != inbox.Nack {
			t.Errorf("%q: KetQua %v, muốn Nack", ids, kq)
		}
	}
	for i, ids := range []string{`""`, `[]`, `"abc"`} {
		if kq := m.gui(t, qCampaign, "a"+string(rune('a'+i)), `{"campaignId":"c","affectedProductIds":`+ids+`}`); kq != inbox.Ack {
			t.Errorf("%s: KetQua %v, muốn Ack", ids, kq)
		}
	}
	if n := m.dem(t, `SELECT count(*) FROM platform.processed_events`); n != 2 {
		t.Errorf("processed_events %d dòng, muốn 2 (chuỗi rỗng, mảng rỗng)", n)
	}
	if n := len(m.outbox(t)); n != 0 {
		t.Errorf("outbox %d sự kiện, muốn 0", n)
	}
}

// TestMarkDeleted: view có ⇒ deleted 1, viewed_at = updated_at = đồng hồ app;
// view chưa có (P2025) ⇒ bỏ qua, không lỗi; cả hai vẫn ghi sự kiện.
func TestMarkDeleted(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	if kq := m.gui(t, "product-view.product-deleted.q", "e1", `{"productId":"`+spDu+`"}`); kq != inbox.Ack {
		t.Fatalf("KetQua %v", kq)
	}
	if kq := m.gui(t, "product-view.product-deleted.q", "e2", `{"productId":"`+spFlash+`"}`); kq != inbox.Ack {
		t.Fatalf("view chưa có: KetQua %v", kq)
	}
	v := m.view(t, spDu)
	if s(v["deleted"]) != "1" || s(v["viewed_at"]) != "2026-11-14 03:04:05.678" || s(v["updated_at"]) != "2026-11-14 03:04:05.678" || s(v["name"]) != "Áo cũ" {
		t.Errorf("view sau markDeleted: deleted %s viewed_at %s updated_at %s name %s", s(v["deleted"]), s(v["viewed_at"]), s(v["updated_at"]), s(v["name"]))
	}
	if m.view(t, spFlash) != nil {
		t.Error("markDeleted tạo view")
	}
	soSuKien(t, m.outbox(t), suKien(spDu), suKien(spFlash))
}

// TestApDiem: applyRatingUpdate — view có ⇒ UPDATE (numeric(3,2) làm tròn,
// phép Int); view chưa có (P2025) ⇒ rebuild (ngoài tx dispatch); tràn
// numeric(3,2) ⇒ lỗi kể cả khi id không có view (Nest: nack khongco-avg10).
func TestApDiem(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	ctx := context.Background()
	str := func(x string) *string { return &x }
	if err := m.g.ApDiem(ctx, spDu, str("4.125"), PhepDanhGia{phep: "set", n: 3}); err != nil {
		t.Fatal(err)
	}
	v := m.view(t, spDu)
	if s(v["avg_rating"]) != "4.13" || s(v["review_count"]) != "3" || s(v["viewed_at"]) != "2026-11-14 03:04:05.678" || s(v["updated_at"]) != "2026-11-14 03:04:05.678" {
		t.Errorf("sau ApDiem: avg %s count %s viewed %s updated %s", s(v["avg_rating"]), s(v["review_count"]), s(v["viewed_at"]), s(v["updated_at"]))
	}
	if err := m.g.ApDiem(ctx, spDu, nil, PhepDanhGia{phep: "increment", n: 4}); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, spDu); s(v["avg_rating"]) != "<NULL>" || s(v["review_count"]) != "7" {
		t.Errorf("increment: avg %s count %s", s(v["avg_rating"]), s(v["review_count"]))
	}
	if err := m.g.ApDiem(ctx, spDu, str("NaN"), PhepDanhGia{}); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, spDu); s(v["avg_rating"]) != "NaN" || s(v["review_count"]) != "7" {
		t.Errorf("NaN, giữ count: avg %s count %s", s(v["avg_rating"]), s(v["review_count"]))
	}
	// P2025 ⇒ rebuild: view mới lấy điểm của products, không phải payload.
	if err := m.g.ApDiem(ctx, spFlash, str("4.75"), PhepDanhGia{phep: "set", n: 4}); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, spFlash); v == nil || s(v["avg_rating"]) != "<NULL>" || s(v["review_count"]) != "0" || s(v["total_stock"]) != "40" {
		t.Errorf("fallback rebuild: %v", v)
	}
	for _, c := range []struct {
		id  string
		avg string
	}{{spDu, "10"}, {khongCo, "10"}, {spDu, "Infinity"}} {
		if err := m.g.ApDiem(ctx, c.id, str(c.avg), PhepDanhGia{phep: "set", n: 1}); err == nil {
			t.Errorf("ApDiem(%s, %s) không lỗi, muốn tràn numeric(3,2)", c.id, c.avg)
		}
	}
	// Tràn int4 / chia 0 chỉ lỗi khi có dòng (Nest: p02-count-* ack qua rebuild).
	if err := m.g.ApDiem(ctx, spDu, str("1"), PhepDanhGia{phep: "divide", n: 0}); err == nil {
		t.Error("chia 0 trên dòng có thật không lỗi")
	}
	if err := m.g.ApDiem(ctx, khongCo, str("1"), PhepDanhGia{phep: "increment", n: 2147483647}); err != nil {
		t.Errorf("tràn int4 khi không có dòng: %v, muốn không lỗi (rebuild 0 dòng)", err)
	}
	if err := m.g.ApDiem(ctx, spSlug, str("1"), PhepDanhGia{phep: "set", n: 1}); err == nil {
		t.Error("fallback rebuild slug trùng không lỗi")
	}
}

// TestApDiem_TranKhiPlanGeneric: Prisma gửi tham số qua statement không tên
// nên Postgres luôn gập phép ép numeric(3,2) lúc plan ⇒ tràn lỗi cả khi không
// dòng nào khớp (Nest: nack khongco-avg10). pgx cache statement: sau vài lần
// Postgres có thể dùng plan generic, phép ép chỉ chạy theo dòng — ép trước
// bằng KiemDiemProductView giữ đúng hành vi. Ép plan generic để thấy.
func TestApDiem_TranKhiPlanGeneric(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	db := testdb.TaoDatabaseCoSchema(t)
	for _, f := range []string{"rbac.sql", "auth-seed.sql", "product-view.sql"} {
		testdb.NapSeed(t, db, f)
	}
	sep := "?"
	if strings.Contains(db.URL, "?") {
		sep = "&"
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL + sep + "plan_cache_mode=force_generic_plan"})
	if err != nil {
		t.Fatalf("pg.New: %v", err)
	}
	t.Cleanup(pool.Close)
	g := NewGhi(pool, hanTest, func() time.Time { return lucGhi }, slog.New(slog.DiscardHandler))
	muoi := "10"
	if err := g.ApDiem(context.Background(), khongCo, &muoi, PhepDanhGia{phep: "set", n: 1}); err == nil {
		t.Fatal("ApDiem(id không có view, avg 10) không lỗi dưới plan generic, muốn tràn numeric(3,2)")
	}
}

// TestApTonKho: applyStockUpdate — tổng GREATEST(total − reserved, 0) của SKU
// active; view chưa có ⇒ rebuild; slug trùng ở rebuild ⇒ lỗi.
func TestApTonKho(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	ctx := context.Background()
	if err := m.g.ApTonKho(ctx, spDu); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, spDu); s(v["total_stock"]) != "7" || s(v["viewed_at"]) != "2026-11-14 03:04:05.678" || s(v["name"]) != "Áo cũ" {
		t.Errorf("sau ApTonKho: total %s viewed %s name %s", s(v["total_stock"]), s(v["viewed_at"]), s(v["name"]))
	}
	if err := m.g.ApTonKho(ctx, viewMoCoi); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, viewMoCoi); s(v["total_stock"]) != "0" {
		t.Errorf("view mồ côi: total %s, muốn 0", s(v["total_stock"]))
	}
	if err := m.g.ApTonKho(ctx, spFlash); err != nil {
		t.Fatal(err)
	}
	if v := m.view(t, spFlash); v == nil || s(v["name"]) != "Áo flash" {
		t.Errorf("fallback rebuild: %v", v)
	}
	if err := m.g.ApTonKho(ctx, spSlug); err == nil {
		t.Error("fallback rebuild slug trùng không lỗi")
	}
	if err := m.g.ApTonKho(ctx, "abc"); err == nil {
		t.Error("id hỏng không lỗi")
	}
}

// cauRebuild: đúng chữ SQL mà RebuildTx chạy — hằng rebuildProductView của
// code sqlc sinh (catalogdb/productview.sql.go), đọc bằng go/parser.
func cauRebuild(t *testing.T) string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "../internal/catalogdb/productview.sql.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			v := sp.(*ast.ValueSpec)
			if len(v.Names) == 1 && v.Names[0].Name == "rebuildProductView" {
				cau, err := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				return cau
			}
		}
	}
	t.Fatal("không thấy hằng rebuildProductView")
	return ""
}

// TestRebuild_ExplainKhongQuetToanBang (spec SP4 §4.4, spec tổng §7.7): một
// query cho cả hai đường. Có productId ⇒ plan đi products_pkey, không Seq
// Scan catalog.products; backfill (NULL) ⇒ vẫn plan được (quét products là
// đúng ý: dựng lại mọi sản phẩm).
func TestRebuild_ExplainKhongQuetToanBang(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres (testdb)")
	}
	m := moiGhi(t)
	ctx := context.Background()
	// Thêm 2000 sản phẩm để planner có lý do chọn index thay vì quét bảng nhỏ.
	if _, err := m.pool.Exec(ctx, `INSERT INTO catalog.products (shop_id, name, slug, updated_at)
		SELECT '01900000-0000-7000-8000-0000000c0092', 'Đệm ' || g, 'dem-' || g, '2026-01-01' FROM generate_series(1, 2000) g`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.pool.Exec(ctx, `ANALYZE catalog.products`); err != nil {
		t.Fatal(err)
	}
	cau := cauRebuild(t)
	plan := func(id *string) string {
		t.Helper()
		rows, err := m.pool.Query(ctx, "EXPLAIN (FORMAT TEXT) "+cau, id)
		if err != nil {
			t.Fatalf("EXPLAIN: %v", err)
		}
		defer rows.Close()
		var b strings.Builder
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			b.WriteString(l + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	id := spDu
	mot := plan(&id)
	if strings.Contains(mot, "Seq Scan on products") || !strings.Contains(mot, "products_pkey") {
		t.Errorf("plan rebuild một sản phẩm quét toàn bảng hoặc không dùng products_pkey:\n%s", mot)
	}
	if tat := plan(nil); !strings.Contains(tat, "on products p") {
		t.Errorf("plan backfill không đọc catalog.products:\n%s", tat)
	}
}

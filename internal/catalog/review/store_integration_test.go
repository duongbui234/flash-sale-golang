package review

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb) dựng từ db/schema.sql, nạp scripts/seed-sp1b.sql (dữ liệu
// review của lát 1c, spec §12.1), pool dựng bằng CHÍNH pg.New của production
// (CacheDescribe, codec uuid). `make test-int` phủ ./internal/...; skip khi
// -short.
//
// Mốc so sánh là câu Prisma NGUYÊN VĂN (prisma_test.go, chép bằng script từ
// output của scripts/probe/p-reviews-sql.mjs) chạy trên cùng dữ liệu với đúng
// tham số node-pg gửi.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	seedSP1B = "../../../scripts/seed-sp1b.sql"
	// Mọi id seed có dạng 5b1b0000-0000-7000-8000-<12 hex>.
	tienToSeed = "5b1b0000-0000-7000-8000-"
)

// idSeed: mã seed ("209", "7063") → uuid đủ.
func idSeed(ma string) string { return tienToSeed + strings.Repeat("0", 12-len(ma)) + ma }

// maSeed: uuid seed → mã 4 chữ số cuối (dễ đọc khi báo lệch); id khác giữ nguyên.
func maSeed(id string) string {
	if strings.HasPrefix(id, tienToSeed+"00000000") {
		return id[len(id)-4:]
	}
	return id
}

// poolSeed: database trắng + seed 1b/1c, và pool của production trên nó.
func poolSeed(t *testing.T) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	seed, err := os.ReadFile(seedSP1B)
	if err != nil {
		t.Fatalf("đọc seed: %v", err)
	}
	// Seed là SQL thuần: Exec không tham số chạy nguyên file bằng simple protocol.
	if _, err := db.Conn.Exec(ctx, string(seed)); err != nil {
		t.Fatalf("nạp %s: %v", seedSP1B, err)
	}
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool, db
}

// ketQua là dãy mã id theo thứ tự trả về, hoặc SQLSTATE khi câu lỗi.
type ketQua struct {
	ids []string
	ma  string
}

func (k ketQua) String() string {
	if k.ma != "" {
		return "lỗi " + k.ma
	}
	return "[" + strings.Join(k.ids, " ") + "]"
}

func maLoi(t *testing.T, err error) string {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("lỗi không phải của Postgres: %v", err)
	}
	return pgErr.Code
}

// thayGiaTri đổi productId và cursor của probe (kể cả dạng HOA) sang giá trị
// của ca đang chạy; "abc", "" và các tham số khác giữ nguyên.
func thayGiaTri(v any, pid, cid string) any {
	switch v {
	case probePID:
		return pid
	case probeCID:
		return cid
	case strings.ToUpper(probeCID):
		return strings.ToUpper(cid)
	}
	return v
}

// chayPrisma chạy câu Prisma nguyên văn của mục b với tham số như node-pg gửi.
func chayPrisma(t *testing.T, pool *pgxpool.Pool, b bienThePrisma, pid, cid string) ketQua {
	t.Helper()
	args := make([]any, len(b.params))
	for i, v := range b.params {
		args[i] = thayGiaTri(v, pid, cid)
	}
	rows, err := pool.Query(context.Background(), b.sql, args...)
	if err == nil {
		defer rows.Close()
		var k ketQua
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				t.Fatalf("đọc dòng: %v", err)
			}
			id, ok := vals[0].(uuid.UUID)
			if !ok {
				t.Fatalf("cột id kiểu %T", vals[0])
			}
			k.ids = append(k.ids, maSeed(id.String()))
		}
		if err = rows.Err(); err == nil {
			return k
		}
	}
	return ketQua{ma: maLoi(t, err)}
}

// chayGo chạy storeDong.danhSach với truyVan tương ứng mục b.
func chayGo(t *testing.T, s *storeDong, b bienThePrisma, pid, cid string) ketQua {
	t.Helper()
	tv := truyVan{productID: pid, boLoc: b.boLoc, lay: int64(b.boLoc.Limit) + 1, coCursor: b.coCursor}
	if b.coCursor {
		tv.cursorID = thayGiaTri(b.cursorID, pid, cid).(string)
	}
	rows, err := s.danhSach(context.Background(), tv)
	if err != nil {
		return ketQua{ma: maLoi(t, err)}
	}
	k := ketQua{ids: []string{}}
	for _, r := range rows {
		k.ids = append(k.ids, maSeed(r.ID.String()))
	}
	if len(k.ids) == 0 {
		k.ids = nil
	}
	return k
}

// Cả 13 mục của p-reviews-sql.mjs trên dữ liệu seed: dãy id của Go trùng câu
// Prisma nguyên văn, hoặc cùng SQLSTATE. Mục có cursor chạy với MỌI review seed
// làm cursor (70 của 209, 4 của 205: HIDDEN, FLAGGED, REMOVED, xoá mềm, product
// khác) cộng một id không tồn tại, trên product 209 và 205; mục không cursor
// chạy trên 209, 205, một product không có review (202) và một id không có
// product nào. Mục "abc" và chuỗi rỗng ra 22P02 ở cả hai phía.
func TestStore_KhopPrismaNguyenVan_13BienThe(t *testing.T) {
	pool, _ := poolSeed(t)
	s := newStoreDong(pool)

	var cursors []string
	for ma := 7001; ma <= 7066; ma++ {
		cursors = append(cursors, idSeed(fmt.Sprint(ma)))
	}
	for ma := 7101; ma <= 7104; ma++ {
		cursors = append(cursors, idSeed(fmt.Sprint(ma)))
	}
	cursors = append(cursors, idSeed("dead"))

	var soCa, soCoDong, soLoi int
	so := func(b bienThePrisma, pid, cid string) {
		t.Helper()
		p, g := chayPrisma(t, pool, b, pid, cid), chayGo(t, s, b, pid, cid)
		soCa++
		if len(g.ids) > 0 {
			soCoDong++
		}
		if g.ma != "" {
			soLoi++
		}
		if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
			t.Errorf("%s, product %s, cursor %s:\n Go     %v\n Prisma %v", b.ten, maSeed(pid), maSeed(cid), g, p)
		}
	}
	for _, b := range cacBienThePrisma {
		switch {
		case !b.coCursor:
			for _, sp := range []string{"209", "205", "202", "dead"} {
				so(b, idSeed(sp), "")
			}
		case b.cursorID != probeCID && b.cursorID != strings.ToUpper(probeCID):
			so(b, idSeed("209"), "") // "abc", "": giá trị cố định của probe
		default:
			for _, sp := range []string{"209", "205"} {
				for _, c := range cursors {
					so(b, idSeed(sp), c)
				}
			}
		}
	}
	t.Logf("%d ca, %d ca Go có dòng, %d ca lỗi Postgres", soCa, soCoDong, soLoi)
	if soCa != 5*4+6*2*len(cursors)+2 || soCoDong < 400 || soLoi != 2 {
		t.Errorf("phủ không đủ: %d ca, %d có dòng, %d lỗi", soCa, soCoDong, soLoi)
	}
}

// listSeed gọi service thật trên pool seed.
func listSeed(t *testing.T, svc *service, sp string, b BoLoc) (*Trang, error) {
	t.Helper()
	return svc.List(context.Background(), idSeed(sp), b)
}

// Nối trang bằng nextCursor do CHÍNH service phát, limit 20 mặc định: mỗi sort
// ra đúng 3 trang phủ 60 review PUBLISHED sống của 209 theo đúng thứ tự
// ORDER BY của sort đó; trang 3 đầy mà nextCursor null (DB trả đúng limit dòng).
func TestService_NoiTrang_3TrangDu60(t *testing.T) {
	pool, _ := poolSeed(t)
	svc := newService(newStoreDong(pool))
	for sort, thuTu := range sortAllowlist {
		t.Run(sort, func(t *testing.T) {
			var ob []string
			for _, c := range thuTu {
				ob = append(ob, c.Cot+huong(c.Giam))
			}
			var muon []string
			rows, err := pool.Query(context.Background(), `SELECT id FROM catalog.product_reviews
				WHERE product_id = $1::text::uuid AND status = 'PUBLISHED' AND deleted_at IS NULL
				ORDER BY `+strings.Join(ob, ", "), idSeed("209"))
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				muon = append(muon, maSeed(id.String()))
			}
			rows.Close()

			var got []string
			cursor, soTrang := "", 0
			for {
				trang, err := listSeed(t, svc, "209", BoLoc{Sort: sort, Limit: 20, Cursor: cursor})
				if err != nil {
					t.Fatal(err)
				}
				soTrang++
				for _, r := range trang.Items {
					got = append(got, maSeed(r.ID.String()))
				}
				if trang.NextCursor == nil || soTrang > 5 {
					if len(trang.Items) != 20 {
						t.Errorf("trang cuối có %d item, muốn 20 (trang đầy mà nextCursor null)", len(trang.Items))
					}
					break
				}
				cursor = *trang.NextCursor
			}
			if soTrang != 3 || len(muon) != 60 || !slices.Equal(got, muon) {
				t.Errorf("%d trang, %d id:\n got %v\nmuốn %v", soTrang, len(got), got, muon)
			}
		})
	}
}

// Cursor biên của spec §12.A trên seed 209, sort recent, limit 20 (vị trí theo
// bảng ca biên của scripts/seed-sp1b.sql). Dòng cursor bị WHERE loại vẫn làm
// mốc, OFFSET 1 nuốt đúng MỘT dòng hợp lệ (KS-R8, port nguyên); id cursor đi
// nguyên văn tới Postgres: HOA và {uuid} hợp lệ, rác/rỗng ⇒ 22P02, NUL ⇒
// 22021, đều 500.
func TestService_CursorBien_Seed(t *testing.T) {
	pool, _ := poolSeed(t)
	svc := newService(newStoreDong(pool))
	luc := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, ca := range []struct {
		ten, id string
		dau     string // mã item đầu; "" ⇒ items rỗng
		so      int
		loi     string
	}{
		{"dòng hiện ở vị trí 11: trang sau từ vị trí 12", idSeed("7034"), "7026", 20, ""},
		{"HOA", strings.ToUpper(idSeed("7034")), "7026", 20, ""},
		{"{uuid}", "{" + idSeed("7034") + "}", "7026", 20, ""},
		{"HIDDEN giữa 11 và 12: nuốt 7026", idSeed("7063"), "7018", 20, ""},
		{"HIDDEN trong nhóm trùng created_at, id lớn nhất nhóm: nuốt 7039", idSeed("7064"), "7031", 20, ""},
		{"REMOVED xoá mềm giữa 30 và 31: nuốt 7057", idSeed("7065"), "7049", 20, ""},
		{"PUBLISHED xoá mềm giữa 50 và 51: nuốt 7019", idSeed("7066"), "7011", 9, ""},
		{"review của product 205 giữa 25 và 26: nuốt 7036", idSeed("7101"), "7028", 20, ""},
		{"FLAGGED (tính điểm, không hiện) giữa 10 và 11: nuốt 7034", idSeed("7061"), "7026", 20, ""},
		{"không tồn tại", idSeed("dead"), "", 0, ""},
		{"id rác", "abc", "", 0, "22P02"},
		{"id rỗng", "", "", 0, "22P02"},
		{"id có NUL", idSeed("7034") + "\x00", "", 0, "22021"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			trang, err := listSeed(t, svc, "209", BoLoc{Sort: "recent", Limit: 20, Cursor: pagination.Encode(ca.id, luc)})
			if ca.loi != "" {
				if err == nil || maLoi(t, err) != ca.loi {
					t.Fatalf("err = %v, muốn SQLSTATE %s", err, ca.loi)
				}
				if status, msg := httpx.StatusFor(err); status != http.StatusInternalServerError || msg != "Internal server error" {
					t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var dau string
			if len(trang.Items) > 0 {
				dau = maSeed(trang.Items[0].ID.String())
			}
			if dau != ca.dau || len(trang.Items) != ca.so {
				t.Errorf("item đầu %q, %d item; muốn %q, %d", dau, len(trang.Items), ca.dau, ca.so)
			}
			if ca.so == 0 && trang.NextCursor != nil {
				t.Errorf("trang rỗng mà nextCursor = %q", *trang.NextCursor)
			}
		})
	}
}

// Từng filter một trên seed 209 (bảng ca biên của scripts/seed-sp1b.sql),
// sort recent: các mục của probe chỉ có ba filter đi cùng nhau, nên ở đây khoá
// riêng từng điều kiện. Quirk hasMedia giữ nguyên: 7027 có images jsonb `null`
// vẫn được tính là có media (NOT images = '[]'), còn item của nó trả images [].
func TestService_FilterDonLe_Seed(t *testing.T) {
	pool, _ := poolSeed(t)
	svc := newService(newStoreDong(pool))
	for _, ca := range []struct {
		ten  string
		loc  BoLoc
		muon []string // tăng dần
	}{
		{"hasMedia", BoLoc{HasMedia: true}, []string{"7002", "7012", "7020", "7023", "7027", "7033", "7044", "7057"}},
		{"hasReply", BoLoc{HasReply: true}, []string{"7001", "7005", "7015", "7020", "7029", "7036", "7048", "7058"}},
		{"rating 2", BoLoc{Rating: 2}, []string{"7009", "7019", "7029", "7039", "7049", "7059"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			ca.loc.Sort, ca.loc.Limit = "recent", 50
			trang, err := listSeed(t, svc, "209", ca.loc)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range trang.Items {
				got = append(got, maSeed(r.ID.String()))
				if maSeed(r.ID.String()) == "7027" && string(r.Images) != "[]" {
					t.Errorf("7027: images = %s, muốn [] (jsonb null)", r.Images)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, ca.muon) {
				t.Errorf("= %v, muốn %v", got, ca.muon)
			}
		})
	}
}

// Map dòng → item khớp chính Postgres: với mọi review hiện của 209 và 205, JSON
// của item (qua json.Marshal như httpx) và một json_build_object dựng thẳng
// trên cột (thời gian dạng .SSSZ, jsonb `null` ⇒ []) bằng nhau sau
// jsjson.Normalize (bỏ khoảng trắng của Postgres và escape HTML của Go,
// ID-009). Khoá thứ tự 17 key, cột nào vào key nào, kiểu số, NULL và images.
func TestService_MapKhopPostgres(t *testing.T) {
	pool, _ := poolSeed(t)
	svc := newService(newStoreDong(pool))
	var items []Review
	for _, sp := range []string{"209", "205"} {
		cursor := ""
		for {
			trang, err := listSeed(t, svc, sp, BoLoc{Sort: "recent", Limit: 50, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, trang.Items...)
			if trang.NextCursor == nil {
				break
			}
			cursor = *trang.NextCursor
		}
	}
	if len(items) != 62 {
		t.Fatalf("%d item, muốn 62 (60 của 209, 2 của 205)", len(items))
	}
	const iso = `'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'`
	for _, it := range items {
		var pgJSON string
		if err := pool.QueryRow(context.Background(), `SELECT json_build_object(
			'id', id, 'productId', product_id, 'orderItemId', order_item_id, 'userId', user_id,
			'shopId', shop_id, 'rating', rating, 'comment', comment,
			'images', CASE WHEN jsonb_typeof(images) = 'null' THEN '[]'::jsonb ELSE images END,
			'videoUrl', video_url, 'status', status, 'isVerified', is_verified, 'sellerReply', seller_reply,
			'sellerReplyAt', to_char(seller_reply_at, `+iso+`), 'helpfulCount', helpful_count,
			'editedAt', to_char(edited_at, `+iso+`), 'editCount', edit_count,
			'createdAt', to_char(created_at, `+iso+`))::text
			FROM catalog.product_reviews WHERE id = $1`, it.ID).Scan(&pgJSON); err != nil {
			t.Fatal(err)
		}
		goJSON, err := json.Marshal(it)
		if err != nil {
			t.Fatal(err)
		}
		a, errA := jsjson.Normalize(goJSON)
		b, errB := jsjson.Normalize([]byte(pgJSON))
		if errA != nil || errB != nil || string(a) != string(b) {
			t.Errorf("review %s:\n Go %s\n PG %s", maSeed(it.ID.String()), a, b)
		}
	}
}

// Hết hạn context giữa lúc Postgres đang chạy câu: pgx trả lỗi hết hạn ngay (⇒
// 500) và gửi CancelRequest, nên backend thôi chờ, không treo tới khi xong câu
// (spec §12.2, S30; ID-015). Câu bị giữ bằng một khoá ACCESS EXCLUSIVE trên
// bảng từ connection khác.
func TestStore_HetHan_HuyTruyVanPhiaPostgres(t *testing.T) {
	pool, db := poolSeed(t)
	svc := newService(newStoreDong(pool))
	ctx := context.Background()
	if _, err := listSeed(t, svc, "209", BoLoc{Sort: "recent", Limit: 20}); err != nil { // mở sẵn connection
		t.Fatal(err)
	}
	tx, err := db.Conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE catalog.product_reviews IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	han, huy := context.WithTimeout(ctx, 300*time.Millisecond)
	defer huy()
	batDau := time.Now()
	_, err = svc.List(han, idSeed("209"), BoLoc{Sort: "recent", Limit: 20})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, muốn context.DeadlineExceeded", err)
	}
	if d := time.Since(batDau); d > 3*time.Second {
		t.Errorf("trả lỗi sau %v, muốn ngay khi hết hạn 300ms", d)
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

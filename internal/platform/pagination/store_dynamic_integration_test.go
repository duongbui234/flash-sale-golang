package pagination

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb) dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid). So dãy id của câu Go tối thiểu —
// WHERE không filter của route reviews + KeysetPrisma + ORDER BY + LIMIT/OFFSET
// bind — với câu Prisma NGUYÊN VĂN chạy trên cùng dữ liệu (spec §12.3). Module
// reviews (Task 8) có test riêng cho câu đầy đủ của nó.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// prismaCoCursor: câu Prisma 7.8.0 + adapter-pg phát cho `findMany({cursor:
// {id}, skip: 1, take, orderBy})` của ReviewService.runCursorQuery, chép bằng
// script từ PROBE-PRISMA của KS1c (.superpowers/sdd/ks1c-bang-chung/rv/
// probe-sql2.out, các mục "sort=<x> CO cursor"). Tham số node-pg gửi, đều là
// chuỗi: [productId, "PUBLISHED", cursorId × 3 (recent) | × 6, take, skip].
var prismaCoCursor = map[string]string{
	"recent":  `SELECT "catalog"."product_reviews"."id", "catalog"."product_reviews"."product_id", "catalog"."product_reviews"."order_id", "catalog"."product_reviews"."order_item_id", "catalog"."product_reviews"."user_id", "catalog"."product_reviews"."shop_id", "catalog"."product_reviews"."rating", "catalog"."product_reviews"."comment", "catalog"."product_reviews"."images", "catalog"."product_reviews"."video_url", "catalog"."product_reviews"."status"::text, "catalog"."product_reviews"."is_verified", "catalog"."product_reviews"."profanity_hits", "catalog"."product_reviews"."seller_reply", "catalog"."product_reviews"."seller_reply_at", "catalog"."product_reviews"."helpful_count", "catalog"."product_reviews"."edited_at", "catalog"."product_reviews"."edit_count", "catalog"."product_reviews"."created_at", "catalog"."product_reviews"."updated_at", "catalog"."product_reviews"."deleted_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."product_id" = $1 AND "catalog"."product_reviews"."status" = CAST($2::text AS "catalog"."ReviewStatus") AND "catalog"."product_reviews"."deleted_at" IS NULL AND (("catalog"."product_reviews"."created_at" = (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($3)) AND "catalog"."product_reviews"."id" <= (SELECT "catalog"."product_reviews"."id" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($4))) OR ("catalog"."product_reviews"."created_at" < (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($5))))) ORDER BY "catalog"."product_reviews"."created_at" DESC, "catalog"."product_reviews"."id" DESC LIMIT $6 OFFSET $7`,
	"helpful": `SELECT "catalog"."product_reviews"."id", "catalog"."product_reviews"."product_id", "catalog"."product_reviews"."order_id", "catalog"."product_reviews"."order_item_id", "catalog"."product_reviews"."user_id", "catalog"."product_reviews"."shop_id", "catalog"."product_reviews"."rating", "catalog"."product_reviews"."comment", "catalog"."product_reviews"."images", "catalog"."product_reviews"."video_url", "catalog"."product_reviews"."status"::text, "catalog"."product_reviews"."is_verified", "catalog"."product_reviews"."profanity_hits", "catalog"."product_reviews"."seller_reply", "catalog"."product_reviews"."seller_reply_at", "catalog"."product_reviews"."helpful_count", "catalog"."product_reviews"."edited_at", "catalog"."product_reviews"."edit_count", "catalog"."product_reviews"."created_at", "catalog"."product_reviews"."updated_at", "catalog"."product_reviews"."deleted_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."product_id" = $1 AND "catalog"."product_reviews"."status" = CAST($2::text AS "catalog"."ReviewStatus") AND "catalog"."product_reviews"."deleted_at" IS NULL AND (("catalog"."product_reviews"."helpful_count" = (SELECT "catalog"."product_reviews"."helpful_count" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($3)) AND "catalog"."product_reviews"."created_at" = (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($4)) AND "catalog"."product_reviews"."id" <= (SELECT "catalog"."product_reviews"."id" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($5))) OR ("catalog"."product_reviews"."helpful_count" = (SELECT "catalog"."product_reviews"."helpful_count" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($6)) AND "catalog"."product_reviews"."created_at" < (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($7))) OR ("catalog"."product_reviews"."helpful_count" < (SELECT "catalog"."product_reviews"."helpful_count" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($8))))) ORDER BY "catalog"."product_reviews"."helpful_count" DESC, "catalog"."product_reviews"."created_at" DESC, "catalog"."product_reviews"."id" DESC LIMIT $9 OFFSET $10`,
	"highest": `SELECT "catalog"."product_reviews"."id", "catalog"."product_reviews"."product_id", "catalog"."product_reviews"."order_id", "catalog"."product_reviews"."order_item_id", "catalog"."product_reviews"."user_id", "catalog"."product_reviews"."shop_id", "catalog"."product_reviews"."rating", "catalog"."product_reviews"."comment", "catalog"."product_reviews"."images", "catalog"."product_reviews"."video_url", "catalog"."product_reviews"."status"::text, "catalog"."product_reviews"."is_verified", "catalog"."product_reviews"."profanity_hits", "catalog"."product_reviews"."seller_reply", "catalog"."product_reviews"."seller_reply_at", "catalog"."product_reviews"."helpful_count", "catalog"."product_reviews"."edited_at", "catalog"."product_reviews"."edit_count", "catalog"."product_reviews"."created_at", "catalog"."product_reviews"."updated_at", "catalog"."product_reviews"."deleted_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."product_id" = $1 AND "catalog"."product_reviews"."status" = CAST($2::text AS "catalog"."ReviewStatus") AND "catalog"."product_reviews"."deleted_at" IS NULL AND (("catalog"."product_reviews"."rating" = (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($3)) AND "catalog"."product_reviews"."created_at" = (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($4)) AND "catalog"."product_reviews"."id" <= (SELECT "catalog"."product_reviews"."id" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($5))) OR ("catalog"."product_reviews"."rating" = (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($6)) AND "catalog"."product_reviews"."created_at" < (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($7))) OR ("catalog"."product_reviews"."rating" < (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($8))))) ORDER BY "catalog"."product_reviews"."rating" DESC, "catalog"."product_reviews"."created_at" DESC, "catalog"."product_reviews"."id" DESC LIMIT $9 OFFSET $10`,
	"lowest":  `SELECT "catalog"."product_reviews"."id", "catalog"."product_reviews"."product_id", "catalog"."product_reviews"."order_id", "catalog"."product_reviews"."order_item_id", "catalog"."product_reviews"."user_id", "catalog"."product_reviews"."shop_id", "catalog"."product_reviews"."rating", "catalog"."product_reviews"."comment", "catalog"."product_reviews"."images", "catalog"."product_reviews"."video_url", "catalog"."product_reviews"."status"::text, "catalog"."product_reviews"."is_verified", "catalog"."product_reviews"."profanity_hits", "catalog"."product_reviews"."seller_reply", "catalog"."product_reviews"."seller_reply_at", "catalog"."product_reviews"."helpful_count", "catalog"."product_reviews"."edited_at", "catalog"."product_reviews"."edit_count", "catalog"."product_reviews"."created_at", "catalog"."product_reviews"."updated_at", "catalog"."product_reviews"."deleted_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."product_id" = $1 AND "catalog"."product_reviews"."status" = CAST($2::text AS "catalog"."ReviewStatus") AND "catalog"."product_reviews"."deleted_at" IS NULL AND (("catalog"."product_reviews"."rating" = (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($3)) AND "catalog"."product_reviews"."created_at" = (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($4)) AND "catalog"."product_reviews"."id" <= (SELECT "catalog"."product_reviews"."id" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($5))) OR ("catalog"."product_reviews"."rating" = (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($6)) AND "catalog"."product_reviews"."created_at" < (SELECT "catalog"."product_reviews"."created_at" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($7))) OR ("catalog"."product_reviews"."rating" > (SELECT "catalog"."product_reviews"."rating" FROM "catalog"."product_reviews" WHERE ("catalog"."product_reviews"."id") = ($8))))) ORDER BY "catalog"."product_reviews"."rating" ASC, "catalog"."product_reviews"."created_at" DESC, "catalog"."product_reviews"."id" DESC LIMIT $9 OFFSET $10`,
}

const bangReview = "catalog.product_reviews"

// Bốn thứ tự của route reviews (spec §12.A, sortAllowlist).
var thuTuReviews = map[string][]CotSapXep{
	"recent":  {{"created_at", true}, {"id", true}},
	"helpful": {{"helpful_count", true}, {"created_at", true}, {"id", true}},
	"highest": {{"rating", true}, {"created_at", true}, {"id", true}},
	"lowest":  {{"rating", false}, {"created_at", true}, {"id", true}},
}

var cacSort = []string{"recent", "helpful", "highest", "lowest"}

// doiDollar đổi `?` của squirrel sang $batDau, $batDau+1… — test không được
// import squirrel (L6-squirrel), nên không dùng được sq.Dollar.
func doiDollar(sql string, batDau int) string {
	var b strings.Builder
	for _, c := range sql {
		if c == '?' {
			b.WriteString("$" + strconv.Itoa(batDau))
			batDau++
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// cauGo dựng câu Go tối thiểu cho một trang có cursor: như câu Prisma, trừ
// danh sách cột (chỉ id) và mệnh đề keyset (của KeysetPrisma).
func cauGo(t *testing.T, sort, productID, cursorID string, take int64) (string, []any) {
	t.Helper()
	thuTu := thuTuReviews[sort]
	keyset, keysetArgs, err := KeysetPrisma(bangReview, thuTu, cursorID).ToSql()
	if err != nil {
		t.Fatalf("ToSql: %v", err)
	}
	var ob []string
	for _, c := range thuTu {
		huong := " ASC"
		if c.Giam {
			huong = " DESC"
		}
		ob = append(ob, pg.IdentQuote("catalog", "product_reviews", c.Cot)+huong)
	}
	n := 3 + len(keysetArgs)
	sql := `SELECT "catalog"."product_reviews"."id" FROM "catalog"."product_reviews" WHERE (` +
		`"catalog"."product_reviews"."product_id" = $1::text::uuid AND ` +
		`"catalog"."product_reviews"."status" = CAST($2::text AS "catalog"."ReviewStatus") AND ` +
		`"catalog"."product_reviews"."deleted_at" IS NULL AND ` + doiDollar(keyset, 3) + `) ORDER BY ` +
		strings.Join(ob, ", ") + fmt.Sprintf(" LIMIT $%d OFFSET $%d", n, n+1)
	args := append([]any{productID, "PUBLISHED"}, keysetArgs...)
	return sql, append(args, take, int64(1))
}

// ketQua là dãy id, hoặc SQLSTATE khi câu lỗi.
type ketQua struct {
	ids  []string
	loiP string
}

func (k ketQua) String() string {
	if k.loiP != "" {
		return "lỗi " + k.loiP
	}
	return "[" + strings.Join(k.ids, " ") + "]"
}

// chay chạy câu và đổi id sang nhãn ngắn của bộ dữ liệu (nhan).
func chay(t *testing.T, pool *pgxpool.Pool, sql string, args []any) ketQua {
	t.Helper()
	rows, err := pool.Query(context.Background(), sql, args...)
	if err == nil {
		defer rows.Close()
		var ids []string
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				t.Fatalf("đọc dòng: %v", err)
			}
			id, ok := vals[0].(uuid.UUID)
			if !ok {
				t.Fatalf("cột id kiểu %T", vals[0])
			}
			ids = append(ids, nhan(id.String()))
		}
		err = rows.Err()
		if err == nil {
			return ketQua{ids: ids}
		}
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("lỗi không phải của Postgres: %v", err)
	}
	return ketQua{loiP: pgErr.Code}
}

// chayPrisma chạy câu Prisma nguyên văn với tham số như node-pg gửi.
func chayPrisma(t *testing.T, pool *pgxpool.Pool, sort, productID, cursorID string, take int64) ketQua {
	t.Helper()
	args := []any{productID, "PUBLISHED"}
	for range len(thuTuReviews[sort]) * (len(thuTuReviews[sort]) + 1) / 2 {
		args = append(args, cursorID)
	}
	return chay(t, pool, prismaCoCursor[sort], append(args, strconv.FormatInt(take, 10), "1"))
}

func chayGo(t *testing.T, pool *pgxpool.Pool, sort, productID, cursorID string, take int64) ketQua {
	t.Helper()
	sql, args := cauGo(t, sort, productID, cursorID, take)
	return chay(t, pool, sql, args)
}

// ---- Dữ liệu ----

// Bộ dữ liệu của KS1c (mảng reviews, "Ca biên keyset"; semantic.sql) trên
// product A, cộng product C nhiều dòng trùng giá trị sort.
const (
	spA = "aaaaaaaa-0000-7000-8000-000000000000"
	spB = "bbbbbbbb-0000-7000-8000-000000000000"
	spC = "cccccccc-0000-7000-8000-000000000000"
)

// idReview: nhãn → id. r1…r5 PUBLISHED của A; x1 HIDDEN của A; x2 của B; x3
// PUBLISHED của A đã xoá mềm (đúng id của KS1c).
var idReview = map[string]string{
	"r1": "5b1c0000-0000-7000-8000-000000000001",
	"r2": "5b1c0000-0000-7000-8000-000000000002",
	"r3": "5b1c0000-0000-7000-8000-000000000003",
	"r4": "5b1c0000-0000-7000-8000-000000000004",
	"r5": "5b1c0000-0000-7000-8000-000000000005",
	"x1": "5b1c0000-0000-7000-8000-000000000011",
	"x2": "5b1c0000-0000-7000-8000-000000000012",
	"x3": "5b1c0000-0000-7000-8000-000000000013",
}

func nhan(id string) string {
	for k, v := range idReview {
		if v == id {
			return k
		}
	}
	return id
}

type dongReview struct {
	id, sp, status, taoLuc string
	helpful, rating        int
	xoaLuc                 *string
}

func poolCoDuLieu(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)

	chu, shop := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-01-01 00:00:00')`, chu, chu.String()+"@review.test"); err != nil {
		t.Fatalf("chèn user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		VALUES ($1, $2, 'Shop review', '2026-01-01 00:00:00')`, shop, chu); err != nil {
		t.Fatalf("chèn shop: %v", err)
	}
	for _, sp := range []string{spA, spB, spC} {
		if _, err := pool.Exec(ctx, `INSERT INTO catalog.products (id, shop_id, name, slug, updated_at)
			VALUES ($1::text::uuid, $2, 'SP review', $1, '2026-01-01 00:00:00')`, sp, shop); err != nil {
			t.Fatalf("chèn product %s: %v", sp, err)
		}
	}

	xoa := "2026-02-01 00:00:00"
	dongs := []dongReview{
		{idReview["r1"], spA, "PUBLISHED", "2026-01-01 10:00:05", 1, 5, nil},
		{idReview["r2"], spA, "PUBLISHED", "2026-01-01 10:00:04", 9, 3, nil},
		{idReview["r3"], spA, "PUBLISHED", "2026-01-01 10:00:04", 9, 3, nil},
		{idReview["r4"], spA, "PUBLISHED", "2026-01-01 10:00:03", 0, 1, nil},
		{idReview["r5"], spA, "PUBLISHED", "2026-01-01 10:00:02", 0, 5, nil},
		{idReview["x1"], spA, "HIDDEN", "2026-01-01 10:00:04", 0, 4, nil},
		{idReview["x2"], spB, "PUBLISHED", "2026-01-01 10:00:03.5", 7, 2, nil},
		{idReview["x3"], spA, "PUBLISHED", "2026-01-01 10:00:06", 0, 5, &xoa},
	}
	// Product C: 24 dòng PUBLISHED với 4 mốc created_at (có mili giây), 4 mức
	// helpful, 5 mức rating ⇒ trùng khoá sort ở mọi thứ tự; id xáo so với thứ
	// tự chèn. Thêm 4 dòng bị lọc: HIDDEN, FLAGGED, REMOVED đã xoá mềm,
	// PUBLISHED đã xoá mềm.
	for i := range 24 {
		dongs = append(dongs, dongReview{
			id:      fmt.Sprintf("5b1c0000-0000-7000-8000-0000000001%02d", (i*37)%100),
			sp:      spC,
			status:  "PUBLISHED",
			taoLuc:  fmt.Sprintf("2026-01-02 08:00:0%d.%03d", i%4, (i%4)*125),
			helpful: (i * 7) % 4,
			rating:  1 + (i*3)%5,
		})
	}
	for i, st := range []string{"HIDDEN", "FLAGGED", "REMOVED", "PUBLISHED"} {
		d := dongReview{
			id: fmt.Sprintf("5b1c0000-0000-7000-8000-0000000002%02d", i), sp: spC, status: st,
			taoLuc: fmt.Sprintf("2026-01-02 08:00:0%d.%03d", i, i*125), helpful: i, rating: 1 + i,
		}
		if i >= 2 {
			d.xoaLuc = &xoa
		}
		dongs = append(dongs, d)
	}
	for _, d := range dongs {
		if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_reviews
			(id, product_id, order_id, order_item_id, user_id, shop_id, rating, status, helpful_count,
			 created_at, updated_at, deleted_at)
			VALUES ($1::text::uuid, $2::text::uuid, $1::text::uuid, $1::text::uuid, $3, $4, $5,
			 $6::text::catalog."ReviewStatus", $7, $8::timestamp, $8::timestamp, $9::timestamp)`,
			d.id, d.sp, chu, shop, d.rating, d.status, d.helpful, d.taoLuc, d.xoaLuc); err != nil {
			t.Fatalf("chèn review %s: %v", d.id, err)
		}
	}
	return pool
}

// ---- Test ----

// So Go với Prisma nguyên văn cho 4 thứ tự × mọi loại cursor trên product A
// (bộ dữ liệu KS1c), kèm kết quả KS1c đã đo trên CTE VALUES (semantic.sql) để
// phép so không rỗng.
func TestKeysetPrisma_KhopPrismaNguyenVan_BoDuLieuKS1c(t *testing.T) {
	pool := poolCoDuLieu(t)
	r3 := idReview["r3"]
	cursors := map[string]string{
		"r1": idReview["r1"], "r2": idReview["r2"], "r3": r3, "r4": idReview["r4"], "r5": idReview["r5"],
		"x1-hidden":        idReview["x1"],
		"x2-product-khac":  idReview["x2"],
		"x3-da-xoa":        idReview["x3"],
		"khong-ton-tai":    "5b1c0000-0000-7000-8000-00000000dead",
		"r3-HOA":           strings.ToUpper(r3),
		"r3-ngoac":         "{" + r3 + "}",
		"r3-32-hex":        strings.ReplaceAll(r3, "-", ""),
		"r3-gach-moi-4hex": "5b1c-0000-0000-7000-8000-0000-0000-0003",
		"rac":              "abc",
		"rong":             "",
		"co-NUL":           r3[:8] + "\x00",
	}
	// KS1c, "Ca biên keyset" (OFFSET 1 đã áp).
	kyVong := map[string]string{
		"recent/r1":               "[r3 r2 r4 r5]",
		"recent/r3":               "[r2 r4 r5]",
		"recent/r2":               "[r4 r5]",
		"recent/khong-ton-tai":    "[]",
		"recent/x2-product-khac":  "[r5]",
		"recent/x1-hidden":        "[r2 r4 r5]",
		"recent/x3-da-xoa":        "[r3 r2 r4 r5]",
		"helpful/r1":              "[r4 r5]",
		"lowest/r2":               "[r1 r5]",
		"highest/r5":              "[r3 r2 r4]",
		"recent/r3-HOA":           "[r2 r4 r5]",
		"recent/r3-ngoac":         "[r2 r4 r5]",
		"recent/r3-32-hex":        "[r2 r4 r5]",
		"recent/r3-gach-moi-4hex": "[r2 r4 r5]",
		"recent/rac":              "lỗi 22P02",
		"recent/rong":             "lỗi 22P02",
		"recent/co-NUL":           "lỗi 22021",
	}
	daSo := 0
	for _, sort := range cacSort {
		for ten, cid := range cursors {
			khoa := sort + "/" + ten
			goKQ := chayGo(t, pool, sort, spA, cid, 21)
			prisma := chayPrisma(t, pool, sort, spA, cid, 21)
			if goKQ.String() != prisma.String() {
				t.Errorf("%s: Go %v, Prisma %v", khoa, goKQ, prisma)
			}
			if want, co := kyVong[khoa]; co {
				daSo++
				if prisma.String() != want {
					t.Errorf("%s: Prisma %v, KS1c đo %s", khoa, prisma, want)
				}
			}
		}
	}
	if daSo != len(kyVong) {
		t.Errorf("chỉ so được %d/%d kỳ vọng của KS1c", daSo, len(kyVong))
	}
}

// Giá trị sort của dòng cursor đổi giữa hai lượt gọi: mốc đọc giá trị HIỆN
// TẠI, nên trang sau lặp dòng (helpful tăng) hoặc sót cả đoạn (rating giảm) —
// Go phải lặp/sót y hệt Prisma.
func TestKeysetPrisma_GiaTriSortCuaCursorDoi(t *testing.T) {
	pool := poolCoDuLieu(t)
	ctx := context.Background()
	doi := func(sql, id string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	doi(`UPDATE catalog.product_reviews SET helpful_count = 50 WHERE id = $1::text::uuid`, idReview["r1"])
	doi(`UPDATE catalog.product_reviews SET rating = 1 WHERE id = $1::text::uuid`, idReview["r5"])
	for _, ca := range []struct{ sort, cursor, want string }{
		{"helpful", "r1", "[r3 r2 r4 r5]"}, // KS1c: lặp lại r3 r2 của trang 1
		{"highest", "r5", "[]"},            // rating 5→1: sót r3 r2 r4
		{"lowest", "r5", "[r3 r2 r1]"},     // rating 5→1: lặp r3 r2 r1 đã xem
	} {
		goKQ := chayGo(t, pool, ca.sort, spA, idReview[ca.cursor], 21)
		prisma := chayPrisma(t, pool, ca.sort, spA, idReview[ca.cursor], 21)
		if goKQ.String() != prisma.String() || prisma.String() != ca.want {
			t.Errorf("%s cursor=%s: Go %v, Prisma %v, muốn %s", ca.sort, ca.cursor, goKQ, prisma, ca.want)
		}
	}
}

// Product C: mọi dòng (kể cả dòng bị lọc) làm cursor, 4 thứ tự, take 4 (tức
// limit 3) — dãy id của Go phải trùng Prisma từng phần tử.
func TestKeysetPrisma_KhopPrismaNguyenVan_MoiDongLamCursor(t *testing.T) {
	pool := poolCoDuLieu(t)
	rows, err := pool.Query(context.Background(),
		`SELECT id::text FROM catalog.product_reviews WHERE product_id = $1::text::uuid ORDER BY id`, spC)
	if err != nil {
		t.Fatalf("liệt kê review của C: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil || len(ids) != 28 {
		t.Fatalf("review của C: %d dòng, err %v", len(ids), err)
	}
	soCa, coDong, day := 0, 0, 0
	for _, sort := range cacSort {
		for _, cid := range ids {
			goKQ := chayGo(t, pool, sort, spC, cid, 4)
			prisma := chayPrisma(t, pool, sort, spC, cid, 4)
			soCa++
			if !slices.Equal(goKQ.ids, prisma.ids) || goKQ.loiP != "" || prisma.loiP != "" {
				t.Errorf("%s cursor=%s: Go %v, Prisma %v", sort, cid, goKQ, prisma)
			}
			if len(prisma.ids) > 0 {
				coDong++
			}
			if len(prisma.ids) == 4 {
				day++
			}
		}
	}
	// Chốt không xanh rỗng: phần lớn cursor phải ra dòng, và có trang đầy (lúc
	// viết: 108 ca có dòng, 95 trang đầy).
	if soCa != 112 || coDong < 100 || day < 90 {
		t.Errorf("%d ca, %d ca có dòng, %d trang đầy — dữ liệu không phủ", soCa, coDong, day)
	}
	t.Logf("%d ca, %d ca có dòng, %d trang đầy", soCa, coDong, day)
}

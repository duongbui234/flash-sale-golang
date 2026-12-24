package rbac

// Integration test của câu KhoaQuyenCuaRole (db/query/iam/rbac.sql) trên
// Postgres THẬT: database test riêng (test/testdb) dựng từ db/schema.sql cộng
// fixture RBAC (testdb.NapSeed "rbac.sql"), pool dựng bằng CHÍNH pg.New của
// production. `make test-int` phủ ./internal/...; skip khi -short.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// poolRBAC: database test có schema + fixture RBAC, và pool vào nó.
func poolRBAC(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// Hai câu Prisma NGUYÊN VĂN của cacheRolePermissions cho một role (KS2 M3
// §1.4, authz/probe-authz.out; spec SP2 §4.4): findMany role_permissions
// (không ORDER BY) rồi permissions WHERE id IN (id theo thứ tự dòng câu đầu,
// đã bỏ trùng). Prisma ghép permission vào từng dòng cha, nên mảng khoá theo
// thứ tự dòng của câu đầu.
const (
	cauPrismaRolePermissions = `SELECT "iam"."role_permissions"."id", "iam"."role_permissions"."role"::text, ` +
		`"iam"."role_permissions"."permission_id", "iam"."role_permissions"."created_at" FROM "iam"."role_permissions" ` +
		`WHERE "iam"."role_permissions"."role" = CAST($1::text AS "iam"."Role") OFFSET $2`
	dauPrismaPermissions = `SELECT "iam"."permissions"."id", "iam"."permissions"."key", "iam"."permissions"."description", ` +
		`"iam"."permissions"."created_at" FROM "iam"."permissions" WHERE "iam"."permissions"."id" IN (`
)

// khoaTheoPrisma chạy hai câu Prisma trên q và trả khoá theo thứ tự dòng của
// câu đầu, cùng dãy rp.id đã thấy.
func khoaTheoPrisma(t *testing.T, ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, role string) ([]string, []int32) {
	t.Helper()
	rows, err := q.Query(ctx, cauPrismaRolePermissions, role, int64(0))
	if err != nil {
		t.Fatalf("câu Prisma role_permissions(%s): %v", role, err)
	}
	type dong struct{ id, permissionID int32 }
	ds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dong, error) {
		var d dong
		var vaiTro string
		var tao time.Time
		err := r.Scan(&d.id, &vaiTro, &d.permissionID, &tao)
		return d, err
	})
	if err != nil {
		t.Fatalf("đọc câu Prisma role_permissions(%s): %v", role, err)
	}
	if len(ds) == 0 {
		return nil, nil
	}
	var ids []any
	var giu []string
	for _, d := range ds {
		if !slices.Contains(ids, any(d.permissionID)) {
			ids = append(ids, d.permissionID)
			giu = append(giu, fmt.Sprintf("$%d", len(ids)))
		}
	}
	cau := dauPrismaPermissions + strings.Join(giu, ",") + fmt.Sprintf(") OFFSET $%d", len(ids)+1)
	rows, err = q.Query(ctx, cau, append(ids, int64(0))...)
	if err != nil {
		t.Fatalf("câu Prisma permissions(%s): %v", role, err)
	}
	khoa := map[int32]string{}
	for rows.Next() {
		var id int32
		var k string
		var mota *string
		var tao time.Time
		if err := rows.Scan(&id, &k, &mota, &tao); err != nil {
			t.Fatalf("đọc câu Prisma permissions(%s): %v", role, err)
		}
		khoa[id] = k
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("đọc câu Prisma permissions(%s): %v", role, err)
	}
	var out []string
	var rpID []int32
	for _, d := range ds {
		out = append(out, khoa[d.permissionID])
		rpID = append(rpID, d.id)
	}
	return out, rpID
}

// TestNapSeed_RBAC_DuDong: fixture nạp được vào database có schema thật (FK,
// UNIQUE(role, permission_id), enum iam."Role") và ra đúng số dòng dev.
func TestNapSeed_RBAC_DuDong(t *testing.T) {
	pool := poolRBAC(t)
	ctx := context.Background()
	var soP, minP, maxP int
	if err := pool.QueryRow(ctx, `SELECT count(*), min(id), max(id) FROM iam.permissions`).Scan(&soP, &minP, &maxP); err != nil {
		t.Fatal(err)
	}
	if soP != 63 || minP != 63 || maxP != 125 {
		t.Errorf("iam.permissions: %d dòng, id %d…%d; muốn 63, 63…125", soP, minP, maxP)
	}
	rows, err := pool.Query(ctx, `SELECT role::text, count(*)::int FROM iam.role_permissions GROUP BY role ORDER BY role`)
	if err != nil {
		t.Fatal(err)
	}
	dem := map[string]int{}
	for rows.Next() {
		var r string
		var n int
		if err := rows.Scan(&r, &n); err != nil {
			t.Fatal(err)
		}
		dem[r] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(dem) != fmt.Sprint(soQuyenTrucTiep) {
		t.Errorf("iam.role_permissions theo role = %v, muốn %v", dem, soQuyenTrucTiep)
	}
}

// TestKhoaQuyenCuaRole_KhopCauPrisma: trên fixture (heap theo thứ tự id như
// dev), câu sqlc ORDER BY rp.id ra đúng mảng mà hai câu Prisma nguyên văn ra,
// với cả ba role; và trùng phần quyền trực tiếp của quyenNest (USER, ADMIN:
// cả mảng; SELLER: 17 phần tử đầu).
func TestKhoaQuyenCuaRole_KhopCauPrisma(t *testing.T) {
	pool := poolRBAC(t)
	ctx := context.Background()
	q := iamdb.New(pool)
	for _, role := range []string{"ADMIN", "SELLER", "USER"} {
		got, err := q.KhoaQuyenCuaRole(ctx, role)
		if err != nil {
			t.Fatalf("KhoaQuyenCuaRole(%s): %v", role, err)
		}
		prisma, _ := khoaTheoPrisma(t, ctx, pool, role)
		if !slices.Equal(got, prisma) {
			t.Errorf("%s: sqlc =\n  %v\nPrisma =\n  %v", role, got, prisma)
		}
		if muon := quyenNest[role][:soQuyenTrucTiep[role]]; !slices.Equal(got, muon) {
			t.Errorf("%s: sqlc =\n  %v\nmuốn (Nest, quyền trực tiếp)\n  %v", role, got, muon)
		}
	}
}

// TestKhoaQuyenCuaRole_HeapSapLai_GiuThuTuRpID khoá ID-030 (NB-051 không
// port): UPDATE dòng rp.id 181 (USER, product:read) tạo bản dòng mới cuối
// heap. Câu Prisma chạy bằng Seq Scan (plan của dev, KS2 AZ-C5) giờ trả
// product:read CUỐI; câu sqlc vẫn trả đúng thứ tự rp.id.
func TestKhoaQuyenCuaRole_HeapSapLai_GiuThuTuRpID(t *testing.T) {
	pool := poolRBAC(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE iam.role_permissions SET created_at = created_at WHERE id = 181`); err != nil {
		t.Fatal(err)
	}
	var prisma []string
	var rpID []int32
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL enable_indexscan = off`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET LOCAL enable_bitmapscan = off`); err != nil {
			return err
		}
		prisma, rpID = khoaTheoPrisma(t, ctx, tx, "USER")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rpID) != 23 || rpID[0] != 182 || rpID[21] != 204 || rpID[22] != 181 || prisma[22] != "product:read" {
		t.Fatalf("câu Prisma sau UPDATE: rp.id %v, khoá cuối %q; muốn 182…202, 204 rồi 181 (product:read cuối)", rpID, prisma[len(prisma)-1])
	}
	got, err := iamdb.New(pool).KhoaQuyenCuaRole(ctx, "USER")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, quyenNest["USER"]) {
		t.Errorf("sqlc sau UPDATE =\n  %v\nmuốn thứ tự rp.id\n  %v", got, quyenNest["USER"])
	}
}

// TestKhoaQuyenCuaRole_RoleNgoaiEnum_22P02: role ngoài enum iam."Role" (chữ
// thường, rỗng, thừa khoảng trắng, lạ) ⇒ 22P02 như CAST của Prisma phía PG
// (Nest chặn sớm hơn bằng PrismaClientValidationError; cả hai thành 500).
// Role đúng enum mà không có dòng nào ⇒ nil, không lỗi.
func TestKhoaQuyenCuaRole_RoleNgoaiEnum_22P02(t *testing.T) {
	pool := poolRBAC(t)
	ctx := context.Background()
	q := iamdb.New(pool)
	for _, role := range []string{"admin", "", "ADMIN ", "GHOST"} {
		got, err := q.KhoaQuyenCuaRole(ctx, role)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("KhoaQuyenCuaRole(%q) = %v, %v; muốn lỗi 22P02", role, got, err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM iam.role_permissions WHERE role = 'USER'`); err != nil {
		t.Fatal(err)
	}
	got, err := q.KhoaQuyenCuaRole(ctx, "USER")
	if err != nil || got != nil {
		t.Errorf("KhoaQuyenCuaRole(USER) khi không còn dòng = %#v, %v; muốn nil, nil", got, err)
	}
}

// khoCoHan (New, lát 2a Task 9): hạn lấy kết nối pg.HanLayKetNoi chặn việc chờ
// pool cạn dù ctx không có hạn (iam/auth gọi dưới context.WithoutCancel). Pool
// một kết nối đang bị giữ ⇒ KhoaQuyenCuaRole trả context.DeadlineExceeded sau
// đúng hạn; nhả kết nối thì ra đủ 23 khoá của USER theo rp.id.
func TestKhoCoHan_HetHanLayKetNoi(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("pool_max_conns", "1")
	u.RawQuery = q.Encode()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: u.String()})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	giu, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	k := khoCoHan{pool: pool, han: 200 * time.Millisecond}
	dau := time.Now()
	ds, err := k.KhoaQuyenCuaRole(context.WithoutCancel(context.Background()), "USER")
	troi := time.Since(dau)
	if !errors.Is(err, context.DeadlineExceeded) || ds != nil {
		t.Fatalf("pool cạn: (%v, %v), muốn context.DeadlineExceeded", ds, err)
	}
	if troi < 200*time.Millisecond || troi > 5*time.Second {
		t.Errorf("chờ %v, muốn khoảng hạn 200ms", troi)
	}
	giu.Release()
	ds, err = k.KhoaQuyenCuaRole(context.Background(), "USER")
	if err != nil || !slices.Equal(ds, quyenNest["USER"]) {
		t.Errorf("sau khi nhả kết nối: (%v, %v), muốn 23 khoá USER", ds, err)
	}
}

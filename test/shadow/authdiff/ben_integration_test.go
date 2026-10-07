package authdiff

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// moDBThuAuth: database test có schema + rbac.sql + auth-seed.sql và pool của
// nó (như moDatabaseAuthdiff của cmd/api).
func moDBThuAuth(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pgxpool.New(context.Background(), db.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func demDong(t *testing.T, pool *pgxpool.Pool, cau string, ts ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), cau, ts...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", cau, err)
	}
	return n
}

// BenGo.Xoa (lát 2b, RouteNest rỗng, Nest nil) đặt lại Redis DB 15 và database
// của G như datLaiDB của app Nest offline: DB 15 trống; trigger thử, default
// cột id của idUserMoi, user ngoài seed, dòng seed bị sửa hay xoá đều về như
// seed — kể cả khi user ngoài seed mang email của dòng seed đã xoá (xoá user
// ngoài seed TRƯỚC khi nạp lại seed, như datLaiDB của app offline sau lượt sửa
// 1 của Task 10); MỌI dòng nhận MỘT hash bcrypt 2b cost CostMatKhauSeed của
// mật khẩu lượt (hash do Go sinh); chờ audit, xoá vết và hàng đợi của router.
// Skip khi -short.
func TestBenGo_Xoa_DatLaiNhuAppOffline(t *testing.T) {
	rdb := testredis.DB15(t)
	pool := moDBThuAuth(t)
	ctx := context.Background()
	const mk = "P0123456789abcdef0123456789abcdef1"
	soDongSeed := demDong(t, pool, "SELECT count(*) FROM iam.users")
	for _, cau := range []string{
		`INSERT INTO iam.users (email, password, name, role, status, deleted, created_at, updated_at)
		   VALUES ('sp2-dk-ngoai-seed@flashsale.test', 'khong-phai-bcrypt', 'x', 'USER', 1, 0, now(), now())`,
		"UPDATE iam.users SET status = 0, deleted = 1, name = 'sua' WHERE id = '5b2c0000-0000-7000-8000-000000049941'",
		"DELETE FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-000000049942'",
		`INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at)
		   VALUES ('5b2c0000-0000-7000-8000-00000000d4a2', 'user_049942@flashsale.com', 'giu-cho', 'ngoai seed', 'USER', 1, 0,
		   now(), now())`,
		"ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT '5b2c008d-0000-7000-8000-ad1f00000000'::uuid",
		`CREATE FUNCTION public.thu_2b_commit_loi() RETURNS trigger LANGUAGE plpgsql
		   AS $$ BEGIN RAISE EXCEPTION 'thu 2b: commit loi'; END $$`,
		`CREATE CONSTRAINT TRIGGER thu_2b_commit_loi AFTER INSERT ON iam.users
		   DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2b_commit_loi()`,
	} {
		if _, err := pool.Exec(ctx, cau); err != nil {
			t.Fatalf("%s: %v", cau, err)
		}
	}
	if err := rdb.Set(ctx, "login_attempts:email:x", "5", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	cho, layVet, datHang := 0, 0, 0
	g := &BenGo{Redis: rdb, Pool: pool, MatKhau: mk,
		DatHang:  func(u, h []string) { datHang++ },
		LayVet:   func() [][]string { layVet++; return nil },
		ChoAudit: func(context.Context) error { cho++; return nil },
	}
	if err := g.Xoa(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := rdb.DBSize(ctx).Result(); err != nil || n != 0 {
		t.Errorf("DBSIZE sau Xoa = %d, %v; muốn 0", n, err)
	}
	if cho != 1 || layVet != 1 || datHang != 1 {
		t.Errorf("Xoa: chờ audit %d, lấy vết %d, đặt hàng đợi %d lần; muốn 1, 1, 1", cho, layVet, datHang)
	}
	if n := demDong(t, pool, "SELECT count(*) FROM iam.users"); n != soDongSeed {
		t.Errorf("sau Xoa %d dòng iam.users, muốn %d (đúng các dòng seed)", n, soDongSeed)
	}
	if n := demDong(t, pool, `SELECT count(*) FROM iam.users WHERE email LIKE 'sp2-dk-%'
		OR id = '5b2c0000-0000-7000-8000-00000000d4a2'`); n != 0 {
		t.Errorf("user ngoài seed còn %d dòng", n)
	}
	if n := demDong(t, pool, `SELECT count(*) FROM iam.users WHERE id IN ('5b2c0000-0000-7000-8000-000000049941',
		'5b2c0000-0000-7000-8000-000000049942') AND status = 1 AND deleted = 0 AND name LIKE 'sp2 authdiff %'`); n != 2 {
		t.Errorf("dòng seed sửa/xoá: %d/2 dòng về như seed", n)
	}
	if n := demDong(t, pool, "SELECT count(*) FROM pg_trigger WHERE tgname = 'thu_2b_commit_loi'") +
		demDong(t, pool, "SELECT count(*) FROM pg_proc WHERE proname = 'thu_2b_commit_loi'"); n != 0 {
		t.Errorf("trigger/function thử còn %d", n)
	}
	var macDinh string
	if err := pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_schema = 'iam' AND table_name = 'users' AND column_name = 'id'`).Scan(&macDinh); err != nil ||
		!strings.Contains(macDinh, "uuid_generate_v7()") {
		t.Errorf("default cột id = %q, %v; muốn public.uuid_generate_v7()", macDinh, err)
	}
	if n := demDong(t, pool, "SELECT count(DISTINCT password) FROM iam.users WHERE left(password, 7) = $1",
		tienToBcrypt+"b$10$"); n != 1 || demDong(t, pool, "SELECT count(DISTINCT password) FROM iam.users") != 1 {
		t.Errorf("password sau Xoa: %d hash 2b cost 10 khác nhau; muốn MỘT hash cho mọi dòng", n)
	}
	ds, err := g.UserTheoEmail(ctx, "user_049941@flashsale.com", DauMatKhau)
	if err != nil || len(ds) != 1 || ds[0].MatKhau != (MatKhauChuan{PhienBan: "2b", Cost: CostMatKhauSeed,
		KhopMatKhauThu: true, Khop72Dau: true}) {
		t.Errorf("UserTheoEmail(user_049941, «matkhau») = %+v, %v", ds, err)
	}
}

// thaoTac của ba bước dựng lát 2b trên Redis DB 15 và database test thật:
// RedisLenh gửi đúng một lệnh (TTL, HSET; lỗi Redis là lỗi); SuaUser sửa đúng
// cột của đúng một dòng (password chỉ nhận chuỗi giữ chỗ; không cột nào, id
// lạ ⇒ lỗi); IDUserMoi đổi default cột id (uuid sai dạng ⇒ lỗi). Skip khi
// -short.
func TestThaoTac_BuocDung2b(t *testing.T) {
	rdb := testredis.DB15(t)
	pool := moDBThuAuth(t)
	ctx := context.Background()
	so := func(n int) *int { return &n }
	chuoi := func(s string) *string { return &s }
	for _, b := range []Buoc{
		{RedisLenh: []string{"SET", "login_attempts:email:a@x.co", "4", "EX", "900"}},
		{RedisLenh: []string{"HSET", "tb:login:10.121.61.1", "tokens", "0", "updated", "1791180000000"}},
		{RedisLenh: []string{"SET", "login_attempts:email:la@x.co", "abc"}},
		{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000049947", Status: so(0), Deleted: so(1)}},
		{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000049948", Password: chuoi("!seed-giu-cho")}},
		{IDUserMoi: "5b2c008d-0003-7000-8000-ad1f00000000"},
	} {
		if err := thaoTac(ctx, rdb, pool, b); err != nil {
			t.Fatalf("thaoTac(%+v) = %v", b, err)
		}
	}
	if ttl, err := rdb.TTL(ctx, "login_attempts:email:a@x.co").Result(); err != nil || ttl <= 0 || ttl > 900*time.Second {
		t.Errorf("TTL sau SET … EX 900 = %v, %v", ttl, err)
	}
	if v, err := rdb.HGetAll(ctx, "tb:login:10.121.61.1").Result(); err != nil || v["tokens"] != "0" || v["updated"] != "1791180000000" {
		t.Errorf("HSET = %v, %v", v, err)
	}
	if n := demDong(t, pool, `SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-000000049947'
		AND status = 0 AND deleted = 1 AND password = 'khong-phai-bcrypt'`); n != 1 {
		t.Errorf("suaUser status/deleted: %d dòng khớp", n)
	}
	if n := demDong(t, pool, `SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-000000049948'
		AND status = 1 AND password = '!seed-giu-cho'`); n != 1 {
		t.Errorf("suaUser password: %d dòng khớp", n)
	}
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO iam.users (email, password, name, role, status, deleted, created_at, updated_at)
		VALUES ('sp2-dk-141-3@flashsale.test', 'x', 'x', 'USER', 1, 0, now(), now()) RETURNING id::text`).Scan(&id); err != nil ||
		id != "5b2c008d-0003-7000-8000-ad1f00000000" {
		t.Errorf("INSERT sau idUserMoi: id %q, %v", id, err)
	}
	for _, ca := range []struct {
		b    Buoc
		muon string
	}{
		{Buoc{RedisLenh: []string{"INCR", "login_attempts:email:la@x.co"}}, "redisLenh INCR"},
		{Buoc{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000049949"}}, "không có cột nào"},
		{Buoc{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000000000", Status: so(0)}}, "0 dòng"},
		{Buoc{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000049949", Password: chuoi("co khoang trang")}}, "giữ chỗ"},
		{Buoc{SuaUser: &SuaUser{ID: "5b2c0000-0000-7000-8000-000000049949",
			Password: chuoi(tienToBcrypt + "b$10$" + strings.Repeat("a", 53))}}, "không phải bcrypt"},
		{Buoc{IDUserMoi: "khong-phai-uuid'; DROP TABLE iam.users; --"}, "không phải uuid"},
	} {
		if err := thaoTac(ctx, rdb, pool, ca.b); err == nil || !strings.Contains(err.Error(), ca.muon) {
			t.Errorf("thaoTac(%+v) = %v; muốn lỗi chứa %q", ca.b, err, ca.muon)
		}
	}
	// Lệnh trong LenhRedisDuoc mà Redis trả nil: SET … XX trên key vắng
	// (go-redis trả redis.Nil, không tạo key) — không phải lỗi Redis.
	if n, err := rdb.Exists(ctx, "khong-co").Result(); err != nil || n != 0 {
		t.Fatalf("EXISTS khong-co trước = %d, %v; muốn 0", n, err)
	}
	if err := rdb.Do(ctx, "SET", "khong-co-thu", "1", "XX").Err(); err != goredis.Nil {
		t.Fatalf("SET … XX trên key vắng = %v; muốn redis.Nil", err)
	}
	if err := thaoTac(ctx, rdb, pool, Buoc{RedisLenh: []string{"SET", "khong-co", "1", "XX"}}); err != nil {
		t.Errorf("redisLenh trả nil (không phải lỗi Redis) = %v", err)
	}
	if n, err := rdb.Exists(ctx, "khong-co", "khong-co-thu").Result(); err != nil || n != 0 {
		t.Errorf("EXISTS sau SET … XX = %d, %v; muốn 0 (XX không tạo key)", n, err)
	}
}

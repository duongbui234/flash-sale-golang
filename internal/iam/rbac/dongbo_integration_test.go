package rbac

// DongBo trên Postgres và Redis thật (SP6 lát 4). Số và thứ tự id là số đo từ
// Nest 7919b98 boot trên DB chỉ có schema.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func moPoolTrong(t *testing.T, db *testdb.DB) *pgxpool.Pool {
	t.Helper()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func chuoiSQL(t *testing.T, pool *pgxpool.Pool, cau string) string {
	t.Helper()
	var s *string
	if err := pool.QueryRow(context.Background(), cau).Scan(&s); err != nil {
		t.Fatalf("%s: %v", cau, err)
	}
	if s == nil {
		return ""
	}
	return *s
}

const (
	cauQuyen  = `SELECT string_agg(id || ':' || key || ':' || coalesce(description, 'null'), ' ' ORDER BY id) FROM iam.permissions`
	cauVaiTro = `SELECT string_agg(rp.id || ':' || rp.role || ':' || p.key, ' ' ORDER BY rp.id)
		FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = rp.permission_id`
	// xmin đổi khi dòng bị ghi, kể cả ghi lại đúng giá trị cũ.
	cauVetGhi = `SELECT (SELECT string_agg(id || ':' || xmin, ' ' ORDER BY id) FROM iam.permissions) || '|' ||
		(SELECT string_agg(id || ':' || xmin, ' ' ORDER BY id) FROM iam.role_permissions) || '|' ||
		(SELECT last_value FROM iam.permissions_id_seq) || '|' || (SELECT last_value FROM iam.role_permissions_id_seq)`
)

// muonDBTrong: hai bảng sau khi Nest boot trên DB trống.
func muonDBTrong() (quyen, vaiTro string) {
	idVT := 0
	for i, k := range authz.TatCa {
		if i > 0 {
			quyen += " "
			vaiTro += " "
		}
		idVT++
		quyen += fmt.Sprintf("%d:%s:null", i+1, k)
		vaiTro += fmt.Sprintf("%d:ADMIN:%s", idVT, k)
	}
	for _, v := range quyenVaiTro {
		for _, k := range v.quyen {
			idVT++
			vaiTro += fmt.Sprintf(" %d:%s:%s", idVT, v.role, k)
		}
	}
	return quyen, vaiTro
}

func kiemCachePerms(t *testing.T, rdb *goredis.Client) {
	t.Helper()
	ctx := context.Background()
	khoa := func(ds []authz.Permission) []string {
		out := make([]string, len(ds))
		for i, k := range ds {
			out[i] = string(k)
		}
		return out
	}
	gop := func(ds ...[]string) []string {
		var out []string
		for _, d := range ds {
			for _, k := range d {
				if !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
		}
		return out
	}
	seller, user := khoa(quyenVaiTro[0].quyen), khoa(quyenVaiTro[1].quyen)
	for role, muon := range map[string][]string{
		"ADMIN": gop(khoa(authz.TatCa), seller, user), "SELLER": gop(seller, user), "USER": user,
	} {
		co, err := rdb.SMembers(ctx, "perms:"+role).Result()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(co, muon) {
			t.Errorf("perms:%s =\n %v\nmuốn\n %v", role, co, muon)
		}
		if ttl := rdb.TTL(ctx, "perms:"+role).Val(); ttl <= 3590*time.Second || ttl > time.Hour {
			t.Errorf("TTL perms:%s = %v, muốn khoảng 3600s", role, ttl)
		}
	}
}

func TestDongBo_DBTrong_NhuNest(t *testing.T) {
	rdb := testredis.DB15(t)
	pool := moPoolTrong(t, testdb.TaoDatabaseCoSchema(t))
	luc := time.Date(2026, 12, 30, 1, 2, 3, 456_789_000, time.UTC)
	m := New(Deps{Pool: pool, Redis: rdb, Now: func() time.Time { return luc }})
	if err := m.DongBo(context.Background()); err != nil {
		t.Fatal(err)
	}
	quyen, vaiTro := muonDBTrong()
	if got := chuoiSQL(t, pool, cauQuyen); got != quyen {
		t.Errorf("iam.permissions =\n %s\nmuốn\n %s", got, quyen)
	}
	if got := chuoiSQL(t, pool, cauVaiTro); got != vaiTro {
		t.Errorf("iam.role_permissions =\n %s\nmuốn\n %s", got, vaiTro)
	}
	if got := chuoiSQL(t, pool, `SELECT string_agg(DISTINCT created_at::text, ' ') FROM
		(SELECT created_at FROM iam.permissions UNION ALL SELECT created_at FROM iam.role_permissions) x`); got != "2026-12-30 01:02:03.456" {
		t.Errorf("created_at = %s, muốn giờ UTC của ứng dụng cắt tới mili giây", got)
	}
	kiemCachePerms(t, rdb)
}

// TestDongBo_LanHai_KhongGhi: boot lại không ghi dòng nào, không tiêu sequence;
// chỉ dựng lại cache (TTL về đủ, thành viên lạ bị bỏ).
func TestDongBo_LanHai_KhongGhi(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	pool := moPoolTrong(t, testdb.TaoDatabaseCoSchema(t))
	m := New(Deps{Pool: pool, Redis: rdb})
	if err := m.DongBo(ctx); err != nil {
		t.Fatal(err)
	}
	truoc := chuoiSQL(t, pool, cauVetGhi)
	rdb.SAdd(ctx, "perms:USER", "la:la")
	rdb.Expire(ctx, "perms:USER", time.Minute)
	if err := m.DongBo(ctx); err != nil {
		t.Fatal(err)
	}
	if sau := chuoiSQL(t, pool, cauVetGhi); sau != truoc {
		t.Errorf("lần hai có ghi:\n trước %s\n sau   %s", truoc, sau)
	}
	kiemCachePerms(t, rdb)
}

// TestDongBo_KhongXoaQuyenLa: quyền và dòng vai trò mà code không biết ở
// nguyên; ADMIN được nhận quyền lạ (__ALL__), quyền bị gỡ được thêm lại.
func TestDongBo_KhongXoaQuyenLa(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	pool := moPoolTrong(t, testdb.TaoDatabaseCoSchema(t))
	m := New(Deps{Pool: pool, Redis: rdb})
	if err := m.DongBo(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO iam.permissions (key, description) VALUES ('cu:cu', 'quyền cũ');
		INSERT INTO iam.role_permissions (role, permission_id) SELECT 'USER', id FROM iam.permissions WHERE key IN ('cu:cu', 'category:delete');
		DELETE FROM iam.role_permissions rp USING iam.permissions p WHERE p.id = rp.permission_id AND rp.role = 'USER' AND p.key = 'cart:read'`); err != nil {
		t.Fatal(err)
	}
	if err := m.DongBo(ctx); err != nil {
		t.Fatal(err)
	}
	for cau, muon := range map[string]string{
		`SELECT description FROM iam.permissions WHERE key = 'cu:cu'`:                                                                                                "quyền cũ",
		`SELECT string_agg(role::text, ' ' ORDER BY role) FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = permission_id WHERE key = 'cu:cu'`:           "ADMIN USER",
		`SELECT string_agg(role::text, ' ' ORDER BY role) FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = permission_id WHERE key = 'category:delete'`: "ADMIN USER",
		`SELECT count(*)::text FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = permission_id WHERE key = 'cart:read' AND role = 'USER'`:                "1",
	} {
		if got := chuoiSQL(t, pool, cau); got != muon {
			t.Errorf("%s = %q, muốn %q", cau, got, muon)
		}
	}
	for _, k := range []string{"cu:cu", "category:delete", "cart:read"} {
		if !rdb.SIsMember(ctx, "perms:USER", k).Val() {
			t.Errorf("perms:USER thiếu %s", k)
		}
	}
}

// TestDongBo_NhieuProcess: 8 process cùng boot trên DB trống, mỗi process một
// pool. Không ai lỗi, dữ liệu như một process, kể cả thứ tự id.
func TestDongBo_NhieuProcess(t *testing.T) {
	rdb := testredis.DB15(t)
	db := testdb.TaoDatabaseCoSchema(t)
	const n = 8
	ms := make([]*Module, n)
	var pool *pgxpool.Pool
	for i := range ms {
		pool = moPoolTrong(t, db)
		ms[i] = New(Deps{Pool: pool, Redis: rdb})
	}
	loi := make([]error, n)
	var wg sync.WaitGroup
	bat := make(chan struct{})
	for i, m := range ms {
		wg.Go(func() {
			<-bat
			loi[i] = m.DongBo(context.Background())
		})
	}
	close(bat)
	wg.Wait()
	if err := errors.Join(loi...); err != nil {
		t.Fatal(err)
	}
	quyen, vaiTro := muonDBTrong()
	if got := chuoiSQL(t, pool, cauQuyen); got != quyen {
		t.Errorf("iam.permissions =\n %s\nmuốn\n %s", got, quyen)
	}
	if got := chuoiSQL(t, pool, cauVaiTro); got != vaiTro {
		t.Errorf("iam.role_permissions =\n %s\nmuốn\n %s", got, vaiTro)
	}
	// Khoá advisory: bảy process sau thấy đủ dòng nên không tiêu số nào của sequence.
	if got := chuoiSQL(t, pool, `SELECT (SELECT last_value FROM iam.permissions_id_seq) || ' ' || (SELECT last_value FROM iam.role_permissions_id_seq)`); got != "63 103" {
		t.Errorf("sequence = %s, muốn 63 103", got)
	}
	kiemCachePerms(t, rdb)
}

// TestDongBo_LoiThiTraLoi: DB hỏng giữa chừng ⇒ không dòng nào ở lại và không
// ghi cache; Redis chết ⇒ trả lỗi. Cả hai: process không boot (viecBoot).
func TestDongBo_LoiThiTraLoi(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	pool := moPoolTrong(t, testdb.TaoDatabaseCoSchema(t))
	if _, err := pool.Exec(ctx, `ALTER TABLE iam.role_permissions ADD CONSTRAINT hong CHECK (role <> 'USER')`); err != nil {
		t.Fatal(err)
	}
	if err := New(Deps{Pool: pool, Redis: rdb}).DongBo(ctx); err == nil {
		t.Fatal("DB hỏng: DongBo không trả lỗi")
	}
	if got := chuoiSQL(t, pool, `SELECT ((SELECT count(*) FROM iam.permissions) + (SELECT count(*) FROM iam.role_permissions))::text`); got != "0" {
		t.Errorf("DB hỏng: còn %s dòng, muốn 0", got)
	}
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Errorf("DB hỏng: Redis có %d khoá, muốn 0", n)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE iam.role_permissions DROP CONSTRAINT hong`); err != nil {
		t.Fatal(err)
	}
	chet := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	defer chet.Close()
	if err := New(Deps{Pool: pool, Redis: chet}).DongBo(ctx); err == nil {
		t.Fatal("Redis chết: DongBo không trả lỗi")
	}
}

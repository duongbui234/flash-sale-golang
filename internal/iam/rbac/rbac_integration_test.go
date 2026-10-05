package rbac

// Integration test của QuyenCuaRole trên Postgres THẬT (database test + fixture
// RBAC, poolRBAC của store_integration_test.go) và Redis THẬT ở logical DB 15
// (testredis.DB15: khoá file chung, kiểm db=15, FLUSHDB đầu và cuối). Vết lệnh
// ghi bằng testredis.GhiVet (lệnh viết HOA, tham số đúng chuỗi go-redis ghi lên
// dây, có MULTI/EXEC của TxPipelined). Spec SP2 §8.1, §10.1 dòng "thứ tự
// permissions 3 role"; skip khi -short.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// moduleThat: Module dựng bằng New trên database test có fixture RBAC và
// Redis DB 15 có ghi vết.
func moduleThat(t *testing.T) (*Module, *goredis.Client, *testredis.Vet, *pgxpool.Pool) {
	t.Helper()
	pool := poolRBAC(t)
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	return New(Deps{Pool: pool, Redis: rdb, Logger: slog.New(slog.DiscardHandler)}), rdb, vet, pool
}

// vetDungLaiThat: vết của một lần hụt cache rồi dựng lại, dạng GhiVet (HOA).
func vetDungLaiThat(khoa string, ds []string) [][]string {
	return [][]string{
		{"SMEMBERS", khoa}, {"MULTI"}, {"DEL", khoa}, append([]string{"SADD", khoa}, ds...),
		{"EXPIRE", khoa, "3600"}, {"EXEC"}, {"SMEMBERS", khoa},
	}
}

// TestQuyenCuaRole_RedisThat_DungLaiBaRole: perms:<role> vắng ⇒ dựng lại ra
// đúng mảng Nest của từng role (USER 22, SELLER 34, ADMIN 62, đúng thứ tự);
// trên Redis: kiểu set, mã hoá listpack (thứ tự SMEMBERS = thứ tự chèn), SCARD
// đúng, TTL 3600 s; vết SMEMBERS, MULTI, DEL, SADD (một lệnh, đủ khoá theo
// thứ tự), EXPIRE 3600, EXEC, SMEMBERS. Gọi lần hai: chỉ SMEMBERS, cùng mảng,
// TTL không bị đặt lại.
func TestQuyenCuaRole_RedisThat_DungLaiBaRole(t *testing.T) {
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	for _, role := range []string{"USER", "SELLER", "ADMIN"} {
		t.Run(role, func(t *testing.T) {
			khoa := "perms:" + role
			muon := quyenNest[role]
			vet.Xoa()
			got, err := m.QuyenCuaRole(ctx, role)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, muon) {
				t.Errorf("QuyenCuaRole(%s) =\n  %v\nmuốn (Nest)\n  %v", role, got, muon)
			}
			soVet(t, vet.Lay(), vetDungLaiThat(khoa, muon))

			if kieu := rdb.Type(ctx, khoa).Val(); kieu != "set" {
				t.Errorf("TYPE %s = %q, muốn set", khoa, kieu)
			}
			if mh := rdb.ObjectEncoding(ctx, khoa).Val(); mh != "listpack" {
				t.Errorf("OBJECT ENCODING %s = %q, muốn listpack", khoa, mh)
			}
			if n := rdb.SCard(ctx, khoa).Val(); n != int64(len(muon)) {
				t.Errorf("SCARD %s = %d, muốn %d", khoa, n, len(muon))
			}
			if ds := rdb.SMembers(ctx, khoa).Val(); !slices.Equal(ds, muon) {
				t.Errorf("SMEMBERS %s = %v, muốn thứ tự chèn %v", khoa, ds, muon)
			}
			ttl := rdb.PTTL(ctx, khoa).Val()
			if ttl <= 3590*time.Second || ttl > 3600*time.Second {
				t.Errorf("PTTL %s = %v, muốn trong (3590 s, 3600 s]", khoa, ttl)
			}

			vet.Xoa()
			lai, err := m.QuyenCuaRole(ctx, role)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(lai, muon) {
				t.Errorf("lần hai QuyenCuaRole(%s) = %v, muốn %v", role, lai, muon)
			}
			soVet(t, vet.Lay(), [][]string{{"SMEMBERS", khoa}})
			if ttl2 := rdb.PTTL(ctx, khoa).Val(); ttl2 > ttl {
				t.Errorf("lần hai đặt lại TTL: %v > %v", ttl2, ttl)
			}
		})
	}
}

// TestQuyenCuaRole_RedisThat_KeyCoSan_KhongDungLai: perms:USER do bên khác ghi
// (nội dung, thứ tự khác DB) ⇒ trả nguyên thứ tự Redis, chỉ một SMEMBERS, TTL
// giữ nguyên.
func TestQuyenCuaRole_RedisThat_KeyCoSan_KhongDungLai(t *testing.T) {
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	if err := rdb.SAdd(ctx, "perms:USER", "voucher:claim", "product:read").Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Expire(ctx, "perms:USER", 120*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	got, err := m.QuyenCuaRole(ctx, "USER")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"voucher:claim", "product:read"}) {
		t.Errorf("QuyenCuaRole(USER) = %v, muốn nguyên thứ tự Redis", got)
	}
	soVet(t, vet.Lay(), [][]string{{"SMEMBERS", "perms:USER"}})
	if ttl := rdb.TTL(ctx, "perms:USER").Val(); ttl > 120*time.Second || ttl <= 0 {
		t.Errorf("TTL perms:USER = %v, muốn giữ ≤ 120 s", ttl)
	}
}

// TestQuyenCuaRole_RedisThat_RoleKhongCoDong_KhongGhi: USER không còn dòng
// role_permissions ⇒ không ghi perms:USER (không cache âm), hai SMEMBERS, trả
// []string{} (JSON "[]"). SELLER lúc đó: chỉ 17 quyền trực tiếp, vẫn dựng lại.
func TestQuyenCuaRole_RedisThat_RoleKhongCoDong_KhongGhi(t *testing.T) {
	m, rdb, vet, pool := moduleThat(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM iam.role_permissions WHERE role = 'USER'`); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	got, err := m.QuyenCuaRole(ctx, "USER")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(got); got == nil || string(b) != "[]" {
		t.Errorf("QuyenCuaRole(USER) = %#v (JSON %s), muốn []string{} (JSON [])", got, b)
	}
	soVet(t, vet.Lay(), [][]string{{"SMEMBERS", "perms:USER"}, {"SMEMBERS", "perms:USER"}})
	if n := rdb.Exists(ctx, "perms:USER").Val(); n != 0 {
		t.Errorf("EXISTS perms:USER = %d, muốn 0", n)
	}

	muon := quyenNest["SELLER"][:soQuyenTrucTiep["SELLER"]]
	vet.Xoa()
	got, err = m.QuyenCuaRole(ctx, "SELLER")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, muon) {
		t.Errorf("QuyenCuaRole(SELLER) = %v, muốn %v", got, muon)
	}
	soVet(t, vet.Lay(), vetDungLaiThat("perms:SELLER", muon))
}

// TestQuyenCuaRole_RedisThat_RoleNgoaiEnum_LoiKhongGhi: role ngoài enum ⇒ lỗi
// 22P02 trả nguyên (500 ở bên gọi), chỉ một SMEMBERS, DB 15 không có key nào.
func TestQuyenCuaRole_RedisThat_RoleNgoaiEnum_LoiKhongGhi(t *testing.T) {
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	vet.Xoa()
	got, err := m.QuyenCuaRole(ctx, "GHOST")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "22P02" || got != nil {
		t.Errorf("QuyenCuaRole(GHOST) = %v, %v; muốn nil, lỗi 22P02", got, err)
	}
	soVet(t, vet.Lay(), [][]string{{"SMEMBERS", "perms:GHOST"}})
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Errorf("DBSIZE = %d, muốn 0", n)
	}
}

// hookDELSauEXEC: sau khi khối MULTI…EXEC xong, lệnh SMEMBERS kế tiếp của
// client chạy SAU một DEL perms:<role> gửi từ client KHÁC (Nest DEL trong khe
// DEL→SADD của nó, NB-049) — đúng khe giữa EXEC và SMEMBERS lần hai.
type hookDELSauEXEC struct {
	khac   *goredis.Client
	khoa   string
	daExec bool
}

func (h *hookDELSauEXEC) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *hookDELSauEXEC) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if h.daExec && cmd.Name() == "smembers" {
			h.daExec = false
			if err := h.khac.Del(ctx, h.khoa).Err(); err != nil {
				return err
			}
		}
		return next(ctx, cmd)
	}
}

func (h *hookDELSauEXEC) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		err := next(ctx, cmds)
		h.daExec = cmds[len(cmds)-1].Name() == "exec"
		return err
	}
}

// TestQuyenCuaRole_RedisThat_BiDELGiuaEXECVaSMEMBERS: key bị DEL giữa EXEC và
// SMEMBERS lần hai ⇒ trả kết quả SMEMBERS lần hai ([]string{}), không dựng
// lại lần nữa, không lỗi — như Nest.
func TestQuyenCuaRole_RedisThat_BiDELGiuaEXECVaSMEMBERS(t *testing.T) {
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	khac := goredis.NewClient(rdb.Options())
	t.Cleanup(func() { _ = khac.Close() })
	rdb.AddHook(&hookDELSauEXEC{khac: khac, khoa: "perms:USER"})
	vet.Xoa()
	got, err := m.QuyenCuaRole(ctx, "USER")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("QuyenCuaRole(USER) = %#v, muốn []string{}", got)
	}
	soVet(t, vet.Lay(), vetDungLaiThat("perms:USER", quyenNest["USER"]))
	if n := rdb.Exists(ctx, "perms:USER").Val(); n != 0 {
		t.Errorf("EXISTS perms:USER = %d, muốn 0", n)
	}
}

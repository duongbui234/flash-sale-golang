package rbac

// Integration test của CoQuyen trên Redis THẬT ở logical DB 15 (testredis.DB15:
// khoá file chung, kiểm db=15, FLUSHDB đầu và cuối) và Postgres THẬT (database
// test + fixture RBAC; moduleThat của rbac_integration_test.go). Vết ghi bằng
// testredis.GhiVet, chuẩn hoá bằng authdiff.ChuanVet (bỏ lệnh mức kết nối và
// cặp MULTI…EXEC quanh dựng lại perms, ID-029) rồi so trường vet của
// testdata/coquyen-nest.jsonl (app Nest offline thật, Task 2(d)). Spec SP2
// §8.2, §13.1 M2; NB-049. Skip khi -short.

import (
	"context"
	"slices"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// datTruocCa dựng perms:<role> như ca c của oracle trước request đích: key về
// vắng (probe FLUSHDB đầu mỗi ca), login dựng lại bằng QuyenCuaRole (login của
// Go gọi đúng hàm này), ca lạnh DEL sau đó.
func datTruocCa(t *testing.T, m *Module, rdb *goredis.Client, c caCoQuyen) {
	t.Helper()
	ctx := context.Background()
	khoa := "perms:" + c.Role
	if err := rdb.Del(ctx, khoa).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.QuyenCuaRole(ctx, c.Role); err != nil {
		t.Fatal(err)
	}
	if !c.am() {
		if err := rdb.Del(ctx, khoa).Err(); err != nil {
			t.Fatal(err)
		}
	}
}

// kiemCaThat chạy MỘT lượt CoQuyen(role, perm) của ca c rồi so với oracle:
// kết quả; vết sau ChuanVet = c.Vet; vết thô = vetGo(c.Vet) (MULTI…EXEC quanh
// dựng lại); SCARD = phanTu; TTL trong [ttlSau − 3, 3600] giây.
func kiemCaThat(t *testing.T, m *Module, rdb *goredis.Client, vet *testredis.Vet, c caCoQuyen) {
	t.Helper()
	ctx := context.Background()
	khoa := "perms:" + c.Role
	vet.Xoa()
	co, err := m.CoQuyen(ctx, c.Role, authz.Permission(c.Perm))
	if err != nil || co != c.co() {
		t.Fatalf("%s: CoQuyen(%s, %s) = %v, %v; muốn %v, nil", c.Ca, c.Role, c.Perm, co, err, c.co())
	}
	tho := vet.Lay()
	soVet(t, authdiff.ChuanVet(tho), c.Vet)
	soVet(t, tho, vetGo(c.Vet, true))
	if n := rdb.SCard(ctx, khoa).Val(); n != c.PhanTu {
		t.Errorf("%s: SCARD %s = %d, muốn %d", c.Ca, khoa, n, c.PhanTu)
	}
	if ttl := rdb.TTL(ctx, khoa).Val(); ttl < time.Duration(c.TTLSau-3)*time.Second || ttl > 3600*time.Second {
		t.Errorf("%s: TTL %s = %v, muốn trong [%d s, 3600 s]", c.Ca, khoa, ttl, c.TTLSau-3)
	}
}

// saddCuaCa: các phần tử SADD trong vết của ca (thứ tự chèn của Nest).
func saddCuaCa(t *testing.T, c caCoQuyen) []string {
	t.Helper()
	for _, l := range c.Vet {
		if l[0] == "SADD" {
			return l[2:]
		}
	}
	t.Fatalf("%s: vết không có SADD", c.Ca)
	return nil
}

// TestCoQuyen_TrungCache_MotLenh (⇔ ca admin-am): perms:ADMIN đã có ⇒ đúng
// một SISMEMBER, true; không SQL, không ghi, TTL không bị đặt lại (hạ TTL về
// 3598 s trước để thấy được nếu bị đặt lại 3600). Gọi lần hai vẫn gửi
// SISMEMBER (không cache trong tiến trình).
func TestCoQuyen_TrungCache_MotLenh(t *testing.T) {
	c := caOracle(t, "admin-am")
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	datTruocCa(t, m, rdb, c)
	const ttlHa = 3598 // giây
	if err := rdb.Expire(ctx, "perms:ADMIN", ttlHa*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	// T3-m2: cận dưới tuyệt đối của kiemCaThat (ttlSau − 3 = 3597 s) chỉ hở
	// khoảng 1 s so với ttlHa ⇒ chập chờn khi máy chậm. Nới về ttlHa − 63 s;
	// phép kiểm chính vẫn là PTTL không tăng giữa trước/sau mỗi lượt (dưới),
	// cận trên 3600 s giữ nguyên.
	c.TTLSau = ttlHa - 60
	for lan := 1; lan <= 2; lan++ {
		truoc := rdb.PTTL(ctx, "perms:ADMIN").Val()
		kiemCaThat(t, m, rdb, vet, c)
		if sau := rdb.PTTL(ctx, "perms:ADMIN").Val(); sau > truoc {
			t.Errorf("lần %d: PTTL perms:ADMIN %v ⇒ %v: trúng cache mà vẫn đặt lại TTL", lan, truoc, sau)
		}
	}
}

// TestCoQuyen_HutCache_DungLaiRoiHoiLai (⇔ ca admin-lanh): perms:ADMIN vắng ⇒
// SISMEMBER, dựng lại 63 phần tử (MULTI; DEL; SADD; EXPIRE 3600; EXEC — ID-029),
// SISMEMBER lần hai, true. Sau đó: kiểu set, mã hoá listpack, SMEMBERS đúng
// thứ tự SADD của Nest, TTL 3600. Lượt kế trúng cache: một SISMEMBER.
func TestCoQuyen_HutCache_DungLaiRoiHoiLai(t *testing.T) {
	c := caOracle(t, "admin-lanh")
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	datTruocCa(t, m, rdb, c)
	kiemCaThat(t, m, rdb, vet, c)
	if kieu := rdb.Type(ctx, "perms:ADMIN").Val(); kieu != "set" {
		t.Errorf("TYPE perms:ADMIN = %q, muốn set", kieu)
	}
	if mh := rdb.ObjectEncoding(ctx, "perms:ADMIN").Val(); mh != "listpack" {
		t.Errorf("OBJECT ENCODING perms:ADMIN = %q, muốn listpack", mh)
	}
	if ds := rdb.SMembers(ctx, "perms:ADMIN").Val(); !slices.Equal(ds, saddCuaCa(t, c)) {
		t.Errorf("SMEMBERS perms:ADMIN = %v, muốn thứ tự SADD của Nest %v", ds, saddCuaCa(t, c))
	}
	kiemCaThat(t, m, rdb, vet, caOracle(t, "admin-am"))
}

// TestCoQuyen_ThieuQuyen_DungLaiMoiLan_TTL3600 (⇔ ca user-lanh, user-am,
// seller-am; NB-049 port nguyên): role thiếu quyền ⇒ MỖI lượt dựng lại
// perms:<role> (23 hay 34 phần tử, đúng thứ tự Nest) và đặt TTL về 3600, rồi
// false (403). Lượt hai sau khi TTL đã tụt (EXPIRE 100): cùng vết, TTL lại
// 3600 — không cache âm.
func TestCoQuyen_ThieuQuyen_DungLaiMoiLan_TTL3600(t *testing.T) {
	m, rdb, vet, _ := moduleThat(t)
	ctx := context.Background()
	for _, ten := range []string{"user-lanh", "user-am", "seller-am"} {
		t.Run(ten, func(t *testing.T) {
			c := caOracle(t, ten)
			khoa := "perms:" + c.Role
			datTruocCa(t, m, rdb, c)
			kiemCaThat(t, m, rdb, vet, c)
			if ds := rdb.SMembers(ctx, khoa).Val(); !slices.Equal(ds, saddCuaCa(t, c)) {
				t.Errorf("SMEMBERS %s = %v, muốn thứ tự SADD của Nest %v", khoa, ds, saddCuaCa(t, c))
			}
			if err := rdb.Expire(ctx, khoa, 100*time.Second).Err(); err != nil {
				t.Fatal(err)
			}
			kiemCaThat(t, m, rdb, vet, c)
		})
	}
}

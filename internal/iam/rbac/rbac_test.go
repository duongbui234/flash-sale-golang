package rbac

// Unit test của QuyenCuaRole so với AuthzService.getPermissionsForRole và
// cacheRolePermissions (authz.service.ts:47-57, 172-202; spec SP2 §8.1).
// Redis giả là một hook trên *goredis.Client THẬT (mẫu internal/search/
// cache_test.go): tham số lệnh đi qua đúng đường mã hoá của go-redis, kể cả
// MULTI/EXEC mà TxPipelined bọc quanh lệnh, nhưng hook không gọi tiếp nên
// không bao giờ chạm mạng. Kho giả thay iamdb.Queries.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// redisGia: set theo thứ tự chèn (như listpack), nhật ký lệnh (tên thường
// như go-redis gửi, tham số qua fmt), và hàm tiêm theo số thứ tự lệnh (tính
// cả MULTI, EXEC). loi trả lỗi ⇒ lệnh đó lỗi; lệnh trong MULTI lỗi ⇒ cả khối
// không áp gì.
type redisGia struct {
	mu   sync.Mutex
	set  map[string][]string
	lenh [][]string
	loi  func(g *redisGia, i int, lenh []string) error
}

func moiRedisGia(t *testing.T) (*goredis.Client, *redisGia) {
	t.Helper()
	g := &redisGia{set: map[string][]string{}}
	// Cổng 9 (discard): nếu hook lỡ gọi tiếp thì lệnh lỗi, không chạm Redis thật.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9"})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisGia) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (g *redisGia) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		if err := g.ghiVaTiem(cmd); err != nil {
			cmd.SetErr(err)
			return err
		}
		g.ap(cmd)
		return nil
	}
}

func (g *redisGia) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		var loi error
		for _, c := range cmds {
			if err := g.ghiVaTiem(c); err != nil && loi == nil {
				loi = err
			}
		}
		if loi != nil {
			for _, c := range cmds {
				c.SetErr(loi)
			}
			return loi
		}
		for _, c := range cmds {
			g.ap(c)
		}
		return nil
	}
}

func (g *redisGia) ghiVaTiem(cmd goredis.Cmder) error {
	l := make([]string, 0, len(cmd.Args()))
	for _, a := range cmd.Args() {
		l = append(l, fmt.Sprint(a))
	}
	i := len(g.lenh)
	g.lenh = append(g.lenh, l)
	if g.loi != nil {
		return g.loi(g, i, l)
	}
	return nil
}

func (g *redisGia) ap(cmd goredis.Cmder) {
	a := cmd.Args()
	k := func(i int) string { return fmt.Sprint(a[i]) }
	switch c := cmd.(type) {
	case *goredis.StringSliceCmd: // smembers; key vắng ⇒ nil (chặt hơn go-redis thật, vốn trả slice rỗng khác nil)
		c.SetVal(slices.Clone(g.set[k(1)]))
	case *goredis.IntCmd:
		switch cmd.Name() {
		case "del":
			var n int64
			if _, co := g.set[k(1)]; co {
				n = 1
			}
			delete(g.set, k(1))
			c.SetVal(n)
		case "sadd":
			var n int64
			for i := 2; i < len(a); i++ {
				if !slices.Contains(g.set[k(1)], k(i)) {
					g.set[k(1)] = append(g.set[k(1)], k(i))
					n++
				}
			}
			c.SetVal(n)
		}
	case *goredis.BoolCmd:
		if cmd.Name() == "sismember" { // CoQuyen (2c): thành viên có trong set
			c.SetVal(slices.Contains(g.set[k(1)], k(2)))
			break
		}
		_, co := g.set[k(1)] // expire
		c.SetVal(co)
	case *goredis.StatusCmd: // multi
		c.SetVal("OK")
	case *goredis.SliceCmd: // exec
		c.SetVal([]any{})
	}
}

func (g *redisGia) vet() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.lenh)
}

// khoGia thay iamdb.Queries: khoá quyền trực tiếp theo role (vắng ⇒ nil như
// sqlc khi 0 dòng), lỗi tiêm theo role, và thứ tự role đã được hỏi.
type khoGia struct {
	theoRole map[string][]string
	loi      map[string]error
	goi      []string
}

func (k *khoGia) KhoaQuyenCuaRole(_ context.Context, role string) ([]string, error) {
	k.goi = append(k.goi, role)
	if err := k.loi[role]; err != nil {
		return nil, err
	}
	return slices.Clone(k.theoRole[role]), nil
}

func moduleGia(rdb *goredis.Client, kho khoQuyen) *Module {
	return &Module{rdb: rdb, kho: kho, log: slog.New(slog.DiscardHandler)}
}

// vetDungLai: vết go-redis của một lần hụt cache rồi dựng lại (tên lệnh
// thường như go-redis gửi). Sau ChuanVet của authdiff (bỏ MULTI/EXEC quanh
// dựng lại perms, ID-029) nó trùng vết Nest: SMEMBERS, DEL, SADD, EXPIRE,
// SMEMBERS (KS2 authz/probe-authz.out).
func vetDungLai(khoa string, ds []string) [][]string {
	return [][]string{
		{"smembers", khoa}, {"multi"}, {"del", khoa}, append([]string{"sadd", khoa}, ds...),
		{"expire", khoa, "3600"}, {"exec"}, {"smembers", khoa},
	}
}

func soVet(t *testing.T, got, muon [][]string) {
	t.Helper()
	if !slices.EqualFunc(got, muon, slices.Equal[[]string]) {
		t.Errorf("vết lệnh Redis =\n  %v\nmuốn\n  %v", got, muon)
	}
}

// TestNew_MacDinh: New cầm đúng client Redis, dựng kho khoCoHan trên Pool với
// hạn lấy kết nối pg.HanLayKetNoi (không đọc gì lúc dựng), Logger nil ⇒
// slog.Default(), Logger khác nil ⇒ giữ nguyên.
func TestNew_MacDinh(t *testing.T) {
	rdb, g := moiRedisGia(t)
	m := New(Deps{Redis: rdb})
	if m.rdb != rdb || m.log != slog.Default() {
		t.Errorf("New(Deps{Redis}) = rdb %p log %p, muốn rdb %p log slog.Default()", m.rdb, m.log, rdb)
	}
	if k, ok := m.kho.(khoCoHan); !ok || k.pool != nil || k.han != pg.HanLayKetNoi {
		t.Errorf("kho = %#v, muốn khoCoHan{pool của Deps (nil), pg.HanLayKetNoi}", m.kho)
	}
	lg := slog.New(slog.DiscardHandler)
	if m := New(Deps{Redis: rdb, Logger: lg}); m.log != lg {
		t.Errorf("New giữ Logger %p, muốn %p", m.log, lg)
	}
	if v := g.vet(); len(v) != 0 {
		t.Errorf("New gửi lệnh Redis: %v", v)
	}
}

// TestChuoiKeThua_NhuGetInheritedRoles: role trực tiếp rồi role con theo BFS
// trên ROLE_HIERARCHY [[ADMIN,SELLER],[SELLER,USER]]; role ngoài cây (kể cả
// chữ thường, rỗng) chỉ có chính nó.
func TestChuoiKeThua_NhuGetInheritedRoles(t *testing.T) {
	for role, muon := range map[string][]string{
		"ADMIN": {"ADMIN", "SELLER", "USER"}, "SELLER": {"SELLER", "USER"}, "USER": {"USER"},
		"GHOST": {"GHOST"}, "admin": {"admin"}, "": {""},
	} {
		if got := chuoiKeThua(role); !slices.Equal(got, muon) {
			t.Errorf("chuoiKeThua(%q) = %q, muốn %q", role, got, muon)
		}
	}
}

// TestQuyenCuaRole_CoCache_TraThuTuRedis: SMEMBERS khác rỗng ⇒ trả đúng thứ
// tự Redis trả, kể cả khi nội dung khác DB (Nest ghi trước, hay DB vừa đổi):
// không SQL, không ghi, không đặt lại TTL.
func TestQuyenCuaRole_CoCache_TraThuTuRedis(t *testing.T) {
	rdb, g := moiRedisGia(t)
	g.set["perms:USER"] = []string{"voucher:claim", "product:read"}
	kho := &khoGia{theoRole: map[string][]string{"USER": quyenNest["USER"]}}
	got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), "USER")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"voucher:claim", "product:read"}) {
		t.Errorf("QuyenCuaRole = %v, muốn đúng thứ tự Redis", got)
	}
	if len(kho.goi) != 0 {
		t.Errorf("cache còn mà vẫn hỏi DB: %v", kho.goi)
	}
	soVet(t, g.vet(), [][]string{{"smembers", "perms:USER"}})
}

// TestQuyenCuaRole_HutCache_KhopNest: kho trả quyền trực tiếp như DB dev
// (theo rp.id) ⇒ cả ba role ra đúng mảng Nest (BFS, bỏ trùng giữ lần đầu),
// hỏi DB đúng chuỗi role, và vết đúng một lần dựng lại.
func TestQuyenCuaRole_HutCache_KhopNest(t *testing.T) {
	trucTiep := map[string][]string{}
	for r, n := range soQuyenTrucTiep {
		trucTiep[r] = quyenNest[r][:n]
	}
	for _, role := range []string{"ADMIN", "SELLER", "USER"} {
		t.Run(role, func(t *testing.T) {
			rdb, g := moiRedisGia(t)
			kho := &khoGia{theoRole: trucTiep}
			got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), role)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, quyenNest[role]) {
				t.Errorf("QuyenCuaRole(%s) =\n  %v\nmuốn (Nest)\n  %v", role, got, quyenNest[role])
			}
			if muon := chuoiKeThua(role); !slices.Equal(kho.goi, muon) {
				t.Errorf("hỏi DB theo %v, muốn %v", kho.goi, muon)
			}
			soVet(t, g.vet(), vetDungLai("perms:"+role, quyenNest[role]))
		})
	}
}

// TestQuyenCuaRole_HutCache_BoTrungGiuLanDau: khoá trùng giữa các role (và
// trong một role) giữ vị trí gặp đầu, SADD một lệnh với cả danh sách.
func TestQuyenCuaRole_HutCache_BoTrungGiuLanDau(t *testing.T) {
	rdb, g := moiRedisGia(t)
	kho := &khoGia{theoRole: map[string][]string{
		"ADMIN": {"a1", "chung", "a2", "a1"}, "SELLER": {"s1", "chung", "a1"}, "USER": {"u1", "s1", "u2"},
	}}
	got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), "ADMIN")
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{"a1", "chung", "a2", "s1", "u1", "u2"}
	if !slices.Equal(got, muon) {
		t.Errorf("QuyenCuaRole(ADMIN) = %v, muốn %v", got, muon)
	}
	soVet(t, g.vet(), vetDungLai("perms:ADMIN", muon))
}

// TestQuyenCuaRole_DanhSachRong_KhongGhi: mọi role trong chuỗi không có dòng
// (role đúng enum mà trống, hay role ngoài cây không có dòng) ⇒ không ghi Redis
// (không cache âm), vẫn SMEMBERS lần hai như Nest, trả []string{} khác nil
// (JSON "[]").
func TestQuyenCuaRole_DanhSachRong_KhongGhi(t *testing.T) {
	for _, role := range []string{"USER", "GHOST"} {
		t.Run(role, func(t *testing.T) {
			rdb, g := moiRedisGia(t)
			kho := &khoGia{}
			got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), role)
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := json.Marshal(got); got == nil || string(b) != "[]" {
				t.Errorf("QuyenCuaRole(%s) = %#v (JSON %s), muốn []string{} (JSON [])", role, got, b)
			}
			if !slices.Equal(kho.goi, []string{role}) {
				t.Errorf("hỏi DB theo %v, muốn [%s]", kho.goi, role)
			}
			soVet(t, g.vet(), [][]string{{"smembers", "perms:" + role}, {"smembers", "perms:" + role}})
		})
	}
}

// TestQuyenCuaRole_LoiKho_DungNgay: lỗi SQL ở role thứ hai của chuỗi ⇒ trả
// nguyên lỗi, không hỏi role sau, không ghi Redis, không SMEMBERS lần hai
// (await ném ở Nest).
func TestQuyenCuaRole_LoiKho_DungNgay(t *testing.T) {
	rdb, g := moiRedisGia(t)
	loiDB := errors.New("db sập")
	kho := &khoGia{theoRole: map[string][]string{"ADMIN": {"a"}}, loi: map[string]error{"SELLER": loiDB}}
	got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), "ADMIN")
	if !errors.Is(err, loiDB) || got != nil {
		t.Errorf("QuyenCuaRole = %v, %v; muốn nil, lỗi DB", got, err)
	}
	if !slices.Equal(kho.goi, []string{"ADMIN", "SELLER"}) {
		t.Errorf("hỏi DB theo %v, muốn [ADMIN SELLER]", kho.goi)
	}
	soVet(t, g.vet(), [][]string{{"smembers", "perms:ADMIN"}})
}

// TestQuyenCuaRole_LoiRedis: lỗi ở SMEMBERS đầu (không hỏi DB), ở EXEC (khối
// MULTI không áp gì, không SMEMBERS lần hai), ở SMEMBERS lần hai ⇒ trả nguyên
// lỗi, kết quả nil.
func TestQuyenCuaRole_LoiRedis(t *testing.T) {
	loiRedis := errors.New("redis sập")
	khoa := "perms:USER"
	for _, tc := range []struct {
		ten      string
		lenhLoi  int
		muonVet  [][]string
		muonGoi  []string
		conTrong bool // key vẫn vắng sau lỗi
	}{
		{"smembers-dau", 0, [][]string{{"smembers", khoa}}, nil, true},
		{"exec", 5, vetDungLai(khoa, quyenNest["USER"])[:6], []string{"USER"}, true},
		{"smembers-hai", 6, vetDungLai(khoa, quyenNest["USER"]), []string{"USER"}, false},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moiRedisGia(t)
			g.loi = func(_ *redisGia, i int, _ []string) error {
				if i == tc.lenhLoi {
					return loiRedis
				}
				return nil
			}
			kho := &khoGia{theoRole: map[string][]string{"USER": quyenNest["USER"]}}
			got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), "USER")
			if !errors.Is(err, loiRedis) || got != nil {
				t.Errorf("QuyenCuaRole = %v, %v; muốn nil, lỗi Redis", got, err)
			}
			if !slices.Equal(kho.goi, tc.muonGoi) {
				t.Errorf("hỏi DB theo %v, muốn %v", kho.goi, tc.muonGoi)
			}
			soVet(t, g.vet(), tc.muonVet)
			if _, co := g.set[khoa]; co == tc.conTrong {
				t.Errorf("sau lỗi, %s tồn tại = %v; muốn %v", khoa, co, !tc.conTrong)
			}
		})
	}
}

// TestQuyenCuaRole_BiDELGiuaEXECVaSMEMBERS: key bị xoá (Nest DEL trong khe
// DEL→SADD của chính nó, hay hết hạn) giữa EXEC và SMEMBERS lần hai ⇒ trả
// kết quả SMEMBERS lần hai: []string{} khác nil, không dựng lại lần nữa —
// như Nest (perms = await redis.smembers(…); return perms).
func TestQuyenCuaRole_BiDELGiuaEXECVaSMEMBERS(t *testing.T) {
	rdb, g := moiRedisGia(t)
	g.loi = func(g *redisGia, i int, l []string) error {
		if i == 6 && strings.Join(l, " ") == "smembers perms:USER" {
			delete(g.set, "perms:USER")
		}
		return nil
	}
	kho := &khoGia{theoRole: map[string][]string{"USER": quyenNest["USER"]}}
	got, err := moduleGia(rdb, kho).QuyenCuaRole(context.Background(), "USER")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("QuyenCuaRole = %#v, muốn []string{}", got)
	}
	soVet(t, g.vet(), vetDungLai("perms:USER", quyenNest["USER"]))
}

package integration

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testes"
)

// dauBoot là những gì một backend để lại sau khi boot trên hạ tầng trống.
type dauBoot struct {
	quyen, vaiTro, co string
	redis             map[string]khoaRedis
	index             map[string]testes.Anh
	topo              topologyRabbit
}

func (h *haTangTrong) layDau() dauBoot {
	h.t.Helper()
	d := dauBoot{
		quyen:  h.hoi(`SELECT string_agg(concat_ws(' ', id, key, coalesce(description, '~')), E'\n' ORDER BY id) FROM iam.permissions`),
		vaiTro: h.hoi(`SELECT string_agg(concat_ws(' ', rp.role, p.key), E'\n' ORDER BY rp.role, p.key) FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = rp.permission_id`),
		co:     h.hoi(`SELECT string_agg((to_jsonb(f) - '{id,created_at,updated_at}'::text[])::text, E'\n' ORDER BY name) FROM platform.feature_flags f`),
		redis:  h.anhRedis(),
		topo:   h.broker.chupTopology(h.t),
	}
	if h.es != nil {
		_, d.index = h.chupES()
	}
	return d
}

// TestBootTrong_KhopNest: Nest thật (dist/main) và Go boot trên cùng một hạ tầng
// trống ⇒ cùng dòng quyền, quyền của vai trò, cờ, cùng khoá perms:* và TTL, cùng
// mapping và settings của index. Nest còn khai topology RabbitMQ đúng như fixture
// mà TestBootTrong_DungDuoc dùng.
func TestBootTrong_KhopNest(t *testing.T) {
	canNestDistCo(t, "bài so boot với Nest", "Đặt NEST_BACKEND tới bản đã build.", "main.js")
	h := moHaTangTrong(t)
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	sanSang := http.StatusOK
	if h.es == nil {
		sanSang = http.StatusServiceUnavailable
	}

	cong := congTrong(t)
	pn := h.chay(cong, h.moiTruong(h.db.URL, cong), "node", filepath.Join(be, "dist", "main.js"))
	pn.choSanSang(t, sanSang)
	nest := h.layDau()
	pn.tat(t)

	h.db = testdb.TaoDatabaseCoSchema(t)
	h.broker.xoaSach(t)
	if err := h.rdb.FlushDB(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	if h.es != nil {
		if err := h.es.XoaSach(); err != nil {
			t.Fatal(err)
		}
	}
	pg := h.chayGo(batMoiWorker())
	pg.choSanSang(t, sanSang)
	g := h.layDau()
	pg.tat(t)

	for ten, cap := range map[string][2]string{"quyền": {nest.quyen, g.quyen}, "quyền của vai trò": {nest.vaiTro, g.vaiTro}, "cờ": {nest.co, g.co}} {
		if cap[0] == "" || cap[0] != cap[1] {
			t.Errorf("%s khác nhau:\nNest\n%s\nGo\n%s", ten, cap[0], cap[1])
		}
	}

	// Khoá Redis: perms:* phải bằng nhau. Phần chỉ Nest có là hàng đợi BullMQ và
	// khoá "test" của RedisService, Go không có gì tương ứng.
	for k, v := range nest.redis {
		gv, co := g.redis[k]
		switch {
		case strings.HasPrefix(k, "bull:"), k == "test":
			if co {
				t.Errorf("Go ghi khoá %s", k)
			}
		case !co:
			t.Errorf("Nest ghi khoá %s, Go không", k)
		case gv.Loai != v.Loai || gv.GiaTri != v.GiaTri || (gv.TTL-v.TTL).Abs() > 30*time.Second:
			t.Errorf("khoá %s:\nNest %+v\nGo   %+v", k, v, gv)
		}
		delete(g.redis, k)
	}
	if len(g.redis) > 0 {
		t.Errorf("chỉ Go ghi khoá %q", slices.Sorted(maps.Keys(g.redis)))
	}
	if n := len(slices.DeleteFunc(slices.Collect(maps.Keys(nest.redis)), func(k string) bool { return !strings.HasPrefix(k, "perms:") })); n != 3 {
		t.Errorf("Nest ghi %d khoá perms:*, muốn 3", n)
	}

	if h.es != nil {
		mot := func(ben string, x map[string]testes.Anh) testes.Anh {
			if len(x) != 1 {
				t.Fatalf("%s tạo %d index, muốn 1", ben, len(x))
			}
			return slices.Collect(maps.Values(x))[0]
		}
		n, g := mot("Nest", nest.index), mot("Go", g.index)
		if string(n.Mappings) != string(g.Mappings) || string(n.Settings) != string(g.Settings) {
			t.Errorf("index khác nhau:\nNest %s\n%s\nGo   %s\n%s", n.Mappings, n.Settings, g.Mappings, g.Settings)
		}
	}
	soTopology(t, docFixtureRabbit(t).topologyRabbit, nest.topo)
	soTopology(t, muonTopology(t), g.topo)
}

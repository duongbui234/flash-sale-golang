package featureflag

// Hai counter của cảnh báo FlashSaleKillSwitchToggled và FeatureFlagEvalErrors (SP6 lát 1).

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// chuoiMetric đọc các chuỗi feature_flag_* như Prometheus thấy, cắt tiền tố cho gọn.
func chuoiMetric(t *testing.T, reg prometheus.Gatherer) []string {
	t.Helper()
	w := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	var ra []string
	for d := range strings.SplitSeq(w.Body.String(), "\n") {
		if s, co := strings.CutPrefix(d, "feature_flag_"); co {
			ra = append(ra, s)
		}
	}
	slices.Sort(ra)
	return ra
}

func soMetric(t *testing.T, reg prometheus.Gatherer, luc string, muon ...string) {
	t.Helper()
	slices.Sort(muon)
	if got := chuoiMetric(t, reg); !slices.Equal(got, muon) {
		t.Errorf("%s:\n  được %q\n  muốn %q", luc, got, muon)
	}
}

func TestKillSwitchToggles_TangDungLucNhuNest(t *testing.T) {
	m := moiService(t)
	ctx := context.Background()
	reg := prometheus.NewRegistry()
	m.s.dem = dangKyMetric(reg)
	bat := func(b bool) Truong[bool] { return Truong[bool]{Co: true, V: b} }
	sua := func(ten string, in SuaFlag) {
		t.Helper()
		if _, err := m.s.Update(ctx, ten, idAdminSeed, in, ngThu); err != nil {
			t.Fatal(err)
		}
	}
	const tat, mo = `kill_switch_toggles_total{flag="ks_kill",new_state="disabled"} `, `kill_switch_toggles_total{flag="ks_kill",new_state="enabled"} `

	// Không tăng: cờ thường đổi trạng thái, version lệch, công tắc đổi thứ khác, công tắc ghi lại
	// đúng trạng thái cũ. Hai lần sửa công tắc làm chuỗi hiện ra ở 0.
	sua("ks_a", SuaFlag{ExpectedVersion: 1, Enabled: bat(true)})
	if _, err := m.s.Update(ctx, "ks_kill", idAdminSeed, SuaFlag{ExpectedVersion: 9, Enabled: bat(false)}, ngThu); err == nil {
		t.Fatal("version lệch mà không lỗi")
	}
	soMetric(t, reg, "cờ thường và version lệch")
	sua("ks_kill", SuaFlag{ExpectedVersion: 1, Rollout: Truong[int64]{Co: true, V: 50}})
	sua("ks_kill", SuaFlag{ExpectedVersion: 2, Enabled: bat(true)})
	soMetric(t, reg, "không đổi trạng thái", tat+"0", mo+"0")

	sua("ks_kill", SuaFlag{ExpectedVersion: 3, Enabled: bat(false)})
	soMetric(t, reg, "tắt", tat+"1", mo+"0")
	sua("ks_kill", SuaFlag{ExpectedVersion: 4, Enabled: bat(true)})
	soMetric(t, reg, "bật lại", tat+"1", mo+"1")

	// Cờ mới tạo là công tắc: chuỗi có ngay ở 0, để lần đổi đầu tiên làm increase() > 0.
	if _, err := m.s.Create(ctx, idAdminSeed, TaoFlag{Name: "ks_moi", KillSwitch: bat(true)}, ngThu); err != nil {
		t.Fatal(err)
	}
	soMetric(t, reg, "tạo công tắc mới", tat+"1", mo+"1",
		`kill_switch_toggles_total{flag="ks_moi",new_state="disabled"} 0`, `kill_switch_toggles_total{flag="ks_moi",new_state="enabled"} 0`)
	// Đăng ký lần hai trên cùng registry dùng lại đúng counter đó.
	dangKyMetric(reg).doiCongTac("ks_moi", false)
	if got := chuoiMetric(t, reg); !slices.Contains(got, `kill_switch_toggles_total{flag="ks_moi",new_state="disabled"} 1`) {
		t.Errorf("đăng ký lần hai: %q", got)
	}
}

func TestMoMetric_ChuoiCongTacCoSanTu0(t *testing.T) {
	pool := poolKS3b(t)
	reg := prometheus.NewRegistry()
	MoMetric(context.Background(), pool, reg, slog.New(slog.DiscardHandler))
	soMetric(t, reg, "lúc boot", `eval_errors_total{source="pg"} 0`,
		`kill_switch_toggles_total{flag="flash_sale_kill_switch",new_state="disabled"} 0`, `kill_switch_toggles_total{flag="flash_sale_kill_switch",new_state="enabled"} 0`,
		`kill_switch_toggles_total{flag="ks_kill",new_state="disabled"} 0`, `kill_switch_toggles_total{flag="ks_kill",new_state="enabled"} 0`)

	// Postgres hỏng lúc boot thì chỉ mất phần mở sẵn, không chặn boot.
	pool.Close()
	reg2 := prometheus.NewRegistry()
	MoMetric(context.Background(), pool, reg2, slog.New(slog.DiscardHandler))
	soMetric(t, reg2, "Postgres hỏng", `eval_errors_total{source="pg"} 0`)
}

// Nest đếm ở FeatureFlagsCache.get: Postgres lỗi thì tăng, cờ không có thì không; findAll (danh
// sách, bootstrap) không đi qua đó.
func TestEvalErrors_ChiTangKhiPostgresLoi(t *testing.T) {
	m := moiService(t)
	ctx := context.Background()
	reg := prometheus.NewRegistry()
	m.s.dem = dangKyMetric(reg)
	d := NewDanhGia(m.pool, slog.New(slog.DiscardHandler), reg)

	if f, err := m.s.Get(ctx, "khong_co"); f != nil || err != nil {
		t.Fatalf("%v %v", f, err)
	}
	d.Bat(ctx, "khong_co", "u")
	d.Bat(ctx, "ks_kill", "u")
	soMetric(t, reg, "đọc được")

	m.pool.Close()
	_, _ = m.s.Get(ctx, "ks_a")
	soMetric(t, reg, "Get lỗi", `eval_errors_total{source="pg"} 1`)
	d.Bat(ctx, "ks_kill", "u")
	soMetric(t, reg, "Bat lỗi", `eval_errors_total{source="pg"} 2`)
	if _, err := m.s.List(ctx); err == nil {
		t.Fatal("List trên pool đã đóng không lỗi")
	}
	soMetric(t, reg, "List lỗi", `eval_errors_total{source="pg"} 2`)
}

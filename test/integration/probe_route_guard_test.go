package integration

// Bảng route ↔ guard của NestJS (SP2 lát 2c Task 2(a); spec SP2 §13.1 M5,
// §13.4.1): scripts/probe/p-route-guard.cjs quét AppModule của backend/dist bằng
// DependenciesScanner (không dựng provider, không bootstrap app) và ghi
// test/contract/testdata/nest-route-guards.json, nest-app-guards.json — oracle
// của TestHopDongRouteGuard_KhopNest (cmd/api). Không cần Postgres, Redis hay
// NestJS đang chạy. Máy không có repo NestJS đã build (CI) thì Skip báo to.
// Khoá:
//   - chạy lại ra ĐÚNG từng byte hai file đã commit (dist đổi ⇒ đỏ: sinh lại
//     bằng lệnh của plan rồi chạy TestHopDongRouteGuard_KhopNest);
//   - hai file mang đúng điều addendum đã đo (Node offline mục 4), cộng route chốt tay
//     hoàn tiền của Nest e2b92af: 143 route,
//     route anonymize có JwtAuthGuard + PoliciesGuard cục bộ, user:anonymize,
//     không public, không csrfExempt, không rateLimit; năm APP_GUARD theo thứ tự
//     ADR-001;
//   - env trỏ Postgres/Redis vào 127.0.0.1:9 (và secret không phải CI): probe
//     không mở kết nối nào (stderr "net.connect = 0"); một kết nối lọt vào lúc
//     nạp AppModule bị chặn, đếm, probe exit 2 và không ghi file nào.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	probeRouteGuard = "scripts/probe/p-route-guard.cjs" // chạy với cmd.Dir = gốc repo
	dirRouteGuard   = "../contract/testdata"            // từ test/integration
)

// dauRouteGuard: khoá "_dau" của hai file (hợp đồng 2c "Cách viết phần plan").
const dauRouteGuard = `{"node":"v24.15.0","script":"scripts/probe/p-route-guard.cjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}`

// routeNest: một dòng của nest-route-guards.json (đủ 13 cột, không cột lạ).
type routeNest struct {
	Controller  string          `json:"controller"`
	Handler     string          `json:"handler"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Public      bool            `json:"public"`
	CsrfExempt  bool            `json:"csrfExempt"`
	Guards      []string        `json:"guards"`
	Permissions []string        `json:"permissions"`
	Ownership   json.RawMessage `json:"ownership"`
	Roles       json.RawMessage `json:"roles"`
	RateLimit   json.RawMessage `json:"rateLimit"`
	TokenBucket json.RawMessage `json:"tokenBucket"`
	FeatureFlag json.RawMessage `json:"featureFlag"`
}

func canNestDistRouteGuard(t *testing.T) {
	t.Helper()
	canNestDistCo(t, "probe route-guard", "Build lại backend/dist từ commit Nest đang chạy ở :8100 rồi chạy lại.",
		"app.module.js", "modules/auth/auth.controller.js", "modules/authz/guards/policies.guard.js")
}

// docJSONChat đọc file JSON strict (không trường lạ) vào v.
func docJSONChat(t *testing.T, file string, v any) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

// kiemRouteGuardNhuAddendum: hai file mang đúng điều addendum đã đo.
func kiemRouteGuardNhuAddendum(t *testing.T, dir string) {
	t.Helper()
	var r struct {
		Dau    json.RawMessage `json:"_dau"`
		Routes []routeNest     `json:"routes"`
	}
	docJSONChat(t, filepath.Join(dir, "nest-route-guards.json"), &r)
	if string(r.Dau) != dauRouteGuard {
		t.Errorf("nest-route-guards.json: _dau = %s, muốn %s", r.Dau, dauRouteGuard)
	}
	if len(r.Routes) != 143 {
		t.Errorf("nest-route-guards.json: %d route, muốn 143", len(r.Routes))
	}
	var anon []routeNest
	daCo := map[string]bool{}
	for _, x := range r.Routes {
		k := x.Method + " " + x.Path
		if daCo[k] {
			t.Errorf("nest-route-guards.json: trùng %s", k)
		}
		daCo[k] = true
		if strings.HasSuffix(x.Path, "/anonymize") {
			anon = append(anon, x)
		}
	}
	muon := routeNest{Controller: "AuthController", Handler: "anonymizeUser", Method: "POST",
		Path: "/api/v1/auth/:userId/anonymize", Guards: []string{"JwtAuthGuard", "PoliciesGuard"},
		Permissions: []string{"user:anonymize"}, Ownership: json.RawMessage("null"), Roles: json.RawMessage("null"),
		RateLimit: json.RawMessage("null"), TokenBucket: json.RawMessage("null"), FeatureFlag: json.RawMessage("null")}
	if len(anon) != 1 || !reflect.DeepEqual(anon[0], muon) {
		t.Errorf("route anonymize = %+v, muốn đúng một dòng %+v", anon, muon)
	}
	var a struct {
		Dau       json.RawMessage `json:"_dau"`
		AppGuards []string        `json:"appGuards"`
	}
	docJSONChat(t, filepath.Join(dir, "nest-app-guards.json"), &a)
	if string(a.Dau) != dauRouteGuard {
		t.Errorf("nest-app-guards.json: _dau = %s, muốn %s", a.Dau, dauRouteGuard)
	}
	if want := []string{"JwtAuthGuard", "RateLimitGuard", "TokenBucketGuard", "FeatureFlagGuard", "CsrfGuard"}; !reflect.DeepEqual(a.AppGuards, want) {
		t.Errorf("appGuards = %q, muốn %q", a.AppGuards, want)
	}
}

func TestProbeRouteGuard_TaiTaoJSON(t *testing.T) {
	canNestDistRouteGuard(t)
	kiemRouteGuardNhuAddendum(t, dirRouteGuard)
	ra := t.TempDir()
	_, loi, code := chayNode(t, nil, probeRouteGuard, "--ra", ra)
	if code != 0 || !strings.Contains(loi, "p-route-guard: net.connect = 0\n") {
		t.Fatalf("probe exit %d, muốn 0 với net.connect = 0:\n%s", code, loi)
	}
	for _, f := range []string{"nest-route-guards.json", "nest-app-guards.json"} {
		moi, err := os.ReadFile(filepath.Join(ra, f))
		if err != nil {
			t.Fatal(err)
		}
		cu, err := os.ReadFile(filepath.Join(dirRouteGuard, f))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(moi, cu) {
			t.Errorf("%s: chạy lại khác file đã commit (dist Nest đổi?) — sinh lại bằng lệnh của plan rồi chạy "+
				"TestHopDongRouteGuard_KhopNest", f)
		}
	}
}

func TestProbeRouteGuard_KhongKetNoi(t *testing.T) {
	canNestDistRouteGuard(t)
	// Môi trường như khi gọi từ make test-int, mọi địa chỉ chết; secret không
	// phải CI. Probe phải bỏ hết (env giả) và không kết nối gì.
	env := []string{
		"DATABASE_URL=postgres://probe:probe@127.0.0.1:9/flashsale", "DIRECT_URL=postgres://probe:probe@127.0.0.1:9/flashsale",
		"REDIS_HOST=127.0.0.1", "REDIS_PORT=9", "REDIS_PASSWORD=", "JWT_SECRET=secret-dev-khong-phai-ci",
		"JWT_REFRESH_SECRET=refresh-dev-khong-phai-ci",
	}
	khongDau := func(t *testing.T, loi string) {
		t.Helper()
		for _, dau := range []string{"ECONNREFUSED", "127.0.0.1:9", "EHOSTUNREACH", "ETIMEDOUT"} {
			if strings.Contains(loi, dau) {
				t.Errorf("stderr có dấu vết kết nối %q:\n%s", dau, loi)
			}
		}
	}

	t.Run("dia_chi_chet_khong_ket_noi", func(t *testing.T) {
		ra := t.TempDir()
		_, loi, code := chayNode(t, env, probeRouteGuard, "--ra", ra)
		if code != 0 || !strings.Contains(loi, "p-route-guard: net.connect = 0\n") {
			t.Fatalf("exit %d, muốn 0 với net.connect = 0:\n%s", code, loi)
		}
		khongDau(t, loi)
		kiemRouteGuardNhuAddendum(t, ra)
	})

	// Một module nối mạng lúc nạp (giả lập bằng móc require nạp trước): kết nối
	// tới 127.0.0.1:9 (cổng chết, chốt thiếu cũng vô hại) phải bị chặn, đếm, và
	// probe exit 2 không ghi file.
	t.Run("ket_noi_luc_nap_exit_2_khong_ghi", func(t *testing.T) {
		tmp := t.TempDir()
		moc := filepath.Join(tmp, "moc-ket-noi.cjs")
		if err := os.WriteFile(moc, []byte(`'use strict';
const Module = require('node:module');
const goc = Module.prototype.require;
Module.prototype.require = function (id) {
  if (typeof id === 'string' && id.endsWith('app.module.js')) {
    Module.prototype.require = goc;
    require('node:net').connect(9, '127.0.0.1').on('error', () => {});
  }
  return goc.apply(this, arguments);
};
`), 0o600); err != nil {
			t.Fatal(err)
		}
		ra := filepath.Join(tmp, "ra")
		if err := os.Mkdir(ra, 0o700); err != nil {
			t.Fatal(err)
		}
		_, loi, code := chayNode(t, env, "-r", moc, probeRouteGuard, "--ra", ra)
		if code != 2 || !strings.Contains(loi, "p-route-guard: net.connect = 1\n") {
			t.Fatalf("exit %d, muốn 2 với net.connect = 1:\n%s", code, loi)
		}
		khongDau(t, loi)
		if ds, _ := os.ReadDir(ra); len(ds) != 0 {
			t.Errorf("probe ghi %d file dù có kết nối", len(ds))
		}
	})
}

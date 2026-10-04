package golden

import (
	"strings"
	"testing"
)

// Mục `probe: authn-blocklist` (SP2 lát 2a.0, spec SP2 §11.1, §10.2): response
// 401 của JwtAuthGuard ở hai trạng thái phiên mà Nest sống không cho dựng
// (phiên + blocklist; phiên = ""), chụp từ app Nest tối giản
// scripts/probe/p-authn-blocklist.mjs. `auth` mang trạng thái đó; replay
// (cmd/api) ghi phiên tạm theo nó.
func TestDocYeuCauChup_ProbeAuthnHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: blocklisted
  method: GET
  path: /api/v1/products/00000000-0000-0000-0000-000000000000
  probe: authn-blocklist
  auth: golden-blocklist
- id: phien-rong
  method: GET
  path: /api/v1/products/ao-thun
  probe: authn-blocklist
  auth: golden-phien-rong
`))
	if err != nil {
		t.Fatal(err)
	}
	if r := reqs[0]; r.Probe != ProbeAuthnBlocklist || r.Auth != AuthGoldenBlocklist {
		t.Errorf("mục 0 đọc sai: %+v", r)
	}
	if r := reqs[1]; r.Probe != ProbeAuthnBlocklist || r.Auth != AuthGoldenPhienRong {
		t.Errorf("mục 1 đọc sai: %+v", r)
	}
	for _, r := range reqs {
		got, err := r.Authorization("tok.en")
		if err != nil || got != "Bearer tok.en" {
			t.Errorf("mục %q: Authorization = %q, %v; muốn %q", r.ID, got, err, "Bearer tok.en")
		}
		if r.LaGoldenSearch() || !r.ReplayOCmdAPI() {
			t.Errorf("mục %q: LaGoldenSearch = %v, ReplayOCmdAPI = %v; muốn false, true (replay router thật, không phải golden search)",
				r.ID, r.LaGoldenSearch(), r.ReplayOCmdAPI())
		}
	}
	if PhienProbeAuthn(AuthGoldenBlocklist) != true || PhienProbeAuthn(AuthGoldenPhienRong) != true ||
		PhienProbeAuthn(AuthGolden) || PhienProbeAuthn("") {
		t.Error("PhienProbeAuthn: chỉ golden-blocklist và golden-phien-rong là trạng thái phiên của probe authn-blocklist")
	}
}

func TestDocYeuCauChup_ProbeAuthnSaiLuat(t *testing.T) {
	const pathSP = "/api/v1/products/x"
	for _, tc := range []struct {
		name string
		muc  string // toàn bộ phần sau "- id: muc-thu\n"
		loi  string
	}{
		{"auth golden-blocklist không có probe", "  method: GET\n  path: " + pathSP + "\n  auth: golden-blocklist\n",
			`auth "golden-blocklist" chỉ đi cùng probe "authn-blocklist"`},
		{"auth golden-phien-rong với probe search-offline", "  method: GET\n  path: /api/v1/search?q=ab\n  probe: search-offline\n  auth: golden-phien-rong\n",
			`auth "golden-phien-rong" chỉ đi cùng probe "authn-blocklist"`},
		{"probe authn thiếu auth", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n",
			`probe "authn-blocklist": cần auth "golden-blocklist" hoặc "golden-phien-rong"`},
		{"probe authn với auth golden (phiên thật)", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden\n",
			`probe "authn-blocklist": cần auth "golden-blocklist" hoặc "golden-phien-rong"`},
		{"probe authn ngoài route chi tiết sản phẩm", "  method: GET\n  path: /api/v1/products\n  probe: authn-blocklist\n  auth: golden-blocklist\n",
			`chỉ chụp được GET /api/v1/products/{idOrSlug}`},
		{"probe authn path hai segment", "  method: GET\n  path: /api/v1/products/x/y\n  probe: authn-blocklist\n  auth: golden-blocklist\n",
			`chỉ chụp được GET /api/v1/products/{idOrSlug}`},
		{"probe authn có query", "  method: GET\n  path: /api/v1/products/x?a=1\n  probe: authn-blocklist\n  auth: golden-blocklist\n",
			`chỉ chụp được GET /api/v1/products/{idOrSlug}`},
		{"probe authn method POST", "  method: POST\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n",
			`chỉ chụp được GET /api/v1/products/{idOrSlug}`},
		{"probe authn kèm es chet", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  es: chet\n",
			`es "chet" chỉ đi cùng probe "search-offline"`},
		{"probe authn kèm es vcr", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  es: vcr\n",
			`probe "authn-blocklist": không được kèm es`},
		{"probe authn kèm redis", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  redis:\n    search:popular:v1:top20: '[]'\n",
			`probe "authn-blocklist": không được kèm redis`},
		{"probe authn kèm fixture", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  fixture: [catalog.products]\n",
			`probe "authn-blocklist": không được kèm fixture`},
		{"probe authn kèm header", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  headers:\n    X-Thu: '1'\n",
			`probe "authn-blocklist": không được kèm headers`},
		{"probe authn kèm body", "  method: GET\n  path: " + pathSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  body: '{}'\n",
			`probe "authn-blocklist": không được kèm body`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte("- id: muc-thu\n" + tc.muc))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), `"muc-thu"`) {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}

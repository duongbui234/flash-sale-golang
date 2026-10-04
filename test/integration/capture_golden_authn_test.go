package integration

// scripts/capture-golden.sh với mục `probe: authn-blocklist` (SP2 lát 2a.0,
// spec SP2 §11.1): như capture_golden_search_test.go, chạy CHÍNH script với
// NestJS giả và probe Node thay bằng script Python giả (LENH_AUTHN) — không cần
// repo NestJS, không chạm Redis hay DB dev. Khoá:
//   - mục probe authn chụp sau mục sống, sau MỘT lần --kiem; golden ghi nguon,
//     giữ `auth` (trạng thái phiên); --kiem hay --chup hỏng thì không ghi;
//   - auth golden-blocklist / golden-phien-rong KHÔNG login (không phải phiên
//     thật), không gọi Nest sống, không đưa token nào cho probe;
//   - khai sai thì exit 2 trước khi gọi mạng hay probe.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// Probe authn giả: ghi mỗi lần gọi vào STUB_LOG; --chup trả 401 với msg theo
// `auth` của mục, như JwtAuthGuard (jwt-auth.guard.ts:58, :64).
const stubAuthn = `import json, os, sys
log = open(os.environ['STUB_LOG'], 'a', encoding='utf-8')
if sys.argv[1] == '--kiem':
    log.write('authn-kiem GOLDEN_DIR=' + os.environ.get('GOLDEN_DIR', '') + '\n')
    print('KHỚP (giả)')
    sys.exit(int(os.environ.get('STUB_AUTHN_KIEM_EXIT', '0')))
vao = json.load(open(sys.argv[2], encoding='utf-8'))
log.write('authn-chup ' + json.dumps(vao, ensure_ascii=False, sort_keys=True) + '\n')
if os.environ.get('STUB_AUTHN_CHUP_EXIT'):
    print('LỖI giả', file=sys.stderr)
    sys.exit(int(os.environ['STUB_AUTHN_CHUP_EXIT']))
msg = 'Token / Phiên đăng nhập đã bị thu hồi' if vao['muc']['auth'] == 'golden-blocklist' else 'Phiên đăng nhập đã bị thu hồi'
body = json.dumps({'success': False, 'data': None, 'msg': msg}, ensure_ascii=False, separators=(',', ':'))
print('dòng log trước dòng JSON cuối')
print(json.dumps({'status': 401, 'body': body, 'vetRedis': ['GET session:<sid>'],
                  'headers': [['Content-Type', 'application/json; charset=utf-8'], ['X-Correlation-ID', 'x'],
                              ['Date', 'x'], ['Vary', 'Origin']]}, ensure_ascii=False))
`

// moiTruongAuthn: NestJS giả + probe authn giả.
type moiTruongAuthn struct {
	n   *nestGia
	log string
	env []string
}

// lenhAuthnGia ghi probe authn giả vào một thư mục tạm, trả biến LENH_AUTHN.
func lenhAuthnGia(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "authn.py")
	if err := os.WriteFile(f, []byte(stubAuthn), 0o600); err != nil {
		t.Fatal(err)
	}
	return "LENH_AUTHN=python3 " + f
}

func taoMoiTruongAuthn(t *testing.T) *moiTruongAuthn {
	t.Helper()
	m := &moiTruongAuthn{n: taoNestGia(t), log: filepath.Join(t.TempDir(), "stub.log")}
	m.env = []string{lenhAuthnGia(t), "STUB_LOG=" + m.log,
		// Lượt chỉ có mục probe authn không được nối Redis hay ES: cổng chết.
		"REDIS_HOST=127.0.0.1", "REDIS_PORT=9", "ES_URL=http://127.0.0.1:9"}
	return m
}

func (m *moiTruongAuthn) chay(t *testing.T, yamlReqs string, env ...string) (string, int, string) {
	t.Helper()
	return chayCapture(t, m.n, yamlReqs, append(slices.Clone(m.env), env...)...)
}

func (m *moiTruongAuthn) nhatKyStub(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(m.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

const (
	pathAuthnSP    = "/api/v1/products/00000000-0000-0000-0000-000000000000"
	mucBlocklisted = "- id: authn-blocklisted\n  method: GET\n  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n"
	mucPhienRong   = "- id: authn-phien-rong\n  method: GET\n  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n  auth: golden-phien-rong\n"
)

func TestCaptureGolden_ProbeAuthn(t *testing.T) {
	canPythonYAML(t)

	t.Run("không login, chụp sau mục sống, sau một lần --kiem; golden ghi nguon và auth", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthn(t)
		out, code, dir := m.chay(t, mucBlocklisted+"- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n"+mucPhienRong)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); !slices.Equal(got, []string{"GET /api/v1/thu/mo"}) {
			t.Errorf("NestJS giả nhận %q, muốn chỉ mục sống (không login, không gọi Nest cho mục probe)", got)
		}
		log := m.nhatKyStub(t)
		if len(log) != 3 || log[0] != "authn-kiem GOLDEN_DIR="+dir ||
			!strings.HasPrefix(log[1], "authn-chup ") || !strings.Contains(log[1], `"id": "authn-blocklisted"`) ||
			!strings.HasPrefix(log[2], "authn-chup ") || !strings.Contains(log[2], `"id": "authn-phien-rong"`) {
			t.Errorf("thứ tự gọi probe sai:\n%s", strings.Join(log, "\n"))
		}
		for _, tc := range []struct{ id, auth, msg string }{
			{"authn-blocklisted", golden.AuthGoldenBlocklist, "Token / Phiên đăng nhập đã bị thu hồi"},
			{"authn-phien-rong", golden.AuthGoldenPhienRong, "Phiên đăng nhập đã bị thu hồi"},
		} {
			g := docGoldenTam(t, dir, tc.id)
			if g.Nguon != golden.NguonCuaProbe(golden.ProbeAuthnBlocklist) || g.Request.Probe != golden.ProbeAuthnBlocklist ||
				g.Request.Auth != tc.auth || g.Status != 401 {
				t.Errorf("golden %s: nguon %q, probe %q, auth %q, status %d", tc.id, g.Nguon, g.Request.Probe, g.Request.Auth, g.Status)
			}
			if msg, err := g.Msg(); err != nil || msg != tc.msg {
				t.Errorf("golden %s: msg %q (%v), muốn %q", tc.id, msg, err, tc.msg)
			}
			if g.Headers["vary"] != "Origin" || !slices.Equal(g.VolatileHeaders, []string{"date", "x-correlation-id"}) {
				t.Errorf("golden %s: headers %v, volatile %v", tc.id, g.Headers, g.VolatileHeaders)
			}
		}
		for _, l := range log {
			var vao struct {
				Muc map[string]any `json:"muc"`
			}
			if s, ok := strings.CutPrefix(l, "authn-chup "); ok {
				if err := json.Unmarshal([]byte(s), &vao); err != nil {
					t.Fatalf("đầu vào probe hỏng: %v", err)
				}
				if _, co := vao.Muc["headers"]; co {
					t.Errorf("probe nhận headers %v — mục probe authn không mang header nào", vao.Muc["headers"])
				}
			}
		}
	})

	t.Run("cùng lượt có mục auth golden: login một lần cho mục đó, probe không nhận token", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthn(t)
		out, code, dir := m.chay(t, mucBlocklisted+"- id: kin\n  method: GET\n  path: /api/v1/thu/kin\n  auth: golden\n",
			"SEED_USER_PASSWORD="+m.n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{"login user_049900@flashsale.com", "GET /api/v1/thu/kin Bearer " + m.n.token, "logout"}
		if got := m.n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		raw, err := os.ReadFile(m.log)
		if err != nil {
			t.Fatal(err)
		}
		khongRo(t, m.n, out+string(raw), dir)
		docGoldenTam(t, dir, "authn-blocklisted")
	})

	t.Run("--kiem hỏng: không ghi golden probe authn nào, mục sống vẫn ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthn(t)
		out, code, dir := m.chay(t, mucBlocklisted+"- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n", "STUB_AUTHN_KIEM_EXIT=1")
		if code != 1 || !strings.Contains(out, "app Nest tối giản chưa trung thực") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		docGoldenTam(t, dir, "mo")
		khongCoGolden(t, dir, "authn-blocklisted")
		for _, l := range m.nhatKyStub(t) {
			if strings.HasPrefix(l, "authn-chup ") {
				t.Errorf("--kiem hỏng mà vẫn --chup: %s", l)
			}
		}
	})

	t.Run("--chup hỏng: dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthn(t)
		out, code, dir := m.chay(t, mucBlocklisted+mucPhienRong, "STUB_AUTHN_CHUP_EXIT=3")
		if code != 1 || !strings.Contains(out, "authn-blocklisted: ") || !strings.Contains(out, "--chup exit 3") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "authn-blocklisted", "authn-phien-rong")
	})

	for _, tc := range []struct{ name, muc, loi string }{
		{"auth golden-blocklist không có probe", "  path: " + pathAuthnSP + "\n  auth: golden-blocklist\n",
			"auth 'golden-blocklist' chỉ đi cùng probe 'authn-blocklist'"},
		{"auth lạ", "  path: " + pathAuthnSP + "\n  auth: golden-ma\n", "auth 'golden-ma' không hợp lệ"},
		{"probe authn thiếu auth", "  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n",
			"probe 'authn-blocklist': cần auth 'golden-blocklist' hoặc 'golden-phien-rong'"},
		{"probe authn với auth golden", "  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n  auth: golden\n",
			"probe 'authn-blocklist': cần auth 'golden-blocklist' hoặc 'golden-phien-rong'"},
		{"probe authn ngoài route chi tiết sản phẩm", "  path: /api/v1/products\n  probe: authn-blocklist\n  auth: golden-blocklist\n",
			"chỉ chụp được GET /api/v1/products/{idOrSlug}"},
		{"probe authn kèm es chet", "  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  es: chet\n",
			"es 'chet' chỉ đi cùng probe 'search-offline'"},
		{"probe authn kèm header", "  path: " + pathAuthnSP + "\n  probe: authn-blocklist\n  auth: golden-blocklist\n  headers:\n    X-Thu: '1'\n",
			"probe 'authn-blocklist': không được kèm headers"},
	} {
		t.Run("khai sai: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthn(t)
			out, code, _ := m.chay(t, "- id: sai\n  method: GET\n"+tc.muc, "SEED_USER_PASSWORD="+m.n.matKhau)
			if code != 2 || !strings.Contains(out, "sai: ") || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if len(m.n.cacSuKien())+len(m.nhatKyStub(t)) != 0 {
				t.Errorf("khai sai mà vẫn gọi mạng hay probe: nest=%q stub=%q", m.n.cacSuKien(), m.nhatKyStub(t))
			}
		})
	}
}

// Lượt có cả mục probe search-offline lẫn probe authn: mỗi probe --kiem đúng
// một lần, trước mục đầu tiên của nó; mục nào đi probe nấy.
func TestCaptureGolden_HaiLoaiProbeCungLuot(t *testing.T) {
	canPythonYAML(t)
	m := taoMoiTruongSearch(t, map[string]any{})
	out, code, dir := m.chay(t, "- id: probe-chet\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n  es: chet\n  probe: search-offline\n"+
		mucBlocklisted+mucPhienRong, lenhAuthnGia(t))
	if code != 0 {
		t.Fatalf("exit=%d:\n%s", code, out)
	}
	log := m.nhatKyStub(t)
	if len(log) != 5 || log[0] != "kiem --route suggest GOLDEN_DIR="+dir || !strings.HasPrefix(log[1], "chup ") ||
		log[2] != "authn-kiem GOLDEN_DIR="+dir || !strings.Contains(log[3], `"id": "authn-blocklisted"`) ||
		!strings.Contains(log[4], `"id": "authn-phien-rong"`) {
		t.Errorf("thứ tự gọi probe sai:\n%s", strings.Join(log, "\n"))
	}
	if g := docGoldenTam(t, dir, "probe-chet"); g.Nguon != golden.NguonCuaProbe(golden.ProbeSearchOffline) {
		t.Errorf("golden probe-chet: nguon %q", g.Nguon)
	}
	if g := docGoldenTam(t, dir, "authn-phien-rong"); g.Nguon != golden.NguonCuaProbe(golden.ProbeAuthnBlocklist) {
		t.Errorf("golden authn-phien-rong: nguon %q", g.Nguon)
	}
	m.khongGhiRedis(t)
}

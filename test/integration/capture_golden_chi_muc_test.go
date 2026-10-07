package integration

// Chốt "thiếu CHI_MUC" của scripts/capture-golden.sh (cổng "Tiền đề trước PR
// cắt" của route auth, docs/cutover-log.md): chụp lại CẢ requests.yaml ghi đè
// golden cũ bằng response của một môi trường thiếu phụ thuộc (health-ready
// thành 503), nên thiếu CHI_MUC (hay rỗng) thì script exit 2 trước mọi request
// mạng, trừ khi có cờ rõ ràng CHUP_TOAN_BO=1. lenhCapture đặt sẵn
// CHUP_TOAN_BO=1 cho các test khác; ba ca dưới đây ghi đè nó.

import (
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

const reqsChiMuc = `
- id: mo
  method: GET
  path: /api/v1/thu/mo
- id: kia
  method: GET
  path: /api/v1/thu/kia
`

func TestCaptureGolden_ChiMuc(t *testing.T) {
	canPythonYAML(t)

	for _, tc := range []struct {
		ten string
		env []string
	}{
		{"CHI_MUC vắng", []string{"CHUP_TOAN_BO="}},
		{"CHI_MUC rỗng", []string{"CHUP_TOAN_BO=", "CHI_MUC="}},
		// Chỉ giá trị đúng "1" là cờ: "0", "true" không đủ.
		{"CHUP_TOAN_BO=0 không phải cờ", []string{"CHUP_TOAN_BO=0"}},
		{"CHUP_TOAN_BO=true không phải cờ", []string{"CHUP_TOAN_BO=true"}},
	} {
		t.Run("thiếu: "+tc.ten+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			out, code, dir := chayCapture(t, n, reqsChiMuc, tc.env...)
			if code != 2 || !strings.Contains(out, "CHI_MUC") || !strings.Contains(out, "CHUP_TOAN_BO=1") {
				t.Fatalf("exit=%d, muốn 2 và nêu CHI_MUC, CHUP_TOAN_BO=1:\n%s", code, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("thiếu CHI_MUC mà vẫn gọi mạng: %q", got)
			}
			khongCoGolden(t, dir, "mo", "kia")
		})
	}

	t.Run("CHUP_TOAN_BO=1 → chụp toàn bộ như cũ", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsChiMuc, "CHUP_TOAN_BO=1")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/mo", "GET /api/v1/thu/kia"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		docGoldenTam(t, dir, "mo")
		docGoldenTam(t, dir, "kia")
	})

	t.Run("CHI_MUC có giá trị (không cờ) → chỉ chụp nhóm đó như cũ", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsChiMuc, "CHUP_TOAN_BO=", "CHI_MUC=mo")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/mo"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		docGoldenTam(t, dir, "mo")
		khongCoGolden(t, dir, "kia")
	})
}

// CHI_MUC trải nhiều nhóm (B1-3, đợt sửa cuối lát 2b): chặn CỨNG, exit 2 trước
// mọi request mạng và trước probe — CHI_MUC đúng "auth-", "auth-off-",
// "auth-off-prod-"; tập sau lọc lẫn mục probe auth-offline với mục khác, hay
// lẫn golden sống auth với mục probe; hay mục auth-offline thuộc hơn một nhóm
// NhomChupAuthOffline (auth-off-<route>-, auth-off-prod-<route>-).
// CHUP_TOAN_BO=1 (không CHI_MUC) không đổi.
func TestCaptureGolden_ChiMucNhieuNhom_Exit2(t *testing.T) {
	canPythonYAML(t)
	yaml := mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1") +
		mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", "") +
		mucAuthOff("auth-off-login-b", golden.PathAuthLogin, "10.121.0.2", "") +
		mucAuthOff("auth-off-register-c", golden.PathAuthRegister, "10.121.0.3", "") +
		mucAuthOff("auth-off-logout-d", golden.PathAuthLogout, "10.121.0.4", "") +
		mucAuthOff("auth-off-prod-login-e", golden.PathAuthLogin, "10.121.0.5", "") +
		mucAuthOff("auth-off-prod-register-f", golden.PathAuthRegister, "10.121.0.6", "")
	for _, cm := range []string{"auth-", "auth-off-", "auth-off-prod-", "auth", "a", "auth-off-l"} {
		t.Run("CHI_MUC="+cm+" → exit 2, không gọi mạng hay probe", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthOff(t)
			out, code, dir := m.chay(t, yaml, "CHUP_TOAN_BO=", "CHI_MUC="+cm)
			if code != 2 || !strings.Contains(out, "CHI_MUC='"+cm+"'") {
				t.Fatalf("exit=%d, muốn 2 và nêu CHI_MUC='%s':\n%s", code, cm, out)
			}
			if got := m.n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q", got)
			}
			if l := m.nhatKyStub(t); len(l) != 0 {
				t.Errorf("probe bị gọi: %q", l)
			}
			khongCoGolden(t, dir, "auth-login-a", "auth-off-login-a", "auth-off-login-b")
		})
	}
	for cm, muon := range map[string][]string{
		"auth-off-login-":         {"auth-off-login-a", "auth-off-login-b"},
		"auth-off-prod-register-": {"auth-off-prod-register-f"},
		"auth-login-":             {"auth-login-a"},
	} {
		t.Run("CHI_MUC="+cm+" (một nhóm) → chụp", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthOff(t)
			m.n.traLoi = traStatusThu
			out, code, dir := m.chay(t, yaml, "CHUP_TOAN_BO=", "CHI_MUC="+cm)
			if code != 0 {
				t.Fatalf("exit=%d:\n%s", code, out)
			}
			for _, id := range muon {
				docGoldenTam(t, dir, id)
			}
		})
	}
}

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

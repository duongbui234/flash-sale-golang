package integration

// Probe Node của golden authn-blocklist (SP2 lát 2a.0, spec SP2 §11.1) chạy
// trên dist THẬT của NestJS: JwtAuthGuard thật, Redis giả trong probe; không
// cần Redis, Postgres hay NestJS đang chạy. Máy không có repo NestJS đã build
// (CI) thì Skip báo to (canNestDistAuth). Khoá:
//   - --kiem xanh trên golden của repo (độ trung thực của app tối giản);
//   - --chup tái tạo ĐÚNG hai golden đã commit (status, header không volatile,
//     thân) — dist đổi hành vi thì đỏ, nhắc chụp lại;
//   - --kiem bắt được golden sống bị sửa (không phải luôn xanh).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

const probeAuthn = "scripts/probe/p-authn-blocklist.mjs" // chạy với cmd.Dir = gốc repo

func TestProbeAuthnBlocklist_KiemXanh(t *testing.T) {
	canNestDistAuth(t)
	out, loi, code := chayNode(t, nil, probeAuthn, "--kiem")
	if code != 0 || !strings.Contains(out, "KHỚP: app tối giản") {
		t.Fatalf("--kiem exit %d:\n%s\n%s", code, out, loi)
	}
}

func TestProbeAuthnBlocklist_ChupKhopGolden(t *testing.T) {
	canNestDistAuth(t)
	for _, id := range []string{"authn-401-blocklisted", "authn-401-session-rong"} {
		t.Run(id, func(t *testing.T) {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			f := filepath.Join(t.TempDir(), "chup.json")
			raw, _ := json.Marshal(map[string]any{"muc": rec.Request})
			if err := os.WriteFile(f, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			out, loi, code := chayNode(t, nil, probeAuthn, "--chup", f)
			if code != 0 {
				t.Fatalf("--chup exit %d: %s", code, loi)
			}
			var kq struct {
				Status   int         `json:"status"`
				Headers  [][2]string `json:"headers"`
				Body     string      `json:"body"`
				VetRedis []string    `json:"vetRedis"`
			}
			dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
			if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
				t.Fatalf("dòng JSON cuối hỏng: %v\n%s", err, out)
			}
			vol := rec.VolatileSet()
			h := map[string]string{}
			for _, kv := range kq.Headers {
				if k := strings.ToLower(kv[0]); !vol[k] {
					h[k] = kv[1]
				}
			}
			var than any
			_ = json.Unmarshal([]byte(kq.Body), &than)
			if kq.Status != rec.Status || !reflect.DeepEqual(h, rec.Headers) || !reflect.DeepEqual(than, rec.Body) {
				t.Errorf("probe không tái tạo golden %s (dist đổi? chụp lại bằng capture-golden.sh):\n  status %d / %d\n  headers %v\n  golden  %v\n  body %s / %v",
					id, kq.Status, rec.Status, h, rec.Headers, kq.Body, rec.Body)
			}
			muonVet := map[string][]string{
				golden.AuthGoldenBlocklist: {"GET session:<sid>", "GET blocklist:sid:<sid>"},
				golden.AuthGoldenPhienRong: {"GET session:<sid>"},
			}[rec.Request.Auth]
			if !reflect.DeepEqual(kq.VetRedis, muonVet) {
				t.Errorf("vết Redis của guard %q, muốn %q", kq.VetRedis, muonVet)
			}
		})
	}
}

// --kiem là chốt độ trung thực trước khi ghi golden probe authn: golden sống mà
// nó so bị sửa msg thì phải đỏ.
func TestProbeAuthnBlocklist_KiemBatLech(t *testing.T) {
	canNestDistAuth(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "responses"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"products-detail-401-no-token", "authn-401-bad-token", "authn-401-session-revoked"} {
		raw, err := os.ReadFile(filepath.Join(golden.ResponsesDir(), id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if id == "authn-401-session-revoked" {
			raw = []byte(strings.Replace(string(raw), `"Phiên đăng nhập đã bị thu hồi"`, `"Phiên khác"`, 1))
		}
		if err := os.WriteFile(filepath.Join(dir, "responses", id+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, _, code := chayNode(t, []string{"GOLDEN_DIR=" + dir}, probeAuthn, "--kiem")
	if code != 1 || !strings.Contains(out, "LỆCH  phien-vang so với golden authn-401-session-revoked") {
		t.Fatalf("--kiem trên golden bị sửa: exit %d, muốn 1 và báo LỆCH phien-vang:\n%s", code, out)
	}
}

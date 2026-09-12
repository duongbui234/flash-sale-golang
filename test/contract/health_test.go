// test/contract/health_test.go
package contract

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// So response của Go với golden chụp từ NestJS. So CÓ CẤU TRÚC, lá tuyệt đối
// (spec §6.3) — không so byte vì thứ tự key JSON hai bên khác nhau là bình thường.
//
// Judgement call (task-17): brief gốc chỉ có `if goUp == "" { t.Skip(...) }` —
// nghĩa là chạy `go test ./...` (không -short, không set GO_UPSTREAM) sẽ
// PASS êm mà không hề gọi Go server nào cả. Task 11 đã kết luận (xem
// test/integration/helper_test.go) rằng một integration check skip êm
// không phân biệt được với một check đã chạy và qua — CI chỉ nhìn exit
// code sẽ không biết check "chưa hề chạy" so với "đã chạy và pass".
//
// Áp dụng lại đúng quy ước đó ở đây: `-short` (cách `make test` — mục tiêu
// "unit test, không cần hạ tầng" — cố ý loại test cần hạ tầng/process ra)
// vẫn skip êm; nhưng chạy KHÔNG -short mà thiếu GO_UPSTREAM thì kêu to
// bằng t.Fatal, buộc người gọi (hoặc CI) phải thấy và xử lý, thay vì âm
// thầm đạt "PASS" mà không kiểm tra gì.
func TestHealthReady_KhopGoldenNestJS(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua contract test ở chế độ -short")
	}
	goUp := os.Getenv("GO_UPSTREAM")
	if goUp == "" {
		t.Fatal("GO_UPSTREAM chưa set — chạy `make run-api` (hoặc `go run ./cmd/api`) " +
			"rồi `GO_UPSTREAM=http://localhost:8180 go test ./test/contract/...`")
	}
	raw, err := os.ReadFile("../golden/health/ready.json")
	if err != nil {
		t.Skipf("chưa có golden: %v", err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("golden hỏng: %v", err)
	}

	resp, err := http.Get(goUp + "/api/v1/health/ready")
	if err != nil {
		t.Fatalf("gọi Go: %v", err)
	}
	defer resp.Body.Close()
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("parse response Go: %v", err)
	}

	if got["success"] != want["success"] {
		t.Errorf("success = %v, muốn %v", got["success"], want["success"])
	}
	if got["msg"] != want["msg"] {
		t.Errorf("msg = %q, muốn %q", got["msg"], want["msg"])
	}
	wd := want["data"].(map[string]any)
	gd, ok := got["data"].(map[string]any)
	if !ok {
		t.Fatalf("data không phải object: %T", got["data"])
	}
	if gd["status"] != wd["status"] {
		t.Errorf("data.status = %v, muốn %v", gd["status"], wd["status"])
	}
	// Tập khoá của details phải TRÙNG — thiếu một indicator là thiếu một
	// điều kiện sẵn sàng, và K8s sẽ đưa pod vào rotation quá sớm.
	wdet := wd["details"].(map[string]any)
	gdet, ok := gd["details"].(map[string]any)
	if !ok {
		t.Fatalf("data.details không phải object")
	}
	for k := range wdet {
		if _, has := gdet[k]; !has {
			t.Errorf("thiếu indicator %q trong details", k)
		}
	}
	for k := range gdet {
		if _, has := wdet[k]; !has {
			t.Errorf("thừa indicator %q trong details", k)
		}
	}
}

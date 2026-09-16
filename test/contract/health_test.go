// test/contract/health_test.go
package contract

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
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
//
// R-09 (final review): golden của /health/{live,ready} từng tồn tại ở HAI
// nơi — test/golden/health/{live,ready}.json (chỉ thân envelope, chép tay từ
// task 17) và test/golden/responses/health-{live,ready}.json (bản chụp thô
// đầy đủ status + header + body, từ scripts/capture-golden.sh). Hai thư mục
// golden cho cùng một endpoint ĐÃ trôi khỏi nhau một lần: bản
// responses/ ghi `cache-control: no-cache, no-store, must-revalidate` mà
// bản health/ không có, nên Go thiếu header đó suốt mà không test nào đỏ.
// test/golden/health/ đã bị XOÁ; đây đọc từ nơi còn lại.
//
// R-34 (post-shadow-differ finding): bản trước của test này chỉ so TẬP
// KHOÁ của `data.details` (thiếu/thừa indicator), không so GIÁ TRỊ của
// từng field lá bên trong mỗi indicator. Differ shadow-mode bắt được điều
// key-set-only bỏ lọt: Go thiếu `rabbitmq.connected` (bool) và
// `elasticsearch.cluster` (string) mà golden có. So sánh giờ đệ quy toàn bộ
// `data` — mọi indicator, mọi field lá, mọi giá trị — không chỉ `details`
// mà cả `info`/`error` (trước đây hai field này KHÔNG được so sánh chút
// nào, kể cả nông; xem ghi chú "shallow comparison" trong task-17-report.md).
func TestHealthReady_KhopGoldenNestJS(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua contract test ở chế độ -short")
	}
	goUp := os.Getenv("GO_UPSTREAM")
	if goUp == "" {
		t.Fatal("GO_UPSTREAM chưa set — chạy `make run-api` (hoặc `go run ./cmd/api`) " +
			"rồi `GO_UPSTREAM=http://localhost:8180 go test ./test/contract/...`")
	}
	rec, err := golden.Load("health-ready")
	if err != nil {
		// KHÔNG t.Skip: golden là file đã commit, thiếu nó là hỏng repo chứ
		// không phải "môi trường chưa sẵn sàng".
		t.Fatalf("%v", err)
	}
	// rec.Body là TOÀN BỘ envelope {success,data,msg} như NestJS trả.
	want := rec.Body

	resp, err := http.Get(goUp + "/api/v1/health/ready")
	if err != nil {
		t.Fatalf("gọi Go: %v", err)
	}
	defer resp.Body.Close()
	var got any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("parse response Go: %v", err)
	}

	// So ĐỆ QUY toàn bộ response (success/data/msg, và bên trong data:
	// status/info/error/details, và bên trong TỪNG indicator: mọi field
	// lá) — không chỉ tập khoá ở một cấp như bản cũ. deepDiff báo từng chỗ
	// khác biệt kèm đường dẫn để dễ debug, thay vì một bool duy nhất.
	for _, d := range deepDiff("$", got, want) {
		t.Error(d)
	}
}

// deepDiff so sánh đệ quy hai giá trị đã unmarshal từ JSON (map[string]any,
// []any, hoặc scalar: string/float64/bool/nil), gom mọi khác biệt (khoá
// thiếu, khoá thừa, giá trị khác) thành danh sách message có tiền tố
// đường dẫn (vd "$.data.details.rabbitmq.connected"). path là gốc để bắt
// đầu — truyền "$" cho lời gọi ngoài cùng.
func deepDiff(path string, got, want any) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: kiểu khác nhau — got %T (%v), muốn object", path, got, got)}
		}
		var diffs []string
		for k, wv := range w {
			gv, has := g[k]
			if !has {
				diffs = append(diffs, fmt.Sprintf("%s.%s: THIẾU trong response Go (muốn %v)", path, k, wv))
				continue
			}
			diffs = append(diffs, deepDiff(path+"."+k, gv, wv)...)
		}
		for k, gv := range g {
			if _, has := w[k]; !has {
				diffs = append(diffs, fmt.Sprintf("%s.%s: THỪA trong response Go (got %v, golden không có)", path, k, gv))
			}
		}
		return diffs
	case []any:
		g, ok := got.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: kiểu khác nhau — got %T (%v), muốn array", path, got, got)}
		}
		if len(g) != len(want.([]any)) {
			return []string{fmt.Sprintf("%s: độ dài array khác — got %d phần tử, muốn %d", path, len(g), len(w))}
		}
		var diffs []string
		for i := range w {
			diffs = append(diffs, deepDiff(fmt.Sprintf("%s[%d]", path, i), g[i], w[i])...)
		}
		return diffs
	default:
		if !reflect.DeepEqual(got, want) {
			return []string{fmt.Sprintf("%s: got %#v, muốn %#v", path, got, want)}
		}
		return nil
	}
}

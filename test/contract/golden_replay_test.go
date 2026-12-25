// test/contract/golden_replay_test.go
package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// notServedYet liệt kê TƯỜNG MINH những golden mà Go chưa phục vụ route
// tương ứng, KÈM LÝ DO. Cố ý là một danh sách có tên chứ không phải một bộ
// lọc âm thầm (vd. "bỏ qua mọi thứ không phải /health"): một bộ lọc sẽ nuốt
// luôn cả route Go ĐÃ phục vụ nhưng đang sai, và không ai đọc được từ code
// rằng hôm nay còn thiếu bao nhiêu.
//
// LUẬT: SP1+ cắt route nào sang Go thì XOÁ dòng tương ứng ở đây. Test
// TestGoldenSkipList_KhongCoMucThua bên dưới đỏ nếu danh sách này nhắc tới
// một golden không còn tồn tại, nên nó không thể mục ruỗng trong im lặng.
var notServedYet = map[string]string{
	// Go CÓ phục vụ /health/ready, nhưng 5 golden này chụp bằng
	// scripts/probe/p-health-down.mjs (special probe-health-down) ở kịch bản
	// một phụ thuộc sập. Replay cần làm sập Postgres/Redis/RabbitMQ/ES đang
	// dùng chung, hoặc cho GO_UPSTREAM đang chạy vào shutdown: test này không
	// làm được. Hợp đồng của chúng được khoá ở
	// internal/health/handler_test.go (TestReady_KhopGoldenNestJS) và
	// checks_test.go. KHÔNG xoá khi cắt route: lý do là kịch bản, không phải
	// route.
	"health-ready-db-down":            "probe DB sập (500) — replay cần làm sập Postgres dùng chung; khoá ở internal/health",
	"health-ready-redis-down":         "probe Redis sập (500) — replay cần làm sập Redis dùng chung; khoá ở internal/health",
	"health-ready-rabbitmq-down":      "probe RabbitMQ mất kết nối (503) — replay cần làm sập RabbitMQ dùng chung; khoá ở internal/health",
	"health-ready-elasticsearch-down": "probe Elasticsearch không tới được (503) — replay cần ES sập; khoá ở internal/health",
	"health-ready-shutting-down":      "probe đang shutdown (503) — replay cần cho server Go đang chạy vào shutdown; khoá ở internal/health",

	"products-list-401-no-token": "Go chưa mount /api/v1/products (SP1 — module catalog)",
	"authn-401-session-revoked": "bản chụp này là special " +
		"`login-logout-reuse` — không replay lại được bằng một lệnh gọi HTTP đơn " +
		"(cần login/logout thật trên NestJS để lấy một token đã bị thu hồi)",
	// validation-key-la, validation-missing-required, validation-bad-format:
	// từ lát 2b (hợp đồng 2b §2 Task 9) là golden sống auth của /auth/login
	// (golden.Request.LaGoldenAuthSong, luật path), replay ở
	// cmd/api/golden_fixture_test.go trên Redis DB 15 (ReplayOCmdAPI).
}

// TestGolden_ReplaySangGo là NGƯỜI TIÊU THỤ của test/golden/responses/.
//
// Trước đây không có ai: 10 bản chụp nằm đó, và chuỗi trong chúng được gõ
// lại bằng tay ở chỗ khác — nên chụp lại golden sau một thay đổi bên NestJS
// không làm gì đỏ cả. Test này replay ĐÚNG request đã ghi sang Go rồi so
// status + body + header (trừ tập volatileHeaders đã ghi kèm).
func TestGolden_ReplaySangGo(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua contract test ở chế độ -short")
	}
	goUp := os.Getenv("GO_UPSTREAM")
	if goUp == "" {
		// Cùng quy ước với TestHealthReady_KhopGoldenNestJS: chạy KHÔNG
		// -short mà thiếu GO_UPSTREAM thì kêu to, vì một skip êm không phân
		// biệt được với "đã chạy và pass".
		t.Fatal("GO_UPSTREAM chưa set — chạy `make run-api` (hoặc `go run ./cmd/api`) " +
			"rồi `GO_UPSTREAM=http://localhost:8180 go test ./test/contract/...`")
	}

	ids, err := golden.IDs()
	if err != nil {
		t.Fatalf("liệt kê golden: %v", err)
	}
	client := &http.Client{Timeout: 15 * time.Second}

	var daReplay int
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatalf("%v", err)
			}
			if reason, skip := notServedYet[id]; skip {
				t.Skipf("CHƯA KIỂM %s (%s %s): %s", id, rec.Request.Method, rec.Request.Path, reason)
			}
			// Golden kèm fixture (spec SP1 §10.1) KHÔNG phải "chưa kiểm": nó
			// được replay ở cmd/api/golden_fixture_test.go trên DB trắng + file
			// fixture mà fixtures/chi-muc.yaml ghi cho nó (spec SP1 §12.5) — đúng
			// dữ liệu lúc chụp. Ở đây GO_UPSTREAM đọc DB dev, nên so sẽ lệch vì
			// dữ liệu chứ không vì Go. Không phải bộ lọc âm thầm: điều kiện là
			// trường request.fixture do chính golden ghi, mỗi golden in lý do
			// riêng, và test bên cmd/api đỏ nếu một golden kèm fixture thiếu
			// file, thiếu mục trong chỉ mục hay thiếu mục trong requests.yaml.
			// Golden search (spec SP1 §13.2) cũng vậy: GO_UPSTREAM đọc ES dev và
			// Redis dev, không phải VCR và trạng thái Redis lúc chụp
			// (golden.Request.ReplayOCmdAPI).
			if rec.Request.ReplayOCmdAPI() {
				t.Skipf("KIỂM Ở cmd/api/golden_fixture_test.go — %s (%s %s) kèm fixture %v, es %q: "+
					"dữ liệu lúc chụp chỉ tái lập được trên DB trắng + fixture của nó (test/golden/fixtures/chi-muc.yaml), "+
					"VCR (test/golden/es) và trạng thái Redis ghi trong golden",
					id, rec.Request.Method, rec.Request.Path, rec.Request.Fixture, rec.Request.ES)
			}
			// Golden offline auth (spec SP2 §10.2(b), probe auth-offline): chụp
			// trên app Nest offline với database test, Redis DB 15 nạp redisTruoc,
			// đồng hồ ảo và hàng đợi uuid/hex32 ghi trong golden — GO_UPSTREAM
			// đang chạy (DB và Redis dev, đồng hồ thật) không tái lập được. Replay
			// ở cmd/api/golden_auth_test.go.
			if rec.Request.LaGoldenAuthOffline() {
				t.Skipf("KIỂM Ở cmd/api/golden_auth_test.go — %s (%s %s): golden offline auth, trạng thái dựng trên "+
					"database test và Redis DB 15 với đồng hồ ảo", id, rec.Request.Method, rec.Request.Path)
			}
			if rec.Request.Special != "" {
				t.Fatalf("golden %q là special %q nhưng không có trong notServedYet — "+
					"request special không replay được bằng một lệnh gọi HTTP đơn; "+
					"thêm nó vào danh sách KÈM LÝ DO thay vì để test dựng một request sai",
					id, rec.Request.Special)
			}
			// Golden `auth` (spec SP1 §11.6) không mang token: test này không có
			// JWT_SECRET và Redis của GO_UPSTREAM để tự ký và SET phiên như
			// cmd/api/golden_fixture_test.go làm. Gửi không token rồi so với một
			// golden 200 là đỏ vì sai lý do, nên kêu to.
			if rec.Request.Auth != "" {
				t.Fatalf("golden %q khai auth %q nhưng không kèm fixture — chỉ cmd/api/golden_fixture_test.go "+
					"replay được golden cần token (tự ký + phiên tạm); thêm `fixture` cho mục đó, "+
					"hoặc thêm nó vào notServedYet KÈM LÝ DO", id, rec.Request.Auth)
			}
			daReplay++
			replay(t, client, goUp, rec)
		})
	}

	if daReplay == 0 {
		t.Errorf("KHÔNG golden nào được replay (%d bản chụp, %d bị bỏ qua) — "+
			"test này khi đó chỉ chứng minh danh sách bỏ qua khớp thư mục, "+
			"không chứng minh Go khớp NestJS", len(ids), len(notServedYet))
	}
}

func replay(t *testing.T, client *http.Client, goUp string, rec golden.Record) {
	t.Helper()

	// Thân như scripts/capture-golden.sh gửi: body, bodyB64 hay bodyLap
	// (golden.Request.ThanByte); có thân thì Content-Type mặc định
	// application/json, header của golden ghi đè.
	than, err := rec.Request.ThanByte()
	if err != nil {
		t.Fatal(err)
	}
	var body io.Reader
	if than != nil {
		body = bytes.NewReader(than)
	}
	method := rec.Request.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequest(method, goUp+rec.Request.Path, body)
	if err != nil {
		t.Fatalf("dựng request: %v", err)
	}
	if than != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range rec.Request.Headers {
		req.Header.Set(k, v)
	}
	// capture-golden.sh KHÔNG gửi Origin, và CORS của NestJS set header
	// không điều kiện (R-17) — nên replay cũng không gửi Origin, để so đúng
	// cùng một tình huống.

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("gọi Go (%s %s): %v", method, rec.Request.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("đọc body Go: %v", err)
	}

	if resp.StatusCode != rec.Status {
		t.Errorf("status = %d, golden NestJS = %d; body Go: %s", resp.StatusCode, rec.Status, raw)
	}

	soSanhBody(t, rec, raw)
	soSanhHeaders(t, rec, resp.Header)
}

func soSanhBody(t *testing.T, rec golden.Record, raw []byte) {
	t.Helper()

	// bodyRaw != nil nghĩa là NestJS trả thứ KHÔNG parse được thành JSON —
	// khi đó so byte, vì không có "lá" nào để so có cấu trúc.
	if rec.BodyRaw != nil {
		if string(raw) != *rec.BodyRaw {
			t.Errorf("body (không phải JSON):\n  Go   = %q\n  golden = %q", raw, *rec.BodyRaw)
		}
		return
	}

	// So CÓ CẤU TRÚC ở tầng object, TUYỆT ĐỐI ở giá trị lá (spec §6.3) —
	// thứ tự key giữa encoding/json và JSON.stringify khác nhau là bình
	// thường và vô hại.
	var got any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Errorf("body Go không phải JSON hợp lệ (%v) nhưng golden NestJS là JSON; raw=%q", err, raw)
		return
	}
	chuanCorrelationID(got, rec.Body)
	for _, d := range deepDiff("$", got, rec.Body) {
		t.Error(d)
	}
}

// chuanCorrelationID: thân lỗi golden đã nâng mang golden.CorrelationIDGolden
// (id thật lúc chụp không lưu) — luật của golden.ChuanHoaCorrelationID: id
// ngẫu nhiên của request replay được thay, còn "unknown" vẫn phải khớp đúng.
func chuanCorrelationID(got, muon any) {
	g, ok1 := got.(map[string]any)
	m, ok2 := muon.(map[string]any)
	if !ok1 || !ok2 || m["correlationId"] != golden.CorrelationIDGolden {
		return
	}
	if id, ok := g["correlationId"].(string); ok && id != "" && id != "unknown" {
		g["correlationId"] = golden.CorrelationIDGolden
	}
}

func soSanhHeaders(t *testing.T, rec golden.Record, got http.Header) {
	t.Helper()
	volatile := rec.VolatileSet()

	// Chiều 1: mọi header golden ghi lại PHẢI có ở Go, đúng giá trị.
	var keys []string
	for k := range rec.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		want := rec.Headers[k]
		if volatile[k] {
			continue // capture-golden.sh không ghi giá trị của chúng, không có gì để so
		}
		vals, present := got[http.CanonicalHeaderKey(k)]
		if !present {
			t.Errorf("header %q: THIẾU ở Go (golden NestJS = %q)", k, want)
			continue
		}
		if g := strings.Join(vals, ", "); g != want {
			t.Errorf("header %q:\n  Go     = %q\n  golden = %q", k, g, want)
		}
	}

	// Chiều 2: Go KHÔNG được phát thêm header nào ngoài golden. Header thừa
	// cũng là khác biệt hợp đồng (vd. cache-control lọt vào một response mà
	// NestJS không đặt) — chỉ so một chiều sẽ không bao giờ thấy.
	var thua []string
	for k := range got {
		lk := strings.ToLower(k)
		if volatile[lk] {
			continue
		}
		if _, ok := rec.Headers[lk]; !ok {
			thua = append(thua, fmt.Sprintf("%s: %q", lk, got.Get(k)))
		}
	}
	sort.Strings(thua)
	if len(thua) > 0 {
		t.Errorf("Go phát %d header mà NestJS không có: %s", len(thua), strings.Join(thua, "; "))
	}
}

// TestGoldenSkipList_KhongCoMucThua giữ cho notServedYet không mục ruỗng:
// một mục trỏ tới golden đã bị xoá/đổi tên sẽ âm thầm không còn tác dụng, và
// tệ hơn — che giấu việc không ai còn rà lại danh sách. Test này chạy được
// cả ở -short (chỉ đọc file, không cần Go server).
func TestGoldenSkipList_KhongCoMucThua(t *testing.T) {
	ids, err := golden.IDs()
	if err != nil {
		t.Fatalf("liệt kê golden: %v", err)
	}
	co := make(map[string]bool, len(ids))
	for _, id := range ids {
		co[id] = true
	}
	for id, reason := range notServedYet {
		if !co[id] {
			t.Errorf("notServedYet nhắc tới golden %q (%q) nhưng file không tồn tại — "+
				"golden đã bị xoá hay đổi tên? Cập nhật danh sách.", id, reason)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("notServedYet[%q] không có lý do — mỗi mục bỏ qua phải nói vì sao", id)
		}
		// Golden kèm fixture (và golden search, golden.Request.ReplayOCmdAPI)
		// là route Go ĐÃ phục vụ, kiểm ở cmd/api/golden_fixture_test.go — để
		// nó trong notServedYet là che mất nơi nó thật sự được kiểm.
		if rec, err := golden.Load(id); err == nil && rec.Request.ReplayOCmdAPI() {
			t.Errorf("notServedYet có %q nhưng golden này được replay ở "+
				"cmd/api/golden_fixture_test.go (kèm fixture, es, hoặc golden search), xoá khỏi notServedYet", id)
		}
		if rec, err := golden.Load(id); err == nil && rec.Request.LaGoldenAuthOffline() {
			t.Errorf("notServedYet có %q nhưng golden offline auth được replay ở cmd/api/golden_auth_test.go, "+
				"xoá khỏi notServedYet", id)
		}
	}
}

// Chuỗi hợp đồng chỉ được phép tồn tại MỘT bản: bản chụp từ NestJS. Test này
// khẳng định các id mà test khác đang đọc thật sự có mặt và có `msg`, để một
// lần đổi tên golden làm đỏ ngay ở đây thay vì âm thầm biến assertion ở
// package khác thành so sánh với chuỗi rỗng.
func TestGolden_MsgDocDuoc(t *testing.T) {
	for _, id := range []string{
		"cart-401-no-token",
		"authn-401-bad-token",
		"authn-401-session-revoked",
		"validation-key-la",
		"route-404-unmatched",
		"route-404-wrong-method",
	} {
		msg, err := golden.Msg(id)
		if err != nil {
			t.Errorf("%v", err)
			continue
		}
		if msg == "" {
			t.Errorf("golden %q có msg rỗng — assertion nào đọc nó sẽ luôn đúng", id)
		}
	}
}

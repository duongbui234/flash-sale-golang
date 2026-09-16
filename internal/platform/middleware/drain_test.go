package middleware

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
)

// Dùng lifecycle.DrainTracker THẬT (không fake) vì thứ cần được chứng minh
// chính là "hai đầu khớp nhau": middleware tăng đúng cái nguồn mà pha 2 của
// shutdown chờ. Một fake sẽ chỉ chứng minh middleware gọi Add/Done trên
// interface của chính nó — đúng là bug đã có: Add/Done tồn tại, có test
// riêng, và vẫn không có call site nào trong đường phục vụ request.
//
// Không có vòng import: lifecycle không import middleware.

// TestDrain_DemRequestDangBay đo bằng chính API công khai mà pha 2 dùng —
// AwaitDrain. Trong lúc handler còn chạy, AwaitDrain PHẢI hết hạn (còn việc
// đang bay); sau khi handler trả về, nó PHẢI về ngay.
func TestDrain_DemRequestDangBay(t *testing.T) {
	d := lifecycle.NewDrainTracker()

	var duringErr error
	h := Drain(d)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Gọi từ trong handler: bộ đếm phải đang ở 1 ⇒ AwaitDrain hết hạn.
		duringErr = d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/whatever", nil))

	if duringErr == nil {
		t.Error("AwaitDrain trả nil GIỮA LÚC request đang chạy — bộ đếm không hề được tăng")
	}
	if err := d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond); err != nil {
		t.Errorf("AwaitDrain sau khi request xong = %v, muốn nil (bộ đếm phải về 0)", err)
	}
}

// Panic KHÔNG được để bộ đếm treo ở 1: nếu treo, mọi lần shutdown sau đó đốt
// trọn 20s ngân sách pha 2 rồi mới đi tiếp, và log sẽ nói "còn N việc đang
// bay" cho những việc đã chết từ lâu.
func TestDrain_PanicVanTraBoDemVe0(t *testing.T) {
	d := lifecycle.NewDrainTracker()
	h := Drain(d)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("bùm")
	}))

	func() {
		defer func() { _ = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}()

	if err := d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond); err != nil {
		t.Errorf("AwaitDrain sau panic = %v, muốn nil (defer Done phải chạy khi unwind)", err)
	}
}

// ĐÂY là test chống tái phát của bug gốc: DrainTracker.Add/Done tồn tại và
// có test riêng, nhưng KHÔNG có call site nào ngoài shutdown_test.go, nên
// pha 2 của shutdown là no-op (đo được: cả 3 pha xong trong 1.7ms). Test
// dưới đây gắn assertion vào chính Base() — chain toàn cục mà cmd/api lắp —
// nên gỡ Drain khỏi Base() sẽ làm nó đỏ.
func TestBase_CoDrain_PhaHaiThucSuCoGiDeCho(t *testing.T) {
	d := lifecycle.NewDrainTracker()
	cfg := &config.Config{FrontendURL: "http://localhost:3000"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var duringErr error
	handler := Apply(Base(cfg, logger, d), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		duringErr = d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/health/live", nil))

	if duringErr == nil {
		t.Error("Base() không đếm request đang bay — pha 2 shutdown sẽ là no-op và " +
			"pha 3 đóng pool/Redis/RabbitMQ ngay dưới chân handler còn đang chạy")
	}
	if err := d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond); err != nil {
		t.Errorf("AwaitDrain sau request = %v, muốn nil", err)
	}
}

// Preflight (OPTIONS) bị CORS short-circuit ở [1], KHÔNG chạm handler. Drain
// ở [0] nên vẫn phải đếm nó vào-ra đầy đủ: một request vẫn là một request
// đang bay dù nó kết thúc ở middleware chứ không ở handler.
func TestBase_Drain_DemCaPreflightBiShortCircuit(t *testing.T) {
	d := lifecycle.NewDrainTracker()
	cfg := &config.Config{FrontendURL: "http://localhost:3000"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handler := Apply(Base(cfg, logger, d), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("preflight không được chạm tới handler")
	}))

	req := httptest.NewRequest("OPTIONS", "/api/v1/products", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, muốn 204 (CORS phải short-circuit)", rec.Code)
	}
	if err := d.AwaitDrain(context.Background(), DrainSourceHTTP, 50*time.Millisecond); err != nil {
		t.Errorf("AwaitDrain = %v, muốn nil — Drain phải Done() cả khi CORS short-circuit", err)
	}
}

// Drainer nil phải nổ ở BOOT, không phải ở request đầu tiên trong
// production. Test này khoá hàng rào đó.
func TestDrain_NilDrainer_PanicNgayLucDungChain(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Drain(nil) không panic — lỗi sẽ thành nil-deref ở request đầu tiên")
		}
		if msg, _ := r.(string); !strings.Contains(msg, "Drainer nil") {
			t.Errorf("panic = %v, muốn thông báo nêu rõ Drainer nil", r)
		}
	}()
	Drain(nil)
}

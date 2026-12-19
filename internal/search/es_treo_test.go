package search

// ES gửi header rồi dừng giữa thân, ở mức handler + service suggest THẬT với
// client es.New thật (Review Focus (5)): handler chạy service dưới
// context.WithoutCancel (S53) nên ctx không có hạn; hạn đọc thân mỗi lượt của
// client ES là thứ DUY NHẤT chặn request. Nest (@elastic/transport 8.4.1,
// bodyTimeout = requestTimeout) thử lại rồi 500.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

func TestHandlerSuggest_ESHeaderRoiDungThan_500CoHan(t *testing.T) {
	// Chỉ đếm lượt search của client: package khác chạy song song có thể nối
	// nhầm vào cổng tạm này (client "cổng vừa đóng").
	var luot atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/products/_search" {
			luot.Add(1)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n"+
			"X-Elastic-Product: Elasticsearch\r\nContent-Length: 100\r\n\r\n"+`{"hits":`)
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, _ = io.Copy(io.Discard, c)
	}))
	defer srv.Close()
	esc, err := es.New(&config.Config{ElasticsearchNode: srv.URL, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: 300})
	if err != nil {
		t.Fatal(err)
	}
	s, g, _ := moiServiceThu(t, esc)
	g.kho[khoaV1] = v1Ba

	xong := make(chan *httptest.ResponseRecorder, 1)
	batDau := time.Now()
	go func() {
		rec, _ := goiSuggest(s, context.Background(), "q=so")
		xong <- rec
	}()
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-xong:
	case <-time.After(5 * time.Second):
		t.Fatalf("GET /search/suggest treo quá 5 s khi ES gửi header rồi dừng thân (ES nhận %d lượt)", luot.Load())
	}
	troi := time.Since(batDau)
	if muon := httpxtest.Loi(500, "Internal server error"); rec.Code != 500 || rec.Body.String() != muon {
		t.Errorf("= %d %s, muốn 500 %s", rec.Code, rec.Body.String(), muon)
	}
	if n := luot.Load(); n != 3 {
		t.Errorf("ES nhận %d lượt, muốn 3 (MaxRetries 2)", n)
	}
	if troi < 900*time.Millisecond || troi > 2*time.Second {
		t.Errorf("thời gian = %v, muốn khoảng 3 × 300 ms", troi)
	}
}

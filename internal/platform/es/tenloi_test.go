package es

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"
)

// TenLoiNest trên lỗi THẬT của Client.Search, mỗi ca là lỗi mà
// @elastic/transport 8.4.1 của Nest ném cho cùng tình huống (KS1d Sg §3 "Ma
// trận lượt thử"; Transport.js:437-442, :492, :504-549;
// UndiciConnection.js:150-160, :223-228). Tên là `err.name` mà
// search.service.ts:144, :159 ghi vào nhãn error_type của
// search_es_errors_total.
func TestTenLoiNest_LoiThatCuaSearch(t *testing.T) {
	thieuHeader := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hits":{"hits":[]}}`))
	}
	for _, ca := range []struct {
		ten        string
		tra        func(http.ResponseWriter, *http.Request) // nil: cổng chết
		maxRetries int
		timeoutMS  int
		huyCtx     bool
		muon       string
	}{
		{"400", traJSON(400, `{"error":{"type":"x"},"status":400}`), 2, 3000, false, "ResponseError"},
		{"503 sau 3 lượt", traJSON(503, `{}`), 2, 3000, false, "ResponseError"},
		{"2xx thiếu X-Elastic-Product", thieuHeader, 2, 3000, false, "ProductNotSupportedError"},
		{"từ chối kết nối", nil, 2, 3000, false, "ConnectionError"},
		{"đứt giữa thân", dauThanRoiDung(true), 2, 3000, false, "ConnectionError"},
		{"dừng giữa thân quá hạn (bodyTimeout)", dauThanRoiDung(false), 0, 100, false, "ConnectionError"},
		{"chờ header quá hạn (headersTimeout)", choRoiTra(2 * time.Second), 0, 100, false, "TimeoutError"},
		{"ctx của người gọi bị huỷ", choRoiTra(2 * time.Second), 2, 3000, true, "RequestAbortedError"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			url := "http://" + diaChiChet(t)
			if ca.tra != nil {
				url = moiESGia(t, ca.tra).srv.URL
			}
			c := clientThu(t, url, ca.maxRetries, ca.timeoutMS)
			ctx, huy := context.WithCancel(context.Background())
			defer huy()
			if ca.huyCtx {
				time.AfterFunc(50*time.Millisecond, huy)
			}
			_, err := c.Search(ctx, "products", thanSuggest)
			if err == nil {
				t.Fatal("Search không lỗi")
			}
			if got := TenLoiNest(err); got != ca.muon {
				t.Errorf("TenLoiNest(%v) = %q, muốn %q", err, got, ca.muon)
			}
		})
	}
}

// loiHetHan giả lỗi hết hạn của mạng (net.Error có Timeout() true).
type loiHetHan struct{}

func (loiHetHan) Error() string   { return "i/o timeout" }
func (loiHetHan) Timeout() bool   { return true }
func (loiHetHan) Temporary() bool { return true }

// Ca không dựng được bằng ES giả: dial hết hạn (ES blackhole, 10 s mỗi lượt —
// undici: ConnectTimeoutError ⇒ ConnectionError 'Connect Timeout Error') và
// lỗi product check của chính go-elasticsearch (bọc lại vẫn nhận ra).
func TestTenLoiNest_CaGia(t *testing.T) {
	for _, ca := range []struct {
		err  error
		muon string
	}{
		{&net.OpError{Op: "dial", Net: "tcp", Err: loiHetHan{}}, "ConnectionError"},
		{fmt.Errorf("bọc: %w", &net.OpError{Op: "dial", Net: "tcp", Err: loiHetHan{}}), "ConnectionError"},
		{&net.OpError{Op: "read", Net: "tcp", Err: loiHetHan{}}, "TimeoutError"},
		{errors.New(tinNhanKhongPhaiES), "ProductNotSupportedError"},
		{fmt.Errorf("bọc: %w", errKhongPhaiES), "ProductNotSupportedError"},
		{fmt.Errorf("bọc: %w", &ResponseError{Status: 500}), "ResponseError"},
		{context.Canceled, "RequestAbortedError"},
		{errors.New("EOF"), "ConnectionError"},
	} {
		if got := TenLoiNest(ca.err); got != ca.muon {
			t.Errorf("TenLoiNest(%v) = %q, muốn %q", ca.err, got, ca.muon)
		}
	}
}

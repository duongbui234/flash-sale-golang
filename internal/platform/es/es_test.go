package es

// Bảng lượt thử của client ES so với @elastic/transport 8.4.1 của NestJS
// (KS1d Sg §3 "Ma trận lượt thử", Nn §3.1, Sr C1 bản sửa; mẫu goes/main.go
// của KS1d): ES giả là httptest, không chạm ES dev. Thời gian được thu nhỏ
// (timeout mỗi lượt 300 ms thay cho 3000 ms), trừ một test không chạy ở
// -short giữ đúng số của Nest.

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// thanSuggest là thân ES của suggest (spec SP1 §13.A, KS1d Sg §3), có chữ
// Việt để thấy byte đi nguyên văn qua gzip.
var thanSuggest = []byte(`{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"Điện Thoại","operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`)

// esGia là ES giả: đếm lượt, ghi request đã giải gzip, trả theo hàm tra.
type esGia struct {
	srv  *httptest.Server
	luot atomic.Int32

	mu  sync.Mutex
	req []requestDaNhan
}

type requestDaNhan struct {
	method, path, rawQuery, contentEncoding string
	than                                    []byte
}

func moiESGia(t *testing.T, tra func(w http.ResponseWriter, r *http.Request)) *esGia {
	t.Helper()
	g := &esGia{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.luot.Add(1)
		raw, _ := io.ReadAll(r.Body)
		than := raw
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(bytes.NewReader(raw))
			if err == nil {
				than, _ = io.ReadAll(zr)
			}
		}
		g.mu.Lock()
		g.req = append(g.req, requestDaNhan{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Encoding"), than})
		g.mu.Unlock()
		tra(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *esGia) daNhan() []requestDaNhan {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]requestDaNhan(nil), g.req...)
}

// traJSON trả status + thân, có X-Elastic-Product như ES 8 thật.
func traJSON(status int, than string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, than)
	}
}

// choRoiTra chờ tre rồi trả 200, hoặc thôi ngay khi client bỏ request (để
// srv.Close không phải chờ handler).
func choRoiTra(tre time.Duration) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(tre):
			traJSON(200, `{"hits":{"hits":[]}}`)(w, r)
		case <-r.Context().Done():
		}
	}
}

func clientThu(t *testing.T, url string, maxRetries, timeoutMS int) *Client {
	t.Helper()
	c, err := New(&config.Config{ElasticsearchNode: url, ElasticsearchMaxRetries: maxRetries,
		ElasticsearchRequestTimeoutMS: timeoutMS})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Request đúng như Nest gửi (KS1d Sg §3): POST /products/_search, không query
// param, thân gzip mà giải ra đúng từng byte. Response 2xx trả nguyên văn.
func TestSearch_RequestNhuNest_TraThanNguyenVan(t *testing.T) {
	than := `{"hits":{"hits":[{"_source":{"productId":"a","name":"Điện thoại <A> & \"B\"","minPrice":120000.5}}]}}`
	g := moiESGia(t, traJSON(200, than))
	got, err := clientThu(t, g.srv.URL, 2, 3000).Search(context.Background(), "products", thanSuggest)
	if err != nil {
		t.Fatalf("Search lỗi: %v", err)
	}
	if string(got) != than {
		t.Errorf("thân trả về = %s\n muốn nguyên văn %s", got, than)
	}
	req := g.daNhan()
	if len(req) != 1 {
		t.Fatalf("số lượt = %d, muốn 1", len(req))
	}
	r := req[0]
	if r.method != http.MethodPost || r.path != "/products/_search" || r.rawQuery != "" {
		t.Errorf("request = %s %s?%s, muốn POST /products/_search không query", r.method, r.path, r.rawQuery)
	}
	if r.contentEncoding != "gzip" {
		t.Errorf("Content-Encoding = %q, muốn gzip (Nest compression: true)", r.contentEncoding)
	}
	if !bytes.Equal(r.than, thanSuggest) {
		t.Errorf("thân sau gunzip = %s\n muốn %s", r.than, thanSuggest)
	}
}

// 400/404/429/500: ResponseError, 1 lượt. 502/503/504: retry ngay, 3 lượt,
// mỗi lượt cùng thân, rồi ResponseError của lượt cuối.
func TestSearch_BangLuotThuTheoStatus(t *testing.T) {
	for _, tc := range []struct{ status, muonLuot int }{
		{400, 1}, {404, 1}, {429, 1}, {500, 1},
		{502, 3}, {503, 3}, {504, 3},
	} {
		than := `{"error":{"type":"gia"},"status":` + strconv.Itoa(tc.status) + `}`
		g := moiESGia(t, traJSON(tc.status, than))
		_, err := clientThu(t, g.srv.URL, 2, 3000).Search(context.Background(), "products", thanSuggest)
		var re *ResponseError
		if !errors.As(err, &re) {
			t.Errorf("%d: lỗi = %v, muốn *ResponseError", tc.status, err)
			continue
		}
		if re.Status != tc.status || string(re.Body) != than {
			t.Errorf("%d: ResponseError = {%d, %s}, muốn {%d, %s}", tc.status, re.Status, re.Body, tc.status, than)
		}
		req := g.daNhan()
		if len(req) != tc.muonLuot {
			t.Errorf("%d: số lượt = %d, muốn %d", tc.status, len(req), tc.muonLuot)
		}
		for i, r := range req {
			if !bytes.Equal(r.than, thanSuggest) {
				t.Errorf("%d: lượt %d gửi thân khác: %s", tc.status, i+1, r.than)
			}
		}
	}
}

// MaxRetries là số lần THỬ LẠI như Nest. 0 phải thành DisableRetry: không
// map thì go-elasticsearch dùng mặc định 3 (4 lượt).
func TestSearch_MaxRetries(t *testing.T) {
	for _, tc := range []struct{ maxRetries, muonLuot int }{
		{0, 1}, {1, 2}, {2, 3},
	} {
		g := moiESGia(t, traJSON(503, `{}`))
		_, err := clientThu(t, g.srv.URL, tc.maxRetries, 3000).Search(context.Background(), "products", thanSuggest)
		var re *ResponseError
		if !errors.As(err, &re) || re.Status != 503 {
			t.Errorf("MaxRetries=%d: lỗi = %v, muốn ResponseError 503", tc.maxRetries, err)
		}
		if n := int(g.luot.Load()); n != tc.muonLuot {
			t.Errorf("MaxRetries=%d: số lượt = %d, muốn %d", tc.maxRetries, n, tc.muonLuot)
		}
	}
}

// demLuot bọc RoundTripper để đếm lượt cả khi không server nào nhận.
type demLuot struct {
	next http.RoundTripper
	n    atomic.Int32
}

func (d *demLuot) RoundTrip(r *http.Request) (*http.Response, error) {
	d.n.Add(1)
	return d.next.RoundTrip(r)
}

func diaChiChet(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// Từ chối kết nối (ConnectionError của Nest): 3 lượt; MaxRetries=0: 1 lượt.
func TestSearch_TuChoiKetNoi(t *testing.T) {
	addr := diaChiChet(t)
	for _, tc := range []struct{ maxRetries, muonLuot int }{{2, 3}, {0, 1}} {
		dem := &demLuot{}
		c, err := moi(&config.Config{ElasticsearchNode: "http://" + addr, ElasticsearchMaxRetries: tc.maxRetries,
			ElasticsearchRequestTimeoutMS: 3000}, func(rt http.RoundTripper) http.RoundTripper { dem.next = rt; return dem })
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Search(context.Background(), "products", thanSuggest)
		if err == nil || !strings.Contains(err.Error(), "connection refused") {
			t.Errorf("MaxRetries=%d: lỗi = %v, muốn connection refused", tc.maxRetries, err)
		}
		var re *ResponseError
		if errors.As(err, &re) {
			t.Errorf("MaxRetries=%d: từ chối kết nối không phải ResponseError", tc.maxRetries)
		}
		if n := int(dem.n.Load()); n != tc.muonLuot {
			t.Errorf("MaxRetries=%d: số lượt = %d, muốn %d", tc.maxRetries, n, tc.muonLuot)
		}
	}
}

// Server đóng socket giữa chừng (Nest: ConnectionError): 3 lượt.
func TestSearch_DutKetNoi_Thu3Luot(t *testing.T) {
	g := moiESGia(t, func(w http.ResponseWriter, _ *http.Request) {
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = c.Close()
		}
	})
	_, err := clientThu(t, g.srv.URL, 2, 3000).Search(context.Background(), "products", thanSuggest)
	if err == nil {
		t.Fatal("đứt kết nối: muốn lỗi, nhận nil")
	}
	if n := g.luot.Load(); n != 3 {
		t.Errorf("số lượt = %d, muốn 3", n)
	}
}

// 2xx thiếu X-Elastic-Product: lỗi product check, 1 lượt, không retry. Nest
// kiểm MỌI response 2xx, nên client đã thành công một lần vẫn phải báo lỗi.
func TestSearch_ThieuXElasticProduct_Loi(t *testing.T) {
	coHeader := atomic.Bool{}
	g := moiESGia(t, func(w http.ResponseWriter, r *http.Request) {
		if coHeader.Load() {
			traJSON(200, `{"hits":{"hits":[]}}`)(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"hits":{"hits":[]}}`)
	})
	c := clientThu(t, g.srv.URL, 2, 3000)

	_, err := c.Search(context.Background(), "products", thanSuggest)
	if err == nil || err.Error() != tinNhanKhongPhaiES {
		t.Errorf("lần đầu: lỗi = %v, muốn %q", err, tinNhanKhongPhaiES)
	}
	if n := g.luot.Load(); n != 1 {
		t.Errorf("lần đầu: số lượt = %d, muốn 1", n)
	}

	coHeader.Store(true)
	if _, err := c.Search(context.Background(), "products", thanSuggest); err != nil {
		t.Fatalf("có header: lỗi %v", err)
	}

	coHeader.Store(false)
	_, err = c.Search(context.Background(), "products", thanSuggest)
	if err == nil || err.Error() != tinNhanKhongPhaiES {
		t.Errorf("sau một lần thành công: lỗi = %v, muốn %q", err, tinNhanKhongPhaiES)
	}
	if n := g.luot.Load(); n != 3 {
		t.Errorf("tổng số lượt = %d, muốn 3 (mỗi lần gọi 1 lượt)", n)
	}
}

// ES chậm quá timeout mỗi lượt: timeout VẪN được retry (TimeoutError của
// Nest), 3 lượt liền nhau. Khoá quyết định xét ctx của request thay vì
// errors.Is(err, DeadlineExceeded) — lỗi timeout của net/http khớp
// DeadlineExceeded, xét lỗi thì chỉ còn 1 lượt.
func TestSearch_ChamQuaTimeout_VanThu3Luot(t *testing.T) {
	g := moiESGia(t, choRoiTra(450*time.Millisecond))
	batDau := time.Now()
	_, err := clientThu(t, g.srv.URL, 2, 300).Search(context.Background(), "products", thanSuggest)
	troi := time.Since(batDau)
	if err == nil || !strings.Contains(err.Error(), "timeout awaiting response headers") {
		t.Errorf("lỗi = %v, muốn timeout awaiting response headers", err)
	}
	if n := g.luot.Load(); n != 3 {
		t.Errorf("số lượt = %d, muốn 3", n)
	}
	if troi < 900*time.Millisecond || troi > 2*time.Second {
		t.Errorf("thời gian = %v, muốn khoảng 3 × 300 ms", troi)
	}
}

// Đúng số của Nest dev (timeout 3000 ms, 2 lần thử lại): ES trả sau 3,5 s ⇒
// 3 lượt, khoảng 9 s (Nest hiệu dụng ~4 s/lượt, ~12 s: ID-018).
func TestSearch_ChamQuaMacDinh3s_Thu3LuotKhoang9s(t *testing.T) {
	if testing.Short() {
		t.Skip("mất khoảng 9 s — chạy ở make test-int")
	}
	t.Parallel()
	g := moiESGia(t, choRoiTra(3500*time.Millisecond))
	batDau := time.Now()
	_, err := clientThu(t, g.srv.URL, 2, 3000).Search(context.Background(), "products", thanSuggest)
	troi := time.Since(batDau)
	if err == nil {
		t.Fatal("muốn lỗi timeout, nhận nil")
	}
	if n := g.luot.Load(); n != 3 {
		t.Errorf("số lượt = %d, muốn 3", n)
	}
	if troi < 9*time.Second || troi > 10500*time.Millisecond {
		t.Errorf("thời gian = %v, muốn khoảng 9 s", troi)
	}
}

// ctx của người gọi hết hạn hay bị huỷ: không retry (1 lượt), lỗi là lỗi ctx.
func TestSearch_CtxHuy_KhongThuLai(t *testing.T) {
	for _, tc := range []struct {
		ten  string
		ctx  func() (context.Context, context.CancelFunc)
		muon error
	}{
		{"hết hạn", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 100*time.Millisecond)
		}, context.DeadlineExceeded},
		{"huỷ", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, cancel)
			return ctx, cancel
		}, context.Canceled},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			g := moiESGia(t, choRoiTra(5*time.Second))
			// Đếm cả phía client: lượt thử lại với ctx đã xong bị net/http từ
			// chối trước khi gửi, server không thấy.
			dem := &demLuot{}
			c, err := moi(&config.Config{ElasticsearchNode: g.srv.URL, ElasticsearchMaxRetries: 2,
				ElasticsearchRequestTimeoutMS: 3000}, func(rt http.RoundTripper) http.RoundTripper { dem.next = rt; return dem })
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := tc.ctx()
			defer cancel()
			_, err = c.Search(ctx, "products", thanSuggest)
			if !errors.Is(err, tc.muon) {
				t.Errorf("lỗi = %v, muốn %v", err, tc.muon)
			}
			if n := dem.n.Load(); n != 1 {
				t.Errorf("số lượt phía client = %d, muốn 1", n)
			}
			if n := g.luot.Load(); n != 1 {
				t.Errorf("số lượt phía server = %d, muốn 1", n)
			}
		})
	}
}

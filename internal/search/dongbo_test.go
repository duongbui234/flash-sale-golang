package search

// Test của worker search-sync / search-category-moved (SP4a Task 11, spec SP4
// §4.5–§4.6). ES giả là httptest mà es.Client THẬT trỏ vào (đúng path, gzip,
// lượt thử của client); mốc là request/kết quả của Nest 475ac71 đo bằng
// p-offline --module worker-search-sync / worker-search-category-moved
// (testdata/dongbo-tai-lieu-nest.json là thân doc ES của Nest trên seed
// search-dongbo.sql). Test có Postgres skip khi -short.

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	tienToDB   = "01900000-0000-7000-8000-"
	catLon     = tienToDB + "0000000c3101" // 365 dòng còn sống: lô 200 rồi 165
	catNho     = tienToDB + "0000000c3401" // 3 dòng
	catKhongCo = tienToDB + "0000000c3501"
)

// ── ES giả ──────────────────────────────────────────────────────────────────

type reqES struct{ method, path, than string }

// esGhiGia: ghi request (giải gzip), trả lần lượt theo traVe (hết thì lặp
// phần tử cuối); tre là độ trễ trước khi trả (phanHoiGia.tre > 0 thắng).
type esGhiGia struct {
	srv    *httptest.Server
	mu     sync.Mutex
	req    []reqES
	traVe  []phanHoiGia
	tre    time.Duration
	daXong atomic.Int32 // request đã trả xong (không bị huỷ)
}

// phanHoiGia: một response của esGhiGia; tre > 0 ⇒ chờ bấy nhiêu rồi trả
// (client bỏ trước thì thôi).
type phanHoiGia struct {
	status int
	than   string
	tre    time.Duration
}

// moiESGhi: traVe là các cặp status (int), thân (string).
func moiESGhi(t *testing.T, traVe ...any) *esGhiGia {
	t.Helper()
	var ds []phanHoiGia
	for i := 0; i < len(traVe); i += 2 {
		ds = append(ds, phanHoiGia{status: traVe[i].(int), than: traVe[i+1].(string)})
	}
	return moiESGhiKichBan(t, ds...)
}

func moiESGhiKichBan(t *testing.T, traVe ...phanHoiGia) *esGhiGia {
	t.Helper()
	g := &esGhiGia{traVe: traVe}
	if len(g.traVe) == 0 {
		g.traVe = append(g.traVe, phanHoiGia{status: 200, than: `{}`})
	}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var than io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err == nil {
				than = zr
			}
		}
		b, _ := io.ReadAll(than)
		g.mu.Lock()
		g.req = append(g.req, reqES{r.Method, r.URL.EscapedPath() + qCua(r), string(b)})
		p := g.traVe[0]
		if len(g.traVe) > 1 {
			g.traVe = g.traVe[1:]
		}
		tre := g.tre
		if p.tre > 0 {
			tre = p.tre
		}
		g.mu.Unlock()
		if tre > 0 {
			select {
			case <-time.After(tre):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.WriteHeader(p.status)
		_, _ = io.WriteString(w, p.than)
		g.daXong.Add(1)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func qCua(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

func (g *esGhiGia) lay() []reqES {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]reqES(nil), g.req...)
}

func clientES(t *testing.T, url string) *es.Client { return clientESHan(t, url, 3000) }

// clientESHan: client ES thật, maxRetries 2, requestTimeout hanMS.
func clientESHan(t *testing.T, url string, hanMS int) *es.Client {
	t.Helper()
	c, err := es.New(&config.Config{ElasticsearchNode: url, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: hanMS})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// viewGia: docView không cần Postgres.
type viewGia struct {
	theoID map[string]productview.ViewChoIndex
	lo     []productview.ViewChoIndex
	loi    error
}

func (v viewGia) ChoIndexTheoID(_ context.Context, id string) (productview.ViewChoIndex, bool, error) {
	x, co := v.theoID[id]
	return x, co, v.loi
}

func (v viewGia) FindAllCursorChoIndex(context.Context, productview.BoLocDanhSach) ([]productview.ViewChoIndex, error) {
	return v.lo, v.loi
}

func dongBoThu(t *testing.T, g *esGhiGia, v docView, timeoutMS float64) *DongBo {
	t.Helper()
	return dongBoClient(t, clientES(t, g.srv.URL), v, timeoutMS)
}

// dongBoClient: DongBo trên client c, breaker es-bulk-index timeoutMS, trễ
// RetryService = 0 (Math.random() = 0).
func dongBoClient(t *testing.T, c *es.Client, v docView, timeoutMS float64) *DongBo {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	s := moiDongBo(c, v, breaker.New(CauHinhBreakerESBulkIndex(timeoutMS), log, nil), log)
	s.ngauNhien = func() float64 { return 0 }
	return s
}

func viewDu() productview.ViewChoIndex {
	s := func(x string) *string { return &x }
	return productview.ViewChoIndex{ID: tienToDB + "000000600001", ShopID: tienToDB + "0000000c0092", Name: "A", Status: 1,
		MinPrice: s("1.5000"), CategoryPath: []string{}, CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
}

// ── toSearchDocument ────────────────────────────────────────────────────────

func TestSoCuaNumeric(t *testing.T) {
	s := func(x string) *string { return &x }
	for _, tc := range []struct {
		vao  *string
		muon float64
	}{
		{nil, 0}, {s("100.0000"), 100}, {s("250.5000"), 250.5}, {s("NaN"), 0}, {s("0.0001"), 0.0001},
		{s("999999999999999.9999"), 1e15}, {s("-0.5000"), -0.5}, {s("1e400"), 0},
	} {
		if got := soCuaNumeric(tc.vao); got != tc.muon {
			t.Errorf("soCuaNumeric(%v) = %v, muốn %v", tc.vao, got, tc.muon)
		}
	}
}

func TestThuocTinhSKU_ThuTuObjectEntries(t *testing.T) {
	for raw, muon := range map[string]string{
		// Văn bản jsonb Postgres in ra (key xếp theo độ dài rồi byte); JS đưa
		// key chỉ số mảng lên trước.
		`{"": ["rỗng"], "1": [1, "z", null, "w", ["q"]], "a": ["x"], "b": "không mảng", "12": ["y"]}`: `[{"key":"1","value":"z"},{"key":"1","value":"w"},{"key":"12","value":"y"},{"key":"","value":"rỗng"},{"key":"a","value":"x"}]`,
		`{"Size": ["S", "M"], "Color": ["Đỏ"]}`:                                                       `[{"key":"Size","value":"S"},{"key":"Size","value":"M"},{"key":"Color","value":"Đỏ"}]`,
		`["a"]`: `[]`, `"abc"`: `[]`, `null`: `[]`, `{}`: `[]`, `5`: `[]`,
	} {
		if got := string(thuocTinhSKU(nil, []byte(raw))); got != muon {
			t.Errorf("%s ⇒ %s, muốn %s", raw, got, muon)
		}
	}
	if got := string(thuocTinhSKU(nil, nil)); got != `[]` {
		t.Errorf("NULL ⇒ %s, muốn []", got)
	}
}

// Thân doc ES trùng TỪNG BYTE với JSON.stringify(toSearchDocument(view)) của
// Nest trên cùng dòng seed (thứ tự key, số, ngày ISO, skuAttributes).
func TestTaiLieuTimKiem_KhopNestTungByte(t *testing.T) {
	pool := poolDongBo(t)
	raw, err := os.ReadFile("testdata/dongbo-tai-lieu-nest.json")
	if err != nil {
		t.Fatal(err)
	}
	var nest map[string]string
	if err := json.Unmarshal(raw, &nest); err != nil {
		t.Fatal(err)
	}
	r := productview.NewReader(pool)
	for n, muon := range nest {
		v, co, err := r.ChoIndexTheoID(context.Background(), tienToDB+"0000006000"+n)
		if err != nil || !co {
			t.Fatalf("600%s: co=%v err=%v", n, co, err)
		}
		if got := string(taiLieuTimKiem(v)); got != muon {
			t.Errorf("600%s:\n Go   %s\n Nest %s", n, got, muon)
		}
	}
}

// ── Phân loại lỗi, thử lại, breaker ─────────────────────────────────────────

func TestPhanLoaiLoiES_NhuNest(t *testing.T) {
	re := func(st int, than string) error { return &es.ResponseError{Status: st, Body: []byte(than)} }
	for _, tc := range []struct {
		ten      string
		err      error
		thu, nem bool
		ma       float64 // NaN = undefined
	}{
		{"500 thân rỗng object", re(500, `{}`), false, false, 500},
		{"503", re(503, `{}`), false, false, 503},
		{"cluster block", re(500, `{"error":{"type":"cluster_block_exception"}}`), true, false, 500},
		{"type có timeout", re(500, `{"error":{"type":"x_TimeOut_y"}}`), true, false, 500},
		{"reason caused_by có timeout", re(500, `{"error":{"type":"x","caused_by":{"type":"y","reason":"TimeOut here"}}}`), true, false, 500},
		{"root_cause có timeout", re(500, `{"error":{"type":"x","root_cause":[{"type":"timeout_exception","reason":"r"}]}}`), true, false, 500},
		{"thân JSON có timeout", re(500, `{"msg":"Timeout!"}`), true, false, 500},
		{"thân chuỗi timeout", re(500, `"timeout"`), true, false, 500},
		{"body.status thắng HTTP", re(500, `{"status":404}`), false, false, 404},
		{"type số ⇒ TypeError", re(404, `{"error":{"type":5}}`), false, true, 404},
		{"type số + caused_by ⇒ chuỗi", re(404, `{"error":{"type":5,"caused_by":{}}}`), false, false, 404},
		{"thân số ⇒ TypeError", re(404, `5`), false, true, 404},
		{"thân null", re(404, `null`), false, false, 404},
		{"thân rỗng", re(404, ``), false, false, 404},
		{"root_cause null", re(404, `{"error":{"type":"x","root_cause":[null]}}`), false, false, math.NaN()},
		{"thân không phải JSON", re(404, `abc`), false, false, math.NaN()},
		{"Breaker is open trong type", re(500, `{"error":{"type":"Breaker is open timeout"}}`), false, false, 500},
		{"breaker mở", breaker.ErrOpen, false, false, math.NaN()},
		{"body timeout", es.ErrThanQuaHan, true, false, math.NaN()},
		// TimeoutError ("Request timed out", không có chữ "timeout"): thử lại
		// theo err.name === 'TimeoutError' của isTimeoutError.
		{"TimeoutError chờ header", loiHetGioHeader{}, true, false, math.NaN()},
	} {
		thu, nem := coTheThuLaiES(tc.err)
		if thu != tc.thu || (nem != nil) != tc.nem {
			t.Errorf("%s: thử lại %v, ném %v; muốn %v, %v", tc.ten, thu, nem, tc.thu, tc.nem)
		}
		ma := maTrangThaiES(tc.err)
		if !(ma == tc.ma || math.IsNaN(ma) && math.IsNaN(tc.ma)) {
			t.Errorf("%s: statusCode %v, muốn %v", tc.ten, ma, tc.ma)
		}
	}
}

// loiHetGioHeader giả lỗi ResponseHeaderTimeout của net/http (Timeout() true
// ⇒ es.TenLoiNest = "TimeoutError").
type loiHetGioHeader struct{}

func (loiHetGioHeader) Error() string { return "net/http: timeout awaiting response headers" }
func (loiHetGioHeader) Timeout() bool { return true }

// Hết hạn chờ header với client ES thật (requestTimeout 100 ms, ES trả sau
// 400 ms): @elastic/transport 8.11.0 không tự thử lại TimeoutError (1 request
// mỗi lượt RetryService), RetryService thử lại theo err.name ⇒ 3 lượt. 503 vẫn
// được client thử lại ngay (maxRetries 2), 503 {} thì RetryService dừng.
// Số request suy từ Transport.js 8.11.0 + RetryService (maxAttempts 3).
func TestThuLai_HetGioChoHeader_SoRequestNhuNest(t *testing.T) {
	tg := phanHoiGia{status: 200, than: `{}`, tre: 400 * time.Millisecond}
	ok := phanHoiGia{status: 200, than: `{"result":"deleted"}`}
	p503 := phanHoiGia{status: 503, than: `{}`}
	for _, tc := range []struct {
		ten   string
		kb    []phanHoiGia
		luot  int
		coLoi bool
	}{
		{"chỉ hết giờ: 3 lượt × 1 request", []phanHoiGia{tg}, 3, true},
		{"503 rồi hết giờ: 2 + 1 + 1", []phanHoiGia{p503, tg}, 4, true},
		{"hết giờ rồi 503: 1 + 3, dừng ở 503 {}", []phanHoiGia{tg, p503}, 4, true},
		{"hết giờ rồi 200", []phanHoiGia{tg, ok}, 2, false},
	} {
		for _, lenh := range []string{"delete", "upsert"} {
			t.Run(tc.ten+"/"+lenh, func(t *testing.T) {
				g := moiESGhiKichBan(t, tc.kb...)
				s := dongBoClient(t, clientESHan(t, g.srv.URL, 100),
					viewGia{theoID: map[string]productview.ViewChoIndex{"a": viewDu()}}, 5000)
				var err error
				if lenh == "delete" {
					err = s.DeleteProduct(context.Background(), "a")
				} else {
					err = s.UpsertProduct(context.Background(), "a")
				}
				if (err != nil) != tc.coLoi {
					t.Errorf("err = %v, muốn lỗi=%v", err, tc.coLoi)
				}
				if n := len(g.lay()); n != tc.luot {
					t.Errorf("%d request, muốn %d", n, tc.luot)
				}
			})
		}
	}
}

// Số request ES mỗi lần xoá theo response (Nest đo: cluster block 3 lượt do
// RetryService, 503 3 lượt do client ES, 500 {} 1 lượt), 404 nuốt, kể cả
// 404 nằm ở body.status; TypeError thì không nuốt.
func TestDeleteProduct_SoLuotVaKetQuaNhuNest(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		status int
		than   string
		luot   int
		coLoi  bool
	}{
		{"200", 200, `{"result":"deleted"}`, 1, false},
		{"404", 404, `{"found":false}`, 1, false},
		{"500 body.status 404", 500, `{"status":404}`, 1, false},
		{"404 type số", 404, `{"error":{"type":5}}`, 1, true},
		{"404 root_cause null", 404, `{"error":{"type":"x","root_cause":[null]}}`, 1, true},
		{"500", 500, `{}`, 1, true},
		{"503", 503, `{}`, 3, true},
		{"500 cluster block", 500, `{"error":{"type":"cluster_block_exception"}}`, 3, true},
		{"503 cluster block", 503, `{"error":{"type":"cluster_block_exception"}}`, 9, true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			g := moiESGhi(t, tc.status, tc.than)
			err := dongBoThu(t, g, viewGia{}, 3000).DeleteProduct(context.Background(), tienToDB+"000000600099")
			if (err != nil) != tc.coLoi {
				t.Errorf("err = %v, muốn lỗi=%v", err, tc.coLoi)
			}
			req := g.lay()
			if len(req) != tc.luot {
				t.Fatalf("%d request, muốn %d", len(req), tc.luot)
			}
			for _, r := range req {
				if r.method != http.MethodDelete || r.path != "/products/_doc/"+tienToDB+"000000600099" || r.than != "" {
					t.Errorf("request = %+v", r)
				}
			}
		})
	}
}

// 404 vẫn là một failure của breaker es-bulk-index (opossum không lọc lỗi):
// 5 lần xoá doc không có (volumeThreshold 5, 100 % > 50 %) mở breaker; lần 6
// bị từ chối, không request nào, và deleteProduct ném (statusCode undefined).
func TestDeleteProduct_404MoBreaker(t *testing.T) {
	g := moiESGhi(t, 404, `{"found":false}`)
	s := dongBoThu(t, g, viewGia{}, 3000)
	for i := range 5 {
		if err := s.DeleteProduct(context.Background(), "x"); err != nil {
			t.Fatalf("lần %d: %v", i+1, err)
		}
	}
	if err := s.DeleteProduct(context.Background(), "x"); !errors.Is(err, breaker.ErrOpen) {
		t.Fatalf("lần 6: err = %v, muốn breaker mở", err)
	}
	if n := len(g.lay()); n != 5 {
		t.Errorf("%d request, muốn 5", n)
	}
}

// Breaker hết giờ: lỗi "Timed out after <ms>ms" ngay, nhưng lời gọi ES KHÔNG
// bị huỷ — chạy tới cùng như action của opossum.
func TestGoiES_HetGioBreaker_LoiGoiChayTiep(t *testing.T) {
	g := moiESGhi(t, 200, `{}`)
	g.tre = 400 * time.Millisecond
	s := dongBoThu(t, g, viewGia{theoID: map[string]productview.ViewChoIndex{"a": viewDu()}}, 100)
	bd := time.Now()
	err := s.UpsertProduct(context.Background(), "a")
	if err == nil || err.Error() != "Timed out after 100ms" || time.Since(bd) > 300*time.Millisecond {
		t.Fatalf("err = %v sau %v, muốn hết giờ 100ms ngay", err, time.Since(bd))
	}
	deadline := time.Now().Add(2 * time.Second)
	for g.daXong.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if g.daXong.Load() != 1 {
		t.Error("request ES bị huỷ khi breaker hết giờ; Nest để nó chạy tới cùng")
	}
}

func TestCauHinhBreakerESBulkIndex(t *testing.T) {
	c := CauHinhBreakerESBulkIndex(2500.5)
	if c.Ten != "es-bulk-index" || c.Timeout != 2500500*time.Microsecond || c.NguongLoiPhanTram != 50 || c.NguongLuot != 5 ||
		c.CuaSo != 10*time.Second || c.SoBucket != 10 || c.ThoiGianMo != 30*time.Second {
		t.Errorf("cấu hình = %+v", c)
	}
}

func TestUpsertProduct_RequestNhuNest(t *testing.T) {
	g := moiESGhi(t, 201, `{"result":"created"}`)
	v := viewDu()
	s := dongBoThu(t, g, viewGia{theoID: map[string]productview.ViewChoIndex{"{x}": v}}, 3000)
	if err := s.UpsertProduct(context.Background(), "{x}"); err != nil {
		t.Fatal(err)
	}
	req := g.lay()
	if len(req) != 1 || req[0].method != http.MethodPut || req[0].path != "/products/_doc/%7Bx%7D?refresh=false" ||
		req[0].than != string(taiLieuTimKiem(v)) {
		t.Errorf("request = %+v", req)
	}
	// deleted != 0 ⇒ xoá.
	v.Deleted = 2
	s = dongBoThu(t, g, viewGia{theoID: map[string]productview.ViewChoIndex{"y": v}}, 3000)
	if err := s.UpsertProduct(context.Background(), "y"); err != nil {
		t.Fatal(err)
	}
	if req := g.lay(); req[len(req)-1].method != http.MethodDelete || req[len(req)-1].path != "/products/_doc/y" {
		t.Errorf("deleted 2: request cuối = %+v", req[len(req)-1])
	}
}

// Đọc response bulk như JS: errors falsy bỏ qua; items chuỗi lặp từng ký
// tự; items không lặp được hay phần tử null ⇒ TypeError.
func TestDemLoiBulk(t *testing.T) {
	for than, muon := range map[string]int{
		`{}`: 0, `{"errors":false,"items":5}`: 0, `{"errors":true,"items":"ab"}`: 0, `5`: 0, `[]`: 0,
		`{"errors":1,"items":[{"index":{"error":{"x":1},"_id":"a"}},{"index":{"_id":"b"}},{"index":null},{"index":5},[]]}`: 1,
		`{"errors":"y","items":[{"index":{"error":"e"}},{"index":{"error":""}}]}`:                                          1,
	} {
		if got, err := demLoiBulk([]byte(than)); err != nil || got != muon {
			t.Errorf("%s ⇒ %d, %v; muốn %d", than, got, err, muon)
		}
	}
	for _, than := range []string{`null`, `{"errors":true}`, `{"errors":true,"items":{}}`, `{"errors":true,"items":[null]}`, `abc`} {
		if _, err := demLoiBulk([]byte(than)); err == nil {
			t.Errorf("%s: muốn lỗi", than)
		}
	}
}

// ── Cursor của payload ──────────────────────────────────────────────────────

func TestIdCursor_NhuDecodeCursorCuaNest(t *testing.T) {
	cur := pagination.Encode(tienToDB+"000000610250", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	jsonCur, _ := json.Marshal(map[string]string{"id": tienToDB + "000000610250", "createdAt": "2026-01-01T00:00:00.000Z"})
	var mang []string
	for _, c := range jsonCur {
		mang = append(mang, strconv.Itoa(int(c)))
	}
	for payload, muon := range map[string]string{
		`"` + cur + `"`:                     tienToDB + "000000610250",
		`[` + strings.Join(mang, ",") + `]`: tienToDB + "000000610250",
		`{"type":"Buffer","data":[` + strings.Join(mang, ",") + `]}`: tienToDB + "000000610250",
		`null`: "", `""`: "", `0`: "", `5`: "", `true`: "", `{}`: "", `[]`: "", `{"length":"3"}`: "",
		`"abc"`: "", `{"length":2,"0":123,"1":125}`: "",
	} {
		v, err := jsbody.Parse([]byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if p := idCursor(v); p != nil {
			got = *p
		}
		if got != muon {
			t.Errorf("cursor %s ⇒ %q, muốn %q", payload, got, muon)
		}
	}
}

// ── Consumer ────────────────────────────────────────────────────────────────

func TestConsumer_KhaiBaoNhuNest(t *testing.T) {
	s := &DongBo{}
	for _, tc := range []struct {
		c                       inbox.Consumer
		ten, queue, ex, rk, dlx string
	}{
		{ConsumerDongBo(s, nil), "search-sync-product", "search.sync.product-view", "product-view.events", "product-view.updated", "product-view.events.dlx"},
		{ConsumerCategoryMoved(s, time.Now), "search-category-moved", "search.sync.category-moved", "search.events", "category.moved", "search.events.dlx"},
	} {
		c := tc.c
		if c.TenNest != tc.ten || c.Queue != tc.queue || c.Exchange != tc.ex || c.RoutingKey != tc.rk || !c.Durable ||
			len(c.QueueArgs) != 1 || c.QueueArgs["x-dead-letter-exchange"] != tc.dlx || c.Handler == nil {
			t.Errorf("%s: %+v", tc.ten, c)
		}
	}
}

// poolDongBo: database thử có schema + seed search-dongbo.sql, pool của
// production.
func poolDongBo(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "search-dongbo.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

var lucThu = time.Date(2026, 11, 14, 3, 4, 5, 678000000, time.UTC)

func xuLy(t *testing.T, pool *pgxpool.Pool, c inbox.Consumer, body, eventID string) inbox.KetQua {
	t.Helper()
	m := inbox.TinNhanDen{Body: []byte(body), MessageID: eventID, Headers: amqp.Table{"x-event-id": eventID}}
	return inbox.XuLy(context.Background(), pool, c, m, pg.HanTxTheoEnv("production"), slog.New(slog.DiscardHandler))
}

type dongOutbox struct{ loai, id, su, payload, luc string }

func outboxCua(t *testing.T, pool *pgxpool.Pool) []dongOutbox {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT aggregate_type, aggregate_id, event_type, payload::text,
		created_at::text FROM platform.outbox_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []dongOutbox
	for rows.Next() {
		var d dongOutbox
		if err := rows.Scan(&d.loai, &d.id, &d.su, &d.payload, &d.luc); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, d)
	}
	return ra
}

func soDaXuLy(t *testing.T, pool *pgxpool.Pool, consumer string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM platform.processed_events WHERE consumer = $1`,
		consumer).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func dongBoDB(t *testing.T, pool *pgxpool.Pool, g *esGhiGia) *DongBo {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	s := NewDongBo(clientES(t, g.srv.URL), productview.NewReader(pool), breaker.New(CauHinhBreakerESBulkIndex(3000), log, nil), log)
	s.ngauNhien = func() float64 { return 0 }
	return s
}

// dongMetric: các dòng mẫu (không HELP/TYPE) của metric ten trong reg, ở
// dạng text như /api/v1/metrics.
func dongMetric(t *testing.T, reg *prometheus.Registry, ten string) []string {
	t.Helper()
	w := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	var ra []string
	for _, d := range strings.Split(w.Body.String(), "\n") {
		if strings.HasPrefix(d, ten+"{") || strings.HasPrefix(d, ten+" ") {
			ra = append(ra, d)
		}
	}
	return ra
}

// search_sync_events_total{event_type,status} như runWithMetrics của Nest:
// upsert/xoá xong ⇒ ok; message trùng (khử trùng, handler không chạy) ⇒ không
// tăng; payload sai (null, productId sai kiểu, id không hợp lệ ⇒ lỗi trong
// upsertProduct) ⇒ error. Dựng consumer lần hai trên cùng registry dùng lại
// collector (không panic).
func TestConsumerDongBo_MetricSuKien(t *testing.T) {
	pool := poolDongBo(t)
	g := moiESGhi(t)
	reg := prometheus.NewRegistry()
	c := ConsumerDongBo(dongBoDB(t, pool, g), reg)
	if d := dongMetric(t, reg, "search_sync_events_total"); len(d) != 0 {
		t.Fatalf("có chuỗi trước lần tăng đầu: %q", d)
	}
	for _, x := range []struct{ body, id string }{
		{`{"productId":"` + tienToDB + `000000600001"}`, "e-1"},
		{`{"productId":"` + tienToDB + `000000600001"}`, "e-1"}, // trùng
		{`{"productId":"` + tienToDB + `000000600099"}`, "e-2"}, // không view ⇒ DELETE
		{`null`, "e-3"},
		{`{"productId":5}`, "e-4"},
		{`{"productId":"abc"}`, "e-5"},
	} {
		xuLy(t, pool, c, x.body, x.id)
	}
	muon := []string{
		`search_sync_events_total{event_type="upsert",status="error"} 3`,
		`search_sync_events_total{event_type="upsert",status="ok"} 2`,
	}
	if d := dongMetric(t, reg, "search_sync_events_total"); !slices.Equal(d, muon) {
		t.Errorf("metric = %q, muốn %q", d, muon)
	}
	c2 := ConsumerDongBo(dongBoDB(t, pool, g), reg)
	xuLy(t, pool, c2, `{"productId":"`+tienToDB+`000000600001"}`, "e-6")
	if d := dongMetric(t, reg, "search_sync_events_total"); len(d) != 2 || d[1] != `search_sync_events_total{event_type="upsert",status="ok"} 3` {
		t.Errorf("consumer dựng lần hai: metric = %q", d)
	}
	var help string
	w := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, d := range strings.Split(w.Body.String(), "\n") {
		if strings.HasPrefix(d, "# HELP search_sync_events_total") || strings.HasPrefix(d, "# TYPE search_sync_events_total") {
			help += d + "\n"
		}
	}
	if help != "# HELP search_sync_events_total Search sync consumer events\n# TYPE search_sync_events_total counter\n" {
		t.Errorf("HELP/TYPE = %q", help)
	}
}

func TestConsumerDongBo_UpsertXoaVaPayloadSai(t *testing.T) {
	pool := poolDongBo(t)
	g := moiESGhi(t)
	c := ConsumerDongBo(dongBoDB(t, pool, g), nil)

	if kq := xuLy(t, pool, c, `{"productId":"`+tienToDB+`000000600001"}`, "e-1"); kq != inbox.Ack {
		t.Fatalf("upsert: %v", kq)
	}
	// Gửi lại cùng event: khử trùng, không gọi ES lần hai.
	if kq := xuLy(t, pool, c, `{"productId":"`+tienToDB+`000000600001"}`, "e-1"); kq != inbox.Ack {
		t.Fatalf("gửi lại: %v", kq)
	}
	if kq := xuLy(t, pool, c, `{"productId":"`+tienToDB+`000000600099"}`, "e-2"); kq != inbox.Ack {
		t.Fatalf("không có view: %v", kq)
	}
	req := g.lay()
	if len(req) != 2 || req[0].method != http.MethodPut || req[0].path != "/products/_doc/"+tienToDB+"000000600001?refresh=false" ||
		req[1].method != http.MethodDelete || req[1].path != "/products/_doc/"+tienToDB+"000000600099" {
		t.Fatalf("request = %+v", req)
	}
	if n := soDaXuLy(t, pool, "search-sync-product"); n != 2 {
		t.Errorf("processed_events = %d, muốn 2", n)
	}
	// Payload sai: Nack trước khi chạm ES, không dòng khử trùng.
	for i, p := range []string{`{}`, `{"productId":null}`, `{"productId":5}`, `{"productId":{"equals":"x"}}`,
		`{"productId":"abc"}`, `null`, `"x"`} {
		if kq := xuLy(t, pool, c, p, "sai-"+string(rune('a'+i))); kq != inbox.Nack {
			t.Errorf("%s: %v, muốn Nack", p, kq)
		}
	}
	if n := len(g.lay()); n != 2 {
		t.Errorf("payload sai vẫn gọi ES: %d request", n)
	}
	if n := soDaXuLy(t, pool, "search-sync-product"); n != 2 {
		t.Errorf("processed_events = %d sau payload sai, muốn 2", n)
	}
}

func TestConsumerCategoryMoved_LoVaOutbox(t *testing.T) {
	pool := poolDongBo(t)
	g := moiESGhi(t)
	c := ConsumerCategoryMoved(dongBoDB(t, pool, g), func() time.Time { return lucThu })

	// Lô đầu còn lô sau ⇒ bulk 200 doc + MỘT dòng outbox category.moved
	// (SearchSync, aggregateId = categoryId, payload {categoryId, cursor}).
	if kq := xuLy(t, pool, c, `{"categoryId":"`+catLon+`","cursor":null}`, "e-1"); kq != inbox.Ack {
		t.Fatalf("lô đầu: %v", kq)
	}
	req := g.lay()
	if len(req) != 1 || req[0].method != http.MethodPost || req[0].path != "/_bulk?refresh=false" {
		t.Fatalf("request = %+v", req)
	}
	dong := strings.Split(strings.TrimSuffix(req[0].than, "\n"), "\n")
	if len(dong) != 400 || dong[0] != `{"index":{"_index":"products","_id":"`+tienToDB+`000000610401"}}` {
		t.Fatalf("bulk: %d dòng, dòng đầu %s", len(dong), dong[0])
	}
	cur := pagination.Encode(tienToDB+"000000610182", time.Date(2026, 2, 1, 1, 31, 0, 637000000, time.UTC))
	ob := outboxCua(t, pool)
	if len(ob) != 1 || ob[0] != (dongOutbox{"SearchSync", catLon, "category.moved",
		`{"cursor": "` + cur + `", "categoryId": "` + catLon + `"}`, "2026-11-14 03:04:05.678"}) {
		t.Fatalf("outbox = %+v\n muốn cursor %s", ob, cur)
	}

	// Lô cuối (cursor của dòng outbox) ⇒ 165 doc, không ghi outbox.
	if kq := xuLy(t, pool, c, `{"categoryId":"`+catLon+`","cursor":"`+cur+`"}`, "e-2"); kq != inbox.Ack {
		t.Fatalf("lô cuối: %v", kq)
	}
	if req := g.lay(); len(req) != 2 || strings.Count(req[1].than, "\n") != 330 {
		t.Fatalf("lô cuối: %d request, %d dòng", len(req), strings.Count(req[len(req)-1].than, "\n"))
	}
	if ob := outboxCua(t, pool); len(ob) != 1 {
		t.Errorf("lô cuối ghi thêm outbox: %+v", ob)
	}
	// Danh mục không có view nào ⇒ không gọi ES.
	if kq := xuLy(t, pool, c, `{"categoryId":"`+catKhongCo+`"}`, "e-3"); kq != inbox.Ack || len(g.lay()) != 2 {
		t.Errorf("danh mục rỗng: %v, %d request", kq, len(g.lay()))
	}
}

// categoryId vắng ⇒ findAllCursor không lọc (NB-111): bulk 200 doc của mọi
// danh mục, rồi outboxEvent.create thiếu aggregateId ⇒ Nack, tx rollback.
// categoryId "" ⇒ cũng không lọc, nhưng aggregateId "" hợp lệ ⇒ Ack + outbox.
func TestConsumerCategoryMoved_CategoryIdFalsy(t *testing.T) {
	pool := poolDongBo(t)
	g := moiESGhi(t)
	c := ConsumerCategoryMoved(dongBoDB(t, pool, g), func() time.Time { return lucThu })
	if kq := xuLy(t, pool, c, `{"cursor":null}`, "e-1"); kq != inbox.Nack {
		t.Fatalf("thiếu categoryId: %v, muốn Nack", kq)
	}
	if req := g.lay(); len(req) != 1 || !strings.HasPrefix(req[0].than, `{"index":{"_index":"products","_id":"`+tienToDB+`000000600001"}}`) {
		t.Fatalf("request = %d", len(req))
	}
	if ob := outboxCua(t, pool); len(ob) != 0 || soDaXuLy(t, pool, "search-category-moved") != 0 {
		t.Fatalf("Nack mà còn ghi: %+v", ob)
	}
	if kq := xuLy(t, pool, c, `{"categoryId":""}`, "e-2"); kq != inbox.Ack {
		t.Fatalf("categoryId rỗng: %v", kq)
	}
	if ob := outboxCua(t, pool); len(ob) != 1 || ob[0].id != "" || !strings.Contains(ob[0].payload, `"categoryId": ""`) {
		t.Errorf("outbox = %+v", ob)
	}
	// Truthy không phải chuỗi, chuỗi hỏng ⇒ Nack, không gọi ES.
	for i, p := range []string{`{"categoryId":5}`, `{"categoryId":true}`, `{"categoryId":{"equals":"x"}}`, `{"categoryId":"abc"}`, `null`} {
		if kq := xuLy(t, pool, c, p, "sai-"+string(rune('a'+i))); kq != inbox.Nack {
			t.Errorf("%s: %v, muốn Nack", p, kq)
		}
	}
	if n := len(g.lay()); n != 2 {
		t.Errorf("payload sai vẫn gọi ES: %d request", n)
	}
}

// ES lỗi ⇒ Nack, không outbox, không dòng khử trùng (Nest: lỗi bulk thoát
// handler).
func TestConsumerCategoryMoved_ESLoi_Nack(t *testing.T) {
	pool := poolDongBo(t)
	g := moiESGhi(t, 500, `{"error":{"type":"cluster_block_exception"}}`)
	c := ConsumerCategoryMoved(dongBoDB(t, pool, g), func() time.Time { return lucThu })
	if kq := xuLy(t, pool, c, `{"categoryId":"`+catNho+`"}`, "e-1"); kq != inbox.Nack {
		t.Fatalf("%v, muốn Nack", kq)
	}
	if n := len(g.lay()); n != 3 {
		t.Errorf("%d request, muốn 3 (RetryService)", n)
	}
	if soDaXuLy(t, pool, "search-category-moved") != 0 || len(outboxCua(t, pool)) != 0 {
		t.Error("Nack mà còn ghi")
	}
}

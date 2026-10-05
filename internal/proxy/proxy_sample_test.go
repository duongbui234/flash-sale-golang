package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Test của trường sample (spec §12.B) trên đường đi của proxy. Rule shadow khai
// sample s thì với mỗi request GET/HEAD proxy rút một số u ∈ [0, 1) và chỉ
// mirror khi u < s. Quyết định có TRƯỚC khi đọc body, gỡ header điều kiện hay
// sinh correlation id. Request không được chọn đi y như mode nest, Go không
// thấy gì, và differ ghi một dòng skip_sample.

// routesSample là bảng có rule "GET /api/v1/products" ở mode cho trước, kèm
// dòng sample (rỗng là không khai), rồi "*".
func routesSample(mode Mode, dongSample string) string {
	return fmt.Sprintf("- match: \"GET /api/v1/products\"\n  mode: %s\n%s- match: \"*\"\n  mode: nest\n", mode, dongSample)
}

// nguonCoDinh là nguồn ngẫu nhiên luôn trả v; *rut đếm số lần proxy rút số.
func nguonCoDinh(v float64, rut *int) func() float64 {
	return func() float64 {
		*rut++
		return v
	}
}

// etagNestGia là upstream Nest giả. Request mang If-None-Match trùng ETag thì
// nó trả 304 như Express (req.fresh), không thì 200 kèm ETag. Mọi request nó
// nhận (kể cả body) được chép vào seen.
func etagNestGia(seen chan<- *http.Request) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := r.Clone(r.Context())
		c.Body = io.NopCloser(bytes.NewReader(b))
		seen <- c
		w.Header().Set("ETag", `W/"5a-abc"`)
		if r.Header.Get("If-None-Match") == `W/"5a-abc"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"a":1}`))
	})
}

// ketQuaSample là những gì một request để lại khi đi qua proxy.
type ketQuaSample struct {
	nestNhan *http.Request              // request Nest nhận
	client   *httptest.ResponseRecorder // response client nhận
	goNhan   int                        // số request Go nhận (bản mirror)
	calls    []diffCall                 // các lời gọi Differ
	rut      int                        // số lần proxy rút số ngẫu nhiên
}

// quaSample đẩy req qua proxy dựng từ routes, nguồn ngẫu nhiên luôn trả u,
// Nest là etagNestGia, differ giả; chờ mirror xong bằng Shutdown rồi trả kết
// quả.
func quaSample(t *testing.T, routes string, u float64, req *http.Request) ketQuaSample {
	t.Helper()
	seen := make(chan *http.Request, 4)
	nest := httptest.NewServer(etagNestGia(seen))
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream(`{"a":1}`)
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)
	d := newFakeDiffer()
	p, err := New(tableWithMode(t, routes), nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var kq ketQuaSample
	p.ngauNhien = nguonCoDinh(u, &kq.rut)
	kq.client = httptest.NewRecorder()
	p.ServeHTTP(kq.client, req)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.Shutdown(ctx)
	select {
	case kq.nestNhan = <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("Nest không nhận được request trong 2s")
	}
	kq.goNhan = goUp.hitCount()
	for {
		select {
		case c := <-d.calls:
			kq.calls = append(kq.calls, c)
			continue
		default:
		}
		break
	}
	return kq
}

// yeuCauCoDieuKien là GET listing có body, hai header điều kiện, dấu mirror do
// client tự đặt và XFF; không có X-Correlation-ID.
func yeuCauCoDieuKien() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products?limit=5", strings.NewReader("ping"))
	req.Header.Set("If-None-Match", `W/"5a-abc"`)
	req.Header.Set("If-Modified-Since", "Sat, 19 Sep 2026 03:04:05 GMT")
	req.Header.Set(MirrorHeader, "client-tu-dat")
	req.Header["X-Forwarded-For"] = []string{"203.0.113.7"}
	return req
}

// TestProxy_Sample_KhongDuocChon_DiNhuModeNest: request mà sample không chọn
// phải tới Nest đúng như ở mode nest: cùng URI, cùng từng header (vẫn có
// If-None-Match, If-Modified-Since; không có correlation id do proxy sinh,
// không có dấu mirror), cùng body. Client nhận đúng response của Nest như ở
// mode nest, ở đây là 304 (trình duyệt vẫn được 304, không mất ETag như nhánh
// mirror, ID-007). Go không nhận gì. Proxy rút đúng một số, và differ nhận
// đúng một lời gọi BoQuaSample với rule đã khớp (kể cả Sample) và request gốc.
func TestProxy_Sample_KhongDuocChon_DiNhuModeNest(t *testing.T) {
	nest := quaSample(t, routesSample(ModeNest, ""), 0, yeuCauCoDieuKien())
	kq := quaSample(t, routesSample(ModeShadow, "  sample: 0.25\n"), 0.25, yeuCauCoDieuKien())

	if got, muon := kq.nestNhan.URL.RequestURI(), nest.nestNhan.URL.RequestURI(); got != muon {
		t.Errorf("Nest nhận URI %q, ở mode nest là %q", got, muon)
	}
	if !reflect.DeepEqual(kq.nestNhan.Header, nest.nestNhan.Header) {
		t.Errorf("Nest nhận header\n %v\nở mode nest là\n %v", kq.nestNhan.Header, nest.nestNhan.Header)
	}
	for h, v := range map[string]string{"If-None-Match": `W/"5a-abc"`, "If-Modified-Since": "Sat, 19 Sep 2026 03:04:05 GMT"} {
		if got := kq.nestNhan.Header.Get(h); got != v {
			t.Errorf("Nest nhận %s = %q, muốn %q (request không được chọn giữ header điều kiện)", h, got, v)
		}
	}
	for _, h := range []string{correlationHeader, MirrorHeader} {
		if got, co := kq.nestNhan.Header[http.CanonicalHeaderKey(h)]; co {
			t.Errorf("Nest nhận %s = %q, muốn không có", h, got)
		}
	}
	if b, _ := io.ReadAll(kq.nestNhan.Body); string(b) != "ping" {
		t.Errorf("Nest nhận body %q, muốn ping", b)
	}
	if kq.client.Code != http.StatusNotModified || kq.client.Code != nest.client.Code ||
		kq.client.Header().Get("ETag") != nest.client.Header().Get("ETag") {
		t.Errorf("client nhận %d ETag %q, ở mode nest là %d ETag %q (muốn 304)", kq.client.Code,
			kq.client.Header().Get("ETag"), nest.client.Code, nest.client.Header().Get("ETag"))
	}
	if kq.goNhan != 0 {
		t.Errorf("Go nhận %d request, muốn 0 (request không được chọn thì không mirror)", kq.goNhan)
	}
	if kq.rut != 1 {
		t.Errorf("proxy rút số %d lần, muốn 1", kq.rut)
	}
	if len(kq.calls) != 1 || !kq.calls[0].boQuaSample {
		t.Fatalf("differ nhận %+v, muốn đúng một lời gọi BoQuaSample", kq.calls)
	}
	c := kq.calls[0]
	if c.rule.Match != "GET /api/v1/products" || c.rule.Mode != ModeShadow || c.rule.Sample != 0.25 {
		t.Errorf("BoQuaSample nhận rule %+v, muốn rule shadow đã khớp với Sample 0.25", c.rule)
	}
	if got := c.req.URL.RequestURI(); got != "/api/v1/products?limit=5" || c.req.Header.Get("If-None-Match") == "" {
		t.Errorf("BoQuaSample nhận request %q (If-None-Match %q), muốn request gốc", got, c.req.Header.Get("If-None-Match"))
	}
}

// TestProxy_Sample_ChonKhiNhoHonSample: bảng quyết định. Rule không khai
// sample, hay khai 1, thì mọi request được mirror và proxy KHÔNG rút số. Khai s
// < 1 thì rút đúng một số u cho mỗi request và mirror khi u < s (u = s thì
// không). Request được chọn đi nhánh shadow như cũ: Nest không nhận header
// điều kiện, client nhận 200, Go nhận bản mirror, differ nhận Compare. Request
// không được chọn: Nest nhận header điều kiện, client nhận 304, Go không nhận
// gì, differ nhận BoQuaSample.
func TestProxy_Sample_ChonKhiNhoHonSample(t *testing.T) {
	for _, tc := range []struct {
		ten, dongSample string
		u               float64
		mirror          bool
		rut             int
	}{
		{"không khai sample", "", 0.99, true, 0},
		{"sample 1", "  sample: 1\n", 0.99, true, 0},
		{"u = 0", "  sample: 0.25\n", 0, true, 1},
		{"u ngay dưới s", "  sample: 0.25\n", math.Nextafter(0.25, 0), true, 1},
		{"u = s", "  sample: 0.25\n", 0.25, false, 1},
		{"u lớn hơn s", "  sample: 0.25\n", 0.9, false, 1},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			kq := quaSample(t, routesSample(ModeShadow, tc.dongSample), tc.u, yeuCauCoDieuKien())
			if kq.rut != tc.rut {
				t.Errorf("proxy rút số %d lần, muốn %d", kq.rut, tc.rut)
			}
			coDieuKien := kq.nestNhan.Header.Get("If-None-Match") != ""
			if len(kq.calls) != 1 {
				t.Fatalf("differ nhận %d lời gọi, muốn 1: %+v", len(kq.calls), kq.calls)
			}
			if tc.mirror {
				if kq.goNhan != 1 || coDieuKien || kq.client.Code != http.StatusOK || kq.calls[0].boQuaSample {
					t.Errorf("muốn mirror: Go nhận %d (muốn 1), Nest có If-None-Match %v (muốn không), client %d (muốn 200), BoQuaSample %v (muốn Compare)",
						kq.goNhan, coDieuKien, kq.client.Code, kq.calls[0].boQuaSample)
				}
				return
			}
			if kq.goNhan != 0 || !coDieuKien || kq.client.Code != http.StatusNotModified || !kq.calls[0].boQuaSample {
				t.Errorf("muốn không mirror: Go nhận %d (muốn 0), Nest có If-None-Match %v (muốn có), client %d (muốn 304), BoQuaSample %v (muốn có)",
					kq.goNhan, coDieuKien, kq.client.Code, kq.calls[0].boQuaSample)
			}
		})
	}
}

// thanDemDoc là body request ghi lại đã bị đọc hay chưa.
type thanDemDoc struct {
	r     io.Reader
	daDoc bool
}

func (b *thanDemDoc) Read(p []byte) (int, error) {
	b.daDoc = true
	return b.r.Read(p)
}

func (b *thanDemDoc) Close() error { return nil }

// TestProxy_Sample_QuyetDinhTruocKhiDocBody: proxy rút số TRƯỚC khi đọc body
// (spec §12.B), ở cả hai nhánh. Request không được chọn thì body tới Nest
// nguyên vẹn qua reverse proxy, như mode nest; request được chọn thì Nest và
// Go cùng nhận body đã đọc.
func TestProxy_Sample_QuyetDinhTruocKhiDocBody(t *testing.T) {
	for _, u := range []float64{0.1, 0.9} {
		t.Run(fmt.Sprint("u=", u), func(t *testing.T) {
			seen := make(chan *http.Request, 4)
			nest := httptest.NewServer(etagNestGia(seen))
			t.Cleanup(nest.Close)
			goUp := newRecordingUpstream(`{"a":1}`)
			goSrv := httptest.NewServer(goUp.handler())
			t.Cleanup(goSrv.Close)
			p, err := New(tableWithMode(t, routesSample(ModeShadow, "  sample: 0.5\n")), nest.URL, goSrv.URL,
				testMirrorSecret, newFakeDiffer(), silentLogger())
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			than := &thanDemDoc{r: strings.NewReader("ping")}
			rut, docTruocKhiRut := 0, false
			p.ngauNhien = func() float64 {
				rut++
				docTruocKhiRut = than.daDoc
				return u
			}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.Body, req.ContentLength = than, 4
			p.ServeHTTP(httptest.NewRecorder(), req)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p.Shutdown(ctx)

			if rut != 1 || docTruocKhiRut {
				t.Errorf("rút số %d lần, body đã bị đọc lúc rút = %v; muốn rút 1 lần khi body CHƯA bị đọc", rut, docTruocKhiRut)
			}
			select {
			case r := <-seen:
				if b, _ := io.ReadAll(r.Body); string(b) != "ping" {
					t.Errorf("Nest nhận body %q, muốn ping", b)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Nest không nhận được request trong 2s")
			}
		})
	}
}

// TestProxy_Sample_MutationKhongRutSo: chốt GET/HEAD đứng TRƯỚC sample. Một
// POST mang rule shadow (có sample) đi thẳng Nest: proxy không rút số, differ
// không ghi dòng nào (kể cả skip_sample), Go không nhận gì. Rule như vậy bị
// parseRules từ chối (spec SP2 A46) nên bảng dựng bằng tableShadowLau.
func TestProxy_Sample_MutationKhongRutSo(t *testing.T) {
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)
	d := newFakeDiffer()
	p, err := New(tableShadowLau(t, `- match: "POST /api/v1/checkout"
  mode: go
  sample: 0.5
- match: "*"
  mode: nest
`, "POST /api/v1/checkout"), nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rut := 0
	p.ngauNhien = nguonCoDinh(0.1, &rut)
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/checkout", strings.NewReader(`{"orderId":"x"}`)))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.Shutdown(ctx)

	if rut != 0 || len(d.calls) != 0 || goUp.hitCount() != 0 || nestUp.hitCount() != 1 {
		t.Errorf("POST: rút số %d lần, differ %d lời gọi, Go %d, Nest %d; muốn 0, 0, 0, 1",
			rut, len(d.calls), goUp.hitCount(), nestUp.hitCount())
	}
}

// TestNew_NguonNgauNhienMacDinh: New đặt sẵn nguồn ngẫu nhiên thật, trả số
// trong [0, 1) và không phải hằng.
func TestNew_NguonNgauNhienMacDinh(t *testing.T) {
	p, err := New(tableWithMode(t, routesSample(ModeShadow, "  sample: 0.5\n")), "http://nest.invalid",
		"http://go.invalid", testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if p.ngauNhien == nil {
		t.Fatal("New không đặt nguồn ngẫu nhiên")
	}
	khac := map[float64]bool{}
	for range 1000 {
		u := p.ngauNhien()
		if !(u >= 0 && u < 1) {
			t.Fatalf("nguồn ngẫu nhiên trả %v, muốn trong [0, 1)", u)
		}
		khac[u] = true
	}
	if len(khac) < 2 {
		t.Errorf("1000 lần rút chỉ ra %d giá trị khác nhau", len(khac))
	}
}

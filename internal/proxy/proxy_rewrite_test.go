package proxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// upstreamNhan là request một upstream đã nhận, kèm tên để báo lỗi: "nest",
// "go", hoặc "mirror" (bản sao Go nhận ở mode shadow).
type upstreamNhan struct {
	ten string
	req *http.Request
}

// cacMode là ba mode mà mọi luật P1 phải đúng: Nest và Go đều nhận request
// qua reverse proxy của proxy, bản mirror cũng vậy (spec §5 P1: "Áp dụng
// cho cả hai reverse proxy").
var cacMode = []Mode{ModeNest, ModeGo, ModeShadow}

// quaProxy dựng proxy với một rule "GET /api/v1/products" ở mode cho trước,
// gửi req qua đó và trả về các request upstream thật sự nhận được:
//   - mode nest: request của Nest;
//   - mode go: request của Go;
//   - mode shadow: request của Nest VÀ bản mirror của Go.
func quaProxy(t *testing.T, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	return quaProxyRule(t, "GET /api/v1/products", mode, req)
}

// quaProxyRule như quaProxy, với mẫu rule cho trước thay cho
// "GET /api/v1/products". req phải khớp rule đó.
func quaProxyRule(t *testing.T, match string, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)

	tbl := tableWithMode(t, fmt.Sprintf(`- match: %q
  mode: %s
- match: "*"
  mode: nest
`, match, mode))
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.ServeHTTP(httptest.NewRecorder(), req)

	var out []upstreamNhan
	cho := func(ten string, u *recordingUpstream) {
		t.Helper()
		select {
		case r := <-u.seen:
			out = append(out, upstreamNhan{ten: ten, req: r})
		case <-time.After(2 * time.Second):
			t.Fatalf("%s không nhận được request trong 2s", ten)
		}
	}
	switch mode {
	case ModeNest:
		cho("nest", nestUp)
	case ModeGo:
		cho("go", goUp)
	case ModeShadow:
		cho("nest", nestUp)
		cho("mirror", goUp)
	}
	return out
}

// TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte: proxy đứng sau ingress và
// phải TRONG SUỐT với X-Forwarded-For (S8, spec §5 P1). Go lấy IP client là
// phần tử phải nhất của XFF; nếu proxy nối IP của ingress vào cuối (hành vi
// mặc định của Director), mọi người dùng sau cùng một ingress sẽ chung một
// bucket rate limit. Kể cả khi request vào có NHIỀU dòng XFF, upstream phải
// nhận đúng các dòng đó, đúng thứ tự, không gộp, không nối thêm.
func TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte(t *testing.T) {
	want := []string{"203.0.113.7, 10.0.0.1", "198.51.100.9"}
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.Header["X-Forwarded-For"] = append([]string(nil), want...)
			for _, u := range quaProxy(t, mode, req) {
				if got := u.req.Header["X-Forwarded-For"]; !reflect.DeepEqual(got, want) {
					t.Errorf("%s nhận X-Forwarded-For = %q, muốn %q", u.ten, got, want)
				}
			}
		})
	}
}

// TestProxy_KhongCoXFF_UpstreamKhongCoXFF: request vào không có XFF thì
// upstream cũng không có. Director mặc định sẽ tự thêm IP của kết nối vào
// proxy (ở đây là 192.0.2.1 của httptest), tức là Go sẽ thấy IP của proxy
// thay vì "không biết".
func TestProxy_KhongCoXFF_UpstreamKhongCoXFF(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				if got, co := u.req.Header["X-Forwarded-For"]; co {
					t.Errorf("%s nhận X-Forwarded-For = %q, muốn không có header này", u.ten, got)
				}
			}
		})
	}
}

// TestProxy_HostGiuNguyen: SetURL đổi Host sang host của target; proxy phải
// đặt lại Host gốc như NewSingleHostReverseProxy vẫn làm, vì upstream có
// thể dựa vào Host (URL tuyệt đối, cookie domain).
func TestProxy_HostGiuNguyen(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.Host = "shop.example.vn"
			for _, u := range quaProxy(t, mode, req) {
				if u.req.Host != "shop.example.vn" {
					t.Errorf("%s nhận Host = %q, muốn shop.example.vn", u.ten, u.req.Host)
				}
			}
		})
	}
}

// TestProxy_QueryKhongParseDuoc_ToiNguyenVan: trước khi gọi Rewrite,
// ReverseProxy xoá các tham số query Go không parse được (vd chứa ";").
// Express parse được chuỗi đó theo cách của nó, nên proxy phải chuyển
// nguyên văn chuỗi query cho upstream.
func TestProxy_QueryKhongParseDuoc_ToiNguyenVan(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products?a=1;b=2", nil)
			for _, u := range quaProxy(t, mode, req) {
				if u.req.URL.RawQuery != "a=1;b=2" {
					t.Errorf("%s nhận query = %q, muốn a=1;b=2", u.ten, u.req.URL.RawQuery)
				}
			}
		})
	}
}

// TestProxy_ForwardedProtoHost_GiuNguyen: Rewrite xoá cả Forwarded,
// X-Forwarded-Host và X-Forwarded-Proto. -Proto quyết định cookie `secure`
// ở luồng login (vẫn đi Nest), nên cả ba phải tới upstream nguyên văn.
func TestProxy_ForwardedProtoHost_GiuNguyen(t *testing.T) {
	want := map[string][]string{
		"Forwarded":         {"for=203.0.113.7;proto=https"},
		"X-Forwarded-Host":  {"shop.example.vn"},
		"X-Forwarded-Proto": {"https"},
	}
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for h, v := range want {
				req.Header[h] = append([]string(nil), v...)
			}
			for _, u := range quaProxy(t, mode, req) {
				for h, v := range want {
					if got := u.req.Header[h]; !reflect.DeepEqual(got, v) {
						t.Errorf("%s nhận %s = %q, muốn %q", u.ten, h, got, v)
					}
				}
			}
		})
	}
}

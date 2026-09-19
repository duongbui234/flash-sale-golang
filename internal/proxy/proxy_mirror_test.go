package proxy

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// testMirrorSecret là bí mật dấu mirror cho test (≥ MinMirrorSecretLen byte).
const testMirrorSecret = "bi-mat-mirror-cho-test-0123456789abcdef"

// TestNew_BiMatMirrorNgan_BaoLoi: proxy không được dựng khi bí mật dấu
// mirror thiếu hoặc ngắn hơn MinMirrorSecretLen (spec §4.2 mục 4). Nếu
// proxy vẫn mirror với bí mật rỗng, Go (cũng bắt buộc có bí mật) sẽ không
// nhận ra bản mirror và âm thầm chạy mọi tác dụng phụ lần thứ hai.
func TestNew_BiMatMirrorNgan_BaoLoi(t *testing.T) {
	tbl := tableWithMode(t, `- match: "*"
  mode: nest
`)
	for _, secret := range []string{"", strings.Repeat("k", MinMirrorSecretLen-1)} {
		_, err := New(tbl, "http://nest.invalid", "http://go.invalid", secret, nil, silentLogger())
		if err == nil {
			t.Errorf("New với bí mật %d byte: err = nil, muốn lỗi", len(secret))
			continue
		}
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Errorf("thông báo lỗi lộ giá trị bí mật: %v", err)
		}
	}
	if _, err := New(tbl, "http://nest.invalid", "http://go.invalid",
		strings.Repeat("k", MinMirrorSecretLen), nil, silentLogger()); err != nil {
		t.Errorf("New với bí mật đúng %d byte: %v, muốn nil", MinMirrorSecretLen, err)
	}
}

// TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode (P2): client gửi
// X-Shadow-Mirror, kể cả khi đoán trúng bí mật, thì header đó không tới
// upstream nào ở cả ba mode. Chỉ bản mirror mang header, và giá trị là bí
// mật của proxy, không phải giá trị client gửi.
func TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode(t *testing.T) {
	for _, ca := range []struct{ ten, clientVal string }{
		{"gia-tri-la", "client-tu-dat"},
		{"doan-trung-bi-mat", testMirrorSecret},
	} {
		for _, mode := range cacMode {
			t.Run(ca.ten+"/"+string(mode), func(t *testing.T) {
				clientVal := ca.clientVal
				req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
				req.Header.Set(MirrorHeader, clientVal)
				for _, u := range quaProxy(t, mode, req) {
					got := u.req.Header[MirrorHeader]
					if u.ten == "mirror" {
						if !reflect.DeepEqual(got, []string{testMirrorSecret}) {
							t.Errorf("mirror nhận %s = %q, muốn đúng một giá trị là bí mật của proxy", MirrorHeader, got)
						}
						continue
					}
					if got != nil {
						t.Errorf("%s nhận %s = %q (client gửi %q), muốn không có header này",
							u.ten, MirrorHeader, got, clientVal)
					}
				}
			})
		}
	}
}

// TestProxy_ChiBanMirrorMangBiMat (P2): client không gửi dấu mirror. Chỉ bản
// mirror ở mode shadow mang bí mật. Nest (mọi mode) và Go ở mode go KHÔNG
// được mang: traffic thật ở mode go mà mang dấu thì Go sẽ bỏ rate limit cho
// người dùng thật.
func TestProxy_ChiBanMirrorMangBiMat(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				got := u.req.Header[MirrorHeader]
				switch {
				case u.ten == "mirror" && !reflect.DeepEqual(got, []string{testMirrorSecret}):
					t.Errorf("mirror nhận %s = %q, muốn đúng bí mật", MirrorHeader, got)
				case u.ten != "mirror" && got != nil:
					t.Errorf("%s nhận %s = %q, muốn không có header này", u.ten, MirrorHeader, got)
				}
			}
		})
	}
}

var reqUUID = regexp.MustCompile(`^req-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// TestProxy_Shadow_SinhCorrelationDungChung (P3): request chưa có
// X-Correlation-ID thì proxy sinh "req-<uuid>" (cùng định dạng hai backend
// đang sinh) TRƯỚC khi clone, nên Nest và bản mirror nhận CÙNG một id. Nhờ
// vậy dòng kết quả của differ nối được với log của cả hai phía.
func TestProxy_Shadow_SinhCorrelationDungChung(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	seen := quaProxy(t, ModeShadow, req)
	nestID := seen[0].req.Header.Get(correlationHeader)
	mirrorID := seen[1].req.Header.Get(correlationHeader)
	if !reqUUID.MatchString(nestID) {
		t.Errorf("nest nhận %s = %q, muốn dạng req-<uuid>", correlationHeader, nestID)
	}
	if mirrorID != nestID {
		t.Errorf("mirror nhận %s = %q, nest nhận %q: muốn cùng một id", correlationHeader, mirrorID, nestID)
	}
}

// TestProxy_Shadow_GiuCorrelationCuaClient (P3): request đã có id thì cả hai
// bản đều nhận nguyên id đó, proxy không sinh id mới.
func TestProxy_Shadow_GiuCorrelationCuaClient(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	req.Header.Set(correlationHeader, "client-abc-123")
	for _, u := range quaProxy(t, ModeShadow, req) {
		if got := u.req.Header.Get(correlationHeader); got != "client-abc-123" {
			t.Errorf("%s nhận %s = %q, muốn client-abc-123", u.ten, correlationHeader, got)
		}
	}
}

// TestProxy_NestVaGo_KhongSinhCorrelation (P3): ngoài mode shadow proxy
// không đụng tới X-Correlation-ID; backend tự sinh như trước khi có proxy.
func TestProxy_NestVaGo_KhongSinhCorrelation(t *testing.T) {
	for _, mode := range []Mode{ModeNest, ModeGo} {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				if got, co := u.req.Header[http.CanonicalHeaderKey(correlationHeader)]; co {
					t.Errorf("%s nhận %s = %q, muốn không có (proxy chỉ sinh ở mode shadow)",
						u.ten, correlationHeader, got)
				}
			}
		})
	}
}

// dieuKien là hai header quyết định req.fresh của Express (spec §5 P4).
var dieuKien = map[string]string{
	"If-None-Match":     `W/"5a-abc"`,
	"If-Modified-Since": "Sat, 19 Sep 2026 03:04:05 GMT",
}

// TestProxy_Shadow_GoHeaderDieuKien (P4): ở mode shadow cả Nest lẫn bản
// mirror đều KHÔNG nhận If-None-Match / If-Modified-Since. Nest mà trả 304
// thì không còn thân để so với Go (Go không phát ETag, S5).
func TestProxy_Shadow_GoHeaderDieuKien(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	for h, v := range dieuKien {
		req.Header.Set(h, v)
	}
	for _, u := range quaProxy(t, ModeShadow, req) {
		for h := range dieuKien {
			if got, co := u.req.Header[h]; co {
				t.Errorf("%s nhận %s = %q, muốn bị gỡ ở mode shadow", u.ten, h, got)
			}
		}
	}
}

// TestProxy_NestVaGo_GiuHeaderDieuKien (P4): ngoài mode shadow proxy giữ
// nguyên header điều kiện; trình duyệt vẫn được 304 như trước.
func TestProxy_NestVaGo_GiuHeaderDieuKien(t *testing.T) {
	for _, mode := range []Mode{ModeNest, ModeGo} {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for h, v := range dieuKien {
				req.Header.Set(h, v)
			}
			for _, u := range quaProxy(t, mode, req) {
				for h, v := range dieuKien {
					if got := u.req.Header.Get(h); got != v {
						t.Errorf("%s nhận %s = %q, muốn %q", u.ten, h, got, v)
					}
				}
			}
		})
	}
}

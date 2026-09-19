package mirror

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// biMat dài đúng 32 byte — chỉ dùng trong test, không phải bí mật thật.
const biMat = "0123456789abcdef0123456789abcdef"

// quaMiddleware gửi req qua Middleware(secret) và trả về điều handler phía
// trong thấy: cờ mirror, và header X-Shadow-Mirror còn sót hay không.
func quaMiddleware(t *testing.T, secret string, req *http.Request) (co bool, conHeader bool) {
	t.Helper()
	goi := false
	h := Middleware(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goi = true
		co = Is(r.Context())
		_, conHeader = r.Header[http.CanonicalHeaderKey(Header)]
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !goi {
		t.Fatal("Middleware không gọi handler phía trong — mirror không bao giờ được chặn request")
	}
	return co, conHeader
}

// Spec SP1 §4.2 ý 5: khớp bí mật ⇒ đặt cờ; header luôn bị xoá trước khi đi
// tiếp vào trong (không tầng nào phía trong đọc hay log được giá trị).
func TestMiddleware_KhopBiMat_DatCoVaXoaHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	req.Header.Set(Header, biMat)

	co, conHeader := quaMiddleware(t, biMat, req)
	if !co {
		t.Error("header khớp bí mật nhưng mirror.Is = false")
	}
	if conHeader {
		t.Error("header X-Shadow-Mirror còn tới handler phía trong — phải bị xoá")
	}
}

// Có header nhưng sai giá trị (kể cả là tiền tố của bí mật): request thường,
// và header vẫn bị xoá. Đây là lý do cần bí mật: gọi thẳng Go với một header
// tự đặt không được né rate limit.
func TestMiddleware_SaiBiMat_KhongDatCoVanXoaHeader(t *testing.T) {
	for name, v := range map[string]string{
		"giá trị bất kỳ":             "1",
		"tiền tố 31 byte của bí mật": biMat[:len(biMat)-1],
		"bí mật thêm 1 byte":         biMat + "x",
		"rỗng":                       "",
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(Header, v)

			co, conHeader := quaMiddleware(t, biMat, req)
			if co {
				t.Errorf("header %q KHÔNG khớp bí mật nhưng mirror.Is = true", v)
			}
			if conHeader {
				t.Error("header sai vẫn phải bị xoá trước khi đi vào trong")
			}
		})
	}
}

// Header lặp nhiều dòng không bao giờ đến từ proxy (proxy xoá mọi dòng client
// gửi rồi mới gắn ĐÚNG MỘT dòng) ⇒ coi là request thường, kể cả khi một dòng
// khớp. Mọi dòng đều bị xoá.
func TestMiddleware_HeaderNhieuDong_KhongDatCoXoaHet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(Header, biMat)
	req.Header.Add(Header, biMat)

	co, conHeader := quaMiddleware(t, biMat, req)
	if co {
		t.Error("hai dòng X-Shadow-Mirror nhưng mirror.Is = true")
	}
	if conHeader {
		t.Error("còn sót dòng X-Shadow-Mirror tới handler phía trong")
	}
}

func TestMiddleware_KhongCoHeader_KhongDatCo(t *testing.T) {
	co, _ := quaMiddleware(t, biMat, httptest.NewRequest(http.MethodGet, "/", nil))
	if co {
		t.Error("không có header nhưng mirror.Is = true")
	}
}

// Secret rỗng (chỉ xảy ra khi test dựng config tay, config.Load không cho
// boot) ⇒ KHÔNG BAO GIỜ đặt cờ. Ca nguy hiểm: subtle.ConstantTimeCompare của
// hai chuỗi rỗng trả 1, nên header rỗng sẽ "khớp" secret rỗng nếu không chặn
// riêng.
func TestMiddleware_SecretRong_KhongBaoGioDatCo(t *testing.T) {
	for name, v := range map[string]string{"header rỗng": "", "header bất kỳ": "x"} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(Header, v)

			co, conHeader := quaMiddleware(t, "", req)
			if co {
				t.Errorf("secret rỗng, header %q: mirror.Is = true", v)
			}
			if conHeader {
				t.Error("secret rỗng vẫn phải xoá header")
			}
		})
	}
}

func TestWithIs(t *testing.T) {
	if Is(context.Background()) {
		t.Error("context trống: Is = true")
	}
	if !Is(With(context.Background())) {
		t.Error("Is(With(ctx)) = false")
	}
}

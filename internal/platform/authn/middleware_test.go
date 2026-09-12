package authn

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Test HTTP-level của Verifier.CSRF() — thuần, không cần Redis (CSRF() không
// đụng tới v.secret/v.rdb) nên dùng &Verifier{} giá trị zero là đủ.
func TestCSRF_Middleware(t *testing.T) {
	v := &Verifier{}
	okCalled := false
	h := v.CSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	run := func(method string, cookie, header *string) *httptest.ResponseRecorder {
		okCalled = false
		r := httptest.NewRequest(method, "/x", nil)
		if cookie != nil {
			r.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: *cookie})
		}
		if header != nil {
			r.Header.Set(CSRFHeaderName, *header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	str := func(s string) *string { return &s }

	t.Run("GET bỏ qua CSRF dù không có cookie/header", func(t *testing.T) {
		rec := run(http.MethodGet, nil, nil)
		if rec.Code != http.StatusOK || !okCalled {
			t.Fatalf("GET phải qua được, status=%d okCalled=%v", rec.Code, okCalled)
		}
	})

	t.Run("POST cookie khớp header thì qua", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok"), str("tok"))
		if rec.Code != http.StatusOK || !okCalled {
			t.Fatalf("POST cookie=header phải qua được, status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST cookie lệch header thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok1"), str("tok2"))
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST cookie!=header phải 403 và KHÔNG gọi handler, status=%d okCalled=%v", rec.Code, okCalled)
		}
	})

	t.Run("POST thiếu cookie thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, nil, str("tok"))
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST thiếu cookie phải 403, status=%d", rec.Code)
		}
	})

	t.Run("POST thiếu header thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok"), nil)
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST thiếu header phải 403, status=%d", rec.Code)
		}
	})
}

// Test HTTP-level của Verifier.Middleware() cho phần KHÔNG cần Redis: thiếu
// token và token rác đều phải bị chặn ở bước parse, chưa bao giờ chạm rdb
// (rdb nil ở đây — nếu code chạm vào nó trước khi trả lỗi, test này panic
// thay vì assert 401, tự nó đã là một dạng bằng chứng thứ tự: parse trước,
// session sau).
func TestMiddleware_TuChoiTruocKhiChamRedis(t *testing.T) {
	v := &Verifier{secret: testSecret} // rdb cố ý để nil
	okCalled := false
	h := v.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("thiếu Authorization header -> 401, không chạm handler", func(t *testing.T) {
		okCalled = false
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized || okCalled {
			t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
		}
	})

	t.Run("token rác -> 401, không panic vì rdb nil", func(t *testing.T) {
		okCalled = false
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Authorization", "Bearer not-a-jwt")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized || okCalled {
			t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
		}
	})

	t.Run("refresh token hợp lệ chữ ký -> 401, không panic vì rdb nil", func(t *testing.T) {
		okCalled = false
		c := validClaims()
		c.TokenType = "refresh"
		raw := sign(t, c)
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized || okCalled {
			t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
		}
	})
}

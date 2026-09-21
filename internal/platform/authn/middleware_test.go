package authn

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// bodyMsg đọc field "msg" của envelope httpx từ response recorder — dùng để
// khoá lại (R-34) các chuỗi thông báo PHẢI khớp nguyên văn NestJS, không chỉ
// khớp status code.
func bodyMsg(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("parse envelope lỗi: %v; body=%s", err, rec.Body.String())
	}
	return env.Msg
}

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
		// R-34: message này user-visible (FE render qua toast.error cho mọi lỗi
		// không phải 401 — interceptors.ts) nên PHẢI khớp nguyên văn csrf.guard.ts:29.
		if want := "CSRF token invalid or missing"; bodyMsg(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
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
		// R-34: khớp nguyên văn jwt-auth.guard.ts:42 (dù interceptors.ts nuốt msg
		// này im lặng trên 401 — vẫn phải đúng, không có gì đảm bảo mọi caller
		// tương lai đều đi qua interceptor đó). Chuỗi ĐỌC TỪ GOLDEN
		// (cart-401-no-token: GET /api/v1/cart/items không token), không gõ tay.
		if want := goldenMsg(t, "cart-401-no-token"); bodyMsg(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
		}
	})

	// Nest tách header bằng split(' ') (jwt-auth.guard.ts:85): phần tử [0]
	// phải đúng "Bearer", token là phần tử [1]; [1] rỗng hay thiếu là "không
	// có token", KHÔNG phải "token hỏng". Token ở đây HỢP LỆ: bản nào còn
	// đưa nó đi verify thì hoặc ra msg khác (parse hỏng), hoặc chạm rdb nil
	// và panic (parse qua) — đều đỏ.
	for _, tc := range []struct{ name, header string }{
		{"hai dấu cách", "Bearer  " + sign(t, validClaims())},
		{"scheme chữ thường", "bearer " + sign(t, validClaims())},
		{"tab thay dấu cách", "Bearer\t" + sign(t, validClaims())},
		{"chỉ có scheme", "Bearer"},
		{"scheme rồi một dấu cách", "Bearer "},
	} {
		t.Run("split(' ') của Nest: "+tc.name+" -> 401 Token không tồn tại", func(t *testing.T) {
			okCalled = false
			r := httptest.NewRequest(http.MethodGet, "/x", nil)
			r.Header.Set("Authorization", tc.header)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusUnauthorized || okCalled {
				t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
			}
			if want := goldenMsg(t, "cart-401-no-token"); bodyMsg(t, rec) != want {
				t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
			}
		})
	}

	t.Run("token rác -> 401, không panic vì rdb nil", func(t *testing.T) {
		okCalled = false
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Authorization", "Bearer not-a-jwt")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized || okCalled {
			t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
		}
		// R-34: khớp nguyên văn jwt-auth.guard.ts:78 (nhánh catch-all). Chuỗi
		// ĐỌC TỪ GOLDEN authn-401-bad-token (Bearer rác gửi vào NestJS thật).
		if want := goldenMsg(t, "authn-401-bad-token"); bodyMsg(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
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
		// R-34: khớp nguyên văn jwt-auth.guard.ts:47 (nhánh tokenType !== 'access').
		// CÙNG chuỗi với nhánh catch-all, nên dùng CÙNG golden — nếu NestJS
		// sau này tách hai message, golden sẽ tách và chỗ này phải đổi theo.
		if want := goldenMsg(t, "authn-401-bad-token"); bodyMsg(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
		}
	})
}

// goldenMsg đọc nguyên văn chuỗi `msg` từ một response NestJS ĐÃ CHỤP, thay
// vì gõ lại bằng tay ở đây.
//
// Vì sao: 10 golden trong test/golden/responses/ được chụp XONG rồi không ai
// đọc, trong khi đúng những chuỗi chúng ghim lại được chép tay vào test. Hệ
// quả là chụp lại golden sau một thay đổi bên NestJS KHÔNG làm gì đỏ cả —
// golden mới và hằng số cũ sống song song, và chỉ frontend mới phát hiện ra.
// Đọc từ file khiến golden trở thành bản sao DUY NHẤT của sự thật.
func goldenMsg(t *testing.T, id string) string {
	t.Helper()
	msg, err := golden.Msg(id)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return msg
}

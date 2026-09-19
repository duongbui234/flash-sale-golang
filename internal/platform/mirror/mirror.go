// Package mirror nhận diện request mirror mà shadowproxy gửi sang Go ở mode
// shadow (spec SP1 §4.2, §4.3).
//
// Cờ mirror là cách DUY NHẤT để Go chạy khác đi giữa shadow và thật (bỏ rate
// limit, gắn nhãn log/metric). Nếu cờ này được đọc ở chỗ không ai ngờ, "0
// diff" không còn chứng minh được gì — nên test/arch khoá danh sách package
// được import package này (spec §4.3).
package mirror

import (
	"context"
	"crypto/subtle"
	"net/http"
)

// Header là header shadowproxy gắn lên bản mirror, giá trị là
// SHADOW_MIRROR_SECRET. PHẢI trùng proxy.MirrorHeader.
const Header = "X-Shadow-Mirror"

type ctxKey struct{}

// Middleware đặt cờ mirror vào context khi request mang ĐÚNG MỘT dòng Header
// có giá trị khớp secret (so bằng subtle.ConstantTimeCompare). Mọi trường hợp
// khác là request thường.
//
// Header LUÔN bị xoá trước khi đi tiếp vào trong, khớp hay không: không tầng
// nào phía trong đọc hay log được giá trị bí mật (spec §4.2 ý 6).
//
// secret rỗng ⇒ không bao giờ đặt cờ. config.Load không cho boot với secret
// rỗng; nhánh này chặn cho config dựng tay trong test, vì
// ConstantTimeCompare("", "") trả 1.
func Middleware(secret string) func(http.Handler) http.Handler {
	want := []byte(secret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			vals := r.Header.Values(Header)
			khop := len(want) > 0 && len(vals) == 1 &&
				subtle.ConstantTimeCompare([]byte(vals[0]), want) == 1
			r.Header.Del(Header)
			if khop {
				r = r.WithContext(With(r.Context()))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Is báo request mang ctx có phải bản mirror đã xác thực hay không.
func Is(ctx context.Context) bool {
	v, _ := ctx.Value(ctxKey{}).(bool)
	return v
}

// With trả ctx đã đặt cờ mirror. Ngoài Middleware, chỉ test được gọi hàm này.
func With(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, true)
}

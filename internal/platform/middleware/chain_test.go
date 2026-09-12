package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// R-18: Apply() phải bọc theo đúng quy ước mws[0]=NGOÀI CÙNG — ép bằng code,
// không chỉ bằng comment. Test này không chỉ kiểm tra handler cuối có chạy
// hay không (điều đó đúng dù thứ tự bọc bị đảo ngược) — nó ghi lại THỨ TỰ
// THẬT mỗi middleware chạy pre-code bằng cách mỗi middleware tự thêm tên nó
// vào một slice dùng chung khi request đi qua, rồi so khớp thứ tự quan sát
// được với mws[0], mws[1], ... Nếu Apply() (hay một lần sửa sau này) đảo
// ngược vòng lặp bọc, thứ tự quan sát được sẽ đảo ngược và test này FAIL.
func TestApply_ThuTu_Mws0LaNgoaiCung(t *testing.T) {
	var order []string
	named := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}

	mws := []func(http.Handler) http.Handler{
		named("outer"), named("middle"), named("inner"),
	}
	handler := Apply(mws, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))

	want := []string{"outer", "middle", "inner", "handler"}
	if len(order) != len(want) {
		t.Fatalf("thứ tự quan sát = %v, muốn %v", order, want)
	}
	for i, name := range want {
		if order[i] != name {
			t.Fatalf("thứ tự quan sát = %v, muốn %v (mws[0] phải chạy trước tiên)", order, want)
		}
	}
}

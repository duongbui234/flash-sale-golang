package jsbody

// Chặn hồi quy bộ nhớ và benchmark của Middleware trên mười thân mẫu của khảo
// sát .superpowers/sdd/chuan-bi-cat-refresh/jsbody-bo-nho.md §2 (sinh lại ở
// đây cùng byte với sinh-than.mjs của khảo sát). Đo lại:
//
//	go test ./internal/platform/jsbody/ -run '^$' -bench 'Middleware' -benchmem

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

type mauThan struct {
	ten  string
	than []byte
}

// thanMau: thân 100 KB tệ nhất cho từng hình dạng (mảng số, object nhiều key,
// key chỉ số, chuỗi dài ASCII và tiếng Việt, lồng sâu hợp lệ và không đóng,
// JSON hỏng nhỏ và hỏng ở cuối) cộng thân login nhỏ. Mọi thân ≤ TranByte.
func thanMau() []mauThan {
	ds := []mauThan{{"nho", []byte(`{"email":"nguyen.van.a@example.com","password":"Str0ng!Passw0rd"}`)}}
	them := func(ten, s string) { ds = append(ds, mauThan{ten, []byte(s)}) }
	them("mang-so", "["+strings.Repeat("0,", (TranByte-3)/2)+"0]")
	objectDay := func(key func(int) string) string {
		var b strings.Builder
		b.WriteByte('{')
		for i, n := 0, 1; ; i++ {
			m := `"` + key(i) + `":0`
			if i > 0 {
				m = "," + m
			}
			if n+len(m)+1 > TranByte {
				break
			}
			b.WriteString(m)
			n += len(m)
		}
		b.WriteByte('}')
		return b.String()
	}
	them("object-key", objectDay(func(i int) string { return "k" + strconv.FormatInt(int64(i), 36) }))
	them("object-chiso", objectDay(strconv.Itoa))
	them("chuoi-dai", `{"s":"`+strings.Repeat("a", TranByte-8)+`"}`)
	them("chuoi-viet", `{"s":"`+strings.Repeat("ệ", (TranByte-8)/3)+`"}`)
	them("long-sau", strings.Repeat("[", TranByte/2)+strings.Repeat("]", TranByte/2))
	them("long-sau-ho", strings.Repeat("[", TranByte-1))
	them("hong-nho", `{"email":"a@b.c","password":`)
	them("hong-cuoi", "["+strings.Repeat("0,", (TranByte-5)/2)+"x]")
	return ds
}

// thanDocLai là r.Body đọc lại được: Reset trước mỗi lượt, đổi sang
// io.ReadCloser không cấp phát (struct một con trỏ).
type thanDocLai struct{ *bytes.Reader }

func (thanDocLai) Close() error { return nil }

// ghiBo là ResponseWriter bỏ mọi byte, không cấp phát.
type ghiBo struct{ h http.Header }

func (g ghiBo) Header() http.Header       { return g.h }
func (ghiBo) Write(p []byte) (int, error) { return len(p), nil }
func (ghiBo) WriteHeader(int)             {}
func (g ghiBo) reset()                    { clear(g.h) }
func moiGhiBo() ghiBo                     { return ghiBo{h: http.Header{}} }

// yeuCauMau: POST JSON có Content-Length như request qua net/http; thân đọc
// lại được sau rd.Reset.
func yeuCauMau(m mauThan) (*http.Request, *bytes.Reader) {
	rd := bytes.NewReader(m.than)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Content-Length", strconv.Itoa(len(m.than)))
	r.ContentLength = int64(len(m.than))
	r.Body = thanDocLai{rd}
	return r, rd
}

// chayMau trả hàm chạy Middleware một lần trên thân m (handler không đọc thân
// như refresh, hay gọi From như login), và status của lượt cuối.
func chayMau(m mauThan, goiFrom bool) (func(), *int) {
	r, rd := yeuCauMau(m)
	w := moiGhiBo()
	status := new(int)
	h := Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		*status = http.StatusOK
		if goiFrom {
			_ = From(r.Context()).Kieu()
		}
	}))
	return func() {
		rd.Reset(m.than)
		w.reset()
		*status = 0
		h.ServeHTTP(w, r)
	}, status
}

// capPhatMoiLan: số alloc và byte cấp phát trung bình mỗi lần f, đo như
// testing.AllocsPerRun (GOMAXPROCS 1, chạy nóng một lần trước).
func capPhatMoiLan(n int, f func()) (alloc, byteCap float64) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	f()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for range n {
		f()
	}
	runtime.ReadMemStats(&b)
	return float64(b.Mallocs-a.Mallocs) / float64(n), float64(b.TotalAlloc-a.TotalAlloc) / float64(n)
}

// Middleware chạy trước auth và RateLimit cho MỌI request khác GET/HEAD, nên
// chi phí của nó là thứ kẻ tấn công khuếch đại được. Khi handler không gọi
// From, mỗi request chỉ được cấp, bất kể hình dạng thân:
//   - byte thân đúng cỡ (1×) và chuỗi UTF-16 tạm của bước giải mã (2 byte mỗi
//     đơn vị, ≤ 2×) — sàn 3× của thiết kế "giải mã rồi kiểm";
//   - ngăn xếp bit của bộ kiểm: tệ nhất mỗi byte một tầng (long-sau-ho), cộng
//     các lần nới ≈ 0,4× (đo 2026-10-06: 351 KB, sát nhất với trần);
//   - vài object cố định (request, ctx, thanLuoi, thông điệp lỗi) — 4 KB.
//
// Trần: 3,5× cỡ thân + 4 KB và ≤ 40 alloc (đo: 11 cố định, tới 28 khi nới
// ngăn xếp 1 600 từ 64 bit và báo lỗi; 30 dưới -race). Bản dựng cây ngay trong
// Middleware cấp 8 MB / 51 239 alloc cho mảng số và 12,9 MB / 153 635 alloc
// cho lồng sâu; bản đọc thân bằng io.Copy cấp thêm bộ đệm 32 KB mỗi POST (thân
// 65 byte: 34 KB thay vì dưới 1 KB) — cả hai đều đỏ ở đây.
func TestMiddleware_CapPhat_ChanHoiQuy(t *testing.T) {
	for _, m := range thanMau() {
		t.Run(m.ten, func(t *testing.T) {
			f, status := chayMau(m, false)
			alloc, byteCap := capPhatMoiLan(20, f)
			tranByte := 3.5*float64(len(m.than)) + 4096
			t.Logf("%s: %d byte thân, status %d, %.0f alloc, %.0f byte (trần %.0f)", m.ten, len(m.than), *status, alloc, byteCap, tranByte)
			if alloc > 40 || byteCap > tranByte {
				t.Errorf("Middleware cấp %.0f alloc, %.0f byte mỗi request; muốn ≤ 40 alloc, ≤ %.0f byte", alloc, byteCap, tranByte)
			}
		})
	}
}

// BenchmarkMiddleware: handler không đọc thân (refresh, logout, POST vào path
// 404) — toàn bộ chi phí trước auth và RateLimit.
func BenchmarkMiddleware(b *testing.B) {
	for _, m := range thanMau() {
		b.Run(m.ten, func(b *testing.B) {
			f, _ := chayMau(m, false)
			b.ReportAllocs()
			b.SetBytes(int64(len(m.than)))
			for b.Loop() {
				f()
			}
		})
	}
}

// BenchmarkMiddlewareFrom: handler gọi From (login, register) — kiểm ở
// Middleware cộng dựng Value trong handler.
func BenchmarkMiddlewareFrom(b *testing.B) {
	for _, m := range thanMau() {
		b.Run(m.ten, func(b *testing.B) {
			f, _ := chayMau(m, true)
			b.ReportAllocs()
			b.SetBytes(int64(len(m.than)))
			for b.Loop() {
				f()
			}
		})
	}
}

// Thân mẫu đúng cỡ và đúng lớp kết quả của khảo sát (§2): hợp lệ ⇒ next được
// gọi, hỏng ⇒ 400 không gọi next.
func TestThanMau_DungCoVaKetQua(t *testing.T) {
	co := map[string]int{"nho": 65, "mang-so": 102399, "object-key": 102394, "object-chiso": 102391,
		"chuoi-dai": 102400, "chuoi-viet": 102398, "long-sau": 102400, "long-sau-ho": 102399,
		"hong-nho": 28, "hong-cuoi": 102397}
	for _, m := range thanMau() {
		f, status := chayMau(m, true)
		f()
		muon := http.StatusOK
		if strings.HasPrefix(m.ten, "hong") || m.ten == "long-sau-ho" {
			muon = 0
		}
		if len(m.than) != co[m.ten] || *status != muon {
			t.Errorf("%s: %d byte, next status %d; muốn %d byte, %d", m.ten, len(m.than), *status, co[m.ten], muon)
		}
	}
	if len(thanMau()) != len(co) {
		t.Errorf("có %d thân mẫu, muốn %d", len(thanMau()), len(co))
	}
}

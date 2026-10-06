package jsbody

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Middleware chỉ kiểm cú pháp: ctx mang byte thân, chưa có Value. From dựng
// ở lần gọi đầu; lần sau trả đúng cây đó (cùng con trỏ, không alloc), và byte
// thân được bỏ sau khi dựng.
func TestFrom_MiddlewareKhongDung_FromDungMotLan(t *testing.T) {
	const than = `{"a":[1,{"b":"cé"}],"0":null}`
	r, _ := yeuCauThu(http.MethodPost, "application/json", []byte(than))
	goi := false
	Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		goi = true
		tl, _ := r.Context().Value(khoaCtx{}).(*thanLuoi)
		if tl == nil || tl.v.n != nil || string(tl.b) != than {
			t.Fatalf("ctx sau Middleware = %+v, muốn byte thân và chưa dựng Value", tl)
		}
		v1 := From(r.Context())
		v2 := From(r.Context())
		if v1.n == nil || v1.n != v2.n {
			t.Errorf("From hai lần: %p và %p, muốn cùng một cây", v1.n, v2.n)
		}
		if a := testing.AllocsPerRun(20, func() { _ = From(r.Context()) }); a != 0 {
			t.Errorf("From lần sau cấp %.0f alloc, muốn 0 (không parse lại)", a)
		}
		if tl.b != nil {
			t.Errorf("byte thân còn giữ sau khi dựng")
		}
		goc, _ := Parse([]byte(than))
		if !bangNhau(v1, goc) {
			t.Errorf("From lệch Parse")
		}
	})).ServeHTTP(httptest.NewRecorder(), r)
	if !goi {
		t.Fatal("next không được gọi")
	}
}

// Thân rỗng (Content-Length: 0, chỉ BOM) qua kiểm; From dựng object rỗng như
// body-parser.
func TestFrom_ThanRong_ObjectRong(t *testing.T) {
	for _, than := range []string{"", "\xef\xbb\xbf"} {
		r, _ := yeuCauThu(http.MethodPost, "application/json", []byte(than))
		var v Value
		Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			v = From(r.Context())
		})).ServeHTTP(httptest.NewRecorder(), r)
		if v.Kieu() != KieuObject || len(v.Keys()) != 0 {
			t.Errorf("%q: From kiểu %d, muốn object rỗng", than, v.Kieu())
		}
	}
}

// Nhiều goroutine của một request cùng gọi From: dựng đúng một lần, ai cũng
// thấy cùng cây (chạy với -race).
func TestFrom_DongThoi_DungMotLan(t *testing.T) {
	r, _ := yeuCauThu(http.MethodPost, "application/json", []byte(`[1,2,3]`))
	Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var wg sync.WaitGroup
		ra := make([]*nut, 16)
		for i := range ra {
			wg.Go(func() { ra[i] = From(r.Context()).n })
		}
		wg.Wait()
		for i := range ra {
			if ra[i] == nil || ra[i] != ra[0] {
				t.Fatalf("goroutine %d thấy %p, goroutine 0 thấy %p", i, ra[i], ra[0])
			}
		}
	})).ServeHTTP(httptest.NewRecorder(), r)
}

// Thân trong ctx mà dựng lỗi là bất biến bị vỡ (Middleware chỉ để vào ctx thân
// đã qua bộ kiểm cùng máy trạng thái): From panic errBatBien ở mọi lần gọi —
// middleware.Recover trả 500 và log Error — chứ không trả Undefined như thể
// không có thân. Panic không mang byte thân.
func TestFrom_BatBienVo_PanicMoiLan(t *testing.T) {
	const bimat = "BIMAT-THAN-91c2"
	ctx := context.WithValue(context.Background(), khoaCtx{}, &thanLuoi{b: []byte(`{"matKhau":"` + bimat)})
	for lan := range 2 {
		func() {
			defer func() {
				rec := recover()
				err, _ := rec.(error)
				if !errors.Is(err, errBatBien) {
					t.Errorf("lần %d: recover = %v, muốn errBatBien", lan, rec)
				}
				if strings.Contains(fmt.Sprint(rec), bimat) {
					t.Errorf("lần %d: panic mang byte thân: %v", lan, rec)
				}
			}()
			v := From(ctx)
			t.Errorf("lần %d: From trả kiểu %d, muốn panic", lan, v.Kieu())
		}()
	}
}

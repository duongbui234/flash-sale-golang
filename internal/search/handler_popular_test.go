package search

// Unit test của handler popular (spec SP1 §13.A2 "Không có DTO", "Response",
// "Unit test"; KS1d Pp §2, §5.1, bản sửa P1). Byte kỳ vọng của các ca có dữ
// liệu lấy nguyên từ app Nest offline của KS1d (app-offline.out:
// SearchController, TransformInterceptor, HttpExceptionFilter thật; Prisma
// trên pool giả, Redis giả).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// Popular cho serviceGia (fake của handler_suggest_test.go) để nó thoả
// searchService: trả data/err như Suggest, ghi số lần gọi và ctx vào nhan.
func (g serviceGia) Popular(ctx context.Context) (json.RawMessage, error) {
	if g.nhan != nil {
		g.nhan.goi++
		g.nhan.ctx = ctx
	}
	return g.data, g.err
}

// goiPopular gọi handler với target thô (path + query), ctx cho trước (có
// slot lỗi như AccessLog).
func goiPopular(svc searchService, ctx context.Context, target string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req = req.WithContext(httpx.WithErrSlot(ctx))
	rec := httptest.NewRecorder()
	newHandler(svc).popular(rec, req)
	return rec, req
}

func okPopular(items string) string {
	return `{"success":true,"data":{"items":` + items + `},"msg":"Thao tác thành công"}`
}

// data là `{items}` với items là byte service trả (msg mặc định, không
// @ResponseMessage). Thân rỗng dài đúng 67 byte như Nest (ETag của Nest không
// phát: ID-001). items null chỉ khi lần đọc thứ hai của v1 là JSON null.
func TestHandlerPopular_200Envelope(t *testing.T) {
	for _, items := range []string{`[]`, v1BaNest, `null`} {
		rec, _ := goiPopular(serviceGia{data: json.RawMessage(items)}, context.Background(), "/api/v1/search/popular")
		if rec.Code != 200 || rec.Body.String() != okPopular(items) {
			t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), okPopular(items))
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", ct)
		}
	}
	rec, _ := goiPopular(serviceGia{data: json.RawMessage(`[]`)}, context.Background(), "/api/v1/search/popular")
	if n := rec.Body.Len(); n != 67 {
		t.Errorf("thân rỗng dài %d byte, muốn 67", n)
	}
}

// Không DTO (search.controller.ts:64-69 không khai @Query()): mọi query mà
// HTTP parser nhận đều ra cùng thân, service gọi đúng một lần — handler không
// đọc query (KS1d Pp bản sửa P1: limit, window, __proto__, %zz, a[b][c], key
// rỗng, 2000 tham số).
func TestHandlerPopular_BoQuaQuery(t *testing.T) {
	nhieu := make([]string, 2000)
	for i := range nhieu {
		nhieu[i] = fmt.Sprintf("k%d=%d", i, i)
	}
	for _, q := range []string{
		"",
		"?x=1",
		"?limit=5&window=1d&foo=bar&__proto__=x&q=",
		"?%FF=1&a[b]=c",
		"?q=ao&q=bo&a[b]=1;c=2",
		"?__proto__[x]=1&constructor[prototype][y]=2&a[][]=1&a[b][c][d]=1&%=&%zz=1&x=%E0%A4%A&=v&limit=-1",
		"?" + strings.Join(nhieu, "&"),
	} {
		n := &nhanSuggest{}
		rec, _ := goiPopular(serviceGia{data: json.RawMessage(v1BaNest), nhan: n}, context.Background(), "/api/v1/search/popular"+q)
		if rec.Code != 200 || rec.Body.String() != okPopular(v1BaNest) || n.goi != 1 {
			t.Errorf("%.60q: = %d %s, service gọi %d lần", q, rec.Code, rec.Body.String(), n.goi)
		}
	}
}

// Service chạy dưới context.WithoutCancel (S53): request đã huỷ thì ctx của
// service vẫn không huỷ, không hạn; cờ mirror vẫn giữ.
func TestHandlerPopular_CtxKhongHuyVaGiuMirror(t *testing.T) {
	ctx, cancel := context.WithCancel(mirror.With(context.Background()))
	cancel()
	n := &nhanSuggest{}
	rec, _ := goiPopular(serviceGia{data: json.RawMessage(`[]`), nhan: n}, ctx, "/api/v1/search/popular")
	if rec.Code != 200 || n.goi != 1 {
		t.Fatalf("= %d, service gọi %d lần", rec.Code, n.goi)
	}
	if n.ctx.Err() != nil || n.ctx.Done() != nil || !mirror.Is(n.ctx) {
		t.Errorf("ctx của service: Err %v, Done %v, mirror %v; muốn không huỷ được và giữ mirror", n.ctx.Err(), n.ctx.Done(), mirror.Is(n.ctx))
	}
	if _, coHan := n.ctx.Deadline(); coHan {
		t.Error("ctx của service có hạn")
	}
}

// Lỗi của service (Redis GET, v1 null) ⇒ 500 envelope của Nest; nguyên nhân
// vào slot cho AccessLog.
func TestHandlerPopular_Loi500(t *testing.T) {
	loi := errors.New("redis sập")
	rec, req := goiPopular(serviceGia{err: loi}, context.Background(), "/api/v1/search/popular")
	if rec.Code != 500 || rec.Body.String() != loi500 {
		t.Errorf("= %d %s", rec.Code, rec.Body.String())
	}
	if !errors.Is(httpx.ErrFrom(req.Context()), loi) {
		t.Errorf("slot lỗi = %v, muốn %v", httpx.ErrFrom(req.Context()), loi)
	}
}

var loi500 = httpxtest.Loi(500, "Internal server error")

// Handler + service THẬT (Redis giả, store giả) so với 8 ca của app Nest
// offline (app-offline.out): status, byte thân và giá trị v1 sau request.
// Hai ca 500 (4, 6): thân lỗi theo buildErrorBody của Nest 475ac71 (dài 167
// với correlationId "unknown"); app-offline.out ghi thân cũ 59 byte.
// Ca 7 có U+2028 và `<&>` trong query: Nest để thô, Go escape trong envelope
// (ID-009) — byte Go đúng bằng json.Marshal của thân Nest; giá trị v1 thì
// trùng byte (cả hai để thô).
func TestHandlerPopular_ServiceThat_KhopAppOfflineNest(t *testing.T) {
	var q20 []string
	haiMuoi := make([]mucPopular, 20)
	for i := range haiMuoi {
		haiMuoi[i] = mucPopular{fmt.Sprintf("q%d", i), int32(100 - i)}
		q20 = append(q20, fmt.Sprintf(`{"query":"q%d","searchCount":%d}`, i, 100-i))
	}
	v20 := "[" + strings.Join(q20, ",") + "]"
	q7 := "a" + string(rune(0x2028)) + "b <&>"
	v7 := `[{"query":"` + q7 + `","searchCount":3},{"query":"x","searchCount":1}]`
	for _, ca := range []struct {
		ten    string
		v1     *string
		kho    khoGia
		loi    map[int]error
		target string
		code   int
		body   string // thân Nest
		dai    int    // Content-Length của Nest
		sau    *string
		id009  bool
	}{
		{ten: "1 DB 3 dòng, tie", kho: khoGia{ds: baDongNest}, code: 200, body: okPopular(v1BaNest), dai: 177, sau: ptr(v1BaNest)},
		{ten: "2 cache có sẵn (DB 0 dòng)", v1: ptr(`[{"query":"cached","searchCount":7}]`), kho: khoGia{ds: []mucPopular{}},
			code: 200, body: okPopular(`[{"query":"cached","searchCount":7}]`), dai: 101, sau: ptr(`[{"query":"cached","searchCount":7}]`)},
		{ten: "3 DB lỗi", kho: khoGia{err: errors.New("boom")}, code: 200, body: okPopular(`[]`), dai: 67},
		{ten: "4 Redis GET lỗi", kho: khoGia{ds: baDongNest}, loi: map[int]error{0: errors.New("Connection is closed.")}, code: 500, body: loi500, dai: 167},
		{ten: "5 Redis SET lỗi, DB có dòng", kho: khoGia{ds: []mucPopular{{"a", 1}}},
			loi: map[int]error{1: errors.New("READONLY You can't write against a read only replica.")}, code: 200, body: okPopular(`[]`), dai: 67},
		{ten: `6 cache "null"`, v1: ptr(`null`), kho: khoGia{ds: baDongNest}, code: 500, body: loi500, dai: 167, sau: ptr(`null`)},
		{ten: "7 query lạ + U+2028, <&> trong dữ liệu", kho: khoGia{ds: []mucPopular{{q7, 3}, {"x", 1}}}, target: "?limit=1&foo=bar",
			code: 200, body: okPopular(v7), dai: 134, sau: ptr(v7), id009: true},
		{ten: "8 20 dòng", kho: khoGia{ds: haiMuoi}, code: 200, body: okPopular(v20), dai: 717, sau: ptr(v20)},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			if len(ca.body) != ca.dai {
				t.Fatalf("thân Nest trong test dài %d byte, app-offline.out ghi %d", len(ca.body), ca.dai)
			}
			k := ca.kho
			s, g, _ := moiServicePopular(t, &k)
			if ca.v1 != nil {
				g.kho[khoaV1] = *ca.v1
			}
			g.loi = func(i int, _ []string) error { return ca.loi[i] }
			rec, _ := goiPopular(s, context.Background(), "/api/v1/search/popular"+ca.target)
			muon := ca.body
			if ca.id009 {
				b, err := json.Marshal(json.RawMessage(ca.body))
				if err != nil || string(b) == ca.body {
					t.Fatalf("json.Marshal thân Nest = %s (%v): muốn khác thân Nest (escape <, >, &)", b, err)
				}
				muon = string(b)
			}
			if rec.Code != ca.code || rec.Body.String() != muon {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), ca.code, muon)
			}
			v, co := g.kho[khoaV1]
			if (ca.sau == nil) == co || (co && v != *ca.sau) {
				t.Errorf("v1 sau = %q (có %v), muốn %v", v, co, ca.sau)
			}
		})
	}
}

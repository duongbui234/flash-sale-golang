package search

// Unit test của handler /search (spec SP1 §13.B "Luồng" bước 5–7): jsquery +
// docTimKiem ⇒ 400 msg[0]; service dưới context.WithoutCancel (S53);
// envelope của Nest.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// TimKiem cho serviceGia (fake của handler_suggest_test.go) để nó thoả
// searchService: trả data/err như Suggest, ghi số lần gọi, DTO và ctx vào nhan.
func (g serviceGia) TimKiem(ctx context.Context, d timKiemDTO) (json.RawMessage, error) {
	if g.nhan != nil {
		g.nhan.goi++
		g.nhan.d, g.nhan.ctx = d, ctx
	}
	return g.data, g.err
}

// goiTimKiem gọi handler với query thô, ctx cho trước (có slot lỗi như
// AccessLog).
func goiTimKiem(svc searchService, ctx context.Context, query string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?"+query, nil)
	req = req.WithContext(httpx.WithErrSlot(ctx))
	rec := httptest.NewRecorder()
	newHandler(svc).search(rec, req)
	return rec, req
}

// data là byte service trả, đặt nguyên vào envelope (msg mặc định, không
// @ResponseMessage).
func TestHandlerTimKiem_200Envelope(t *testing.T) {
	data := `{"items":[],"totalEstimate":0,"nextCursor":null,"facets":{"categories":[],"priceRanges":[],"ratings":[]},"didYouMean":null,"degraded":false,"backend":"elasticsearch"}`
	rec, _ := goiTimKiem(serviceGia{data: json.RawMessage(data)}, context.Background(), "q=soap")
	muon := `{"success":true,"data":` + data + `,"msg":"Thao tác thành công"}`
	if rec.Code != 200 || rec.Body.String() != muon {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), muon)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

// Query bị ValidationPipe từ chối (bảng DTO §13.B; thứ tự: whitelist → field
// theo thứ tự khai báo → decorator viết dưới báo trước) ⇒ 400 msg[0], service
// không được gọi.
func TestHandlerTimKiem_400(t *testing.T) {
	for _, ca := range []struct{ query, msg string }{
		{"", "Query contains unsupported characters"},
		{"q=", "Query contains unsupported characters"},
		{"q=soap&q=x", "Query contains unsupported characters"},
		{"q=" + strings.Repeat("a", 101), "q must be shorter than or equal to 100 characters"},
		{"q=soap&x=1", "property x should not exist"},
		{"x=1", "property x should not exist"},
		{"q=soap&page=2", "property page should not exist"},
		{"q=soap&rating=", "rating must not be less than 1"},
		{"q=soap&minPrice=-1", "minPrice must not be less than 0"},
		{"q=soap&minPrice=Infinity", "minPrice must be an integer number"},
		{"q=soap&limit=0", "limit must not be less than 1"},
		{"q=soap&limit=abc", "limit must not be less than 1"},
		{"q=soap&limit=1.5", "limit must be an integer number"},
		{"q=soap&sort=x", "sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating"},
		{"q%5Ba%5D=soap", "property q[a] should not exist"},
	} {
		n := &nhanSuggest{}
		rec, _ := goiTimKiem(serviceGia{nhan: n}, context.Background(), ca.query)
		if rec.Code != 400 || !httpxtest.KhopKiemTra(rec.Body.String(), ca.msg) || n.goi != 0 {
			t.Errorf("%q: = %d %s, service gọi %d lần\nmuốn 400 %s", ca.query, rec.Code, rec.Body.String(), n.goi, loi400(ca.msg))
		}
	}
}

// Service nhận ĐÚNG DTO mà docTimKiem dựng từ query NGUYÊN VĂN (Review Focus
// (3) ở mức handler): q không trim, '+' thô là dấu cách, ép kiểu Number /
// @ToBoolean() như Nest 475ac71 (isFlashSale=false ⇒ false), limit=10001 đi nguyên
// (không @Max, NB-010), key prototype bị bỏ im lặng.
func TestHandlerTimKiem_DTONguyenVan(t *testing.T) {
	for _, query := range []string{
		"q=%20%20soap%20%20",
		"q=a+b&sort=price_asc&limit=9",
		"q=seed&isFlashSale=false",
		"q=seed&isFlashSale=%201%20",
		"q=seed&minPrice=&maxPrice=1e3&rating=0x4",
		"q=seed&limit=10001",
		"q=seed&cursor=WzFd&category=&shopId=abc",
		"__proto__=x&constructor=1&q=seed",
	} {
		n := &nhanSuggest{}
		rec, _ := goiTimKiem(serviceGia{data: json.RawMessage(`{}`), nhan: n}, context.Background(), query)
		muon, err := docTimKiem(jsquery.Parse(query))
		if err != nil {
			t.Fatalf("%q: docTimKiem: %v", query, err)
		}
		if rec.Code != 200 || n.goi != 1 || moTaDTO(n.d) != moTaDTO(muon) {
			t.Errorf("%q: = %d, service nhận %s (%d lần), muốn %s", query, rec.Code, moTaDTO(n.d), n.goi, moTaDTO(muon))
		}
	}
}

// Service chạy dưới context.WithoutCancel (S53): request đã huỷ thì ctx của
// service vẫn không huỷ, không hạn; cờ mirror vẫn giữ.
func TestHandlerTimKiem_CtxKhongHuyVaGiuMirror(t *testing.T) {
	ctx, cancel := context.WithCancel(mirror.With(context.Background()))
	cancel()
	n := &nhanSuggest{}
	rec, _ := goiTimKiem(serviceGia{data: json.RawMessage(`{}`), nhan: n}, ctx, "q=soap")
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

// Lỗi của service (FTS lỗi, Redis lỗi, cache null) ⇒ 500 envelope của Nest;
// nguyên nhân vào slot cho AccessLog.
func TestHandlerTimKiem_Loi500(t *testing.T) {
	loi := errors.New("FTS: 22P02")
	rec, req := goiTimKiem(serviceGia{err: loi}, context.Background(), "q=soap&shopId=abc")
	if rec.Code != 500 || rec.Body.String() != loi500 {
		t.Errorf("= %d %s", rec.Code, rec.Body.String())
	}
	if !errors.Is(httpx.ErrFrom(req.Context()), loi) {
		t.Errorf("slot lỗi = %v, muốn %v", httpx.ErrFrom(req.Context()), loi)
	}
}

// Handler + service THẬT (Redis giả, ES giả, breaker thật, FTS giả): 400
// không chạm Redis, ES, FTS hay search_log; 200 trả data của service trong
// envelope và ghi search_log một lần.
func TestHandlerTimKiem_ServiceThat(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-16")
	e := &esGiaThu{tra: dong.EsRaw}
	f := &ftsGia{}
	s, g, gl, _ := moiServiceTimKiem(t, e, f)
	rec, _ := goiTimKiem(s, context.Background(), "q=zzzzqqq&limit=abc")
	if rec.Code != 400 || e.soLuot() != 0 || len(g.lenh) != 0 || f.soLuot() != 0 || len(gl.layDong()) != 0 {
		t.Errorf("400: = %d, ES %d, Redis %d lệnh, FTS %d, search_log %q", rec.Code, e.soLuot(), len(g.lenh), f.soLuot(), gl.layDong())
	}
	rec, _ = goiTimKiem(s, context.Background(), "q=zzzzqqq")
	data, _, err := mapKetQuaES([]byte(dong.EsRaw), dtoThu(t, "q=zzzzqqq"))
	if err != nil {
		t.Fatal(err)
	}
	if muon := `{"success":true,"data":` + string(data) + `,"msg":"Thao tác thành công"}`; rec.Code != 200 || rec.Body.String() != muon {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), muon)
	}
	if muon := "zzzzqqq 0"; strings.Join(gl.layDong(), "|") != muon {
		t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
	}
}

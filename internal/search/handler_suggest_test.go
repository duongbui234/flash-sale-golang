package search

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
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// serviceGia thay service thật cho handler: ghi q và ctx nhận được.
type serviceGia struct {
	data json.RawMessage
	err  error
	nhan *nhanSuggest
}

type nhanSuggest struct {
	goi int
	q   string
	d   timKiemDTO // DTO mà handler /search truyền (handler_test.go)
	ctx context.Context
}

func (g serviceGia) Suggest(ctx context.Context, q string) (json.RawMessage, error) {
	if g.nhan != nil {
		g.nhan.goi++
		g.nhan.q, g.nhan.ctx = q, ctx
	}
	return g.data, g.err
}

// goiSuggest gọi handler với query thô, ctx cho trước (có slot lỗi như
// AccessLog).
func goiSuggest(svc searchService, ctx context.Context, query string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search/suggest?"+query, nil)
	req = req.WithContext(httpx.WithErrSlot(ctx))
	rec := httptest.NewRecorder()
	newHandler(svc).suggest(rec, req)
	return rec, req
}

const msgMatches = `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`

func loi400(msg string) string { return `{"success":false,"data":null,"msg":"` + msg + `"}` }

// data là byte service trả, đặt nguyên vào envelope (msg mặc định, không
// @ResponseMessage); JSON null ⇒ `data: null` (NB-027).
func TestHandlerSuggest_200Envelope(t *testing.T) {
	for _, data := range []string{`{"products":[],"suggestions":["Soft Bronze"]}`, `null`} {
		rec, _ := goiSuggest(serviceGia{data: json.RawMessage(data)}, context.Background(), "q=so")
		muon := `{"success":true,"data":` + data + `,"msg":"Thao tác thành công"}`
		if rec.Code != 200 || rec.Body.String() != muon {
			t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), muon)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", ct)
		}
	}
}

// Ma trận 400 của spec §13.A (thứ tự lỗi: whitelist → Matches → MaxLength →
// MinLength): service không được gọi.
func TestHandlerSuggest_400(t *testing.T) {
	a51 := strings.Repeat("%F0%9D%90%80", 51)
	for _, ca := range []struct{ query, msg string }{
		{"", msgMatches},
		{"q=", msgMatches},
		{"q=ab&q=cd", msgMatches},
		{"q=a%2Bb", msgMatches},
		{"q=ab%EF%B8%8F", msgMatches},
		{"q=die%CC%82%CC%A3n", msgMatches},
		{"q=%E2%80%8Bab", msgMatches},
		{"q=" + strings.Repeat("a", 50) + "!", msgMatches},
		{"q=a", "q must be longer than or equal to 2 characters"},
		{"q=%F0%9D%90%80", "q must be longer than or equal to 2 characters"},
		{"q=" + strings.Repeat("a", 51), "q must be shorter than or equal to 50 characters"},
		{"q=" + a51, "q must be shorter than or equal to 50 characters"},
		{"q=ab&limit=5", "property limit should not exist"},
		{"limit=5", "property limit should not exist"},
		{"q%5B%5D=ab", "property q[] should not exist"},
		{"Q=ab", "property Q should not exist"},
	} {
		n := &nhanSuggest{}
		rec, _ := goiSuggest(serviceGia{nhan: n}, context.Background(), ca.query)
		if rec.Code != 400 || !httpxtest.KhopKiemTra(rec.Body.String(), ca.msg) || n.goi != 0 {
			t.Errorf("%q: = %d %s, service gọi %d lần\nmuốn 400 %s", ca.query, rec.Code, rec.Body.String(), n.goi, loi400(ca.msg))
		}
	}
}

// q đi NGUYÊN VĂN vào service: không trim, không NFC; '+' thô là dấu cách;
// key bị bỏ im lặng (prototype) không làm hỏng; Unicode ngoài Unicode 15 và
// khoảng trắng JS qua được (Review Focus (1), (2)).
func TestHandlerSuggest_QNguyenVan(t *testing.T) {
	for _, ca := range []struct{ query, q string }{
		{"q=%20%20handcrafted%20%20", "  handcrafted  "},
		{"q=a+b", "a b"},
		{"prototype=1&q=ab", "ab"},
		{"&q=ab&", "ab"},
		{"q=%F0%90%B5%90%F0%90%B5%91", string([]rune{0x10D50, 0x10D51})},
		{"q=%F0%B2%8E%B0%F0%B2%8E%B1", string([]rune{0x323B0, 0x323B1})},
		{"q=a%C2%A0b", "a" + string(rune(0xA0)) + "b"},
		{"q=%E2%80%A8ab", string(rune(0x2028)) + "ab"},
		{"q=%E3%80%80ab", string(rune(0x3000)) + "ab"},
		{"q=%EF%BB%BFab", string(rune(0xFEFF)) + "ab"},
		{"q=%0Bab", "\vab"},
		{"q=" + strings.Repeat("%F0%9D%90%80", 26), strings.Repeat(string(rune(0x1D400)), 26)},
		{"q=%CE%A3%CE%91%CE%A3", "ΣΑΣ"},
	} {
		n := &nhanSuggest{}
		rec, _ := goiSuggest(serviceGia{data: json.RawMessage(`null`), nhan: n}, context.Background(), ca.query)
		if rec.Code != 200 || n.goi != 1 || n.q != ca.q {
			t.Errorf("%q: = %d, service nhận %q (%d lần), muốn 200 và %q", ca.query, rec.Code, n.q, n.goi, ca.q)
		}
	}
}

// Service chạy dưới context.WithoutCancel (S53): request đã huỷ thì ctx của
// service vẫn không huỷ, không hạn; cờ mirror vẫn giữ.
func TestHandlerSuggest_CtxKhongHuyVaGiuMirror(t *testing.T) {
	ctx, cancel := context.WithCancel(mirror.With(context.Background()))
	cancel()
	n := &nhanSuggest{}
	rec, _ := goiSuggest(serviceGia{data: json.RawMessage(`null`), nhan: n}, ctx, "q=so")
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

// Lỗi của service ⇒ 500 envelope của Nest; nguyên nhân vào slot cho AccessLog.
func TestHandlerSuggest_Loi500(t *testing.T) {
	loi := errors.New("es sập")
	rec, req := goiSuggest(serviceGia{err: loi}, context.Background(), "q=so")
	if rec.Code != 500 || rec.Body.String() != httpxtest.Loi(500, "Internal server error") {
		t.Errorf("= %d %s", rec.Code, rec.Body.String())
	}
	if !errors.Is(httpx.ErrFrom(req.Context()), loi) {
		t.Errorf("slot lỗi = %v, muốn %v", httpx.ErrFrom(req.Context()), loi)
	}
}

// Handler + service THẬT (Redis giả, ES giả) — Review Focus (1), (2) ở mức
// route không router: q ngoài Unicode 15 và khoảng trắng JS ⇒ 200, ES nhận
// đúng q, key cache là ToLowerJS(q); NFD, U+FE0F, ngưỡng độ dài theo code
// point ⇒ 400 và không chạm Redis hay ES.
func TestHandlerSuggest_ServiceThat_UnicodeTheoV8(t *testing.T) {
	for _, ca := range []struct {
		query string
		code  int
		q     string
	}{
		{"q=a%F0%90%B5%90", 200, "a" + string(rune(0x10D50))},
		{"q=%F0%B2%8E%B0%F0%B2%8E%B1", 200, string([]rune{0x323B0, 0x323B1})},
		{"q=a%C2%A0b", 200, "a" + string(rune(0xA0)) + "b"},
		{"q=%E2%80%A8ab", 200, string(rune(0x2028)) + "ab"},
		{"q=%E3%80%80ab", 200, string(rune(0x3000)) + "ab"},
		{"q=%EF%BB%BFab", 200, string(rune(0xFEFF)) + "ab"},
		{"q=%0Bab", 200, "\vab"},
		{"q=%C4%B0stanbul", 200, "İstanbul"},
		{"q=" + strings.Repeat("%F0%9D%90%80", 26), 200, strings.Repeat(string(rune(0x1D400)), 26)},
		{"q=die%CC%82%CC%A3n", 400, ""},
		{"q=ab%EF%B8%8F", 400, ""},
		{"q=" + strings.Repeat("%F0%9D%90%80", 51), 400, ""},
		{"q=%F0%9D%90%80", 400, ""},
		{"q=%E1%A0%8Eab", 400, ""},
	} {
		e := &esGiaThu{tra: esRong}
		s, g, _ := moiServiceThu(t, e)
		rec, _ := goiSuggest(s, context.Background(), ca.query)
		if rec.Code != ca.code {
			t.Errorf("%q: = %d %s, muốn %d", ca.query, rec.Code, rec.Body.String(), ca.code)
			continue
		}
		if ca.code != 200 {
			if e.soLuot() != 0 || len(g.lenh) != 0 {
				t.Errorf("%q: 400 mà ES %d lượt, Redis %d lệnh", ca.query, e.soLuot(), len(g.lenh))
			}
			continue
		}
		var body bodyGoiY
		if e.soLuot() != 1 || json.Unmarshal(e.body[0], &body) != nil || body.Query.Bool.Must.Match.NameAutocomplete.Query != ca.q {
			t.Errorf("%q: ES nhận %s, muốn query %q", ca.query, e.body, ca.q)
		}
		if muon := "get " + appredis.Keys.SearchV2SuggestResult(jsquery.ToLowerJS(ca.q)); len(g.lenh) == 0 || strings.Join(g.lenh[0], " ") != muon {
			t.Errorf("%q: lệnh Redis đầu %v, muốn %q", ca.query, g.lenh, muon)
		}
		if muon := `{"success":true,"data":{"products":[],"suggestions":[]},"msg":"Thao tác thành công"}`; rec.Body.String() != muon {
			t.Errorf("%q: body %s", ca.query, rec.Body.String())
		}
	}
}

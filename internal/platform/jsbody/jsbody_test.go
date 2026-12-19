package jsbody

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// demDoc là thân request ghi lại số byte đã bị đọc.
type demDoc struct {
	r io.Reader
	n int
}

func (d *demDoc) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	d.n += n
	return n, err
}

func (d *demDoc) Close() error { return nil }

func yeuCauThu(method, ct string, than []byte) (*http.Request, *demDoc) {
	r := httptest.NewRequest(method, "/api/v1/x", bytes.NewReader(than))
	d := &demDoc{r: bytes.NewReader(than)}
	r.Body = d
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	r.Header.Set("Content-Length", fmt.Sprint(len(than)))
	return r, d
}

// goiMiddleware chạy Middleware như sau Base: X-Correlation-ID đã đặt sẵn.
func goiMiddleware(r *http.Request) (*httptest.ResponseRecorder, bool, Value) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Correlation-ID", "req-thu")
	goi := false
	var thay Value
	Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		goi = true
		thay = From(r.Context())
	})).ServeHTTP(rec, r)
	return rec, goi, thay
}

// Lỗi body-parser: không gọi next (không khớp route, không guard), gỡ
// X-Correlation-ID, envelope đúng byte; 400 mang SyntaxError.message, lỗi khác
// 500 "Internal server error" (NB-038).
func TestMiddleware_LoiGoCorrelationIDKhongGoiNext(t *testing.T) {
	for _, tc := range []struct {
		ten, ct string
		than    []byte
		code    int
		than200 string
	}{
		{"json-hong", "application/json", []byte("{"), 400,
			httpxtest.Loi(400, "Expected property name or '}' in JSON at position 1 (line 1 column 2)")},
		{"strict-null", "application/json", []byte("null"), 400,
			httpxtest.Loi(400, "Unexpected token 'n', \"null\" is not valid JSON")},
		{"strict-chuoi", "application/json", []byte(`"abc"`), 400,
			httpxtest.Loi(400, "Unexpected token '\"', \"\"abc\"\" is not valid JSON")},
		{"chi-khoang-trang", "application/json", []byte(" \n"), 400,
			httpxtest.Loi(400, "Unexpected end of JSON input")},
		{"rac-sau-json", "application/json", []byte(`{"a":1} x`), 400,
			httpxtest.Loi(400, "Unexpected non-whitespace character after JSON at position 8 (line 1 column 9)")},
		{"110kB", "application/json", bytes.Repeat([]byte(" "), 110*1024), 500,
			httpxtest.Loi(500, "Internal server error")},
		{"latin1", "application/json; charset=latin1", []byte("{}"), 500,
			httpxtest.Loi(500, "Internal server error")},
		{"utf-16", "application/json; charset=utf-16", []byte("{}"), 500,
			httpxtest.Loi(500, "Internal server error")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			r, _ := yeuCauThu(http.MethodPost, tc.ct, tc.than)
			rec, goi, _ := goiMiddleware(r)
			if goi || rec.Code != tc.code || rec.Body.String() != tc.than200 {
				t.Errorf("next gọi=%v %d %s\nmuốn %d %s", goi, rec.Code, rec.Body.String(), tc.code, tc.than200)
			}
			if h := rec.Header(); h.Get("X-Correlation-ID") != "" || h.Get("Content-Type") != "application/json; charset=utf-8" {
				t.Errorf("header %v: X-Correlation-ID phải bị gỡ, Content-Type JSON", h)
			}
		})
	}
}

// ghiLogJS gom bản ghi slog của Middleware: mức, message và mọi attr.
type ghiLogJS struct {
	mu   sync.Mutex
	dong []dongLogJS
}

type dongLogJS struct {
	muc  slog.Level
	msg  string
	attr map[string]string
}

func (g *ghiLogJS) Enabled(context.Context, slog.Level) bool { return true }
func (g *ghiLogJS) WithAttrs([]slog.Attr) slog.Handler       { return g }
func (g *ghiLogJS) WithGroup(string) slog.Handler            { return g }
func (g *ghiLogJS) Handle(_ context.Context, r slog.Record) error {
	d := dongLogJS{muc: r.Level, msg: r.Message, attr: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		d.attr[a.Key] = a.Value.String()
		return true
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dong = append(g.dong, d)
	return nil
}

// docLoiSau trả hết b rồi lỗi mạng (client ngắt, ReadTimeout).
type docLoiSau struct{ r io.Reader }

func (d *docLoiSau) Read(p []byte) (int, error) {
	if n, err := d.r.Read(p); err != io.EOF {
		return n, err
	}
	return 0, errors.New("read tcp: i/o timeout")
}

func (d *docLoiSau) Close() error { return nil }

// 500 của body-parser có log (Nest log "Unhandled exception" ở
// ExceptionsHandler): ĐÚNG một dòng Warn mang loại lỗi (qua-tran, charset,
// encoding, zlib, doc) và chuỗi lỗi ngắn — không thân, không byte thân. 400
// SyntaxError và request parse được thì không log.
func TestMiddleware_Loi500_LogWarnLoaiKhongThan(t *testing.T) {
	const bimat = "BIMAT-THAN-7f3a"
	thanJSON := []byte(`{"matKhau":"` + bimat + `"}`)
	nen := func(b []byte) []byte {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(b)
		_ = zw.Close()
		return buf.Bytes()
	}
	lon := bytes.Repeat([]byte(bimat), 110*1024/len(bimat)+1)
	for _, tc := range []struct {
		ten, ct, ce string
		than        []byte
		docLoi      bool // r.Body trả hết than rồi lỗi mạng
		loai        string
	}{
		{ten: "content-length-qua-tran", ct: "application/json", than: lon, loai: "qua-tran"},
		{ten: "gzip-qua-tran-sau-giai-nen", ct: "application/json", ce: "gzip", than: nen(lon), loai: "qua-tran"},
		{ten: "charset-latin1", ct: "application/json; charset=latin1", than: thanJSON, loai: "charset"},
		{ten: "encoding-br", ct: "application/json", ce: "br", than: thanJSON, loai: "encoding"},
		{ten: "gzip-sai-magic", ct: "application/json", ce: "gzip", than: thanJSON, loai: "zlib"},
		{ten: "gzip-cut-giua", ct: "application/json", ce: "gzip", than: nen(thanJSON)[:20], loai: "zlib"},
		{ten: "deflate-hong", ct: "application/json", ce: "deflate", than: thanJSON, loai: "zlib"},
		{ten: "doc-loi-mang", ct: "application/json", than: thanJSON, docLoi: true, loai: "doc"},
		{ten: "gzip-doc-loi-mang", ct: "application/json", ce: "gzip", than: nen(thanJSON)[:20], docLoi: true, loai: "doc"},
		{ten: "cu-phap-400", ct: "application/json", than: []byte(`{"` + bimat)},
		{ten: "thanh-cong", ct: "application/json", than: thanJSON},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			r, _ := yeuCauThu(http.MethodPost, tc.ct, tc.than)
			if tc.ce != "" {
				r.Header.Set("Content-Encoding", tc.ce)
			}
			if tc.docLoi {
				r.Body = &docLoiSau{r: bytes.NewReader(tc.than)}
				r.Header.Set("Content-Length", fmt.Sprint(len(tc.than)+100))
			}
			g := &ghiLogJS{}
			rec := httptest.NewRecorder()
			Middleware(slog.New(g))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, r)
			if tc.loai == "" {
				if len(g.dong) != 0 {
					t.Errorf("status %d có log %+v, muốn không log", rec.Code, g.dong)
				}
				return
			}
			if rec.Code != 500 {
				t.Fatalf("status = %d, muốn 500", rec.Code)
			}
			if len(g.dong) != 1 {
				t.Fatalf("số dòng log = %d (%+v), muốn đúng 1", len(g.dong), g.dong)
			}
			d := g.dong[0]
			if d.muc != slog.LevelWarn || d.attr["loai"] != tc.loai || d.attr["loi"] == "" {
				t.Errorf("log = %+v, muốn Warn loai=%s và loi khác rỗng", d, tc.loai)
			}
			if strings.Contains(fmt.Sprint(d), bimat) || len(d.attr["loi"]) > 200 {
				t.Errorf("log chứa thân hay chuỗi lỗi quá dài: %+v", d)
			}
		})
	}
}

// Thông điệp V8 có surrogate lẻ (token là nửa đầu của emoji): envelope ghi
// "\udXXX" như JSON.stringify của Express, không phải U+FFFD của json.Marshal.
func TestMiddleware_MsgSurrogateLe_GhiNhuJSONStringify(t *testing.T) {
	r, _ := yeuCauThu(http.MethodPost, "application/json", []byte("{\"a\":\xf0\x9f\x98\x80}"))
	rec, goi, _ := goiMiddleware(r)
	esc := fmt.Sprintf("\\%c%04x", 'u', 0xd83d)
	mj := `"Unexpected token '` + esc + `', \"{\"a\":` + "\xf0\x9f\x98\x80" + `}\" is not valid JSON"`
	want := `{"success":false,"data":null,"msg":` + mj + `,"message":` + mj + `,"code":"BAD_REQUEST","statusCode":400,"correlationId":"unknown"}`
	if goi || rec.Code != 400 || rec.Body.String() != want {
		t.Errorf("%d %s\nmuốn 400 %s", rec.Code, rec.Body.String(), want)
	}
}

// GET và HEAD: không đọc thân, không parse (ID-020), From là undefined.
func TestMiddleware_GETHEAD_KhongDocThan(t *testing.T) {
	for _, m := range []string{http.MethodGet, http.MethodHead} {
		r, d := yeuCauThu(m, "application/json", []byte("{"))
		rec, goi, thay := goiMiddleware(r)
		if !goi || thay.Kieu() != KieuUndefined || d.n != 0 || rec.Header().Get("X-Correlation-ID") != "req-thu" {
			t.Errorf("%s: next gọi=%v From=%d đọc %d byte, header %v", m, goi, thay.Kieu(), d.n, rec.Header())
		}
	}
}

// Thành công: next nhận ctx mang Value; method khác GET/HEAD đều parse.
func TestMiddleware_ThanhCong_FromCoGiaTri(t *testing.T) {
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		r, _ := yeuCauThu(m, "application/json", []byte(`{"a":[1]}`))
		rec, goi, thay := goiMiddleware(r)
		a, _ := thay.Lay("a")
		if !goi || thay.Kieu() != KieuObject || a.Mang()[0].So() != 1 || rec.Header().Get("X-Correlation-ID") != "req-thu" {
			t.Errorf("%s: next gọi=%v From=%d", m, goi, thay.Kieu())
		}
	}
	if From(httptest.NewRequest(http.MethodPost, "/", nil).Context()).Kieu() != KieuUndefined {
		t.Errorf("From của ctx không qua Middleware phải là undefined")
	}
}

// Không phải JSON (urlencoded ID-023, text/plain, không Content-Type), hay
// Content-Length vượt trần ở identity: không đọc byte nào của thân.
func TestDoc_KhongDocThanKhiKhongCan(t *testing.T) {
	for _, tc := range []struct {
		ten, ct string
		than    []byte
		loi     bool
	}{
		{"urlencoded", "application/x-www-form-urlencoded", []byte("a=1"), false},
		{"text-plain", "text/plain", []byte("{"), false},
		{"khong-ct", "", []byte("{"), false},
		{"cham-phay-cuoi", "application/json;", []byte("{"), false},
		{"cl-qua-tran", "application/json", bytes.Repeat([]byte(" "), TranByte+1), true},
		{"charset-la", "application/json; charset=koi8-r", []byte("{}"), true},
		{"encoding-la", "application/json", []byte("{}"), true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			r, d := yeuCauThu(http.MethodPost, tc.ct, tc.than)
			if tc.ten == "encoding-la" {
				r.Header.Set("Content-Encoding", "compress")
			}
			v, err := Doc(r)
			if d.n != 0 || (err != nil) != tc.loi || v.Kieu() != KieuUndefined {
				t.Errorf("Doc = (%d, %v), đọc %d byte; muốn lỗi=%v, không đọc", v.Kieu(), err, d.n, tc.loi)
			}
			if tc.ten == "cl-qua-tran" && !errors.Is(err, errQuaLon) {
				t.Errorf("lỗi %v, muốn errQuaLon", err)
			}
		})
	}
}

// Trần 102400 tính sau giải nén và dừng giải ngay khi vượt: một "bom" gzip
// 50 MB số 0 không bị giải hết.
func TestDoc_GzipVuotTran_DungSom(t *testing.T) {
	var nen bytes.Buffer
	zw := gzip.NewWriter(&nen)
	_, _ = zw.Write(make([]byte, 50<<20))
	_ = zw.Close()
	r, d := yeuCauThu(http.MethodPost, "application/json", nen.Bytes())
	r.Header.Set("Content-Encoding", "gzip")
	_, err := Doc(r)
	if !errors.Is(err, errQuaLon) {
		t.Fatalf("Doc lỗi %v, muốn errQuaLon", err)
	}
	if d.n >= nen.Len() {
		t.Errorf("đọc hết %d/%d byte nén — phải dừng khi vượt trần", d.n, nen.Len())
	}
}

// Parse không đệ quy: 1 000 000 tầng mảng parse được (V8 cũng vậy, ngăn
// xếp nằm ở heap).
func TestParse_LongRatSau_KhongDeQuy(t *testing.T) {
	const n = 1_000_000
	v, err := Parse([]byte(strings.Repeat("[", n) + strings.Repeat("]", n)))
	if err != nil {
		t.Fatal(err)
	}
	for range n - 1 {
		v = v.Mang()[0]
	}
	if v.Kieu() != KieuMang || len(v.Mang()) != 0 {
		t.Fatalf("tầng trong cùng kiểu %d", v.Kieu())
	}
}

func TestLoiCuPhap_ErrorLaMsg(t *testing.T) {
	_, err := Parse([]byte("{"))
	var cp *LoiCuPhap
	if !errors.As(err, &cp) || err.Error() != cp.Msg || cp.Msg != "Expected property name or '}' in JSON at position 1 (line 1 column 2)" {
		t.Errorf("err = %v", err)
	}
}

// guiTho gửi request thô qua TCP tới srv, trả dòng trạng thái và thân.
func guiTho(t *testing.T, srv *httptest.Server, raw string) string {
	t.Helper()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// Đo spec §14 trên server net/http thật: "Content-Length: 0" ⇒ object rỗng
// (Nest {}), không Content-Length lẫn Transfer-Encoding ⇒ undefined (Nest
// undefined), chunked rỗng ⇒ object rỗng. net/http giữ header Content-Length
// mà client gửi, nên phân biệt được (không cần mở rộng ID-023).
func TestDoc_ContentLength0VaKhongThan_ServerThat(t *testing.T) {
	srv := httptest.NewServer(Middleware(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := From(r.Context())
		fmt.Fprintf(w, "kieu=%d keys=%d cl-header=%v cl=%d te=%v", v.Kieu(), len(v.Keys()),
			r.Header["Content-Length"], r.ContentLength, r.TransferEncoding)
	})))
	defer srv.Close()
	dau := "POST /api/v1/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nConnection: close\r\n"
	for _, tc := range []struct{ ten, raw, want string }{
		{"content-length-0", dau + "Content-Length: 0\r\n\r\n", "kieu=6 keys=0 cl-header=[0] cl=0 te=[]"},
		{"khong-than", dau + "\r\n", "kieu=0 keys=0 cl-header=[] cl=0 te=[]"},
		{"chunked-rong", dau + "Transfer-Encoding: chunked\r\n\r\n0\r\n\r\n", "kieu=6 keys=0 cl-header=[] cl=-1 te=[chunked]"},
	} {
		if got := guiTho(t, srv, tc.raw); got != tc.want {
			t.Errorf("%s: %s\nmuốn %s", tc.ten, got, tc.want)
		}
	}
}

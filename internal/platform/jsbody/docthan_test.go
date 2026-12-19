package jsbody

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// docRoiLoi trả hết b rồi lỗi err thay cho io.EOF (err = io.EOF: reader
// thường; io.ErrUnexpectedEOF: body của net/http khi client gửi thiếu so với
// Content-Length; lỗi khác: mạng, ReadTimeout).
type docRoiLoi struct {
	r   io.Reader
	err error
}

func (d *docRoiLoi) Read(p []byte) (int, error) {
	if n, err := d.r.Read(p); err != io.EOF {
		return n, err
	}
	return 0, d.err
}

func (d *docRoiLoi) Close() error { return nil }

// Đọc thân identity theo Content-Length (slice cấp đúng cỡ, không bộ đệm 32 KB
// của io.Copy) giữ nguyên kết quả của io.Copy ở mọi ca: chunked (không
// Content-Length), gzip/deflate, đúng và vượt trần, thân dài hay ngắn hơn khai
// báo, lỗi đọc trước và sau byte cuối. Doc và Middleware + From ra cùng kết
// quả.
func TestDoc_DocThanTheoContentLength_GiuKetQuaCu(t *testing.T) {
	json := []byte(`{"a":[1,2]}`)
	nenGzip := func(b []byte) []byte {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(b)
		_ = zw.Close()
		return buf.Bytes()
	}
	nenDeflate := func(b []byte) []byte {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write(b)
		_ = zw.Close()
		return buf.Bytes()
	}
	dungTran := append(bytes.Repeat([]byte(" "), TranByte-len(json)), json...)
	quaTran := append(bytes.Repeat([]byte(" "), TranByte+1-len(json)), json...)
	const (
		ok      = "ok"
		quaLon  = "qua-tran"
		docLoi  = "doc"
		rongObj = "object-rong"
	)
	for _, tc := range []struct {
		ten  string
		ce   string
		than []byte
		cl   int64     // r.ContentLength; -1 = chunked
		body io.Reader // nil ⇒ bytes.NewReader(than)
		muon string
		doc  int // số byte r.Body phải bị đọc; -1 = không kiểm
	}{
		{ten: "cl-dung", than: json, cl: int64(len(json)), muon: ok, doc: len(json)},
		{ten: "cl-0", than: nil, cl: 0, muon: rongObj, doc: 0},
		{ten: "cl-dung-tran", than: dungTran, cl: TranByte, muon: ok, doc: TranByte},
		{ten: "cl-qua-tran-khong-doc", than: quaTran, cl: TranByte + 1, muon: quaLon, doc: 0},
		{ten: "chunked", than: json, cl: -1, muon: ok, doc: len(json)},
		{ten: "chunked-rong", than: nil, cl: -1, muon: rongObj, doc: 0},
		{ten: "chunked-dung-tran", than: dungTran, cl: -1, muon: ok, doc: TranByte},
		{ten: "chunked-qua-tran", than: quaTran, cl: -1, muon: quaLon, doc: -1},
		{ten: "gzip", ce: "gzip", than: nenGzip(json), cl: -2, muon: ok, doc: -1},
		{ten: "gzip-qua-tran", ce: "gzip", than: nenGzip(quaTran), cl: -2, muon: quaLon, doc: -1},
		{ten: "deflate", ce: "deflate", than: nenDeflate(json), cl: -2, muon: ok, doc: -1},
		{ten: "deflate-qua-tran", ce: "deflate", than: nenDeflate(quaTran), cl: -2, muon: quaLon, doc: -1},
		// Request dựng tay (net/http cắt thân ở Content-Length): như io.Copy,
		// đọc tới io.EOF, trần vẫn tính trên số byte đọc được.
		{ten: "than-dai-hon-cl", than: json, cl: 3, muon: ok, doc: len(json)},
		{ten: "than-dai-hon-cl-qua-tran", than: quaTran, cl: 10, muon: quaLon, doc: -1},
		{ten: "than-ngan-hon-cl-eof", than: json, cl: 100, muon: ok, doc: len(json)},
		// Body của net/http khi client gửi thiếu: io.ErrUnexpectedEOF ⇒ lỗi đọc.
		{ten: "than-ngan-hon-cl-net-http", than: json, cl: 100,
			body: &docRoiLoi{r: bytes.NewReader(json), err: io.ErrUnexpectedEOF}, muon: docLoi, doc: -1},
		{ten: "loi-mang-sau-byte-cuoi", than: json, cl: int64(len(json)),
			body: &docRoiLoi{r: bytes.NewReader(json), err: errors.New("read tcp: i/o timeout")}, muon: docLoi, doc: -1},
		{ten: "loi-mang-giua-than", than: json, cl: int64(len(json)),
			body: &docRoiLoi{r: bytes.NewReader(json[:4]), err: errors.New("read tcp: connection reset")}, muon: docLoi, doc: -1},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			dung := func() (*http.Request, *demDoc) {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/x", nil)
				r.Header.Set("Content-Type", "application/json")
				switch {
				case tc.cl >= 0:
					r.Header.Set("Content-Length", strconv.FormatInt(tc.cl, 10))
					r.ContentLength = tc.cl
				case tc.cl == -1:
					r.TransferEncoding = []string{"chunked"}
					r.ContentLength = -1
				default: // nén: Content-Length là cỡ thân nén
					r.Header.Set("Content-Encoding", tc.ce)
					r.Header.Set("Content-Length", strconv.Itoa(len(tc.than)))
					r.ContentLength = int64(len(tc.than))
				}
				body := tc.body
				if body == nil {
					body = bytes.NewReader(tc.than)
				}
				d := &demDoc{r: body}
				r.Body = d
				return r, d
			}
			// lop: lớp kết quả; giá trị đọc được phải là {"a":[1,2]}.
			lop := func(nguon string, v Value, err error) string {
				switch {
				case err == nil && v.Kieu() == KieuObject && len(v.Keys()) == 0:
					return rongObj
				case err == nil:
					a, _ := v.Lay("a")
					if m := a.Mang(); len(m) != 2 || m[0].So() != 1 || m[1].So() != 2 {
						t.Errorf("%s: giá trị sai (kiểu %d)", nguon, v.Kieu())
					}
					return ok
				case errors.Is(err, errQuaLon):
					return quaLon
				}
				return loaiLoi(err)
			}
			kiem := func(nguon, got string, d *demDoc) {
				t.Helper()
				if got != tc.muon {
					t.Errorf("%s: %s, muốn %s", nguon, got, tc.muon)
				}
				if tc.doc >= 0 && d.n != tc.doc {
					t.Errorf("%s: đọc %d byte của r.Body, muốn %d", nguon, d.n, tc.doc)
				}
			}

			r, d := dung()
			v, err := Doc(r)
			kiem("Doc", lop("Doc", v, err), d)

			// Middleware: next nhận From; lỗi ⇒ 500 và loai ở dòng log Warn.
			r, d = dung()
			g := &ghiLogJS{}
			rec := httptest.NewRecorder()
			var vMw Value
			goi := false
			Middleware(slog.New(g))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				goi = true
				vMw = From(r.Context())
			})).ServeHTTP(rec, r)
			gotMw := "khong-log"
			switch {
			case goi:
				gotMw = lop("Middleware", vMw, nil)
			case rec.Code == 500 && len(g.dong) == 1:
				gotMw = g.dong[0].attr["loai"]
			}
			kiem("Middleware", gotMw, d)
		})
	}
}

// Server net/http thật, client khai Content-Length 20 nhưng chỉ gửi 6 byte rồi
// đóng chiều ghi: body trả io.ErrUnexpectedEOF ⇒ 500 "Internal server error"
// và đúng một dòng log Warn loai=doc, như bản io.Copy.
func TestMiddleware_ThanNganHonContentLength_ServerThat_500Doc(t *testing.T) {
	g := &ghiLogJS{}
	srv := httptest.NewServer(Middleware(slog.New(g))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "next")
	})))
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	raw := "POST /api/v1/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 20\r\n\r\n" + `{"a":1`
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	than, _ := io.ReadAll(resp.Body)
	muon := httpxtest.Loi(500, "Internal server error")
	if resp.StatusCode != 500 || string(than) != muon {
		t.Errorf("%d %s, muốn 500 %s", resp.StatusCode, than, muon)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.dong) != 1 || g.dong[0].attr["loai"] != "doc" || !strings.Contains(g.dong[0].attr["loi"], "unexpected EOF") {
		t.Errorf("log = %+v, muốn một dòng loai=doc, loi chứa unexpected EOF", g.dong)
	}
}

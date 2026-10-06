// Package jsbody là body-parser JSON của Express 5.2.1 / body-parser 2.2.2 mà
// NestJS đăng ký cho mọi request (spec SP2 §5.3; A4, A5, A16, A17):
// middleware cấp mux, parser mô phỏng JSON.parse của V8 (không đệ quy), thông
// điệp SyntaxError theo V8, kiểm strict của body-parser, charset, BOM,
// gzip/deflate và trần 100 kB sau giải nén. Middleware chỉ kiểm cú pháp (không
// dựng cây) và để byte thân vào context; From(ctx) dựng Value ở lần gọi đầu
// (Undefined khi không parse).
//
// Nest: express.json() rồi express.urlencoded({extended: true})
// (express-adapter.js:188-200, main.ts không bật rawBody). Go chỉ port phần
// JSON: thân urlencoded không parse (ID-023, QĐ4); charset utf-16/32/7 và
// Content-Encoding br trả 500 (ID-026). Mọi lỗi không phải SyntaxError ra 500
// "Internal server error" như Nest (routes-resolver.mapExternalException chỉ
// map SyntaxError/URIError; NB-038). Lỗi ở bước này không có
// X-Correlation-ID: ở Nest, body-parser chạy trước middleware correlation.
//
// Corpus: testdata/v8-json.jsonl sinh bằng scripts/probe/p-jsbody.mjs trên
// body-parser và JSON.parse thật của Node v24.15.0. Nest nâng Node thì sinh lại
// (spec §14).
package jsbody

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// TranByte là limit mặc định '100kb' của body-parser (bytes.parse ⇒ 102400),
// tính trên byte sau giải nén.
const TranByte = 102400

// LoiCuPhap là SyntaxError của body-parser: Msg là SyntaxError.message của V8
// (sau createStrictSyntaxError nếu là lỗi strict), dạng WTF-8 — thông điệp có
// thể chứa surrogate lẻ khi ngữ cảnh nguồn cắt đôi một cặp. Nest trả 400 với
// msg đó. Mọi lỗi khác của Doc ⇒ 500.
type LoiCuPhap struct{ Msg string }

func (e *LoiCuPhap) Error() string { return e.Msg }

var (
	// errQuaLon: PayloadTooLargeError (413, entity.too.large) — Content-Length
	// hay số byte đọc (sau giải nén) vượt TranByte.
	errQuaLon = errors.New("jsbody: thân vượt 102400 byte")
	// errCharset: UnsupportedMediaTypeError (415, charset.unsupported), gồm cả
	// charset utf-16/32/7 mà Nest giải còn Go không (ID-026).
	errCharset = errors.New("jsbody: charset không hỗ trợ")
	// errEncoding: UnsupportedMediaTypeError (415, encoding.unsupported), gồm
	// cả br mà Nest giải còn Go không (ID-026).
	errEncoding = errors.New("jsbody: Content-Encoding không hỗ trợ")
	// errGiaiNen: lỗi của zlib (Error status 400, không phải SyntaxError).
	errGiaiNen = errors.New("jsbody: giải nén lỗi")
)

// Doc = body-parser json() 2.2.2 của Express 5.2.1 cho một request (spec §5.3
// bảng), theo đúng thứ tự read() của lib/read.js:
//  1. không có thân (không Transfer-Encoding, không Content-Length) hay
//     Content-Type không phải application/json (type-is: không phân biệt hoa
//     thường, có tham số; header hỏng ⇒ không phải) ⇒ (Undefined, nil), không
//     đọc thân;
//  2. charset (vắng ⇒ utf-8) không bắt đầu bằng "utf-", hay không phải UTF-8
//     theo tên chuẩn hoá của iconv-lite ⇒ lỗi 500;
//  3. Content-Encoding (vắng hay rỗng ⇒ identity; nhiều dòng nối ", " như
//     Node; không phân biệt hoa thường) ngoài identity/gzip/deflate ⇒ 500;
//  4. identity và Content-Length > TranByte ⇒ 500 không đọc thân; đọc (sau giải
//     nén) quá TranByte ⇒ 500; nén hỏng ⇒ 500;
//  5. giải UTF-8 (maximal subpart), bỏ MỘT BOM đầu; chuỗi rỗng ⇒ object rỗng
//     (kể cả Content-Length: 0 và thân chỉ có BOM);
//  6. ký tự đầu (sau [ \t\n\r]) khác '{' và '[' ⇒ *LoiCuPhap của
//     createStrictSyntaxError; còn lại JSON.parse ⇒ Value hoặc *LoiCuPhap.
//
// Doc không xét method: Middleware bỏ qua GET/HEAD (ID-020). Doc đọc hết
// r.Body khi parse; khi không parse thì không chạm r.Body. Middleware chạy
// đúng các bước này nhưng bước 6 chỉ kiểm cú pháp (phanTichThan).
func Doc(r *http.Request) (Value, error) {
	b, co, err := docThan(r)
	if err != nil || !co {
		return Undefined, err
	}
	return phanTichThan(b, false)
}

// docThan: bước 1–4 của Doc — byte thân sau giải nén. co = false khi không có
// thân hay không phải JSON (r.Body không bị chạm).
//
// identity có Content-Length (≤ TranByte): thân đọc thẳng vào slice cấp đúng
// cỡ (gioiHan.docHet), không qua bộ đệm 32 KB của io.Copy — trước đây mọi POST
// JSON, kể cả 65 byte, cấp 32 KB. chunked (Content-Length chưa biết), gzip và
// deflate giữ io.Copy vào gioiHan.
func docThan(r *http.Request) (b []byte, co bool, err error) {
	if !coThan(r) {
		return nil, false, nil
	}
	loai, thamSo, ok := phanTichContentType(r.Header.Get("Content-Type"))
	if !ok || loai != "application/json" {
		return nil, false, nil
	}
	cs := thuongASCII(thamSo["charset"])
	if cs == "" {
		cs = "utf-8"
	}
	if !laCharsetUTF8(cs) {
		return nil, false, fmt.Errorf("%w: %q", errCharset, cs)
	}
	ce := thuongASCII(strings.Join(r.Header.Values("Content-Encoding"), ", "))
	if ce == "" {
		ce = "identity"
	}
	var buf gioiHan
	var body io.Reader = http.NoBody
	if r.Body != nil {
		body = r.Body
	}
	body = thanDanhDau{r: body}
	switch ce {
	case "identity":
		switch {
		case r.ContentLength > TranByte:
			return nil, false, errQuaLon
		case r.ContentLength >= 0:
			buf.b = make([]byte, 0, r.ContentLength+1)
			err = buf.docHet(body)
		default: // chunked
			_, err = io.Copy(&buf, body)
		}
	case "gzip":
		err = docGzip(body, &buf)
	case "deflate":
		err = docDeflate(body, &buf)
	default:
		return nil, false, fmt.Errorf("%w: %q", errEncoding, ce)
	}
	if err != nil {
		return nil, false, loiDoc(err)
	}
	return buf.b, true, nil
}

// phanTichThan: bước 5–6 của Doc trên byte thân đã đọc — giải UTF-8, bỏ một
// BOM, chuỗi rỗng ⇒ object rỗng, kiểm strict, JSON.parse. chiKiem
// (Middleware): cùng các bước và cùng máy trạng thái giaTri nhưng không dựng
// Value; lỗi trùng từng byte với chế độ dựng, Value luôn là Undefined.
func phanTichThan(b []byte, chiKiem bool) (Value, error) {
	s := giaiUTF8(b)
	if len(s) > 0 && s[0] == 0xFEFF {
		s = s[1:] // StripBOM của iconv-lite: đúng một BOM
	}
	if len(s) == 0 {
		if chiKiem {
			return Undefined, nil
		}
		return objectRong(), nil
	}
	if i := kyTuDau(s); i < 0 || (s[i] != '{' && s[i] != '[') {
		return Undefined, &LoiCuPhap{Msg: wtf8(loiStrict(s, i))}
	}
	p := &boPhanTich{s: s, chiKiem: chiKiem}
	v, ok := p.giaTri()
	if !ok {
		return Undefined, &LoiCuPhap{Msg: wtf8(p.msg)}
	}
	return v, nil
}

// coThan: typeis.hasBody — header Transfer-Encoding có mặt hay Content-Length
// là số. net/http chuyển Transfer-Encoding sang r.TransferEncoding và giữ
// header Content-Length khi client gửi, nên "Content-Length: 0" (có thân rỗng)
// khác "không có thân" (header vắng, r.ContentLength = 0). r.ContentLength ≠ 0
// phủ request dựng tay trong test (httptest.NewRequest không đặt header).
func coThan(r *http.Request) bool {
	return len(r.TransferEncoding) > 0 || r.ContentLength != 0 || len(r.Header["Content-Length"]) > 0
}

// kyTuDau: FIRST_CHAR_REGEXP — vị trí ký tự đầu không thuộc [ \t\n\r]; -1 khi
// chỉ có khoảng trắng.
func kyTuDau(s []uint16) int {
	for i, c := range s {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return i
		}
	}
	return -1
}

// loiThan là lỗi khi đọc r.Body (mạng, ReadTimeout, client ngắt), tách khỏi
// lỗi định dạng của zlib để log đúng loại (loaiLoi).
type loiThan struct{ err error }

func (e *loiThan) Error() string { return e.err.Error() }
func (e *loiThan) Unwrap() error { return e.err }

// thanDanhDau bọc r.Body: lỗi đọc khác io.EOF thành *loiThan; io.EOF giữ
// nguyên (flate/zlib đổi nó thành io.ErrUnexpectedEOF khi thân nén bị cụt).
type thanDanhDau struct{ r io.Reader }

func (t thanDanhDau) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		err = &loiThan{err: err}
	}
	return n, err
}

func loiDoc(err error) error {
	if errors.Is(err, errQuaLon) || errors.Is(err, errGiaiNen) {
		return err
	}
	return fmt.Errorf("jsbody: đọc thân: %w", err)
}

// gioiHan gom byte đã đọc (sau giải nén) và báo errQuaLon ngay khi vượt
// TranByte, như raw-body đếm `received` theo từng chunk.
type gioiHan struct{ b []byte }

func (g *gioiHan) Write(p []byte) (int, error) {
	if len(g.b)+len(p) > TranByte {
		return 0, errQuaLon
	}
	g.b = append(g.b, p...)
	return len(p), nil
}

// docHet = io.Copy(g, r) không bộ đệm trung gian: Read ghi thẳng vào phần
// trống của g.b, hết chỗ thì nới như append. Với g.b cấp sẵn Content-Length +
// 1 byte, cả thân nằm trong một lần cấp và byte dư cho lần Read cuối chỗ để
// thấy io.EOF mà không nới. Như io.Copy: đọc tới io.EOF chứ không dừng ở
// Content-Length — body của net/http tự cắt ở đó và trả io.ErrUnexpectedEOF
// khi client gửi thiếu; request dựng tay có thể dài hơn hay ngắn hơn khai báo.
// Cùng thứ tự lỗi với io.Copy + Write: vượt TranByte (errQuaLon) trước lỗi đọc
// của cùng lần Read. Không bao giờ gọi Read với slice rỗng.
func (g *gioiHan) docHet(r io.Reader) error {
	for {
		if len(g.b) == cap(g.b) {
			g.b = slices.Grow(g.b, 512)
		}
		n, err := r.Read(g.b[len(g.b):cap(g.b)])
		g.b = g.b[:len(g.b)+n]
		if len(g.b) > TranByte {
			return errQuaLon
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

type khoaCtx struct{}

// Middleware chạy body-parser cho mọi request có method khác GET và HEAD
// (GET giữ ID-020; OPTIONS đã được CORS trả 204 trước). Lỗi ⇒ gỡ
// X-Correlation-ID (CorrelationID của Base đã đặt) rồi *LoiCuPhap ⇒ 400 Msg,
// lỗi khác ⇒ 500 "Internal server error"; không gọi next nên không khớp route,
// không guard, không RateLimit. Thành công ⇒ next với ctx mang byte thân đã
// kiểm; From dựng Value khi handler cần. Đứng trước DecodeSegments ở buildMux
// (A16): Nest chạy body-parser trước lớp forRoutes('*').
//
// Middleware chỉ kiểm cú pháp, không dựng cây (chủ dự án chốt 2026-10-06,
// spec SP2 §18 mục 11): nó chạy trước auth và RateLimit cho mọi request khác
// GET/HEAD, kể cả path 404, mà cây Value của một thân 100 KB tốn tới 13 MB và
// 7 ms CPU; N request đồng thời giữ N cây dở dang. Bộ kiểm chỉ cấp byte thân
// cộng chuỗi UTF-16 tạm (≤ 3,5× cỡ thân, TestMiddleware_CapPhat_ChanHoiQuy).
// Lỗi 400/500 không đổi: bộ kiểm và parser dựng cây là một máy trạng thái
// (kiemCuPhap).
//
// Mỗi 500 log MỘT dòng Warn qua log (nil ⇒ slog.Default()) với loai
// (qua-tran, charset, encoding, zlib, doc — loaiLoi) và chuỗi lỗi ngắn
// (loiNgan), như ExceptionsHandler của Nest log "Unhandled exception". Không
// log thân hay byte thân; 400 SyntaxError không log.
func Middleware(log *slog.Logger) func(http.Handler) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			b, co, err := docThan(r)
			if err == nil && co {
				_, err = phanTichThan(b, true)
			}
			if err != nil {
				w.Header().Del("X-Correlation-ID")
				var cp *LoiCuPhap
				if errors.As(err, &cp) {
					ghiLoi(w, http.StatusBadRequest, cp.Msg)
				} else {
					log.WarnContext(r.Context(), "jsbody: body-parser lỗi ⇒ 500",
						slog.String("loai", loaiLoi(err)), slog.String("loi", loiNgan(err)))
					httpx.WriteErr(w, http.StatusInternalServerError, "Internal server error")
				}
				return
			}
			if co {
				r = r.WithContext(context.WithValue(r.Context(), khoaCtx{}, &thanLuoi{b: b}))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// loaiLoi phân loại lỗi 500 của Doc cho log: qua-tran (413 entity.too.large),
// doc (lỗi đọc r.Body), charset / encoding (415), zlib (giải nén hỏng); lỗi
// khác ⇒ doc.
func loaiLoi(err error) string {
	var lt *loiThan
	switch {
	case errors.Is(err, errQuaLon):
		return "qua-tran"
	case errors.As(err, &lt):
		return "doc"
	case errors.Is(err, errCharset):
		return "charset"
	case errors.Is(err, errEncoding):
		return "encoding"
	case errors.Is(err, errGiaiNen):
		return "zlib"
	}
	return "doc"
}

// loiNgan: chuỗi lỗi trên một dòng, tối đa 200 byte (cắt ở biên rune). Chuỗi
// lỗi của Doc chỉ mang giá trị header (charset, Content-Encoding) và thông
// điệp của zlib/net — không mang byte thân.
func loiNgan(err error) string {
	s := strings.ReplaceAll(err.Error(), "\n", "; ")
	if len(s) > 200 {
		i := 200
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i]
	}
	return s
}

// From trả Value của thân mà Middleware đã kiểm; Undefined khi middleware
// không chạy (GET/HEAD) hay thân không được parse (không có thân, không phải
// JSON). Value dựng ở lần gọi đầu trong request rồi được nhớ: các lần sau, kể
// cả từ goroutine khác, trả đúng cây đó mà không parse lại.
//
// Thân trong ctx đã qua bộ kiểm cùng máy trạng thái với parser dựng cây, nên
// dựng không thể lỗi. Nếu lỗi thì bất biến đó đã vỡ: From panic errBatBien
// (middleware.Recover ⇒ 500 và log Error có stack) ở mọi lần gọi, chứ không
// trả Undefined — Undefined biến một thân JSON hợp lệ thành "không có thân",
// handler trả response khác Nest (vd. lỗi validation) mà không ai thấy.
func From(ctx context.Context) Value {
	t, _ := ctx.Value(khoaCtx{}).(*thanLuoi)
	if t == nil {
		return Undefined
	}
	return t.giaTri()
}

// errBatBien: thân đã qua kiểm cú pháp ở Middleware mà dựng Value lỗi. Không
// mang thông điệp V8 (ngữ cảnh của nó là byte thân).
var errBatBien = errors.New("jsbody: thân đã qua kiểm cú pháp nhưng dựng Value lỗi (bộ kiểm lệch parser dựng cây)")

// thanLuoi là thân đã qua kiểm cú pháp, nằm trong ctx của request.
type thanLuoi struct {
	once sync.Once
	b    []byte // byte thân sau giải nén; bỏ sau khi dựng (Value không trỏ vào nó)
	v    Value
	hong bool // dựng lỗi: bất biến bị vỡ
}

func (t *thanLuoi) giaTri() Value {
	t.once.Do(func() {
		// hong đặt TRƯỚC khi dựng: nếu phanTichThan panic thì Once vẫn coi
		// là xong, và mọi lần gọi sau (kể cả goroutine đang chờ) phải panic
		// errBatBien chứ không lặng lẽ nhận Undefined.
		t.hong = true
		v, err := phanTichThan(t.b, false)
		t.v, t.hong, t.b = v, err != nil, nil
	})
	if t.hong {
		panic(errBatBien)
	}
	return t.v
}

// ghiLoi ghi envelope lỗi. Msg là UTF-8 hợp lệ ⇒ httpx.WriteErr như mọi lỗi
// khác. Msg có surrogate lẻ (WTF-8) ⇒ json.Marshal sẽ thay mỗi byte bằng
// U+FFFD, còn Express ghi bằng JSON.stringify ("\udXXX"): ghi tay cùng
// envelope để client parse ra đúng chuỗi của Nest.
func ghiLoi(w http.ResponseWriter, status int, msg string) {
	if utf8.ValidString(msg) {
		httpx.WriteErr(w, status, msg)
		return
	}
	var b bytes.Buffer
	b.WriteString(`{"success":false,"data":null,"msg":`)
	chuoiJSON(&b, msg)
	b.WriteByte('}')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}

// chuoiJSON ghi s (WTF-8) theo QuoteJSONString của JSON.stringify: escape ",
// \, ký tự điều khiển và surrogate lẻ (chữ hex thường); còn lại nguyên byte.
func chuoiJSON(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xF])
		case laSurrogateWTF8(s, i):
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			b.WriteString(`\u`)
			b.WriteByte(hex[u>>12])
			b.WriteByte(hex[u>>8&0xF])
			b.WriteByte(hex[u>>4&0xF])
			b.WriteByte(hex[u&0xF])
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
}

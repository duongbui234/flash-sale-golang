package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MirrorHeader là header đánh dấu bản mirror, giá trị là bí mật dùng chung
// với Go (SHADOW_MIRROR_SECRET) — spec §4.2. Trùng tên với mirror.Header của
// Go nhưng package proxy KHÔNG import internal/platform/mirror (luật 9: proxy
// không kéo gì của Go vào); cmd/api/router_test.go khoá hai hằng này bằng
// nhau.
const MirrorHeader = "X-Shadow-Mirror"

// MinMirrorSecretLen là độ dài tối thiểu (byte) của bí mật dấu mirror —
// spec §4.2 mục 4, cùng ngưỡng với config của cmd/api.
const MinMirrorSecretLen = 32

// correlationHeader là header correlation mà cả hai backend đọc nếu có
// (Nest: correlation-id.middleware.ts:10; Go: middleware.CorrelationID).
const correlationHeader = "X-Correlation-ID"

// conditionalHeaders là hai header quyết định req.fresh của Express, tức là
// quyết định Nest trả 304 thay cho thân đầy đủ — spec §5 P4.
var conditionalHeaders = []string{"If-None-Match", "If-Modified-Since"}

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. rule là
// NGUYÊN rule routes.yaml đã khớp lúc request tới: Rule.Match (mẫu, vd
// "GET /api/v1/products/{id}") để thống kê theo route, không theo URL cụ thể
// (spec §5 P6), và Rule.Spec để biết so thế nào (spec §11.5). Proxy không tra
// lại bảng, nên Reload chen giữa cũng không làm đọc nhầm Spec của bảng mới.
// diff của Proxy có thể là nil, nên mọi lời gọi p.diff.Compare phải qua
// nil-check trước.
//
// goResp là nil khi proxy đã chờ Nest nhưng KHÔNG mirror, chỉ báo để differ
// ghi một dòng: leg Nest lỗi (nest.Err khác nil, không có response Nest để
// so) thì dòng skip_nest_error; Nest trả 429 (S42) thì dòng skip_429 với
// goStatus 0.
//
// BoQuaSample báo một request GET/HEAD của rule shadow mà trường sample KHÔNG
// chọn (spec §12.B): proxy chuyển nó cho Nest như mode nest, không mirror và
// không chờ response, nên không có cặp nào để so. Differ ghi một dòng
// skip_sample để report đếm được số request đã bỏ qua.
type Differ interface {
	Compare(rule Rule, req *http.Request, nest, goResp *Captured)
	BoQuaSample(rule Rule, req *http.Request)
}

// Captured là bản chụp một response upstream (status/header/body) để đưa
// cho Differ so sánh — không phải *http.Response thật, vì response thật đã
// bị httptest.ResponseRecorder tiêu thụ vào bộ nhớ.
//
// Phía Go: Err khác nil (và Status/Header/Body rỗng) khi bản mirror sang Go
// không có response dùng được: ErrorHandler của reverse proxy phía Go chạy
// (Go chết, từ chối kết nối, hết mirrorTimeout trước khi có header), hoặc
// hết mirrorTimeout khi đang nhận thân.
//
// Phía Nest: Err khác nil khi ErrorHandler của reverse proxy phía Nest chạy
// (client huỷ, Nest sập, từ chối kết nối) — Status khi đó là 502 mà client
// nhận, thân rỗng — hoặc khi Nest đứt giữa thân (Status là status Nest đã
// gửi, Body là phần đã nhận). Không có bản mirror nào đi kèm (goResp nil).
type Captured struct {
	Status int
	Header http.Header
	Body   []byte
	Err    error
}

// maxMirrorBodyBytes chặn trên kích thước body được buffer vào RAM để bắn
// mirror sang Go. Chỉ áp dụng cho nhánh shadow, và nhánh shadow chỉ chạy
// với GET/HEAD (xem hard gate trong ServeHTTP) — về mặt ngữ nghĩa HTTP,
// GET/HEAD gần như luôn không mang body, nên một GET/HEAD với body vượt
// 1MiB gần chắc chắn là bất thường (client hỏng hoặc lạm dụng), không phải
// traffic thật. Ta không cần một giới hạn tinh vi hơn ở đây: nhánh mutation
// (POST/PUT/...) không bao giờ đi qua nhánh đọc body này — httputil.
// ReverseProxy stream thẳng, không buffer — nên upload lớn trên các route
// ghi vẫn không bị chặn hay tốn RAM thêm.
//
// Ngưỡng này được thực thi bằng cách kiểm tra r.ContentLength TRƯỚC KHI
// đụng vào r.Body (xem serveShadow) — KHÔNG đọc-rồi-Close()-rồi-cố-ghép-lại
// bằng MultiReader như bản trước đó từng làm. Bài học từ một bug thật
// (fix task-19): net/http đảm bảo Read() trên r.Body của server không bao
// giờ trả nhiều hơn r.ContentLength byte khi ContentLength đã biết
// (>= 0) — nên chỉ cần so sánh ContentLength là đủ để chặn trên bộ nhớ
// buffer, không cần io.LimitReader phòng thủ thêm; và quan trọng hơn,
// quyết định mirror-hay-không được chốt XONG trước khi có bất kỳ thao tác
// nào (đọc hay Close) chạm vào r.Body, nên nhánh "bỏ qua mirror" luôn có
// thể forward y nguyên r cho Nest — không có Body nào từng bị đụng vào để
// mà hỏng.
const maxMirrorBodyBytes = 1 << 20 // 1MiB

// defaultMirrorTimeout giới hạn thời gian goroutine mirror chờ Go trả lời —
// mirror không có client thật đang chờ, nhưng vẫn cần một trần để một Go
// service treo không làm rò rỉ goroutine vô thời hạn. Hết trần thì cặp đó
// là go_error (spec §6.2). New đặt Proxy.mirrorTimeout bằng giá trị này;
// test trong package rút ngắn nó.
const defaultMirrorTimeout = 10 * time.Second

type Proxy struct {
	table *Table
	nest  *httputil.ReverseProxy
	goRP  *httputil.ReverseProxy
	// mirrorRP chỉ phục vụ bản mirror ở mode shadow: cùng đích với goRP
	// nhưng Rewrite gắn MirrorHeader = bí mật (spec §4.2 mục 3).
	mirrorRP *httputil.ReverseProxy
	diff     Differ
	logger   *slog.Logger

	mirrorTimeout time.Duration

	// ngauNhien là nguồn ngẫu nhiên của trường sample (spec §12.B): trả một số
	// trong [0, 1), request được mirror khi số đó nhỏ hơn sample của rule. New
	// đặt rand.Float64 của math/rand/v2 (an toàn khi nhiều goroutine gọi cùng
	// lúc); test trong package thay bằng hàm tất định.
	ngauNhien func() float64

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
	// thoát — xem doc comment của Shutdown.
	wg sync.WaitGroup
}

// New dựng Proxy. mirrorSecret là bí mật dấu mirror (SHADOW_MIRROR_SECRET),
// bắt buộc dài tối thiểu MinMirrorSecretLen byte: thiếu thì không dựng,
// giống cmd/api không boot khi thiếu (spec §4.2 mục 4). Thông báo lỗi chỉ
// nêu độ dài, không bao giờ nêu giá trị.
//
// diff có thể là nil (chưa cài Differ); mọi đường gọi p.diff.Compare bên
// dưới đều nil-check trước.
func New(table *Table, nestURL, goURL, mirrorSecret string, diff Differ, logger *slog.Logger) (*Proxy, error) {
	if len(mirrorSecret) < MinMirrorSecretLen {
		return nil, fmt.Errorf("bí mật dấu mirror dài %d byte, cần tối thiểu %d", len(mirrorSecret), MinMirrorSecretLen)
	}
	n, err := url.Parse(nestURL)
	if err != nil {
		return nil, err
	}
	g, err := url.Parse(goURL)
	if err != nil {
		return nil, err
	}
	mirrorRP := newReverseProxy(g, mirrorSecret)
	mirrorRP.Transport = transportGhiLoiThan{base: http.DefaultTransport}
	mirrorRP.ErrorHandler = ghiLoiMirror
	// httputil tự log (qua ErrorLog, mặc định là log chuẩn ra stderr) các lỗi
	// không đi qua ErrorHandler: "read error during body copy", "suppressing
	// panic for copyResponse error in test"… Với bản mirror, goiMirror đã log
	// bằng slog và dòng go_error của differ mang lỗi — không in lặp ra stderr.
	mirrorRP.ErrorLog = log.New(io.Discard, "", 0)
	nestRP := newReverseProxy(n, "")
	nestRP.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		ghiLoiNest(logger, w, r, err)
	}
	return &Proxy{
		table:         table,
		nest:          nestRP,
		goRP:          newReverseProxy(g, ""),
		mirrorRP:      mirrorRP,
		diff:          diff,
		logger:        logger,
		mirrorTimeout: defaultMirrorTimeout,
		ngauNhien:     rand.Float64,
	}, nil
}

// loiMirror giữ lỗi của MỘT lần gọi mirror. mirrorRP dùng chung cho mọi
// request, nên lỗi đi theo context của chính lần gọi đó (khoá loiMirrorKey)
// chứ không qua field của Proxy. Chỉ goroutine đang gọi mirrorRP.ServeHTTP
// đọc và ghi nó, nên không cần khoá.
type loiMirror struct{ err error }

type loiMirrorKey struct{}

// ghiLoiMirror là ErrorHandler của mirrorRP: ghi lỗi vào loiMirror của lần
// gọi để goiMirror đưa vào Captured.Err. Không log ở đây: goiMirror log một
// lần, và dòng go_error của differ đã mang thông điệp lỗi.
func ghiLoiMirror(w http.ResponseWriter, r *http.Request, err error) {
	if l, ok := r.Context().Value(loiMirrorKey{}).(*loiMirror); ok {
		l.err = err
	}
	w.WriteHeader(http.StatusBadGateway)
}

// transportGhiLoiThan là Transport của mirrorRP (spec §11.5): bọc resp.Body
// để lỗi đọc thân (Go đứt giữa thân) được ghi vào loiMirror của lần gọi.
// ReverseProxy không gọi ErrorHandler cho lỗi lúc chép thân, và ctx của bản
// mirror không có http.ServerContextKey nên nó cũng không panic — chỉ dừng
// chép, để lại recorder với status 200 và thân cụt. Không bắt ở đây thì cặp
// đó ra "diff" (JSON hỏng) đổ cho Go thay vì go_error.
type transportGhiLoiThan struct{ base http.RoundTripper }

func (t transportGhiLoiThan) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if l, ok := req.Context().Value(loiMirrorKey{}).(*loiMirror); ok {
		resp.Body = &thanGhiLoi{ReadCloser: resp.Body, loi: l}
	}
	return resp, nil
}

// thanGhiLoi ghi lỗi Read ĐẦU TIÊN khác io.EOF vào loi, nếu lần gọi chưa có
// lỗi nào. Chỉ goroutine đang chạy mirrorRP.ServeHTTP đọc thân, nên không cần
// khoá (xem loiMirror).
type thanGhiLoi struct {
	io.ReadCloser
	loi *loiMirror
}

func (b *thanGhiLoi) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF && b.loi.err == nil {
		b.loi.err = fmt.Errorf("đọc thân response của Go: %w", err)
	}
	return n, err
}

// loiNestKey là khoá context mang *loiMirror cho leg Nest của nhánh shadow.
// Chỉ serveShadow gắn nó; ở mode nest thường không có khoá, ErrorHandler chỉ
// log và trả 502.
type loiNestKey struct{}

// ghiLoiNest là ErrorHandler của reverse proxy phía Nest. Client nhận y như
// ErrorHandler mặc định của httputil (502 thân rỗng); lỗi được log bằng slog
// thay cho "http: proxy error" của log chuẩn. Ở nhánh shadow, lỗi còn được
// ghi vào context của lần gọi để serveShadow biết leg Nest lỗi — khi đó KHÔNG
// mirror và differ ghi skip_nest_error (spec §6.2), không đổ lỗi cho Go.
func ghiLoiNest(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	if l, ok := r.Context().Value(loiNestKey{}).(*loiMirror); ok {
		l.err = err
	}
	logger.Warn("proxy sang Nest lỗi",
		slog.String("method", r.Method), slog.String("path", r.URL.Path),
		slog.String("error", err.Error()))
	w.WriteHeader(http.StatusBadGateway)
}

// forwardedHeaders là bốn header chuyển tiếp mà ReverseProxy (chế độ
// Rewrite) xoá khỏi request đi ra TRƯỚC khi gọi Rewrite (go doc
// httputil.ReverseProxy, Go 1.25).
var forwardedHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

// newReverseProxy là hàm dựng CHUNG cho mọi reverse proxy của Proxy: Nest,
// Go, và bản mirror (bản mirror đi qua reverse proxy phía Go) — spec §5 P1.
//
// Proxy đứng sau ingress và phải TRONG SUỐT (S8): Go lấy IP client là phần
// tử PHẢI NHẤT của X-Forwarded-For, nên proxy không được nối IP của chính
// nó vào như Director mặc định vẫn làm. Rewrite không nối gì, nhưng trước
// khi gọi Rewrite, net/http xoá forwardedHeaders và xoá các tham số query
// không parse được (vd chứa ";"), còn SetURL đổi Host sang host của target.
// Vì vậy phải chép lại cả ba thứ từ pr.In, nguyên văn:
//   - Host gốc (như NewSingleHostReverseProxy);
//   - chuỗi query gốc, kể cả phần Go không parse được mà Express thì có;
//   - từng dòng của mỗi header chuyển tiếp, đúng thứ tự, không gộp.
//
// slices.Clone: Rewrite không được sửa pr.In, nên Out không dùng chung mảng
// giá trị với In.
//
// CỐ Ý (S8): header chuyển tiếp được chép lại từ pr.In KỂ CẢ KHI client ghi
// chúng trong Connection (vd `Connection: X-Forwarded-For`). net/http đã xoá
// header hop-by-hop khỏi pr.Out, nhưng pr.In vẫn còn, nên bản chép lại sống
// sót — khác chế độ Director (ở đó removeHopByHopHeaders xoá XFF gốc, rồi
// XFF chỉ còn IP của peer, tức RemoteAddr). Proxy phải trong suốt với XFF mà
// ingress đặt: Go và Nest cùng lấy
// phần tử phải nhất, và XFF là thứ ingress kiểm soát, không phải client. Đừng
// "sửa" bằng cách lọc theo Connection mà không xét lại S8.
//
// Dấu mirror (spec §4.2 mục 2–3, §5 P2) cũng xử lý ở đây, tại bước CUỐI
// trước khi request rời proxy, nên không đường đi nào (kể cả nhánh shadow rơi
// về Nest) quên được: MirrorHeader client tự gửi LUÔN bị xoá, ở mọi reverse
// proxy; chỉ reverse proxy của bản mirror (mirrorSecret khác rỗng) gắn lại
// header với giá trị là bí mật.
func newReverseProxy(target *url.URL, mirrorSecret string) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			for _, h := range forwardedHeaders {
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = slices.Clone(v)
				}
			}
			pr.Out.Header.Del(MirrorHeader)
			if mirrorSecret != "" {
				pr.Out.Header.Set(MirrorHeader, mirrorSecret)
			}
		},
	}
}

// ServeHTTP tra bảng bằng r.URL.EscapedPath() (spec §11.3 P7): đúng chuỗi
// mà reverse proxy ghi vào request-line gửi xuống upstream, nên rule khớp
// trên cùng path mà Nest và Go sẽ route.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rule := p.table.Match(r.Method, r.URL.EscapedPath())
	switch rule.Mode {
	case ModeGo:
		p.goRP.ServeHTTP(w, r)

	case ModeShadow:
		p.serveShadow(w, r, rule)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
		p.nest.ServeHTTP(w, r)
	}
}

// serveShadow phục vụ request từ Nest và mirror sang Go; rule là rule đã
// khớp (kể cả Spec), chuyển nguyên cho Differ.
func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request, rule Rule) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
	// outbox row (spec §6.2). Đây là kiểm tra bằng CODE, không phải bằng
	// quy ước trong routes.yaml — dù routes.yaml có khai "shadow" cho một
	// POST (do nhầm hoặc do một điều chỉnh tương lai), nhánh này vẫn từ
	// chối mirror và chỉ phục vụ như ModeNest. Đừng nới điều kiện này ra.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		p.logger.Warn("bỏ qua mirror: chỉ mirror GET/HEAD",
			slog.String("method", r.Method), slog.String("path", r.URL.Path))
		p.nest.ServeHTTP(w, r)
		return
	}

	// Trường sample (spec §12.B): rule khai sample s < 1 thì chỉ mirror khoảng
	// s phần request. Quyết định ở ĐÂY, trước khi đọc body, trước khi gỡ header
	// điều kiện và sinh correlation id: request không được chọn đi đúng như
	// mode nest (Nest vẫn trả 304 được cho trình duyệt), Go không thấy gì, và
	// differ ghi một dòng skip_sample. Chốt GET/HEAD ở trên vẫn đứng trước:
	// mutation không bao giờ tới chỗ rút số.
	if !p.duocChon(rule) {
		if p.diff != nil {
			p.diff.BoQuaSample(rule, r)
		}
		p.nest.ServeHTTP(w, r)
		return
	}

	// Quyết định mirror-hay-không TRƯỚC KHI đụng vào r.Body — dựa trên
	// Content-Length đã khai báo, không phải bằng cách đọc rồi Close() rồi
	// cố ghép lại phần còn thiếu (đó chính là bug đã bị review bắt được:
	// Read trên một Body đã Close() luôn lỗi — http: invalid Read on
	// closed Body — làm ReverseProxy không forward được cho Nest và trả
	// 502 rỗng thẳng cho client, hỏng đúng con đường mà cả proxy này tồn
	// tại để không bao giờ được hỏng).
	//
	// ContentLength < 0 nghĩa là độ dài không biết trước lúc này (chunked/
	// Transfer-Encoding) — không thể biết trước có vượt ngưỡng hay không
	// mà không đọc hết, nên xử lý như vượt ngưỡng: bỏ mirror. Trong cả hai
	// trường hợp (vượt ngưỡng hoặc không xác định), r.Body CHƯA hề bị đụng
	// vào, nên forward thẳng r nguyên vẹn cho Nest — giống hệt khi không ở
	// shadow mode.
	if r.ContentLength < 0 || r.ContentLength > maxMirrorBodyBytes {
		p.logger.Warn("bỏ qua mirror: body vượt ngưỡng hoặc độ dài không xác định trước",
			slog.String("path", r.URL.Path),
			slog.Int64("content_length", r.ContentLength),
			slog.Int64("limit_bytes", int64(maxMirrorBodyBytes)))
		p.nest.ServeHTTP(w, r)
		return
	}

	// r.ContentLength đã trong ngưỡng, và net/http đảm bảo r.Body không
	// bao giờ yield nhiều hơn r.ContentLength byte (xem doc comment
	// maxMirrorBodyBytes) — io.ReadAll ở đây có chặn trên tự nhiên, không
	// cần LimitReader.
	body, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		// Content-Length hứa hẹn đủ nhưng đọc thật sự lỗi giữa chừng (kết
		// nối đứt, client gửi thiếu...) — lỗi tầng transport, không phải
		// lỗi của shadow mode: forward trực tiếp cũng sẽ gặp đúng lỗi này
		// khi ReverseProxy tự đọc body. Không mirror (không có body đáng
		// tin), và KHÔNG phục vụ tiếp với body cụt trong im lặng — báo lỗi
		// thẳng cho client.
		p.logger.Error("đọc body thất bại giữa chừng — không mirror, không phục vụ tiếp",
			slog.String("path", r.URL.Path), slog.String("error", err.Error()))
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	// Từ đây request CHẮC CHẮN được mirror. Làm việc trên bản sao của r
	// (handler không sửa request nhận vào), và chuẩn bị nó TRƯỚC khi clone
	// bản mirror, để Nest và Go nhận cùng một request:
	//   - P3: chưa có X-Correlation-ID thì sinh "req-<uuid>" (cùng định dạng
	//     hai backend tự sinh), để dòng kết quả của differ nối được với log
	//     của cả hai phía;
	//   - P4: gỡ If-None-Match / If-Modified-Since, để Nest không trả 304
	//     (Go không phát ETag — S5). Cái giá: trong lúc route đang shadow,
	//     trình duyệt nhận 200 đủ thân thay cho 304 (ID-007).
	// Cả hai chỉ áp dụng khi mirror: nhánh rơi về Nest ở trên giữ nguyên
	// request như mode nest.
	r = r.Clone(r.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	if r.Header.Get(correlationHeader) == "" {
		r.Header.Set(correlationHeader, "req-"+uuid.NewString())
	}
	for _, h := range conditionalHeaders {
		r.Header.Del(h)
	}

	// GIỚI HẠN ĐÃ BIẾT, CHƯA SỬA (sẽ cắn ở SP6 — realtime/Engine.IO):
	// httptest.ResponseRecorder KHÔNG triển khai http.Hijacker (và cũng
	// không Flusher theo nghĩa streaming tới client). Chế độ shadow vì thế
	// KHÔNG phục vụ được WebSocket upgrade hay long-polling/SSE: upstream
	// gọi Hijack() sẽ nhận http.ErrNotSupported, và một response streaming
	// bị gom trọn vào bộ nhớ rồi mới ghi ra một lần.
	//
	// Không sửa trong SP0 là CÓ CHỦ Ý: route realtime hiện đi thẳng chế độ
	// "nest" (không shadow) theo routes.yaml, nên chưa có gì hỏng. SP6 nếu
	// muốn shadow chúng thì phải thay recorder này bằng một ResponseWriter
	// vừa ghi thẳng ra w vừa tee sang buffer, và tự forward Hijack/Flush.
	var loiN loiMirror
	nestRec := httptest.NewRecorder()
	p.goiNestShadow(w, nestRec, r.WithContext(context.WithValue(r.Context(), loiNestKey{}, &loiN)), rule)

	copyTo(w, nestRec)

	// Leg Nest lỗi (client huỷ, Nest sập, từ chối kết nối): không có response
	// Nest để so, nên KHÔNG mirror — một cặp nest=502/go=200 sẽ thành "diff"
	// đổ cho Go và làm trượt cổng cắt route. Differ ghi skip_nest_error, report
	// không tính (spec §6.2).
	if loiN.err != nil {
		if p.diff != nil {
			p.diff.Compare(rule, r,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes(), Err: loiN.err},
				nil)
		}
		return
	}

	// Nest trả 429 (RateLimit hay TokenBucket của Nest từ chối): KHÔNG mirror
	// (S42). Bản mirror bỏ qua RateLimit và TokenBucket (S3), nên Go sẽ chạy
	// đủ handler — ES, FTS, breaker — cho một request mà Nest đã từ chối: tốn
	// tải vô ích, và luồng vào breaker của Go lệch khỏi Nest. Cặp này vốn
	// không so được (luật 2 của §6.2), nên differ ghi skip_429 với goStatus 0,
	// không đợi Go. Áp mọi rule.
	if nestRec.Code == http.StatusTooManyRequests {
		if p.diff != nil {
			p.diff.Compare(rule, r,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				nil)
		}
		return
	}

	// Bản sao cho Go chạy nền; client KHÔNG BAO GIỜ thấy response này —
	// nó chỉ tồn tại để Differ so sánh. Clone từ r đã chuẩn bị ở trên (P3,
	// P4) nên Nest và Go nhận cùng một request; leg Nest không sửa r.
	mirror := r.Clone(context.WithoutCancel(r.Context()))
	mirror.Body = io.NopCloser(bytes.NewReader(body))
	mirror.RequestURI = ""

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() {
			if rec := recover(); rec != nil {
				p.logger.Error("mirror panic", slog.Any("error", rec))
			}
		}()
		goResp := p.goiMirror(mirror)
		if goResp.Err != nil {
			p.logger.Warn("mirror sang Go lỗi",
				slog.String("rule", rule.Match), slog.String("path", mirror.URL.Path),
				slog.String("error", goResp.Err.Error()))
		}
		if p.diff != nil {
			p.diff.Compare(rule, mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				goResp)
		}
	}()
}

// duocChon cho biết trường sample có chọn request này để mirror không. Rule
// không khai sample (0) hay khai 1 thì luôn chọn và KHÔNG rút số; còn lại rút
// đúng một số u ∈ [0, 1) và chọn khi u < sample.
func (p *Proxy) duocChon(rule Rule) bool {
	if rule.Sample == 0 || rule.Sample >= 1 {
		return true
	}
	return p.ngauNhien() < rule.Sample
}

// loiNestDutGiuaThan là lý do của dòng skip_nest_error khi leg Nest đứt giữa
// thân (spec §11.5).
var loiNestDutGiuaThan = errors.New("nest đứt giữa thân")

// goiNestShadow chạy leg Nest của nhánh shadow vào nestRec. Request mang ctx
// của server (http.ServerContextKey), nên khi Nest đứt giữa thân,
// ReverseProxy panic(http.ErrAbortHandler). Khi đó: ghi một dòng
// skip_nest_error, chép phần đã nhận ra w, rồi panic(http.ErrAbortHandler)
// lại để client bị cắt kết nối y như ở mode nest — nuốt panic sẽ trả client
// một response cụt như thể thành công. Không mirror: không có response Nest
// trọn vẹn để so. Panic khác thì panic lại nguyên, không ghi gì.
func (p *Proxy) goiNestShadow(w http.ResponseWriter, nestRec *httptest.ResponseRecorder, r *http.Request, rule Rule) {
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler {
			p.logger.Warn("nest đứt giữa thân — không mirror",
				slog.String("rule", rule.Match), slog.String("path", r.URL.Path))
			if p.diff != nil {
				p.diff.Compare(rule, r,
					&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes(), Err: loiNestDutGiuaThan},
					nil)
			}
			copyTo(w, nestRec)
		}
		panic(rec)
	}()
	p.nest.ServeHTTP(nestRec, r)
}

// goiMirror gửi bản mirror sang Go, trần thời gian p.mirrorTimeout, và chụp
// response. Captured.Err khác nil (không status, không thân) khi:
//   - ErrorHandler của mirrorRP chạy: Go chết, từ chối kết nối, hoặc hết giờ
//     trước khi Go trả header;
//   - đọc thân lỗi: Go đứt giữa thân (transportGhiLoiThan ghi lỗi), hoặc
//     hết giờ khi đang nhận thân. ReverseProxy KHÔNG gọi ErrorHandler cho
//     lỗi lúc chép thân, chỉ dừng chép, nên recorder giữ status 200 và một
//     thân cụt. Không bắt ca này thì cặp đó thành "diff" (JSON hỏng) thay
//     cho go_error.
func (p *Proxy) goiMirror(mirror *http.Request) *Captured {
	var loi loiMirror
	ctx, cancel := context.WithTimeout(
		context.WithValue(context.Background(), loiMirrorKey{}, &loi), p.mirrorTimeout)
	defer cancel()
	rec := httptest.NewRecorder()
	p.mirrorRP.ServeHTTP(rec, mirror.WithContext(ctx))
	if loi.err == nil && ctx.Err() != nil {
		loi.err = fmt.Errorf("hết %s khi đang nhận thân response của Go: %w", p.mirrorTimeout, ctx.Err())
	}
	if loi.err != nil {
		return &Captured{Err: loi.err}
	}
	return &Captured{Status: rec.Code, Header: rec.Header().Clone(), Body: rec.Body.Bytes()}
}

// Shutdown chờ (bounded bởi ctx) các goroutine mirror đang bay dở kết thúc.
// Chúng không ảnh hưởng gì tới client — response thật đã được ghi và trả
// xong trước khi goroutine mirror được spawn — nên bị giết ngang lúc tiến
// trình thoát không làm hỏng bất kỳ request nào đang phục vụ. Lý do vẫn nên
// gọi Shutdown: (1) một Go service treo trong mirrorTimeout không nên kéo
// dài quá trình tắt máy vô thời hạn — ctx ở đây chặn trên; (2) Differ ghi
// mỗi cặp một dòng vào test/shadow/results.jsonl — cho mirror một cơ hội
// chạy xong thay vì bị cắt ngang giữa chừng giúp không mất dòng kết quả của
// những cặp đang bay.
func (p *Proxy) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		p.logger.Info("mirror goroutines đã xong")
	case <-ctx.Done():
		p.logger.Warn("hết hạn chờ mirror goroutines, thoát dù còn request mirror đang bay")
	}
}

func copyTo(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
	for k, vs := range rec.Header() {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

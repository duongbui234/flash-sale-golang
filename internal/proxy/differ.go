// internal/proxy/differ.go
package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Result là MỘT dòng của test/shadow/results.jsonl: kết quả so một cặp
// response Nest/Go (spec §6.1). Differ ghi mọi cặp, kể cả cặp khớp, để báo
// cáo (test/shadow/report) đếm được số cặp đã so theo từng rule; request mà
// trường sample không chọn cũng có một dòng, outcome skip_sample (§12.B).
type Result struct {
	TS            string   `json:"ts"`            // UTC, dạng 2006-01-02T15:04:05.000Z (lấy từ platform/clock)
	Rule          string   `json:"rule"`          // mẫu rule routes.yaml đã khớp (Rule.Match)
	Method        string   `json:"method"`        // method của request
	URI           string   `json:"uri"`           // path + query như request gửi tới
	CorrelationID string   `json:"correlationId"` // X-Correlation-ID dùng chung cho Nest và bản mirror (P3)
	NestStatus    int      `json:"nestStatus"`    // status Nest trả (cũng là status client nhận); 0 khi outcome là skip_sample (proxy không chờ response)
	GoStatus      int      `json:"goStatus"`      // status Go trả; 0 khi không có response Go: go_error, skip_nest_error, skip_sample, và skip_429 khi Nest trả 429 (proxy không mirror, S42)
	Outcome       string   `json:"outcome"`       // một trong các hằng Outcome* (spec §6.2)
	Diffs         []string `json:"diffs"`         // các đường lệch; với go_error/skip_nest_error là thông điệp lỗi; luôn là mảng, không null
}

// Giá trị của Result.Outcome — spec §6.2.
const (
	OutcomeMatch        = "match"
	OutcomeDiff         = "diff"
	OutcomeDiffVolatile = "diff_volatile" // mọi lệch là giá trị lá ở đường volatile của rule (spec §11.5)
	OutcomeSkip429      = "skip_429"
	OutcomeSkip304      = "skip_304"
	OutcomeGoError      = "go_error"
	// OutcomeSkipNestError: leg Nest lỗi (ErrorHandler của reverse proxy
	// phía Nest chạy — client huỷ, Nest sập, từ chối kết nối). Không có
	// response Nest để so nên proxy KHÔNG mirror; report không tính dòng này
	// vào ngưỡng (spec §6.2, §6.3).
	OutcomeSkipNestError = "skip_nest_error"
	// OutcomeSkipSample: trường sample của rule không chọn request này (spec
	// §12.B). Request đi như mode nest, không có bản mirror nên không có cặp
	// để so; report hiện riêng, không tính vào ngưỡng.
	OutcomeSkipSample = "skip_sample"
)

// tsLayout: mili giây và hậu tố "Z", cùng dạng Date.prototype.toISOString()
// của JS. Chỉ đúng khi thời điểm đã ở UTC (Compare gọi .UTC() trước).
const tsLayout = "2006-01-02T15:04:05.000Z"

// JSONDiffer so response NestJS với response Go: CÓ CẤU TRÚC ở tầng object,
// TUYỆT ĐỐI ở giá trị lá (spec §6.3). Không so byte — thứ tự key hai bên khác
// nhau là bình thường và vô hại với người tiêu thụ: Go encoding/json xuất
// theo thứ tự field struct, JS xuất theo thứ tự gán. So byte thô sẽ đỏ ở
// MỌI response ngay từ ngày đầu, và một differ luôn đỏ là một differ không
// ai buồn đọc — tức là coi như không có differ.
//
// Ba judgement call cố ý (xem docs/ignore-list.md và task-21-report.md để
// biết lý do đầy đủ):
//  1. Status lệch được BÁO CHUNG với body, không short-circuit — cả hai
//     phía đều thường trả JSON dù lệch status (vd. 200 vs 404 nhưng cả hai
//     đều có envelope {success,msg,data}), nên phần thân vẫn đáng so để
//     thấy lệch nằm ở đâu, không chỉ lệch số status.
//  2. Header KHÔNG được so trong differ sống. Toàn bộ tập header "đáng so"
//     (bảo mật, content-type tĩnh) đã có contract test riêng (Task 8) so
//     với golden; phần còn lại (Date, X-Correlation-Id, Content-Length,
//     Connection, Keep-Alive, ETag, Set-Cookie, X-RateLimit-*) đúng là tập
//     "volatile" mà scripts/capture-golden.sh đã phải lọc ra ở tầng golden
//     — differ sống gặp đúng vấn đề đó với cường độ cao hơn (mỗi request
//     một correlation ID mới, một Date mới), nên so header ở đây chỉ tạo
//     nhiễu chứ không thêm tín hiệu.
//  3. JSON hỏng: nếu CẢ HAI bên đều không phải JSON hợp lệ, so byte thô
//     (không có "lá" nào để so có cấu trúc); nếu CHỈ MỘT bên hỏng, luôn là
//     diff — một bên trả được JSON còn bên kia thì không đã là một khác
//     biệt hành vi nghiêm trọng, không cần so tiếp gì thêm để biết nó tệ.
//     Thông báo NÊU RÕ bên nào hỏng, không chỉ nói "một bên" — người đọc
//     log cần biết nhìn vào backend nào.
//
// R-41 — cam kết CÓ và KHÔNG CÓ của phép so số (áp dụng từ khi decode dùng
// json.Decoder.UseNumber() thay vì json.Unmarshal mặc định):
//
//   - CÓ: so số theo ĐÚNG LITERAL xuất hiện trên wire (chuỗi chữ số gốc,
//     dạng json.Number), không quy về float64 trước. "1.0" và "1" — hai
//     literal khác nhau — LÀ diff, dù cùng giá trị toán học; số nguyên vượt
//     phạm vi biểu diễn chính xác của float64 (2^53, xem BigInt của
//     outbox_events/inventory_ledger) không còn bị hai giá trị khác nhau
//     làm tròn trùng nhau rồi lọt lưới.
//
//   - KHÔNG: differ này KHÔNG chuẩn hoá số học — nó không biết "1e2" và
//     "100" là cùng một số, không biết "-0" và "0" là cùng một số. Nếu một
//     trong hai backend đổi cách format một số hợp lệ về mặt toán học nhưng
//     khác chữ, đó sẽ là một diff nhìn thấy được. Hướng đánh đổi này là CỐ
//     Ý: một diff giả (thấy được, dễ loại bỏ bằng mắt) an toàn hơn một diff
//     bị bỏ sót (vô hình, không ai biết để mà loại bỏ) — đặc biệt đúng với
//     công cụ quyết định route nào được cắt sang Go.
//
//     Về mức độ hay gặp của diff giả đó: với các giá trị float64 HỮU HẠN
//     KHÁC KHÔNG, Go (strconv.FormatFloat 'g'/-1) và JS (Number.prototype.
//     toString) đều dùng thuật toán "chuỗi thập phân ngắn nhất round-trip"
//     nên cùng một giá trị cho cùng một chuỗi.
//
//     NGOẠI LỆ ĐÃ BIẾT — SỐ KHÔNG ÂM. `encoding/json` của Go xuất -0.0 là
//     "-0"; `JSON.stringify` của JS xuất cùng giá trị đó là "0" (JS
//     stringify số 0 không dấu, theo Number::toString của ECMA-262). Hai
//     literal khác nhau ⇒ differ sẽ BÁO DIFF cho hai giá trị bằng nhau về
//     mặt IEEE-754.
//
//     Bản trước của comment này khẳng định "đã verify thực nghiệm" rằng hai
//     bên LUÔN ra cùng chuỗi. Khẳng định đó SAI, và thí nghiệm ấy không thể
//     đã kiểm được ca này: một hằng `-0.0` viết trong nguồn Go bị compiler
//     hằng-gấp (constant folding) về +0 ngay lúc biên dịch, nên muốn tạo ra
//     -0 thật phải đi qua một phép tính runtime (vd. math.Copysign(0, -1)
//     hoặc 0 * -1 với biến). Chỉ có phần khẳng định BẰNG CHỨNG là sai; HÀNH
//     VI của differ không đổi và vẫn đúng ý đồ (báo dư còn hơn bỏ sót).
//
//     Thực tế ảnh hưởng: gần như bằng không với hệ này — tiền đi qua
//     NUMERIC/decimal (chuỗi, không phải float), và -0 chỉ sinh ra từ phép
//     tính float. Ghi lại ở đây để khi nó xảy ra, người đọc log nhận ra
//     ngay đây là diff giả đã biết chứ không phải một sai lệch thật.
type JSONDiffer struct {
	mu     sync.Mutex
	out    io.Writer
	ignore map[string]bool
	now    func() time.Time // clock.NowUTC; test thay bằng đồng hồ cố định
}

// NewDiffer nhận danh sách đường JSON bỏ qua, dạng "data.serverTime".
// MỖI mục trong danh sách phải có lý do ghi ở docs/ignore-list.md — đây là
// chỗ dễ nhất để âm thầm che một lỗi thật.
func NewDiffer(out io.Writer, ignore []string) *JSONDiffer {
	m := make(map[string]bool, len(ignore))
	for _, p := range ignore {
		m[p] = true
	}
	return &JSONDiffer{out: out, ignore: m, now: clock.NowUTC}
}

// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
// cặp, kể cả cặp khớp: một file kết quả không có dòng nào nghĩa là "chưa so
// cặp nào", không phải "đã so và khớp". rule là rule routes.yaml đã khớp
// (xem Differ); dòng kết quả ghi mẫu rule.Match. goResp nil khi proxy không
// mirror: leg Nest lỗi (nest.Err khác nil) thì dòng ghi ra là skip_nest_error,
// Nest trả 429 thì skip_429 (S42); cả hai có goStatus 0.
func (d *JSONDiffer) Compare(rule Rule, req *http.Request, nest, goResp *Captured) {
	if goResp == nil {
		goResp = &Captured{}
	}
	res := Result{
		TS:            d.now().UTC().Format(tsLayout),
		Rule:          rule.Match,
		Method:        req.Method,
		URI:           req.URL.RequestURI(),
		CorrelationID: req.Header.Get(correlationHeader),
		NestStatus:    nest.Status,
		GoStatus:      goResp.Status,
	}
	res.Outcome, res.Diffs = d.phanLoai(rule.Spec, nest, goResp)
	d.ghi(res)
}

// BoQuaSample cài Differ: ghi MỘT dòng outcome skip_sample cho request mà
// trường sample của rule không chọn (spec §12.B). Proxy gọi hàm này trước khi
// chuyển request cho Nest và không chờ response, nên nestStatus và goStatus là
// 0. correlationId là header client gửi (có thể rỗng): nhánh này không sinh id,
// như mode nest.
func (d *JSONDiffer) BoQuaSample(rule Rule, req *http.Request) {
	d.ghi(Result{
		TS:            d.now().UTC().Format(tsLayout),
		Rule:          rule.Match,
		Method:        req.Method,
		URI:           req.URL.RequestURI(),
		CorrelationID: req.Header.Get(correlationHeader),
		Outcome:       OutcomeSkipSample,
		Diffs:         []string{},
	})
}

// ghi viết một dòng Result (JSON Lines) ra out, dưới khoá.
func (d *JSONDiffer) ghi(res Result) {
	line, err := json.Marshal(res)
	if err != nil {
		// Không thể xảy ra với Result (chỉ string/int/[]string), nhưng nếu
		// có thì ghi một dòng lỗi thay vì im lặng nuốt: báo cáo sẽ từ chối
		// dòng này (không có outcome hợp lệ) và báo to.
		line = []byte(fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
			res.Rule, res.Method, res.URI, err))
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.out.Write(append(line, '\n'))
}

// phanLoai áp luật phân loại của spec §6.2, xét theo thứ tự, luật đầu tiên
// đúng thì thắng. Diffs trả về luôn khác nil (JSON "[]" chứ không "null").
//
//  0. Leg Nest lỗi (nest.Err: ErrorHandler của reverse proxy phía Nest chạy —
//     client huỷ, Nest sập, từ chối kết nối) → skip_nest_error; diffs mang
//     thông điệp lỗi. Xét TRƯỚC go_error: không có response Nest thì proxy
//     không mirror, không có gì để so và không được đổ lỗi cho Go. Report
//     không tính dòng này vào ngưỡng.
//  1. Mirror lỗi (Captured.Err: ErrorHandler của reverse proxy phía Go chạy,
//     hoặc hết mirrorTimeout) → go_error; diffs mang thông điệp lỗi. Chỉ xảy
//     ra khi leg Nest thành công.
//  2. Nest hoặc Go trả 429 → skip_429: request mirror không qua rate limit
//     (S3), nên cặp này không so được. Nest trả 429 thì proxy không mirror
//     (S42): goResp nil, goStatus 0.
//  3. Nest trả 304 → skip_304: lưới an toàn, vì proxy đã gỡ header điều kiện
//     (P4).
//  4. Không có diff → match.
//  5. Mọi lệch là giá trị lá cùng kiểu JSON (Kind gia-tri) tại đường thuộc
//     spec.Volatile → diff_volatile. Mất key, lệch kiểu, lệch độ dài, phần
//     tử không có cặp hay lệch status KHÔNG BAO GIỜ volatile (spec §11.5).
//  6. Còn lại → diff.
func (d *JSONDiffer) phanLoai(spec *CompareSpec, nest, goResp *Captured) (string, []string) {
	switch {
	case nest.Err != nil:
		return OutcomeSkipNestError, []string{"nest: " + nest.Err.Error()}
	case goResp.Err != nil:
		return OutcomeGoError, []string{"go: " + goResp.Err.Error()}
	case nest.Status == http.StatusTooManyRequests || goResp.Status == http.StatusTooManyRequests:
		return OutcomeSkip429, []string{}
	case nest.Status == http.StatusNotModified:
		return OutcomeSkip304, []string{}
	}
	ds := d.soSanh(spec, nest, goResp)
	if len(ds) == 0 {
		return OutcomeMatch, []string{}
	}
	diffs := make([]string, len(ds))
	volatile := true
	for i, l := range ds {
		diffs[i] = l.String()
		volatile = volatile && l.Kind == lechGiaTri && spec.laVolatile(l.Path)
	}
	if volatile {
		return OutcomeDiffVolatile, diffs
	}
	return OutcomeDiff, diffs
}

// Kind của một lệch (spec §11.5). Chỉ lechGiaTri mới có thể là volatile.
const (
	lechGiaTri   = "gia-tri"   // lá cùng kiểu JSON, khác giá trị
	lechKieu     = "kieu"      // khác kiểu JSON; cả thân không phải JSON
	lechThieuKey = "thieu-key" // Go thiếu key
	lechThuaKey  = "thua-key"  // Go thừa key
	lechDoDai    = "do-dai"    // độ dài mảng lệch
	lechPhanTu   = "phan-tu"   // mảng unordered: phần tử không có cặp, hoặc thứ tự nhóm by lệch
	lechStatus   = "status"    // status lệch
)

// lech là một chỗ lệch giữa hai response. Path là đường CỤ THỂ (chỉ số mảng
// thật, "" là gốc); lệch status có Path "status", thân không phải JSON có
// Path "body".
type lech struct {
	Path string
	Kind string
	Msg  string
}

// String là dạng ghi vào Result.Diffs: "<path>: <msg>", như lát 1a.
func (l lech) String() string {
	return at(l.Path) + ": " + l.Msg
}

// soSanh so status và thân của một cặp theo spec (nil: so như lát 1a), trả
// các lệch đã sắp xếp theo String() (nil khi khớp).
func (d *JSONDiffer) soSanh(spec *CompareSpec, nest, goResp *Captured) []lech {
	var ds []lech

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		ds = append(ds, lech{"status", lechStatus, fmt.Sprintf("nest=%d go=%d", nest.Status, goResp.Status)})
	}

	nv, nErr := decodeJSON(nest.Body)
	gv, gErr := decodeJSON(goResp.Body)
	switch {
	case nErr != nil && gErr != nil:
		// Judgement call 3a: cả hai đều không phải JSON — không có gì để so
		// có cấu trúc, lùi về so byte thô. Kind kieu: không phải lệch lá
		// JSON nên không bao giờ volatile.
		if string(nest.Body) != string(goResp.Body) {
			ds = append(ds, lech{"body", lechKieu, "cả hai không phải JSON, byte khác nhau"})
		}
	case nErr != nil:
		// Judgement call 3b: nest hỏng, go không — nêu rõ bên nào để người
		// đọc log biết nhìn vào backend nào.
		ds = append(ds, lech{"body", lechKieu, fmt.Sprintf("nest không phải JSON hợp lệ (%v), go thì có", nErr)})
	case gErr != nil:
		ds = append(ds, lech{"body", lechKieu, fmt.Sprintf("go không phải JSON hợp lệ (%v), nest thì có", gErr)})
	default:
		ds = append(ds, d.walk(spec, "", nv, gv)...)
	}

	sort.Slice(ds, func(i, j int) bool { return ds[i].String() < ds[j].String() })
	return ds
}

// decodeJSON parse data thành any, GIỮ NGUYÊN literal số gốc trên wire
// (json.Number, bản chất là string) thay vì để json.Unmarshal quy về
// float64 — xem R-41 trong doc comment JSONDiffer. Yêu cầu TOÀN BỘ data là
// đúng MỘT giá trị JSON, không có rác thừa ở cuối: json.Decoder.Decode một
// mình chỉ đọc giá trị JSON ĐẦU TIÊN rồi dừng, ÂM THẦM bỏ qua phần còn lại
// của data — khác với json.Unmarshal (validate toàn bộ input). Không kiểm
// thêm ở đây sẽ nới lỏng phát hiện "JSON hỏng" (judgement call 3) một cách
// không chủ ý, nên đọc thêm một token sau giá trị đầu để chắc chắn không
// còn gì ngoài khoảng trắng.
func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("dữ liệu thừa sau giá trị JSON đầu tiên")
	}
	return v, nil
}

// walk so đệ quy theo cấu trúc object/array, tuyệt đối ở lá. Quy tắc: khuyết
// key KHÁC null (presence trap), số KHÁC chuỗi (type trap), literal số
// KHÁC literal số dù cùng giá trị toán học (R-41). Mảng tại đường thuộc
// spec.Unordered so bằng walkKhongThuTu; mảng khác so theo vị trí.
func (d *JSONDiffer) walk(spec *CompareSpec, path string, nest, goResp any) []lech {
	if d.ignore[path] {
		return nil
	}

	switch n := nest.(type) {
	case map[string]any:
		g, ok := goResp.(map[string]any)
		if !ok {
			return []lech{lechKieuLa(path, nest, goResp)}
		}
		var out []lech
		for k, nvv := range n {
			child := join(path, k)
			gvv, has := g[k]
			if !has {
				if !d.ignore[child] {
					out = append(out, lech{child, lechThieuKey, "go thiếu key"})
				}
				continue
			}
			out = append(out, d.walk(spec, child, nvv, gvv)...)
		}
		for k := range g {
			if _, has := n[k]; !has {
				child := join(path, k)
				if !d.ignore[child] {
					out = append(out, lech{child, lechThuaKey, "go thừa key"})
				}
			}
		}
		return out

	case []any:
		g, ok := goResp.([]any)
		if !ok {
			return []lech{lechKieuLa(path, nest, goResp)}
		}
		if by, co := spec.byCua(path); co {
			return d.walkKhongThuTu(spec, path, n, g, by)
		}
		if len(n) != len(g) {
			return []lech{{path, lechDoDai, fmt.Sprintf("độ dài mảng nest=%d go=%d", len(n), len(g))}}
		}
		var out []lech
		for i := range n {
			out = append(out, d.walk(spec, fmt.Sprintf("%s[%d]", path, i), n[i], g[i])...)
		}
		return out

	default:
		// Lá: so tuyệt đối CẢ kiểu lẫn giá trị. decodeJSON dùng UseNumber()
		// nên số JSON decode thành json.Number (bản chất string, giữ đúng
		// literal gốc) thay vì float64 — "5" (chuỗi) vs 5 (số) vẫn lệch kiểu
		// (string vs json.Number) → bị bắt; "100.0000" vs "100" (đều string)
		// giá trị khác → bị bắt; "1.0" vs "1" (đều json.Number) giờ cũng lệch
		// GIÁ TRỊ literal → bị bắt (R-41 — trước đây cả hai quy về float64
		// 1.0 nên lọt lưới).
		if fmt.Sprintf("%T|%v", nest, nest) == fmt.Sprintf("%T|%v", goResp, goResp) {
			return nil
		}
		if fmt.Sprintf("%T", nest) != fmt.Sprintf("%T", goResp) {
			return []lech{lechKieuLa(path, nest, goResp)}
		}
		return []lech{{path, lechGiaTri, fmt.Sprintf("nest=%#v go=%#v", nest, goResp)}}
	}
}

// lechKieuLa là lệch kiểu JSON tại path, thông điệp nêu KIỂU của từng bên
// (moTaJSON): json.Number bản chất là string nên %#v in số 5 và chuỗi "5"
// giống hệt nhau, che đúng cái bẫy decimal/tiền (chuỗi hay số) mà differ
// phải làm lộ.
func lechKieuLa(path string, nest, goResp any) lech {
	return lech{path, lechKieu, fmt.Sprintf("lệch kiểu nest=%s go=%s", moTaJSON(nest), moTaJSON(goResp))}
}

// moTaJSON mô tả một giá trị đã decode bằng decodeJSON: kiểu JSON rồi giá
// trị — số in literal gốc, chuỗi có ngoặc kép, object/mảng in dạng chuẩn hoá
// (rút gọn).
func moTaJSON(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case json.Number:
		return "số " + x.String()
	case string:
		return "chuỗi " + strconv.Quote(x)
	case bool:
		return "bool " + strconv.FormatBool(x)
	case map[string]any:
		return "object " + rutGon(chuanHoaJSON(x))
	case []any:
		return "mảng " + rutGon(chuanHoaJSON(x))
	}
	return fmt.Sprintf("%T %#v", v, v)
}

// walkKhongThuTu so hai mảng tại đường unordered path (spec §11.5, S21):
//  1. độ dài lệch → do-dai;
//  2. dãy khoá by (khoaBy) của hai bên so theo vị trí; lệch đầu tiên →
//     phan-tu và dừng (sau chỗ lệch, các đoạn không còn thẳng hàng). Khi by
//     khác rỗng, phần tử (bên nào cũng vậy) không phải object hoặc VẮNG một
//     field by cũng là phan-tu và dừng: coi field vắng là null thì một tên
//     by gõ sai cho mọi phần tử cùng khoá, cả mảng thành một multiset và lệch
//     thứ tự thật bị nuốt thành match;
//  3. trong mỗi đoạn liên tiếp có khoá bằng nhau (hai bên cùng ranh giới vì
//     dãy khoá đã bằng nhau), loại các cặp trùng dạng chuẩn hoá JSON —
//     tức so như multiset;
//  4. phần tử còn lại được ghép cặp theo "id" (khi mọi phần tử còn lại là
//     object có id kiểu chuỗi) rồi walk tiếp, để lệch lá vẫn phân loại được
//     và một updatedAt volatile không thành "phần tử không có cặp". Đường
//     của cặp ghép dùng CHỈ SỐ PHÍA NEST;
//  5. phần tử không ghép được → phan-tu.
func (d *JSONDiffer) walkKhongThuTu(spec *CompareSpec, path string, n, g []any, by []string) []lech {
	if len(n) != len(g) {
		return []lech{{path, lechDoDai, fmt.Sprintf("độ dài mảng nest=%d go=%d", len(n), len(g))}}
	}
	kn := make([]string, len(n))
	for i := range n {
		k, loi := khoaBy(n[i], by)
		if loi != "" {
			return []lech{{path, lechPhanTu, fmt.Sprintf("phần tử [%d] %s (nest)", i, loi)}}
		}
		kg, loi := khoaBy(g[i], by)
		if loi != "" {
			return []lech{{path, lechPhanTu, fmt.Sprintf("phần tử [%d] %s (go)", i, loi)}}
		}
		if kg != k {
			return []lech{{path, lechPhanTu, fmt.Sprintf("thứ tự nhóm theo %v lệch tại [%d]: nest=%s go=%s", by, i, k, kg)}}
		}
		kn[i] = k
	}
	var out []lech
	for dau := 0; dau < len(n); {
		cuoi := dau + 1
		for cuoi < len(n) && kn[cuoi] == kn[dau] {
			cuoi++
		}
		out = append(out, d.soDoan(spec, path, n, g, dau, cuoi)...)
		dau = cuoi
	}
	return out
}

// soDoan so đoạn [dau, cuoi) của hai mảng như multiset (bước 3–5 của
// walkKhongThuTu).
func (d *JSONDiffer) soDoan(spec *CompareSpec, path string, n, g []any, dau, cuoi int) []lech {
	choCap := map[string][]int{} // dạng chuẩn hoá → chỉ số nest chưa có cặp, theo thứ tự
	for i := dau; i < cuoi; i++ {
		c := chuanHoaJSON(n[i])
		choCap[c] = append(choCap[c], i)
	}
	// coCap[i-dau]: cấp phát theo độ dài ĐOẠN, không theo cả mảng — mảng có
	// khoá by gần duy nhất chia thành ~n đoạn, cấp phát len(n) mỗi đoạn là
	// O(n²).
	coCap := make([]bool, cuoi-dau)
	var goLe []int
	for j := dau; j < cuoi; j++ {
		c := chuanHoaJSON(g[j])
		if is := choCap[c]; len(is) > 0 {
			coCap[is[0]-dau] = true
			choCap[c] = is[1:]
			continue
		}
		goLe = append(goLe, j)
	}
	var nestLe []int
	for i := dau; i < cuoi; i++ {
		if !coCap[i-dau] {
			nestLe = append(nestLe, i)
		}
	}
	if len(nestLe) == 0 && len(goLe) == 0 {
		return nil
	}

	var out []lech
	if !coIDChuoi(n, nestLe) || !coIDChuoi(g, goLe) {
		for _, i := range nestLe {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("nest [%d] không có ở go: %s", i, rutGon(chuanHoaJSON(n[i])))})
		}
		for _, j := range goLe {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("go thừa phần tử [%d]: %s", j, rutGon(chuanHoaJSON(g[j])))})
		}
		return out
	}
	goTheoID := map[string][]int{}
	for _, j := range goLe {
		id := idCua(g[j])
		goTheoID[id] = append(goTheoID[id], j)
	}
	daGhep := map[int]bool{}
	for _, i := range nestLe {
		id := idCua(n[i])
		js := goTheoID[id]
		if len(js) == 0 {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("nest [%d] (id=%s) không có ở go", i, id)})
			continue
		}
		goTheoID[id] = js[1:]
		daGhep[js[0]] = true
		out = append(out, d.walk(spec, fmt.Sprintf("%s[%d]", path, i), n[i], g[js[0]])...)
	}
	for _, j := range goLe {
		if !daGhep[j] {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("go thừa phần tử [%d] (id=%s)", j, idCua(g[j]))})
		}
	}
	return out
}

// khoaBy là khoá nhóm của một phần tử mảng unordered: JSON của mảng giá trị
// các field by. by rỗng cho khoá rỗng với mọi phần tử (cả mảng là một
// multiset). Khi by khác rỗng, phần tử không phải object hoặc vắng một field
// by trả loi khác rỗng (mô tả chỗ thiếu) — field có mặt với giá trị null vẫn
// là khoá hợp lệ, chỉ field VẮNG mới là lỗi.
func khoaBy(e any, by []string) (khoa, loi string) {
	if len(by) == 0 {
		return "", ""
	}
	m, ok := e.(map[string]any)
	if !ok {
		return "", fmt.Sprintf("không phải object, không lấy được field by %v", by)
	}
	vals := make([]any, len(by))
	for i, b := range by {
		v, co := m[b]
		if !co {
			return "", fmt.Sprintf("thiếu field by %q", b)
		}
		vals[i] = v
	}
	return chuanHoaJSON(vals), ""
}

// chuanHoaJSON là dạng chuẩn hoá của một giá trị đã decode bằng decodeJSON:
// json.Marshal sắp key của map và giữ nguyên literal json.Number (R-41), nên
// hai giá trị bằng nhau theo walk cho cùng một chuỗi. Giá trị decode từ JSON
// luôn marshal được, nên bỏ qua lỗi.
func chuanHoaJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// coIDChuoi: mọi arr[i] (i thuộc idx) là object có "id" kiểu chuỗi.
func coIDChuoi(arr []any, idx []int) bool {
	for _, i := range idx {
		m, ok := arr[i].(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["id"].(string); !ok {
			return false
		}
	}
	return true
}

// idCua trả "id" kiểu chuỗi của một phần tử (đã qua coIDChuoi).
func idCua(e any) string {
	id, _ := e.(map[string]any)["id"].(string)
	return id
}

// rutGon cắt chuỗi dài quá 200 byte (giữ UTF-8 hợp lệ) để dòng diff không
// phình theo kích thước phần tử.
func rutGon(s string) string {
	const tran = 200
	if len(s) <= tran {
		return s
	}
	return strings.ToValidUTF8(s[:tran], "") + "…"
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func at(path string) string {
	if path == "" {
		return "(gốc)"
	}
	return path
}

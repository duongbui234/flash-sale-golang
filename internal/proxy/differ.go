// internal/proxy/differ.go
package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Result là MỘT dòng của test/shadow/results.jsonl: kết quả so một cặp
// response Nest/Go (spec §6.1). Differ ghi mọi cặp, kể cả cặp khớp, để báo
// cáo (test/shadow/report) đếm được số cặp đã so theo từng rule.
type Result struct {
	TS            string   `json:"ts"`            // UTC, dạng 2006-01-02T15:04:05.000Z (lấy từ platform/clock)
	Rule          string   `json:"rule"`          // mẫu rule routes.yaml đã khớp (Rule.Match)
	Method        string   `json:"method"`        // method của request
	URI           string   `json:"uri"`           // path + query như request gửi tới
	CorrelationID string   `json:"correlationId"` // X-Correlation-ID dùng chung cho Nest và bản mirror (P3)
	NestStatus    int      `json:"nestStatus"`    // status Nest trả (cũng là status client nhận)
	GoStatus      int      `json:"goStatus"`      // status Go trả; 0 khi outcome là go_error hay skip_nest_error (không có response Go)
	Outcome       string   `json:"outcome"`       // một trong các hằng Outcome* (spec §6.2)
	Diffs         []string `json:"diffs"`         // các đường lệch; với go_error/skip_nest_error là thông điệp lỗi; luôn là mảng, không null
}

// Giá trị của Result.Outcome — spec §6.2.
const (
	OutcomeMatch        = "match"
	OutcomeDiff         = "diff"
	OutcomeDiffVolatile = "diff_volatile" // 1b mới dùng; khai sẵn cho report
	OutcomeSkip429      = "skip_429"
	OutcomeSkip304      = "skip_304"
	OutcomeGoError      = "go_error"
	// OutcomeSkipNestError: leg Nest lỗi (ErrorHandler của reverse proxy
	// phía Nest chạy — client huỷ, Nest sập, từ chối kết nối). Không có
	// response Nest để so nên proxy KHÔNG mirror; report không tính dòng này
	// vào ngưỡng (spec §6.2, §6.3).
	OutcomeSkipNestError = "skip_nest_error"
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
// (xem Differ); dòng kết quả ghi mẫu rule.Match. goResp nil khi leg Nest lỗi
// (nest.Err khác nil): proxy không mirror, dòng ghi ra là skip_nest_error
// với goStatus 0.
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
	res.Outcome, res.Diffs = d.phanLoai(nest, goResp)

	line, err := json.Marshal(res)
	if err != nil {
		// Không thể xảy ra với Result (chỉ string/int/[]string), nhưng nếu
		// có thì ghi một dòng lỗi thay vì im lặng nuốt: báo cáo sẽ từ chối
		// dòng này (không có outcome hợp lệ) và báo to.
		line = []byte(fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
			rule.Match, req.Method, req.URL.RequestURI(), err))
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
//     (S3), nên cặp này không so được.
//  3. Nest trả 304 → skip_304: lưới an toàn, vì proxy đã gỡ header điều kiện
//     (P4).
//  4. Không có diff → match.
//  5. (từ lát 1b) mọi đường diff thuộc danh sách volatile của rule →
//     diff_volatile. Lát 1a chưa có danh sách này nên không bao giờ ra.
//  6. Còn lại → diff.
func (d *JSONDiffer) phanLoai(nest, goResp *Captured) (string, []string) {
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
	diffs := d.soSanh(nest, goResp)
	if len(diffs) == 0 {
		return OutcomeMatch, []string{}
	}
	return OutcomeDiff, diffs
}

// soSanh so status và thân của một cặp, trả các đường lệch đã sắp xếp (nil
// khi khớp).
func (d *JSONDiffer) soSanh(nest, goResp *Captured) []string {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		diffs = append(diffs, fmt.Sprintf("status: nest=%d go=%d", nest.Status, goResp.Status))
	}

	nv, nErr := decodeJSON(nest.Body)
	gv, gErr := decodeJSON(goResp.Body)
	switch {
	case nErr != nil && gErr != nil:
		// Judgement call 3a: cả hai đều không phải JSON — không có gì để so
		// có cấu trúc, lùi về so byte thô.
		if string(nest.Body) != string(goResp.Body) {
			diffs = append(diffs, "body (không phải JSON) khác nhau")
		}
	case nErr != nil:
		// Judgement call 3b: nest hỏng, go không — nêu rõ bên nào để người
		// đọc log biết nhìn vào backend nào.
		diffs = append(diffs, fmt.Sprintf("body: nest không phải JSON hợp lệ (%v), go thì có", nErr))
	case gErr != nil:
		diffs = append(diffs, fmt.Sprintf("body: go không phải JSON hợp lệ (%v), nest thì có", gErr))
	default:
		diffs = append(diffs, d.walk("", nv, gv)...)
	}

	sort.Strings(diffs)
	return diffs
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
// KHÁC literal số dù cùng giá trị toán học (R-41).
func (d *JSONDiffer) walk(path string, nest, goResp any) []string {
	if d.ignore[path] {
		return nil
	}

	switch n := nest.(type) {
	case map[string]any:
		g, ok := goResp.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: nest là object %#v, go là %T %#v", at(path), nest, goResp, goResp)}
		}
		var out []string
		for k, nvv := range n {
			child := join(path, k)
			gvv, has := g[k]
			if !has {
				if !d.ignore[child] {
					out = append(out, fmt.Sprintf("%s: go thiếu key", child))
				}
				continue
			}
			out = append(out, d.walk(child, nvv, gvv)...)
		}
		for k := range g {
			if _, has := n[k]; !has {
				child := join(path, k)
				if !d.ignore[child] {
					out = append(out, fmt.Sprintf("%s: go thừa key", child))
				}
			}
		}
		return out

	case []any:
		g, ok := goResp.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: nest là mảng %#v, go là %T %#v", at(path), nest, goResp, goResp)}
		}
		if len(n) != len(g) {
			return []string{fmt.Sprintf("%s: độ dài mảng nest=%d go=%d", at(path), len(n), len(g))}
		}
		var out []string
		for i := range n {
			out = append(out, d.walk(fmt.Sprintf("%s[%d]", path, i), n[i], g[i])...)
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
		if fmt.Sprintf("%T|%v", nest, nest) != fmt.Sprintf("%T|%v", goResp, goResp) {
			return []string{fmt.Sprintf("%s: nest=%#v go=%#v", at(path), nest, goResp)}
		}
		return nil
	}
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

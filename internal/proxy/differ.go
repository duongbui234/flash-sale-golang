// internal/proxy/differ.go
package proxy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
)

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
type JSONDiffer struct {
	mu     sync.Mutex
	out    io.Writer
	ignore map[string]bool
}

// NewDiffer nhận danh sách đường JSON bỏ qua, dạng "data.serverTime".
// MỖI mục trong danh sách phải có lý do ghi ở docs/ignore-list.md — đây là
// chỗ dễ nhất để âm thầm che một lỗi thật.
func NewDiffer(out io.Writer, ignore []string) *JSONDiffer {
	m := make(map[string]bool, len(ignore))
	for _, p := range ignore {
		m[p] = true
	}
	return &JSONDiffer{out: out, ignore: m}
}

// Compare cài Differ. Ghi một dòng JSON (JSON Lines) ra out cho mỗi request
// có ít nhất một diff; im lặng hoàn toàn (không ghi gì) khi hai bên khớp —
// một diff log rỗng có nghĩa là "đã kiểm và khớp", không phải "chưa kiểm".
func (d *JSONDiffer) Compare(req *http.Request, nest, goResp *Captured) {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		diffs = append(diffs, fmt.Sprintf("status: nest=%d go=%d", nest.Status, goResp.Status))
	}

	var nv, gv any
	nErr := json.Unmarshal(nest.Body, &nv)
	gErr := json.Unmarshal(goResp.Body, &gv)
	switch {
	case nErr != nil && gErr != nil:
		// Judgement call 3a: cả hai đều không phải JSON — không có gì để so
		// có cấu trúc, lùi về so byte thô.
		if string(nest.Body) != string(goResp.Body) {
			diffs = append(diffs, "body (không phải JSON) khác nhau")
		}
	case nErr != nil || gErr != nil:
		// Judgement call 3b: một bên hỏng, bên kia không — luôn là diff.
		diffs = append(diffs, "một bên là JSON hợp lệ, bên kia không")
	default:
		diffs = append(diffs, d.walk("", nv, gv)...)
	}

	if len(diffs) == 0 {
		return
	}
	sort.Strings(diffs)

	rec := map[string]any{
		"method": req.Method,
		"path":   req.URL.RequestURI(),
		"diffs":  diffs,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		// Không thể xảy ra với các kiểu dữ liệu ở trên (string/[]string),
		// nhưng nếu có, đừng để một lỗi marshal làm mất luôn dòng log —
		// ghi một dòng lỗi thay vì im lặng nuốt.
		line = []byte(fmt.Sprintf(`{"method":%q,"path":%q,"error":"marshal diff record: %s"}`,
			req.Method, req.URL.RequestURI(), err))
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.out.Write(append(line, '\n'))
}

// walk so đệ quy theo cấu trúc object/array, tuyệt đối ở lá. Quy tắc: khuyết
// key KHÁC null (presence trap), số KHÁC chuỗi (type trap).
func (d *JSONDiffer) walk(path string, nest, goResp any) []string {
	if d.ignore[path] {
		return nil
	}

	switch n := nest.(type) {
	case map[string]any:
		g, ok := goResp.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: nest là object, go là %T", at(path), goResp)}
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
			return []string{fmt.Sprintf("%s: nest là mảng, go là %T", at(path), goResp)}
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
		// Lá: so tuyệt đối CẢ kiểu lẫn giá trị. encoding/json decode số thành
		// float64 và chuỗi thành string, nên "5" vs 5 lệch kiểu → bị bắt;
		// và "100.0000" vs "100" đều là string nhưng giá trị khác → bị bắt.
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

// Package proxy chứa route table và reverse-proxy handler của shadowproxy —
// tiến trình đứng ở cổng 8000 (nơi frontend đã trỏ tới) và quyết định, theo
// từng route, request được NestJS (8100) phục vụ, Go (8180) phục vụ, hay
// NestJS phục vụ trong khi một bản sao được bắn sang Go để so sánh
// (shadow). routes.yaml là cơ chế cutover VÀ rollback của cả cuộc di trú —
// đổi một route sang "go" và đổi lại là cùng một thao tác.
package proxy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

type Mode string

const (
	ModeNest   Mode = "nest"   // NestJS phục vụ, Go không thấy gì
	ModeShadow Mode = "shadow" // NestJS trả cho client; bản sao bắn sang Go để diff
	ModeGo     Mode = "go"     // đã cắt hẳn sang Go
)

type rule struct {
	Match     string          `yaml:"match"`
	Mode      Mode            `yaml:"mode"`
	Unordered []unorderedYAML `yaml:"unordered"`
	Volatile  []string        `yaml:"volatile"`
	// SampleYAML giữ nguyên node YAML của `sample:` để docSample đọc strict:
	// decode thẳng vào float64 (hay *float64) thì `sample:` rỗng không phân
	// biệt được với rule không khai sample.
	SampleYAML yaml.Node `yaml:"sample"`

	method  string
	path    string // nguyên văn phần sau method, giữ cho Rules()
	segs    []string
	wildAll bool
	spec    *CompareSpec
	sample  float64
}

// Rule là bản chụp CHỈ-ĐỌC của một rule đã parse + validate. Dành cho code
// NGOÀI package cần đối chiếu bảng với thứ khác — cmd/api/router_test.go
// đối chiếu với router chi (ADR-004 §3 ý 5) — mà không phải viết parser
// routes.yaml thứ hai, thứ có thể lệch ngữ nghĩa với parseRules mà không
// ai hay. Proxy cũng truyền nguyên Rule đã khớp cho Differ.
//
// Rule so sánh được bằng == (Spec là con trỏ): cmd/api dùng nó làm khoá map.
type Rule struct {
	Match  string // nguyên văn trong routes.yaml, vd "GET /api/v1/products/{id}" hoặc "*"
	Method string // rỗng khi Match == "*"
	Path   string // rỗng khi Match == "*"
	Mode   Mode
	Spec   *CompareSpec // nil khi rule không khai unordered/volatile; chỉ đọc
	// Sample là tỉ lệ request được mirror khi rule ở mode shadow (spec §12.B),
	// trong (0, 1]; 0 là rule không khai sample, tức mirror mọi request.
	Sample float64
}

// Rules trả BẢN SAO các rule của bảng hiện hành, đúng thứ tự file (nil nếu
// bảng chưa nạp). Bản sao: sửa kết quả không đụng bảng Match() đang dùng.
// Không nằm trên hot-path — proxy phục vụ request chỉ gọi Match().
func (t *Table) Rules() []Rule {
	rules := t.rules.Load()
	if rules == nil {
		return nil
	}
	out := make([]Rule, 0, len(*rules))
	for _, r := range *rules {
		out = append(out, r.snapshot())
	}
	return out
}

// snapshot chụp rule nội bộ thành Rule công khai (bản sao, chỉ-đọc).
func (r *rule) snapshot() Rule {
	return Rule{Match: r.Match, Method: r.method, Path: r.path, Mode: r.Mode, Spec: r.spec, Sample: r.sample}
}

// Table nắm giữ bảng route hiện hành. Reload thay toàn bộ bảng bằng một
// thao tác atomic.Pointer.Store — không có khoảng hở nào mà request đọc
// được một bảng nửa-vời, và không cần khóa (mutex) trên đường hot-path của
// Match().
type Table struct{ rules atomic.Pointer[[]rule] }

// LoadRoutes đọc routes.yaml lần đầu. Lỗi ở đây (file không đọc được, YAML
// hỏng, mode/match sai) phải chặn tiến trình khởi động — không có bảng cũ
// nào để rơi về.
func LoadRoutes(path string) (*Table, error) {
	t := &Table{}
	if err := t.Reload(path); err != nil {
		return nil, err
	}
	return t, nil
}

// Reload cho phép sửa routes.yaml và áp dụng ngay, không restart proxy — đó
// là cơ chế cutover VÀ rollback (di chuyển một route sang "go" và di
// chuyển lại là cùng một dòng cấu hình).
//
// Toàn bộ việc parse + validate rules mới xảy ra TRƯỚC t.rules.Store(): nếu
// bất kỳ bước nào lỗi, ta return sớm và KHÔNG đụng vào bảng đang chạy. Gọi
// Reload trên một *Table đã có bảng cũ (từ lần LoadRoutes/Reload trước) mà
// gặp lỗi thì bảng cũ tiếp tục được Match() dùng y nguyên — đây là toàn bộ
// điểm của việc dùng atomic.Pointer thay vì gán field thường.
func (t *Table) Reload(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rules, err := parseRules(raw)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	t.rules.Store(&rules)
	return nil
}

// parseRules parse + validate toàn bộ danh sách rule trước khi trả về.
// Không rule nào được ghi vào Table nếu bất kỳ rule nào khác trong cùng
// file sai — routes.yaml được nạp toàn-hoặc-không (fail-fast trên cấu hình
// tồi thay vì cho một phần bảng sai lọt vào production).
//
// Đọc strict (KnownFields): key gõ sai như "volatil:" là lỗi, không bị bỏ
// qua trong im lặng — một spec so sánh bị bỏ qua sẽ đổi kết quả phiên shadow
// mà không ai hay. File rỗng là bảng rỗng, như yaml.Unmarshal trước đây.
//
// Rule mode shadow chỉ nhận method GET (spec SP2 A46): LoadRoutes và Reload
// (SIGHUP) đều từ chối, Reload lỗi thì giữ bảng cũ.
func parseRules(raw []byte) ([]rule, error) {
	var rules []rule
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&rules); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	daCo := map[string]string{} // "METHOD /seg/…" → mẫu rule đầu tiên mang khoá đó
	for i := range rules {
		r := &rules[i]
		switch r.Mode {
		case ModeNest, ModeShadow, ModeGo:
		default:
			return nil, fmt.Errorf("rule %q: mode %q không hợp lệ", r.Match, r.Mode)
		}
		spec, err := dungSpec(r.Unordered, r.Volatile)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Match, err)
		}
		r.spec = spec
		if r.sample, err = docSample(&r.SampleYAML); err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Match, err)
		}
		if r.Match == "*" {
			// "*" nhận nest hay go: go là bước tắt Nest (spec SP6 §7.5). Cấm
			// shadow (P9, spec SP1 §1.2): nó mirror MỌI path, kể cả path Go
			// chưa có. Chặn ngay khi parse nên cả LoadRoutes lẫn Reload
			// (SIGHUP) đều từ chối, giữ bảng cũ.
			if r.Mode == ModeShadow {
				return nil, fmt.Errorf("rule \"*\" mode %s: wildcard chỉ được ở mode nest hay go — liệt kê từng route shadow", r.Mode)
			}
			r.wildAll = true
			// Judgement call (task-19): Match() trả rule ĐẦU TIÊN khớp, nên
			// một "*" đặt sớm sẽ che khuất mọi rule cụ thể xếp sau nó trong
			// cùng file — các rule đó không bao giờ được thi hành, và vì
			// routes.yaml chính là cơ chế cutover/rollback của cả cuộc di
			// trú, một lỗi thứ tự im lặng ở đây là quá nguy hiểm để chỉ ghi
			// chú bằng comment. Validate cứng: "*" bắt buộc là rule cuối
			// cùng, nạp thất bại nếu không — thà chặn boot/reload còn hơn
			// route "go"/"shadow" quan trọng bị nuốt mất mà không ai biết.
			if i != len(rules)-1 {
				return nil, fmt.Errorf(
					"rule \"*\" phải là rule cuối cùng (đang ở vị trí %d/%d) — rule %q phía sau sẽ không bao giờ được khớp",
					i+1, len(rules), rules[i+1].Match)
			}
			continue
		}
		parts := strings.SplitN(r.Match, " ", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("rule %q: cần dạng \"METHOD /path\"", r.Match)
		}
		r.method = parts[0]
		r.path = parts[1]
		r.segs = strings.Split(strings.Trim(parts[1], "/"), "/")
		// A46 (spec SP2 §11.4; KS2 M5 §1.1): serveShadow chỉ mirror GET/HEAD
		// (chốt cứng của proxy.go, giữ nguyên), nên rule shadow cho method
		// khác vô ích và gây hiểu nhầm — Nest vẫn phục vụ, mỗi request một
		// dòng warn, differ không có dòng nào để đo. Route ghi đi thẳng nest →
		// go. HEAD cũng bị từ chối: HEAD đã theo rule GET (methodKhop). Kiểm
		// TRƯỚC luật cú pháp method, để "* /x" hay "get /x" ở mode shadow
		// cũng nhận đúng lỗi này.
		if r.Mode == ModeShadow && r.method != http.MethodGet {
			return nil, fmt.Errorf("rule %d (%s): mode shadow chỉ nhận method GET (spec SP2 A46)", i+1, r.Match)
		}
		// Mẫu không bao giờ khớp request nào là rule CHẾT IM LẶNG: request
		// có method viết hoa (net/http), path bắt đầu bằng "/" và không có
		// segment rỗng (tachPath, P7). Nguy hiểm nhất ở rule nest ngoại lệ
		// (/shops/me): gõ sai thì path đó rơi vào rule {id} shadow/go.
		if !methodHopLe.MatchString(r.method) {
			return nil, fmt.Errorf("rule %q: method %q phải là token chữ hoa (vd GET)", r.Match, r.method)
		}
		if !strings.HasPrefix(r.path, "/") {
			return nil, fmt.Errorf("rule %q: path %q phải bắt đầu bằng \"/\" (đúng một dấu cách sau method)", r.Match, r.path)
		}
		if slices.Contains(r.segs, "") {
			return nil, fmt.Errorf("rule %q: path có segment rỗng — không request nào khớp được (P7)", r.Match)
		}
		khoa := r.method + " /" + strings.Join(r.segs, "/")
		if truoc, co := daCo[khoa]; co {
			return nil, fmt.Errorf("rule %q: trùng khoá (method, segment) với rule %q phía trước — rule sau không bao giờ được khớp", r.Match, truoc)
		}
		daCo[khoa] = r.Match
	}
	return rules, nil
}

// methodHopLe: method HTTP của rule, token chữ hoa như request net/http mang.
var methodHopLe = regexp.MustCompile(`^[A-Z]+$`)

// docSample đọc trường `sample: <0..1>` của một rule (spec §12.B): tỉ lệ
// request được mirror khi rule ở mode shadow. Không khai thì trả 0 (mirror mọi
// request). Đọc strict, hai bước:
//   - node phải decode được thành số: yaml.v3 từ chối chuỗi (kể cả "0.5" có
//     ngoặc), bool, danh sách, map, và số tràn float64 như 1e400 (YAML coi là
//     chuỗi);
//   - 0 < s ≤ 1: loại 0, số âm, số > 1, NaN, vô cực, và `sample:` rỗng hay ~
//     (decode ra 0).
//
// Lý do: sample gõ sai mà bị lặng lẽ hiểu thành "mirror hết" thì tải mirror
// lên PgBouncer đổi mà không ai hay. Sample khai ở rule mode nest/go được nhận
// nhưng không có tác dụng, như volatile, để rollback go → shadow chỉ là sửa một
// dòng mode.
func docSample(n *yaml.Node) (float64, error) {
	if n.Kind == 0 {
		return 0, nil
	}
	var s float64
	if err := n.Decode(&s); err != nil {
		return 0, fmt.Errorf("sample (dòng %d) phải là một số trong (0, 1]: %w", n.Line, err)
	}
	if !(s > 0 && s <= 1) {
		return 0, fmt.Errorf("sample %q (dòng %d) nằm ngoài (0, 1]", n.Value, n.Line)
	}
	return s, nil
}

// Mode trả chế độ của rule ĐẦU TIÊN khớp (xem Match).
func (t *Table) Mode(method, path string) Mode {
	return t.Match(method, path).Mode
}

// Match trả rule ĐẦU TIÊN khớp — rule cụ thể phải xếp trước wildcard trong
// routes.yaml (và LoadRoutes/Reload từ chối nạp nếu "*" không phải rule
// cuối, xem parseRules). Không rule nào khớp thì theo duPhong; bảng chưa nạp
// thì Rule{Mode: ModeNest}.
//
// path phải ở dạng ESCAPE — r.URL.EscapedPath(), không phải r.URL.Path đã
// decode (spec §11.3 P7, KS-R7). Express so route trên pathname thô và chi
// (sau middleware.RoutePath) cũng vậy: "x%2Fimages" là MỘT segment, "tre%65"
// không phải "tree". Tách path theo tachPath: mỗi segment so nguyên văn.
// Path có segment rỗng không khớp rule cụ thể nào, đi thẳng theo duPhong.
//
// Proxy dùng Rule.Match (mẫu, vd "GET /api/v1/products/{id}") làm khoá
// thống kê của differ, để báo cáo đếm theo route chứ không theo URL cụ thể
// (spec §5 P6).
func (t *Table) Match(method, path string) Rule {
	rules := t.rules.Load()
	if rules == nil {
		return Rule{Mode: ModeNest}
	}
	got, ok := tachPath(path)
	if !ok {
		return duPhong(*rules)
	}
	for i := range *rules {
		r := &(*rules)[i]
		if r.wildAll {
			return r.snapshot()
		}
		if !methodKhop(r.method, method) || len(r.segs) != len(got) {
			continue
		}
		ok := true
		for i, seg := range r.segs {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				continue // placeholder khớp mọi segment (tachPath đã loại segment rỗng)
			}
			if !literalKhop(r.Mode, seg, got[i]) {
				ok = false
				break
			}
		}
		if ok {
			return r.snapshot()
		}
	}
	return duPhong(*rules)
}

// duPhong là kết cục của request không rule cụ thể nào nhận, kể cả path mà
// tachPath từ chối ("//x", "/", "*" của OPTIONS *): theo "*" (parseRules bảo đảm
// nó là rule cuối), nên sau khi "*" sang go không request nào còn tới Nest.
// Không có "*" thì về Nest, an toàn khi thiếu cấu hình.
func duPhong(rules []rule) Rule {
	if n := len(rules); n > 0 && rules[n-1].wildAll {
		return rules[n-1].snapshot()
	}
	return Rule{Mode: ModeNest}
}

// literalKhop so một segment literal của rule với segment của request (P8,
// spec §11.3). Rule mode nest so KHÔNG phân biệt hoa thường, như Express
// (sensitive:false): Nest trả 401 cho /shops/ME vì khớp route @Get('me').
// Chiều này an toàn — chỉ đẩy thêm traffic về Nest. Rule shadow/go vẫn phân
// biệt (ID-003): biến thể hoa rơi xuống rule sau, cuối cùng về Nest.
//
// Segment request ở dạng escape (EscapedPath) nên chỉ gồm byte ASCII:
// strings.EqualFold ở đây là so ASCII không phân biệt hoa thường; "%6De"
// không bằng "me", đúng như Express so trên path thô.
func literalKhop(mode Mode, ruleSeg, reqSeg string) bool {
	if mode == ModeNest {
		return strings.EqualFold(ruleSeg, reqSeg)
	}
	return ruleSeg == reqSeg
}

// tachPath tách path request (dạng escape) thành segment như path-to-regexp
// của Express so route (KS1b nền Go §1.1): path phải bắt đầu bằng "/"; bỏ
// đúng MỘT "/" cuối (Express nhận một "/" cuối, không nhận "//"); rồi tách
// theo "/". ok = false khi path không bắt đầu bằng "/" hoặc có segment rỗng
// ("//" ở bất kỳ đâu, hay path chỉ là "/"): Express không khớp segment rỗng
// vào param nào, nên placeholder {x} cũng không được khớp.
//
// Khác pattern của rule: pattern vẫn chuẩn hoá bằng strings.Trim như
// parseRules, để rule cũ kiểu "POST /api/v1/cart/" không đổi nghĩa.
func tachPath(path string) (segs []string, ok bool) {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, false
	}
	segs = strings.Split(strings.TrimSuffix(rest, "/"), "/")
	for _, s := range segs {
		if s == "" {
			return nil, false
		}
	}
	return segs, true
}

// methodKhop: rule khớp đúng method của nó; riêng rule GET khớp cả request
// HEAD (spec §5 P5, S13), vì Express trả HEAD bằng handler GET và Go dùng
// middleware.GetHead. Muốn HEAD đi khác GET thì đặt một rule HEAD riêng
// TRƯỚC rule GET: thứ tự "rule đầu tiên thắng" không đổi.
func methodKhop(ruleMethod, method string) bool {
	return ruleMethod == method || (method == http.MethodHead && ruleMethod == http.MethodGet)
}

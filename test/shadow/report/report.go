package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// dem là số cặp của MỘT rule, theo từng outcome (spec §6.2). Tong là số dòng
// của rule, bằng tổng bảy cột còn lại.
type dem struct {
	Tong, Match, Diff, DiffVolatile, Skip429, Skip304, SkipNestError, GoError int
}

// tranDong là độ dài tối đa (byte) của một dòng results.jsonl. Dòng diff có
// thể dài (một đường lệch cho mỗi phần tử mảng): nới trần 64KiB mặc định của
// Scanner lên 16MiB. Biến (không phải hằng) để test hạ trần.
var tranDong = 16 << 20

// tally đọc results.jsonl (mỗi dòng một proxy.Result) và đếm theo rule. Chỉ
// đếm dòng có ts >= since; since rỗng (zero) thì đếm hết. Dòng trống bị bỏ
// qua. Dòng không đọc được (JSON hỏng, ts hỏng, outcome lạ, dòng lỗi dự
// phòng của differ, dòng dài quá tranDong) là LỖI kèm số dòng: bỏ qua trong
// im lặng thì dòng bị bỏ có thể chính là dòng diff.
func tally(r io.Reader, since time.Time) (map[string]*dem, error) {
	out := map[string]*dem{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, min(64*1024, tranDong)), tranDong)
	// n là số thứ tự của dòng Scan ĐANG đọc: khi Scan trả false vì lỗi, n
	// chính là dòng hỏng (vd dài quá trần).
	n := 1
	for ; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var res struct {
			proxy.Result
			// Error chỉ có ở dòng dự phòng differ ghi khi marshal Result lỗi
			// ({"rule","method","uri","error"}, không ts/outcome).
			Error string `json:"error"`
		}
		if err := json.Unmarshal(line, &res); err != nil {
			return nil, fmt.Errorf("dòng %d: %w", n, err)
		}
		if res.Error != "" && res.TS == "" && res.Outcome == "" {
			return nil, fmt.Errorf("dòng %d: differ ghi dòng lỗi thay cho kết quả (rule %q): %s", n, res.Rule, res.Error)
		}
		ts, err := time.Parse(time.RFC3339, res.TS)
		if err != nil {
			return nil, fmt.Errorf("dòng %d: ts %q: %w", n, res.TS, err)
		}
		if ts.Before(since) {
			continue
		}
		d := out[res.Rule]
		if d == nil {
			d = &dem{}
		}
		switch res.Outcome {
		case proxy.OutcomeMatch:
			d.Match++
		case proxy.OutcomeDiff:
			d.Diff++
		case proxy.OutcomeDiffVolatile:
			d.DiffVolatile++
		case proxy.OutcomeSkip429:
			d.Skip429++
		case proxy.OutcomeSkip304:
			d.Skip304++
		case proxy.OutcomeSkipNestError:
			d.SkipNestError++
		case proxy.OutcomeGoError:
			d.GoError++
		default:
			return nil, fmt.Errorf("dòng %d: outcome lạ %q", n, res.Outcome)
		}
		d.Tong++
		out[res.Rule] = d
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("dòng %d: %w", n, err)
	}
	return out, nil
}

// render in bảng Markdown, mỗi rule một hàng, sắp theo thứ tự chữ của rule.
// Bảng này là bằng chứng dán vào PR cắt route (spec §10.4). skip_nest_error
// (leg Nest lỗi, không có mirror) hiện riêng để người đọc thấy phiên có bao
// nhiêu request Nest lỗi, nhưng KHÔNG tính vào ngưỡng (xem check).
func render(w io.Writer, d map[string]*dem) {
	rules := make([]string, 0, len(d))
	for r := range d {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	fmt.Fprintln(w, "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, r := range rules {
		c := d[r]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d | %d |\n",
			r, c.Tong, c.Match, c.Diff, c.DiffVolatile, c.Skip429, c.Skip304, c.SkipNestError, c.GoError)
	}
}

// check trả lý do KHÔNG ĐẠT của từng rule trong require, theo thứ tự đã cho
// (nil khi mọi rule đều đạt). Một rule không đạt khi match < min, hoặc
// diff + go_error > 0 (go_error tính như một diff, spec §6.2). diff_volatile
// và skip_* (kể cả skip_nest_error: lỗi phía Nest thì không có mirror, không
// có gì để đổ cho Go) không làm trượt. Rule vắng mặt trong d coi như toàn số 0.
func check(d map[string]*dem, require []string, min int) []string {
	var out []string
	for _, r := range require {
		c := d[r]
		if c == nil {
			c = &dem{}
		}
		if c.Match < min {
			out = append(out, fmt.Sprintf("rule %q: match %d < %d", r, c.Match, min))
		}
		if bad := c.Diff + c.GoError; bad > 0 {
			out = append(out, fmt.Sprintf("rule %q: diff + go_error = %d > 0", r, bad))
		}
	}
	return out
}

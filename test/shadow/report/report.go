package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// dem là số cặp của MỘT rule, theo từng outcome (spec §6.2). Tong là số dòng
// của rule, bằng tổng chín cột outcome. SkipSample đếm request mà trường
// sample của rule không chọn (spec §12.B): chúng không được mirror nên không
// bao giờ là match.
//
// Nest2xx..Nest5xx đếm MỌI dòng của rule theo nhóm status Nest (spec §11.5);
// dòng skip_sample có nestStatus 0 nên không vào nhóm nào. Match2xx là số
// match mà Nest trả 2xx — một phiên toàn 404 cũng "match" được, nên cổng
// -min-2xx đòi riêng số này.
type dem struct {
	Tong, Match, Diff, DiffVolatile, Skip429, Skip304, SkipNestError, SkipSample, GoError int

	Match2xx, Nest2xx, Nest3xx, Nest4xx, Nest5xx int
}

// mauVolatile là bằng chứng soát tay cho diff_volatile (S12): Dong là tối đa
// N dòng diff_volatile đầu tiên (thứ tự file), Tong là số dòng diff_volatile,
// Duong đếm số lần gặp mỗi đường volatile (đã chuẩn hoá [n] → [*]) trên MỌI
// dòng diff_volatile.
type mauVolatile struct {
	Dong  []proxy.Result
	Tong  int
	Duong map[string]int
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
	out, _, err := tallyDayDu(r, since, 0)
	return out, err
}

// tallyDayDu như tally, và gom thêm mẫu diff_volatile: giữ soMau dòng đầu
// tiên, đếm đường volatile trên mọi dòng diff_volatile (xem mauVolatile).
func tallyDayDu(r io.Reader, since time.Time, soMau int) (map[string]*dem, *mauVolatile, error) {
	out := map[string]*dem{}
	mau := &mauVolatile{Duong: map[string]int{}}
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
			return nil, nil, fmt.Errorf("dòng %d: %w", n, err)
		}
		if res.Error != "" && res.TS == "" && res.Outcome == "" {
			return nil, nil, fmt.Errorf("dòng %d: differ ghi dòng lỗi thay cho kết quả (rule %q): %s", n, res.Rule, res.Error)
		}
		ts, err := time.Parse(time.RFC3339, res.TS)
		if err != nil {
			return nil, nil, fmt.Errorf("dòng %d: ts %q: %w", n, res.TS, err)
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
			mau.Tong++
			if len(mau.Dong) < soMau {
				mau.Dong = append(mau.Dong, res.Result)
			}
			for _, s := range res.Diffs {
				if duong, _, ok := strings.Cut(s, ": "); ok {
					mau.Duong[proxy.ChuanHoaDuong(duong)]++
				}
			}
		case proxy.OutcomeSkip429:
			d.Skip429++
		case proxy.OutcomeSkip304:
			d.Skip304++
		case proxy.OutcomeSkipNestError:
			d.SkipNestError++
		case proxy.OutcomeSkipSample:
			d.SkipSample++
		case proxy.OutcomeGoError:
			d.GoError++
		default:
			return nil, nil, fmt.Errorf("dòng %d: outcome lạ %q", n, res.Outcome)
		}
		d.Tong++
		switch res.NestStatus / 100 {
		case 2:
			d.Nest2xx++
			if res.Outcome == proxy.OutcomeMatch {
				d.Match2xx++
			}
		case 3:
			d.Nest3xx++
		case 4:
			d.Nest4xx++
		case 5:
			d.Nest5xx++
		}
		out[res.Rule] = d
	}
	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("dòng %d: %w", n, err)
	}
	return out, mau, nil
}

// render in bảng Markdown, mỗi rule một hàng, sắp theo thứ tự chữ của rule.
// Bảng này là bằng chứng dán vào PR cắt route (spec §10.4). skip_nest_error
// (leg Nest lỗi, không có mirror) hiện riêng để người đọc thấy phiên có bao
// nhiêu request Nest lỗi, nhưng KHÔNG tính vào ngưỡng (xem check). skip_sample
// (spec §12.B) cũng vậy: số request mà trường sample không chọn. Sau chín cột
// outcome là match_2xx và số dòng theo nhóm status Nest (spec §11.5).
func render(w io.Writer, d map[string]*dem) {
	rules := make([]string, 0, len(d))
	for r := range d {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	fmt.Fprintln(w, "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | skip_sample | go_error | match_2xx | nest_2xx | nest_3xx | nest_4xx | nest_5xx |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, r := range rules {
		c := d[r]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n",
			r, c.Tong, c.Match, c.Diff, c.DiffVolatile, c.Skip429, c.Skip304, c.SkipNestError, c.SkipSample, c.GoError,
			c.Match2xx, c.Nest2xx, c.Nest3xx, c.Nest4xx, c.Nest5xx)
	}
}

// renderMau in phần mẫu diff_volatile (S12) sau bảng: các dòng mẫu (rule,
// uri, correlationId, diffs), rồi bảng đường volatile theo số lần gặp giảm
// dần (bằng nhau thì theo chữ).
func renderMau(w io.Writer, m *mauVolatile) {
	fmt.Fprintf(w, "\n### diff_volatile mẫu (%d/%d dòng)\n\n", len(m.Dong), m.Tong)
	if m.Tong == 0 {
		fmt.Fprintln(w, "(không có dòng diff_volatile nào)")
		return
	}
	for _, r := range m.Dong {
		diffs := make([]string, len(r.Diffs))
		for i, s := range r.Diffs {
			diffs[i] = "`" + s + "`"
		}
		fmt.Fprintf(w, "- `%s` `%s` `%s`: %s\n", r.Rule, r.URI, r.CorrelationID, strings.Join(diffs, "; "))
	}
	duong := make([]string, 0, len(m.Duong))
	for p := range m.Duong {
		duong = append(duong, p)
	}
	sort.Slice(duong, func(i, j int) bool {
		if m.Duong[duong[i]] != m.Duong[duong[j]] {
			return m.Duong[duong[i]] > m.Duong[duong[j]]
		}
		return duong[i] < duong[j]
	})
	fmt.Fprint(w, "\n| đường volatile | số lần |\n|---|---:|\n")
	for _, p := range duong {
		fmt.Fprintf(w, "| %s | %d |\n", p, m.Duong[p])
	}
}

// check trả lý do KHÔNG ĐẠT của từng rule trong require, theo thứ tự đã cho
// (nil khi mọi rule đều đạt). Một rule không đạt khi match < min, khi
// min2xx > 0 mà số match có status Nest 2xx < min2xx (spec §11.A DoD), hoặc
// diff + go_error > 0 (go_error tính như một diff, spec §6.2). diff_volatile
// và skip_* (kể cả skip_nest_error: lỗi phía Nest thì không có mirror, không
// có gì để đổ cho Go) không làm trượt. Rule vắng mặt trong d coi như toàn số 0.
// min và min2xx so với số match, tức chỉ tính cặp ĐÃ mirror (spec §12.B): rule
// khai sample thì phiên phải đủ dài để số cặp được mirror đạt ngưỡng, dòng
// skip_sample không bù vào.
func check(d map[string]*dem, require []string, min, min2xx int) []string {
	var out []string
	for _, r := range require {
		c := d[r]
		if c == nil {
			c = &dem{}
		}
		if c.Match < min {
			out = append(out, fmt.Sprintf("rule %q: match %d < %d", r, c.Match, min))
		}
		if min2xx > 0 && c.Match2xx < min2xx {
			out = append(out, fmt.Sprintf("rule %q: match có nest 2xx = %d < %d", r, c.Match2xx, min2xx))
		}
		if bad := c.Diff + c.GoError; bad > 0 {
			out = append(out, fmt.Sprintf("rule %q: diff + go_error = %d > 0", r, bad))
		}
	}
	return out
}

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

const (
	ruleTree = "GET /api/v1/categories/tree"
	ruleShop = "GET /api/v1/shops/{id}"
)

// dong dựng một dòng results.jsonl đúng dạng differ ghi (Nest trả 200).
func dong(t *testing.T, ts, rule, outcome string) string {
	t.Helper()
	return dongDayDu(t, proxy.Result{
		TS: ts, Rule: rule, Method: "GET", URI: "/x", CorrelationID: "req-1",
		NestStatus: 200, GoStatus: 200, Outcome: outcome, Diffs: []string{},
	})
}

// dongDayDu marshal một Result thành một dòng results.jsonl.
func dongDayDu(t *testing.T, r proxy.Result) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// dongStatus: như dong, với status Nest cho trước.
func dongStatus(t *testing.T, rule, outcome string, nestStatus int) string {
	t.Helper()
	return dongDayDu(t, proxy.Result{
		TS: "2026-09-20T03:04:05.123Z", Rule: rule, Method: "GET", URI: "/x", CorrelationID: "req-1",
		NestStatus: nestStatus, GoStatus: nestStatus, Outcome: outcome, Diffs: []string{},
	})
}

// lap trả n bản sao của một dòng.
func lap(n int, line string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = line
	}
	return out
}

func noiDong(lines ...[]string) string {
	var all []string
	for _, l := range lines {
		all = append(all, l...)
	}
	return strings.Join(all, "\n") + "\n"
}

// TestReport_Tally_DemTheoRuleVaOutcome: mỗi dòng cộng vào đúng rule và
// đúng cột outcome, kể cả skip_sample (spec §12.B); tổng là số dòng của rule;
// dòng trống bị bỏ qua.
func TestReport_Tally_DemTheoRuleVaOutcome(t *testing.T) {
	ts := "2026-09-20T03:04:05.123Z"
	in := noiDong(
		lap(3, dong(t, ts, ruleTree, proxy.OutcomeMatch)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeDiff)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeDiffVolatile)),
		lap(2, dong(t, ts, ruleTree, proxy.OutcomeSkip429)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeSkip304)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeGoError)),
		lap(2, dong(t, ts, ruleTree, proxy.OutcomeSkipNestError)),
		lap(3, dongStatus(t, ruleTree, proxy.OutcomeSkipSample, 0)),
		[]string{""},
		lap(2, dong(t, ts, ruleShop, proxy.OutcomeMatch)),
	)
	got, err := tally(strings.NewReader(in), time.Time{})
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	want := map[string]*dem{
		ruleTree: {Tong: 14, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, SkipSample: 3,
			GoError: 1, Match2xx: 3, Nest2xx: 11},
		ruleShop: {Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tally:\n nhận %s\n muốn %s", inDem(got), inDem(want))
	}
}

// TestReport_Tally_NhomStatusNest (spec §11.5): đếm theo nhóm status của
// Nest (2xx, 3xx, 4xx, 5xx) trên MỌI dòng của rule, và riêng số match có
// status Nest 2xx — cổng -min-2xx dùng số này để một phiên toàn 404 không
// "đạt" được. Dòng skip_sample có nestStatus 0 (proxy không chờ response) nên
// không vào nhóm nào.
func TestReport_Tally_NhomStatusNest(t *testing.T) {
	in := noiDong([]string{
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 200),
		dongStatus(t, ruleShop, proxy.OutcomeDiff, 201),
		dongStatus(t, ruleShop, proxy.OutcomeSkip304, 304),
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 404),
		dongStatus(t, ruleShop, proxy.OutcomeSkip429, 429),
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 500),
		dongStatus(t, ruleShop, proxy.OutcomeSkipNestError, 502),
		dongStatus(t, ruleShop, proxy.OutcomeSkipSample, 0),
	})
	got, err := tally(strings.NewReader(in), time.Time{})
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	want := dem{Tong: 8, Match: 3, Diff: 1, Skip304: 1, Skip429: 1, SkipNestError: 1, SkipSample: 1,
		Match2xx: 1, Nest2xx: 2, Nest3xx: 1, Nest4xx: 2, Nest5xx: 2}
	if got[ruleShop] == nil || *got[ruleShop] != want {
		t.Errorf("tally: nhận %+v, muốn %+v", got[ruleShop], want)
	}
}

// TestReport_Tally_Skip429KhongMirror (S42): Nest trả 429 thì proxy không
// mirror, và dòng JSONDiffer THẬT ghi ra có goStatus 0. Report vẫn đếm dòng
// đó ở cột skip_429 và nhóm nest_4xx, không tính vào match.
func TestReport_Tally_Skip429KhongMirror(t *testing.T) {
	var buf bytes.Buffer
	proxy.NewDiffer(&buf, nil).Compare(proxy.Rule{Match: ruleShop},
		httptest.NewRequest(http.MethodGet, "/api/v1/shops/x", nil),
		&proxy.Captured{Status: http.StatusTooManyRequests, Header: http.Header{}, Body: []byte(`{}`)}, nil)
	got, err := tally(&buf, time.Time{})
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	want := dem{Tong: 1, Skip429: 1, Nest4xx: 1}
	if got[ruleShop] == nil || *got[ruleShop] != want {
		t.Errorf("tally: nhận %+v, muốn %+v", got[ruleShop], want)
	}
}

// inDem in bảng đếm để báo lỗi dễ đọc (map giữ con trỏ, %v chỉ in địa chỉ).
func inDem(m map[string]*dem) string {
	var b strings.Builder
	for k, v := range m {
		fmt.Fprintf(&b, "%s: %+v; ", k, *v)
	}
	return b.String()
}

// TestReport_Tally_Since: -since chỉ đếm một phiên: dòng có ts TRƯỚC mốc bị
// bỏ, dòng đúng mốc và sau mốc được đếm.
func TestReport_Tally_Since(t *testing.T) {
	in := noiDong([]string{
		dong(t, "2026-09-20T02:59:59.999Z", ruleTree, proxy.OutcomeDiff),
		dong(t, "2026-09-20T03:00:00.000Z", ruleTree, proxy.OutcomeMatch),
		dong(t, "2026-09-20T04:00:00.000Z", ruleTree, proxy.OutcomeMatch),
	})
	since := time.Date(2026, 9, 20, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600)) // = 03:00:00Z
	got, err := tally(strings.NewReader(in), since)
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	if want := (dem{Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2}); got[ruleTree] == nil || *got[ruleTree] != want {
		t.Errorf("tally -since: nhận %+v, muốn %+v", got[ruleTree], want)
	}
}

// TestReport_Tally_DongHong: dòng không đọc được là LỖI kèm số dòng, không
// lặng lẽ bỏ qua: một dòng bị bỏ có thể chính là dòng diff.
func TestReport_Tally_DongHong(t *testing.T) {
	ok := dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)
	tests := []struct{ ten, line, want string }{
		{"JSON hỏng", `{"ts":`, "dòng 2"},
		{"outcome lạ", dong(t, "2026-09-20T03:04:05.123Z", ruleTree, "banana"), `outcome lạ "banana"`},
		{"thiếu outcome", `{"ts":"2026-09-20T03:04:05.123Z","rule":"x","error":"marshal result"}`, `outcome lạ ""`},
		{"ts hỏng", dong(t, "hôm qua", ruleTree, proxy.OutcomeMatch), `ts "hôm qua"`},
		// Đúng dạng dòng dự phòng differ ghi khi marshal Result lỗi
		// (internal/proxy/differ.go): không ts, không outcome, có "error".
		{"dòng dự phòng của differ",
			fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
				ruleTree, "GET", "/api/v1/categories/tree", "json: lỗi thử"),
			`dòng 2: differ ghi dòng lỗi thay cho kết quả (rule "GET /api/v1/categories/tree"): marshal result: json: lỗi thử`},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := tally(strings.NewReader(ok+"\n"+tc.line+"\n"), time.Time{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, muốn lỗi chứa %q", err, tc.want)
			}
		})
	}
}

// TestReport_Tally_DongQuaDai: lỗi của Scanner (dòng dài quá trần) cũng
// phải kèm số dòng — không thì người vận hành phải tự dò trong file hàng
// trăm nghìn dòng.
func TestReport_Tally_DongQuaDai(t *testing.T) {
	cu := tranDong
	tranDong = 1024
	t.Cleanup(func() { tranDong = cu })

	ok := dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)
	dai := `{"diffs":["` + strings.Repeat("x", 2048) + `"]}`
	_, err := tally(strings.NewReader(ok+"\n"+ok+"\n"+dai+"\n"+ok+"\n"), time.Time{})
	if err == nil || !strings.Contains(err.Error(), "dòng 3") || !strings.Contains(err.Error(), "token too long") {
		t.Errorf("err = %v, muốn lỗi chứa \"dòng 3\" và \"token too long\"", err)
	}
}

// TestReport_Render_BangMarkdown: bảng Markdown theo rule (sắp theo chữ),
// cột tổng rồi tám cột outcome của spec §6.3 (skip_nest_error đứng cạnh các
// cột skip, skip_sample — spec §12.B — ngay sau nó), rồi match_2xx và bốn cột
// nhóm status Nest (spec §11.5).
func TestReport_Render_BangMarkdown(t *testing.T) {
	var buf bytes.Buffer
	render(&buf, map[string]*dem{
		ruleTree: {Tong: 15, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, SkipSample: 4,
			GoError: 1, Match2xx: 2, Nest2xx: 6, Nest3xx: 1, Nest4xx: 2, Nest5xx: 2},
		ruleShop: {Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2},
	})
	want := "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | skip_sample | go_error | match_2xx | nest_2xx | nest_3xx | nest_4xx | nest_5xx |\n" +
		"|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n" +
		"| GET /api/v1/categories/tree | 15 | 3 | 1 | 1 | 2 | 1 | 2 | 4 | 1 | 2 | 6 | 1 | 2 | 2 |\n" +
		"| GET /api/v1/shops/{id} | 2 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 2 | 2 | 0 | 0 | 0 |\n"
	if buf.String() != want {
		t.Errorf("render:\n nhận\n%s muốn\n%s", buf.String(), want)
	}
}

// TestReport_Check: rule trong -require không đạt khi match < min, hoặc
// diff + go_error > 0. diff_volatile và skip (kể cả skip_nest_error: lỗi phía
// Nest, không có mirror) không làm trượt; rule không bắt buộc có diff cũng
// không; rule bắt buộc vắng mặt là match 0. -min so với số match, tức chỉ tính
// cặp ĐÃ mirror: dòng skip_sample không bù được match thiếu (spec §12.B).
func TestReport_Check(t *testing.T) {
	tests := []struct {
		ten     string
		d       map[string]*dem
		require []string
		want    []string
	}{
		{"đạt", map[string]*dem{ruleTree: {Tong: 210, Match: 200, DiffVolatile: 4, Skip429: 3, Skip304: 3}},
			[]string{ruleTree}, nil},
		{"skip_nest_error không làm trượt", map[string]*dem{ruleTree: {Tong: 205, Match: 200, SkipNestError: 5}},
			[]string{ruleTree}, nil},
		{"skip_sample không làm trượt", map[string]*dem{ruleTree: {Tong: 500, Match: 200, SkipSample: 300}},
			[]string{ruleTree}, nil},
		{"skip_sample không tính vào -min", map[string]*dem{ruleTree: {Tong: 450, Match: 199, SkipSample: 251}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": match 199 < 200`}},
		{"thiếu match", map[string]*dem{ruleTree: {Tong: 199, Match: 199}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": match 199 < 200`}},
		{"có diff", map[string]*dem{ruleTree: {Tong: 201, Match: 200, Diff: 1}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": diff + go_error = 1 > 0`}},
		{"có go_error", map[string]*dem{ruleTree: {Tong: 202, Match: 200, GoError: 2}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": diff + go_error = 2 > 0`}},
		{"vắng mặt", map[string]*dem{},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": match 0 < 200`}},
		{"rule không bắt buộc có diff", map[string]*dem{ruleTree: {Tong: 200, Match: 200}, ruleShop: {Tong: 1, Diff: 1}},
			[]string{ruleTree}, nil},
		{"không -require", map[string]*dem{ruleShop: {Tong: 1, Diff: 1}}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			if got := check(tc.d, tc.require, 200, 0); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("check = %q, muốn %q", got, tc.want)
			}
		})
	}
}

// TestReport_Check_Min2xx (spec §11.A DoD): -min-2xx N đòi mỗi rule trong
// -require có ít nhất N cặp match mà Nest trả 2xx. 0 là tắt.
func TestReport_Check_Min2xx(t *testing.T) {
	d := map[string]*dem{ruleShop: {Tong: 250, Match: 250, Match2xx: 149, Nest2xx: 149, Nest4xx: 101}}
	if got := check(d, []string{ruleShop}, 200, 0); got != nil {
		t.Errorf("min2xx = 0 (tắt): check = %q, muốn nil", got)
	}
	if got := check(d, []string{ruleShop}, 200, 149); got != nil {
		t.Errorf("min2xx = 149: check = %q, muốn nil", got)
	}
	want := []string{`rule "GET /api/v1/shops/{id}": match có nest 2xx = 149 < 150`}
	if got := check(d, []string{ruleShop}, 200, 150); !reflect.DeepEqual(got, want) {
		t.Errorf("min2xx = 150: check = %q, muốn %q", got, want)
	}
}

// TestReport_MauVolatile (S12): -mau-volatile N in N dòng diff_volatile đầu
// tiên (rule, uri, correlationId, diffs) và các đường volatile (đã chuẩn hoá
// chỉ số mảng) xếp theo số lần gặp trên MỌI dòng diff_volatile — bằng chứng
// soát tay dán vào PR cắt route.
func TestReport_MauVolatile(t *testing.T) {
	vol := func(uri, cid string, diffs ...string) string {
		return dongDayDu(t, proxy.Result{
			TS: "2026-09-20T03:04:05.123Z", Rule: ruleShop, Method: "GET", URI: uri, CorrelationID: cid,
			NestStatus: 200, GoStatus: 200, Outcome: proxy.OutcomeDiffVolatile, Diffs: diffs,
		})
	}
	in := noiDong([]string{
		vol("/api/v1/shops/a", "req-1", `data.viewedAt: nest="a" go="b"`),
		dong(t, "2026-09-20T03:04:05.123Z", ruleShop, proxy.OutcomeMatch),
		vol("/api/v1/shops/b", "req-2", `data.skus[0].soldCount: nest="1" go="2"`, `data.viewedAt: nest="c" go="d"`),
		vol("/api/v1/shops/c", "req-3", `data.skus[3].soldCount: nest="1" go="2"`),
	})
	_, mau, err := tallyDayDu(strings.NewReader(in), time.Time{}, 2)
	if err != nil {
		t.Fatalf("tallyDayDu: %v", err)
	}
	var buf bytes.Buffer
	renderMau(&buf, mau)
	want := "\n### diff_volatile mẫu (2/3 dòng)\n\n" +
		"- `GET /api/v1/shops/{id}` `/api/v1/shops/a` `req-1`: `data.viewedAt: nest=\"a\" go=\"b\"`\n" +
		"- `GET /api/v1/shops/{id}` `/api/v1/shops/b` `req-2`: `data.skus[0].soldCount: nest=\"1\" go=\"2\"`; `data.viewedAt: nest=\"c\" go=\"d\"`\n" +
		"\n| đường volatile | số lần |\n|---|---:|\n" +
		"| data.skus[*].soldCount | 2 |\n" +
		"| data.viewedAt | 2 |\n"
	if buf.String() != want {
		t.Errorf("renderMau:\n nhận\n%s\n muốn\n%s", buf.String(), want)
	}

	buf.Reset()
	_, rong, err := tallyDayDu(strings.NewReader(dong(t, "2026-09-20T03:04:05.123Z", ruleShop, proxy.OutcomeMatch)+"\n"), time.Time{}, 5)
	if err != nil {
		t.Fatalf("tallyDayDu: %v", err)
	}
	renderMau(&buf, rong)
	if want := "\n### diff_volatile mẫu (0/0 dòng)\n\n(không có dòng diff_volatile nào)\n"; buf.String() != want {
		t.Errorf("renderMau khi không có dòng nào:\n nhận %q\n muốn %q", buf.String(), want)
	}
}

// TestReport_Run: đường dòng lệnh đầy đủ. Exit 0 khi đạt (hoặc không có
// -require), 1 khi không đạt, 2 khi dùng sai hay không đọc được đầu vào.
// Rule bắt buộc vắng mặt vẫn có hàng (toàn số 0) trong bảng.
func TestReport_Run(t *testing.T) {
	in := filepath.Join(t.TempDir(), "results.jsonl")
	body := noiDong(
		lap(1, dong(t, "2026-09-19T23:00:00.000Z", ruleTree, proxy.OutcomeDiff)), // phiên trước
		lap(3, dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)),
	)
	if err := os.WriteFile(in, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ten        string
		args       []string
		wantExit   int
		stdoutChua string
		stderrChua string
	}{
		{"không -require", []string{"-in", in}, 0, "| GET /api/v1/categories/tree | 4 | 3 | 1 |", ""},
		{"-require đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3"},
			0, "| GET /api/v1/categories/tree | 3 | 3 | 0 |", ""},
		{"-require thiếu match", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree},
			1, "| GET /api/v1/categories/tree | 3 | 3 |", "match 3 < 200"},
		{"-require dính diff phiên trước", []string{"-in", in, "-require", ruleTree, "-min", "3"},
			1, "", "diff + go_error = 1 > 0"},
		{"-require lặp, rule vắng mặt", []string{"-in", in, "-require", ruleTree, "-require", ruleShop, "-min", "1"},
			1, "| GET /api/v1/shops/{id} | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |", `rule "GET /api/v1/shops/{id}": match 0 < 1`},
		{"-min-2xx đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3", "-min-2xx", "3"},
			0, "| GET /api/v1/categories/tree | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 3 | 3 | 0 | 0 | 0 |", ""},
		{"-min-2xx không đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3", "-min-2xx", "4"},
			1, "", "match có nest 2xx = 3 < 4"},
		{"-mau-volatile", []string{"-in", in, "-mau-volatile", "5"}, 0, "(không có dòng diff_volatile nào)", ""},
		{"-min-2xx âm", []string{"-in", in, "-min-2xx", "-1"}, 2, "", "-min-2xx"},
		{"-mau-volatile âm", []string{"-in", in, "-mau-volatile", "-1"}, 2, "", "-mau-volatile"},
		{"file không có", []string{"-in", in + ".khong"}, 2, "", "no such file"},
		{"-since hỏng", []string{"-in", in, "-since", "hôm qua"}, 2, "", "-since"},
		{"đối số thừa", []string{"-in", in, "thua"}, 2, "", "thua"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != tc.wantExit {
				t.Errorf("exit %d, muốn %d\nstdout:\n%s\nstderr:\n%s", got, tc.wantExit, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.stdoutChua) {
				t.Errorf("stdout thiếu %q:\n%s", tc.stdoutChua, stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.stderrChua) {
				t.Errorf("stderr thiếu %q:\n%s", tc.stderrChua, stderr.String())
			}
		})
	}
}

// TestReport_Run_SkipSample (spec §12.B): phiên có rule khai sample. Bảng có
// cột skip_sample, tổng gồm cả dòng skip_sample, và -min so với số match (cặp
// đã mirror), không với tổng: 3 match + 2 skip_sample đạt -min 3 nhưng không
// đạt -min 4.
func TestReport_Run_SkipSample(t *testing.T) {
	in := filepath.Join(t.TempDir(), "results.jsonl")
	body := noiDong(
		lap(3, dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)),
		lap(2, dongStatus(t, ruleTree, proxy.OutcomeSkipSample, 0)),
	)
	if err := os.WriteFile(in, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	const hang = "| GET /api/v1/categories/tree | 5 | 3 | 0 | 0 | 0 | 0 | 0 | 2 | 0 | 3 | 3 | 0 | 0 | 0 |"
	for _, tc := range []struct {
		min        string
		wantExit   int
		stderrChua string
	}{
		{"3", 0, ""},
		{"4", 1, `rule "GET /api/v1/categories/tree": match 3 < 4`},
	} {
		var stdout, stderr bytes.Buffer
		if got := run([]string{"-in", in, "-require", ruleTree, "-min", tc.min}, &stdout, &stderr); got != tc.wantExit {
			t.Errorf("-min %s: exit %d, muốn %d\nstderr:\n%s", tc.min, got, tc.wantExit, stderr.String())
		}
		if !strings.Contains(stdout.String(), hang) {
			t.Errorf("-min %s: stdout thiếu %q:\n%s", tc.min, hang, stdout.String())
		}
		if !strings.Contains(stderr.String(), tc.stderrChua) {
			t.Errorf("-min %s: stderr thiếu %q:\n%s", tc.min, tc.stderrChua, stderr.String())
		}
	}
}

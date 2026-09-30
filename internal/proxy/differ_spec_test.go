package proxy

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// soSpec so một cặp (cùng status 200) theo rule mang spec, trả dòng kết quả.
func soSpec(t *testing.T, spec *CompareSpec, nestBody, goBody string) Result {
	t.Helper()
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	d.Compare(Rule{Match: "GET /api/v1/x", Spec: spec}, httptest.NewRequest("GET", "/api/v1/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(nestBody)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(goBody)})
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0]
}

// muonOutcome: outcome và diffs phải đúng y như muốn (diffs đã sắp xếp).
func muonOutcome(t *testing.T, r Result, outcome string, diffs ...string) {
	t.Helper()
	if diffs == nil {
		diffs = []string{}
	}
	if r.Outcome != outcome || !reflect.DeepEqual(r.Diffs, diffs) {
		t.Errorf("nhận outcome %q diffs %q\n muốn outcome %q diffs %q", r.Outcome, r.Diffs, outcome, diffs)
	}
}

// TestDiffer_LechCoKind (spec §11.5): walk trả danh sách lệch có Kind; chỉ
// Kind gia-tri (lá cùng kiểu JSON, khác giá trị) mới có thể là volatile.
// Chuỗi trong Diffs giữ dạng "<path>: <msg>".
func TestDiffer_LechCoKind(t *testing.T) {
	type pk struct{ path, kind string }
	c := func(status int, body string) *Captured {
		return &Captured{Status: status, Header: http.Header{}, Body: []byte(body)}
	}
	tests := []struct {
		ten          string
		nest, goResp *Captured
		want         []pk
	}{
		{"lá cùng kiểu khác giá trị", c(200, `{"a":1}`), c(200, `{"a":2}`), []pk{{"a", lechGiaTri}}},
		{"chuỗi vs số", c(200, `{"a":"5"}`), c(200, `{"a":5}`), []pk{{"a", lechKieu}}},
		{"null vs chuỗi", c(200, `{"a":null}`), c(200, `{"a":"x"}`), []pk{{"a", lechKieu}}},
		{"object vs mảng", c(200, `{"a":{"b":1}}`), c(200, `{"a":[1]}`), []pk{{"a", lechKieu}}},
		{"go thiếu key", c(200, `{"a":1}`), c(200, `{}`), []pk{{"a", lechThieuKey}}},
		{"go thừa key", c(200, `{}`), c(200, `{"a":1}`), []pk{{"a", lechThuaKey}}},
		{"độ dài mảng", c(200, `{"a":[1]}`), c(200, `{"a":[1,2]}`), []pk{{"a", lechDoDai}}},
		{"lá trong mảng", c(200, `{"a":[1,2]}`), c(200, `{"a":[1,3]}`), []pk{{"a[1]", lechGiaTri}}},
		{"status", c(200, `{}`), c(404, `{}`), []pk{{"status", lechStatus}}},
		{"thân nest không phải JSON", c(200, `nope`), c(200, `{}`), []pk{{"body", lechKieu}}},
		{"thân hai bên không phải JSON, khác nhau", c(200, `a`), c(200, `b`), []pk{{"body", lechKieu}}},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			var got []pk
			for _, l := range newTestDiffer(&bytes.Buffer{}, nil).soSanh(nil, tc.nest, tc.goResp) {
				got = append(got, pk{l.Path, l.Kind})
				if !strings.HasPrefix(l.String(), at(l.Path)+": ") {
					t.Errorf("chuỗi lệch %q không có dạng \"<path>: <msg>\"", l.String())
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("lệch = %v, muốn %v", got, tc.want)
			}
		})
	}
}

// specDescendants: descendants khai unordered data theo by [depth].
var specDescendants = &CompareSpec{Unordered: map[string][]string{"data": {"depth"}}}

// TestDiffer_Unordered_HoanViTrongDoanLaMatch (S21): trong một đoạn liên
// tiếp có khoá by bằng nhau (cùng depth), thứ tự không quan trọng.
func TestDiffer_Unordered_HoanViTrongDoanLaMatch(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1},{"id":"c","depth":2},{"id":"d","depth":2}]}`,
		`{"data":[{"id":"b","depth":1},{"id":"a","depth":1},{"id":"d","depth":2},{"id":"c","depth":2}]}`),
		OutcomeMatch)
}

// TestDiffer_Unordered_SaiThuTuNhomLaDiff (S21): dãy khoá by phải bằng nhau
// theo vị trí — depth bị xếp sai là diff, dù cùng multiset phần tử.
func TestDiffer_Unordered_SaiThuTuNhomLaDiff(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"c","depth":2}]}`,
		`{"data":[{"id":"c","depth":2},{"id":"a","depth":1}]}`),
		OutcomeDiff, "data: thứ tự nhóm theo [depth] lệch tại [0]: nest=[1] go=[2]")
}

// TestDiffer_SpecNil_GiuHanhVi1a: rule không khai spec thì mảng so theo vị
// trí như lát 1a — hoán vị là diff.
func TestDiffer_SpecNil_GiuHanhVi1a(t *testing.T) {
	muonOutcome(t, soSpec(t, nil, `{"data":[1,2]}`, `{"data":[2,1]}`),
		OutcomeDiff, "data[0]: nest=\"1\" go=\"2\"", "data[1]: nest=\"2\" go=\"1\"")
}

// TestDiffer_Unordered_ByRongLaMultisetCaMang: viết tắt `unordered: [data]`
// (by rỗng) so cả mảng như một multiset.
func TestDiffer_Unordered_ByRongLaMultisetCaMang(t *testing.T) {
	spec := &CompareSpec{Unordered: map[string][]string{"data": {}}}
	muonOutcome(t, soSpec(t, spec, `{"data":[3,1,2,{"a":1}]}`, `{"data":[{"a":1},1,2,3]}`), OutcomeMatch)
	muonOutcome(t, soSpec(t, spec, `{"data":[1,1,2]}`, `{"data":[1,2,2]}`),
		OutcomeDiff, `data: go thừa phần tử [2]: 2`, `data: nest [1] không có ở go: 1`)
}

// TestDiffer_Unordered_DoDaiLech: độ dài lệch là diff (không bao giờ volatile).
func TestDiffer_Unordered_DoDaiLech(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1}]}`,
		`{"data":[{"id":"a","depth":1}]}`),
		OutcomeDiff, "data: độ dài mảng nest=2 go=1")
}

// specImages: images khai unordered data theo [position, createdAt], và
// updatedAt của từng ảnh là volatile (để thử ghép cặp theo id).
var specImages = &CompareSpec{
	Unordered: map[string][]string{"data": {"position", "createdAt"}},
	Volatile:  map[string]bool{"data[*].updatedAt": true},
}

// TestDiffer_Unordered_GhepCapTheoID_Volatile: phần tử lệch trong mảng
// unordered được ghép cặp theo id rồi walk tiếp, nên lệch lá ở đường
// volatile vẫn ra diff_volatile. Đường dùng chỉ số phía NEST.
func TestDiffer_Unordered_GhepCapTheoID_Volatile(t *testing.T) {
	muonOutcome(t, soSpec(t, specImages,
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u1"},{"id":"y","position":0,"createdAt":"t","updatedAt":"u2"}]}`,
		`{"data":[{"id":"y","position":0,"createdAt":"t","updatedAt":"u2"},{"id":"x","position":0,"createdAt":"t","updatedAt":"u9"}]}`),
		OutcomeDiffVolatile, `data[0].updatedAt: nest="u1" go="u9"`)
}

// TestDiffer_Unordered_KhongCoCap: phần tử không ghép được thành "phan-tu".
// Có id thì nêu id; không có id thì nêu dạng chuẩn hoá của phần tử.
func TestDiffer_Unordered_KhongCoCap(t *testing.T) {
	muonOutcome(t, soSpec(t, specImages,
		`{"data":[{"id":"x","position":0,"createdAt":"t"},{"id":"y","position":0,"createdAt":"t"}]}`,
		`{"data":[{"id":"y","position":0,"createdAt":"t"},{"id":"z","position":0,"createdAt":"t"}]}`),
		OutcomeDiff, `data: go thừa phần tử [1] (id=z)`, `data: nest [0] (id=x) không có ở go`)
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"depth":1,"n":"a"},{"depth":1,"n":"b"}]}`,
		`{"data":[{"depth":1,"n":"a"},{"depth":1,"n":"c"}]}`),
		OutcomeDiff, `data: go thừa phần tử [1]: {"depth":1,"n":"c"}`, `data: nest [1] không có ở go: {"depth":1,"n":"b"}`)
}

// TestDiffer_Unordered_ThieuFieldByLaDiff (X1): phần tử thiếu một field by
// (ở bất kỳ bên nào) hoặc không phải object là diff "phan-tu", không được coi
// field vắng là null. Nếu coi là null, một tên by gõ sai (vd "postion") cho
// mọi phần tử cùng khoá [null,…], cả mảng thành một multiset và lệch thứ tự
// thật bị nuốt thành match.
func TestDiffer_Unordered_ThieuFieldByLaDiff(t *testing.T) {
	goSai := &CompareSpec{Unordered: map[string][]string{"data": {"postion", "createdAt"}}}
	muonOutcome(t, soSpec(t, goSai,
		`{"data":[{"id":"a","position":0,"createdAt":"t"},{"id":"b","position":1,"createdAt":"t"}]}`,
		`{"data":[{"id":"b","position":1,"createdAt":"t"},{"id":"a","position":0,"createdAt":"t"}]}`),
		OutcomeDiff, `data: phần tử [0] thiếu field by "postion" (nest)`)
	// Chỉ phía Go thiếu field by.
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1}]}`,
		`{"data":[{"id":"a","depth":1},{"id":"b"}]}`),
		OutcomeDiff, `data: phần tử [1] thiếu field by "depth" (go)`)
	// Phần tử không phải object khi by khác rỗng.
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1}]}`,
		`{"data":[{"id":"a","depth":1},2]}`),
		OutcomeDiff, `data: phần tử [1] không phải object, không lấy được field by [depth] (go)`)
	// Field by có mặt với giá trị null vẫn là khoá hợp lệ (khác với vắng).
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":null},{"id":"b","depth":null}]}`,
		`{"data":[{"id":"b","depth":null},{"id":"a","depth":null}]}`),
		OutcomeMatch)
}

// mangDepthDuyNhat dựng mảng n phần tử {"id", "depth": i}: khoá by [depth]
// duy nhất nên walkKhongThuTu chia thành n đoạn một phần tử — ca xấu nhất cho
// cấp phát theo đoạn.
func mangDepthDuyNhat(n int) []any {
	a := make([]any, n)
	for i := range a {
		a[i] = map[string]any{"id": "x", "depth": json.Number(strconv.Itoa(i))}
	}
	return a
}

// TestDiffer_Unordered_CapPhatTheoDoan (X3): soDoan cấp phát theo độ dài
// ĐOẠN, không theo độ dài cả mảng. Cấp phát theo cả mảng cho mỗi đoạn là
// O(n²): mảng 10000 phần tử khoá duy nhất tốn ~100 MB chỉ cho cờ "có cặp".
func TestDiffer_Unordered_CapPhatTheoDoan(t *testing.T) {
	const n = 10000
	nest, goResp := mangDepthDuyNhat(n), mangDepthDuyNhat(n)
	d := newTestDiffer(&bytes.Buffer{}, nil)
	var truoc, sau runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&truoc)
	ds := d.walkKhongThuTu(specDescendants, "data", nest, goResp, []string{"depth"})
	runtime.ReadMemStats(&sau)
	if len(ds) != 0 {
		t.Fatalf("hai mảng giống hệt: lệch = %v, muốn không lệch", ds)
	}
	if capPhat := sau.TotalAlloc - truoc.TotalAlloc; capPhat > 32<<20 {
		t.Errorf("so mảng %d phần tử khoá duy nhất cấp phát %d MB, muốn ≤ 32 MB (cấp phát theo đoạn, O(n))", n, capPhat>>20)
	}
}

// BenchmarkDiffer_Unordered_KhoaDuyNhat: so mảng unordered lớn có khoá by
// duy nhất (chuẩn bị cho /products mảng lớn ở 1c).
func BenchmarkDiffer_Unordered_KhoaDuyNhat(b *testing.B) {
	nest, goResp := mangDepthDuyNhat(5000), mangDepthDuyNhat(5000)
	d := newTestDiffer(&bytes.Buffer{}, nil)
	b.ReportAllocs()
	for b.Loop() {
		d.walkKhongThuTu(specDescendants, "data", nest, goResp, []string{"depth"})
	}
}

// specVolatile: detail khai các lá hay đổi.
var specVolatile = &CompareSpec{Volatile: map[string]bool{
	"data.viewedAt": true, "data.skus[*].soldCount": true,
}}

// TestDiffer_Volatile (spec §6.2 luật 5, §11.5): diff_volatile khi và chỉ
// khi MỌI lệch là giá trị lá cùng kiểu ở đường volatile. Mất key, lệch kiểu,
// lệch status, hay trộn với một lệch không volatile vẫn là diff.
func TestDiffer_Volatile(t *testing.T) {
	muonOutcome(t, soSpec(t, specVolatile,
		`{"data":{"viewedAt":"a","skus":[{"soldCount":1},{"soldCount":2}]}}`,
		`{"data":{"viewedAt":"b","skus":[{"soldCount":1},{"soldCount":5}]}}`),
		OutcomeDiffVolatile, `data.skus[1].soldCount: nest="2" go="5"`, `data.viewedAt: nest="a" go="b"`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":"a"}}`, `{"data":{}}`),
		OutcomeDiff, `data.viewedAt: go thiếu key`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":5}}`, `{"data":{"viewedAt":"5"}}`),
		OutcomeDiff, `data.viewedAt: lệch kiểu nest=số 5 go=chuỗi "5"`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":"a","name":"x"}}`, `{"data":{"viewedAt":"b","name":"y"}}`),
		OutcomeDiff, `data.name: nest="x" go="y"`, `data.viewedAt: nest="a" go="b"`)

	var buf bytes.Buffer
	newTestDiffer(&buf, nil).Compare(Rule{Match: "GET /api/v1/x", Spec: specVolatile}, httptest.NewRequest("GET", "/api/v1/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"viewedAt":"a"}}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{"data":{"viewedAt":"b"}}`)})
	muonOutcome(t, docKetQua(t, &buf)[0], OutcomeDiff, `data.viewedAt: nest="a" go="b"`, `status: nest=200 go=404`)
}

// TestDiffer_LechKieuNeuRoKieu: lệch kiểu ở lá phải nêu kiểu JSON của từng
// bên. json.Number là kiểu string nên %#v in số 5 và chuỗi "5" giống hệt
// nhau ("5") — đúng cái bẫy decimal/tiền (chuỗi hay số) mà cuộc port phải
// bắt, hiện lên như một diff vô lý.
func TestDiffer_LechKieuNeuRoKieu(t *testing.T) {
	tests := []struct{ nest, goResp, muon string }{
		{`{"a":5}`, `{"a":"5"}`, `a: lệch kiểu nest=số 5 go=chuỗi "5"`},
		{`{"a":"100.00"}`, `{"a":100}`, `a: lệch kiểu nest=chuỗi "100.00" go=số 100`},
		{`{"a":null}`, `{"a":"x"}`, `a: lệch kiểu nest=null go=chuỗi "x"`},
		{`{"a":true}`, `{"a":1}`, `a: lệch kiểu nest=bool true go=số 1`},
		{`{"a":"x"}`, `{"a":{"b":1}}`, `a: lệch kiểu nest=chuỗi "x" go=object {"b":1}`},
		{`{"a":1}`, `{"a":[1]}`, `a: lệch kiểu nest=số 1 go=mảng [1]`},
	}
	for _, tc := range tests {
		muonOutcome(t, soSpec(t, nil, tc.nest, tc.goResp), OutcomeDiff, tc.muon)
	}
}

// TestCompareSpec_ChiUnordered: golden replay chỉ áp unordered, không nới
// volatile (dữ liệu fixture đóng băng). An toàn với spec nil.
func TestCompareSpec_ChiUnordered(t *testing.T) {
	var khong *CompareSpec
	if got := khong.ChiUnordered(); got != nil {
		t.Errorf("nil.ChiUnordered() = %+v, muốn nil", got)
	}
	if got := specVolatile.ChiUnordered(); got != nil {
		t.Errorf("spec chỉ có volatile: ChiUnordered() = %+v, muốn nil", got)
	}
	got := specImages.ChiUnordered()
	if got == nil || !reflect.DeepEqual(got.Unordered, specImages.Unordered) || got.Volatile != nil {
		t.Errorf("ChiUnordered() = %+v, muốn chỉ Unordered %v", got, specImages.Unordered)
	}
	if !specImages.Volatile["data[*].updatedAt"] {
		t.Error("ChiUnordered sửa spec gốc")
	}
	// Áp vào differ: lệch volatile thành diff thường.
	muonOutcome(t, soSpec(t, specImages.ChiUnordered(),
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u1"}]}`,
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u9"}]}`),
		OutcomeDiff, `data[0].updatedAt: nest="u1" go="u9"`)
}

// TestDiffer_Unordered_PopularKhongCoID (spec SP1 §13.A2 "Proxy", S50; KS1d Pp
// Q5): rule popular khai đúng khối YAML của spec — `unordered` theo
// [searchCount] ở data.items. Item {query, searchCount} KHÔNG có id nên
// differ không ghép cặp theo id:
//   - đảo thứ tự trong một nhóm cùng searchCount (hai plan của cùng dữ liệu) ⇒
//     match;
//   - lệch TẬP ở biên LIMIT 20 (cùng độ dài, khác phần tử trong nhóm) ⇒ diff,
//     nêu nguyên phần tử hai phía — unordered không gỡ được (NB-018);
//   - lệch chữ hoa/thường của query trong nhóm (NB-020) cũng là lệch phần tử;
//   - nhóm xếp sai thứ tự, hay searchCount lệch ⇒ diff thứ tự nhóm.
func TestDiffer_Unordered_PopularKhongCoID(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/search/popular"
  mode: shadow
  unordered:
    - path: data.items
      by: [searchCount]
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	spec := tbl.Match("GET", "/api/v1/search/popular").Spec
	if !reflect.DeepEqual(spec, &CompareSpec{Unordered: map[string][]string{"data.items": {"searchCount"}}}) {
		t.Fatalf("Spec = %+v", spec)
	}
	than := func(items string) string {
		return `{"success":true,"data":{"items":` + items + `},"msg":"Thao tác thành công"}`
	}
	const dau = `{"query":"iphone","searchCount":5},`
	muonOutcome(t, soSpec(t, spec,
		than(`[`+dau+`{"query":"q01","searchCount":1},{"query":"q02","searchCount":1},{"query":"q03","searchCount":1}]`),
		than(`[`+dau+`{"query":"q03","searchCount":1},{"query":"q01","searchCount":1},{"query":"q02","searchCount":1}]`)),
		OutcomeMatch)
	muonOutcome(t, soSpec(t, spec, than(`[]`), than(`[]`)), OutcomeMatch)
	muonOutcome(t, soSpec(t, spec,
		than(`[`+dau+`{"query":"q01","searchCount":1},{"query":"q02","searchCount":1}]`),
		than(`[`+dau+`{"query":"q05","searchCount":1},{"query":"q01","searchCount":1}]`)),
		OutcomeDiff,
		`data.items: go thừa phần tử [1]: {"query":"q05","searchCount":1}`,
		`data.items: nest [2] không có ở go: {"query":"q02","searchCount":1}`)
	muonOutcome(t, soSpec(t, spec,
		than(`[`+dau+`{"query":"Iphone","searchCount":2}]`),
		than(`[`+dau+`{"query":"iphone ","searchCount":2}]`)),
		OutcomeDiff,
		`data.items: go thừa phần tử [1]: {"query":"iphone ","searchCount":2}`,
		`data.items: nest [1] không có ở go: {"query":"Iphone","searchCount":2}`)
	muonOutcome(t, soSpec(t, spec,
		than(`[`+dau+`{"query":"x","searchCount":2}]`),
		than(`[{"query":"x","searchCount":2},`+dau[:len(dau)-1]+`]`)),
		OutcomeDiff, `data.items: thứ tự nhóm theo [searchCount] lệch tại [0]: nest=[5] go=[2]`)
	muonOutcome(t, soSpec(t, spec, than(`[`+dau[:len(dau)-1]+`]`), than(`[{"query":"iphone","searchCount":6}]`)),
		OutcomeDiff, `data.items: thứ tự nhóm theo [searchCount] lệch tại [0]: nest=[5] go=[6]`)
}

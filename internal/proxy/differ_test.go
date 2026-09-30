package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// gioCoDinh là "bây giờ" của differ trong test: luật 7 cấm time.Now() ngoài
// platform/clock, và ts phải tất định để so nguyên dòng.
func gioCoDinh() time.Time {
	return time.Date(2026, 9, 20, 10, 4, 5, 123456789, time.FixedZone("ICT", 7*3600))
}

// newTestDiffer dựng JSONDiffer ghi vào buf với đồng hồ cố định.
func newTestDiffer(buf *bytes.Buffer, ignore []string) *JSONDiffer {
	d := NewDiffer(buf, ignore)
	d.now = gioCoDinh
	return d
}

// docKetQua parse từng dòng JSON Lines trong buf thành Result.
func docKetQua(t *testing.T, buf *bytes.Buffer) []Result {
	t.Helper()
	var out []Result
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		var r Result
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("dòng kết quả không phải JSON hợp lệ: %v\n%s", err, line)
		}
		out = append(out, r)
	}
	return out
}

// soCap so một cặp (status cho trước) và trả dòng kết quả duy nhất.
func soCap(t *testing.T, ignore []string, nest, goResp *Captured) Result {
	t.Helper()
	var buf bytes.Buffer
	d := newTestDiffer(&buf, ignore)
	d.Compare(Rule{Match: "GET /api/v1/x"}, httptest.NewRequest("GET", "/api/v1/x", nil), nest, goResp)
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0]
}

// soBody so hai body JSON, cùng status 200.
func soBody(t *testing.T, nestBody, goBody string) Result {
	t.Helper()
	return soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(nestBody)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(goBody)})
}

// muonKhop: cặp phải là match, diffs rỗng.
func muonKhop(t *testing.T, r Result) {
	t.Helper()
	if r.Outcome != OutcomeMatch || len(r.Diffs) != 0 {
		t.Errorf("muốn outcome match và diffs rỗng, nhận %q %q", r.Outcome, r.Diffs)
	}
}

// muonDiffChua: cặp phải là diff, và diffs nhắc tới want.
func muonDiffChua(t *testing.T, r Result, want string) {
	t.Helper()
	if r.Outcome != OutcomeDiff {
		t.Errorf("muốn outcome diff, nhận %q (diffs %q)", r.Outcome, r.Diffs)
	}
	if !strings.Contains(strings.Join(r.Diffs, "\n"), want) {
		t.Errorf("diffs phải nhắc tới %q, nhận %q", want, r.Diffs)
	}
}

// TestDiffer_GhiMoiCap_DongDayDu (spec §6.1): cặp KHỚP cũng được ghi, để
// báo cáo đếm được số cặp đã so. Khoá nguyên dòng: tên key, thứ tự field,
// ts theo UTC dạng mili giây + "Z" (cùng dạng Date.toISOString() của JS, dù
// đồng hồ ở múi +07), rule là mẫu, uri gồm query, và diffs là [] chứ không
// phải null.
func TestDiffer_GhiMoiCap_DongDayDu(t *testing.T) {
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	req := httptest.NewRequest("GET", "/api/v1/categories/tree?x=1", nil)
	req.Header.Set("X-Correlation-ID", "req-abc")
	d.Compare(Rule{Match: "GET /api/v1/categories/tree"}, req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)})

	want := `{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/categories/tree","method":"GET",` +
		`"uri":"/api/v1/categories/tree?x=1","correlationId":"req-abc","nestStatus":200,"goStatus":200,` +
		`"outcome":"match","diffs":[]}` + "\n"
	if buf.String() != want {
		t.Errorf("dòng kết quả:\n nhận %s muốn %s", buf.String(), want)
	}
}

// TestDiffer_MoiCapMotDong: N lần Compare thì N dòng, mỗi dòng một cặp.
func TestDiffer_MoiCapMotDong(t *testing.T) {
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	for _, body := range []string{`{"a":1}`, `{"a":2}`, `{"a":1}`} {
		d.Compare(Rule{Match: "GET /api/v1/x"}, httptest.NewRequest("GET", "/api/v1/x", nil),
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(body)})
	}
	kq := docKetQua(t, &buf)
	if len(kq) != 3 {
		t.Fatalf("muốn 3 dòng, nhận %d:\n%s", len(kq), buf.String())
	}
	for i, want := range []string{OutcomeMatch, OutcomeDiff, OutcomeMatch} {
		if kq[i].Outcome != want {
			t.Errorf("dòng %d: outcome %q, muốn %q", i, kq[i].Outcome, want)
		}
	}
}

// TestDiffer_PhanLoaiOutcome (spec §6.2): mỗi dòng của bảng phân loại, xét
// theo thứ tự, luật đầu tiên đúng thì thắng. Các ca "thắng" kiểm thứ tự:
// skip_nest_error thắng mọi luật (không có mirror, goResp nil), go_error
// thắng 429, 429 thắng 304, 304 thắng diff.
func TestDiffer_PhanLoaiOutcome(t *testing.T) {
	c := func(status int, body string) *Captured {
		return &Captured{Status: status, Header: http.Header{}, Body: []byte(body)}
	}
	goLoi := &Captured{Err: errors.New("dial tcp 127.0.0.1:8180: connect: connection refused")}
	nestLoi := &Captured{Status: 502, Header: http.Header{}, Err: errors.New("dial tcp 127.0.0.1:8100: connect: connection refused")}
	tests := []struct {
		ten          string
		nest, goResp *Captured
		want         string
		coDiffs      bool
		diffChua     string
	}{
		{"0 skip_nest_error (không mirror)", nestLoi, nil, OutcomeSkipNestError, true, "nest: dial tcp 127.0.0.1:8100"},
		{"0 skip_nest_error thắng go_error", nestLoi, goLoi, OutcomeSkipNestError, true, "nest: dial tcp 127.0.0.1:8100"},
		{"1 go_error", c(200, `{"a":1}`), goLoi, OutcomeGoError, true, "connection refused"},
		{"1 go_error thắng 429", c(429, `{}`), goLoi, OutcomeGoError, true, "connection refused"},
		{"2 skip_429 phía nest", c(429, `{"a":1}`), c(200, `{"a":2}`), OutcomeSkip429, false, ""},
		{"2 skip_429 phía go", c(200, `{"a":1}`), c(429, `{"a":2}`), OutcomeSkip429, false, ""},
		{"2 skip_429 thắng 304", c(304, ``), c(429, `{}`), OutcomeSkip429, false, ""},
		{"3 skip_304 thắng diff", c(304, ``), c(200, `{"a":2}`), OutcomeSkip304, false, ""},
		{"4 match", c(200, `{"a":1}`), c(200, `{"a":1}`), OutcomeMatch, false, ""},
		{"6 diff", c(200, `{"a":1}`), c(200, `{"a":2}`), OutcomeDiff, true, "a"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			r := soCap(t, nil, tc.nest, tc.goResp)
			if r.Outcome != tc.want {
				t.Errorf("outcome %q, muốn %q (diffs %q)", r.Outcome, tc.want, r.Diffs)
			}
			if r.Diffs == nil {
				t.Errorf("diffs là null, muốn mảng (rỗng hoặc không)")
			}
			if tc.coDiffs != (len(r.Diffs) > 0) {
				t.Errorf("diffs = %q, muốn có diffs = %v", r.Diffs, tc.coDiffs)
			}
			if !strings.Contains(strings.Join(r.Diffs, "\n"), tc.diffChua) {
				t.Errorf("diffs phải nhắc tới %q, nhận %q", tc.diffChua, r.Diffs)
			}
		})
	}
}

// TestDiffer_GoError_GoStatusBang0: khi mirror lỗi thì không có response
// Go, goStatus là 0 (không phải 502 giả của ErrorHandler).
func TestDiffer_GoError_GoStatusBang0(t *testing.T) {
	r := soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{}`)},
		&Captured{Err: errors.New("context deadline exceeded")})
	if r.NestStatus != 200 || r.GoStatus != 0 {
		t.Errorf("nestStatus=%d goStatus=%d, muốn 200 và 0", r.NestStatus, r.GoStatus)
	}
}

// TestDiffer_Skip429KhongMirror_GoStatusBang0 (S42): Nest trả 429 thì proxy
// không mirror và gọi Compare với goResp nil. Luật 2 của §6.2 vẫn phân loại
// skip_429; goStatus là 0 (không có response Go), diffs là [] chứ không null.
func TestDiffer_Skip429KhongMirror_GoStatusBang0(t *testing.T) {
	r := soCap(t, nil, &Captured{Status: 429, Header: http.Header{}, Body: []byte(`{"msg":"chậm lại"}`)}, nil)
	if r.Outcome != OutcomeSkip429 || r.NestStatus != 429 || r.GoStatus != 0 || r.Diffs == nil || len(r.Diffs) != 0 {
		t.Errorf("outcome=%q nestStatus=%d goStatus=%d diffs=%#v, muốn skip_429, 429, 0, []",
			r.Outcome, r.NestStatus, r.GoStatus, r.Diffs)
	}
}

// TestDiffer_BoQuaSample_DongDayDu (spec §12.B): request mà trường sample
// không chọn vẫn có đúng MỘT dòng kết quả, để report đếm được bao nhiêu request
// đã bỏ qua. Dòng có outcome skip_sample, nestStatus và goStatus 0 (proxy không
// chờ response của Nest ở nhánh này) và diffs []. correlationId là header
// client gửi, rỗng nếu client không gửi: nhánh này không sinh id, như mode nest.
func TestDiffer_BoQuaSample_DongDayDu(t *testing.T) {
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	rule := Rule{Match: "GET /api/v1/products", Method: "GET", Path: "/api/v1/products", Mode: ModeShadow, Sample: 0.4}
	d.BoQuaSample(rule, httptest.NewRequest("GET", "/api/v1/products?limit=5", nil))
	coID := httptest.NewRequest("HEAD", "/api/v1/products/", nil)
	coID.Header.Set("X-Correlation-ID", "client-abc")
	d.BoQuaSample(rule, coID)

	want := `{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/products","method":"GET",` +
		`"uri":"/api/v1/products?limit=5","correlationId":"","nestStatus":0,"goStatus":0,` +
		`"outcome":"skip_sample","diffs":[]}` + "\n" +
		`{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/products","method":"HEAD",` +
		`"uri":"/api/v1/products/","correlationId":"client-abc","nestStatus":0,"goStatus":0,` +
		`"outcome":"skip_sample","diffs":[]}` + "\n"
	if buf.String() != want {
		t.Errorf("dòng kết quả:\n nhận %s muốn %s", buf.String(), want)
	}
}

// TestDiffer_SkipNestError_GoStatusBang0: lỗi phía Nest thì không có bản
// mirror (goResp nil); dòng kết quả mang status client nhận (502) và
// goStatus 0 — không có response Go nào để đổ lỗi.
func TestDiffer_SkipNestError_GoStatusBang0(t *testing.T) {
	r := soCap(t, nil,
		&Captured{Status: 502, Header: http.Header{}, Err: errors.New("context canceled")}, nil)
	if r.Outcome != OutcomeSkipNestError || r.NestStatus != 502 || r.GoStatus != 0 {
		t.Errorf("outcome=%q nestStatus=%d goStatus=%d, muốn skip_nest_error 502 0", r.Outcome, r.NestStatus, r.GoStatus)
	}
}

// Thứ tự key khác nhau là BÌNH THƯỜNG — Go xuất theo thứ tự field struct,
// JS theo thứ tự gán. So byte thô sẽ đỏ ở mọi response (spec §6.3).
func TestDiffer_ThuTuKeyKhacNhauKhongPhaiDiff(t *testing.T) {
	muonKhop(t, soBody(t, `{"success":true,"data":{"a":1,"b":2},"msg":"ok"}`,
		`{"msg":"ok","data":{"b":2,"a":1},"success":true}`))
}

// Nhưng GIÁ TRỊ LÁ thì phải tuyệt đối — đây là 3 bẫy ở spec §5.2.
func TestDiffer_BatBaBayGiaTriLa(t *testing.T) {
	tests := []struct{ name, nest, goResp, wantIn string }{
		{"tiền mất số 0 cuối", `{"total":"100.0000"}`, `{"total":"100"}`, "total"},
		{"thời gian mất .000", `{"at":"2026-01-01T10:20:30.000Z"}`, `{"at":"2026-01-01T10:20:30Z"}`, "at"},
		{"số vs chuỗi", `{"qty":"5"}`, `{"qty":5}`, "qty"},
		{"null vs khuyết key", `{"note":null}`, `{}`, "note"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			muonDiffChua(t, soBody(t, tc.nest, tc.goResp), tc.wantIn)
		})
	}
}

func TestDiffer_StatusLechLaDiff(t *testing.T) {
	muonDiffChua(t, soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{}`)}), "status")
}

func TestDiffer_IgnoreList(t *testing.T) {
	muonKhop(t, soCap(t, []string{"data.serverTime"},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"a"}}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"b"}}`)}))
}

// Judgement call 1: status lệch KHÔNG short-circuit — thân vẫn được so
// tiếp, nên khi cả status VÀ một giá trị lá đều lệch, cả hai phải xuất
// hiện trong cùng một dòng kết quả.
func TestDiffer_StatusLechVanBaoCaBody(t *testing.T) {
	r := soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
	muonDiffChua(t, r, "status")
	muonDiffChua(t, r, "qty")
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON hợp lệ nhưng nội dung
// giống hệt nhau (byte-for-byte) — không phải diff.
func TestDiffer_CaHaiKhongPhaiJSONGiongNhauKhongDiff(t *testing.T) {
	muonKhop(t, soBody(t, "plain text ok", "plain text ok"))
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON và nội dung khác nhau —
// lùi về so byte thô, phải là diff.
func TestDiffer_CaHaiKhongPhaiJSONKhacNhauLaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, "plain text A", "plain text B"), "body")
}

// Judgement call 3b: một bên là JSON hợp lệ, bên kia hỏng (không parse
// được) — luôn phải là diff, bất kể nội dung. Thông báo phải NÊU RÕ bên nào
// hỏng (R-41) — ở đây go hỏng, nest thì không.
func TestDiffer_MotBenJSONHongLaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"qty":5}`, `{not valid json`), "go không phải JSON hợp lệ")
}

// R-41: JSON số được decode thẳng về float64 sẽ làm "1.0" và "1" — hai
// literal khác nhau trên wire — trở thành CÙNG một giá trị float64, nên
// differ (dùng float64) sẽ không thấy khác biệt. Đây là một điểm mù thật:
// differ phải thấy khác biệt ở literal, không được coi 1.0 và 1 là "cùng
// một số nên bỏ qua".
func TestDiffer_SoThoi1Cham0VaSo1LaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"qty":1.0}`, `{"qty":1}`), "qty")
}

// R-41: số nguyên vượt phạm vi biểu diễn chính xác của float64 (2^53).
// 9007199254740993 và 9007199254740992 là hai số NGUYÊN KHÁC NHAU, nhưng
// nếu decode qua float64 cả hai làm tròn về cùng một giá trị — một differ
// dùng float64 sẽ mù trước một khác biệt có thật ở tầng dữ liệu
// (outbox_events.id, inventory_ledger dùng BigInt).
func TestDiffer_SoNguyenVuotPhamViAnToanFloat64LaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"id":9007199254740993}`, `{"id":9007199254740992}`), "id")
}

// Số ở các độ sâu/kiểu khác nhau (nguyên trong mảng, phân số ở object lồng)
// vẫn phải so đúng bằng literal — không có tình cờ nào làm hai số THỰC SỰ
// bằng nhau (cùng literal) bị báo nhầm thành diff.
func TestDiffer_SoGiongHetLiteralKhongPhaiDiff(t *testing.T) {
	muonKhop(t, soBody(t, `{"a":[1,2,3],"b":{"c":0.5}}`, `{"a":[1,2,3],"b":{"c":0.5}}`))
}

// R-41 (nhân tiện): thông báo lệch kiểu object/mảng phải cho thấy GIÁ TRỊ,
// không chỉ %T của bên bất ngờ — nếu không, người đọc log không biết
// "object" đó chứa gì hay "không phải object" đó thực ra là gì.
func TestDiffer_LechKieuObjectBaoGomGiaTri(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"data":{"a":1}}`, `{"data":"oops"}`), "oops")
}

// alwaysFailWriter mô phỏng một file kết quả hỏng lúc ghi (đĩa đầy, file bị
// xoá giữa chừng...) — mọi Write đều lỗi.
type alwaysFailWriter struct{}

func (alwaysFailWriter) Write(p []byte) (int, error) {
	return 0, errors.New("disk full giả lập")
}

// Một lỗi ghi file kết quả KHÔNG được phép panic — Compare chạy trong
// goroutine mirror nền (xem proxy.go), và mirror không có client thật nào
// đang chờ nó; bài test này khẳng định differ tự nó, độc lập, không bao giờ
// cần tới lớp recover của goroutine mirror.
func TestDiffer_GhiFileLoiKhongPanic(t *testing.T) {
	d := NewDiffer(alwaysFailWriter{}, nil)
	req := httptest.NewRequest("GET", "/x", nil)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Compare panic khi writer lỗi: %v", r)
		}
	}()
	d.Compare(Rule{Match: "GET /x"}, req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
}

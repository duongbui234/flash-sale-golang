package proxy

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func diffOf(t *testing.T, nestBody, goBody string) string {
	t.Helper()
	var buf bytes.Buffer
	d := NewDiffer(&buf, nil)
	req := httptest.NewRequest("GET", "/api/v1/x", nil)
	d.Compare("GET /x", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(nestBody)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(goBody)})
	return buf.String()
}

// Thứ tự key khác nhau là BÌNH THƯỜNG — Go xuất theo thứ tự field struct,
// JS theo thứ tự gán. So byte thô sẽ đỏ ở mọi response (spec §6.3).
func TestDiffer_ThuTuKeyKhacNhauKhongPhaiDiff(t *testing.T) {
	out := diffOf(t, `{"success":true,"data":{"a":1,"b":2},"msg":"ok"}`,
		`{"msg":"ok","data":{"b":2,"a":1},"success":true}`)
	if out != "" {
		t.Errorf("không được báo diff, nhận: %s", out)
	}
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
			out := diffOf(t, tc.nest, tc.goResp)
			if !strings.Contains(out, tc.wantIn) {
				t.Errorf("phải báo diff ở %q, nhận: %s", tc.wantIn, out)
			}
		})
	}
}

func TestDiffer_StatusLechLaDiff(t *testing.T) {
	var buf bytes.Buffer
	d := NewDiffer(&buf, nil)
	d.Compare("GET /x", httptest.NewRequest("GET", "/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{}`)})
	if !strings.Contains(buf.String(), "status") {
		t.Errorf("phải báo lệch status, nhận: %s", buf.String())
	}
}

// TestDiffer_GhiMauRule (P6): dòng diff mang mẫu rule proxy truyền vào, để
// gom được theo route.
func TestDiffer_GhiMauRule(t *testing.T) {
	var buf bytes.Buffer
	d := NewDiffer(&buf, nil)
	d.Compare("GET /api/v1/products/{id}", httptest.NewRequest("GET", "/api/v1/products/7", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":2}`)})
	if !strings.Contains(buf.String(), `"rule":"GET /api/v1/products/{id}"`) {
		t.Errorf("dòng diff phải có rule, nhận: %s", buf.String())
	}
}

func TestDiffer_IgnoreList(t *testing.T) {
	var buf bytes.Buffer
	d := NewDiffer(&buf, []string{"data.serverTime"})
	req := httptest.NewRequest("GET", "/x", nil)
	d.Compare("GET /x", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"a"}}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"b"}}`)})
	if buf.String() != "" {
		t.Errorf("đường trong ignore list không được báo diff, nhận: %s", buf.String())
	}
}

// Judgement call 1: status lệch KHÔNG short-circuit — thân vẫn được so
// tiếp, nên khi cả status VÀ một giá trị lá đều lệch, cả hai phải xuất
// hiện trong cùng một bản ghi diff.
func TestDiffer_StatusLechVanBaoCaBody(t *testing.T) {
	var buf bytes.Buffer
	d := NewDiffer(&buf, nil)
	d.Compare("GET /x", httptest.NewRequest("GET", "/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
	out := buf.String()
	if !strings.Contains(out, "status") {
		t.Errorf("phải báo lệch status, nhận: %s", out)
	}
	if !strings.Contains(out, "qty") {
		t.Errorf("status lệch không được che mất diff ở body (short-circuit) — phải vẫn thấy \"qty\", nhận: %s", out)
	}
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON hợp lệ nhưng nội dung
// giống hệt nhau (byte-for-byte) — không phải diff.
func TestDiffer_CaHaiKhongPhaiJSONGiongNhauKhongDiff(t *testing.T) {
	out := diffOf(t, "plain text ok", "plain text ok")
	if out != "" {
		t.Errorf("hai bên không-JSON giống hệt nhau không được báo diff, nhận: %s", out)
	}
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON và nội dung khác nhau —
// lùi về so byte thô, phải là diff.
func TestDiffer_CaHaiKhongPhaiJSONKhacNhauLaDiff(t *testing.T) {
	out := diffOf(t, "plain text A", "plain text B")
	if out == "" {
		t.Error("hai bên không-JSON khác nội dung phải báo diff, nhận rỗng")
	}
}

// Judgement call 3b: một bên là JSON hợp lệ, bên kia hỏng (không parse
// được) — luôn phải là diff, bất kể nội dung.
func TestDiffer_MotBenJSONHongLaDiff(t *testing.T) {
	out := diffOf(t, `{"qty":5}`, `{not valid json`)
	if out == "" {
		t.Error("một bên JSON hỏng phải báo diff, nhận rỗng")
	}
	// R-41 (nhân tiện): thông báo phải NÊU RÕ bên nào hỏng — ở đây go hỏng,
	// nest thì không. Một dòng "một bên hỏng, bên kia không" không nói cho
	// người đọc biết nên nhìn vào backend nào.
	if !strings.Contains(out, "go") {
		t.Errorf("thông báo phải nêu rõ 'go' là bên JSON hỏng, nhận: %s", out)
	}
}

// R-41: JSON số được decode thẳng về float64 sẽ làm "1.0" và "1" — hai
// literal khác nhau trên wire — trở thành CÙNG một giá trị float64, nên
// differ (dùng float64) sẽ không thấy khác biệt. Đây là một điểm mù thật:
// differ phải thấy khác biệt ở literal, không được coi 1.0 và 1 là "cùng
// một số nên bỏ qua".
func TestDiffer_SoThoi1Cham0VaSo1LaDiff(t *testing.T) {
	out := diffOf(t, `{"qty":1.0}`, `{"qty":1}`)
	if !strings.Contains(out, "qty") {
		t.Errorf("literal số \"1.0\" vs \"1\" phải là diff (R-41), nhận: %s", out)
	}
}

// R-41: số nguyên vượt phạm vi biểu diễn chính xác của float64 (2^53).
// 9007199254740993 và 9007199254740992 là hai số NGUYÊN KHÁC NHAU, nhưng
// nếu decode qua float64 cả hai làm tròn về cùng một giá trị (đã verify
// thực nghiệm: cả hai parse ra 9.007199254740992e+15, so sánh == true) —
// một differ dùng float64 sẽ mù trước một khác biệt có thật ở tầng dữ liệu
// (outbox_events.id, inventory_ledger dùng BigInt).
func TestDiffer_SoNguyenVuotPhamViAnToanFloat64LaDiff(t *testing.T) {
	out := diffOf(t, `{"id":9007199254740993}`, `{"id":9007199254740992}`)
	if !strings.Contains(out, "id") {
		t.Errorf("hai số nguyên khác nhau vượt 2^53 phải là diff (R-41), nhận: %s", out)
	}
}

// Số ở các độ sâu/kiểu khác nhau (nguyên trong mảng, phân số ở object lồng)
// vẫn phải so đúng bằng literal — không có tình cờ nào làm hai số THỰC SỰ
// bằng nhau (cùng literal) bị báo nhầm thành diff.
func TestDiffer_SoGiongHetLiteralKhongPhaiDiff(t *testing.T) {
	out := diffOf(t, `{"a":[1,2,3],"b":{"c":0.5}}`, `{"a":[1,2,3],"b":{"c":0.5}}`)
	if out != "" {
		t.Errorf("số giống hệt literal không được báo diff, nhận: %s", out)
	}
}

// R-41 (nhân tiện): thông báo lệch kiểu object/mảng phải cho thấy GIÁ TRỊ,
// không chỉ %T của bên bất ngờ — nếu không, người đọc log không biết
// "object" đó chứa gì hay "không phải object" đó thực ra là gì.
func TestDiffer_LechKieuObjectBaoGomGiaTri(t *testing.T) {
	out := diffOf(t, `{"data":{"a":1}}`, `{"data":"oops"}`)
	if !strings.Contains(out, "oops") {
		t.Errorf("thông báo lệch object/mảng phải chứa giá trị bên kia (\"oops\"), nhận: %s", out)
	}
}

// alwaysFailWriter mô phỏng một file diff hỏng lúc ghi (đĩa đầy, file bị
// xoá giữa chừng...) — mọi Write đều lỗi.
type alwaysFailWriter struct{}

func (alwaysFailWriter) Write(p []byte) (int, error) {
	return 0, errors.New("disk full giả lập")
}

// Một lỗi ghi file diff KHÔNG được phép panic — Compare chạy trong
// goroutine mirror nền (xem proxy.go), và mirror không có client thật nào
// đang chờ nó; nhưng nếu Compare panic mà không được recover ở đây, lỗi đó
// sẽ lan tới recover() của goroutine mirror, không phải tới request đang
// phục vụ — bài test này khẳng định differ tự nó, độc lập, không bao giờ
// cần tới lớp recover đó: no goroutine, no panic ngay từ Compare.
func TestDiffer_GhiFileLoiKhongPanic(t *testing.T) {
	d := NewDiffer(alwaysFailWriter{}, nil)
	req := httptest.NewRequest("GET", "/x", nil)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Compare panic khi writer lỗi: %v", r)
		}
	}()
	d.Compare("GET /x", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
}

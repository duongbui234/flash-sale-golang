package audit

// Unit test của bước mask trong Bo.Ghi (spec SP2 §12.1 M6, §4.5, A36; hợp đồng
// 2b §2 Task 4) trên kho giả, không cần Postgres: new_value qua MaskPiiDeep lúc
// gọi như AuditService.log; byte của 2a và của user.login.* không đổi; mask lỗi
// ⇒ NULL kèm warn; null của JSON ⇒ NULL. ghi_mask_integration_test.go chạy
// INSERT thật.

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// jsonJSThu dựng byte JSON.stringify(v) đúng cách iam/auth dựng new_value
// (jsonJS ở internal/iam/auth/service.go: json.Marshal rồi jsjson.Normalize).
func jsonJSThu(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	n, err := jsjson.Normalize(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(n)
}

// new_value của 2a ({"sid"}, {"sid","reason"}) và của user.login.* ({"ip"},
// {"ip","reason"}) không có key thuộc PII_FIELD_NAMES: qua Bo.Ghi vẫn trùng
// từng byte văn bản bên gọi dựng, kể cả khi sid hay ip mang ký tự mà
// JSON.stringify để nguyên (<, >, &, U+2028, U+2029, DEL) hay phải escape (",
// \, điều khiển), byte latin1 của XFF đã đọc thành UTF-8, hay chuỗi rỗng.
func TestBoGhi_ByteHaiAKhongDoi(t *testing.T) {
	for _, k := range []string{"sid", "reason", "ip"} {
		if tenPII[k] {
			t.Fatalf("key %q thuộc PII_FIELD_NAMES: new_value của 2a/2b sẽ bị mask", k)
		}
	}
	type sid struct {
		SID string `json:"sid"`
	}
	type sidLyDo struct {
		SID    string `json:"sid"`
		Reason string `json:"reason"`
	}
	type ip struct {
		IP string `json:"ip"`
	}
	type ipLyDo struct {
		IP     string `json:"ip"`
		Reason string `json:"reason"`
	}
	var payload []string
	for _, v := range []string{sidThu, "10.120.5.9", "::ffff:127.0.0.1", "10.1.\xc3\xa9.\xc3\xbf",
		"<a>&\"\\\x01\x1f\x7f\xe2\x80\xa8\xe2\x80\xa9", ""} {
		payload = append(payload,
			jsonJSThu(t, sid{v}),
			jsonJSThu(t, sidLyDo{v, "missing_session"}),
			jsonJSThu(t, sidLyDo{v, "refresh_token_reuse_detected"}),
			jsonJSThu(t, ip{v}),
			jsonJSThu(t, ipLyDo{v, "wrong_password"}),
			jsonJSThu(t, ipLyDo{v, "user_not_found"}),
		)
	}
	kho := &khoGia{}
	b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	for i, p := range payload {
		b.Ghi(context.Background(), Muc{Action: strconv.Itoa(i), NewValue: json.RawMessage(p)})
	}
	choXong(t, b)
	if len(kho.tham) != len(payload) {
		t.Fatalf("GhiAudit gọi %d lần, muốn %d", len(kho.tham), len(payload))
	}
	for _, th := range kho.tham {
		i, _ := strconv.Atoi(th.Action)
		if string(th.NewValue) != payload[i] {
			t.Errorf("new_value = %s, muốn nguyên byte %s", th.NewValue, payload[i])
		}
	}
	if buf.Len() != 0 {
		t.Errorf("có log: %s", buf.String())
	}
}

// Bo.Ghi mask new_value ĐỒNG BỘ lúc gọi (AuditService.log gọi maskPiiDeep
// trước khi tạo lời gọi Prisma): dòng ghi mang bản đã mask; bên gọi xoá văn
// bản ngay sau khi Ghi trả về, lúc INSERT còn treo, không đổi dòng.
func TestBoGhi_MaskLucGoi(t *testing.T) {
	kho := &khoGia{batDau: make(chan string, 1), mo: make(chan struct{})}
	b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	nv := []byte(`{"email":"nguy` + "\xe1\xbb\x85" + `n.van.a@flashsale.com","x":1}`)
	b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.registered", EntityType: "User", EntityID: uidThu,
		NewValue: nv})
	for i := range nv {
		nv[i] = ' '
	}
	<-kho.batDau
	kho.mo <- struct{}{}
	choXong(t, b)
	if got, muon := string(kho.tham[0].NewValue), `{"email":"ng***@flashsale.com","x":1}`; got != muon {
		t.Errorf("new_value = %s, muốn %s", got, muon)
	}
	if buf.Len() != 0 {
		t.Errorf("có log: %s", buf.String())
	}
}

// new_value không phải JSON hay lồng quá sâu (lỗi của bên gọi): dòng vẫn ghi
// với new_value NULL — không bao giờ ghi bản chưa mask —, kèm đúng một warn
// `AuditLog mask failed` mang action và chữ lỗi cố định, không trích giá trị.
func TestBoGhi_MaskLoi_NewValueNullVaCanhBao(t *testing.T) {
	for _, c := range []struct {
		ten, loi string
		nv       json.RawMessage
	}{
		{"cụt", "audit: new_value không phải JSON", json.RawMessage(`{"email":"bi.mat@x.com"`)},
		{"rỗng", "audit: new_value không phải JSON", json.RawMessage{}},
		{"quá sâu", "audit: new_value lồng quá sâu",
			json.RawMessage(`{"email":"bi.mat@x.com","a":` + strings.Repeat("[", jsjson.DoSauToiDa) +
				strings.Repeat("]", jsjson.DoSauToiDa) + "}")},
	} {
		t.Run(c.ten, func(t *testing.T) {
			kho := &khoGia{}
			b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
			b.Ghi(context.Background(), Muc{Action: "user.registered", EntityType: "User", EntityID: uidThu,
				NewValue: c.nv})
			choXong(t, b)
			if len(kho.tham) != 1 || kho.tham[0].NewValue != nil {
				t.Fatalf("tham số = %+v, muốn đúng một dòng với new_value NULL", kho.tham)
			}
			if got, muon := canhBao(t, buf), []string{"AuditLog mask failed action=user.registered loi=" + c.loi}; !slices.Equal(got, muon) {
				t.Errorf("warn = %q, muốn %q", got, muon)
			}
			if strings.Contains(buf.String(), "bi.mat") {
				t.Errorf("log lộ giá trị: %s", buf.String())
			}
		})
	}
}

// new_value là null của JSON ⇒ cột NULL, không phải jsonb null: Nest
// `newValue: cleanedNew ?? undefined` làm Prisma bỏ cột. Giá trị gốc khác
// object (chuỗi, số, mảng) đi qua mask như Nest; chuỗi gốc cũng bị che email
// (maskEmailsInText, Nest 475ac71). Không log.
func TestBoGhi_NewValueGocKhongPhaiObject(t *testing.T) {
	kho := &khoGia{}
	b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	vao := []string{"null", " null ", `"abc@x.com"`, "1.50", `[{"email":"abc@x.com"},null]`}
	for i, v := range vao {
		b.Ghi(context.Background(), Muc{Action: strconv.Itoa(i), NewValue: json.RawMessage(v)})
	}
	choXong(t, b)
	muon := []string{"<NULL>", "<NULL>", `"ab***@x.com"`, "1.5", `[{"email":"ab***@x.com"},null]`}
	got := make([]string, len(vao))
	for _, th := range kho.tham {
		i, _ := strconv.Atoi(th.Action)
		got[i] = phang(th).NewValue
	}
	if !slices.Equal(got, muon) {
		t.Errorf("new_value = %q, muốn %q", got, muon)
	}
	if buf.Len() != 0 {
		t.Errorf("có log: %s", buf.String())
	}
}

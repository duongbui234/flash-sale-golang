package authdiff

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// bcrypt2bThu: hash cost 4 của pw (≤ 72 byte), chữ phụ "2b" như bcrypt của
// Node. Chỉ cho test.
func bcrypt2bThu(t *testing.T, pw string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pw), 4)
	if err != nil {
		t.Fatal(err)
	}
	h[2] = 'b'
	return string(h)
}

// Dấu thay của mật khẩu (spec SP2 §12.5.3): «matkhau-dai» = mật khẩu lượt đệm
// "x" tới đúng 100 ký tự; hai dấu không chồng nhau; thân nil giữ nil.
func TestMatKhauDai_VaThayDauMatKhau(t *testing.T) {
	const mk = "P0123456789abcdef0123456789abcdef1"
	dai := MatKhauDai(mk)
	if len(dai) != DoDaiMatKhauDai || !strings.HasPrefix(dai, mk) || strings.Trim(dai[len(mk):], "x") != "" {
		t.Errorf("MatKhauDai = %d ký tự %q…, muốn %d ký tự: mật khẩu rồi toàn x", len(dai), dai[:min(len(dai), 40)], DoDaiMatKhauDai)
	}
	if got := MatKhauDai(strings.Repeat("a", 120)); len(got) != 120 {
		t.Errorf("MatKhauDai của chuỗi 120 ký tự = %d ký tự, muốn giữ nguyên", len(got))
	}
	than := []byte(`{"password":"` + DauMatKhau + `","x":"` + DauMatKhauDai + `","y":"` + DauMatKhau + `"}`)
	if got, muon := string(ThayDauMatKhau(than, mk)), `{"password":"`+mk+`","x":"`+dai+`","y":"`+mk+`"}`; got != muon {
		t.Errorf("ThayDauMatKhau = %s, muốn %s", got, muon)
	}
	if ThayDauMatKhau(nil, mk) != nil {
		t.Error("ThayDauMatKhau(nil) phải trả nil (không thân)")
	}
}

// MatKhauChuan: bcrypt 2b cost 4 của mật khẩu dài cắt 72 byte khớp cả mật
// khẩu nguyên văn (bcrypt chỉ dùng 72 byte đầu) lẫn 72 byte đầu, không khớp 71;
// chuỗi không phải bcrypt (giữ chỗ của seed, rỗng, __anonymized__) ⇒ "khac".
func TestChuanMatKhau(t *testing.T) {
	dai := MatKhauDai("P0123456789abcdef0123456789abcdef1")
	hDai := bcrypt2bThu(t, dai[:72])
	hNgan := bcrypt2bThu(t, "Abc12345")
	for _, tc := range []struct {
		ten, hash, thu string
		muon           MatKhauChuan
	}{
		{"100 ký tự", hDai, dai, MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true, Khop72Dau: true}},
		{"71 ký tự đầu", hDai, dai[:71], MatKhauChuan{PhienBan: "2b", Cost: 4}},
		{"ngắn khớp", hNgan, "Abc12345", MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true, Khop72Dau: true}},
		{"ngắn sai", hNgan, "SaiMatKhau1", MatKhauChuan{PhienBan: "2b", Cost: 4}},
		{"giữ chỗ seed", "khong-phai-bcrypt", "Abc12345", MatKhauChuan{PhienBan: "khac"}},
		{"rỗng", "", "Abc12345", MatKhauChuan{PhienBan: "khac"}},
		{"anonymized", "__anonymized__", "Abc12345", MatKhauChuan{PhienBan: "khac"}},
		{"dạng bcrypt mà cost không phải số", hNgan[:4] + "xx" + hNgan[6:], "Abc12345", MatKhauChuan{PhienBan: "khac"}},
	} {
		if got := ChuanMatKhau(tc.hash, tc.thu); got != tc.muon {
			t.Errorf("%s: ChuanMatKhau = %+v, muốn %+v", tc.ten, got, tc.muon)
		}
	}
}

// SoDongUser so mọi cột theo thứ tự (created_at, updated_at tuyệt đối,
// password dạng MatKhauChuan); lệch từng cột báo đúng tên cột.
func TestSoDongUser(t *testing.T) {
	ten := "sp2"
	moc := time.UnixMilli(1791260000250).UTC()
	goc := DongUser{ID: "u", Email: "a@b.co", Name: &ten, Role: "USER", Status: 1, Deleted: 0,
		MatKhau: MatKhauChuan{PhienBan: "2b", Cost: 10, KhopMatKhauThu: true, Khop72Dau: true}, CreatedAt: moc, UpdatedAt: moc}
	if l := SoDongUser([]DongUser{goc}, []DongUser{goc}); len(l) != 0 {
		t.Errorf("hai dòng như nhau mà lệch: %q", l)
	}
	if l := SoDongUser(nil, []DongUser{}); len(l) != 0 {
		t.Errorf("nil và rỗng mà lệch: %q", l)
	}
	if l := SoDongUser([]DongUser{goc}, nil); len(l) != 1 || !strings.Contains(l[0], "Nest 1 dòng, Go 0 dòng") {
		t.Errorf("thiếu dòng: %q", l)
	}
	khac := "khác"
	for _, tc := range []struct {
		cot string
		sua func(d *DongUser)
	}{
		{"id", func(d *DongUser) { d.ID = "v" }},
		{"email", func(d *DongUser) { d.Email = "A@b.co" }},
		{"name", func(d *DongUser) { d.Name = &khac }},
		{"name", func(d *DongUser) { d.Name = nil }},
		{"role", func(d *DongUser) { d.Role = "ADMIN" }},
		{"status", func(d *DongUser) { d.Status = 0 }},
		{"deleted", func(d *DongUser) { d.Deleted = 1 }},
		{"password", func(d *DongUser) { d.MatKhau.Cost = 12 }},
		{"password", func(d *DongUser) { d.MatKhau.Khop72Dau = false }},
		{"created_at", func(d *DongUser) { d.CreatedAt = d.CreatedAt.Add(time.Millisecond) }},
		{"updated_at", func(d *DongUser) { d.UpdatedAt = d.UpdatedAt.Add(time.Second) }},
	} {
		g := goc
		tc.sua(&g)
		l := SoDongUser([]DongUser{goc}, []DongUser{g})
		if len(l) != 1 || !strings.Contains(l[0], "iam.users[0] "+tc.cot+":") {
			t.Errorf("lệch cột %s: %q", tc.cot, l)
		}
	}
}

// Tên database mà DatMatKhauSeed nhận: chỉ schema_selftest_<12 hex>.
func TestMauTenDBThu(t *testing.T) {
	for ten, muon := range map[string]bool{
		"schema_selftest_0123456789ab": true, "schema_selftest_0123456789AB": false, "schema_selftest_0123456789a": false,
		"flash_sale": false, "schema_selftest_0123456789abc": false, "x_schema_selftest_0123456789ab": false,
	} {
		if mauTenDBThu.MatchString(ten) != muon {
			t.Errorf("mauTenDBThu(%q) = %v, muốn %v", ten, !muon, muon)
		}
	}
}

// B2-M1 của review lát 2c: password nạn nhân anonymize — đúng chuỗi
// "__anonymized__" (Nest và Go ghi khi scrub) có dạng riêng PhienBan
// "anonymized", nên V2/V3 phân biệt được scrub đúng với scrub ghi chuỗi khác;
// chuỗi khác không phải bcrypt vẫn "khac" (không lộ nguyên văn); bcrypt như
// ChuanMatKhau. Chỉ dòng nạn nhân (DongUserAD); DongUser (login/register) giữ
// ChuanMatKhau.
func TestChuanMatKhauAD_SentinelAnonymized(t *testing.T) {
	if got := ChuanMatKhauAD("__anonymized__", "x"); got != (MatKhauChuan{PhienBan: "anonymized"}) {
		t.Errorf("ChuanMatKhauAD(__anonymized__) = %+v, muốn PhienBan anonymized", got)
	}
	for _, h := range []string{"__anonymized__ ", "__ANONYMIZED__", "anonymized", "", "giu-cho"} {
		if got := ChuanMatKhauAD(h, "x"); got != (MatKhauChuan{PhienBan: "khac"}) {
			t.Errorf("ChuanMatKhauAD(%q) = %+v, muốn PhienBan khac", h, got)
		}
	}
	if got := ChuanMatKhau("__anonymized__", "x"); got.PhienBan != "khac" {
		t.Errorf("ChuanMatKhau(__anonymized__) = %+v — DongUser (2a/2b) giữ khac", got)
	}
}

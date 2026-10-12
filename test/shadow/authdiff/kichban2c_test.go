package authdiff

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Biến thể authdiff của spec SP2 §13.4.4 (bảng "authdiff"), đúng thứ tự
// KichBan2c trả, kèm status Nest của bước đích: 16 biến thể ghi DB rồi 13
// biến thể không ghi.
var bienThe2c = map[string][]string{
	"anonymize": {"ok 201", "ok-perms-lanh 201", "ok-khong-phien 201", "ok-ba-phien 201", "ok-reason-vang 201",
		"ok-reason-null 201", "ok-reason-object 201", "ok-reason-so-js 201", "ok-reason-chuoi-la 201",
		"ok-reason-proto 201", "ok-reason-type-proto 201", "ok-reason-raw-params 201", "ok-than-mang 201",
		"ok-userid-hoa 201", "ok-userid-ngoac 201", "xong-500-tostring 500",
		"da-xoa 201", "khong-ton-tai 404", "userid-khong-uuid 500", "than-text-plain 500", "trung-email 500",
		"user-403 403", "seller-403 403", "thieu-csrf 403", "khong-token 401", "token-rac 401", "sau-logout 401",
		"than-ngoac 400", "429 429"},
}

// KichBan2c: 29 biến thể đúng tên, thứ tự, status của bảng §13.4.4, mỗi kịch
// bản hợp lệ (kiemKichBan); octet a của XFF = 70 + ThuTu (71…99); 16 biến thể
// đầu ghi DB (NanNhanTheoCap, một dòng audit), 13 biến thể sau không ghi;
// nạn nhân sp2-anon-NNN của biến thể ghi có NNN = (ThuTu−1)·7 + cặp + 1, đủ
// 001…112, không trùng giữa (biến thể, cặp); mọi nạn nhân (trừ uuid đích
// …dead, không có dòng) là đúng một dòng (id, email) của auth-seed.sql; tài
// khoản của cặp: sp2-admin, trừ user-403 (USER xoay vòng) và seller-403;
// bước đích mang Bearer và cặp CSRF của bước "login" (trừ ca thiếu chúng);
// thân (nếu có) của mọi bước HTTP là JSON hợp lệ trừ thân "{" của than-ngoac;
// mã nguồn không chứa escape unicode dạng văn bản.
func TestKichBan2c_TenVaSoBienThe(t *testing.T) {
	ds := KichBan2c()
	kiemKichBan(t, ds, bienThe2c)
	if len(ds) != 29 {
		t.Fatalf("KichBan2c có %d biến thể, muốn 29", len(ds))
	}
	seed, err := os.ReadFile(testdb.DuongDanSeed("auth-seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	nnn := map[string]string{}
	for _, kb := range ds {
		ten := fmt.Sprintf("%s/%s", kb.Route, kb.BienThe)
		if a := octetA(kb); a != 70+kb.ThuTu || a < 71 || a > 99 {
			t.Errorf("%s: octet a %d, muốn 70 + ThuTu ∈ [71, 99]", ten, a)
		}
		ghi := kb.ThuTu <= 16
		if (kb.NanNhan == NanNhanTheoCap) != ghi || kb.SoAuditAnDanh != map[bool]int{true: 1, false: 0}[ghi] {
			t.Errorf("%s: NanNhan %q, SoAuditAnDanh %d (biến thể %s DB)", ten, kb.NanNhan, kb.SoAuditAnDanh,
				map[bool]string{true: "ghi", false: "không ghi"}[ghi])
		}
		muonNanNhan := map[string]string{"da-xoa": NanNhanSeed, "khong-ton-tai": NanNhanKhongCo,
			"trung-email": NanNhanTrungEmail}[kb.BienThe]
		if muonNanNhan == "" && !ghi {
			muonNanNhan = NanNhanDuTru
		}
		if !ghi && kb.NanNhan != muonNanNhan {
			t.Errorf("%s: NanNhan %q, muốn %q", ten, kb.NanNhan, muonNanNhan)
		}
		muonEmail := map[string]string{"user-403": "", "seller-403": "sp2-seller@flashsale.test"}[kb.BienThe]
		if _, co := map[string]bool{"user-403": true, "seller-403": true}[kb.BienThe]; !co {
			muonEmail = "sp2-admin@flashsale.test"
		}
		if kb.Email != muonEmail || kb.EmailSeed {
			t.Errorf("%s: Email %q (EmailSeed %v), muốn %q", ten, kb.Email, kb.EmailSeed, muonEmail)
		}
		for c := range SoCapMoiBienThe {
			id, email := NanNhanCap(kb, c)
			if kb.NanNhan == NanNhanTheoCap {
				so := (kb.ThuTu-1)*SoCapMoiBienThe + c + 1
				if id != fmt.Sprintf("5b2c0000-0000-7000-8000-00000000b%03d", so) || so < 1 || so > 112 {
					t.Errorf("%s cặp %d: nạn nhân %s, muốn sp2-anon-%03d", ten, c, id, so)
				}
				if k, co := nnn[id]; co {
					t.Errorf("nạn nhân %s dùng hai lần: %s và %s cặp %d", id, k, ten, c)
				}
				nnn[id] = fmt.Sprintf("%s cặp %d", ten, c)
			}
			if kb.NanNhan == NanNhanKhongCo {
				if id != uuidDichAnon || email != "" || bytes.Contains(seed, []byte(id)) {
					t.Errorf("%s cặp %d: nạn nhân (%s, %q) phải là uuid đích không có dòng", ten, c, id, email)
				}
				continue
			}
			if !bytes.Contains(seed, []byte("('"+id+"', '"+email+"', ")) {
				t.Errorf("%s cặp %d: (%s, %s) không là một dòng của auth-seed.sql", ten, c, id, email)
			}
		}
		dich := kb.Buoc[len(kb.Buoc)-1]
		h := dich.YeuCau.Header
		if coBearer := slices.Equal(h["Authorization"], []string{"Bearer «access@login»"}); coBearer !=
			(kb.BienThe != "khong-token" && kb.BienThe != "token-rac") {
			t.Errorf("%s: Authorization %q", ten, h["Authorization"])
		}
		if coCSRF := slices.Equal(h["Cookie"], []string{"XSRF-TOKEN=«xsrf@login»"}) &&
			slices.Equal(h["X-XSRF-TOKEN"], []string{"«xsrf@login»"}); coCSRF != (kb.BienThe != "thieu-csrf") {
			t.Errorf("%s: cặp CSRF Cookie %q, X-XSRF-TOKEN %q", ten, h["Cookie"], h["X-XSRF-TOKEN"])
		}
		muonCT := "application/json"
		if kb.BienThe == "than-text-plain" {
			muonCT = "text/plain"
		}
		if !slices.Equal(h["Content-Type"], []string{muonCT}) {
			t.Errorf("%s: Content-Type %q, muốn %q", ten, h["Content-Type"], muonCT)
		}
		if kb.Buoc[0].Ten != "login" || kb.Buoc[0].YeuCau.Path != pathLogin ||
			!bytes.Contains(kb.Buoc[0].YeuCau.Than, []byte(DauEmail)) {
			t.Errorf("%s: bước đầu phải là login tài khoản «email» của cặp", ten)
		}
		for _, b := range kb.Buoc {
			if b.YeuCau.Method == "" || b.YeuCau.Than == nil || kb.BienThe == "than-ngoac" && b.Dich {
				continue
			}
			than := mauDau.ReplaceAllString(string(b.YeuCau.Than), "x")
			if !json.Valid([]byte(than)) {
				t.Errorf("%s bước %s: thân không phải JSON: %s", ten, b.Ten, b.YeuCau.Than)
			}
		}
	}
	if len(nnn) != 112 {
		t.Errorf("biến thể ghi dùng %d nạn nhân, muốn 112 (16 × %d)", len(nnn), SoCapMoiBienThe)
	}
	nguon, err := os.ReadFile("kichban2c.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`\\u[0-9a-fA-F]{4}`).Match(nguon) {
		t.Error("kichban2c.go chứa escape unicode dạng văn bản (hợp đồng 2c §0)")
	}
}

// NanNhanCap: nạn nhân (uuid chuẩn, email) của cặp theo KichBan.NanNhan; route
// khác hay NanNhan lạ ⇒ rỗng. UserIDTho: segment userId của path anonymize,
// decode MỘT lần như DecodePathParams (Express decodeURIComponent).
func TestNanNhanCap_VaUserIDTho(t *testing.T) {
	ad := func(thuTu int, loai string) KichBan { return KichBan{Route: routeAnDanh, ThuTu: thuTu, NanNhan: loai} }
	for _, ca := range []struct {
		kb        KichBan
		cap       int
		id, email string
	}{
		{ad(1, NanNhanTheoCap), 0, "5b2c0000-0000-7000-8000-00000000b001", "sp2-anon-001@flashsale.test"},
		{ad(3, NanNhanTheoCap), 0, "5b2c0000-0000-7000-8000-00000000b015", "sp2-anon-015@flashsale.test"},
		{ad(16, NanNhanTheoCap), 6, "5b2c0000-0000-7000-8000-00000000b112", "sp2-anon-112@flashsale.test"},
		{ad(20, NanNhanDuTru), 0, "5b2c0000-0000-7000-8000-00000000b113", "sp2-anon-113@flashsale.test"},
		{ad(20, NanNhanDuTru), 6, "5b2c0000-0000-7000-8000-00000000b119", "sp2-anon-119@flashsale.test"},
		{ad(21, NanNhanTrungEmail), 3, "5b2c0000-0000-7000-8000-00000000b120", "sp2-anon-120@flashsale.test"},
		{ad(17, NanNhanSeed), 0, "5b2c0000-0000-7000-8000-000000049970", "user_049970@flashsale.com"},
		{ad(17, NanNhanSeed), 1, "5b2c0000-0000-7000-8000-000000049941", "user_049941@flashsale.com"},
		{ad(18, NanNhanKhongCo), 2, "5b2c0000-0000-7000-8000-00000000dead", ""},
		{ad(18, "la"), 0, "", ""},
		{KichBan{Route: "login", ThuTu: 1, NanNhan: NanNhanTheoCap}, 0, "", ""},
	} {
		if id, email := NanNhanCap(ca.kb, ca.cap); id != ca.id || email != ca.email {
			t.Errorf("NanNhanCap(%s %d %q, cặp %d) = (%q, %q), muốn (%q, %q)", ca.kb.Route, ca.kb.ThuTu, ca.kb.NanNhan,
				ca.cap, id, email, ca.id, ca.email)
		}
	}
	if e, _, _ := ThongSoCap(ad(17, NanNhanSeed), 0); e != "user_049970@flashsale.com" {
		t.Errorf("NanNhanSeed phải trùng emailSeedCap; ThongSoCap = %q", e)
	}
	for _, ca := range []struct{ path, muon string }{
		{"/api/v1/auth/5b2c0000-0000-7000-8000-00000000b001/anonymize", "5b2c0000-0000-7000-8000-00000000b001"},
		{"/api/v1/auth/5B2C0000-0000-7000-8000-00000000B023/anonymize", "5B2C0000-0000-7000-8000-00000000B023"},
		{"/api/v1/auth/%7B5b2c0000-0000-7000-8000-00000000b024%7D/anonymize", "{5b2c0000-0000-7000-8000-00000000b024}"},
		{"/api/v1/auth/%2541/anonymize", "%41"},
		{"/api/v1/auth/khong-phai-uuid/anonymize", "khong-phai-uuid"},
	} {
		if got, err := UserIDTho(ca.path); err != nil || got != ca.muon {
			t.Errorf("UserIDTho(%q) = %q, %v; muốn %q", ca.path, got, err, ca.muon)
		}
	}
	for _, sai := range []string{pathLogin, "/api/v1/auth//anonymize", "/api/v1/auth/a/b/anonymize",
		"/api/v1/auth/%zz/anonymize", "/api/v1/auth/x/anonymize?a=1"} {
		if got, err := UserIDTho(sai); err == nil {
			t.Errorf("UserIDTho(%q) = %q, muốn lỗi", sai, got)
		}
	}
}

// Dấu của lát 2c: «nan-nhan» (uuid chuẩn của nạn nhân), «nan-nhan-hoa» (viết
// hoa cả chuỗi, NB-053), «email-nan-nhan»; cặp không có nạn nhân (route khác,
// uuid đích không có email) ⇒ lỗi, không thay bằng chuỗi rỗng.
func TestThayDau_DauLat2c(t *testing.T) {
	nc := &nguCanh{nanNhan: "5b2c0000-0000-7000-8000-00000000b015", emailNanNhan: "sp2-anon-015@flashsale.test"}
	s, err := nc.thayDau("/api/v1/auth/«nan-nhan»|«nan-nhan-hoa»|«email-nan-nhan»", 1)
	if err != nil || s != "/api/v1/auth/5b2c0000-0000-7000-8000-00000000b015|5B2C0000-0000-7000-8000-00000000B015|"+
		"sp2-anon-015@flashsale.test" {
		t.Errorf("thayDau = %q, %v", s, err)
	}
	for _, d := range []string{"«nan-nhan»", "«nan-nhan-hoa»", "«email-nan-nhan»"} {
		if _, err := (&nguCanh{}).thayDau(d, 1); err == nil {
			t.Errorf("thayDau(%s) khi cặp không có nạn nhân phải lỗi", d)
		}
	}
	if _, err := (&nguCanh{nanNhan: uuidDichAnon}).thayDau("«email-nan-nhan»", 1); err == nil {
		t.Error("«email-nan-nhan» của uuid đích (không email) phải lỗi")
	}
}

// Chốt ca treo NB-058 của bộ dựng kịch bản (hợp đồng 2c §0 "LUẬT AN TOÀN" mục
// 6, §2 Task 10): thân của MỌI bước HTTP — thô, hay sau giải nén khi
// Content-Encoding gzip — là ca treo ⇒ ChayCap trả lỗi TRƯỚC mọi thao tác ở cả
// hai bên (không Xoa, không Gui), ở mọi route; dungYeuCau kiểm lại thân sau
// khi thay dấu. Mọi thân của KichBan2a, 2b, 2c qua chốt. Hàm thuần, bên giả.
func TestKichBan2c_TuChoiCaTreo(t *testing.T) {
	for _, kb := range slices.Concat(KichBan2a(), KichBan2b(), KichBan2c()) {
		for _, b := range kb.Buoc {
			if b.YeuCau.Method != "" && thanTreoNB058(b.YeuCau) {
				t.Errorf("%s/%s bước %s: thân bị chốt NB-058 nhận nhầm", kb.Route, kb.BienThe, b.Ten)
			}
		}
	}
	const decimalGia = `{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}`
	treo := `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` + decimalGia + `}}}`
	proto := `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` +
		decimalGia + `}}}}`
	ghepProto := `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
		`"value":{"__prismaRawParameters__":true,"values":` + decimalGia + `}}}`
	zlibCo := func(s string) []byte {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	ctx := context.Background()
	for _, ca := range []struct {
		ten string
		kb  func() KichBan
	}{
		{"đích d:[1,0]", func() KichBan { kb := KichBan2c()[0]; kb.Buoc[len(kb.Buoc)-1].YeuCau.Than = []byte(treo); return kb }},
		{"đích dạng __proto__", func() KichBan {
			kb := KichBan2c()[0]
			kb.Buoc[len(kb.Buoc)-1].YeuCau.Than = []byte(proto)
			return kb
		}},
		{"đích nén gzip", func() KichBan {
			kb := KichBan2c()[0]
			d := &kb.Buoc[len(kb.Buoc)-1].YeuCau
			d.Header, d.Than = ghep(d.Header, hdr("Content-Encoding", "gzip")), gzipCo(treo)
			return kb
		}},
		// T10-1 (+ T8-1, T9-3), B1-I1 của review lát 2c: chốt chung
		// ChotThanNB058 — ghép prototype, deflate, UTF-16, br, mã lạ.
		{"đích ghép prototype (B1-I1)", func() KichBan {
			kb := KichBan2c()[0]
			kb.Buoc[len(kb.Buoc)-1].YeuCau.Than = []byte(ghepProto)
			return kb
		}},
		{"đích nén deflate", func() KichBan {
			kb := KichBan2c()[0]
			d := &kb.Buoc[len(kb.Buoc)-1].YeuCau
			d.Header, d.Than = ghep(d.Header, hdr("Content-Encoding", "deflate")), zlibCo(treo)
			return kb
		}},
		{"đích UTF-16 (charset)", func() KichBan {
			kb := KichBan2c()[0]
			d := &kb.Buoc[len(kb.Buoc)-1].YeuCau
			d.Header = hdr("Authorization", "Bearer «access@login»", "Content-Type", "application/json; charset=utf-16le")
			d.Than = nil
			for _, x := range utf16.Encode([]rune(treo)) {
				d.Than = append(d.Than, byte(x), byte(x>>8))
			}
			return kb
		}},
		{"đích br (Go không giải được: từ chối)", func() KichBan {
			kb := KichBan2c()[0]
			d := &kb.Buoc[len(kb.Buoc)-1].YeuCau
			d.Header, d.Than = ghep(d.Header, hdr("Content-Encoding", "br")), []byte(`{}`)
			return kb
		}},
		{"đích mã lạ (từ chối)", func() KichBan {
			kb := KichBan2c()[0]
			d := &kb.Buoc[len(kb.Buoc)-1].YeuCau
			d.Header, d.Than = ghep(d.Header, hdr("Content-Encoding", "compress")), []byte(`{}`)
			return kb
		}},
		{"bước login dựng", func() KichBan { kb := KichBan2c()[2]; kb.Buoc[0].YeuCau.Than = []byte(proto); return kb }},
		{"route logout (2a)", func() KichBan {
			kb := KichBan2a()[19]
			kb.Buoc[len(kb.Buoc)-1].YeuCau.Than = []byte(treo)
			return kb
		}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			n, g := &benGia{}, &benGia{}
			_, err := ChayCap(ctx, ca.kb(), 0, n, g)
			if err == nil || !strings.Contains(err.Error(), "NB-058") {
				t.Errorf("ChayCap = %v, muốn lỗi ca treo NB-058", err)
			}
			if n.daXoa+g.daXoa+n.soGui+g.soGui != 0 {
				t.Errorf("đã chạm bên: Xoa N %d, G %d; Gui N %d, G %d", n.daXoa, g.daXoa, n.soGui, g.soGui)
			}
		})
	}
	_, err := dungYeuCau(&nguCanh{}, YeuCau{Method: http.MethodPost, Path: "/x", Than: []byte(treo)}, 1, "x", "c")
	if err == nil || !strings.Contains(err.Error(), "NB-058") {
		t.Errorf("dungYeuCau với thân treo = %v, muốn lỗi NB-058", err)
	}
}

// kichBanAnDanhThu: biến thể anonymize ghi tổng hợp (ThuTu 3 ⇒ nạn nhân cặp 0
// là sp2-anon-015), path dạng {…} (entity_id decode một lần).
func kichBanAnDanhThu() KichBan {
	return KichBan{Route: routeAnDanh, BienThe: "thu", ThuTu: 3, MuonStatus: 201, SoAuditAnDanh: 1,
		NanNhan: NanNhanTheoCap, Email: "sp2-admin@flashsale.test", Buoc: []Buoc{
			buocLogin("login"),
			{Ten: "dich", Dich: true, TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost,
				Path:   "/api/v1/auth/%7B«nan-nhan»%7D/anonymize",
				Header: hdr("Authorization", "Bearer «access@login»", "Content-Type", "application/json"), Than: []byte(`{}`)}},
		}}
}

// anDanh201: bên giả trả 201 cho path anonymize và ghi path đã nhận.
func anDanh201(paths *[]string) func(y YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
	return func(y YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
		if strings.HasSuffix(y.Path, "/anonymize") {
			*paths = append(*paths, y.Path)
			ph.Status, ph.Than = 201, []byte(`{"success":true}`)
		}
	}
}

// ChayCap của route anonymize: path thay dấu nạn nhân; sau bước đích (và chỉ
// sau nó) đọc nạn nhân theo id với «matkhau» (UserTheoID) và audit
// user.anonymized theo entity_id đã decode (AuditAnDanh) ở cả hai bên, đếm vào
// DaSo; lệch dòng nạn nhân hay audit ra dòng lệch của bước đích; số dòng audit
// của N khác SoAuditAnDanh ⇒ SaiKyVong; cặp ngoài [0, SoCapMoiBienThe) hay
// NanNhan lạ ⇒ lỗi trước mọi thao tác; route khác không đọc nạn nhân.
func TestChayCap_AnDanh(t *testing.T) {
	ctx := context.Background()
	const id = "5b2c0000-0000-7000-8000-00000000b015"
	var pn, pg []string
	n, g := &benGia{}, &benGia{}
	n.sua, g.sua = anDanh201(&pn), anDanh201(&pg)
	kq, err := ChayCap(ctx, kichBanAnDanhThu(), 0, n, g)
	if err != nil || len(kq.Lech) != 0 || kq.SaiKyVong != "" || kq.StatusNest != 201 || kq.StatusGo != 201 {
		t.Fatalf("hai bên giống nhau: %+v, %v", kq, err)
	}
	if muon := []string{"/api/v1/auth/%7B" + id + "%7D/anonymize"}; !slices.Equal(pn, muon) || !slices.Equal(pg, muon) {
		t.Errorf("path đích N %q, G %q, muốn %q", pn, pg, muon)
	}
	for _, b := range []*benGia{n, g} {
		if !slices.Equal(b.hoiUserID, []string{id + "|" + DauMatKhau}) || !slices.Equal(b.hoiAudit, []string{"{" + id + "}"}) {
			t.Errorf("UserTheoID %q, AuditAnDanh %q", b.hoiUserID, b.hoiAudit)
		}
	}
	if kq.DaSo.DongUserAD != 1 || kq.DaSo.DongAuditAnDanh != 1 {
		t.Errorf("DaSo = %+v, muốn 1 dòng nạn nhân, 1 dòng audit anonymize", kq.DaSo)
	}
	for _, ca := range []struct {
		ten  string
		g    *benGia
		muon string
	}{
		{"nan-nhan", &benGia{suaUserAD: func(d *DongUserAD) { d.Deleted = 1 }},
			"bước 1 dich: nạn nhân iam.users[0] deleted: Nest 0, Go 1"},
		{"phone", &benGia{suaUserAD: func(d *DongUserAD) { p := "0900000015"; d.Phone = &p }},
			`bước 1 dich: nạn nhân iam.users[0] phone: Nest NULL, Go "0900000015"`},
		{"audit", &benGia{auditAD: func(string) []DongAudit { return nil }},
			"bước 1 dich: user.anonymized audit: Nest 1 dòng, Go 0 dòng"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			var p []string
			n := &benGia{}
			n.sua, ca.g.sua = anDanh201(&p), anDanh201(&p)
			kq, err := ChayCap(ctx, kichBanAnDanhThu(), 0, n, ca.g)
			if err != nil || !slices.Contains(kq.Lech, ca.muon) {
				t.Errorf("lệch = %q, %v; muốn chứa %q", kq.Lech, err, ca.muon)
			}
		})
	}
	t.Run("sai-ky-vong-audit", func(t *testing.T) {
		var p []string
		khong := func(string) []DongAudit { return nil }
		n, g := &benGia{auditAD: khong}, &benGia{auditAD: khong}
		n.sua, g.sua = anDanh201(&p), anDanh201(&p)
		kq, _ := ChayCap(ctx, kichBanAnDanhThu(), 0, n, g)
		if kq.SaiKyVong != "audit user.anonymized ở N 0 dòng, kịch bản khai 1" || len(kq.Lech) != 0 {
			t.Errorf("%+v", kq)
		}
	})
	for _, ca := range []struct {
		ten  string
		kb   func() KichBan
		cap  int
		muon string
	}{
		{"cap-am", kichBanAnDanhThu, -1, "cặp -1 ngoài [0, 7)"},
		{"cap-7", kichBanAnDanhThu, SoCapMoiBienThe, "cặp 7 ngoài [0, 7)"},
		{"nan-nhan-la", func() KichBan { kb := kichBanAnDanhThu(); kb.NanNhan = "la"; return kb }, 0, `NanNhan "la" lạ`},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			n, g := &benGia{}, &benGia{}
			_, err := ChayCap(ctx, ca.kb(), ca.cap, n, g)
			if err == nil || !strings.Contains(err.Error(), ca.muon) || n.daXoa+g.daXoa+n.soGui+g.soGui != 0 {
				t.Errorf("ChayCap = %v (Xoa %d/%d, Gui %d/%d), muốn lỗi chứa %q trước mọi thao tác", err, n.daXoa, g.daXoa,
					n.soGui, g.soGui, ca.muon)
			}
		})
	}
	t.Run("route-khac", func(t *testing.T) {
		n, g := &benGia{}, &benGia{}
		if _, err := ChayCap(ctx, kichBanThu(), 0, n, g); err != nil || len(n.hoiUserID)+len(n.hoiAudit)+len(g.hoiUserID)+
			len(g.hoiAudit) != 0 {
			t.Errorf("route refresh đọc nạn nhân: %q %q %q %q, %v", n.hoiUserID, n.hoiAudit, g.hoiUserID, g.hoiAudit, err)
		}
	})
}

// BaoCao có route anonymize: Markdown thêm dòng "Anonymize (sau bước đích)"
// (số dòng nạn nhân, audit user.anonymized); Dat đòi route anonymize so được
// ≥ 1 dòng nạn nhân VÀ ≥ 1 dòng audit user.anonymized. Báo cáo không có route
// anonymize: không dòng đó, không đòi.
func TestBaoCao_AnDanh(t *testing.T) {
	du := DaSo{Buoc: 2, Request: 2, LenhRedis: 9, KhoaRedis: 4, DongAudit: 1, DongUser: 1, DongUserAD: 1, DongAuditAnDanh: 1}
	var b BaoCao
	for c := range 5 {
		b.Them(KetQuaCap{Route: routeAnDanh, BienThe: "ok", Cap: c, MuonStatus: 201, StatusNest: 201, StatusGo: 201, DaSo: du})
	}
	if md := b.Markdown(); !strings.Contains(md, "Anonymize (sau bước đích): 5 dòng iam.users của nạn nhân (theo id), "+
		"5 dòng audit user.anonymized (theo entity_id).\n") {
		t.Errorf("Markdown thiếu dòng anonymize:\n%s", md)
	}
	if err := b.Dat(5, 5); err != nil {
		t.Errorf("Dat(5, 5) = %v", err)
	}
	for _, ca := range []struct {
		ten  string
		sua  func(d *DaSo)
		muon string
	}{
		{"khong-nan-nhan", func(d *DaSo) { d.DongUserAD = 0 }, "anonymize: không so được dòng iam.users của nạn nhân nào"},
		{"khong-audit", func(d *DaSo) { d.DongAuditAnDanh = 0 }, "anonymize: không so được dòng audit user.anonymized nào"},
	} {
		d := du
		ca.sua(&d)
		var b BaoCao
		b.Them(KetQuaCap{Route: routeAnDanh, BienThe: "ok", MuonStatus: 201, StatusNest: 201, DaSo: d})
		if err := b.Dat(1, 1); err == nil || !strings.Contains(err.Error(), ca.muon) {
			t.Errorf("%s: Dat = %v, muốn lỗi chứa %q", ca.ten, err, ca.muon)
		}
	}
	var b2b BaoCao
	b2b.Them(KetQuaCap{Route: "login", BienThe: "ok", MuonStatus: 201, StatusNest: 201,
		DaSo: DaSo{Buoc: 1, Request: 1, LenhRedis: 1, KhoaRedis: 1, DongAudit: 1, DongUser: 1}})
	if md := b2b.Markdown(); strings.Contains(md, "Anonymize") {
		t.Errorf("báo cáo không có anonymize mà có dòng anonymize:\n%s", md)
	}
	if err := b2b.Dat(1, 1); err != nil {
		t.Errorf("2b: Dat = %v, muốn nil", err)
	}
}

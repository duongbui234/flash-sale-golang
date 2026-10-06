package jsbody

// Vi sai bộ kiểm cú pháp (Middleware) với parser dựng cây (Doc, From): cùng
// máy trạng thái, nên trên mọi thân phải ra cùng thông điệp lỗi hay cùng hợp
// lệ — From dựa vào điều này để không bao giờ gặp lỗi khi dựng.

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// bangNhau so sâu hai Value: kiểu, bit của số, byte WTF-8, thứ tự key.
func bangNhau(a, b Value) bool {
	if a.Kieu() != b.Kieu() {
		return false
	}
	switch a.Kieu() {
	case KieuBool:
		return a.Bool() == b.Bool()
	case KieuSo:
		return math.Float64bits(a.So()) == math.Float64bits(b.So())
	case KieuChuoi:
		return a.ChuoiWTF8() == b.ChuoiWTF8()
	case KieuMang:
		x, y := a.n.mang, b.n.mang
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !bangNhau(x[i], y[i]) {
				return false
			}
		}
	case KieuObject:
		if len(a.n.keys) != len(b.n.keys) {
			return false
		}
		for i := range a.n.keys {
			if a.n.keys[i] != b.n.keys[i] || !bangNhau(a.n.vals[i], b.n.vals[i]) {
				return false
			}
		}
	}
	return true
}

// msgLoi: thông điệp của *LoiCuPhap; "" khi không lỗi; lỗi khác ⇒ chuỗi lỗi
// có tiền tố để không trùng thông điệp V8 nào.
func msgLoi(err error) string {
	var cp *LoiCuPhap
	switch {
	case err == nil:
		return ""
	case errors.As(err, &cp):
		return cp.Msg
	}
	return "khác: " + err.Error()
}

// lechKiemDung chạy bộ kiểm và parser dựng cây trên cùng byte, ở cả hai lớp:
// JSON.parse (phanTich / kiemCuPhap) và thân của body-parser (bỏ BOM, rỗng,
// strict — phanTichThan hai chế độ). "" khi khớp từng byte của thông điệp.
func lechKiemDung(b []byte) string {
	s := giaiUTF8(b)
	_, msgDung := phanTich(s)
	msgKiem := kiemCuPhap(s)
	if (msgDung == nil) != (msgKiem == nil) || wtf8(msgDung) != wtf8(msgKiem) {
		return fmt.Sprintf("JSON.parse %q: kiểm %q (lỗi=%v), dựng %q (lỗi=%v)",
			b, wtf8(msgKiem), msgKiem != nil, wtf8(msgDung), msgDung != nil)
	}
	vDung, eDung := phanTichThan(b, false)
	vKiem, eKiem := phanTichThan(b, true)
	if msgLoi(eDung) != msgLoi(eKiem) {
		return fmt.Sprintf("thân %q: kiểm %q, dựng %q", b, msgLoi(eKiem), msgLoi(eDung))
	}
	if eDung == nil && (vKiem.Kieu() != KieuUndefined || vDung.Kieu() == KieuUndefined) {
		return fmt.Sprintf("thân %q: kiểm trả kiểu %d (muốn undefined), dựng kiểu %d", b, vKiem.Kieu(), vDung.Kieu())
	}
	return ""
}

// Mọi vector của corpus V8: parse ⇒ bộ kiểm và parser dựng cây cùng thông
// điệp; http ⇒ thân đọc được thì hai chế độ cùng lỗi, và Value dựng lười (như
// From) bằng đúng Value của Doc.
func TestKiemCuPhap_KhopParserDung_Corpus(t *testing.T) {
	nParse, nHTTP, nThan := 0, 0, 0
	for _, v := range docCorpus(t) {
		switch v.Loai {
		case "parse":
			nParse++
			if lech := lechKiemDung(byteVao(t, v)); lech != "" {
				t.Errorf("dòng %d (%s): %s", v.dong, v.Ten, lech)
			}
		case "http":
			nHTTP++
			b, co, err := docThan(docYeuCau(t, v))
			if err != nil || !co {
				continue
			}
			nThan++
			if lech := lechKiemDung(b); lech != "" {
				t.Errorf("dòng %d (%s): %s", v.dong, v.Ten, lech)
				continue
			}
			goc, eGoc := Doc(docYeuCau(t, v))
			if _, eKiem := phanTichThan(b, true); eKiem == nil {
				if luoi := (&thanLuoi{b: b}).giaTri(); eGoc != nil || !bangNhau(goc, luoi) {
					t.Errorf("dòng %d (%s): Value lười lệch Doc (Doc lỗi %v)", v.dong, v.Ten, eGoc)
				}
			}
		}
	}
	t.Logf("%d vector parse, %d vector http (%d có thân đọc được)", nParse, nHTTP, nThan)
	if nParse < 1500 || nHTTP < 600 {
		t.Errorf("corpus thiếu: %d parse, %d http", nParse, nHTTP)
	}
}

// Tập thân sinh: mười thân mẫu 100 KB, MỌI tiền tố của các vector parse
// ≤ 300 byte (cắt cụt là nguồn lỗi nhiều nhất: chuỗi, số, escape, literal,
// ngoặc dở dang), và đột biến tất định (thay, chèn, xoá byte bằng ký tự có
// nghĩa với JSON hay byte UTF-8 hỏng) trên các vector đó.
func TestKiemCuPhap_KhopParserDung_ThanSinh(t *testing.T) {
	const kyTu = "{}[],:\"\\/-+.eE0123456789tfnulrbux \t\r\n#\x00\x1f\x7f\xc3\xa9\xe2\x82\xac\xf0\x9f\x98\x80\xed\xa0\x80\xff\xfe\xef\xbb\xbf"
	rng := rand.New(rand.NewPCG(20261006, 2))
	dem := 0
	thu := func(b []byte) {
		dem++
		if lech := lechKiemDung(b); lech != "" {
			t.Error(lech)
		}
	}
	for _, m := range thanMau() {
		thu(m.than)
	}
	for _, v := range docCorpus(t) {
		if v.Loai != "parse" {
			continue
		}
		b := byteVao(t, v)
		if len(b) > 300 {
			continue
		}
		for i := range len(b) {
			thu(b[:i])
		}
		for range 8 {
			d := append([]byte(nil), b...)
			for range 1 + rng.IntN(3) {
				i := rng.IntN(len(d) + 1)
				c := kyTu[rng.IntN(len(kyTu))]
				switch op := rng.IntN(3); {
				case op == 0 && i < len(d):
					d[i] = c
				case op == 1 && i < len(d):
					d = append(d[:i], d[i+1:]...)
				default:
					d = append(d[:i], append([]byte{c}, d[i:]...)...)
				}
			}
			thu(d)
		}
	}
	t.Logf("%d thân sinh", dem)
}

// FuzzKiemCuPhap_KhopParse: vi sai bộ kiểm với parser dựng cây trên byte bất
// kỳ (seed: mọi vector parse của corpus). Fuzzer của Go thu gọn mỗi input mới
// tăng độ phủ, và trong lúc đó bộ đếm execs đứng ở 0/sec: không phải treo.
// Chạy:
//
//	go test -run='^$' -fuzz=FuzzKiemCuPhap_KhopParse -fuzztime=30s ./internal/platform/jsbody/
func FuzzKiemCuPhap_KhopParse(f *testing.F) {
	for _, v := range docCorpus(f) {
		if v.Loai == "parse" {
			f.Add(byteVao(f, v))
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if lech := lechKiemDung(b); lech != "" {
			t.Fatal(lech)
		}
	})
}

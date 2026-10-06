package jsbody

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// Parse là JSON.parse của V8 (Node v24.15.0) trên byte UTF-8: byte được giải
// như Buffer.toString('utf8') (U+FFFD theo "maximal subpart", không bỏ BOM),
// rồi parse chuỗi UTF-16. Lỗi luôn là *LoiCuPhap mang đúng SyntaxError.message
// của V8; vị trí trong thông điệp tính theo đơn vị UTF-16. Không kiểm strict
// (body-parser kiểm ở Doc). Không đệ quy: độ sâu chỉ tốn bộ nhớ heap.
func Parse(b []byte) (Value, error) {
	v, msg := phanTich(giaiUTF8(b))
	if msg != nil {
		return Undefined, &LoiCuPhap{Msg: wtf8(msg)}
	}
	return v, nil
}

// phanTich port JsonParser<Char>::ParseJson của V8 13.6 (json-parser.cc):
// vòng "sinh giá trị" / "tiêu giá trị" với ngăn xếp khung thay cho đệ quy.
// Trả thông điệp lỗi dạng UTF-16 (ngữ cảnh nguồn có thể cắt đôi cặp surrogate).
func phanTich(s []uint16) (Value, []uint16) {
	p := &boPhanTich{s: s}
	v, ok := p.giaTri()
	if !ok {
		return Undefined, p.msg
	}
	return v, nil
}

// kiemCuPhap là phanTich không dựng Value (Middleware): cùng máy trạng thái
// giaTri và cùng code báo lỗi, chỉ khác cờ chiKiem. Trả thông điệp lỗi, nil
// khi hợp lệ — trùng từng đơn vị UTF-16 với thông điệp của phanTich trên mọi
// đầu vào (kiem_test.go: corpus, thân sinh, FuzzKiemCuPhap_KhopParse).
func kiemCuPhap(s []uint16) []uint16 {
	p := &boPhanTich{s: s, chiKiem: true}
	if _, ok := p.giaTri(); !ok {
		return p.msg
	}
	return nil
}

type boPhanTich struct {
	s   []uint16
	pos int
	msg []uint16 // thông điệp lỗi đầu tiên
	// chiKiem: chỉ kiểm cú pháp — giaTri không cấp khung hay nút Value, chuoi
	// không giải escape hay mã hoá WTF-8, so không đổi sang float64. Mọi nhánh
	// văn phạm và mọi chỗ báo lỗi chung với đường dựng.
	chiKiem bool
}

// khung là một mảng hay object đang mở khi dựng; loại của nó nằm ở tangMo.
type khung struct {
	mang []Value
	obj  dungObject
	key  string // key đang chờ giá trị (object)
}

// tangMo là loại của các mảng/object đang mở, một bit mỗi tầng (1 = object).
// Văn phạm chỉ cần biết tầng trên đỉnh là mảng hay object, nên chế độ chỉ kiểm
// không cấp khung: lồng 102 399 tầng tốn 12,5 KB bit thay vì một *khung (và
// một map) mỗi tầng.
type tangMo struct {
	bit []uint64
	n   int
}

func (t *tangMo) day(laObject bool) {
	w := t.n >> 6
	if w == len(t.bit) {
		t.bit = append(t.bit, 0)
	}
	if m := uint64(1) << (t.n & 63); laObject {
		t.bit[w] |= m
	} else {
		t.bit[w] &^= m
	}
	t.n++
}

func (t *tangMo) dinhLaObject() bool {
	k := t.n - 1
	return t.bit[k>>6]>>(k&63)&1 == 1
}

func (t *tangMo) bo() { t.n-- }

// giaTri chạy máy trạng thái trên p.s. Khi p.chiKiem chỉ ok và p.msg mang
// nghĩa (Value luôn là Undefined); mọi chỗ "if dung" chỉ dựng giá trị, không
// đổi văn phạm hay vị trí báo lỗi.
func (p *boPhanTich) giaTri() (Value, bool) {
	dung := !p.chiKiem
	var tang tangMo
	var ngan []*khung // khung dựng của từng tầng trong tang; rỗng khi chiKiem
	var gt Value
	for {
		// Sinh một giá trị; mở mảng/object thì đẩy tầng rồi sinh phần tử đầu.
	sinh:
		for {
			p.boTrang()
			if p.pos >= len(p.s) {
				return Undefined, p.loiKyTu()
			}
			switch c := p.s[p.pos]; {
			case c == '"':
				p.pos++
				chuoi, ok := p.chuoi()
				if !ok {
					return Undefined, false
				}
				if dung {
					gt = giaTriChuoi(chuoi)
				}
				break sinh
			case c == '-' || (c >= '0' && c <= '9'):
				f, ok := p.so()
				if !ok {
					return Undefined, false
				}
				if dung {
					gt = giaTriSo(f)
				}
				break sinh
			case c == '{':
				p.pos++
				if p.kiem('}') {
					if dung {
						gt = objectRong()
					}
					break sinh
				}
				tang.day(true)
				var k *khung
				if dung {
					k = &khung{}
					ngan = append(ngan, k)
				}
				if !p.key(k, tdTenThuocTinhHoacNgoac) {
					return Undefined, false
				}
			case c == '[':
				p.pos++
				if p.kiem(']') {
					if dung {
						gt = giaTriMang(nil)
					}
					break sinh
				}
				tang.day(false)
				if dung {
					ngan = append(ngan, &khung{})
				}
			case c == 't':
				if !p.literal("true") {
					return Undefined, false
				}
				gt = giaTriTrue
				break sinh
			case c == 'f':
				if !p.literal("false") {
					return Undefined, false
				}
				gt = giaTriFalse
				break sinh
			case c == 'n':
				if !p.literal("null") {
					return Undefined, false
				}
				gt = giaTriNull
				break sinh
			default:
				return Undefined, p.loiKyTu()
			}
		}

		// Tiêu giá trị vừa sinh vào khung trên đỉnh; đóng khung thì giá trị là
		// mảng/object vừa xong và tiêu tiếp.
	tieu:
		for {
			if tang.n == 0 {
				// ParseJson: Check(JsonToken::EOS).
				p.boTrang()
				if p.pos < len(p.s) {
					return Undefined, p.loiViTri(tdKyTuSauJSON)
				}
				if !dung {
					return Undefined, true
				}
				return gt, true
			}
			var k *khung
			if dung {
				k = ngan[len(ngan)-1]
			}
			if tang.dinhLaObject() {
				if dung {
					k.obj.dat(k.key, gt)
				}
				if p.kiem(',') {
					if !p.key(k, tdTenThuocTinhNhayKep) {
						return Undefined, false
					}
					break tieu
				}
				if p.pos >= len(p.s) || p.s[p.pos] != '}' {
					return Undefined, p.loiViTri(tdPhayHoacNgoacNhon)
				}
				p.pos++
				if dung {
					gt = giaTriObject(&k.obj)
				}
			} else {
				if dung {
					k.mang = append(k.mang, gt)
				}
				if p.kiem(',') {
					break tieu
				}
				if p.pos >= len(p.s) || p.s[p.pos] != ']' {
					return Undefined, p.loiViTri(tdPhayHoacNgoacVuong)
				}
				p.pos++
				if dung {
					gt = giaTriMang(k.mang)
				}
			}
			tang.bo()
			if dung {
				ngan = ngan[:len(ngan)-1]
			}
		}
	}
}

// key: ExpectNext(STRING, td) + ScanJsonPropertyKey + ExpectNext(COLON). k
// nil khi chiKiem.
func (p *boPhanTich) key(k *khung, td thongDiep) bool {
	p.boTrang()
	if p.pos >= len(p.s) || p.s[p.pos] != '"' {
		p.loiViTri(td)
		return false
	}
	p.pos++
	key, ok := p.chuoi()
	if !ok {
		return false
	}
	if k != nil {
		k.key = key
	}
	p.boTrang()
	if p.pos >= len(p.s) || p.s[p.pos] != ':' {
		p.loiViTri(tdHaiChamSauTen)
		return false
	}
	p.pos++
	return true
}

// boTrang: SkipWhitespace — đúng bốn ký tự của JSON (không NBSP, BOM, U+2028).
func (p *boPhanTich) boTrang() {
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

// kiem: Check(token) — bỏ trắng, đúng ký tự thì nuốt.
func (p *boPhanTich) kiem(c uint16) bool {
	p.boTrang()
	if p.pos < len(p.s) && p.s[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

// literal: ScanLiteral của V8. Ký tự đầu đã khớp; ký tự lệch đầu tiên ⇒
// ReportUnexpectedCharacter, hết input trước khi lệch ⇒ EOS.
func (p *boPhanTich) literal(s string) bool {
	con := len(p.s) - p.pos
	if con >= len(s) {
		khop := true
		for i := 1; i < len(s); i++ {
			if p.s[p.pos+i] != uint16(s[i]) {
				khop = false
				break
			}
		}
		if khop {
			p.pos += len(s)
			return true
		}
	}
	p.pos++
	for i := 0; i < min(len(s)-1, con-1); i++ {
		if p.s[p.pos] != uint16(s[1+i]) {
			p.loiKyTu()
			return false
		}
		p.pos++
	}
	p.loiHetInput()
	return false
}

// chuoi: ScanJsonString, bắt đầu ngay sau dấu nháy mở. Trả chuỗi WTF-8 (""
// khi chiKiem).
func (p *boPhanTich) chuoi() (string, bool) {
	dau := p.pos
	var buf []uint16 // chỉ dùng khi có escape và đang dựng (khác nil từ escape đầu)
	for {
		if p.pos >= len(p.s) {
			p.loiViTri(tdChuoiChuaDong)
			return "", false
		}
		c := p.s[p.pos]
		switch {
		case c == '"':
			var ra string
			switch {
			case p.chiKiem:
			case buf == nil:
				ra = wtf8(p.s[dau:p.pos])
			default:
				ra = wtf8(buf)
			}
			p.pos++
			return ra, true
		case c == '\\':
			if buf == nil && !p.chiKiem {
				buf = append(make([]uint16, 0, p.pos-dau+16), p.s[dau:p.pos]...)
			}
			p.pos++
			if p.pos >= len(p.s) {
				p.loiHetInput()
				return "", false
			}
			e := p.s[p.pos]
			if e > 0xFF {
				p.loiKyTu()
				return "", false
			}
			var ky uint16 // ký tự mà escape biểu diễn
			switch e {
			case '"', '\\', '/':
				ky = e
			case 'b':
				ky = '\b'
			case 'f':
				ky = '\f'
			case 'n':
				ky = '\n'
			case 'r':
				ky = '\r'
			case 't':
				ky = '\t'
			case 'u':
				for range 4 {
					p.pos++
					if p.pos >= len(p.s) {
						p.loiViTri(tdEscapeUnicodeSai)
						return "", false
					}
					h, ok := giaTriHex(p.s[p.pos])
					if !ok {
						p.loiViTri(tdEscapeUnicodeSai)
						return "", false
					}
					ky = ky<<4 | h
				}
			default:
				p.loiViTri(tdEscapeSai)
				return "", false
			}
			if buf != nil {
				buf = append(buf, ky)
			}
			p.pos++
		case c < 0x20:
			p.loiViTri(tdKyTuDieuKhien)
			return "", false
		default:
			if buf != nil {
				buf = append(buf, c)
			}
			p.pos++
		}
	}
}

func giaTriHex(c uint16) (uint16, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// so: ParseJsonNumber. Văn phạm JSON; lỗi đúng chỗ V8 báo. Giá trị là
// StringToDouble của đoạn số (làm tròn đúng; tràn ⇒ ±Inf, quá nhỏ ⇒ ±0) —
// strconv.ParseFloat cho cùng double; 0 khi chiKiem.
func (p *boPhanTich) so() (float64, bool) {
	dau := p.pos
	laSo := func() bool { return p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' }
	nuotSo := func() {
		for laSo() {
			p.pos++
		}
	}
	if p.s[p.pos] == '-' {
		p.pos++
	}
	switch {
	case p.pos < len(p.s) && p.s[p.pos] == '0':
		p.pos++
		if laSo() {
			p.loiViTri(tdSoBatNgo) // "01": số 0 đứng đầu chỉ đứng một mình
			return 0, false
		}
	case laSo():
		nuotSo()
	default:
		p.loiViTri(tdThieuSoSauTru)
		return 0, false
	}
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		p.pos++
		if !laSo() {
			p.loiViTri(tdPhanLeChuaXong)
			return 0, false
		}
		nuotSo()
	}
	if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
			p.pos++
		}
		if !laSo() {
			p.loiViTri(tdMuThieuSo)
			return 0, false
		}
		nuotSo()
	}
	if p.chiKiem {
		return 0, true
	}
	b := make([]byte, p.pos-dau)
	for i, c := range p.s[dau:p.pos] {
		b[i] = byte(c)
	}
	f, _ := strconv.ParseFloat(string(b), 64) // văn phạm đã kiểm; ErrRange ⇒ ±Inf như V8
	return f, true
}

// dungObject gom thành viên của một object theo luật JSON.parse của V8.
type dungObject struct {
	tv    []thanhVien
	viTri map[string]int // key ⇒ chỉ số trong tv (lần xuất hiện đầu)
}

type thanhVien struct {
	key string
	gt  Value
}

func (o *dungObject) dat(key string, gt Value) {
	if o.viTri == nil {
		o.viTri = make(map[string]int)
	}
	if i, co := o.viTri[key]; co {
		o.tv[i].gt = gt // key trùng: giá trị sau thắng, vị trí của lần đầu
		return
	}
	o.viTri[key] = len(o.tv)
	o.tv = append(o.tv, thanhVien{key, gt})
}

// xep trả key và giá trị theo Object.keys: chỉ số mảng tăng dần trước, rồi
// key còn lại theo thứ tự chèn.
func (o *dungObject) xep() ([]string, []Value) {
	type muc struct {
		chiSo uint32
		la    bool
		tv    thanhVien
	}
	ds := make([]muc, len(o.tv))
	for i, t := range o.tv {
		n, la := jsjson.ChiSoMang(t.key)
		ds[i] = muc{n, la, t}
	}
	slices.SortStableFunc(ds, func(a, b muc) int {
		switch {
		case a.la && b.la:
			return cmp.Compare(a.chiSo, b.chiSo)
		case a.la:
			return -1
		case b.la:
			return 1
		}
		return 0
	})
	keys := make([]string, len(ds))
	vals := make([]Value, len(ds))
	for i, m := range ds {
		keys[i], vals[i] = m.tv.key, m.tv.gt
	}
	return keys, vals
}

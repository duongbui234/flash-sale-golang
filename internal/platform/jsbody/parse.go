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

type boPhanTich struct {
	s   []uint16
	pos int
	msg []uint16 // thông điệp lỗi đầu tiên
}

// khung là một mảng hay object đang mở.
type khung struct {
	laObject bool
	mang     []Value
	obj      dungObject
	key      string // key đang chờ giá trị (object)
}

func (p *boPhanTich) giaTri() (Value, bool) {
	var ngan []*khung
	var gt Value
	for {
		// Sinh một giá trị; mở mảng/object thì đẩy khung rồi sinh phần tử đầu.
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
				gt = giaTriChuoi(chuoi)
				break sinh
			case c == '-' || (c >= '0' && c <= '9'):
				f, ok := p.so()
				if !ok {
					return Undefined, false
				}
				gt = giaTriSo(f)
				break sinh
			case c == '{':
				p.pos++
				if p.kiem('}') {
					gt = objectRong()
					break sinh
				}
				k := &khung{laObject: true}
				ngan = append(ngan, k)
				if !p.key(k, tdTenThuocTinhHoacNgoac) {
					return Undefined, false
				}
			case c == '[':
				p.pos++
				if p.kiem(']') {
					gt = giaTriMang(nil)
					break sinh
				}
				ngan = append(ngan, &khung{})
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
			if len(ngan) == 0 {
				// ParseJson: Check(JsonToken::EOS).
				p.boTrang()
				if p.pos < len(p.s) {
					return Undefined, p.loiViTri(tdKyTuSauJSON)
				}
				return gt, true
			}
			k := ngan[len(ngan)-1]
			if k.laObject {
				k.obj.dat(k.key, gt)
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
				gt = giaTriObject(&k.obj)
			} else {
				k.mang = append(k.mang, gt)
				if p.kiem(',') {
					break tieu
				}
				if p.pos >= len(p.s) || p.s[p.pos] != ']' {
					return Undefined, p.loiViTri(tdPhayHoacNgoacVuong)
				}
				p.pos++
				gt = giaTriMang(k.mang)
			}
			ngan = ngan[:len(ngan)-1]
		}
	}
}

// key: ExpectNext(STRING, td) + ScanJsonPropertyKey + ExpectNext(COLON).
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
	k.key = key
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

// chuoi: ScanJsonString, bắt đầu ngay sau dấu nháy mở. Trả chuỗi WTF-8.
func (p *boPhanTich) chuoi() (string, bool) {
	dau := p.pos
	var buf []uint16 // chỉ dùng khi có escape
	for {
		if p.pos >= len(p.s) {
			p.loiViTri(tdChuoiChuaDong)
			return "", false
		}
		c := p.s[p.pos]
		switch {
		case c == '"':
			var ra string
			if buf == nil {
				ra = wtf8(p.s[dau:p.pos])
			} else {
				ra = wtf8(buf)
			}
			p.pos++
			return ra, true
		case c == '\\':
			if buf == nil {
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
			switch e {
			case '"', '\\', '/':
				buf = append(buf, e)
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'u':
				var u uint16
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
					u = u<<4 | h
				}
				buf = append(buf, u)
			default:
				p.loiViTri(tdEscapeSai)
				return "", false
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
// strconv.ParseFloat cho cùng double.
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

// Package jsjson chuẩn hoá văn bản JSON về đúng byte mà
// JSON.stringify(JSON.parse(raw)) của V8 cho ra (spec SP1 §11.B
// "Serialization"; KS1b mảng detail §3.2).
//
// Vì sao cần: Prisma trả cột jsonb qua JSON.parse, express res.json phát lại
// bằng JSON.stringify. Hai bước đó ĐỔI văn bản PG in ra:
//   - object: key là "chỉ số mảng" bị đẩy lên đầu, tăng dần theo số
//     ({"a":…,"10":…} ra {"10":…,"a":…}) — khác thứ tự jsonb của PG (ngắn
//     trước, rồi theo byte);
//   - số đi qua double: 1.0 ra 1, 1000000000000000000000 ra 1e+21.
//
// Chuyển thẳng []byte của PG (json.RawMessage) thì khớp dữ liệu dev hôm nay
// nhưng lệch ngay khi seller lưu một key dạng số nguyên hay một giá trị 1.0
// (DTO của Nest chỉ @IsObject). Route detail là route đầu tiên trả jsonb
// (skuAttributes, skus[].attributes); lát 1c (listing) dùng lại.
//
// Giá trị kỳ vọng của test lấy từ Node THẬT: scripts/probe/p-jsjson.mjs.
//
// Trên dây, DTO mang kết quả ở dạng json.RawMessage và đi qua json.Marshal
// của httpx: encoding/json escape thêm <, >, &, U+2028, U+2029 (ID-009). Thứ
// tự key và số thì giữ nguyên.
package jsjson

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// DoSauToiDa là số tầng mảng/object lồng nhau tối đa. Quá ngưỡng thì trả lỗi
// thay vì để đệ quy tràn stack. Cùng con số với encoding/json.
//
// Ngưỡng này KHÔNG trùng ngưỡng của V8 (đã đo lại, Node v24.15.0): JSON.parse
// qua được mọi độ sâu đã thử, còn JSON.stringify ném RangeError từ khoảng
// 4500 tầng. PG nhận jsonb lồng ≥ 6000 tầng. Vậy ở dải khoảng 4500…10000 tầng
// Nest trả 500 còn Go trả 200 — sai khác có chủ đích ID-013. Dữ liệu như vậy
// chỉ vào được bằng SQL tay: ghi qua API thì Prisma cũng phải JSON.stringify.
const DoSauToiDa = 10000

// ErrLongQuaSau là lỗi của Normalize khi raw lồng sâu hơn DoSauToiDa. Lỗi trả
// về bọc nó (%w) kèm vị trí byte: bên gọi và test kiểm bằng errors.Is, không
// so chuỗi lỗi.
var ErrLongQuaSau = errors.New("jsjson: lồng quá sâu")

// chiSoMangToiDa là chỉ số mảng lớn nhất của ECMAScript: 2^32 − 2. Key
// "4294967295" KHÔNG phải chỉ số mảng, giữ thứ tự xuất hiện (đã probe).
const chiSoMangToiDa = 1<<32 - 2

// khongPhaiChiSo là giá trị đánh dấu "key không phải chỉ số mảng". Dùng được
// 2^32 − 1 vì chính nó đã KHÔNG phải chỉ số mảng hợp lệ (xem trên).
const khongPhaiChiSo = uint32(1<<32 - 1)

// Normalize trả JSON tương đương JSON.stringify(JSON.parse(raw)) của V8:
//   - object: key là "chỉ số mảng" (số nguyên 0…2^32−2, không số 0 đứng đầu)
//     lên trước, tăng dần theo số; key còn lại giữ thứ tự xuất hiện; key trùng
//     thì giá trị sau thắng, vị trí theo lần xuất hiện đầu;
//   - number: qua float64 rồi in theo Number.prototype.toString (1.0→1,
//     1e21→1e+21, -0→0, giữ biểu diễn ngắn nhất); tràn double (1e400) là
//     Infinity, JSON.stringify in null;
//   - string: escape theo JSON.stringify (", \, \b\f\n\r\t, control còn lại →
//     \u00xx chữ thường; KHÔNG escape <, >, &, /, U+2028/2029; surrogate lẻ →
//     \udxxx; cặp surrogate escape → ký tự thật);
//   - không khoảng trắng.
//
// raw nil (cột jsonb NULL: pgx quét ra []byte nil) ⇒ "null", như Prisma trả
// null. raw KHÁC nil mà rỗng thì lỗi như JSON.parse(""): PG không bao giờ trả
// jsonb rỗng, nên đó là lỗi của bên gọi, không được lặng lẽ thành null. raw
// không phải JSON theo JSON.parse (RFC 8259, không BOM), không phải UTF-8 hợp
// lệ, hoặc lồng sâu hơn DoSauToiDa ⇒ lỗi. Kết quả là vùng nhớ mới, không dùng
// chung với raw.
func Normalize(raw []byte) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("null"), nil
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("jsjson: không phải UTF-8 hợp lệ")
	}
	p := &boDoc{src: raw, out: make([]byte, 0, len(raw))}
	p.boTrang()
	if err := p.giaTri(0); err != nil {
		return nil, err
	}
	p.boTrang()
	if p.pos != len(p.src) {
		return nil, p.loi("thừa dữ liệu sau giá trị")
	}
	if len(p.fx) == 0 {
		return p.out, nil // không object nào phải xếp lại: out đã là kết quả
	}
	// fx được ghi khi object ĐÓNG nên đang theo thứ tự trong-ra-ngoài; xếp tăng
	// theo tu để thành thứ tự tài liệu (object ngoài trước object trong).
	slices.SortFunc(p.fx, func(a, b xepLai) int { return cmp.Compare(a.tu, b.tu) })
	return p.ghep(make([]byte, 0, len(p.out)), 0, 0, len(p.out)), nil
}

// boDoc đọc src một lượt và ghi thẳng dạng chuẩn vào out. tmp là vùng đệm
// giải mã chuỗi, dùng lại giữa các lần gọi.
//
// Chi phí (M7): mỗi byte của src được đọc một lần và ghi vào out một lần; nếu
// có object phải xếp lại key thì out được ghép lại ĐÚNG một lượt ở cuối. Bản
// đầu tiên dựng lại cả đoạn output của object ngay tại chỗ, nên object lồng
// nhau tốn O(độ sâu × kích thước) — xem TestNormalize_TranCapPhatTheoDoSau.
type boDoc struct {
	src []byte
	pos int
	out []byte
	tmp []byte

	// tv là NGĂN XẾP thành viên của các object đang mở: object bắt đầu ở
	// len(tv) và pop khi đóng, nên một mảng duy nhất phục vụ mọi tầng.
	tv []thanhVien
	// tvGiu giữ thành viên (đã xếp) của riêng các object CẦN xếp lại, cho
	// bước ghép; fx là danh sách các object đó.
	tvGiu []thanhVien
	fx    []xepLai
}

// soThanhVien ước lượng trần số thành viên object của một văn bản n byte:
// thành viên ngắn nhất là `,"":0` (5 byte). Chỉ là gợi ý để cấp phát một lần
// thay vì nhân đôi nhiều lần; append vẫn tự lớn nếu ước thiếu.
func soThanhVien(n int) int {
	s := n/5 + 8
	if s > 1<<20 {
		s = 1 << 20
	}
	return s
}

func (p *boDoc) loi(msg string) error {
	return fmt.Errorf("jsjson: %s tại byte %d", msg, p.pos)
}

// boTrang bỏ khoảng trắng của JSON: đúng bốn ký tự, không có BOM hay NBSP.
func (p *boDoc) boTrang() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *boDoc) giaTri(sau int) error {
	if p.pos >= len(p.src) {
		return p.loi("hết dữ liệu khi chờ giá trị")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object(sau)
	case c == '[':
		return p.mang(sau)
	case c == '"':
		if err := p.chuoi(); err != nil {
			return err
		}
		p.out = themChuoi(p.out, p.tmp)
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.so()
	case c == 't':
		return p.literal("true")
	case c == 'f':
		return p.literal("false")
	case c == 'n':
		return p.literal("null")
	}
	return p.loi("ký tự không mong đợi")
}

func (p *boDoc) literal(s string) error {
	if len(p.src)-p.pos < len(s) || string(p.src[p.pos:p.pos+len(s)]) != s {
		return p.loi("literal không hợp lệ")
	}
	p.pos += len(s)
	p.out = append(p.out, s...)
	return nil
}

func (p *boDoc) mang(sau int) error {
	if sau >= DoSauToiDa {
		return fmt.Errorf("%w tại byte %d", ErrLongQuaSau, p.pos)
	}
	p.pos++ // '['
	p.out = append(p.out, '[')
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		p.out = append(p.out, ']')
		return nil
	}
	for {
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("mảng chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
		case ']':
			p.pos++
			p.out = append(p.out, ']')
			return nil
		default:
			return p.loi("chờ ',' hoặc ']'")
		}
	}
}

// thanhVien là một cặp "key":value đã ghi vào out[tu:den] (không kèm dấu
// phẩy). Phần key chiếm out[tu:tu+kLen] — so key TRÙNG bằng chính dãy byte đã
// mã hoá đó (themChuoi tất định nên hai key bằng nhau theo JS khi và chỉ khi
// hai dãy byte bằng nhau), khỏi phải cấp phát chuỗi cho mỗi key. thuTu là vị
// trí của LẦN XUẤT HIỆN ĐẦU của key: key trùng giữ vị trí đầu nhưng lấy giá
// trị cuối, nên tu có thể nhảy về sau còn thuTu thì không. chiSo là giá trị
// chỉ số mảng, hoặc khongPhaiChiSo.
type thanhVien struct {
	tu, den, kLen, thuTu int32
	chiSo                uint32
}

// xepLai ghi chú một object phải dựng lại khi ghép: đoạn out[tu:den) (giữa
// '{' và '}') được thay bằng tvGiu[m0:m1] nối bằng dấu phẩy.
type xepLai struct {
	tu, den, m0, m1 int32
}

// object ghi từng thành viên vào out theo thứ tự đọc — đúng luôn cho ca
// thường gặp (không key số nguyên, không key trùng). Gặp một trong hai thì
// KHÔNG chép lại đoạn đã ghi (chép ở đây là gốc của chi phí bậc hai theo độ
// sâu, M7); chỉ ghi một dòng xepLai để bước ghép cuối dựng đúng thứ tự
// OrdinaryOwnPropertyKeys, mỗi byte đúng một lần.
func (p *boDoc) object(sau int) error {
	if sau >= DoSauToiDa {
		return fmt.Errorf("%w tại byte %d", ErrLongQuaSau, p.pos)
	}
	p.pos++ // '{'
	p.out = append(p.out, '{')
	dau := len(p.out)
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		p.out = append(p.out, '}')
		return nil
	}
	if p.tv == nil {
		p.tv = make([]thanhVien, 0, soThanhVien(len(p.src)))
	}
	goc := len(p.tv)

	for {
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return p.loi("chờ key là chuỗi")
		}
		if err := p.chuoi(); err != nil {
			return err
		}
		tu := len(p.out)
		p.out = themChuoi(p.out, p.tmp)
		kLen := len(p.out) - tu
		p.out = append(p.out, ':')
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return p.loi("chờ ':'")
		}
		p.pos++
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		// Vị trí trong out được ghi bằng int32 cho gọn; jsonb của PG tối đa 1 GB
		// nhưng escape ký tự điều khiển có thể phình 6 lần, nên chặn cho chắc.
		if len(p.out) > math.MaxInt32 {
			return p.loi("văn bản quá lớn")
		}
		p.tv = append(p.tv, thanhVien{
			tu: int32(tu), den: int32(len(p.out)), kLen: int32(kLen), thuTu: int32(tu),
			// Key chỉ toàn chữ số thì themChuoi không escape gì, nên bỏ hai dấu
			// nháy của dạng đã mã hoá là ra đúng key.
			chiSo: chiSoMang(p.out[tu+1 : tu+kLen-1]),
		})

		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("object chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
			continue
		case '}':
			p.pos++
		default:
			return p.loi("chờ ',' hoặc '}'")
		}
		break
	}

	tv := p.tv[goc:]
	trung := p.gopKeyTrung(&tv)
	slices.SortFunc(tv, func(a, b thanhVien) int {
		// Chỉ số mảng lên trước, tăng dần theo SỐ; phần còn lại theo thứ tự
		// xuất hiện. thuTu đôi một khác nhau nên đây là thứ tự toàn phần.
		switch {
		case a.chiSo != khongPhaiChiSo && b.chiSo != khongPhaiChiSo:
			return cmp.Compare(a.chiSo, b.chiSo)
		case a.chiSo != khongPhaiChiSo:
			return -1
		case b.chiSo != khongPhaiChiSo:
			return 1
		}
		return cmp.Compare(a.thuTu, b.thuTu)
	})

	// Có key trùng thì phải bỏ bớt byte; thứ tự khác thứ tự đã ghi thì phải
	// đảo. Cả hai đều để bước ghép làm.
	can := trung
	for i := 1; !can && i < len(tv); i++ {
		can = tv[i].tu < tv[i-1].tu
	}
	if can {
		if p.tvGiu == nil {
			p.tvGiu = make([]thanhVien, 0, soThanhVien(len(p.src)))
		}
		m0 := len(p.tvGiu)
		p.tvGiu = append(p.tvGiu, tv...)
		if p.fx == nil {
			p.fx = make([]xepLai, 0, len(p.src)/12+8)
		}
		p.fx = append(p.fx, xepLai{tu: int32(dau), den: int32(len(p.out)), m0: int32(m0), m1: int32(len(p.tvGiu))})
	}
	p.tv = p.tv[:goc]
	p.out = append(p.out, '}')
	return nil
}

// gopKeyTrung gộp các thành viên trùng key: giá trị của lần xuất hiện CUỐI
// thắng, vị trí là của lần xuất hiện ĐẦU. Làm bằng một lượt xếp theo key (so
// byte trên out) thay vì một map cho MỖI object — map là phần cấp phát lớn
// nhất khi object lồng sâu. Trả true khi có key trùng.
func (p *boDoc) gopKeyTrung(tv *[]thanhVien) bool {
	m := *tv
	if len(m) < 2 {
		return false
	}
	key := func(a thanhVien) []byte { return p.out[a.tu : a.tu+a.kLen] }
	slices.SortFunc(m, func(a, b thanhVien) int {
		if c := bytes.Compare(key(a), key(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.thuTu, b.thuTu)
	})
	k, trung := 0, false
	for i := 0; i < len(m); {
		j := i + 1
		for j < len(m) && bytes.Equal(key(m[i]), key(m[j])) {
			j++
		}
		g := m[j-1]          // giá trị sau thắng
		g.thuTu = m[i].thuTu // vị trí theo lần xuất hiện đầu
		m[k], k = g, k+1
		trung = trung || j-i > 1
		i = j
	}
	*tv = m[:k]
	return trung
}

// ghep chép out[a:b) sang dst, thay mỗi object có ghi chú xepLai bằng dãy
// thành viên đã xếp. fx tăng dần theo tu và lồng nhau đúng cách (object con
// nằm gọn trong object cha), nên mỗi byte của out được ghi ĐÚNG MỘT LẦN —
// byte của thành viên bị key trùng loại thì không được ghi lần nào.
// lo là chỉ số fx nhỏ nhất còn được xét: ghi chú của một object có tu trùng
// với đầu thành viên đầu tiên của nó, nên thiếu lo thì lượt đệ quy vào
// thành viên đầu sẽ tìm lại chính nó — đệ quy vô hạn.
func (p *boDoc) ghep(dst []byte, lo, a, b int) []byte {
	for {
		i, co := p.timXepLai(lo, a, b)
		if !co {
			return append(dst, p.out[a:b]...)
		}
		f := p.fx[i]
		dst = append(dst, p.out[a:f.tu]...) // phần trước, kể cả '{'
		for k := f.m0; k < f.m1; k++ {
			if k > f.m0 {
				dst = append(dst, ',')
			}
			m := p.tvGiu[k]
			dst = p.ghep(dst, i+1, int(m.tu), int(m.den))
		}
		a, lo = int(f.den), i+1
	}
}

// timXepLai trả chỉ số của ghi chú xepLai NGOÀI CÙNG nằm trong out[a:b), xét
// từ fx[lo:].
func (p *boDoc) timXepLai(lo, a, b int) (int, bool) {
	i, _ := slices.BinarySearchFunc(p.fx[lo:], int32(a), func(f xepLai, t int32) int { return cmp.Compare(f.tu, t) })
	i += lo
	return i, i < len(p.fx) && int(p.fx[i].tu) < b
}

// chiSoMang trả giá trị của key nếu key là "chỉ số mảng" theo ECMAScript:
// dạng chính tắc của một số nguyên 0…2^32−2 ("0", "7", "10"; không phải "01",
// "-1", "1.0", "4294967295"). Không phải thì trả khongPhaiChiSo.
func chiSoMang(key []byte) uint32 {
	if len(key) == 0 || len(key) > 10 || (key[0] == '0' && len(key) > 1) {
		return khongPhaiChiSo
	}
	var n uint64
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < '0' || c > '9' {
			return khongPhaiChiSo
		}
		n = n*10 + uint64(c-'0')
	}
	if n > chiSoMangToiDa {
		return khongPhaiChiSo
	}
	return uint32(n)
}

// ChiSoMang cho biết key có phải "chỉ số mảng" của ECMAScript không (luật
// của chiSoMang), kèm giá trị của nó. Đây là luật thứ tự của Object.keys: key
// chỉ số mảng lên trước, tăng dần theo số; key còn lại giữ thứ tự chèn.
// Normalize dùng nó cho object của jsonb; internal/platform/jsquery dùng cho
// key của query string (spec SP1 §12.4).
func ChiSoMang(key string) (uint32, bool) {
	n := chiSoMang([]byte(key))
	return n, n != khongPhaiChiSo
}

// so đọc một số theo văn phạm JSON, đổi sang float64 (làm tròn đúng như V8)
// rồi in theo Number.prototype.toString.
func (p *boDoc) so() error {
	tu := p.pos
	chuSo := func() int {
		n := 0
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
			n++
		}
		return n
	}
	if p.src[p.pos] == '-' {
		p.pos++
	}
	switch {
	case p.pos < len(p.src) && p.src[p.pos] == '0':
		p.pos++ // số 0 đứng đầu chỉ được đứng một mình: "01" hỏng ở bước "thừa dữ liệu"
	case chuSo() == 0:
		return p.loi("số thiếu phần nguyên")
	}
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		if chuSo() == 0 {
			return p.loi("số thiếu phần lẻ")
		}
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if chuSo() == 0 {
			return p.loi("số thiếu phần mũ")
		}
	}
	f, err := strconv.ParseFloat(string(p.src[tu:p.pos]), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return p.loi("số không hợp lệ") // không tới được: văn phạm đã kiểm ở trên
	}
	// ErrRange: f là ±Inf (tràn) hoặc 0 (quá nhỏ) — đúng giá trị V8 nhận.
	p.out = themSo(p.out, f)
	return nil
}

// themSo in f theo Number::toString (ECMA-262 §6.1.6.1.20) và luật của
// JSON.stringify cho số không hữu hạn. Gọi k chữ số có nghĩa ngắn nhất là
// "digits", n là vị trí dấu thập phân (giá trị = 0.digits × 10^n):
//
//	k ≤ n ≤ 21    digits + (n−k) số 0              123456789012345680000
//	0 < n ≤ 21    digits chèn "." sau n chữ số     1500.5
//	−6 < n ≤ 0    "0." + (−n) số 0 + digits        0.000001
//	còn lại       d[.ddd]e±(n−1)                   1e+21, 1.5e-7
//
// strconv 'e' với precision -1 cho đúng bộ chữ số ngắn nhất đọc lại ra cùng
// double, như V8.
func themSo(dst []byte, f float64) []byte {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return append(dst, "null"...)
	}
	if f == 0 {
		return append(dst, '0') // cả -0
	}
	if f < 0 {
		dst = append(dst, '-')
		f = -f
	}
	var buf [32]byte
	e := strconv.AppendFloat(buf[:0], f, 'e', -1, 64) // "d.ddde±XX" hoặc "de±XX"
	iE := len(e) - 1
	for e[iE] != 'e' {
		iE--
	}
	mu, _ := strconv.Atoi(string(e[iE+1:]))
	digits := make([]byte, 0, 17)
	for _, c := range e[:iE] {
		if c != '.' {
			digits = append(digits, c)
		}
	}
	k, n := len(digits), mu+1

	switch {
	case k <= n && n <= 21:
		dst = append(dst, digits...)
		for i := k; i < n; i++ {
			dst = append(dst, '0')
		}
	case 0 < n && n <= 21:
		dst = append(dst, digits[:n]...)
		dst = append(dst, '.')
		dst = append(dst, digits[n:]...)
	case -6 < n && n <= 0:
		dst = append(dst, '0', '.')
		for i := n; i < 0; i++ {
			dst = append(dst, '0')
		}
		dst = append(dst, digits...)
	default:
		dst = append(dst, digits[0])
		if k > 1 {
			dst = append(dst, '.')
			dst = append(dst, digits[1:]...)
		}
		dst = append(dst, 'e')
		if n-1 < 0 {
			dst = append(dst, '-')
			dst = strconv.AppendInt(dst, int64(1-n), 10)
		} else {
			dst = append(dst, '+')
			dst = strconv.AppendInt(dst, int64(n-1), 10)
		}
	}
	return dst
}

// chuoi giải mã chuỗi JSON bắt đầu ở p.pos (dấu ") vào p.tmp. Chuỗi JS là dãy
// UTF-16; ở đây giữ bằng UTF-8, riêng surrogate LẺ (chỉ tới được qua escape
// \udXXX) giữ ở dạng 3 byte ED A0..BF xx (WTF-8). Hai key bằng nhau theo JS
// khi và chỉ khi hai dãy byte này bằng nhau: src đã qua utf8.Valid nên dạng
// 3 byte đó không thể đến từ byte thô, và cặp surrogate escape liền nhau luôn
// được gộp thành một ký tự 4 byte.
func (p *boDoc) chuoi() error {
	p.pos++ // '"'
	p.tmp = p.tmp[:0]
	for {
		if p.pos >= len(p.src) {
			return p.loi("chuỗi chưa đóng")
		}
		c := p.src[p.pos]
		switch {
		case c == '"':
			p.pos++
			return nil
		case c < 0x20:
			return p.loi("ký tự điều khiển thô trong chuỗi")
		case c != '\\':
			p.tmp = append(p.tmp, c)
			p.pos++
			continue
		}
		p.pos++ // '\'
		if p.pos >= len(p.src) {
			return p.loi("escape cụt")
		}
		c = p.src[p.pos]
		p.pos++
		switch c {
		case '"', '\\', '/':
			p.tmp = append(p.tmp, c)
		case 'b':
			p.tmp = append(p.tmp, '\b')
		case 'f':
			p.tmp = append(p.tmp, '\f')
		case 'n':
			p.tmp = append(p.tmp, '\n')
		case 'r':
			p.tmp = append(p.tmp, '\r')
		case 't':
			p.tmp = append(p.tmp, '\t')
		case 'u':
			u, ok := p.hex4()
			if !ok {
				return p.loi("escape \\u không hợp lệ")
			}
			if u >= 0xD800 && u <= 0xDBFF && p.pos+6 <= len(p.src) && p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
				giu := p.pos
				p.pos += 2
				if thap, ok := p.hex4(); ok && thap >= 0xDC00 && thap <= 0xDFFF {
					p.tmp = utf8.AppendRune(p.tmp, 0x10000+(rune(u)-0xD800)<<10+(rune(thap)-0xDC00))
					continue
				}
				p.pos = giu // không phải nửa thấp: để vòng sau đọc lại escape đó
			}
			if u >= 0xD800 && u <= 0xDFFF {
				p.tmp = append(p.tmp, 0xED, 0xA0|byte(u>>6)&0x1F, 0x80|byte(u)&0x3F)
			} else {
				p.tmp = utf8.AppendRune(p.tmp, rune(u))
			}
		default:
			return p.loi("escape không hợp lệ")
		}
	}
}

// hex4 đọc đúng 4 chữ số hex (hoa hay thường) tại p.pos.
func (p *boDoc) hex4() (uint16, bool) {
	if p.pos+4 > len(p.src) {
		return 0, false
	}
	var u uint16
	for _, c := range p.src[p.pos : p.pos+4] {
		switch {
		case c >= '0' && c <= '9':
			u = u<<4 | uint16(c-'0')
		case c >= 'a' && c <= 'f':
			u = u<<4 | uint16(c-'a'+10)
		case c >= 'A' && c <= 'F':
			u = u<<4 | uint16(c-'A'+10)
		default:
			return 0, false
		}
	}
	p.pos += 4
	return u, true
}

const hexThuong = "0123456789abcdef"

// themChuoi ghi s (dạng của chuoi) theo QuoteJSONString của JSON.stringify:
// chỉ escape ", \, ký tự điều khiển và surrogate lẻ. <, >, &, /, DEL,
// U+2028, U+2029 và mọi ký tự ngoài ASCII đi nguyên byte.
func themChuoi(dst, s []byte) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			dst = append(dst, '\\', '"')
		case c == '\\':
			dst = append(dst, '\\', '\\')
		case c == '\b':
			dst = append(dst, '\\', 'b')
		case c == '\f':
			dst = append(dst, '\\', 'f')
		case c == '\n':
			dst = append(dst, '\\', 'n')
		case c == '\r':
			dst = append(dst, '\\', 'r')
		case c == '\t':
			dst = append(dst, '\\', 't')
		case c < 0x20:
			dst = append(dst, '\\', 'u', '0', '0', hexThuong[c>>4], hexThuong[c&0xF])
		case c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0:
			// Surrogate lẻ ở dạng 3 byte của chuoi(): in \udxxx chữ thường.
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			dst = append(dst, '\\', 'u', hexThuong[u>>12], hexThuong[u>>8&0xF], hexThuong[u>>4&0xF], hexThuong[u&0xF])
			i += 2
		default:
			dst = append(dst, c)
		}
	}
	return append(dst, '"')
}

// AppendSo ghi f như JSON.stringify của V8 (Number::toString; NaN, ±Inf ⇒
// null; -0 ⇒ 0).
func AppendSo(dst []byte, f float64) []byte { return themSo(dst, f) }

// AppendChuoi ghi chuỗi WTF-8 s như QuoteJSONString của JSON.stringify
// (surrogate lẻ ⇒ \udxxx).
func AppendChuoi(dst []byte, s string) []byte { return themChuoi(dst, []byte(s)) }

package realtime

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// thoiDiem là Date của JS: ms kể từ epoch. ghiJSON ghi ra chuỗi ISO như Date.toJSON.
type thoiDiem float64

// khongCo là undefined của JS: mất khoá trong object, null trong mảng.
type khongCo struct{}

// tangToiDa chặn đệ quy: gói thật sâu chưa tới 10 tầng.
const tangToiDa = 512

var errGoiHong = errors.New("messagepack hỏng")

// giaiMa đọc một giá trị MessagePack như notepack.io 3.0.1 (parser mặc định của
// @socket.io/redis-adapter 8.3.0). Trả nil, bool, float64, string, thoiDiem, khongCo, []any
// hay Doi. Dữ liệu nhị phân và ext lạ là lỗi: không sự kiện nào của Nest dùng.
func giaiMa(b []byte) (any, error) {
	d := boGiai{b: b}
	v, err := d.giaTri(0)
	if err != nil {
		return nil, err
	}
	if len(d.b) != 0 {
		return nil, fmt.Errorf("%w: thừa %d byte", errGoiHong, len(d.b))
	}
	return v, nil
}

type boGiai struct{ b []byte }

func (d *boGiai) lay(n int) ([]byte, error) {
	if n > len(d.b) {
		return nil, fmt.Errorf("%w: thiếu byte", errGoiHong)
	}
	x := d.b[:n]
	d.b = d.b[n:]
	return x, nil
}

// so đọc số nguyên không dấu n byte (1, 2, 4, 8).
func (d *boGiai) so(n int) (uint64, error) {
	x, err := d.lay(n)
	var v uint64
	for _, c := range x {
		v = v<<8 | uint64(c)
	}
	return v, err
}

func (d *boGiai) giaTri(tang int) (any, error) {
	if tang > tangToiDa {
		return nil, fmt.Errorf("%w: lồng quá %d tầng", errGoiHong, tangToiDa)
	}
	m, err := d.so(1)
	if err != nil {
		return nil, err
	}
	switch p := byte(m); {
	case p < 0x80:
		return float64(p), nil
	case p < 0x90:
		return d.doi(uint64(p&0x0f), tang)
	case p < 0xa0:
		return d.mang(uint64(p&0x0f), tang)
	case p < 0xc0:
		return d.chuoi(uint64(p & 0x1f))
	case p >= 0xe0:
		return float64(int8(p)), nil
	case p == 0xc0:
		return nil, nil
	case p == 0xc2, p == 0xc3:
		return p == 0xc3, nil
	case p == 0xca:
		v, err := d.so(4)
		return float64(math.Float32frombits(uint32(v))), err
	case p == 0xcb:
		v, err := d.so(8)
		return math.Float64frombits(v), err
	case p >= 0xcc && p <= 0xcf:
		v, err := d.so(1 << (p - 0xcc))
		return float64(v), err
	case p >= 0xd0 && p <= 0xd3:
		n := 1 << (p - 0xd0)
		v, err := d.so(n)
		thua := 64 - 8*n // mở rộng dấu
		return float64(int64(v<<thua) >> thua), err
	case p >= 0xd9 && p <= 0xdf: // str 8/16/32, array 16/32, map 16/32
		n, err := d.so([]int{1, 2, 4, 2, 4, 2, 4}[p-0xd9])
		if err != nil {
			return nil, err
		}
		switch {
		case p <= 0xdb:
			return d.chuoi(n)
		case p <= 0xdd:
			return d.mang(n, tang)
		}
		return d.doi(n, tang)
	case p == 0xc7:
		n, err := d.so(1)
		if err != nil {
			return nil, err
		}
		return d.ext(int(n), false)
	case p >= 0xd4 && p <= 0xd8:
		return d.ext(1<<(p-0xd4), true)
	default:
		return nil, fmt.Errorf("%w: không đọc được kiểu 0x%02x", errGoiHong, p)
	}
}

func (d *boGiai) chuoi(n uint64) (any, error) {
	if n > uint64(len(d.b)) {
		return nil, fmt.Errorf("%w: thiếu byte", errGoiHong)
	}
	x, err := d.lay(int(n))
	return string(x), err
}

// mang và doi không cấp phát theo số khai: mỗi phần tử tốn ít nhất một byte.
func (d *boGiai) mang(n uint64, tang int) (any, error) {
	if n > uint64(len(d.b)) {
		return nil, fmt.Errorf("%w: thiếu phần tử", errGoiHong)
	}
	ds := make([]any, n)
	for i := range ds {
		v, err := d.giaTri(tang + 1)
		if err != nil {
			return nil, err
		}
		ds[i] = v
	}
	return ds, nil
}

func (d *boGiai) doi(n uint64, tang int) (any, error) {
	if 2*n > uint64(len(d.b)) {
		return nil, fmt.Errorf("%w: thiếu thuộc tính", errGoiHong)
	}
	ds := make(Doi, n)
	for i := range ds {
		k, err := d.giaTri(tang + 1)
		if err != nil {
			return nil, err
		}
		khoa, ok := k.(string)
		if !ok {
			return nil, fmt.Errorf("%w: khoá kiểu %T", errGoiHong, k)
		}
		v, err := d.giaTri(tang + 1)
		if err != nil {
			return nil, err
		}
		ds[i] = Cap{khoa, v}
	}
	return ds, nil
}

// ext đọc phần sau cỡ của một ext: Date (loại -1 của MessagePack; loại 0 cỡ 8 là cách ghi
// cũ của notepack) và undefined (loại 0 cỡ 1). Loại 0 chỉ có nghĩa đó ở ext cỡ cố định
// (0xd4..0xd8); ở 0xc7 nó là ArrayBuffer.
func (d *boGiai) ext(n int, coDinh bool) (any, error) {
	loai, err := d.so(1)
	if err != nil {
		return nil, err
	}
	x, err := d.lay(n)
	if err != nil {
		return nil, err
	}
	switch loai, u32 := int8(loai), binary.BigEndian.Uint32; {
	case coDinh && loai == 0 && n == 1:
		return khongCo{}, nil
	case coDinh && loai == 0 && n == 8:
		return thoiDiem(int64(binary.BigEndian.Uint64(x))), nil
	case loai == -1 && n == 4:
		return thoiDiem(float64(u32(x)) * 1e3), nil
	case loai == -1 && n == 8:
		s := float64(u32(x)&3)*(1<<32) + float64(u32(x[4:]))
		return thoiDiem(math.Trunc(s*1e3 + float64(u32(x)>>2)/1e6)), nil
	case loai == -1 && n == 12:
		s := float64(int64(binary.BigEndian.Uint64(x[4:])))
		return thoiDiem(math.Trunc(s*1e3 + float64(u32(x))/1e6)), nil
	}
	return nil, fmt.Errorf("%w: ext loại %d, %d byte", errGoiHong, int8(loai), n)
}

// ghiJSON nối v như JSON.stringify của V8, cách socket.io-parser ghi gói cho client.
func ghiJSON(b []byte, v any) []byte {
	switch v := v.(type) {
	case nil, khongCo:
		return append(b, "null"...)
	case bool:
		if v {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	case string:
		if !utf8.ValidString(v) { // khung text có UTF-8 hỏng làm trình duyệt đóng kết nối
			v = strings.ToValidUTF8(v, "\ufffd")
		}
		return jsjson.AppendChuoi(b, v)
	case int64:
		return jsjson.AppendSo(b, float64(v))
	case float64:
		return jsjson.AppendSo(b, v)
	case thoiDiem:
		return ghiISO(b, float64(v))
	case []any:
		b = append(b, '[')
		for i, x := range v {
			if i > 0 {
				b = append(b, ',')
			}
			b = ghiJSON(b, x)
		}
		return append(b, ']')
	case Doi:
		b = append(b, '{')
		dau := true
		for _, c := range v {
			if _, bo := c.GiaTri.(khongCo); bo {
				continue
			}
			if !dau {
				b = append(b, ',')
			}
			dau = false
			b = ghiJSON(append(ghiJSON(b, c.Khoa), ':'), c.GiaTri)
		}
		return append(b, '}')
	}
	panic(fmt.Sprintf("realtime: không ghi được kiểu %T", v))
}

// ghiISO là Date.prototype.toJSON: ngoài khoảng của Date thì null, năm ngoài 0..9999 thì
// thêm dấu và đủ sáu chữ số.
func ghiISO(b []byte, ms float64) []byte {
	if !(math.Abs(ms) <= 8.64e15) {
		return append(b, "null"...)
	}
	t := time.UnixMilli(int64(ms)).UTC()
	b = append(b, '"')
	if n := t.Year(); n < 0 || n > 9999 {
		b = fmt.Appendf(b, "%+07d", n)
	} else {
		b = fmt.Appendf(b, "%04d", n)
	}
	return append(t.AppendFormat(b, "-01-02T15:04:05.000Z"), '"')
}

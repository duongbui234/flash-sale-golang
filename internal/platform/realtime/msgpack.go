package realtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

// Doi là object JS giữ thứ tự khoá.
type Doi []Cap

// Cap là một thuộc tính. GiaTri: string, int64, float64 (số JS: nguyên thì mã hoá như số
// nguyên), bool, nil, time.Time (Date của JS, cắt ở mili giây), Doi, []any.
type Cap struct {
	Khoa   string
	GiaTri any
}

// maHoa nối v vào b theo MessagePack, đúng từng byte của notepack.io (parser mặc định
// của @socket.io/redis-adapter 8.3.0). Chỉ gồm các kiểu mà gói Socket.IO của
// flash sale và thông báo dùng; kiểu khác là lỗi lập trình nên panic.
func maHoa(b []byte, v any) []byte {
	switch v := v.(type) {
	case string:
		switch n := len(v); {
		case n < 32:
			b = append(b, 0xa0|byte(n))
		case n < 1<<8:
			b = append(b, 0xd9, byte(n))
		case n < 1<<16:
			b = binary.BigEndian.AppendUint16(append(b, 0xda), uint16(n))
		default:
			b = binary.BigEndian.AppendUint32(append(b, 0xdb), uint32(n))
		}
		return append(b, v...)
	case int64:
		return maHoaNguyen(b, v)
	case float64:
		if v == math.Trunc(v) && math.Abs(v) <= 1<<53 {
			return maHoaNguyen(b, int64(v))
		}
		bit := math.Float64bits(v)
		if v != v {
			bit = 0x7ff8000000000000 // NaN của V8; math.NaN() của Go khác bit cuối
		}
		return binary.BigEndian.AppendUint64(append(b, 0xcb), bit)
	case nil:
		return append(b, 0xc0)
	case bool:
		if v {
			return append(b, 0xc3)
		}
		return append(b, 0xc2)
	case time.Time:
		return maHoaNgay(b, v)
	case []any:
		b = maHoaCo(b, len(v), 0x90, 0xdc)
		for _, x := range v {
			b = maHoa(b, x)
		}
		return b
	case Doi:
		b = maHoaCo(b, len(v), 0x80, 0xde)
		for _, c := range v {
			b = maHoa(maHoa(b, c.Khoa), c.GiaTri)
		}
		return b
	}
	panic(fmt.Sprintf("realtime: không mã hoá được kiểu %T", v))
}

// maHoaNgay ghi timestamp của MessagePack (ext -1): 32 bit khi tròn giây, 64 bit khi có phần
// lẻ, 96 bit khi trước 1970 hay quá 34 bit giây.
func maHoaNgay(b []byte, t time.Time) []byte {
	ms := t.UnixMilli()
	s := ms / 1000
	if ms%1000 < 0 {
		s--
	}
	ns := uint32(ms-s*1000) * 1_000_000
	switch {
	case s < 0 || s >= 1<<34:
		b = binary.BigEndian.AppendUint32(append(b, 0xc7, 12, 0xff), ns)
		return binary.BigEndian.AppendUint64(b, uint64(s))
	case ns == 0 && s < 1<<32:
		return binary.BigEndian.AppendUint32(append(b, 0xd6, 0xff), uint32(s))
	}
	return binary.BigEndian.AppendUint64(append(b, 0xd7, 0xff), uint64(ns)<<34|uint64(s))
}

// maHoaCo ghi cỡ của mảng (0x90, 0xdc) hay object (0x80, 0xde).
func maHoaCo(b []byte, n int, ngan, dai byte) []byte {
	switch {
	case n < 16:
		return append(b, ngan|byte(n))
	case n < 1<<16:
		return binary.BigEndian.AppendUint16(append(b, dai), uint16(n))
	}
	return binary.BigEndian.AppendUint32(append(b, dai+1), uint32(n))
}

func maHoaNguyen(b []byte, n int64) []byte {
	switch {
	case n >= 0 && n < 1<<7, n < 0 && n >= -32:
		return append(b, byte(n))
	case n >= 0 && n < 1<<8:
		return append(b, 0xcc, byte(n))
	case n >= 0 && n < 1<<16:
		return binary.BigEndian.AppendUint16(append(b, 0xcd), uint16(n))
	case n >= 0 && n < 1<<32:
		return binary.BigEndian.AppendUint32(append(b, 0xce), uint32(n))
	case n >= 0:
		return binary.BigEndian.AppendUint64(append(b, 0xcf), uint64(n))
	case n >= math.MinInt8:
		return append(b, 0xd0, byte(n))
	case n >= math.MinInt16:
		return binary.BigEndian.AppendUint16(append(b, 0xd1), uint16(n))
	case n >= math.MinInt32:
		return binary.BigEndian.AppendUint32(append(b, 0xd2), uint32(n))
	}
	return binary.BigEndian.AppendUint64(append(b, 0xd3), uint64(n))
}

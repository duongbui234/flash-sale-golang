package jsquery

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
)

// laKhoangTrangJS: StrWhiteSpaceChar của ECMAScript = WhiteSpace (TAB, VT, FF,
// U+FEFF, mọi ký tự nhóm Zs) + LineTerminator (LF, CR, U+2028, U+2029).
// KHÁC unicode.IsSpace: U+0085 là khoảng trắng ở Go nhưng không ở JS, U+FEFF
// thì ngược lại; U+180E đã rời nhóm Zs từ Unicode 6.3.
func laKhoangTrangJS(r rune) bool {
	switch r {
	case 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x20, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return 0x2000 <= r && r <= 0x200A
}

// ToNumber là Number(s) của JS (StringToNumber của ECMAScript):
//   - cắt khoảng trắng JS hai đầu; chuỗi rỗng ra 0;
//   - "0x", "0o", "0b" (hoa hay thường, KHÔNG dấu, không '_') theo cơ số 16,
//     8, 2, làm tròn đúng khi vượt 2^53;
//   - thập phân [+-](Infinity | d+[.d*][e[+-]d+] | .d+[e[+-]d+]); "010" là 10,
//     không phải bát phân; tràn ra ±Infinity, quá nhỏ ra 0;
//   - còn lại (kể cả "inf", "NaN", "1_0", "0x1p2", "5n", "-0x10") ra NaN.
//
// strconv.ParseFloat không dùng thẳng được: nó nhận "1_000", "inf", "0x1p2"
// và từ chối "0x10", "", " 5". Nên văn phạm được kiểm tay trước.
func ToNumber(s string) float64 {
	s = strings.TrimFunc(s, laKhoangTrangJS)
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' {
		coSo := 0
		switch s[1] {
		case 'x', 'X':
			coSo = 16
		case 'o', 'O':
			coSo = 8
		case 'b', 'B':
			coSo = 2
		}
		if coSo != 0 {
			return soNguyenCoSo(s[2:], coSo)
		}
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	if s[i:] == "Infinity" {
		if s[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	chuSo := func() int {
		n := 0
		for i < len(s) && '0' <= s[i] && s[i] <= '9' {
			i++
			n++
		}
		return n
	}
	nguyen := chuSo()
	le := 0
	if i < len(s) && s[i] == '.' {
		i++
		le = chuSo()
	}
	if nguyen+le == 0 {
		return math.NaN()
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if chuSo() == 0 {
			return math.NaN()
		}
	}
	if i != len(s) {
		return math.NaN()
	}
	// Văn phạm đã kiểm; ErrRange mang sẵn ±Inf hoặc 0 đúng như JS.
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// bitToiDa: số có từ 1025 bit trở lên (≥ 2^1024) đều làm tròn thành +Inf,
// như JS. Ngưỡng làm tròn thật còn thấp hơn (float64 lớn nhất là
// 2^1024 − 2^971; từ trung điểm 2^1024 − 2^970 trở lên đã ra Infinity), phần
// đó big.Float lo.
const bitToiDa = 1024

// soNguyenCoSo đọc phần sau "0x"/"0o"/"0b": ít nhất một chữ số, mọi ký tự
// phải là chữ số của cơ số. big.Float làm tròn về float64 theo "gần nhất,
// hoà thì chẵn", như MV của NonDecimalIntegerLiteral.
//
// Chặn số dài (review cuối 1c.1, C4): big.Int.SetString cơ số 8 tốn thời gian
// bậc hai theo độ dài (1M chữ số ≈ 3–5 s), còn request line của net/http dài
// tới 1 MiB (Nest chặn từ 16 KiB, ID-016). Cơ số là lũy thừa của 2 nên số bit
// của giá trị tính ĐÚNG từ các chữ số có nghĩa: bits.Len(chữ số đầu) + (số
// chữ số còn lại) × log2(cơ số). Bỏ số 0 dẫn đầu rồi, quá bitToiDa ⇒ +Inf
// ngay; không thì big.Int chỉ còn tối đa 1024 bit. Đường thập phân
// (strconv.ParseFloat) vốn tuyến tính theo độ dài, không cần chặn.
func soNguyenCoSo(s string, coSo int) float64 {
	for i := 0; i < len(s); i++ {
		if v := giaTriChuSo(s[i]); v < 0 || v >= coSo {
			return math.NaN()
		}
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return 0
	}
	bitMoiChuSo := bits.TrailingZeros(uint(coSo)) // 2, 8, 16 ⇒ 1, 3, 4
	if bits.Len(uint(giaTriChuSo(s[0])))+(len(s)-1)*bitMoiChuSo > bitToiDa {
		return math.Inf(1)
	}
	n, ok := new(big.Int).SetString(s, coSo)
	if !ok {
		return math.NaN()
	}
	f, _ := new(big.Float).SetInt(n).Float64()
	return f
}

func giaTriChuSo(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

// ToBoolean là Boolean(s) của JS: mọi chuỗi khác rỗng là true, kể cả
// "false", "0", " ". strconv.ParseBool KHÔNG dùng được.
func ToBoolean(s string) bool { return s != "" }

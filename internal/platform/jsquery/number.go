package jsquery

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
)

// ToNumber là Number(s) của JS (StringToNumber của ECMAScript):
//   - cắt khoảng trắng JS hai đầu (StrWhiteSpaceChar = WhiteSpace +
//     LineTerminator, đúng tập KhoangTrangJS: probe p-js-unicode.mjs kiểm
//     Number(x + '5' + x) === 5 với mọi code point x); chuỗi rỗng ra 0;
//   - "0x", "0o", "0b" (hoa hay thường, KHÔNG dấu, không '_') theo cơ số 16,
//     8, 2, làm tròn đúng khi vượt 2^53;
//   - thập phân [+-](Infinity | d+[.d*][e[+-]d+] | .d+[e[+-]d+]); "010" là 10,
//     không phải bát phân; tràn ra ±Infinity, quá nhỏ ra 0;
//   - còn lại (kể cả "inf", "NaN", "1_0", "0x1p2", "5n", "-0x10") ra NaN.
//
// strconv.ParseFloat không dùng thẳng được: nó nhận "1_000", "inf", "0x1p2"
// và từ chối "0x10", "", " 5". Nên văn phạm được kiểm tay trước.
func ToNumber(s string) float64 {
	s = TrimJS(s)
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

// ParseInt10 là parseInt(s, 10) của JS: bỏ khoảng trắng JS ở đầu, một dấu, rồi
// các chữ số ASCII liền nhau; phần sau chữ số cuối bị bỏ qua ("2abc" ⇒ 2, "1.9"
// ⇒ 1, "0x1f" ⇒ 0). Không có chữ số nào ⇒ NaN, kể cả "Infinity".
func ParseInt10(s string) float64 {
	s = strings.TrimLeftFunc(s, KhoangTrangJS)
	i := 0
	if s != "" && (s[0] == '+' || s[0] == '-') {
		i++
	}
	dau := i
	for i < len(s) && '0' <= s[i] && s[i] <= '9' {
		i++
	}
	if i == dau {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(s[:i], 64) // tràn ⇒ ±Inf như JS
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

// ToBooleanDTO là @ToBoolean() của Nest trên một chuỗi query: v =
// value.trim().toLowerCase(); "true"/"1" ⇒ (true, true), "false"/"0" ⇒
// (false, true); còn lại (false, false) — bên gọi giữ chuỗi gốc. Hạ chữ chỉ
// cần ASCII: toLowerCase của JS không đưa code point ngoài ASCII nào về
// t, r, u, e, f, a, l, s (U+0130 ra "i̇", U+212A ra "k"), còn
// strings.ToLower của Go thì đưa U+0130 về "i" nên không dùng.
func ToBooleanDTO(s string) (bool, bool) {
	switch haChuASCII(TrimJS(s)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	}
	return false, false
}

func haChuASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

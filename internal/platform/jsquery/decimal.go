package jsquery

// Constructor của decimal.js 10.6 trên chuỗi (new Prisma.Decimal(s)), dời từ
// catalog/productview khi trading/payment cần (GET /admin/payments,
// minAmount/maxAmount).

import (
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// ErrDecimalJS: decimal.js ném `[DecimalError] Invalid argument`.
var ErrDecimalJS = errors.New("jsquery: [DecimalError] Invalid argument (new Prisma.Decimal)")

// Ngữ pháp chuỗi của decimal.js 10.6 (isDecimal, isHex, isBinary, isOctal;
// \d của JS là [0-9] như RE2).
var (
	reThapPhan = regexp.MustCompile(`^(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)
	reHex      = regexp.MustCompile(`^0[xX]([0-9a-fA-F]+(\.[0-9a-fA-F]*)?|\.[0-9a-fA-F]+)([pP][+-]?\d+)?$`)
	reNhiPhan  = regexp.MustCompile(`^0[bB]([01]+(\.[01]*)?|\.[01]+)([pP][+-]?\d+)?$`)
	reBatPhan  = regexp.MustCompile(`^0[oO]([0-7]+(\.[0-7]*)?|\.[0-7]+)([pP][+-]?\d+)?$`)
)

// Ngưỡng độ lớn: |x| ≥ 1e30 ra ±Infinity, 0 < |x| < 1e-30 ra 0, nên văn bản
// gửi Postgres gọn. Đúng cho hai nơi dùng: ghi numeric(3,2) (≥1e30 tràn như
// Infinity, <1e-30 làm tròn về 0.00) và so với cột numeric(19,4) > 0 (mọi giá
// trị cột nằm giữa hai ngưỡng).
const mu10ToiDa = 30

var (
	ratToiDa = new(big.Rat).SetFrac(new(big.Int).Exp(big.NewInt(10), big.NewInt(mu10ToiDa), nil), big.NewInt(1))
	ratToiTh = new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(mu10ToiDa), nil))
)

func chuoiVoCuc(am bool) *string {
	s := "Infinity"
	if am {
		s = "-Infinity"
	}
	return &s
}

// DecimalJS trả new Prisma.Decimal(s) ra văn bản thập phân (toString không
// dạng mũ), theo constructor của decimal.js 10.6: dấu - hay + đầu chuỗi;
// isDecimal ⇒ parseDecimal; không thì parseOther: có '_' ⇒ bỏ mọi `(\d)_(?=\d)`
// rồi thử isDecimal lại; không có '_' mà đúng "Infinity"/"NaN" ⇒ giá trị đặc
// biệt (NaN mất dấu); rồi hex/nhị phân/bát phân; còn lại ném.
func DecimalJS(s string) (string, error) {
	am := false
	if strings.HasPrefix(s, "-") {
		am, s = true, s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if reThapPhan.MatchString(s) {
		return vanBanThapPhan(am, s), nil
	}
	if strings.Contains(s, "_") {
		s = boGachDuoi(s)
		if reThapPhan.MatchString(s) {
			return vanBanThapPhan(am, s), nil
		}
	} else if s == "Infinity" {
		return *chuoiVoCuc(am), nil
	} else if s == "NaN" {
		return "NaN", nil
	}
	switch {
	case reHex.MatchString(s):
		return vanBanCoSo(am, s, 16), nil
	case reNhiPhan.MatchString(s):
		return vanBanCoSo(am, s, 2), nil
	case reBatPhan.MatchString(s):
		return vanBanCoSo(am, s, 8), nil
	}
	return "", ErrDecimalJS
}

// boGachDuoi = str.replace(/(\d)_(?=\d)/g, '$1').
func boGachDuoi(s string) string {
	so := func(c byte) bool { return c >= '0' && c <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && i > 0 && so(s[i-1]) && i+1 < len(s) && so(s[i+1]) {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// vanBanThapPhan: s khớp reThapPhan (không dấu) ⇒ văn bản thập phân thường
// của ±s, với ngưỡng mu10ToiDa.
func vanBanThapPhan(am bool, s string) string {
	mu := int64(0)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e := strings.TrimPrefix(s[i+1:], "+")
		s = s[:i]
		if len(strings.TrimLeft(strings.TrimPrefix(e, "-"), "0")) > 9 { // vượt mọi ngưỡng
			if strings.HasPrefix(e, "-") {
				mu = -1 << 40
			} else {
				mu = 1 << 40
			}
		} else {
			mu, _ = strconv.ParseInt(e, 10, 64)
		}
	}
	nguyen, le, _ := strings.Cut(s, ".")
	chuSo := strings.TrimLeft(nguyen+le, "0")
	mu -= int64(len(le))
	if chuSo == "" {
		return "0"
	}
	switch bac := int64(len(chuSo)) - 1 + mu; {
	case bac >= mu10ToiDa:
		return *chuoiVoCuc(am)
	case bac < -mu10ToiDa:
		return "0"
	}
	var r string
	if mu >= 0 {
		r = chuSo + strings.Repeat("0", int(mu))
	} else if diem := len(chuSo) + int(mu); diem > 0 {
		r = chuSo[:diem] + "." + chuSo[diem:]
	} else {
		r = "0." + strings.Repeat("0", -diem) + chuSo
	}
	return themDau(am, catSoKhongThua(r))
}

// vanBanCoSo: s khớp reHex/reNhiPhan/reBatPhan (không dấu) ⇒ giá trị chính
// xác (phần nguyên + lẻ ở cơ số co, nhân 2^p) thành văn bản thập phân.
func vanBanCoSo(am bool, s string, co int) string {
	s = s[2:] // 0x / 0b / 0o
	p := int64(0)
	if i := strings.IndexAny(s, "pP"); i >= 0 {
		e := strings.TrimPrefix(s[i+1:], "+")
		s = s[:i]
		if len(strings.TrimLeft(strings.TrimPrefix(e, "-"), "0")) > 6 {
			if strings.HasPrefix(e, "-") {
				p = -1 << 30
			} else {
				p = 1 << 30
			}
		} else {
			p, _ = strconv.ParseInt(e, 10, 64)
		}
	}
	nguyen, le, _ := strings.Cut(s, ".")
	m, ok := new(big.Int).SetString(nguyen+le, co)
	if !ok || m.Sign() == 0 {
		return "0"
	}
	// Chặn sớm (trước khi dựng 2^p): x ≥ 2^(p − 4·len(le)) và x < 2^(bit(m) + p);
	// 2^100 > 1e30 và 2^−100 < 1e−30.
	switch {
	case p-4*int64(len(le)) > 100:
		return *chuoiVoCuc(am)
	case int64(m.BitLen())+p < -100:
		return "0"
	}
	// x = m / co^len(le) · 2^p; mẫu số là lũy thừa của 2.
	mau := new(big.Int).Exp(big.NewInt(int64(co)), big.NewInt(int64(len(le))), nil)
	x := new(big.Rat).SetFrac(m, mau)
	if p > 0 {
		x.Mul(x, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(p))))
	} else if p < 0 {
		x.Quo(x, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(-p))))
	}
	switch {
	case x.Cmp(ratToiDa) >= 0:
		return *chuoiVoCuc(am)
	case x.Cmp(ratToiTh) < 0:
		return "0"
	}
	// Mẫu 2^k ⇒ đúng k chữ số lẻ là đủ chính xác (1/2^k = 5^k/10^k).
	k := x.Denom().BitLen() - 1
	return themDau(am, catSoKhongThua(x.FloatString(k)))
}

// catSoKhongThua bỏ số 0 thừa cuối phần lẻ và dấu chấm trơ.
func catSoKhongThua(r string) string {
	if strings.Contains(r, ".") {
		r = strings.TrimRight(strings.TrimRight(r, "0"), ".")
	}
	return r
}

func themDau(am bool, r string) string {
	if am && r != "0" {
		return "-" + r
	}
	return r
}

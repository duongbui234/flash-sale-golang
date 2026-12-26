package jsquery

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"math/big"
	"strings"
	"testing"
	"time"
)

// Số rất dài (review cuối 1c.1, C4): '0o' + 1M chữ số từng tốn 2,6–4,9 s CPU
// một lần gọi (big.Int.SetString cơ số 8 bậc hai), chạy trước kiểm UUID của
// path và ngoài hạn 8 s. Nay: bỏ số 0 dẫn đầu, quá 1024 bit có nghĩa ⇒ +Inf
// ngay.
//
// Kỳ vọng lấy từ Node THẬT (v24.15.0): dựng đúng các chuỗi dưới đây bằng
// BigInt.prototype.toString(cơ số) / String.prototype.repeat, in độ dài,
// 16 hex đầu sha256 của chuỗi và bit của Number(chuỗi) (cùng dạng nhanSo).
// Cột dai + sha chứng minh chuỗi Go dựng ra đúng là chuỗi Node đã tính.

const motTrieu = 1 << 20 // 1.048.576 chữ số, cỡ request line tối đa 1 MiB của net/http

const (
	soInf    = "n:7ff0000000000000"
	soMaxF64 = "n:7fefffffffffffff" // 2^1024 − 2^971
)

// bienF64 là các mốc sát 2^1024: float64 lớn nhất; ngay dưới trung điểm (làm
// tròn xuống max); trung điểm 2^1024 − 2^970 (hoà, về chẵn ⇒ Infinity);
// 2^1024 − 1; 2^1024.
func bienF64(ten string) *big.Int {
	mu := func(n uint) *big.Int { return new(big.Int).Lsh(big.NewInt(1), n) }
	tru := func(a, b *big.Int) *big.Int { return new(big.Int).Sub(a, b) }
	switch ten {
	case "max":
		return tru(mu(1024), mu(971))
	case "giua-1":
		return tru(tru(mu(1024), mu(970)), big.NewInt(1))
	case "giua":
		return tru(mu(1024), mu(970))
	case "2^1024-1":
		return tru(mu(1024), big.NewInt(1))
	case "2^1024":
		return mu(1024)
	}
	panic("mốc lạ: " + ten)
}

type caSoDai struct {
	ten   string
	tao   func() string
	dai   int
	sha   string // 16 hex đầu sha256 của chuỗi, do Node in
	so    string // nhanSo(Number(chuỗi)) của Node
	motTr bool   // ca 1M chữ số: có trần thời gian
}

func lap(tien, chu string, n int, duoi string) func() string {
	return func() string { return tien + strings.Repeat(chu, n) + duoi }
}

func moc(tien string, soKhong int, ten string, coSo int) func() string {
	return func() string { return tien + strings.Repeat("0", soKhong) + bienF64(ten).Text(coSo) }
}

var dsSoDai = []caSoDai{
	{"0o7*M", lap("0o", "7", motTrieu, ""), 1048578, "0f05c56adafaf529", soInf, true},
	{"0b1*M", lap("0b", "1", motTrieu, ""), 1048578, "893c1b918cf57888", soInf, true},
	{"0xf*M", lap("0x", "f", motTrieu, ""), 1048578, "e240c0f5e669ad59", soInf, true},
	{"0XF*M", lap("0X", "F", motTrieu, ""), 1048578, "5951e355f4062673", soInf, true},
	{"9*M", lap("", "9", motTrieu, ""), 1048576, "5290361f834f9e1e", soInf, true},
	{"7*M", lap("", "7", motTrieu, ""), 1048576, "b23f1c37e332b4ed", soInf, true},
	{"0o0*M17", lap("0o", "0", motTrieu, "17"), 1048580, "4786336864f827a4", "n:402e000000000000", true},
	{"0b0*M1111", lap("0b", "0", motTrieu, "1111"), 1048582, "4ebdd85c2f95274e", "n:402e000000000000", true},
	{"0x0*Mf", lap("0x", "0", motTrieu, "f"), 1048579, "9ab0c49324e69d10", "n:402e000000000000", true},
	{"0*M17", lap("", "0", motTrieu, "17"), 1048578, "951de6b574fd3fc5", "n:4031000000000000", true},
	{"0o0*M", lap("0o", "0", motTrieu, ""), 1048578, "709d9b56bfec53a9", "n:0000000000000000", true},
	{"0x0*M-g", lap("0x", "0", motTrieu, "g"), 1048579, "61328d217ae51abb", "n:NaN", true},
	{"0o7*M8", lap("0o", "7", motTrieu, "8"), 1048579, "1e478f7951dfa004", "n:NaN", true},

	{"0b(max)", moc("0b", 0, "max", 2), 1026, "3b86783eb493fb6a", soMaxF64, false},
	{"0b0*1000(max)", moc("0b", 1000, "max", 2), 2026, "d6750a25e04060a1", soMaxF64, false},
	{"0o(max)", moc("0o", 0, "max", 8), 344, "e4ae46acc4360438", soMaxF64, false},
	{"0o0*1000(max)", moc("0o", 1000, "max", 8), 1344, "0836cc4c9c8765ae", soMaxF64, false},
	{"0x(max)", moc("0x", 0, "max", 16), 258, "1fe620902117fcb2", soMaxF64, false},
	{"0x0*1000(max)", moc("0x", 1000, "max", 16), 1258, "72145affd5e15dd2", soMaxF64, false},
	{"dec(max)", moc("", 0, "max", 10), 309, "626be09f33196a3e", soMaxF64, false},
	{"dec0*1000(max)", moc("", 1000, "max", 10), 1309, "9a2af66b13c98bc4", soMaxF64, false},

	{"0b(giua-1)", moc("0b", 0, "giua-1", 2), 1026, "1546113d3dee23d1", soMaxF64, false},
	{"0b0*1000(giua-1)", moc("0b", 1000, "giua-1", 2), 2026, "68fb89cfb490489b", soMaxF64, false},
	{"0o(giua-1)", moc("0o", 0, "giua-1", 8), 344, "a3e82f1c28ba60dd", soMaxF64, false},
	{"0o0*1000(giua-1)", moc("0o", 1000, "giua-1", 8), 1344, "bd773dc793e9db1e", soMaxF64, false},
	{"0x(giua-1)", moc("0x", 0, "giua-1", 16), 258, "c3d1f9125b5be793", soMaxF64, false},
	{"0x0*1000(giua-1)", moc("0x", 1000, "giua-1", 16), 1258, "0607293e95e606f7", soMaxF64, false},
	{"dec(giua-1)", moc("", 0, "giua-1", 10), 309, "37ad0d8f8a478a72", soMaxF64, false},
	{"dec0*1000(giua-1)", moc("", 1000, "giua-1", 10), 1309, "d93157b72d47f3ac", soMaxF64, false},

	{"0b(giua)", moc("0b", 0, "giua", 2), 1026, "6c4917536dee04aa", soInf, false},
	{"0b0*1000(giua)", moc("0b", 1000, "giua", 2), 2026, "225c53d8c2a3a93b", soInf, false},
	{"0o(giua)", moc("0o", 0, "giua", 8), 344, "9f813f29868bd757", soInf, false},
	{"0o0*1000(giua)", moc("0o", 1000, "giua", 8), 1344, "19aac4296f3724f7", soInf, false},
	{"0x(giua)", moc("0x", 0, "giua", 16), 258, "0930c42a9ebac597", soInf, false},
	{"0x0*1000(giua)", moc("0x", 1000, "giua", 16), 1258, "16c8af5c407b626b", soInf, false},
	{"dec(giua)", moc("", 0, "giua", 10), 309, "9a952abb6c99e9e6", soInf, false},
	{"dec0*1000(giua)", moc("", 1000, "giua", 10), 1309, "ac85ab91b489d0a9", soInf, false},

	{"0b(2^1024-1)", moc("0b", 0, "2^1024-1", 2), 1026, "51921affa45f1caa", soInf, false},
	{"0b0*1000(2^1024-1)", moc("0b", 1000, "2^1024-1", 2), 2026, "2f933003aefbfbf6", soInf, false},
	{"0o(2^1024-1)", moc("0o", 0, "2^1024-1", 8), 344, "37ceebf0a348736a", soInf, false},
	{"0o0*1000(2^1024-1)", moc("0o", 1000, "2^1024-1", 8), 1344, "45b95134f81ef374", soInf, false},
	{"0x(2^1024-1)", moc("0x", 0, "2^1024-1", 16), 258, "4a2cc2c1583a2cdb", soInf, false},
	{"0x0*1000(2^1024-1)", moc("0x", 1000, "2^1024-1", 16), 1258, "71f10285018f06b1", soInf, false},
	{"dec(2^1024-1)", moc("", 0, "2^1024-1", 10), 309, "a8eb4c9812e53bd0", soInf, false},
	{"dec0*1000(2^1024-1)", moc("", 1000, "2^1024-1", 10), 1309, "2d8babe6f9fe2072", soInf, false},

	{"0b(2^1024)", moc("0b", 0, "2^1024", 2), 1027, "44e1303afeda2e8f", soInf, false},
	{"0b0*1000(2^1024)", moc("0b", 1000, "2^1024", 2), 2027, "88853c14496a9940", soInf, false},
	{"0o(2^1024)", moc("0o", 0, "2^1024", 8), 344, "a7f8f65a58edcbee", soInf, false},
	{"0o0*1000(2^1024)", moc("0o", 1000, "2^1024", 8), 1344, "391218c4b8b16963", soInf, false},
	{"0x(2^1024)", moc("0x", 0, "2^1024", 16), 259, "720b57fa09a68811", soInf, false},
	{"0x0*1000(2^1024)", moc("0x", 1000, "2^1024", 16), 1259, "2705d77ad67fffce", soInf, false},
	{"dec(2^1024)", moc("", 0, "2^1024", 10), 309, "126a9f5610eb859c", soInf, false},
	{"dec0*1000(2^1024)", moc("", 1000, "2^1024", 10), 1309, "c60dcf772ab811a3", soInf, false},
}

func TestToNumber_SoDai_KhopNode(t *testing.T) {
	for _, c := range dsSoDai {
		s := c.tao()
		tong := sha256.Sum256([]byte(s))
		if len(s) != c.dai || hex.EncodeToString(tong[:8]) != c.sha {
			t.Fatalf("%s: chuỗi Go dựng khác chuỗi Node đã tính (dài %d, sha %x)", c.ten, len(s), tong[:8])
		}
		if got := nhanSo(ToNumber(s)); got != c.so {
			t.Errorf("%s: ToNumber = %s, Number() của Node = %s", c.ten, got, c.so)
		}
	}
}

// tranSoDai: trần thời gian cho một lần ToNumber trên 1M chữ số. Đường tuyến
// tính mất vài ms; bản cũ (big.Int cơ số 8) mất hàng giây. Lấy lần nhanh nhất
// trong vài lần đo để máy bận không làm đỏ giả.
const tranSoDai = 200 * time.Millisecond

func nhanhNhat(lan int, f func()) time.Duration {
	tot := time.Duration(1<<63 - 1)
	for range lan {
		bd := time.Now()
		f()
		tot = min(tot, time.Since(bd))
	}
	return tot
}

func TestToNumber_SoDai_TranThoiGian(t *testing.T) {
	for _, c := range dsSoDai {
		if !c.motTr {
			continue
		}
		s := c.tao()
		if d := nhanhNhat(3, func() { _ = ToNumber(s) }); d > tranSoDai {
			t.Errorf("%s: ToNumber mất %v, trần %v", c.ten, d, tranSoDai)
		}
	}
}

// Cả đường của handler (Parse + Validate) với query 1M chữ số: vẫn ra đúng lỗi
// 400 của Nest cho giá trị Infinity, trong trần thời gian.
func TestValidate_LimitSoDai_TranThoiGian(t *testing.T) {
	raw := "limit=0o" + strings.Repeat("7", motTrieu)
	var err error
	d := nhanhNhat(3, func() { _, err = schemaReviews.Validate(Parse(raw)) })
	if err == nil || !strings.Contains(err.Error(), "limit must not be greater than 50") {
		t.Fatalf("Validate: err = %v, muốn lỗi max của limit", err)
	}
	if d > tranSoDai {
		t.Errorf("Parse + Validate mất %v, trần %v", d, tranSoDai)
	}
}

// parseInt(s, 10) của Node v24.15.0, đo từng ca.
func TestParseInt10(t *testing.T) {
	for s, want := range map[string]float64{
		"12": 12, "2abc": 2, " \u00a02": 2, "\ufeff7": 7, "+3": 3, "-5": -5, "1.9": 1, "1e9": 1, "0x1f": 0, "010": 10,
		"999999999999999999999999": 1e24, "3 4": 3,
	} {
		if got := ParseInt10(s); got != want {
			t.Errorf("ParseInt10(%q) = %v, muốn %v", s, got, want)
		}
	}
	for _, s := range []string{"", " ", "abc", "-", "+", "+-1", "Infinity", "NaN", "１２", ".5"} {
		if got := ParseInt10(s); !math.IsNaN(got) {
			t.Errorf("ParseInt10(%q) = %v, muốn NaN", s, got)
		}
	}
}

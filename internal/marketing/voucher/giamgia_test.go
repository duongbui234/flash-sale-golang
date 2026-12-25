package voucher

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func dec(t testing.TB, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func shopThu(so int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("01900000-0000-7000-8000-0000000c%04d", so))
}

// dongGiamGia là một dòng của testdata/giamgia.jsonl: DiscountCalculator THẬT
// của Nest (scripts/probe/p-giamgia.mjs, định dạng ghi ở đầu script).
type dongGiamGia struct {
	ID  string
	Don [][3]any
	NT  []any
	SH  [][]any
	VC  []any
	Ra  []json.RawMessage
}

func maThu(t testing.TB, m []any, kind string) *maApDung {
	t.Helper()
	if m == nil {
		return nil
	}
	a := &maApDung{Code: m[0].(string), Kind: kind, Type: "FIXED_AMOUNT", GiaTri: dec(t, m[2].(string))}
	if m[1].(float64) == 1 {
		a.Type = "PERCENTAGE"
	}
	if v, ok := m[3].(string); ok {
		a.ToiThieu = decimal.NewNullDecimal(dec(t, v))
	}
	if v, ok := m[4].(string); ok {
		a.ToiDa = decimal.NewNullDecimal(dec(t, v))
	}
	if len(m) > 5 {
		id := shopThu(int(m[5].(float64)))
		a.ShopID = &id
	}
	return a
}

// raChuoi viết KetQuaGiam theo đúng dạng cột "ra" của corpus.
func raChuoi(t testing.TB, k KetQuaGiam) string {
	t.Helper()
	so := func(id uuid.UUID) int {
		var n int
		fmt.Sscanf(id.String()[32:], "%d", &n)
		return n
	}
	don, shop := []any{}, []any{}
	for _, d := range k.Don {
		don = append(don, []any{so(d.ShopID), d.Giam.String(), d.PhiShip.String()})
	}
	for _, s := range k.Shop {
		shop = append(shop, []any{so(s.ShopID), s.Tien.String()})
	}
	b, err := json.Marshal([]any{don, k.NenTang.String(), shop, k.VanChuyen.String(), k.TongGiam.String(), k.PhaiTra.String(), k.CanhBao, k.Chan})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApDung_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("testdata/giamgia.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	so, lech := 0, 0
	for sc.Scan() {
		var d dongGiamGia
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.ID == "" { // dòng _dau
			continue
		}
		so++
		var don []DonTinh
		for _, x := range d.Don {
			don = append(don, DonTinh{ShopID: shopThu(int(x[0].(float64))), TienHang: dec(t, x[1].(string)), PhiShip: dec(t, x[2].(string))})
		}
		var shop []maApDung
		for _, m := range d.SH {
			shop = append(shop, *maThu(t, m, "DISCOUNT"))
		}
		co := raChuoi(t, apDung(don, maThu(t, d.NT, "DISCOUNT"), shop, maThu(t, d.VC, "SHIPPING")))
		muonB, _ := json.Marshal(d.Ra)
		var a, b any
		_ = json.Unmarshal([]byte(co), &a)
		_ = json.Unmarshal(muonB, &b)
		if !reflect.DeepEqual(a, b) {
			if lech++; lech <= 5 {
				t.Errorf("ca %s\n Go   %s\n Nest %s", d.ID, co, muonB)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if so < 3000 {
		t.Fatalf("corpus có %d ca, muốn ít nhất 3000", so)
	}
	t.Logf("%d ca, %d lệch", so, lech)
}

func TestPhanBo(t *testing.T) {
	for _, c := range []struct {
		tong    string
		trongSo []string
		muon    []string
	}{
		{"100", []string{"1", "1", "1"}, []string{"34", "33", "33"}},
		{"1", []string{"1", "1"}, []string{"1", "0"}},
		{"0.5", []string{"1", "1"}, []string{"1", "0"}}, // dư 0.5 vẫn phát một đồng
		{"5", []string{"0", "0"}, []string{"0", "0"}},
		{"10", []string{"1", "2", "4"}, []string{"1", "3", "6"}}, // phần lẻ .43 .86 .71
	} {
		var ts []decimal.Decimal
		for _, s := range c.trongSo {
			ts = append(ts, dec(t, s))
		}
		var co []string
		for _, d := range phanBo(dec(t, c.tong), ts) {
			co = append(co, d.String())
		}
		if !reflect.DeepEqual(co, c.muon) {
			t.Errorf("phanBo(%s, %v) = %v, muốn %v", c.tong, c.trongSo, co, c.muon)
		}
	}
}

// decimal.js: 20 chữ số có nghĩa, nửa lên, làm tròn đúng một lần.
func TestNhanChia20(t *testing.T) {
	for _, c := range []struct{ a, b, muon string }{
		{"1", "3", "0.33333333333333333333"},
		{"2", "3", "0.66666666666666666667"},
		{"100", "8", "12.5"},
		{"0", "7", "0"},
		{"99999999999999999999", "2", "50000000000000000000"}, // 49999999999999999999.5
		{"1", "1000000", "0.000001"},
	} {
		if co := chia20(dec(t, c.a), dec(t, c.b)).String(); co != c.muon {
			t.Errorf("chia20(%s, %s) = %s, muốn %s", c.a, c.b, co, c.muon)
		}
	}
	if co := nhan20(dec(t, "999999999999999"), dec(t, "33.33335")).String(); co != "33333349999999966.667" {
		t.Errorf("nhan20 = %s", co)
	}
}

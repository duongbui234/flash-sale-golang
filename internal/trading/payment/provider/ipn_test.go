package provider

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Bí mật thử của scripts/probe/p-chuky.mjs.
const (
	bmVNPay   = "bi-mat-thu-vnpay-4b3"
	bmMoMo    = "bi-mat-thu-momo-4b3"
	khoaMoMo  = "khoa-truy-cap-thu"
	bmMock    = "bi-mat-thu-mock-4b3"
	corpusIPN = "testdata/ipn.jsonl"
)

func con(s string) *string { return &s }

func congThu() map[string]Cong {
	return map[string]Cong{
		"VNPAY": VNPay{BiMat: bmVNPay},
		"MOMO":  MoMo{KhoaTruyCap: con(khoaMoMo), BiMat: con(bmMoMo)},
		"MOCK":  Mock{BiMat: bmMock},
	}
}

type dongIPN struct {
	ID, Cong string
	Than     json.RawMessage
	Loi      bool
	Ra       struct {
		HopLe, ThanhCong    bool
		PaymentID, MaGD, Ma json.RawMessage
		SoTien              string
		Tho                 json.RawMessage
	}
}

func docCorpusIPN(t *testing.T) []dongIPN {
	t.Helper()
	f, err := os.Open(corpusIPN)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ds []dongIPN
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var d dongIPN
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.ID != "" {
			ds = append(ds, d)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// cungJSON so hai văn bản JSON theo giá trị (rawData vào cột jsonb).
func cungJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// Provider THẬT của Nest: chữ ký, số tiền, kết cục và rawData.
func TestDocIPN_KhopCorpusNode(t *testing.T) {
	cong, dem := congThu(), map[string]int{}
	for _, d := range docCorpusIPN(t) {
		dem[d.Cong]++
		than, err := jsbody.Parse(d.Than)
		if err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
		k, err := cong[d.Cong].DocIPN(than)
		if (err != nil) != d.Loi {
			t.Errorf("%s: lỗi = %v, Nest ném = %v", d.ID, err, d.Loi)
			continue
		}
		if d.Loi {
			continue
		}
		muonTien := d.Ra.SoTien
		if nguyen, _, _ := strings.Cut(muonTien, "."); len(nguyen) > 30 {
			muonTien = "Infinity" // jsquery.DecimalJS gộp |x| ≥ 1e30; vẫn không khớp số tiền nào
		}
		co := fmt.Sprintf("%v %v %s %s %s %s", k.HopLe, k.ThanhCong, k.PaymentID.JSON(), k.MaGD.JSON(), k.Ma.JSON(), k.SoTien)
		muon := fmt.Sprintf("%v %v %s %s %s %s", d.Ra.HopLe, d.Ra.ThanhCong, d.Ra.PaymentID, d.Ra.MaGD, d.Ra.Ma, muonTien)
		if co != muon {
			t.Errorf("%s:\n Go   %s\n Nest %s", d.ID, co, muon)
		}
		if !cungJSON(t, k.Tho, d.Ra.Tho) {
			t.Errorf("%s: tho\n Go   %s\n Nest %s", d.ID, k.Tho, d.Ra.Tho)
		}
	}
	if dem["VNPAY"] < 113 || dem["MOMO"] < 146 || dem["MOCK"] < 113 {
		t.Errorf("corpus thiếu ca: %v", dem)
	}
}

// encodeURIComponent ném URIError với surrogate lẻ: Nest ra 500, không phải
// "sai chữ ký".
func TestDocIPN_SurrogateLe(t *testing.T) {
	than, err := jsbody.Parse([]byte(`{"mock_TxnRef":"\ud800","mock_SecureHash":"` + strings.Repeat("a", 64) + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := (Mock{BiMat: bmMock}).DocIPN(than); err == nil {
		t.Errorf("muốn lỗi, nhận %+v", k)
	}
}

func TestDocIPN_ThieuCauHinh(t *testing.T) {
	than, _ := jsbody.Parse([]byte(`{}`))
	for ten, c := range map[string]Cong{
		"VNPay không bí mật": VNPay{}, "VNPay bí mật 3 ký tự": VNPay{BiMat: "abc"},
		"MoMo không khoá": MoMo{BiMat: con(bmMoMo)}, "MoMo không bí mật": MoMo{KhoaTruyCap: con(khoaMoMo)},
	} {
		if _, err := c.DocIPN(than); err == nil {
			t.Errorf("%s: muốn lỗi", ten)
		}
	}
}

func TestBiMat_KhongLot(t *testing.T) {
	for _, d := range docCorpusIPN(t) {
		than, _ := jsbody.Parse(d.Than)
		_, err := congThu()[d.Cong].DocIPN(than)
		if err == nil {
			continue
		}
		for _, bm := range []string{bmVNPay, bmMoMo, khoaMoMo, bmMock} {
			if strings.Contains(err.Error(), bm) {
				t.Fatalf("%s: lỗi chứa bí mật: %v", d.ID, err)
			}
		}
	}
	for ten, c := range congThu() {
		for _, s := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c)} {
			for _, bm := range []string{bmVNPay, bmMoMo, khoaMoMo, bmMock} {
				if strings.Contains(s, bm) {
					t.Errorf("%s: in ra bí mật: %s", ten, s)
				}
			}
		}
	}
}

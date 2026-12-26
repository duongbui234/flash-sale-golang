// Package dtocorpus đọc corpus DTO do scripts/probe/p-dto.mjs sinh (quy trình
// lát nhanh SP3, từ lát 3c) và so từng dòng với schema Go: kết quả qua/400,
// msg 400 từng byte, và giá trị instance sau transform (sanitize, @Type,
// mặc định của lớp) cho dòng "qua". Chỉ test import package này.
package dtocorpus

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Dong là một ca của corpus.
type Dong struct {
	ID      string  `json:"id"`
	Dto     string  `json:"dto"`
	Loai    string  `json:"loai"`
	DauVao  string  `json:"dauVao"`
	KetQua  string  `json:"ketQua"`
	MsgJSON *string `json:"msgJSON"`
	// TatCaJSON: JSON.stringify(message) — mảng đủ của ValidationPipe, thân
	// lỗi Nest 475ac71 ghi vào errors.
	TatCaJSON *string `json:"tatCaJSON"`
	GiaTri    *string `json:"giaTri"`
	Nem       string  `json:"nem"`
	So        int     `json:"-"`
}

// Doc đọc mọi dòng của dto trong file (dòng đầu là header `_dau`).
func Doc(t *testing.T, file, dto string) []Dong {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []Dong
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if !strings.Contains(sc.Text(), `"script":"scripts/probe/p-dto.mjs"`) {
				t.Fatalf("%s: dòng đầu không phải header p-dto.mjs: %s", file, sc.Text())
			}
			continue
		}
		var d Dong
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("%s dòng %d: %v", file, n, err)
		}
		if d.Dto == dto {
			d.So = n
			ra = append(ra, d)
		}
	}
	return ra
}

// kiemLoi so lỗi Go với dòng corpus; trả true nếu dòng là "qua" và Go qua.
func kiemLoi(t *testing.T, d Dong, err error) bool {
	t.Helper()
	switch d.KetQua {
	case "qua":
		if err != nil {
			t.Errorf("dòng %d (%s): Nest qua, Go %v", d.So, d.ID, err)
			return false
		}
		return true
	case "400":
		var um httpx.UserMessager
		if err == nil || !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) {
			t.Errorf("dòng %d (%s): Nest 400 %s, Go %v", d.So, d.ID, *d.MsgJSON, err)
			return false
		}
		var buf bytes.Buffer
		httpx.ChuoiJSONNode(&buf, um.UserMessage())
		if got := buf.String(); got != *d.MsgJSON {
			t.Errorf("dòng %d (%s): msg Go %s, Nest %s", d.So, d.ID, got, *d.MsgJSON)
		}
		KiemTatCa(t, d.So, d.ID, err, d.TatCaJSON)
	case "500": // pipe ném lỗi không phải HttpException
		if err == nil || errors.Is(err, httpx.ErrBadRequest) {
			t.Errorf("dòng %d (%s): Nest 500 (%s), Go %v", d.So, d.ID, d.Nem, err)
		}
	default:
		t.Errorf("dòng %d (%s): kết quả %q chưa hỗ trợ", d.So, d.ID, d.KetQua)
	}
	return false
}

// kiemGiaTri so map Go (đã qua json round-trip) với giaTri của Nest.
func kiemGiaTri(t *testing.T, d Dong, goMap map[string]any) {
	t.Helper()
	if d.GiaTri == nil {
		t.Fatalf("dòng %d (%s): qua mà thiếu giaTri", d.So, d.ID)
	}
	var muon, co map[string]any
	if !strings.HasPrefix(*d.GiaTri, "{") {
		// Thân vô hướng (chỉ tới được ở pipe, body-parser strict chặn trước):
		// instance là chính giá trị đó, mọi field vắng.
		muon = map[string]any{}
	} else if err := json.Unmarshal([]byte(*d.GiaTri), &muon); err != nil {
		t.Fatalf("dòng %d (%s): giaTri: %v", d.So, d.ID, err)
	}
	b, err := json.Marshal(goMap)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &co); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(muon, co) {
		t.Errorf("dòng %d (%s): giá trị Go %s, Nest %s", d.So, d.ID, b, *d.GiaTri)
	}
}

// KiemThan: DTO thân. chuyen dựng lại instance (key có mặt ⇒ giá trị sau
// transform) từ Than để so với giaTri.
func KiemThan(t *testing.T, file, dto string, sc jsquery.SchemaThan, chuyen func(jsquery.Than) map[string]any, toiThieu int) {
	t.Helper()
	ds := Doc(t, file, dto)
	if len(ds) < toiThieu {
		t.Fatalf("corpus %s chỉ có %d dòng, muốn ≥ %d", dto, len(ds), toiThieu)
	}
	for _, d := range ds {
		v := jsbody.Undefined
		if d.DauVao != "" {
			var err error
			if v, err = jsbody.Parse([]byte(d.DauVao)); err != nil {
				t.Fatalf("dòng %d (%s): %v", d.So, d.ID, err)
			}
		}
		than, err := sc.Validate(v)
		if kiemLoi(t, d, err) {
			kiemGiaTri(t, d, chuyen(than))
		}
	}
}

// KiemQuery: DTO query (chuỗi query nguyên văn). chuyen dựng instance kể cả
// mặc định của lớp.
func KiemQuery(t *testing.T, file, dto string, sc jsquery.Schema, chuyen func(jsquery.Values) map[string]any, toiThieu int) {
	t.Helper()
	ds := Doc(t, file, dto)
	if len(ds) < toiThieu {
		t.Fatalf("corpus %s chỉ có %d dòng, muốn ≥ %d", dto, len(ds), toiThieu)
	}
	for _, d := range ds {
		vals, err := sc.Validate(jsquery.Parse(d.DauVao))
		if kiemLoi(t, d, err) {
			kiemGiaTri(t, d, chuyen(vals))
		}
	}
}

// GiaTri: giá trị jsbody vô hướng ⇒ any cho map so sánh.
func GiaTri(v jsbody.Value) any {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return nil
	case jsbody.KieuChuoi:
		return v.ChuoiUTF8()
	case jsbody.KieuSo:
		return v.So()
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuMang, jsbody.KieuObject:
		// Mảng/object (lát 3g: images, rating sau @Type): qua JSON.stringify
		// rồi giải lại như phía Nest (giaTri).
		var x any
		if err := json.Unmarshal(v.JSON(), &x); err != nil {
			panic("dtocorpus: " + err.Error())
		}
		return x
	}
	panic("dtocorpus: kiểu chưa hỗ trợ")
}

// KiemTatCa so mảng errors của lỗi Go (httpx.DanhSachLoier, mỗi phần tử ghi
// như JSON.stringify) với tatCaJSON của corpus.
func KiemTatCa(t *testing.T, so int, id string, err error, tatCaJSON *string) {
	t.Helper()
	if tatCaJSON == nil {
		t.Errorf("dòng %d (%s): corpus thiếu tatCaJSON — sinh lại bằng probe", so, id)
		return
	}
	var ds httpx.DanhSachLoier
	if !errors.As(err, &ds) {
		t.Errorf("dòng %d (%s): lỗi Go không mang errors, Nest %s", so, id, *tatCaJSON)
		return
	}
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, m := range ds.DanhSachLoi() {
		if i > 0 {
			buf.WriteByte(',')
		}
		httpx.ChuoiJSONNode(&buf, m)
	}
	buf.WriteByte(']')
	if got := buf.String(); got != *tatCaJSON {
		t.Errorf("dòng %d (%s): errors Go %s, Nest %s", so, id, got, *tatCaJSON)
	}
}

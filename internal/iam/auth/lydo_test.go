package auth

// Test của lydo.go (spec SP2 §13.1 M7, §13.4.1; §13.7 điểm 2, 5; hợp đồng 2c §2 Task 6) — -short, không hạ
// tầng. Oracle là hai file Task 2 sinh từ app Nest offline thật (scripts/probe/p-anonymize-ly-do.mjs):
// ly-do-node.jsonl (corpus reason) và do-sau-ly-do-node.jsonl (ngưỡng độ sâu). Hai bảng bangTaggedLyDo,
// bangProtoUint8ArrayJS lấy kỳ vọng từ Ro/Z/K THẬT của @prisma/client 7.8.0 (runtime/client.js của repo Nest,
// Node v24.15.0) chạy lúc soạn plan.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	fileCorpusLyDo = "testdata/ly-do-node.jsonl"
	fileDoSauLyDo  = "testdata/do-sau-ly-do-node.jsonl"
	dauCorpusLyDo  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-anonymize-ly-do.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
	// bsULyDo là gạch chéo ngược + u: văn bản JSON cần escape unicode dựng bằng ghép chuỗi (hợp đồng 2c §0).
	bsULyDo = "\\" + "u"
	// thayTheLyDo là U+FFFD (ký tự thay thế) dạng UTF-8.
	thayTheLyDo = "\xef\xbf\xbd"
)

// dongCorpusLyDo: một ca của ly-do-node.jsonl. Status nil khi treo; NewValue (text tham số new_value Prisma
// gửi PG) có mặt khi Prisma tuần tự xong (201, pg22P05, pg22P02, logNem); ID036: probe quan sát được lời gọi
// yp giải DateTime/Decimal hay BigInt/Bytes/Json có value không phải chuỗi.
type dongCorpusLyDo struct {
	ID       string  `json:"id"`
	ThanB64  string  `json:"thanB64"`
	DongHo   int64   `json:"dongHo"`
	Status   *int    `json:"status"`
	NewValue *string `json:"newValue"`
	Loi      string  `json:"loi"`
	Scrub    bool    `json:"scrub"`
	Audit    int     `json:"audit"`
	ID036    bool    `json:"id036"`

	dong int
}

// docCorpusLyDo đọc ly-do-node.jsonl (kiểm dòng _dau, id không trùng, dạng dòng nhất quán).
func docCorpusLyDo(t *testing.T) []dongCorpusLyDo {
	t.Helper()
	raw, err := os.ReadFile(fileCorpusLyDo)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	var ra []dongCorpusLyDo
	daCo := map[string]bool{}
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if sc.Text() != dauCorpusLyDo {
				t.Fatalf("%s: dòng đầu = %s, muốn %s", fileCorpusLyDo, sc.Text(), dauCorpusLyDo)
			}
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var d dongCorpusLyDo
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s:%d: %v", fileCorpusLyDo, n, err)
		}
		if d.ID == "" || daCo[d.ID] {
			t.Fatalf("%s:%d: id rỗng hay trùng: %q", fileCorpusLyDo, n, d.ID)
		}
		daCo[d.ID] = true
		coNV := d.NewValue != nil
		switch {
		case d.Loi == "" && (d.Status == nil || *d.Status != 201 || !coNV),
			(d.Loi == "nem" || d.Loi == "quaSau") && (d.Status == nil || *d.Status != 500 || coNV),
			(d.Loi == "pg22P05" || d.Loi == "pg22P02" || d.Loi == "logNem") && (d.Status == nil || *d.Status != 500 || !coNV),
			d.Loi == "treo" && (d.Status != nil || coNV || !d.ID036):
			t.Fatalf("%s:%d (%s): dạng dòng lạ (status %v, loi %q, newValue %v, id036 %v)", fileCorpusLyDo, n, d.ID, d.Status, d.Loi, coNV, d.ID036)
		}
		// Mọi ca của corpus tới UPDATE (nạn nhân có thật, chưa anonymize): scrub luôn true; một dòng audit đúng
		// khi INSERT audit thành công (201, logNem — log ném SAU COMMIT), 0 dòng khi Prisma ném, PG từ chối jsonb
		// hay ca treo (hành vi Nest đo ở addendum, spec §13.7 điểm 5, ID-024).
		muonAudit := 0
		if d.Loi == "" || d.Loi == "logNem" {
			muonAudit = 1
		}
		if !d.Scrub || d.Audit != muonAudit {
			t.Fatalf("%s:%d (%s, loi %q): scrub %v, audit %d; muốn scrub true, audit %d", fileCorpusLyDo, n, d.ID, d.Loi, d.Scrub, d.Audit, muonAudit)
		}
		switch d.Loi {
		case "", "nem", "quaSau", "pg22P05", "pg22P02", "logNem", "treo":
		default:
			t.Fatalf("%s:%d (%s): loi lạ %q", fileCorpusLyDo, n, d.ID, d.Loi)
		}
		d.dong = n
		ra = append(ra, d)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ra) == 0 {
		t.Fatalf("%s: không có ca nào", fileCorpusLyDo)
	}
	return ra
}

// lyDoTuThanJS là dto.reason của Nest: thân là object ⇒ giá trị key "reason" (vắng ⇒ Undefined); mảng hay
// nguyên thuỷ ⇒ Undefined (spec §13.2 bước 2).
func lyDoTuThanJS(t *testing.T, than []byte) jsbody.Value {
	t.Helper()
	v, err := jsbody.Parse(than)
	if err != nil {
		t.Fatalf("thân không phải JSON: %v", err)
	}
	if v.Kieu() != jsbody.KieuObject {
		return jsbody.Undefined
	}
	r, _ := v.Lay("reason")
	return r
}

func layLyDoCuaCa(t *testing.T, d dongCorpusLyDo) jsbody.Value {
	t.Helper()
	than, err := base64.StdEncoding.DecodeString(d.ThanB64)
	if err != nil {
		t.Fatalf("%s: thanB64: %v", d.ID, err)
	}
	return lyDoTuThanJS(t, than)
}

func lucCaLyDo(d dongCorpusLyDo) time.Time { return time.UnixMilli(d.DongHo).UTC() }

// newValueTuLyDo là jsonLyDo(reason) rồi newValueAnDanh(byte đó, luc) — đúng đường của service.AnDanh (A-1).
func newValueTuLyDo(reason jsbody.Value, luc time.Time) ([]byte, error) {
	b, err := jsonLyDo(reason)
	if err != nil {
		return nil, err
	}
	return newValueAnDanh(b, luc), nil
}

// newValueSachS7 tính newValue của ca s7-chuoi-90kb-ba-byte ĐỘC LẬP với lydo.go: thân giải bằng
// encoding/json (không qua jsbody, Ro/Z/K), reason là chuỗi 30 000 ký tự 3 byte không cần escape, nên
// JSON.stringify in nguyên văn giữa hai dấu nháy; anonymizedAt là toISOString của dongHo. Bản này khoá việc
// probe giải stdout của tiến trình con bằng StringDecoder (đợt sửa cuối 2c, T2-I1): bản giải từng mảnh
// riêng lẻ cắt ký tự nhiều byte ở ranh giới mảnh 64 KiB thành U+FFFD.
func newValueSachS7(t *testing.T, d dongCorpusLyDo) string {
	t.Helper()
	than, err := base64.StdEncoding.DecodeString(d.ThanB64)
	if err != nil {
		t.Fatalf("%s: thanB64: %v", d.ID, err)
	}
	var v struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(than, &v); err != nil {
		t.Fatalf("%s: thân: %v", d.ID, err)
	}
	if v.Reason != strings.Repeat("ế", 30000) {
		t.Fatalf("%s: reason không phải 30 000 ký tự ế (dài %d byte)", d.ID, len(v.Reason))
	}
	return `{"reason":"` + v.Reason + `","anonymizedAt":"` + lucCaLyDo(d).Format("2006-01-02T15:04:05.000Z") + `"}`
}

// TestJsonLyDo_KhopCorpusNode: mọi ca của ly-do-node.jsonl (Review Focus 2c dòng 1). reason =
// jsbody.Parse(thanB64) rồi Lay("reason") khi thân là object; newValueTuLyDo(reason, dongHo):
//   - id036 (kể cả treo, kể cả Nest ném sau đó) ⇒ errLyDoID036 (§13.7 điểm 5);
//   - nem ⇒ errLyDoNem; quaSau ⇒ errLyDoQuaSau (ID-024, ID-034);
//   - 201, pg22P05, pg22P02, logNem ⇒ không lỗi, trùng từng byte newValue (PG từ chối NUL/surrogate lẻ và
//     dòng log ném là việc sau jsonLyDo).
func TestJsonLyDo_KhopCorpusNode(t *testing.T) {
	ds := docCorpusLyDo(t)
	dem := map[string]int{}
	for _, d := range ds {
		reason := layLyDoCuaCa(t, d)
		nv, err := newValueTuLyDo(reason, lucCaLyDo(d))
		switch {
		case d.ID036:
			dem["id036"]++
			if !errors.Is(err, errLyDoID036) || nv != nil {
				t.Errorf("dòng %d (%s, id036, loi %q): = %q, %v; muốn errLyDoID036", d.dong, d.ID, d.Loi, nv, err)
			}
		case d.Loi == "nem":
			dem["nem"]++
			if !errors.Is(err, errLyDoNem) || nv != nil {
				t.Errorf("dòng %d (%s, nem): = %q, %v; muốn errLyDoNem", d.dong, d.ID, nv, err)
			}
		case d.Loi == "quaSau":
			dem["quaSau"]++
			if !errors.Is(err, errLyDoQuaSau) || nv != nil {
				t.Errorf("dòng %d (%s, quaSau): = %q, %v; muốn errLyDoQuaSau", d.dong, d.ID, nv, err)
			}
		default:
			dem["newValue"]++
			if d.Loi != "" {
				dem[d.Loi]++
			}
			switch {
			case err != nil:
				t.Errorf("dòng %d (%s, loi %q): lỗi %v; muốn newValue %.200s", d.dong, d.ID, d.Loi, err, *d.NewValue)
			case string(nv) != *d.NewValue:
				t.Errorf("dòng %d (%s, loi %q):\n  go   %.300s\n  nest %.300s", d.dong, d.ID, d.Loi, nv, *d.NewValue)
			}
			// U+FFFD trong newValue chỉ hợp lệ khi thân đã mang nó (UTF-8 hỏng như a20: body-parser thay
			// byte hỏng bằng U+FFFD); có thêm ⇒ dòng hỏng ở đường truyền con → cha của probe.
			if than, _ := base64.StdEncoding.DecodeString(d.ThanB64); utf8.Valid(than) &&
				strings.Count(*d.NewValue, thayTheLyDo) > strings.Count(string(than), thayTheLyDo) {
				t.Errorf("dòng %d (%s): newValue có U+FFFD mà thân UTF-8 hợp lệ không có", d.dong, d.ID)
			}
			if d.ID == "s7-chuoi-90kb-ba-byte" {
				dem["s7"]++
				if sach := newValueSachS7(t, d); *d.NewValue != sach {
					t.Errorf("dòng %d (%s): newValue của corpus (%d byte, %d U+FFFD) khác bản sạch tính độc lập từ thanB64 (%d byte)",
						d.dong, d.ID, len(*d.NewValue), strings.Count(*d.NewValue, thayTheLyDo), len(sach))
				}
			}
		}
		if reason.Kieu() != jsbody.KieuUndefined {
			b, e := jsonLyDo(reason)
			if !errors.Is(e, err) || err == nil && !bytes.Contains(nv, b) {
				t.Errorf("dòng %d (%s): jsonLyDo = %.100q, %v lệch newValueAnDanh (%v)", d.dong, d.ID, b, e, err)
			}
		}
	}
	for _, k := range []string{"newValue", "id036", "nem", "quaSau", "pg22P05", "pg22P02", "logNem"} {
		if dem[k] == 0 {
			t.Errorf("corpus không có ca %s", k)
		}
	}
	if dem["s7"] != 1 {
		t.Errorf("corpus có %d dòng s7-chuoi-90kb-ba-byte, muốn 1", dem["s7"])
	}
	t.Logf("%d ca: %v", len(ds), dem)
}

// dongDoSauLyDo: một dòng của do-sau-ly-do-node.jsonl (bốn loại: diem, nguong, khongDuyet, tomTat).
type dongDoSauLyDo struct {
	Loai         string `json:"loai"`
	Hinh         string `json:"hinh"`
	DoSau        int    `json:"doSau"`
	Lan          int    `json:"lan"`
	Status       int    `json:"status"`
	Loi          string `json:"loi"`
	KhongTatDinh *bool  `json:"khongTatDinh"`
	Nguong       int    `json:"nguong"`
	Ca           string `json:"ca"`
	Ta           int    `json:"Ta"`
	KiemTa1      *struct {
		Lan      int  `json:"lan"`
		TatCa201 bool `json:"tatCa201"`
	} `json:"kiemTa1"`
	KiemLa *struct {
		Lan      int  `json:"lan"`
		TatCa201 bool `json:"tatCa201"`
	} `json:"kiemLa"`
	Kiem5000        bool `json:"kiem5000"`
	Kiem12000Proto  bool `json:"kiem12000Proto"`
	KhongDuyet40000 bool `json:"khongDuyet40000"`

	dong int
}

func docDoSauLyDo(t *testing.T) []dongDoSauLyDo {
	t.Helper()
	raw, err := os.ReadFile(fileDoSauLyDo)
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if dong[0] != dauCorpusLyDo {
		t.Fatalf("%s: dòng đầu = %s, muốn %s", fileDoSauLyDo, dong[0], dauCorpusLyDo)
	}
	var ra []dongDoSauLyDo
	for i, s := range dong[1:] {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.DisallowUnknownFields()
		var d dongDoSauLyDo
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s:%d: %v", fileDoSauLyDo, i+2, err)
		}
		d.dong = i + 2
		ra = append(ra, d)
	}
	return ra
}

// hinhGocLyDo là chín hình độ sâu (hợp đồng 2c §2 Task 2(c); lyDoHinh của p-anonymize-ly-do.mjs): d = số mảng
// hay object theo định nghĩa M7, reason ở tầng 1; phần trong cùng là mảng rỗng, trừ object (lá 1) và xen d
// chẵn (lá 1). hinhDoSauLyDo thêm chín biến thể "-la" (đợt sửa cuối 2c, T6-I1): cùng d container, phần trong
// cùng có thêm lá số 0 ở tầng d + 1.
var (
	hinhGocLyDo   = []string{"mang", "object", "xen", "type", "raw", "proto", "giu", "enum", "json"}
	hinhDoSauLyDo = append(slices.Clone(hinhGocLyDo), "mang-la", "object-la", "xen-la", "type-la", "raw-la", "proto-la",
		"giu-la", "enum-la", "json-la")
)

func mangSauLyDo(d int) string { return strings.Repeat("[", d) + strings.Repeat("]", d) }

// thanDoSauLyDo dựng thân {"reason":R} của hình hinh ở độ sâu d, đúng bộ dựng lyDoHinh của probe.
func thanDoSauLyDo(t *testing.T, hinh string, d int) []byte {
	t.Helper()
	goc, la := strings.CutSuffix(hinh, "-la")
	m, giuaObj, giuaXen := mangSauLyDo, "1", "[]"
	if la {
		m = func(n int) string { return strings.Repeat("[", n) + "0" + strings.Repeat("]", n) }
		giuaObj, giuaXen = "0", "[0]"
	}
	var r string
	switch goc {
	case "mang":
		r = m(d)
	case "object":
		r = strings.Repeat(`{"a":`, d) + giuaObj + strings.Repeat("}", d)
	case "xen":
		k, giua := d/2, giuaObj
		if d%2 == 1 {
			giua = giuaXen
		}
		r = strings.Repeat(`[{"a":`, k) + giua + strings.Repeat("}]", k)
	case "type":
		r = `{"$type":"x","a":` + m(d-1) + `}`
	case "raw":
		r = `{"__prismaRawParameters__":true,"values":` + m(d) + `}`
	case "proto":
		r = `{"__proto__":` + m(d-1) + `}`
	case "giu":
		r = `{"constructor":5,"a":` + m(d-1) + `}`
	case "enum":
		r = `{"__prismaRawParameters__":true,"values":{"$type":"Enum","value":` + m(d) + `}}`
	case "json":
		r = `{"__prismaRawParameters__":true,"values":{"$type":"Json","value":"` + m(d) + `"}}`
	default:
		t.Fatalf("hình lạ %q", hinh)
	}
	return []byte(`{"reason":` + r + `}`)
}

func tranDoSauLyDo(hinh string) int {
	if hinh == "proto" || hinh == "proto-la" {
		return 12000
	}
	return 5000
}

// nguongGoLyDo: độ sâu d nhỏ nhất (container) mà jsonLyDo của hình hinh lỗi errLyDoQuaSau (tìm nhị phân trên
// [2, trần]); kiểm d − 1 không lỗi và d lỗi quaSau.
func nguongGoLyDo(t *testing.T, hinh string) int {
	t.Helper()
	loi := func(d int) error {
		_, err := jsonLyDo(lyDoTuThanJS(t, thanDoSauLyDo(t, hinh, d)))
		return err
	}
	lo, hi := 2, tranDoSauLyDo(hinh)
	for lo < hi {
		if giua := (lo + hi) / 2; loi(giua) != nil {
			hi = giua
		} else {
			lo = giua + 1
		}
	}
	if e1, e := loi(hi-1), loi(hi); e1 != nil || !errors.Is(e, errLyDoQuaSau) {
		t.Fatalf("%s: ngưỡng Go %d không chặt (d−1: %v, d: %v)", hinh, hi, e1, e)
	}
	return hi
}

// TestJsonLyDo_DoSau_KhopCorpusNode: nguongSauLyDo = Ta của dòng tomTat (= 2272, §13.7 điểm 2, chín hình gốc);
// mọi kiểm của tomTat đạt (T_a−1 ×5 mọi hình gốc 201; ngưỡng−1 ×8 mọi hình "-la" 201; 5000/12 000 ⇒ 500; bốn
// cây không duyệt 40 000 tầng ⇒ 201). Với MỌI hình (chín gốc + chín "-la"): ngưỡng Go ≤ ngưỡng lạnh Nest (Go chỉ
// 500 sớm hơn, trước UPDATE — không bao giờ Nest 500/Go 201); mang và mang-la: Go = Nest. Mọi điểm đo: d <
// ngưỡng Go ⇒ Go không lỗi và Nest 201; ≥ ngưỡng Go ⇒ errLyDoQuaSau; d ≥ trần ⇒ Nest 500 quaSau. T2-m1: mang ở
// T_a ra 500 quaSau đủ 5/5, mang-la ở ngưỡng đủ 8/8. Bốn cây Prisma không duyệt ở 40 000 tầng (x05, x06, x07,
// x09, thân lấy từ ly-do-node.jsonl) ⇒ không lỗi.
func TestJsonLyDo_DoSau_KhopCorpusNode(t *testing.T) {
	ds := docDoSauLyDo(t)
	var tomTat *dongDoSauLyDo
	for i := range ds {
		if ds[i].Loai == "tomTat" {
			tomTat = &ds[i]
		}
	}
	if tomTat == nil {
		t.Fatalf("%s: không có dòng tomTat", fileDoSauLyDo)
	}
	if tomTat.Ta != nguongSauLyDo {
		t.Fatalf("nguongSauLyDo = %d, Ta của tomTat = %d", nguongSauLyDo, tomTat.Ta)
	}
	if nguongSauLyDo != 2272 {
		t.Fatalf("nguongSauLyDo = %d, chủ dự án chốt T_a = 2272 (§13.7 điểm 2)", nguongSauLyDo)
	}
	if tomTat.KiemTa1 == nil || tomTat.KiemTa1.Lan != 5 || !tomTat.KiemTa1.TatCa201 || tomTat.KiemLa == nil ||
		tomTat.KiemLa.Lan != 8 || !tomTat.KiemLa.TatCa201 || !tomTat.Kiem5000 || !tomTat.Kiem12000Proto || !tomTat.KhongDuyet40000 {
		t.Fatalf("tomTat chưa đạt mọi kiểm: %+v", *tomTat)
	}
	Ta := tomTat.Ta
	theoCa := map[string]dongCorpusLyDo{}
	for _, d := range docCorpusLyDo(t) {
		theoCa[d.ID] = d
	}
	nguong, khongDuyet := map[string]int{}, 0
	for _, d := range ds {
		if d.Loai == "nguong" {
			if _, co := nguong[d.Hinh]; co || !slices.Contains(hinhDoSauLyDo, d.Hinh) {
				t.Fatalf("dòng %d: nguong lạ hay trùng %+v", d.dong, d)
			}
			nguong[d.Hinh] = d.Nguong
		}
	}
	nguongGo := map[string]int{}
	for _, h := range hinhDoSauLyDo {
		n, ok := nguong[h]
		if !ok {
			t.Fatalf("hình %s: thiếu dòng nguong", h)
		}
		nguongGo[h] = nguongGoLyDo(t, h)
		if nguongGo[h] > n {
			t.Errorf("hình %s: ngưỡng Go %d > ngưỡng lạnh Nest %d — Nest 500, Go 201 ở [%d, %d)", h, nguongGo[h], n, n, nguongGo[h])
		}
		if (h == "mang" || h == "mang-la") && nguongGo[h] != n {
			t.Errorf("hình %s: ngưỡng Go %d, Nest %d; muốn bằng nhau", h, nguongGo[h], n)
		}
	}
	type demDiem struct{ duoi, tai, tai500, tren int }
	dem := map[string]*demDiem{}
	for _, h := range hinhDoSauLyDo {
		dem[h] = &demDiem{}
	}
	for _, d := range ds {
		switch d.Loai {
		case "diem":
			sd, ok := dem[d.Hinh]
			if !ok || d.KhongTatDinh == nil {
				t.Fatalf("dòng %d: điểm lạ %+v", d.dong, d)
			}
			tran := tranDoSauLyDo(d.Hinh)
			if *d.KhongTatDinh != (Ta <= d.DoSau && d.DoSau < tran) {
				t.Errorf("dòng %d (%s %d): khongTatDinh = %v lệch dải [T_a, %d)", d.dong, d.Hinh, d.DoSau, *d.KhongTatDinh, tran)
			}
			_, err := jsonLyDo(lyDoTuThanJS(t, thanDoSauLyDo(t, d.Hinh, d.DoSau)))
			if d.DoSau < nguongGo[d.Hinh] {
				if err != nil {
					t.Errorf("dòng %d (%s %d < ngưỡng Go %d): lỗi %v, muốn không lỗi", d.dong, d.Hinh, d.DoSau, nguongGo[d.Hinh], err)
				}
				if d.Status != 201 {
					t.Errorf("dòng %d (%s %d < ngưỡng Go %d): Nest lạnh %d mà Go 201", d.dong, d.Hinh, d.DoSau, nguongGo[d.Hinh], d.Status)
				}
			} else if !errors.Is(err, errLyDoQuaSau) {
				t.Errorf("dòng %d (%s %d ≥ ngưỡng Go %d): lỗi %v, muốn errLyDoQuaSau", d.dong, d.Hinh, d.DoSau, nguongGo[d.Hinh], err)
			}
			if d.DoSau < nguong[d.Hinh] && d.Status != 201 {
				t.Errorf("dòng %d (%s %d < ngưỡng Nest %d): Nest lạnh %d", d.dong, d.Hinh, d.DoSau, nguong[d.Hinh], d.Status)
			}
			if d.DoSau >= tran && (d.Status != 500 || d.Loi != "quaSau") {
				t.Errorf("dòng %d (%s %d): Nest lạnh %d %q, muốn 500 quaSau", d.dong, d.Hinh, d.DoSau, d.Status, d.Loi)
			}
			// Điểm chặt: hình gốc quanh T_a, hình "-la" quanh ngưỡng riêng.
			bien := Ta
			if !slices.Contains(hinhGocLyDo, d.Hinh) {
				bien = nguong[d.Hinh]
			}
			switch {
			case d.DoSau == bien-1:
				sd.duoi++
			case d.DoSau == bien:
				sd.tai++
				if d.Status == 500 && d.Loi == "quaSau" {
					sd.tai500++
				}
			case d.DoSau >= tran:
				sd.tren++
			}
		case "nguong", "tomTat":
		case "khongDuyet":
			khongDuyet++
			c, ok := theoCa[d.Ca]
			if !ok || d.DoSau != 40000 || d.Status != 201 {
				t.Fatalf("dòng %d: khongDuyet lạ %+v (có trong ly-do-node.jsonl: %v)", d.dong, d, ok)
			}
			if b, err := jsonLyDo(layLyDoCuaCa(t, c)); err != nil {
				t.Errorf("dòng %d (%s, 40 000 tầng Prisma không duyệt): lỗi %v, muốn không lỗi", d.dong, d.Ca, err)
			} else if c.NewValue == nil || !strings.Contains(*c.NewValue, `"reason":`+string(b)+`,`) {
				t.Errorf("dòng %d (%s): jsonLyDo = %.200s, newValue Nest %.200v", d.dong, d.Ca, b, c.NewValue)
			}
		default:
			t.Fatalf("dòng %d: loai lạ %q", d.dong, d.Loai)
		}
	}
	for _, h := range hinhDoSauLyDo {
		sd, muon := dem[h], 5
		if !slices.Contains(hinhGocLyDo, h) {
			muon = 8
		}
		if sd.duoi < muon || sd.tai < muon || sd.tren < 3 {
			t.Errorf("hình %s: corpus có %d điểm ở biên−1, %d ở biên, %d ở ≥ %d; muốn ≥ %d, %d, 3", h, sd.duoi, sd.tai, sd.tren,
				tranDoSauLyDo(h), muon, muon)
		}
		if (h == "mang" || h == "mang-la") && sd.tai500 != sd.tai {
			t.Errorf("hình %s: %d/%d điểm ở biên ra 500 quaSau; muốn tất cả (biên chặt)", h, sd.tai500, sd.tai)
		}
	}
	if khongDuyet != 4 {
		t.Errorf("khongDuyet: %d dòng, muốn 4 (x05, x06, x07, x09)", khongDuyet)
	}
	var bang []string
	for _, h := range hinhDoSauLyDo {
		bang = append(bang, fmt.Sprintf("%s Nest %d / Go %d", h, nguong[h], nguongGo[h]))
	}
	t.Logf("T_a = %d; ngưỡng lạnh (container): %s", Ta, strings.Join(bang, "; "))
}

// TestJsonLyDo_DoSauTheoLuotJS khoá định nghĩa độ sâu M7 ở những chỗ chín hình không phân biệt: K đếm bọc Raw
// chưa mở là một tầng riêng (object giữ nguyên chứa object $type truthy); kết quả tagged nằm cùng tầng với
// object tagged; Z đếm cả giá trị __proto__ của object trong cây values thô (gp gán nó) dù K không in; Ro đếm
// mảng và object thường dưới __proto__ (chỉ Ro đi vào, Z và K không thấy prototype).
func TestJsonLyDo_DoSauTheoLuotJS(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		lyDo   func(n int) string
		nToiDa int // n lớn nhất còn qua; n + 1 ⇒ errLyDoQuaSau
	}{
		{"boc-raw-chua-mo-them-tang", func(n int) string { return `{"constructor":5,"a":{"$type":"x","b":` + mangSauLyDo(n) + `}}` }, nguongSauLyDo - 4},
		{"tagged-cung-tang", func(n int) string {
			return `{"__prismaRawParameters__":true,"values":[{"$type":"Enum","value":` + mangSauLyDo(n) + `}]}`
		}, nguongSauLyDo - 2},
		{"z-dem-proto-trong-values", func(n int) string {
			return `{"__prismaRawParameters__":true,"values":{"__proto__":` + mangSauLyDo(n) + `}}`
		}, nguongSauLyDo - 2},
		{"ro-dem-proto", func(n int) string { return `{"__proto__":` + mangSauLyDo(n) + `}` }, nguongSauLyDo - 2},
		{"ro-dem-object-duoi-proto", func(n int) string {
			return `{"__proto__":` + strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n) + `}`
		}, nguongSauLyDo - 2},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			for _, n := range []int{tc.nToiDa, tc.nToiDa + 1} {
				_, err := jsonLyDo(lyDoTuThanJS(t, []byte(`{"reason":`+tc.lyDo(n)+`}`)))
				if n == tc.nToiDa && err != nil || n > tc.nToiDa && !errors.Is(err, errLyDoQuaSau) {
					t.Errorf("n = %d: lỗi %v", n, err)
				}
			}
		})
	}
}

// TestJsonLyDo_LaTinhMotTangTrongK (đợt sửa cuối 2c, T6-I1, ruling (b)): K (JSON.stringify với replacer của
// Prisma) gọi replacer cho MỌI giá trị nó thăm, kể cả lá nguyên thuỷ, BigInt và thuộc tính undefined sắp bị bỏ
// ⇒ giá trị đó chiếm tầng của nó: lá ở tầng ≥ nguongSauLyDo ⇒ errLyDoQuaSau trước UPDATE (Nest lạnh 500 ở
// T_a − 1 mảng có lá số; do-sau-ly-do-node.jsonl hình mang-la). Lá Uint8Array (tag Bytes giải trong values)
// chiếm tangLaByteLyDo = 128 tầng (lượt sửa Bytes: replacer đổi sang base64 tốn Δ 96–97 tầng khi lạnh, Prisma
// 7.8.0 thuần): Bytes ở tầng t ⇒ lỗi khi t + 127 ≥ T_a; tag Bytes không được giải (trong cây Raw) chỉ là object
// thường. Ro và Z không tính lá (lá dưới __proto__ chỉ Ro thấy ⇒ không thêm tầng). nToiDa là n lớn nhất còn
// qua; n + 1 ⇒ errLyDoQuaSau.
func TestJsonLyDo_LaTinhMotTangTrongK(t *testing.T) {
	// Số đo của re-review F1 (Δ lạnh 96–97) phải nằm dưới hằng bảo thủ.
	if tangLaByteLyDo < 97 {
		t.Fatalf("tangLaByteLyDo = %d < 97 tầng đo được khi lạnh: Nest 500, Go 201 ở dải sát trần", tangLaByteLyDo)
	}
	mangLa := func(n int, la string) string { return strings.Repeat("[", n) + la + strings.Repeat("]", n) }
	kc := func(v string) string { return `{"__prismaRawParameters__":true,"values":` + v + `}` }
	const tagByte = `{"$type":"Bytes","value":"AAE="}`
	// Bytes ở tầng n + 1 ⇒ tổng n + tangLaByteLyDo; tổng = T_a ⇒ quaSau, T_a − 1 ⇒ qua.
	nByte := nguongSauLyDo - tangLaByteLyDo - 1
	for _, tc := range []struct {
		ten    string
		lyDo   func(n int) string
		nToiDa int
	}{
		{"mang-la-so", func(n int) string { return mangLa(n, "0") }, nguongSauLyDo - 2},
		{"mang-la-chuoi", func(n int) string { return mangLa(n, `"s"`) }, nguongSauLyDo - 2},
		{"mang-la-null", func(n int) string { return mangLa(n, "null") }, nguongSauLyDo - 2},
		{"mang-la-true", func(n int) string { return mangLa(n, "true") }, nguongSauLyDo - 2},
		{"mang-rong-doi-chung", func(n int) string { return mangLa(n, "") }, nguongSauLyDo - 1},
		{"object-la-so", func(n int) string { return strings.Repeat(`{"a":`, n) + "0" + strings.Repeat("}", n) }, nguongSauLyDo - 2},
		{"bigint-trong-values", func(n int) string { return kc(mangLa(n, `{"$type":"BigInt","value":"5"}`)) }, nguongSauLyDo - 2},
		{"bytes-trong-values", func(n int) string { return kc(mangLa(n, tagByte)) }, nByte},
		{"bytes-trong-object-values", func(n int) string {
			return kc(strings.Repeat(`{"a":`, n) + tagByte + strings.Repeat("}", n))
		}, nByte},
		{"bytes-thuoc-tinh-canh-so", func(n int) string { return kc(mangLa(n, `{"x":1,"b":`+tagByte+`}`)) }, nByte - 1},
		{"bytes-trong-cay-raw-khong-giai", func(n int) string {
			return `{"constructor":5,"a":{"$type":"x","b":` + mangLa(n, tagByte) + `}}`
		}, nguongSauLyDo - 6},
		{"json-la", func(n int) string { return kc(`{"$type":"Json","value":"` + mangLa(n, "0") + `"}`) }, nguongSauLyDo - 2},
		{"undefined-phan-tu-mang", func(n int) string { return mangLa(n, `{"__prismaRawParameters__":true}`) }, nguongSauLyDo - 2},
		{"undefined-thuoc-tinh-bi-bo", func(n int) string { return mangLa(n, `{"x":{"__prismaRawParameters__":true}}`) }, nguongSauLyDo - 3},
		{"la-trong-boc-raw-chua-mo", func(n int) string { return `{"constructor":5,"a":{"$type":"x","b":` + mangLa(n, "0") + `}}` }, nguongSauLyDo - 5},
		{"la-duoi-proto-chi-ro-thay", func(n int) string { return `{"__proto__":` + mangLa(n, "0") + `}` }, nguongSauLyDo - 2},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			for _, n := range []int{tc.nToiDa, tc.nToiDa + 1} {
				_, err := jsonLyDo(lyDoTuThanJS(t, []byte(`{"reason":`+tc.lyDo(n)+`}`)))
				if n == tc.nToiDa && err != nil || n > tc.nToiDa && !errors.Is(err, errLyDoQuaSau) {
					t.Errorf("n = %d: lỗi %v", n, err)
				}
			}
		})
	}
}

// TestChuoiJSNem_KhopCorpusNode: `${reason}` ở dòng log :76 — ca logNem của corpus (Nest 500 sau khi đã scrub,
// audit, huỷ phiên; NB-054) ⇒ true; mọi ca 201 (kể cả i02 valueOf lẻ, i06 mảng có null) ⇒ false. Ca 500 khác
// không tới dòng log nên không cho thông tin.
func TestChuoiJSNem_KhopCorpusNode(t *testing.T) {
	soNem, co := 0, map[string]bool{}
	for _, d := range docCorpusLyDo(t) {
		co[d.ID] = true
		reason := layLyDoCuaCa(t, d)
		switch {
		case d.Loi == "logNem":
			soNem++
			if !chuoiJSNem(reason) {
				t.Errorf("dòng %d (%s, logNem): chuoiJSNem = false", d.dong, d.ID)
			}
		case d.Status != nil && *d.Status == 201:
			if chuoiJSNem(reason) {
				t.Errorf("dòng %d (%s, 201): chuoiJSNem = true", d.dong, d.ID)
			}
		}
	}
	for _, id := range []string{"i01-tostring-so", "i03-mang-tostring", "i04-tostring-valueof", "i05-mang-long-tostring", "z14-type-tostring", "i02-valueof-so", "i06-mang-null"} {
		if !co[id] {
			t.Errorf("corpus thiếu ca %s", id)
		}
	}
	if soNem < 5 {
		t.Errorf("corpus chỉ có %d ca logNem", soNem)
	}
	for _, tc := range []struct {
		lyDo string
		nem  bool
	}{
		{`{"a":{"toString":1}}`, false},
		{`{"__proto__":{"toString":1}}`, false},
		{`[1,[2,[{"valueOf":1},{"toString":null}]]]`, true},
		{`[1,{"a":{"toString":1}}]`, false},
		{`"toString"`, false},
		{`null`, false},
	} {
		if g := chuoiJSNem(lyDoTuThanJS(t, []byte(`{"reason":`+tc.lyDo+`}`))); g != tc.nem {
			t.Errorf("chuoiJSNem(%s) = %v, muốn %v", tc.lyDo, g, tc.nem)
		}
	}
	if chuoiJSNem(jsbody.Undefined) {
		t.Error("chuoiJSNem(Undefined) = true")
	}
}

// TestNewValueAnDanh_VangNullGiaTri: reason vắng (a10 key lạ, a03 object rỗng, a09 mảng) hay Ro ra undefined
// (z17 kc không có values) ⇒ bỏ key reason; null (a11) ⇒ "reason":null. anonymizedAt là toISOString của đồng
// hồ (UTC, ba chữ số ms, cắt phần dưới ms).
func TestNewValueAnDanh_VangNullGiaTri(t *testing.T) {
	const vang = `{"anonymizedAt":"2026-10-12T03:04:05.678Z"}`
	muon := map[string]string{
		"a10-reason-vang-key-la":      vang,
		"a03-object-rong":             vang,
		"a09-mang":                    vang,
		"z17-raw-params-khong-values": vang,
		"a11-reason-null":             `{"reason":null,"anonymizedAt":"2026-10-12T03:04:05.678Z"}`,
		"s4-values-vang":              vang,
		"y25-kc-null":                 `{"reason":null,"anonymizedAt":"2026-10-12T03:04:05.678Z"}`,
	}
	gap := 0
	for _, d := range docCorpusLyDo(t) {
		m, ok := muon[d.ID]
		if !ok {
			continue
		}
		gap++
		if d.NewValue == nil || *d.NewValue != m {
			t.Errorf("corpus %s: newValue %v, muốn %s", d.ID, d.NewValue, m)
		}
		if nv, err := newValueTuLyDo(layLyDoCuaCa(t, d), lucCaLyDo(d)); err != nil || string(nv) != m {
			t.Errorf("%s: newValueAnDanh = %s, %v; muốn %s", d.ID, nv, err, m)
		}
	}
	if gap != len(muon) {
		t.Errorf("corpus có %d/%d ca của bảng", gap, len(muon))
	}
	hcm := time.FixedZone("ICT", 7*3600)
	for _, tc := range []struct {
		luc  time.Time
		muon string
	}{
		{time.Date(2026, 10, 12, 10, 4, 5, 678999999, hcm), vang},
		{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), `{"anonymizedAt":"2026-01-02T03:04:05.000Z"}`},
	} {
		if nv, err := newValueTuLyDo(jsbody.Undefined, tc.luc); err != nil || string(nv) != tc.muon {
			t.Errorf("newValueTuLyDo(Undefined, %v) = %s, %v; muốn %s", tc.luc, nv, err, tc.muon)
		}
		if nv := newValueAnDanh(nil, tc.luc); string(nv) != tc.muon {
			t.Errorf("newValueAnDanh(nil, %v) = %s; muốn %s", tc.luc, nv, tc.muon)
		}
	}
	for _, lyDo := range []string{`{"__prismaRawParameters__":true}`, `{"__prismaRawParameters__":true,"values":{"$type":"Enum"}}`} {
		if b, err := jsonLyDo(lyDoTuThanJS(t, []byte(`{"reason":`+lyDo+`}`))); b != nil || err != nil {
			t.Errorf("jsonLyDo(%s) = %q, %v; muốn (nil, nil)", lyDo, b, err)
		}
	}
	if b, err := jsonLyDo(jsbody.Undefined); b != nil || err != nil {
		t.Errorf("jsonLyDo(Undefined) = %q, %v; muốn (nil, nil)", b, err)
	}
}

// TestEmailAnDanh_Sha256Dau16: "deleted-" + 16 hex thường đầu của sha256(UTF-8 của email) + "@anonymized.local";
// kỳ vọng là createHash('sha256').update(email).digest('hex').substring(0, 16) của Node v24.15.0
// (user-anonymization.service.ts:33). Phân biệt hoa thường, không chuẩn hoá email.
func TestEmailAnDanh_Sha256Dau16(t *testing.T) {
	for _, tc := range []struct{ email, muon string }{
		{"user_049900@flashsale.com", "deleted-e2c234afff7fbb77@anonymized.local"},
		{"sp2-anon-120@flashsale.test", "deleted-9808bfd061e1afa1@anonymized.local"},
		{"", "deleted-e3b0c44298fc1c14@anonymized.local"},
		{"A@B.C", "deleted-5f00c6375c810409@anonymized.local"},
		{"a@b.c", "deleted-d648b243a3e817ea@anonymized.local"},
		{"Ünïcode@ví.dụ", "deleted-82bd05361be134a8@anonymized.local"},
	} {
		if g := emailAnDanh(tc.email); g != tc.muon {
			t.Errorf("emailAnDanh(%q) = %q, muốn %q", tc.email, g, tc.muon)
		}
	}
}

// TestJsonLyDo_KhongPhaiID036_InTho: tag DateTime/Decimal mà Z không đi tới — trong cây Raw (g01, g07, g11,
// s8 cây Raw chứa kc), dưới object giữ nguyên (s8 giu), trong value của Enum, Raw (s8) — port như Nest: không
// lỗi, in thô; đối chứng y10, y12, x08, x10 (Z giải thật) ⇒ errLyDoID036 (§13.7 điểm 5, review-3 m1).
func TestJsonLyDo_KhongPhaiID036_InTho(t *testing.T) {
	inTho := map[string]string{
		"g01-type-datetime":                  `"$type":"DateTime"`,
		"g07-type-decimal":                   `"$type":"Decimal"`,
		"g11-mang-type":                      `"$type":"DateTime"`,
		"s8-khong-id036-giu-kc-datetime":     `"$type":"DateTime"`,
		"s8-khong-id036-enum-chua-datetime":  `"$type":"DateTime"`,
		"s8-khong-id036-raw-chua-decimal":    `"$type":"Decimal"`,
		"s8-khong-id036-cay-raw-kc-datetime": `"$type":"DateTime"`,
	}
	id036 := map[string]bool{"y10-kc-datetime-hong": true, "y12-kc-decimal": true, "x08-proto-kc-datetime": true, "x10-kc-datetime-iso": true}
	gap := 0
	for _, d := range docCorpusLyDo(t) {
		nv, err := newValueTuLyDo(layLyDoCuaCa(t, d), lucCaLyDo(d))
		if tag, ok := inTho[d.ID]; ok {
			gap++
			if d.ID036 || d.Status == nil || *d.Status != 201 || d.NewValue == nil {
				t.Fatalf("corpus %s: id036 %v, status %v — muốn Nest 201 không ID-036", d.ID, d.ID036, d.Status)
			}
			if err != nil || string(nv) != *d.NewValue || !strings.Contains(string(nv), tag) {
				t.Errorf("%s: = %s, %v; muốn %s (in thô %s)", d.ID, nv, err, *d.NewValue, tag)
			}
		}
		if id036[d.ID] {
			gap++
			if !d.ID036 || !errors.Is(err, errLyDoID036) {
				t.Errorf("%s: corpus id036 %v, Go %v; muốn errLyDoID036", d.ID, d.ID036, err)
			}
		}
	}
	if gap != len(inTho)+len(id036) {
		t.Errorf("corpus có %d/%d ca", gap, len(inTho)+len(id036))
	}
}

// soKhopLyDo so jsonLyDo(lyDo) với kỳ vọng: "nem" ⇒ errLyDoNem, "id036" ⇒ errLyDoID036, "vang" ⇒ (nil, nil),
// còn lại ⇒ đúng byte K(Z(Ro(reason))).
func soKhopLyDo(t *testing.T, lyDo, muon string) {
	t.Helper()
	b, err := jsonLyDo(lyDoTuThanJS(t, []byte(`{"reason":`+lyDo+`}`)))
	switch muon {
	case "nem":
		if !errors.Is(err, errLyDoNem) {
			t.Errorf("= %.200q, %v; muốn errLyDoNem", b, err)
		}
	case "id036":
		if !errors.Is(err, errLyDoID036) {
			t.Errorf("= %.200q, %v; muốn errLyDoID036", b, err)
		}
	case "vang":
		if b != nil || err != nil {
			t.Errorf("= %.200q, %v; muốn (nil, nil)", b, err)
		}
	default:
		if err != nil || string(b) != muon {
			t.Errorf("= %.200s, %v; muốn %.200s", b, err, muon)
		}
	}
}

// kcTaggedLyDo: {"__prismaRawParameters__":true,"values":{"$type":t,"value":v}}.
func kcTaggedLyDo(t, v string) string {
	return `{"__prismaRawParameters__":true,"values":{"$type":"` + t + `","value":` + v + `}}`
}

// bangTaggedLyDo: giải tagged (BigInt: StringToBigInt; Bytes: Buffer.from base64 của Node v24.15.0 — bỏ ký tự
// lạ, cắt đơn vị UTF-16 còn byte thấp, '=' dừng; Json: JSON.parse của V8 kể cả surrogate lẻ), thứ tự lỗi
// (Ro trước Z; trong Z theo thứ tự duyệt), thừa kế $type/value qua prototype, constructor theo chuỗi
// prototype. Cột muon là kết quả Ro/Z/K thật của @prisma/client 7.8.0 (reason trong newValue).
var bangTaggedLyDo = []struct{ ten, lyDo, muon string }{
	{"bigint-hex-khoang-trang", kcTaggedLyDo("BigInt", `" 0x1F "`), `"31"`},
	{"bigint-khoang-trang-js", kcTaggedLyDo("BigInt", `"`+bsULyDo+`00a0`+bsULyDo+`feff-12345678901234567890`+bsULyDo+`3000"`), `"-12345678901234567890"`},
	{"bigint-rong", kcTaggedLyDo("BigInt", `""`), `"0"`},
	{"bigint-nhi-phan", kcTaggedLyDo("BigInt", `"0b101"`), `"5"`},
	{"bigint-bat-phan", kcTaggedLyDo("BigInt", `"0O17"`), `"15"`},
	{"bigint-dau-truoc-hex", kcTaggedLyDo("BigInt", `"-0x1"`), "nem"},
	{"bigint-thap-phan", kcTaggedLyDo("BigInt", `"1.5"`), "nem"},
	{"bigint-mu", kcTaggedLyDo("BigInt", `"1e3"`), "nem"},
	{"bigint-chu-so-toan-khoang", kcTaggedLyDo("BigInt", `"`+bsULyDo+`ff11"`), "nem"},
	{"bigint-dong-ls-ps", kcTaggedLyDo("BigInt", `"`+bsULyDo+`2028 7 `+bsULyDo+`2029"`), `"7"`},
	{"bigint-zwsp", kcTaggedLyDo("BigInt", `"`+bsULyDo+`200b5"`), "nem"},
	{"bigint-mvs", kcTaggedLyDo("BigInt", `"`+bsULyDo+`180e5"`), "nem"},
	{"bigint-so", kcTaggedLyDo("BigInt", `5`), "id036"},
	{"bigint-mang", kcTaggedLyDo("BigInt", `[7]`), "id036"},
	{"bigint-vang-value", `{"__prismaRawParameters__":true,"values":{"$type":"BigInt"}}`, "id036"},
	{"bytes-chuan", kcTaggedLyDo("Bytes", `"AAE="`), `"AAE="`},
	{"bytes-thieu-dem", kcTaggedLyDo("Bytes", `"AAE"`), `"AAE="`},
	{"bytes-ky-tu-la", kcTaggedLyDo("Bytes", `"!!AA"`), `"AA=="`},
	{"bytes-url", kcTaggedLyDo("Bytes", `"-_-_"`), `"+/+/"`},
	{"bytes-dem-giua", kcTaggedLyDo("Bytes", `"AA==AA"`), `"AA=="`},
	{"bytes-cat-byte-thap", kcTaggedLyDo("Bytes", `"ŁŁŁŁ"`), `"AAAA"`},
	{"bytes-cap-surrogate", kcTaggedLyDo("Bytes", `"😀AAA"`), `""`},
	{"bytes-khoang-trang", kcTaggedLyDo("Bytes", `" A A E = "`), `"AAE="`},
	{"bytes-dai-1401", kcTaggedLyDo("Bytes", `"`+strings.Repeat("QU", 700)+`="`), `"` + strings.Repeat("QU", 700) + `"`},
	{"bytes-so", kcTaggedLyDo("Bytes", `5`), "id036"},
	{"json-giu-proto-va-tag", kcTaggedLyDo("Json", `"{\"b\":2,\"__proto__\":{\"$type\":\"DateTime\"}}"`), `{"b":2,"__proto__":{"$type":"DateTime"}}`},
	{"json-surrogate-trong-chuoi", kcTaggedLyDo("Json", `"\"`+bsULyDo+`d800\""`), `"` + bsULyDo + `d800"`},
	{"json-surrogate-ngoai-chuoi", kcTaggedLyDo("Json", `"`+bsULyDo+`d800"`), "nem"},
	{"json-surrogate-sau-gach", kcTaggedLyDo("Json", `"\"\\`+bsULyDo+`d800\""`), "nem"},
	{"json-hong", kcTaggedLyDo("Json", `"[1,\"x\""`), "nem"},
	{"json-bom", kcTaggedLyDo("Json", `"`+bsULyDo+`feff1"`), "nem"},
	{"json-object", kcTaggedLyDo("Json", `{"a":1}`), "id036"},
	{"enum-chua-datetime", kcTaggedLyDo("Enum", `{"$type":"DateTime","value":"2020"}`), `{"$type":"DateTime","value":"2020"}`},
	{"raw-vang-value", `{"__prismaRawParameters__":true,"values":{"$type":"Raw"}}`, "vang"},
	{"thu-tu-id036-truoc-nem", `{"__prismaRawParameters__":true,"values":[{"$type":"DateTime","value":"x"},{"$type":"FieldRef","value":1}]}`, "id036"},
	{"thu-tu-nem-truoc-id036", `{"__prismaRawParameters__":true,"values":[{"$type":"FieldRef","value":1},{"$type":"DateTime","value":"x"}]}`, "nem"},
	{"thu-tu-ro-nem-truoc-z", `{"b":` + kcTaggedLyDo("Decimal", `"1"`) + `,"a":{"toStringTag":"[object Decimal]"}}`, "nem"},
	{"thu-tu-z-id036-truoc-proto-null", `{"b":` + kcTaggedLyDo("Decimal", `"1"`) + `,"a":{"__proto__":null}}`, "id036"},
	{"thu-tu-z-proto-null-truoc-id036", `{"a":{"__proto__":null},"b":` + kcTaggedLyDo("Decimal", `"1"`) + `}`, "nem"},
	{"thua-ke-enum-tu-kc", `{"__proto__":` + kcTaggedLyDo("Enum", `"E"`) + `,"a":1}`, `"E"`},
	{"thua-ke-bigint-tu-kc", `{"__proto__":` + kcTaggedLyDo("BigInt", `"0x10"`) + `,"a":1}`, `"16"`},
	{"thua-ke-type-rong", `{"__proto__":{"$type":"","y":1},"a":1}`, "nem"},
	{"thua-ke-raw-qua-hai-tang", `{"__proto__":{"__proto__":{"$type":"x"}},"a":1}`, `{"$type":"x"}`},
	{"value-rieng-che-raw", `{"value":5,"__proto__":{"$type":"x"}}`, `5`},
	{"constructor-name-thua-ke", `{"constructor":{"__proto__":{"name":"Object"}},"a":{"$type":""}}`, "nem"},
	{"constructor-name-x", `{"constructor":{"name":"X"},"a":{"$type":""}}`, `{"constructor":{"name":"X"},"a":{"$type":""}}`},
	{"constructor-undefined", `{"constructor":{"__prismaRawParameters__":true},"a":1}`, "nem"},
	{"constructor-null-tu-kc", `{"constructor":{"__prismaRawParameters__":true,"values":null},"a":1}`, `{"constructor":null,"a":1}`},
}

func TestJsonLyDo_TaggedNhuPrismaThat(t *testing.T) {
	for _, tc := range bangTaggedLyDo {
		t.Run(tc.ten, func(t *testing.T) { soKhopLyDo(t, tc.lyDo, tc.muon) })
	}
}

// bangProtoUint8ArrayJS: tag Bytes làm __proto__ của object trong cây values thô ⇒ gp đặt prototype là một
// Uint8Array (dài 2), rồi `r[k] = …` (strict mode) theo [[Set]] của TypedArray: chỉ số số chuẩn ngoài [0, 2),
// không nguyên hay -0 ⇒ bỏ qua; length, byteLength, byteOffset, buffer (getter), BYTES_PER_ELEMENT (chỉ đọc) ⇒
// TypeError; key khác ⇒ thuộc tính riêng. Ở lượt một (ngoài values) tag chỉ là bọc Raw. Cột muon là Ro/Z/K thật.
var bangProtoUint8ArrayJS = func() (ra []struct{ ten, lyDo, muon string }) {
	tag := `{"$type":"Bytes","value":"AAE="}`
	kc := func(v string) string { return `{"__prismaRawParameters__":true,"values":` + v + `}` }
	for _, c := range []struct{ k, muon string }{
		{"0", `{"0":7}`}, {"1", `{"1":7}`}, {"2", `{"2":7}`}, {"-0", `{}`}, {"1.5", `{}`}, {"Infinity", `{}`},
		{"NaN", `{}`}, {"1e21", `{"1e21":7}`}, {"01", `{"01":7}`}, {"-1", `{}`}, {"4294967295", `{}`},
		{"length", "nem"}, {"byteLength", "nem"}, {"byteOffset", "nem"}, {"buffer", "nem"}, {"BYTES_PER_ELEMENT", "nem"},
		{"constructor", `{"__proto__":` + tag + `,"constructor":7}`}, {"map", `{"map":7}`}, {"a", `{"a":7}`},
	} {
		ra = append(ra, struct{ ten, lyDo, muon string }{"proto-byte-" + c.k, kc(`{"__proto__":` + tag + `,"` + c.k + `":7}`), c.muon})
	}
	return append(ra,
		struct{ ten, lyDo, muon string }{"proto-byte-qua-object", kc(`{"__proto__":{"__proto__":` + tag + `,"a":1},"length":7}`), "nem"},
		struct{ ten, lyDo, muon string }{"proto-byte-key-rieng-che", kc(`{"__proto__":{"__proto__":` + tag + `,"length":1},"length":7}`), "nem"},
		struct{ ten, lyDo, muon string }{"proto-byte-ro-khong-anh-huong", `{"__proto__":` + tag + `,"length":7}`, tag},
	)
}()

func TestJsonLyDo_ProtoUint8ArrayJS(t *testing.T) {
	for _, tc := range bangProtoUint8ArrayJS {
		t.Run(tc.ten, func(t *testing.T) { soKhopLyDo(t, tc.lyDo, tc.muon) })
	}
}

// TestJsonLyDo_KhongMangNoiDungLyDo: ba lỗi có chữ cố định (log của Task 7 ghi lỗi, không được mang reason) —
// kể cả khi lỗi gốc mang trích nguồn: Json value hỏng (lỗi cú pháp của jsbody trích đoạn văn bản), BigInt sai
// cú pháp (đợt sửa cuối 2c, T6-m3).
func TestJsonLyDo_KhongMangNoiDungLyDo(t *testing.T) {
	const bi = "bi-mat-trong-reason"
	for _, lyDo := range []string{
		`{"$type":"","x":"` + bi + `"}`,
		kcTaggedLyDo("DateTime", `"`+bi+`"`),
		`{"x":"` + bi + `","a":` + mangSauLyDo(nguongSauLyDo) + `}`,
		kcTaggedLyDo("Json", `"`+bi+`"`),
		kcTaggedLyDo("Json", `"{\"a\":\"`+bi+`\",}"`),
		kcTaggedLyDo("BigInt", `"`+bi+`"`),
		kcTaggedLyDo("BigInt", `"12`+bi+`"`),
	} {
		_, err := jsonLyDo(lyDoTuThanJS(t, []byte(`{"reason":`+lyDo+`}`)))
		if err == nil || strings.Contains(fmt.Sprint(err), bi) {
			t.Errorf("jsonLyDo(%.60s…) lỗi %v", lyDo, err)
		}
	}
}

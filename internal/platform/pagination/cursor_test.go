package pagination

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// fileCorpus do scripts/probe/p-cursor.mjs --ghi sinh: encodeCursor/decodeCursor
// THẬT của NestJS (dist/shared/utils/cursor.js) chạy ở 4 TZ. Không sửa tay.
const fileCorpus = "testdata/node-cursor.jsonl"

type dongCorpus struct {
	Loai string `json:"loai"`
	// meta
	CursorJsSha256 string   `json:"cursorJsSha256"`
	TZ             []string `json:"tz"`
	// giai
	Lop     string  `json:"lop"`
	Vao     string  `json:"vao"`
	ES5     bool    `json:"es5"`
	SatBien bool    `json:"satBien"`
	HopLe   []bool  `json:"hopLe"`
	ID      *string `json:"id"`
	// ma-hoa (dùng lại ID)
	MS int64  `json:"ms"`
	Ra string `json:"ra"`
}

func docCorpus(t *testing.T) (meta dongCorpus, giai, maHoa []dongCorpus) {
	t.Helper()
	f, err := os.Open(fileCorpus)
	if err != nil {
		t.Fatalf("mở corpus (sinh bằng node scripts/probe/p-cursor.mjs --ghi): %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for n := 1; sc.Scan(); n++ {
		var d dongCorpus
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s dòng %d: %v", fileCorpus, n, err)
		}
		switch d.Loai {
		case "meta":
			meta = d
		case "giai":
			giai = append(giai, d)
		case "ma-hoa":
			maHoa = append(maHoa, d)
		default:
			t.Fatalf("%s dòng %d: loai lạ %q", fileCorpus, n, d.Loai)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("đọc corpus: %v", err)
	}
	if len(meta.TZ) != 4 || meta.CursorJsSha256 == "" {
		t.Fatalf("dòng meta thiếu: %+v", meta)
	}
	return meta, giai, maHoa
}

// Go phải đi đúng như decodeCursor của Nest trên mọi vector của corpus, theo
// hai chiều:
//   - Go nhận ⇒ Nest nhận ở MỌI TZ đã chạy, cùng id; createdAt đúng nhánh ES5
//     của V8 và không sát biên (hai cờ do regex của script tính, độc lập với
//     code Go). Chiều này bảo đảm Go không bao giờ dùng một cursor mà Nest bỏ;
//   - Nest nhận ở mọi TZ, createdAt đúng nhánh ES5 và không sát biên ⇒ Go nhận.
//
// Còn lại hai loại được phép lệch, cả hai đều là Nest dùng cursor còn Go về
// trang 1 (ID-014): createdAt dạng legacy mà V8 vẫn nhận, và dạng giờ địa
// phương cách biên ±8.64e15 ms không quá 1 ngày.
func TestDecode_KhopNodeThat(t *testing.T) {
	_, giai, _ := docCorpus(t)
	theoLop := map[string]int{}
	var goNhan, legacy, satBien int
	for _, d := range giai {
		theoLop[d.Lop]++
		if len(d.HopLe) != 4 {
			t.Fatalf("vector %q: hopLe có %d phần tử, muốn 4", d.Vao, len(d.HopLe))
		}
		moiTZ, motTZ := true, false
		for _, h := range d.HopLe {
			moiTZ = moiTZ && h
			motTZ = motTZ || h
		}
		c, ok := Decode(d.Vao)
		switch {
		case ok:
			goNhan++
			if !moiTZ || !d.ES5 || d.SatBien || d.ID == nil || c.ID != *d.ID {
				t.Errorf("lop=%s vao=%q: Go nhận id %q, Nest hopLe=%v id=%v es5=%v satBien=%v", d.Lop, d.Vao,
					c.ID, d.HopLe, d.ID, d.ES5, d.SatBien)
			}
		case moiTZ && d.ES5 && !d.SatBien:
			t.Errorf("lop=%s vao=%q: Go về trang 1 mà Nest dùng cursor id=%v ở mọi TZ", d.Lop, d.Vao, *d.ID)
		case motTZ && !d.ES5:
			legacy++
		case motTZ:
			satBien++
		}
	}
	// Chốt không xanh rỗng — con số lúc sinh corpus: 2377 vector, Go nhận 612,
	// 136 legacy, 9 sát biên.
	if len(giai) < 2300 || goNhan < 600 || legacy < 130 || satBien < 9 {
		t.Errorf("corpus quá mỏng: %d vector, Go nhận %d, legacy %d, sát biên %d", len(giai), goNhan, legacy, satBien)
	}
	for _, lop := range []string{"iso", "legacy", "kieu", "json", "utf8", "b64", "dot-bien"} {
		if theoLop[lop] < 10 {
			t.Errorf("lớp %q chỉ có %d vector", lop, theoLop[lop])
		}
	}
	t.Logf("%d vector, Go nhận %d, ID-014: legacy %d, sát biên %d", len(giai), goNhan, legacy, satBien)
}

// Encode ra đúng chuỗi encodeCursor của Nest, và Decode đọc lại được đúng id.
func TestEncode_KhopNodeThat(t *testing.T) {
	_, _, maHoa := docCorpus(t)
	if len(maHoa) < 50 {
		t.Fatalf("chỉ có %d vector ma-hoa", len(maHoa))
	}
	for _, d := range maHoa {
		got := Encode(*d.ID, time.UnixMilli(d.MS))
		if got != d.Ra {
			t.Errorf("Encode(%q, %d) = %q, Nest %q", *d.ID, d.MS, got, d.Ra)
			continue
		}
		if c, ok := Decode(got); !ok || c.ID != *d.ID {
			t.Errorf("Decode(Encode(%q, %d)) = (%q, %v)", *d.ID, d.MS, c.ID, ok)
		}
	}
}

const idMau = "5b1c0000-0000-7000-8000-000000000003"

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func payload(createdAt string) string {
	return b64(`{"id":"` + idMau + `","createdAt":"` + createdAt + `"}`)
}

// Các ca đọc được của spec §12.3 (corpus phủ đủ; bảng này để người đọc thấy
// luật). Kỳ vọng của từng ca đều có trong corpus Node.
func TestDecode_CaTheoSpec(t *testing.T) {
	// Escape JSON của NUL, viết tách để mã nguồn không chứa escape unicode
	// dạng văn bản.
	nulJSON := "\\" + "u0000"
	cursorServer := Encode(idMau, time.Date(2026, 1, 1, 10, 0, 4, 0, time.UTC))
	cac := []struct {
		ten    string
		vao    string
		ok     bool
		wantID string
	}{
		{"cursor do server phát", cursorServer, true, idMau},
		{"chuỗi rỗng ⇒ trang 1", "", false, ""},
		{"rác ⇒ trang 1", "zzz", false, ""},
		{"base64 chuẩn có padding", base64.StdEncoding.EncodeToString([]byte(`{"id":"` + idMau + `","createdAt":"2026"}`)), true, idMau},
		{"ký tự lạ xen giữa bị bỏ qua", cursorServer[:5] + " \n!" + cursorServer[5:], true, idMau},
		{"dừng ở '=' đầu tiên", cursorServer + "=" + b64("rác"), true, idMau},
		{"thiếu createdAt", b64(`{"id":"` + idMau + `"}`), false, ""},
		{"createdAt là số", b64(`{"id":"` + idMau + `","createdAt":1767261604000}`), false, ""},
		{"id là số", b64(`{"id":1,"createdAt":"2026"}`), false, ""},
		{"key viết HOA", b64(`{"ID":"` + idMau + `","createdAt":"2026"}`), false, ""},
		{"payload là mảng", b64(`["` + idMau + `","2026"]`), false, ""},
		{"YYYY", payload("2026"), true, idMau},
		{"2026-02-30: V8 chỉ xét ngày 01–31", payload("2026-02-30"), true, idMau},
		{"múi ±hhmm (mở rộng của V8)", payload("2026-01-01T10:00:00.5+0700"), true, idMau},
		{"24:00 khi phần sau bằng 0", payload("2026-01-01T24:00:00.000Z"), true, idMau},
		{"24:00 mà phần lẻ khác 0", payload("2026-01-01T24:00:00.0001Z"), false, ""},
		{"legacy '1' ⇒ ID-014", payload("1"), false, ""},
		{"legacy 'Jan 1 2026' ⇒ ID-014", payload("Jan 1 2026"), false, ""},
		{"legacy '2026-01-01 10:00' ⇒ ID-014", payload("2026-01-01 10:00"), false, ""},
		{"V8 coi NUL là hết chuỗi", payload("2026-01-01T10:00:04.000Z" + nulJSON + "rác"), true, idMau},
		{"id rỗng vẫn là cursor (Postgres 22P02 ⇒ 500)", b64(`{"id":"","createdAt":"2026"}`), true, ""},
		{"id viết HOA đi nguyên văn", b64(`{"id":"` + strings.ToUpper(idMau) + `","createdAt":"2026"}`), true, strings.ToUpper(idMau)},
	}
	for _, ca := range cac {
		t.Run(ca.ten, func(t *testing.T) {
			c, ok := Decode(ca.vao)
			if ok != ca.ok || c.ID != ca.wantID {
				t.Errorf("Decode(%q) = (%q, %v), muốn (%q, %v)", ca.vao, c.ID, ok, ca.wantID, ca.ok)
			}
		})
	}
}

// Encode: base64url không padding của JSON đúng thứ tự key, createdAt dạng
// httpx.Time (UTC, đúng 3 chữ số lẻ, cắt phần dưới mili giây).
func TestEncode_DungDang(t *testing.T) {
	got := Encode(idMau, time.Date(2026, 1, 1, 17, 0, 4, 120_999_999, time.FixedZone("ICT", 7*3600)))
	if strings.ContainsAny(got, "=+/") {
		t.Errorf("Encode phải là base64url không padding: %q", got)
	}
	raw, err := base64.RawURLEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("giải base64url: %v", err)
	}
	if want := `{"id":"` + idMau + `","createdAt":"2026-01-01T10:00:04.120Z"}`; string(raw) != want {
		t.Errorf("payload = %s, muốn %s", raw, want)
	}
}

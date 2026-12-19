// Package jsquery đọc query string và kiểm DTO query đúng như NestJS (spec SP1
// §12.4; KS1c mảng "Decode query, ép kiểu và thông điệp validation"):
//   - Parse port node:querystring.parse mà Express 5 dùng ở chế độ 'simple'
//     (main.ts không đặt 'query parser'), cộng việc cắt '#' của parseurl và
//     thứ tự Object.keys của JS;
//   - ToNumber là Number() mà @Type(() => Number) của class-transformer gọi;
//     ToBooleanDTO là @ToBoolean() của Nest (từ 475ac71 thay @Type(() =>
//     Boolean)); ToBoolean là Boolean() của JS;
//   - Schema.Validate tái hiện msg[0] của ValidationPipe toàn cục
//     {whitelist, forbidNonWhitelisted, transform} trên một DTO query (field
//     BatBuoc; check MinLength, MaxLength, Matches từ lát 1d.1);
//   - PathUUID là ParseUUIDPipe của param path;
//   - chuỗi theo JS (spec §13.2, S37; chuoijs.go): KhoangTrangJS,
//     ChuHoacSoJS, QueryAnToan, TrimJS, TachTuJS, DoDaiIsLength, ToLowerJS —
//     lớp ký tự, độ dài và hạ chữ của V8, bảng ở unicode_v8.go.
//
// Giá trị kỳ vọng của test lấy từ code THẬT của Nest và của V8:
// scripts/probe/p-jsquery.mjs ghi testdata/corpus.jsonl;
// scripts/probe/p-js-unicode.mjs ghi unicode_v8.go và testdata/unicode-v8.jsonl.
//
// jsquery không biết route: schema của từng route đặt ở dto.go của module.
// Route có query DTO KHÔNG dùng url.ParseQuery, r.URL.Query(), r.FormValue
// hay url.QueryUnescape: chúng coi ';' là dấu tách, bỏ cả cặp có '%' hỏng,
// làm mất thứ tự key, không cắt '#' và không giới hạn 1000 đoạn.
package jsquery

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// soDoanToiDa: querystring.parse chỉ đọc 1000 đoạn đầu (maxKeys mặc định);
// đoạn rỗng giữa hai '&' cũng tính (KS1c §1 điểm 3).
const soDoanToiDa = 1000

// Entry là một key của query sau decode. Key lặp gom thành mảng theo thứ tự
// xuất hiện: len(Vals) > 1 ⇔ giá trị JS là mảng; len(Vals) == 1 ⇔ chuỗi.
type Entry struct {
	Key  string
	Vals []string
}

// IsArray: giá trị JS của key là mảng (key xuất hiện hơn một lần).
func (e Entry) IsArray() bool { return len(e.Vals) > 1 }

// Query là kết quả của Parse.
type Query struct {
	entries []Entry // theo thứ tự Object.keys của JS
}

// Entries trả các key theo thứ tự Object.keys của JS: key là chỉ số mảng
// ("0"…"4294967294", dạng chính tắc) trước, tăng dần theo số; còn lại theo
// thứ tự xuất hiện lần đầu. Bên gọi không sửa slice trả về.
func (q Query) Entries() []Entry { return q.entries }

// Get tìm key (so đúng từng byte, sau decode).
func (q Query) Get(key string) (Entry, bool) {
	for _, e := range q.entries {
		if e.Key == key {
			return e, true
		}
	}
	return Entry{}, false
}

// Parse nhận r.URL.RawQuery NGUYÊN VĂN và không bao giờ lỗi:
//   - cắt tại '#' đầu tiên: Go net/http giữ '#…' trong RawQuery, còn parseurl
//     của Express coi đó là hash;
//   - tách theo '&', chỉ đọc 1000 đoạn đầu kể cả đoạn rỗng; bỏ đoạn rỗng;
//   - cắt đoạn tại '=' đầu tiên, thiếu '=' thì giá trị là ""; ';' và '?' là
//     ký tự thường;
//   - decode từng thành phần bằng giaiMa; key trùng (so sau decode) gom mảng.
func Parse(rawQuery string) Query {
	if i := strings.IndexByte(rawQuery, '#'); i >= 0 {
		rawQuery = rawQuery[:i]
	}
	var ds []Entry
	var viTri map[string]int
	conLai := rawQuery
	for n := 0; n < soDoanToiDa; n++ {
		doan, sau, coAnd := strings.Cut(conLai, "&")
		if doan != "" {
			k, v, _ := strings.Cut(doan, "=")
			k, v = giaiMa(k), giaiMa(v)
			if i, co := viTri[k]; co {
				ds[i].Vals = append(ds[i].Vals, v)
			} else {
				if viTri == nil {
					viTri = map[string]int{}
				}
				viTri[k] = len(ds)
				ds = append(ds, Entry{Key: k, Vals: []string{v}})
			}
		}
		if !coAnd {
			break
		}
		conLai = sau
	}
	return Query{entries: xepObjectKeys(ds)}
}

// xepObjectKeys xếp như OrdinaryOwnPropertyKeys của ECMAScript: key chỉ số
// mảng (luật jsjson.ChiSoMang) lên trước, tăng dần; còn lại giữ thứ tự chèn.
// Key đã duy nhất nên không có hai chỉ số bằng nhau.
func xepObjectKeys(ds []Entry) []Entry {
	type chiSo struct {
		n uint32
		e Entry
	}
	var cs []chiSo
	for _, e := range ds {
		if n, la := jsjson.ChiSoMang(e.Key); la {
			cs = append(cs, chiSo{n, e})
		}
	}
	if len(cs) == 0 {
		return ds
	}
	slices.SortFunc(cs, func(a, b chiSo) int { return cmp.Compare(a.n, b.n) })
	ra := make([]Entry, 0, len(ds))
	for _, c := range cs {
		ra = append(ra, c.e)
	}
	for _, e := range ds {
		if _, la := jsjson.ChiSoMang(e.Key); !la {
			ra = append(ra, e)
		}
	}
	return ra
}

// giaiMa là decode của querystring cho MỘT thành phần (key hoặc value): '+'
// thành dấu cách; không có bộ ba %XX hợp lệ nào thì giữ nguyên văn (kể cả '%'
// hỏng); có thì đổi mọi %XX hợp lệ ra byte, giữ nguyên '%' hỏng, rồi giải
// UTF-8 như Buffer.toString('utf8') (giaiUTF8).
//
// Node làm bước cuối bằng decodeURIComponent, và chỉ khi nó ném lỗi ('%' hỏng
// hay UTF-8 sai) mới rơi về unescapeBuffer + toString. Với đầu vào ASCII hai
// đường ra cùng một chuỗi: decodeURIComponent thành công nghĩa là mọi '%' đều
// hợp lệ và byte ra là UTF-8 đúng, nên đổi từng %XX rồi giải UTF-8 cũng ra
// đúng chuỗi đó. Vì vậy Go chỉ đi một đường. Byte ≥ 0x80 thô thì Node đã trả
// 400 ở tầng HTTP parser, không tới querystring (ID-010); Go giữ nguyên chúng.
func giaiMa(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	coBoBa := false
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '%' && laHex(s[i+1]) && laHex(s[i+2]) {
			coBoBa = true
			break
		}
	}
	if !coBoBa {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && laHex(s[i+1]) && laHex(s[i+2]) {
			b = append(b, giaTriHex(s[i+1])<<4|giaTriHex(s[i+2]))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return giaiUTF8(b)
}

func laHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func giaTriHex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c >= 'a':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// giaiUTF8 giải như bộ giải UTF-8 của WHATWG (Buffer.toString('utf8') của
// Node): mỗi "maximal subpart" hỏng thành MỘT U+FFFD. `%E0%A4%E0%A4` ra hai
// U+FFFD, `%F0%9F%98` ra một, `%ED%A0%80` ra ba. strings.ToValidUTF8 (gộp cả
// dãy hỏng thành một) và vòng range (mỗi byte hỏng một) đều cho số lượng khác.
func giaiUTF8(p []byte) string {
	var b strings.Builder
	b.Grow(len(p))
	for i := 0; i < len(p); {
		c := p[i]
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		can, duoi, tren := 0, byte(0x80), byte(0xBF)
		switch {
		case 0xC2 <= c && c <= 0xDF:
			can = 1
		case c == 0xE0:
			can, duoi = 2, 0xA0
		case 0xE1 <= c && c <= 0xEC, c == 0xEE, c == 0xEF:
			can = 2
		case c == 0xED:
			can, tren = 2, 0x9F
		case c == 0xF0:
			can, duoi = 3, 0x90
		case 0xF1 <= c && c <= 0xF3:
			can = 3
		case c == 0xF4:
			can, tren = 3, 0x8F
		default: // 0x80…0xC1, 0xF5…0xFF: không bao giờ mở đầu một ký tự
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		j := i + 1
		for ; j < len(p) && can > 0 && duoi <= p[j] && p[j] <= tren; j++ {
			can, duoi, tren = can-1, 0x80, 0xBF
		}
		if can == 0 {
			b.Write(p[i:j])
		} else {
			b.WriteRune(utf8.RuneError) // byte p[j] (nếu có) được xét lại từ đầu
		}
		i = j
	}
	return b.String()
}

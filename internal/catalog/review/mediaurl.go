package review

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// URL ảnh/video của review (review.service.ts:37-80). Hai hàm dùng WHATWG
// `new URL(url)` của Node: assertMediaUrl so `u.host` với MINIO_HOST và đòi
// `u.pathname` bắt đầu bằng `/<bucket>/`; extractObjectKey lấy key từ
// pathname. Chuỗi vào đã qua @IsUrl({require_tld:false, require_protocol:true})
// nên giao thức là http/https/ftp, có "://", không khoảng trắng hay < >: bộ
// phân tích dưới đây chỉ phủ phần WHATWG cần cho tập đó (scheme đặc biệt,
// userinfo, host, port, path); corpus replaydiff khoá các ca biên.

// urlWHATWG là phần của URL mà review dùng.
type urlWHATWG struct {
	host     string // hostname[:port] như u.host
	pathname string // như u.pathname (đã percent-encode, đã giải dot segment)
}

var congMacDinh = map[string]string{"http": "80", "https": "443", "ftp": "21", "ws": "80", "wss": "443"}

// phanTichURL = new URL(s) cho scheme đặc biệt; ok=false khi Node ném
// TypeError (Invalid URL).
func phanTichURL(s string) (urlWHATWG, bool) {
	// Bỏ C0/space hai đầu, bỏ tab/LF/CR ở mọi chỗ.
	s = strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	i := strings.IndexByte(s, ':')
	if i <= 0 {
		return urlWHATWG{}, false
	}
	scheme := strings.ToLower(s[:i])
	if _, dacBiet := congMacDinh[scheme]; !dacBiet {
		return urlWHATWG{}, false // ngoài tập @IsUrl cho qua
	}
	rest := strings.TrimLeft(s[i+1:], `/\`)
	j := strings.IndexAny(rest, `/\?#`)
	auth, sau := rest, ""
	if j >= 0 {
		auth, sau = rest[:j], rest[j:]
	}
	if k := strings.LastIndexByte(auth, '@'); k >= 0 {
		auth = auth[k+1:]
	}
	hostTho, congTho, coCong := tachHostCong(auth)
	host, ok := hostWHATWG(hostTho)
	if !ok {
		return urlWHATWG{}, false
	}
	if coCong && congTho != "" {
		for _, c := range congTho {
			if c < '0' || c > '9' {
				return urlWHATWG{}, false
			}
		}
		n, err := strconv.ParseUint(strings.TrimLeft(congTho, "0"), 10, 32)
		if strings.TrimLeft(congTho, "0") == "" {
			n, err = 0, nil
		}
		if err != nil || n > 65535 {
			return urlWHATWG{}, false
		}
		if c := strconv.FormatUint(n, 10); c != congMacDinh[scheme] {
			host += ":" + c
		}
	}
	// path: tới ? hay #.
	if k := strings.IndexAny(sau, "?#"); k >= 0 {
		sau = sau[:k]
	}
	return urlWHATWG{host: host, pathname: duongDanWHATWG(sau)}, true
}

// tachHostCong tách "host:port" (IPv6 trong ngoặc vuông giữ nguyên).
func tachHostCong(a string) (host, cong string, coCong bool) {
	if strings.HasPrefix(a, "[") {
		if k := strings.IndexByte(a, ']'); k >= 0 {
			host, a = a[:k+1], a[k+1:]
			if strings.HasPrefix(a, ":") {
				return host, a[1:], true
			}
			return host, "", false
		}
	}
	if k := strings.IndexByte(a, ':'); k >= 0 {
		return a[:k], a[k+1:], true
	}
	return a, "", false
}

const kyTuCamHost = " #%/:<>?@[\\]^|"

// hostWHATWG: percent-decode rồi domain-to-ASCII. Host ASCII ⇒ chữ thường;
// không ASCII ⇒ NFKC + chữ thường (ánh xạ UTS-46 của chữ toàn khổ…) — còn
// không ASCII thì Node ra dạng punycode, không bao giờ bằng MINIO_HOST (ASCII),
// nên trả chuỗi đã ánh xạ là đủ cho phép so.
func hostWHATWG(h string) (string, bool) {
	if h == "" {
		return "", false
	}
	if strings.HasPrefix(h, "[") {
		return strings.ToLower(h), true
	}
	d, ok := giaiPhanTram(h)
	if !ok || !utf8.ValidString(d) {
		return "", false
	}
	d = strings.ToLower(norm.NFKC.String(d))
	if d == "" || strings.ContainsAny(d, kyTuCamHost) {
		return "", false
	}
	for _, r := range d {
		if r < 0x20 || r == 0x7F {
			return "", false
		}
	}
	return d, true
}

func giaiPhanTram(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && laHex(s[i+1]) && laHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b.WriteByte(byte(v))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

func laHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// duongDanWHATWG: path của scheme đặc biệt — '\' là '/', giải "." và ".."
// (kể cả %2e), percent-encode tập path (C0, space, " # < > ? ` { } và mọi byte
// ngoài ASCII; surrogate lẻ ⇒ U+FFFD).
func duongDanWHATWG(p string) string {
	if p == "" {
		return "/"
	}
	parts := strings.Split(strings.ReplaceAll(p[1:], `\`, "/"), "/")
	var ra []string
	for i, s := range parts {
		cuoi := i == len(parts)-1
		switch laCham(s) {
		case 2:
			if len(ra) > 0 {
				ra = ra[:len(ra)-1]
			}
			if cuoi {
				ra = append(ra, "")
			}
		case 1:
			if cuoi {
				ra = append(ra, "")
			}
		default:
			ra = append(ra, maHoaPath(s))
		}
	}
	return "/" + strings.Join(ra, "/")
}

func laCham(s string) int {
	l := strings.ToLower(s)
	switch l {
	case ".", "%2e":
		return 1
	case "..", ".%2e", "%2e.", "%2e%2e":
		return 2
	}
	return 0
}

func maHoaPath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n <= 1 {
			// byte hỏng (surrogate lẻ WTF-8 là 3 byte) ⇒ U+FFFD như USVString.
			b.WriteString("%EF%BF%BD")
			i += doDaiWTF8(s[i:])
			continue
		}
		if r < 0x80 {
			c := byte(r)
			if c <= 0x20 || c == 0x7F || strings.IndexByte("\"#<>?`{}", c) >= 0 {
				fmt.Fprintf(&b, "%%%02X", c)
			} else {
				b.WriteByte(c)
			}
		} else {
			for _, c := range []byte(s[i : i+n]) {
				fmt.Fprintf(&b, "%%%02X", c)
			}
		}
		i += n
	}
	return b.String()
}

// doDaiWTF8: surrogate 3 byte (ED A0–BF xx) ⇒ 3, còn lại 1.
func doDaiWTF8(s string) int {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF {
		return 3
	}
	return 1
}

// loaiMedia là kind của assertMediaUrl.
type loaiMedia string

const (
	mediaAnh   loaiMedia = "image"
	mediaVideo loaiMedia = "video"
)

// kiemMedia = assertMediaUrl: 400 `URL <kind> không hợp lệ` / `Host <kind>
// không được phép` / `Bucket <kind> không được phép`.
func kiemMedia(url string, kind loaiMedia, host, tienTo string) error {
	u, ok := phanTichURL(url)
	if !ok {
		return loiSai("URL " + string(kind) + " không hợp lệ")
	}
	if u.host != host {
		return loiSai("Host " + string(kind) + " không được phép")
	}
	if !strings.HasPrefix(u.pathname, tienTo) {
		return loiSai("Bucket " + string(kind) + " không được phép")
	}
	return nil
}

// khoaDoiTuong = extractObjectKey: bỏ đoạn rỗng và đoạn đầu (bucket) của
// pathname; ít hơn hai đoạn hay URL hỏng ⇒ "".
func khoaDoiTuong(url string) string {
	u, ok := phanTichURL(url)
	if !ok {
		return ""
	}
	var parts []string
	for _, s := range strings.Split(u.pathname, "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[1:], "/")
}

// loiSai là BadRequestException(msg).
type loiSai string

func (e loiSai) Error() string        { return string(e) }
func (e loiSai) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiSai) UserMessage() string  { return string(e) }

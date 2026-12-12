package jsquery

import (
	"regexp"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// TuyChonURL là phần tuỳ chọn của @IsUrl(options) mà DTO của Nest dùng (mọi
// tuỳ chọn khác giữ mặc định của validator 13.15.35 lib/isURL.js:
// protocols http/https/ftp, require_valid_protocol, require_host,
// allow_fragments, allow_query_components, không cho underscore, dấu chấm
// cuối hay URL "//x" thiếu giao thức, trần độ dài 2084 đơn vị UTF-16).
//
//   - {RequireTLD: false}: product-image (create-product-image.dto.ts), payment.
//   - {RequireTLD: false, RequireProtocol: true}: review (create-review.dto.ts).
//   - {RequireTLD: true}: @IsUrl({}) của refund.
type TuyChonURL struct {
	RequireTLD      bool
	RequireProtocol bool
}

// IsUrlThan: @IsUrl(opts) — typeof v === 'string' && isURL(v, opts)
// (class-validator 0.14.4 decorator/string/IsUrl.js). Corpus
// testdata/isurl.jsonl (scripts/probe/p-isurl.mjs) khoá kết quả trên ba bộ
// tuỳ chọn.
func IsUrlThan(opts TuyChonURL, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && isURL(donViUTF16(v.ChuoiWTF8()), opts), nil
	}, msg}
}

const doDaiURLToiDa = 2084

// isURL là validator.isURL (lib/isURL.js) chép từng bước trên đơn vị UTF-16.
func isURL(u []uint16, o TuyChonURL) bool {
	if len(u) == 0 {
		return false
	}
	for _, c := range u { // /[\s<>]/ (\s của JS, không cờ u)
		if c == '<' || c == '>' || KhoangTrangJS(rune(c)) {
			return false
		}
	}
	if coDau(u, "mailto:") { // indexOf('mailto:') === 0, phân biệt hoa thường
		return false
	}
	if len(u) > doDaiURLToiDa {
		return false
	}
	u = tachDonVi(u, '#')[0]
	u = tachDonVi(u, '?')[0]

	coGiaoThuc := false
	// /^([a-z][a-z0-9+\-.]*):/i — cờ i không u: chỉ chữ ASCII.
	if n := khopGiaoThuc(u); n > 0 {
		sau := u[n+1:]
		donGiaoThuc := func() bool { // cleanUpProtocol
			coGiaoThuc = true
			if !laGiaoThucHopLe(u[:n]) {
				return false
			}
			u = sau
			return true
		}
		switch {
		case coDau(sau, "//"):
			if !donGiaoThuc() {
				return false
			}
		default:
			truocGach := sau
			if i := viTri(sau, '/'); i >= 0 {
				truocGach = sau[:i]
			}
			if at := viTri(truocGach, '@'); at >= 0 {
				truocAt := truocGach[:at]
				if laAuthHopLe(truocAt) && !coMaHoaPhanTram(truocAt) {
					if o.RequireProtocol {
						return false
					}
				} else if !donGiaoThuc() {
					return false
				}
			} else if len(sau) > 0 && laChuSoASCII(sau[0]) {
				if o.RequireProtocol {
					return false
				}
			} else if !donGiaoThuc() {
				return false
			}
		}
	} else if o.RequireProtocol {
		return false
	}

	if coDau(u, "//") {
		if !coGiaoThuc { // allow_protocol_relative_urls: false
			return false
		}
		u = u[2:]
	}
	if len(u) == 0 {
		return false
	}
	u = tachDonVi(u, '/')[0]

	phan := tachDonVi(u, '@')
	if len(phan) > 1 {
		if len(phan[0]) == 0 {
			return false
		}
		auth := tachDonVi(phan[0], ':')
		if len(auth) > 2 {
			return false
		}
		if len(auth) == 2 && len(auth[0]) == 0 && len(auth[1]) == 0 {
			return false
		}
		u = u[len(phan[0])+1:] // split.join('@') của phần còn lại
	}

	var host, ipv6, cong []uint16
	coCong := false
	if h, c, cc, ok := khopIPv6Boc(u); ok {
		host, ipv6, cong, coCong = []uint16{}, h, c, cc
	} else {
		host = u
		if i := viTri(u, ':'); i >= 0 {
			host, cong, coCong = u[:i], u[i+1:], true
		}
	}
	if coCong && len(cong) > 0 {
		if !laToanChuSo(cong) {
			return false
		}
		so := 0.0 // parseInt(port_str, 10) trên chuỗi toàn chữ số
		for _, c := range cong {
			so = so*10 + float64(c-'0')
		}
		if so <= 0 || so > 65535 {
			return false
		}
	}
	if !laIP(host) && !laFQDNTuyChon(host, o.RequireTLD) && (ipv6 == nil || !laIPv6(ipv6)) {
		return false
	}
	return true
}

// khopGiaoThuc trả vị trí dấu ':' kết thúc /^[a-z][a-z0-9+\-.]*:/i, 0 nếu
// không khớp (dấu ':' không thể ở vị trí 0).
func khopGiaoThuc(u []uint16) int {
	if len(u) == 0 || !laChuASCII(u[0]) {
		return 0
	}
	for i := 1; i < len(u); i++ {
		c := u[i]
		switch {
		case c == ':':
			return i
		case laChuASCII(c) || laChuSoASCII(c) || c == '+' || c == '-' || c == '.':
		default:
			return 0
		}
	}
	return 0
}

func laGiaoThucHopLe(p []uint16) bool {
	s := make([]byte, len(p))
	for i, c := range p {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		s[i] = byte(c)
	}
	switch string(s) {
	case "http", "https", "ftp":
		return true
	}
	return false
}

// laAuthHopLe là /^[a-zA-Z0-9\-_.%:]*$/.
func laAuthHopLe(p []uint16) bool {
	for _, c := range p {
		if !(laChuASCII(c) || laChuSoASCII(c) || c == '-' || c == '_' || c == '.' || c == '%' || c == ':') {
			return false
		}
	}
	return true
}

// coMaHoaPhanTram là /%[0-9a-fA-F]{2}/.
func coMaHoaPhanTram(p []uint16) bool {
	for i := 0; i+2 < len(p); i++ {
		if p[i] == '%' && laHexU16(p[i+1]) && laHexU16(p[i+2]) {
			return true
		}
	}
	return false
}

func laHexU16(c uint16) bool {
	return laChuSoASCII(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// khopIPv6Boc là /^\[([^\]]+)\](?::([0-9]+))?$/: (nhóm 1, nhóm 2, nhóm 2 có
// mặt, khớp).
func khopIPv6Boc(u []uint16) (trong, cong []uint16, coCong, ok bool) {
	if len(u) < 3 || u[0] != '[' {
		return nil, nil, false, false
	}
	dong := viTri(u, ']')
	if dong < 2 {
		return nil, nil, false, false
	}
	trong, con := u[1:dong], u[dong+1:]
	if len(con) == 0 {
		return trong, nil, false, true
	}
	if con[0] != ':' || !laToanChuSo(con[1:]) {
		return nil, nil, false, false
	}
	return trong, con[1:], true, true
}

// laFQDNTuyChon là isFQDN(str, options của isURL): require_tld theo tuỳ chọn,
// allow_underscores, allow_trailing_dot, allow_numeric_tld, allow_wildcard,
// ignore_max_length đều false.
func laFQDNTuyChon(d []uint16, requireTLD bool) bool {
	if requireTLD {
		return laFQDN(d)
	}
	nhan := tachDonVi(d, '.')
	if laToanChuSo(nhan[len(nhan)-1]) {
		return false
	}
	return nhanFQDNHopLe(nhan)
}

var (
	reIPv4 = regexp.MustCompile(`^(` + seg4 + `[.]){3}` + seg4 + `$`)
	reIPv6 = regexp.MustCompile(`^(` +
		`(?:` + seg6 + `:){7}(?:` + seg6 + `|:)|` +
		`(?:` + seg6 + `:){6}(?:` + ip4 + `|:` + seg6 + `|:)|` +
		`(?:` + seg6 + `:){5}(?::` + ip4 + `|(:` + seg6 + `){1,2}|:)|` +
		`(?:` + seg6 + `:){4}(?:(:` + seg6 + `){0,1}:` + ip4 + `|(:` + seg6 + `){1,3}|:)|` +
		`(?:` + seg6 + `:){3}(?:(:` + seg6 + `){0,2}:` + ip4 + `|(:` + seg6 + `){1,4}|:)|` +
		`(?:` + seg6 + `:){2}(?:(:` + seg6 + `){0,3}:` + ip4 + `|(:` + seg6 + `){1,5}|:)|` +
		`(?:` + seg6 + `:){1}(?:(:` + seg6 + `){0,4}:` + ip4 + `|(:` + seg6 + `){1,6}|:)|` +
		`(?::((?::` + seg6 + `){0,5}:` + ip4 + `|(?::` + seg6 + `){1,7}|:))` +
		`)(%[0-9a-zA-Z.]{1,})?$`)
)

// Regex của lib/isIP.js (chỉ ký tự ASCII nên khớp trên chuỗi ASCII là đủ;
// test() hỏi có khớp hay không nên RE2 cho cùng đáp án với backtracking).
const (
	seg4 = `(?:[0-9]|[1-9][0-9]|1[0-9][0-9]|2[0-4][0-9]|25[0-5])`
	ip4  = `(` + seg4 + `[.]){3}` + seg4
	seg6 = `(?:[0-9a-fA-F]{1,4})`
)

func chuoiASCII(u []uint16) (string, bool) {
	b := make([]byte, len(u))
	for i, c := range u {
		if c >= 0x80 {
			return "", false
		}
		b[i] = byte(c)
	}
	return string(b), true
}

// laIP là isIP(s) không phiên bản: v4 hoặc v6.
func laIP(u []uint16) bool {
	s, ok := chuoiASCII(u)
	return ok && (reIPv4.MatchString(s) || reIPv6.MatchString(s))
}

func laIPv6(u []uint16) bool {
	s, ok := chuoiASCII(u)
	return ok && reIPv6.MatchString(s)
}

func coDau(u []uint16, p string) bool {
	if len(u) < len(p) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if u[i] != uint16(p[i]) {
			return false
		}
	}
	return true
}

func viTri(u []uint16, c uint16) int {
	for i, x := range u {
		if x == c {
			return i
		}
	}
	return -1
}

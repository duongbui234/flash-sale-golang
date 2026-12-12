package jsquery

import (
	"math"
	"time"
	"unicode"
)

// ngayjs.go: new Date(chuỗi).getTime() của V8 12.4 (Node 22) — port sát
// src/date/dateparser{.h,-inl.h,.cc} (DateParser::Parse = ParseES5DateTime
// rồi bộ đọc "legacy" kiểu Safari) và ParseDateTimeString của builtins-date.cc
// (MakeDay/MakeTime, giờ địa phương, TimeClip). Lát 3f cần vì Nest làm
// `new Date(dto.startDate)` trên chuỗi chỉ mới qua @IsDateString (isISO8601):
// rất nhiều chuỗi qua isISO8601 cho Invalid Date (tuần, ngày thứ tự, "+07"…),
// số khác đi đường legacy ("2026-12-12 10:00" là giờ địa phương). Corpus
// testdata/iso8601-v8.jsonl (Node thật, TZ=UTC) khoá từng nhánh.
//
// Giờ không kèm múi (dạng ngày-giờ ES5 không offset, hay legacy không múi) đổi
// theo loc như DateCache::ToUTC — Go phải chạy cùng TZ với Nest (đã là yêu cầu
// cutover từ 3d). Kết quả: mili giây UTC và ok=false khi là Invalid Date.

const (
	v8KhongCo       = math.MaxInt32 // kNone
	v8SoChuSoToiDa  = 9             // kMaxSignificantDigits
	v8MaxTimeMs     = 8.64e15       // DateCache::kMaxTimeInMs
	v8MaxTruocUTCMs = 8.64e15 + 864000000
	v8SmiMax        = math.MaxInt32 // Node x64 không nén con trỏ: Smi 31 bit có dấu
)

// NgayJS là new Date(s).getTime() của V8; ok=false khi NaN.
func NgayJS(s string, loc *time.Location) (int64, bool) {
	var out [8]float64
	if !v8Parse(donViUTF16(s), &out) {
		return 0, false
	}
	ngay := v8MakeDay(out[0], out[1], out[2])
	gio := out[3]*3600000 + out[4]*60000 + out[5]*1000 + out[6]
	d := ngay*86400000 + gio
	if math.IsNaN(d) {
		return 0, false
	}
	if math.IsNaN(out[7]) {
		if d < -v8MaxTruocUTCMs || d > v8MaxTruocUTCMs {
			return 0, false
		}
		d = float64(sangUTC(int64(d), loc))
	} else {
		d -= out[7] * 1000
	}
	if math.Abs(d) > v8MaxTimeMs {
		return 0, false
	}
	return int64(d), true
}

// sangUTC: DateCache::ToUTC — giờ treo tường (ms) ở loc ra UTC.
func sangUTC(ms int64, loc *time.Location) int64 {
	if loc == nil || loc == time.UTC {
		return ms
	}
	t := time.UnixMilli(ms).UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc).UnixMilli()
}

// v8MakeDay: MakeDay của V8 (date.cc), chia nguyên chặt về 0 như C++.
func v8MakeDay(year, month, date float64) float64 {
	if !(year >= -1000000 && year <= 1000000 && month >= -10000000 && month <= 10000000) || math.IsInf(date, 0) || math.IsNaN(date) {
		return math.NaN()
	}
	y, m := int64(year), int64(month)
	y += m / 12
	m %= 12
	if m < 0 {
		m += 12
		y--
	}
	const delta = 399999
	nenNgay := int64(365*(1970+delta) + (1970+delta)/4 - (1970+delta)/100 + (1970+delta)/400)
	tuNam := 365*(y+delta) + (y+delta)/4 - (y+delta)/100 + (y+delta)/400 - nenNgay
	if y%4 != 0 || (y%100 == 0 && y%400 != 0) {
		tuNam += [12]int64{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}[m]
	} else {
		tuNam += [12]int64{0, 31, 60, 91, 121, 152, 182, 213, 244, 274, 305, 335}[m]
	}
	return float64(tuNam-1) + date
}

func v8Between(x, lo, hi int) bool { return uint32(x-lo) <= uint32(hi-lo) }

// --- InputReader ---

type v8Doc struct {
	s   []uint16
	idx int
	ch  uint32
}

func (r *v8Doc) next() {
	if r.idx < len(r.s) {
		r.ch = uint32(r.s[r.idx])
	} else {
		r.ch = 0
	}
	r.idx++
}

func (r *v8Doc) laSo() bool { return r.ch >= '0' && r.ch <= '9' }

func (r *v8Doc) docSo() int {
	n, i := 0, 0
	for r.ch == '0' {
		r.next()
	}
	for r.laSo() {
		if i < v8SoChuSoToiDa {
			n = n*10 + int(r.ch-'0')
		}
		i++
		r.next()
	}
	return n
}

// laKhoangTrangV8: IsWhiteSpace của V8 (WhiteSpace ES, không gồm xuống dòng).
func laKhoangTrangV8(c uint32) bool {
	if c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029 {
		return false
	}
	return unicode.Is(bangKhoangTrang, rune(c))
}

func (r *v8Doc) docTu(pre *[3]uint32) int {
	n := 0
	for ; r.ch >= 'A' && !laKhoangTrangV8(r.ch); r.next() {
		if n < 3 {
			pre[n] = r.ch | 0x20
		}
		n++
	}
	return n
}

func (r *v8Doc) skip(c uint32) bool {
	if r.ch == c {
		r.next()
		return true
	}
	return false
}

func (r *v8Doc) boNgoac() bool {
	if r.ch != '(' {
		return false
	}
	can := 0
	for {
		if r.ch == ')' {
			can--
		} else if r.ch == '(' {
			can++
		}
		r.next()
		if !(can > 0 && r.ch != 0) {
			break
		}
	}
	return true
}

// --- DateToken ---

const (
	v8KwInvalid = iota
	v8KwThang
	v8KwMui
	v8KwTachGio
	v8KwAmPm
)

const (
	v8TagInvalid = -6
	v8TagUnknown = -5
	v8TagKhoang  = -4
	v8TagSo      = -3
	v8TagKyHieu  = -2
	v8TagHet     = -1
)

type v8Tok struct{ tag, dai, gt int }

func (t v8Tok) laSo() bool          { return t.tag == v8TagSo }
func (t v8Tok) laKyHieu(c int) bool { return t.tag == v8TagKyHieu && t.gt == c }
func (t v8Tok) laHet() bool         { return t.tag == v8TagHet }
func (t v8Tok) laKw() bool          { return t.tag >= 0 }
func (t v8Tok) laSoDai(n int) bool  { return t.tag == v8TagSo && t.dai == n }
func (t v8Tok) laDau() bool         { return t.tag == v8TagKyHieu && (t.gt == '-' || t.gt == '+') }
func (t v8Tok) dau() int            { return 44 - t.gt }
func (t v8Tok) laZ() bool           { return t.tag == v8KwMui && t.dai == 1 && t.gt == 0 }
func (t v8Tok) laKhoangTrang() bool { return t.tag == v8TagKhoang }
func (t v8Tok) laLoaiKw(k int) bool { return t.tag == k }

var v8TuKhoa = []struct {
	p    [3]uint32
	loai int
	gt   int
}{
	{[3]uint32{'j', 'a', 'n'}, v8KwThang, 1}, {[3]uint32{'f', 'e', 'b'}, v8KwThang, 2},
	{[3]uint32{'m', 'a', 'r'}, v8KwThang, 3}, {[3]uint32{'a', 'p', 'r'}, v8KwThang, 4},
	{[3]uint32{'m', 'a', 'y'}, v8KwThang, 5}, {[3]uint32{'j', 'u', 'n'}, v8KwThang, 6},
	{[3]uint32{'j', 'u', 'l'}, v8KwThang, 7}, {[3]uint32{'a', 'u', 'g'}, v8KwThang, 8},
	{[3]uint32{'s', 'e', 'p'}, v8KwThang, 9}, {[3]uint32{'o', 'c', 't'}, v8KwThang, 10},
	{[3]uint32{'n', 'o', 'v'}, v8KwThang, 11}, {[3]uint32{'d', 'e', 'c'}, v8KwThang, 12},
	{[3]uint32{'a', 'm', 0}, v8KwAmPm, 0}, {[3]uint32{'p', 'm', 0}, v8KwAmPm, 12},
	{[3]uint32{'u', 't', 0}, v8KwMui, 0}, {[3]uint32{'u', 't', 'c'}, v8KwMui, 0},
	{[3]uint32{'z', 0, 0}, v8KwMui, 0}, {[3]uint32{'g', 'm', 't'}, v8KwMui, 0},
	{[3]uint32{'c', 'd', 't'}, v8KwMui, -5}, {[3]uint32{'c', 's', 't'}, v8KwMui, -6},
	{[3]uint32{'e', 'd', 't'}, v8KwMui, -4}, {[3]uint32{'e', 's', 't'}, v8KwMui, -5},
	{[3]uint32{'m', 'd', 't'}, v8KwMui, -6}, {[3]uint32{'m', 's', 't'}, v8KwMui, -7},
	{[3]uint32{'p', 'd', 't'}, v8KwMui, -7}, {[3]uint32{'p', 's', 't'}, v8KwMui, -8},
	{[3]uint32{'t', 0, 0}, v8KwTachGio, 0},
}

func v8TraTu(pre [3]uint32, dai int) (int, int) {
	for _, k := range v8TuKhoa {
		if k.p == pre && (dai <= 3 || k.loai == v8KwThang) {
			return k.loai, k.gt
		}
	}
	return v8KwInvalid, 0
}

// --- Tokenizer ---

type v8Quet struct {
	in  *v8Doc
	toi v8Tok
}

func (q *v8Quet) scan() v8Tok {
	r := q.in
	truoc := r.idx
	if r.ch == 0 {
		return v8Tok{v8TagHet, 0, -1}
	}
	if r.laSo() {
		n := r.docSo()
		return v8Tok{v8TagSo, r.idx - truoc, n}
	}
	for _, c := range []uint32{':', '-', '+', '.', ')'} {
		if r.skip(c) {
			return v8Tok{v8TagKyHieu, 1, int(c)}
		}
	}
	if r.ch >= 'A' && !laKhoangTrangV8(r.ch) {
		var pre [3]uint32
		dai := r.docTu(&pre)
		loai, gt := v8TraTu(pre, dai)
		return v8Tok{loai, dai, gt}
	}
	if unicode.Is(bangKhoangTrang, rune(r.ch)) {
		r.next()
		return v8Tok{v8TagKhoang, r.idx - truoc, -1}
	}
	if r.boNgoac() {
		return v8Tok{v8TagUnknown, 1, -1}
	}
	r.next()
	return v8Tok{v8TagUnknown, 1, -1}
}

func (q *v8Quet) nextTok() v8Tok {
	t := q.toi
	q.toi = q.scan()
	return t
}

func (q *v8Quet) skipKyHieu(c int) bool {
	if q.toi.laKyHieu(c) {
		q.toi = q.scan()
		return true
	}
	return false
}

// --- Composers ---

type v8Mui struct{ dau, gio, phut int }

func (z *v8Mui) set(h int) {
	z.dau = 1
	if h < 0 {
		z.dau = -1
	}
	z.gio = h * z.dau
	z.phut = 0
}
func (z *v8Mui) setDau(d int) {
	if d < 0 {
		z.dau = -1
	} else {
		z.dau = 1
	}
}
func (z *v8Mui) dangCho(n int) bool {
	return z.gio != v8KhongCo && z.phut == v8KhongCo && v8Between(n, 0, 59)
}
func (z *v8Mui) laUTC() bool { return z.gio == 0 && z.phut == 0 }
func (z *v8Mui) rong() bool  { return z.gio == v8KhongCo }
func (z *v8Mui) ghi(out *[8]float64) bool {
	if z.dau != v8KhongCo {
		if z.gio == v8KhongCo {
			z.gio = 0
		}
		if z.phut == v8KhongCo {
			z.phut = 0
		}
		tong := uint32(z.gio)*3600 + uint32(z.phut)*60
		if tong > v8SmiMax {
			return false
		}
		t := int(int32(tong))
		if z.dau < 0 {
			t = -t
		}
		out[7] = float64(t)
	} else {
		out[7] = math.NaN()
	}
	return true
}

type v8Gio struct {
	c       [4]int
	i       int
	lechGio int
}

func (g *v8Gio) rong() bool { return g.i == 0 }
func (g *v8Gio) dangCho(n int) bool {
	return (g.i == 1 && v8Between(n, 0, 59)) || (g.i == 2 && v8Between(n, 0, 59)) || (g.i == 3 && v8Between(n, 0, 999))
}
func (g *v8Gio) them(n int) bool {
	if g.i < 4 {
		g.c[g.i] = n
		g.i++
		return true
	}
	return false
}
func (g *v8Gio) themCuoi(n int) bool {
	if !g.them(n) {
		return false
	}
	for g.i < 4 {
		g.c[g.i] = 0
		g.i++
	}
	return true
}
func (g *v8Gio) ghi(out *[8]float64) bool {
	for g.i < 4 {
		g.c[g.i] = 0
		g.i++
	}
	h, m, s, ms := g.c[0], g.c[1], g.c[2], g.c[3]
	if g.lechGio != v8KhongCo {
		if !v8Between(h, 0, 12) {
			return false
		}
		h %= 12
		h += g.lechGio
	}
	if !v8Between(h, 0, 23) || !v8Between(m, 0, 59) || !v8Between(s, 0, 59) || !v8Between(ms, 0, 999) {
		if h != 24 || m != 0 || s != 0 || ms != 0 {
			return false
		}
	}
	out[3], out[4], out[5], out[6] = float64(h), float64(m), float64(s), float64(ms)
	return true
}

type v8Ngay struct {
	c        [3]int
	i        int
	thangTen int
	iso      bool
}

func (d *v8Ngay) rong() bool { return d.i == 0 }
func (d *v8Ngay) them(n int) bool {
	if d.i < 3 {
		d.c[d.i] = n
		d.i++
		return true
	}
	return false
}
func v8LaThang(x int) bool { return v8Between(x, 1, 12) }
func v8LaNgay(x int) bool  { return v8Between(x, 1, 31) }
func (d *v8Ngay) ghi(out *[8]float64) bool {
	if d.i < 1 {
		return false
	}
	for d.i < 3 {
		d.c[d.i] = 1
		d.i++
	}
	nam, thang, ngay := 0, v8KhongCo, v8KhongCo
	if d.thangTen == v8KhongCo {
		if d.iso || (d.i == 3 && !v8LaNgay(d.c[0])) {
			nam, thang, ngay = d.c[0], d.c[1], d.c[2]
		} else {
			thang, ngay = d.c[0], d.c[1]
			if d.i == 3 {
				nam = d.c[2]
			}
		}
	} else {
		thang = d.thangTen
		if d.i == 1 {
			ngay = d.c[0]
		} else if !v8LaNgay(d.c[0]) {
			nam, ngay = d.c[0], d.c[1]
		} else {
			ngay, nam = d.c[0], d.c[1]
		}
	}
	if !d.iso {
		if v8Between(nam, 0, 49) {
			nam += 2000
		} else if v8Between(nam, 50, 99) {
			nam += 1900
		}
	}
	if nam < math.MinInt32 || nam > math.MaxInt32 || !v8LaThang(thang) || !v8LaNgay(ngay) {
		return false
	}
	out[0], out[1], out[2] = float64(nam), float64(thang-1), float64(ngay)
	return true
}

func v8Ms(t v8Tok) int {
	n, dai := t.gt, t.dai
	if dai < 3 {
		if dai == 1 {
			n *= 100
		} else if dai == 2 {
			n *= 10
		}
	} else if dai > 3 {
		if dai > v8SoChuSoToiDa {
			dai = v8SoChuSoToiDa
		}
		f := 1
		for {
			f *= 10
			dai--
			if dai <= 3 {
				break
			}
		}
		n /= f
	}
	return n
}

// --- Parse ---

func v8Parse(s []uint16, out *[8]float64) bool {
	in := &v8Doc{s: s}
	in.next()
	q := &v8Quet{in: in}
	q.toi = q.scan()
	tz := &v8Mui{dau: v8KhongCo, gio: v8KhongCo, phut: v8KhongCo}
	gio := &v8Gio{lechGio: v8KhongCo}
	ngay := &v8Ngay{thangTen: v8KhongCo}

	tok := v8ES5(q, ngay, gio, tz)
	if tok.tag == v8TagInvalid {
		return false
	}
	daDocSo := !ngay.rong()
	for ; !tok.laHet(); tok = q.nextTok() {
		switch {
		case tok.laSo():
			daDocSo = true
			n := tok.gt
			if q.skipKyHieu(':') {
				if q.skipKyHieu(':') {
					if !gio.rong() {
						return false
					}
					gio.them(n)
					gio.them(0)
				} else {
					if !gio.them(n) {
						return false
					}
					if q.toi.laKyHieu('.') {
						q.nextTok()
					}
				}
			} else if q.skipKyHieu('.') && gio.dangCho(n) {
				gio.them(n)
				if !q.toi.laSo() {
					return false
				}
				ms := v8Ms(q.nextTok())
				if ms < 0 {
					return false
				}
				gio.themCuoi(ms)
			} else if tz.dangCho(n) {
				tz.phut = n
			} else if gio.dangCho(n) {
				gio.themCuoi(n)
				p := q.toi
				if !p.laHet() && !p.laKhoangTrang() && !p.laZ() && !p.laDau() {
					return false
				}
			} else {
				if !ngay.them(n) {
					return false
				}
				q.skipKyHieu('-')
			}
		case tok.laKw():
			loai, gt := tok.tag, tok.gt
			if loai == v8KwAmPm && !gio.rong() {
				gio.lechGio = gt
			} else if loai == v8KwThang {
				ngay.thangTen = gt
				q.skipKyHieu('-')
			} else if loai == v8KwMui && daDocSo {
				tz.set(gt)
			} else {
				if daDocSo {
					return false
				}
				if q.toi.laSo() {
					return false
				}
			}
		case tok.laDau() && (tz.laUTC() || !gio.rong()):
			tz.setDau(tok.dau())
			n, dai := 0, 0
			if q.toi.laSo() {
				t := q.nextTok()
				dai, n = t.dai, t.gt
			}
			daDocSo = true
			if q.toi.laKyHieu(':') {
				tz.gio = n
				tz.phut = v8KhongCo
			} else if dai == 2 || dai == 1 {
				tz.gio, tz.phut = n, 0
			} else if dai == 4 || dai == 3 {
				tz.gio, tz.phut = n/100, n%100
			} else {
				return false
			}
		case (tok.laDau() || tok.laKyHieu(')')) && daDocSo:
			return false
		}
	}
	return ngay.ghi(out) && gio.ghi(out) && tz.ghi(out)
}

func v8ES5(q *v8Quet, ngay *v8Ngay, gio *v8Gio, tz *v8Mui) v8Tok {
	if q.toi.laDau() {
		dauTok := q.nextTok()
		if !q.toi.laSoDai(6) {
			return dauTok
		}
		dau := dauTok.dau()
		nam := q.nextTok().gt
		if dau < 0 && nam == 0 {
			return dauTok
		}
		ngay.them(dau * nam)
	} else if q.toi.laSoDai(4) {
		ngay.them(q.nextTok().gt)
	} else {
		return q.nextTok()
	}
	if q.skipKyHieu('-') {
		if !q.toi.laSoDai(2) || !v8LaThang(q.toi.gt) {
			return q.nextTok()
		}
		ngay.them(q.nextTok().gt)
		if q.skipKyHieu('-') {
			if !q.toi.laSoDai(2) || !v8LaNgay(q.toi.gt) {
				return q.nextTok()
			}
			ngay.them(q.nextTok().gt)
		}
	}
	invalid := v8Tok{v8TagInvalid, 0, -1}
	if !q.toi.laLoaiKw(v8KwTachGio) {
		if !q.toi.laHet() {
			return q.nextTok()
		}
	} else {
		q.nextTok()
		if !q.toi.laSoDai(2) || !v8Between(q.toi.gt, 0, 24) {
			return invalid
		}
		la24 := q.toi.gt == 24
		gio.them(q.nextTok().gt)
		if !q.skipKyHieu(':') {
			return invalid
		}
		if !q.toi.laSoDai(2) || !v8Between(q.toi.gt, 0, 59) || (la24 && q.toi.gt > 0) {
			return invalid
		}
		gio.them(q.nextTok().gt)
		if q.skipKyHieu(':') {
			if !q.toi.laSoDai(2) || !v8Between(q.toi.gt, 0, 59) || (la24 && q.toi.gt > 0) {
				return invalid
			}
			gio.them(q.nextTok().gt)
			if q.skipKyHieu('.') {
				if !q.toi.laSo() || (la24 && q.toi.gt > 0) {
					return invalid
				}
				gio.them(v8Ms(q.nextTok()))
			}
		}
		if q.toi.laZ() {
			q.nextTok()
			tz.set(0)
		} else if q.toi.laKyHieu('+') || q.toi.laKyHieu('-') {
			if q.nextTok().gt == '+' {
				tz.setDau(1)
			} else {
				tz.setDau(-1)
			}
			if q.toi.laSoDai(4) {
				hm := q.nextTok().gt
				h, m := hm/100, hm%100
				if !v8Between(h, 0, 23) || !v8Between(m, 0, 59) {
					return invalid
				}
				tz.gio, tz.phut = h, m
			} else {
				if !q.toi.laSoDai(2) || !v8Between(q.toi.gt, 0, 23) {
					return invalid
				}
				tz.gio = q.nextTok().gt
				if !q.skipKyHieu(':') {
					return invalid
				}
				if !q.toi.laSoDai(2) || !v8Between(q.toi.gt, 0, 59) {
					return invalid
				}
				tz.phut = q.nextTok().gt
			}
		}
		if !q.toi.laHet() {
			return invalid
		}
	}
	if tz.rong() && gio.rong() {
		tz.set(0)
	}
	ngay.iso = true
	return v8Tok{v8TagHet, 0, -1}
}

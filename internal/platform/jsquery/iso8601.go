package jsquery

import "unicode"

// iso8601.go: isISO8601 của validator 13.15.35 (lib/isISO8601.js) với options
// mặc định {} — mà @IsDateString() không tham số của class-validator 0.14.4
// gọi (lát 3f, DTO voucher). Regex gốc (không cờ, chạy trên đơn vị UTF-16):
//
//	^([\+-]?\d{4}(?!\d{2}\b))((-?)((0[1-9]|1[0-2])(\3([12]\d|0[1-9]|3[01]))?|
//	W([0-4]\d|5[0-3])(-?[1-7])?|(00[1-9]|0[1-9]\d|[12]\d{2}|3([0-5]\d|6[1-6])))
//	([T\s]((([01]\d|2[0-3])((:?)[0-5]\d)?|24:?00)([\.,]\d+(?!:))?)?
//	(\17[0-5]\d([\.,]\d+)?)?([zZ]|([\+-])([01]\d|2[0-3]):?([0-5]\d)?)?)?)?$
//
// RE2 của Go không có lookahead lẫn backreference, nên đây là bộ khớp quay lui
// viết tay theo đúng cấu trúc regex: mỗi phần tử nhận vị trí i và continuation
// k, thử các lựa chọn theo thứ tự ưu tiên của JS (tham lam trước, nhánh trái
// trước). \3 và \17 đọc nhóm bắt đã ghi; nhóm 17 KHÔNG tham gia (không có phút,
// hay nhánh 24:?00) thì \17 khớp rỗng như JS. \d là ASCII, \s là 25 khoảng
// trắng của JS (bangKhoangTrang), \b là biên từ ASCII ([A-Za-z0-9_]). Không bật
// strict nên không kiểm ngày có thật (2026-02-31 qua). Corpus
// testdata/iso8601-v8.jsonl (scripts/probe/p-ngay-v8.mjs) khoá từng chuỗi.

// LaISO8601 là isISO8601(str) của validator trên chuỗi u (đơn vị UTF-16).
func LaISO8601(u []uint16) bool {
	m := khopISO{u: u}
	return m.chay()
}

type khopISO struct {
	u []uint16
	// nhom3: ký tự '-' (1) hay rỗng (0) của nhóm 3.
	nhom3 int
	// nhom17: -1 = không tham gia; 0 = rỗng; 1 = ':'.
	nhom17 int
}

type tiep func(i int) bool

func (m *khopISO) so(i int) bool { return i < len(m.u) && m.u[i] >= '0' && m.u[i] <= '9' }

func (m *khopISO) la(i int, c uint16) bool { return i < len(m.u) && m.u[i] == c }

func (m *khopISO) trong(i int, lo, hi uint16) bool {
	return i < len(m.u) && m.u[i] >= lo && m.u[i] <= hi
}

func (m *khopISO) chuTu(i int) bool {
	if i < 0 || i >= len(m.u) {
		return false
	}
	c := m.u[i]
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// bienTu: \b tại vị trí i.
func (m *khopISO) bienTu(i int) bool { return m.chuTu(i-1) != m.chuTu(i) }

func (m *khopISO) chay() bool {
	return m.nam(0, func(i int) bool {
		// nhóm 2 tuỳ chọn (tham lam): thử có trước.
		if m.nhom2(i, func(j int) bool { return j == len(m.u) }) {
			return true
		}
		return i == len(m.u)
	})
}

// nam: [\+-]?\d{4}(?!\d{2}\b).
func (m *khopISO) nam(i int, k tiep) bool {
	thu := func(j int) bool {
		for n := 0; n < 4; n++ {
			if !m.so(j + n) {
				return false
			}
		}
		j += 4
		if m.so(j) && m.so(j+1) && m.bienTu(j+2) {
			return false
		}
		return k(j)
	}
	if m.la(i, '+') || m.la(i, '-') {
		if thu(i + 1) {
			return true
		}
	}
	return thu(i)
}

// nhom2: (-?)(ngày)(thời gian)?.
func (m *khopISO) nhom2(i int, k tiep) bool {
	sau := func(j int) bool {
		if m.nhom12(j, k) {
			return true
		}
		return k(j)
	}
	if m.la(i, '-') {
		m.nhom3 = 1
		if m.nhom4(i+1, sau) {
			return true
		}
	}
	m.nhom3 = 0
	return m.nhom4(i, sau)
}

// nhom4: tháng(\3 ngày)? | W tuần (-?[1-7])? | ngày thứ tự.
func (m *khopISO) nhom4(i int, k tiep) bool {
	// (0[1-9]|1[0-2])
	thang := -1
	if m.la(i, '0') && m.trong(i+1, '1', '9') || m.la(i, '1') && m.trong(i+1, '0', '2') {
		thang = i + 2
	}
	if thang >= 0 {
		// (\3([12]\d|0[1-9]|3[01]))? — tham lam.
		j := thang
		if m.nhom3 == 1 {
			if m.la(j, '-') {
				j++
			} else {
				j = -1
			}
		}
		if j >= 0 && (m.trong(j, '1', '2') && m.so(j+1) || m.la(j, '0') && m.trong(j+1, '1', '9') || m.la(j, '3') && m.trong(j+1, '0', '1')) {
			if k(j + 2) {
				return true
			}
		}
		if k(thang) {
			return true
		}
	}
	// W([0-4]\d|5[0-3])(-?[1-7])?
	if m.la(i, 'W') && (m.trong(i+1, '0', '4') && m.so(i+2) || m.la(i+1, '5') && m.trong(i+2, '0', '3')) {
		j := i + 3
		if m.la(j, '-') && m.trong(j+1, '1', '7') {
			if k(j + 2) {
				return true
			}
		}
		if m.trong(j, '1', '7') {
			if k(j + 1) {
				return true
			}
		}
		if k(j) {
			return true
		}
	}
	// (00[1-9]|0[1-9]\d|[12]\d{2}|3([0-5]\d|6[1-6]))
	if m.la(i, '0') && m.la(i+1, '0') && m.trong(i+2, '1', '9') ||
		m.la(i, '0') && m.trong(i+1, '1', '9') && m.so(i+2) ||
		m.trong(i, '1', '2') && m.so(i+1) && m.so(i+2) ||
		m.la(i, '3') && (m.trong(i+1, '0', '5') && m.so(i+2) || m.la(i+1, '6') && m.trong(i+2, '1', '6')) {
		if k(i + 3) {
			return true
		}
	}
	return false
}

// laKhoangTrang: \s của JS trên một đơn vị UTF-16 (mọi khoảng trắng của JS đều
// trong BMP).
func laKhoangTrang(c uint16) bool { return unicode.Is(bangKhoangTrang, rune(c)) }

// nhom12: [T\s](giờ(phân số)?)?(\17 giây(phân số)?)?(múi)?.
func (m *khopISO) nhom12(i int, k tiep) bool {
	if !(m.la(i, 'T') || i < len(m.u) && laKhoangTrang(m.u[i])) {
		return false
	}
	i++
	luu := m.nhom17
	sauGio := func(j int) bool {
		return m.giay(j, func(j2 int) bool {
			return m.mui(j2, k)
		})
	}
	if m.nhom13(i, sauGio) {
		return true
	}
	m.nhom17 = -1
	r := sauGio(i)
	if !r {
		m.nhom17 = luu
	}
	return r
}

// nhom13: (([01]\d|2[0-3])((:?)[0-5]\d)?|24:?00)([\.,]\d+(?!:))?.
func (m *khopISO) nhom13(i int, k tiep) bool {
	sauGioPhut := func(j int) bool {
		if m.phanSo(j, true, k) {
			return true
		}
		return k(j)
	}
	if m.la(i, '0') && m.so(i+1) || m.la(i, '1') && m.so(i+1) || m.la(i, '2') && m.trong(i+1, '0', '3') {
		j := i + 2
		// ((:?)[0-5]\d)? — tham lam; (:?) thử ':' trước.
		if m.la(j, ':') && m.trong(j+1, '0', '5') && m.so(j+2) {
			m.nhom17 = 1
			if sauGioPhut(j + 3) {
				return true
			}
		}
		if m.trong(j, '0', '5') && m.so(j+1) {
			m.nhom17 = 0
			if sauGioPhut(j + 2) {
				return true
			}
		}
		m.nhom17 = -1
		if sauGioPhut(j) {
			return true
		}
	}
	if m.la(i, '2') && m.la(i+1, '4') {
		m.nhom17 = -1
		if m.la(i+2, ':') && m.la(i+3, '0') && m.la(i+4, '0') {
			if sauGioPhut(i + 5) {
				return true
			}
		}
		if m.la(i+2, '0') && m.la(i+3, '0') {
			if sauGioPhut(i + 4) {
				return true
			}
		}
	}
	return false
}

// phanSo: [\.,]\d+ (tham lam, quay lui), kèm (?!:) khi camHaiCham.
func (m *khopISO) phanSo(i int, camHaiCham bool, k tiep) bool {
	if !(m.la(i, '.') || m.la(i, ',')) || !m.so(i+1) {
		return false
	}
	het := i + 1
	for m.so(het) {
		het++
	}
	for j := het; j > i+1; j-- {
		if camHaiCham && m.la(j, ':') {
			continue
		}
		if k(j) {
			return true
		}
	}
	return false
}

// giay: (\17[0-5]\d([\.,]\d+)?)? — tham lam.
func (m *khopISO) giay(i int, k tiep) bool {
	j := i
	if m.nhom17 == 1 {
		if m.la(j, ':') {
			j++
		} else {
			j = -1
		}
	}
	if j >= 0 && m.trong(j, '0', '5') && m.so(j+1) {
		if m.phanSo(j+2, false, k) {
			return true
		}
		if k(j + 2) {
			return true
		}
	}
	return k(i)
}

// mui: ([zZ]|([\+-])([01]\d|2[0-3]):?([0-5]\d)?)? — tham lam.
func (m *khopISO) mui(i int, k tiep) bool {
	if m.la(i, 'z') || m.la(i, 'Z') {
		if k(i + 1) {
			return true
		}
	}
	if (m.la(i, '+') || m.la(i, '-')) && (m.trong(i+1, '0', '1') && m.so(i+2) || m.la(i+1, '2') && m.trong(i+2, '0', '3')) {
		j := i + 3
		phut := func(j int) bool {
			if m.trong(j, '0', '5') && m.so(j+1) {
				if k(j + 2) {
					return true
				}
			}
			return k(j)
		}
		if m.la(j, ':') {
			if phut(j + 1) {
				return true
			}
		}
		if phut(j) {
			return true
		}
	}
	return k(i)
}

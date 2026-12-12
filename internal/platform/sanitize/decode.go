package sanitize

import (
	"encoding/base64"
	"math"
	"unicode/utf16"
)

// Port từng dòng EntityDecoder của entities@7.0.1 (dist/esm/decode.js), chỉ
// phần HTML mà htmlparser2 dùng. Giữ nguyên cả các chỗ lệch chuẩn HTML5
// (vd thực thể thiếu dấu chấm phẩy trong thuộc tính) vì đầu ra phải khớp byte
// với Nest.

var htmlDecodeTree = mustDecodeTree(htmlDecodeTreeB64)

func mustDecodeTree(b64 string) []uint16 {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		panic("sanitize: bảng thực thể hỏng: " + err.Error())
	}
	n := len(raw) &^ 1
	out := make([]uint16, n/2)
	for i, j := 0, 0; i < n; i, j = i+2, j+1 {
		out[j] = uint16(raw[i]) | uint16(raw[i+1])<<8
	}
	return out
}

const (
	flagValueLength  = 0xC000
	flag13           = 0x2000
	flagBranchLength = 0x1F80
	flagJumpTable    = 0x7F
)

type decodingMode int

const (
	modeLegacy decodingMode = iota
	modeStrict
	modeAttribute
)

type decoderState int

const (
	dsEntityStart decoderState = iota
	dsNumericStart
	dsNumericDecimal
	dsNumericHex
	dsNamedEntity
)

type entityDecoder struct {
	tree        []uint16
	emit        func(s string, consumed int)
	state       decoderState
	consumed    int
	result      int
	treeIndex   int
	excess      int
	mode        decodingMode
	runConsumed int
}

func (d *entityDecoder) startEntity(mode decodingMode) {
	d.mode = mode
	d.state = dsEntityStart
	d.result = 0
	d.treeIndex = 0
	d.excess = 1
	d.consumed = 1
	d.runConsumed = 0
}

func charAt(s string, i int) int {
	if i < 0 || i >= len(s) {
		return -1 // JS charCodeAt ngoài biên = NaN: không khớp gì
	}
	return int(s[i])
}

func isNumber(c int) bool { return c >= '0' && c <= '9' }
func isHexChar(c int) bool {
	return (c >= 'A' && c <= 'F') || (c >= 'a' && c <= 'f')
}
func isASCIIAlnum(c int) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || isNumber(c)
}
func isEntityInAttributeInvalidEnd(c int) bool { return c == '=' || isASCIIAlnum(c) }

func (d *entityDecoder) write(input string, offset int) int {
	switch d.state {
	case dsEntityStart:
		if charAt(input, offset) == '#' {
			d.state = dsNumericStart
			d.consumed++
			return d.stateNumericStart(input, offset+1)
		}
		d.state = dsNamedEntity
		return d.stateNamedEntity(input, offset)
	case dsNumericStart:
		return d.stateNumericStart(input, offset)
	case dsNumericDecimal:
		return d.stateNumericDecimal(input, offset)
	case dsNumericHex:
		return d.stateNumericHex(input, offset)
	default:
		return d.stateNamedEntity(input, offset)
	}
}

func (d *entityDecoder) stateNumericStart(input string, offset int) int {
	if offset >= len(input) {
		return -1
	}
	if charAt(input, offset)|0x20 == 'x' {
		d.state = dsNumericHex
		d.consumed++
		return d.stateNumericHex(input, offset+1)
	}
	d.state = dsNumericDecimal
	return d.stateNumericDecimal(input, offset)
}

// Giữ result không vượt quá mức đủ để biết là > 0x10FFFF (JS dùng double,
// không tràn; Go int có thể tràn nên chặn trần).
func capCP(v int) int {
	if v > 0x10FFFF {
		return 0x110000
	}
	return v
}

func (d *entityDecoder) stateNumericHex(input string, offset int) int {
	for offset < len(input) {
		c := int(input[offset])
		if isNumber(c) || isHexChar(c) {
			var digit int
			if c <= '9' {
				digit = c - '0'
			} else {
				digit = (c | 0x20) - 'a' + 10
			}
			d.result = capCP(d.result*16 + digit)
			d.consumed++
			offset++
		} else {
			return d.emitNumericEntity(c, 3)
		}
	}
	return -1
}

func (d *entityDecoder) stateNumericDecimal(input string, offset int) int {
	for offset < len(input) {
		c := int(input[offset])
		if isNumber(c) {
			d.result = capCP(d.result*10 + (c - '0'))
			d.consumed++
			offset++
		} else {
			return d.emitNumericEntity(c, 2)
		}
	}
	return -1
}

var c1Replace = map[int]int{
	0: 65533, 128: 8364, 130: 8218, 131: 402, 132: 8222, 133: 8230, 134: 8224,
	135: 8225, 136: 710, 137: 8240, 138: 352, 139: 8249, 140: 338, 142: 381,
	145: 8216, 146: 8217, 147: 8220, 148: 8221, 149: 8226, 150: 8211, 151: 8212,
	152: 732, 153: 8482, 154: 353, 155: 8250, 156: 339, 158: 382, 159: 376,
}

func replaceCodePoint(cp int) int {
	if (cp >= 0xD800 && cp <= 0xDFFF) || cp > 0x10FFFF {
		return 65533
	}
	if r, ok := c1Replace[cp]; ok {
		return r
	}
	return cp
}

func (d *entityDecoder) emitNumericEntity(lastCp, expectedLength int) int {
	if d.consumed <= expectedLength {
		return 0
	}
	if lastCp == ';' {
		d.consumed++
	} else if d.mode == modeStrict {
		return 0
	}
	d.emit(string(rune(replaceCodePoint(d.result))), d.consumed)
	return d.consumed
}

// Bảng trie đọc theo kiểu JS: chỉ số ngoài biên (hoặc NaN) trả undefined. Có
// những nhánh của EntityDecoder đọc ra ngoài bảng (vd "&Pi&" khi nút giá trị
// được hiểu nhầm thành bảng nhảy) và JS cứ thế chạy tiếp với undefined/NaN; ta
// mô phỏng: undefined = -1, NaN = nanIdx.
const nanIdx = math.MinInt

func (d *entityDecoder) rd(i int) int {
	if i == nanIdx || i < 0 || i >= len(d.tree) {
		return -1
	}
	return int(d.tree[i])
}

// band = (x & mask) với undefined & mask = 0.
func band(x, mask int) int {
	if x < 0 {
		return 0
	}
	return x & mask
}

func addIdx(i, k int) int {
	if i == nanIdx {
		return nanIdx
	}
	return i + k
}

func (d *entityDecoder) stateNamedEntity(input string, offset int) int {
	current := d.rd(d.treeIndex)
	valueLength := band(current, flagValueLength) >> 14

	for offset < len(input) {
		if valueLength == 0 && band(current, flag13) != 0 {
			runLength := band(current, flagBranchLength) >> 7
			if d.runConsumed == 0 {
				firstChar := band(current, flagJumpTable)
				if charAt(input, offset) != firstChar {
					if d.result == 0 {
						return 0
					}
					return d.emitNotTerminatedNamedEntity()
				}
				offset++
				d.excess++
				d.runConsumed++
			}
			for d.runConsumed < runLength {
				if offset >= len(input) {
					return -1
				}
				idx := d.runConsumed - 1
				packed := d.rd(addIdx(d.treeIndex, 1+(idx>>1)))
				var expected int
				if idx%2 == 0 {
					expected = band(packed, 0xff)
				} else {
					expected = band(packed, 0xffff) >> 8 & 0xff
				}
				if charAt(input, offset) != expected {
					d.runConsumed = 0
					if d.result == 0 {
						return 0
					}
					return d.emitNotTerminatedNamedEntity()
				}
				offset++
				d.excess++
				d.runConsumed++
			}
			d.runConsumed = 0
			d.treeIndex = addIdx(d.treeIndex, 1+(runLength>>1))
			current = d.rd(d.treeIndex)
			valueLength = band(current, flagValueLength) >> 14
		}

		if offset >= len(input) {
			break
		}
		c := int(input[offset])

		if c == ';' && valueLength != 0 && band(current, flag13) != 0 {
			return d.emitNamedEntityData(d.treeIndex, valueLength, d.consumed+d.excess)
		}

		step := valueLength
		if step < 1 {
			step = 1
		}
		d.treeIndex = d.determineBranch(current, addIdx(d.treeIndex, step), c)
		if d.treeIndex < 0 && d.treeIndex != nanIdx {
			if d.result == 0 || (d.mode == modeAttribute && (valueLength == 0 || isEntityInAttributeInvalidEnd(c))) {
				return 0
			}
			return d.emitNotTerminatedNamedEntity()
		}

		current = d.rd(d.treeIndex)
		valueLength = band(current, flagValueLength) >> 14

		if valueLength != 0 {
			if c == ';' {
				return d.emitNamedEntityData(d.treeIndex, valueLength, d.consumed+d.excess)
			}
			if d.mode != modeStrict && band(current, flag13) == 0 {
				d.result = d.treeIndex
				d.consumed += d.excess
				d.excess = 0
			}
		}
		offset++
		d.excess++
	}
	return -1
}

func (d *entityDecoder) emitNotTerminatedNamedEntity() int {
	valueLength := band(d.rd(d.result), flagValueLength) >> 14
	d.emitNamedEntityData(d.result, valueLength, d.consumed)
	return d.consumed
}

func (d *entityDecoder) emitNamedEntityData(result, valueLength, consumed int) int {
	var units []uint16
	if valueLength == 1 {
		units = []uint16{uint16(band(d.rd(result), ^(flagValueLength | flag13)))}
	} else {
		units = []uint16{uint16(band(d.rd(addIdx(result, 1)), 0xffff))}
	}
	if valueLength == 3 {
		units = append(units, uint16(band(d.rd(addIdx(result, 2)), 0xffff)))
	}
	d.emit(string(utf16.Decode(units)), consumed)
	return consumed
}

func (d *entityDecoder) end() int {
	switch d.state {
	case dsNamedEntity:
		if d.result != 0 && (d.mode != modeAttribute || d.result == d.treeIndex) {
			return d.emitNotTerminatedNamedEntity()
		}
		return 0
	case dsNumericDecimal:
		return d.emitNumericEntity(0, 2)
	case dsNumericHex:
		return d.emitNumericEntity(0, 3)
	default:
		return 0
	}
}

func (d *entityDecoder) determineBranch(current, nodeIndex, c int) int {
	branchCount := band(current, flagBranchLength) >> 7
	jumpOffset := band(current, flagJumpTable)

	if branchCount == 0 {
		if jumpOffset != 0 && c == jumpOffset {
			return nodeIndex
		}
		return -1
	}
	if jumpOffset != 0 {
		v := c - jumpOffset
		if v < 0 || v >= branchCount {
			return -1
		}
		t := d.rd(addIdx(nodeIndex, v))
		if t < 0 {
			return nanIdx // undefined - 1 = NaN
		}
		return t - 1
	}
	packedKeySlots := (branchCount + 1) >> 1
	lo, hi := 0, branchCount-1
	for lo <= hi {
		mid := (lo + hi) >> 1
		slot := mid >> 1
		packed := band(d.rd(addIdx(nodeIndex, slot)), 0xffff)
		midKey := (packed >> ((mid & 1) * 8)) & 0xff
		switch {
		case midKey < c:
			lo = mid + 1
		case midKey > c:
			hi = mid - 1
		default:
			t := d.rd(addIdx(nodeIndex, packedKeySlots+mid))
			if t < 0 {
				return nanIdx
			}
			return t
		}
	}
	return -1
}

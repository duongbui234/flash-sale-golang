package review

import (
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Port ProfanityService (review/services/profanity.service.ts) cùng hai
// wordlist của nó (review/profanity/wordlist.{vi,en}.json — chép nguyên, thứ tự
// heavy = vi rồi en, mild = vi rồi en như onModuleInit).
var (
	tuNang = []string{"địt", "đụ", "lồn", "cặc", "buồi", "đéo", "chó chết", "fuck", "shit", "bitch", "cunt", "asshole"}
	tuNhe  = []string{"ngu", "đần", "óc chó", "thằng", "con đĩ", "damn", "crap", "idiot", "stupid", "dumb"}
)

const (
	nguongNang = 1 // HEAVY_THRESHOLD
	nguongNhe  = 3 // MILD_THRESHOLD
)

// trungTu là một hit {word, severity} (thứ tự key như object literal của Nest).
type trungTu struct {
	Word     string `json:"word"`
	Severity string `json:"severity"`
}

// ketQuaQuet là ScanResult.
type ketQuaQuet struct {
	Hits  []trungTu
	Score int
	CanCo bool // shouldFlag
}

// quet = scan(text): rỗng ⇒ không hit; còn lại NFC rồi toLowerCase, mỗi từ
// thử regex `(?:^|[^\p{L}\p{N}])(từ)(?=$|[^\p{L}\p{N}])` cờ "iu" (so khớp
// theo simple case folding). RE2 không có lookahead nên so tay (khop).
func quet(text string) ketQuaQuet {
	var kq ketQuaQuet
	if text == "" {
		return kq
	}
	r := chuThuongJS(norm.NFC.String(text))
	nang, nhe := 0, 0
	for _, w := range tuNang {
		if khop(r, []rune(w)) {
			kq.Hits = append(kq.Hits, trungTu{w, "heavy"})
			nang++
		}
	}
	for _, w := range tuNhe {
		if khop(r, []rune(w)) {
			kq.Hits = append(kq.Hits, trungTu{w, "mild"})
			nhe++
		}
	}
	kq.Score = nang*3 + nhe
	kq.CanCo = nang >= nguongNang || nhe >= nguongNhe
	return kq
}

// khongPhaiChu đánh dấu byte không giải được (vd surrogate lẻ dạng WTF-8):
// không là \p{L} hay \p{N}, như surrogate lẻ của JS.
const khongPhaiChu rune = -1

// chuThuongJS là String.prototype.toLowerCase (không locale) trên chuỗi
// WTF-8, trả dãy code point: unicode.ToLower từng rune, trừ U+0130 (İ) mà
// SpecialCasing đổi thành "i̇" (i + U+0307). Σ cuối từ của JS ra ς, Go ra σ:
// cả hai là chữ và không từ nào chứa sigma nên kết quả quét như nhau.
func chuThuongJS(s string) []rune {
	ra := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		c, n := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && n <= 1 {
			ra = append(ra, khongPhaiChu)
			i++
			continue
		}
		i += n
		if c == 'İ' {
			ra = append(ra, 'i', '̇')
			continue
		}
		ra = append(ra, unicode.ToLower(c))
	}
	return ra
}

func laChuSo(c rune) bool { return c >= 0 && (unicode.IsLetter(c) || unicode.IsNumber(c)) }

// khop: tồn tại vị trí i mà w khớp r[i:] (so theo simple case folding như cờ
// "iu"), trước nó là đầu chuỗi hay ký tự không phải chữ/số, sau nó là cuối
// chuỗi hay ký tự không phải chữ/số.
func khop(r, w []rune) bool {
	for i := 0; i+len(w) <= len(r); i++ {
		if i > 0 && laChuSo(r[i-1]) {
			continue
		}
		j := i + len(w)
		if j < len(r) && laChuSo(r[j]) {
			continue
		}
		dung := true
		for k, c := range w {
			if !cungFold(r[i+k], c) {
				dung = false
				break
			}
		}
		if dung {
			return true
		}
	}
	return false
}

// cungFold: a và b cùng lớp simple case folding (Canonicalize của RegExp cờ
// u+i so theo CaseFolding C+S).
func cungFold(a, b rune) bool {
	if a == b {
		return true
	}
	if a < 0 || b < 0 {
		return false
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

// internal/iam/auth/dem.go
package auth

import (
	"context"
	"errors"
	"math"
	"unicode/utf8"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Bộ đếm login_attempts (spec SP2 §6.2, §12.1 M8; A12) — port nguyên
// AuthService.login (auth.service.ts:74-133). Key là
// redis.Keys.LoginAttemptsEmail(email nguyên văn, NB-041) và
// redis.Keys.LoginAttemptsIP(audit.Nguon.IP: chuỗi latin1 của Node, ID-005).
// Mọi lệnh là lệnh RỜI, chờ xong mới gửi lệnh sau: không pipeline, không MULTI,
// không Lua (A18).
const (
	// nguongDemEmail, nguongDemIP: khoá khi parseInt(giá trị) ≥ ngưỡng
	// (auth.service.ts:81-82).
	nguongDemEmail = 5
	nguongDemIP    = 20
	// hanDemEmail, hanDemIP: số giây của EXPIRE khi INCR = 1 (:128, :131 —
	// 15 * 60, 60 * 60), gửi dạng chuỗi như ioredis.
	hanDemEmail = "900"
	hanDemIP    = "3600"
)

// docDem = `Promise.all([get(emailKey), get(ipKey)])` rồi hai phép khoá
// (auth.service.ts:80-82): GET email rồi GET ip, hai lệnh rời, tuần tự, đúng
// thứ tự trên dây như Nest (hai lệnh liền nhau trên một kết nối). Lệnh hai vẫn
// gửi khi lệnh một lỗi; lỗi xét sau khi cả hai trả, lỗi của lệnh một thắng
// (Promise.all bị từ chối bởi lời hứa trả lời trước, mà trả lời về theo thứ tự
// gửi). Key vắng ⇒ không khoá.
//
// Cái giá của tuần tự (đã chấp nhận, spec M8): ioredis gửi hai GET liền nhau
// rồi chờ cả hai trả (một vòng), Go chờ GET email xong mới gửi GET ip — thêm
// một RTT mỗi login. Khi Redis sập hay treo, GET ip còn chờ hết hạn (dial,
// đọc, thử lại của go-redis) của riêng nó sau khi GET email đã lỗi, nên thời
// gian tới 500 dài gấp đôi một lệnh (ID-008 đã ghi Go/Nest khác độ trễ khi
// Redis sập; status, thân không đổi).
func (s *service) docDem(ctx context.Context, keyEmail, keyIP string) (khoaEmail, khoaIP bool, err error) {
	vEmail, errEmail := s.rdb.Get(ctx, keyEmail).Result()
	vIP, errIP := s.rdb.Get(ctx, keyIP).Result()
	if errEmail != nil && !errors.Is(errEmail, goredis.Nil) {
		return false, false, errEmail
	}
	if errIP != nil && !errors.Is(errIP, goredis.Nil) {
		return false, false, errIP
	}
	return khoaDem(vEmail, nguongDemEmail), khoaDem(vIP, nguongDemIP), nil
}

// khoaDem = `!!v && parseInt(v) >= nguong`: v rỗng (hay key vắng: go-redis
// trả "") ⇒ false; parseInt ra NaN ⇒ false.
func khoaDem(v string, nguong float64) bool {
	n, ok := parseIntJS(v)
	return v != "" && ok && n >= nguong
}

// tangDem = incrementLoginAttempts (auth.service.ts:126-133): INCR email; kết
// quả = 1 ⇒ EXPIRE email 900; INCR ip; = 1 ⇒ EXPIRE ip 3600. Lỗi ở lệnh nào
// trả ngay ở đó, lệnh sau không gửi (NB-042: INCR rồi EXPIRE không nguyên tử —
// EXPIRE lỗi thì key sống mãi; port nguyên). INCR trên giá trị không phải số
// nguyên ⇒ lỗi Redis ⇒ 500.
func (s *service) tangDem(ctx context.Context, keyEmail, keyIP string) error {
	for _, k := range [2]struct{ key, han string }{{keyEmail, hanDemEmail}, {keyIP, hanDemIP}} {
		n, err := s.rdb.Incr(ctx, k.key).Result()
		if err != nil {
			return err
		}
		if n == 1 {
			if err := s.rdb.Do(ctx, "EXPIRE", k.key, k.han).Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

// xoaDem = `redisClient.del(emailKey, ipKey)` (auth.service.ts:112): MỘT lệnh
// DEL hai key của request này.
func (s *service) xoaDem(ctx context.Context, keyEmail, keyIP string) error {
	return s.rdb.Del(ctx, keyEmail, keyIP).Err()
}

// parseIntJS là parseInt(s) của JS gọi KHÔNG radix (ECMAScript §19.2.5, V8 của
// Node v24.15.0) trên giá trị GET trả. Redis giữ byte, ioredis giải UTF-8:
// byte hỏng thành U+FFFD; ở đây mỗi byte hỏng là một rune lỗi — cùng không
// phải khoảng trắng, không phải chữ số, nên cùng kết quả.
//  1. Bỏ khoảng trắng đầu theo jsquery.KhoangTrangJS (StrWhiteSpaceChar: 25
//     code point, gồm NBSP, BOM, U+2028; probe p-login-dem.mjs quét lại).
//  2. Một dấu '+' hay '-'.
//  3. "0x"/"0X" ⇒ cơ số 16; không thì 10 ("010" là 10, "0b1" là 0, "1e3" là 1).
//  4. Đọc chữ số của cơ số tới ký tự hỏng đầu tiên; không có chữ số nào ⇒ NaN
//     (false): "", "abc", "0x", "+", "- 5".
//  5. Giá trị = jsquery.ToNumber của phần chữ số (thập phân: làm tròn đúng như
//     Strtod của V8; cơ số 16: gần nhất, hoà thì chẵn; tràn ⇒ +Inf), rồi áp
//     dấu.
func parseIntJS(s string) (float64, bool) {
	i := 0
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !jsquery.KhoangTrangJS(r) {
			break
		}
		i += n
	}
	am := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		am = s[i] == '-'
		i++
	}
	coSo := 10
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		coSo = 16
		i += 2
	}
	dau := i
	for i < len(s) && chuSoDem(s[i], coSo) {
		i++
	}
	if i == dau {
		return math.NaN(), false
	}
	so := s[dau:i]
	if coSo == 16 {
		so = "0x" + so
	}
	v := jsquery.ToNumber(so)
	if am {
		v = -v
	}
	return v, true
}

// chuSoDem: c là chữ số ASCII của cơ số coSo (10 hay 16, chữ hoa hay thường).
func chuSoDem(c byte, coSo int) bool {
	switch {
	case '0' <= c && c <= '9':
		return true
	case coSo == 16 && ('a' <= c && c <= 'f' || 'A' <= c && c <= 'F'):
		return true
	}
	return false
}

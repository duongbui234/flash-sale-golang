// internal/iam/auth/matkhau.go
//
// Băm và so mật khẩu như bcrypt 6.0.0 (native) của NestJS (spec SP2 §6.1,
// §12.1 M7; A11; NB-040). Corpus testdata/bcrypt-node.jsonl do
// scripts/probe/p-bcrypt.mjs sinh từ bcrypt của repo Nest khoá cả hai chiều.
package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// toiDaMatKhauBcrypt: bcrypt chỉ dùng 72 byte đầu của mật khẩu. Node (chữ
// phụ b) cắt im lặng; x/crypto GenerateFromPassword trả ErrPasswordTooLong khi
// dài hơn, và hiện không kiểm độ dài khi so — cắt trước ở cả hai đường để
// không phụ thuộc điều đó. Mật khẩu qua DTO luôn là ASCII (lớp
// [A-Za-z0-9@$!%*?&], spec §5.3) nên cắt byte không chạm ranh giới rune; Node
// cũng cắt theo byte UTF-8.
const toiDaMatKhauBcrypt = 72

// costDummy: cost của hash dummy, CỐ ĐỊNH 12 như DUMMY_HASH của Nest
// (auth.service.ts:15), không theo BCRYPT_ROUNDS (spec §6.1, A11).
const costDummy = 12

// maBcrypt là base64 của bcrypt (bảng mã "./A–Za–z0–9", không đệm), chế độ
// Strict: 22 ký tự muối giải ra đúng 16 byte và 4 bit thừa phải bằng 0 — tức
// là muối ở dạng chuẩn mà Node (encode_base64) ghi ra.
var maBcrypt = base64.NewEncoding("./ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789").
	WithPadding(base64.NoPadding).Strict()

// catMatKhau trả 72 byte đầu của pw (nguyên pw khi ngắn hơn).
func catMatKhau(pw string) string {
	if len(pw) > toiDaMatKhauBcrypt {
		return pw[:toiDaMatKhauBcrypt]
	}
	return pw
}

// bamMatKhau = bcrypt.hash(pw, cost) của Node (auth.service.ts:54-55): băm 72
// byte đầu của pw với muối ngẫu nhiên, rồi đổi chữ phụ "2a" của x/crypto
// thành "2b" như Node ghi (thuật toán hai bản trùng nhau với đầu vào dưới 255
// byte; Node kiểm được hash Go, KS2 09-node-kiem-hash-go). cost ngoài
// [bcrypt.MinCost, bcrypt.MaxCost] ⇒ lỗi (x/crypto tự đổi cost < 4 thành 10;
// cost thật luôn trong [10, 14] nhờ luật Joi của BCRYPT_ROUNDS, nên lỗi ở đây
// là lỗi nối dây).
func bamMatKhau(pw string, cost int) (string, error) {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return "", bcrypt.InvalidCostError(cost)
	}
	b, err := bcrypt.GenerateFromPassword([]byte(catMatKhau(pw)), cost)
	if err != nil {
		return "", err
	}
	if len(b) < 4 || string(b[:4]) != "$2a$" {
		return "", fmt.Errorf("auth: x/crypto trả hash không có chữ phụ 2a (dài %d)", len(b))
	}
	b[2] = 'b'
	return string(b), nil
}

// khopMatKhau = bcrypt.compare(pw, hash) của Node (auth.service.ts:89): true
// khi và chỉ khi hash là chuỗi bcrypt chuẩn (laHashBcryptChuan) và
// CompareHashAndPassword trên 72 byte đầu của pw không lỗi. MỌI lỗi ⇒ false,
// không bao giờ 500: hash rỗng, "__anonymized__", hash giữ chỗ "!seed-…",
// DUMMY_HASH 55 ký tự của Nest đều ra false ngay (Node cũng false, KS2
// 07-bcrypt-offline, p10_bcrypt_anonymized).
func khopMatKhau(hash, pw string) bool {
	if !laHashBcryptChuan(hash) {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(catMatKhau(pw))) == nil
}

// laHashBcryptChuan: hash có đúng dạng mà Node so được bằng strcmp — 60 ký
// tự, "$2a$" hay "$2b$", cost hai chữ số, "$", 22 ký tự muối ở dạng chuẩn rồi
// 31 ký tự băm. Node chỉ trả true khi chuỗi lưu trùng TỪNG BYTE chuỗi nó tính
// lại (bcrypt_node.cc ValidateSalt + strcmp), còn x/crypto so trên các trường
// đã giải (nhận chữ phụ lạ, cost "+4", ký tự thừa ở cuối, muối không chuẩn):
// thiếu bước này Go khớp những hash mà Nest từ chối (corpus, nhóm biến thể).
// Còn hai dạng Go không làm giống được bằng x/crypto, và không backend nào
// sinh ra (DB dev chỉ có "$2b$" 60 ký tự và hash giữ chỗ): "$2$" không chữ phụ
// (Node so không kèm byte NUL cuối; Go trả false) và "$2a$" với mật khẩu từ
// 255 byte (Node tràn độ dài u8; Go so 72 byte đầu).
func laHashBcryptChuan(h string) bool {
	if len(h) != 60 || h[0] != '$' || h[1] != '2' || (h[2] != 'a' && h[2] != 'b') || h[3] != '$' ||
		h[4] < '0' || h[4] > '9' || h[5] < '0' || h[5] > '9' || h[6] != '$' {
		return false
	}
	muoi, err := maBcrypt.DecodeString(h[7:29])
	return err == nil && len(muoi) == 16
}

// sinhDummy băm 32 byte ngẫu nhiên (crypto/rand, dạng hex 64 ký tự) ở cost:
// một hash hợp lệ 60 ký tự, chữ phụ 2b, mà không mật khẩu nào khớp.
func sinhDummy(cost int) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return bamMatKhau(hex.EncodeToString(b[:]), cost)
}

// SinhDummy sinh hash dummy cost 12 (khoảng 180 ms) cho nhánh "không có user"
// của login và nhánh "user có, hash không phải bcrypt chuẩn" (ID-037):
// khopMatKhau(dummy, pw) chạy đủ cost 12 như bcrypt.compare(pw,
// DUMMY_HASH) của Nest (khoảng 171–190 ms), giữ hồ sơ thời gian (NB-040). Không
// chép DUMMY_HASH của Nest: chuỗi đó chỉ 55 ký tự, x/crypto trả
// ErrHashTooShort sau vài chục ns. run() (cmd/api/main.go) gọi một lần lúc boot,
// trước buildRouter; lỗi ⇒ không boot.
func SinhDummy() (string, error) {
	return sinhDummy(costDummy)
}

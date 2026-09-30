// internal/search/cursor.go
//
// Cursor search_after của GET /api/v1/search (spec SP1 §13.B "Cursor";
// search.service.ts:210-213, 237-238, 289-300; KS1d Sr §4, C10). Khác cursor
// của listing (platform/pagination.Decode): payload là MẢNG giá trị sort của
// hit cuối, không phải object {id, createdAt}.
package search

import (
	"encoding/base64"
	"encoding/json"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// giaiCursor port decodeCursor — `JSON.parse(Buffer.from(cursor,
// 'base64url').toString('utf-8'))`, rồi `Array.isArray(parsed) ? parsed :
// null`, lỗi ⇒ null:
//
//  1. base64 lỏng như Node (pagination.GiaiBase64URLNode), byte UTF-8 hỏng
//     thành U+FFFD như Node (pagination.GiaiUTF8Node);
//  2. jsjson.Normalize: cùng văn phạm với JSON.parse và ra đúng byte
//     JSON.stringify(JSON.parse(…)) mà client ES của Nest gửi trong body —
//     1e400 thành null, 12345678901234567890 thành 12345678901234567000, 1.0
//     thành 1, surrogate lẻ escape lại;
//  3. gốc phải là mảng.
//
// ok=false (không phải mảng, JSON hỏng, chuỗi rỗng sau giải mã) ⇒ body không
// có search_after, tức trang 1 (NB-002). Mảng BẤT KỲ đi thẳng vào
// search_after (NB-010): `[]`, `[1]`, `[null,"x"]`, phần tử là object… — ES
// trả 4xx/5xx, service chạy FTS. Bên gọi chỉ gọi khi cursor khác rỗng (`if
// (dto.cursor)`).
func giaiCursor(s string) (json.RawMessage, bool) {
	b := []byte(pagination.GiaiUTF8Node(pagination.GiaiBase64URLNode(s)))
	if len(b) == 0 {
		return nil, false // JSON.parse('') ném lỗi
	}
	n, err := jsjson.Normalize(b)
	if err != nil || len(n) == 0 || n[0] != '[' {
		return nil, false
	}
	return n, true
}

// maCursor port encodeCursor: base64url KHÔNG padding của
// JSON.stringify(sortValues). sortCuaHitCuoi phải là văn bản đã qua
// jsjson.Normalize (đúng byte JSON.stringify của giá trị ES trả sau
// JSON.parse): 0.0 ⇒ 0, 3.68, epoch ms, 9223372036854775807 ⇒
// 9223372036854776000. mapKetQuaES chuẩn hoá trước khi gọi.
func maCursor(sortCuaHitCuoi json.RawMessage) string {
	return base64.RawURLEncoding.EncodeToString(sortCuaHitCuoi)
}

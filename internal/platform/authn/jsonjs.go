// internal/platform/authn/jsonjs.go
package authn

import (
	"encoding/json"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// jsonJS trả đúng byte JSON.stringify(v) của V8 cho các giá trị authn ghi ra
// state dùng chung với Nest: payload JWT (token.go) và JSON phiên
// session:<sid> (phien.go) — spec SP2 A39, §4.1, §4.3.
//
// Cách làm: json.Marshal rồi jsjson.Normalize. json.Marshal giữ thứ tự field
// của struct (= thứ tự key của object literal bên Nest) nhưng escape <, >, &,
// U+2028, U+2029 (ID-009); Normalize đọc lại và in theo QuoteJSONString của
// JSON.stringify, nên các ký tự đó ra nguyên byte. Normalize cũng xếp key là
// chỉ số mảng lên đầu như Object.keys — đúng điều JSON.stringify làm với một
// object đã qua JSON.parse (field json.RawMessage của SessionMeta).
//
// Chỉ dùng cho giá trị mà chuỗi là UTF-8 hợp lệ: json.Marshal đổi byte hỏng
// thành U+FFFD, Node không có chuỗi nào như vậy để so.
//
// v chỉ được là struct (hay con trỏ tới struct) hoặc json.RawMessage: thứ tự
// key lấy từ thứ tự field. Map sẽ bị json.Marshal xếp key a-z — không phải
// thứ tự chèn của object bên Nest.
func jsonJS(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsjson.Normalize(b)
}

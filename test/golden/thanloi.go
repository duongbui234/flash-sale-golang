// test/golden/thanloi.go
//
// Thân lỗi Nest 475ac71 (buildErrorBody, commit 19055f1) trong golden:
//   - golden chụp ở dev cũ được nâng một lần (field nangCapThanLoi):
//     correlationId của request chụp khi đó không còn, golden ghi
//     CorrelationIDGolden; lỗi ngoài RequestContext ghi "unknown" như Nest;
//   - golden probe ghi id cố định của probe.
package golden

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
)

// CorrelationIDGolden là correlationId của thân lỗi golden đã nâng từ bản chụp
// dev cũ (id thật của request khi chụp không được lưu).
const CorrelationIDGolden = "<correlation-id>"

var reCorrelationCuoi = regexp.MustCompile(`"correlationId":("(?:[^"\\]|\\.)*")\}$`)

// ChuanHoaCorrelationID: khi thân Nest (golden) mang CorrelationIDGolden, thay
// correlationId cuối thân Go (id ngẫu nhiên của request replay) bằng chính giá
// trị đó — trừ khi Go ghi "unknown" (lỗi ngoài ngữ cảnh phải khớp đúng
// "unknown" của Nest, không được che). Thân khác giữ nguyên.
func ChuanHoaCorrelationID(nest, goBody []byte) []byte {
	if !bytes.Contains(nest, []byte(`"correlationId":"`+CorrelationIDGolden+`"`)) &&
		!bytes.Contains(nest, []byte(`"correlationId": "`+CorrelationIDGolden+`"`)) {
		return goBody
	}
	m := reCorrelationCuoi.FindSubmatchIndex(goBody)
	if m == nil || string(goBody[m[2]:m[3]]) == `"unknown"` {
		return goBody
	}
	ra := append([]byte{}, goBody[:m[2]]...)
	ra = append(ra, []byte(strconv.Quote(CorrelationIDGolden))...)
	return append(ra, goBody[m[3]:]...)
}

// ByteThanLoi dựng byte thân lỗi Nest từ body golden đã parse, theo đúng thứ
// tự key của buildErrorBody: success, data, msg, message, code, statusCode,
// errors?, details?, correlationId. ok = false khi body không phải thân lỗi
// dạng đó (vd envelope cũ 3 trường) hay details là object lồng (thứ tự key
// của Nest không còn trong golden).
func ByteThanLoi(body any) ([]byte, bool) {
	o, ok := body.(map[string]any)
	if !ok {
		return nil, false
	}
	for _, k := range []string{"success", "data", "msg", "message", "code", "statusCode", "correlationId"} {
		if _, co := o[k]; !co {
			return nil, false
		}
	}
	if _, co := o["details"]; co {
		return nil, false
	}
	n := 7
	if _, co := o["errors"]; co {
		n++
	}
	if len(o) != n {
		return nil, false
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	b.WriteByte('{')
	for i, k := range []string{"success", "data", "msg", "message", "code", "statusCode", "errors", "correlationId"} {
		v, co := o[k]
		if !co {
			continue
		}
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		b.Write(kj)
		b.WriteByte(':')
		if err := enc.Encode(v); err != nil {
			return nil, false
		}
		b.Truncate(b.Len() - 1) // bỏ "\n" của Encode
	}
	b.WriteByte('}')
	return b.Bytes(), true
}

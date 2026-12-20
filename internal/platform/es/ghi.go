package es

// Lệnh GHI của worker search-sync / search-category-moved (SP4a Task 11, spec
// SP4 §4.5–§4.6): es.index, es.delete, es.bulk của
// search/services/search-sync.service.ts, trên cùng client (cùng lượt thử,
// gzip, product check) với Search. Request đo từ Nest 475ac71
// (@elastic/elasticsearch 8.19.2, p-offline --module worker-search-sync):
//   - index({index, id, document, refresh: false}) ⇒ PUT
//     /<index>/_doc/<encodeURIComponent(id)>?refresh=false, thân JSON;
//   - delete({index, id}) ⇒ DELETE /<index>/_doc/<encodeURIComponent(id)>;
//   - bulk({refresh: false, operations}) ⇒ POST /_bulk?refresh=false, thân
//     NDJSON.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// Index gửi doc vào index với _id = id (PUT, ghi đè). refresh là giá trị
// query refresh ("false" như Nest). Lỗi như Search: lỗi transport, lỗi
// product check, hay *ResponseError khi status ≥ 300 sau hết lượt thử.
func (c *Client) Index(ctx context.Context, index, id string, doc []byte, refresh string) error {
	res, err := c.raw.Index(index, bytes.NewReader(doc),
		c.raw.Index.WithContext(ctx),
		c.raw.Index.WithDocumentID(maHoaURIComponent(id)),
		c.raw.Index.WithRefresh(refresh),
	)
	_, err = docKetQua(res, err, "index")
	return err
}

// Delete xoá doc _id = id khỏi index. 404 là *ResponseError như mọi status ≥
// 300: bên gọi tự quyết (deleteProduct của Nest nuốt 404).
func (c *Client) Delete(ctx context.Context, index, id string) error {
	res, err := c.raw.Delete(index, maHoaURIComponent(id), c.raw.Delete.WithContext(ctx))
	_, err = docKetQua(res, err, "delete")
	return err
}

// Bulk gửi thân NDJSON tới /_bulk và trả thân response nguyên văn (bên gọi
// tự đọc errors/items như Nest).
func (c *Client) Bulk(ctx context.Context, ndjson []byte, refresh string) ([]byte, error) {
	res, err := c.raw.Bulk(bytes.NewReader(ndjson),
		c.raw.Bulk.WithContext(ctx),
		c.raw.Bulk.WithRefresh(refresh),
	)
	return docKetQua(res, err, "bulk")
}

// docKetQua: lỗi transport giữ nguyên; status ≥ 300 ⇒ *ResponseError kèm thân
// nguyên văn; 2xx thiếu X-Elastic-Product ⇒ lỗi product check (Nest kiểm mọi
// response 2xx, Transport.js); còn lại trả thân.
func docKetQua(res *esapi.Response, err error, lenh string) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	// Thân đã được docThanTrongLuot đọc hết trong lượt thử; ở đây chỉ lấy từ
	// bộ đệm.
	than, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch %s: đọc thân: %w", lenh, err)
	}
	if res.IsError() {
		return nil, &ResponseError{Status: res.StatusCode, Body: than}
	}
	if res.StatusCode >= http.StatusOK && res.StatusCode < http.StatusMultipleChoices &&
		res.Header.Get("X-Elastic-Product") != "Elasticsearch" {
		return nil, errKhongPhaiES
	}
	// Client Nest deserialize mọi thân không rỗng có Content-Type JSON
	// (Transport.js): hỏng ⇒ DeserializationError, kể cả với index/delete vốn
	// không đọc thân.
	if len(than) > 0 && laContentTypeJSON(res.Header.Get("Content-Type")) && !json.Valid(than) {
		return nil, fmt.Errorf("elasticsearch %s: DeserializationError: thân 2xx không phải JSON", lenh)
	}
	return than, nil
}

// laContentTypeJSON: điều kiện deserialize của Transport.js.
func laContentTypeJSON(ct string) bool {
	return strings.Contains(ct, "application/json") || strings.Contains(ct, "application/vnd.elasticsearch+json")
}

// maHoaURIComponent = encodeURIComponent của JS trên chuỗi UTF-8: giữ
// A–Z a–z 0–9 - _ . ! ~ * ' ( ), mọi byte khác thành %XX (chữ hoa). Path
// đã mã hoá đi qua url.Parse của esapi rồi EscapedPath giữ nguyên dạng này.
func maHoaURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9',
			strings.IndexByte("-_.!~*'()", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

package es

// Lệnh GHI của worker search-sync / search-category-moved (SP4a Task 11, spec
// SP4 §4.5–§4.6): es.index, es.delete, es.bulk của
// search/services/search-sync.service.ts, trên cùng transport (hạn mỗi lượt,
// gzip, product check) với Search nhưng vòng thử lại theo @elastic/transport
// 8.11.0 (goiGhi). Request đo từ Nest 475ac71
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
	"math"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// Index gửi doc vào index với _id = id (PUT, ghi đè). refresh là giá trị
// query refresh ("false" như Nest). Lỗi: lỗi transport, lỗi product check,
// hay *ResponseError khi status ≥ 400 sau hết lượt thử (goiGhi).
func (c *Client) Index(ctx context.Context, index, id string, doc []byte, refresh string) error {
	_, err := c.goiGhi(ctx, "index", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Index(index, bytes.NewReader(doc),
			g.Index.WithContext(ctx),
			g.Index.WithDocumentID(maHoaURIComponent(id)),
			g.Index.WithRefresh(refresh),
		)
	})
	return err
}

// Delete xoá doc _id = id khỏi index. 404 là *ResponseError như mọi status ≥
// 400: bên gọi tự quyết (deleteProduct của Nest nuốt 404).
func (c *Client) Delete(ctx context.Context, index, id string) error {
	_, err := c.goiGhi(ctx, "delete", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Delete(index, maHoaURIComponent(id), g.Delete.WithContext(ctx))
	})
	return err
}

// Bulk gửi thân NDJSON tới /_bulk và trả thân response nguyên văn (bên gọi
// tự đọc errors/items như Nest).
func (c *Client) Bulk(ctx context.Context, ndjson []byte, refresh string) ([]byte, error) {
	return c.goiGhi(ctx, "bulk", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Bulk(bytes.NewReader(ndjson),
			g.Bulk.WithContext(ctx),
			g.Bulk.WithRefresh(refresh),
		)
	})
}

// goiGhi chạy một lệnh ghi theo vòng thử lại của @elastic/transport 8.11.0,
// bản Nest 475ac71 thực sự cài (Transport.js:467-645), với maxRetries của
// cấu hình — tối đa maxRetries+1 lượt:
//   - 502/503/504 ⇒ thử lại NGAY (:556-566); hết lượt ⇒ *ResponseError;
//   - TimeoutError (hết hạn chờ header, TenLoiNest) ⇒ KHÔNG thử lại:
//     retryOnTimeout mặc định false (:254, :601-608) — RetryService của bên
//     gọi mới thử lại;
//   - ConnectionError (từ chối/đứt kết nối, hết hạn dial, đọc thân lỗi hay
//     quá hạn — docThanTrongLuot) ⇒ thử lại sau luiLai(attempts) (:610-635;
//     client một node nên luôn lùi);
//   - lỗi khác (RequestAbortedError, ProductNotSupportedError) ⇒ ném ngay;
//     ctx xong trong lúc lùi ⇒ lỗi ctx (đầu lượt sau của Nest kiểm
//     signal.aborted ⇒ RequestAbortedError).
//
// Search KHÔNG đi qua đây: nó giữ bảng thử lại cũ của raw (ID-018).
func (c *Client) goiGhi(ctx context.Context, lenh string, goi func(*elastic.Client) (*esapi.Response, error)) ([]byte, error) {
	for lan := 0; ; lan++ {
		res, err := goi(c.ghi)
		if err != nil {
			if lan >= c.maxRetries || ctx.Err() != nil || TenLoiNest(err) != "ConnectionError" {
				return nil, err
			}
			if d := c.luiLai(lan + 1); d > 0 {
				t := time.NewTimer(d)
				select {
				case <-ctx.Done():
					t.Stop()
					return nil, fmt.Errorf("elasticsearch %s: %w", lenh, ctx.Err())
				case <-t.C:
				}
			}
			continue
		}
		switch res.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			if lan < c.maxRetries {
				_ = res.Body.Close() // thân đã đọc hết trong lượt (docThanTrongLuot)
				continue
			}
		}
		return docKetQua(res, lenh)
	}
}

// docKetQua: status ≥ 400 ⇒ *ResponseError kèm thân nguyên văn (transport
// 8.11.0 chỉ ném từ 400, Transport.js:572 — 3xx là thành công); 2xx thiếu
// X-Elastic-Product ⇒ lỗi product check (Nest kiểm mọi response 2xx); còn lại
// trả thân.
func docKetQua(res *esapi.Response, lenh string) ([]byte, error) {
	defer res.Body.Close()
	// Thân đã được docThanTrongLuot đọc hết trong lượt thử; ở đây chỉ lấy từ
	// bộ đệm.
	than, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch %s: đọc thân: %w", lenh, err)
	}
	if res.StatusCode >= http.StatusBadRequest {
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
		return nil, fmt.Errorf("elasticsearch %s: DeserializationError: thân không phải JSON", lenh)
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

// luiLaiNhuTransport = retryBackoff(0, 4, attempt) của @elastic/transport
// 8.11.0 (Transport.js:804-807, "equal jitter", đơn vị giây): trần =
// min(4, 2^lan)/2, chờ trần + random·trần.
func luiLaiNhuTransport(lan int) time.Duration {
	tran := math.Min(4, math.Pow(2, float64(lan))) / 2
	return time.Duration((tran + rand.Float64()*tran) * float64(time.Second))
}

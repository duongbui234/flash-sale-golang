// Package es cung cấp MỘT Elasticsearch client dùng chung cho /health/ready
// và các route search (spec SP1 §13.2), như provider duy nhất của NestJS
// (modules/search/infrastructure/elasticsearch-client.provider.ts:12-26).
// KHÔNG indexing: Go chỉ đọc alias products.
package es

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

type Client struct{ raw *elastic.Client }

// New dựng client cấu hình như NestJS: `new Client({ node, requestTimeout,
// maxRetries, compression: true })` trên @elastic/transport 8.4.1 (KS1d Nn
// §3.1, Sg §3). Không dial, không ping: lỗi ở đây chỉ là lỗi cấu hình.
func New(c *config.Config) (*Client, error) { return moi(c, nil) }

// moi là New có thêm boc: test bọc http.RoundTripper để đếm lượt thử cả khi
// không có server nào nhận (từ chối kết nối). Code sản phẩm luôn truyền nil.
func moi(c *config.Config, boc func(http.RoundTripper) http.RoundTripper) (*Client, error) {
	// Timeout mỗi lượt thử = ResponseHeaderTimeout trên bản clone của
	// DefaultTransport (≈ headersTimeout của undici). Nest hiệu dụng ~4 s vì
	// timer của undici thô ⇒ ID-018. 0 (chỉ gặp khi test dựng Config bằng
	// literal; config.Load luôn ≥ 500) là không đặt timeout.
	//
	// Proxy = nil: undici của Nest không đọc HTTP_PROXY/HTTPS_PROXY, Go cũng
	// không được đi vòng qua proxy của môi trường.
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	if c.ElasticsearchRequestTimeoutMS > 0 {
		tr.ResponseHeaderTimeout = time.Duration(c.ElasticsearchRequestTimeoutMS) * time.Millisecond
	}
	var rt http.RoundTripper = tr
	if boc != nil {
		rt = boc(tr)
	}
	raw, err := elastic.NewClient(elastic.Config{
		Addresses: []string{c.ElasticsearchNode},
		// maxRetries của Nest: tối đa MaxRetries+1 lượt, retry NGAY, không
		// backoff (Transport.js:411-541). go-elasticsearch hiểu MaxRetries 0
		// là mặc định 3 (elastictransport.go:257-263), nên 0 phải thành
		// DisableRetry.
		MaxRetries:   c.ElasticsearchMaxRetries,
		DisableRetry: c.ElasticsearchMaxRetries <= 0,
		// Nest retry 502/503/504 (đánh dấu node chết); mọi 4xx/5xx khác là
		// ResponseError, không retry (Transport.js:475-484, :512-519).
		RetryOnStatus: []int{502, 503, 504},
		RetryOnError:  thuLaiKhiLoi,
		RetryBackoff:  nil,
		// compression: true ⇒ thân request gzip (Transport.js:384-403).
		CompressRequestBody: true,
		Transport:           rt,
	})
	if err != nil {
		return nil, err
	}
	return &Client{raw: raw}, nil
}

// thuLaiKhiLoi: Nest retry TimeoutError và ConnectionError, không retry khi
// chính người gọi huỷ (RequestAbortedError). Mặc định nil của go-elasticsearch
// retry MỌI lỗi, kể cả lỗi context của người gọi.
//
// Xét ctx của REQUEST, KHÔNG xét errors.Is(err, context.DeadlineExceeded):
// lỗi ResponseHeaderTimeout của net/http ("timeout awaiting response
// headers") trả true cho errors.Is(err, context.DeadlineExceeded)
// (net/http/transport.go:2720), nên xét lỗi sẽ bỏ luôn retry-on-timeout của
// Nest (ES treo ⇒ 3 lượt).
func thuLaiKhiLoi(req *http.Request, _ error) bool {
	return req.Context().Err() == nil
}

// ResponseError là response ES có status >= 300 (res.IsError()), sau khi đã
// hết lượt thử: ResponseError của @elastic/transport. Body là thân nguyên văn.
type ResponseError struct {
	Status int
	Body   []byte
}

func (e *ResponseError) Error() string {
	return fmt.Sprintf("elasticsearch: HTTP %d: %s", e.Status, e.Body)
}

// tinNhanKhongPhaiES trùng chữ lỗi product check của go-elasticsearch
// (elasticsearch.go:53), để hai đường báo cùng một câu.
const tinNhanKhongPhaiES = "the client noticed that the server is not Elasticsearch and we do not support this unknown product"

var errKhongPhaiES = errors.New(tinNhanKhongPhaiES)

// Search gửi `POST /<index>/_search` với thân body (không query param), như
// `es.search({ index, body })` của Nest (search-suggest.service.ts:49,
// search.service.ts:215). Trả thân response nguyên văn.
//
// Lỗi:
//   - lỗi transport (từ chối/đứt kết nối, timeout sau hết lượt thử, ctx của
//     người gọi) và lỗi product check: giữ nguyên lỗi của go-elasticsearch;
//   - status >= 300 sau hết lượt thử: *ResponseError;
//   - 2xx thiếu `X-Elastic-Product: Elasticsearch`: lỗi product check. Nest
//     kiểm MỌI response 2xx (Transport.js:436-441), còn go-elasticsearch chỉ
//     kiểm tới lần thành công đầu, nên Go kiểm lại ở đây.
func (c *Client) Search(ctx context.Context, index string, body []byte) ([]byte, error) {
	res, err := c.raw.Search(
		c.raw.Search.WithContext(ctx),
		c.raw.Search.WithIndex(index),
		c.raw.Search.WithBody(bytes.NewReader(body)),
	)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	than, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch search: đọc thân: %w", err)
	}
	if res.IsError() {
		return nil, &ResponseError{Status: res.StatusCode, Body: than}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 && res.Header.Get("X-Elastic-Product") != "Elasticsearch" {
		return nil, errKhongPhaiES
	}
	return than, nil
}

// clusterHealthBody là phần DUY NHẤT của response Cluster Health API mà
// package này cần — chỉ "status" (màu cluster: green/yellow/red). KHÔNG
// parse số lượng shard/node — health check không cần.
type clusterHealthBody struct {
	Status string `json:"status"`
}

// ClusterHealth trả về màu cluster hiện tại, khớp
// ElasticsearchHealthIndicator.isHealthy của NestJS
// (modules/search/infrastructure/elasticsearch.health.ts:16-26): GET
// _cluster/health, đọc field "status", coi 'green'/'yellow' là healthy
// (single-node dev luôn 'yellow' vì không có replica).
//
// Đây cũng là lệnh gọi DUY NHẤT dùng để xác định "ES có sống không" cho
// /health/ready — không còn Ping() riêng, vì bản thân lệnh gọi Cluster
// Health thành công đã chứng minh ES reachable, đúng như NestJS làm (không
// ping trước rồi mới hỏi cluster health, chỉ một round-trip). ctx phải luôn
// mang deadline (health handler đặt timeout) để lệnh gọi thất bại nhanh và
// rõ ràng thay vì treo.
func (c *Client) ClusterHealth(ctx context.Context) (string, error) {
	res, err := c.raw.Cluster.Health(c.raw.Cluster.Health.WithContext(ctx))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.IsError() {
		return "", fmt.Errorf("elasticsearch cluster health: %s", res.Status())
	}
	var body clusterHealthBody
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("elasticsearch cluster health: decode: %w", err)
	}
	return body.Status, nil
}

func (c *Client) Raw() *elastic.Client { return c.raw }

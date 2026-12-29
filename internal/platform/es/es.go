// Package es cung cấp MỘT Elasticsearch client dùng chung cho /health/ready
// và các route search (spec SP1 §13.2), như provider duy nhất của NestJS
// (modules/search/infrastructure/elasticsearch-client.provider.ts:12-26).
// Lệnh ghi (Index, Delete, Bulk ở ghi.go) dành cho hai worker search và việc
// nạp lại index; lệnh quản lý index (quanly.go) dành cho POST
// /admin/search/reindex.
package es

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

type Client struct {
	raw *elastic.Client
	// ghi: client cho Index/Delete/Bulk (ghi.go), chung transport với raw
	// nhưng KHÔNG tự thử lại — goiGhi tự chạy vòng thử lại của
	// @elastic/transport 8.11.0 (bản Nest cài); raw của Search khác ở chỗ thử
	// lại lỗi kết nối ngay, không lùi (ID-018).
	ghi *elastic.Client
	// chep: như ghi, hạn mỗi lượt là hanChepIndex (quanly.go). Hạn chờ header
	// nằm ở transport nên cần transport riêng.
	chep       *elastic.Client
	maxRetries int
	// luiLai: thời gian chờ trước lần thử lại thứ lan (từ 1) sau lỗi kết nối
	// của lệnh ghi; luiLaiNhuTransport, test thay được.
	luiLai func(lan int) time.Duration
}

// New dựng client cấu hình như NestJS: `new Client({ node, requestTimeout,
// maxRetries, compression: true })` trên @elastic/transport 8.11.0, bản Nest
// cài. Số dòng Transport.js, UndiciConnection.js trong file này lấy từ 8.4.1
// (KS1d Nn §3.1, Sg §3). Không dial, không ping: lỗi ở đây chỉ là lỗi cấu hình.
func New(c *config.Config) (*Client, error) { return moi(c, nil) }

// moi là New có thêm boc: test bọc http.RoundTripper để đếm lượt thử cả khi
// không có server nào nhận (từ chối kết nối). Code sản phẩm luôn truyền nil.
func moi(c *config.Config, boc func(http.RoundTripper) http.RoundTripper) (*Client, error) {
	// Timeout mỗi lượt thử = ResponseHeaderTimeout trên bản clone của
	// DefaultTransport (≈ headersTimeout của undici) cộng hạn đọc thân của
	// docThanTrongLuot (≈ bodyTimeout). Nest hiệu dụng ~4 s vì timer của
	// undici thô ⇒ ID-018. 0 (chỉ gặp khi test dựng Config bằng literal;
	// config.Load luôn ≥ 500) là không đặt timeout. Dial có hạn riêng
	// (hanDialES, 10 s như connectTimeout của undici): xem taoTransport.
	//
	// Proxy = nil: undici của Nest không đọc HTTP_PROXY/HTTPS_PROXY, Go cũng
	// không được đi vòng qua proxy của môi trường.
	han := time.Duration(c.ElasticsearchRequestTimeoutMS) * time.Millisecond
	tr, _ := taoTransport(han)
	var rt http.RoundTripper = tr
	if boc != nil {
		rt = boc(tr)
	}
	// Thân response đọc HẾT trong lượt thử, có hạn giữa hai lần nhận byte
	// (bodyTimeout của undici): xem docThanTrongLuot.
	rt = docThanTrongLuot{next: rt, han: han}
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
	ghi, err := khongThuLai(c, rt)
	if err != nil {
		return nil, err
	}
	trChep, _ := taoTransport(hanChepIndex)
	chep, err := khongThuLai(c, docThanTrongLuot{next: trChep, han: hanChepIndex})
	if err != nil {
		return nil, err
	}
	return &Client{raw: raw, ghi: ghi, chep: chep, maxRetries: c.ElasticsearchMaxRetries, luiLai: luiLaiNhuTransport}, nil
}

// khongThuLai dựng client không tự thử lại: goiLai chạy vòng thử lại.
func khongThuLai(c *config.Config, rt http.RoundTripper) (*elastic.Client, error) {
	return elastic.NewClient(elastic.Config{
		Addresses:           []string{c.ElasticsearchNode},
		DisableRetry:        true,
		CompressRequestBody: true,
		Transport:           rt,
	})
}

// Kết nối tới ES như undici 5.29.0 dưới @elastic/transport 8.4.1 của Nest
// (I-2 review cuối lát 1d.1):
//   - hanDialES: UndiciConnection không đặt connectTimeout
//     (UndiciConnection.js:61-70), nên buildConnector của undici dùng mặc
//     định 10 giây (lib/core/connect.js:83, truyền qua lib/client.js:255-261).
//     ES không trả lời bắt tay TCP (blackhole) ⇒ mỗi lượt thử hết hạn sau 10
//     giây, 3 lượt ≈ 30 giây như Nest; Dialer của DefaultTransport là 30 giây
//     (≈ 90 giây). ResponseHeaderTimeout không phủ dial: timer của nó chỉ bắt
//     đầu khi đã gửi xong request.
//   - keepAliveES: chu kỳ TCP keep-alive như Dialer của DefaultTransport.
//     undici bật keep-alive với độ trễ đầu 60 giây (connect.js:128-131); probe
//     TCP không đổi gì trên dây HTTP.
//   - ketNoiRanhMoiHostES: client chỉ có MỘT node, nên đây là cả hồ kết nối
//     rảnh. DefaultTransport để 0 ⇒ http.DefaultMaxIdleConnsPerHost = 2: quá 2
//     request ES đồng thời thì kết nối thừa bị đóng khi trả về, lần sau phải
//     dial lại. undici giữ tới 256 kết nối keep-alive (`connections: 256`,
//     UndiciConnection.js:67). 64 dưới MaxIdleConns 100 của DefaultTransport,
//     nên đúng là trần hiệu lực.
const (
	hanDialES           = 10 * time.Second
	keepAliveES         = 30 * time.Second
	ketNoiRanhMoiHostES = 64
)

// taoTransport dựng transport của client ES: bản clone của DefaultTransport
// (TLS, HTTP/2, IdleConnTimeout giữ nguyên), không proxy, dial và hồ kết nối
// rảnh như trên, ResponseHeaderTimeout = han khi han > 0. Trả kèm Dialer mà
// tr.DialContext gọi.
func taoTransport(han time.Duration) (*http.Transport, *net.Dialer) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	d := &net.Dialer{Timeout: hanDialES, KeepAlive: keepAliveES}
	tr.DialContext = d.DialContext
	tr.MaxIdleConnsPerHost = ketNoiRanhMoiHostES
	if han > 0 {
		tr.ResponseHeaderTimeout = han
	}
	return tr, d
}

// thuLaiKhiLoi: Nest thử lại ConnectionError; không thử lại TimeoutError
// (retryOnTimeout mặc định false ở 8.11.0) và RequestAbortedError (chính người
// gọi huỷ). Mặc định nil của go-elasticsearch thử lại MỌI lỗi.
func thuLaiKhiLoi(req *http.Request, err error) bool {
	return req.Context().Err() == nil && TenLoiNest(err) != "TimeoutError"
}

// docThanTrongLuot đọc HẾT thân response ngay trong RoundTrip của mỗi lượt
// thử, như UndiciConnection của @elastic/transport 8.4.1: `headersTimeout` và
// `bodyTimeout` đều = requestTimeout (UndiciConnection.js:68-69), thân đọc
// trong `request()` của lượt, lỗi khi đọc thân ⇒ ConnectionError (:223-228)
// ⇒ Transport thử lại. Không có lớp này thì thân đọc SAU Perform, ngoài lượt
// thử, không hạn: ES gửi header rồi dừng thân làm request treo mãi (handler
// chạy service dưới context.WithoutCancel, S53).
//
//   - han > 0 là hạn GIỮA hai lần nhận byte của thân (timer làm mới mỗi lần
//     đọc được byte), như bodyTimeout của undici 5.29 (lib/client.js:945-957
//     refresh mỗi chunk) — không phải hạn tổng. 0 là không hạn.
//   - Hết hạn hay đọc thân lỗi (đứt kết nối, thiếu byte) ⇒ trả LỖI TRANSPORT
//     (thân gốc đã đóng) để elastictransport thử lại theo thuLaiKhiLoi, vẫn
//     xét ctx của request NGOÀI: ctx đó xong ⇒ trả lỗi ctx, không thử lại.
//   - Đọc xong ⇒ thân thay bằng bộ đệm: status 502/503/504 vẫn được thử lại,
//     *ResponseError vẫn giữ thân nguyên văn.
//
// Header vẫn do ResponseHeaderTimeout canh (timer bắt đầu khi đã gửi xong
// request, net/http/transport.go:2842-2848), nên lỗi chờ header giữ chữ
// "timeout awaiting response headers"; dial theo Dialer của taoTransport
// (hanDialES).
type docThanTrongLuot struct {
	next http.RoundTripper
	han  time.Duration
}

func (d docThanTrongLuot) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, huy := context.WithCancel(req.Context())
	defer huy()
	res, err := d.next.RoundTrip(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	var (
		r      io.Reader = res.Body
		hetGio atomic.Bool
	)
	if d.han > 0 {
		t := time.AfterFunc(d.han, func() { hetGio.Store(true); huy() })
		defer t.Stop()
		r = &docLamMoiHan{r: res.Body, t: t, han: d.han}
	}
	than, err := io.ReadAll(r)
	_ = res.Body.Close()
	if err != nil {
		if e := req.Context().Err(); e != nil {
			return nil, fmt.Errorf("elasticsearch: đọc thân response: %w", e)
		}
		if hetGio.Load() {
			return nil, fmt.Errorf("%w trong %v", ErrThanQuaHan, d.han)
		}
		return nil, fmt.Errorf("elasticsearch: đọc thân response: %w", err)
	}
	res.Body = io.NopCloser(bytes.NewReader(than))
	return res, nil
}

// ErrThanQuaHan: không nhận thêm byte nào của thân response trong hạn đọc thân
// (BodyTimeoutError "Body Timeout Error" của undici, ConnectionError của
// Nest). So bằng errors.Is: RetryService của Nest coi lỗi này thử lại được
// vì chữ lỗi có "timeout" (worker search-sync, internal/search/dongbo.go).
var ErrThanQuaHan = errors.New("elasticsearch: không nhận thêm byte nào của thân response")

// docLamMoiHan làm mới timer hạn mỗi lần đọc được byte.
type docLamMoiHan struct {
	r   io.Reader
	t   *time.Timer
	han time.Duration
}

func (d *docLamMoiHan) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	if n > 0 {
		d.t.Reset(d.han)
	}
	return n, err
}

// ResponseError là response ES lỗi sau khi đã hết lượt thử: ResponseError của
// @elastic/transport. Search: status >= 300 (res.IsError(), bảng 8.4.1 của
// ID-018); lệnh ghi (ghi.go): status >= 400 như transport 8.11.0. Body là thân
// nguyên văn.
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
	// Thân đã được docThanTrongLuot đọc hết trong lượt thử (có hạn); ở đây chỉ
	// lấy từ bộ đệm.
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

// TenLoiNest trả `err.name` mà @elastic/transport 8.4.1 của Nest ném cho cùng
// loại lỗi với err (một lỗi khác nil của Client.Search): tên này là nhãn
// error_type của search_es_errors_total (search.service.ts:144, :159). Thứ
// tự xét:
//   - *ResponseError ⇒ "ResponseError" (status ≥ 400 sau hết lượt thử,
//     Transport.js:492);
//   - lỗi product check (2xx thiếu X-Elastic-Product, của go-elasticsearch hay
//     của Search) ⇒ "ProductNotSupportedError" (Transport.js:437-442);
//   - ctx của người gọi bị huỷ ⇒ "RequestAbortedError"
//     (UndiciConnection.js:152-153);
//   - dial lỗi, kể cả hết hạn dial ⇒ "ConnectionError": undici báo
//     ConnectTimeoutError (UND_ERR_CONNECT_TIMEOUT), nhánh default của
//     UndiciConnection.js:158-159 đổi thành ConnectionError;
//   - lỗi có Timeout() true (hết ResponseHeaderTimeout chờ header) ⇒
//     "TimeoutError" (UND_ERR_HEADERS_TIMEOUT, UndiciConnection.js:154-155).
//     Hạn ctx của người gọi cũng rơi vào đây (Nest: RequestAbortedError), vì
//     lỗi chờ header của net/http cũng khớp context.DeadlineExceeded; /search
//     không gặp ca đó: ctx của lời gọi ES không có hạn, chỉ bị huỷ;
//   - còn lại (từ chối hay đứt kết nối, đọc thân lỗi hay quá hạn giữa hai lần
//     nhận byte — docThanTrongLuot) ⇒ "ConnectionError" (UND_ERR_SOCKET và
//     lỗi khác, UndiciConnection.js:156-159; lỗi đọc thân, kể cả
//     BodyTimeoutError, :223-228).
//
// DeserializationError (thân 2xx không phải JSON) không thuộc hàm này:
// Search trả thân nguyên văn, bên map của search mới parse.
func TenLoiNest(err error) string {
	var re *ResponseError
	if errors.As(err, &re) {
		return "ResponseError"
	}
	if errors.Is(err, errKhongPhaiES) || err.Error() == tinNhanKhongPhaiES {
		return "ProductNotSupportedError"
	}
	if errors.Is(err, context.Canceled) {
		return "RequestAbortedError"
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return "ConnectionError"
	}
	var hh interface{ Timeout() bool }
	if errors.As(err, &hh) && hh.Timeout() {
		return "TimeoutError"
	}
	return "ConnectionError"
}

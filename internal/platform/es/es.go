// Package es cung cấp một Elasticsearch client dùng DUY NHẤT để
// /health/ready báo cáo được "Elasticsearch có sống không". KHÔNG indexing,
// KHÔNG search — những thứ đó thuộc SP1.
package es

import (
	"context"
	"fmt"

	elastic "github.com/elastic/go-elasticsearch/v8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

type Client struct{ raw *elastic.Client }

func New(c *config.Config) (*Client, error) {
	raw, err := elastic.NewClient(elastic.Config{Addresses: []string{c.ElasticsearchNode}})
	if err != nil {
		return nil, err
	}
	return &Client{raw: raw}, nil
}

// Ping cho /health/ready. Elasticsearch KHÔNG chạy mặc định trên máy dev —
// khi đó /health/ready trả 503 ở CẢ hai backend, và đó là hành vi đúng cần
// khớp. ctx phải luôn mang deadline (health handler đặt timeout) để lệnh gọi
// thất bại nhanh và rõ ràng thay vì treo.
func (c *Client) Ping(ctx context.Context) error {
	res, err := c.raw.Ping(c.raw.Ping.WithContext(ctx))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.IsError() {
		return fmt.Errorf("elasticsearch ping: %s", res.Status())
	}
	return nil
}

func (c *Client) Raw() *elastic.Client { return c.raw }

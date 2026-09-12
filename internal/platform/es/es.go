// Package es cung cấp một Elasticsearch client dùng DUY NHẤT để
// /health/ready báo cáo được "Elasticsearch có sống không". KHÔNG indexing,
// KHÔNG search — những thứ đó thuộc SP1.
package es

import (
	"context"
	"encoding/json"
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

// clusterHealthBody là phần DUY NHẤT của response Cluster Health API mà
// package này cần — chỉ "status" (màu cluster: green/yellow/red). KHÔNG
// parse số lượng shard/node — health check không cần, và package này cố ý
// hẹp (xem doc comment package).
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

package es

// Lệnh quản lý index `products` (SP6 lát 1, POST /admin/search/reindex):
// indices.getAlias, indices.create, reindex, indices.updateAliases của
// ProductIndexMigrator. Vòng thử lại như lệnh ghi (goiGhi); thân request và
// response do internal/search dựng và đọc.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// hanChepIndex: requestTimeout riêng của es.reindex ở Nest. Quá hạn thì lời gọi
// lỗi nhưng Elasticsearch vẫn chép tiếp tới hết.
const hanChepIndex = 60 * time.Second

// LayAlias = indices.getAlias({name}, {ignore: [404]}): thân nguyên văn, kể cả
// thân lỗi của 404 (NB-187).
func (c *Client) LayAlias(ctx context.Context, ten string) ([]byte, error) {
	than, err := c.goiGhi(ctx, "get alias", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Indices.GetAlias(g.Indices.GetAlias.WithContext(ctx), g.Indices.GetAlias.WithName(ten))
	})
	var re *ResponseError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return re.Body, nil
	}
	return than, err
}

// TaoIndex = indices.create({index, settings, mappings}). Index đã có ⇒ 400.
func (c *Client) TaoIndex(ctx context.Context, index string, than []byte) error {
	_, err := c.goiGhi(ctx, "create index", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Indices.Create(index, g.Indices.Create.WithContext(ctx), g.Indices.Create.WithBody(bytes.NewReader(than)))
	})
	return err
}

// ChepIndex = reindex({…, refresh: true, wait_for_completion: true},
// {requestTimeout: 60000}), trả thân response. Có tài liệu chép hỏng thì
// Elasticsearch trả status ≥ 400 ⇒ *ResponseError.
func (c *Client) ChepIndex(ctx context.Context, than []byte) ([]byte, error) {
	return c.goiLai(ctx, c.chep, "reindex", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Reindex(bytes.NewReader(than), g.Reindex.WithContext(ctx),
			g.Reindex.WithRefresh(true), g.Reindex.WithWaitForCompletion(true))
	})
}

// DoiAlias = indices.updateAliases({actions}): mọi action cùng có hiệu lực hay
// không action nào.
func (c *Client) DoiAlias(ctx context.Context, than []byte) error {
	_, err := c.goiGhi(ctx, "update aliases", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Indices.UpdateAliases(bytes.NewReader(than), g.Indices.UpdateAliases.WithContext(ctx))
	})
	return err
}

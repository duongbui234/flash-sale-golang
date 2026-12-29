package es

import (
	"context"
	"errors"
	"net/http"

	elastic "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// CoAlias = indices.existsAlias({name}): HEAD /_alias/<ten>, 404 là chưa có
// (SP6 lát 4, ProductIndexBootstrap). Lỗi khác, kể cả status ≥ 400, trả ra. Vòng
// thử lại như lệnh ghi (goiGhi).
func (c *Client) CoAlias(ctx context.Context, ten string) (bool, error) {
	_, err := c.goiGhi(ctx, "exists alias", func(g *elastic.Client) (*esapi.Response, error) {
		return g.Indices.ExistsAlias([]string{ten}, g.Indices.ExistsAlias.WithContext(ctx))
	})
	var re *ResponseError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

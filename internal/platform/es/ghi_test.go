package es

// Ba lệnh ghi của worker search-sync / search-category-moved (SP4a Task 11,
// spec SP4 §4.5–§4.6), so với request mà @elastic/elasticsearch 8.19 của
// Nest 475ac71 gửi (đo bằng p-offline --module worker-search-sync): PUT
// /products/_doc/<id>?refresh=false, DELETE /products/_doc/<id>, POST
// /_bulk?refresh=false; id qua encodeURIComponent; thân gzip.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestIndex_RequestNhuNest(t *testing.T) {
	g := moiESGia(t, traJSON(201, `{"result":"created"}`))
	doc := []byte(`{"productId":"a","name":"Áo \"x\""}`)
	if err := clientThu(t, g.srv.URL, 2, 3000).Index(context.Background(), "products",
		"01900000-0000-7000-8000-000000600001", doc, "false"); err != nil {
		t.Fatalf("Index lỗi: %v", err)
	}
	req := g.daNhan()
	if len(req) != 1 {
		t.Fatalf("số lượt = %d, muốn 1", len(req))
	}
	r := req[0]
	if r.method != http.MethodPut || r.path != "/products/_doc/01900000-0000-7000-8000-000000600001" || r.rawQuery != "refresh=false" {
		t.Errorf("request = %s %s?%s, muốn PUT /products/_doc/<id>?refresh=false", r.method, r.path, r.rawQuery)
	}
	if r.contentEncoding != "gzip" || string(r.than) != string(doc) {
		t.Errorf("thân = %q (%s), muốn gzip của %s", r.than, r.contentEncoding, doc)
	}
}

// encodeURIComponent: id `{uuid}` (Postgres nhận, Prisma tìm được view) đi
// thành %7B…%7D như Nest gửi.
func TestIndex_IDQuaEncodeURIComponent(t *testing.T) {
	var raw string
	g := moiESGia(t, func(w http.ResponseWriter, r *http.Request) {
		raw = r.URL.EscapedPath()
		traJSON(200, `{}`)(w, r)
	})
	if err := clientThu(t, g.srv.URL, 2, 3000).Index(context.Background(), "products",
		"{01900000-0000-7000-8000-000000600001}", []byte(`{}`), "false"); err != nil {
		t.Fatal(err)
	}
	if want := "/products/_doc/%7B01900000-0000-7000-8000-000000600001%7D"; raw != want {
		t.Errorf("path thô = %s, muốn %s", raw, want)
	}
}

func TestMaHoaURIComponent(t *testing.T) {
	for vao, ra := range map[string]string{
		"aZ09-_.!~*'()": "aZ09-_.!~*'()",
		"{a}/b?c#d e":   "%7Ba%7D%2Fb%3Fc%23d%20e",
		"$&+,:;=@":      "%24%26%2B%2C%3A%3B%3D%40",
		"Đ":             "%C4%90",
	} {
		if got := maHoaURIComponent(vao); got != ra {
			t.Errorf("maHoaURIComponent(%q) = %q, muốn %q", vao, got, ra)
		}
	}
}

func TestDelete_RequestNhuNest(t *testing.T) {
	g := moiESGia(t, traJSON(200, `{"result":"deleted"}`))
	if err := clientThu(t, g.srv.URL, 2, 3000).Delete(context.Background(), "products",
		"01900000-0000-7000-8000-000000600004"); err != nil {
		t.Fatalf("Delete lỗi: %v", err)
	}
	req := g.daNhan()
	if len(req) != 1 || req[0].method != http.MethodDelete || req[0].path != "/products/_doc/01900000-0000-7000-8000-000000600004" ||
		req[0].rawQuery != "" || len(req[0].than) != 0 {
		t.Errorf("request = %+v, muốn một DELETE /products/_doc/<id> không query, không thân", req)
	}
}

// 404 là ResponseError (Nest: ném, deleteProduct mới nuốt), giữ thân nguyên
// văn để bên gọi đọc statusCode như @elastic/transport.
func TestDelete_404LaResponseError(t *testing.T) {
	g := moiESGia(t, traJSON(404, `{"found":false}`))
	err := clientThu(t, g.srv.URL, 2, 3000).Delete(context.Background(), "products", "x")
	var re *ResponseError
	if !errors.As(err, &re) || re.Status != 404 || string(re.Body) != `{"found":false}` {
		t.Fatalf("err = %v, muốn *ResponseError 404 kèm thân", err)
	}
	if n := g.luot.Load(); n != 1 {
		t.Errorf("số lượt = %d, muốn 1", n)
	}
}

func TestBulk_RequestNhuNest_TraThan(t *testing.T) {
	g := moiESGia(t, traJSON(200, `{"errors":false,"items":[]}`))
	than := []byte("{\"index\":{\"_index\":\"products\",\"_id\":\"a\"}}\n{\"productId\":\"a\"}\n")
	got, err := clientThu(t, g.srv.URL, 2, 3000).Bulk(context.Background(), than, "false")
	if err != nil {
		t.Fatalf("Bulk lỗi: %v", err)
	}
	if string(got) != `{"errors":false,"items":[]}` {
		t.Errorf("thân trả = %s", got)
	}
	req := g.daNhan()
	if len(req) != 1 || req[0].method != http.MethodPost || req[0].path != "/_bulk" || req[0].rawQuery != "refresh=false" ||
		string(req[0].than) != string(than) {
		t.Errorf("request = %+v, muốn POST /_bulk?refresh=false với thân NDJSON nguyên văn", req)
	}
}

// 502/503/504: client thử lại như Search (maxRetries 2 ⇒ 3 lượt), cùng thân.
func TestGhi_503Thu3Luot(t *testing.T) {
	for ten, goi := range map[string]func(c *Client) error{
		"index":  func(c *Client) error { return c.Index(context.Background(), "products", "a", []byte(`{}`), "false") },
		"delete": func(c *Client) error { return c.Delete(context.Background(), "products", "a") },
		"bulk": func(c *Client) error {
			_, err := c.Bulk(context.Background(), []byte("{}\n{}\n"), "false")
			return err
		},
	} {
		t.Run(ten, func(t *testing.T) {
			g := moiESGia(t, traJSON(503, `{}`))
			err := goi(clientThu(t, g.srv.URL, 2, 3000))
			var re *ResponseError
			if !errors.As(err, &re) || re.Status != 503 {
				t.Fatalf("err = %v, muốn *ResponseError 503", err)
			}
			if n := g.luot.Load(); n != 3 {
				t.Errorf("số lượt = %d, muốn 3", n)
			}
		})
	}
}

// 2xx thiếu X-Elastic-Product: lỗi product check như Search.
func TestGhi_ThieuXElasticProduct(t *testing.T) {
	g := moiESGia(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	err := clientThu(t, g.srv.URL, 2, 3000).Index(context.Background(), "products", "a", []byte(`{}`), "false")
	if err == nil || TenLoiNest(err) != "ProductNotSupportedError" {
		t.Fatalf("err = %v, muốn lỗi product check", err)
	}
}

// 2xx có Content-Type JSON mà thân hỏng: DeserializationError như client Nest
// (Index/Delete cũng vậy dù không đọc thân); thân rỗng thì không.
func TestGhi_Than2xxKhongPhaiJSON(t *testing.T) {
	g := moiESGia(t, traJSON(200, `abc`))
	if err := clientThu(t, g.srv.URL, 2, 3000).Delete(context.Background(), "products", "a"); err == nil ||
		!strings.Contains(err.Error(), "DeserializationError") {
		t.Errorf("thân hỏng: err = %v", err)
	}
	g = moiESGia(t, traJSON(200, ``))
	if err := clientThu(t, g.srv.URL, 2, 3000).Delete(context.Background(), "products", "a"); err != nil {
		t.Errorf("thân rỗng: err = %v", err)
	}
}

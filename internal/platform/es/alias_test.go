package es

import (
	"context"
	"net/http"
	"testing"
)

func TestCoAlias(t *testing.T) {
	for _, ca := range []struct {
		status  int
		co, loi bool
	}{{200, true, false}, {404, false, false}, {500, false, true}, {401, false, true}} {
		g := moiESGia(t, traJSON(ca.status, ""))
		co, err := clientThu(t, g.srv.URL, 2, 3000).CoAlias(context.Background(), "products")
		if co != ca.co || (err != nil) != ca.loi {
			t.Errorf("HTTP %d: = %v, %v; muốn %v, lỗi %v", ca.status, co, err, ca.co, ca.loi)
		}
		if req := g.daNhan(); len(req) != 1 || req[0].method != http.MethodHead || req[0].path != "/_alias/products" {
			t.Errorf("HTTP %d: request = %+v, muốn một HEAD /_alias/products", ca.status, req)
		}
	}
	if co, err := clientThu(t, "http://127.0.0.1:9", 0, 3000).CoAlias(context.Background(), "products"); co || err == nil {
		t.Errorf("cổng chết: = %v, %v; muốn lỗi", co, err)
	}
}

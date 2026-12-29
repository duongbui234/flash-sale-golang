package es

// Lệnh quản lý index của POST /admin/search/reindex (SP6 lát 1). Request mẫu
// chụp từ ProductIndexMigrator của Nest 7919b98 trỏ vào một server HTTP tạm.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLayAlias_RequestNhuNest_404TraThan(t *testing.T) {
	for _, ca := range []struct {
		status int
		than   string
	}{
		{200, `{"products_v1_2":{"aliases":{"products":{}}}}`},
		{404, `{"error":"alias [products] missing","status":404}`},
	} {
		g := moiESGia(t, traJSON(ca.status, ca.than))
		than, err := clientThu(t, g.srv.URL, 2, 3000).LayAlias(context.Background(), "products")
		if err != nil || string(than) != ca.than {
			t.Errorf("HTTP %d: thân = %s, lỗi = %v; muốn %s", ca.status, than, err, ca.than)
		}
		req := g.daNhan()
		if len(req) != 1 || req[0].method != http.MethodGet || req[0].path != "/_alias/products" || req[0].rawQuery != "" {
			t.Errorf("request = %+v, muốn một GET /_alias/products", req)
		}
	}
}

func TestQuanLyIndex_RequestNhuNest(t *testing.T) {
	const than = `{"a":"Áo"}`
	for ten, ca := range map[string]struct {
		goi                 func(*Client) error
		method, path, query string
	}{
		"tạo": {func(c *Client) error { return c.TaoIndex(context.Background(), "products_v9", []byte(than)) },
			http.MethodPut, "/products_v9", ""},
		"chép": {func(c *Client) error { _, err := c.ChepIndex(context.Background(), []byte(than)); return err },
			http.MethodPost, "/_reindex", "refresh=true&wait_for_completion=true"},
		"đổi alias": {func(c *Client) error { return c.DoiAlias(context.Background(), []byte(than)) },
			http.MethodPost, "/_aliases", ""},
	} {
		t.Run(ten, func(t *testing.T) {
			g := moiESGia(t, traJSON(200, `{"acknowledged":true}`))
			if err := ca.goi(clientThu(t, g.srv.URL, 2, 3000)); err != nil {
				t.Fatal(err)
			}
			req := g.daNhan()
			if len(req) != 1 || req[0].method != ca.method || req[0].path != ca.path || req[0].rawQuery != ca.query || string(req[0].than) != than {
				t.Errorf("request = %+v, muốn %s %s?%s", req, ca.method, ca.path, ca.query)
			}
			// 400 (vd index đã có, tài liệu trái mapping) là ResponseError.
			g = moiESGia(t, traJSON(400, `{"error":{"type":"x"},"status":400}`))
			var re *ResponseError
			if err := ca.goi(clientThu(t, g.srv.URL, 2, 3000)); !errors.As(err, &re) || re.Status != 400 {
				t.Errorf("HTTP 400: lỗi = %v, muốn ResponseError 400", err)
			}
		})
	}
}

// requestTimeout 60000 của riêng lệnh chép: ES trả lời chậm hơn hạn chung vẫn
// thành công, trong khi lệnh khác hết giờ.
func TestChepIndex_HanRieng_KhongTheoHanChung(t *testing.T) {
	if hanChepIndex != 60*time.Second {
		t.Errorf("hanChepIndex = %v, muốn 60 s như Nest", hanChepIndex)
	}
	g := moiESGia(t, choRoiTra(400*time.Millisecond))
	c := clientThu(t, g.srv.URL, 0, 100)
	if _, err := c.ChepIndex(context.Background(), []byte(`{}`)); err != nil {
		t.Errorf("ChepIndex quá hạn chung: %v, muốn thành công", err)
	}
	if err := c.DoiAlias(context.Background(), []byte(`{}`)); err == nil || TenLoiNest(err) != "TimeoutError" {
		t.Errorf("DoiAlias quá hạn chung: %v, muốn TimeoutError", err)
	}
	if than, err := c.LayAlias(context.Background(), "products"); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("LayAlias quá hạn chung: %s, %v; muốn lỗi hết giờ", than, err)
	}
}

package es

// Test trên Elasticsearch THẬT, chỉ chạy local (spec SP1 §13.2, S34, QĐ2).
// CHỈ ĐỌC: GET _cluster/health và POST _search. CI không có ES
// (ELASTICSEARCH_NODE trỏ cổng trống) nên luôn skip, và skip báo to như job
// schema-drift.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

func esThat(t *testing.T) (*Client, *config.Config) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("ELASTICSEARCH_NODE") == "" {
		t.Fatal("ELASTICSEARCH_NODE chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.ClusterHealth(ctx); err != nil {
		t.Skipf("!!! KHÔNG nối được Elasticsearch ở %s (%v) — test ES THẬT BỊ BỎ QUA. CI luôn bỏ qua "+
			"(không có ES); ở máy dev: bật ES rồi chạy lại make test-int.", cfg.ElasticsearchNode, err)
	}
	return c, cfg
}

// boTook giải thân response ES và bỏ `took` (thời gian, đổi mỗi lần).
func boTook(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("thân ES không phải JSON object: %v\n%s", err, raw)
	}
	delete(m, "took")
	return m
}

// Thân gzip của client cho cùng response với request thường (không nén,
// stdlib): ES giải thân gzip đúng, product check qua, response đi nguyên văn.
func TestSearch_ESThat_GzipCungKetQuaVoiRequestThuong(t *testing.T) {
	c, cfg := esThat(t)
	than := []byte(`{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"bronze","operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	quaClient, err := c.Search(ctx, "products", than)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(cfg.ElasticsearchNode, "/")+"/products/_search", bytes.NewReader(than))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request thường: %v", err)
	}
	defer res.Body.Close()
	thuong, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("request thường: status %d, lỗi %v, thân %s", res.StatusCode, err, thuong)
	}

	a, b := boTook(t, quaClient), boTook(t, thuong)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("response qua client khác request thường:\n client = %s\n thường = %s", quaClient, thuong)
	}
	hits, _ := a["hits"].(map[string]any)["hits"].([]any)
	if len(hits) == 0 || len(hits) > 5 {
		t.Errorf("số hit = %d, muốn 1..5 (size 5; 'bronze' có hit trên index dev)", len(hits))
	}
}

// Index không tồn tại: ES trả 404 index_not_found_exception ⇒ *ResponseError
// với thân nguyên văn (res.IsError()).
func TestSearch_ESThat_IndexKhongTonTai_ResponseError404(t *testing.T) {
	c, _ := esThat(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := c.Search(ctx, "gotest-khong-ton-tai", []byte(`{"size":0}`))
	var re *ResponseError
	if !errors.As(err, &re) {
		t.Fatalf("lỗi = %v, muốn *ResponseError", err)
	}
	if re.Status != http.StatusNotFound || !bytes.Contains(re.Body, []byte("index_not_found_exception")) {
		t.Errorf("ResponseError = {%d, %s}, muốn 404 index_not_found_exception", re.Status, re.Body)
	}
}

package search

// Test trên Elasticsearch THẬT, chỉ chạy local (spec SP1 §13.2 "Test ES thật",
// S34, QĐ2). CHỈ ĐỌC: GET _cluster/health và POST products/_search. CI không có
// ES (ELASTICSEARCH_NODE trỏ cổng trống) nên luôn skip, và skip báo to.
//
// Mỗi phép so gửi CẢ body Nest (đã ghi) LẪN body Go dựng từ path lên cùng ES
// đang chạy: hai response (bỏ `took`) phải bằng nhau, nên test bền với việc
// index đổi.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

func esThat(t *testing.T) *es.Client {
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
	c, err := es.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.ClusterHealth(ctx); err != nil {
		t.Skipf("!!! KHÔNG nối được Elasticsearch ở %s (%v) — test ES THẬT BỊ BỎ QUA. CI luôn bỏ qua "+
			"(không có ES); ở máy dev: bật ES rồi chạy lại make test-int.", cfg.ElasticsearchNode, err)
	}
	return c
}

// soResponseES gửi hai body lên ES và so hai response sau khi bỏ `took`.
func soResponseES(t *testing.T, c *es.Client, ten string, nest, goBody []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var kq [2]map[string]any
	for i, b := range [][]byte{nest, goBody} {
		raw, err := c.Search(ctx, aliasSanPham, b)
		if err != nil {
			t.Fatalf("%s: ES: %v", ten, err)
		}
		if err := json.Unmarshal(raw, &kq[i]); err != nil {
			t.Fatalf("%s: response ES: %v", ten, err)
		}
		delete(kq[i], "took")
	}
	if !reflect.DeepEqual(kq[0], kq[1]) {
		t.Errorf("%s: ES trả khác nhau cho body Nest và body Go\n  Nest: %v\n  Go:   %v", ten, kq[0], kq[1])
	}
}

// Body Go và body Nest ra cùng response trên ES dev: mọi path 200 của corpus
// body ES (testdata), và mọi VCR đã chụp (test/golden/es/*.json, Task 10 của
// lát 1d.1 trở đi).
func TestBodyGoiY_ESThat_CungResponseBodyNest(t *testing.T) {
	c := esThat(t)
	so := 0
	for _, d := range docCorpusBodyES(t) {
		if d.Status != 200 {
			continue
		}
		q, err := docSuggest(jsquery.Parse(rawQuery(d.Path)))
		if err != nil {
			t.Fatalf("%s: %v", d.Path, err)
		}
		goBody, err := dungBodyGoiY(q)
		if err != nil {
			t.Fatal(err)
		}
		soResponseES(t, c, d.Path, []byte(d.BodyRaw), goBody)
		so++
	}

	vcr, err := os.ReadDir(golden.ESDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	soVCR := 0
	for _, f := range vcr {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok {
			continue
		}
		v, err := golden.DocVCR(id)
		if err != nil {
			t.Fatal(err)
		}
		duong, query, _ := strings.Cut(v.Path, "?")
		if strings.TrimSuffix(duong, "/") != "/api/v1/search/suggest" {
			t.Errorf("VCR %s: path %s chưa được hỗ trợ (lát 1d.2 thêm /search)", id, v.Path)
			continue
		}
		q, err := docSuggest(jsquery.Parse(query))
		if err != nil {
			t.Fatalf("VCR %s: %v", id, err)
		}
		goBody, err := dungBodyGoiY(q)
		if err != nil {
			t.Fatal(err)
		}
		soResponseES(t, c, "VCR "+id, v.Request.Body, goBody)
		soVCR++
	}
	t.Logf("ES thật: %d path của corpus, %d VCR — body Go và body Nest cùng response", so, soVCR)
	if so < 44 {
		t.Errorf("chỉ so %d path của corpus, muốn ≥ 44", so)
	}
}

// Package testes cho test dùng một Elasticsearch TẠM mà test được xoá mọi index
// products_v* (SP6 lát 1). Địa chỉ ở ES_THAT; không đặt thì ca test skip.
//
// An toàn: ES_THAT phải là 127.0.0.1, khác cổng 9200 và khác ELASTICSEARCH_NODE
// (Elasticsearch của dev). Chốt là hàm thuần kiemURL, chạy trước request đầu.
package testes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// ES là một Elasticsearch tạm.
type ES struct{ URL string }

// Mo trả Elasticsearch tạm ở ES_THAT đã xoá sạch index products_v*, và xoá lại
// khi test xong. Vắng ES_THAT hay -short ⇒ skip.
func Mo(t *testing.T) *ES {
	t.Helper()
	dc := os.Getenv("ES_THAT")
	if testing.Short() || dc == "" {
		t.Skip("cần Elasticsearch tạm: đặt ES_THAT=http://127.0.0.1:<cổng>, chạy không có -short")
	}
	if err := kiemURL(dc, os.Getenv("ELASTICSEARCH_NODE")); err != nil {
		t.Fatal(err)
	}
	giuKhoa(t, dc)
	e := &ES{URL: strings.TrimSuffix(dc, "/")}
	xoa := func() {
		if err := e.XoaSach(); err != nil {
			t.Fatalf("testes: %v", err)
		}
	}
	xoa()
	t.Cleanup(xoa)
	return e
}

func kiemURL(dc, dev string) error {
	u, err := url.Parse(dc)
	if err != nil {
		return fmt.Errorf("testes: ES_THAT hỏng: %w", err)
	}
	if u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Port() == "9200" {
		return fmt.Errorf("testes: ES_THAT=%s phải là 127.0.0.1 với cổng khác 9200", dc)
	}
	if v, err := url.Parse(dev); err == nil && v.Port() == u.Port() {
		return fmt.Errorf("testes: ES_THAT trùng cổng ELASTICSEARCH_NODE (%s): test sẽ xoá index", dev)
	}
	return nil
}

var khach = &http.Client{Timeout: 30 * time.Second}

// Goi gửi một request; status ≥ 400 là lỗi, trừ 404 khi cho404.
func (e *ES) Goi(method, duong string, than string, cho404 bool) ([]byte, error) {
	req, err := http.NewRequest(method, e.URL+duong, strings.NewReader(than))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := khach.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 && (res.StatusCode != http.StatusNotFound || !cho404) {
		return nil, fmt.Errorf("%s %s: HTTP %d: %s", method, duong, res.StatusCode, b)
	}
	return b, nil
}

// Index trả tên mọi index products_v*, theo thứ tự chữ.
func (e *ES) Index() ([]string, error) {
	b, err := e.Goi(http.MethodGet, "/_cat/indices/products_v*?format=json&h=index", "", true)
	if err != nil {
		return nil, err
	}
	var ds []struct{ Index string }
	if err := json.Unmarshal(b, &ds); err != nil {
		return nil, fmt.Errorf("đọc _cat/indices: %w (%s)", err, b)
	}
	ten := make([]string, len(ds))
	for i, d := range ds {
		ten[i] = d.Index
	}
	slices.Sort(ten)
	return ten, nil
}

// XoaSach xoá mọi index products_v* (kéo theo alias của chúng).
func (e *ES) XoaSach() error {
	ten, err := e.Index()
	if err != nil || len(ten) == 0 {
		return err
	}
	_, err = e.Goi(http.MethodDelete, "/"+strings.Join(ten, ","), "", true)
	return err
}

// Alias trả các index đứng sau alias products.
func (e *ES) Alias() ([]string, error) {
	b, err := e.Goi(http.MethodGet, "/_cat/aliases/products?format=json&h=index", "", true)
	if err != nil {
		return nil, err
	}
	var ds []struct{ Index string }
	if err := json.Unmarshal(b, &ds); err != nil {
		return nil, fmt.Errorf("đọc _cat/aliases: %w (%s)", err, b)
	}
	ra := make([]string, len(ds))
	for i, d := range ds {
		ra[i] = d.Index
	}
	slices.Sort(ra)
	return ra, nil
}

// Anh là trạng thái so được của một index: cấu hình (bỏ phần Elasticsearch tự
// sinh: uuid, version, ngày tạo, tên) và mọi tài liệu theo _id.
type Anh struct {
	Settings json.RawMessage            `json:"settings"`
	Mappings json.RawMessage            `json:"mappings"`
	TaiLieu  map[string]json.RawMessage `json:"taiLieu"`
}

// Chup trả alias và ảnh của mọi index products_v*. JSON của nó tất định.
func (e *ES) Chup() (alias []string, index map[string]Anh, err error) {
	if alias, err = e.Alias(); err != nil {
		return nil, nil, err
	}
	ten, err := e.Index()
	if err != nil {
		return nil, nil, err
	}
	index = map[string]Anh{}
	if len(ten) == 0 {
		return alias, index, nil
	}
	if _, err = e.Goi(http.MethodPost, "/products_v*/_refresh", "", true); err != nil {
		return nil, nil, err
	}
	for _, t := range ten {
		a, err := e.chupMot(t)
		if err != nil {
			return nil, nil, err
		}
		index[t] = a
	}
	return alias, index, nil
}

func (e *ES) chupMot(ten string) (Anh, error) {
	b, err := e.Goi(http.MethodGet, "/"+ten, "", false)
	if err != nil {
		return Anh{}, err
	}
	var ch map[string]struct {
		Mappings any
		Settings struct{ Index map[string]any }
	}
	if err := json.Unmarshal(b, &ch); err != nil {
		return Anh{}, err
	}
	for _, k := range []string{"uuid", "version", "creation_date", "provided_name"} {
		delete(ch[ten].Settings.Index, k)
	}
	a := Anh{TaiLieu: map[string]json.RawMessage{}}
	if a.Settings, err = json.Marshal(ch[ten].Settings.Index); err != nil {
		return Anh{}, err
	}
	if a.Mappings, err = json.Marshal(ch[ten].Mappings); err != nil {
		return Anh{}, err
	}
	b, err = e.Goi(http.MethodPost, "/"+ten+"/_search", `{"size":10000,"query":{"match_all":{}}}`, false)
	if err != nil {
		return Anh{}, err
	}
	var kq struct {
		Hits struct {
			Total struct{ Value int }
			Hits  []struct {
				ID     string          `json:"_id"`
				Source json.RawMessage `json:"_source"`
			}
		}
	}
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&kq); err != nil {
		return Anh{}, err
	}
	if kq.Hits.Total.Value != len(kq.Hits.Hits) {
		return Anh{}, fmt.Errorf("%s có %d tài liệu, chỉ đọc được %d", ten, kq.Hits.Total.Value, len(kq.Hits.Hits))
	}
	for _, h := range kq.Hits.Hits {
		a.TaiLieu[h.ID] = h.Source
	}
	return a, nil
}

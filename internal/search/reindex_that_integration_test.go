package search

// Reindex trên Elasticsearch thật (tạm, ES_THAT): cấu hình index tạo ra, số tài
// liệu, và alias giữ nguyên khi chép hỏng.

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/test/testes"
)

func goiES(t *testing.T, e *testes.ES, method, duong, than string) {
	t.Helper()
	if _, err := e.Goi(method, duong, than, false); err != nil {
		t.Fatal(err)
	}
}

func chupES(t *testing.T, e *testes.ES) ([]string, map[string]testes.Anh) {
	t.Helper()
	alias, index, err := e.Chup()
	if err != nil {
		t.Fatal(err)
	}
	return alias, index
}

func TestReindex_ESThat(t *testing.T) {
	e := testes.Mo(t)
	pool := poolDongBo(t)
	c := clientES(t, e.URL)
	x := &reindexer{es: c, dongBo: func() *DongBo { return dongBoClient(t, c, productview.NewReader(pool), 3000) },
		now: time.Now, env: "development", log: slog.New(slog.DiscardHandler)}
	ctx := context.Background()

	// Alias chưa có (NB-187): 500, index mồ côi, alias vẫn chưa có.
	if _, err := x.Reindex(ctx, chuoi("1"), true); err == nil || maLoi(err) != 500 {
		t.Errorf("alias chưa có: lỗi = %v, muốn 500", err)
	}
	if alias, index := chupES(t, e); len(alias) != 0 || len(index) != 1 {
		t.Errorf("alias chưa có: alias %q, %d index; muốn không alias, một index mồ côi", alias, len(index))
	}

	// Chế độ thường: chép đúng tài liệu của index cũ, kể cả tài liệu lạ.
	goiES(t, e, "PUT", "/products_v1/_alias/products", "")
	goiES(t, e, "PUT", "/products_v1/_doc/la?refresh=true", `{"name":"chỉ có ở index cũ"}`)
	kq, err := x.Reindex(ctx, chuoi("2"), false)
	if err != nil || kq.DocsCopied != 1 || !slices.Equal(kq.OldIndices, []string{"products_v1"}) || kq.Backfill != nil {
		t.Fatalf("thường: %+v, %v", kq, err)
	}
	alias, index := chupES(t, e)
	if !slices.Equal(alias, []string{"products_v2"}) || len(index["products_v2"].TaiLieu) != 1 || len(index["products_v1"].TaiLieu) != 1 {
		t.Errorf("thường: alias %q, products_v2 có %d tài liệu", alias, len(index["products_v2"].TaiLieu))
	}

	// fullBackfill: thêm mọi view chưa xoá của Postgres, kể cả ẩn.
	var soView int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM catalog.product_view WHERE deleted = 0").Scan(&soView); err != nil {
		t.Fatal(err)
	}
	kq, err = x.Reindex(ctx, chuoi("3"), true)
	if err != nil || kq.Backfill == nil || *kq.Backfill != (KetQuaBackfill{Total: soView, Indexed: soView}) || soView <= loNapLai/2 {
		t.Fatalf("fullBackfill: %+v, %v; muốn nạp %d view", kq.Backfill, err, soView)
	}
	if alias, index = chupES(t, e); !slices.Equal(alias, []string{"products_v3"}) || len(index["products_v3"].TaiLieu) != soView+1 {
		t.Errorf("fullBackfill: alias %q, %d tài liệu; muốn products_v3, %d", alias, len(index["products_v3"].TaiLieu), soView+1)
	}

	// Trùng tên index đang dùng ⇒ 400; trùng tên index cũ ⇒ ES từ chối, 500.
	if _, err := x.Reindex(ctx, chuoi("3"), false); maLoi(err) != 400 {
		t.Errorf("trùng index đang dùng: %v, muốn 400", err)
	}
	if _, err := x.Reindex(ctx, chuoi("2"), false); maLoi(err) != 500 {
		t.Errorf("trùng index cũ: %v, muốn 500", err)
	}

	// Tài liệu trái mapping strict làm chép hỏng: 500, alias ở nguyên index cũ.
	goiES(t, e, "PUT", "/products_v0", `{"mappings":{"dynamic":true},"settings":{"number_of_replicas":0}}`)
	goiES(t, e, "PUT", "/products_v0/_doc/hong?refresh=true", `{"truongLa":1}`)
	goiES(t, e, "POST", "/_aliases", `{"actions":[{"remove":{"index":"products_v3","alias":"products"}},{"add":{"index":"products_v0","alias":"products"}}]}`)
	if _, err := x.Reindex(ctx, chuoi("4"), true); err == nil || maLoi(err) != 500 {
		t.Errorf("chép hỏng: lỗi = %v, muốn 500", err)
	}
	if alias, index = chupES(t, e); !slices.Equal(alias, []string{"products_v0"}) || len(index["products_v0"].TaiLieu) != 1 {
		t.Errorf("chép hỏng: alias %q, muốn còn products_v0", alias)
	}

	// Cấu hình Elasticsearch hiểu được giống cấu hình đã gửi.
	var m struct{ Dynamic string }
	if err := json.Unmarshal(index["products_v3"].Mappings, &m); err != nil || m.Dynamic != "strict" {
		t.Errorf("mapping = %s, %v", index["products_v3"].Mappings, err)
	}
}

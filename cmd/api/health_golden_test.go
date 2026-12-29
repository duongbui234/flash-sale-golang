// cmd/api/health_golden_test.go
//
// GET /api/v1/health/ready qua router THẬT (buildRouter: middleware.Base bọc
// cây chi) so với golden do scripts/probe/p-health-down.mjs chụp. Đây là bản
// thay cho replay của test/contract, vốn bỏ qua các golden này (notServedYet:
// replay cần làm sập hạ tầng dùng chung). Chỉ gồm hai kịch bản dựng được KHÔNG
// cần hạ tầng; các kịch bản còn lại (chỉ Redis sập, chỉ RabbitMQ/ES down) cần
// phụ thuộc khác đang up và được khoá ở internal/health/handler_test.go.
//
// So như TestRouter_KhopGoldenNestJS_KhongCanHaTang: status, BYTE body (data
// là null nên byteNestJS dựng lại được), header hai chiều trừ volatile.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// diaChiChet trả host:port của diaChiESChet (127.0.0.1:9): không tiến trình
// nào nghe, dial bị từ chối ngay. Cổng cố định, không phải "listen
// 127.0.0.1:0 rồi Close": cổng vừa đóng nằm trong dải cổng tạm, OS cấp lại
// được cho server giả của một package test chạy song song ⇒ nối nhầm (I-1
// review cuối 1d.1).
func diaChiChet(*testing.T) string { return strings.TrimPrefix(diaChiESChet, "http://") }

// depsMoiPhuThuocSap: testDeps() với Pool/Redis/ES là driver THẬT trỏ vào
// cổng không ai nghe, MQ là mq.Conn giá trị 0 (Connected() = false).
func depsMoiPhuThuocSap(t *testing.T) routerDeps {
	t.Helper()
	addr := diaChiChet(t)
	d := testDeps()

	pool, err := pgxpool.New(context.Background(), "postgres://probe:probe@"+addr+"/probe?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })
	esc, err := es.New(&config.Config{ElasticsearchNode: "http://" + addr})
	if err != nil {
		t.Fatal(err)
	}

	d.Pool, d.Redis, d.MQ, d.ES = pool, rdb, &mq.Conn{}, esc
	return d
}

func TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		golden string
		deps   func(t *testing.T) routerDeps
	}{
		{
			ten: "đang shutdown", golden: "health-ready-shutting-down",
			deps: func(*testing.T) routerDeps {
				// Pool/Redis/MQ/ES = nil: nhánh shutdown trả 503 trước mọi
				// indicator, không chạm tới chúng.
				d := testDeps()
				d.Readiness.MarkNotReady()
				return d
			},
		},
		{
			// Probe ca all-down: NestJS trả ĐÚNG response của db-down (so cả
			// byte body) khi mọi phụ thuộc cùng sập.
			ten: "mọi phụ thuộc sập", golden: "health-ready-db-down",
			deps: depsMoiPhuThuocSap,
		},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rec, err := golden.Load(tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			h := buildRouter(tc.deps(t))
			// /health là bản cũ của /health/ready: legacy() gọi thẳng ready()
			// (health.controller.ts:80-85), nên dùng chung golden.
			for _, path := range []string{rec.Request.Path, "/api/v1/health"} {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(rec.Request.Method, path, nil)
				// Probe p-health-down gửi X-Correlation-ID cố định (thân lỗi Nest
				// 475ac71 mang nó).
				req.Header.Set("X-Correlation-ID", "p-health-down")
				h.ServeHTTP(w, req)
				body := w.Body.Bytes()

				if w.Code != rec.Status {
					t.Errorf("%s: status = %d, golden NestJS = %d; body Go: %s", path, w.Code, rec.Status, body)
				}
				if _, coDetails := rec.Body.(map[string]any)["details"]; coDetails {
					// details lồng: thứ tự key của Nest không còn trong golden ⇒ so
					// có cấu trúc (thứ tự do internal/health khoá).
					var got any
					if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, rec.Body) {
						t.Errorf("%s: body khác golden:\n  Go     = %s\n  golden = %#v", path, body, rec.Body)
					}
				} else if want := byteNestJS(t, rec); !bytes.Equal(body, want) {
					t.Errorf("%s: body khác byte NestJS:\n  Go     = %q\n  NestJS = %q", path, body, want)
				}
				soSanhHeaderGolden(t, rec, w.Header())
			}
		})
	}
}

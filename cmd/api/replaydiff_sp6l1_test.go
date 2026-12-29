// cmd/api/replaydiff_sp6l1_test.go
//
// Parallel replay của SP6 lát 1: năm route quản trị, app Nest offline trên dist 7919b98 và
// router Go trên cùng seed. Bật bằng RUN_REPLAYDIFF=1; phần tìm kiếm cần thêm Elasticsearch
// tạm (ES_THAT) và RabbitMQ tạm (RABBITMQ_URL, RABBITMQ_MGMT_URL, RABBITMQ_TEST_XOA_SACH=1).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testes"
	"github.com/ddevtk/flash-sale-golang/test/testmq"
)

var bangView = []replaydiff.Bang{
	{Ten: "catalog.product_view", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
}

// TestReplaydiff_6l1ProductView: hai route dựng lại product view trên seed product-view.sql.
func TestReplaydiff_6l1ProductView(t *testing.T) {
	replaydiff4b(t, "pv-quantri", "product-view.sql", bangView, replaydiff.KichBan6l1ProductView)
}

// TestReplaydiff_6l1Search: ba route quản trị tìm kiếm. Hai bên lần lượt chạy trên cùng một
// Elasticsearch và một vhost RabbitMQ, đặt lại trước mỗi ca. Sau mỗi bước, một hàm chung chụp
// alias, cấu hình index, tài liệu, tin còn ở DLQ và tin đã phát lại vào khoá Redis "chup", để
// khung so như mọi khoá Redis khác.
func TestReplaydiff_6l1Search(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15, ES_THAT, RabbitMQ tạm")
	}
	if os.Getenv("ES_THAT") == "" || os.Getenv("RABBITMQ_TEST_XOA_SACH") != "1" {
		t.Fatal("RUN_REPLAYDIFF=1 mà thiếu ES_THAT hay RabbitMQ tạm (RABBITMQ_TEST_XOA_SACH=1)")
	}
	e := testes.Mo(t)
	b := moBroker6l1(t, testmq.VHost(t))
	t.Setenv("PROBE_ES_NODE", e.URL)
	t.Setenv("PROBE_RABBITMQ_URL", b.url)
	replaydiff4b(t, "search-quantri", "search-dongbo.sql", bangView, replaydiff.KichBan6l1Search, themReplay{
		deps: func(d *routerDeps) {
			cfg := *d.Cfg
			cfg.ElasticsearchNode, cfg.ElasticsearchRequestTimeoutMS, cfg.ElasticsearchMaxRetries = e.URL, 3000, 2
			cfg.ResilienceESBulkIndexTimeoutMS = 3000
			var err error
			if d.ES, err = es.New(&cfg); err != nil {
				t.Fatal(err)
			}
			if d.MQ, err = mq.NoiURL(b.url, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = d.MQ.Close() })
			d.Cfg = &cfg
		},
		datLai: func() { motBulkES, brBulkES = sync.Once{}, nil },
		boc: func(ben replaydiff.Ben, rdb *goredis.Client) replaydiff.Ben {
			return ben6l1{Ben: ben, es: e, mq: b, rdb: rdb}
		},
	})
}

type ben6l1 struct {
	replaydiff.Ben
	es  *testes.ES
	mq  *broker6l1
	rdb *goredis.Client
}

func (b ben6l1) Xoa(ctx context.Context) error {
	if err := b.es.XoaSach(); err != nil {
		return err
	}
	if err := b.mq.xoaSach(); err != nil {
		return err
	}
	return b.Ben.Xoa(ctx)
}

func (b ben6l1) Gui(ctx context.Context, m golden.MucOffline) (replaydiff.PhanHoi, error) {
	ten, co := strings.CutPrefix(m.Path, replaydiff.TienToNen)
	if !co {
		return b.Ben.Gui(ctx, m)
	}
	f := nen6l1[ten]
	if f == nil {
		return replaydiff.PhanHoi{}, fmt.Errorf("trạng thái đầu lạ %q", ten)
	}
	return replaydiff.PhanHoi{Status: http.StatusOK}, f(b)
}

func (b ben6l1) ChoAudit(ctx context.Context) error {
	if err := b.Ben.ChoAudit(ctx); err != nil {
		return err
	}
	alias, index, err := b.es.Chup()
	if err != nil {
		return err
	}
	chup := map[string]any{"alias": alias}
	if chup["dlq"], err = b.mq.xemDLQ(); err != nil {
		return err
	}
	if chup["phatLai"], err = b.mq.layPhatLai(); err != nil {
		return err
	}
	for ten, a := range index {
		muc := map[string]any{"settings": a.Settings, "mappings": a.Mappings, "soTaiLieu": len(a.TaiLieu), "taiLieu": a.TaiLieu}
		if len(a.TaiLieu) > 20 { // cả danh mục: giữ dấu băm cho gọn
			raw, err := json.Marshal(a.TaiLieu)
			if err != nil {
				return err
			}
			muc["taiLieu"] = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		chup["index "+ten] = muc
	}
	raw, err := json.Marshal(chup)
	if err != nil {
		return err
	}
	return b.rdb.RPush(ctx, "chup", raw).Err()
}

// nen6l1: trạng thái đầu theo tên trong corpus.
var nen6l1 = map[string]func(ben6l1) error{
	"alias-mot": func(b ben6l1) error { return b.nenES(true, "products_v1") },
	"alias-hai": func(b ben6l1) error { return b.nenES(true, "products_v1", "products_v0_9") },
	"mo-coi": func(b ben6l1) error {
		if err := b.nenES(true, "products_v1"); err != nil {
			return err
		}
		return b.nenES(false, "products_v3")
	},
	// Trường ngoài mapping strict của index mới: chép hỏng.
	"tai-lieu-hong": func(b ben6l1) error {
		if err := b.nenES(true, "products_v1"); err != nil {
			return err
		}
		_, err := b.es.Goi(http.MethodPut, "/products_v1/_doc/hong?refresh=true", `{"name":"hỏng","truongLa":1}`, false)
		return err
	},
	"dlq-rong": func(ben6l1) error { return nil },
	"dlq-hai": func(b ben6l1) error {
		for i := range 2 {
			if err := b.mq.chetThat(amqp.Publishing{Body: fmt.Appendf(nil, `{"productId":"p%d"}`, i), MessageId: fmt.Sprintf("m-%d", i),
				Type: "product-view.updated", Headers: amqp.Table{"x-event-id": fmt.Sprintf("e-%d", i)}}); err != nil {
				return err
			}
		}
		return nil
	},
	"dlq-tin-hong": func(b ben6l1) error {
		return b.mq.vaoDLQ(amqp.Publishing{Body: []byte("không phải JSON"), MessageId: "hong"}, amqp.Publishing{Body: []byte(`{"productId":"sau"}`), MessageId: "sau"})
	},
	"dlq-mot-tram-le-ba": func(b ben6l1) error {
		ds := make([]amqp.Publishing, 103)
		for i := range ds {
			ds[i] = amqp.Publishing{Body: fmt.Appendf(nil, `{"productId":"p-%03d"}`, i), MessageId: fmt.Sprintf("m-%03d", i)}
		}
		return b.mq.vaoDLQ(ds...)
	},
	"dlq-du-loai": func(b ben6l1) error {
		var ds []amqp.Publishing
		for i, than := range []string{`null`, `5`, `"chữ ✓"`, `[]`, `{ "b" : 1.0, "a" : [1e3, 12345678901234567890], "2":0, "1":0 }`, `{"a":1,"a":2,"__proto__":3}`,
			`{"x":"\u00e1\ud83d\ude00\ud800\u2028</script>"}`, "{\"x\":\"\xff\xfe\"}", `true`} {
			ds = append(ds, amqp.Publishing{Body: []byte(than), MessageId: fmt.Sprintf("than-%d", i)})
		}
		ds = append(ds,
			amqp.Publishing{Body: []byte(`{"khong":"thuộc tính"}`)},
			amqp.Publishing{Body: []byte(`{"du":"thuộc tính"}`), MessageId: "du", Type: "loai.khac", Timestamp: time.Unix(1700000000, 0), ContentType: "text/x-la",
				ContentEncoding: "la", CorrelationId: "c", ReplyTo: "r", AppId: "a", Priority: 3, DeliveryMode: amqp.Transient},
			amqp.Publishing{Body: []byte(`{"du":"header"}`), MessageId: "header", Headers: amqp.Table{"chuoi": "✓", "so": int64(5), "lon": int64(1) << 40, "le": 1.5,
				"dung": true, "vang": nil, "bang": amqp.Table{"a": int32(-1)}, "mang": []any{"x", int32(300)}}})
		return b.mq.vaoDLQ(ds...)
	},
}

// nenES tạo các index với mapping động, mỗi index hai tài liệu (một _id chung), đứng sau alias
// products khi coAlias.
func (b ben6l1) nenES(coAlias bool, ten ...string) error {
	for i, t := range ten {
		than := `{"settings":{"number_of_replicas":0}}`
		if coAlias {
			than = `{"settings":{"number_of_replicas":0},"aliases":{"products":{}}}`
		}
		if _, err := b.es.Goi(http.MethodPut, "/"+t, than, false); err != nil {
			return err
		}
		bulk := fmt.Sprintf(`{"index":{"_id":"chung"}}
{"name":"Áo chung %d","minPrice":%d}
{"index":{"_id":"rieng-%d"}}
{"name":"Riêng","skuAttributes":[{"key":"Size","value":["S"]}]}
`, i, 100+i, i)
		if _, err := b.es.Goi(http.MethodPost, "/"+t+"/_bulk?refresh=true", bulk, false); err != nil {
			return err
		}
	}
	return nil
}

// broker6l1 là một vhost tạm: topology của app, cộng hàng "nhan" nhận mọi tin của
// product-view.events.
type broker6l1 struct {
	url string
	ch  *amqp.Channel
}

const dlqView, hangNhan, hangNguon = "product-view.events.dlq", "nhan", "nguon"

func moBroker6l1(t *testing.T, url string) *broker6l1 {
	t.Helper()
	c, err := amqp.Dial(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	b := &broker6l1{url: url}
	if b.ch, err = c.Channel(); err != nil {
		t.Fatal(err)
	}
	if err := mq.KhaiTopology(b.ch); err != nil {
		t.Fatal(err)
	}
	for ten, tham := range map[string]amqp.Table{hangNhan: nil, hangNguon: {"x-dead-letter-exchange": "product-view.events.dlx"}} {
		if _, err := b.ch.QueueDeclare(ten, true, false, false, false, tham); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.ch.QueueBind(hangNhan, "#", "product-view.events", false, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.ch.Confirm(false); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *broker6l1) xoaSach() error {
	for _, q := range []string{dlqView, hangNhan, hangNguon} {
		if _, err := b.ch.QueuePurge(q, false); err != nil {
			return err
		}
	}
	return nil
}

func (b *broker6l1) phat(exchange, khoa string, m amqp.Publishing) error {
	dc, err := b.ch.PublishWithDeferredConfirm(exchange, khoa, false, false, m)
	if err != nil {
		return err
	}
	if !dc.Wait() {
		return fmt.Errorf("broker không nhận tin %q", m.MessageId)
	}
	return nil
}

func (b *broker6l1) vaoDLQ(ds ...amqp.Publishing) error {
	for _, m := range ds {
		if err := b.phat("product-view.events.dlx", "product-view.updated", m); err != nil {
			return err
		}
	}
	return nil
}

// chetThat: tin bị consumer từ chối rồi broker chuyển sang DLQ, nên mang x-death thật.
func (b *broker6l1) chetThat(m amqp.Publishing) error {
	truoc, err := b.ch.QueueDeclarePassive(dlqView, true, false, false, false, nil)
	if err != nil {
		return err
	}
	if err := b.phat("", hangNguon, m); err != nil {
		return err
	}
	tin, co, err := b.ch.Get(hangNguon, false)
	if err != nil || !co {
		return fmt.Errorf("lấy tin để từ chối: có=%v, %w", co, err)
	}
	if err := tin.Nack(false, false); err != nil {
		return err
	}
	for han := time.Now().Add(10 * time.Second); time.Now().Before(han); time.Sleep(5 * time.Millisecond) {
		q, err := b.ch.QueueDeclarePassive(dlqView, true, false, false, false, nil)
		if err != nil {
			return err
		}
		if q.Messages > truoc.Messages {
			return nil
		}
	}
	return fmt.Errorf("tin %q không tới DLQ", m.MessageId)
}

// xemDLQ đọc mọi tin rồi trả lại đúng chỗ.
func (b *broker6l1) xemDLQ() ([]map[string]any, error) {
	ds, cuoi, err := b.lay(dlqView, false)
	if err == nil && cuoi != 0 {
		err = b.ch.Nack(cuoi, true, true)
	}
	return ds, err
}

func (b *broker6l1) layPhatLai() ([]map[string]any, error) {
	ds, _, err := b.lay(hangNhan, true)
	return ds, err
}

func (b *broker6l1) lay(hang string, luon bool) (ds []map[string]any, cuoi uint64, err error) {
	for {
		m, co, err := b.ch.Get(hang, luon)
		if err != nil || !co {
			return ds, cuoi, err
		}
		cuoi = m.DeliveryTag
		h, err := json.Marshal(boGioChet(m.Headers))
		if err != nil {
			return nil, 0, err
		}
		ds = append(ds, map[string]any{"than": fmt.Sprintf("%q", m.Body), "headers": string(h), "exchange": m.Exchange, "khoa": m.RoutingKey,
			"messageId": m.MessageId, "type": m.Type, "gio": m.Timestamp.Unix(), "luu": m.DeliveryMode, "contentType": m.ContentType,
			"khac": fmt.Sprintf("%q %q %q %q %q %q %d", m.ContentEncoding, m.CorrelationId, m.ReplyTo, m.Expiration, m.UserId, m.AppId, m.Priority)})
	}
}

// boGioChet thay giờ thật do broker ghi trong x-death.
func boGioChet(v any) any {
	switch x := v.(type) {
	case amqp.Table:
		ra := map[string]any{}
		for k, g := range x {
			ra[k] = boGioChet(g)
		}
		return ra
	case []any:
		ra := make([]any, len(x))
		for i, g := range x {
			ra[i] = boGioChet(g)
		}
		return ra
	case time.Time:
		return "<giờ>"
	}
	return v
}

package search

// Phát lại và đếm product-view.events.dlq (SP6 lát 1): SearchDlqService của
// Nest 7919b98. Ca trên broker thật ở dlq_integration_test.go.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

// dlqGia là một hàng đợi trong bộ nhớ: tin Nack(requeue) về đầu hàng như
// RabbitMQ. vet ghi thứ tự lấy, phát, ack, nack.
type dlqGia struct {
	hang   []amqp.Delivery
	dangXL map[uint64]amqp.Delivery
	tag    uint64
	vet    []string
	dong   int
	loiGet error
	phat   func(mq.TinNhan) error
	tin    []mq.TinNhan
}

func (g *dlqGia) Get(q string, auto bool) (amqp.Delivery, bool, error) {
	if q != "product-view.events.dlq" || auto {
		return amqp.Delivery{}, false, errors.New("Get sai hàng đợi hay tự ack")
	}
	if g.loiGet != nil {
		return amqp.Delivery{}, false, g.loiGet
	}
	if len(g.hang) == 0 {
		return amqp.Delivery{}, false, nil
	}
	d := g.hang[0]
	g.hang = g.hang[1:]
	g.tag++
	d.DeliveryTag, d.Acknowledger = g.tag, g
	if g.dangXL == nil {
		g.dangXL = map[uint64]amqp.Delivery{}
	}
	g.dangXL[g.tag] = d
	g.vet = append(g.vet, "get")
	return d, true, nil
}

func (g *dlqGia) QueueDeclarePassive(q string, _, _, _, _ bool, _ amqp.Table) (amqp.Queue, error) {
	if g.loiGet != nil {
		return amqp.Queue{}, g.loiGet
	}
	return amqp.Queue{Name: q, Messages: len(g.hang)}, nil
}

func (g *dlqGia) Close() error { g.dong++; return nil }

func (g *dlqGia) Ack(tag uint64, _ bool) error {
	delete(g.dangXL, tag)
	g.vet = append(g.vet, "ack")
	return nil
}

func (g *dlqGia) Nack(tag uint64, multiple, requeue bool) error {
	d := g.dangXL[tag]
	delete(g.dangXL, tag)
	if !multiple && requeue {
		g.hang = append([]amqp.Delivery{d}, g.hang...)
	}
	g.vet = append(g.vet, "nack")
	return nil
}

func (g *dlqGia) Reject(uint64, bool) error { return errors.New("không dùng Reject") }

func (g *dlqGia) Publish(_ context.Context, m mq.TinNhan) error {
	g.vet = append(g.vet, "phat")
	if g.phat != nil {
		if err := g.phat(m); err != nil {
			return err
		}
	}
	g.tin = append(g.tin, m)
	return nil
}

func dlqThu(g *dlqGia) *dlq {
	return &dlq{moKenh: func() (kenhDLQ, error) { return g, nil }, phat: g,
		now: func() time.Time { return time.Unix(1767225600, 999_000_000) }, log: slog.New(slog.DiscardHandler)}
}

func tinDLQ(than string) amqp.Delivery {
	return amqp.Delivery{Body: []byte(than), MessageId: "m-1", Type: "cu", Headers: amqp.Table{"x-event-id": "e-1"}}
}

func nhieuTin(n int, than string) []amqp.Delivery {
	ds := make([]amqp.Delivery, n)
	for i := range ds {
		ds[i] = tinDLQ(than)
	}
	return ds
}

func TestPhatLai_GiuMessageIDVaHeader_AckSauKhiPhat(t *testing.T) {
	g := &dlqGia{hang: []amqp.Delivery{tinDLQ(` {"productId":"a\u00e9", "n":1.0} `)}}
	replayed, failed, err := dlqThu(g).PhatLai(context.Background())
	if err != nil || replayed != 1 || failed != 0 {
		t.Fatalf("= %d, %d, %v", replayed, failed, err)
	}
	if got := strings.Join(g.vet, " "); got != "get phat ack" || g.dong != 1 {
		t.Errorf("vết = %s, đóng channel %d lần; muốn get phat ack, 1", got, g.dong)
	}
	m := g.tin[0]
	if m.Exchange != "product-view.events" || m.RoutingKey != "product-view.updated" || m.Type != "product-view.updated" ||
		m.MessageID != "m-1" || m.Headers["x-event-id"] != "e-1" || m.Timestamp.Unix() != 1767225600 {
		t.Errorf("tin phát lại = %+v", m)
	}
	if string(m.Body) != `{"productId":"aé","n":1}` {
		t.Errorf("thân = %s, muốn JSON.stringify(JSON.parse(thân))", m.Body)
	}
}

// Golevelup gửi thân rỗng khi message là null; vô hướng vẫn được phát.
func TestPhatLai_ThanVoHuong(t *testing.T) {
	g := &dlqGia{hang: []amqp.Delivery{tinDLQ(`null`), tinDLQ(`0`), tinDLQ(`"a"`)}}
	if replayed, failed, err := dlqThu(g).PhatLai(context.Background()); err != nil || replayed != 3 || failed != 0 {
		t.Fatalf("= %d, %d, %v", replayed, failed, err)
	}
	if len(g.tin[0].Body) != 0 || string(g.tin[1].Body) != "0" || string(g.tin[2].Body) != `"a"` {
		t.Errorf("thân = %q, %q, %q", g.tin[0].Body, g.tin[1].Body, g.tin[2].Body)
	}
}

func TestPhatLai_ToiDa100(t *testing.T) {
	g := &dlqGia{hang: nhieuTin(101, `{}`)}
	replayed, failed, err := dlqThu(g).PhatLai(context.Background())
	if err != nil || replayed != 100 || failed != 0 || len(g.hang) != 1 {
		t.Errorf("= %d, %d, %v, còn %d; muốn 100, 0, còn 1", replayed, failed, err, len(g.hang))
	}
}

// Broker không xác nhận bản phát lại: tin ở lại DLQ, không Ack.
func TestPhatLai_PhatHong_TinConTrongDLQ(t *testing.T) {
	lan := 0
	g := &dlqGia{hang: nhieuTin(2, `{}`), phat: func(mq.TinNhan) error {
		if lan++; lan <= 3 {
			return errors.New("broker nack")
		}
		return nil
	}}
	replayed, failed, err := dlqThu(g).PhatLai(context.Background())
	if err != nil || replayed != 2 || failed != 3 || len(g.hang) != 0 {
		t.Errorf("= %d, %d, %v, còn %d; muốn 2, 3", replayed, failed, err, len(g.hang))
	}
	if got := strings.Join(g.vet, " "); got != "get phat nack get phat nack get phat nack get phat ack get phat ack" {
		t.Errorf("vết = %s", got)
	}
}

// NB-188: tin không phải JSON về lại đầu hàng, lấy lại đủ 100 lần, tin sau
// không tới lượt.
func TestPhatLai_TinHongODau_ChanTinSau(t *testing.T) {
	for _, than := range []string{`khong phai json`, ``, "\ufeff{}"} {
		g := &dlqGia{hang: append([]amqp.Delivery{tinDLQ(than)}, nhieuTin(3, `{}`)...)}
		replayed, failed, err := dlqThu(g).PhatLai(context.Background())
		if err != nil || replayed != 0 || failed != 100 || len(g.hang) != 4 || len(g.tin) != 0 {
			t.Errorf("thân %q: %d, %d, %v, còn %d; muốn 0, 100, còn 4", than, replayed, failed, err, len(g.hang))
		}
	}
}

func TestDLQ_MatKetNoi_Loi500(t *testing.T) {
	for ten, d := range map[string]*dlq{
		"mở channel": {moKenh: func() (kenhDLQ, error) { return nil, mq.ErrMatKetNoi }, now: time.Now, log: slog.New(slog.DiscardHandler)},
		"lấy tin":    dlqThu(&dlqGia{loiGet: amqp.ErrClosed}),
	} {
		if _, _, err := d.PhatLai(context.Background()); maLoi(err) != 500 {
			t.Errorf("%s: phát lại = %v, muốn 500", ten, err)
		}
		if _, err := d.SoTin(context.Background()); maLoi(err) != 500 {
			t.Errorf("%s: đếm = %v, muốn 500", ten, err)
		}
	}
}

func TestHandlerDLQ_ThanVaStatus(t *testing.T) {
	h := &handlerAdmin{dlq: dlqThu(&dlqGia{hang: nhieuTin(2, `{}`)})}
	goi := func(f http.HandlerFunc) string {
		rec := httptest.NewRecorder()
		f(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		return http.StatusText(rec.Code) + " " + strings.TrimSpace(rec.Body.String())
	}
	if got := goi(h.soTinDLQ); !strings.HasPrefix(got, `OK {"success":true,"data":{"size":2}`) {
		t.Errorf("size: %s", got)
	}
	if got := goi(h.phatLaiDLQ); !strings.HasPrefix(got, `Created {"success":true,"data":{"replayed":2,"failed":0}`) {
		t.Errorf("replay: %s", got)
	}
}

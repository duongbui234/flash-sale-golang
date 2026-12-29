package notification

// cmd/api dựng hai worker không có Now (routerDeps.Now là nil ngoài test), nên hàm dựng phải
// tự lấy đồng hồ thật. Thiếu nó thì process sập ngay lượt đầu.

import (
	"context"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

func TestPhanPhat_KhongNow_GhiGioThat(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	c := Consumers(DepsPhanPhat{DB: b.pool, Phat: b.phat, FrontendURL: "https://shop.test"})[0]
	kq := inbox.XuLy(context.Background(), b.pool, c, inbox.TinNhanDen{Body: []byte(thanDon(don, "")), RoutingKey: "order.paid", MessageID: "ev", Headers: amqp.Table{"x-event-id": "ev"}},
		pg.HanTxTheoEnv("test"), b.log())
	if kq != inbox.Ack {
		t.Fatalf("%v\n%s", kq, b.nhat)
	}
	if co := b.dong(`SELECT abs(extract(epoch FROM now() AT TIME ZONE 'UTC' - created_at)) < 60 FROM platform.notifications`); len(co) != 1 || co[0] != "true" {
		t.Errorf("created_at không phải giờ thật: %q", co)
	}
}

func TestGuiThu_KhongNow_GuiThat(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	g, err := NewGuiThu(DepsThu{DB: b.pool, SMTP: m.smtp(), NhipHoi: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	b.thuCho(1)
	if n := mot(t, g); n != 1 || len(m.nhan()) != 1 {
		t.Errorf("lấy %d thư, gửi %d, muốn 1 và 1", n, len(m.nhan()))
	}
}

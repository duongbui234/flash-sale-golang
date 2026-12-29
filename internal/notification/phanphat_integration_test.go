package notification

// Mỗi ca đưa tin thật qua inbox.XuLy: khử trùng, transaction, COMMIT rồi mới phát.

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

const shopTest = "01900000-0000-7000-8000-0000000c0001"

func (b *bo) nguoiDung(uid uuid.UUID, email string) {
	b.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())`, uid, email)
}

// donMoi: hai người (1 mua, 2 chủ shop) và một đơn của họ.
func (b *bo) donMoi() uuid.UUID {
	b.nguoiDung(nguoi(1), "mua@fs.test")
	b.nguoiDung(nguoi(2), "shop@fs.test")
	b.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'Shop', now())`, shopTest, nguoi(2))
	return b.don(7, nguoi(1))
}

func (b *bo) don(i int, mua any) uuid.UUID {
	b.chay(`INSERT INTO trading.orders (id, order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, updated_at)
	 VALUES ($1, $2, $3, $4, 'Shop', 1, 1234567.5, '{}', now())`, ma(i), fmt.Sprintf("ORD-%d", i), mua, shopTest)
	return ma(i)
}

func (b *bo) depsPhat() DepsPhanPhat {
	return DepsPhanPhat{DB: b.pool, Phat: b.phat, FrontendURL: "https://shop.test", Now: b.now, Logger: b.log()}
}

// gui đưa một tin vào consumer của hàng đợi đơn hàng.
func (b *bo) gui(id, khoa, than string) inbox.KetQua {
	return inbox.XuLy(context.Background(), b.pool, Consumers(b.depsPhat())[0],
		inbox.TinNhanDen{Body: []byte(than), RoutingKey: khoa, MessageID: id, Headers: amqp.Table{"x-event-id": id}}, pg.HanTxTheoEnv("test"), b.log())
}

func (b *bo) thongBao() []string {
	return b.dong(`SELECT type::text, user_id, title, body, event_id, is_read FROM platform.notifications ORDER BY event_id, type`)
}

func (b *bo) thu() []string {
	return b.dong(`SELECT to_email, subject, status, attempts, next_attempt_at::text FROM platform.email_delivery_logs ORDER BY id`)
}

func thanDon(id uuid.UUID, them string) string {
	return `{"orderId":"` + id.String() + `"` + them + `}`
}

func TestConsumers_KhopNest(t *testing.T) {
	co := Consumers(DepsPhanPhat{})
	for i := range co {
		if co[i].HandlerTin == nil {
			t.Errorf("%s thiếu handler", co[i].Queue)
		}
		co[i].HandlerTin = nil
	}
	muon := []inbox.Consumer{
		{TenNest: "notification-dispatch", Queue: "notifications.dispatch.q", Exchange: "orders.events", Durable: true,
			QueueArgs: amqp.Table{"x-dead-letter-exchange": "orders.dlx"},
			RoutingKeys: []string{"order.placed", "order.paid", "order.shipped", "order.delivered", "order.cancelled", "payment.failed", "refund.requested",
				"refund.approved", "seller.application.approved", "seller.application.rejected", "flash_sale.checkout_ready", "flash_sale.reminder",
				"flash-sale.order.placed"}},
		{TenNest: "notification-dispatch", Queue: "notifications.dispatch.review.q", Exchange: "review.events", Durable: true,
			QueueArgs: amqp.Table{"x-dead-letter-exchange": "review.events.dlx"}, RoutingKeys: []string{"review.created", "review.replied", "review.flagged"}},
	}
	if !reflect.DeepEqual(co, muon) {
		t.Errorf("%+v\nmuốn %+v", co, muon)
	}
}

func TestPhanPhat_BayLoai(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	mua, shop := nguoi(1).String(), nguoi(2).String()
	for i, c := range []struct {
		khoa, them string
		tb, thu    []string
	}{
		{"order.placed", "", []string{"ORDER_PLACED|" + mua + "|Đơn hàng #ORD-7 đã đặt thành công|Cảm ơn bạn! Tổng tiền: 1.234.567,5 ₫.", "SELLER_NEW_ORDER|" + shop + "|Đơn hàng mới #ORD-7|Tổng giá trị: 1.234.567,5 ₫"},
			[]string{"[FlashSale] Đơn #ORD-7 đã đặt"}},
		{"flash-sale.order.placed", "", []string{"ORDER_PLACED|" + mua + "|Đơn hàng #ORD-7 đã đặt thành công|Cảm ơn bạn! Tổng tiền: 1.234.567,5 ₫.", "SELLER_NEW_ORDER|" + shop + "|Đơn hàng mới #ORD-7|Tổng giá trị: 1.234.567,5 ₫"},
			[]string{"[FlashSale] Đơn #ORD-7 đã đặt"}},
		{"order.paid", "", []string{"ORDER_PAID|" + mua + "|Đã thanh toán đơn #ORD-7|Tổng tiền: 1.234.567,5 ₫"}, []string{"[FlashSale] Đã thanh toán đơn #ORD-7"}},
		{"order.shipped", `,"metadata":{"trackingNumber":"VN1"}`, []string{"ORDER_SHIPPED|" + mua + "|Đơn #ORD-7 đang được giao|Mã vận đơn: VN1."}, []string{"[FlashSale] Đơn #ORD-7 đang được giao"}},
		{"order.delivered", "", []string{"ORDER_DELIVERED|" + mua + "|Đơn #ORD-7 đã giao|Cảm ơn bạn đã mua sắm! Nếu hài lòng, để lại đánh giá."}, nil},
		{"order.cancelled", `,"reason":"user-cancel","actorId":"` + mua + `"`, []string{"ORDER_CANCELLED|" + mua + "|Đơn #ORD-7 đã hủy|Lý do: Bạn đã huỷ đơn"}, []string{"[FlashSale] Đơn #ORD-7 đã hủy"}},
		{"refund.approved", `,"amount":"5000.0000","refundRequestId":"r1"`, []string{"REFUND_APPROVED|" + mua + "|Hoàn tiền đơn #ORD-7|Số tiền: 5.000 ₫ đã được hoàn."}, []string{"[FlashSale] Hoàn tiền đơn #ORD-7 thành công"}},
	} {
		b.chay(`TRUNCATE platform.notifications, platform.email_delivery_logs`)
		id := fmt.Sprintf("ev-%d", i)
		if kq := b.gui(id, c.khoa, thanDon(don, c.them)); kq != inbox.Ack {
			t.Fatalf("%s: %v\n%s", c.khoa, kq, b.nhat)
		}
		var muon, sk []string
		for _, x := range c.tb {
			muon = append(muon, x+"|"+id+"|false")
		}
		if co := b.thongBao(); !slices.Equal(co, muon) {
			t.Errorf("%s: %q\nmuốn %q", c.khoa, co, muon)
		}
		muon = nil
		for _, x := range c.thu {
			muon = append(muon, "mua@fs.test|"+x+"|QUEUED|0|2026-11-14 03:04:05.678")
		}
		if co := b.thu(); !slices.Equal(co, muon) {
			t.Errorf("%s: thư %q\nmuốn %q", c.khoa, co, muon)
		}
		// Sự kiện mang đúng dòng đã ghi, metadata theo thứ tự khoá của jsonb.
		for _, d := range b.dong(`SELECT id, type::text, title, body, user_id, metadata->>'link', metadata->>'orderId', metadata->>'refundId' FROM platform.notifications ORDER BY type`) {
			x := strings.Split(d, "|")
			meta := "link:" + x[5] + ",orderId:" + x[6]
			if x[7] != "<nil>" {
				meta = "link:" + x[5] + ",refundId:" + x[7]
			}
			sk = append(sk, "user:"+x[4]+" notification:new {id:"+x[0]+",type:"+x[1]+",title:"+x[2]+",body:"+x[3]+",metadata:{"+meta+"},createdAt:2026-11-14T03:04:05.678Z}",
				"user:"+x[4]+" notification:unread-count {count:1}")
		}
		if co := b.phat.lay(); !slices.Equal(co, sk) {
			t.Errorf("%s: sự kiện\n%q\nmuốn\n%q", c.khoa, co, sk)
		}
	}
	if n := b.dong(`SELECT count(*) FROM platform.processed_events WHERE consumer = 'notification-dispatch'`); n[0] != "7" {
		t.Errorf("processed_events %s, muốn 7", n)
	}
	html := b.dong(`SELECT html FROM platform.email_delivery_logs`)
	if len(html) != 1 || !strings.Contains(html[0], `href="https://shop.test/orders/`+don.String()+`"`) {
		t.Errorf("html của thư: %q", html)
	}
}

// Tám tổ hợp kênh: trong app tắt mà socket bật thì vẫn phát tin tạm, không có số chưa đọc.
func TestPhanPhat_TuyChon(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	for i := range 8 {
		app, soc, thu := i&1 == 0, i&2 == 0, i&4 == 0
		b.chay(`TRUNCATE platform.notifications, platform.email_delivery_logs, platform.notification_preferences`)
		b.chay(`INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at) VALUES
		 ($1, 'ORDER_PAID', 'IN_APP', $2, now()), ($1, 'ORDER_PAID', 'SOCKET', $3, now()), ($1, 'ORDER_PAID', 'EMAIL', $4, now())`, nguoi(1), app, soc, thu)
		id := fmt.Sprintf("tc-%d", i)
		if kq := b.gui(id, "order.paid", thanDon(don, "")); kq != inbox.Ack {
			t.Fatalf("%d: %v", i, kq)
		}
		if co := len(b.thongBao()) == 1; co != app {
			t.Errorf("trong app bật=%v mà có dòng=%v", app, co)
		}
		if co := b.dong(`SELECT notification_id IS NOT NULL FROM platform.email_delivery_logs`); (len(co) == 1) != thu || thu && co[0] != fmt.Sprint(app) {
			t.Errorf("app=%v email=%v: dòng thư %q", app, thu, co)
		}
		sk := b.phat.lay()
		switch {
		case !soc && len(sk) != 0:
			t.Errorf("socket tắt mà phát %q", sk)
		case soc && app && len(sk) != 2:
			t.Errorf("app và socket bật: %q", sk)
		case soc && !app && !slices.Equal(sk, []string{"user:" + nguoi(1).String() + " notification:new {id:ephemeral-" + id + "-" + nguoi(1).String() +
			",type:ORDER_PAID,title:Đã thanh toán đơn #ORD-7,body:Tổng tiền: 1.234.567,5 ₫,metadata:{orderId:" + don.String() + ",link:/orders/" + don.String() +
			"},createdAt:2026-11-14T03:04:05.678Z}"}):
			t.Errorf("tin tạm: %q", sk)
		}
	}
}

// Không tìm ra đơn hay người mua thì Ack kèm cảnh báo; email giả, trống hay quá dài thì chỉ
// không có thư.
func TestPhanPhat_KhongCoNguoiNhan(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	khongNguoi := b.don(8, nil)
	for i, c := range []struct{ khoa, than string }{
		{"order.paid", thanDon(ma(99), "")},
		{"order.paid", `{"orderId":"khong-phai-uuid"}`},
		{"order.paid", `{}`},
		{"order.paid", `[]`},
		{"order.paid", `"x"`},
		{"order.paid", `{"orderId":5}`},
		{"order.paid", thanDon(khongNguoi, "")},
	} {
		truoc := len(b.nhat.String())
		if kq := b.gui(fmt.Sprintf("k-%d", i), c.khoa, c.than); kq != inbox.Ack {
			t.Errorf("%s %s: %v", c.khoa, c.than, kq)
		}
		if moi := b.nhat.String()[truoc:]; !strings.Contains(moi, "level=WARN") {
			t.Errorf("%s %s: không có cảnh báo: %q", c.khoa, c.than, moi)
		}
	}
	if co := append(append(b.thongBao(), b.thu()...), b.phat.lay()...); len(co) != 0 {
		t.Errorf("không ai nhận mà vẫn có %q", co)
	}
	// Đơn của người đã xoá tài khoản vẫn báo chủ shop khi đặt.
	if kq := b.gui("k-shop", "order.placed", thanDon(khongNguoi, "")); kq != inbox.Ack || len(b.thongBao()) != 1 {
		t.Errorf("chủ shop: %v %q", kq, b.thongBao())
	}
	b.phat.lay()
	for i, email := range []string{"deleted-0123456789abcdef@anonymized.local", "", "  ", strings.Repeat("a", 313) + "@fs.test"} {
		b.chay(`UPDATE iam.users SET email = $2 WHERE id = $1`, nguoi(1), email)
		if kq := b.gui(fmt.Sprintf("e-%d", i), "order.paid", thanDon(don, "")); kq != inbox.Ack {
			t.Errorf("email %.30q: %v\n%s", email, kq, b.nhat)
		}
	}
	if co := b.thu(); len(co) != 0 || len(b.phat.lay()) != 8 {
		t.Errorf("thư tới địa chỉ không dùng được: %q", co)
	}
	if s := b.nhat.String(); strings.Contains(s, "anonymized.local") || strings.Contains(s, "fs.test") {
		t.Errorf("log có địa chỉ email:\n%s", s)
	}
}

func TestPhanPhat_GuiLai_MotLan(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	for range 5 {
		if kq := b.gui("lap", "order.placed", thanDon(don, "")); kq != inbox.Ack {
			t.Fatal(kq)
		}
	}
	if len(b.thongBao()) != 2 || len(b.thu()) != 1 || len(b.phat.lay()) != 4 {
		t.Errorf("gửi lại 5 lần: %d thông báo, %d thư", len(b.thongBao()), len(b.thu()))
	}
	// Dòng do Nest ghi trước rồi chết giữa chừng (Nest ghi ngoài transaction của inbox): Go
	// nhận lại tin thì dùng dòng cũ, không gửi thư lần hai.
	b.chay(`DELETE FROM platform.processed_events`)
	b.chay(`UPDATE platform.notifications SET title = 'của Nest' WHERE type = 'ORDER_PLACED'`)
	if kq := b.gui("lap", "order.placed", thanDon(don, "")); kq != inbox.Ack || len(b.thongBao()) != 2 || len(b.thu()) != 1 {
		t.Errorf("dòng có sẵn: %v, %q, %q", kq, b.thongBao(), b.thu())
	}
	if sk := b.phat.lay(); len(sk) != 4 || !strings.Contains(sk[0], "title:của Nest") {
		t.Errorf("phải phát dòng đang có: %q", sk)
	}
}

// Hỏng ở bất kỳ câu SQL nào hay ngay ở COMMIT: không để lại gì, và khi tin được giao lại thì
// ra đủ, đúng một lần.
func TestPhanPhat_ChetOTungBuoc_DungMotLan(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	b.chay(`CREATE FUNCTION public.no() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'hong'; END $$`)
	gan := func(bang string) (string, string) {
		return `CREATE TRIGGER no BEFORE INSERT ON ` + bang + ` FOR EACH ROW EXECUTE FUNCTION public.no()`, `DROP TRIGGER no ON ` + bang
	}
	ca := map[string][2]string{
		"đọc đơn":      {`ALTER TABLE trading.orders RENAME TO orders_x`, `ALTER TABLE trading.orders_x RENAME TO orders`},
		"đọc tuỳ chọn": {`ALTER TABLE platform.notification_preferences RENAME TO np_x`, `ALTER TABLE platform.np_x RENAME TO notification_preferences`},
		"COMMIT": {`CREATE CONSTRAINT TRIGGER no AFTER INSERT ON platform.email_delivery_logs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.no()`,
			`DROP TRIGGER no ON platform.email_delivery_logs`},
	}
	for ten, bang := range map[string]string{"khử trùng": "platform.processed_events", "thông báo": "platform.notifications", "thư": "platform.email_delivery_logs"} {
		h, s := gan(bang)
		ca[ten] = [2]string{h, s}
	}
	for ten, c := range ca {
		b.chay(`TRUNCATE platform.notifications, platform.email_delivery_logs, platform.processed_events`)
		b.chay(c[0])
		if kq := b.gui("chet", "order.placed", thanDon(don, "")); kq != inbox.Nack {
			t.Errorf("%s: %v, muốn Nack", ten, kq)
		}
		if sk := b.phat.lay(); len(sk) != 0 {
			t.Errorf("%s: chưa COMMIT mà đã phát %q", ten, sk)
		}
		b.chay(c[1])
		if n := b.dong(`SELECT (SELECT count(*) FROM platform.notifications), (SELECT count(*) FROM platform.email_delivery_logs), (SELECT count(*) FROM platform.processed_events)`); n[0] != "0|0|0" {
			t.Errorf("%s: còn lại %s", ten, n)
		}
		for range 2 {
			if kq := b.gui("chet", "order.placed", thanDon(don, "")); kq != inbox.Ack {
				t.Errorf("%s, giao lại: %v", ten, kq)
			}
		}
		if len(b.thongBao()) != 2 || len(b.thu()) != 1 || len(b.phat.lay()) != 4 {
			t.Errorf("%s, giao lại: %q, %q", ten, b.thongBao(), b.thu())
		}
	}
}

// 20 tin của một người, mỗi tin giao ba lần cùng lúc: đủ 20 dòng, không deadlock, số chưa đọc
// cuối cùng đúng.
func TestPhanPhat_SongSong_MotNguoi(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Go(func() {
			if kq := b.gui(fmt.Sprintf("ss-%d", i%20), "order.placed", thanDon(don, "")); kq != inbox.Ack {
				t.Errorf("tin %d: %v", i, kq)
			}
		})
	}
	wg.Wait()
	if len(b.thongBao()) != 40 || len(b.thu()) != 20 {
		t.Errorf("%d thông báo, %d thư; muốn 40, 20", len(b.thongBao()), len(b.thu()))
	}
	sk := b.phat.lay()
	if len(sk) != 80 || !slices.Contains(sk, "user:"+nguoi(1).String()+" notification:unread-count {count:20}") {
		t.Errorf("%d sự kiện, không thấy số chưa đọc 20", len(sk))
	}
}

func TestPhanPhat_RedisHong_VanAck(t *testing.T) {
	b := moBo(t)
	don := b.donMoi()
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	d := b.depsPhat()
	d.Phat = realtime.NewBoPhat(rdb, "thu-6l2", nil, b.log())
	kq := inbox.XuLy(context.Background(), b.pool, Consumers(d)[0], inbox.TinNhanDen{Body: []byte(thanDon(don, "")), RoutingKey: "order.paid", MessageID: "r1"},
		pg.HanTxTheoEnv("test"), b.log())
	if kq != inbox.Ack || len(b.thongBao()) != 1 || len(b.thu()) != 1 {
		t.Errorf("Redis hỏng: %v, %q", kq, b.thongBao())
	}
}

// Mười loại còn lại: chỉ review.replied tới được người nhận; khoá lạ, khoá rỗng thì bỏ.
func TestPhanPhat_NgoaiNhomDon(t *testing.T) {
	b := moBo(t)
	uid := nguoi(5).String()
	for i, khoa := range []string{"payment.failed", "refund.requested", "seller.application.approved", "seller.application.rejected", "flash_sale.checkout_ready",
		"flash_sale.reminder", "review.created", "review.flagged", "khoa.la", ""} {
		if kq := b.gui(fmt.Sprintf("n-%d", i), khoa, `{"orderId":"x"}`); kq != inbox.Ack {
			t.Errorf("%q: %v", khoa, kq)
		}
	}
	if co := b.thongBao(); len(co) != 0 {
		t.Errorf("không loại nào có người nhận mà ra %q", co)
	}
	if kq := b.gui("rr", "review.replied", `{"reviewId":"r9","productId":"p9","userId":"`+uid+`"}`); kq != inbox.Ack {
		t.Fatal(kq)
	}
	if co := b.thongBao(); !slices.Equal(co, []string{"REVIEW_REPLIED_BUYER|" + uid + "|Shop đã phản hồi đánh giá của bạn|Shop đã trả lời đánh giá của bạn.|rr|false"}) {
		t.Errorf("review.replied: %q", co)
	}
	// Thân null làm resolver người nhận của Nest ném ⇒ DLQ, trừ review.flagged không đọc thân.
	for khoa, want := range map[string]inbox.KetQua{"review.replied": inbox.Nack, "order.paid": inbox.Nack, "payment.failed": inbox.Nack, "review.flagged": inbox.Ack, "khoa.la": inbox.Ack} {
		if kq := b.gui("null-"+khoa, khoa, `null`); kq != want {
			t.Errorf("%s thân null: %v, muốn %v", khoa, kq, want)
		}
	}
	if kq := b.gui("rr-hong", "review.replied", `{"userId":"khong-phai-uuid"}`); kq != inbox.Nack {
		t.Errorf("userId rác: %v, muốn Nack", kq)
	}
}

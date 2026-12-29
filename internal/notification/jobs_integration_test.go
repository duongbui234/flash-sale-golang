package notification

// Vòng gửi thư trên Postgres thật và máy chủ SMTP giả; mailpit thật ở cuối file.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

func (b *bo) guiThu(s SMTP, han time.Duration) *GuiThu {
	b.t.Helper()
	g, err := NewGuiThu(DepsThu{DB: b.pool, SMTP: s, Now: b.now, Logger: b.log(), Han: han, NhipHoi: 10 * time.Millisecond})
	if err != nil {
		b.t.Fatal(err)
	}
	return g
}

// thuCho ghi một dòng email chờ gửi từ lúc b.luc.
func (b *bo) thuCho(i int) {
	b.chay(`INSERT INTO platform.email_delivery_logs (id, to_email, subject, status, html, next_attempt_at, updated_at) VALUES ($1, $2, $3, 'QUEUED', '<p>nội dung</p>', $4, $4)`,
		ma(i), fmt.Sprintf("mua%d@fs.test", i), fmt.Sprintf("Thư %d", i), lucGhi(b.now))
}

func choHet(t *testing.T, g *GuiThu) {
	t.Helper()
	if err := g.drain.AwaitDrain(context.Background(), worker.NotificationEmail, 10*time.Second); err != nil {
		t.Fatal(err)
	}
}

// mot chạy một lượt và chờ mọi thư của lượt đó xong.
func mot(t *testing.T, g *GuiThu) int {
	t.Helper()
	n, err := g.motLuot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	choHet(t, g)
	return n
}

func (b *bo) dongThu() []string {
	return b.dong(`SELECT status, attempts, html IS NOT NULL, next_attempt_at::text, provider_id, error_message FROM platform.email_delivery_logs ORDER BY id`)
}

func TestGuiThu_Xong_XoaNoiDung(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	g := b.guiThu(m.smtp(), 0)
	b.thuCho(1)
	if n := mot(t, g); n != 1 {
		t.Fatalf("lấy %d thư, muốn 1", n)
	}
	if co, muon := b.dongThu(), "SENT|1|false|<nil>|<"+ma(1).String()+"@fs.test>|<nil>"; len(co) != 1 || co[0] != muon {
		t.Errorf("dòng %q\nmuốn %q", co, muon)
	}
	if ds := m.nhan(); len(ds) != 1 || ds[0].toi != "TO:<mua1@fs.test>" {
		t.Errorf("thư: %+v", ds)
	}
	if mot(t, g) != 0 || len(m.nhan()) != 1 {
		t.Error("gửi lại thư đã xong")
	}
}

func TestGuiThu_LichThuLai(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	m.traLoi(func(l string, _ int) string {
		if l == "THAN" {
			return "451 bận"
		}
		return ""
	})
	g := b.guiThu(m.smtp(), 0)
	b.thuCho(1)
	b.luc = b.luc.Add(-time.Millisecond)
	if mot(t, g) != 0 {
		t.Fatal("gửi thư chưa tới giờ")
	}
	b.luc = b.luc.Add(time.Millisecond)
	for lan, cho := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second} {
		if mot(t, g) != 1 {
			t.Fatalf("lần %d: không lấy thư", lan+1)
		}
		if co, muon := b.dongThu()[0], fmt.Sprintf("QUEUED|%d|true|%s|<nil>|451 bận", lan+1, b.luc.Add(cho).Format("2006-01-02 15:04:05.999")); co != muon {
			t.Fatalf("lần %d: %q\nmuốn %q", lan+1, co, muon)
		}
		b.luc = b.luc.Add(cho - time.Millisecond)
		if mot(t, g) != 0 {
			t.Fatalf("lần %d: thử lại sớm", lan+1)
		}
		b.luc = b.luc.Add(time.Millisecond)
	}
	mot(t, g)
	if co := b.dongThu()[0]; co != "FAILED|5|true|<nil>|<nil>|451 bận" {
		t.Errorf("sau lần 5: %q", co)
	}
	b.luc = b.luc.Add(24 * time.Hour)
	if mot(t, g) != 0 || m.so("THAN") != 5 {
		t.Errorf("gửi %d lần, muốn 5", m.so("THAN"))
	}
	// Gửi lại tay như runbook.
	m.traLoi(nil)
	b.chay(`UPDATE platform.email_delivery_logs SET status = 'QUEUED', attempts = 0, next_attempt_at = $1 WHERE status = 'FAILED'`, b.luc)
	if mot(t, g) != 1 || len(m.nhan()) != 1 || !strings.HasPrefix(b.dongThu()[0], "SENT|1|false|<nil>") {
		t.Errorf("gửi lại tay: %q", b.dongThu())
	}
}

// Process chết khi đang gửi: dòng được giữ chỗ 2 phút, rồi có người khác làm tiếp với cùng
// Message-ID; lần chết vẫn tính là một lần thử.
func TestGuiThu_ChetGiuaChung(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	b.thuCho(1)
	for lan := 1; lan <= 5; lan++ {
		if ds, err := b.guiThu(m.smtp(), 0).nhan(context.Background(), 8); err != nil || len(ds) != 1 { // nhận rồi "chết"
			t.Fatalf("lần %d: %d thư, %v", lan, len(ds), err)
		}
		if co, muon := b.dongThu()[0], fmt.Sprintf("QUEUED|%d|true|%s|<nil>|<nil>", lan, b.luc.Add(2*time.Minute).Format("2006-01-02 15:04:05.999")); co != muon {
			t.Fatalf("lần %d: %q\nmuốn %q", lan, co, muon)
		}
		b.luc = b.luc.Add(2*time.Minute - time.Millisecond)
		if mot(t, b.guiThu(m.smtp(), 0)) != 0 {
			t.Fatal("lấy thư đang được giữ")
		}
		b.luc = b.luc.Add(time.Millisecond)
	}
	if mot(t, b.guiThu(m.smtp(), 0)) != 0 || len(m.nhan()) != 0 {
		t.Error("đã đủ 5 lần mà vẫn gửi")
	}
	if co := b.dongThu()[0]; !strings.HasPrefix(co, "FAILED|5|true|<nil>|<nil>|") {
		t.Errorf("hết giờ giữ chỗ lần 5: %q", co)
	}
}

// Người giữ chỗ trước về muộn: gửi được thì vẫn là SENT; hỏng thì không đè lịch của người
// đang gửi.
func TestGuiThu_VeMuon(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	g, ctx := b.guiThu(m.smtp(), 0), context.Background()
	b.thuCho(1)
	cu, _ := g.nhan(ctx, 8)
	b.luc = b.luc.Add(2 * time.Minute)
	if moi, _ := g.nhan(ctx, 8); len(cu) != 1 || len(moi) != 1 {
		t.Fatal("không nhận được")
	}
	truoc := b.dongThu()[0]
	g.ghiHong(ctx, cu[0], fmt.Errorf("muộn"))
	if co := b.dongThu()[0]; co != truoc {
		t.Errorf("lượt cũ đè: %q", co)
	}
	g.ghiXong(ctx, cu[0], "<x@y>")
	if co := b.dongThu()[0]; co != "SENT|2|false|<nil>|<x@y>|<nil>" {
		t.Errorf("lượt cũ gửi được: %q", co)
	}
}

func TestGuiThu_KhongDungDongNest(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	b.chay(`INSERT INTO platform.email_delivery_logs (to_email, subject, status, attempts, updated_at) VALUES ('a@fs.test', 'Nest', 'QUEUED', 0, now()), ('b@fs.test', 'Nest', 'FAILED', 5, now()), ('c@fs.test', 'Nest', 'SENT', 1, now())`)
	truoc := b.dong(`SELECT e::text FROM platform.email_delivery_logs e ORDER BY id`)
	if mot(t, b.guiThu(m.smtp(), 0)) != 0 || !slices.Equal(truoc, b.dong(`SELECT e::text FROM platform.email_delivery_logs e ORDER BY id`)) {
		t.Error("đụng vào dòng của Nest")
	}
}

func TestThu_MayChuIm_HetHan(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	m.traLoi(func(l string, n int) string {
		if l == "EHLO" && n == 1 {
			return "im"
		}
		return ""
	})
	g := b.guiThu(m.smtp(), 700*time.Millisecond)
	b.thuCho(1)
	b.thuCho(2)
	dau := time.Now()
	if n, err := g.motLuot(context.Background()); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	for !slices.ContainsFunc(b.dongThu(), func(s string) bool { return strings.HasPrefix(s, "SENT") }) {
		if time.Since(dau) > 600*time.Millisecond {
			t.Fatal("một máy chủ im làm trễ thư khác")
		}
		time.Sleep(5 * time.Millisecond)
	}
	choHet(t, g)
	if t1 := time.Since(dau); t1 < 700*time.Millisecond || t1 > 3*time.Second {
		t.Errorf("hết hạn sau %v", t1)
	}
	if ds := b.dongThu(); !slices.ContainsFunc(ds, func(s string) bool { return strings.HasPrefix(s, "QUEUED|1|true|") }) {
		t.Errorf("thư hết hạn phải được hẹn lại: %q", ds)
	}
}

func TestThu_LogKhongCoDiaChi(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	m.traLoi(func(l string, _ int) string {
		if l == "RCPT" {
			return "550 <mua1@fs.test> khong co \xff\x00 nguoi nay"
		}
		return ""
	})
	g := b.guiThu(m.smtp(), 0)
	b.thuCho(1)
	b.chay(`INSERT INTO platform.email_delivery_logs (id, to_email, subject, status, html, next_attempt_at, updated_at) VALUES ($1, 'rac cua ai do', 'Tiêu đề', 'QUEUED', 'x', $2, $2)`, ma(2), lucGhi(b.now))
	for range 5 {
		mot(t, g)
		b.luc = b.luc.Add(time.Minute)
	}
	if ds := b.dongThu(); len(ds) != 2 || !strings.HasPrefix(ds[0], "FAILED|5|true|<nil>|<nil>|550 <mua1@fs.test> khong co") || !strings.HasPrefix(ds[1], "FAILED|5|") {
		t.Errorf("dòng: %q", ds)
	}
	s := b.nhat.String()
	for _, x := range []string{"fs.test", "Thư 1", "Tiêu đề", "rac cua", "nguoi nay", "nội dung"} {
		if strings.Contains(s, x) {
			t.Errorf("log có %q:\n%s", x, s)
		}
	}
	if !strings.Contains(s, ma(1).String()) || !strings.Contains(s, "smtp 550") {
		t.Errorf("log thiếu id dòng hay mã lỗi:\n%s", s)
	}
}

func TestGuiThu_HaiWorker_ToiDa8(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	di := make(chan struct{})
	m.traLoi(func(l string, _ int) string {
		if l == "MAIL" {
			<-di
			time.Sleep(5 * time.Millisecond)
		}
		return ""
	})
	for i := range 60 {
		b.thuCho(i)
	}
	g := b.guiThu(m.smtp(), 0)
	if n, err := g.motLuot(context.Background()); n != 8 || err != nil {
		t.Fatalf("lượt đầu lấy %d thư, muốn 8 (%v)", n, err)
	}
	if n, err := g.motLuot(context.Background()); n != 0 || err != nil {
		t.Fatalf("đang gửi đủ 8 mà lấy thêm %d (%v)", n, err)
	}
	close(di)
	choHet(t, g)
	if m.nhieuLn > 8 {
		t.Errorf("%d kết nối cùng lúc", m.nhieuLn)
	}
	ws := []worker.Worker{b.guiThu(m.smtp(), 0).Worker(lifecycle.NewDrainTracker()), b.guiThu(m.smtp(), 0).Worker(lifecycle.NewDrainTracker())}
	for _, w := range ws {
		if err := w.Chay(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for han := time.Now().Add(15 * time.Second); len(m.nhan()) < 60 && time.Now().Before(han); {
		time.Sleep(10 * time.Millisecond)
	}
	for _, w := range ws {
		if err := w.Cho(context.Background()); err != nil {
			t.Error(err)
		}
	}
	toi := map[string]int{}
	for _, x := range m.nhan() {
		toi[x.toi]++
	}
	if len(toi) != 60 || len(m.nhan()) != 60 {
		t.Errorf("%d thư tới %d người, muốn 60 và 60", len(m.nhan()), len(toi))
	}
	if n := b.dong(`SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'SENT' AND attempts = 1`); n[0] != "60" {
		t.Errorf("SENT %s", n[0])
	}
}

func TestGuiThu_TatMay_ChoThuDangGui(t *testing.T) {
	b, m := moBo(t), moMayThu(t, "127.0.0.1")
	toi, di := make(chan struct{}), make(chan struct{})
	m.traLoi(func(l string, n int) string {
		if l == "MAIL" {
			close(toi)
			<-di
		}
		return ""
	})
	w := b.guiThu(m.smtp(), 0).Worker(lifecycle.NewDrainTracker())
	b.thuCho(1)
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-toi
	if err := w.Dung(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.thuCho(2)
	go func() { time.Sleep(100 * time.Millisecond); close(di) }()
	if err := w.Cho(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ds := b.dongThu(); !strings.HasPrefix(ds[0], "SENT") || !strings.HasPrefix(ds[1], "QUEUED|0") {
		t.Errorf("sau khi tắt: %q", ds)
	}
}

func TestNewGuiThu_ThieuHost(t *testing.T) {
	if _, err := NewGuiThu(DepsThu{SMTP: SMTP{Port: 25, From: "a@b.test"}}); err == nil || !strings.Contains(err.Error(), "SMTP_HOST") {
		t.Errorf("%v", err)
	}
}

// Năm loại thư qua mailpit thật: từ tin RabbitMQ tới hộp thư, đọc lại bằng API.
//
//	docker run -d --rm --name sp6t2-mailpit -p 127.0.0.1:25112:1025 -p 127.0.0.1:25113:8025 axllent/mailpit
//	MAILPIT_SMTP=127.0.0.1:25112 MAILPIT_API=http://127.0.0.1:25113 go test ./internal/notification -run Mailpit
func TestGuiThu_Mailpit(t *testing.T) {
	smtp, api := os.Getenv("MAILPIT_SMTP"), os.Getenv("MAILPIT_API")
	if smtp == "" || api == "" {
		t.Skip("cần MAILPIT_SMTP và MAILPIT_API")
	}
	goi := func(method, duong string, ra any) {
		t.Helper()
		q, _ := http.NewRequestWithContext(t.Context(), method, api+duong, nil)
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		x, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", method, duong, r.StatusCode, x)
		}
		if ra != nil {
			if err := json.Unmarshal(x, ra); err != nil {
				t.Fatal(err)
			}
		}
	}
	goi(http.MethodDelete, "/api/v1/messages", nil)
	b := moBo(t)
	don := b.donMoi()
	host, cong, _ := strings.Cut(smtp, ":")
	port, _ := strconv.Atoi(cong)
	link := `<a href="https://shop.test/orders/` + don.String() + `"`
	muon := map[string][]string{ // tiêu đề → chữ phải có
		"[FlashSale] Đơn #ORD-7 đã đặt":               {"1.234.567,5 ₫", link},
		"[FlashSale] Đã thanh toán đơn #ORD-7":        {"1.234.567,5 ₫", link},
		"[FlashSale] Đơn #ORD-7 đang được giao":       {"VN&lt;1&gt;", link},
		"[FlashSale] Đơn #ORD-7 đã hủy":               {"Bạn đã huỷ đơn", link},
		"[FlashSale] Hoàn tiền đơn #ORD-7 thành công": {"5.000 ₫", link},
	}
	for i, x := range [][2]string{{"flash-sale.order.placed", ""}, {"order.paid", ""}, {"order.shipped", `,"metadata":{"trackingNumber":"VN<1>"}`},
		{"order.cancelled", `,"reason":"user-cancel","actorId":"` + nguoi(1).String() + `"`}, {"refund.approved", `,"amount":"5000"`}} {
		if kq := b.gui(fmt.Sprintf("mp-%d", i), x[0], thanDon(don, x[1])); kq != inbox.Ack {
			t.Fatal(x[0], kq)
		}
	}
	if n := mot(t, b.guiThu(SMTP{Host: host, Port: port, From: "no-reply@fs.test"}, 0)); n != 5 {
		t.Fatalf("gửi %d thư, muốn 5: %q", n, b.dongThu())
	}
	var ds struct {
		Messages []struct{ ID, MessageID, Subject string }
	}
	goi(http.MethodGet, "/api/v1/messages", &ds)
	if len(ds.Messages) != 5 {
		t.Fatalf("mailpit có %d thư", len(ds.Messages))
	}
	for _, x := range ds.Messages {
		var th struct {
			From struct{ Address string }
			To   []struct{ Address string }
			HTML string
		}
		goi(http.MethodGet, "/api/v1/message/"+x.ID, &th)
		chu, co := muon[x.Subject]
		if !co || th.From.Address != "no-reply@fs.test" || len(th.To) != 1 || th.To[0].Address != "mua@fs.test" {
			t.Errorf("thư %q từ %+v tới %+v", x.Subject, th.From, th.To)
		}
		for _, c := range append(chu, x.Subject) {
			if !strings.Contains(th.HTML, c) {
				t.Errorf("%q thiếu %q:\n%s", x.Subject, c, th.HTML)
			}
		}
		if n := b.dong(`SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'SENT' AND provider_id = $1 AND subject = $2`, "<"+x.MessageID+">", x.Subject); n[0] != "1" {
			t.Errorf("%q: Message-ID %q không khớp dòng nào", x.Subject, x.MessageID)
		}
	}
}

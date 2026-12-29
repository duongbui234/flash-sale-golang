package notification

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestDungThu(t *testing.T) {
	tu, _ := mail.ParseAddress("Chợ <no-reply@fs.test>")
	html := "<p>Đơn hàng</p>\n.\n" + strings.Repeat("Đ", 3000)
	luc := time.Date(2026, 11, 14, 3, 4, 5, 0, time.UTC)
	b, err := dungThu(tu, "mua@fs.test", "[FlashSale] Đơn #ORD-7 đã đặt, "+strings.Repeat("ủ", 200), html, ma(7), luc)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range strings.Split(string(b), "\r\n") {
		if len(d) > 90 || strings.ContainsFunc(d, func(r rune) bool { return r > 126 || r == '\n' }) {
			t.Fatalf("dòng dài %d hay có byte lạ: %.90q", len(d), d)
		}
	}
	m, err := mail.ReadMessage(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	giai := func(k string) string {
		s, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get(k))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for k, muon := range map[string]string{"From": "Chợ <no-reply@fs.test>", "To": "<mua@fs.test>", "Subject": "[FlashSale] Đơn #ORD-7 đã đặt, " + strings.Repeat("ủ", 200),
		"Date": "Sat, 14 Nov 2026 03:04:05 +0000", "Message-Id": "<" + ma(7).String() + "@fs.test>", "Mime-Version": "1.0", "Content-Type": "text/html; charset=utf-8"} {
		if co := giai(k); strings.ReplaceAll(co, `"`, "") != muon {
			t.Errorf("%s: %q, muốn %q", k, co, muon)
		}
	}
	than, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil || strings.ReplaceAll(string(than), "\r\n", "\n") != html {
		t.Errorf("thân đọc lại khác: %v, %d byte", err, len(than))
	}
}

func TestDungThu_KhongChenHeader(t *testing.T) {
	tu, _ := mail.ParseAddress("no-reply@fs.test")
	b, err := dungThu(tu, "mua@fs.test", "a\r\nBcc: la@fs.test\r\n\r\nthân", "x", ma(1), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(string(b)))
	if err != nil || m.Header.Get("Bcc") != "" || len(m.Header) != 8 {
		t.Errorf("header bị chen: %v, %v", m.Header, err)
	}
	for _, to := range []string{"a@b.test\r\nBcc: la@fs.test", "a@b.test, c@d.test", "a@b.test\r\n", "không phải địa chỉ", ""} {
		if _, err := dungThu(tu, to, "x", "x", ma(1), time.Now()); err == nil {
			t.Errorf("nhận địa chỉ %q", to)
		}
	}
}

func guiThu(m *mayThu, s SMTP) error {
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	k, err := newMayGui(s)
	if err != nil {
		return err
	}
	if m.tls != nil {
		k.tls = m.khach
	}
	return k.gui(ctx, "mua@fs.test", []byte("Subject: x\r\n\r\nthân\r\n"))
}

// Mật khẩu chỉ đi qua TLS (hay tới chính máy này); máy chủ mời STARTTLS thì luôn nâng lên.
func TestThu_DangNhap(t *testing.T) {
	m := moMayThu(t, "127.0.0.2") // không phải localhost theo net/smtp
	m.mu.Lock()
	m.quangBa = "AUTH PLAIN"
	m.mu.Unlock()
	s := m.smtp()
	s.User, s.Pass = "u", "bi-mat"
	if err := guiThu(m, s); err == nil || len(m.nhan()) != 0 || m.so("AUTH") != 0 {
		t.Errorf("đăng nhập khi không có TLS: %v, lệnh %q", err, m.lenh)
	}
	may, khach := chungChi(t)
	m.mu.Lock()
	m.tls, m.khach = may, khach
	m.mu.Unlock()
	if err := guiThu(m, s); err != nil {
		t.Fatal(err)
	}
	if ds := m.nhan(); len(ds) != 1 || ds[0].dangNhap != "PLAIN "+base64.StdEncoding.EncodeToString([]byte("\x00u\x00bi-mat")) ||
		!strings.HasPrefix(ds[0].tu, "FROM:<no-reply@fs.test>") || ds[0].toi != "TO:<mua@fs.test>" {
		t.Errorf("thư nhận được: %+v", ds)
	}
	if err := guiThu(m, m.smtp()); err != nil || len(m.nhan()) != 2 || m.nhan()[1].dangNhap != "" || m.so("STARTTLS") != 2 {
		t.Errorf("không có SMTP_USER: %v, %+v", err, m.nhan())
	}
	// Chứng chỉ lạ: không gửi.
	m.khach = nil
	if err := guiThu(m, s); err == nil || len(m.nhan()) != 2 {
		t.Errorf("chứng chỉ không tin được mà vẫn gửi: %v", err)
	}
}

func TestThu_LoiCuaMayChu(t *testing.T) {
	for _, lenh := range []string{"CHAO", "EHLO", "MAIL", "RCPT", "DATA", "THAN"} {
		m := moMayThu(t, "127.0.0.1")
		m.traLoi(func(l string, _ int) string {
			if l == lenh || lenh == "EHLO" && l == "HELO" {
				return "451 thử lại sau"
			}
			return ""
		})
		if err := guiThu(m, m.smtp()); err == nil || loaiLoiThu(err) != "smtp 451" || len(m.nhan()) != 0 {
			t.Errorf("%s hỏng: %v (%s)", lenh, err, loaiLoiThu(err))
		}
	}
	// Đã nhận thân thư là xong: QUIT hỏng không làm gửi lại.
	m := moMayThu(t, "127.0.0.1")
	m.traLoi(func(l string, _ int) string {
		if l == "QUIT" {
			return "500 không"
		}
		return ""
	})
	if err := guiThu(m, m.smtp()); err != nil || len(m.nhan()) != 1 {
		t.Errorf("QUIT hỏng: %v", err)
	}
	if err := guiThu(m, SMTP{Host: "127.0.0.1", Port: 9, From: "a@b.test"}); err == nil || loaiLoiThu(err) != "không nối được" {
		t.Errorf("không ai nghe: %v (%s)", err, loaiLoiThu(err))
	}
	var het net.Error
	if !errors.As(error(&net.OpError{Err: context.DeadlineExceeded}), &het) || loaiLoiThu(het) != "hết hạn" {
		t.Errorf("hết hạn: %s", loaiLoiThu(het))
	}
}

func TestNewMayGui_CauHinhHong(t *testing.T) {
	for _, s := range []SMTP{{Port: 25, From: "a@b.test"}, {Host: "h", Port: 0, From: "a@b.test"}, {Host: "h", Port: 70000, From: "a@b.test"},
		{Host: "h", Port: 25}, {Host: "h", Port: 25, From: "rác"}} {
		if _, err := newMayGui(s); err == nil {
			t.Errorf("nhận cấu hình %+v", s)
		}
	}
}

package notification

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SMTP là máy chủ gửi thư, cùng tên biến env với Nest (SMTP_*, MAIL_FROM).
type SMTP struct {
	Host             string
	Port             int
	User, Pass, From string // User rỗng ⇒ không đăng nhập
}

type mayGui struct {
	SMTP
	tu  *mail.Address
	tls *tls.Config // nil ⇒ chứng chỉ của hệ thống
}

func newMayGui(s SMTP) (*mayGui, error) {
	if s.Host == "" {
		return nil, errors.New("thiếu SMTP_HOST")
	}
	if s.Port < 1 || s.Port > 65535 {
		return nil, fmt.Errorf("SMTP_PORT %d không hợp lệ", s.Port)
	}
	tu, err := mail.ParseAddress(s.From)
	if err != nil {
		return nil, fmt.Errorf("MAIL_FROM: %w", err)
	}
	return &mayGui{SMTP: s, tu: tu}, nil
}

// maThu là Message-ID của một dòng: gửi lại thì vẫn thế, để hộp thư nhận ra bản lặp.
func maThu(tu *mail.Address, id uuid.UUID) string {
	return "<" + id.String() + tu.Address[strings.LastIndexByte(tu.Address, '@'):] + ">"
}

// dungThu dựng một thư HTML, mọi dòng dưới 90 byte (SMTP cho tối đa 998). Lỗi khi to không phải đúng một địa chỉ.
func dungThu(tu *mail.Address, to, tieuDe, html string, id uuid.UUID, luc time.Time) ([]byte, error) {
	toi, err := docDiaChi(to)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	for _, h := range [][2]string{{"From", tu.String()}, {"To", (&mail.Address{Address: toi}).String()},
		{"Subject", strings.ReplaceAll(mime.BEncoding.Encode("utf-8", tieuDe), "?= =?", "?=\r\n =?")}, {"Date", luc.UTC().Format(time.RFC1123Z)}, {"Message-ID", maThu(tu, id)},
		{"MIME-Version", "1.0"}, {"Content-Type", "text/html; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"}} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(html)); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil { // xả dòng cuối vào b
		return nil, err
	}
	return b.Bytes(), nil
}

var errDiaChi = errors.New("địa chỉ người nhận không hợp lệ")

func docDiaChi(s string) (string, error) {
	a, err := mail.ParseAddress(s)
	if err != nil || strings.ContainsAny(s, "\r\n") {
		return "", errDiaChi
	}
	return a.Address, nil
}

// gui gửi một thư trong hạn của ctx. Máy chủ mời STARTTLS thì luôn dùng; net/smtp không
// đưa mật khẩu qua đường chưa mã hoá, trừ khi máy chủ là localhost.
func (m *mayGui) gui(ctx context.Context, to string, thu []byte) error {
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(m.Host, strconv.Itoa(m.Port)))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if han, co := ctx.Deadline(); co {
		if err := conn.SetDeadline(han); err != nil {
			return err
		}
	}
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		return err
	}
	if err := c.Hello(tenMay()); err != nil {
		return err
	}
	if co, _ := c.Extension("STARTTLS"); co {
		cfg := &tls.Config{ServerName: m.Host}
		if m.tls != nil {
			cfg = m.tls.Clone()
		}
		if err := c.StartTLS(cfg); err != nil {
			return err
		}
	}
	if m.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Pass, m.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.tu.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(thu); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // máy chủ đã nhận thư: lỗi ở đây không được làm gửi lại
	return nil
}

// tenMay là tên xưng ở EHLO: tên đầy đủ, không có thì địa chỉ, như nodemailer.
func tenMay() string {
	if ten, err := os.Hostname(); err == nil && strings.Contains(ten, ".") {
		return ten
	}
	return "[127.0.0.1]"
}

// loaiLoiThu là phần của lỗi ghi được vào log: câu trả lời của máy chủ hay trích địa chỉ
// người nhận.
func loaiLoiThu(err error) string {
	var tp *textproto.Error
	var mang net.Error
	var op *net.OpError
	switch {
	case errors.As(err, &tp):
		return "smtp " + strconv.Itoa(tp.Code)
	case errors.As(err, &mang) && mang.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "hết hạn"
	case errors.As(err, &op) && op.Op == "dial":
		return "không nối được"
	case errors.Is(err, errDiaChi):
		return "địa chỉ hỏng"
	}
	return fmt.Sprintf("khác (%T)", err)
}

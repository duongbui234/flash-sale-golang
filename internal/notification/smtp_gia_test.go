package notification

// Máy chủ SMTP giả trong process: đủ EHLO, STARTTLS, AUTH PLAIN, MAIL, RCPT, DATA, QUIT.

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"
)

type thuNhan struct{ tu, toi, than, dangNhap string }

type mayThu struct {
	host    string
	port    int
	tls     *tls.Config
	khach   *tls.Config
	quangBa string // phần mở rộng thêm vào EHLO, vd "AUTH PLAIN"
	// tl (đặt bằng traLoi) thay câu trả lời của lệnh thứ n (đếm từ 1, theo tên lệnh; thân thư là "THAN");
	// "" ⇒ mặc định, "im" ⇒ không trả lời nữa.
	tl func(lenh string, n int) string

	mu            sync.Mutex
	thu           []thuNhan
	lenh          []string
	dem           map[string]int
	dang, nhieuLn int
}

func moMayThu(t *testing.T, host string) *mayThu {
	t.Helper()
	ln, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	m := &mayThu{host: host, port: ln.Addr().(*net.TCPAddr).Port, dem: map[string]int{}}
	var wg sync.WaitGroup
	xong := make(chan struct{})
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() { m.phucVu(c, xong) })
		}
	})
	t.Cleanup(func() { close(xong); _ = ln.Close(); wg.Wait() })
	return m
}

func (m *mayThu) smtp() SMTP { return SMTP{Host: m.host, Port: m.port, From: "no-reply@fs.test"} }

func (m *mayThu) traLoi(f func(lenh string, n int) string) { m.mu.Lock(); m.tl = f; m.mu.Unlock() }

func (m *mayThu) so(lenh string) int { m.mu.Lock(); defer m.mu.Unlock(); return m.dem[lenh] }

func (m *mayThu) nhan() []thuNhan {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]thuNhan(nil), m.thu...)
}

func (m *mayThu) phucVu(c net.Conn, xong chan struct{}) {
	defer func() { _ = c.Close() }()
	m.mu.Lock()
	m.dang++
	m.nhieuLn = max(m.nhieuLn, m.dang)
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.dang--; m.mu.Unlock() }()
	r := textproto.NewReader(bufio.NewReader(c))
	im := false
	noi := func(lenh, macDinh string) {
		m.mu.Lock()
		m.dem[lenh]++
		n := m.dem[lenh]
		m.lenh = append(m.lenh, lenh)
		tl := m.tl
		m.mu.Unlock()
		if tl != nil {
			if s := tl(lenh, n); s != "" {
				macDinh = s
			}
		}
		if macDinh == "im" {
			im = true
			<-xong
			return
		}
		_, _ = io.WriteString(c, macDinh+"\r\n")
	}
	noi("CHAO", "220 gia ESMTP")
	var th thuNhan
	for !im {
		dong, err := r.ReadLine()
		if err != nil {
			return
		}
		lenh, doi, _ := strings.Cut(dong, " ")
		switch lenh = strings.ToUpper(lenh); lenh {
		case "EHLO", "HELO":
			s := "250-gia\r\n"
			m.mu.Lock()
			if _, da := c.(*tls.Conn); m.tls != nil && !da {
				s += "250-STARTTLS\r\n"
			}
			if m.quangBa != "" {
				s += "250-" + m.quangBa + "\r\n"
			}
			m.mu.Unlock()
			noi(lenh, s+"250 8BITMIME")
		case "STARTTLS":
			noi(lenh, "220 ok")
			c = tls.Server(c, m.tls)
			r = textproto.NewReader(bufio.NewReader(c))
		case "AUTH":
			th.dangNhap = doi
			if _, da := c.(*tls.Conn); !da {
				th.dangNhap = "KHÔNG TLS " + doi
			}
			noi(lenh, "235 ok")
		case "MAIL":
			th.tu = doi
			noi(lenh, "250 ok")
		case "RCPT":
			th.toi = doi
			noi(lenh, "250 ok")
		case "DATA":
			noi(lenh, "354 gửi đi")
			b, err := r.ReadDotBytes()
			if err != nil {
				return
			}
			th.than = string(b)
			m.mu.Lock()
			if m.tl == nil || m.tl("THAN", 0) == "" {
				m.thu = append(m.thu, th)
			}
			m.mu.Unlock()
			noi("THAN", "250 đã nhận")
		case "QUIT":
			noi(lenh, "221 chào")
			return
		default:
			noi(lenh, "500 lệnh lạ")
		}
	}
}

// chungChi: chứng chỉ của httptest (cho example.com) ở hai phía.
func chungChi(t *testing.T) (may, khach *tls.Config) {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	s.StartTLS()
	defer s.Close()
	goc := x509.NewCertPool()
	goc.AddCert(s.Certificate())
	return &tls.Config{Certificates: s.TLS.Certificates}, &tls.Config{RootCAs: goc, ServerName: "example.com"}
}

package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	msThu   = 1794625445678
	uuidThu = "0b000001-0000-4000-8000-000000000000"
)

// dongTao là một dòng của testdata/taocong.jsonl (scripts/probe/p-taocong.mjs).
type dongTao struct {
	ID, Cong string
	CauHinh  map[string]*string
	Vao      struct {
		PaymentID, SoTien, TienTe, MoTa, IP, Locale string
		TraVe                                       json.RawMessage
		HetHan, TaoLuc                              int64
		MaGD                                        string
		TyLe                                        float64
		So                                          []float64
	}
	TraLoi json.RawMessage
	Ra     *struct {
		URL  string
		MaGD *string
	}
	Loi *struct {
		Status int
		Msg    string
	}
	Than string
	IPN  json.RawMessage
}

func docCorpusTao(t *testing.T) []dongTao {
	t.Helper()
	f, err := os.Open("testdata/taocong.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ds []dongTao
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var d dongTao
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.ID != "" {
			ds = append(ds, d)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// momoGia là endpoint tạo của MoMo: trả tra với status st, giữ request cuối.
type momoGia struct {
	srv   *httptest.Server
	st    int
	tra   []byte
	than  []byte
	loai  string
	cat   bool // đóng kết nối, không trả lời
	tre   time.Duration
	soLan int
}

func moMoMoGia(t *testing.T) *momoGia {
	t.Helper()
	g := &momoGia{st: 200}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.soLan++
		g.than, _ = io.ReadAll(r.Body)
		g.loai = r.Method + " " + r.Header.Get("Content-Type")
		if g.cat {
			panic(http.ErrAbortHandler)
		}
		select {
		case <-time.After(g.tre):
		case <-r.Context().Done():
		}
		w.WriteHeader(g.st)
		_, _ = w.Write(g.tra)
	}))
	g.srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	t.Cleanup(g.srv.Close)
	return g
}

func uuidCoDinh() string { return uuidThu }

func vnpayThu() VNPay {
	return VNPay{MaMay: con("THU4B3"), BiMat: bmVNPay, URL: "https://vnpay.thu/pay", Locale: "vn"}
}

func momoThu(endpoint string, cfg breaker.Config) MoMo {
	return MoMo{MaDoiTac: con("MOMOTHU"), KhoaTruyCap: con(khoaMoMo), BiMat: con(bmMoMo), Endpoint: &endpoint,
		IPNURL: con("https://api.thu/ipn?a=1&b=2"), RedirectURL: con("https://fe.thu/tra về"),
		UUID: uuidCoDinh, HTTP: &http.Client{Timeout: HanHTTPMoMo, Transport: &http.Transport{}}, CB: breaker.New(cfg, slog.New(slog.DiscardHandler), nil)}
}

func (d dongTao) yeuCau(t *testing.T) YeuCauTao {
	t.Helper()
	y := YeuCauTao{PaymentID: d.Vao.PaymentID, SoTien: decimal.RequireFromString(d.Vao.SoTien), TienTe: d.Vao.TienTe, MoTa: d.Vao.MoTa,
		IP: d.Vao.IP, Locale: d.Vao.Locale, HetHan: time.UnixMilli(d.Vao.HetHan), TaoLuc: time.UnixMilli(d.Vao.TaoLuc)}
	v, err := jsbody.Parse(d.Vao.TraVe)
	if err != nil {
		t.Fatal(err)
	}
	y.TraVe = v
	return y
}

// Provider THẬT của Nest: URL, mã giao dịch, thân gửi MoMo từng byte, và lỗi
// (502 kèm thông điệp, hay lỗi cấu hình).
func TestTao_KhopCorpusNode(t *testing.T) {
	g, dem := moMoMoGia(t), map[string]int{}
	for _, d := range docCorpusTao(t) {
		if d.Cong == "TU-DONG" {
			continue
		}
		dem[d.Cong]++
		var c CongTao
		switch d.Cong {
		case "VNPAY":
			v := vnpayThu()
			for k, gt := range d.CauHinh {
				s := ""
				if gt != nil {
					s = *gt
				}
				switch k {
				case "VNPAY_TMN_CODE":
					v.MaMay = gt
				case "VNPAY_HASH_SECRET":
					v.BiMat = BiMat(s)
				case "VNPAY_LOCALE":
					v.Locale = s
				case "VNPAY_IPN_URL":
					v.IPNURL = s
				}
			}
			c = v
		case "MOMO":
			m := momoThu(g.srv.URL, CauHinhBreaker("momo-charge", 0, 0))
			for k, gt := range d.CauHinh {
				*map[string]**string{"MOMO_PARTNER_CODE": &m.MaDoiTac, "MOMO_ACCESS_KEY": &m.KhoaTruyCap, "MOMO_SECRET_KEY": &m.BiMat,
					"MOMO_ENDPOINT": &m.Endpoint, "MOMO_IPN_URL": &m.IPNURL, "MOMO_REDIRECT_URL": &m.RedirectURL}[k] = gt
			}
			g.tra, g.than = d.TraLoi, nil
			c = m
		case "MOCK":
			c = Mock{BiMat: bmMock, FrontendURL: "http://localhost:3000", UUID: uuidCoDinh}
		}
		k, err := c.Tao(context.Background(), d.yeuCau(t))
		if (err != nil) != (d.Loi != nil) {
			t.Errorf("%s: lỗi = %v, Nest %+v", d.ID, err, d.Loi)
			continue
		}
		if d.Loi != nil {
			st, msg := httpx.StatusFor(err)
			if st != d.Loi.Status || d.Loi.Status != 500 && msg != d.Loi.Msg {
				t.Errorf("%s: lỗi %d %q, Nest %+v", d.ID, st, msg, d.Loi)
			}
			continue
		}
		if k.URL != d.Ra.URL || (k.MaGD == nil) != (d.Ra.MaGD == nil) || k.MaGD != nil && *k.MaGD != *d.Ra.MaGD {
			t.Errorf("%s:\n Go   %+v\n Nest %+v", d.ID, k, d.Ra)
		}
		if d.Cong == "MOMO" && (string(g.than) != d.Than || g.loai != "POST application/json") {
			t.Errorf("%s: %s thân gửi MoMo\n Go   %s\n Nest %s", d.ID, g.loai, g.than, d.Than)
		}
	}
	if dem["VNPAY"] < 40 || dem["MOMO"] < 49 || dem["MOCK"] < 20 {
		t.Errorf("corpus thiếu ca: %v", dem)
	}
}

// MockConfirmJobProcessor THẬT của Nest: tỷ lệ hỏng, mã lỗi và chữ ký.
func TestIPNTuDong_KhopCorpusNode(t *testing.T) {
	n := 0
	for _, d := range docCorpusTao(t) {
		if d.Cong != "TU-DONG" {
			continue
		}
		n++
		so := d.Vao.So
		ngauNhien := func() float64 { r := so[0]; so = so[1:]; return r }
		than, err := Mock{BiMat: bmMock}.IPNTuDong(d.Vao.PaymentID, d.Vao.MaGD, d.Vao.SoTien, d.Vao.TyLe, ngauNhien, time.UnixMilli(msThu))
		if err != nil || !bytes.Equal(than.JSON(), d.IPN) {
			t.Errorf("%s: %v\n Go   %s\n Nest %s", d.ID, err, than.JSON(), d.IPN)
		}
	}
	if n < 13 {
		t.Errorf("chỉ %d ca", n)
	}
}

// Lỗi mạng của MoMo thành 502 với câu chữ axios và opossum mà Nest để lộ.
func TestMoMo_LoiMang(t *testing.T) {
	y := dongTao{}
	y.Vao.SoTien, y.Vao.TraVe = "1", json.RawMessage(`""`)
	// Cổng 9 không ai nghe. Mở rồi đóng một cổng ngẫu nhiên thì máy chủ giả kế tiếp có thể
	// được cấp lại đúng cổng đó.
	const dong = "127.0.0.1:9"
	for _, c := range []struct {
		ten, url, muon string
		sua            func(*momoGia)
	}{
		{"HTTP 500", "", "Request failed with status code 500", func(g *momoGia) { g.st = 500 }},
		{"HTTP 404", "", "Request failed with status code 404", func(g *momoGia) { g.st = 404 }},
		{"đứt kết nối", "", "socket hang up", func(g *momoGia) { g.cat = true }},
		{"quá hạn breaker", "", "Timed out after 200ms", func(g *momoGia) { g.tre = 5 * time.Second }},
		{"cổng đóng", "http://" + dong, "connect ECONNREFUSED " + dong, nil},
	} {
		g := moMoMoGia(t)
		if c.sua != nil {
			c.sua(g)
			c.url = g.srv.URL
		}
		_, err := momoThu(c.url, CauHinhBreaker("momo-charge", 200, 50)).Tao(context.Background(), y.yeuCau(t))
		if st, msg := httpx.StatusFor(err); st != http.StatusBadGateway || msg != "MoMo createPayment failed: "+c.muon {
			t.Errorf("%s: %d %q, muốn 502 %q (%v)", c.ten, st, msg, c.muon, err)
		}
	}
}

// Các lỗi không dựng bằng máy chủ cục bộ: test không tra DNS thật.
func TestLoiMang(t *testing.T) {
	quay := func(err error) error {
		return &url.Error{Op: "Post", URL: "http://noi-bo/x", Err: &net.OpError{Op: "dial", Err: err}}
	}
	for _, c := range []struct {
		err  error
		muon string
	}{
		{quay(&net.DNSError{Err: "no such host", Name: "momo.thu", IsNotFound: true}), "getaddrinfo ENOTFOUND momo.thu"},
		{quay(syscall.ECONNRESET), "socket hang up"},
		{quay(os.ErrDeadlineExceeded), "timeout of 10000ms exceeded"},
		{quay(errors.New("tls hỏng")), "Network Error"},
	} {
		if co := loiMang(c.err, HanHTTPMoMo); co != c.muon {
			t.Errorf("%v: %q, muốn %q", c.err, co, c.muon)
		}
	}
}

// Breaker hết giờ thì request đang gửi bị huỷ, không chạy ngầm tiếp như Nest
// (ID-046).
func TestMoMo_HetGio_HuyRequest(t *testing.T) {
	huy := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
		close(huy)
	}))
	defer srv.Close()
	y := dongTao{}
	y.Vao.SoTien, y.Vao.TraVe = "1", json.RawMessage(`""`)
	if _, err := momoThu(srv.URL, CauHinhBreaker("momo-charge", 100, 50)).Tao(context.Background(), y.yeuCau(t)); !errors.Is(err, breaker.ErrTimeout) {
		t.Fatalf("lỗi %v, muốn hết giờ breaker", err)
	}
	select {
	case <-huy:
	case <-time.After(5 * time.Second): // dưới HanHTTPMoMo: không phải hạn của http.Client
		t.Error("breaker hết giờ mà request vẫn chạy")
	}
}

// Năm lỗi liền thì breaker mở: lượt sau không gọi MoMo nữa.
func TestMoMo_BreakerMo(t *testing.T) {
	g := moMoMoGia(t)
	g.st = 503
	y := dongTao{}
	y.Vao.SoTien, y.Vao.TraVe = "1", json.RawMessage(`""`)
	m := momoThu(g.srv.URL, CauHinhBreaker("momo-charge", 0, 0))
	for range 5 {
		if _, err := m.Tao(context.Background(), y.yeuCau(t)); err == nil || errors.Is(err, breaker.ErrOpen) {
			t.Fatalf("lượt đầu: %v", err)
		}
	}
	_, err := m.Tao(context.Background(), y.yeuCau(t))
	if _, msg := httpx.StatusFor(err); msg != "MoMo createPayment failed: Breaker is open" || g.soLan != 5 {
		t.Errorf("lượt 6: %q, MoMo nhận %d request", msg, g.soLan)
	}
}

func TestCauHinhBreaker(t *testing.T) {
	muon := breaker.Config{Ten: "momo-charge", Timeout: 5 * time.Second, NguongLoiPhanTram: 50, NguongLuot: 5, CuaSo: 10 * time.Second, SoBucket: 10, ThoiGianMo: 30 * time.Second}
	if co := CauHinhBreaker("momo-charge", 0, 0); co != muon {
		t.Errorf("mặc định %+v, muốn %+v", co, muon)
	}
	muon.Timeout, muon.NguongLoiPhanTram = 1500*time.Millisecond, 80
	if co := CauHinhBreaker("momo-charge", 1500, 80); co != muon {
		t.Errorf("%+v, muốn %+v", co, muon)
	}
}

func TestTao_KhongLotBiMat(t *testing.T) {
	g := moMoMoGia(t)
	g.tra = []byte(`{"resultCode":4001}`)
	y := dongTao{}
	y.Vao.SoTien, y.Vao.TraVe = "1", json.RawMessage(`""`)
	m := momoThu(g.srv.URL, CauHinhBreaker("momo-charge", 0, 0))
	_, err := m.Tao(context.Background(), y.yeuCau(t))
	for _, s := range []string{err.Error(), fmt.Sprintf("%+v %#v", m, m), fmt.Sprintf("%+v", vnpayThu())} {
		for _, bm := range []string{bmVNPay, bmMoMo, khoaMoMo} {
			if strings.Contains(s, bm) {
				t.Errorf("in ra bí mật: %s", s)
			}
		}
	}
}

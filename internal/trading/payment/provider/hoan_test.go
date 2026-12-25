package provider

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// dongHoan là một dòng của testdata/hoan.jsonl (scripts/probe/p-hoan.mjs).
type dongHoan struct {
	ID, Cong string
	CauHinh  map[string]*string
	Vao      struct {
		PaymentID, MaGD, SoTien, IP, NguoiGoi string
		HoanDu                                bool
		TaoGoc                                int64
		LyDo                                  json.RawMessage
	}
	Tra, Loi *string
	Ra       struct {
		Outcome                     KetCuc
		ProviderRefundID, ErrorCode *string
		ErrorMessage, RawResponse   json.RawMessage
	}
	Gui *struct{ URL, Than string }
}

func docCorpusHoan(t *testing.T) []dongHoan {
	t.Helper()
	f, err := os.Open("testdata/hoan.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ds []dongHoan
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var d dongHoan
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

func (d dongHoan) yeuCau(t *testing.T) YeuCauHoan {
	t.Helper()
	lyDo, err := jsbody.Parse(d.Vao.LyDo)
	if err != nil {
		t.Fatal(err)
	}
	return YeuCauHoan{PaymentID: d.Vao.PaymentID, MaGD: d.Vao.MaGD, IP: d.Vao.IP, NguoiGoi: d.Vao.NguoiGoi,
		SoTien: decimal.RequireFromString(d.Vao.SoTien), HoanDu: d.Vao.HoanDu, TaoGoc: time.UnixMilli(d.Vao.TaoGoc), LyDo: lyDo}
}

// chuyenHuong đưa http://<cổng>.thu/… tới máy chủ giả, giữ URL gốc để so.
type chuyenHuong struct {
	srv *httptest.Server
	url string
}

func (c *chuyenHuong) RoundTrip(r *http.Request) (*http.Response, error) {
	c.url = r.URL.String()
	u, _ := url.Parse(c.srv.URL)
	r.URL.Host = u.Host
	return c.srv.Client().Transport.RoundTrip(r)
}

func breakerThu(ten string, ms float64) *breaker.Breaker {
	return breaker.New(CauHinhBreaker(ten, ms, 50), slog.New(slog.DiscardHandler), nil)
}

func chuHay(s *string) string {
	if s == nil {
		return "<vắng>"
	}
	return *s
}

// Provider THẬT của Nest: thân gửi từng byte, kết cục, mã, câu lỗi, rawResponse.
func TestHoan_KhopCorpusNode(t *testing.T) {
	g, dem := moMoMoGia(t), map[string]int{}
	for _, d := range docCorpusHoan(t) {
		dem[d.Cong]++
		ch := &chuyenHuong{srv: g.srv}
		client := &http.Client{Transport: ch}
		var (
			c   CongHoan
			cb  *breaker.Breaker
			nay = func() time.Time { return time.UnixMilli(msThu).UTC() }
			doi = func(p **string, k string) {
				if gt, co := d.CauHinh[k]; co {
					*p = gt
				}
			}
		)
		switch d.Cong {
		case "VNPAY":
			v, bm := vnpayThu(), con(bmVNPay)
			v.APIURL, v.HanAPI, v.HTTP, v.UUID, v.Now = con("http://vnpay.thu/hoan"), 30*time.Second, client, uuidCoDinh, nay
			doi(&v.MaMay, "VNPAY_TMN_CODE")
			doi(&bm, "VNPAY_HASH_SECRET")
			doi(&v.APIURL, "VNPAY_API_URL")
			if v.BiMat, v.VangBiMat = "", bm == nil; bm != nil {
				v.BiMat = BiMat(*bm)
			}
			cb = breakerThu("vnpay-charge", 0)
			v.CB = cb
			c = v
		case "MOMO":
			m := momoThu("", CauHinhBreaker("momo-charge", 0, 0))
			m.RefundEndpoint, m.HTTP = con("http://momo.thu/hoan"), client
			doi(&m.MaDoiTac, "MOMO_PARTNER_CODE")
			doi(&m.KhoaTruyCap, "MOMO_ACCESS_KEY")
			doi(&m.BiMat, "MOMO_SECRET_KEY")
			doi(&m.RefundEndpoint, "MOMO_REFUND_ENDPOINT")
			cb, c = m.CB, m
		case "MOCK":
			c = Mock{BiMat: bmMock, UUID: uuidCoDinh, Now: nay}
		}
		g.st, g.tra, g.than = 200, nil, nil
		if d.Tra != nil {
			g.tra = []byte(*d.Tra)
		}
		if d.Loi != nil {
			if g.st = 500; *d.Loi == "mo" {
				for range 5 {
					_ = cb.Do(context.Background(), func(context.Context) error { return errors.New("x") })
				}
			}
		}
		k := c.Hoan(context.Background(), d.yeuCau(t))
		ra := d.Ra
		loi := string(k.Loi.JSON())
		if k.Loi.Kieu() == jsbody.KieuUndefined {
			loi = ""
		}
		if k.KetCuc != ra.Outcome || chuHay(k.MaHoan) != chuHay(ra.ProviderRefundID) || chuHay(k.MaLoi) != chuHay(ra.ErrorCode) ||
			loi != string(ra.ErrorMessage) || string(k.Tho) != string(ra.RawResponse) {
			t.Errorf("%s:\n Go   %s %s %s %s %s\n Nest %s %s %s %s %s", d.ID, k.KetCuc, chuHay(k.MaHoan), chuHay(k.MaLoi), loi, k.Tho,
				ra.Outcome, chuHay(ra.ProviderRefundID), chuHay(ra.ErrorCode), ra.ErrorMessage, ra.RawResponse)
		}
		muonURL, muonThan := "", ""
		if d.Gui != nil {
			muonURL, muonThan = d.Gui.URL, d.Gui.Than
		}
		if ch.url != muonURL || string(g.than) != muonThan {
			t.Errorf("%s: gửi cổng\n Go   %s %s\n Nest %s %s", d.ID, ch.url, g.than, muonURL, muonThan)
		}
	}
	if dem["VNPAY"] < 76 || dem["MOMO"] < 99 || dem["MOCK"] < 25 {
		t.Errorf("corpus thiếu ca: %v", dem)
	}
}

// Lỗi mạng là "không rõ", kể cả khi có thể chưa gửi: không nhả tiền đang giữ.
func TestHoan_LoiMang(t *testing.T) {
	g := moMoMoGia(t)
	g.cat = true
	y := YeuCauHoan{MaGD: "1", SoTien: decimal.NewFromInt(1), LyDo: jsbody.Chuoi("x")}
	v := vnpayThu()
	v.APIURL, v.HanAPI, v.HTTP, v.CB = &g.srv.URL, 5*time.Second, g.srv.Client(), breakerThu("vnpay-charge", 0)
	m := momoThu("", CauHinhBreaker("momo-charge", 0, 0))
	m.RefundEndpoint = &g.srv.URL
	for _, c := range []struct {
		cong CongHoan
		ma   string
	}{{v, "NETWORK_ERROR"}, {m, "HTTP_ERROR"}} {
		if k := c.cong.Hoan(context.Background(), y); k.KetCuc != HoanKhongRo || chuHay(k.MaLoi) != c.ma || string(k.Tho) != `{"error":"socket hang up"}` {
			t.Errorf("%s: %s %s %s", c.ma, k.KetCuc, chuHay(k.MaLoi), k.Tho)
		}
	}
	cham := moMoMoGia(t)
	cham.tre = time.Second
	v.APIURL, v.HanAPI = &cham.srv.URL, 50*time.Millisecond
	if k := v.Hoan(context.Background(), y); k.KetCuc != HoanKhongRo || string(k.Tho) != `{"error":"timeout of 50ms exceeded"}` {
		t.Errorf("hết hạn HTTP: %s %s", k.KetCuc, k.Tho)
	}
	if v.HanHoan() != 50*time.Millisecond || m.HanHoan() != 15*time.Second || (Mock{}).HanHoan() != 0 {
		t.Errorf("hạn: %v %v %v", v.HanHoan(), m.HanHoan(), Mock{}.HanHoan())
	}
}

// Thân đọc như axios: bỏ BOM; byte không phải UTF-8 thành U+FFFD, để câu trả lời lạ
// vẫn ghi được vào jsonb.
func TestHoan_ThanLa(t *testing.T) {
	g := moMoMoGia(t)
	y := YeuCauHoan{MaGD: "1", SoTien: decimal.NewFromInt(1), LyDo: jsbody.Chuoi("x")}
	v := vnpayThu()
	v.APIURL, v.HanAPI, v.CB = &g.srv.URL, 5*time.Second, breakerThu("vnpay-charge", 0)
	for _, c := range []struct {
		tra  string
		muon KetCuc
		tho  string
	}{
		{"\uFEFF" + `{"vnp_ResponseCode":"00"}`, HoanXong, `{"vnp_ResponseCode":"00"}`},
		{"b\xe3o tr\xec", HoanKhongRo, "{\"body\":\"b\uFFFDo tr\uFFFD\"}"},
	} {
		g.tra = []byte(c.tra)
		if k := v.Hoan(context.Background(), y); k.KetCuc != c.muon || string(k.Tho) != c.tho {
			t.Errorf("%q: %s %s", c.tra, k.KetCuc, k.Tho)
		}
	}
}

// Client mặc định không bao giờ nói HTTP/2, dù cổng có: xem khachCong. Cổng nhận trọn
// thân rồi cắt kết nối thì chỉ thấy đúng một request, kể cả trên kết nối dùng lại.
func TestKhachCong_KhongTuGuiLai(t *testing.T) {
	var soLan, proto atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		proto.Store(int32(r.ProtoMajor))
		if soLan.Add(1) > 1 {
			panic(http.ErrAbortHandler)
		}
	}))
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.StartTLS()
	defer srv.Close()
	c := moiKhachCong()
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	for i := range 2 {
		_, err := goiCong(context.Background(), c, &srv.URL, "X", []byte(`{}`), 5*time.Second)
		if (err != nil) != (i == 1) {
			t.Errorf("lượt %d: %v", i+1, err)
		}
	}
	if soLan.Load() != 2 || proto.Load() != 1 {
		t.Errorf("cổng nhận %d request cho hai lượt gọi, HTTP/%d", soLan.Load(), proto.Load())
	}
}

// Breaker hết giờ, hay client ngắt giữa chừng, thì request hoàn vẫn chạy nốt: cắt
// ngang là không biết cổng đã nhận chưa. Khác POST /payments (ID-046).
func TestHoan_BreakerHetGio_RequestVanChay(t *testing.T) {
	den, tha, xong := make(chan struct{}, 1), make(chan struct{}), make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		den <- struct{}{}
		select {
		case <-tha:
			xong <- true
		case <-r.Context().Done():
			xong <- false
		}
	}))
	defer srv.Close()
	v := vnpayThu()
	v.APIURL, v.HanAPI, v.HTTP, v.CB = &srv.URL, 5*time.Second, &http.Client{Transport: &http.Transport{}}, breakerThu("vnpay-charge", 100)
	ctx, huy := context.WithCancel(context.Background())
	k := v.Hoan(ctx, YeuCauHoan{MaGD: "1", SoTien: decimal.NewFromInt(1), LyDo: jsbody.Chuoi("x")})
	huy()
	if k.KetCuc != HoanKhongRo || chuHay(k.MaLoi) != "NETWORK_ERROR" || string(k.Tho) != `{"error":"Timed out after 100ms"}` {
		t.Errorf("%s %s %s", k.KetCuc, chuHay(k.MaLoi), k.Tho)
	}
	<-den
	time.Sleep(100 * time.Millisecond) // đủ để việc huỷ, nếu có, tới máy chủ
	close(tha)
	if !<-xong {
		t.Error("request hoàn bị cắt khi breaker hết giờ")
	}
}

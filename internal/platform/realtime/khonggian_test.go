package realtime

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	voFS = `40/flash-sale,{"sid":"S"}`
	voTB = `40/notifications,{"sid":"S"}`
	cd1  = "01900000-0000-7000-8000-000000060001"
)

// vao nối rồi vào các namespace bằng cùng một token.
func (m *mayThu) vao(t testing.TB, token string, ds ...string) *khach {
	t.Helper()
	uid, _, _ := strings.Cut(token, ":")
	truoc := map[string]int{} // người khác của cùng user có thể đã ở trong phòng
	for _, ns := range ds {
		truoc[ns] = demPhong(m.nsp[ns], "user:"+uid)
	}
	k := m.noi(t, nil)
	k.nhan(khungMoChuan)
	for _, ns := range ds {
		k.gui(`40` + ns + `,{"token":"` + token + `"}`)
		k.nhan(`40` + ns + `,{"sid":"S"}`)
	}
	for _, ns := range ds {
		choToi(t, "vào phòng "+ns, func() bool { return demPhong(m.nsp[ns], "user:"+uid) > truoc[ns] })
	}
	return k
}

// Token lấy từ đâu, hỏng thì đóng cái gì.
func TestVao_Token(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	for _, tc := range []struct {
		ten, goi, quyen string
		dat             bool
	}{
		{"auth.token", `40/flash-sale,{"token":"u1:s1"}`, "", true},
		{"auth.token thắng header", `40/flash-sale,{"token":"u1:s1"}`, "Bearer rác", true},
		{"header Bearer", `40/flash-sale,`, "Bearer u1:s1", true},
		{"header bearer thường, nhiều dấu cách", `40/flash-sale,{}`, "bearer   u1:s1", true},
		{"header không Bearer", `40/flash-sale,{}`, "u1:s1", true},
		{"token null thì lấy header", `40/flash-sale,{"token":null}`, "Bearer u1:s1", true},
		{"token rỗng không rơi xuống header", `40/flash-sale,{"token":""}`, "Bearer u1:s1", false},
		{"token là số", `40/flash-sale,{"token":7}`, "Bearer u1:s1", false},
		{"token là object", `40/flash-sale,{"token":{"a":1}}`, "", false},
		{"không có gì", `40/flash-sale,`, "", false},
		{"token hỏng", `40/flash-sale,{"token":"rác"}`, "", false},
		{"phiên đã mất", `40/flash-sale,{"token":"u1:s9"}`, "", false},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			h := http.Header{}
			if tc.quyen != "" {
				h.Set("Authorization", tc.quyen)
			}
			k := m.noi(t, h)
			k.gui(tc.goi)
			k.nhan(khungMoChuan, voFS) // "40" tới trước, dù token hỏng
			if tc.dat {
				k.gui(`42/flash-sale,["subscribe_campaign",{}]`)
				k.nhan(`42/flash-sale,["error",{"reason":"INVALID_CAMPAIGN_ID"}]`)
				return
			}
			k.nhan("41/flash-sale,")
			k.im(30 * time.Millisecond) // chỉ rời namespace, kết nối còn
			k.gui(`40/flash-sale,{"token":"u1:s1"}`)
			k.nhan(voFS)
		})
	}
}

// "40" không chờ xác thực: Redis treo thì client vẫn thấy đã nối, và vẫn vào được namespace kia.
func TestVao_40TruocKhiXacThuc(t *testing.T) {
	xt := moiXacThucGia("s1")
	tha := make(chan struct{})
	xt.truoc = func(string) { <-tha }
	m := moMayThu(t, xt, nhip{})
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"u1:s1"}`, `40/notifications,{"token":"hỏng"}`)
	k.nhan(khungMoChuan, voFS, voTB)
	k.im(30 * time.Millisecond)
	close(tha)
	// NotificationGateway gọi disconnect(true): rời mọi namespace theo thứ tự vào, rồi đóng.
	k.nhan("41/flash-sale,", "41/notifications,")
	if ma := k.biDong(); ma != websocket.StatusNoStatusRcvd {
		t.Errorf("mã đóng %d", ma)
	}
	m.khongCon(t)
}

func TestVao_FlashSaleHong_ThongBaoConNguyen(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	k := m.vao(t, "u1:s1", "/notifications")
	k.gui(`40/flash-sale,{"token":"hỏng"}`)
	k.nhan(voFS, "41/flash-sale,")
	m.nsp["/notifications"].phat([]string{"user:u1"}, nil, []byte("còn nghe"))
	k.nhan("còn nghe")
	// Gói gửi tiếp vào namespace vừa bị rời là "invalid state": cả kết nối đóng, không 41 (NB-208).
	k.gui(`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `"}]`)
	k.biDong()
}

func TestVao_HaiLan_Dong(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	k := m.vao(t, "u1:s1", "/flash-sale")
	k.gui(`40/flash-sale,{"token":"u1:s1"}`)
	k.biDong()
}

// Namespace "/" do thư viện tự tạo: vào không cần token, không làm được gì (NB-205).
func TestVao_NamespaceGoc(t *testing.T) {
	m := moMayThu(t, moiXacThucGia(), nhip{})
	k := m.noi(t, nil)
	k.gui("40", `42["subscribe_campaign",{"campaignId":"`+cd1+`"}]`, `421["x"]`)
	k.nhan(khungMoChuan, `40{"sid":"S"}`)
	k.im(50 * time.Millisecond)
	k.gui("41", "40{}")
	k.nhan(`40{"sid":"S"}`)
}

// Tin gửi trong lúc đang xác thực được xử lý sau khi đạt, đúng thứ tự (ID-066).
func TestVao_TinTruocKhiXacThucXong(t *testing.T) {
	xt := moiXacThucGia("s1")
	tha := make(chan struct{})
	xt.truoc = func(string) { <-tha }
	m := moMayThu(t, xt, nhip{})
	sub, uns := `42/flash-sale,["subscribe_campaign",{"campaignId":"`+cd1+`"}]`, `42/flash-sale,["unsubscribe_campaign",{"campaignId":"`+cd1+`"}]`

	dat, hong := m.noi(t, nil), m.noi(t, nil)
	dat.gui(`40/flash-sale,{"token":"u1:s1"}`, sub, uns, sub)
	hong.gui(`40/flash-sale,{"token":"hỏng"}`, sub)
	dat.nhan(khungMoChuan, voFS)
	hong.nhan(khungMoChuan, voFS)
	dat.im(30 * time.Millisecond)
	if n := demPhong(m.nsp["/flash-sale"], "campaign:"+cd1); n != 0 {
		t.Errorf("chưa xác thực mà đã có %d người trong phòng", n)
	}
	close(tha)
	dat.nhan(`42/flash-sale,["subscribed",{"campaignId":"`+cd1+`"}]`, `42/flash-sale,["unsubscribed",{"campaignId":"`+cd1+`"}]`, `42/flash-sale,["subscribed",{"campaignId":"`+cd1+`"}]`)
	hong.nhan("41/flash-sale,")
	hong.im(30 * time.Millisecond)
	if n := demPhong(m.nsp["/flash-sale"], "campaign:"+cd1); n != 1 {
		t.Errorf("%d người trong phòng, muốn 1", n)
	}
}

func TestVao_TinGiuQuaNhieu_BiNgat(t *testing.T) {
	xt := moiXacThucGia("s1")
	xt.truoc = func(string) { time.Sleep(time.Second) }
	m := moMayThu(t, xt, nhip{})
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"u1:s1"}`)
	for range choToiDa + 1 {
		k.gui(`42/flash-sale,["x"]`)
	}
	k.nhan(khungMoChuan, voFS, "41/flash-sale,")
	k.biDong()
}

// Client rời rồi vào lại trong lúc lần xác thực đầu chưa xong: lần đầu không để lại gì.
func TestVao_RoiLucDangXacThuc(t *testing.T) {
	xt := moiXacThucGia("s1")
	tha := make(chan struct{})
	var lan atomic.Int32
	xt.truoc = func(string) {
		if lan.Add(1) == 1 {
			<-tha
		}
	}
	m := moMayThu(t, xt, nhip{})
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"u1:s1"}`)
	k.nhan(khungMoChuan, voFS)
	choToi(t, "lần xác thực đầu bắt đầu", func() bool { return lan.Load() == 1 })
	k.gui("41/flash-sale,", `40/flash-sale,{"token":"u1:s1"}`)
	k.nhan(voFS)
	close(tha)
	ns := m.nsp["/flash-sale"]
	choToi(t, "vào phòng", func() bool { return demPhong(ns, "user:u1") == 1 })
	k.im(50 * time.Millisecond) // lần đầu hỏng vì client bỏ đi, không được đá lần hai
	if n := demPhong(ns, "user:u1"); n != 1 {
		t.Errorf("%d ổ trong phòng, muốn 1", n)
	}
}

// Đăng xuất rơi đúng giữa lúc xác thực xong và lúc vào phòng: lệnh ngắt không thấy ai, nên
// chỉ lần kiểm lại cứu được (ID-065).
func TestVao_KiemLaiPhienSauKhiVaoPhong(t *testing.T) {
	xt := moiXacThucGia("s1")
	var m *mayThu
	xt.kiem = func(sid string) {
		// Kiểm trước khi vào phòng thì khe vẫn còn nguyên: lệnh ngắt tới ngay sau đó không thấy ai.
		if n := demPhong(m.nsp["/flash-sale"], PhongPhien(sid)); n != 1 {
			t.Errorf("lúc kiểm lại có %d ổ trong phòng của phiên, muốn 1", n)
		}
		xt.thuHoi(sid)
	}
	m = moMayThu(t, xt, nhip{})
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"u1:s1"}`)
	k.nhan(khungMoChuan, voFS, "41/flash-sale,")
	k.biDong()
	m.khongCon(t)
}

// Redis hỏng hết hạn xác thực: không ai được ở lại mà chưa kiểm được phiên.
func TestVao_RedisHong_BiNgat(t *testing.T) {
	hong := errors.New("redis chết")
	for _, tc := range []struct {
		ten      string
		dat      func(*xacThucGia)
		nsp      string
		dongLuon bool
	}{
		{"xác thực, flash-sale chỉ rời namespace", func(x *xacThucGia) { x.loi = hong }, "/flash-sale", false},
		{"xác thực, notifications đóng kết nối", func(x *xacThucGia) { x.loi = hong }, "/notifications", true},
		{"kiểm lại, flash-sale", func(x *xacThucGia) { x.loiKL = hong }, "/flash-sale", true},
		{"kiểm lại, notifications", func(x *xacThucGia) { x.loiKL = hong }, "/notifications", true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			xt := moiXacThucGia("s1")
			tc.dat(xt)
			m := moMayThu(t, xt, nhip{xacThuc: 250 * time.Millisecond})
			k := m.noi(t, nil)
			k.gui(`40` + tc.nsp + `,{"token":"u1:s1"}`)
			k.nhan(khungMoChuan, `40`+tc.nsp+`,{"sid":"S"}`, "41"+tc.nsp+",")
			if tc.dongLuon {
				k.biDong()
			} else {
				k.im(30 * time.Millisecond)
			}
			m.khongCon(t)
		})
	}
}

// Redis chớp tắt trong hạn thì client không thấy gì, như Nest (ioredis giữ lệnh chờ nối lại).
// Gửi "41" ngay thì frontend đi làm mới token, cũng hỏng vì Redis, rồi đăng xuất người dùng.
func TestVao_RedisChopTat_VanVao(t *testing.T) {
	for _, nsp := range []string{"/flash-sale", "/notifications"} {
		t.Run(nsp, func(t *testing.T) {
			xt := moiXacThucGia("s1")
			xt.redis(errors.New("redis chớp tắt"))
			m := moMayThu(t, xt, nhip{})
			k := m.noi(t, nil)
			k.gui(`40` + nsp + `,{"token":"u1:s1"}`)
			k.nhan(khungMoChuan, `40`+nsp+`,{"sid":"S"}`)
			k.im(400 * time.Millisecond)
			xt.redis(nil)
			choToi(t, "vào phòng", func() bool { return demPhong(m.nsp[nsp], "user:u1") == 1 })
			m.nsp[nsp].phat([]string{"user:u1"}, nil, []byte("còn nghe"))
			k.nhan("còn nghe")
		})
	}
}

// Token và địa chỉ người dùng không được vào log, kể cả khi hỏng.
func TestVao_LogKhongCoToken(t *testing.T) {
	var b bytes.Buffer
	var mu sync.Mutex
	xt := moiXacThucGia("s1")
	m := moMayThu(t, xt, nhip{xacThuc: 100 * time.Millisecond})
	m.log = slog.New(slog.NewTextHandler(khoaGhi{&mu, &b}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"bi-mat:s9"}`)
	k.nhan(khungMoChuan, voFS, "41/flash-sale,")
	xt.redis(errors.New("redis chết"))
	k.gui(`40/flash-sale,{"token":"bi-mat:s1"}`)
	k.nhan(voFS, "41/flash-sale,")
	mu.Lock()
	defer mu.Unlock()
	if s := b.String(); strings.Contains(s, "bi-mat") || strings.Count(s, "\n") != 2 {
		t.Errorf("muốn hai dòng log không có token:\n%s", s)
	}
}

type khoaGhi struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (k khoaGhi) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b.Write(p)
}

// Token hết hạn đóng cả kết nối, ở namespace nào cũng vậy.
func TestVao_TokenHetHan(t *testing.T) {
	for _, tc := range []struct {
		ten string
		exp float64
		lau time.Duration
	}{
		{"còn 300 ms", float64(time.Now().UnixMilli())/1000 + 0.3, 200 * time.Millisecond},
		{"vừa hết", float64(time.Now().UnixMilli())/1000 - 0.001, 0},
		{"xa quá 2^31 ms: Node hẹn 1 ms", float64(time.Now().Unix() + 30*24*3600), 0},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			xt := moiXacThucGia("s1", "s2")
			m := moMayThu(t, xt, nhip{})
			k := m.vao(t, "u1:s1", "/notifications")
			xt.mu.Lock()
			xt.exp = tc.exp
			xt.mu.Unlock()
			luc := time.Now()
			k.gui(`40/flash-sale,{"token":"u1:s2"}`)
			k.nhan(voFS, "41/notifications,", "41/flash-sale,")
			if d := time.Since(luc); d < tc.lau {
				t.Errorf("ngắt sau %v, sớm hơn hạn", d)
			}
			k.biDong()
			m.khongCon(t)
		})
	}
}

func TestVao_RaVao1000Lan_KhongRo(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	k := m.noi(t, nil)
	k.nhan(khungMoChuan)
	for i := range 1000 {
		k.gui(`40/flash-sale,{"token":"u1:s1"}`)
		k.nhan(voFS)
		if i%2 == 0 { // nửa số lần rời khi đã vào phòng, nửa rời giữa chừng
			k.gui(`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `"}]`)
			k.nhan(`42/flash-sale,["subscribed",{"campaignId":"` + cd1 + `"}]`)
		}
		k.gui("41/flash-sale,")
	}
	m.khongCon(t)
}

func TestChienDich(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	k := m.vao(t, "u1:s1", "/flash-sale")
	const hoa = "01900000-0000-7000-8000-00000006ABCD"
	sai := `42/flash-sale,["error",{"reason":"INVALID_CAMPAIGN_ID"}]`
	for _, tc := range []struct{ gui, nhan string }{
		{`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `"}]`, `42/flash-sale,["subscribed",{"campaignId":"` + cd1 + `"}]`},
		// Xin ack cũng chỉ được sự kiện (NB-206).
		{`42/flash-sale,17["subscribe_campaign",{"campaignId":"` + cd1 + `","la":1}]`, `42/flash-sale,["subscribed",{"campaignId":"` + cd1 + `"}]`},
		// UUID hoa giữ nguyên chữ, nên là một phòng khác (NB-207).
		{`42/flash-sale,["subscribe_campaign",{"campaignId":"` + hoa + `"}]`, `42/flash-sale,["subscribed",{"campaignId":"` + hoa + `"}]`},
		{`42/flash-sale,["unsubscribe_campaign",{"campaignId":"` + cd1 + `"}]`, `42/flash-sale,["unsubscribed",{"campaignId":"` + cd1 + `"}]`},
		{`42/flash-sale,["unsubscribe_campaign",{"campaignId":"` + cd1 + `"}]`, `42/flash-sale,["unsubscribed",{"campaignId":"` + cd1 + `"}]`},
		{`42/flash-sale,["subscribe_campaign"]`, sai},
		{`42/flash-sale,["subscribe_campaign",null]`, sai},
		{`42/flash-sale,["subscribe_campaign",{}]`, sai},
		{`42/flash-sale,["subscribe_campaign",{"campaignId":7}]`, sai},
		{`42/flash-sale,["subscribe_campaign",{"CampaignId":"` + cd1 + `"}]`, sai},
		{`42/flash-sale,["subscribe_campaign","` + cd1 + `"]`, sai},
		{`42/flash-sale,["subscribe_campaign",[{"campaignId":"` + cd1 + `"}]]`, sai},
		{`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `\n"}]`, sai},
		{`42/flash-sale,["subscribe_campaign",{"campaignId":"01900000-0000-9000-8000-000000060001"}]`, sai},
		// Thừa tham số: IoAdapter đưa cả mảng cho handler nên không đọc được campaignId (NB-209).
		{`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `"},1]`, sai},
		{`42/flash-sale,["unsubscribe_campaign",{"campaignId":""}]`, sai},
	} {
		k.gui(tc.gui)
		k.nhan(tc.nhan)
	}
	k.gui(`42/flash-sale,5["la",1]`, `42/flash-sale,[7]`, `43/flash-sale,1[]`, `42/flash-sale,`)
	k.im(50 * time.Millisecond)

	ns := m.nsp["/flash-sale"]
	ns.phat([]string{"campaign:" + cd1}, nil, []byte("đã rời"))
	ns.phat([]string{"campaign:" + hoa}, nil, []byte("phòng hoa"))
	k.nhan("phòng hoa")

	// /notifications không có lệnh nào.
	tb := m.vao(t, "u1:s1", "/notifications")
	tb.gui(`42/notifications,["subscribe_campaign",{"campaignId":"` + cd1 + `"}]`)
	tb.im(50 * time.Millisecond)
}

// Phòng: hợp của các phòng, mỗi người một lần, bỏ except.
func TestPhat_Phong(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1", "s2", "s3"), nhip{})
	a1, a2, b := m.vao(t, "a:s1", "/flash-sale"), m.vao(t, "a:s2", "/flash-sale"), m.vao(t, "b:s3", "/flash-sale")
	choToi(t, "đủ ba tab", func() bool { return demPhong(m.nsp["/flash-sale"], "user:a") == 2 })
	for _, k := range []*khach{a1, b} {
		k.gui(`42/flash-sale,["subscribe_campaign",{"campaignId":"` + cd1 + `"}]`)
		k.nhan(`42/flash-sale,["subscribed",{"campaignId":"` + cd1 + `"}]`)
	}
	ns := m.nsp["/flash-sale"]
	for i, tc := range []struct {
		phong, tru []string
		ai         []*khach
	}{
		{[]string{"user:a"}, nil, []*khach{a1, a2}},
		{[]string{"campaign:" + cd1}, nil, []*khach{a1, b}},
		{[]string{"user:a", "campaign:" + cd1}, nil, []*khach{a1, a2, b}},
		{[]string{"user:a", "campaign:" + cd1}, []string{"session:s1"}, []*khach{a2, b}},
		{nil, nil, []*khach{a1, a2, b}},
		{nil, []string{"user:b"}, []*khach{a1, a2}},
		{[]string{"user:khong-co"}, nil, nil},
	} {
		ns.phat(tc.phong, tc.tru, []byte(strconv.Itoa(i)))
		ns.phat(nil, nil, []byte("hết"))
		for _, k := range []*khach{a1, a2, b} {
			if slices.Contains(tc.ai, k) {
				k.nhan(strconv.Itoa(i))
			}
			k.nhan("hết")
		}
	}
}

func TestNgat_Phong(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1", "s2"), nhip{})
	a, b := m.vao(t, "a:s1", "/flash-sale", "/notifications"), m.vao(t, "a:s2", "/flash-sale")
	m.nsp["/flash-sale"].ngat([]string{PhongPhien("s2")}, nil, false)
	b.nhan("41/flash-sale,")
	b.im(30 * time.Millisecond)
	m.nsp["/notifications"].ngat([]string{PhongPhien("s1")}, nil, true)
	a.nhan("41/flash-sale,", "41/notifications,")
	a.biDong()
}

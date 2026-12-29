package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// kieuNsp phân biệt ba namespace mà máy chủ Socket.IO của Nest có.
type kieuNsp int

const (
	nspTrong     kieuNsp = iota // "/": thư viện tự tạo, không gateway, không xác thực (NB-205)
	nspFlashSale                // FlashSaleGateway
	nspThongBao                 // NotificationGateway
)

// khongGian là một namespace và các phòng của nó.
type khongGian struct {
	ten  string
	kieu kieuNsp

	mu    sync.RWMutex
	oDay  map[*oCam]struct{}
	phong map[string]map[*oCam]struct{}
}

// oCam là một socket của socket.io: một kết nối trong một namespace.
type oCam struct {
	k   *ketNoi
	ns  *khongGian
	ctx context.Context // sống tới khi rời namespace
	huy context.CancelFunc

	// k.mu giữ:
	song    bool              // còn trong namespace
	dat     bool              // đã xác thực và xử lý xong tin giữ lại
	cho     []json.RawMessage // tin tới trong lúc đang xác thực
	choByte int
	hetHan  *time.Timer

	// ns.mu giữ:
	roi   bool
	trong map[string]struct{} // các phòng đang ở
}

func newKhongGian(ten string, kieu kieuNsp) *khongGian {
	return &khongGian{ten: ten, kieu: kieu, oDay: map[*oCam]struct{}{}, phong: map[string]map[*oCam]struct{}{}}
}

// vaoPhong trả false khi o đã rời namespace: việc xác thực xong sau lúc client bỏ đi không
// được để lại dấu vết trong phòng nào.
func (ns *khongGian) vaoPhong(o *oCam, ds ...string) bool {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if o.roi {
		return false
	}
	ns.oDay[o] = struct{}{}
	if o.trong == nil {
		o.trong = map[string]struct{}{}
	}
	for _, p := range ds {
		ng := ns.phong[p]
		if ng == nil {
			ng = map[*oCam]struct{}{}
			ns.phong[p] = ng
		}
		ng[o] = struct{}{}
		o.trong[p] = struct{}{}
	}
	return true
}

func (ns *khongGian) roiPhong(o *oCam, p string) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if _, co := o.trong[p]; co {
		delete(o.trong, p)
		ns.boKhoi(o, p)
	}
}

// boKhoi cần giữ ns.mu.
func (ns *khongGian) boKhoi(o *oCam, p string) {
	delete(ns.phong[p], o)
	if len(ns.phong[p]) == 0 {
		delete(ns.phong, p)
	}
}

// roiHet dọn phòng của các ổ đã rời namespace. Gọi sau khi nhả ketNoi.mu.
func roiHet(ds []*oCam) {
	for _, o := range ds {
		o.huy()
		o.k.mu.Lock()
		if o.hetHan != nil {
			o.hetHan.Stop()
		}
		o.cho = nil
		o.k.mu.Unlock()

		o.ns.mu.Lock()
		o.roi = true
		delete(o.ns.oDay, o)
		for p := range o.trong {
			o.ns.boKhoi(o, p)
		}
		o.trong = nil
		o.ns.mu.Unlock()
	}
}

func (ns *khongGian) coPhong(p string) bool {
	ns.mu.RLock()
	defer ns.mu.RUnlock()
	return len(ns.phong[p]) > 0
}

// chon là Adapter.apply của socket.io-adapter: hợp của các phòng, bỏ ai ở trong tru; không
// phòng nào ⇒ cả namespace. Mỗi ổ đúng một lần. Gọi f khi đang giữ khoá đọc.
func (ns *khongGian) chon(phong, tru []string, f func(*oCam)) {
	ns.mu.RLock()
	defer ns.mu.RUnlock()
	bo := func(o *oCam) bool {
		for _, p := range tru {
			if _, co := ns.phong[p][o]; co {
				return true
			}
		}
		return false
	}
	if len(phong) == 0 {
		for o := range ns.oDay {
			if !bo(o) {
				f(o)
			}
		}
		return
	}
	for i, p := range phong {
	nguoi:
		for o := range ns.phong[p] {
			for _, truoc := range phong[:i] {
				if _, co := ns.phong[truoc][o]; co {
					continue nguoi
				}
			}
			if !bo(o) {
				f(o)
			}
		}
	}
}

// phat gửi một khung đã ghi sẵn tới các phòng. Không chặn: mỗi người nhận chỉ tốn một lần
// xếp hàng, client chậm không giữ được ai.
func (ns *khongGian) phat(phong, tru []string, khung []byte) {
	ns.chon(phong, tru, func(o *oCam) { o.k.guiCho(o, khung) })
}

// ngat là disconnectSockets(close) của các phòng.
func (ns *khongGian) ngat(phong, tru []string, dongHet bool) {
	var ds []*oCam
	ns.chon(phong, tru, func(o *oCam) { ds = append(ds, o) })
	for _, o := range ds {
		if dongHet {
			o.k.ngatHet(o)
		} else {
			o.k.duoi(o, true)
		}
	}
}

// XacThuc là luật của SocketAuthService; *authn.Verifier cài nó.
type XacThuc interface {
	XacThucSocket(ctx context.Context, token string) (authn.PhienSocket, error)
	PhienConSong(ctx context.Context, sid string) (bool, error)
}

var reBearer = regexp.MustCompile(`(?i)^Bearer\s+`)

// tokenSocket lấy token như Nest: auth.token, vắng hay null thì header Authorization (có hay
// không có "Bearer "). Không phải chuỗi thì coi như không có token.
func tokenSocket(auth json.RawMessage, quyen string) string {
	var a map[string]json.RawMessage
	if len(auth) > 0 && json.Unmarshal(auth, &a) != nil {
		return ""
	}
	tk, co := a["token"]
	if !co || string(tk) == "null" {
		return reBearer.ReplaceAllString(quyen, "")
	}
	var s string
	if json.Unmarshal(tk, &s) != nil {
		return ""
	}
	return s
}

// vaoCua là handleConnection của hai gateway, chạy ở goroutine riêng để client vẫn ping và
// vào namespace khác được trong lúc chờ Redis.
func (o *oCam) vaoCua(token string) {
	ctx, huy := context.WithTimeout(o.ctx, o.k.m.nhip.xacThuc)
	defer huy()
	m := o.k.m
	p, err := authn.PhienSocket{}, authn.ErrTokenSocket
	if token != "" {
		p, err = thuLai(ctx, func() (authn.PhienSocket, error) { return m.ch.XacThuc.XacThucSocket(ctx, token) })
	}
	if err != nil {
		m.logXacThuc(o, err)
		// FlashSaleGateway gọi disconnect(), NotificationGateway gọi disconnect(true).
		if o.ns.kieu == nspThongBao {
			o.k.ngatHet(o)
		} else {
			o.k.duoi(o, true)
		}
		return
	}
	if !o.ns.vaoPhong(o, "user:"+p.UserID, PhongPhien(p.SID)) {
		return
	}
	// Kiểm lại sau khi đã ở trong phòng (ID-065): đăng xuất rơi vào giữa hai bước trên thì
	// lệnh ngắt tới lúc phòng còn trống, và socket sẽ sống tới khi token hết hạn.
	song, err := thuLai(ctx, func() (bool, error) { return m.ch.XacThuc.PhienConSong(ctx, p.SID) })
	if err != nil || !song {
		if err == nil {
			err = authn.ErrTokenSocket
		}
		m.logXacThuc(o, err)
		o.k.ngatHet(o)
		return
	}
	// setTimeout của Node coi hạn quá 2^31-1 ms (24,8 ngày) là 1 ms, nên cũng ngắt ngay.
	con := p.Exp*1000 - float64(m.now().UnixMilli())
	if con <= 0 || con > math.MaxInt32 {
		o.k.ngatHet(o)
		return
	}
	o.k.mu.Lock()
	if !o.song {
		o.k.mu.Unlock()
		return
	}
	o.hetHan = time.AfterFunc(time.Duration(con)*time.Millisecond, func() { o.k.ngatHet(o) })
	o.k.mu.Unlock()

	for {
		o.k.mu.Lock()
		ds := o.cho
		o.cho, o.choByte = nil, 0
		if len(ds) == 0 {
			o.dat = true
		}
		o.k.mu.Unlock()
		if len(ds) == 0 {
			return
		}
		for _, x := range ds {
			o.lamTin(x)
		}
	}
}

// thuLai gọi f tới khi được, tới khi token bị từ chối, hay tới khi hết hạn xác thực. Redis chớp
// tắt vài giây thì ioredis của Nest giữ lệnh chờ nối lại nên client không thấy gì. go-redis bỏ
// cuộc sớm hơn; báo "41" lúc đó thì frontend đi làm mới token, cũng hỏng vì Redis, rồi đăng xuất
// người dùng.
func thuLai[T any](ctx context.Context, f func() (T, error)) (T, error) {
	for nghi := 100 * time.Millisecond; ; nghi = min(nghi*2, time.Second) {
		v, err := f()
		if err == nil || errors.Is(err, authn.ErrTokenSocket) {
			return v, err
		}
		select {
		case <-ctx.Done():
			return v, err
		case <-time.After(nghi):
		}
	}
}

func (m *MayChu) logXacThuc(o *oCam, err error) {
	switch {
	case errors.Is(err, authn.ErrTokenSocket):
		m.log.Debug("realtime: từ chối socket", slog.String("namespace", o.ns.ten))
	case o.ctx.Err() == nil: // client bỏ đi giữa chừng thì không phải lỗi
		m.log.Warn("realtime: không kiểm được phiên, ngắt socket", slog.String("namespace", o.ns.ten), slog.String("error", err.Error()))
	}
}

// Trần của tin giữ lại trong lúc xác thực. Vượt thì ngắt, như maxWaitingMessages của IoAdapter.
const (
	choToiDa     = 1000
	choByteToiDa = maxPayload
)

// nhanTin giữ tin tới lúc đang xác thực (ID-066), còn lại xử lý ngay ở goroutine đọc.
func (o *oCam) nhanTin(duLieu json.RawMessage) {
	o.k.mu.Lock()
	dat := o.dat || o.ns.kieu == nspTrong
	if !dat {
		o.cho = append(o.cho, duLieu)
		o.choByte += len(duLieu)
	}
	qua := len(o.cho) > choToiDa || o.choByte > choByteToiDa
	o.k.mu.Unlock()
	switch {
	case dat:
		o.lamTin(duLieu)
	case qua:
		o.k.ngatHet(o)
	}
}

var reUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// lamTin chạy hai lệnh của FlashSaleGateway. Trả lời bằng SỰ KIỆN, không bao giờ bằng ack kể
// cả khi client xin (NB-206). Sự kiện khác bị bỏ qua.
func (o *oCam) lamTin(duLieu json.RawMessage) {
	if o.ns.kieu != nspFlashSale {
		return
	}
	ds := mangJSON(duLieu)
	if len(ds) == 0 {
		return
	}
	var ten string
	if json.Unmarshal(ds[0], &ten) != nil || ten != "subscribe_campaign" && ten != "unsubscribe_campaign" {
		return
	}
	cd := chienDich(ds[1:])
	switch {
	case cd == "":
		o.traLoi(`["error",{"reason":"INVALID_CAMPAIGN_ID"}]`)
	case ten == "subscribe_campaign":
		if o.ns.vaoPhong(o, "campaign:"+cd) {
			o.traLoi(`["subscribed",{"campaignId":"` + cd + `"}]`)
		}
	default:
		o.ns.roiPhong(o, "campaign:"+cd)
		o.traLoi(`["unsubscribed",{"campaignId":"` + cd + `"}]`)
	}
}

func (o *oCam) traLoi(js string) { o.k.guiCho(o, khungGoi(goiSuKien, o.ns.ten, []byte(js))) }

// chienDich đọc campaignId của tham số; "" ⇒ không hợp lệ. Thừa hay thiếu tham số thì Nest
// đưa cả mảng cho handler nên cũng không hợp lệ. Chữ hoa được giữ nguyên (NB-207).
func chienDich(thamSo []json.RawMessage) string {
	if len(thamSo) != 1 {
		return ""
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(thamSo[0], &body) != nil {
		return ""
	}
	var cd string
	if json.Unmarshal(body["campaignId"], &cd) != nil || !reUUID.MatchString(cd) {
		return ""
	}
	return cd
}

// now là giờ tường để so với exp của token.
func (m *MayChu) now() time.Time {
	if m.ch.Now != nil {
		return m.ch.Now()
	}
	return clock.NowUTC()
}

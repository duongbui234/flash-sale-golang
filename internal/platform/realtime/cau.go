package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Cầu Redis: nghe đúng các kênh mà pod Nest nghe qua @socket.io/redis-adapter 8.3.0.
//
//	socket.io#<nsp>#<phòng>#      sự kiện, MessagePack [uid, packet, opts]
//	socket.io-request#<nsp>#      yêu cầu giữa các pod; chỉ làm loại 4, ngắt socket
//
// Go không bao giờ gửi qua cầu này (BoPhat, BoNgat mới gửi) nên không có gói nào của chính
// nó để lọc theo uid.

// BatDau nghe Redis rồi mới trả về, nên client vào được là đã nhận được sự kiện. Lỗi ⇒ bên
// gọi không được nhận HTTP. Đứt giữa chừng thì tự nghe lại; sự kiện trong lúc đứt mất, như Nest.
func (m *MayChu) BatDau(ctx context.Context) error {
	ps, err := m.moCau(ctx)
	if err != nil {
		return fmt.Errorf("realtime: không nghe được redis: %w", err)
	}
	nghe, dung := context.WithCancel(context.Background())
	m.dungNghe, m.ngheXong = dung, make(chan struct{})
	go func() {
		defer close(m.ngheXong)
		m.vongNghe(nghe, ps)
	}()
	return nil
}

// DungNghe đóng cầu và chờ goroutine nghe dừng.
func (m *MayChu) DungNghe() {
	if m.dungNghe != nil {
		m.dungNghe()
		<-m.ngheXong
	}
}

// moCau đăng ký mọi kênh và chờ Redis xác nhận đủ.
func (m *MayChu) moCau(ctx context.Context) (*goredis.PubSub, error) {
	ctx, huy := context.WithTimeout(ctx, m.nhip.nghe)
	defer huy()
	mau, yeuCau := make([]string, 0, len(m.nsp)), make([]string, 0, len(m.nsp))
	for ten := range m.nsp {
		mau = append(mau, m.ch.TienTo+"#"+ten+"#*")
		yeuCau = append(yeuCau, m.ch.TienTo+"-request#"+ten+"#")
	}
	ps := m.ch.Redis.PSubscribe(ctx, mau...)
	err := ps.Subscribe(ctx, yeuCau...)
	for con := len(mau) + len(yeuCau); err == nil && con > 0; {
		var tin any
		if tin, err = ps.ReceiveTimeout(ctx, m.nhip.nghe); err != nil {
			break
		}
		if _, la := tin.(*goredis.Subscription); la {
			con--
		} else {
			m.nhanTuRedis(tin) // kênh đăng ký trước có thể đã có tin
		}
	}
	if err != nil {
		_ = ps.Close()
		return nil, err
	}
	return ps, nil
}

// Nghỉ giữa hai lần thử nghe lại.
const (
	nghiNgheDau  = 100 * time.Millisecond
	nghiNgheTran = 2 * time.Second
)

func (m *MayChu) vongNghe(ctx context.Context, ps *goredis.PubSub) {
	for {
		err := m.docCau(ctx, ps)
		_ = ps.Close()
		if ctx.Err() != nil {
			return
		}
		m.log.Warn("realtime: mất kết nối nghe redis, đang nghe lại", slog.String("error", err.Error()))
		for nghi := nghiNgheDau; ; nghi = min(nghi*2, nghiNgheTran) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(nghi):
			}
			if ps, err = m.moCau(ctx); err == nil {
				break
			}
		}
		m.log.Info("realtime: đã nghe lại redis")
	}
}

// docCau đọc thẳng từ kết nối tới khi hỏng, không qua PubSub.Channel(): kênh Go đó bỏ tin khi
// đầy. Im nhip.nghe thì gửi PING, thêm nhip.nghe nữa vẫn im thì coi như đứt: máy Redis mất
// điện hay đường mạng bị cắt không báo gì cho phía đọc.
func (m *MayChu) docCau(ctx context.Context, ps *goredis.PubSub) error {
	defer context.AfterFunc(ctx, func() { _ = ps.Close() })() // cắt lượt đọc đang chờ
	daHoi := false
	for {
		tin, err := ps.ReceiveTimeout(ctx, m.nhip.nghe)
		var hetGio net.Error
		switch {
		case err == nil:
			daHoi = false
			m.nhanTuRedis(tin)
		case ctx.Err() == nil && !daHoi && errors.As(err, &hetGio) && hetGio.Timeout():
			daHoi = true
			if err := ps.Ping(ctx); err != nil {
				return err
			}
		default:
			return err
		}
	}
}

// nhanTuRedis xử lý một tin. Gói hỏng thì ghi log rồi bỏ; onmessage của adapter không bắt lỗi
// giải mã.
func (m *MayChu) nhanTuRedis(tin any) {
	x, la := tin.(*goredis.Message)
	if !la {
		return
	}
	var err error
	if x.Pattern != "" {
		ten := strings.TrimSuffix(strings.TrimPrefix(x.Pattern, m.ch.TienTo+"#"), "#*")
		err = m.nhanSuKien(m.nsp[ten], strings.TrimPrefix(x.Channel, m.ch.TienTo+"#"+ten+"#"), []byte(x.Payload))
	} else {
		ten := strings.TrimSuffix(strings.TrimPrefix(x.Channel, m.ch.TienTo+"-request#"), "#")
		err = m.nhanYeuCau(m.nsp[ten], []byte(x.Payload))
	}
	if err != nil {
		m.log.Warn("realtime: bỏ gói hỏng từ redis", slog.String("channel", x.Channel), slog.String("error", err.Error()))
	}
}

// nhanSuKien là onmessage của redis-adapter. duoi là phần kênh sau tên namespace: "<phòng>#"
// khi gói gửi cho đúng một phòng, còn lại rỗng.
func (m *MayChu) nhanSuKien(ns *khongGian, duoi string, b []byte) error {
	// Xét phòng trước khi giải mã: phần lớn tin không dành cho ai ở pod này.
	if phong := strings.TrimSuffix(duoi, "#"); phong != "" && !ns.coPhong(phong) {
		return nil
	}
	v, err := giaiMa(b)
	if err != nil {
		return err
	}
	ds, _ := v.([]any)
	if len(ds) < 3 {
		return errGoiHong
	}
	goi, laGoi := ds[1].(Doi)
	opts, laOpts := ds[2].(Doi)
	if !laGoi || !laOpts {
		return errGoiHong
	}
	nsp, _ := goi.lay("nsp").(string)
	if goi.lay("nsp") == (khongCo{}) {
		nsp = "/"
	}
	if nsp != ns.ten {
		return nil
	}
	duLieu, laMang := goi.lay("data").([]any)
	if goi.lay("type") != float64(goiSuKien) || !laMang {
		return fmt.Errorf("%w: không phải sự kiện", errGoiHong)
	}
	phong, err := dsPhong(opts.lay("rooms"))
	if err != nil {
		return err
	}
	tru, err := dsPhong(opts.lay("except"))
	if err != nil {
		return err
	}
	ns.phat(phong, tru, khungGoi(goiSuKien, ns.ten, ghiJSON(nil, duLieu)))
	return nil
}

// nhanYeuCau là onrequest của redis-adapter: thân "{" là JSON, còn lại là MessagePack. Chỉ
// disconnectSockets (loại 4 có opts) có người dùng; loại khác bỏ qua.
func (m *MayChu) nhanYeuCau(ns *khongGian, b []byte) error {
	if len(b) == 0 || b[0] != '{' {
		v, err := giaiMa(b)
		if err != nil {
			return err
		}
		b = ghiJSON(nil, v)
	}
	var yc struct {
		Type any `json:"type"`
		Opts *struct {
			Rooms  []string `json:"rooms"`
			Except []string `json:"except"`
		} `json:"opts"`
		Close bool `json:"close"`
	}
	if err := json.Unmarshal(b, &yc); err != nil {
		return err
	}
	if yc.Type == float64(loaiNgatTuXa) && yc.Opts != nil {
		ns.ngat(yc.Opts.Rooms, yc.Opts.Except, yc.Close)
	}
	return nil
}

// lay trả giá trị của khoá, khongCo{} khi vắng.
func (d Doi) lay(khoa string) any {
	for _, c := range d {
		if c.Khoa == khoa {
			return c.GiaTri
		}
	}
	return khongCo{}
}

// dsPhong đọc rooms hay except; vắng hay null là rỗng. Phần tử không phải chuỗi thì cả gói
// hỏng: bỏ riêng nó đi có thể làm danh sách thành rỗng, tức gửi cho cả namespace.
func dsPhong(v any) ([]string, error) {
	if v == nil || v == (khongCo{}) {
		return nil, nil
	}
	ds, la := v.([]any)
	if !la {
		return nil, fmt.Errorf("%w: danh sách phòng không phải mảng", errGoiHong)
	}
	ra := make([]string, 0, len(ds))
	for _, x := range ds {
		s, la := x.(string)
		if !la {
			return nil, fmt.Errorf("%w: tên phòng không phải chuỗi", errGoiHong)
		}
		ra = append(ra, s)
	}
	return ra, nil
}

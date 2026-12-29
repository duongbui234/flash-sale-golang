package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/notification/internal/notificationdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// DepsPhanPhat là hạ tầng của worker notification-dispatch.
type DepsPhanPhat struct {
	DB          *pgxpool.Pool
	Phat        phat
	FrontendURL string           // gốc của link trong email
	Now         func() time.Time // nil ⇒ clock.NowUTC
	Logger      *slog.Logger
}

// phanPhat biến một tin thành dòng thông báo và dòng email trong transaction của inbox, rồi
// phát socket sau COMMIT.
type phanPhat struct {
	db       *pgxpool.Pool
	phat     phat
	frontend string
	now      func() time.Time
	log      *slog.Logger
}

// hanPhat là hạn của cả phần sau COMMIT của một tin.
const hanPhat = 5 * time.Second

var errThanNull = errors.New("notification-dispatch: thân tin là null")

// banTin là phần phát socket của một người nhận.
type banTin struct {
	nguoi string // đúng chữ của nguồn
	uid   uuid.UUID
	moi   realtime.SuKien
	dem   bool // kèm số chưa đọc: chỉ khi có dòng trong app
}

func (p *phanPhat) xuLy(ctx context.Context, tx pgx.Tx, t inbox.Tin) (func(context.Context), error) {
	switch {
	case t.RoutingKey == "":
		p.log.WarnContext(ctx, "notification-dispatch: tin không có routing key, bỏ qua", "eventId", t.EventID)
		return nil, nil
	case !laKhoaBiet(t.RoutingKey):
		return nil, nil
	}
	than, err := jsbody.Parse(t.Body)
	if err != nil {
		return nil, err
	}
	// Nest đọc thuộc tính của payload nên null ném; review.flagged không đọc gì.
	if than.Kieu() == jsbody.KieuNull && t.RoutingKey != khoaCoDanhGia {
		return nil, errThanNull
	}
	q := notificationdb.New(tx)
	var ds []noiDung
	var email string
	switch {
	case laKhoaDon(t.RoutingKey):
		var d donHang
		if d, email, err = docDon(ctx, q, chuoiTu(than, "orderId")); err != nil {
			return nil, err
		}
		if d.ID != "" {
			ds = soanDon(t.RoutingKey, than, d)
		}
	case t.RoutingKey == khoaTraLoi:
		ds = soanTraLoi(than)
	}
	if len(ds) == 0 {
		p.log.WarnContext(ctx, "notification-dispatch: tin không có người nhận", "routingKey", t.RoutingKey, "eventId", t.EventID)
		return nil, nil
	}
	ban, err := p.ghi(ctx, q, t.EventID, ds, email)
	if err != nil || len(ban) == 0 {
		return nil, err
	}
	return func(ctx context.Context) { p.phatHet(ctx, ban) }, nil
}

// docDon trả đơn và email người mua; ID rỗng ⇒ không có đơn như vậy.
func docDon(ctx context.Context, q *notificationdb.Queries, id string) (donHang, string, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return donHang{}, "", nil
	}
	o, err := q.DonDeBao(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return donHang{}, "", nil
	}
	if err != nil {
		return donHang{}, "", err
	}
	d := donHang{ID: uid.String(), SoDon: o.OrderNumber, TongTien: o.TotalPrice}
	if o.NguoiMua != nil {
		d.NguoiMua = o.NguoiMua.String()
	}
	if o.ChuShop != nil {
		d.ChuShop = o.ChuShop.String()
	}
	if o.Email == nil {
		return d, "", nil
	}
	return d, *o.Email, nil
}

// ghi viết các dòng của một tin. email là của người mua: chỉ thông báo của người mua có thư.
func (p *phanPhat) ghi(ctx context.Context, q *notificationdb.Queries, eventID string, ds []noiDung, email string) ([]banTin, error) {
	if eventID == "" {
		eventID = "unknown" // như Nest: vẫn ghi, mỗi người một dòng cho mọi tin không có id
	}
	uid := make([]uuid.UUID, len(ds))
	loai := make([]string, len(ds))
	for i, d := range ds {
		var err error
		if uid[i], err = uuid.Parse(d.NguoiNhan); err != nil {
			return nil, fmt.Errorf("notification-dispatch: người nhận %q: %w", d.NguoiNhan, err)
		}
		loai[i] = d.Loai
	}
	dat, err := q.TuyChonCuaNhieu(ctx, notificationdb.TuyChonCuaNhieuParams{Nguoi: uid, Loai: loai})
	if err != nil {
		return nil, err
	}
	luc := lucGhi(p.now)
	var ban []banTin
	for i, d := range ds {
		bat := func(kenh string) bool {
			for _, x := range dat {
				if x.UserID == uid[i] && x.Type == d.Loai && x.Channel == kenh {
					return x.Enabled
				}
			}
			return macDinhBat(d.Loai, kenh)
		}
		b := banTin{nguoi: d.NguoiNhan, uid: uid[i]}
		var dong *uuid.UUID
		if bat(kenhTrongApp) {
			tb, err := ghiThongBao(ctx, q, notificationdb.GhiThongBaoParams{UserID: uid[i], Loai: d.Loai, Title: d.TieuDe, Body: d.NoiDung,
				Metadata: jsonDoi(d.Metadata), Luc: luc, EventID: eventID})
			if err != nil {
				return nil, err
			}
			meta, err := jsbody.Parse(tb.Metadata)
			if err != nil {
				return nil, err
			}
			dong, b.dem = &tb.ID, true
			b.moi = skMoi(d.NguoiNhan, tb.ID.String(), tb.Type, tb.Title, tb.Body, giaTriJS(meta), tb.CreatedAt)
		} else {
			b.moi = skMoi(d.NguoiNhan, "ephemeral-"+eventID+"-"+d.NguoiNhan, d.Loai, d.TieuDe, d.NoiDung, d.Metadata, luc)
		}
		if bat(kenhSocket) {
			ban = append(ban, b)
		}
		if d.Thu == nil || !bat(kenhEmail) {
			continue
		}
		if !emailDungDuoc(email) {
			p.log.WarnContext(ctx, "notification-dispatch: người nhận không có email dùng được", "eventId", eventID, "userId", d.NguoiNhan)
			continue
		}
		html, err := d.Thu.HTML(p.frontend)
		if err != nil {
			return nil, err
		}
		if err := q.XepThu(ctx, notificationdb.XepThuParams{NotificationID: dong, ToEmail: email, Subject: d.Thu.TieuDe, Html: html, Luc: luc}); err != nil {
			return nil, err
		}
	}
	return ban, nil
}

// ghiThongBao trả dòng của (sự kiện, người): dòng mới, hay dòng đã có.
func ghiThongBao(ctx context.Context, q *notificationdb.Queries, a notificationdb.GhiThongBaoParams) (notificationdb.ThongBaoCuaSuKienRow, error) {
	moi, err := q.GhiThongBao(ctx, a)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.ThongBaoCuaSuKien(ctx, notificationdb.ThongBaoCuaSuKienParams{EventID: a.EventID, UserID: a.UserID})
	}
	return notificationdb.ThongBaoCuaSuKienRow(moi), err
}

// phatHet đếm sau COMMIT, nên tin tới sau cùng luôn đếm đủ. Đếm hỏng thì vẫn báo tin mới.
func (p *phanPhat) phatHet(ctx context.Context, ds []banTin) {
	ctx, huy := context.WithTimeout(ctx, hanPhat)
	defer huy()
	for _, b := range ds {
		sk := []realtime.SuKien{b.moi}
		if b.dem {
			n, err := notificationdb.New(p.db).SoChuaDoc(ctx, b.uid)
			if err != nil {
				p.log.WarnContext(ctx, "notification-dispatch: không đếm được số chưa đọc", "userId", b.nguoi, "error", err)
			} else {
				sk = append(sk, skSoChuaDoc(b.nguoi, n))
			}
		}
		p.phat.Phat(ctx, nspThongBao, sk...)
	}
}

// emailDungDuoc: bỏ địa chỉ trống, dài hơn cột to_email, và địa chỉ giả của tài khoản đã
// ẩn danh hoá.
func emailDungDuoc(email string) bool {
	return strings.TrimSpace(email) != "" && utf8.RuneCountInString(email) <= 320 &&
		!(strings.HasPrefix(email, "deleted-") && strings.HasSuffix(email, "@anonymized.local"))
}

// jsonDoi: metadata chỉ có giá trị chuỗi.
func jsonDoi(d realtime.Doi) []byte {
	b := []byte{'{'}
	for i, c := range d {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(jsjson.AppendChuoi(b, c.Khoa), ':')
		b = jsjson.AppendChuoi(b, c.GiaTri.(string))
	}
	return append(b, '}')
}

// giaTriJS đổi giá trị JSON thành giá trị realtime.Cap mã hoá được.
func giaTriJS(v jsbody.Value) any {
	switch v.Kieu() {
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuSo:
		return v.So()
	case jsbody.KieuChuoi:
		return v.ChuoiUTF8()
	case jsbody.KieuMang:
		ra := []any{}
		for _, x := range v.Mang() {
			ra = append(ra, giaTriJS(x))
		}
		return ra
	case jsbody.KieuObject:
		ra := realtime.Doi{}
		for k, x := range v.CacCap() {
			ra = append(ra, realtime.Cap{Khoa: k, GiaTri: giaTriJS(x)})
		}
		return ra
	}
	return nil
}

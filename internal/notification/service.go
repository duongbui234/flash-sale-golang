package notification

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/notification/internal/notificationdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// dichVu port notification.service.ts và notification-preference.service.ts.
type dichVu struct {
	db   *pgxpool.Pool
	phat phat
	han  pg.HanTx
	now  func() time.Time
	log  *slog.Logger
}

// lucGhi: cột là timestamp(3) và Postgres làm tròn, còn Date của JS cắt ở mili giây.
func lucGhi(now func() time.Time) time.Time { return now().UTC().Truncate(time.Millisecond) }

func (s *dichVu) q() *notificationdb.Queries { return notificationdb.New(s.db) }

func (s *dichVu) DanhSach(ctx context.Context, uid uuid.UUID, l boLoc) (*trang, error) {
	p := notificationdb.DanhSachThongBaoParams{UserID: uid, ChiChuaDoc: l.chuaDoc, SoDong: l.gioiHan + 1}
	if l.conTro != "" {
		c, err := uuid.Parse(l.conTro)
		if err != nil {
			return nil, err
		}
		p.ConTro, p.Bo = &c, 1
	}
	ds, err := s.q().DanhSachThongBao(ctx, p)
	if err != nil {
		return nil, err
	}
	conNua := len(ds) > int(l.gioiHan)
	if conNua {
		ds = ds[:l.gioiHan]
	}
	t := &trang{Items: make([]ThongBao, len(ds))}
	for i, d := range ds {
		if t.Items[i], err = thongBaoTu(d); err != nil {
			return nil, err
		}
	}
	if conNua {
		c := ds[len(ds)-1].ID.String()
		t.NextCursor = &c
	}
	t.UnreadCount, err = s.q().SoChuaDoc(ctx, uid)
	return t, err
}

func thongBaoTu(d notificationdb.DanhSachThongBaoRow) (ThongBao, error) {
	meta, err := jsjson.Normalize(d.Metadata)
	if err != nil {
		return ThongBao{}, err
	}
	t := ThongBao{ID: d.ID, UserID: d.UserID, Type: d.Type, Title: d.Title, Body: d.Body, Metadata: meta, IsRead: d.IsRead,
		CreatedAt: httpx.NewTime(d.CreatedAt), EventID: d.EventID}
	if d.ReadAt != nil {
		x := httpx.NewTime(*d.ReadAt)
		t.ReadAt = &x
	}
	return t, nil
}

func (s *dichVu) SoChuaDoc(ctx context.Context, uid uuid.UUID) (int64, error) {
	return s.q().SoChuaDoc(ctx, uid)
}

// DocMot đánh dấu đã đọc; đọc lại dòng đã đọc vẫn phát sự kiện. chu là id đúng chữ khách
// gửi, đi vào sự kiện.
func (s *dichVu) DocMot(ctx context.Context, uid, id uuid.UUID, chu string) error {
	n, err := s.q().DocMot(ctx, notificationdb.DocMotParams{Luc: lucGhi(s.now), ID: id, UserID: uid})
	if err != nil {
		return err
	}
	if n == 0 {
		co, err := s.q().CoThongBao(ctx, notificationdb.CoThongBaoParams{ID: id, UserID: uid})
		if err != nil {
			return err
		}
		if !co {
			return errKhongThay
		}
	}
	con, err := s.q().SoChuaDoc(ctx, uid)
	if err != nil {
		s.phat.Phat(ctx, nspThongBao, skDaDoc(uid.String(), chu)) // Nest phát trước khi đếm
		return err
	}
	s.phat.Phat(ctx, nspThongBao, skDaDoc(uid.String(), chu), skSoChuaDoc(uid.String(), con))
	return nil
}

func (s *dichVu) DocHet(ctx context.Context, uid uuid.UUID) (int64, error) {
	n, err := s.q().DocHet(ctx, notificationdb.DocHetParams{Luc: lucGhi(s.now), UserID: uid})
	if err != nil {
		return 0, err
	}
	s.phat.Phat(ctx, nspThongBao, skSoChuaDoc(uid.String(), 0))
	return n, nil
}

// TuyChonCua trả đủ 17 × 3 ô; isDefault = không có dòng riêng, kể cả khi dòng đó trùng
// mặc định.
func (s *dichVu) TuyChonCua(ctx context.Context, uid uuid.UUID) ([]TuyChon, error) {
	ds, err := s.q().TuyChonDaDat(ctx, uid)
	if err != nil {
		return nil, err
	}
	dat := make(map[string]bool, len(ds))
	for _, d := range ds {
		dat[khoaTuyChon(d.Type, d.Channel)] = d.Enabled
	}
	ra := make([]TuyChon, 0, len(loaiTatCa)*len(kenhTatCa))
	for _, l := range loaiTatCa {
		for _, k := range kenhTatCa {
			bat, co := dat[khoaTuyChon(l, k)]
			if !co {
				bat = macDinhBat(l, k)
			}
			ra = append(ra, TuyChon{Type: l, Channel: k, Enabled: bat, IsDefault: !co})
		}
	}
	return ra, nil
}

func khoaTuyChon(loai, kenh string) string { return loai + ":" + kenh }

// SuaTuyChon: ô bằng mặc định thì xoá dòng, khác thì ghi. Nest làm từng phần tử một nên
// phần tử sau đè phần tử trước cùng ô; ở đây gộp trước rồi ghi hai câu.
func (s *dichVu) SuaTuyChon(ctx context.Context, uid uuid.UUID, ds []tuyChon) error {
	cuoi := make(map[string]tuyChon, len(ds))
	for _, d := range ds {
		cuoi[khoaTuyChon(d.loai, d.kenh)] = d
	}
	if len(cuoi) == 0 {
		return nil
	}
	xoa := notificationdb.XoaTuyChonParams{UserID: uid, Khoa: []string{}}
	ghi := notificationdb.GhiTuyChonParams{UserID: uid, Luc: lucGhi(s.now)}
	for k, d := range cuoi {
		if d.bat == macDinhBat(d.loai, d.kenh) {
			xoa.Khoa = append(xoa.Khoa, k)
			continue
		}
		ghi.Loai, ghi.Kenh, ghi.Bat = append(ghi.Loai, d.loai), append(ghi.Kenh, d.kenh), append(ghi.Bat, d.bat)
	}
	return s.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := notificationdb.New(tx)
		if len(xoa.Khoa) > 0 {
			if err := q.XoaTuyChon(ctx, xoa); err != nil {
				return err
			}
		}
		if len(ghi.Loai) == 0 {
			return nil
		}
		return q.GhiTuyChon(ctx, ghi)
	})
}

func (s *dichVu) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, s.db, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

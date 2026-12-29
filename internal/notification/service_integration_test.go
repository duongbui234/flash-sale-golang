package notification

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

func (b *bo) svc() *dichVu {
	return &dichVu{db: b.pool, phat: b.phat, han: pg.HanTxTheoEnv("test"), now: b.now, log: b.log()}
}

// themDong: n dòng ORDER_PAID của uid, ba dòng liền nhau trùng created_at; dòng thứ i đã đọc
// khi i chia hết cho chia (0 ⇒ chưa dòng nào đọc).
func (b *bo) themDong(uid uuid.UUID, tu, n, chia int) {
	b.chay(`INSERT INTO platform.notifications (id, user_id, type, title, body, is_read, created_at, event_id)
	SELECT ('01900000-0000-7000-8000-' || lpad(i::text, 12, '0'))::uuid, $1, 'ORDER_PAID', 'T' || i, 'B',
	       $4::int > 0 AND i % NULLIF($4::int, 0) = 0, TIMESTAMP '2026-11-10' + (i / 3) * INTERVAL '1 second', 'ev-' || i
	FROM generate_series($2::int, $2::int + $3::int - 1) i`, uid, tu, n, chia)
}

func cacID(t *trang) []uuid.UUID {
	ds := make([]uuid.UUID, len(t.Items))
	for i, x := range t.Items {
		ds[i] = x.ID
	}
	return ds
}

// Đi hết các trang ra đủ mọi dòng, mới trước cũ sau, không sót không lặp dù created_at trùng.
func TestDanhSach_PhanTrang(t *testing.T) {
	b := moBo(t)
	b.themDong(nguoi(1), 1, 40, 4)
	b.themDong(nguoi(2), 101, 5, 0)
	for _, chuaDoc := range []bool{false, true} {
		var muon, co []uuid.UUID
		for i := 40; i >= 1; i-- {
			if !chuaDoc || i%4 != 0 {
				muon = append(muon, ma(i))
			}
		}
		l := boLoc{gioiHan: 7, chuaDoc: chuaDoc}
		for {
			tr, err := b.svc().DanhSach(context.Background(), nguoi(1), l)
			if err != nil {
				t.Fatal(err)
			}
			if tr.UnreadCount != 30 {
				t.Fatalf("unreadCount %d, muốn 30", tr.UnreadCount)
			}
			co = append(co, cacID(tr)...)
			if tr.NextCursor == nil {
				break
			}
			if *tr.NextCursor != tr.Items[len(tr.Items)-1].ID.String() || len(tr.Items) != 7 {
				t.Fatalf("nextCursor %s, %d dòng", *tr.NextCursor, len(tr.Items))
			}
			l.conTro = *tr.NextCursor
		}
		if !slices.Equal(co, muon) {
			t.Errorf("chuaDoc=%v: %v\nmuốn %v", chuaDoc, co, muon)
		}
	}
}

// NB-199: con trỏ bị lọc khỏi danh sách (đã đọc, hay của người khác) thì bước bỏ một dòng
// của Prisma rơi vào dòng thật đầu tiên. Go giữ nguyên.
func TestDanhSach_ConTroDaDoc_BoSotMotDong(t *testing.T) {
	b := moBo(t)
	b.themDong(nguoi(1), 1, 10, 4)
	b.themDong(nguoi(2), 101, 1, 0)
	ctx := context.Background()
	tr, err := b.svc().DanhSach(ctx, nguoi(1), boLoc{gioiHan: 2, chuaDoc: true, conTro: ma(8).String()})
	if err != nil {
		t.Fatal(err)
	}
	if co := cacID(tr); !slices.Equal(co, []uuid.UUID{ma(6), ma(5)}) {
		t.Errorf("sau con trỏ 8 (đã đọc): %v, muốn bỏ 7, trả 6, 5", co)
	}
	if tr, err = b.svc().DanhSach(ctx, nguoi(1), boLoc{gioiHan: 1, conTro: ma(101).String()}); err != nil {
		t.Fatal(err)
	}
	if co := cacID(tr); !slices.Equal(co, []uuid.UUID{ma(9)}) {
		t.Errorf("con trỏ của người khác: %v, muốn bỏ 10, trả 9", co)
	}
	if tr, err = b.svc().DanhSach(ctx, nguoi(1), boLoc{gioiHan: 1, conTro: ma(999).String()}); err != nil || len(tr.Items) != 0 || tr.Items == nil {
		t.Errorf("con trỏ không tồn tại: %+v, %v; muốn mảng rỗng", tr, err)
	}
}

func TestDocMot_DocXong_PhatHaiSuKien(t *testing.T) {
	b := moBo(t)
	b.themDong(nguoi(1), 1, 3, 0)
	id := uuid.MustParse("0190000a-0000-7000-8000-00000000000a")
	b.chay(`UPDATE platform.notifications SET id = $1 WHERE id = $2`, id, ma(2))
	chu := "0190000A-0000-7000-8000-00000000000A"
	muon := []string{"user:" + nguoi(1).String() + " notification:read {id:" + chu + "}", "user:" + nguoi(1).String() + " notification:unread-count {count:2}"}
	if err := b.svc().DocMot(context.Background(), nguoi(1), id, chu); err != nil {
		t.Fatal(err)
	}
	if co := b.phat.lay(); !slices.Equal(co, muon) {
		t.Errorf("sự kiện %q\nmuốn %q", co, muon)
	}
	dong := `SELECT is_read, read_at FROM platform.notifications WHERE id = $1`
	luc := b.dong(dong, id)
	if !slices.Equal(luc, []string{"true|2026-11-14 03:04:05.678 +0000 UTC"}) {
		t.Errorf("dòng %q", luc)
	}
	// Đọc lại: vẫn 204, vẫn phát, giờ đọc giữ nguyên.
	b.luc = b.luc.Add(1e9)
	if err := b.svc().DocMot(context.Background(), nguoi(1), id, chu); err != nil {
		t.Fatal(err)
	}
	if co := b.phat.lay(); !slices.Equal(co, muon) || !slices.Equal(b.dong(dong, id), luc) {
		t.Errorf("đọc lại: sự kiện %q, dòng %q", co, b.dong(dong, id))
	}
}

func TestDocMot_KhongPhaiCuaMinh_404KhongPhat(t *testing.T) {
	b := moBo(t)
	b.themDong(nguoi(1), 1, 1, 0)
	for _, id := range []uuid.UUID{ma(1), ma(99)} {
		err := b.svc().DocMot(context.Background(), nguoi(2), id, id.String())
		if th := httpx.ThanLoiTu(err); !errors.Is(err, httpx.ErrNotFound) || th.Msg != "Notification not found" || th.Status != 404 {
			t.Errorf("%s: %v ⇒ %+v", id, err, th)
		}
	}
	if co := b.phat.lay(); len(co) != 0 {
		t.Errorf("không được phát: %q", co)
	}
	if co := b.dong(`SELECT is_read FROM platform.notifications`); !slices.Equal(co, []string{"false"}) {
		t.Errorf("dòng của người khác bị đổi: %q", co)
	}
}

func TestDocHet_ChiCuaMinh(t *testing.T) {
	b := moBo(t)
	b.themDong(nguoi(1), 1, 8, 4)
	b.themDong(nguoi(2), 101, 2, 0)
	n, err := b.svc().DocHet(context.Background(), nguoi(1))
	if err != nil || n != 6 {
		t.Fatalf("%d, %v; muốn 6", n, err)
	}
	if co := b.phat.lay(); !slices.Equal(co, []string{"user:" + nguoi(1).String() + " notification:unread-count {count:0}"}) {
		t.Errorf("sự kiện %q", co)
	}
	for uid, want := range map[uuid.UUID]int64{nguoi(1): 0, nguoi(2): 2} {
		if n, err := b.svc().SoChuaDoc(context.Background(), uid); err != nil || n != want {
			t.Errorf("còn chưa đọc của %s: %d, %v; muốn %d", uid, n, err, want)
		}
	}
}

// Bằng mặc định thì xoá dòng, khác thì ghi; phần tử sau đè phần tử trước cùng khoá.
func TestTuyChon_SuaRoiXem(t *testing.T) {
	b := moBo(t)
	ctx := context.Background()
	b.chay(`INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at) VALUES
	 ($1, 'ORDER_PLACED', 'EMAIL', false, '2026-01-01'), ($1, 'ORDER_SHIPPED', 'EMAIL', false, '2026-01-01'),
	 ($1, 'REFUND_APPROVED', 'EMAIL', false, '2026-01-01'), ($2, 'ORDER_PLACED', 'EMAIL', false, '2026-01-01')`, nguoi(1), nguoi(2))
	err := b.svc().SuaTuyChon(ctx, nguoi(1), []tuyChon{
		{"ORDER_PLACED", kenhEmail, true},       // về mặc định ⇒ xoá
		{"ORDER_SHIPPED", kenhEmail, false},     // vẫn khác mặc định ⇒ ghi lại
		{"REVIEW_REMINDER", kenhEmail, true},    // mặc định tắt ⇒ ghi
		{"REVIEW_REMINDER", kenhTrongApp, true}, // bằng mặc định, chưa có dòng
		{"ORDER_PAID", kenhSocket, false}, {"ORDER_PAID", kenhSocket, true},
		{"ORDER_PAID", kenhEmail, true}, {"ORDER_PAID", kenhEmail, false},
	})
	if err != nil {
		t.Fatal(err)
	}
	co := b.dong(`SELECT type::text, channel::text, enabled, updated_at::text FROM platform.notification_preferences WHERE user_id = $1 ORDER BY 1, 2`, nguoi(1))
	muon := []string{"ORDER_PAID|EMAIL|false|2026-11-14 03:04:05.678", "ORDER_SHIPPED|EMAIL|false|2026-11-14 03:04:05.678",
		"REFUND_APPROVED|EMAIL|false|2026-01-01 00:00:00", "REVIEW_REMINDER|EMAIL|true|2026-11-14 03:04:05.678"}
	if !slices.Equal(co, muon) {
		t.Errorf("bảng %q\nmuốn %q", co, muon)
	}
	if n := b.dong(`SELECT count(*) FROM platform.notification_preferences WHERE user_id = $1`, nguoi(2)); n[0] != "1" {
		t.Errorf("tuỳ chọn của người khác bị đụng: %s", n)
	}
	ds, err := b.svc().TuyChonCua(ctx, nguoi(1))
	if err != nil || len(ds) != 51 || ds[0] != (TuyChon{"ORDER_PLACED", kenhTrongApp, true, true}) || ds[50] != (TuyChon{"REVIEW_FLAGGED_ADMIN", kenhSocket, true, true}) {
		t.Fatalf("%d ô, %v: %+v", len(ds), err, ds)
	}
	khac := map[string]bool{"ORDER_PAID/EMAIL": false, "ORDER_SHIPPED/EMAIL": false, "REFUND_APPROVED/EMAIL": false, "REVIEW_REMINDER/EMAIL": true}
	for _, o := range ds {
		if bat, co := khac[o.Type+"/"+o.Channel]; co != !o.IsDefault || co && bat != o.Enabled || !co && o.Enabled != macDinhBat(o.Type, o.Channel) {
			t.Errorf("ô %+v", o)
		}
	}
	if err := b.svc().SuaTuyChon(ctx, nguoi(3), nil); err != nil {
		t.Errorf("không có phần tử nào: %v", err)
	}
}

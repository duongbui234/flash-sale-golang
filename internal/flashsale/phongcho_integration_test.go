package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

func (b *bo) hang(now func() time.Time) *muaHang {
	return &muaHang{rdb: b.rdb, now: now, log: slog.New(slog.DiscardHandler)}
}

// cauHinhHang đặt flash:campaign:{cd} như lúc mở bán: lô 3, nhịp 1000 ms.
func (b *bo) cauHinhHang(cd, trangThai string, mo, ket time.Time) {
	b.t.Helper()
	than := fmt.Sprintf(`{"status":%q,"startTime":%q,"endTime":%q,"maxUserPerSku":2,"queueBatchSize":3,"queueIntervalMs":1000}`,
		trangThai, httpx.ChuoiISO(mo), httpx.ChuoiISO(ket))
	if err := b.rdb.Set(context.Background(), appredis.Keys.FlashCampaign(cd), than, 0).Err(); err != nil {
		b.t.Fatal(err)
	}
}

// muonLoi kiểm lỗi nghiệp vụ: nhóm status, mã, câu và các trường kèm theo.
func muonLoi(t *testing.T, ten string, err, nhom error, ma, msg, chiTiet string) {
	t.Helper()
	var l loi
	if !errors.As(err, &l) {
		t.Errorf("%s: %v không phải lỗi nghiệp vụ", ten, err)
		return
	}
	ct := ""
	for _, c := range l.chiTiet {
		ct += c.Key + "=" + string(c.GiaTri) + ";"
	}
	if l.loai != nhom || l.ma != ma || l.msg != msg || ct != chiTiet {
		t.Errorf("%s: (%v, %s, %q, %q)", ten, l.loai, l.ma, l.msg, ct)
	}
}

func TestVaoHang(t *testing.T) {
	b, ctx := moBo(t), context.Background()
	gio := gioThu
	s := b.hang(func() time.Time { return gio })
	cd := uuid.NewString()
	mo, ket := gioThu.Add(-time.Hour), gioThu.Add(time.Hour)
	u := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}

	_, err := s.VaoHang(ctx, cd, u[0])
	muonLoi(t, "không cấu hình", err, httpx.ErrNotFound, "FLASH_SALE_CAMPAIGN_NOT_FOUND",
		"Không tìm thấy chiến dịch "+cd, `campaignIdOrSlug="`+cd+`";`)

	for _, tt := range []string{"SCHEDULED", "PRE_WARMING", "ENDED"} {
		b.cauHinhHang(cd, tt, mo, ket)
		_, err = s.VaoHang(ctx, cd, u[0])
		muonLoi(t, tt, err, httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_NOT_ACTIVE",
			"Chiến dịch đang ở trạng thái "+tt+", không thể thực hiện thao tác này", `currentStatus="`+tt+`";`)
	}

	b.cauHinhHang(cd, "ACTIVE", gioThu, gioThu.Add(time.Second))
	gio = gioThu.Add(-time.Millisecond)
	_, err = s.VaoHang(ctx, cd, u[0])
	muonLoi(t, "trước giờ", err, httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_TIME_BOUND", "Chiến dịch chưa bắt đầu", `reason="BEFORE_START";`)
	gio = gioThu.Add(time.Second)
	_, err = s.VaoHang(ctx, cd, u[0])
	muonLoi(t, "đúng giờ kết thúc", err, httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_TIME_BOUND", "Chiến dịch đã kết thúc", `reason="AFTER_END";`)
	if n := b.rdb.ZCard(ctx, appredis.Keys.FlashQueue(cd)).Val(); n != 0 {
		t.Fatalf("bị từ chối mà hàng có %d người", n)
	}

	// Đúng giờ mở và 1 ms trước giờ đóng đều vào được.
	b.cauHinhHang(cd, "ACTIVE", mo, ket)
	vao := func(uid uuid.UUID, luc time.Time) ViTri {
		t.Helper()
		gio = luc
		v, err := s.VaoHang(ctx, cd, uid)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for i, muon := range []ViTri{{1, 1}, {2, 1}, {3, 1}, {4, 2}} {
		luc := mo.Add(time.Duration(i) * time.Millisecond)
		if i == 3 {
			luc = ket.Add(-time.Millisecond)
		}
		if got := vao(u[i], luc); got != muon {
			t.Errorf("người %d: %+v, muốn %+v", i+1, got, muon)
		}
	}
	// Vào lần hai giữ nguyên chỗ cũ (ZADD NX).
	if got := vao(u[0], ket.Add(-time.Millisecond)); got != (ViTri{1, 1}) {
		t.Errorf("vào lần hai: %+v", got)
	}
	if diem := b.rdb.ZScore(ctx, appredis.Keys.FlashQueue(cd), u[0].String()).Val(); diem != float64(mo.UnixMilli()) {
		t.Errorf("điểm %v, muốn %v", diem, mo.UnixMilli())
	}
	if ttl := b.rdb.PTTL(ctx, appredis.Keys.FlashQueue(cd)).Val(); ttl != -1 {
		t.Errorf("hàng có hạn %v", ttl)
	}
}

// rutNgay gọi mất người vừa xếp hàng, giữa ZADD và ZRANK.
type rutNgay struct{ rdb *goredis.Client }

func (rutNgay) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h rutNgay) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, c goredis.Cmder) error {
		err := next(ctx, c)
		if c.Name() == "zadd" {
			h.rdb.ZPopMin(ctx, c.Args()[1].(string))
		}
		return err
	}
}
func (rutNgay) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func TestVaoHang_BiGoiGiuaChung(t *testing.T) {
	b := moBo(t)
	cd := uuid.NewString()
	b.cauHinhHang(cd, "ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour))
	rieng := goredis.NewClient(b.rdb.Options())
	t.Cleanup(func() { _ = rieng.Close() })
	rieng.AddHook(rutNgay{b.rdb})
	s := &muaHang{rdb: rieng, now: func() time.Time { return gioThu }, log: slog.New(slog.DiscardHandler)}
	_, err := s.VaoHang(context.Background(), cd, uuid.New())
	muonLoi(t, "bị gọi ngay", err, httpx.ErrBadRequest, "FLASH_SALE_QUEUE_RACE",
		"Bạn đã được gọi vào checkout. Vui lòng kiểm tra thông báo.", "")
}

func TestViTri(t *testing.T) {
	b, ctx := moBo(t), context.Background()
	s := b.hang(func() time.Time { return gioThu })
	cd, uid := uuid.NewString(), uuid.New()
	doc := func() string {
		t.Helper()
		v, err := s.ViTri(ctx, cd, uid)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	muon := func(ten, want string) {
		t.Helper()
		if got := doc(); got != want {
			t.Errorf("%s: %s, muốn %s", ten, got, want)
		}
	}
	muon("chưa vào", `{"status":"NOT_IN_QUEUE"}`)
	b.rdb.Set(ctx, appredis.Keys.FlashCheckout(cd, uid.String()), "1", time.Minute)
	muon("có vé", `{"status":"CHECKOUT_READY"}`)
	// Đang đứng trong hàng thì vé không được hỏi tới.
	b.xep(uuid.MustParse(cd), "a", "b", "c", uid.String())
	muon("mất cấu hình", `{"status":"IN_QUEUE","position":4,"estimatedWaitSeconds":20}`)
	// Trạng thái và giờ không ảnh hưởng câu trả lời.
	b.cauHinhHang(cd, "ENDED", gioThu.Add(-2*time.Hour), gioThu.Add(-time.Hour))
	muon("có cấu hình", `{"status":"IN_QUEUE","position":4,"estimatedWaitSeconds":2}`)
}

// Bảng tính bằng công thức estimateWait của Nest trên Node v24.15.0.
func TestUocCho_KhopNode(t *testing.T) {
	for _, c := range []struct {
		viTri    int64
		lo, nhip int32
		muon     int64
	}{
		{1, 3, 1000, 1}, {3, 3, 1000, 1}, {4, 3, 1000, 2}, {121, 50, 1500, 5}, {2, 0, 5000, 10},
		{1, 1000, 60000, 60}, {1000001, 1000, 1001, 1003}, {7, 2, 1001, 5}, {100000, 1, 60000, 6000000},
	} {
		if got := uocCho(c.viTri, c.lo, c.nhip); got != c.muon {
			t.Errorf("uocCho(%d, %d, %d) = %d, Node %d", c.viTri, c.lo, c.nhip, got, c.muon)
		}
	}
}

// Người vào hàng bằng VaoHang được lịch thật phát vé: cùng khoá hàng, cùng khoá vé.
// Đang giữ vé vẫn vào lại phòng chờ được và được phát thêm vé (NB-181).
func TestVaoHang_DangGiuVe(t *testing.T) {
	b, ctx := moBo(t), context.Background()
	s := b.hang(func() time.Time { return gioThu })
	cd, uid := uuid.New(), uuid.New()
	b.cauHinhHang(cd.String(), "ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour))
	for luot := int64(1); luot <= 2; luot++ {
		if v, err := s.VaoHang(ctx, cd.String(), uid); err != nil || v != (ViTri{1, 1}) {
			t.Fatalf("lượt %d: %+v, %v", luot, v, err)
		}
		if n, err := b.lich().PhatVe(ctx, cd, luot); err != nil || n != 1 {
			t.Fatalf("lượt %d: phát %d vé, %v", luot, n, err)
		}
	}
	if n := b.phat.dem("user:" + uid.String() + " checkout_ready "); n != 2 {
		t.Errorf("checkout_ready: %v", b.phat.lay())
	}
}

func TestHang_GoVaNhipPhatVe(t *testing.T) {
	b, ctx := moBo(t), context.Background()
	s := b.hang(func() time.Time { return gioThu })
	cd := uuid.New()
	b.cauHinhHang(cd.String(), "ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour))
	uid := uuid.New()
	if v, err := s.VaoHang(ctx, cd.String(), uid); err != nil || v != (ViTri{1, 1}) {
		t.Fatalf("%+v, %v", v, err)
	}
	if n, err := b.lich().PhatVe(ctx, cd, 1); err != nil || n != 1 {
		t.Fatalf("phát %d vé, %v", n, err)
	}
	v, err := s.ViTri(ctx, cd.String(), uid)
	if err != nil || v.Status != "CHECKOUT_READY" || v.Position != nil || v.ChoGiay != nil {
		t.Fatalf("%+v, %v", v, err)
	}
	if n := b.phat.dem("user:" + uid.String() + " checkout_ready "); n != 1 {
		t.Errorf("checkout_ready: %v", b.phat.lay())
	}
}

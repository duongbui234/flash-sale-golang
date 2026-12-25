package payment

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

// ipnGia ghi giờ và thân mỗi lượt gọi webhook; loi là số lượt đầu bị lỗi.
type ipnGia struct {
	loi  int
	tre  time.Duration
	luc  []time.Duration
	than []jsbody.Value
	goc  time.Time
}

func (g *ipnGia) XuLy(_ context.Context, cong string, than jsbody.Value) (TraLoi, error) {
	if cong != "MOCK" {
		return TraLoi{}, errors.New("cổng lạ " + cong)
	}
	g.luc, g.than = append(g.luc, time.Since(g.goc)), append(g.than, than)
	time.Sleep(g.tre)
	if len(g.luc) <= g.loi {
		return TraLoi{}, errors.New("DB sập")
	}
	return traXong, nil
}

func tuDongThu(g *ipnGia, tre time.Duration, tyLeHong float64) *mockTuDong {
	g.goc = time.Now()
	return &mockTuDong{wh: g, cong: provider.Mock{BiMat: bmMock}, tre: tre, tyLeHong: tyLeHong, ngauNhien: func() float64 { return 0.5 },
		now: dongHoThu, log: logRong, hen: map[uuid.UUID]*time.Timer{}}
}

func soGiay(ds []time.Duration, muon ...float64) bool {
	if len(ds) != len(muon) {
		return false
	}
	for i, d := range ds {
		if d.Seconds() != muon[i] {
			return false
		}
	}
	return true
}

func TestMockTuDong_GuiDungHenMotLan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, id := &ipnGia{}, uuid.New()
		m := tuDongThu(g, 3*time.Second, 0)
		m.Hen(id, "250000.5", "MOCK-1")
		m.Hen(id, "250000.5", "MOCK-2") // jobId trùng: bỏ
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if !soGiay(g.luc, 3) {
			t.Fatalf("gọi lúc %v, muốn một lần sau 3 s", g.luc)
		}
		kq, err := provider.Mock{BiMat: bmMock}.DocIPN(g.than[0])
		if err != nil || !kq.HopLe || !kq.ThanhCong || kq.PaymentID.ChuoiUTF8() != id.String() || kq.MaGD.ChuoiUTF8() != "MOCK-1" || kq.SoTien != "250000.5" {
			t.Errorf("IPN %s: %+v, %v", g.than[0].JSON(), kq, err)
		}
		m.Hen(id, "1", "MOCK-3") // lượt trước đã xong
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if len(g.luc) != 2 {
			t.Errorf("hẹn lại sau khi xong: %d lượt", len(g.luc))
		}
	})
}

func TestMockTuDong_ThuLai(t *testing.T) {
	for _, c := range []struct {
		loi  int
		muon []float64
	}{{2, []float64{0, 1, 3}}, {9, []float64{0, 1, 3}}} {
		synctest.Test(t, func(t *testing.T) {
			g := &ipnGia{loi: c.loi}
			m := tuDongThu(g, 0, 0)
			m.Hen(uuid.New(), "1", "MOCK-1")
			time.Sleep(time.Minute)
			synctest.Wait()
			if !soGiay(g.luc, c.muon...) {
				t.Errorf("lỗi %d lượt đầu: gọi lúc %v, muốn %v", c.loi, g.luc, c.muon)
			}
		})
	}
}

func TestMockTuDong_TyLeHong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &ipnGia{}
		m := tuDongThu(g, 0, 1)
		m.Hen(uuid.New(), "1", "MOCK-1")
		if err := m.Cho(t.Context()); err != nil {
			t.Fatal(err)
		}
		kq, err := provider.Mock{BiMat: bmMock}.DocIPN(g.than[0])
		if err != nil || !kq.HopLe || kq.ThanhCong || kq.Ma.ChuoiUTF8() != "24" {
			t.Errorf("%s: %+v, %v", g.than[0].JSON(), kq, err)
		}
	})
}

// Tắt máy: huỷ hẹn chưa tới, chờ lượt đang chạy, nhưng không quá hạn của ctx.
func TestMockTuDong_Cho(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &ipnGia{}
		m := tuDongThu(g, 3*time.Second, 0)
		m.Hen(uuid.New(), "1", "MOCK-1")
		if err := m.Cho(t.Context()); err != nil || time.Since(g.goc) != 0 {
			t.Errorf("hẹn chưa tới: %v sau %v", err, time.Since(g.goc))
		}
		time.Sleep(time.Minute)
		if len(g.luc) != 0 {
			t.Error("hẹn đã huỷ vẫn chạy")
		}

		g = &ipnGia{tre: 2 * time.Second}
		m = tuDongThu(g, 0, 0)
		m.Hen(uuid.New(), "1", "MOCK-1")
		synctest.Wait()
		ctx, huy := context.WithTimeout(t.Context(), time.Second)
		defer huy()
		if err := m.Cho(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("quá hạn: %v", err)
		}
		if err := m.Cho(t.Context()); err != nil || time.Since(g.goc) != 2*time.Second {
			t.Errorf("lượt đang chạy: %v sau %v, muốn 2 s", err, time.Since(g.goc))
		}
	})
}

// panicRoiXong panic ở lượt đầu, lượt sau xử lý được.
type panicRoiXong struct{ ipnGia }

func (g *panicRoiXong) XuLy(ctx context.Context, cong string, than jsbody.Value) (TraLoi, error) {
	tl, err := g.ipnGia.XuLy(ctx, cong, than)
	if len(g.luc) == 1 {
		panic("hỏng thử")
	}
	return tl, err
}

// Panic trong hẹn giờ là một lượt hỏng: thử lại, không làm sập tiến trình, và
// tắt máy không chờ mãi.
func TestMockTuDong_Panic_ThuLai(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &panicRoiXong{}
		m := tuDongThu(&g.ipnGia, 0, 0)
		m.wh = g
		m.Hen(uuid.New(), "1", "MOCK-1")
		if err := m.Cho(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !soGiay(g.luc, 0, 1) {
			t.Errorf("gọi lúc %v, muốn 0 s rồi 1 s", g.luc)
		}
		if len(m.hen) != 0 {
			t.Errorf("còn %d hẹn", len(m.hen))
		}
	})
}

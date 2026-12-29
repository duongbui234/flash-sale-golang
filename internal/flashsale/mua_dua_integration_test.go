package flashsale

// Dồn dập (spec SP5 §8): mọi người mua cùng lúc, và mua đúng lúc lịch kết thúc
// chiến dịch. Đo bằng số đơn, số suất và tổng ba ngăn kho.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// soDonKhac cho mỗi đơn một số riêng: order_number là UNIQUE.
func (m *banThu) soDonKhac() {
	var dem atomic.Uint32
	m.s.ngau3 = func() [3]byte {
		n := dem.Add(1)
		return [3]byte{byte(n >> 16), byte(n >> 8), byte(n)}
	}
}

// ketQuaMua gom một lượt: "ok" hay mã lỗi nghiệp vụ; lỗi khác (500) giữ nguyên văn.
func ketQuaMua(err error) string {
	var l loi
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &l) && l.loai != errTaoDon:
		return l.ma
	}
	return "500: " + err.Error()
}

func dongThoi[T any](ds []T, f func(T)) {
	var wg sync.WaitGroup
	for _, x := range ds {
		wg.Go(func() { f(x) })
	}
	wg.Wait()
}

func (m *banThu) donCua(cd uuid.UUID) (n int) {
	m.t.Helper()
	m.b.quet(`SELECT coalesce(sum(i.quantity), 0)::int FROM trading.order_items i JOIN trading.orders o ON o.id = i.order_id
		WHERE i.sku_info->>'campaignId' = $1::text AND o.status <> 'CANCELLED'`, []any{cd.String()}, &n)
	return n
}

func TestMua_200Nguoi50Suat(t *testing.T) {
	const soNguoi, soSuat = 200, 50
	m := moMua(t)
	m.soDonKhac()
	ctx := context.Background()
	lich := m.b.lich()
	nguoi := make([]uuid.UUID, soNguoi)
	for i := range nguoi {
		nguoi[i] = m.b.nguoi()
	}
	for vong := range 20 {
		sku := m.b.sku(100)
		cd := m.b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour), soSuat, sku)
		than := fmt.Sprintf(`{"status":"ACTIVE","startTime":%q,"endTime":%q,"maxUserPerSku":2,"queueBatchSize":%d,"queueIntervalMs":1000}`,
			httpx.ChuoiISO(gioThu.Add(-time.Hour)), httpx.ChuoiISO(gioThu.Add(time.Hour)), soNguoi)
		m.dat(appredis.Keys.FlashCampaign(cd.String()), than)
		m.dat(appredis.Keys.FlashStock(cd.String(), sku.String()), fmt.Sprint(soSuat))
		dongThoi(nguoi, func(u uuid.UUID) {
			if _, err := m.s.VaoHang(ctx, cd.String(), u); err != nil {
				t.Error(err)
			}
		})
		if n, err := lich.PhatVe(ctx, cd, 1); err != nil || n != soNguoi {
			t.Fatalf("vòng %d: phát %d vé, %v", vong, n, err)
		}
		var mu sync.Mutex
		dem := map[string]int{}
		dongThoi(nguoi, func(u uuid.UUID) {
			_, err := m.s.Mua(ctx, cd.String(), u, Mua{SkuID: sku.String(), SoLuong: 1})
			mu.Lock()
			defer mu.Unlock()
			dem[ketQuaMua(err)]++
		})
		if len(dem) != 2 || dem["ok"] != soSuat || dem["FLASH_SALE_OUT_OF_STOCK"] != soNguoi-soSuat {
			t.Fatalf("vòng %d: %v", vong, dem)
		}
		suat := m.doc(appredis.Keys.FlashStock(cd.String(), sku.String()))
		if don, kho, ban := m.donCua(cd), m.b.kho(sku), m.b.daBan(cd, sku); don != soSuat || kho != "50/0/50" || ban != soSuat || suat != "0" {
			t.Fatalf("vòng %d: %d đơn, kho %s, sold_count %d, suất Redis %s", vong, don, kho, ban, suat)
		}
	}
}

// Chiến dịch hết giờ theo đồng hồ của lịch trong lúc lượt mua đã qua phép kiểm giờ: số
// đã bán bằng số đơn, suất ế về kho, không đơn nào sinh ra sau khi đã đóng.
func TestMua_DungGioKetThuc(t *testing.T) {
	const soNguoi, soSuat = 20, 10
	m := moMua(t)
	m.soDonKhac()
	ctx := context.Background()
	lich := NewLich(m.b.deps(func() time.Time { return gioThu.Add(2 * time.Second) }))
	nguoi := make([]uuid.UUID, soNguoi)
	for i := range nguoi {
		nguoi[i] = m.b.nguoi()
	}
	tong := map[string]int{}
	// Người mua tới rải trong khoảng này. Máy chậm thì lệnh đóng luôn tới sau khi đã bán hết, nên
	// giãn dần cho tới khi thấy có người tới sau lúc đóng.
	rong := 25
	for vong := range 100 {
		if tong["FLASH_SALE_CAMPAIGN_NOT_FOUND"]+tong["FLASH_SALE_CAMPAIGN_NOT_ACTIVE"] == 0 {
			rong += 5
		}
		sku := m.b.sku(100)
		ket := gioThu.Add(time.Second)
		cd := m.b.chienDich("ACTIVE", gioThu.Add(-time.Hour), ket, soSuat, sku)
		m.b.cauHinhHang(cd.String(), "ACTIVE", gioThu.Add(-time.Hour), ket)
		m.dat(appredis.Keys.FlashStock(cd.String(), sku.String()), fmt.Sprint(soSuat))
		for _, u := range nguoi {
			m.dat(appredis.Keys.FlashCheckout(cd.String(), u.String()), "1")
		}
		var mu sync.Mutex
		dem := map[string]int{}
		tre := time.Duration(rand.IntN(25)) * time.Millisecond
		donLucDong := -1
		var wg sync.WaitGroup
		wg.Go(func() {
			time.Sleep(tre)
			// KetThuc bỏ qua chiến dịch đang bị lượt mua giữ (SKIP LOCKED): nhịp sau làm lại.
			for han := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
				lam, err := lich.KetThuc(ctx, cd)
				if lam && err == nil {
					break
				}
				if err != nil || time.Now().After(han) {
					t.Errorf("vòng %d: kết thúc %v %v", vong, lam, err)
					break
				}
			}
			donLucDong = m.donCua(cd)
		})
		dongThoi(nguoi, func(u uuid.UUID) {
			time.Sleep(time.Duration(rand.IntN(rong)) * time.Millisecond)
			_, err := m.s.Mua(ctx, cd.String(), u, Mua{SkuID: sku.String(), SoLuong: 1})
			mu.Lock()
			defer mu.Unlock()
			dem[ketQuaMua(err)]++
		})
		wg.Wait()
		for k, n := range dem {
			tong[k] += n
		}
		don := m.donCua(cd)
		var ton, giu, ban int
		m.b.quet(`SELECT flash_sale_stock, flash_sale_reserved, flash_sale_sold FROM catalog.inventories WHERE sku_id = $1`, []any{sku}, &ton, &giu, &ban)
		if don != donLucDong || dem["ok"] != don || m.b.daBan(cd, sku) != don || ban != don || giu != 0 || ton+giu+ban != 100 {
			t.Fatalf("vòng %d (trễ %v): %v; %d đơn (%d lúc đóng), sold_count %d, kho %d/%d/%d", vong, tre, dem, don, donLucDong,
				m.b.daBan(cd, sku), ton, giu, ban)
		}
		for k := range dem {
			if len(k) > 4 && k[:4] == "500:" {
				t.Fatalf("vòng %d: %v", vong, dem)
			}
		}
	}
	t.Logf("cộng 100 vòng, rải tới %d ms: %v", rong, tong)
	// Phải thấy cả hai phía của mốc đóng, không thì ca không đua gì.
	if tong["ok"] == 0 || tong["FLASH_SALE_CAMPAIGN_NOT_FOUND"]+tong["FLASH_SALE_CAMPAIGN_NOT_ACTIVE"] == 0 {
		t.Errorf("không đua: %v", tong)
	}
}

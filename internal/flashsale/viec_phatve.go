package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

const loiMoiMua = "Đến lượt bạn! Bạn có 5 phút để hoàn tất thanh toán."

// PhatVe gọi một lô người ra khỏi phòng chờ và phát cho mỗi người một vé mua 5 phút. Mỗi
// lượt chỉ một process làm. Port FlashSaleQueueService.processBatch, trừ việc gọi người và
// đặt vé là một lệnh (lua/phat_ve.lua).
//
// Lệnh đó không về trả lời thì không biết Redis đã làm chưa: ghi nợ lượt ấy, lần gọi sau
// hỏi lại trước rồi mới gọi lô kế, để người đã có vé vẫn được báo.
func (l *Lich) PhatVe(ctx context.Context, id uuid.UUID, luot int64) (int, error) {
	ctx, huy := context.WithTimeout(ctx, hanPhatVe)
	defer huy()
	cd, r := id.String(), l.d.Redis
	raw, co, err := daCo(r.Get(ctx, appredis.Keys.FlashCampaign(cd)).Result())
	if err != nil {
		return 0, err
	}
	if !co { // NB-167: chiến dịch ngừng bán tới giờ kết thúc
		l.d.Logger.WarnContext(ctx, "flash sale: đang bán mà Redis không còn cấu hình, không phát vé", "campaignId", id)
		return 0, nil
	}
	var ch struct {
		Status         string `json:"status"`
		QueueBatchSize int64  `json:"queueBatchSize"`
		Items          []struct {
			SkuID string `json:"skuId"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &ch); err != nil {
		return 0, fmt.Errorf("flash sale: cấu hình của %s trong Redis hỏng: %w", cd, err)
	}
	if ch.Status != ttBan {
		return 0, nil
	}
	l.mu.Lock()
	cu, no := l.luotNo[id]
	l.mu.Unlock()
	if no {
		nguoi, err := l.goiLo(ctx, cd, cu, 0, true)
		if err != nil {
			return 0, err
		}
		l.mu.Lock()
		delete(l.luotNo, id)
		l.mu.Unlock()
		l.moiMua(ctx, cd, nguoi)
	}
	nguoi, err := l.goiLo(ctx, cd, luot, ch.QueueBatchSize, false)
	if err != nil {
		l.mu.Lock()
		l.luotNo[id] = luot
		l.mu.Unlock()
		return 0, err
	}
	if len(nguoi) == 0 {
		return 0, nil
	}
	l.moiMua(ctx, cd, nguoi)
	skus := make([]string, len(ch.Items))
	for i, it := range ch.Items {
		skus[i] = it.SkuID
	}
	return len(nguoi), l.baoPhong(ctx, cd, len(nguoi), skus)
}

// goiLo chạy phat_ve.lua; layLai: chỉ hỏi lại lô mà process này đã gọi ở lượt đó.
func (l *Lich) goiLo(ctx context.Context, cd string, luot, soNguoi int64, layLai bool) ([]string, error) {
	co := ""
	if layLai {
		co = "1"
	}
	return luaPhatVe.Run(ctx, l.d.Redis, []string{appredis.Keys.FlashNhip(cd, luot), appredis.Keys.FlashQueue(cd)},
		l.ma, soNguoi, int64(hanVe/time.Second), appredis.Keys.FlashCheckout(cd, ""), co).StringSlice()
}

// moiMua gửi checkout_ready, đường duy nhất để người mua thấy hộp mua: gửi trước, riêng.
func (l *Lich) moiMua(ctx context.Context, cd string, nguoi []string) {
	ds := make([]realtime.SuKien, len(nguoi))
	for i, uid := range nguoi {
		ds[i] = realtime.SuKien{Phong: "user:" + uid, Ten: "checkout_ready", DuLieu: realtime.Doi{{Khoa: "campaignId", GiaTri: cd},
			{Khoa: "expiresInSeconds", GiaTri: int64(hanVe / time.Second)}, {Khoa: "message", GiaTri: loiMoiMua}}}
	}
	if len(ds) > 0 {
		l.d.Phat.Phat(ctx, nspFlashSale, ds...)
	}
}

// baoPhong cập nhật cho mọi người đang xem: số người còn chờ và số suất còn lại.
func (l *Lich) baoPhong(ctx context.Context, cd string, vuaGoi int, skus []string) error {
	r, phong := l.d.Redis, "campaign:"+cd
	con, err := r.ZCard(ctx, appredis.Keys.FlashQueue(cd)).Result()
	if err != nil {
		return err
	}
	ds := []realtime.SuKien{{Phong: phong, Ten: "queue_position", DuLieu: realtime.Doi{{Khoa: "totalInQueue", GiaTri: con}, {Khoa: "lastBatchSize", GiaTri: int64(vuaGoi)}}}}
	if len(skus) > 0 {
		pipe := r.Pipeline()
		lenh := make([]*goredis.StringCmd, len(skus))
		for i, s := range skus {
			lenh[i] = pipe.Get(ctx, appredis.Keys.FlashStock(cd, s))
		}
		if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, goredis.Nil) {
			return err
		}
		suat := make(realtime.Doi, len(skus))
		for i, s := range skus {
			suat[i] = realtime.Cap{Khoa: s, GiaTri: jsquery.ToNumber(lenh[i].Val())} // không có khoá ⇒ 0
		}
		ds = append(ds, realtime.SuKien{Phong: phong, Ten: "stock_update", DuLieu: realtime.Doi{{Khoa: "campaignId", GiaTri: cd},
			{Khoa: "stocks", GiaTri: suat}, {Khoa: "updatedAt", GiaTri: l.iso()}}})
	}
	l.d.Phat.Phat(ctx, nspFlashSale, ds...)
	return nil
}

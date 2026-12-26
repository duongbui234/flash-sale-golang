package flashsale

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// KetThuc đóng chiến dịch đã tới giờ kết thúc, kể cả chiến dịch chưa kịp mở: khớp số đã
// bán với đơn thật, trả phần chưa bán về ngân sách, sang ENDED, rồi dọn Redis. Port
// FlashSaleReconcileService.reconcile.
//
// Redis hỏng không chặn việc chốt kho (ID-047): số trong Redis chỉ để ghi log chỗ lệch.
// ok true kèm lỗi nghĩa là đã chốt xong mà chưa dọn được; nhịp sau gọi Don.
func (l *Lich) KetThuc(ctx context.Context, id uuid.UUID) (bool, error) {
	// Hỏi TRƯỚC khi khoá: Redis treo thì không giữ khoá chiến dịch và kho trong lúc chờ.
	conRedis, vangCauHinh := l.suatRedis(ctx, id)
	ok, err := l.trongTx(ctx, hanKet, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		q := flashsaledb.New(tx)
		c, err := khoa(ctx, q, id, ttHen, ttNap, ttBan)
		if c == nil || err != nil {
			return false, err
		}
		items, err := q.ItemCuaChienDich(ctx, id)
		if err != nil {
			return false, err
		}
		skus := make([]uuid.UUID, len(items))
		for i, it := range items {
			skus[i] = it.SkuID
		}
		// Khoá kho theo SKU tăng dần như consumer trả kho, tránh khoá chéo nhau.
		if err := q.KhoaKho(ctx, skus); err != nil {
			return false, err
		}
		for _, it := range items {
			truoc, sau, err := l.kho.dongBoItem(ctx, tx, id, it.SkuID, veChienDich)
			if err != nil {
				return false, fmt.Errorf("SKU %s: %w", it.SkuID, err)
			}
			if con, co := conRedis[it.SkuID]; co {
				if trongRedis := max(0, float64(it.AllocatedStock)-con); trongRedis != float64(sau) || truoc != sau {
					l.d.Logger.WarnContext(ctx, "flash sale: số bán lệch, lấy theo đơn thật", "campaignId", id, "skuId", it.SkuID,
						"redis", trongRedis, "boDem", truoc, "don", sau)
				}
			}
			if thua := it.AllocatedStock - sau; thua > 0 {
				if err := l.kho.chuyen(ctx, q, flashsaledb.ChuyenSuatParams{SkuID: it.SkuID, NganSach: thua, Giu: -thua, Luc: l.kho.luc()}); err != nil {
					return false, err
				}
				if err := l.kho.baoKhoDoi(ctx, tx, it.SkuID); err != nil {
					return false, err
				}
			}
		}
		if err := q.DatTrangThai(ctx, flashsaledb.DatTrangThaiParams{ID: id, Status: ttHet, Luc: l.kho.luc()}); err != nil {
			return false, err
		}
		sp, err := sanPham(ctx, q, items)
		if err != nil {
			return false, err
		}
		if err := l.kho.outbox(ctx, tx, "FlashSaleCampaign", id.String(), "flash_sale.campaign.ended", suKienChienDich{id, sp}); err != nil {
			return false, err
		}
		if vangCauHinh {
			l.danhDauChuaDon(ctx, c, items)
		}
		return true, nil
	})
	if !ok || err != nil {
		return false, err
	}
	_, err = l.Don(ctx, id)
	return true, err
}

// suatRedis đọc số suất còn lại theo Redis của từng SKU, và xem cấu hình có vắng không;
// Redis hỏng ⇒ nil, false.
func (l *Lich) suatRedis(ctx context.Context, id uuid.UUID) (con map[uuid.UUID]float64, vangCauHinh bool) {
	doc := func() error {
		ctx, huy := context.WithTimeout(ctx, hanDoc)
		defer huy()
		items, err := l.q.ItemCuaChienDich(ctx, id)
		if err != nil {
			return err
		}
		ks := make([]string, len(items), len(items)+1)
		for i, it := range items {
			ks[i] = appredis.Keys.FlashStock(id.String(), it.SkuID.String())
		}
		ctx, huy = context.WithTimeout(ctx, hanHoi)
		defer huy()
		ds, err := l.d.Redis.MGet(ctx, append(ks, appredis.Keys.FlashCampaign(id.String()))...).Result()
		if err != nil {
			return err
		}
		con = make(map[uuid.UUID]float64, len(items))
		for i, it := range items {
			s, _ := ds[i].(string)
			con[it.SkuID] = jsquery.ToNumber(s) // không có khoá ⇒ 0
		}
		vangCauHinh = ds[len(items)] == nil
		return nil
	}
	if err := doc(); err != nil {
		l.d.Logger.WarnContext(ctx, "flash sale: không đọc được Redis lúc kết thúc, vẫn chốt kho theo đơn", "campaignId", id, "error", err)
	}
	return con, vangCauHinh
}

// danhDauChuaDon dựng lại cấu hình đã mất, ở trạng thái ENDED, để Don (kể cả của nhịp sau)
// biết còn khoá sót phải xoá và còn người đang xem phải báo. Bên gọi đang khoá chiến dịch,
// nên không ai vừa dọn xong. Hỏng thì chỉ mất lượt dọn: các khoá tự hết hạn.
func (l *Lich) danhDauChuaDon(ctx context.Context, c *flashsaledb.MarketingFlashSaleCampaign, items []flashsaledb.MarketingFlashSaleItem) {
	ctx, huy := context.WithTimeout(ctx, hanHoi)
	defer huy()
	ch, err := dungCauHinh(c, items, ttHet)
	if err == nil {
		err = l.d.Redis.SetNX(ctx, appredis.Keys.FlashCampaign(c.ID.String()), ch, time.Duration(max(60, l.giayToi(c.EndTime)+hanDuGiay))*time.Second).Err()
	}
	if err != nil {
		l.d.Logger.WarnContext(ctx, "flash sale: không đánh dấu được chiến dịch chưa dọn", "campaignId", c.ID, "error", err)
	}
}

// Don xoá mọi khoá Redis của một chiến dịch đã ENDED và báo cho người đang xem. Khoá cấu
// hình là dấu "chưa dọn xong": đổi sang ENDED trước, để lượt mua hay vào phòng chờ chen
// vào không tạo thêm khoá, và xoá sau các khoá khác, nên hỏng ở đâu thì nhịp sau làm lại.
//
// Redis đầy (từ chối mọi lệnh ghi thêm) thì xoá luôn cấu hình trước như Nest, không khoá:
// dọn là thứ giải phóng bộ nhớ. Khi đó hỏng giữa chừng thì phần còn lại tự hết hạn.
func (l *Lich) Don(ctx context.Context, id uuid.UUID) (bool, error) {
	cd, r := id.String(), l.d.Redis
	kCauHinh := appredis.Keys.FlashCampaign(cd)
	if n, err := r.Exists(ctx, kCauHinh).Result(); err != nil || n == 0 {
		return false, err
	}
	nha, giu, err := cron.KhoaRedisToken(ctx, r, appredis.Keys.Lock("flash-sale-don:"+cd), uuid.NewString(), hanKhoa)
	if err != nil && !goredis.IsOOMError(err) || err == nil && !giu {
		return false, err
	}
	defer func() { _ = nha(context.WithoutCancel(ctx)) }()

	docCtx, huy := context.WithTimeout(ctx, hanDoc)
	defer huy()
	cds, err := l.q.ChienDichTheoID(docCtx, id)
	if err != nil || len(cds) == 0 || string(cds[0].Status) != ttHet {
		return false, err
	}
	items, err := l.q.ItemCuaChienDich(docCtx, id)
	if err != nil {
		return false, err
	}
	ch, err := dungCauHinh(&cds[0], items, ttHet)
	if err != nil {
		return false, err
	}
	// XX: bên kia vừa dọn xong giữa hai lệnh trên thì thôi, không phát lần hai.
	switch con, err := r.SetXX(ctx, kCauHinh, ch, goredis.KeepTTL).Result(); {
	case goredis.IsOOMError(err):
		if err := r.Del(ctx, kCauHinh).Err(); err != nil {
			return false, err
		}
	case err != nil || !con:
		return false, err
	}

	var xoa []string
	quet := r.Scan(ctx, 0, "flash:*:"+cd+"*", loQuet).Iterator()
	for quet.Next(ctx) {
		if k := quet.Val(); k != kCauHinh {
			xoa = append(xoa, k)
		}
	}
	if err := quet.Err(); err != nil {
		return false, err
	}
	for lo := range slices.Chunk(xoa, loXoa) {
		if err := r.Del(ctx, lo...).Err(); err != nil {
			return false, err
		}
	}
	l.d.Phat.Phat(ctx, nspFlashSale, realtime.SuKien{Phong: "campaign:" + cd, Ten: "campaign_ended",
		DuLieu: realtime.Doi{{Khoa: "campaignId", GiaTri: cd}, {Khoa: "endedAt", GiaTri: l.iso()}}})
	// Đơn huỷ ngay trước khi cấu hình sang ENDED có thể cộng suất vào sau lượt quét, mà
	// INCRBY trên khoá đã xoá tạo ra khoá không hạn: xoá các khoá suất lần nữa.
	cuoi := []string{kCauHinh}
	for _, it := range items {
		cuoi = append(cuoi, appredis.Keys.FlashStock(cd, it.SkuID.String()))
	}
	return true, r.Del(ctx, cuoi...).Err()
}

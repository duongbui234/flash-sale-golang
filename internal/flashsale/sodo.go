package flashsale

import (
	"context"
	"encoding/json"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// JobSoDo là worker flash-sale-metrics: mỗi 30 giây đọc Redis và đặt hai gauge mà cảnh báo
// FlashSaleOversell, FlashSaleQueueDepthHigh dùng. Port flash-sale-metrics.scheduler.ts;
// Redis hỏng thì bỏ nhịp. Chiến dịch đã hết vẫn giữ số cuối tới khi khởi động lại (NB-168).
func JobSoDo(d DepsNgam) cron.Job {
	d = d.macDinh()
	s := &soDo{rdb: d.Redis,
		suat: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "flash_sale_stock_remaining", Help: "Remaining flash sale stock per campaign and SKU"}, []string{"campaign_id", "sku_id"}),
		cho:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "flash_sale_queue_depth", Help: "Flash sale virtual queue depth per campaign"}, []string{"campaign_id"})}
	if d.Registry != nil {
		d.Registry.MustRegister(s.suat, s.cho)
	}
	return cron.Job{Ten: worker.FlashSaleMetrics, BieuThuc: "*/30 * * * * *", Chay: func(ctx context.Context) {
		if err := s.do(ctx); err != nil {
			d.Logger.WarnContext(ctx, "flash sale: không đọc được số đo, bỏ nhịp này", "error", err)
		}
	}}
}

type soDo struct {
	rdb       *goredis.Client
	suat, cho *prometheus.GaugeVec
}

func (s *soDo) do(ctx context.Context) error {
	quet := s.rdb.Scan(ctx, 0, appredis.Keys.FlashCampaign("*"), 100).Iterator()
	for quet.Next(ctx) {
		raw, co, err := daCo(s.rdb.Get(ctx, quet.Val()).Result())
		if err != nil {
			return err
		}
		if !co {
			continue
		}
		var ch struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Items  []struct {
				SkuID string `json:"skuId"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(raw), &ch); err != nil {
			return err
		}
		if ch.Status != ttBan {
			continue
		}
		n, err := s.rdb.ZCard(ctx, appredis.Keys.FlashQueue(ch.ID)).Result()
		if err != nil {
			return err
		}
		s.cho.WithLabelValues(ch.ID).Set(float64(n))
		for _, it := range ch.Items {
			v, co, err := daCo(s.rdb.Get(ctx, appredis.Keys.FlashStock(ch.ID, it.SkuID)).Result())
			if err != nil {
				return err
			}
			if co {
				s.suat.WithLabelValues(ch.ID, it.SkuID).Set(jsquery.ToNumber(v))
			}
		}
	}
	return quet.Err()
}

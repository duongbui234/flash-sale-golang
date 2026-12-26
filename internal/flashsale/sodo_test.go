package flashsale

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

func docSoDo(t *testing.T, reg *prometheus.Registry) string {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var ra []string
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			var nhan []string
			for _, l := range m.GetLabel() {
				nhan = append(nhan, l.GetName()+"="+l.GetValue())
			}
			ra = append(ra, fmt.Sprintf("%s{%s} %v", mf.GetName(), strings.Join(nhan, ","), m.GetGauge().GetValue()))
		}
	}
	slices.Sort(ra)
	return strings.Join(ra, "\n")
}

func TestSoDo(t *testing.T) {
	b := moBo(t)
	reg := prometheus.NewRegistry()
	d := b.deps(nil)
	d.Registry = reg
	job := JobSoDo(d)
	if job.Ten != "flash-sale-metrics" || job.BieuThuc != "*/30 * * * * *" {
		t.Fatalf("%+v", job)
	}
	b.redisDat(appredis.Keys.FlashCampaign("c1"), `{"id":"c1","status":"ACTIVE","items":[{"skuId":"s1"},{"skuId":"s2"},{"skuId":"s3"}]}`)
	b.redisDat(appredis.Keys.FlashCampaign("c2"), `{"id":"c2","status":"PRE_WARMING","items":[{"skuId":"s1"}]}`)
	b.redisDat(appredis.Keys.FlashStock("c1", "s1"), 7)
	b.redisDat(appredis.Keys.FlashStock("c1", "s2"), -3) // bán quá: cảnh báo FlashSaleOversell đọc số âm này
	b.redisDat(appredis.Keys.FlashStock("c2", "s1"), 9)
	for _, u := range []string{"u1", "u2"} {
		b.rdb.ZAdd(t.Context(), appredis.Keys.FlashQueue("c1"), goredisZ(u))
	}
	job.Chay(t.Context())
	want := "flash_sale_queue_depth{campaign_id=c1} 2\nflash_sale_stock_remaining{campaign_id=c1,sku_id=s1} 7\nflash_sale_stock_remaining{campaign_id=c1,sku_id=s2} -3"
	if got := docSoDo(t, reg); got != want {
		t.Errorf("số đo:\n%s\nmuốn\n%s", got, want)
	}
	// NB-168: chiến dịch hết rồi mà số cũ vẫn còn.
	b.rdb.Del(t.Context(), appredis.Keys.FlashCampaign("c1"), appredis.Keys.FlashQueue("c1"), appredis.Keys.FlashStock("c1", "s1"), appredis.Keys.FlashStock("c1", "s2"))
	job.Chay(t.Context())
	if got := docSoDo(t, reg); got != want {
		t.Errorf("sau khi hết:\n%s", got)
	}
}

func TestSoDo_RedisChet(t *testing.T) {
	b := &bo{t: t, nhat: &nhatKy{}, phat: &ghiSuKien{}}
	d := b.deps(func() time.Time { return gioThu })
	d.Redis = redisChet(t)
	job := JobSoDo(d)
	job.Chay(t.Context())
	job.Chay(t.Context())
	if n := strings.Count(b.nhat.String(), "level=WARN"); n != 2 {
		t.Errorf("mỗi nhịp hỏng một cảnh báo, có %d:\n%s", n, b.nhat)
	}
}

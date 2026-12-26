package flashsale

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus sinh với TZ=Asia/Ho_Chi_Minh: chuỗi không ghi múi giờ đọc theo giờ đó.
func locNest(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSchemaQuanTri_KhopCorpusNode(t *testing.T) {
	loc := locNest(t)
	chuyen := func(ngay map[string]bool, truong ...string) func(jsquery.Than) map[string]any {
		return func(th jsquery.Than) map[string]any {
			m := map[string]any{}
			for _, k := range truong {
				v := th.Lay(k)
				if v.Kieu() == jsbody.KieuUndefined {
					continue
				}
				if m[k] = dtocorpus.GiaTri(v); ngay[k] && v.Kieu() == jsbody.KieuSo {
					m[k] = httpx.ChuoiISO(ngayCua(v))
				}
			}
			return m
		}
	}
	ngay := map[string]bool{"startTime": true, "endTime": true}
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "tao", schemaTao(loc),
		chuyen(ngay, "name", "slug", "startTime", "endTime", "maxUserPerSku", "queueBatchSize", "queueIntervalMs"), 315)
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "sua", schemaSua(loc),
		chuyen(ngay, "name", "startTime", "endTime", "maxUserPerSku", "queueBatchSize", "queueIntervalMs"), 274)
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "them", schemaThem, chuyen(nil, "items"), 149)
}

// testdata/trang-thai.json: assertFlashSaleCampaignTransition thật của Nest trên 6 × 6 cặp.
func TestChuyenDuoc_KhopNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/trang-thai.json")
	if err != nil {
		t.Fatal(err)
	}
	var ds []struct {
		Tu, Sang string
		Loi      *struct {
			Code, Message, From, To string
			Allowed                 []string
		}
	}
	if err := json.Unmarshal(raw, &ds); err != nil || len(ds) != 36 {
		t.Fatalf("%d cặp, %v", len(ds), err)
	}
	for _, d := range ds {
		err := chuyenDuoc(d.Tu, d.Sang)
		if d.Loi == nil {
			if err != nil {
				t.Errorf("%s → %s: Nest qua, Go %v", d.Tu, d.Sang, err)
			}
			continue
		}
		l, ok := err.(loi)
		if !ok || l.loai != httpx.ErrBadRequest || l.ma != d.Loi.Code || l.msg != d.Loi.Message || len(l.chiTiet) != 3 {
			t.Errorf("%s → %s: Go %+v, Nest %+v", d.Tu, d.Sang, err, *d.Loi)
			continue
		}
		allowed, _ := json.Marshal(d.Loi.Allowed)
		for i, want := range []string{`"` + d.Loi.From + `"`, `"` + d.Loi.To + `"`, string(allowed)} {
			if got := string(l.chiTiet[i].GiaTri); got != want || l.chiTiet[i].Key != []string{"from", "to", "allowed"}[i] {
				t.Errorf("%s → %s: %s = %s, muốn %s", d.Tu, d.Sang, l.chiTiet[i].Key, got, want)
			}
		}
	}
}

// Năm từ 10000 trở đi: Prisma đọc lại ra Invalid Date, trả lời in null.
func TestNgayPrisma_Nam10000(t *testing.T) {
	for ms, want := range map[int64]string{253402300799999: `"9999-12-31T23:59:59.999Z"`, 253402300800000: "null", -62135596800000: `"0001-01-01T00:00:00.000Z"`} {
		if b, err := json.Marshal(ngayPrisma{httpx.NewTime(time.UnixMilli(ms))}); err != nil || string(b) != want {
			t.Errorf("%d ⇒ %s, %v; muốn %s", ms, b, err, want)
		}
	}
}

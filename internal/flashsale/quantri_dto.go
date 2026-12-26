package flashsale

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// ── Thân request ────────────────────────────────────────────────────────────
// Corpus testdata/dto.jsonl khoá từng byte thông điệp và thứ tự của chúng.

const (
	toiDaMacDinh  = 1
	loMacDinh     = 50
	nhipMacDinhMs = 5000
	itemToiDa     = 500 // @ArrayMaxSize của AddItemsDto
)

func truongChu(ten string, tuyChon bool, truoc ...jsquery.CheckThan) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: tuyChon, BienDoi: sanitize.PlainThan, Checks: append(truoc,
		jsquery.MaxLengthThan(255, ten+" must be shorter than or equal to 255 characters"),
		jsquery.MinLengthThan(3, ten+" must be longer than or equal to 3 characters"),
		jsquery.IsStringThan(ten+" must be a string"),
	)}
}

func truongSo(ten string, nho, lon int) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxThan(float64(lon), fmt.Sprintf("%s must not be greater than %d", ten, lon)),
		jsquery.MinThan(float64(nho), fmt.Sprintf("%s must not be less than %d", ten, nho)),
		jsquery.IsIntThan(ten + " must be an integer number"),
	}}
}

func truongNgay(ten string, tuyChon bool, loc *time.Location, msg string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: tuyChon, BienDoi: jsquery.NgayThan(loc), Checks: []jsquery.CheckThan{jsquery.IsDateThan(ten + msg)}}
}

func baTruongSo() []jsquery.FieldThan {
	return []jsquery.FieldThan{truongSo("maxUserPerSku", 1, 100), truongSo("queueBatchSize", 1, 1000), truongSo("queueIntervalMs", 1000, 60000)}
}

// schemaTao là CreateCampaignDto. loc là múi giờ của process Nest.
func schemaTao(loc *time.Location) jsquery.SchemaThan {
	const msg = " phải là ISO 8601 hợp lệ"
	return jsquery.SchemaThan{Fields: append([]jsquery.FieldThan{
		truongChu("name", false),
		truongChu("slug", false, jsquery.MatchesThan(laSlug, "slug phải kebab-case (chỉ chữ thường, số, dấu gạch nối)")),
		truongNgay("startTime", false, loc, msg),
		truongNgay("endTime", false, loc, msg),
	}, baTruongSo()...)}
}

// schemaSua là UpdateCampaignDto.
func schemaSua(loc *time.Location) jsquery.SchemaThan {
	const msg = " must be a Date instance"
	return jsquery.SchemaThan{Fields: append([]jsquery.FieldThan{
		truongChu("name", true),
		truongNgay("startTime", true, loc, msg),
		truongNgay("endTime", true, loc, msg),
	}, baTruongSo()...)}
}

// schemaThem là AddItemsDto.
var schemaThem = jsquery.SchemaThan{Fields: []jsquery.FieldThan{{
	Name: "items",
	Checks: []jsquery.CheckThan{
		jsquery.ArrayMaxSizeThan(itemToiDa, "items must contain no more than 500 elements"),
		jsquery.ArrayMinSizeThan(1, "items must contain at least 1 elements"),
		jsquery.IsArrayThan("items must be an array"),
	},
	Nested: &jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "skuId", Checks: []jsquery.CheckThan{jsquery.IsUUIDAllThan("skuId must be a UUID")}},
		{Name: "flashSalePrice", Checks: []jsquery.CheckThan{jsquery.IsNumberStringKhongDauThan("flashSalePrice phải là decimal string")}},
		{Name: "allocatedStock", Checks: []jsquery.CheckThan{
			jsquery.MinThan(1, "allocatedStock must not be less than 1"),
			jsquery.IsIntThan("allocatedStock must be an integer number"),
		}},
	}},
}}}

// laSlug là /^[a-z0-9]+(?:-[a-z0-9]+)*$/.
func laSlug(u []uint16) bool {
	truoc := uint16('-')
	for _, c := range u {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && (c != '-' || truoc == '-') {
			return false
		}
		truoc = c
	}
	return truoc != '-'
}

// taoCD là CreateCampaignDto đã qua kiểm, mặc định đã điền.
type taoCD struct {
	ten, slug         string
	batDau, ketThuc   time.Time
	toiDa, lo, nhipMs int32
}

// suaCD là UpdateCampaignDto: nil là không gửi. coNull: có trường gửi null, Prisma từ
// chối lúc ghi nên Nest ra 500.
type suaCD struct {
	ten               *string
	batDau, ketThuc   *time.Time
	toiDa, lo, nhipMs *int32
	coNull            bool
}

// themItem là một phần tử của AddItemsDto. skuID giữ đúng chữ khách gửi: nó ra outbox và
// thông điệp lỗi. hong: phần tử là mảng lồng, qua được DTO nhưng Prisma từ chối ⇒ 500.
type themItem struct {
	skuID string
	gia   decimal.Decimal
	suat  int64
	hong  bool
}

func ngayCua(v jsbody.Value) time.Time { return time.UnixMilli(int64(v.So())).UTC() }

func docTao(t jsquery.Than) taoCD {
	so := func(ten string, macDinh int32) int32 {
		if v := t.Lay(ten); v.Kieu() == jsbody.KieuSo {
			return int32(v.So())
		}
		return macDinh
	}
	return taoCD{ten: t.Lay("name").ChuoiUTF8(), slug: t.Lay("slug").ChuoiUTF8(), batDau: ngayCua(t.Lay("startTime")), ketThuc: ngayCua(t.Lay("endTime")),
		toiDa: so("maxUserPerSku", toiDaMacDinh), lo: so("queueBatchSize", loMacDinh), nhipMs: so("queueIntervalMs", nhipMacDinhMs)}
}

func docSua(t jsquery.Than) suaCD {
	var s suaCD
	coGui := func(ten string) (jsbody.Value, bool) {
		v := t.Lay(ten)
		s.coNull = s.coNull || v.Kieu() == jsbody.KieuNull
		return v, v.Kieu() != jsbody.KieuUndefined && v.Kieu() != jsbody.KieuNull
	}
	if v, co := coGui("name"); co {
		x := v.ChuoiUTF8()
		s.ten = &x
	}
	for ten, dich := range map[string]**time.Time{"startTime": &s.batDau, "endTime": &s.ketThuc} {
		if v, co := coGui(ten); co {
			x := ngayCua(v)
			*dich = &x
		}
	}
	for ten, dich := range map[string]**int32{"maxUserPerSku": &s.toiDa, "queueBatchSize": &s.lo, "queueIntervalMs": &s.nhipMs} {
		if v, co := coGui(ten); co {
			x := int32(v.So())
			*dich = &x
		}
	}
	return s
}

func docThem(t jsquery.Than) ([]themItem, error) {
	ds := t.Lay("items").Mang()
	ra := make([]themItem, len(ds))
	for i, p := range ds {
		if p.Kieu() != jsbody.KieuObject {
			ra[i].hong = true
			continue
		}
		sku, _ := p.Lay("skuId")
		gia, _ := p.Lay("flashSalePrice")
		suat, _ := p.Lay("allocatedStock")
		d, err := decimal.NewFromString(gia.ChuoiUTF8())
		if err != nil {
			return nil, fmt.Errorf("flashsale: giá %q đã qua DTO mà không đọc được: %w", gia.ChuoiUTF8(), err)
		}
		// Trên int32 thì bao nhiêu cũng ra 500, nên chặn trước khi đổi sang số nguyên.
		ra[i] = themItem{skuID: sku.ChuoiUTF8(), gia: d, suat: int64(min(suat.So(), math.MaxInt32+1))}
	}
	return ra, nil
}

// ── Trả lời và lỗi ──────────────────────────────────────────────────────────

// ketQuaCD là thân trả lời của lên lịch và huỷ; CampaignID đúng chữ khách gửi ở path.
type ketQuaCD struct {
	CampaignID string `json:"campaignId"`
	Status     string `json:"status"`
}

func kvChuoi(khoa, v string) httpx.CapKV {
	return httpx.CapKV{Key: khoa, GiaTri: jsjson.AppendChuoi(nil, v)}
}

func kvSo(khoa string, v int64) httpx.CapKV {
	return httpx.CapKV{Key: khoa, GiaTri: strconv.AppendInt(nil, v, 10)}
}

func loi400(ma, msg string, chiTiet ...httpx.CapKV) error {
	return loi{loai: httpx.ErrBadRequest, ma: ma, msg: msg, chiTiet: chiTiet}
}

func loi409(ma, msg string, chiTiet ...httpx.CapKV) error {
	return loi{loai: httpx.ErrConflict, ma: ma, msg: msg, chiTiet: chiTiet}
}

func errKhongConNhap(ma, trangThai, msg string) error {
	return loi400(ma, msg, kvChuoi("currentStatus", trangThai))
}

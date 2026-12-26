package flashsale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

const chienDich1 = "01900000-0000-7000-8000-000000060001"

type khoGia struct {
	goi   []string
	cd    *flashsaledb.MarketingFlashSaleCampaign
	items []flashsaledb.MarketingFlashSaleItem
}

func (k *khoGia) tra() ([]flashsaledb.MarketingFlashSaleCampaign, error) {
	if k.cd == nil {
		return nil, nil
	}
	return []flashsaledb.MarketingFlashSaleCampaign{*k.cd}, nil
}

func (k *khoGia) ChienDichTheoID(_ context.Context, id uuid.UUID) ([]flashsaledb.MarketingFlashSaleCampaign, error) {
	k.goi = append(k.goi, "id:"+id.String())
	return k.tra()
}

func (k *khoGia) ChienDichTheoSlug(_ context.Context, slug string) ([]flashsaledb.MarketingFlashSaleCampaign, error) {
	k.goi = append(k.goi, "slug:"+slug)
	return k.tra()
}

func (k *khoGia) DanhSachChienDich(context.Context, flashsaledb.DanhSachChienDichParams) ([]flashsaledb.MarketingFlashSaleCampaign, error) {
	return k.tra()
}

func (k *khoGia) ItemCuaChienDich(context.Context, uuid.UUID) ([]flashsaledb.MarketingFlashSaleItem, error) {
	return k.items, nil
}

func (k *khoGia) ItemCuaNhieuChienDich(context.Context, []uuid.UUID) ([]flashsaledb.MarketingFlashSaleItem, error) {
	return nil, nil
}

func chienDichThu(trangThai string) *flashsaledb.MarketingFlashSaleCampaign {
	luc := time.Date(2026, 11, 14, 3, 0, 0, 0, time.UTC)
	return &flashsaledb.MarketingFlashSaleCampaign{ID: uuid.MustParse(chienDich1), Name: "Bán", Slug: "ban", StartTime: luc, EndTime: luc.Add(2 * time.Hour),
		Status: flashsaledb.MarketingFlashSaleCampaignStatus(trangThai), MaxUserPerSku: 1, QueueBatchSize: 50, QueueIntervalMs: 5000, CreatedAt: luc, UpdatedAt: luc}
}

// redisChet trỏ vào cổng không ai nghe: lệnh nào cũng lỗi ngay.
func redisChet(t *testing.T) *goredis.Client {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialTimeout: 200 * time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// UUID_RE của Nest xét cả phiên bản và variant: uuid phiên bản 9 hay thiếu gạch là
// slug.
func TestChiTiet_ChonNhanh(t *testing.T) {
	for thamSo, want := range map[string]string{
		chienDich1:                             "id:" + chienDich1,
		"01900000-0000-7000-8000-00000006000A": "id:01900000-0000-7000-8000-00000006000a",
		"01900000-0000-9000-8000-000000060006": "slug:01900000-0000-9000-8000-000000060006",
		"01900000-0000-7000-7000-000000060006": "slug:01900000-0000-7000-7000-000000060006",
		"01900000000070008000000000060001":     "slug:01900000000070008000000000060001",
		"dang-ban":                             "slug:dang-ban",
		"DANG-BAN":                             "slug:DANG-BAN",
	} {
		k := &khoGia{}
		s := &service{q: k, rdb: redisChet(t), log: slog.New(slog.DiscardHandler)}
		_, err := s.ChiTiet(context.Background(), thamSo)
		if len(k.goi) != 1 || k.goi[0] != want {
			t.Errorf("%q ⇒ gọi %q, muốn %q", thamSo, k.goi, want)
		}
		th := httpx.ThanLoiTu(err)
		if !errors.Is(err, httpx.ErrNotFound) || th.Msg != "Không tìm thấy chiến dịch "+thamSo || th.Code != "FLASH_SALE_CAMPAIGN_NOT_FOUND" ||
			len(th.Details) != 1 || th.Details[0].Key != "campaignIdOrSlug" || string(th.Details[0].GiaTri) != `"`+thamSo+`"` {
			t.Errorf("%q ⇒ lỗi %+v", thamSo, th)
		}
	}
}

func TestDanhSach_ItemsRong(t *testing.T) {
	const dau = `"id":"01900000-0000-7000-8000-000000060001","name":"Bán","slug":"ban","startTime":"2026-11-14T03:00:00.000Z","endTime":"2026-11-14T05:00:00.000Z","status":`
	const sau = `,"maxUserPerSku":1,"queueBatchSize":50,"queueIntervalMs":5000,"createdBy":null,"createdAt":"2026-11-14T03:00:00.000Z","updatedAt":"2026-11-14T03:00:00.000Z","items":[]`
	kiem := func(v any, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(v); string(b) != want {
			t.Errorf("JSON:\n%s\nmuốn:\n%s", b, want)
		}
	}
	s := &service{q: &khoGia{cd: chienDichThu("DRAFT")}, rdb: redisChet(t), log: slog.New(slog.DiscardHandler)}
	ds, err := s.DanhSach(context.Background(), boLoc{})
	kiem(ds, err, `[{`+dau+`"DRAFT"`+sau+`}]`)
	ct, err := s.ChiTiet(context.Background(), "ban")
	kiem(ct, err, `{`+dau+`"DRAFT"`+sau+`,"stockSource":"db"}`)
	s.q = &khoGia{cd: chienDichThu("ACTIVE")}
	ct, err = s.ChiTiet(context.Background(), "ban")
	kiem(ct, err, `{`+dau+`"ACTIVE"`+sau+`,"stockSource":"redis"}`)
	s.q = &khoGia{}
	ds, err = s.DanhSach(context.Background(), boLoc{})
	kiem(ds, err, `[]`)
}

// Chỉ chiến dịch ACTIVE mới đọc Redis. Redis ở đây chết: đã gọi là có cảnh báo. Khách
// ngắt giữa chừng không phải lỗi Redis nên không cảnh báo.
func TestChiTiet_ChiDangBanMoiDocRedis(t *testing.T) {
	daNgat, ngat := context.WithCancel(context.Background())
	ngat()
	for _, tc := range []struct {
		ctx       context.Context
		trangThai string
		canhBao   int
	}{
		{context.Background(), "DRAFT", 0}, {context.Background(), "SCHEDULED", 0}, {context.Background(), "PRE_WARMING", 0},
		{context.Background(), "ENDED", 0}, {context.Background(), "CANCELLED", 0}, {context.Background(), "ACTIVE", 1}, {daNgat, "ACTIVE", 0},
	} {
		var nhat bytes.Buffer
		s := &service{q: &khoGia{cd: chienDichThu(tc.trangThai), items: make([]flashsaledb.MarketingFlashSaleItem, 2)},
			rdb: redisChet(t), log: slog.New(slog.NewTextHandler(&nhat, nil))}
		if _, err := s.ChiTiet(tc.ctx, "ban"); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(nhat.String(), "level=WARN"); n != tc.canhBao {
			t.Errorf("%s (đã ngắt: %v): %d cảnh báo, muốn %d\n%s", tc.trangThai, tc.ctx.Err() != nil, n, tc.canhBao, nhat.String())
		}
	}
}

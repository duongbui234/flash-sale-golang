package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Sáu thao tác quản trị chiến dịch, port FlashSaleCampaignService. Mỗi thao tác là một
// transaction: khoá dòng chiến dịch rồi mới đọc trạng thái và item, để hai admin bấm
// cùng lúc không trả kho hai lần. Thứ tự khoá: chiến dịch → kho theo sku_id (ID-049).

const (
	skThemItem  = "flash_sale.item.added"
	skBoItem    = "flash_sale.item.removed"
	loaiItemSK  = "FlashSaleItem"
	loaiAudit   = "FlashSaleCampaign"
	msgSaiGio   = "startTime phải nhỏ hơn endTime"
	maViPhamDuy = "23505"
)

// errThanHong là những thân qua được DTO mà Prisma từ chối ⇒ 500.
var errThanHong = errors.New("flashsale: thân qua DTO nhưng Prisma từ chối (null, mảng lồng, số vượt int32)")

// errNamTruocCN: Prisma không ghi được ngày từ năm 0 trở về trước ⇒ 500, dù Postgres
// nhận được một phần khoảng đó.
var errNamTruocCN = errors.New("flashsale: ngày từ năm 0 trở về trước, Prisma không ghi được")

// errDelayNaN: BullMQ đưa delay NaN vào script Lua và Redis từ chối ⇒ Nest ra 500.
var errDelayNaN = errors.New("flashsale: giờ từ năm 10000, BullMQ không nhận delay NaN")

func ghiDuoc(ds ...*time.Time) error {
	for _, t := range ds {
		if t != nil && t.Year() < 1 {
			return errNamTruocCN
		}
	}
	return nil
}

type quanTri struct {
	db    *pgxpool.Pool
	kho   *khoFlash
	audit *audit.Bo
	han   pg.HanTx
	log   *slog.Logger
}

func (q *quanTri) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, q.db, q.han, q.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// khoaDeGhi là lockCampaign: đã rời DRAFT, SCHEDULED thì không quay lại và mọi thao tác
// đều từ chối, nên trả luôn, không khoá (lúc đang bán, khoá ghi phải xếp sau mọi lượt
// mua). chuID là id đúng chữ khách gửi.
func khoaDeGhi(ctx context.Context, sq *flashsaledb.Queries, id uuid.UUID, chuID string) (flashsaledb.MarketingFlashSaleCampaign, []flashsaledb.MarketingFlashSaleItem, error) {
	var c flashsaledb.MarketingFlashSaleCampaign
	doc := func() ([]flashsaledb.MarketingFlashSaleItem, error) {
		ds, err := sq.ChienDichTheoID(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(ds) == 0 {
			return nil, errKhongThay(chuID)
		}
		c = ds[0]
		return sq.ItemCuaChienDich(ctx, id)
	}
	items, err := doc()
	if err != nil || (string(c.Status) != ttNhap && string(c.Status) != ttHen) {
		return c, items, err
	}
	// Phải đọc lại SAU khoá: lượt giữ khoá trước có thể vừa đổi trạng thái hay item.
	if err := sq.KhoaChienDichCho(ctx, id); err != nil {
		return c, nil, err
	}
	items, err = doc()
	return c, items, err
}

// Tao tạo chiến dịch DRAFT.
func (q *quanTri) Tao(ctx context.Context, admin uuid.UUID, in taoCD, ng audit.Nguon) (*ChienDichTran, error) {
	if !in.batDau.Before(in.ketThuc) {
		return nil, loi400("FLASH_SALE_INVALID_TIME_RANGE", msgSaiGio)
	}
	if err := ghiDuoc(&in.batDau, &in.ketThuc); err != nil {
		return nil, err
	}
	c, err := flashsaledb.New(q.db).TaoChienDich(ctx, flashsaledb.TaoChienDichParams{Name: in.ten, Slug: in.slug, StartTime: in.batDau, EndTime: in.ketThuc,
		MaxUserPerSku: in.toiDa, QueueBatchSize: in.lo, QueueIntervalMs: in.nhipMs, CreatedBy: &admin, Luc: q.kho.luc()})
	if trungKhoa(err) {
		return nil, loi409("FLASH_SALE_SLUG_DUPLICATE", `Slug "`+in.slug+`" đã tồn tại`, kvChuoi("slug", in.slug))
	}
	if err != nil {
		return nil, err
	}
	moi, err := json.Marshal(struct {
		Slug      string `json:"slug"`
		StartTime string `json:"startTime"`
		EndTime   string `json:"endTime"`
	}{c.Slug, httpx.ChuoiISO(in.batDau), httpx.ChuoiISO(in.ketThuc)})
	if err != nil {
		return nil, err
	}
	q.audit.Ghi(ctx, audit.Muc{UserID: admin.String(), Action: "flash_sale.campaign.created", EntityType: loaiAudit, EntityID: c.ID.String(), NewValue: moi, Nguon: ng})
	ra := dungTran(c)
	return &ra, nil
}

// Sua sửa chiến dịch DRAFT; chỉ ghi trường có gửi.
func (q *quanTri) Sua(ctx context.Context, id uuid.UUID, chuID string, in suaCD) (*ChienDichTran, error) {
	var ra ChienDichTran
	err := q.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sq := flashsaledb.New(tx)
		c, _, err := khoaDeGhi(ctx, sq, id, chuID)
		if err != nil {
			return err
		}
		if string(c.Status) != ttNhap {
			return errKhongConNhap("FLASH_SALE_UPDATE_NOT_DRAFT", string(c.Status), "Chỉ campaign DRAFT mới sửa được")
		}
		if in.coNull {
			return errThanHong
		}
		if err := ghiDuoc(in.batDau, in.ketThuc); err != nil {
			return err
		}
		// Prisma không đụng updatedAt khi không có trường nào để ghi.
		if in.ten != nil || in.batDau != nil || in.ketThuc != nil || in.toiDa != nil || in.lo != nil || in.nhipMs != nil {
			if c, err = sq.SuaChienDich(ctx, flashsaledb.SuaChienDichParams{ID: id, Name: in.ten, StartTime: in.batDau, EndTime: in.ketThuc,
				MaxUserPerSku: in.toiDa, QueueBatchSize: in.lo, QueueIntervalMs: in.nhipMs, Luc: q.kho.luc()}); err != nil {
				return err
			}
		}
		ra = dungTran(c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &ra, nil
}

// ThemItem thêm SKU vào chiến dịch DRAFT và giữ suất; lỗi ở item nào cũng bỏ cả lượt.
func (q *quanTri) ThemItem(ctx context.Context, id uuid.UUID, chuID string, ds []themItem) ([]Item, error) {
	ra := make([]Item, 0, len(ds))
	err := q.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sq := flashsaledb.New(tx)
		c, _, err := khoaDeGhi(ctx, sq, id, chuID)
		if err != nil {
			return err
		}
		if string(c.Status) != ttNhap {
			return errKhongConNhap("FLASH_SALE_ADD_ITEMS_NOT_DRAFT", string(c.Status), "Chỉ thêm items khi campaign đang DRAFT")
		}
		skus := make([]uuid.UUID, len(ds)) // mảng lồng (hong) để Nil: không khoá dòng nào
		for i, it := range ds {
			if !it.hong {
				if skus[i], err = uuid.Parse(it.skuID); err != nil {
					return fmt.Errorf("flashsale: skuId %q đã qua DTO mà không đọc được: %w", it.skuID, err)
				}
			}
		}
		// ID-049: khoá kho theo thứ tự trước, rồi mới ghi theo thứ tự khách gửi.
		if err := sq.KhoaKho(ctx, skus); err != nil {
			return err
		}
		for i, it := range ds {
			item, err := q.themMot(ctx, tx, id, chuID, skus[i], it)
			if err != nil {
				return err
			}
			ra = append(ra, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ra, nil
}

func (q *quanTri) themMot(ctx context.Context, tx pgx.Tx, cd uuid.UUID, chuID string, sku uuid.UUID, it themItem) (Item, error) {
	var khong Item
	if it.hong {
		return khong, errThanHong
	}
	sq := flashsaledb.New(tx)
	co, err := sq.SkuDeThem(ctx, sku)
	if err != nil {
		return khong, err
	}
	if len(co) == 0 {
		return khong, loi400("FLASH_SALE_SKU_NOT_FOUND", "Không tìm thấy SKU "+it.skuID, kvChuoi("skuId", it.skuID))
	}
	if !it.gia.IsPositive() || it.gia.GreaterThanOrEqual(co[0].Price) {
		return khong, loi400("FLASH_SALE_PRICE_INVALID", "Giá Flash Sale của SKU "+it.skuID+" phải nhỏ hơn giá gốc", kvChuoi("skuId", it.skuID))
	}
	if it.suat > math.MaxInt32 {
		return khong, errThanHong
	}
	luc := q.kho.luc()
	n, err := sq.GiuSuat(ctx, flashsaledb.GiuSuatParams{Suat: int32(it.suat), Luc: luc, SkuID: sku})
	if err != nil {
		return khong, err
	}
	if n == 0 {
		con, err := sq.NganSachConLai(ctx, sku)
		if err != nil {
			return khong, err
		}
		var co0 int64
		if len(con) > 0 {
			co0 = int64(con[0])
		}
		return khong, loi400("FLASH_SALE_STOCK_INSUFFICIENT",
			"SKU "+it.skuID+" chỉ còn "+strconv.FormatInt(co0, 10)+" cho Flash Sale, cần "+strconv.FormatInt(it.suat, 10),
			kvChuoi("skuId", it.skuID), kvSo("requested", it.suat), kvSo("available", co0))
	}
	// skuId ra outbox đúng chữ khách gửi, như Nest.
	if err := q.kho.outbox(ctx, tx, "Inventory", it.skuID, "inventory.changed", skSku{SkuID: it.skuID, ProductID: co[0].ProductID}); err != nil {
		return khong, err
	}
	r, err := sq.ThemItem(ctx, flashsaledb.ThemItemParams{CampaignID: cd, SkuID: sku, FlashSalePrice: it.gia, AllocatedStock: int32(it.suat), Luc: luc})
	if trungKhoa(err) {
		return khong, loi409("FLASH_SALE_ITEM_DUPLICATE", "SKU "+it.skuID+" đã có trong campaign", kvChuoi("skuId", it.skuID))
	}
	if err != nil {
		return khong, err
	}
	return dungItem(r), q.kho.outbox(ctx, tx, loaiItemSK, it.skuID, skThemItem, skItem{CampaignID: chuID, SkuID: it.skuID, ProductID: co[0].ProductID})
}

// skSku, skItem là payload của hai sự kiện product-view đọc.
type skSku struct {
	SkuID     string    `json:"skuId"`
	ProductID uuid.UUID `json:"productId"`
}

type skItem struct {
	CampaignID string    `json:"campaignId"`
	SkuID      string    `json:"skuId"`
	ProductID  uuid.UUID `json:"productId"`
}

// traItem trả suất của một item về ngân sách và báo product-view; xoá = true thì xoá cả
// dòng item (removeItem), false thì giữ (cancel). Thứ tự ghi như Nest.
func (q *quanTri) traItem(ctx context.Context, tx pgx.Tx, chuID string, it flashsaledb.MarketingFlashSaleItem, xoa bool) error {
	sq := flashsaledb.New(tx)
	sp, err := sq.SanPhamCuaSku(ctx, it.SkuID)
	if err != nil {
		return err
	}
	if len(sp) == 0 {
		return fmt.Errorf("flashsale: SKU %s của item %s không còn", it.SkuID, it.ID)
	}
	if err := q.kho.chuyen(ctx, sq, flashsaledb.ChuyenSuatParams{SkuID: it.SkuID, NganSach: it.AllocatedStock, Giu: -it.AllocatedStock, Luc: q.kho.luc()}); err != nil {
		return err
	}
	sku := it.SkuID.String()
	if err := q.kho.outbox(ctx, tx, "Inventory", sku, "inventory.changed", skSku{SkuID: sku, ProductID: sp[0]}); err != nil {
		return err
	}
	if xoa {
		if err := sq.XoaItem(ctx, it.ID); err != nil {
			return err
		}
	}
	return q.kho.outbox(ctx, tx, loaiItemSK, sku, skBoItem, skItem{CampaignID: chuID, SkuID: sku, ProductID: sp[0]})
}

// XoaItem bỏ một item khỏi chiến dịch DRAFT. itemID so đúng chữ: viết hoa thì không khớp.
func (q *quanTri) XoaItem(ctx context.Context, id uuid.UUID, chuID, itemID string) error {
	return q.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		c, items, err := khoaDeGhi(ctx, flashsaledb.New(tx), id, chuID)
		if err != nil {
			return err
		}
		if string(c.Status) != ttNhap {
			return errKhongConNhap("FLASH_SALE_REMOVE_ITEM_NOT_DRAFT", string(c.Status), "Chỉ xoá items khi campaign đang DRAFT")
		}
		for _, it := range items {
			if it.ID.String() == itemID {
				return q.traItem(ctx, tx, chuID, it, true)
			}
		}
		return loi400("FLASH_SALE_ITEM_NOT_FOUND", "Không tìm thấy item "+itemID+" trong campaign", kvChuoi("itemId", itemID))
	})
}

// LenLich chuyển DRAFT → SCHEDULED. Không có job: bộ chạy lịch đọc DB (ID-047).
func (q *quanTri) LenLich(ctx context.Context, id uuid.UUID, chuID string, ng audit.Nguon) (*ketQuaCD, error) {
	var tre struct {
		PreWarm  soJS `json:"preWarmDelay"`
		Activate soJS `json:"activateDelay"`
		End      soJS `json:"endDelay"`
	}
	err := q.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sq := flashsaledb.New(tx)
		c, items, err := khoaDeGhi(ctx, sq, id, chuID)
		if err != nil {
			return err
		}
		if err := chuyenDuoc(string(c.Status), ttHen); err != nil {
			return err
		}
		if len(items) == 0 {
			return loi400("FLASH_SALE_NO_ITEMS", "Campaign phải có ít nhất 1 item trước khi schedule")
		}
		luc := q.kho.luc()
		// Từ năm 10000 Prisma đọc ra Invalid Date: mọi phép so với NaN đều sai.
		ms := func(t time.Time) float64 {
			if t.Year() > 9999 {
				return math.NaN()
			}
			return float64(t.UnixMilli() - luc.UnixMilli())
		}
		bat := ms(c.StartTime)
		if bat < float64(napTruoc.Milliseconds()) {
			return loi400("FLASH_SALE_SCHEDULE_TOO_SOON",
				"Phải schedule trước thời điểm bắt đầu ít nhất 5 phút", kvSo("minLeadMinutes", int64(napTruoc/time.Minute)))
		}
		ket := ms(c.EndTime)
		if math.IsNaN(bat) || math.IsNaN(ket) {
			return errDelayNaN
		}
		tre.PreWarm, tre.Activate, tre.End = soJS(bat-float64(napTruoc.Milliseconds())), soJS(bat), soJS(ket)
		return sq.DatTrangThai(ctx, flashsaledb.DatTrangThaiParams{Status: ttHen, Luc: luc, ID: id})
	})
	if err != nil {
		return nil, err
	}
	moi, err := json.Marshal(tre)
	if err != nil {
		return nil, err
	}
	q.audit.Ghi(ctx, audit.Muc{Action: "flash_sale.campaign.scheduled", EntityType: loaiAudit, EntityID: chuID, NewValue: moi, Nguon: ng})
	return &ketQuaCD{CampaignID: chuID, Status: ttHen}, nil
}

// Huy huỷ chiến dịch chưa nạp sẵn và trả mọi suất về ngân sách.
func (q *quanTri) Huy(ctx context.Context, id uuid.UUID, chuID string, ng audit.Nguon) (*ketQuaCD, error) {
	err := q.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sq := flashsaledb.New(tx)
		c, items, err := khoaDeGhi(ctx, sq, id, chuID)
		if err != nil {
			return err
		}
		if err := chuyenDuoc(string(c.Status), ttHuy); err != nil {
			return err
		}
		skus := make([]uuid.UUID, len(items))
		for i, it := range items {
			skus[i] = it.SkuID
		}
		if err := sq.KhoaKho(ctx, skus); err != nil { // ID-049
			return err
		}
		// Sự kiện ra theo thứ tự item DB trả, như Nest.
		for _, it := range items {
			if err := q.traItem(ctx, tx, chuID, it, false); err != nil {
				return err
			}
		}
		return sq.DatTrangThai(ctx, flashsaledb.DatTrangThaiParams{Status: ttHuy, Luc: q.kho.luc(), ID: id})
	})
	if err != nil {
		return nil, err
	}
	q.audit.Ghi(ctx, audit.Muc{Action: "flash_sale.campaign.cancelled", EntityType: loaiAudit, EntityID: chuID, Nguon: ng})
	return &ketQuaCD{CampaignID: chuID, Status: ttHuy}, nil
}

func trungKhoa(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == maViPhamDuy
}

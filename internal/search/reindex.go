// internal/search/reindex.go
//
// POST /admin/search/reindex (SP6 lát 1): port ProductIndexMigrator.reindex và
// SearchBackfillService.backfillAll của Nest 7919b98. Alias products chỉ đổi ở
// lệnh cuối, nên hỏng trước đó thì tìm kiếm vẫn chạy trên index cũ; index mới
// dở dang ở lại, phải xoá tay.
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// loNapLai: batchSize mặc định của backfillAll.
const loNapLai = 500

type quanLyES interface {
	LayAlias(ctx context.Context, ten string) ([]byte, error)
	TaoIndex(ctx context.Context, index string, than []byte) error
	ChepIndex(ctx context.Context, than []byte) ([]byte, error)
	DoiAlias(ctx context.Context, than []byte) error
}

type reindexer struct {
	es quanLyES
	// dongBo dựng khi cần: breaker es-bulk-index chung của process chỉ dựng ở
	// lần dùng đầu.
	dongBo func() *DongBo
	now    func() time.Time
	env    string
	log    *slog.Logger
}

// KetQuaReindex là ReindexResult & { backfill?: BackfillResult }.
type KetQuaReindex struct {
	NewIndex   string          `json:"newIndex"`
	OldIndices []string        `json:"oldIndices"`
	DocsCopied int64           `json:"docsCopied"`
	DurationMS int64           `json:"durationMs"`
	Backfill   *KetQuaBackfill `json:"backfill,omitempty"`
}

// KetQuaBackfill là BackfillResult.
type KetQuaBackfill struct {
	Total   int `json:"total"`
	Indexed int `json:"indexed"`
	Errors  int `json:"errors"`
}

// loiTrungIndex: BadRequestException `Index <tên> already exists`.
type loiTrungIndex string

func (e loiTrungIndex) Error() string        { return string(e) }
func (e loiTrungIndex) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiTrungIndex) UserMessage() string  { return string(e) }

// Thân của _reindex và _aliases, field theo thứ tự Nest gửi.
type (
	nguonChep struct {
		Index []string `json:"index"`
		Size  int      `json:"size"`
	}
	dichChep struct {
		Index string `json:"index"`
	}
	lenhChep struct {
		Source nguonChep `json:"source"`
		Dest   dichChep  `json:"dest"`
	}
	indexAlias struct {
		Index string `json:"index"`
		Alias string `json:"alias"`
	}
	hanhDongAlias struct {
		Remove *indexAlias `json:"remove,omitempty"`
		Add    *indexAlias `json:"add,omitempty"`
	}
	lenhAlias struct {
		Actions []hanhDongAlias `json:"actions"`
	}
)

// Reindex tạo index mới, chép từ các index đang đứng sau alias rồi chuyển alias
// trong một lệnh; napLai thì nạp lại từ product_view sau khi đã chuyển.
//
// Alias chưa có (NB-187): thân 404 {"error", "status"} bị đọc thành hai index
// cũ như ở Nest, nên bước chép hỏng.
func (x *reindexer) Reindex(ctx context.Context, phienBan *string, napLai bool) (KetQuaReindex, error) {
	batDau := x.now().UnixMilli()
	var ten string
	if phienBan != nil {
		ten = TenIndexProducts(*phienBan)
	} else {
		ten = TenIndexProducts(PhienBanIndex(x.now()))
	}

	than, err := x.es.LayAlias(ctx, aliasIndex)
	if err != nil {
		return KetQuaReindex{}, err
	}
	cu, err := indexCuaAlias(than)
	if err != nil {
		return KetQuaReindex{}, err
	}
	doi := lenhAlias{}
	for _, c := range cu {
		if c == ten {
			return KetQuaReindex{}, loiTrungIndex("Index " + ten + " already exists")
		}
		doi.Actions = append(doi.Actions, hanhDongAlias{Remove: &indexAlias{c, aliasIndex}})
	}
	doi.Actions = append(doi.Actions, hanhDongAlias{Add: &indexAlias{ten, aliasIndex}})

	x.log.InfoContext(ctx, "search: tạo index", slog.String("index", ten))
	if err := x.es.TaoIndex(ctx, ten, CauHinhIndexProducts(x.env)); err != nil {
		return KetQuaReindex{}, err
	}
	var daChep int64
	if len(cu) > 0 {
		if daChep, err = x.chep(ctx, cu, ten); err != nil {
			return KetQuaReindex{}, err
		}
		x.log.InfoContext(ctx, "search: đã chép index", slog.String("tu", strings.Join(cu, ",")),
			slog.String("sang", ten), slog.Int64("docs", daChep))
	}
	b, err := json.Marshal(doi)
	if err != nil {
		return KetQuaReindex{}, err
	}
	if err := x.es.DoiAlias(ctx, b); err != nil {
		return KetQuaReindex{}, err
	}
	x.log.InfoContext(ctx, "search: đã chuyển alias", slog.String("index", ten))

	kq := KetQuaReindex{NewIndex: ten, OldIndices: cu, DocsCopied: daChep, DurationMS: x.now().UnixMilli() - batDau}
	if napLai {
		nap, err := x.dongBo().BackfillAll(ctx)
		if err != nil {
			return KetQuaReindex{}, err
		}
		kq.Backfill = &nap
	}
	return kq, nil
}

// indexCuaAlias = Object.keys(thân của getAlias), không bao giờ nil.
func indexCuaAlias(than []byte) ([]string, error) {
	v, err := jsbody.Parse(than)
	if err != nil {
		return nil, fmt.Errorf("search: thân alias không phải JSON: %w", err)
	}
	return append([]string{}, v.Keys()...), nil
}

func (x *reindexer) chep(ctx context.Context, cu []string, ten string) (int64, error) {
	b, err := json.Marshal(lenhChep{Source: nguonChep{Index: cu, Size: 500}, Dest: dichChep{Index: ten}})
	if err != nil {
		return 0, err
	}
	than, err := x.es.ChepIndex(ctx, b)
	if err != nil {
		return 0, err
	}
	var r struct {
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(than, &r); err != nil {
		return 0, fmt.Errorf("search: thân reindex: %w", err)
	}
	return r.Total, nil
}

// BackfillAll = backfillAll(): đưa mọi view chưa xoá (kể cả ẩn) vào alias
// products theo lô 500. Tài liệu hỏng trong lô chỉ đếm vào Errors; cả lô hỏng
// thì dừng và trả lỗi.
func (s *DongBo) BackfillAll(ctx context.Context) (KetQuaBackfill, error) {
	ctx = context.WithoutCancel(ctx)
	var (
		kq  KetQuaBackfill
		sau *string
	)
	for {
		vs, err := s.views.FindAllCursorChoIndex(ctx, productview.BoLocDanhSach{
			CursorID: sau, SapXep: productview.SapXepRecent, Take: loNapLai + 1, BaoGomAn: true,
		})
		if err != nil {
			return KetQuaBackfill{}, err
		}
		con := len(vs) > loNapLai
		if con {
			vs = vs[:loNapLai]
		}
		daIndex, loi, err := s.bulkUpsert(ctx, vs)
		if err != nil {
			return KetQuaBackfill{}, err
		}
		kq.Total += len(vs)
		kq.Indexed += daIndex
		kq.Errors += loi
		s.log.InfoContext(ctx, "search: nạp lại index", slog.Int("total", kq.Total),
			slog.Int("indexed", kq.Indexed), slog.Int("errors", kq.Errors))
		if !con {
			return kq, nil
		}
		sau = &vs[len(vs)-1].ID
	}
}

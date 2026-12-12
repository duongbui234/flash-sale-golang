package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

// SP3 lát 3g: các route ghi của review (review.service.ts,
// review-report.service.ts, review-vote.service.ts, review-admin.service.ts;
// phiếu docs/superpowers/specs/2026-12-12-sp3g-review-ghi.md). Lỗi không phải
// HttpException (Prisma, PG) ⇒ lỗi thường ⇒ 500 như HttpExceptionFilter.

type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

type loiCam string

func (e loiCam) Error() string        { return string(e) }
func (e loiCam) Is(target error) bool { return target == httpx.ErrForbidden }
func (e loiCam) UserMessage() string  { return string(e) }

type loiXungDot string

func (e loiXungDot) Error() string        { return string(e) }
func (e loiXungDot) Is(target error) bool { return target == httpx.ErrConflict }
func (e loiXungDot) UserMessage() string  { return string(e) }

const (
	errMucKhongCo      = loiKhongTimThay("Không tìm thấy mục đơn hàng")
	errKhongSoHuuDon   = loiCam("Bạn không sở hữu đơn hàng này")
	errDonChuaXong     = loiSai("Đơn hàng phải đã hoàn tất mới được đánh giá")
	errThieuMocXong    = loiSai("Đơn hàng thiếu mốc thời gian hoàn tất")
	errQua30Ngay       = loiSai("Đã quá 30 ngày kể từ khi hoàn tất")
	errDaHoanTien      = loiSai("Sản phẩm đã được hoàn tiền, không thể đánh giá")
	errDaDanhGia       = loiXungDot("Bạn đã đánh giá mục đơn hàng này")
	errReviewKhongCo   = loiKhongTimThay("Không tìm thấy đánh giá")
	errCamSua          = loiCam("Không có quyền sửa đánh giá này")
	errCamXoa          = loiCam("Không có quyền xoá đánh giá này")
	errKhongChoSua     = loiSai("Đánh giá không cho phép chỉnh sửa")
	errQua24Gio        = loiSai("Chỉ được chỉnh sửa trong 24 giờ đầu")
	errQua3Lan         = loiSai("Đã chỉnh sửa tối đa 3 lần")
	errTuBaoCao        = loiSai("Không thể tự báo cáo đánh giá của mình")
	errDaBaoCao        = loiXungDot("Bạn đã báo cáo đánh giá này")
	errVoteKhongCo     = loiKhongTimThay("Đánh giá không tồn tại hoặc đã ẩn")
	errDaPhanHoi       = loiXungDot("Đã có phản hồi trước đó")
	errAnKhongPhanHoi  = loiSai("Đánh giá đã ẩn, không thể phản hồi")
	errKhongSoHuuShop  = loiCam("Bạn không sở hữu shop của đánh giá này")
	cuaSoDanhGia       = 30 * 24 * time.Hour // REVIEW_WINDOW_DAYS
	cuaSoSua           = 24 * time.Hour      // EDIT_WINDOW_HOURS
	soLanSuaToiDa      = 3                   // MAX_EDIT_COUNT
	nguongBaoCao       = 3                   // AUTO_FLAG_THRESHOLD
	cuaSoBaoCao        = 24 * time.Hour      // AUTO_FLAG_WINDOW_MS
	loaiTongHop        = "ProductReview"     // OUTBOX_AGGREGATE_TYPES.PRODUCT_REVIEW
	suKienTao          = "review.created"
	suKienSua          = "review.edited"
	suKienPhanHoi      = "review.replied"
	suKienGanCo        = "review.flagged"
	suKienDoiTrangThai = "review.status_changed"
	ttPublished        = "PUBLISHED"
	ttFlagged          = "FLAGGED"
	ttHidden           = "HIDDEN"
	ttRemoved          = "REMOVED"
	pgTrungKhoa        = "23505"
)

// errPrisma đứng cho lỗi Prisma mà Nest để rơi thành 500.
var errPrisma = errors.New("review ghi: lỗi tầng dữ liệu (Nest: 500)")

// khoMedia là phần MinioService mà attachMediaReferences dùng.
type khoMedia interface {
	XacNhan(ctx context.Context, y storage.YeuCauXacNhan) (*storage.XacNhan, error)
}

type ghi struct {
	pool *pgxpool.Pool
	q    *catalogdb.Queries
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
	kho  khoMedia
	// host, tienTo: MINIO_HOST và MINIO_BUCKET_PREFIX của review.service.ts
	// (đọc lúc import, trước .env — NB-104).
	host, tienTo string
}

func (s *ghi) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

func (s *ghi) tx(ctx context.Context, f func(context.Context, *catalogdb.Queries, pgx.Tx) error) error {
	t, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := t.Chay(ctx, func(ctx context.Context, c pgx.Tx) error { return f(ctx, catalogdb.New(c), c) }); err != nil {
		return err
	}
	return t.Commit(ctx)
}

func suKien(loai, id string, payload any) (outbox.SuKien, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return outbox.SuKien{}, err
	}
	return outbox.SuKien{AggregateType: loaiTongHop, AggregateID: id, EventType: loai, Payload: b}, nil
}

func ghiSuKien(ctx context.Context, c pgx.Tx, loai, id string, payload any, luc time.Time) error {
	e, err := suKien(loai, id, payload)
	if err != nil {
		return err
	}
	return outbox.Ghi(ctx, c, e, luc)
}

func laTrungKhoa(err error) bool {
	ma, _ := pg.NhanLoi(err)
	return ma == pgTrungKhoa
}

// truthyChuoi: giá trị JS truthy khi là chuỗi khác rỗng (field đã qua
// IsString/IsUrl nên chỉ còn chuỗi, null hay undefined).
func truthyChuoi(v jsbody.Value) bool { return v.Kieu() == jsbody.KieuChuoi && v.ChuoiWTF8() != "" }

// vang: `?? ` của JS — undefined hay null.
func vang(v jsbody.Value) bool {
	return v.Kieu() == jsbody.KieuUndefined || v.Kieu() == jsbody.KieuNull
}

func chuoiHayNil(v jsbody.Value) *string {
	if v.Kieu() != jsbody.KieuChuoi {
		return nil
	}
	s := v.ChuoiUTF8()
	return &s
}

// hitsJSON = `scan.hits.length ? { hits, score } : Prisma.JsonNull` (JsonNull
// là jsonb `null`, không phải SQL NULL).
func hitsJSON(kq ketQuaQuet) (*string, error) {
	s := "null"
	if len(kq.Hits) > 0 {
		b, err := json.Marshal(struct {
			Hits  []trungTu `json:"hits"`
			Score int       `json:"score"`
		}{kq.Hits, kq.Score})
		if err != nil {
			return nil, err
		}
		s = string(b)
	}
	return &s, nil
}

func trangThaiQuet(kq ketQuaQuet) string {
	if kq.CanCo {
		return ttFlagged
	}
	return ttPublished
}

// quetGiaTri = profanity.scan(dto.comment): không phải chuỗi khác rỗng ⇒ không hit.
func quetGiaTri(v jsbody.Value) ketQuaQuet {
	if !truthyChuoi(v) {
		return ketQuaQuet{}
	}
	return quet(v.ChuoiWTF8())
}

func tuModel(r catalogdb.CatalogProductReview) (Review, error) {
	return tuDong(dongReview{
		ID: r.ID, ProductID: r.ProductID, OrderItemID: r.OrderItemID, UserID: r.UserID, ShopID: r.ShopID,
		Rating: r.Rating, Comment: r.Comment, Images: r.Images, VideoURL: r.VideoUrl, Status: string(r.Status),
		IsVerified: r.IsVerified, SellerReply: r.SellerReply, SellerReplyAt: r.SellerReplyAt,
		HelpfulCount: r.HelpfulCount, EditedAt: r.EditedAt, EditCount: r.EditCount, CreatedAt: r.CreatedAt,
	})
}

func (s *ghi) layReview(ctx context.Context, id string) (*catalogdb.CatalogProductReview, error) {
	rows, err := s.q.GetReview(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].DeletedAt != nil {
		return nil, nil
	}
	return &rows[0], nil
}

// ── create ───────────────────────────────────────────────────────────────

// Tao = ReviewService.create.
func (s *ghi) Tao(ctx context.Context, t jsquery.Than, userID string) (*Review, error) {
	mucID := t.Lay("orderItemId").ChuoiUTF8()
	rows, err := s.q.LoadOrderItemContext(ctx, mucID)
	if err != nil {
		return nil, fmt.Errorf("review create: order item: %w", err)
	}
	if len(rows) == 0 {
		return nil, errMucKhongCo
	}
	c := rows[0]
	if c.OrderUserID == nil || c.OrderUserID.String() != userID {
		return nil, errKhongSoHuuDon
	}
	if c.OrderStatus != "COMPLETED" {
		return nil, errDonChuaXong
	}
	if c.DeliveredAt == nil {
		return nil, errThieuMocXong
	}
	if s.luc().Sub(*c.DeliveredAt) > cuaSoDanhGia {
		return nil, errQua30Ngay
	}
	if c.RefundApproved {
		return nil, errDaHoanTien
	}
	co, err := s.q.ReviewIDByOrderItem(ctx, mucID)
	if err != nil {
		return nil, fmt.Errorf("review create: review cũ: %w", err)
	}
	if len(co) > 0 {
		return nil, errDaDanhGia
	}

	cm := t.Lay("comment")
	kq := quetGiaTri(cm)
	tt := trangThaiQuet(kq)
	anh := t.Lay("images")
	video := t.Lay("videoUrl")
	for _, u := range anh.Mang() {
		if err := kiemMedia(u.ChuoiWTF8(), mediaAnh, s.host, s.tienTo); err != nil {
			return nil, err
		}
	}
	if truthyChuoi(video) {
		if err := kiemMedia(video.ChuoiWTF8(), mediaVideo, s.host, s.tienTo); err != nil {
			return nil, err
		}
	}
	anhJSON := "[]"
	if !vang(anh) {
		anhJSON = string(anh.JSON())
	}
	hits, err := hitsJSON(kq)
	if err != nil {
		return nil, err
	}
	luc := s.luc()
	var moi catalogdb.CatalogProductReview
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, tx pgx.Tx) error {
		var err error
		moi, err = q.CreateReview(ctx, catalogdb.CreateReviewParams{
			ProductID: c.ProductID, OrderID: c.OrderID, OrderItemID: mucID, UserID: userID, ShopID: c.ShopID,
			Rating: int32(t.Lay("rating").So()), Comment: chuoiHayNil(cm), Images: anhJSON,
			VideoUrl: chuoiHayNil(video), Status: tt, ProfanityHits: hits, Luc: luc,
		})
		if err != nil {
			return err
		}
		id := moi.ID.String()
		return ghiSuKien(ctx, tx, suKienTao, id, struct {
			ReviewID    string `json:"reviewId"`
			ProductID   string `json:"productId"`
			UserID      string `json:"userId"`
			ShopID      string `json:"shopId"`
			OrderID     string `json:"orderId"`
			OrderItemID string `json:"orderItemId"`
			Rating      int32  `json:"rating"`
			Status      string `json:"status"`
			IsAutoFlag  bool   `json:"isAutoFlag"`
		}{id, moi.ProductID.String(), moi.UserID.String(), moi.ShopID.String(), moi.OrderID.String(),
			moi.OrderItemID.String(), moi.Rating, string(moi.Status), kq.CanCo}, luc)
	})
	if err != nil {
		if laTrungKhoa(err) {
			return nil, errDaDanhGia
		}
		return nil, fmt.Errorf("review create: %w", err)
	}
	var anhGan []string
	for _, u := range anh.Mang() {
		anhGan = append(anhGan, u.ChuoiWTF8())
	}
	var videoGan string
	if truthyChuoi(video) {
		videoGan = video.ChuoiWTF8()
	}
	if err := s.ganMedia(ctx, moi.ID, userID, anhGan, videoGan); err != nil {
		return nil, err
	}
	out, err := tuModel(moi)
	return &out, err
}

// ganMedia = attachMediaReferences: best-effort sau commit. Lỗi của
// findUnique (không có try) ⇒ 500 dù review đã commit; lỗi của confirmUpload
// chỉ log.
func (s *ghi) ganMedia(ctx context.Context, reviewID uuid.UUID, userID string, anh []string, video string) error {
	type muc struct {
		url  string
		loai int
	}
	var tat []muc
	for _, u := range anh {
		tat = append(tat, muc{u, storage.LoaiAnhReview})
	}
	if video != "" {
		tat = append(tat, muc{video, storage.LoaiVideoReview})
	}
	for _, m := range tat {
		khoa := khoaDoiTuong(m.url)
		if khoa == "" {
			s.log.WarnContext(ctx, "Cannot extract objectKey from URL", "url", m.url)
			continue
		}
		ids, err := s.q.FileObjectIDByKey(ctx, khoa)
		if err != nil {
			return fmt.Errorf("review media: file object: %w", err)
		}
		if len(ids) == 0 {
			s.log.WarnContext(ctx, "FileObject not found for objectKey", "objectKey", khoa, "review", reviewID.String())
			continue
		}
		if s.kho == nil {
			continue
		}
		if _, err := s.kho.XacNhan(ctx, storage.YeuCauXacNhan{
			FileObjectID: ids[0].String(), Loai: m.loai, EntityID: reviewID.String(), UserID: userID,
		}); err != nil {
			s.log.WarnContext(ctx, "confirmUpload failed", "objectKey", khoa, "review", reviewID.String(), "err", err)
		}
	}
	return nil
}

// ── update ───────────────────────────────────────────────────────────────

// Sua = ReviewService.update.
func (s *ghi) Sua(ctx context.Context, id string, t jsquery.Than, userID string) (*Review, error) {
	row, err := s.layReview(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("review update: %w", err)
	}
	if row == nil {
		return nil, errReviewKhongCo
	}
	if row.UserID.String() != userID {
		return nil, errCamSua
	}
	if row.Status == ttHidden || row.Status == ttRemoved {
		return nil, errKhongChoSua
	}
	if s.luc().Sub(row.CreatedAt) > cuaSoSua {
		return nil, errQua24Gio
	}
	if row.EditCount >= soLanSuaToiDa {
		return nil, errQua3Lan
	}
	anh := t.Lay("images")
	video := t.Lay("videoUrl")
	if anh.Kieu() == jsbody.KieuMang {
		for _, u := range anh.Mang() {
			if err := kiemMedia(u.ChuoiWTF8(), mediaAnh, s.host, s.tienTo); err != nil {
				return nil, err
			}
		}
	}
	if truthyChuoi(video) {
		if err := kiemMedia(video.ChuoiWTF8(), mediaVideo, s.host, s.tienTo); err != nil {
			return nil, err
		}
	}

	diemMoi := row.Rating
	if r := t.Lay("rating"); !vang(r) {
		diemMoi = int32(r.So())
	}
	cm := t.Lay("comment")
	var cmMoi *string
	var kq ketQuaQuet
	if cm.Kieu() != jsbody.KieuUndefined {
		cmMoi = chuoiHayNil(cm)
		kq = quetGiaTri(cm)
	} else {
		cmMoi = row.Comment
		if row.Comment != nil && *row.Comment != "" {
			kq = quet(*row.Comment)
		}
	}
	ttMoi := trangThaiQuet(kq)

	anhJSON := string(row.Images)
	if !vang(anh) {
		anhJSON = string(anh.JSON())
	} else if string(row.Images) == "null" {
		// images: (row.images as InputJsonValue) = null ⇒ Prisma từ chối JS
		// null cho field Json (cần Prisma.JsonNull) ⇒ 500 (NB-105).
		return nil, errPrisma
	}
	videoMoi := row.VideoUrl
	if !vang(video) {
		videoMoi = chuoiHayNil(video)
	}
	hits, err := hitsJSON(kq)
	if err != nil {
		return nil, err
	}
	luc := s.luc()
	var moi catalogdb.CatalogProductReview
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, tx pgx.Tx) error {
		var err error
		moi, err = q.EditReview(ctx, catalogdb.EditReviewParams{
			Rating: diemMoi, Comment: cmMoi, Images: anhJSON, VideoUrl: videoMoi, Status: ttMoi,
			ProfanityHits: hits, Luc: &luc, ID: id,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errPrisma // P2025
			}
			return err
		}
		if diemMoi == row.Rating && ttMoi == string(row.Status) {
			return nil
		}
		return ghiSuKien(ctx, tx, suKienSua, id, struct {
			ReviewID   string `json:"reviewId"`
			ProductID  string `json:"productId"`
			OldRating  int32  `json:"oldRating"`
			NewRating  int32  `json:"newRating"`
			PrevStatus string `json:"prevStatus"`
			NextStatus string `json:"nextStatus"`
		}{id, row.ProductID.String(), row.Rating, diemMoi, string(row.Status), ttMoi}, luc)
	})
	if err != nil {
		return nil, fmt.Errorf("review update: %w", err)
	}

	// Media MỚI thêm: images không có trong mảng cũ; video mới khác video cũ.
	var cu []any
	_ = json.Unmarshal(row.Images, &cu)
	var them []string
	if anh.Kieu() == jsbody.KieuMang {
		for _, u := range anh.Mang() {
			s := u.ChuoiWTF8()
			coRoi := false
			for _, x := range cu {
				if xs, ok := x.(string); ok && xs == u.ChuoiUTF8() {
					coRoi = true
					break
				}
			}
			if !coRoi {
				them = append(them, s)
			}
		}
	}
	var videoThem string
	if video.Kieu() != jsbody.KieuUndefined {
		if truthyChuoi(video) && (row.VideoUrl == nil || *row.VideoUrl != video.ChuoiUTF8()) {
			videoThem = video.ChuoiWTF8()
		}
	}
	if len(them) > 0 || videoThem != "" {
		if err := s.ganMedia(ctx, moi.ID, userID, them, videoThem); err != nil {
			return nil, err
		}
	}
	out, err := tuModel(moi)
	return &out, err
}

// ── soft delete ──────────────────────────────────────────────────────────

// Xoa = ReviewService.softDelete.
func (s *ghi) Xoa(ctx context.Context, id, userID string) error {
	row, err := s.layReview(ctx, id)
	if err != nil {
		return fmt.Errorf("review delete: %w", err)
	}
	if row == nil {
		return errReviewKhongCo
	}
	if row.UserID.String() != userID {
		return errCamXoa
	}
	luc := s.luc()
	if err := s.q.SoftDeleteReview(ctx, catalogdb.SoftDeleteReviewParams{Luc: &luc, ID: id}); err != nil {
		return fmt.Errorf("review delete: %w", err)
	}
	return nil
}

// ── report ───────────────────────────────────────────────────────────────

// BaoCao = ReviewReportService.submit.
func (s *ghi) BaoCao(ctx context.Context, id string, t jsquery.Than, userID string) error {
	row, err := s.layReview(ctx, id)
	if err != nil {
		return fmt.Errorf("review report: %w", err)
	}
	if row == nil {
		return errReviewKhongCo
	}
	if row.UserID.String() == userID {
		return errTuBaoCao
	}
	if t.LaMang() {
		// Thân `[]`: dto là mảng ⇒ reason undefined ⇒ Prisma từ chối create (500).
		return errPrisma
	}
	luc := s.luc()
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, tx pgx.Tx) error {
		if err := q.CreateReviewReport(ctx, catalogdb.CreateReviewReportParams{
			ReviewID: id, ReporterID: userID, Reason: t.Lay("reason").ChuoiUTF8(),
			Detail: chuoiHayNil(t.Lay("detail")), Luc: luc,
		}); err != nil {
			return err
		}
		if row.Status != ttPublished {
			return nil
		}
		n, err := q.CountRecentReports(ctx, catalogdb.CountRecentReportsParams{ReviewID: id, Tu: s.luc().Add(-cuaSoBaoCao)})
		if err != nil {
			return err
		}
		if n < nguongBaoCao {
			return nil
		}
		if _, err := q.SetReviewStatus(ctx, catalogdb.SetReviewStatusParams{Status: ttFlagged, Luc: luc, ID: id}); err != nil {
			return err
		}
		return ghiSuKien(ctx, tx, suKienGanCo, id, struct {
			ReviewID  string `json:"reviewId"`
			ProductID string `json:"productId"`
			Reason    string `json:"reason"`
		}{id, row.ProductID.String(), "auto-threshold"}, luc)
	})
	if err != nil {
		if laTrungKhoa(err) {
			return errDaBaoCao
		}
		return fmt.Errorf("review report: %w", err)
	}
	return nil
}

// ── votes ────────────────────────────────────────────────────────────────

// KetQuaVote là `{ voted, helpfulCount }` của toggle.
type KetQuaVote struct {
	Voted        bool  `json:"voted"`
	HelpfulCount int32 `json:"helpfulCount"`
}

// KetQuaBoVote là `{ helpfulCount }` của unvote.
type KetQuaBoVote struct {
	HelpfulCount int32 `json:"helpfulCount"`
}

// Vote = ReviewVoteService.toggle.
func (s *ghi) Vote(ctx context.Context, id, userID string) (*KetQuaVote, error) {
	rows, err := s.q.GetReview(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("review vote: %w", err)
	}
	if len(rows) == 0 || rows[0].DeletedAt != nil || rows[0].Status != ttPublished {
		return nil, errVoteKhongCo
	}
	var out KetQuaVote
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		if _, err := q.LockReview(ctx, id); err != nil {
			return err
		}
		cu, err := q.GetReviewVote(ctx, catalogdb.GetReviewVoteParams{ReviewID: id, UserID: userID})
		if err != nil {
			return err
		}
		luc := s.luc()
		if len(cu) > 0 {
			if err := q.DeleteReviewVote(ctx, cu[0]); err != nil {
				return err
			}
		} else if err := q.CreateReviewVote(ctx, catalogdb.CreateReviewVoteParams{ReviewID: id, UserID: userID, Luc: luc}); err != nil {
			// P2002 do đua bị nuốt ở Nest, nhưng tx PG đã hỏng ⇒ câu sau lỗi ⇒ 500.
			return err
		}
		n, err := q.CountReviewVotes(ctx, id)
		if err != nil {
			return err
		}
		so, err := q.SetHelpfulCount(ctx, catalogdb.SetHelpfulCountParams{N: n, Luc: luc, ID: id})
		if err != nil {
			return err
		}
		if so == 0 {
			return errPrisma
		}
		out = KetQuaVote{Voted: len(cu) == 0, HelpfulCount: n}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("review vote: %w", err)
	}
	return &out, nil
}

// BoVote = ReviewVoteService.unvote: không kiểm review tồn tại; review lạ ⇒
// update 0 dòng ⇒ P2025 ⇒ 500 (NB-103).
func (s *ghi) BoVote(ctx context.Context, id, userID string) (*KetQuaBoVote, error) {
	var out KetQuaBoVote
	err := s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		if _, err := q.LockReview(ctx, id); err != nil {
			return err
		}
		if err := q.DeleteReviewVotesOfUser(ctx, catalogdb.DeleteReviewVotesOfUserParams{ReviewID: id, UserID: userID}); err != nil {
			return err
		}
		n, err := q.CountReviewVotes(ctx, id)
		if err != nil {
			return err
		}
		so, err := q.SetHelpfulCount(ctx, catalogdb.SetHelpfulCountParams{N: n, Luc: s.luc(), ID: id})
		if err != nil {
			return err
		}
		if so == 0 {
			return errPrisma
		}
		out.HelpfulCount = n
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("review unvote: %w", err)
	}
	return &out, nil
}

// ── seller reply ─────────────────────────────────────────────────────────

// PhanHoi = ReviewService.sellerReply.
func (s *ghi) PhanHoi(ctx context.Context, id string, t jsquery.Than, sellerID string) (*Review, error) {
	row, err := s.layReview(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("review reply: %w", err)
	}
	if row == nil {
		return nil, errReviewKhongCo
	}
	if row.SellerReply != nil && *row.SellerReply != "" {
		return nil, errDaPhanHoi
	}
	if row.Status == ttHidden || row.Status == ttRemoved {
		return nil, errAnKhongPhanHoi
	}
	chu, err := s.q.ShopOwnerForReply(ctx, row.ShopID)
	if err != nil {
		return nil, fmt.Errorf("review reply: shop: %w", err)
	}
	if len(chu) == 0 || chu[0].String() != sellerID {
		return nil, errKhongSoHuuShop
	}
	luc := s.luc()
	// Thân `[]` (dto mảng): sellerReply undefined ⇒ Prisma bỏ cột, chỉ đặt
	// sellerReplyAt; cột vẫn rỗng (đã qua kiểm truthy) ⇒ ghi NULL.
	tl := chuoiHayNil(t.Lay("reply"))
	var moi catalogdb.CatalogProductReview
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, tx pgx.Tx) error {
		var err error
		moi, err = q.ReplyReview(ctx, catalogdb.ReplyReviewParams{Reply: tl, Luc: &luc, ID: id})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errPrisma
			}
			return err
		}
		return ghiSuKien(ctx, tx, suKienPhanHoi, id, struct {
			ReviewID  string `json:"reviewId"`
			ProductID string `json:"productId"`
			UserID    string `json:"userId"`
			SellerID  string `json:"sellerId"`
			ShopID    string `json:"shopId"`
		}{id, row.ProductID.String(), row.UserID.String(), sellerID, row.ShopID.String()}, luc)
	})
	if err != nil {
		return nil, fmt.Errorf("review reply: %w", err)
	}
	out, err := tuModel(moi)
	return &out, err
}

// ── moderate ─────────────────────────────────────────────────────────────

// KiemDuyet = ReviewAdminService.moderate.
func (s *ghi) KiemDuyet(ctx context.Context, id string, t jsquery.Than) (*Review, error) {
	row, err := s.layReview(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("review moderate: %w", err)
	}
	if row == nil {
		return nil, errReviewKhongCo
	}
	tt := t.Lay("status").ChuoiUTF8()
	// Thân `[]` (dto mảng): nextStatus undefined ⇒ khác status cũ, update chỉ
	// đặt @updatedAt, payload thiếu key nextStatus.
	var tiep *string
	if !t.LaMang() {
		tiep = &tt
		if string(row.Status) == tt {
			return nil, loiSai("Đánh giá đã ở trạng thái " + tt)
		}
	} else {
		tt = string(row.Status)
	}
	luc := s.luc()
	var moi catalogdb.CatalogProductReview
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, tx pgx.Tx) error {
		var err error
		moi, err = q.SetReviewStatus(ctx, catalogdb.SetReviewStatusParams{Status: tt, Luc: luc, ID: id})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errPrisma
			}
			return err
		}
		return ghiSuKien(ctx, tx, suKienDoiTrangThai, id, struct {
			ReviewID   string  `json:"reviewId"`
			ProductID  string  `json:"productId"`
			Rating     int32   `json:"rating"`
			PrevStatus string  `json:"prevStatus"`
			NextStatus *string `json:"nextStatus,omitempty"`
		}{id, row.ProductID.String(), row.Rating, string(row.Status), tiep}, luc)
	})
	if err != nil {
		return nil, fmt.Errorf("review moderate: %w", err)
	}
	out, err := tuModel(moi)
	return &out, err
}

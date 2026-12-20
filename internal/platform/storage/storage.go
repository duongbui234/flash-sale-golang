// internal/platform/storage/storage.go
//
// Port MinioService (core/storage/minio.service.ts, oracle e250ac0) — SP3 lát
// 3d.2: kiểm loại/MIME/cỡ file, khử trùng theo checksum, ký URL PUT hay form
// POST, xác nhận upload (stat + ghi reference), xoá reference (đếm tham
// chiếu). Cùng thứ tự bước, cùng message, cùng câu SQL. Module upload
// (internal/upload) và catalog/shop (logo) gọi vào đây; không có route.
package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// Loại file (FILE_TYPE của minio.constants.ts).
const (
	LoaiAnhSanPham   = 1
	LoaiAvatar       = 2
	LoaiLogoShop     = 3
	LoaiVideoSP      = 4
	LoaiTaiLieu      = 5
	LoaiBannerCampn  = 6
	LoaiAnhSKU       = 7
	LoaiAnhReview    = 8
	LoaiVideoReview  = 9
	hanPresignGiay   = 5 * 60 // PRESIGNED_URL_EXPIRY
	soLanThuToiDa    = 3      // MAX_RETRY của findOrCreateFileObject
	pgUniqueViolated = "23505"
)

// CacLoai là mọi giá trị FILE_TYPE (cho @IsEnum của DTO).
var CacLoai = []float64{1, 2, 3, 4, 5, 6, 7, 8, 9}

type luat struct {
	max  int64
	mime []string
}

var (
	mimeAnh = []string{"image/jpeg", "image/png", "image/webp"}
	luatCua = map[int]luat{
		LoaiAnhSanPham:  {2 << 20, mimeAnh},
		LoaiAvatar:      {1 << 20, mimeAnh},
		LoaiLogoShop:    {1 << 20, mimeAnh},
		LoaiVideoSP:     {30 << 20, []string{"video/mp4", "video/webm"}},
		LoaiTaiLieu:     {10 << 20, []string{"application/pdf"}},
		LoaiBannerCampn: {5 << 20, mimeAnh},
		LoaiAnhSKU:      {2 << 20, mimeAnh},
		LoaiAnhReview:   {5 << 20, mimeAnh},
		LoaiVideoReview: {50 << 20, []string{"video/mp4", "video/quicktime"}},
	}
)

type loiYeuCauSai string

func (e loiYeuCauSai) Error() string        { return string(e) }
func (e loiYeuCauSai) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiYeuCauSai) UserMessage() string  { return string(e) }

type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

const (
	errLoaiSai        = loiYeuCauSai("Loại file không hợp lệ")
	errFileKhongCo    = loiKhongTimThay("File không tồn tại")
	errUploadThatBai  = loiYeuCauSai("File upload thất bại, vui lòng upload lại")
	errChuaUpload     = loiYeuCauSai("File chưa được upload lên storage")
	errRefKhongCo     = loiKhongTimThay("File reference không tồn tại")
	msgXoaThanhCong   = "Xóa file thành công"
	trangThaiPending  = platformdb.PlatformFileStatusPENDING
	trangThaiXong     = platformdb.PlatformFileStatusCOMPLETED
	trangThaiThatBai  = platformdb.PlatformFileStatusFAILED
	errChuaCauHinhS3  = loiNoiBo("storage: thiếu MINIO_ENDPOINT/MINIO_BUCKET — route upload không chạy được")
	errHetLanThuCheck = loiYeuCauSai("Không thể tạo presigned URL sau nhiều lần thử")
)

type loiNoiBo string

func (e loiNoiBo) Error() string { return string(e) }

// kiem là validate() (minio.service.ts:36): mime so nguyên chuỗi JS (dạng
// WTF-8 — message mang nguyên surrogate lẻ như Nest).
func kiem(loai int, mime string, size float64) error {
	l, ok := luatCua[loai]
	if !ok {
		return errLoaiSai
	}
	hop := false
	for _, m := range l.mime {
		if m == mime {
			hop = true
		}
	}
	if !hop {
		return loiYeuCauSai("Định dạng " + mime + " không được phép")
	}
	if size > float64(l.max) {
		return loiYeuCauSai("File vượt quá " + strconv.FormatInt(l.max>>20, 10) + "MB")
	}
	return nil
}

// CauHinh là các biến MINIO_* MinioService đọc.
type CauHinh struct {
	Endpoint  string
	Port      int
	SSL       bool
	AccessKey string
	SecretKey string
	Bucket    string
}

// Deps của Service.
type Deps struct {
	Pool    *pgxpool.Pool
	CauHinh CauHinh
	HTTP    *http.Client     // client gọi S3; nil ⇒ mặc định (timeout 30 s)
	Now     func() time.Time // nil ⇒ clock.NowUTC
	UUID    func() string    // randomUUID(); nil ⇒ uuid v4 ngẫu nhiên
	Han     pg.HanTx         // hạn tx tương tác (deleteFileReference)
	Logger  *slog.Logger
	// Redis: khoá cron:file-garbage-collector của cron file-gc (gc.go). nil
	// ⇒ DonFile lỗi; các route không dùng.
	Redis *goredis.Client
}

// Service là MinioService.
type Service struct {
	pool   *pgxpool.Pool
	q      *platformdb.Queries
	s3     *S3
	ch     CauHinh
	now    func() time.Time
	uuid   func() string
	han    pg.HanTx
	log    *slog.Logger
	rdb    *goredis.Client
	loiCau error
}

// New dựng Service. Thiếu MINIO_ENDPOINT hay MINIO_BUCKET thì app vẫn chạy
// (Go không bắt buộc MINIO_* như Joi của Nest, để không làm hỏng boot trước
// khi env có đủ) nhưng mọi lời gọi trả 500.
func New(d Deps) *Service {
	s := &Service{pool: d.Pool, q: platformdb.New(d.Pool), ch: d.CauHinh, now: d.Now, uuid: d.UUID, han: d.Han, log: d.Logger,
		rdb: d.Redis}
	if s.now == nil {
		s.now = clock.NowUTC
	}
	if s.uuid == nil {
		s.uuid = uuid.NewString
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if d.CauHinh.Endpoint == "" || d.CauHinh.Bucket == "" {
		s.loiCau = errChuaCauHinhS3
		return s
	}
	c, err := MoiS3(CauHinhS3{Endpoint: d.CauHinh.Endpoint, Port: d.CauHinh.Port, SSL: d.CauHinh.SSL,
		AccessKey: d.CauHinh.AccessKey, SecretKey: d.CauHinh.SecretKey}, d.HTTP)
	if err != nil {
		s.loiCau = err
		return s
	}
	s.s3 = c
	return s
}

func (s *Service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// SanSang: nil khi MINIO_ENDPOINT/MINIO_BUCKET đủ; ngược lại là lỗi mà mọi
// lời gọi trả. Wiring của file-gc gọi lúc boot (Nest getOrThrow MINIO_* —
// thiếu thì không khởi động).
func (s *Service) SanSang() error { return s.loiCau }

// URLFile là getFileUrl: endpoint và cổng nguyên như config (không viết
// thường), giao thức theo MINIO_USE_SSL.
func (s *Service) URLFile(objectKey string) string {
	gt := "http"
	if s.ch.SSL {
		gt = "https"
	}
	return gt + "://" + s.ch.Endpoint + ":" + strconv.Itoa(s.ch.Port) + "/" + s.ch.Bucket + "/" + objectKey
}

// YeuCau là tham số generatePresignedPutUrl/PostPolicy. Mime là chuỗi JS
// (WTF-8) — chỉ vào message; TenGoc, Checksum đã là UTF-8 (dạng ghi DB).
type YeuCau struct {
	Loai     int
	TenGoc   string
	Mime     string
	Size     float64
	Checksum string
}

// TrungLap là kết quả khi checksum đã COMPLETED.
type TrungLap struct {
	IsDuplicate  bool      `json:"isDuplicate"`
	FileObjectID uuid.UUID `json:"fileObjectId"`
	URL          string    `json:"url"`
}

// KetQuaPUT là { isDuplicate:false, fileObjectId, presignedUrl, objectKey }.
type KetQuaPUT struct {
	IsDuplicate  bool      `json:"isDuplicate"`
	FileObjectID uuid.UUID `json:"fileObjectId"`
	PresignedURL string    `json:"presignedUrl"`
	ObjectKey    string    `json:"objectKey"`
}

// KetQuaPOST là { isDuplicate:false, fileObjectId, postURL, formData, objectKey }.
type KetQuaPOST struct {
	IsDuplicate  bool      `json:"isDuplicate"`
	FileObjectID uuid.UUID `json:"fileObjectId"`
	PostURL      string    `json:"postURL"`
	FormData     FormData  `json:"formData"`
	ObjectKey    string    `json:"objectKey"`
}

type fileMoi struct {
	trung bool
	id    uuid.UUID
	key   string
}

// thuMuc là generateFolder: ngày GIỜ ĐỊA PHƯƠNG của tiến trình (getFullYear,
// getMonth, getDate) — TZ của container Go phải trùng Nest.
func thuMuc(t time.Time) string { return t.Local().Format("2006/01/02") }

// duoi là `originalName.split('.').pop() || 'bin'`: không có '.' ⇒ cả tên.
func duoi(ten string) string {
	if i := strings.LastIndexByte(ten, '.'); i >= 0 {
		ten = ten[i+1:]
	}
	if ten == "" {
		return "bin"
	}
	return ten
}

// timHoacTao là findOrCreateFileObject (minio.service.ts:146-211).
func (s *Service) timHoacTao(ctx context.Context, y YeuCau) (fileMoi, error) {
	for lan := 1; lan <= soLanThuToiDa; lan++ {
		cu, err := s.q.GetFileObjectByChecksum(ctx, y.Checksum)
		switch {
		case err == nil:
			if cu.Status == trangThaiXong {
				return fileMoi{trung: true, id: cu.ID, key: cu.ObjectKey}, nil
			}
			if cu.Status == trangThaiPending {
				return fileMoi{id: cu.ID, key: cu.ObjectKey}, nil
			}
			_ = s.q.DeleteFileObject(ctx, cu.ID) // .catch(() => undefined)
		case !errors.Is(err, pgx.ErrNoRows):
			return fileMoi{}, fmt.Errorf("storage: tìm checksum: %w", err)
		}
		luc := s.luc()
		folder := thuMuc(luc)
		r, err := s.q.CreateFileObject(ctx, platformdb.CreateFileObjectParams{
			Checksum: y.Checksum, Bucket: s.ch.Bucket, Folder: folder,
			ObjectKey: folder + "/" + s.uuid() + "." + duoi(y.TenGoc), OriginalName: y.TenGoc,
			MimeType: y.Mime, Size: int32(y.Size), CreatedAt: luc,
		})
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == pgUniqueViolated && lan < soLanThuToiDa {
				continue
			}
			return fileMoi{}, fmt.Errorf("storage: tạo file object: %w", err)
		}
		return fileMoi{id: r.ID, key: r.ObjectKey}, nil
	}
	return fileMoi{}, errHetLanThuCheck
}

func (s *Service) chuanBi(ctx context.Context, y YeuCau) (fileMoi, error) {
	if s.loiCau != nil {
		return fileMoi{}, s.loiCau
	}
	if err := kiem(y.Loai, y.Mime, y.Size); err != nil {
		return fileMoi{}, err
	}
	return s.timHoacTao(ctx, y)
}

// KyPUT là generatePresignedPutUrl. Trả *TrungLap hay *KetQuaPUT.
func (s *Service) KyPUT(ctx context.Context, y YeuCau) (any, error) {
	f, err := s.chuanBi(ctx, y)
	if err != nil {
		return nil, err
	}
	if f.trung {
		return &TrungLap{IsDuplicate: true, FileObjectID: f.id, URL: s.URLFile(f.key)}, nil
	}
	u, err := s.s3.KyPUT(ctx, s.ch.Bucket, f.key, hanPresignGiay, s.now())
	if err != nil {
		return nil, err
	}
	return &KetQuaPUT{FileObjectID: f.id, PresignedURL: u, ObjectKey: f.key}, nil
}

// KyPOST là generatePresignedPostPolicy. Trả *TrungLap hay *KetQuaPOST.
func (s *Service) KyPOST(ctx context.Context, y YeuCau) (any, error) {
	f, err := s.chuanBi(ctx, y)
	if err != nil {
		return nil, err
	}
	if f.trung {
		return &TrungLap{IsDuplicate: true, FileObjectID: f.id, URL: s.URLFile(f.key)}, nil
	}
	het := s.now().Add(hanPresignGiay * time.Second) // new Date(Date.now() + 300 * 1000)
	p, err := s.s3.KyPOST(ctx, s.ch.Bucket, f.key, het, 1, luatCua[y.Loai].max, y.Mime, s.now())
	if err != nil {
		return nil, err
	}
	return &KetQuaPOST{FileObjectID: f.id, PostURL: p.URL, FormData: p.FormData, ObjectKey: f.key}, nil
}

// XacNhan là { fileObjectId, url } của confirmUpload.
type XacNhan struct {
	FileObjectID uuid.UUID `json:"fileObjectId"`
	URL          string    `json:"url"`
}

// YeuCauXacNhan: FileObjectID là chuỗi thô của client (ép ::uuid ở SQL);
// EntityID đã UTF-8.
type YeuCauXacNhan struct {
	FileObjectID string
	Loai         int
	EntityID     string
	UserID       string
}

func (s *Service) batch(ctx context.Context, f func(*platformdb.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return f(platformdb.New(tx)) })
}

func (s *Service) hongVaXoa(ctx context.Context, id uuid.UUID, key string) {
	_ = s.s3.Xoa(ctx, s.ch.Bucket, key) // .catch(() => undefined)
	_ = s.q.MarkFileObjectFailed(ctx, id)
}

// XacNhan là confirmUpload (minio.service.ts:213-311).
func (s *Service) XacNhan(ctx context.Context, y YeuCauXacNhan) (*XacNhan, error) {
	if s.loiCau != nil {
		return nil, s.loiCau
	}
	fo, err := s.q.GetFileObject(ctx, y.FileObjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errFileKhongCo
	}
	if err != nil {
		return nil, fmt.Errorf("storage: đọc file object: %w", err)
	}
	ref := platformdb.CreateFileReferenceParams{FileID: fo.ID, EntityType: int32(y.Loai), EntityID: y.EntityID,
		UploadedBy: y.UserID}
	if fo.Status == trangThaiXong {
		ref.CreatedAt = s.luc()
		var key string
		err := s.batch(ctx, func(q *platformdb.Queries) error {
			if err := q.CreateFileReference(ctx, ref); err != nil {
				return err
			}
			r, err := q.IncFileObjectRef(ctx, fo.ID)
			key = r.ObjectKey
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("storage: reference trùng: %w", err)
		}
		return &XacNhan{FileObjectID: fo.ID, URL: s.URLFile(key)}, nil
	}
	if fo.Status == trangThaiThatBai {
		return nil, errUploadThatBai
	}
	tt, err := s.s3.Stat(ctx, s.ch.Bucket, fo.ObjectKey)
	if err != nil {
		_ = s.q.MarkFileObjectFailed(ctx, fo.ID)
		return nil, errChuaUpload
	}
	if tt.Size != int64(fo.Size) {
		s.hongVaXoa(ctx, fo.ID, fo.ObjectKey)
		return nil, loiYeuCauSai(fmt.Sprintf("Kích thước file không khớp: khai báo %d bytes, thực tế %d bytes", fo.Size, tt.Size))
	}
	if tt.ContentType != "" && tt.ContentType != fo.MimeType {
		s.hongVaXoa(ctx, fo.ID, fo.ObjectKey)
		return nil, loiYeuCauSai("Loại file không khớp: khai báo " + fo.MimeType + ", thực tế " + tt.ContentType)
	}
	if err := kiem(y.Loai, fo.MimeType, float64(fo.Size)); err != nil {
		return nil, err
	}
	ref.CreatedAt = s.luc()
	var key string
	err = s.batch(ctx, func(q *platformdb.Queries) error {
		r, err := q.CompleteFileObject(ctx, fo.ID)
		if err != nil {
			return err
		}
		key = r.ObjectKey
		return q.CreateFileReference(ctx, ref)
	})
	if err != nil {
		return nil, fmt.Errorf("storage: hoàn tất upload: %w", err)
	}
	return &XacNhan{FileObjectID: fo.ID, URL: s.URLFile(key)}, nil
}

// DaXoa là { message: 'Xóa file thành công' }.
type DaXoa struct {
	Message string `json:"message"`
}

// XoaRef là deleteFileReference (minio.service.ts:313-346). Không kiểm ai sở
// hữu reference (NB-085).
func (s *Service) XoaRef(ctx context.Context, refID, userID string) (*DaXoa, error) {
	if s.loiCau != nil {
		return nil, s.loiCau
	}
	r, err := s.q.GetFileReference(ctx, refID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && r.Deleted == 1) {
		return nil, errRefKhongCo
	}
	if err != nil {
		return nil, fmt.Errorf("storage: đọc reference: %w", err)
	}
	luc := s.luc()
	var moi platformdb.DecFileObjectRefRow
	tx, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.Chay(ctx, func(ctx context.Context, c pgx.Tx) error {
		q := platformdb.New(c)
		if _, err := q.SoftDeleteFileReference(ctx, platformdb.SoftDeleteFileReferenceParams{
			DeletedBy: userID, DeletedAt: &luc, ID: r.ID}); err != nil {
			return err
		}
		var err error
		moi, err = q.DecFileObjectRef(ctx, r.FileID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("storage: xoá reference: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if moi.RefCount <= 0 {
		if err := s.s3.Xoa(ctx, s.ch.Bucket, moi.ObjectKey); err == nil {
			_ = s.q.DeleteFileObject(ctx, moi.ID)
		}
	}
	return &DaXoa{Message: msgXoaThanhCong}, nil
}

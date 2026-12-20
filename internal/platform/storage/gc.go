// internal/platform/storage/gc.go
//
// Cron file-gc (spec SP4 §4.9): port FileGarbageCollectorService.sweep
// (core/storage/file-garbage-collector.service.ts, Nest 475ac71) — mỗi giờ,
// dưới khoá Redis `SET cron:file-garbage-collector 1 EX 600 NX`, ba lượt dọn
// file mồ côi (mỗi lượt tối đa 200 dòng): xoá object MinIO trước rồi mới xoá
// dòng platform.file_objects (reference đi theo FK ON DELETE CASCADE).
package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

const (
	khoaGC          = "cron:file-garbage-collector" // LOCK_KEY
	ttlKhoaGC       = 600 * time.Second             // LOCK_TTL_SECONDS
	hanPendingGC    = time.Hour                     // PENDING_GRACE_MS
	hanFailedGC     = 24 * time.Hour                // FAILED_GRACE_MS
	hanMoCoiGC      = 24 * time.Hour                // ORPHAN_BLOB_GRACE_MS
	errGCThieuRedis = loiNoiBo("storage: file-gc thiếu Redis (Deps.Redis)")
)

// ThongKeGC là stats của sweep: số dòng đã dọn theo lượt và số lần
// deleteBlobAndRow trả false (minioFailures — tính cả lỗi xoá dòng sau khi
// blob đã xoá, như Nest).
type ThongKeGC struct {
	Pending, Failed, Orphan, MinioLoi int
}

// fileGC là { id, objectKey } của findMany.
type fileGC struct {
	id  uuid.UUID
	key string
}

// DonFile là sweep. Khoá Redis đang bị giữ ⇒ bỏ nhịp (ThongKeGC rỗng, nil),
// KHÔNG xoá key của bên giữ. Giữ được ⇒ ba lượt rồi luôn DEL key (finally).
// Lỗi (Nest ném, @Cron "nack" — phán quyết R-10): SET khoá lỗi; một lượt
// findMany lỗi (các lượt sau không chạy, không log tổng); DEL lỗi. Lỗi xoá
// object hay xoá dòng KHÔNG phải lỗi của nhịp: chỉ đếm vào MinioLoi và log
// warn. Thiếu MINIO_* hay Redis ⇒ lỗi trước khi chạm khoá.
func (s *Service) DonFile(ctx context.Context) (ThongKeGC, error) {
	if s.loiCau != nil {
		return ThongKeGC{}, s.loiCau
	}
	if s.rdb == nil {
		return ThongKeGC{}, errGCThieuRedis
	}
	ok, err := cron.KhoaRedis(ctx, s.rdb, khoaGC, ttlKhoaGC)
	if err != nil {
		return ThongKeGC{}, fmt.Errorf("storage: file-gc giữ khoá: %w", err)
	}
	if !ok {
		s.log.DebugContext(ctx, "Lock occupied, skip tick")
		return ThongKeGC{}, nil
	}
	tk, err := s.quetFile(ctx)
	if errDel := s.rdb.Del(context.WithoutCancel(ctx), khoaGC).Err(); errDel != nil {
		// finally ném: lỗi của finally thay lỗi của try (nếu có), như JS.
		err = fmt.Errorf("storage: file-gc nhả khoá: %w", errDel)
	}
	return tk, err
}

// quetFile là thân try của sweep: ba lượt theo đúng thứ tự Nest, mỗi lượt
// đọc đồng hồ app một lần (`new Date(Date.now() - GRACE)`).
func (s *Service) quetFile(ctx context.Context) (ThongKeGC, error) {
	var tk ThongKeGC
	pending, err := s.dsTheoTrangThai(ctx, trangThaiPending, hanPendingGC)
	if err != nil {
		return tk, err
	}
	s.donLuot(ctx, pending, &tk.Pending, &tk.MinioLoi)

	failed, err := s.dsTheoTrangThai(ctx, trangThaiThatBai, hanFailedGC)
	if err != nil {
		return tk, err
	}
	s.donLuot(ctx, failed, &tk.Failed, &tk.MinioLoi)

	rows, err := s.q.ListFileGCOrphan(ctx, s.luc().Add(-hanMoCoiGC))
	if err != nil {
		return tk, fmt.Errorf("storage: file-gc liệt kê COMPLETED mồ côi: %w", err)
	}
	orphan := make([]fileGC, 0, len(rows))
	for _, r := range rows {
		orphan = append(orphan, fileGC{r.ID, r.ObjectKey})
	}
	s.donLuot(ctx, orphan, &tk.Orphan, &tk.MinioLoi)

	if tong := tk.Pending + tk.Failed + tk.Orphan; tong > 0 || tk.MinioLoi > 0 {
		s.log.InfoContext(ctx, fmt.Sprintf("GC sweep done — pending:%d failed:%d orphan:%d minioFailures:%d",
			tk.Pending, tk.Failed, tk.Orphan, tk.MinioLoi))
	} else {
		s.log.DebugContext(ctx, "GC sweep: nothing to clean")
	}
	return tk, nil
}

// dsTheoTrangThai: lượt PENDING/FAILED — status = tt, created_at < now − han.
func (s *Service) dsTheoTrangThai(ctx context.Context, tt platformdb.PlatformFileStatus, han time.Duration) ([]fileGC, error) {
	rows, err := s.q.ListFileGCTheoTrangThai(ctx, platformdb.ListFileGCTheoTrangThaiParams{
		Status: tt, Cutoff: s.luc().Add(-han)})
	if err != nil {
		return nil, fmt.Errorf("storage: file-gc liệt kê %s: %w", tt, err)
	}
	ds := make([]fileGC, 0, len(rows))
	for _, r := range rows {
		ds = append(ds, fileGC{r.ID, r.ObjectKey})
	}
	return ds, nil
}

// donLuot chạy deleteBlobAndRow cho từng file theo thứ tự id; true ⇒ *daDon++,
// false ⇒ *loi++.
func (s *Service) donLuot(ctx context.Context, ds []fileGC, daDon, loi *int) {
	for _, f := range ds {
		if s.xoaBlobVaDong(ctx, f) {
			*daDon++
		} else {
			*loi++
		}
	}
}

// xoaBlobVaDong là deleteBlobAndRow (:105-123): removeObject trước — lỗi mà
// message khớp /NoSuchKey|NotFound/i (xoaNhuDaXoa) coi như đã xoá, lỗi khác ⇒
// warn rồi false, giữ dòng để nhịp sau thử lại; rồi xoá dòng — lỗi (kể cả
// không còn dòng nào để xoá: Prisma P2025) ⇒ warn rồi false.
func (s *Service) xoaBlobVaDong(ctx context.Context, f fileGC) bool {
	if err := s.s3.Xoa(ctx, s.ch.Bucket, f.key); err != nil && !xoaNhuDaXoa(err, f.key) {
		s.log.WarnContext(ctx, "MinIO removeObject failed for "+f.key+": "+err.Error())
		return false
	}
	if _, err := s.q.DeleteFileObjectGC(ctx, f.id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errors.New("không còn dòng để xoá (Prisma P2025)")
		}
		s.log.WarnContext(ctx, "Prisma delete failed for "+f.id.String()+": "+err.Error())
		return false
	}
	return true
}

// xoaNhuDaXoa: `e instanceof Error && /NoSuchKey|NotFound/i.test(e.message)`
// (:110) trên message mà minio-js 8.0.7 + Node đưa cho cùng lỗi (thongDiepJS).
// /i không cờ u chỉ gập chữ ASCII (Canonicalize của ECMAScript không đưa ký tự
// ≥ 128 về ASCII) nên so trên bản hạ chữ ASCII.
func xoaNhuDaXoa(err error, key string) bool {
	m := thuongASCII(thongDiepJS(err, key))
	return strings.Contains(m, "nosuchkey") || strings.Contains(m, "notfound")
}

// thongDiepJS: e.message của lỗi tương ứng bên Nest.
//   - ErrTenObject ⇒ InvalidObjectNameError 'Invalid object name: <key>'.
//   - *LoiS3 ⇒ LoiS3.thongDiepJS (parseResponseError / parseError).
//   - DNS không có tên (NXDOMAIN) ⇒ 'getaddrinfo ENOTFOUND <host>' — KHỚP
//     /NotFound/i: Nest coi object đã xoá và xoá dòng, blob còn nguyên trên
//     MinIO (NB-113, port nguyên).
//   - còn lại (từ chối kết nối, reset, hết hạn, TLS…): message của Node không
//     chứa hai mẫu ⇒ "" (không dùng err.Error() của Go: URL trong đó mang key,
//     Node thì không).
func thongDiepJS(err error, key string) string {
	var l *LoiS3
	var dns *net.DNSError
	switch {
	case errors.Is(err, ErrTenObject):
		return "Invalid object name: " + key
	case errors.As(err, &l):
		return l.thongDiepJS()
	case errors.As(err, &dns) && dns.IsNotFound:
		return "getaddrinfo ENOTFOUND " + dns.Name
	}
	return ""
}

// thongDiepJS của LoiS3 (minio-js internal/xml-parser.js parseResponseError):
// có thân ⇒ parseError: message là <Message> của XML (fast-xml-parser cắt
// khoảng trắng; vắng ⇒ ”); không thân ⇒ chuỗi cố định theo mã, mã khác lấy
// x-minio-error-desc khi có cả x-minio-error-code, không thì ”.
func (l *LoiS3) thongDiepJS() string {
	if l.coThan {
		return strings.TrimSpace(l.Msg)
	}
	switch l.Status {
	case 301:
		return "Moved Permanently"
	case 307:
		return "Are you using the correct endpoint URL?"
	case 403:
		return "Valid and authorized credentials required"
	case 404:
		return "Not Found"
	case 405, 501:
		return "Method Not Allowed"
	case 503:
		return "Please reduce your request rate."
	}
	if l.maMinio != "" && l.moTaMinio != "" {
		return l.moTaMinio
	}
	return ""
}

// thuongASCII hạ chữ hoa ASCII, giữ nguyên mọi byte khác.
func thuongASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// JobDonFile: @Cron(CronExpression.EVERY_HOUR) = phút 0 mỗi giờ. Lỗi chỉ log;
// nhịp sau chạy tiếp (khoá có TTL 600 s nên một nhịp chết giữa chừng không
// khoá vĩnh viễn).
func (s *Service) JobDonFile() cron.Job {
	return cron.Job{Ten: worker.FileGC, BieuThuc: "0 0 * * * *", Chay: func(ctx context.Context) {
		if _, err := s.DonFile(ctx); err != nil {
			s.log.ErrorContext(ctx, "file-gc: nhịp lỗi", slog.String("err", err.Error()))
		}
	}}
}

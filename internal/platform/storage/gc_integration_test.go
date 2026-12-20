package storage

// Integration test của cron file-gc (spec SP4 §4.9) trên Postgres THẬT
// (database trắng riêng, test/testdb), Redis DB 15 (test/testredis, khoá
// file) và MinIO giả của replaydiff (S3Gia: bảng zz_s3.objects, kiểm chữ ký
// SigV4 mọi request). Đồng hồ app ghim: mốc 1 giờ / 24 giờ tính theo nó như
// Date.now() của Nest. Skip khi -short.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// gioGC: đồng hồ app của các test file-gc.
var gioGC = time.Date(2026, 11, 14, 3, 4, 5, 678e6, time.UTC)

type moiTruongGC struct {
	pool *pgxpool.Pool
	rdb  *goredis.Client
	s3   *replaydiff.S3Gia
	svc  *Service
}

func moiTruongDonFile(t *testing.T) moiTruongGC {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres, Redis")
	}
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA zz_s3;
		CREATE TABLE zz_s3.objects (key text PRIMARY KEY, size bigint NOT NULL, content_type text)`); err != nil {
		t.Fatal(err)
	}
	rdb := testredis.DB15(t)
	s3 := replaydiff.MoS3Gia()
	t.Cleanup(s3.Srv.Close)
	s3.DatPool(pool)
	svc := New(Deps{
		Pool: pool, Redis: rdb, Now: func() time.Time { return gioGC },
		CauHinh: CauHinh{Endpoint: "127.0.0.1", Port: s3.Cong(), AccessKey: replaydiff.S3GiaAccessKey,
			SecretKey: replaydiff.S3GiaSecretKey, Bucket: replaydiff.S3GiaBucket},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return moiTruongGC{pool: pool, rdb: rdb, s3: s3, svc: svc}
}

// themFile thêm một file_objects (id tận cùng so, key k<so>) tạo lúc
// gioGC − tuoi, kèm object trên MinIO giả (ct là Content-Type; "x-loi-500" ⇒
// DELETE trả 500; nil ⇒ không có object).
func (m moiTruongGC) themFile(t *testing.T, so int, trangThai string, refCount int, tuoi time.Duration, ct *string) {
	t.Helper()
	ctx := context.Background()
	id := fmt.Sprintf("01900000-0000-7000-8000-%012d", so)
	key := fmt.Sprintf("2026/11/01/k%04d.png", so)
	if _, err := m.pool.Exec(ctx, `INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key,
		original_name, mime_type, size, ref_count, status, created_at)
		VALUES ($1, $2, 'flashsale', '2026/11/01', $3, 'a.png', 'image/png', 10, $4, $5::platform."FileStatus", $6)`,
		id, "ck-"+id, key, refCount, trangThai, gioGC.Add(-tuoi)); err != nil {
		t.Fatal(err)
	}
	if ct != nil {
		if _, err := m.pool.Exec(ctx, `INSERT INTO zz_s3.objects (key, size, content_type) VALUES ($1, 10, $2)`, key, *ct); err != nil {
			t.Fatal(err)
		}
	}
}

func (m moiTruongGC) fileCon(t *testing.T) []string {
	t.Helper()
	rows, err := m.pool.Query(context.Background(), `SELECT object_key FROM platform.file_objects ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func chuoi(s string) *string { return &s }

// TestDonFile_BaLuot: ba lượt (PENDING > 1 giờ, FAILED > 24 giờ, COMPLETED
// ref_count ≤ 0 > 24 giờ), mỗi lượt tối đa 200 dòng theo id tăng; mốc so
// nghiêm ngặt (created_at < cutoff: đúng 1 giờ thì giữ); DELETE MinIO rồi mới
// xoá dòng; MinIO lỗi (500, thử lại một lần như minio-js) ⇒ giữ dòng, đếm
// minioFailures; object không có
// trên MinIO (DELETE vẫn 204) ⇒ xoá dòng; khoá Redis nhả sau nhịp.
func TestDonFile_BaLuot(t *testing.T) {
	m := moiTruongDonFile(t)
	png := chuoi("image/png")
	gio, ngay := time.Hour, 24*time.Hour
	for i := 1; i <= 202; i++ { // 202 PENDING quá hạn: lượt 1 chỉ lấy 200 id nhỏ nhất
		m.themFile(t, i, "PENDING", 0, gio+time.Second, png)
	}
	m.themFile(t, 300, "PENDING", 0, gio, png)                               // đúng mốc: giữ
	m.themFile(t, 301, "FAILED", 0, ngay+time.Second, nil)                   // không có object: vẫn xoá
	m.themFile(t, 302, "FAILED", 0, ngay-time.Second, png)                   // chưa tới: giữ
	m.themFile(t, 303, "COMPLETED", 0, ngay+time.Second, png)                // mồ côi
	m.themFile(t, 304, "COMPLETED", -1, ngay+time.Second, png)               // ref âm: lte 0
	m.themFile(t, 305, "COMPLETED", 1, 30*ngay, png)                         // còn tham chiếu: giữ
	m.themFile(t, 306, "COMPLETED", 0, ngay+time.Second, chuoi("x-loi-500")) // MinIO 500: giữ
	m.themFile(t, 307, "FAILED", 0, 2*ngay, png)
	vet := testredis.GhiVet(m.rdb)

	tk, err := m.svc.DonFile(context.Background())
	if err != nil {
		t.Fatalf("DonFile: %v", err)
	}
	if muon := (ThongKeGC{Pending: 200, Failed: 2, Orphan: 2, MinioLoi: 1}); tk != muon {
		t.Fatalf("thống kê = %+v, muốn %+v", tk, muon)
	}
	var muonS3 []replaydiff.ThaoTacS3
	// 306: MinIO 500 ⇒ requestWithRetry gửi lại một lần (hai DELETE).
	for _, so := range append(append(dayTu(1, 200), 301, 307), 303, 304, 306, 306) {
		muonS3 = append(muonS3, replaydiff.ThaoTacS3{Method: "DELETE", Key: fmt.Sprintf("2026/11/01/k%04d.png", so)})
	}
	if got := m.s3.LayThaoTac(); !slices.Equal(got, muonS3) {
		t.Fatalf("thao tác MinIO (%d) khác thứ tự muốn (%d); 8 cuối: %v", len(got), len(muonS3), got[max(0, len(got)-8):])
	}
	muonCon := []string{"2026/11/01/k0201.png", "2026/11/01/k0202.png", "2026/11/01/k0300.png",
		"2026/11/01/k0302.png", "2026/11/01/k0305.png", "2026/11/01/k0306.png"}
	if got := m.fileCon(t); !slices.Equal(got, muonCon) {
		t.Fatalf("file còn %v, muốn %v", got, muonCon)
	}
	lenh := vet.Lay()
	if len(lenh) != 2 || strings.Join(lenh[0], " ") != "SET cron:file-garbage-collector 1 ex 600 nx" ||
		strings.Join(lenh[1], " ") != "DEL cron:file-garbage-collector" {
		t.Fatalf("lệnh Redis = %q, muốn SET … EX 600 NX rồi DEL", lenh)
	}
	if k := m.s3.SaiKy.Load(); k != 0 {
		t.Fatalf("%d request sai chữ ký: %v", k, m.s3.Loi())
	}
}

func dayTu(a, b int) []int {
	var ra []int
	for i := a; i <= b; i++ {
		ra = append(ra, i)
	}
	return ra
}

// TestDonFile_KhoaDangGiu_BoQua: key cron:file-garbage-collector đã có (pod
// khác đang quét) ⇒ bỏ nhịp: không đọc DB, không gọi MinIO, KHÔNG xoá key của
// bên kia (Nest return trước try/finally).
func TestDonFile_KhoaDangGiu_BoQua(t *testing.T) {
	m := moiTruongDonFile(t)
	ctx := context.Background()
	m.themFile(t, 1, "PENDING", 0, 2*time.Hour, chuoi("image/png"))
	if err := m.rdb.Set(ctx, "cron:file-garbage-collector", "pod-khac", 600*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	tk, err := m.svc.DonFile(ctx)
	if err != nil || tk != (ThongKeGC{}) {
		t.Fatalf("DonFile = (%+v, %v), muốn bỏ nhịp", tk, err)
	}
	if got := m.s3.LayThaoTac(); len(got) != 0 {
		t.Fatalf("gọi MinIO %v khi đang bị khoá", got)
	}
	if v, _ := m.rdb.Get(ctx, "cron:file-garbage-collector").Result(); v != "pod-khac" {
		t.Fatalf("key khoá = %q, muốn giữ nguyên pod-khac", v)
	}
	if got := m.fileCon(t); len(got) != 1 {
		t.Fatalf("file còn %v, muốn giữ nguyên", got)
	}
}

// TestDonFile_XoaDongLoi: DELETE dòng lỗi (trigger RAISE) hay không xoá được
// dòng nào (trigger BEFORE trả NULL ⇒ Prisma P2025) ⇒ deleteBlobAndRow trả
// false ⇒ đếm vào minioFailures dù blob đã xoá — như Nest.
func TestDonFile_XoaDongLoi(t *testing.T) {
	m := moiTruongDonFile(t)
	ctx := context.Background()
	m.themFile(t, 1, "PENDING", 0, 2*time.Hour, chuoi("image/png"))
	m.themFile(t, 2, "PENDING", 0, 2*time.Hour, chuoi("image/png"))
	m.themFile(t, 3, "PENDING", 0, 2*time.Hour, chuoi("image/png"))
	if _, err := m.pool.Exec(ctx, `
		CREATE FUNCTION public.chan_xoa() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF OLD.object_key LIKE '%k0001.png' THEN RAISE EXCEPTION 'chặn xoá'; END IF;
		  IF OLD.object_key LIKE '%k0002.png' THEN RETURN NULL; END IF;
		  RETURN OLD;
		END $$;
		CREATE TRIGGER chan_xoa BEFORE DELETE ON platform.file_objects FOR EACH ROW EXECUTE FUNCTION public.chan_xoa()`); err != nil {
		t.Fatal(err)
	}
	tk, err := m.svc.DonFile(ctx)
	if err != nil || tk != (ThongKeGC{Pending: 1, MinioLoi: 2}) {
		t.Fatalf("DonFile = (%+v, %v), muốn pending 1, minioFailures 2", tk, err)
	}
	if got := m.s3.LayThaoTac(); len(got) != 3 {
		t.Fatalf("thao tác MinIO %v, muốn 3 DELETE", got)
	}
	if got := m.fileCon(t); !slices.Equal(got, []string{"2026/11/01/k0001.png", "2026/11/01/k0002.png"}) {
		t.Fatalf("file còn %v", got)
	}
}

// TestDonFile_KhongCauHinhS3_Loi: thiếu MINIO_ENDPOINT/BUCKET ⇒ lỗi ngay,
// không chạm khoá (Nest không boot được khi thiếu MINIO_*).
func TestDonFile_KhongCauHinhS3_Loi(t *testing.T) {
	s := New(Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if _, err := s.DonFile(context.Background()); err == nil {
		t.Fatal("DonFile không cấu hình S3 không lỗi")
	}
	if s.SanSang() == nil {
		t.Fatal("SanSang() = nil khi thiếu MINIO_*")
	}
}

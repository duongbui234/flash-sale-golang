// Package testredis dựng client Redis THẬT trên logical DB 15 cho test cần
// FLUSHDB hay key cố định (spec SP2 A27; hợp đồng 2a §0 "Redis DB 15"), và ghi
// vết lệnh mà một client go-redis gửi (GhiVet) để so với vết của Nest (spec
// SP2 §4.3, §10.3).
//
// Mọi người dùng DB 15 đi dưới CÙNG một khoá file độc quyền DuongDanKhoa()
// (flock(2) LOCK_EX): test Go của mọi package (`go test` chạy các package
// song song, mỗi package một tiến trình), replay golden ở cmd/api, probe Node
// hay Python. Không có khoá chung, FLUSHDB của tiến trình này xoá state của
// tiến trình kia giữa chừng. Python: fcntl.flock(f, fcntl.LOCK_EX) trên file
// mở từ DuongDanKhoa(); shell: `flock <DuongDanKhoa()> <lệnh>`.
//
// Cùng mẫu với test/testdb: file không phải _test.go nhưng chỉ file test
// import; chỉ phụ thuộc go-redis và stdlib.
//
// An toàn hạ tầng (sau sự cố 2026-10-07: một ca đỏ gửi SWAPDB 15 0 lên Redis
// dùng chung và xoá dữ liệu dev DB 0):
//   - DB 15 nằm CHUNG instance với DB 0/1 mà NestJS và Go dev dùng, và với
//     một dự án khác (Laravel). FLUSHDB chỉ đi trên kết nối mà CLIENT INFO báo
//     db=15 (kiemRoiFlush).
//   - Lệnh xuyên DB hay toàn server — SWAPDB, MOVE, FLUSHALL, SELECT khác 15,
//     CONFIG SET, DEBUG, SHUTDOWN, REPLICAOF, MIGRATE, COPY … DB, EVAL lạ — CẤM
//     gửi tới Redis thật, kể cả dạng tưởng vô hại (SELECT 15, SWAPDB 15 15,
//     CONFIG GET). Bước dựng tuỳ ý của golden offline và authdiff chỉ nhận 8
//     lệnh ghi đơn giản trên một key của authdiff.LenhRedisDuoc.
//   - Ca đỏ của chốt an toàn (lệnh cấm, DB sai, tên database sai) KHÔNG BAO GIỜ
//     chạm hạ tầng thật: kiểm ở hàm thuần, hay chạy với Redis/Postgres trỏ địa
//     chỉ chết 127.0.0.1:9 — thiếu chốt thì chỉ lỗi kết nối, không phá dữ liệu.
//     "Thấy đỏ trước" trên Redis thật khi chưa có chốt là cấm.
//   - Nghi đã chạm dev: dừng, chỉ đọc để xác nhận (INFO commandstats, INFO
//     keyspace, SCAN), báo chủ dự án; không tự khôi phục.
package testredis

import (
	"context"
	"encoding"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// soDB là logical DB của mọi test cần FLUSHDB. NestJS và Go dev dùng
// REDIS_DB (0): không bao giờ FLUSHDB ở đó.
const soDB = 15

// DuongDanKhoa trả đường dẫn khoá file chung của mọi người dùng Redis DB 15:
// os.TempDir()/flash-sale-golang-redis-db15.lock. os.TempDir() theo TMPDIR
// (vắng hay rỗng thì /tmp); scripts/probe/p-auth-offline.mjs (DUONG_KHOA) và
// scripts/capture-golden.sh (KHOA_DB15) tính đúng luật đó (không os.tmpdir()
// của Node hay tempfile.gettempdir() của Python: hai hàm đó lùi về TMP, TEMP):
// mọi tiến trình dùng chung DB 15 phải chạy với cùng TMPDIR.
func DuongDanKhoa() string {
	return filepath.Join(os.TempDir(), "flash-sale-golang-redis-db15.lock")
}

// DB15 trả client go-redis vào logical DB 15 của Redis thật: REDIS_HOST,
// REDIS_PORT (vắng thì 6379 như config), REDIS_PASSWORD; KHÔNG theo REDIS_DB.
// Trước khi trả: giữ khoá file DuongDanKhoa() tới hết t (kể cả mọi test con),
// rồi kiểm CLIENT INFO của một kết nối có trường "db=15" và FLUSHDB trên CHÍNH
// kết nối đó. Khi t xong: kiểm và FLUSHDB lần nữa, đóng client, rồi mới nhả
// khoá.
//
// Gọi lồng — t, hay một test tổ tiên của t, đang giữ khoá trong tiến trình
// này — thì không khoá lại (flock trên một fd mới của cùng tiến trình sẽ chờ
// chính nó mãi) nhưng vẫn kiểm và FLUSHDB đầu, cuối như thường. Hai test không
// lồng nhau, kể cả hai test con anh em, thì chờ nhau. Hệ quả: các test con
// t.Parallel dưới một test cha đang giữ khoá dùng DB 15 CÙNG LÚC, và FLUSHDB
// của con này xoá dữ liệu của con kia — test cha đừng gọi DB15 khi các con
// chạy song song.
//
// Skip khi -short. Fatal khi thiếu REDIS_HOST, khi REDIS_DB của môi trường là
// 15 (FLUSHDB sẽ xoá dữ liệu mà Nest và Go dev dùng), khi không nối được, hay
// khi kết nối không ở DB 15.
func DB15(t testing.TB) *goredis.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short (cần Redis thật, DB 15)")
	}
	opt, err := tuyChonTuEnv()
	if err != nil {
		t.Fatal(err)
	}
	return moDB15(t, opt, DuongDanKhoa())
}

// tuyChonTuEnv dựng Options của DB15 từ env của tiến trình test.
func tuyChonTuEnv() (*goredis.Options, error) {
	host := os.Getenv("REDIS_HOST")
	if host == "" {
		return nil, errors.New("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	port := os.Getenv("REDIS_PORT")
	if port == "" {
		port = "6379"
	}
	if n, err := strconv.Atoi(os.Getenv("REDIS_DB")); err == nil && n == soDB {
		return nil, fmt.Errorf("REDIS_DB = %d trùng DB thử của testredis — không FLUSHDB DB mà NestJS và Go dev dùng", n)
	}
	return &goredis.Options{Addr: net.JoinHostPort(host, port), Password: os.Getenv("REDIS_PASSWORD"), DB: soDB}, nil
}

// moDB15 là thân của DB15 với Options và đường dẫn khoá cho trước (test của
// package dùng Redis giả và khoá trong t.TempDir()).
func moDB15(t testing.TB, opt *goredis.Options, duongKhoa string) *goredis.Client {
	t.Helper()
	giuKhoa(t, duongKhoa)
	rdb := goredis.NewClient(opt)
	// Cleanup chạy theo thứ tự ngược: FLUSHDB cuối, đóng client, rồi mới nhả
	// khoá (giuKhoa đăng ký trước).
	t.Cleanup(func() { _ = rdb.Close() })
	if err := kiemRoiFlush(rdb); err != nil {
		t.Fatalf("Redis DB %d lúc đầu test: %v", soDB, err)
	}
	t.Cleanup(func() {
		if err := kiemRoiFlush(rdb); err != nil {
			t.Errorf("Redis DB %d lúc cuối test: %v", soDB, err)
		}
	})
	return rdb
}

// kiemRoiFlush chạy CLIENT INFO rồi FLUSHDB trên CÙNG một kết nối: FLUSHDB
// chỉ đi khi CLIENT INFO của chính kết nối đó có trường db=15.
func kiemRoiFlush(rdb *goredis.Client) error {
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	cn := rdb.Conn()
	defer cn.Close()
	info, err := cn.Do(ctx, "CLIENT", "INFO").Text()
	if err != nil {
		return fmt.Errorf("CLIENT INFO: %w", err)
	}
	if !laDB15(info) {
		db := "vắng"
		for _, f := range strings.Fields(info) {
			if strings.HasPrefix(f, "db=") {
				db = f
			}
		}
		return fmt.Errorf("CLIENT INFO không có db=%d (trường db: %s) — không FLUSHDB", soDB, db)
	}
	if err := cn.FlushDB(ctx).Err(); err != nil {
		return fmt.Errorf("FLUSHDB: %w", err)
	}
	return nil
}

// laDB15: CLIENT INFO có một trường (cách nhau bằng khoảng trắng) đúng bằng
// "db=15".
func laDB15(info string) bool {
	return slices.Contains(strings.Fields(info), "db="+strconv.Itoa(soDB))
}

var (
	muKhoa sync.Mutex
	// dangGiu: khoá file đang giữ trong tiến trình này, theo
	// "<đường dẫn>\x00<tên test giữ>".
	dangGiu = map[string]bool{}
)

// giuKhoa giữ flock LOCK_EX trên duong tới hết t; không làm gì khi t hay một
// test tổ tiên của t (theo t.Name(): "Cha/Con/…") đang giữ khoá đó.
func giuKhoa(t testing.TB, duong string) {
	t.Helper()
	ten := t.Name()
	muKhoa.Lock()
	long := toTienDangGiu(duong, ten)
	muKhoa.Unlock()
	if long {
		return
	}
	f, err := os.OpenFile(duong, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		t.Fatalf("mở khoá %s: %v", duong, err)
	}
	if err := flock(f, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			t.Fatalf("khoá %s: %v", duong, err)
		}
		t.Logf("chờ khoá %s: một test hay tiến trình khác đang dùng Redis DB %d", duong, soDB)
		if err := flock(f, syscall.LOCK_EX); err != nil {
			_ = f.Close()
			t.Fatalf("khoá %s: %v", duong, err)
		}
	}
	khoa := duong + "\x00" + ten
	muKhoa.Lock()
	dangGiu[khoa] = true
	muKhoa.Unlock()
	t.Cleanup(func() {
		muKhoa.Lock()
		delete(dangGiu, khoa)
		muKhoa.Unlock()
		_ = flock(f, syscall.LOCK_UN)
		_ = f.Close()
	})
}

// toTienDangGiu: có khoá duong của chính ten hay của một tổ tiên của ten.
// Gọi khi đang giữ muKhoa.
func toTienDangGiu(duong, ten string) bool {
	for k := range dangGiu {
		d, g, _ := strings.Cut(k, "\x00")
		if d == duong && (ten == g || strings.HasPrefix(ten, g+"/")) {
			return true
		}
	}
	return false
}

// KhoaBan báo khoá file duong (thường là DuongDanKhoa()) đang bị một fd khác
// giữ: mở fd MỚI rồi thử LOCK_EX|LOCK_NB. flock(2) gắn với open file
// description, nên fd mới của cùng tiến trình cũng bị chặn như tiến trình
// khác — true có thể do tiến trình khác giữ; muốn phép kiểm "đang giữ" có
// răng thì gọi ở test mà không tổ tiên nào giữ khoá.
func KhoaBan(t testing.TB, duong string) bool {
	t.Helper()
	f, err := os.OpenFile(duong, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = flock(f, syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = flock(f, syscall.LOCK_UN)
		return false
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("thử khoá %s: %v", duong, err)
	}
	return true
}

// flock gọi flock(2), thử lại khi bị tín hiệu cắt ngang.
func flock(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// Vet là nhật ký lệnh mà một client go-redis gửi, theo thứ tự gửi. Mỗi lệnh
// là tên viết HOA rồi các tham số, mỗi tham số là đúng chuỗi go-redis ghi lên
// dây (internal/proto Writer.WriteArg của go-redis v9.22.0: số thực dạng 'f'
// ngắn nhất, bool thành 1/0, time.Duration thành số nano giây, time.Time
// thành RFC3339Nano…).
type Vet struct {
	mu   sync.Mutex
	lenh [][]string
}

// GhiVet gắn vào rdb một hook ghi MỌI lệnh client gửi từ lúc gắn, khi lệnh
// xong (kể cả lệnh lỗi kết nối), nên lệnh chạy tuần tự có trong vết đúng thứ
// tự trên dây:
//   - lệnh rời: một dòng;
//   - Pipeline/Pipelined: từng lệnh theo thứ tự xếp hàng, không dòng bao;
//   - TxPipeline/TxPipelined: go-redis bọc MULTI và EXEC trước khi gọi hook
//     (wrapMultiExec, tx.go) nên vết có dòng MULTI, các lệnh, dòng EXEC;
//   - lệnh bắt tay khi go-redis mở kết nối MỚI (HELLO, AUTH, SELECT, CLIENT
//     SETINFO): initConn dùng bản sao hook của client nên chúng cũng vào vết,
//     đứng trước lệnh đã cần kết nối đó, mật khẩu thay bằng "***". Kết nối đã
//     mở sẵn thì không có các dòng này (DB15 trả client đã có một kết nối
//     rảnh); lệnh chạy song song có thể làm pool mở thêm kết nối.
func GhiVet(rdb *goredis.Client) *Vet {
	v := &Vet{}
	rdb.AddHook(hookVet{v})
	return v
}

// Lay trả bản sao các lệnh đã ghi.
func (v *Vet) Lay() [][]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([][]string, len(v.lenh))
	for i, l := range v.lenh {
		out[i] = slices.Clone(l)
	}
	return out
}

// Xoa bỏ mọi lệnh đã ghi; hook vẫn ghi tiếp.
func (v *Vet) Xoa() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lenh = nil
}

func (v *Vet) ghi(cmds ...goredis.Cmder) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range cmds {
		args := c.Args()
		l := make([]string, len(args))
		for i, a := range args {
			l[i] = chuoiArg(a)
		}
		if len(l) > 0 {
			l[0] = strings.ToUpper(l[0])
		}
		v.lenh = append(v.lenh, anMatKhau(l))
	}
}

type hookVet struct{ v *Vet }

func (h hookVet) DialHook(next goredis.DialHook) goredis.DialHook { return next }

// Ghi SAU khi next trả về: lệnh bắt tay của một kết nối mới chạy BÊN TRONG
// lời gọi của lệnh đầu tiên cần kết nối đó (next ⇒ lấy kết nối ⇒ initConn),
// nên ghi trước next thì lệnh đó đứng trước HELLO, ngược thứ tự trên dây.
func (h hookVet) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		defer h.v.ghi(cmd)
		return next(ctx, cmd)
	}
}

func (h hookVet) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		defer h.v.ghi(cmds...)
		return next(ctx, cmds)
	}
}

// matKhauAn thay mật khẩu trong vết.
const matKhauAn = "***"

// anMatKhau thay mật khẩu của lệnh bắt tay: tham số thứ hai sau "auth" của
// HELLO (HELLO <ver> AUTH <user> <pass>), tham số cuối của AUTH.
func anMatKhau(l []string) []string {
	switch l[0] {
	case "HELLO":
		for i := 1; i+2 < len(l); i++ {
			if strings.EqualFold(l[i], "auth") {
				l[i+2] = matKhauAn
				break
			}
		}
	case "AUTH":
		if len(l) > 1 {
			l[len(l)-1] = matKhauAn
		}
	}
	return l
}

// chuoiArg ghi một tham số như Writer.WriteArg của go-redis v9.22.0
// (internal/proto/writer.go): con trỏ nil là giá trị 0 của kiểu; kiểu go-redis
// không ghi được thì fmt.Sprint (go-redis trả lỗi cho lệnh đó).
func chuoiArg(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 64)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case time.Time:
		return x.Format(time.RFC3339Nano)
	case *time.Time:
		if x == nil {
			return time.Time{}.Format(time.RFC3339Nano)
		}
		return x.Format(time.RFC3339Nano)
	case time.Duration:
		return strconv.FormatInt(x.Nanoseconds(), 10)
	case net.IP:
		return string(x)
	case encoding.BinaryMarshaler:
		b, err := x.MarshalBinary()
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return chuoiArg(reflect.Zero(rv.Type().Elem()).Interface())
		}
		return chuoiArg(rv.Elem().Interface())
	}
	return fmt.Sprint(v)
}

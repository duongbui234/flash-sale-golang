// Package search là module search (ADR-004 §4: context một module). Lát 1d.1
// (spec SP1 §13.2, §13.A, §13.A2).
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Hằng của SearchCacheService (search-cache.service.ts:39-40, :73).
const (
	khoaTTL  = 5 * time.Second        // SET lock:<key> <token> EX 5 NX
	nhipCho  = 250 * time.Millisecond // POLL_INTERVAL_MS
	soLanCho = 3                      // MAX_POLL_RETRIES
)

// luaNhaKhoa là ĐÚNG văn bản LOCK_RELEASE_LUA (search-cache.service.ts:30-36),
// kể cả xuống dòng đầu/cuối và thụt lề: compare-and-delete, chỉ xoá khi khoá
// còn mang token của mình.
const luaNhaKhoa = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
    return redis.call('DEL', KEYS[1])
else
    return 0
end
`

// boNhoDem port SearchCacheService.getOrFetch (search-cache.service.ts:60-109):
// cache Redis có khoá chống stampede (fenced lock theo UUID). Khi mirror,
// service KHÔNG gọi nó (S4) — nó không tự đọc cờ mirror.
type boNhoDem struct {
	rdb *goredis.Client
	// ngu là sleeper tiêm được: test thay bằng hàm không ngủ thật.
	ngu func(ctx context.Context, d time.Duration) error
	log *slog.Logger
}

func moiBoNhoDem(rdb *goredis.Client, log *slog.Logger) *boNhoDem {
	if log == nil {
		log = slog.Default()
	}
	return &boNhoDem{rdb: rdb, ngu: nguThat, log: log}
}

// nguThat chờ d như setTimeout, hoặc thôi sớm khi ctx xong. Service chạy dưới
// context.WithoutCancel (S53) nên thực tế luôn chờ đủ d.
func nguThat(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// layHoacTinh trả giá trị cache của key, hoặc tính bằng tinh rồi ghi với TTL
// ttl. Các bước theo đúng thứ tự Nest:
//  1. GET key. Chuỗi khác rỗng mà hopLe thì trả luôn, nguyên byte. Không hopLe
//     thì log warn `Corrupt cache value at <key>, treating as miss` rồi coi
//     như miss. Vắng hay chuỗi rỗng là miss, không log (`if (cached)`).
//  2. SET lock:<key> <uuid> EX 5 NX.
//  3. Không lấy được khoá: 3 lần {chờ 250 ms, GET key như bước 1}, rồi tự
//     tính mà không có khoá.
//  4. tinh. khongCache (kết quả degraded, `__noCache`) thì trả mà không SET;
//     ngược lại SET key <giá trị> EX ttl rồi trả đúng byte đó — lần hit sau
//     trả cùng byte.
//  5. Chỉ khi đã lấy được khoá: nhả bằng luaNhaKhoa, kể cả khi tinh hay SET
//     lỗi (`finally`). Nhả lỗi thì log warn rồi nuốt.
//
// Lỗi Redis ở GET, SET khoá, GET khi chờ hay SET giá trị được ném tiếp (500),
// như Nest. Giá trị ghi phải là object hoặc mảng JSON: KHÔNG BAO GIỜ ghi
// `null` (Nest đọc `null` ra `data: null`, NB-027); tinh trả thứ khác là lỗi
// của Go, báo lỗi thay vì ghi.
func (b *boNhoDem) layHoacTinh(ctx context.Context, key string, ttl time.Duration,
	hopLe func([]byte) bool,
	tinh func(context.Context) (giaTri []byte, khongCache bool, err error)) ([]byte, error) {

	if v, co, err := b.doc(ctx, key, hopLe); err != nil || co {
		return v, err
	}

	khoa := appredis.Keys.Lock(key)
	token := uuid.NewString()
	layDuoc, err := b.rdb.SetNX(ctx, khoa, token, khoaTTL).Result()
	if err != nil {
		return nil, err
	}

	if !layDuoc {
		for range soLanCho {
			if err := b.ngu(ctx, nhipCho); err != nil {
				return nil, err
			}
			if v, co, err := b.doc(ctx, key, hopLe); err != nil || co {
				return v, err
			}
		}
	} else {
		// WithoutCancel: khoá vẫn được nhả dù ctx đã xong, như `finally`.
		defer b.nhaKhoa(context.WithoutCancel(ctx), khoa, token)
	}

	v, khongCache, err := tinh(ctx)
	if err != nil {
		return nil, err
	}
	if khongCache {
		return v, nil
	}
	if !laObjectHoacMang(v) {
		return nil, fmt.Errorf("search: không ghi cache %s: giá trị không phải object hay mảng JSON", key)
	}
	if err := b.rdb.Set(ctx, key, v, ttl).Err(); err != nil {
		return nil, err
	}
	return v, nil
}

// doc là một lần GET của bước 1 và bước 3: (giá trị, có dùng được, lỗi Redis).
func (b *boNhoDem) doc(ctx context.Context, key string, hopLe func([]byte) bool) ([]byte, bool, error) {
	v, err := b.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(v) == 0 {
		return nil, false, nil
	}
	if !hopLe(v) {
		b.log.WarnContext(ctx, "Corrupt cache value at "+key+", treating as miss")
		return nil, false, nil
	}
	return v, true, nil
}

func (b *boNhoDem) nhaKhoa(ctx context.Context, khoa, token string) {
	if err := b.rdb.Eval(ctx, luaNhaKhoa, []string{khoa}, token).Err(); err != nil {
		b.log.WarnContext(ctx, "Lock release failed for "+khoa+": "+err.Error())
	}
}

// laObjectHoacMang: v là JSON hợp lệ và là object hay mảng.
func laObjectHoacMang(v []byte) bool {
	t := bytes.TrimLeft(v, " \t\r\n")
	return len(t) > 0 && (t[0] == '{' || t[0] == '[') && json.Valid(v)
}

package authdiff

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// DumpRedis rồi NapRedis (qua JSON, như redisTruoc của golden) trên Redis DB 15
// thật phải dựng lại ĐÚNG trạng thái: kiểu, giá trị, thứ tự SMEMBERS của set
// listpack (perms:<role>), thứ tự HGETALL của hash (tb:login), zset theo điểm,
// TTL. Skip khi -short.
func TestDumpRedisNapRedis_KhuHoiQuaJSON(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	quyen := []string{"product:read", "cart:read", "cart:create", "order:read", "voucher:claim", "review:vote"}
	lenh := [][]any{
		{"SET", "session:s1", `{"userId":"u","role":"USER","createdAt":1791170430250}`, "EX", "604800"},
		{"SADD", "perms:USER"}, {"EXPIRE", "perms:USER", "3600"},
		{"ZADD", "user_sessions:u", "1791170430250", "s1", "1791170431250", "s0"},
		{"ZADD", "rate_limit:10.121.0.1:/api/v1/auth/refresh", "1791170430250", "1791170430250-k0e8uk"},
		{"PEXPIRE", "rate_limit:10.121.0.1:/api/v1/auth/refresh", "61000"},
		{"HSET", "tb:login:10.121.0.1", "tokens", "4", "updated", "1791170430250"},
		{"RPUSH", "ds", "x", "y"},
		{"SET", "blocklist:sid:s0", "1"},
	}
	for _, q := range quyen {
		lenh[1] = append(lenh[1], q)
	}
	for _, l := range lenh {
		if err := rdb.Do(ctx, l...).Err(); err != nil {
			t.Fatalf("%v: %v", l, err)
		}
	}
	truoc, err := DumpRedis(ctx, rdb)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(truoc); n != 7 {
		t.Fatalf("DumpRedis: %d key, muốn 7: %v", n, truoc)
	}
	raw, err := json.Marshal(truoc)
	if err != nil {
		t.Fatal(err)
	}
	var quaJSON []KhoaRedis
	if err := json.Unmarshal(raw, &quaJSON); err != nil {
		t.Fatal(err)
	}
	// FLUSHDB chỉ qua flushDB15: CLIENT INFO db=15 rồi FLUSHDB trên CÙNG kết
	// nối (Redis DB 15 chung instance với dev DB 0/1).
	if err := flushDB15(ctx, rdb); err != nil {
		t.Fatal(err)
	}
	if err := NapRedis(ctx, rdb, quaJSON); err != nil {
		t.Fatal(err)
	}
	sau, err := DumpRedis(ctx, rdb)
	if err != nil {
		t.Fatal(err)
	}
	if lech := SoDump(truoc, sau, time.Second); len(lech) > 0 {
		t.Errorf("sau NapRedis lệch dump trước: %q", lech)
	}
	sm, _ := rdb.SMembers(ctx, "perms:USER").Result()
	enc, _ := rdb.ObjectEncoding(ctx, "perms:USER").Result()
	if !slices.Equal(sm, quyen) || enc != "listpack" {
		t.Errorf("perms:USER sau NapRedis: SMEMBERS %q (%s), muốn %q (listpack)", sm, enc, quyen)
	}
	if k := khoa(sau, "tb:login:10.121.0.1"); !reflect.DeepEqual(k.GiaTri, [][]any{{"tokens", "4"}, {"updated", "1791170430250"}}) {
		t.Errorf("hash tb:login sau NapRedis: %v", k.GiaTri)
	}
	if k := khoa(sau, "blocklist:sid:s0"); k.TTLMs != -1 {
		t.Errorf("key không hạn có TTL %d sau NapRedis", k.TTLMs)
	}
	if k := khoa(sau, "rate_limit:10.121.0.1:/api/v1/auth/refresh"); k.TTLMs <= 59000 || k.TTLMs > 61000 {
		t.Errorf("TTL rate_limit sau NapRedis %d ms, muốn ≈ 61000", k.TTLMs)
	}
	if mau, err := DumpRedis(ctx, rdb, "session:*", "user_sessions:*"); err != nil || len(mau) != 2 {
		t.Errorf("DumpRedis theo mẫu: %v, %v; muốn 2 key", mau, err)
	}
}

func khoa(ds []KhoaRedis, k string) KhoaRedis {
	for _, x := range ds {
		if x.Key == k {
			return x
		}
	}
	return KhoaRedis{}
}

// DocAudit trên database test: đúng dòng của correlation_id, theo thứ tự ghi,
// user_id NULL giữ nil, new_value là JSON, created_at UTC; chưa có dòng thì
// chờ tới hết cho. Skip khi -short.
func TestDocAudit_TheoCorrelationID(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, db.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	chen := func(uid any, action, corr string, ms int64) error {
		_, err := pool.Exec(ctx, `INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, new_value,
			ip_address, user_agent, correlation_id, created_at) VALUES ($1::text::uuid, $2, 'User', 'e', '{"sid":"s1","reason":"r"}',
			'10.121.0.1', 'unknown', $3, $4)`, uid, action, corr, time.UnixMilli(ms).UTC())
		return err
	}
	for _, d := range []struct {
		uid          any
		action, corr string
		ms           int64
	}{
		{"5b2c0000-0000-7000-8000-000000049941", "b", "c1", 1791170432250},
		{nil, "a", "c1", 1791170430250},
		{"5b2c0000-0000-7000-8000-000000049941", "khac", "c2", 1791170430250},
	} {
		if err := chen(d.uid, d.action, d.corr, d.ms); err != nil {
			t.Fatal(err)
		}
	}
	ds, err := DocAudit(ctx, pool, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 || ds[0].Action != "a" || ds[1].Action != "b" || ds[0].UserID != nil ||
		ds[1].UserID == nil || *ds[1].UserID != "5b2c0000-0000-7000-8000-000000049941" {
		t.Fatalf("DocAudit(c1) = %+v", ds)
	}
	if !ds[0].CreatedAt.Equal(time.UnixMilli(1791170430250)) || ds[0].CreatedAt.Location() != time.UTC {
		t.Errorf("created_at = %v, muốn 2026-10-05T03:20:30.25Z UTC", ds[0].CreatedAt)
	}
	if !jsonBang(ds[0].NewValue, json.RawMessage(`{"reason":"r","sid":"s1"}`)) {
		t.Errorf("new_value = %s", ds[0].NewValue)
	}
	bat := time.Now()
	ds, err = DocAudit(ctx, pool, "khong-co", 300*time.Millisecond)
	if d := time.Since(bat); err != nil || len(ds) != 0 || d < 250*time.Millisecond {
		t.Errorf("DocAudit(không có) = %v, %v sau %s; muốn rỗng sau ≈ 300 ms", ds, err, d)
	}
	loiGhi := make(chan error, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		loiGhi <- chen(nil, "muon", "c3", 1791170430250)
	}()
	ds, err = DocAudit(ctx, pool, "c3", 2*time.Second)
	if e := <-loiGhi; e != nil {
		t.Fatal(e)
	}
	if err != nil || len(ds) != 1 {
		t.Errorf("DocAudit chờ dòng ghi muộn = %v, %v", ds, err)
	}
}

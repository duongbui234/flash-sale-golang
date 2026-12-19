// cmd/api/replayworker_test.go
//
// Replay mức handler của 10 worker SP4a (spec SP4 §6.1, §6.4; plan SP4a Task
// 5): app Nest offline (p-offline.mjs --module worker-<tên>: consumer/service
// THẬT, AmqpConnection và ES giả) và worker Go (replaydiff.BenGoWorker:
// inbox.XuLy / hàm job của platform/cron) chạy cùng biến thể của
// test/golden/offline/worker-<tên>.muc.jsonl (scripts/probe/sinh-muc-sp4a.mjs),
// mỗi bên một database id tất định + seed worker. Bật bằng RUN_REPLAYDIFF=1;
// một worker: -run 'TestReplayWorker/<tên>'.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// moiTruongWorker là thứ builder của một worker nhận để dựng bên Go.
type moiTruongWorker struct {
	t     *testing.T
	G     *replaydiff.BenGo   // Pool, Redis, Seed, DatNow đã đặt
	Ms    *atomic.Int64       // đồng hồ ảo (ms Unix) của bên Go
	Redis *goredis.Client     // DB 15 dùng chung
	AMQP  *replaydiff.GhiAMQP // publisher thay thế
	ES    *replaydiff.GhiES   // URL làm ELASTICSEARCH_NODE
}

// dongWorker là một dòng của bảng đăng ký replay worker.
type dongWorker struct {
	ten  string            // tên worker (worker.TatCa), cũng là tên subtest
	muc  string            // file trong test/golden/offline/
	seed string            // seed nền (test/testdb/seed), cùng seed của mục p-offline
	bang []replaydiff.Bang // bảng dump
	// dung dựng bên Go (Consumer/Job) trên môi trường m.
	dung func(m moiTruongWorker) replaydiff.BenWorker
	// Cổng (spec SP4 §6.4): consumer/publisher toiThieu 100, mỗi biến thể 5;
	// cron toiThieu 0, mỗi biến thể 5.
	toiThieu, toiThieuBienThe int
}

// dangKyWorker: mỗi task SP4a 7–12 thêm một dòng.
var dangKyWorker = []dongWorker{}

func TestReplayWorker(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("KHÔNG CHẠY — replay worker SP4a (spec SP4 §6.1) chỉ chạy khi RUN_REPLAYDIFF=1: cần Node + dist NestJS, " +
			"Redis DB 15, Postgres. Cổng §6.4 của mỗi worker cần bảng của lượt chạy này.")
	}
	if len(dangKyWorker) == 0 {
		t.Log("bảng đăng ký replay worker còn rỗng")
	}
	for _, d := range dangKyWorker {
		t.Run(d.ten, func(t *testing.T) { chayReplayWorker(t, d) })
	}
}

func chayReplayWorker(t *testing.T, d dongWorker) {
	ctx := context.Background()
	rdb := testredis.DB15(t) // giữ khoá DB 15 cả lượt; app Node chạy với PROBE_KHOA_DB15=da-giu
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, d.seed)
	testdb.NapSeed(t, dbG, d.seed)
	n := replaydiff.MoAppNest(t, "../..", "worker-"+d.ten, dbN.URL)
	var ms atomic.Int64
	es := replaydiff.MoGhiES()
	t.Cleanup(es.Close)
	g := d.dung(moiTruongWorker{
		t:     t,
		G:     &replaydiff.BenGo{Pool: poolG, Redis: rdb, Seed: d.seed, DatNow: ms.Store},
		Ms:    &ms,
		Redis: rdb,
		AMQP:  &replaydiff.GhiAMQP{},
		ES:    es,
	})
	ds, err := replaydiff.DocMucWorker(filepath.Join(golden.OfflineDir(), d.muc))
	if err != nil {
		t.Fatal(err)
	}
	if s := os.Getenv("REPLAYDIFF_LOC"); s != "" { // chạy thử: chỉ biến thể có tên chứa s
		var con []replaydiff.BienTheWorker
		for _, b := range ds {
			if strings.Contains(b.Ten, s) {
				con = append(con, b)
			}
		}
		ds = con
	}
	toiThieu, moiBienThe := d.toiThieu, d.toiThieuBienThe
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: d.bang}
	b, err := replaydiff.ChayWorker(ctx, n, g, st, ds, toiThieu, moiBienThe)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(d.toiThieu, d.toiThieuBienThe); err != nil {
		t.Fatal(err)
	}
}

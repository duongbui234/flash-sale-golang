// internal/search/index_boot.go
package search

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	// khoaIndexBoot là khoá advisory quanh bước kiểm lại và tạo index.
	khoaIndexBoot = "boot-index-products"
	// hanIndexBoot là hạn của cả bước. Elasticsearch chết hay treo không được ăn
	// hết bootTimeout của cmd/api (30 s): bước này hỏng thì process vẫn boot.
	hanIndexBoot = 10 * time.Second
)

// DepsIndexBoot là phụ thuộc của TaoIndexNeuThieu.
type DepsIndexBoot struct {
	Pool *pgxpool.Pool // chỉ để giữ khoá advisory
	ES   *es.Client
	Env  string           // NODE_ENV: production có một bản sao
	Now  func() time.Time // nil ⇒ clock.NowUTC
	Log  *slog.Logger
}

// TaoIndexNeuThieu = ProductIndexBootstrap.onApplicationBootstrap
// (search/infrastructure/product-index.bootstrap.ts), chạy lúc boot trước worker:
// chưa có alias products thì tạo index products_v1_<phút UTC> rỗng mang alias đó.
// Lỗi chỉ ghi log và process vẫn boot, như Nest: tìm kiếm rơi về Postgres, và
// không ai thử tạo lại cho tới lần boot sau (NB-213).
//
// Khác Nest (ID-070): thiếu alias thì lấy khoá advisory rồi kiểm lại, nên hai
// process boot ở hai phút khác nhau không tạo ra hai index cùng alias.
func TaoIndexNeuThieu(ctx context.Context, d DepsIndexBoot) {
	b := indexBoot{es: d.ES, now: d.Now, env: d.Env, log: d.Log, han: hanIndexBoot,
		khoa: func(ctx context.Context, f func(context.Context) error) error {
			return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
				if err := pg.AdvisoryXactLock(ctx, tx, khoaIndexBoot); err != nil {
					return fmt.Errorf("khoá %s: %w", khoaIndexBoot, err)
				}
				return f(ctx)
			})
		}}
	if b.now == nil {
		b.now = clock.NowUTC
	}
	if b.log == nil {
		b.log = slog.Default()
	}
	b.chay(ctx)
}

type indexBoot struct {
	es   *es.Client
	khoa func(context.Context, func(context.Context) error) error
	now  func() time.Time
	env  string
	log  *slog.Logger
	han  time.Duration
}

func (b indexBoot) chay(ctx context.Context) {
	ctx, huy := context.WithTimeout(ctx, b.han)
	defer huy()
	co, err := b.es.CoAlias(ctx, aliasIndex)
	if err == nil && !co {
		err = b.khoa(ctx, b.tao)
	}
	if err != nil {
		b.log.LogAttrs(ctx, slog.LevelError, "Failed to bootstrap product index", slog.String("error", err.Error()))
	}
}

// tao chạy khi đang giữ khoá: process khác có thể vừa tạo xong.
func (b indexBoot) tao(ctx context.Context) error {
	co, err := b.es.CoAlias(ctx, aliasIndex)
	if err != nil || co {
		return err
	}
	than := CauHinhIndexProducts(b.env)
	than = fmt.Appendf(than[:len(than)-1], `,"aliases":{%q:{}}}`, aliasIndex)
	ten := TenIndexProducts(PhienBanIndex(b.now()))
	if err := b.es.TaoIndex(ctx, ten, than); err != nil {
		return err
	}
	b.log.LogAttrs(ctx, slog.LevelInfo, "search.tao_index", slog.String("index", ten), slog.String("alias", aliasIndex))
	return nil
}

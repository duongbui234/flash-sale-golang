// internal/catalog/productview/dunglai.go
//
// Hai lệnh quản trị của ProductViewAdminController (SP6 lát 1): dựng lại một dòng, và dựng lại
// mọi sản phẩm còn sống. Như Nest, mỗi sản phẩm là một câu tự commit ngoài transaction: hỏng
// giữa chừng thì phần đã dựng vẫn giữ, chạy lại không hại gì.
package productview

import (
	"context"
	"errors"
	"log/slog"
	"math"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// coLo là batchSize của khách. Nest không kiểm nó (NB-189): giá trị đi thẳng vào LIMIT rồi so
// với độ dài lô theo luật ép kiểu của JS.
type coLo struct {
	van *string // tham số LIMIT, nil là NULL (không giới hạn)
	so  float64 // Number(batchSize), có thể NaN
}

var errCoLo = errors.New("batchSize không ép được sang bigint")

func docCoLo(than jsbody.Value) (coLo, error) {
	v, _ := than.Lay("batchSize")
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		v = jsbody.So(200)
	case jsbody.KieuChuoi:
		s := v.ChuoiUTF8()
		return coLo{&s, jsquery.ToNumber(s)}, nil
	case jsbody.KieuSo:
	default:
		return coLo{}, errCoLo
	}
	if math.IsInf(v.So(), 0) { // JSON.stringify(Infinity) là null
		return coLo{nil, v.So()}, nil
	}
	s := jsbody.ChuoiJS(v)
	return coLo{&s, v.So()}, nil
}

type dungLai struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// Mot = rebuild(productId). Sản phẩm không có hay đã xoá mềm ⇒ 0 dòng, không lỗi.
func (d *dungLai) Mot(ctx context.Context, id string) error {
	return catalogdb.New(d.pool).RebuildProductView(ctx, &id)
}

// TatCa = rebuildAll(batchSize): sản phẩm hỏng được đếm rồi đi tiếp, chỉ lỗi đọc lô mới dừng.
func (d *dungLai) TatCa(ctx context.Context, lo coLo) (dung, hong int, err error) {
	q := catalogdb.New(d.pool)
	var sau *string
	for {
		ids, err := q.LoIDProductDungLai(ctx, catalogdb.LoIDProductDungLaiParams{Sau: sau, Lo: lo.van})
		if err != nil {
			return dung, hong, err
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			if err := d.Mot(ctx, id); err != nil {
				hong++
				d.log.WarnContext(ctx, "dựng lại product view hỏng", "product_id", id, "err", err)
				continue
			}
			dung++
		}
		sau = &ids[len(ids)-1]
		if float64(len(ids)) < lo.so {
			break
		}
	}
	d.log.InfoContext(ctx, "dựng lại product view xong", "rebuilt", dung, "failed", hong)
	return dung, hong, nil
}

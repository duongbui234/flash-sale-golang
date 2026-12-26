package product

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

type timSkuStore interface {
	TimSku(ctx context.Context, p catalogdb.TimSkuParams) ([]catalogdb.TimSkuRow, error)
}

type timSku struct{ q timSkuStore }

func (s *timSku) Tim(ctx context.Context, tu *string, gioiHan int32) ([]SkuTim, error) {
	rows, err := s.q.TimSku(ctx, catalogdb.TimSkuParams{Tu: tu, GioiHan: gioiHan})
	if err != nil {
		return nil, fmt.Errorf("product tìm sku: %w", err)
	}
	ra := make([]SkuTim, 0, len(rows))
	for _, r := range rows {
		tt, err := jsjson.Normalize(r.Attributes)
		if err != nil {
			return nil, fmt.Errorf("product tìm sku: attributes của %s: %w", r.ID, err)
		}
		ra = append(ra, SkuTim{ID: r.ID, Sku: r.Sku, Price: r.Price.String(), OriginalPrice: r.OriginalPrice.String(),
			Attributes: tt, Product: SanPhamCuaSku{ID: r.ProductID, Name: r.ProductName}})
	}
	return ra, nil
}

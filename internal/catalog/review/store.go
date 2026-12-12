package review

import (
	"context"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// shopCuaChu: `SELECT id FROM catalog.shops WHERE owner_id = $1::uuid AND
// deleted = 0` của listByShopOwner (câu tĩnh ShopIDsOfOwner).
func (s *storeDong) shopCuaChu(ctx context.Context, ownerID string) ([]uuid.UUID, error) {
	return catalogdb.New(s.db).ShopIDsOfOwner(ctx, ownerID)
}

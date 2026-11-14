package featureflag

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

func hashBucket(name, userID string) int {
	h := sha256.Sum256([]byte(name + ":" + userID))
	return int(binary.BigEndian.Uint32(h[:4]) % 100)
}

func danhGia(f *Flag, d authn.DanhTinh) bool {
	if f == nil || !f.Enabled {
		return false
	}
	if d.UserIDTruthy && d.UserIDLaChuoi && slices.Contains(f.AllowedUserIDs, d.UserID) {
		return true
	}
	if d.RoleTruthy && d.RoleLaChuoi && slices.Contains(f.AllowedRoles, d.Role) {
		return true
	}
	if f.RolloutPercentage >= 100 {
		return true
	}
	return f.RolloutPercentage > 0 && d.UserIDTruthy && hashBucket(f.Name, d.UserID) < int(f.RolloutPercentage)
}

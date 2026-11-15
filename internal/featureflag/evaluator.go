package featureflag

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"slices"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

func hashBucket(name, userID string) int {
	h := sha256.Sum256([]byte(name + ":" + userID))
	return int(binary.BigEndian.Uint32(h[:4]) % 100)
}

func danhGia(f *Flag, d authn.DanhTinh) (bool, error) {
	if f == nil || !f.Enabled {
		return false, nil
	}
	if d.UserIDTruthy && d.UserIDLaChuoi && slices.Contains(f.AllowedUserIDs, d.UserID) {
		return true, nil
	}
	if d.RoleTruthy && d.RoleLaChuoi && slices.Contains(f.AllowedRoles, d.Role) {
		return true, nil
	}
	if f.RolloutPercentage >= 100 {
		return true, nil
	}
	if f.RolloutPercentage <= 0 || !d.UserIDTruthy {
		return false, nil
	}
	if d.UserIDStringLoi {
		return false, errors.New("Cannot convert object to primitive value")
	}
	return hashBucket(f.Name, d.UserID) < int(f.RolloutPercentage), nil
}

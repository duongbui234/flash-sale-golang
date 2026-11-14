package featureflag

import (
	"context"
	"reflect"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

// Bảng sinh từ dist (Node v24.15.0, backend/):
//
//	node -e 'const {hashBucket}=require("./dist/core/feature-flags/feature-flags.evaluator.js"); …console.log(hashBucket(a,b))'
func TestHashBucket_KhopNode(t *testing.T) {
	for _, c := range []struct {
		name, user string
		muon       int
	}{
		{"ks_b", "u1", 18},
		{"ks_b", "5b2c0000-0000-7000-8000-000000000a01", 38},
		{"new_checkout_flow", "5b2c0000-0000-7000-8000-000000000a01", 93},
		{"enable_review_images", "5b2c0000-0000-7000-8000-000000000a02", 36},
		{"enable_review_images", "5b2c0000-0000-7000-8000-000000000a03", 9},
		{"a", "b", 22},
		{"", "", 14},
		{"flash_sale_kill_switch", "x", 89},
		{"loyalty_program", "5", 8},
		{"ks_b", "1e+21", 6},
		{"ks_b", "[object Object]", 13},
		{"ks_b", "true", 40},
		{"ks_b", "Tiếng Việt", 66},
		{"ks_b", "😀", 47},
		{"new_checkout_flow", "u", 28},
		{"new_checkout_flow", "uu", 1},
		{"new_checkout_flow", "uuu", 96},
		{"ks_x", "0", 54},
		{"ks_x", "-1", 67},
		{"ks_x", "null", 77},
		{"enable_review_images", "01a00000-0000-7000-8000-000000000001", 99},
	} {
		if got := hashBucket(c.name, c.user); got != c.muon {
			t.Errorf("hashBucket(%q,%q) = %d, Node %d", c.name, c.user, got, c.muon)
		}
	}
}

func dt(user, role string) authn.DanhTinh {
	return authn.DanhTinh{UserID: user, UserIDTruthy: user != "", UserIDLaChuoi: true, Role: role, RoleTruthy: role != "", RoleLaChuoi: true}
}

func TestDanhGia_ThuTu(t *testing.T) {
	f := func(en bool, roll int32, users, roles []string) *Flag {
		return &Flag{Name: "ks_b", Enabled: en, RolloutPercentage: roll, AllowedUserIDs: users, AllowedRoles: roles}
	}
	for _, c := range []struct {
		ten  string
		f    *Flag
		d    authn.DanhTinh
		muon bool
	}{
		{"nil", nil, dt("u1", "ADMIN"), false},
		{"tắt dù allowlist", f(false, 100, []string{"u1"}, nil), dt("u1", ""), false},
		{"user trong allowlist", f(true, 0, []string{"u1"}, nil), dt("u1", ""), true},
		{"role trong allowlist", f(true, 0, nil, []string{"SELLER"}), dt("", "SELLER"), true},
		{"100%", f(true, 100, nil, nil), dt("", ""), true},
		{"30% bucket 18 < 30", f(true, 30, nil, nil), dt("u1", ""), true},
		{"30% bucket 38 ≥ 30", f(true, 30, nil, nil), dt("5b2c0000-0000-7000-8000-000000000a01", ""), false},
		{"30% ẩn danh", f(true, 30, nil, nil), dt("", ""), false},
		{"0% có user", f(true, 0, nil, nil), dt("u1", ""), false},
		// includes so ===: sub số 5 không khớp "5" trong allowlist, nhưng vẫn
		// băm theo String(5).
		{"sub số không khớp allowlist chuỗi", f(true, 0, []string{"5"}, nil),
			authn.DanhTinh{UserID: "5", UserIDTruthy: true}, false},
		{"sub số vẫn băm", &Flag{Name: "loyalty_program", Enabled: true, RolloutPercentage: 9},
			authn.DanhTinh{UserID: "5", UserIDTruthy: true}, true},
	} {
		if got, err := danhGia(c.f, c.d); err != nil || got != c.muon {
			t.Errorf("%s: %v, muốn %v", c.ten, got, c.muon)
		}
	}
}

func TestBootstrap_ClientVisible(t *testing.T) {
	m := moiService(t)
	values, names, err := m.s.Bootstrap(context.Background(), dt("", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names, []string{"enable_review_images", "ks_b", "loyalty_program", "new_checkout_flow"}) {
		t.Fatalf("visible: %v", names)
	}
	if !reflect.DeepEqual(values, map[string]bool{"enable_review_images": false, "ks_b": false, "loyalty_program": false, "new_checkout_flow": false}) {
		t.Fatalf("flags: %v", values)
	}
}

func TestDanhGia_StringLoiChiKhiBam(t *testing.T) {
	d := dt("", "SELLER")
	d.UserIDTruthy = true
	d.UserIDLaChuoi = false
	d.UserIDStringLoi = true
	for _, c := range []struct {
		f         Flag
		want, loi bool
	}{
		{Flag{Enabled: true, RolloutPercentage: 30}, false, true},
		{Flag{Enabled: false, RolloutPercentage: 30}, false, false},
		{Flag{Enabled: true, RolloutPercentage: 100}, true, false},
		{Flag{Enabled: true, RolloutPercentage: 0}, false, false},
		{Flag{Enabled: true, RolloutPercentage: 30, AllowedRoles: []string{"SELLER"}}, true, false},
	} {
		got, err := danhGia(&c.f, d)
		if got != c.want || (err != nil) != c.loi {
			t.Errorf("%+v: %v %v", c.f, got, err)
		}
	}
}

// Package featureflag port module feature-flags của Nest (SP3 lát 3b, spec
// SP3 §9): 5 route admin (modules/admin/feature-flags-admin.controller.ts) và
// GET /feature-flags/bootstrap (modules/feature-flags/feature-flags.controller.ts),
// cùng invalidate L2 + Pub/Sub để L1 của Nest không giữ giá trị cũ (nguy cơ #5).
//
// dto.go: CreateFeatureFlagDto, UpdateFeatureFlagDto
// (modules/admin/dto/feature-flag.dto.ts) trên jsquery; corpus
// internal/platform/jsquery/testdata/feature-flag-dto.jsonl khoá từng byte msg.
package featureflag

import (
	"math"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Truong là một field optional của thân: Co = có mặt (khác undefined), Null =
// giá trị null (@IsOptional cho qua), V = giá trị khi Co && !Null.
type Truong[T any] struct {
	Co, Null bool
	V        T
}

// coGiaTri: field có mặt và khác null.
func (t Truong[T]) coGiaTri() bool { return t.Co && !t.Null }

// TaoFlag là CreateFeatureFlagDto đã qua kiểm.
type TaoFlag struct {
	Name                               string
	Description                        Truong[string]
	Enabled, ClientVisible, KillSwitch Truong[bool]
	Rollout                            Truong[int64]
	UserIDs, Roles                     Truong[[]string]
}

// SuaFlag là UpdateFeatureFlagDto đã qua kiểm.
type SuaFlag struct {
	ExpectedVersion                    int64
	Description                        Truong[string]
	Enabled, ClientVisible, KillSwitch Truong[bool]
	Rollout                            Truong[int64]
	UserIDs, Roles                     Truong[[]string]
}

const msgTenSai = "name must be lowercase snake_case, start with letter, 3-64 chars"

// tenHopLe thay /^[a-z][a-z0-9_]{2,63}$/ (không cờ u, không cờ m: `$` chỉ khớp
// cuối chuỗi, nên "abc\n" không qua) trên đơn vị UTF-16.
func tenHopLe(u []uint16) bool {
	if len(u) < 3 || len(u) > 64 || u[0] < 'a' || u[0] > 'z' {
		return false
	}
	for _, c := range u[1:] {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// Thứ tự check = thứ tự BÁO LỖI: decorator viết dưới đứng trước.
func truongChuoi(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{jsquery.IsStringThan(ten + " must be a string")}}
}

func truongBool(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{jsquery.IsBooleanThan(ten + " must be a boolean value")}}
}

func truongMangChuoi(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{
		jsquery.EachIsStringThan("each value in " + ten + " must be a string"),
		jsquery.IsArrayThan(ten + " must be an array"),
	}}
}

// @IsOptional @IsInt @Min(0) @Max(100).
var truongRollout = jsquery.FieldThan{Name: "rolloutPercentage", Optional: true, Checks: []jsquery.CheckThan{
	jsquery.MaxThan(100, "rolloutPercentage must not be greater than 100"),
	jsquery.MinThan(0, "rolloutPercentage must not be less than 0"),
	jsquery.IsIntThan("rolloutPercentage must be an integer number"),
}}

// schemaTao là CreateFeatureFlagDto: name (@IsString @Matches) bắt buộc, còn
// lại @IsOptional.
var schemaTao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "name", Checks: []jsquery.CheckThan{
		jsquery.MatchesThan(tenHopLe, msgTenSai),
		jsquery.IsStringThan("name must be a string"),
	}},
	truongChuoi("description"),
	truongBool("enabled"),
	truongRollout,
	truongMangChuoi("allowedUserIds"),
	truongMangChuoi("allowedRoles"),
	truongBool("clientVisible"),
	truongBool("killSwitch"),
}}

// schemaSua là UpdateFeatureFlagDto: expectedVersion (@IsInt @Min(1)) bắt
// buộc, không có name.
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "expectedVersion", Checks: []jsquery.CheckThan{
		jsquery.MinThan(1, "expectedVersion must not be less than 1"),
		jsquery.IsIntThan("expectedVersion must be an integer number"),
	}},
	truongChuoi("description"),
	truongBool("enabled"),
	truongRollout,
	truongMangChuoi("allowedUserIds"),
	truongMangChuoi("allowedRoles"),
	truongBool("clientVisible"),
	truongBool("killSwitch"),
}}

// ── Thân đã qua schema ⇒ input của service ───────────────────────────────────

func truongChuoiTu(v jsbody.Value) Truong[string] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[string]{}
	case jsbody.KieuNull:
		return Truong[string]{Co: true, Null: true}
	}
	// Surrogate lẻ ⇒ U+FFFD như Buffer.from(s, 'utf8') của driver pg; NUL giữ
	// nguyên để PG báo 22021 (500) như Nest.
	return Truong[string]{Co: true, V: v.ChuoiUTF8()}
}

// soNguyen: số đã qua IsInt; ngoài int64 ⇒ kẹp về biên (PG báo tràn int4 ⇒
// 500, cùng kết cục với Prisma).
func soNguyen(x float64) int64 {
	switch {
	case x >= math.MaxInt64:
		return math.MaxInt64
	case x <= math.MinInt64:
		return math.MinInt64
	}
	return int64(x)
}

func truongSoTu(v jsbody.Value) Truong[int64] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[int64]{}
	case jsbody.KieuNull:
		return Truong[int64]{Co: true, Null: true}
	}
	return Truong[int64]{Co: true, V: soNguyen(v.So())}
}

func truongBoolTu(v jsbody.Value) Truong[bool] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[bool]{}
	case jsbody.KieuNull:
		return Truong[bool]{Co: true, Null: true}
	}
	return Truong[bool]{Co: true, V: v.Bool()}
}

// truongMangTu: mảng chuỗi đã qua schema; [] ⇒ slice rỗng khác nil.
func truongMangTu(v jsbody.Value) Truong[[]string] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[[]string]{}
	case jsbody.KieuNull:
		return Truong[[]string]{Co: true, Null: true}
	}
	ra := make([]string, 0, len(v.Mang()))
	for _, p := range v.Mang() {
		ra = append(ra, p.ChuoiUTF8())
	}
	return Truong[[]string]{Co: true, V: ra}
}

func taoTuThan(t jsquery.Than) TaoFlag {
	return TaoFlag{
		Name:          t.Lay("name").ChuoiUTF8(),
		Description:   truongChuoiTu(t.Lay("description")),
		Enabled:       truongBoolTu(t.Lay("enabled")),
		ClientVisible: truongBoolTu(t.Lay("clientVisible")),
		KillSwitch:    truongBoolTu(t.Lay("killSwitch")),
		Rollout:       truongSoTu(t.Lay("rolloutPercentage")),
		UserIDs:       truongMangTu(t.Lay("allowedUserIds")),
		Roles:         truongMangTu(t.Lay("allowedRoles")),
	}
}

func suaTuThan(t jsquery.Than) SuaFlag {
	return SuaFlag{
		ExpectedVersion: soNguyen(t.Lay("expectedVersion").So()),
		Description:     truongChuoiTu(t.Lay("description")),
		Enabled:         truongBoolTu(t.Lay("enabled")),
		ClientVisible:   truongBoolTu(t.Lay("clientVisible")),
		KillSwitch:      truongBoolTu(t.Lay("killSwitch")),
		Rollout:         truongSoTu(t.Lay("rolloutPercentage")),
		UserIDs:         truongMangTu(t.Lay("allowedUserIds")),
		Roles:           truongMangTu(t.Lay("allowedRoles")),
	}
}

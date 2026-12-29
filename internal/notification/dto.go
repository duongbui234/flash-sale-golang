package notification

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Request ─────────────────────────────────────────────────────────────────
// Corpus testdata/dto.jsonl khoá từng byte thông điệp và thứ tự của chúng.

const gioiHanMacDinh = 20

// schemaDanhSach là ListNotificationsQueryDto.
var schemaDanhSach = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "cursor", Checks: []jsquery.Check{jsquery.IsUUIDAll("cursor must be a UUID")}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(50, "limit must not be greater than 50"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
	{Name: "filter", Checks: []jsquery.Check{jsquery.IsEnum("filter must be one of the following values: all, unread", "all", "unread")}},
}}

// schemaSua là UpdatePreferencesDto.
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{{
	Name: "items",
	Checks: []jsquery.CheckThan{
		jsquery.ArrayMaxSizeThan(50, "items must contain no more than 50 elements"),
		jsquery.IsArrayThan("items must be an array"),
	},
	Nested: &jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "type", Checks: []jsquery.CheckThan{jsquery.IsEnumThan("type must be one of the following values: "+strings.Join(loaiTatCa, ", "), loaiTatCa...)}},
		{Name: "channel", Checks: []jsquery.CheckThan{jsquery.IsEnumThan("channel must be one of the following values: "+strings.Join(kenhTatCa, ", "), kenhTatCa...)}},
		{Name: "enabled", Checks: []jsquery.CheckThan{jsquery.IsBooleanThan("enabled must be a boolean value")}},
	}},
}}}

type boLoc struct {
	conTro  string // "" ⇒ trang đầu
	gioiHan int32
	chuaDoc bool
}

func docLoc(v jsquery.Values) boLoc {
	l := boLoc{gioiHan: gioiHanMacDinh}
	if v.Has("cursor") {
		l.conTro = v.String("cursor")
	}
	if v.Has("limit") {
		l.gioiHan = int32(v.Number("limit"))
	}
	l.chuaDoc = v.Has("filter") && v.String("filter") == "unread"
	return l
}

// tuyChon là một phần tử đã qua kiểm của UpdatePreferencesDto.
type tuyChon struct {
	loai, kenh string
	bat        bool
}

// docTuyChon: ok = false khi có phần tử là mảng lồng: qua được DTO nhưng Prisma từ chối,
// cả transaction huỷ và Nest ra 500.
func docTuyChon(t jsquery.Than) (ds []tuyChon, ok bool) {
	for _, p := range t.Lay("items").Mang() {
		if p.Kieu() != jsbody.KieuObject {
			return nil, false
		}
		loai, _ := p.Lay("type")
		kenh, _ := p.Lay("channel")
		bat, _ := p.Lay("enabled")
		ds = append(ds, tuyChon{loai: loai.ChuoiUTF8(), kenh: kenh.ChuoiUTF8(), bat: bat.Bool()})
	}
	return ds, true
}

// ── Response ────────────────────────────────────────────────────────────────

// ThongBao là object Prisma thô của Notification, đúng thứ tự khoá.
type ThongBao struct {
	ID        uuid.UUID       `json:"id"`
	UserID    uuid.UUID       `json:"userId"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	Metadata  json.RawMessage `json:"metadata"` // qua jsjson.Normalize
	IsRead    bool            `json:"isRead"`
	ReadAt    *httpx.Time     `json:"readAt"`
	CreatedAt httpx.Time      `json:"createdAt"`
	EventID   string          `json:"eventId"`
}

type trang struct {
	Items       []ThongBao `json:"items"` // luôn non-nil ⇒ []
	NextCursor  *string    `json:"nextCursor"`
	UnreadCount int64      `json:"unreadCount"`
}

type soDem struct {
	Count int64 `json:"count"`
}

// TuyChon là một ô của bảng tuỳ chọn 17 × 3.
type TuyChon struct {
	Type      string `json:"type"`
	Channel   string `json:"channel"`
	Enabled   bool   `json:"enabled"`
	IsDefault bool   `json:"isDefault"`
}

type bangTuyChon struct {
	Items []TuyChon `json:"items"`
}

package order

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

const uuidThu = "0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a"

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func TestGiaiConTro(t *testing.T) {
	ngay := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct {
		ten, cursor string
		luc         time.Time
		id          string // "" ⇒ ID nil
		hong        bool
		loi400      bool
	}{
		{ten: "chu", cursor: b64("x"), loi400: true},
		{ten: "ngoac", cursor: b64("{"), loi400: true},
		{ten: "null", cursor: b64("null"), loi400: true},
		{ten: "rac", cursor: "!!!", loi400: true},
		{ten: "bom", cursor: b64("\ufeff{}"), loi400: true},
		{ten: "du", cursor: b64(`{"id":"` + uuidThu + `","createdAt":"2026-12-01T00:00:00.000Z"}`),
			luc: ngay("2026-12-01T00:00:00Z"), id: uuidThu},
		{ten: "rong", cursor: b64(`{}`), hong: true},
		{ten: "chuoi", cursor: b64(`"abc"`), hong: true},
		{ten: "so", cursor: b64(`1`), hong: true},
		{ten: "mang", cursor: b64(`[]`), hong: true},
		{ten: "ngay-x", cursor: b64(`{"id":"` + uuidThu + `","createdAt":"x"}`), hong: true},
		{ten: "ngay-object", cursor: b64(`{"id":"` + uuidThu + `","createdAt":{}}`), hong: true},
		{ten: "ngay-mang-rong", cursor: b64(`{"id":"` + uuidThu + `","createdAt":[]}`), hong: true},
		{ten: "ngay-qua-lon", cursor: b64(`{"id":"` + uuidThu + `","createdAt":8640000000000001}`), hong: true},
		// Năm <= 0: Prisma gửi chuỗi Postgres không đọc được ⇒ 500.
		{ten: "ngay-nam-0", cursor: b64(`{"id":"` + uuidThu + `","createdAt":"0000-12-31T23:59:59.999Z"}`), hong: true},
		{ten: "ngay-truoc-cong-nguyen", cursor: b64(`{"id":"` + uuidThu + `","createdAt":-62200000000000}`), hong: true},
		{ten: "ngay-nam-1", cursor: b64(`{"id":"` + uuidThu + `","createdAt":"0001-01-01T00:00:00.000Z"}`), luc: ngay("0001-01-01T00:00:00Z"), id: uuidThu},
		{ten: "ngay-null", cursor: b64(`{"id":"` + uuidThu + `","createdAt":null}`), luc: time.UnixMilli(0), id: uuidThu},
		{ten: "ngay-0", cursor: b64(`{"id":"` + uuidThu + `","createdAt":0}`), luc: time.UnixMilli(0), id: uuidThu},
		{ten: "ngay-true", cursor: b64(`{"id":"` + uuidThu + `","createdAt":true}`), luc: time.UnixMilli(1), id: uuidThu},
		{ten: "ngay-le", cursor: b64(`{"id":"` + uuidThu + `","createdAt":1.9}`), luc: time.UnixMilli(1), id: uuidThu},
		{ten: "ngay-2026", cursor: b64(`{"id":"` + uuidThu + `","createdAt":"2026"}`), luc: ngay("2026-01-01T00:00:00Z"), id: uuidThu},
		{ten: "ngay-mang-1", cursor: b64(`{"id":"` + uuidThu + `","createdAt":["2026"]}`), luc: ngay("2026-01-01T00:00:00Z"), id: uuidThu},
		{ten: "ngay-mang-so", cursor: b64(`{"id":"` + uuidThu + `","createdAt":[[2026]]}`), luc: ngay("2026-01-01T00:00:00Z"), id: uuidThu},
		{ten: "thieu-id", cursor: b64(`{"createdAt":"2026-12-01T00:00:00.000Z"}`), luc: ngay("2026-12-01T00:00:00Z")},
		{ten: "id-so", cursor: b64(`{"id":1,"createdAt":"2026-12-01T00:00:00.000Z"}`), hong: true},
		{ten: "id-null", cursor: b64(`{"id":null,"createdAt":"2026-12-01T00:00:00.000Z"}`), hong: true},
		{ten: "id-object", cursor: b64(`{"id":{},"createdAt":"2026-12-01T00:00:00.000Z"}`), hong: true},
		{ten: "id-khong-uuid", cursor: b64(`{"id":"abc","createdAt":"2026-12-01T00:00:00.000Z"}`), luc: ngay("2026-12-01T00:00:00Z"), id: "abc"},
		{ten: "gio-dia-phuong", cursor: b64(`{"id":"abc","createdAt":"2026-12-01T00:00:00"}`), luc: ngay("2026-11-30T17:00:00Z"), id: "abc"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			ct, err := giaiConTro(c.cursor, time.FixedZone("ICT", 7*3600))
			if c.loi400 {
				var ma httpx.MaLoier
				var msg httpx.UserMessager
				if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &ma) || ma.MaLoi() != "INVALID_CURSOR" ||
					!errors.As(err, &msg) || msg.UserMessage() != "Cursor không hợp lệ — vui lòng dùng nextCursor từ response trước" {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (ct.Hong != nil) != c.hong {
				t.Fatalf("Hong = %v, muốn hỏng = %v", ct.Hong, c.hong)
			}
			if c.hong {
				return
			}
			if !ct.Luc.Equal(c.luc) {
				t.Errorf("Luc = %v, muốn %v", ct.Luc, c.luc)
			}
			if (ct.ID == nil) != (c.id == "") || ct.ID != nil && *ct.ID != c.id {
				t.Errorf("ID = %v, muốn %q", ct.ID, c.id)
			}
		})
	}
}

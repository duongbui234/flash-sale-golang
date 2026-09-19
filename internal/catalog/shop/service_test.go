package shop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// storeGia thay catalogdb.Queries: trả row/err, ghi id nhận được vào *idNhan
// (nếu khác nil).
type storeGia struct {
	row    catalogdb.CatalogShop
	err    error
	idNhan *string
}

func (s storeGia) GetPublicShop(_ context.Context, id string) (catalogdb.CatalogShop, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.row, s.err
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy; so có cấu trúc thì hai dạng bằng
// nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null, định dạng
// thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

func ptr[T any](v T) *T { return &v }

// Dòng sqlc → DTO: đủ 9 key theo thứ tự model Prisma (KS1b mảng shops §3.1),
// description/logoUrl null vẫn có key, status/deleted là số (không boolean),
// thời gian .SSSZ kể cả mili giây .000. id đi NGUYÊN tới store (không
// uuid.Parse — spec §11.A).
func TestGetPublic_DongSangDTO9Key(t *testing.T) {
	var id string
	svc := newService(storeGia{idNhan: &id, row: catalogdb.CatalogShop{
		ID:      uuid.MustParse("5b1b0000-0000-7000-8000-000000000103"),
		OwnerID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000004"),
		Name:    "Seed <b>&</b> Store", Description: nil, LogoUrl: ptr("https://cdn.example/l.png"),
		Status: 1, Deleted: 1,
		CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 103_000_000, time.UTC),
		UpdatedAt: time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
	}})
	s, err := svc.GetPublic(context.Background(), "{5B1B0000-0000-7000-8000-000000000103}")
	if err != nil {
		t.Fatalf("GetPublic: %v", err)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000103}" {
		t.Errorf("store nhận id %q, muốn nguyên chuỗi param", id)
	}
	want := `{"id":"5b1b0000-0000-7000-8000-000000000103","ownerId":"5b1b0000-0000-7000-8000-000000000004",` +
		`"name":"Seed <b>&</b> Store","description":null,"logoUrl":"https://cdn.example/l.png","status":1,"deleted":1,` +
		`"createdAt":"2026-09-19T09:00:00.103Z","updatedAt":"2026-09-19T09:00:00.000Z"}`
	if got := jsonNest(t, s); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Không có dòng id + status=1 (không tồn tại, status 0/-1) ⇒ :one trả
// pgx.ErrNoRows ⇒ 404 nguyên văn NotFoundException của shop.service.ts:127
// (KS1b mảng shops, bản sửa C2).
func TestGetPublic_KhongCoDong_404(t *testing.T) {
	_, err := newService(storeGia{err: pgx.ErrNoRows}).GetPublic(context.Background(), uuid.NewString())
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Shop không tồn tại hoặc đã ngừng hoạt động" {
		t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Shop không tồn tại hoặc đã ngừng hoạt động\"", err, status, msg)
	}
}

// Lỗi khác (22P02 với id rác, pool sập) đi lên nguyên, bọc %w ⇒ 500 như
// Prisma ném lỗi thô qua HttpExceptionFilter.
func TestGetPublic_LoiStoreDiLen500(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	_, err := newService(storeGia{err: loi}).GetPublic(context.Background(), "abc")
	if !errors.Is(err, loi) {
		t.Errorf("err = %v, muốn bọc %v", err, loi)
	}
	if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
		t.Errorf("%d %q, muốn 500", status, msg)
	}
}

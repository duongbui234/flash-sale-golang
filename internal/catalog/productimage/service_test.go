package productimage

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

// nhatKyGoi ghi tham số mỗi query nhận được, để test khoá cả luồng gọi (Q2
// chỉ chạy khi Q1 có dòng).
type nhatKyGoi struct {
	idQ1 []string
	idQ2 []uuid.UUID
}

// storeGia thay catalogdb.Queries: Q1 trả id/errQ1, Q2 trả rows/errQ2, ghi
// tham số vào *nk (nếu khác nil).
type storeGia struct {
	id    uuid.UUID
	errQ1 error
	rows  []catalogdb.CatalogProductImage
	errQ2 error
	nk    *nhatKyGoi
}

func (s storeGia) GetProductIDForImages(_ context.Context, productID string) (uuid.UUID, error) {
	if s.nk != nil {
		s.nk.idQ1 = append(s.nk.idQ1, productID)
	}
	return s.id, s.errQ1
}

func (s storeGia) ListProductImages(_ context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductImage, error) {
	if s.nk != nil {
		s.nk.idQ2 = append(s.nk.idQ2, productID)
	}
	return s.rows, s.errQ2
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

// Dòng sqlc → DTO: 8 key theo thứ tự model Prisma (KS1b mảng images §2), alt
// null vẫn có key, position là số, isMain là bool, thời gian .SSSZ kể cả mili
// giây .000; thứ tự phần tử giữ nguyên thứ tự Q2 (service không sort). Q1
// nhận NGUYÊN chuỗi param (không uuid.Parse — spec §11.A); Q2 nhận uuid lấy
// từ Q1.
func TestList_DongSangDTO8Key(t *testing.T) {
	pid := uuid.MustParse("5b1b0000-0000-7000-8000-000000000204")
	nk := &nhatKyGoi{}
	svc := newService(storeGia{id: pid, nk: nk, rows: []catalogdb.CatalogProductImage{
		{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002042"), ProductID: pid,
			Url: "https://cdn.example/a.png?x=<b>&y=1", Alt: nil, Position: 0, IsMain: false,
			CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 9, 19, 9, 0, 0, 204_000_000, time.UTC),
		},
		{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002041"), ProductID: pid,
			Url: "https://cdn.example/b.png", Alt: ptr("Ảnh chính"), Position: 3, IsMain: true,
			CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 204_000_000, time.UTC),
			UpdatedAt: time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		},
	}})
	imgs, err := svc.List(context.Background(), "{5B1B0000-0000-7000-8000-000000000204}")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(nk.idQ1) != 1 || nk.idQ1[0] != "{5B1B0000-0000-7000-8000-000000000204}" {
		t.Errorf("Q1 nhận %q, muốn đúng một lần nguyên chuỗi param", nk.idQ1)
	}
	if len(nk.idQ2) != 1 || nk.idQ2[0] != pid {
		t.Errorf("Q2 nhận %v, muốn đúng một lần uuid %s từ Q1", nk.idQ2, pid)
	}
	want := `[{"id":"5b1b0000-0000-7000-8000-000000002042","productId":"5b1b0000-0000-7000-8000-000000000204",` +
		`"url":"https://cdn.example/a.png?x=<b>&y=1","alt":null,"position":0,"isMain":false,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.204Z"},` +
		`{"id":"5b1b0000-0000-7000-8000-000000002041","productId":"5b1b0000-0000-7000-8000-000000000204",` +
		`"url":"https://cdn.example/b.png","alt":"Ảnh chính","position":3,"isMain":true,` +
		`"createdAt":"2026-09-19T09:00:00.204Z","updatedAt":"2026-09-19T09:00:01.000Z"}]`
	if got := jsonNest(t, imgs); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Sản phẩm không ảnh: Q2 trả nil slice (sqlc :many không có dòng) nhưng data
// phải là [] như findMany của Prisma, không phải null.
func TestList_KhongAnh_MangRong(t *testing.T) {
	imgs, err := newService(storeGia{id: uuid.New()}).List(context.Background(), uuid.NewString())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := jsonNest(t, imgs); got != "[]" {
		t.Errorf("List không ảnh = %s, muốn []", got)
	}
}

// Không có dòng id + deleted = 0 (không tồn tại, đã xoá) ⇒ :one trả
// pgx.ErrNoRows ⇒ 404 nguyên văn NotFoundException của
// product-image.service.ts:120, và KHÔNG chạy Q2.
func TestList_KhongCoSanPham_404(t *testing.T) {
	nk := &nhatKyGoi{}
	_, err := newService(storeGia{errQ1: pgx.ErrNoRows, nk: nk}).List(context.Background(), uuid.NewString())
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
		t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Không tìm thấy sản phẩm\"", err, status, msg)
	}
	if len(nk.idQ2) != 0 {
		t.Errorf("Q2 bị gọi %d lần sau 404, muốn 0", len(nk.idQ2))
	}
}

// Lỗi khác ở Q1 (22P02 với id rác, pool sập) hay ở Q2 đi lên nguyên, bọc %w
// ⇒ 500 như Prisma ném lỗi thô qua HttpExceptionFilter.
func TestList_LoiStoreDiLen500(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: loi},
		"Q2": {id: uuid.New(), errQ2: loi},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).List(context.Background(), "abc")
			if !errors.Is(err, loi) {
				t.Errorf("err = %v, muốn bọc %v", err, loi)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("%d %q, muốn 500", status, msg)
			}
		})
	}
}

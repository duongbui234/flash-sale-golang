package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// storeGia thay storeDong: trả rows/err và ghi truyVan nhận được.
type storeGia struct {
	rows []dongReview
	err  error
	tv   *truyVan
}

func (g storeGia) danhSach(_ context.Context, tv truyVan) ([]dongReview, error) {
	if g.tv != nil {
		*g.tv = tv
	}
	return g.rows, g.err
}

func (g storeGia) shopCuaChu(context.Context, string) ([]uuid.UUID, error) { return nil, g.err }

// dongMau: dòng thứ n (1…) của product 209, created_at giảm dần theo n.
func dongMau(n int) dongReview {
	return dongReview{
		ID:        uuid.MustParse(fmt.Sprintf("5b1b0000-0000-7000-8000-%012d", 7000+n)),
		ProductID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000209"),
		Rating:    5, Images: []byte(`[]`), Status: "PUBLISHED", IsVerified: true,
		CreatedAt: time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC).Add(-time.Duration(n) * time.Minute),
	}
}

func idCua(items []Review) []string {
	var ra []string
	for _, r := range items {
		ra = append(ra, r.ID.String()[32:])
	}
	return ra
}

// take = limit + 1; DB trả limit + 1 dòng ⇒ cắt còn limit, nextCursor là
// cursor của ITEM CUỐI trang (không phải dòng thứ limit + 1).
func TestServiceList_CoTrangSau_CursorCuaItemCuoi(t *testing.T) {
	var tv truyVan
	svc := newService(storeGia{rows: []dongReview{dongMau(1), dongMau(2), dongMau(3)}, tv: &tv})
	trang, err := svc.List(context.Background(), "5B1B0000-0000-7000-8000-000000000209", BoLoc{Sort: "helpful", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if want := (truyVan{productID: "5B1B0000-0000-7000-8000-000000000209", boLoc: BoLoc{Sort: "helpful", Limit: 2}, lay: 3}); !reflect.DeepEqual(tv, want) {
		t.Errorf("truyVan = %+v, muốn %+v", tv, want)
	}
	if got := idCua(trang.Items); len(got) != 2 || got[0] != "7001" || got[1] != "7002" {
		t.Errorf("items %v, muốn [7001 7002]", got)
	}
	want := pagination.Encode("5b1b0000-0000-7000-8000-000000007002", dongMau(2).CreatedAt)
	if trang.NextCursor == nil || *trang.NextCursor != want {
		t.Errorf("nextCursor = %v, muốn %q", trang.NextCursor, want)
	}
}

// DB trả đúng limit dòng (kể cả trang cuối đầy) hoặc ít hơn ⇒ nextCursor null;
// không dòng nào ⇒ items [] chứ không null.
func TestServiceList_KhongTrangSau_NextCursorNull(t *testing.T) {
	for _, ca := range []struct {
		ten  string
		rows []dongReview
		want string
	}{
		{"đúng limit", []dongReview{dongMau(1), dongMau(2)}, `2 null`},
		{"ít hơn limit", []dongReview{dongMau(1)}, `1 null`},
		{"rỗng", nil, `0 null`},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			trang, err := newService(storeGia{rows: ca.rows}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 2})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(trang.NextCursor)
			if got := fmt.Sprintf("%d %s", len(trang.Items), b); got != ca.want || trang.Items == nil {
				t.Errorf("= %s (items nil: %v), muốn %s", got, trang.Items == nil, ca.want)
			}
		})
	}
	trang, _ := newService(storeGia{}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 20})
	if b, _ := json.Marshal(trang); string(b) != `{"items":[],"nextCursor":null}` {
		t.Errorf("trang rỗng = %s", b)
	}
}

// `filter.cursor ? decodeCursor(filter.cursor) : null`: cursor giải được ⇒
// dùng id (nguyên văn, kể cả id hỏng: Postgres quyết định); không giải được
// hoặc rỗng ⇒ trang 1, không lỗi.
func TestServiceList_Cursor(t *testing.T) {
	luc := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, ca := range []struct {
		ten, cursor string
		co          bool
		id          string
	}{
		{"hợp lệ", pagination.Encode("5b1b0000-0000-7000-8000-000000007063", luc), true, "5b1b0000-0000-7000-8000-000000007063"},
		{"id rác vẫn dùng", pagination.Encode("abc", luc), true, "abc"},
		{"id rỗng vẫn dùng", pagination.Encode("", luc), true, ""},
		{"rác", "zzz", false, ""},
		{"rỗng", "", false, ""},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			var tv truyVan
			if _, err := newService(storeGia{tv: &tv}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 20, Cursor: ca.cursor}); err != nil {
				t.Fatal(err)
			}
			if tv.coCursor != ca.co || tv.cursorID != ca.id {
				t.Errorf("coCursor=%v cursorID=%q, muốn %v %q", tv.coCursor, tv.cursorID, ca.co, ca.id)
			}
		})
	}
}

// Map như toReviewResponse: images qua jsjson.Normalize (1.0 ⇒ 1, key chỉ số
// mảng lên đầu), jsonb `null` ⇒ []; thời gian NULL ⇒ null.
func TestServiceList_MapDong(t *testing.T) {
	d := dongMau(1)
	d.Images = []byte(`[1.0, {"b": 1, "10": 2}, "x"]`)
	d.Comment = nil
	sua := time.Date(2026, 9, 21, 10, 0, 0, 42_000_000, time.UTC)
	d.EditedAt, d.EditCount = &sua, 3
	null := dongMau(2)
	null.Images = []byte(`null`)
	trang, err := newService(storeGia{rows: []dongReview{d, null}}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(trang.Items)
	want := `[{"id":"5b1b0000-0000-7000-8000-000000007001","productId":"5b1b0000-0000-7000-8000-000000000209",` +
		`"orderItemId":"00000000-0000-0000-0000-000000000000","userId":"00000000-0000-0000-0000-000000000000",` +
		`"shopId":"00000000-0000-0000-0000-000000000000","rating":5,"comment":null,"images":[1,{"10":2,"b":1},"x"],` +
		`"videoUrl":null,"status":"PUBLISHED","isVerified":true,"sellerReply":null,"sellerReplyAt":null,` +
		`"helpfulCount":0,"editedAt":"2026-09-21T10:00:00.042Z","editCount":3,"createdAt":"2026-09-20T11:59:00.000Z"},` +
		`{"id":"5b1b0000-0000-7000-8000-000000007002","productId":"5b1b0000-0000-7000-8000-000000000209",` +
		`"orderItemId":"00000000-0000-0000-0000-000000000000","userId":"00000000-0000-0000-0000-000000000000",` +
		`"shopId":"00000000-0000-0000-0000-000000000000","rating":5,"comment":null,"images":[],` +
		`"videoUrl":null,"status":"PUBLISHED","isVerified":true,"sellerReply":null,"sellerReplyAt":null,` +
		`"helpfulCount":0,"editedAt":null,"editCount":0,"createdAt":"2026-09-20T11:58:00.000Z"}]`
	if string(got) != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

// Lỗi của store (Postgres 22P02, hết hạn context…) và jsonb không đọc được đi
// lên nguyên (bọc %w) ⇒ 500 như Prisma ném lỗi thô.
func TestServiceList_Loi500(t *testing.T) {
	goc := errors.New("lỗi DB")
	_, err := newService(storeGia{err: goc}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 20})
	if !errors.Is(err, goc) {
		t.Errorf("err = %v, muốn bọc lỗi của store", err)
	}
	hong := dongMau(1)
	hong.Images = []byte(`{`)
	_, err2 := newService(storeGia{rows: []dongReview{hong}}).List(context.Background(), "x", BoLoc{Sort: "recent", Limit: 20})
	for _, e := range []error{err, err2} {
		if status, msg := httpx.StatusFor(e); status != http.StatusInternalServerError || msg != "Internal server error" {
			t.Errorf("StatusFor(%v) = %d %q, muốn 500", e, status, msg)
		}
	}
}

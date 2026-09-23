package review

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// corpusJsquery là corpus mà scripts/probe/p-jsquery.mjs ghi từ code THẬT của
// Nest (ValidationPipe + ReviewFilterDto). Test của jsquery kiểm nó trên bản
// sao schema trong test của chính package đó; test ở đây kiểm SCHEMA THẬT của
// route (schemaBoLoc) và phần đặt mặc định của docBoLoc, để hai bản không trôi
// khỏi nhau.
const corpusJsquery = "../../platform/jsquery/testdata/corpus.jsonl"

// soVectorReviews: số vector loại "reviews" lúc chốt lát 1c.1 (bằng
// soVectorToiThieu["reviews"] của jsquery). Ít hơn = corpus bị cắt.
const soVectorReviews = 942

type vectorReviews struct {
	Loai   string            `json:"loai"`
	Ten    string            `json:"ten"`
	Vao    string            `json:"vao"`
	Status int               `json:"status"`
	Msg0   string            `json:"msg0"`
	Dto    map[string]string `json:"dto"`
}

// boLocTuDto đổi dto mà probe ghi (nhãn "n:<bit float64>", "b:…", "s:…", gồm
// cả giá trị mặc định của lớp) thành BoLoc mà service phải nhận: rating vắng ⇒
// 0, cursor vắng ⇒ "".
func boLocTuDto(t *testing.T, dto map[string]string) BoLoc {
	t.Helper()
	so := func(k string) int {
		v, co := dto[k]
		if !co {
			return 0
		}
		b, err := hex.DecodeString(strings.TrimPrefix(v, "n:"))
		if err != nil || len(b) != 8 {
			t.Fatalf("nhãn số %q của %s", v, k)
		}
		return int(math.Float64frombits(binary.BigEndian.Uint64(b)))
	}
	return BoLoc{
		Rating:   so("rating"),
		HasMedia: dto["hasMedia"] == "b:true",
		HasReply: dto["hasReply"] == "b:true",
		Sort:     strings.TrimPrefix(dto["sort"], "s:"),
		Cursor:   strings.TrimPrefix(dto["cursor"], "s:"),
		Limit:    so("limit"),
	}
}

// Schema thật của route khớp Nest trên mọi vector "reviews" của corpus: 400
// cùng msg[0]; 200 thì BoLoc đúng giá trị Nest dùng (kể cả sort = 'recent',
// limit = 20 khi vắng, Boolean('false') = true, 1e1 = 10).
func TestDocBoLoc_KhopCorpusNest(t *testing.T) {
	f, err := os.Open(corpusJsquery)
	if err != nil {
		t.Fatalf("mở corpus của jsquery: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	so, lech := 0, 0
	for dong := 1; sc.Scan(); dong++ {
		var v vectorReviews
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("%s:%d: %v", corpusJsquery, dong, err)
		}
		if v.Loai != "reviews" {
			continue
		}
		so++
		got, err := docBoLoc(jsquery.Parse(v.Vao))
		var bao string
		switch {
		case err != nil:
			if status, msg := httpx.StatusFor(err); status != v.Status || msg != v.Msg0 {
				bao = "Go " + msg + ", Nest " + v.Msg0
			}
		case v.Status != 200:
			bao = "Go 200, Nest " + v.Msg0
		default:
			if want := boLocTuDto(t, v.Dto); got != want {
				bao = "BoLoc Go " + jsonCua(t, got) + ", Nest " + jsonCua(t, want)
			}
		}
		if bao != "" {
			if lech++; lech <= 20 {
				t.Errorf("corpus dòng %d (%s): %s", dong, v.Ten, bao)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if lech > 0 {
		t.Errorf("%d/%d vector lệch", lech, so)
	}
	if so < soVectorReviews {
		t.Errorf("corpus có %d vector reviews, muốn ≥ %d", so, soVectorReviews)
	}
}

func jsonCua(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Item có đúng 17 key theo thứ tự của toReviewResponse (review.mapper.ts), số
// là JSON number, thời gian dạng .SSSZ, cột NULL giữ key với null.
func TestReview_JSON17KeyTheoThuTu(t *testing.T) {
	luc := func(ms int) httpx.Time {
		return httpx.NewTime(time.Date(2026, 9, 20, 11, 50, 0, ms*1_000_000, time.UTC))
	}
	chuoi := func(s string) *string { return &s }
	tl := luc(512)
	r := Review{
		ID:            uuid.MustParse("5b1b0000-0000-7000-8000-000000007001"),
		ProductID:     uuid.MustParse("5b1b0000-0000-7000-8000-000000000209"),
		OrderItemID:   uuid.MustParse("5b1b0000-0000-7000-8000-000000008001"),
		UserID:        uuid.MustParse("5b1b0000-0000-7000-8000-000000000005"),
		ShopID:        uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"),
		Rating:        5,
		Comment:       chuoi("Seed 1c: 5 sao (7001)."),
		Images:        json.RawMessage(`["https://picsum.photos/seed/5b1b-7001-1/600/600"]`),
		VideoURL:      nil,
		Status:        "PUBLISHED",
		IsVerified:    true,
		SellerReply:   chuoi("Shop cảm ơn bạn (7001)."),
		SellerReplyAt: &tl,
		HelpfulCount:  12,
		EditedAt:      nil,
		EditCount:     0,
		CreatedAt:     luc(1),
	}
	want := `{"id":"5b1b0000-0000-7000-8000-000000007001","productId":"5b1b0000-0000-7000-8000-000000000209",` +
		`"orderItemId":"5b1b0000-0000-7000-8000-000000008001","userId":"5b1b0000-0000-7000-8000-000000000005",` +
		`"shopId":"5b1b0000-0000-7000-8000-000000000104","rating":5,"comment":"Seed 1c: 5 sao (7001).",` +
		`"images":["https://picsum.photos/seed/5b1b-7001-1/600/600"],"videoUrl":null,"status":"PUBLISHED",` +
		`"isVerified":true,"sellerReply":"Shop cảm ơn bạn (7001).","sellerReplyAt":"2026-09-20T11:50:00.512Z",` +
		`"helpfulCount":12,"editedAt":null,"editCount":0,"createdAt":"2026-09-20T11:50:00.001Z"}`
	if got := jsonCua(t, r); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}

	cur := "eyJpZCI6IngifQ"
	for _, ca := range []struct {
		trang Trang
		want  string
	}{
		{Trang{Items: []Review{}}, `{"items":[],"nextCursor":null}`},
		{Trang{Items: []Review{}, NextCursor: &cur}, `{"items":[],"nextCursor":"eyJpZCI6IngifQ"}`},
	} {
		if got := jsonCua(t, ca.trang); got != ca.want {
			t.Errorf("Trang = %s, muốn %s", got, ca.want)
		}
	}
}

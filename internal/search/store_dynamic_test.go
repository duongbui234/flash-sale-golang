package search

// Unit test của nhánh FTS (spec SP1 §13.B "FTS"; S45; KS1d Sr §5, C6), chạy
// trong -short, không cần Postgres. Mốc là output của PROBE-PRISMA
// scripts/probe/p-search-fts-sql.mjs (testdata/fts-prisma.jsonl, sinh bằng
// máy): SearchFallbackService THẬT của Nest trên Prisma 7.8 + adapter-pg thật,
// pool giả — câu SQL nguyên văn và tham số node-pg gửi trên dây cho từng query
// thô, toTsQuery thật, và `data` mà Nest dựng từ dòng của testdata/fts-dong.json.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/search/internal/searchdb"
)

// mucProbeFTS là một dòng của testdata/fts-prisma.jsonl.
type mucProbeFTS struct {
	Loai   string    `json:"loai"` // sql | tsq | anhXa
	Ten    string    `json:"ten"`
	Query  string    `json:"query"`  // sql: query thô
	SQL    *string   `json:"sql"`    // sql: câu Prisma nguyên văn; nil ⇒ không phát câu nào
	ThamSo []*string `json:"thamSo"` // sql: chuỗi node-pg gửi trên dây
	Q      []rune    `json:"q"`      // tsq: q (code point)
	Tsq    *[]rune   `json:"tsq"`    // tsq: toTsQuery của Nest; nil ⇒ null
	Dong   []string  `json:"dong"`   // anhXa: id các dòng cấp cho adapter, theo thứ tự
	DuLieu string    `json:"duLieu"` // sql, anhXa: JSON.stringify của data
}

func docProbeFTS(t *testing.T) (sqls, tsqs, anhXas []mucProbeFTS) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "fts-prisma.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	for dec.More() {
		var m mucProbeFTS
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		switch m.Loai {
		case "sql":
			sqls = append(sqls, m)
		case "tsq":
			tsqs = append(tsqs, m)
		case "anhXa":
			anhXas = append(anhXas, m)
		default:
			t.Fatalf("loại lạ %q", m.Loai)
		}
	}
	return sqls, tsqs, anhXas
}

// dongFTS là một dòng của testdata/fts-dong.json: mọi giá trị ở dạng text mà
// Postgres trả (nil ⇒ NULL). Integration test chèn đúng các chữ này.
type dongFTS struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	ShopName     string  `json:"shop_name"`
	Status       string  `json:"status"`
	Deleted      string  `json:"deleted"`
	ShopID       string  `json:"shop_id"`
	CategoryID   *string `json:"category_id"`
	MinPrice     *string `json:"min_price"`
	MaxPrice     *string `json:"max_price"`
	AvgRating    *string `json:"avg_rating"`
	ReviewCount  string  `json:"review_count"`
	IsFlashSale  string  `json:"is_flash_sale"`
	Slug         *string `json:"slug"`
	ThumbnailURL *string `json:"thumbnail_url"`
	SoldCount    string  `json:"sold_count"`
}

func docDongFTS(t *testing.T) []dongFTS {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "fts-dong.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ds []dongFTS
	if err := json.Unmarshal(raw, &ds); err != nil {
		t.Fatal(err)
	}
	return ds
}

// cotText: 11 cột của câu FTS (thứ tự SELECT) ở dạng text của một dòng.
func (d dongFTS) cotText() []*string {
	return []*string{&d.ID, &d.ShopID, &d.Name, d.Slug, d.ThumbnailURL, &d.SoldCount, d.MinPrice, d.MaxPrice,
		d.AvgRating, &d.ReviewCount, &d.IsFlashSale}
}

// itemTuDong: itemFTS của một dòng, đọc từ chữ text như Postgres trả.
func itemTuDong(t *testing.T, d dongFTS) itemFTS {
	t.Helper()
	so := func(s string) int32 {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		return int32(n)
	}
	numeric := func(s *string) pgtype.Numeric {
		var n pgtype.Numeric
		if s != nil {
			if err := n.Scan(*s); err != nil {
				t.Fatalf("numeric %q: %v", *s, err)
			}
		}
		return n
	}
	return itemFTS{
		ID: uuid.MustParse(d.ID), ShopID: uuid.MustParse(d.ShopID), Name: d.Name, Slug: d.Slug,
		ThumbnailURL: d.ThumbnailURL, SoldCount: so(d.SoldCount), MinPrice: numeric(d.MinPrice),
		MaxPrice: numeric(d.MaxPrice), AvgRating: numeric(d.AvgRating), ReviewCount: so(d.ReviewCount),
		IsFlashSale: d.IsFlashSale == "t",
	}
}

// dtoThu: timKiemDTO của một query thô HỢP LỆ, dựng bằng CHÍNH bộ đọc của
// handler (docTimKiem trên jsquery.Parse, như ValidationPipe của Nest:
// Number()/Boolean() của JS, limit mặc định 24). Query bị từ chối (400) là
// lỗi của test: mọi query ở đây Nest đều nhận.
func dtoThu(t *testing.T, raw string) timKiemDTO {
	t.Helper()
	d, err := docTimKiem(jsquery.Parse(raw))
	if err != nil {
		t.Fatalf("%s: docTimKiem: %v", raw, err)
	}
	return d
}

// chuTrenDay: chữ mà tham số Go mang tới Postgres, để so với chuỗi node-pg.
func chuTrenDay(t *testing.T, a any) string {
	t.Helper()
	switch v := a.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	}
	t.Fatalf("tham số kiểu %T", a)
	return ""
}

// toTsQuery của Go trùng toTsQuery THẬT của Nest trên 62 chuỗi: ví dụ của
// spec, chỉ dấu câu/khoảng trắng (⇒ rỗng), chữ Unicode 16/17 mà unicode của Go
// 1.25 chưa có (Garay, CJK Ext J), mọi khoảng trắng của V8 (NBSP, U+2028,
// U+3000, BOM, \v…), ký tự định dạng không phải khoảng trắng (U+180E, U+200B,
// U+0085), dấu kết hợp, số không phải ASCII, emoji, và 37 mẫu đều trên toàn
// dải code point.
func TestToTsQuery_KhopNest(t *testing.T) {
	_, tsqs, _ := docProbeFTS(t)
	if len(tsqs) != 62 {
		t.Fatalf("corpus có %d mục tsq, muốn 62", len(tsqs))
	}
	for _, m := range tsqs {
		muon := ""
		if m.Tsq != nil {
			muon = string(*m.Tsq)
		}
		if got := toTsQuery(string(m.Q)); got != muon {
			t.Errorf("%s: toTsQuery(%U) = %U, muốn %U", m.Ten, m.Q, []rune(got), []rune(muon))
		}
	}
}

// Câu Go trùng câu Prisma NGUYÊN VĂN (cùng dãy token; chỉ khác khoảng trắng)
// và tham số Go mang đúng chữ node-pg gửi, cho 235 query thô: 64 tập filter ×
// 3 bộ giá trị (UUID thường/HOA/{uuid}/32 hex liền; isFlashSale true, rỗng,
// "false"; giá rỗng, 0x10, 1e21), dạng q, LIMIT, 22P02, số JS (2⁶³, 1e+21,
// 1e+39, -0). Query mà Nest không phát câu nào (q chỉ dấu câu, kể cả kèm
// shopId=abc) ⇒ toTsQuery rỗng: timFTS không chạy câu nào.
func TestCauFTS_KhopCauPrismaNguyenVan(t *testing.T) {
	sqls, _, _ := docProbeFTS(t)
	soCau, soRong := 0, 0
	cacCau := map[string]bool{}
	for _, m := range sqls {
		d := dtoThu(t, m.Query)
		tsq := toTsQuery(d.Q)
		if m.SQL == nil {
			soRong++
			if tsq != "" {
				t.Errorf("%s: toTsQuery = %q, muốn rỗng (Nest không phát câu nào)", m.Ten, tsq)
			}
			continue
		}
		soCau++
		sql, args, err := cauFTS(d, tsq).ToSql()
		if err != nil {
			t.Fatalf("%s: %v", m.Ten, err)
		}
		cacCau[sql] = true
		if got, muon := strings.Join(strings.Fields(sql), " "), strings.Join(strings.Fields(*m.SQL), " "); got != muon {
			t.Errorf("%s:\n Go     %s\n Prisma %s", m.Ten, got, muon)
		}
		var chu []string
		for _, a := range args {
			chu = append(chu, chuTrenDay(t, a))
		}
		var muonChu []string
		for _, s := range m.ThamSo {
			if s == nil {
				t.Fatalf("%s: tham số null", m.Ten)
			}
			muonChu = append(muonChu, *s)
		}
		if !slices.Equal(chu, muonChu) {
			t.Errorf("%s: tham số Go %q, node-pg %q", m.Ten, chu, muonChu)
		}
	}
	if soCau != 229 || soRong != 6 || len(cacCau) != 64 {
		t.Errorf("phủ khác lần chạy mốc: %d câu, %d query không câu, %d chữ SQL khác nhau; muốn 229, 6, 64",
			soCau, soRong, len(cacCau))
	}
}

// data của Go trùng TỪNG BYTE JSON.stringify của Nest cho mọi dòng của
// fts-dong.json, từng dòng một rồi cả 34 dòng: slug NULL ⇒ id, slug rỗng giữ
// rỗng, thumbnail NULL ⇒ chuỗi rỗng, numeric NULL/NaN ⇒ 0, 120000.5000 ⇒
// 120000.5, 999999999999999.9999 ⇒ 1000000000000000, 0.0001, int4 lớn nhất,
// tên có "<b>&" không escape. Không dòng nào ⇒ emptyResult của Nest.
func TestDuLieuFTS_KhopNest(t *testing.T) {
	sqls, _, anhXas := docProbeFTS(t)
	theoID := map[string]dongFTS{}
	for _, d := range docDongFTS(t) {
		theoID[d.ID] = d
	}
	if len(anhXas) != 35 || len(theoID) != 34 {
		t.Fatalf("%d mục anhXa, %d dòng; muốn 35 và 34", len(anhXas), len(theoID))
	}
	for _, m := range anhXas {
		var items []itemFTS
		for _, id := range m.Dong {
			items = append(items, itemTuDong(t, theoID[id]))
		}
		data, soItem, err := duLieuFTS(items)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != m.DuLieu || soItem != len(m.Dong) {
			t.Errorf("%s:\n Go   %s (%d item)\n Nest %s", m.Ten, data, soItem, m.DuLieu)
		}
	}
	rong, soItem, err := duLieuFTS([]itemFTS{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range sqls {
		if string(rong) != m.DuLieu || soItem != 0 {
			t.Errorf("%s: data rỗng Go %s, Nest %s", m.Ten, rong, m.DuLieu)
		}
	}
}

// nguonDem là nguonKetNoi đếm số lần được gọi và luôn trả lỗi.
type nguonDem struct{ lan *int }

var errNguonDem = errors.New("nguonDem: không được lấy kết nối")

func (n nguonDem) layKetNoi(context.Context) (searchdb.DBTX, func(), error) {
	*n.lan++
	return nil, nil, errNguonDem
}

// q chỉ gồm dấu câu hay khoảng trắng ⇒ emptyResult của Nest: timFTS trả
// slice rỗng khác nil, không lỗi, KHÔNG lấy kết nối — kể cả khi shopId là
// "abc" (câu mà chạy sẽ ra 22P02). q có chữ thì có lấy kết nối (lỗi đi lên).
func TestTimFTS_EmptyResult_KhongLayKetNoi(t *testing.T) {
	sqls, _, _ := docProbeFTS(t)
	lan := 0
	s := &storeFTS{nguon: nguonDem{&lan}, han: time.Second}
	soRong := 0
	for _, m := range sqls {
		if m.SQL != nil {
			continue
		}
		soRong++
		ds, err := s.timFTS(context.Background(), dtoThu(t, m.Query))
		if err != nil || ds == nil || len(ds) != 0 {
			t.Errorf("%s: = %#v (%v), muốn slice rỗng khác nil", m.Ten, ds, err)
		}
	}
	if soRong != 6 || lan != 0 {
		t.Errorf("%d query không câu, lấy kết nối %d lần; muốn 6 và 0", soRong, lan)
	}
	if _, err := s.timFTS(context.Background(), dtoThu(t, "q=seed")); !errors.Is(err, errNguonDem) || lan != 1 {
		t.Errorf("q=seed: err = %v, lấy kết nối %d lần; muốn errNguonDem và 1", err, lan)
	}
}

// Store FTS của production: lấy kết nối chờ tối đa pg.HanLayKetNoi (10 s, như
// connectionTimeoutMillis của pool Prisma), câu truy vấn hạn
// pg.TimeoutTruyVanDong (8 s, S30, ID-015).
func TestNewStoreFTS_HanLayKetNoiVaHanTruyVan(t *testing.T) {
	s := newStoreFTS(nil)
	if p, ok := s.nguon.(poolCoHan); !ok || p.han != 10*time.Second {
		t.Errorf("nguon = %#v, muốn poolCoHan hạn 10s (pg.HanLayKetNoi = %v)", s.nguon, pg.HanLayKetNoi)
	}
	if s.han != 8*time.Second {
		t.Errorf("han = %v, muốn 8s (pg.TimeoutTruyVanDong = %v)", s.han, pg.TimeoutTruyVanDong)
	}
}

// chuSoFTS in như String(n) của JS; NaN/±Infinity không tới được từ DTO
// (IsInt) nhưng vẫn in như JS.
func TestChuSoFTS_NhuStringCuaJS(t *testing.T) {
	for _, ca := range []struct {
		f    float64
		muon string
	}{
		{0, "0"}, {math.Copysign(0, -1), "0"}, {16, "16"}, {120000, "120000"},
		{9223372036854775807, "9223372036854776000"}, {1e21, "1e+21"}, {1e39, "1e+39"},
		{123456789012345680000, "123456789012345680000"}, {0.5, "0.5"}, {1e-7, "1e-7"},
		{math.NaN(), "NaN"}, {math.Inf(1), "Infinity"}, {math.Inf(-1), "-Infinity"},
	} {
		if got := chuSoFTS(ca.f); got != ca.muon {
			t.Errorf("chuSoFTS(%v) = %q, muốn %q", ca.f, got, ca.muon)
		}
	}
}

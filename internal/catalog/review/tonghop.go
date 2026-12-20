// internal/catalog/review/tonghop.go
//
// Phép gộp điểm đánh giá của consumer review.aggregation (SP4a Task 9, spec
// SP4 §4.3): port review/services/review-aggregation.service.ts của Nest
// 475ac71 (applyCreate, applyRemove, applyEdit, applyStatusChange; rebuild chỉ
// admin gọi, không consumer nào dùng). Mọi hàm chạy trên tx đã khoá dòng sản
// phẩm (tonghop_consumer.go).
//
// Payload là JSON.parse của thân message, không qua DTO nào: rating có thể là
// chuỗi, null, mảng… Nest tính bằng toán tử JS nên phần dưới port đúng ngữ
// nghĩa đó (đã đối chiếu với Nest qua replay worker-review-aggregation):
//   - `prevAvg * prevCount + rating`: rating là chuỗi/mảng/object ⇒ nối chuỗi
//     rồi `/ n` ép số ("0" + "5" ⇒ "05" ⇒ 5; "0" + "abc" ⇒ NaN);
//   - `dist[String(rating)] += 1`: khoá lạ (vd "6", "null") thêm khoá giá trị
//     NaN (JSON ⇒ null); khoá trùng tên thuộc tính của Object.prototype đọc
//     ra hàm ("constructor" ⇒ "function Object() { [native code] }1");
//     "__proto__" thì phép gán bị bỏ qua;
//   - `newAvg.toFixed(2)` của JS (hoà làm tròn lên: 4.125 ⇒ "4.13"; NaN ⇒
//     "NaN" và Postgres lưu NaN; ≥ 1e21 ⇒ dạng mũ, numeric(3,2) tràn ⇒ lỗi).
package review

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// tongHop là ReviewAggregationService. now: đồng hồ của Prisma
// (ratingUpdatedAt: new Date() và @updatedAt).
type tongHop struct {
	now func() time.Time
}

func (s *tongHop) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

var errIDKhongPhaiChuoi = errors.New("review.aggregation: productId không phải chuỗi (findUniqueOrThrow từ chối)")

// sanPham là phần product.findUniqueOrThrow đọc.
type sanPham struct {
	avg   float64 // `avgRating ? Number(avgRating) : 0`
	count int64
	dist  *phanBo
}

// doc = findUniqueOrThrow({ where: { id: productId } }): id không phải chuỗi
// (undefined, null, …) ⇒ PrismaClientValidationError; không có dòng ⇒ P2025.
func (s *tongHop) doc(ctx context.Context, q *catalogdb.Queries, id jsbody.Value) (string, sanPham, error) {
	if id.Kieu() != jsbody.KieuChuoi {
		return "", sanPham{}, errIDKhongPhaiChuoi
	}
	ma := id.ChuoiUTF8()
	r, err := q.DocTongHopSanPham(ctx, ma)
	if err != nil {
		return "", sanPham{}, err
	}
	sp := sanPham{count: int64(r.ReviewCount), dist: phanBoTu(r.StarDistribution)}
	if r.AvgRating != "" { // '' = NULL (câu SQL COALESCE)
		if sp.avg, err = strconv.ParseFloat(r.AvgRating, 64); err != nil {
			return "", sanPham{}, fmt.Errorf("review.aggregation: avg_rating %q: %w", r.AvgRating, err)
		}
	}
	return ma, sp, nil
}

// dem32: Int của Prisma; ngoài int4 thì Postgres báo lỗi, Go trả lỗi trước.
func dem32(n int64) (int32, error) {
	if n > math.MaxInt32 || n < math.MinInt32 {
		return 0, fmt.Errorf("review.aggregation: review_count %d ngoài int4", n)
	}
	return int32(n), nil
}

// applyCreate: avg = (prevAvg·prevCount + rating)/(prevCount+1), count++,
// dist[String(rating)] += 1. Trả newAvg chưa làm tròn và count mới (payload
// rating.aggregated).
func (s *tongHop) applyCreate(ctx context.Context, q *catalogdb.Queries, id, rating jsbody.Value) (float64, int32, error) {
	ma, sp, err := s.doc(ctx, q, id)
	if err != nil {
		return 0, 0, err
	}
	n, err := dem32(sp.count + 1)
	if err != nil {
		return 0, 0, err
	}
	avg := congJS(sp.avg*float64(sp.count), rating) / float64(n)
	sp.dist.tang(chuoiJS(rating))
	a := toFixed2(avg)
	err = q.GhiTongHopSanPham(ctx, catalogdb.GhiTongHopSanPhamParams{
		Avg: &a, ReviewCount: n, StarDistribution: sp.dist.json(), Luc: s.luc(), ID: ma,
	})
	return avg, n, err
}

// applyRemove: count = max(count−1, 0), dist[String(rating)] =
// max(dist−1, 0), avg = count 0 ? null : (prevAvg·prevCount − rating)/count.
func (s *tongHop) applyRemove(ctx context.Context, q *catalogdb.Queries, id, rating jsbody.Value) error {
	ma, sp, err := s.doc(ctx, q, id)
	if err != nil {
		return err
	}
	n, err := dem32(max(sp.count-1, 0))
	if err != nil {
		return err
	}
	sp.dist.giam(chuoiJS(rating))
	var a *string
	if n != 0 {
		v := toFixed2((sp.avg*float64(sp.count) - soJS(rating)) / float64(n))
		a = &v
	}
	return q.GhiTongHopSanPham(ctx, catalogdb.GhiTongHopSanPhamParams{
		Avg: a, ReviewCount: n, StarDistribution: sp.dist.json(), Luc: s.luc(), ID: ma,
	})
}

// applyEdit: old === new ⇒ thôi (trước cả findUniqueOrThrow); count <= 0 ⇒
// thôi; avg = (prevAvg·count − old + new)/count; dist[old]−−, dist[new]++.
func (s *tongHop) applyEdit(ctx context.Context, q *catalogdb.Queries, id, cu, moi jsbody.Value) error {
	if bangNhauJS(cu, moi) {
		return nil
	}
	ma, sp, err := s.doc(ctx, q, id)
	if err != nil {
		return err
	}
	if sp.count <= 0 {
		return nil
	}
	c := float64(sp.count)
	avg := congJS(sp.avg*c-soJS(cu), moi) / c
	sp.dist.giam(chuoiJS(cu))
	sp.dist.tang(chuoiJS(moi))
	return q.GhiTongHopSuaSanPham(ctx, catalogdb.GhiTongHopSuaSanPhamParams{
		Avg: toFixed2(avg), StarDistribution: sp.dist.json(), Luc: s.luc(), ID: ma,
	})
}

// applyStatusChange: chỉ đổi khi review vào/ra tập tính điểm (PUBLISHED,
// FLAGGED).
func (s *tongHop) applyStatusChange(ctx context.Context, q *catalogdb.Queries, id, rating, truoc, sau jsbody.Value) error {
	co, se := tinhVaoDiem(truoc), tinhVaoDiem(sau)
	switch {
	case co == se:
		return nil
	case se:
		_, _, err := s.applyCreate(ctx, q, id, rating)
		return err
	default:
		return s.applyRemove(ctx, q, id, rating)
	}
}

// tinhVaoDiem: status === 'PUBLISHED' || status === 'FLAGGED' (so nghiêm).
func tinhVaoDiem(v jsbody.Value) bool {
	if v.Kieu() != jsbody.KieuChuoi {
		return false
	}
	s := v.ChuoiWTF8()
	return s == "PUBLISHED" || s == "FLAGGED"
}

// ---------------------------------------------------------------------------
// star_distribution: object JS của distFrom rồi các phép += / Math.max.

// phanBo giữ khoá theo thứ tự chèn (jsonb tự sắp lại khi ghi) và giá trị là
// số hay chuỗi (chuỗi chỉ sinh từ `hàm + 1` khi khoá trùng Object.prototype).
type phanBo struct {
	keys []string
	vals map[string]jsbody.Value
}

// phanBoTu = distFrom(json): không phải object/mảng (hay falsy) ⇒ toàn 0;
// mỗi khoá "1".."5" = Number(d[k] ?? 0) — mảng thì d['1'] là phần tử 1.
// Khoá khác bị bỏ.
func phanBoTu(raw []byte) *phanBo {
	d := &phanBo{vals: map[string]jsbody.Value{}}
	v, err := jsbody.Parse(raw)
	if err != nil { // jsonb luôn là JSON hợp lệ
		v = jsbody.Value{}
	}
	for i, k := range []string{"1", "2", "3", "4", "5"} {
		var x jsbody.Value
		switch v.Kieu() {
		case jsbody.KieuObject:
			x, _ = v.Lay(k)
		case jsbody.KieuMang:
			if m := v.Mang(); i+1 < len(m) {
				x = m[i+1]
			}
		}
		f := 0.0 // d[k] ?? 0
		if kx := x.Kieu(); kx != jsbody.KieuUndefined && kx != jsbody.KieuNull {
			f = soJS(x)
		}
		d.dat(k, jsbody.So(f))
	}
	return d
}

// hamObjectPrototype: thuộc tính kiểu hàm của Object.prototype (Node 22) ⇒
// String(hàm). "__proto__" là accessor, xử lý riêng.
var hamObjectPrototype = map[string]string{
	"constructor":          "function Object() { [native code] }",
	"__defineGetter__":     "function __defineGetter__() { [native code] }",
	"__defineSetter__":     "function __defineSetter__() { [native code] }",
	"hasOwnProperty":       "function hasOwnProperty() { [native code] }",
	"__lookupGetter__":     "function __lookupGetter__() { [native code] }",
	"__lookupSetter__":     "function __lookupSetter__() { [native code] }",
	"isPrototypeOf":        "function isPrototypeOf() { [native code] }",
	"propertyIsEnumerable": "function propertyIsEnumerable() { [native code] }",
	"toString":             "function toString() { [native code] }",
	"valueOf":              "function valueOf() { [native code] }",
	"toLocaleString":       "function toLocaleString() { [native code] }",
}

func (d *phanBo) dat(k string, v jsbody.Value) {
	if _, co := d.vals[k]; !co {
		d.keys = append(d.keys, k)
	}
	d.vals[k] = v
}

// tang: dist[k] += 1.
func (d *phanBo) tang(k string) {
	if k == "__proto__" { // Object.prototype + 1 ⇒ chuỗi; setter bỏ qua giá trị không phải object
		return
	}
	v, co := d.vals[k]
	switch {
	case co && v.Kieu() == jsbody.KieuChuoi:
		d.dat(k, jsbody.Chuoi(v.ChuoiWTF8()+"1"))
	case co:
		d.dat(k, jsbody.So(v.So()+1))
	case hamObjectPrototype[k] != "":
		d.dat(k, jsbody.Chuoi(hamObjectPrototype[k]+"1"))
	default: // undefined + 1
		d.dat(k, jsbody.So(math.NaN()))
	}
}

// giam: dist[k] = Math.max(dist[k] − 1, 0).
func (d *phanBo) giam(k string) {
	if k == "__proto__" {
		return
	}
	x := math.NaN() // undefined − 1, hàm − 1
	if v, co := d.vals[k]; co {
		x = soJS(v) - 1
	}
	if !math.IsNaN(x) {
		x = math.Max(x, 0)
	}
	d.dat(k, jsbody.So(x))
}

// json: JSON.stringify của object (Prisma ghi Json): NaN ⇒ null.
func (d *phanBo) json() []byte {
	b := []byte{'{'}
	for i, k := range d.keys {
		if i > 0 {
			b = append(b, ',')
		}
		b = jsjson.AppendChuoi(b, k)
		b = append(b, ':')
		b = append(b, d.vals[k].JSON()...)
	}
	return append(b, '}')
}

// ---------------------------------------------------------------------------
// Toán tử JS trên giá trị của JSON.parse.

// soJS = ToNumber(v) (toán tử -, /, Number()).
func soJS(v jsbody.Value) float64 {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return 0
	case jsbody.KieuBool:
		if v.Bool() {
			return 1
		}
		return 0
	case jsbody.KieuSo:
		return v.So()
	case jsbody.KieuChuoi:
		return jsquery.ToNumber(v.ChuoiWTF8())
	case jsbody.KieuMang, jsbody.KieuObject:
		return jsquery.ToNumber(chuoiJS(v)) // ToPrimitive ⇒ chuỗi
	}
	return math.NaN() // undefined
}

// chuoiJS = String(v).
func chuoiJS(v jsbody.Value) string {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return "null"
	case jsbody.KieuBool:
		return strconv.FormatBool(v.Bool())
	case jsbody.KieuSo:
		return soThanhChuoi(v.So())
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8()
	case jsbody.KieuMang: // Array.prototype.join(','): null/undefined ⇒ ''
		m := v.Mang()
		p := make([]string, len(m))
		for i, x := range m {
			if k := x.Kieu(); k != jsbody.KieuNull && k != jsbody.KieuUndefined {
				p[i] = chuoiJS(x)
			}
		}
		return strings.Join(p, ",")
	case jsbody.KieuObject:
		return "[object Object]"
	}
	return "undefined"
}

// soThanhChuoi = Number::toString.
func soThanhChuoi(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return string(jsjson.AppendSo(nil, f))
}

// congJS = ToNumber(a + v) với a là số: v là chuỗi, mảng hay object
// (ToPrimitive ra chuỗi) ⇒ nối chuỗi; còn lại cộng số.
func congJS(a float64, v jsbody.Value) float64 {
	switch v.Kieu() {
	case jsbody.KieuChuoi, jsbody.KieuMang, jsbody.KieuObject:
		return jsquery.ToNumber(soThanhChuoi(a) + chuoiJS(v))
	}
	return a + soJS(v)
}

// bangNhauJS = a === b. Mảng/object là hai object khác nhau của JSON.parse
// ⇒ luôn khác.
func bangNhauJS(a, b jsbody.Value) bool {
	if a.Kieu() != b.Kieu() {
		return false
	}
	switch a.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return true
	case jsbody.KieuBool:
		return a.Bool() == b.Bool()
	case jsbody.KieuSo:
		return a.So() == b.So()
	case jsbody.KieuChuoi:
		return a.ChuoiWTF8() == b.ChuoiWTF8()
	}
	return false
}

// toFixed2 = Number.prototype.toFixed(2): không hữu hạn hay |x| ≥ 1e21 ⇒
// Number::toString; còn lại n = số nguyên gần x·100 nhất trên giá trị nhị
// phân CHÍNH XÁC của x, hoà thì lấy n lớn hơn (trên |x|, dấu ghép sau).
// strconv 'f' làm tròn hoà về chẵn nên không dùng được (4.125 ⇒ "4.12").
func toFixed2(x float64) string {
	if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= 1e21 {
		return soThanhChuoi(x)
	}
	dau := ""
	if x < 0 {
		dau, x = "-", -x
	}
	r := new(big.Rat).SetFloat64(x)
	r.Mul(r, big.NewRat(100, 1))
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom()) // floor (r > 0)
	s := n.String()
	if len(s) < 3 {
		s = strings.Repeat("0", 3-len(s)) + s
	}
	return dau + s[:len(s)-2] + "." + s[len(s)-2:]
}

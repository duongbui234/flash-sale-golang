package pagination

// store_dynamic.go là file DUY NHẤT của package được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6). Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và
// hàm không export trả chữ SQL (văn phạm xuất xứ của luật L6-sql, spec §12.2);
// giá trị (id cursor) luôn là tham số bind. File không nhắc tên bảng nào: bảng
// là hằng "schema.bảng" trong store_dynamic.go của bên gọi, nơi luật
// so-huu-dong nhận ra nó.

import (
	"strings"

	sq "github.com/Masterminds/squirrel"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// CotSapXep là một cột của ORDER BY.
type CotSapXep struct {
	Cot  string // tên cột (chữ SQL đi qua pg.IdentQuote)
	Giam bool   // DESC
}

// KeysetPrisma trả mệnh đề keyset ĐÚNG DẠNG Prisma 7.8 phát cho `cursor: {id},
// skip: 1` với thứ tự thuTu (KS1c mảng reviews §2, bản sửa C4/C5; spec §12.3):
//
//	((c1 = M(c1) AND … AND id <= M(id)) OR (c1 = M(c1) AND c2 < M(c2)) OR … OR (c1 < M(c1)))
//
// — nhánh k giữ bằng k cột đầu rồi so cột thứ k+1; cột cuối dùng <= (>= khi
// ASC), cột khác < khi DESC, > khi ASC. Mỗi mốc M(c) là một subselect
// `(SELECT "schema"."bảng"."c" FROM "schema"."bảng" WHERE ("schema"."bảng"."id")
// = (?::text::uuid))`, nên cursorID được bind một lần cho mỗi mốc (3 lần với 2
// cột, 6 lần với 3 cột — như Prisma). Tên cột viết đủ bảng như Prisma, nên câu
// ngoài phải đọc đúng bảng đó, KHÔNG đặt alias.
//
// Port nguyên các ca biên của Prisma:
//   - subselect KHÔNG mang điều kiện WHERE ngoài (KS-R8): dòng cursor thuộc
//     product khác, bị ẩn, bị xoá mềm hay không thoả filter vẫn làm mốc, và
//     OFFSET 1 nuốt một dòng hợp lệ;
//   - mốc đọc giá trị HIỆN TẠI của dòng cursor (giá trị sort đổi giữa hai lượt
//     gọi làm trang sau lặp hoặc sót dòng);
//   - id không có trong bảng ⇒ mốc NULL ⇒ không dòng nào;
//   - `?::text::uuid`: Postgres tự parse id (nhận chữ HOA, `{uuid}`, 32 hex
//     liền), từ chối chuỗi hỏng bằng 22P02 như Prisma ⇒ 500; không uuid.Parse.
//
// Bên gọi thêm ORDER BY đúng thuTu và `Suffix("LIMIT ? OFFSET ?", n+1, 1)` —
// LIMIT/OFFSET là bind, không dùng .Limit()/.Offset() của squirrel (in literal,
// spec §12.2). Chỉ hỗ trợ cột NOT NULL (Prisma phát dạng khác cho cột nullable,
// lát 1c.2).
//
// bang có dạng "schema.bảng"; thuTu phải kết thúc bằng cột "id". Sai ⇒ panic:
// cả hai là hằng của bên gọi, lỗi lập trình.
func KeysetPrisma(bang string, thuTu []CotSapXep, cursorID string) sq.Sqlizer {
	kiemDauVao(bang, thuTu)
	cuoi := len(thuTu) - 1
	hoac := make(sq.Or, 0, len(thuTu))
	for k := cuoi; k >= 0; k-- {
		va := make(sq.And, 0, k+1)
		for i := 0; i < k; i++ {
			va = append(va, soVoiMoc(bang, thuTu[i], soBang, cursorID))
		}
		phep := soQua
		if k == cuoi {
			phep = soQuaHoacBang
		}
		va = append(va, soVoiMoc(bang, thuTu[k], phep, cursorID))
		hoac = append(hoac, va)
	}
	return hoac
}

// phepSo là phép so một cột với mốc của nó.
type phepSo int

const (
	soBang        phepSo = iota // =
	soQua                       // < khi DESC, > khi ASC
	soQuaHoacBang               // <= khi DESC, >= khi ASC — chỉ cột cuối
)

// toanTu trả toán tử (hằng) của phép so p trên cột c.
func toanTu(c CotSapXep, p phepSo) string {
	switch {
	case p == soBang:
		return " = "
	case p == soQua && c.Giam:
		return " < "
	case p == soQua:
		return " > "
	case c.Giam:
		return " <= "
	default:
		return " >= "
	}
}

// soVoiMoc dựng `<cột> <op> (SELECT <cột> FROM <bảng> WHERE (<bảng>.id) =
// (?::text::uuid))`, bind cursorID.
func soVoiMoc(bang string, c CotSapXep, p phepSo, cursorID string) sq.Sqlizer {
	cot := cotDu(bang, c.Cot)
	return sq.Expr(cot+toanTu(c, p)+"(SELECT "+cot+" FROM "+bangDu(bang)+" WHERE ("+cotDu(bang, "id")+
		") = (?::text::uuid))", cursorID)
}

// bangDu quote "schema.bảng" thành "schema"."bảng".
func bangDu(bang string) string {
	return pg.IdentQuote(strings.Split(bang, ".")...)
}

// cotDu trả tên cột đủ bảng như Prisma viết: "schema"."bảng"."cột".
func cotDu(bang, cot string) string {
	return pg.IdentQuote(append(strings.Split(bang, "."), cot)...)
}

func kiemDauVao(bang string, thuTu []CotSapXep) {
	if phan := strings.Split(bang, "."); len(phan) != 2 || phan[0] == "" || phan[1] == "" {
		panic(`pagination.KeysetPrisma: bang phải có dạng "schema.bảng"`)
	}
	if len(thuTu) == 0 || thuTu[len(thuTu)-1].Cot != "id" {
		panic(`pagination.KeysetPrisma: thuTu phải kết thúc bằng cột "id" (thứ tự toàn phần, S31)`)
	}
}

package voucher

// Bộ tính giảm giá: port DiscountCalculator (voucher/discount-calculator.ts,
// Nest 3ed244e). Thuần, không DB. Corpus testdata/giamgia.jsonl khoá từng chuỗi
// số với class thật của Nest.

import (
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	loaiPhanTram = "PERCENTAGE" // marketing."DiscountType"
	chuSoNghia   = 20           // Prisma.Decimal.precision
)

// DonTinh là một đơn (một shop) trước khi giảm.
type DonTinh struct {
	ShopID            uuid.UUID
	TienHang, PhiShip decimal.Decimal
}

// GiamDon là phần giảm và phí ship còn lại của một đơn.
type GiamDon struct {
	ShopID        uuid.UUID
	Giam, PhiShip decimal.Decimal
}

// GiamShop là tiền giảm của mã shop.
type GiamShop struct {
	ShopID uuid.UUID
	Tien   decimal.Decimal
}

// KetQuaGiam là ApplyOutput của Nest. CanhBao và Chan không bao giờ nil.
type KetQuaGiam struct {
	Don                []GiamDon
	NenTang, VanChuyen decimal.Decimal
	Shop               []GiamShop // theo thứ tự mã shop được áp
	TongGiam, PhaiTra  decimal.Decimal
	CanhBao, Chan      []string
}

// maApDung là CouponSnapshot.
type maApDung struct {
	ID               uuid.UUID
	Code, Kind, Type string
	GiaTri           decimal.Decimal
	ShopID           *uuid.UUID
	ToiThieu, ToiDa  decimal.NullDecimal
}

// apDung tính theo thứ tự mã shop, mã nền tảng, mã ship. Mã chưa đủ mức tối
// thiểu thêm một chuỗi vào Chan và không giảm gì.
func apDung(don []DonTinh, nenTang *maApDung, shop []maApDung, ship *maApDung) KetQuaGiam {
	kq := KetQuaGiam{Don: make([]GiamDon, len(don)), CanhBao: []string{}, Chan: []string{}}
	for i, d := range don {
		kq.Don[i] = GiamDon{ShopID: d.ShopID, PhiShip: d.PhiShip}
	}

	tongShop := decimal.Zero
	for _, m := range shop {
		i := 0
		for i < len(don) && don[i].ShopID != *m.ShopID {
			i++
		}
		if i == len(don) {
			kq.CanhBao = append(kq.CanhBao, fmt.Sprintf("Shop voucher %s skipped — shop %s not in cart", m.Code, m.ShopID))
			continue
		}
		if don[i].TienHang.LessThan(m.ToiThieu.Decimal) {
			kq.Chan = append(kq.Chan, fmt.Sprintf("Voucher %s cần đơn shop ≥ %s", m.Code, m.ToiThieu.Decimal))
			continue
		}
		tien := tienGiam(m, don[i].TienHang)
		kq.Don[i].Giam = kq.Don[i].Giam.Add(tien)
		kq.Shop = append(kq.Shop, GiamShop{ShopID: *m.ShopID, Tien: tien})
		tongShop = tongShop.Add(tien)
	}

	if nenTang != nil {
		con, tong := make([]decimal.Decimal, len(don)), decimal.Zero
		for i, d := range don {
			con[i] = d.TienHang.Sub(kq.Don[i].Giam)
			tong = tong.Add(con[i])
		}
		if tong.LessThan(nenTang.ToiThieu.Decimal) {
			kq.Chan = append(kq.Chan, fmt.Sprintf("Voucher %s cần đơn ≥ %s", nenTang.Code, nenTang.ToiThieu.Decimal))
		} else {
			kq.NenTang = tienGiam(*nenTang, tong)
			for i, p := range phanBo(kq.NenTang, con) {
				kq.Don[i].Giam = kq.Don[i].Giam.Add(p)
			}
		}
	}

	if ship != nil {
		phi, tongHang, tongPhi := make([]decimal.Decimal, len(don)), decimal.Zero, decimal.Zero
		for i, d := range don {
			phi[i] = d.PhiShip
			tongHang, tongPhi = tongHang.Add(d.TienHang), tongPhi.Add(d.PhiShip)
		}
		if tongHang.LessThan(ship.ToiThieu.Decimal) {
			kq.Chan = append(kq.Chan, fmt.Sprintf("Voucher ship %s cần đơn hàng ≥ %s", ship.Code, ship.ToiThieu.Decimal))
		} else {
			// Nest bỏ qua type ở đây: mã ship kiểu phần trăm thành số tiền (NB-128).
			kq.VanChuyen = decimal.Min(ship.GiaTri, tongPhi)
			for i, p := range phanBo(kq.VanChuyen, phi) {
				kq.Don[i].PhiShip = kq.Don[i].PhiShip.Sub(p)
			}
		}
	}

	kq.TongGiam = kq.NenTang.Add(tongShop).Add(kq.VanChuyen)
	for i, d := range don {
		kq.PhaiTra = kq.PhaiTra.Add(d.TienHang).Sub(kq.Don[i].Giam).Add(kq.Don[i].PhiShip)
	}
	return kq
}

// tienGiam port computeDiscountAmount: phần trăm cắt xuống đồng rồi mới so mức
// tối đa (QĐ4b-10); số tiền cố định không vượt tiền hàng.
func tienGiam(m maApDung, tien decimal.Decimal) decimal.Decimal {
	if m.Type != loaiPhanTram {
		return decimal.Min(m.GiaTri, tien)
	}
	g := chia20(nhan20(tien, m.GiaTri), decimal.NewFromInt(100)).Truncate(0)
	if m.ToiDa.Valid && g.GreaterThan(m.ToiDa.Decimal) {
		return m.ToiDa.Decimal
	}
	return g
}

// phanBo chia tong theo trọng số bằng phương pháp phần dư lớn nhất (Hamilton):
// phần nguyên trước, rồi phát từng đồng theo phần lẻ giảm dần, bằng nhau thì
// giữ thứ tự. Phần dư lẻ (0.5) vẫn phát một đồng, như vòng lặp của Nest.
func phanBo(tong decimal.Decimal, trongSo []decimal.Decimal) []decimal.Decimal {
	ra := make([]decimal.Decimal, len(trongSo))
	tongTS := decimal.Zero
	for _, w := range trongSo {
		tongTS = tongTS.Add(w)
	}
	if tongTS.IsZero() {
		return ra
	}
	le, viTri, du := make([]decimal.Decimal, len(trongSo)), make([]int, len(trongSo)), tong
	for i, w := range trongSo {
		dung := chia20(nhan20(tong, w), tongTS)
		ra[i] = dung.Floor()
		le[i], viTri[i], du = dung.Sub(ra[i]), i, du.Sub(ra[i])
	}
	sort.SliceStable(viTri, func(a, b int) bool { return le[viTri[a]].GreaterThan(le[viTri[b]]) })
	mot := decimal.NewFromInt(1)
	for k := 0; decimal.NewFromInt(int64(k)).LessThan(du); k++ {
		i := viTri[k%len(viTri)]
		ra[i] = ra[i].Add(mot)
	}
	return ra
}

// nhan20 và chia20 làm tròn kết quả còn 20 chữ số có nghĩa, nửa lên, như
// decimal.js của Prisma (precision 20, ROUND_HALF_UP).
func nhan20(a, b decimal.Decimal) decimal.Decimal { return tron20(a.Mul(b)) }

// chia20 cắt thương ở hơn 20 chữ số có nghĩa rồi mới làm tròn một lần: nửa lên
// chỉ nhìn chữ số bị bỏ đầu tiên nên phần đã cắt không đổi kết quả. b khác 0.
func chia20(a, b decimal.Decimal) decimal.Decimal {
	q, _ := a.QuoRem(b, max(0, chuSoNghia+2-bacCao(a)+bacCao(b)))
	return tron20(q)
}

func tron20(d decimal.Decimal) decimal.Decimal {
	if d.IsZero() || d.NumDigits() <= chuSoNghia {
		return d
	}
	return d.Round(chuSoNghia - bacCao(d))
}

// bacCao: số chữ số trước dấu phẩy của d (âm hay 0 khi d < 0.1).
func bacCao(d decimal.Decimal) int32 { return int32(d.NumDigits()) + d.Exponent() }

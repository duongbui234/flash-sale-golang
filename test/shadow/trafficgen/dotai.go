package main

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// Đo tải trước khi shadow route listing (spec SP1 §12.B, spec gốc §7.1 điều
// kiện 2): trafficgen in phân vị độ trễ của các response 2xx để so p95 của
// NestJS ở ba bước (nền, shadow, bậc thang 2/5/10 rps chỉ request nặng). Ở
// mode shadow, client chỉ thấy độ trễ của NestJS (proxy trả response của
// Nest rồi mới mirror sang Go), nên số này là của NestJS cộng chặng proxy.

// demTre gom độ trễ của các response 2xx trong một lượt Run. Độ trễ một
// request tính từ lúc gửi tới lúc đọc hết thân response (banMotRequest).
type demTre []time.Duration

// them ghi độ trễ của kq nếu status là 2xx; response khác không được đo: 401
// hay 400 trả ngay trước khi chạm DB, sẽ kéo phân vị xuống.
func (d *demTre) them(kq ketQua) {
	if kq.status >= 200 && kq.status <= 299 {
		*d = append(*d, kq.tre)
	}
}

// phanVi trả phân vị q (0 < q ≤ 1) theo hạng gần nhất: phần tử thứ
// ceil(q·n) (đếm từ 1) của dãy đã sắp tăng dần. Dãy rỗng cho 0.
func (d demTre) phanVi(q float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	sap := slices.Clone(d)
	slices.Sort(sap)
	hang := int(math.Ceil(q * float64(len(sap))))
	return sap[min(max(hang, 1), len(sap))-1]
}

// dong trả dòng tổng kết độ trễ (ms, một chữ số lẻ); "" nếu không có
// response 2xx nào.
func (d demTre) dong() string {
	if len(d) == 0 {
		return ""
	}
	ms := func(q float64) float64 { return float64(d.phanVi(q)) / float64(time.Millisecond) }
	return fmt.Sprintf("trafficgen: độ trễ 2xx p50 %.1f ms, p95 %.1f ms, p99 %.1f ms (%d response)",
		ms(0.5), ms(0.95), ms(0.99), len(d))
}

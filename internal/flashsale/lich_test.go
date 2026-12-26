package flashsale

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
)

func TestViecCua(t *testing.T) {
	mo := time.Date(2026, 11, 14, 3, 0, 0, 123e6, time.UTC)
	ket := mo.Add(10*time.Minute + 500*time.Millisecond)
	const ms = time.Millisecond
	khong := time.Time{}
	for _, tc := range []struct {
		status string
		now    time.Time
		viec   viec
		luot   int64
		tiep   time.Time
	}{
		{ttHen, mo.Add(-5*time.Minute - ms), khongGi, 0, mo.Add(-5 * time.Minute)},
		{ttHen, mo.Add(-5 * time.Minute), vNapSan, 0, khong},
		{ttHen, mo.Add(-5*time.Minute + ms), vNapSan, 0, khong},
		{ttHen, mo.Add(ms), vNapSan, 0, khong}, // Go bật muộn: nạp rồi mở liền
		{ttHen, ket.Add(-ms), vNapSan, 0, khong},
		{ttHen, ket, vKetThuc, 0, khong},
		{ttNap, mo.Add(-ms), khongGi, 0, mo},
		{ttNap, mo, vMoBan, 0, khong},
		{ttNap, mo.Add(ms), vMoBan, 0, khong},
		{ttNap, ket.Add(-ms), vMoBan, 0, khong},
		{ttNap, ket, vKetThuc, 0, khong},
		{ttBan, mo.Add(-ms), khongGi, 0, mo}, // đồng hồ hai máy lệch
		{ttBan, mo, vPhatVe, 0, mo.Add(3 * time.Second)},
		{ttBan, mo.Add(3*time.Second - ms), vPhatVe, 0, mo.Add(3 * time.Second)},
		{ttBan, mo.Add(3 * time.Second), vPhatVe, 1, mo.Add(6 * time.Second)},
		{ttBan, mo.Add(3*time.Second + ms), vPhatVe, 1, mo.Add(6 * time.Second)},
		{ttBan, ket.Add(-ms), vPhatVe, 200, ket}, // mốc kế không vượt giờ kết thúc
		{ttBan, ket, vKetThuc, 0, khong},
		{ttBan, ket.Add(24 * time.Hour), vKetThuc, 0, khong},
		{ttHet, ket, vDon, 0, khong},
		{ttHet, ket.Add(3*time.Hour - ms), vDon, 0, khong},
		{ttHet, ket.Add(3 * time.Hour), khongGi, 0, khong},
		{"DRAFT", ket, khongGi, 0, khong},
		{"CANCELLED", ket, khongGi, 0, khong},
	} {
		c := flashsaledb.ChienDichTheoDoiRow{ID: uuid.New(), Status: tc.status, StartTime: mo, EndTime: ket, QueueIntervalMs: 3000}
		if v, luot, tiep := viecCua(c, tc.now); v != tc.viec || luot != tc.luot || !tiep.Equal(tc.tiep) {
			t.Errorf("%s lúc mở%+v: việc %d, lượt %d, kế %v; muốn %d, %d, %v", tc.status, tc.now.Sub(mo), v, luot, tiep, tc.viec, tc.luot, tc.tiep)
		}
	}
}

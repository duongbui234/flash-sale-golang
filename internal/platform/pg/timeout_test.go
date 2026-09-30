package pg

import (
	"testing"
	"time"
)

// Con số là quyết định S30 của spec SP1 (§12.2): đổi nó là đổi hành vi HTTP so
// với Nest (ID-015), phải sửa spec trước.
func TestTimeoutTruyVanDong_TheoS30(t *testing.T) {
	if TimeoutTruyVanDong != 8*time.Second {
		t.Errorf("TimeoutTruyVanDong = %v, spec SP1 §12.2 (S30) chốt 8s", TimeoutTruyVanDong)
	}
}

// Con số lấy từ Nest (connectionTimeoutMillis: 10_000, prisma.service.ts:14-19):
// đổi nó là lệch thời điểm popular trả `[]` khi pool cạn.
func TestHanLayKetNoi_NhuNest(t *testing.T) {
	if HanLayKetNoi != 10*time.Second {
		t.Errorf("HanLayKetNoi = %v, Nest dùng connectionTimeoutMillis 10 000", HanLayKetNoi)
	}
}

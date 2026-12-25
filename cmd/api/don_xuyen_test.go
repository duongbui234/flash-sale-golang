// cmd/api/don_xuyen_test.go
//
// Go và Nest cùng ghi MỘT database ở bốn thao tác đơn của SP4b lát 4 (spec SP4b
// §8): lúc cắt dở, mỗi bước của một đơn có thể rơi vào backend khác nhau.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
)

const muaXuyen = "5b2c0000-0000-7000-8000-000000049941" // phiên mặc định của role USER

// donXuyen tạo một đơn ở trạng thái tt của USER trên shop c0001 (chủ: SELLER).
func donXuyen(t *testing.T, pool *pgxpool.Pool, tt string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := pool.Exec(context.Background(), `INSERT INTO trading.orders (id, order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, created_at, updated_at)
		VALUES ($1::text::uuid, 'XUYEN-' || $1::text, $2::text::uuid, '01900000-0000-7000-8000-0000000c0001', 'Shop', 1000, 1000, '{}', $3::text::trading."OrderStatus", now(), now())`, id, muaXuyen, tt); err != nil {
		t.Fatal(err)
	}
	return id
}

func thaoTacXuyen(role, method, id, duoi, khoa, than string) golden.MucOffline {
	ct := "application/json"
	m := golden.MucOffline{Module: "tien", Method: method, Path: "/api/v1/orders/" + id + "/" + duoi, Auth: &role, Csrf: "co", MsDongHo: msXuyen, IdemKey: &khoa}
	if than != "" {
		m.ContentType, m.Body = &ct, &than
	}
	return m
}

// Một đơn đi trọn vòng, mỗi bước một backend.
func TestDon_LuongTron_GoVaNest(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
		a, b, id, khoa := hai[0], hai[1], donXuyen(t, pool, "PAID"), fmt.Sprint("lt-", i) // khoá không gắn với đơn (NB-145)
		guiGio(t, a, "xác nhận", thaoTacXuyen("SELLER", "PATCH", id, "confirm", khoa, ""), 200)
		guiGio(t, b, "giao", thaoTacXuyen("SELLER", "PATCH", id, "ship", khoa, `{"trackingNumber":"T","provider":"GHN"}`), 200)
		guiGio(t, a, "nhận", thaoTacXuyen("USER", "POST", id, "confirm-delivered", khoa, ""), 201)
		co := docXuyen(t, pool, `SELECT concat_ws(' ', o.status, o.version, o.delivered_at IS NOT NULL, (SELECT string_agg(to_status::text, '>' ORDER BY id) FROM trading.order_status_histories WHERE order_id = o.id),
			(SELECT string_agg(event_type, '>' ORDER BY id) FROM platform.outbox_events WHERE aggregate_id = o.id::text)) FROM trading.orders o WHERE id = $1::text::uuid`, id)
		if co != "DELIVERED 3 t PROCESSING>SHIPPED>DELIVERED order.processing>order.shipped>order.delivered" {
			t.Errorf("chiều %d: %s", i, co)
		}
	}
}

// Gửi ở một backend, gửi lại cùng khoá ở backend kia: cùng thân, đơn chuyển một
// lần. Bấm cùng lúc ở hai backend cũng vậy.
func TestDon_GuiLaiQuaBackendKia(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	buoc := []struct{ role, method, tu, duoi, than string }{
		{"USER", "POST", "PAID", "cancel", `{"reason":"đổi <ý>"}`}, {"SELLER", "PATCH", "PAID", "confirm", ""},
		{"SELLER", "PATCH", "PROCESSING", "ship", `{"trackingNumber":"T","provider":"GHN"}`}, {"USER", "POST", "SHIPPED", "confirm-delivered", ""}}
	for _, x := range buoc {
		st := map[string]int{"POST": 201, "PATCH": 200}[x.method]
		for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
			id := donXuyen(t, pool, x.tu)
			khoa := fmt.Sprintf("gl-%s-%d", x.duoi, i)
			dau := guiGio(t, hai[0], x.duoi, thaoTacXuyen(x.role, x.method, id, x.duoi, khoa, x.than), st)
			sau := guiGio(t, hai[1], x.duoi+" gửi lại", thaoTacXuyen(x.role, x.method, id, x.duoi, khoa, x.than), st)
			var a, b any // bản phát lại đọc từ jsonb nên thứ tự khoá khác, ở Nest cũng vậy
			if json.Unmarshal(dau.Than, &a) != nil || json.Unmarshal(sau.Than, &b) != nil || !reflect.DeepEqual(a, b) {
				t.Errorf("%s chiều %d: thân khác nhau\n %s\n %s", x.duoi, i, dau.Than, sau.Than)
			}
		}
		for i := range 5 {
			id, khoa := donXuyen(t, pool, x.tu), fmt.Sprintf("cl-%s-%d", x.duoi, i)
			var wg sync.WaitGroup
			for _, ben := range []replaydiff.Ben{g, n} {
				wg.Go(func() {
					ph, err := ben.Gui(context.Background(), thaoTacXuyen(x.role, x.method, id, x.duoi, khoa, x.than))
					if err != nil || ph.Status != st && ph.Status != 409 {
						t.Errorf("%s cùng lúc: %v, %d %s", x.duoi, err, ph.Status, ph.Than)
					}
				})
			}
			wg.Wait()
			if co := docXuyen(t, pool, `SELECT count(*)::text FROM trading.order_status_histories WHERE order_id = $1::text::uuid`, id); co != "1" {
				t.Errorf("%s cùng lúc: %s dòng lịch sử", x.duoi, co)
			}
		}
	}
}

// Người mua huỷ ở một backend đúng lúc IPN "đã trả tiền" tới backend kia: tiền đã
// thu luôn còn dấu. Đơn PAID; hoặc CANCELLED kèm yêu cầu hoàn PENDING (huỷ sau khi
// trả) hay needsRefund (trả sau khi huỷ).
func TestDon_HuyDuaVoiIPN(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	const vong = 20
	mua := nguoiMua(t, g, pool, "dd", vong)
	dem := map[string]int{}
	for i, sub := range mua {
		nhom := truong(t, guiGio(t, g, "đặt", datHangXuyen(sub, "dua"), 201), "groupId")
		pay := truong(t, guiGio(t, g, "tạo payment", yeuCauTien(sub, "POST", "/payments", "dua-tra-tien", map[string]string{"groupId": nhom, "provider": "VNPAY", "returnUrl": "http://localhost:3000/tra"}), 201), "paymentId")
		don := docXuyen(t, pool, `SELECT id::text FROM trading.orders WHERE group_id = $1::text::uuid`, nhom)
		q := fmt.Sprintf("vnp_Amount=28000100&vnp_ResponseCode=00&vnp_TransactionNo=DUA%d&vnp_TransactionStatus=00&vnp_TxnRef=%s", i, pay)
		h := hmac.New(sha512.New, []byte("bi-mat-thu-vnpay-4b3"))
		h.Write([]byte(q))
		ipn := golden.MucOffline{Module: "tien", Method: "GET", Path: "/api/v1/webhooks/vnpay/ipn?" + q + "&vnp_SecureHash=" + hex.EncodeToString(h.Sum(nil)), MsDongHo: msXuyen}
		huy := yeuCauTien(sub, "POST", "/orders/"+don+"/cancel", "huy", map[string]string{"reason": "đổi ý"})
		a, b := replaydiff.Ben(g), replaydiff.Ben(n)
		if i%2 == 1 {
			a, b = b, a
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			ph, err := a.Gui(context.Background(), huy)
			if err != nil || ph.Status != 201 && ph.Status != 409 {
				t.Errorf("huỷ: %v, %d %s", err, ph.Status, ph.Than)
			}
		})
		wg.Go(func() {
			for range 5 { // cổng gửi lại tới khi nhận được mã khác 99
				ph, err := b.Gui(context.Background(), ipn)
				if err != nil {
					t.Error(err)
					return
				}
				if ph.Status == 200 && !strings.Contains(string(ph.Than), `"RspCode":"99"`) {
					return
				}
			}
			t.Error("IPN 5 lượt vẫn chưa xong")
		})
		wg.Wait()
		kq := docXuyen(t, pool, `SELECT concat_ws(' ', o.status, p.status, 'hoan=' || (SELECT count(*) FROM trading.refund_requests WHERE order_id = o.id AND status = 'PENDING'),
			'needsRefund=' || coalesce(p.metadata->>'needsRefund', 'false')) FROM trading.orders o JOIN trading.payments p USING (group_id) WHERE o.id = $1::text::uuid`, don)
		dem[kq]++
		switch kq {
		case "PAID COMPLETED hoan=0 needsRefund=false", "CANCELLED COMPLETED hoan=1 needsRefund=false", "CANCELLED COMPLETED hoan=0 needsRefund=true":
		default:
			t.Errorf("vòng %d: %s", i, kq)
		}
	}
	t.Logf("kết cục: %v", dem)
	if len(dem) < 2 { // luôn một kết cục thì hai bên không thật sự đua
		t.Errorf("%d vòng chỉ ra một kết cục: %v", vong, dem)
	}
}

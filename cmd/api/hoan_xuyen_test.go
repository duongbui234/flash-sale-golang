// cmd/api/hoan_xuyen_test.go
//
// Go và Nest cùng ghi MỘT database ở sáu route hoàn tiền của SP4b lát 5 (spec SP4b
// §8): dù hai backend cùng nhận lệnh, cổng chỉ bị gọi một lần cho mỗi khoản.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
)

// congDem là API hoàn VNPay giả, ghi lại thân mọi lượt gọi theo payment.
type congDem struct {
	mu  sync.Mutex
	goi map[string][]map[string]string
	ma  string // vnp_ResponseCode
}

func moCongDem(t *testing.T) *congDem {
	t.Helper()
	c := &congDem{goi: map[string][]map[string]string{}, ma: "00"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var y map[string]string
		_ = json.Unmarshal(b, &y)
		c.mu.Lock()
		c.goi[y["vnp_TxnRef"]] = append(c.goi[y["vnp_TxnRef"]], y)
		ma := c.ma
		c.mu.Unlock()
		time.Sleep(30 * time.Millisecond) // đủ để lượt kia chen vào giữa giành quyền và chốt
		_, _ = fmt.Fprintf(w, `{"vnp_ResponseCode":%q,"vnp_TransactionNo":"HOAN-%s"}`, ma, y["vnp_RequestId"])
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PROBE_HOAN_ENDPOINT", srv.URL)
	return c
}

func (c *congDem) cua(pay string) []map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.goi[pay])
}

type nhomXuyen struct {
	pay string
	don []string
	yc  string // yêu cầu hoàn PENDING trên đơn cuối
}

// nhomHoanXuyen tạo payment VNPAY COMPLETED của USER, mỗi trạng thái một đơn 1000 đồng.
func nhomHoanXuyen(t *testing.T, pool *pgxpool.Pool, tt ...string) (n nhomXuyen) {
	t.Helper()
	nhom := uuid.NewString()
	n = nhomXuyen{pay: uuid.NewString(), yc: uuid.NewString()}
	chay := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range tt {
		id := donXuyen(t, pool, s)
		chay(`UPDATE trading.orders SET group_id = $2::text::uuid, delivered_at = CASE WHEN status = 'DELIVERED' THEN '2026-11-13'::timestamp END WHERE id = $1::text::uuid`, id, nhom)
		n.don = append(n.don, id)
	}
	chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, provider, provider_txn_id, status, expired_at, created_at, updated_at)
		VALUES ($1::text::uuid, $2::text::uuid, $3::text::uuid, $4::int, 'VNPAY', $1::text, 'COMPLETED', now(), '2026-11-14 03:00:00', now())`, n.pay, nhom, muaXuyen, 1000*len(tt))
	chay(`INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, payment_id) VALUES ($1::text::uuid, $2::text::uuid, $3::text::uuid, 'OTHER', 'lý do', $4::text::uuid)`,
		n.yc, n.don[len(n.don)-1], muaXuyen, n.pay)
	return n
}

func lenhAdmin(method, path, khoa, than string) golden.MucOffline {
	role, ct := "ADMIN", "application/json"
	m := golden.MucOffline{Module: "hoan", Method: method, Path: "/api/v1/admin/" + path, Auth: &role, Csrf: "co", MsDongHo: msXuyen, ContentType: &ct, Body: &than}
	if khoa != "" {
		m.IdemKey = &khoa
	}
	return m
}

func duyetXuyen(n nhomXuyen, khoa string) golden.MucOffline {
	return lenhAdmin("PATCH", "refund-requests/"+n.yc+"/approve", khoa, `{}`)
}

func hoanXuyen(n nhomXuyen) golden.MucOffline {
	return lenhAdmin("POST", "payments/"+n.pay+"/refund", "", `{"reason":"Khách trả hàng"}`)
}

// tienXuyen: số payment ghi đã hoàn khớp tổng các lượt SUCCESS, và khớp số cổng đã trả.
func (c *congDem) tienXuyen(t *testing.T, pool *pgxpool.Pool, ten string, n nhomXuyen) string {
	t.Helper()
	tong := 0
	for _, y := range c.cua(n.pay) {
		var x int
		_, _ = fmt.Sscan(y["vnp_Amount"], &x)
		tong += x / 100
	}
	co := docXuyen(t, pool, `SELECT concat_ws(' ', trim_scale(refunded_amount), (SELECT coalesce(trim_scale(sum(amount)), 0) FROM trading.payment_transactions WHERE payment_id = p.id AND type = 'REFUND' AND status = 'SUCCESS'),
		(SELECT count(*) FROM trading.payment_transactions WHERE payment_id = p.id AND type = 'REFUND' AND status = 'PENDING')) FROM trading.payments p WHERE id = $1::text::uuid`, n.pay)
	if muon := fmt.Sprintf("%d %d 0", tong, tong); co != muon {
		t.Errorf("%s: payment, tổng SUCCESS, số PENDING = %s; cổng đã trả %d", ten, co, tong)
	}
	return co
}

// Hai admin bấm cùng lúc ở hai backend.
func TestHoan_DuaGiuaGoVaNest(t *testing.T) {
	c := moCongDem(t)
	n, g, pool := moHaiBenChungDB(t, "hoan", "trading-ks4b5.sql")
	for vong := range 24 {
		var a, b golden.MucOffline
		var x nhomXuyen
		ten, toiDa := "", 1
		switch vong % 4 {
		case 0:
			ten, x = "hai lượt hoàn cả payment", nhomHoanXuyen(t, pool, "PAID")
			a, b = hoanXuyen(x), hoanXuyen(x)
		case 1:
			ten, x = "hai lượt duyệt khác khoá", nhomHoanXuyen(t, pool, "DELIVERED")
			a, b = duyetXuyen(x, "a-"+x.pay), duyetXuyen(x, "b-"+x.pay)
		case 2:
			ten, x = "hai lượt duyệt cùng khoá", nhomHoanXuyen(t, pool, "DELIVERED")
			a, b = duyetXuyen(x, "a-"+x.pay), duyetXuyen(x, "a-"+x.pay)
		case 3: // đơn huỷ được hoàn riêng rồi phần còn lại, hay cả payment một lần
			ten, x, toiDa = "hoàn cả payment và duyệt", nhomHoanXuyen(t, pool, "PAID", "CANCELLED"), 2
			a, b = hoanXuyen(x), duyetXuyen(x, "a-"+x.pay)
		}
		if vong%8 >= 4 {
			a, b = b, a
		}
		var wg sync.WaitGroup
		for ben, m := range map[replaydiff.Ben]golden.MucOffline{g: a, n: b} {
			wg.Go(func() {
				ph, err := ben.Gui(context.Background(), m)
				if err != nil || !slices.Contains([]int{200, 201, 400, 409}, ph.Status) {
					t.Errorf("%s: %v, %d %s", ten, err, ph.Status, ph.Than)
				}
			})
		}
		wg.Wait()
		if s := len(c.cua(x.pay)); s < 1 || s > toiDa {
			t.Errorf("vòng %d, %s: cổng bị gọi %d lần", vong, ten, s)
		}
		c.tienXuyen(t, pool, ten, x)
	}
}

// Một backend gọi cổng mà không rõ kết quả: backend kia chặn lượt mới, và chốt tay được.
func TestChot_GiaoDichCuaBenKia(t *testing.T) {
	c := moCongDem(t)
	c.ma = "94"
	n, g, pool := moHaiBenChungDB(t, "hoan", "trading-ks4b5.sql")
	for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
		for _, kq := range []string{"SUCCESS", "FAILED"} {
			x := nhomHoanXuyen(t, pool, "PAID", "DELIVERED")
			guiGio(t, hai[0], "duyệt, cổng không rõ", duyetXuyen(x, "k-"+x.pay), 502)
			txn := docXuyen(t, pool, `SELECT id::text FROM trading.payment_transactions WHERE payment_id = $1::text::uuid AND status = 'PENDING'`, x.pay)
			guiGio(t, hai[1], "duyệt lại khi đang chờ", duyetXuyen(x, "l-"+x.pay), 409)
			chot := lenhAdmin("PATCH", "payments/"+x.pay+"/refund-transactions/"+txn+"/resolve", "", `{"result":"`+kq+`","note":"đã đối chiếu"}`)
			guiGio(t, hai[1], "chốt sớm", chot, 409)
			if _, err := pool.Exec(context.Background(), `UPDATE trading.payment_transactions SET created_at = created_at - interval '60 seconds' WHERE id = $1::text::uuid`, txn); err != nil {
				t.Fatal(err)
			}
			guiGio(t, hai[1], "chốt", chot, 200)
			guiGio(t, hai[0], "chốt lần hai", chot, 409)
			muon := map[string]string{"SUCCESS": "1000 COMPLETED PAID,REFUNDED APPROVED SUCCESS", "FAILED": "0 COMPLETED PAID,DELIVERED PENDING FAILED"}[kq]
			if co := docXuyen(t, pool, `SELECT concat_ws(' ', trim_scale(p.refunded_amount), p.status, (SELECT string_agg(status::text, ',' ORDER BY status) FROM trading.orders WHERE group_id = p.group_id),
				(SELECT status FROM trading.refund_requests WHERE id = $2::text::uuid), (SELECT status FROM trading.payment_transactions WHERE id = $3::text::uuid)) FROM trading.payments p WHERE id = $1::text::uuid`, x.pay, x.yc, txn); co != muon {
				t.Errorf("chiều %d, chốt %s: %s, muốn %s", i, kq, co, muon)
			}
			if s := len(c.cua(x.pay)); s != 1 {
				t.Errorf("chiều %d, chốt %s: cổng bị gọi %d lần", i, kq, s)
			}
		}
	}
}

// Duyệt ở một backend, mất phản hồi, gửi lại cùng khoá ở backend kia: cùng thân, không
// hoàn lần hai.
func TestDuyet_GuiLaiQuaBackendKia(t *testing.T) {
	c := moCongDem(t)
	n, g, pool := moHaiBenChungDB(t, "hoan", "trading-ks4b5.sql")
	for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
		x := nhomHoanXuyen(t, pool, "DELIVERED")
		dau := guiGio(t, hai[0], "duyệt", duyetXuyen(x, "gl-"+x.pay), 200)
		sau := guiGio(t, hai[1], "gửi lại", duyetXuyen(x, "gl-"+x.pay), 200)
		var a, b any
		if json.Unmarshal(dau.Than, &a) != nil || json.Unmarshal(sau.Than, &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("chiều %d: thân khác nhau\n %s\n %s", i, dau.Than, sau.Than)
		}
		if s := len(c.cua(x.pay)); s != 1 {
			t.Errorf("chiều %d: cổng bị gọi %d lần", i, s)
		}
		c.tienXuyen(t, pool, "gửi lại", x)
	}
}

// Trọn đường tiền, mỗi bước một backend: đặt, trả tiền VNPay, huỷ, duyệt hoàn. Ngày gửi
// lại cho cổng phải là ngày trong URL thanh toán.
func TestHoan_LuongTron(t *testing.T) {
	c := moCongDem(t)
	n, g, pool := moHaiBenChungDB(t, "hoan", "trading-ks4b3.sql")
	for i, sub := range nguoiMua(t, g, pool, "ee", 2) {
		a, b := replaydiff.Ben(g), replaydiff.Ben(n)
		if i == 1 {
			a, b = b, a
		}
		nhom := truong(t, guiGio(t, a, "đặt", datHangXuyen(sub, "lt"), 201), "groupId")
		x := nhomXuyen{pay: truong(t, guiGio(t, b, "tạo payment", yeuCauTien(sub, "POST", "/payments", "lt-tra-tien", map[string]string{"groupId": nhom, "provider": "VNPAY", "returnUrl": "http://localhost:3000/tra"}), 201), "paymentId")}
		don := docXuyen(t, pool, `SELECT id::text FROM trading.orders WHERE group_id = $1::text::uuid`, nhom)
		q := fmt.Sprintf("vnp_Amount=28000100&vnp_ResponseCode=00&vnp_TransactionNo=1442%d&vnp_TransactionStatus=00&vnp_TxnRef=%s", i, x.pay)
		h := hmac.New(sha512.New, []byte("bi-mat-thu-vnpay-4b3"))
		h.Write([]byte(q))
		guiGio(t, a, "IPN", golden.MucOffline{Module: "hoan", Method: "GET", Path: "/api/v1/webhooks/vnpay/ipn?" + q + "&vnp_SecureHash=" + hex.EncodeToString(h.Sum(nil)), MsDongHo: msXuyen}, 200)
		guiGio(t, b, "huỷ", yeuCauTien(sub, "POST", "/orders/"+don+"/cancel", "lt-huy", map[string]string{"reason": "đổi ý"}), 201)
		x.yc = docXuyen(t, pool, `SELECT id::text FROM trading.refund_requests WHERE order_id = $1::text::uuid AND status = 'PENDING'`, don)
		guiGio(t, a, "duyệt", duyetXuyen(x, "lt-"+x.pay), 200)
		if co := docXuyen(t, pool, `SELECT concat_ws(' ', o.status, p.status, trim_scale(p.refunded_amount), r.status, trim_scale(r.refunded_amount))
			FROM trading.payments p JOIN trading.orders o USING (group_id) JOIN trading.refund_requests r ON r.order_id = o.id WHERE p.id = $1::text::uuid`, x.pay); co != "CANCELLED REFUNDED 280001 APPROVED 280001" {
			t.Errorf("chiều %d: %s", i, co)
		}
		goi := c.cua(x.pay)
		if len(goi) != 1 || goi[0]["vnp_TransactionType"] != "02" || goi[0]["vnp_TransactionNo"] != fmt.Sprintf("1442%d", i) || goi[0]["vnp_TransactionDate"] != "20261114100405" || goi[0]["vnp_Amount"] != "28000100" {
			t.Errorf("chiều %d: gửi cổng %v", i, goi)
		}
		c.tienXuyen(t, pool, "luồng trọn", x)
	}
}

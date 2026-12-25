#!/usr/bin/env bash
# scripts/vong-tien-4b3.sh — vòng mua hàng THẬT của SP4b lát 3, GHI DEV. Chỉ chạy
# khi chủ dự án đồng ý. Runbook: docs/runbook-sp4b-lat3.md mục 4.
#
# Một tài khoản USER dự trữ, một SKU:
#   1. thêm 1 cái vào giỏ, xem trước giảm giá;
#   2. POST /checkout, rồi gửi lại cùng Idempotency-Key: phải ra đúng nhóm đơn cũ;
#   3. POST /payments cổng MOCK, chờ cổng tự xác nhận: đơn phải sang PAID;
#   4. đặt thêm một đơn và KHÔNG trả: cron order-expiry huỷ sau 15'30" (script in
#      id để kiểm sau, không chờ).
#
# Để lại: hai nhóm đơn, một payment, một đơn vị kho đang giữ của SKU (đơn PAID).
# Giỏ của tài khoản phải trống, vì checkout đặt mọi dòng đang chọn.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   SMOKE_EMAIL=user_049991@flashsale.com BASE=http://localhost:8010 scripts/vong-tien-4b3.sh <skuId>
#
# Thoát 0 khi mọi bước đạt, 1 khi có bước trượt, 2 khi sai tham số hay login hỏng.
set -euo pipefail

SKU=${1:-}
export BASE=${BASE:-http://localhost:8000} SMOKE_EMAIL=${SMOKE_EMAIL:-} VONG_XFF=${VONG_XFF:-10.150.6.10}
export VONG_PW=${SMOKE_PASSWORD:-${SEED_USER_PASSWORD:-}} VONG_FE=${FRONTEND_URL:-http://localhost:3000}
if [[ -z "$SKU" || -z "$SMOKE_EMAIL" || -z "$VONG_PW" ]]; then
	echo "cần: <skuId>, SMOKE_EMAIL và SMOKE_PASSWORD (hay SEED_USER_PASSWORD)" >&2
	exit 2
fi
case "$SMOKE_EMAIL" in
	*admin* | *seller*)
		echo "SMOKE_EMAIL phải là tài khoản USER dự trữ" >&2
		exit 2
		;;
esac

exec python3 -I - "$SKU" <<'PY'
import http.cookiejar, json, os, sys, time, urllib.error, urllib.request, uuid

GOC, XFF, SKU = os.environ["BASE"].rstrip("/") + "/api/v1", os.environ["VONG_XFF"], sys.argv[1]
jar = http.cookiejar.CookieJar()
mo = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
token = None


def gui(method, path, than=None, khoa=None):
    h = {"X-Forwarded-For": XFF, "User-Agent": "vong-tien-4b3", "X-Correlation-ID": f"vong-{uuid.uuid4().hex[:12]}"}
    if token:
        h["Authorization"] = "Bearer " + token
    for c in jar:
        if c.name == "XSRF-TOKEN":
            h["X-XSRF-TOKEN"] = c.value
    if khoa:
        h["Idempotency-Key"] = khoa
    data = None
    if than is not None:
        data, h["Content-Type"] = json.dumps(than).encode(), "application/json"
    try:
        with mo.open(urllib.request.Request(GOC + path, data, h, method=method), timeout=30) as r:
            st, b = r.status, r.read()
    except urllib.error.HTTPError as e:
        st, b = e.code, e.read()
    return st, (json.loads(b) if b else None)


def doi(ten, dung, chi_tiet=""):
    print(("ĐẠT   " if dung else "TRƯỢT ") + ten + (f": {chi_tiet}" if chi_tiet else ""), flush=True)
    if not dung:
        gui("POST", "/auth/logout")
        sys.exit(1)


def dat(ten):
    st, r = gui("POST", "/cart/items", {"skuId": SKU, "quantity": 1})
    doi(f"{ten}: thêm vào giỏ", st in (200, 201), f"{st}" if st < 300 else f"{st} {r}")
    st, r = gui("POST", "/checkout/preview-discount", {"couponCodes": []})
    doi(f"{ten}: xem trước giảm giá", st == 201, f"{st}" if st == 201 else f"{st} {r}")
    khoa = f"vong-4b3-{uuid.uuid4()}"
    than = {"shippingAddress": {"recipientName": "Người Mua Thử", "recipientPhone": "0900000000", "provinceCode": "01",
                                "districtCode": "001", "wardCode": "00001", "addressLine": "Đơn thử của vong-tien-4b3"}}
    st, r = gui("POST", "/checkout", than, khoa)
    doi(f"{ten}: đặt hàng", st == 201, f"{st}" if st == 201 else f"{st} {r}")
    return khoa, than, r["data"]


st, r = gui("POST", "/auth/login", {"email": os.environ["SMOKE_EMAIL"], "password": os.environ["VONG_PW"]})
if st != 201:
    print(f"login: {st}", file=sys.stderr)
    sys.exit(2)
token = r["data"]["accessToken"]

st, r = gui("GET", "/cart")
doi("giỏ trống trước khi bắt đầu", st == 200 and r["data"]["totalItemCount"] == 0, f"{st}, {r['data']['totalItemCount'] if st == 200 else r} dòng")

khoa, than, a = dat("đơn 1")
nhom, don = a["groupId"], a["orders"][0]
print(f"      nhóm {nhom}, đơn {don['orderNumber']} {don['id']}, tổng {a['totalAmount']}")
st, r = gui("POST", "/checkout", than, khoa)
doi("đơn 1: gửi lại cùng khoá ra đúng nhóm cũ", st == 201 and r["data"]["groupId"] == nhom and len(r["data"]["orders"]) == len(a["orders"]), str(st))
st, r = gui("GET", "/cart")
doi("đơn 1: giỏ đã trống", st == 200 and r["data"]["totalItemCount"] == 0, str(st))

st, r = gui("POST", "/payments", {"groupId": nhom, "provider": "MOCK", "returnUrl": os.environ["VONG_FE"] + "/checkout/return"}, f"vong-4b3-{uuid.uuid4()}")
doi("đơn 1: tạo payment MOCK", st == 201, f"{st}" if st == 201 else f"{st} {r}")
pid = r["data"].get("paymentId") or r["data"].get("id")
for _ in range(40):
    st, r = gui("GET", f"/orders/{don['id']}")
    tt = r["data"]["status"] if st == 200 else st
    if tt != "PENDING":
        break
    time.sleep(1)
doi("đơn 1: cổng MOCK tự xác nhận, đơn sang PAID", tt == "PAID", f"payment {pid}, đơn {tt}")
st, r = gui("GET", f"/payments/{pid}")
doi("đơn 1: payment COMPLETED", st == 200 and r["data"]["status"] == "COMPLETED", str(r["data"].get("status") if st == 200 else r))

_, _, b = dat("đơn 2")
print(f"      đơn 2 KHÔNG trả: nhóm {b['groupId']}, đơn {b['orders'][0]['id']}; order-expiry phải huỷ sau 15'30\"")
print(f"logout: {gui('POST', '/auth/logout')[0]}")
PY

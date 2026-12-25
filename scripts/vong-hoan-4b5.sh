#!/usr/bin/env bash
# scripts/vong-hoan-4b5.sh — vòng hoàn tiền THẬT của SP4b lát 5 qua cổng MOCK, GHI DEV.
# Chỉ chạy khi chủ dự án đồng ý. Runbook: docs/runbook-sp4b-lat5.md mục 3.
#
# Hai đơn của cùng người mua, trả qua MOCK (ví dụ do scripts/vong-don-4b4.sh để lại):
#   đơn 1 CANCELLED, có yêu cầu hoàn PENDING: người mua không rút được; admin duyệt, gửi
#         lại cùng khoá ra cùng kết quả; payment REFUNDED, đúng một lượt hoàn.
#   đơn 2 DELIVERED trong 7 ngày: người mua tạo yêu cầu, admin từ chối. Đơn giữ nguyên.
# Hoàn lại payment của đơn 1 và chốt lại lượt hoàn của nó phải bị từ chối.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   MUA_EMAIL=… ADMIN_EMAIL=… BASE=http://localhost:8010 scripts/vong-hoan-4b5.sh <đơn 1> <đơn 2>
#
# Thoát 0 khi mọi bước đạt, 1 khi có bước trượt, 2 khi sai tham số hay login hỏng.
set -euo pipefail

export BASE=${BASE:-http://localhost:8000} MUA_EMAIL=${MUA_EMAIL:-} ADMIN_EMAIL=${ADMIN_EMAIL:-} VONG_XFF=${VONG_XFF:-10.150.6.30}
export VONG_PW=${SMOKE_PASSWORD:-${SEED_USER_PASSWORD:-}}
if [[ $# -ne 2 || -z "$MUA_EMAIL" || -z "$ADMIN_EMAIL" || -z "$VONG_PW" ]]; then
	echo "cần: <đơn 1> <đơn 2>, MUA_EMAIL, ADMIN_EMAIL và SMOKE_PASSWORD (hay SEED_USER_PASSWORD)" >&2
	exit 2
fi

exec python3 -I - "$@" <<'PY'
import http.cookiejar, json, os, sys, urllib.error, urllib.request, uuid

GOC, XFF = os.environ["BASE"].rstrip("/") + "/api/v1", os.environ["VONG_XFF"]
hong = False


class Nguoi:
    def __init__(self, email):
        self.jar, self.token = http.cookiejar.CookieJar(), None
        self.mo = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        st, r = self.gui("POST", "/auth/login", {"email": email, "password": os.environ["VONG_PW"]})
        if st != 201:
            print(f"login: {st}", file=sys.stderr)
            sys.exit(2)
        self.token = r["data"]["accessToken"]

    def gui(self, method, path, than=None, khoa=None):
        h = {"X-Forwarded-For": XFF, "User-Agent": "vong-hoan-4b5", "X-Correlation-ID": f"vong-{uuid.uuid4().hex[:12]}"}
        if self.token:
            h["Authorization"] = "Bearer " + self.token
        for c in self.jar:
            if c.name == "XSRF-TOKEN":
                h["X-XSRF-TOKEN"] = c.value
        if khoa:
            h["Idempotency-Key"] = khoa
        data = None
        if than is not None:
            data, h["Content-Type"] = json.dumps(than).encode(), "application/json"
        try:
            with self.mo.open(urllib.request.Request(GOC + path, data, h, method=method), timeout=30) as r:
                st, b = r.status, r.read()
        except urllib.error.HTTPError as e:
            st, b = e.code, e.read()
        return st, (json.loads(b) if b else {})


def doi(ten, dung, chi_tiet):
    global hong
    hong |= not dung
    print(("ĐẠT   " if dung else "TRƯỢT ") + f"{ten}: {chi_tiet}", flush=True)
    return dung


def loi(ten, kq, status, ma):
    st, r = kq
    return doi(ten, st == status and r.get("code") == ma, f"{st} {r.get('code')}")


mua, admin = Nguoi(os.environ["MUA_EMAIL"]), Nguoi(os.environ["ADMIN_EMAIL"])
d1, d2 = sys.argv[1:]


def don_1():
    st, r = mua.gui("GET", "/refund-requests/me?limit=50&status=PENDING")
    ds = [x for x in r["data"]["items"] if x["orderId"] == d1] if st == 200 else []
    if not doi("đơn 1: có một yêu cầu PENDING", len(ds) == 1, f"{st}, {len(ds)}"):
        return
    yc, pay = ds[0]["id"], ds[0]["paymentId"]
    loi("đơn 1: người mua không rút được", mua.gui("PATCH", f"/refund-requests/{yc}/cancel"), 409, "REFUND_REQUEST_LOCKED")
    loi("đơn 1: người mua không duyệt được", mua.gui("PATCH", f"/admin/refund-requests/{yc}/approve", {}, f"vong-4b5-{uuid.uuid4()}"), 403, "FORBIDDEN")
    p = mua.gui("GET", f"/payments/{pay}")[1]["data"]
    if not doi("đơn 1: payment MOCK, COMPLETED", (p["provider"], p["status"]) == ("MOCK", "COMPLETED"), f"{p['provider']} {p['status']} {p['amount']}"):
        return
    khoa, than = f"vong-4b5-{uuid.uuid4()}", {"adminNote": "Vòng thử vong-hoan-4b5"}
    st, r = admin.gui("PATCH", f"/admin/refund-requests/{yc}/approve", than, khoa)
    x = r.get("data") or {}
    if not doi("đơn 1: duyệt", st == 200 and x["status"] == "APPROVED" and x["providerRefundId"].startswith("MOCK-RFND-"), f"{st} {x.get('status') or r} {x.get('refundedAmount')}"):
        return
    st2, r2 = admin.gui("PATCH", f"/admin/refund-requests/{yc}/approve", than, khoa)
    doi("đơn 1: duyệt, gửi lại cùng khoá", st2 == 200 and r2["data"] == x, st2)
    p = mua.gui("GET", f"/payments/{pay}")[1]["data"]
    doi("đơn 1: payment đã hoàn đủ", p["status"] == "REFUNDED" and p["refundedAmount"] == p["amount"] == x["refundedAmount"], f"{p['status']} {p['refundedAmount']}/{p['amount']}")
    gd = [g for g in admin.gui("GET", f"/admin/payments/{pay}/transactions")[1]["data"] if g["type"] == "REFUND"]
    doi("đơn 1: đúng một lượt hoàn SUCCESS", [g["status"] for g in gd] == ["SUCCESS"], [g["status"] for g in gd])
    loi("đơn 1: hoàn cả payment lần nữa", admin.gui("POST", f"/admin/payments/{pay}/refund", {"reason": "Vòng thử vong-hoan-4b5"}), 400, "CANNOT_REFUND")
    loi("đơn 1: chốt lại lượt hoàn", admin.gui("PATCH", f"/admin/payments/{pay}/refund-transactions/{gd[0]['id']}/resolve", {"result": "FAILED", "note": "x"}), 409, "REFUND_TXN_NOT_PENDING")


def don_2():
    than = {"reasonCode": "OTHER", "reasonText": "Vòng thử vong-hoan-4b5", "evidenceUrls": ["https://example.com/a.png"]}
    st, r = mua.gui("POST", f"/orders/{d2}/refund-request", than)
    if not doi("đơn 2: tạo yêu cầu", st == 201 and r["data"]["status"] == "PENDING", st if st == 201 else f"{st} {r}"):
        return
    yc = r["data"]["id"]
    loi("đơn 2: tạo lần hai", mua.gui("POST", f"/orders/{d2}/refund-request", than), 409, "CONFLICT")
    st, r = admin.gui("PATCH", f"/admin/refund-requests/{yc}/reject", {"adminNote": "Vòng thử vong-hoan-4b5"})
    doi("đơn 2: từ chối", st == 200 and r["data"]["status"] == "REJECTED", st if st == 200 else f"{st} {r}")
    tt = mua.gui("GET", f"/orders/{d2}")[1]["data"]["status"]
    doi("đơn 2: đơn giữ nguyên", tt == "DELIVERED", tt)


don_1()
don_2()
print("logout:", mua.gui("POST", "/auth/logout")[0], admin.gui("POST", "/auth/logout")[0])
sys.exit(1 if hong else 0)
PY

#!/usr/bin/env bash
# scripts/vong-don-4b4.sh — vòng thao tác đơn THẬT của SP4b lát 4, GHI DEV. Chỉ chạy
# khi chủ dự án đồng ý. Runbook: docs/runbook-sp4b-lat4.md mục 3.
#
# Hai đơn PAID của cùng người mua, cùng shop (ví dụ do scripts/vong-tien-4b3.sh tạo):
#   đơn 1: chủ shop xác nhận, giao; người mua nhận. Mỗi bước gửi lại cùng khoá một
#          lần, phải ra cùng kết quả. Cuối cùng DELIVERED, timeline đủ ba bước mới.
#   đơn 2: người mua huỷ. Đơn CANCELLED và có đúng một yêu cầu hoàn PENDING.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   MUA_EMAIL=… BAN_EMAIL=… BASE=http://localhost:8010 scripts/vong-don-4b4.sh <đơn 1> <đơn 2>
#
# Thoát 0 khi mọi bước đạt, 1 khi có bước trượt, 2 khi sai tham số hay login hỏng.
set -euo pipefail

export BASE=${BASE:-http://localhost:8000} MUA_EMAIL=${MUA_EMAIL:-} BAN_EMAIL=${BAN_EMAIL:-} VONG_XFF=${VONG_XFF:-10.150.6.20}
export VONG_PW=${SMOKE_PASSWORD:-${SEED_USER_PASSWORD:-}}
if [[ $# -ne 2 || -z "$MUA_EMAIL" || -z "$BAN_EMAIL" || -z "$VONG_PW" ]]; then
	echo "cần: <đơn 1> <đơn 2>, MUA_EMAIL, BAN_EMAIL và SMOKE_PASSWORD (hay SEED_USER_PASSWORD)" >&2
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
        h = {"X-Forwarded-For": XFF, "User-Agent": "vong-don-4b4", "X-Correlation-ID": f"vong-{uuid.uuid4().hex[:12]}"}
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
        return st, (json.loads(b) if b else None)


def doi(ten, dung, chi_tiet):
    global hong
    hong |= not dung
    print(("ĐẠT   " if dung else "TRƯỢT ") + f"{ten}: {chi_tiet}", flush=True)
    return dung


def buoc(ten, ai, method, don, duoi, than, status, sang):
    """Một thao tác rồi gửi lại cùng khoá; False khi trượt."""
    khoa = f"vong-4b4-{uuid.uuid4()}"
    st, r = ai.gui(method, f"/orders/{don}/{duoi}", than, khoa)
    if not doi(ten, st == status, st if st == status else f"{st} {r}"):
        return False
    st2, r2 = ai.gui(method, f"/orders/{don}/{duoi}", than, khoa)
    ok = doi(f"{ten}, gửi lại", st2 == st and r2["data"] == r["data"], st2)
    tt = ai.gui("GET", f"/orders/{don}")[1]["data"]["status"]
    return doi(f"{ten}, trạng thái", tt == sang, tt) and ok


mua, ban = Nguoi(os.environ["MUA_EMAIL"]), Nguoi(os.environ["BAN_EMAIL"])
d1, d2 = sys.argv[1:]
if (
    buoc("đơn 1: xác nhận", ban, "PATCH", d1, "confirm", None, 200, "PROCESSING")
    and buoc("đơn 1: giao", ban, "PATCH", d1, "ship", {"trackingNumber": "THU-4B4", "provider": "GHN"}, 200, "SHIPPED")
    and buoc("đơn 1: nhận", mua, "POST", d1, "confirm-delivered", None, 201, "DELIVERED")
):
    ls = [x["toStatus"] for x in mua.gui("GET", f"/orders/{d1}/timeline")[1]["data"]]
    doi("đơn 1: timeline", ls[-3:] == ["PROCESSING", "SHIPPED", "DELIVERED"], " → ".join(ls))
    st, r = mua.gui("POST", f"/orders/{d1}/cancel", {"reason": "huỷ muộn"}, f"vong-4b4-{uuid.uuid4()}")
    doi("đơn 1: huỷ sau khi nhận bị từ chối", st == 400 and r["code"] == "INVALID_ORDER_TRANSITION", f"{st} {r.get('code')}")
st, r = ban.gui("POST", f"/orders/{d2}/cancel", {"reason": "x"}, f"vong-4b4-{uuid.uuid4()}")
doi("đơn 2: chủ shop không huỷ được", st == 403 and r["code"] == "ORDER_BUYER_ONLY", f"{st} {r.get('code')}")
if buoc("đơn 2: huỷ", mua, "POST", d2, "cancel", {"reason": "Đơn thử của vong-don-4b4"}, 201, "CANCELLED"):
    st, r = mua.gui("GET", "/refund-requests/me?limit=50")
    ds = [x for x in r["data"]["items"] if x["orderId"] == d2] if st == 200 else []
    doi("đơn 2: một yêu cầu hoàn PENDING", [x["status"] for x in ds] == ["PENDING"], f"{st} {[x['status'] for x in ds]}")
print("logout:", mua.gui("POST", "/auth/logout")[0], ban.gui("POST", "/auth/logout")[0])
sys.exit(1 if hong else 0)
PY

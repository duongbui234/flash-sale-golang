#!/usr/bin/env bash
# scripts/so-doc-4b2.sh — so các route đọc đơn hàng của SP4b lát 2 giữa hai
# backend trên dữ liệu THẬT của dev. Replay chỉ có seed nhỏ; dev có 150.000 đơn, nhiều
# đơn trùng giờ tạo. Runbook: docs/runbook-sp4b-lat2.md.
#
# Login một lần ở A, rồi gửi cùng URL, cùng token, cùng X-Correlation-ID tới A và
# B, so status và thân. Thân đọc thành JSON rồi mới so (giữ thứ tự khoá, số giữ
# nguyên chữ), vì Go viết <, >, & thành \u003c… (ID-009):
#   GET /orders          lật hết trang với limit 20 và 7, từng status, statuses,
#                        rồi scope=seller limit 20 và từng status;
#   GET /orders/{id}, …/timeline của mọi đơn thu được;
#   GET /payments/providers, /refund-requests/me (dev chưa có yêu cầu hoàn nào).
# Không so ở đây, chỉ có replay chứng minh:
#   - route đọc payment, giao dịch và yêu cầu hoàn: dev không có dữ liệu (đo
#     2026-12-25);
#   - GET /orders/seller/stats: hai bên chung cache stats:seller:<id>, B sẽ đọc
#     lại đúng số A vừa ghi nên lúc nào cũng "khớp".
#
# Chỉ GET sau login. Để lại 2 dòng audit (login, logout); mỗi request có một khoá
# rate limit như mọi client.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   scripts/so-doc-4b2.sh user_000691@flashsale.com            # 109 đơn, 29 mốc giờ
#   scripts/so-doc-4b2.sh user_001336@flashsale.com            # chủ shop 110 đơn
#   A=http://localhost:8000 scripts/so-doc-4b2.sh …            # qua proxy, sau HUP
#
# Biến: A (mặc định Go http://localhost:8180), B (mặc định Nest
# http://localhost:8100), SO_PASSWORD (mặc định $SEED_USER_PASSWORD), SO_XFF.
# Thoát 0 khi không lệch, 1 khi có lệch, 2 khi lượt so không dùng được: sai tham
# số, login hỏng, một backend không trả lời, 429, hay không có đơn nào để so.
set -euo pipefail

EMAIL=${1:-}
export A=${A:-http://localhost:8180} B=${B:-http://localhost:8100}
export SO_PASSWORD=${SO_PASSWORD:-${SEED_USER_PASSWORD:-}} SO_XFF=${SO_XFF:-10.150.3.18}
if [[ -z "$EMAIL" || -z "$SO_PASSWORD" ]]; then
	echo "cần: <email>, và SO_PASSWORD hay SEED_USER_PASSWORD" >&2
	exit 2
fi

exec python3 -I - "$EMAIL" <<'PY'
import json, os, sys, time, urllib.error, urllib.parse, urllib.request
from collections import defaultdict, deque

A, B = os.environ["A"].rstrip("/"), os.environ["B"].rstrip("/")
email = sys.argv[1]
# Hai backend chung bộ đếm 100 request/phút cho mỗi (user, path): dừng ở 90.
TRAN, CUA_SO = 90, 61.0
da_goi = defaultdict(deque)


def gui(goc, path, *, method="GET", token=None, cid="so-doc-4b2", than=None, them=None):
    h = {"X-Forwarded-For": os.environ["SO_XFF"], "X-Correlation-ID": cid, "User-Agent": "so-doc-4b2", **(them or {})}
    if token:
        h["Authorization"] = "Bearer " + token
    if than is not None:
        h["Content-Type"] = "application/json"
    rq = urllib.request.Request(goc + "/api/v1" + path, method=method, headers=h, data=than)
    try:
        with urllib.request.urlopen(rq, timeout=30) as rs:
            return rs.status, rs.read(), rs.headers
    except urllib.error.HTTPError as e:
        return e.code, e.read(), e.headers


def cho_luot(path):
    q = da_goi[path.split("?")[0]]
    while q and time.monotonic() - q[0] > CUA_SO:
        q.popleft()
    if len(q) + 2 > TRAN:
        cho = CUA_SO - (time.monotonic() - q[0])
        print(f"  chờ {cho:.0f} s cho giới hạn tần suất của {path.split('?')[0]}", flush=True)
        time.sleep(max(cho, 0))
        return cho_luot(path)
    q.extend([time.monotonic()] * 2)


try:
    st, than, hd = gui(A, "/auth/login", method="POST",
                       than=json.dumps({"email": email, "password": os.environ["SO_PASSWORD"]}).encode())
except OSError as e:
    sys.exit(print(f"không gọi được {A}: {e}", file=sys.stderr) or 2)
if st != 201:
    print(f"login {email}: {st} (cần 201)", file=sys.stderr)
    sys.exit(2)
token = json.loads(than)["data"]["accessToken"]
cookie = [c.split(";")[0] for c in hd.get_all("Set-Cookie") or []]
csrf = next((c.split("=", 1)[1] for c in cookie if c.startswith("XSRF-TOKEN=")), "")

cap, lech = defaultdict(int), []


def chuan(than):
    """Thân JSON viết lại theo một kiểu escape; không phải JSON thì giữ nguyên."""
    try:
        return json.dumps(json.loads(than, parse_int=lambda x: f"số {x}", parse_float=lambda x: f"số {x}"), ensure_ascii=False)
    except ValueError:
        return than.decode("utf8", "replace")


def so(nhom, path):
    """So một URL ở hai bên; trả thân của A khi hai bên cùng 200."""
    cho_luot(path)
    try:
        a, b = gui(A, path, token=token), gui(B, path, token=token)
    except OSError as e:
        print(f"{path}: một backend không trả lời: {e}", file=sys.stderr)
        sys.exit(2)
    cap[nhom] += 1
    ta, tb = chuan(a[1]), chuan(b[1])
    if (a[0], ta) != (b[0], tb):
        lech.append(path)
        if len(lech) <= 5:
            i = next((i for i, (x, y) in enumerate(zip(ta, tb)) if x != y), min(len(ta), len(tb)))
            tu = max(i - 80, 0)
            print(f"LỆCH {path}: A {a[0]}, B {b[0]}, ký tự {i}\n  A …{ta[tu:i + 160]}\n  B …{tb[tu:i + 160]}", flush=True)
        return None
    if a[0] == 429:
        print(f"429 ở cả hai bên: {path} — kết quả không dùng được, chờ một phút rồi chạy lại", file=sys.stderr)
        sys.exit(2)
    return json.loads(a[1])["data"] if a[0] == 200 else None


don = {}


def lat(nhom, tham_so):
    con_tro, trang = None, 0
    while True:
        q = dict(tham_so, **({"cursor": con_tro} if con_tro else {}))
        d = so(nhom, "/orders?" + urllib.parse.urlencode(q))
        if d is None:
            return
        for o in d["items"]:
            don.setdefault(o["id"], None)
        trang += 1
        con_tro = d["nextCursor"]
        if not con_tro:
            return


t0 = time.monotonic()
STATUS = ["PENDING", "PAID", "PROCESSING", "SHIPPED", "DELIVERED", "COMPLETED", "CANCELLED", "REFUNDED"]
try:
    lat("GET /orders", {"limit": 20})
    lat("GET /orders", {"limit": 7})
    for s in STATUS:
        lat("GET /orders", {"limit": 20, "status": s})
    lat("GET /orders", {"limit": 20, "statuses": "PAID,PROCESSING"})
    lat("GET /orders scope=seller", {"limit": 20, "scope": "seller"})
    for s in STATUS:
        lat("GET /orders scope=seller", {"limit": 20, "scope": "seller", "status": s})
    for i in don:
        so("GET /orders/{id}", f"/orders/{i}")
        so("GET /orders/{id}/timeline", f"/orders/{i}/timeline")
    for p in ("/payments/providers", "/refund-requests/me"):
        so("GET " + p, p)
finally:
    try:
        s = gui(A, "/auth/logout", method="POST", token=token, them={"Cookie": "; ".join(cookie), "X-XSRF-TOKEN": csrf})[0]
    except OSError as e:
        s = f"hỏng, phiên còn sống tới khi hết hạn: {e}"
    print(f"logout: {s}")

for n, c in cap.items():
    print(f"{c:5d}  {n}")
print(f"{email}: {len(don)} đơn, {sum(cap.values())} cặp, {len(lech)} lệch, {time.monotonic() - t0:.0f} s (A={A}, B={B})")
if not don:
    print("không có đơn nào: lượt so không chứng minh được gì", file=sys.stderr)
    sys.exit(2)
sys.exit(1 if lech else 0)
PY

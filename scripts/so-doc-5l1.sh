#!/usr/bin/env bash
# scripts/so-doc-5l1.sh — so ba route đọc của SP5 lát 1 giữa hai backend trên dữ liệu
# THẬT của dev (377.412 SKU; replay chỉ có seed nhỏ). Runbook: docs/runbook-sp5-lat1.md.
#
# Login một lần ở A, rồi gửi cùng URL, cùng token, cùng X-Correlation-ID tới A và B, so
# status và thân. Thân đọc thành JSON rồi mới so (giữ thứ tự khoá, số giữ nguyên chữ), vì
# Go viết <, >, & thành \u003c… (ID-009). In thêm thời gian chậm nhất của mỗi bên.
#
# Dev không có chiến dịch nào, nên hai route chiến dịch chỉ so được danh sách rỗng, 400
# và 404; phần còn lại dựa vào TestReplaydiff_5l1.
#
# Chỉ GET sau login. Để lại 2 dòng audit (login, logout) và khoá rate limit như mọi client.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   scripts/so-doc-5l1.sh user_049991@flashsale.com
#
# Biến: A (mặc định Go http://localhost:8180), B (mặc định Nest http://localhost:8100),
# SO_PASSWORD (mặc định $SEED_USER_PASSWORD), SO_XFF.
# Thoát 0 khi không lệch, 1 khi có lệch, 2 khi lượt so không dùng được: sai tham số, login
# hỏng, một backend không trả lời, 429, hay không tìm thấy SKU nào.
set -euo pipefail

EMAIL=${1:-}
export A=${A:-http://localhost:8180} B=${B:-http://localhost:8100}
export SO_PASSWORD=${SO_PASSWORD:-${SEED_USER_PASSWORD:-}} SO_XFF=${SO_XFF:-10.150.3.23}
if [[ -z "$EMAIL" || -z "$SO_PASSWORD" ]]; then
	echo "cần: <email>, và SO_PASSWORD hay SEED_USER_PASSWORD" >&2
	exit 2
fi

exec python3 -I - "$EMAIL" <<'PY'
import json, os, sys, time, urllib.error, urllib.parse, urllib.request

A, B = os.environ["A"].rstrip("/"), os.environ["B"].rstrip("/")
email = sys.argv[1]
SKU, DS = "/products/skus/search", "/flash-sale/campaigns"


def hong(s):
    print(s, file=sys.stderr)
    sys.exit(2)


def gui(goc, path, method="GET", than=None, **them):
    h = {"X-Forwarded-For": os.environ["SO_XFF"], "X-Correlation-ID": "so-doc-5l1", "User-Agent": "so-doc-5l1", **them}
    if than is not None:
        h["Content-Type"] = "application/json"
    t = time.monotonic()
    try:
        with urllib.request.urlopen(urllib.request.Request(goc + "/api/v1" + path, method=method, headers=h, data=than), timeout=30) as rs:
            return rs.status, rs.read(), rs.headers, time.monotonic() - t
    except urllib.error.HTTPError as e:
        return e.code, e.read(), e.headers, time.monotonic() - t
    except OSError as e:
        hong(f"không gọi được {goc}{path}: {e}")


st, than, hd, _ = gui(A, "/auth/login", "POST", json.dumps({"email": email, "password": os.environ["SO_PASSWORD"]}).encode())
if st != 201:
    hong(f"login {email}: {st} (cần 201)")
token = {"Authorization": "Bearer " + json.loads(than)["data"]["accessToken"]}
cookie = [c.split(";")[0] for c in hd.get_all("Set-Cookie") or []]
csrf = next((c.split("=", 1)[1] for c in cookie if c.startswith("XSRF-TOKEN=")), "")


def chuan(than):
    try:
        return json.dumps(json.loads(than, parse_int=lambda x: f"số {x}", parse_float=lambda x: f"số {x}"), ensure_ascii=False)
    except ValueError:
        return than.decode("utf8", "replace")


cap, lech, cham, thay = 0, 0, {A: 0.0, B: 0.0}, 0


def so(path, them):
    """So một URL ở hai bên; trả data của A khi hai bên cùng 200."""
    global cap, lech
    a, b = gui(A, path, **them), gui(B, path, **them)
    if 429 in (a[0], b[0]):
        hong(f"429: {path} — kết quả không dùng được, chờ một phút rồi chạy lại")
    cap += 1
    cham[A], cham[B] = max(cham[A], a[3]), max(cham[B], b[3])
    ta, tb = chuan(a[1]), chuan(b[1])
    if (a[0], ta) != (b[0], tb):
        lech += 1
        i = next((i for i, (x, y) in enumerate(zip(ta, tb)) if x != y), min(len(ta), len(tb)))
        print(f"LỆCH {path}: A {a[0]}, B {b[0]}, ký tự {i}\n  A …{ta[max(i - 80, 0):i + 160]}\n  B …{tb[max(i - 80, 0):i + 160]}", flush=True)
        return []
    return json.loads(a[1])["data"] if a[0] == 200 else []


try:
    # Hai backend chung bộ đếm 100 request/phút của (user, path): dưới 50 URL mỗi path.
    mau = so(SKU + "?limit=50", token)
    thay += len(mau)
    tu = ["a", "ao", "áo", "ÁO", "Áo", "giày", "điện thoại", "đ", "iphone", "IPHONE", "pro max", "100%", "%", "_", "\\", "a%z", "x_l", "'", '"', "không có gì khớp"]
    for m in mau[:: max(len(mau) // 6, 1)][:6]:
        tu += [m["sku"], m["sku"].lower(), m["product"]["name"]]
    for t in tu:
        thay += len(so(SKU + "?" + urllib.parse.urlencode({"q": t, "limit": 50}), token))
    for q in ("", "?limit=1", "?limit=7", "?limit=999", "?limit=2abc", "?q=a&q=b"):
        thay += len(so(SKU + q, token))
    for q in ("", "?status=DRAFT,SCHEDULED,PRE_WARMING,ACTIVE,ENDED,CANCELLED&limit=100", "?status=xyz", "?limit=0", "?hacker=1", "/khong-co", "/00000000-0000-4000-8000-00000000dead"):
        so(DS + q, {})
finally:
    print("logout:", gui(A, "/auth/logout", "POST", Cookie="; ".join(cookie), **token, **{"X-XSRF-TOKEN": csrf})[0])

print(f"{cap} cặp, {lech} lệch, {thay} dòng SKU đã so; chậm nhất A {cham[A]:.2f} s, B {cham[B]:.2f} s (A={A}, B={B})")
if not thay:
    hong("không tìm thấy SKU nào: lượt so không chứng minh được gì")
sys.exit(1 if lech else 0)
PY

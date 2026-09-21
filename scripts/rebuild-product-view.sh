#!/usr/bin/env bash
# scripts/rebuild-product-view.sh [--dry-run]
#
# Dựng lại TOÀN BỘ catalog.product_view bằng CHÍNH NestJS (spec SP1 §11.1,
# S17): POST /api/v1/admin/product-view/_rebuild-all bằng tài khoản admin seed.
# Không tự chép SQL rebuild sang Go hay psql: view phải đúng là view do Nest
# dựng. Đây là một trong HAI việc ghi DB dev mà chủ dự án đã duyệt (việc kia
# là scripts/seed-sp1b.sql); mọi bước còn lại của script chỉ đọc.
#
# Luồng (hợp đồng endpoint: KS1b mảng "Đăng nhập, seed, golden cho route JWT"
# §3.2 và bản sửa C8):
#   1. Nối TCP thử tới NestJS. Script KHÔNG khởi động hay dừng NestJS; không
#      nghe thì dừng, nhờ chủ dự án bật.
#   2. POST /api/v1/auth/login {email, password} → 201: data.accessToken, cookie
#      XSRF-TOKEN và refreshToken. Login sai thì dừng NGAY, không thử lại (5 lần
#      sai/email là khoá 15 phút).
#   3. POST /api/v1/admin/product-view/_rebuild-all, thân {} hoặc
#      {"batchSize": N}, kèm
#        Authorization: Bearer <access token>   (quyền product-view:rebuild: chỉ ADMIN)
#        Cookie: XSRF-TOKEN=<v>  và header  x-xsrf-token: <v>
#      CsrfGuard của Nest là double-submit không trạng thái: cookie và header
#      bằng nhau, khác rỗng. Trả 201
#      {"success":true,"data":{"rebuilt":N,"failed":M},"msg":"Thao tác thành công"}.
#      Nest chạy ĐỒNG BỘ trong một request, mỗi product deleted=0 một câu
#      UPSERT (~50 000 câu), nên chờ tới REBUILD_TIMEOUT.
#   4. POST /api/v1/auth/logout — LUÔN chạy khi đã login (finally), kể cả khi
#      rebuild lỗi, quá timeout hay bị Ctrl-C. Access token chỉ sống 900 s:
#      rebuild lâu hơn thì logout ra 401, script refresh (cookie refreshToken,
#      giữ nguyên sid) rồi logout lại.
#   5. Đếm catalog.product_view và số product deleted=0 CHƯA có view, bằng psql
#      CHỈ ĐỌC (docker exec vào container đang chạy).
#
# Tác dụng phụ ngoài product_view: một lượt chạy tạo một phiên Redis (logout
# xoá) và HAI dòng platform.audit_logs — `user.login.success` lúc login và
# `user.logout` lúc logout (spec SP1 §11.2, bảng "đã đo" của docs/cutover-log.md;
# script này LUÔN logout nên luôn đủ hai dòng). Rebuild KHÔNG phát outbox nên
# Elasticsearch không đồng bộ theo; lát 1b không đọc ES.
#
# KHÔNG BAO GIỜ in mật khẩu, access token, refresh token hay cookie: output
# chỉ có status, rebuilt/failed, thời gian, msg của Nest khi lỗi, và số đếm.
#
# Biến môi trường (biến nào chưa có trong môi trường thì đọc từ ENV_FILE):
#   NEST_URL            mặc định NEST_UPSTREAM, rồi http://localhost:8100
#   SEED_ADMIN_EMAIL    mặc định admin@flashsale.com
#   SEED_USER_PASSWORD  mặc định SMOKE_USER_PASSWORD (mọi user seed, kể cả
#                       admin, chung một mật khẩu — KS1b §1.5)
#   REBUILD_TIMEOUT     số giây chờ _rebuild-all, mặc định 1800
#   REBUILD_BATCH       tuỳ chọn; có thì gửi {"batchSize": N} (Nest mặc định 200)
#   ENV_FILE            mặc định <gốc repo>/.env
# Ba biến của bước đếm CHỈ đọc từ môi trường, KHÔNG qua ENV_FILE (chúng tả
# container dev đang chạy, không phải cấu hình ứng dụng):
#   PG_CONTAINER (flashsale_postgres), PG_USER (root), PG_DB (flashsale)
#
# --dry-run: chỉ kiểm cấu hình và cổng NestJS. Không login, không rebuild,
# không đụng DB.
#
# Mã thoát: 0 xong và mọi product deleted=0 đã có view; 1 NestJS không nghe,
# login/rebuild/logout/đếm hỏng, failed > 0, hoặc còn product chưa có view;
# 2 sai tham số hoặc cấu hình.
set -euo pipefail

DRY_RUN=0
for a in "$@"; do
  case "$a" in
    --dry-run) DRY_RUN=1 ;;
    *)
      echo "LỖI: tham số lạ: \"$a\" (dùng: $0 [--dry-run])" >&2
      exit 2
      ;;
  esac
done

ENV_FILE=${ENV_FILE:-"$(cd "$(dirname "$0")/.." && pwd)/.env"}

# exec: python THAY tiến trình bash, nên tín hiệu gửi vào PID của script
# (SIGTERM, SIGINT) tới thẳng python và khối finally vẫn logout.
exec python3 - "$DRY_RUN" "$ENV_FILE" <<'PY'
import http.client
import json
import os
import secrets
import signal
import socket
import subprocess
import sys
import time
import urllib.parse

dry_run = sys.argv[1] == '1'
env_file = sys.argv[2]
# stdout đi qua pipe (tee, CI) thì mặc định đệm theo khối, còn stderr thì
# không: dòng LỖI sẽ nhảy lên trước dòng status. Đệm theo dòng để đúng thứ tự.
sys.stdout.reconfigure(line_buffering=True)


def loi_cau_hinh(msg):
    print(f'LỖI: {msg}', file=sys.stderr)
    sys.exit(2)


def doc_env_file(path):
    """KEY=VALUE từng dòng: bỏ dòng trống, dòng #, tiền tố `export `; gỡ MỘT
    cặp nháy bọc ngoài. Không expand biến. Không đọc được file thì coi như
    rỗng (mọi biến lấy từ môi trường)."""
    out = {}
    try:
        with open(path, encoding='utf-8') as f:
            text = f.read()
    except OSError:
        return out
    for dong in text.splitlines():
        dong = dong.strip()
        if dong.startswith('export '):
            dong = dong[len('export '):].lstrip()
        if not dong or dong.startswith('#') or '=' not in dong:
            continue
        k, _, v = dong.partition('=')
        k, v = k.strip(), v.strip()
        if len(v) >= 2 and v[0] == v[-1] and v[0] in '"\'':
            v = v[1:-1]
        out[k] = v
    return out


TU_FILE = doc_env_file(env_file)


def lay(*ten):
    """Giá trị đầu tiên khác rỗng theo thứ tự tên; mỗi tên: môi trường trước,
    ENV_FILE sau. Trả (giá trị, 'TÊN' hoặc 'TÊN, từ <file>')."""
    for t in ten:
        if os.environ.get(t):
            return os.environ[t], t
        if TU_FILE.get(t):
            return TU_FILE[t], f'{t}, từ {env_file}'
    return None, None


def so_nguyen_duong(ten, mac_dinh):
    v, _ = lay(ten)
    if v is None:
        return mac_dinh
    if not v.isascii() or not v.isdigit() or int(v) < 1:
        loi_cau_hinh(f'{ten}={v!r} phải là số nguyên dương')
    return int(v)


nest_url = lay('NEST_URL', 'NEST_UPSTREAM')[0] or 'http://localhost:8100'
u = urllib.parse.urlsplit(nest_url)
if u.scheme not in ('http', 'https') or not u.hostname:
    loi_cau_hinh(f'NEST_URL={nest_url!r} phải có dạng http(s)://host[:cổng]')
HOST = u.hostname
PORT = u.port or (443 if u.scheme == 'https' else 80)
email = lay('SEED_ADMIN_EMAIL')[0] or 'admin@flashsale.com'
mat_khau, nguon_mk = lay('SEED_USER_PASSWORD', 'SMOKE_USER_PASSWORD')
if mat_khau is None:
    loi_cau_hinh('thiếu mật khẩu: đặt SEED_USER_PASSWORD hoặc SMOKE_USER_PASSWORD '
                 f'(môi trường hoặc {env_file}). Không hard-code vào script.')
timeout = so_nguyen_duong('REBUILD_TIMEOUT', 1800)
batch = so_nguyen_duong('REBUILD_BATCH', None)

print(f'rebuild-product-view: nest={nest_url} admin={email} timeout={timeout}s '
      f'batch={batch if batch is not None else "mặc định của Nest (200)"} mật khẩu: có ({nguon_mk})')

# 1. NestJS có nghe không. Chỉ nối TCP rồi đóng: không request nào.
try:
    socket.create_connection((HOST, PORT), timeout=3).close()
except OSError as e:
    print(f'LỖI: {HOST}:{PORT} không nghe ({e}). Script KHÔNG tự khởi động NestJS: '
          'nhờ chủ dự án bật NestJS rồi chạy lại.', file=sys.stderr)
    sys.exit(1)

if dry_run:
    print(f'dry-run: cấu hình đủ, {HOST}:{PORT} đang nghe. KHÔNG login, KHÔNG rebuild, KHÔNG đụng DB.')
    sys.exit(0)


def goi(method, path, body=None, headers=None, cho=30):
    """Trả (status, list header thô, thân text). Không bao giờ in request."""
    lop = http.client.HTTPSConnection if u.scheme == 'https' else http.client.HTTPConnection
    conn = lop(HOST, PORT, timeout=cho)
    hdrs = dict(headers or {})
    data = None
    if body is not None:
        data = json.dumps(body).encode('utf-8')
        hdrs['Content-Type'] = 'application/json'
    try:
        conn.request(method, path, body=data, headers=hdrs)
        resp = conn.getresponse()
        return resp.status, resp.getheaders(), resp.read().decode('utf-8', 'replace')
    finally:
        conn.close()


def doc_json(text):
    try:
        v = json.loads(text)
    except ValueError:
        return {}
    return v if isinstance(v, dict) else {}


def msg_cua(text):
    """Chỉ trường msg của envelope Nest — không bao giờ in nguyên thân (thân
    của login/refresh thành công chứa access token)."""
    m = doc_json(text).get('msg')
    return m if isinstance(m, str) else '(thân không phải envelope JSON)'


def cookie_tu(raw_headers):
    out = {}
    for k, v in raw_headers:
        if k.lower() == 'set-cookie':
            ten, _, con_lai = v.partition('=')
            out[ten.strip()] = con_lai.split(';', 1)[0]
    return out


class Phien:
    """Phiên admin đang mở. Giữ token và cookie TRONG BỘ NHỚ, không in, không ghi file."""

    def __init__(self, token, cookies):
        self.token = token
        self.refresh = cookies.get('refreshToken')
        self.xsrf = cookies.get('XSRF-TOKEN')
        if not self.xsrf:
            # CsrfGuard của Nest chỉ so cookie với header (double-submit không
            # trạng thái), nên cặp tự sinh cũng qua. Thà vậy còn hơn bỏ dở với
            # một phiên không logout được.
            self.xsrf = secrets.token_hex(32)
            print('CẢNH BÁO: login không trả cookie XSRF-TOKEN; dùng cặp cookie/header tự sinh.', file=sys.stderr)

    def header(self):
        return {'Authorization': f'Bearer {self.token}', 'Cookie': f'XSRF-TOKEN={self.xsrf}',
                'x-xsrf-token': self.xsrf}

    def logout(self):
        """True khi Nest nhận logout. 401 (access token hết hạn sau 900 s) thì
        refresh MỘT lần rồi logout lại.

        Lỗi mạng (Nest chết hay mạng đứt đúng lúc logout) trả False chứ không
        ném: người gọi đang ở khối `finally` và phải in được dòng CẢNH BÁO
        "phiên admin CÒN trong Redis" — traceback ở đó vừa mất dòng cảnh báo
        vừa che lý do gốc (T4(b))."""
        try:
            return self._logout()
        except OSError as e:
            print(f'LỖI: logout thất bại (lỗi mạng): {e}', file=sys.stderr)
            return False

    def _logout(self):
        st, _, than = goi('POST', '/api/v1/auth/logout', headers=self.header())
        print(f'logout: {st}')
        if st == 401 and self.refresh:
            st, hdrs, than = goi('POST', '/api/v1/auth/refresh', headers={'Cookie': f'refreshToken={self.refresh}'})
            print(f'refresh: {st}')
            token = doc_json(than).get('data') if st in (200, 201) else None
            token = token.get('accessToken') if isinstance(token, dict) else None
            if not token:
                print(f'LỖI: refresh thất bại: {msg_cua(than)}', file=sys.stderr)
                return False
            cookies = cookie_tu(hdrs)
            self.token = token
            self.refresh = cookies.get('refreshToken', self.refresh)
            self.xsrf = cookies.get('XSRF-TOKEN', self.xsrf)
            st, _, than = goi('POST', '/api/v1/auth/logout', headers=self.header())
            print(f'logout: {st}')
        if st not in (200, 201):
            print(f'LỖI: logout thất bại: {msg_cua(than)}', file=sys.stderr)
            return False
        return True


def dem_view():
    """psql CHỈ ĐỌC trong container đang chạy. Trả True khi đếm được và mọi
    product deleted=0 đã có view. Thiếu docker hay không có quyền vào socket
    docker (OSError) cũng là "không đếm được", không phải traceback (T4(a))."""
    lenh = ['docker', 'exec', '-i', '-e', 'PGOPTIONS=-c default_transaction_read_only=on',
            os.environ.get('PG_CONTAINER') or 'flashsale_postgres',
            'psql', '-X', '-q', '-At', '-v', 'ON_ERROR_STOP=1',
            '-U', os.environ.get('PG_USER') or 'root', '-d', os.environ.get('PG_DB') or 'flashsale',
            '-c', "SELECT (SELECT count(*) FROM catalog.product_view) || ' ' || "
                  "(SELECT count(*) FROM catalog.products p WHERE p.deleted = 0 "
                  "AND NOT EXISTS (SELECT 1 FROM catalog.product_view v WHERE v.id = p.id))"]
    try:
        kq = subprocess.run(lenh, capture_output=True, text=True)
    except OSError as e:
        print(f'LỖI: không đếm được catalog.product_view: {e}', file=sys.stderr)
        return False
    phan = kq.stdout.split()
    if kq.returncode != 0 or len(phan) != 2 or not all(p.isdigit() for p in phan):
        print(f'LỖI: không đếm được catalog.product_view: {kq.stderr.strip() or kq.stdout.strip()}', file=sys.stderr)
        return False
    print(f'product_view: {phan[0]} dòng; product deleted=0 chưa có view: {phan[1]}')
    if phan[1] != '0':
        print(f'LỖI: còn {phan[1]} product deleted=0 chưa có view — rebuild chưa phủ hết.', file=sys.stderr)
        return False
    return True


def dung_khi_tin_hieu(signum, _frame):
    # SIGTERM và SIGHUP mặc định giết tiến trình mà không chạy finally: đổi
    # thành SystemExit để vẫn logout. SIGHUP là ca đóng terminal hay rớt SSH
    # giữa lượt — script giữ MỘT PHIÊN ADMIN trong 180–354 giây, bỏ lại là
    # phiên sống 7 ngày mà không một dòng cảnh báo nào (M2, M9).
    sys.exit(128 + signum)


for _sig in (signal.SIGTERM, signal.SIGHUP):
    signal.signal(_sig, dung_khi_tin_hieu)

# 2. Login. Sai thì dừng ngay: không có phiên nào để logout, và không thử lại.
st, hdrs, than = goi('POST', '/api/v1/auth/login', body={'email': email, 'password': mat_khau})
print(f'login: {st}')
data = doc_json(than).get('data') if st in (200, 201) else None
token = data.get('accessToken') if isinstance(data, dict) else None
if not token:
    print(f'LỖI: login thất bại: {msg_cua(than) if st not in (200, 201) else "response không có data.accessToken"}. '
          'KHÔNG thử lại (5 lần sai/email là khoá 15 phút).', file=sys.stderr)
    sys.exit(1)
phien = Phien(token, cookie_tu(hdrs))

# 3–4. Rebuild, rồi LUÔN logout.
ok = False
da_rebuild = False
try:
    bat_dau = time.monotonic()
    try:
        st, _, than = goi('POST', '/api/v1/admin/product-view/_rebuild-all',
                          body={'batchSize': batch} if batch is not None else {},
                          headers=phien.header(), cho=timeout)
    except (socket.timeout, TimeoutError):
        print(f'LỖI: quá REBUILD_TIMEOUT={timeout}s mà _rebuild-all chưa trả. Nest CÓ THỂ vẫn đang rebuild: '
              'đừng chạy lại ngay; theo dõi số dòng catalog.product_view, hoặc tăng REBUILD_TIMEOUT.', file=sys.stderr)
    except OSError as e:
        print(f'LỖI: mất kết nối khi chờ _rebuild-all: {e}', file=sys.stderr)
    else:
        giay = time.monotonic() - bat_dau
        kq = doc_json(than).get('data')
        if st == 201 and isinstance(kq, dict) and isinstance(kq.get('rebuilt'), int) and isinstance(kq.get('failed'), int):
            da_rebuild = True
            print(f'rebuild: {st} rebuilt={kq["rebuilt"]} failed={kq["failed"]} ({giay:.1f}s)')
            if kq['failed'] > 0:
                print(f'LỖI: failed={kq["failed"]} — xem log NestJS (dòng "rebuild failed for <id>").', file=sys.stderr)
            else:
                ok = True
        else:
            print(f'rebuild: {st} ({giay:.1f}s)')
            print(f'LỖI: _rebuild-all không trả 201 {{rebuilt, failed}}: {msg_cua(than)}', file=sys.stderr)
finally:
    if not phien.logout():
        ok = False
        print('CẢNH BÁO: phiên admin CÒN trong Redis tới khi hết TTL (7 ngày) — báo chủ dự án.', file=sys.stderr)

# 5. Đếm (chỉ đọc), khi Nest đã trả kết quả rebuild.
if da_rebuild and not dem_view():
    ok = False
sys.exit(0 if ok else 1)
PY

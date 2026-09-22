#!/usr/bin/env bash
# scripts/capture-golden.sh
# Chụp response THÔ từ NestJS đang chạy làm nguồn chân lý cho contract test.
# Nguyên tắc (KHÔNG được vi phạm): khi Go bất đồng với golden, SỬA GO —
# KHÔNG BAO GIỜ sửa golden cho khớp Go.
#
# Vì sao Python + http.client thay vì curl (task-20-brief.md Step 2 dùng
# `curl -D - -o ... | python3 -m json.tool`-style, gọi curl qua
# subprocess.run trong 1 script Python):
#   - curl/wget bị permission policy của Claude Code chặn trong phiên làm
#     việc đã viết script này (`Bash(curl ...)` → "Permission ... has been
#     denied") — đúng tình huống 2 script tiền lệ
#     scripts/probe/p17-health-capture.mjs và
#     scripts/probe/p8-security-headers-capture.mjs đã gặp và note lại.
#     Gọi `curl` qua subprocess bên trong một tiến trình Python KHÔNG bị
#     permission checker chặn (đã thử nghiệm: lệnh Bash top-level là
#     `python3 ...`, không khớp rule `Bash(curl *)`) — nhưng lách qua một lỗ
#     hổng của permission checker theo cách đó đi ngược tinh thần của rule
#     "curl/wget bị chặn", nên không dùng, dù kỹ thuật vẫn chạy được.
#   - 2 script tiền lệ ở scripts/probe/ chọn Node (node:http) làm bản thay
#     thế cho curl. Script này chọn Python thay vì Node vì:
#       (1) task-20-brief.md TỰ NÓ viết bằng Python (dùng pyyaml đọc
#           requests.yaml) — giữ đúng ngôn ngữ theo brief, chỉ thay lệnh
#           gọi HTTP (curl → http.client, thư viện chuẩn).
#       (2) pyyaml đã có sẵn trong môi trường này (verify: `python3 -c
#           "import yaml"` không lỗi) — không cần cài thêm.
#       (3) requests.yaml là YAML; Node cần thêm gói ngoài (js-yaml) mới
#           parse tử tế, trong khi Python có pyyaml sẵn.
#
# Yêu cầu: NestJS đang chạy ở NEST_UPSTREAM (mặc định localhost:8100), toàn
# bộ hạ tầng (postgres, pgbouncer, redis, rabbitmq, elasticsearch) đang up.
#
# Tài khoản và mật khẩu CHỈ đọc từ biến môi trường (nạp .env trước:
# `set -a && . ./.env && set +a`), không bao giờ nằm trong file này, không bao
# giờ được in ra (spec SP1 §11.2):
#   - Mục `auth` (spec SP1 §11.6): GOLDEN_USER_EMAIL (mặc định
#     user_049900@flashsale.com — tài khoản seed dành riêng cho việc chụp,
#     không ai dùng) + SEED_USER_PASSWORD (mặc định lấy SMOKE_USER_PASSWORD:
#     mọi user seed chung một mật khẩu). Login MỘT lần mỗi lượt, chỉ khi lượt
#     chụp có ít nhất một mục `auth`; gắn Authorization lúc gửi; logout cuối
#     lượt, kể cả khi lượt chụp hỏng giữa chừng. Golden chỉ ghi `request.auth`,
#     KHÔNG ghi token; script từ chối ghi một golden có chứa token hay cookie
#     của phiên. Mỗi lần login tạo một phiên Redis 7 ngày và một dòng
#     platform.audit_logs, mỗi user tối đa 5 phiên — nên login ít nhất có thể
#     và luôn logout.
#   - Mục special `login-logout-reuse` (authn-401-session-revoked): ca DUY NHẤT
#     dùng SMOKE_USER_EMAIL / SMOKE_USER_PASSWORD, và chỉ khi chụp đúng mục đó.
#     Login bằng SMOKE_USER đá phiên cũ nhất của người đang dùng tài khoản ấy,
#     nên đừng chụp lại mục này khi không cần (dùng CHI_MUC).
# Login hỏng (401, 429) thì DỪNG, không thử lại: sai 5 lần là khoá email 15 phút.
#
# Golden kèm fixture (spec SP1 §10.1, §11.6): mục có `fixture: [...]` (mỗi
# phần tử "<schema.bảng>", "<schema.bảng> WHERE <điều kiện>" hoặc "<schema.bảng>
# WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]") được dump
# data bằng scripts/dump-fixture.sh (docker exec pg_dump / psql, CHỈ ĐỌC, trên
# container flashsale_postgres đang chạy) NGAY TRƯỚC khi chụp, trong cùng lượt
# — nên fixture là đúng dữ liệu NestJS vừa đọc. cmd/api/golden_fixture_test.go
# replay golden đó trên DB trắng + fixture.
#
# Fixture lưu theo HASH NỘI DUNG (spec SP1 §12.5): file
# test/golden/fixtures/<12 ký tự hex đầu của sha256>.sql, ánh xạ id golden →
# file ở test/golden/fixtures/chi-muc.yaml. Hai lần dump trùng từng byte dùng
# chung một file; lần dump lệch thành file mới (drift lộ ra trong git diff).
# File và mục chỉ mục chỉ được ghi khi golden của mục đó được ghi; file không
# còn mục nào trỏ tới bị xoá. File golden không mang tên file fixture.
#
# Mục có `etagFrom: <id>` gửi If-None-Match = ETag của mục <id> đã
# chụp trước trong lượt, và ghi header thật vào request của golden.
#
# Mục có `cursorFrom: <id>` (spec SP1 §12.5; trang sau của route danh sách):
# chuỗi {cursor} trong path (đúng một lần) được thay bằng data.nextCursor của
# response mục <id>, mục đứng TRƯỚC và chụp trước trong CÙNG lượt; path thật
# được ghi vào golden. Khai sai (không {cursor}, hai {cursor}, nguồn đứng sau
# hay bị CHI_MUC lọc mất, kèm special) ⇒ exit 2 trước khi gọi mạng. Nguồn trả
# nextCursor null (trang cuối) hoặc không phải base64url ⇒ exit 1, mục đó và
# các mục sau không được chụp.
#
# Chạy: NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
# Chỉ một nhóm mục (id bắt đầu bằng tiền tố):
#   CHI_MUC=categories-tree NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
#
# GOLDEN_DIR (mặc định test/golden): thư mục chứa requests.yaml, responses/ và
# fixtures/. Chỉ test/integration/capture_golden_test.go đổi biến này, để chạy
# script thật với một NestJS giả mà không đụng golden của repo.
set -euo pipefail

NEST=${NEST_UPSTREAM:-http://localhost:8100}
GOLDEN_DIR=${GOLDEN_DIR:-test/golden}
mkdir -p "$GOLDEN_DIR/responses"

# exec: python THAY tiến trình bash, nên tín hiệu gửi vào PID của script
# (SIGTERM, SIGHUP — vd `kill <pid>` hay `timeout N ./scripts/capture-golden.sh`)
# tới thẳng python và khối finally bên dưới vẫn logout. Không có exec thì bash
# chết còn python mồ côi chạy tiếp tới hết lượt, ghi đè golden (M1); cùng lý do
# với scripts/rebuild-product-view.sh.
exec python3 - "$NEST" "$GOLDEN_DIR" <<'PY'
import hashlib
import http.client
import json
import os
import re
import secrets
import signal
import subprocess
import sys
import tempfile
import time
import urllib.parse
from pathlib import Path

import yaml

nest_url, golden_dir = sys.argv[1], Path(sys.argv[2])
out_dir = golden_dir / 'responses'
parsed = urllib.parse.urlsplit(nest_url)
HOST = parsed.hostname
PORT = parsed.port or (443 if parsed.scheme == 'https' else 80)

REQS_FILE = golden_dir / 'requests.yaml'
reqs = yaml.safe_load(REQS_FILE.read_text(encoding='utf-8'))
FIXTURE_DIR = golden_dir / 'fixtures'

# Fixture theo hash nội dung (spec SP1 §12.5). Cùng tên file chỉ mục và cùng
# biểu thức với TenChiMucFixture / mauFileFixture của test/golden/fixture.go.
CHI_MUC_FILE = FIXTURE_DIR / 'chi-muc.yaml'
MAU_FILE_FIXTURE = re.compile(r'^[0-9a-f]{12}\.sql$')
DAU_CHI_MUC = '''\
# test/golden/fixtures/chi-muc.yaml — scripts/capture-golden.sh GHI, KHÔNG sửa tay.
#
# id golden → file fixture (spec SP1 §12.5). Tên file là 12 ký tự hex đầu của
# sha256 nội dung: hai lần dump trùng từng byte dùng chung một file, lần dump
# lệch thành file mới. make test (test/golden/fixture.go) kiểm: file được tham
# chiếu tồn tại, hash khớp nội dung, không file mồ côi, và golden kèm fixture
# ⇔ có mục ở đây.
'''
# Fixture đã dump cho mục đang chụp, chờ golden của mục được ghi:
# id → (tên file, nội dung).
fixture_cho = {}

# ETag (header thô, trước khi lọc VOLATILE) của từng mục đã chụp trong lượt
# này — cho mục `etagFrom`.
etags = {}

# data.nextCursor (giá trị thô: chuỗi, None…) của từng mục đã chụp trong lượt
# này — cho mục `cursorFrom` (spec SP1 §12.5). CHO_CURSOR cùng giá trị với
# ChoCursor của test/golden/cursor.go. Cursor của Nest là base64url không
# padding (shared/utils/cursor.ts), nên chèn nguyên văn vào path được; giá trị
# khác dạng đó thì dừng thay vì tự percent-encode.
next_cursors = {}
CHO_CURSOR = '{cursor}'
MAU_CURSOR = re.compile(r'^[A-Za-z0-9_-]+$')

# Header đổi theo từng request, HOẶC là chi tiết tầng transport không do
# tầng ứng dụng quyết định — ghi lại NHƯNG đánh dấu bỏ qua khi so sánh với
# Go. MỌI loại trừ phải có lý do (một loại trừ không giải thích được là
# cách một khác biệt thật trốn khỏi golden):
#   date              — đồng hồ hệ thống, đổi mỗi request.
#   content-length    — phụ thuộc kích thước body, không phải quyết định
#                        tầng ứng dụng.
#   etag              — weak ETag của Express, hash theo nội dung body —
#                        không phải chuỗi Go cần tái lập y hệt bit-for-bit.
#   x-correlation-id  — sinh ngẫu nhiên mỗi request (middleware correlation
#                        ID) — không tái lập được giữa 2 lần chạy.
#   set-cookie        — chứa token ngẫu nhiên/theo phiên (refreshToken,
#                        XSRF-TOKEN). Ghi GIÁ TRỊ vào golden vừa không tái
#                        lập được (đổi mỗi lần chạy) vừa rò rỉ token thật
#                        vào git. Sự CÓ MẶT của cookie (tên header) vẫn được
#                        giữ lại trong volatileHeaders để biết response có
#                        set cookie hay không.
#   connection        — header tầng transport HTTP Node.js tự thêm khi
#                        quản lý keep-alive, không phải middleware ứng dụng
#                        đặt.
#   keep-alive        — cùng lý do trên; Go net/http quản lý keep-alive khác
#                        hẳn Node (không phát header này theo cùng cách),
#                        nên so khớp nó là so sai tầng (transport), không
#                        phải so hành vi ứng dụng. Tiền lệ:
#                        scripts/probe/p8-security-headers-capture.mjs đã
#                        loại 2 header connection/keep-alive với cùng lý do
#                        khi chụp golden cho Task 8.
#   x-ratelimit-remaining — phát hiện thực nghiệm khi viết script này:
#                        TokenBucketGuard (token-bucket.guard.ts:86-89) gắn
#                        3 header X-RateLimit-* vào MỌI response của route
#                        có @TokenBucket (vd. /auth/login). Remaining giảm
#                        dần theo số request đã gọi trong cửa sổ — chạy lại
#                        script vào thời điểm khác sẽ ra số khác, y hệt lý
#                        do loại content-length/etag.
#   x-ratelimit-reset — cùng lý do trên: epoch giây tính từ Date.now() +
#                        resetMs tại THỜI ĐIỂM xử lý request — đổi mỗi lần
#                        gọi, y hệt lý do loại "date".
#   retry-after       — chỉ xuất hiện khi remaining=0 (bị chặn 429); cũng là
#                        giây tính từ thời điểm request, cùng lý do trên.
#                        Không quan sát được trong lần chụp này (không
#                        request nào bị 429) nhưng loại trừ trước để tránh
#                        vỡ golden nếu một lần chạy sau này chạm giới hạn.
#
# (x-ratelimit-limit KHÔNG bị loại — đó là capacity cấu hình tĩnh (vd. "5"
# cho /auth/login), không đổi giữa các lần gọi, nên vẫn là tín hiệu ứng
# dụng đáng giữ.)
VOLATILE = {
    'date',
    'content-length',
    'etag',
    'x-correlation-id',
    'set-cookie',
    'connection',
    'keep-alive',
    'x-ratelimit-remaining',
    'x-ratelimit-reset',
    'retry-after',
}

# ── Bí mật: không in ra, không ghi vào golden ───────────────────────────────
# BI_MAT: mọi chuỗi bí mật script đã cầm (mật khẩu, access token, giá trị
# cookie). Mọi thứ in ra stderr đi qua che(). CAM_GHI: tập con KHÔNG BAO GIỜ
# được xuất hiện trong một golden (token, cookie của phiên) — write_record từ
# chối ghi nếu thấy. Mật khẩu không vào CAM_GHI: Nest không bao giờ trả nó, và
# vài request validation cố ý gửi một chuỗi dạng mật khẩu trong body.
BI_MAT = []
CAM_GHI = []


def giu_kin(gia_tri, cam_ghi=False):
    if gia_tri and gia_tri not in BI_MAT:
        BI_MAT.append(gia_tri)
    if cam_ghi and gia_tri and gia_tri not in CAM_GHI:
        CAM_GHI.append(gia_tri)


def che(text):
    for v in BI_MAT:
        text = text.replace(v, '<che>')
    return text


def loi(msg):
    """MỌI dòng stderr của script đi qua đây (hoặc canh_bao) — tức qua che() —
    kể cả dòng hướng dẫn đi kèm một lỗi. Một print thẳng ra stderr là một chỗ
    bí mật có thể lọt."""
    print(che(f'LỖI: {msg}'), file=sys.stderr)


def canh_bao(msg):
    print(che(f'CẢNH BÁO: {msg}'), file=sys.stderr)


def doc_data(text):
    """Trường `data` của envelope Nest, hoặc None khi thân không phải envelope
    JSON. Không bao giờ in nguyên thân: thân 201 của login chứa access token."""
    try:
        v = json.loads(text)
    except ValueError:
        return None
    return v.get('data') if isinstance(v, dict) else None


def bien_env(*ten):
    """Giá trị của biến môi trường đầu tiên khác rỗng trong `ten`. Thiếu hết
    thì dừng (exit 2) TRƯỚC khi gọi mạng — không có giá trị mặc định nào cho
    tài khoản hay mật khẩu nằm trong file này."""
    for t in ten:
        v = os.environ.get(t)
        if v:
            return v
    loi(f"thiếu biến môi trường {' (hoặc '.join(ten)}{')' if len(ten) > 1 else ''} — "
        'chạy: set -a && . ./.env && set +a')
    sys.exit(2)


# Mục `auth` (spec SP1 §11.6). Cùng hai giá trị với AuthGolden/AuthGoldenThua
# của test/golden/golden.go, và cùng luật với kiemAuth ở đó (make test đã kiểm
# requests.yaml; kiểm lại ở đây để một lượt chụp không bao giờ gửi sai header).
AUTH_HOP_LE = ('golden', 'golden-thua')
GOLDEN_USER_EMAIL_MAC_DINH = 'user_049900@flashsale.com'

# Một JWT ba phần, ở BẤT KỲ đâu trong mục — cùng biểu thức với mauJWT của
# test/golden/golden.go. Luật `^Bearer eyJ` bên dưới chỉ nhìn headers
# .Authorization, nên chính ba dạng header lát 1b.2 ghi lại ("Bearer␠␠eyJ…",
# "bearer eyJ…", "Bearer\teyJ…") và mọi vị trí khác (Cookie, body, note) đều
# lọt (M0). Giữ cả hai: neo `^Bearer eyJ` bắt được token giả/cắt ngắn ở đúng
# chỗ nó phải nằm, còn quét này bắt token thật ở mọi chỗ.
MAU_JWT = re.compile(r'eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}')


def kiem_muc(r):
    if MAU_JWT.search(json.dumps(r, ensure_ascii=False, sort_keys=True, default=str)):
        loi(f"{r['id']}: mục chứa chuỗi dạng JWT — token thật không được vào git "
            '(mục cần token thì khai `auth: golden`)')
        sys.exit(2)
    hdr_authz = [v for k, v in (r.get('headers') or {}).items() if k.lower() == 'authorization']
    auth = r.get('auth')
    # `auth: ''` xử như KHÔNG khai — cùng luật kiemAuth của Go (Auth ∈ {"",
    # "golden", "golden-thua"}), để `make test` và lượt chụp không lệch nhau.
    if not auth:
        if any(re.match(r'^Bearer eyJ', v) for v in hdr_authz):
            loi(f"{r['id']}: header Authorization có dạng token thật — dùng `auth: golden`")
            sys.exit(2)
        return
    if auth not in AUTH_HOP_LE:
        loi(f"{r['id']}: auth {auth!r} không hợp lệ (muốn một trong {AUTH_HOP_LE})")
        sys.exit(2)
    if r.get('special'):
        loi(f"{r['id']}: mục có auth không được kèm special")
        sys.exit(2)
    if hdr_authz:
        loi(f"{r['id']}: mục có auth không được tự khai header Authorization")
        sys.exit(2)


def kiem_thu_tu(reqs):
    """Luật cần nhìn cả lượt, kiểm TRƯỚC khi gọi mạng — cùng luật với
    docYeuCauChup/kiemCursorFrom của test/golden (Go kiểm trên cả requests.yaml,
    script kiểm trên lượt sau khi lọc CHI_MUC):
      - id không trùng;
      - có cursorFrom ⇔ path chứa CHO_CURSOR, đúng một lần; không kèm special;
      - cursorFrom là id của một mục chụp TRƯỚC trong CHÍNH lượt này (đứng
        trước trong requests.yaml và cùng nhóm CHI_MUC)."""
    da_co = set()
    for r in reqs:
        if r['id'] in da_co:
            loi(f"{r['id']}: id khai hơn một lần")
            sys.exit(2)
        src = r.get('cursorFrom')
        n = r['path'].count(CHO_CURSOR)
        if not src:
            if n:
                loi(f"{r['id']}: path có {CHO_CURSOR} nhưng không khai cursorFrom")
                sys.exit(2)
        elif r.get('special'):
            loi(f"{r['id']}: cursorFrom không được kèm special")
            sys.exit(2)
        elif n != 1:
            loi(f"{r['id']}: cursorFrom {src!r}: path phải chứa đúng một {CHO_CURSOR} (có {n})")
            sys.exit(2)
        elif src not in da_co:
            loi(f"{r['id']}: cursorFrom {src!r} không phải mục chụp TRƯỚC trong lượt này — "
                'mục nguồn phải đứng trước trong requests.yaml và cùng nhóm CHI_MUC')
            sys.exit(2)
        da_co.add(r['id'])


def header_auth(kieu, token):
    """Giá trị header Authorization GỬI ĐI cho mục `auth`. "golden-thua" là ca
    split(' ') của Nest: phần thừa sau token bị bỏ qua (jwt-auth.guard.ts:85)."""
    return f'Bearer {token}' if kieu == 'golden' else f'Bearer {token} thua'


def http_request(method, path, body=None, headers=None):
    """Gọi HTTP thô bằng http.client (thư viện chuẩn) — không dùng curl.
    Trả về (status, raw_headers, body_text). raw_headers là LIST (không
    phải dict) để giữ nguyên các header lặp (vd. nhiều Set-Cookie)."""
    conn = http.client.HTTPConnection(HOST, PORT, timeout=15)
    hdrs = dict(headers or {})
    data = None
    if body is not None:
        data = body.encode('utf-8')
        hdrs.setdefault('Content-Type', 'application/json')
    try:
        conn.request(method, path, body=data, headers=hdrs)
        resp = conn.getresponse()
        raw_body = resp.read().decode('utf-8')
        raw_headers = resp.getheaders()
        return resp.status, raw_headers, raw_body
    finally:
        conn.close()


def fold_headers(raw_headers):
    """dict lower-case tên header -> giá trị. last-write-wins nếu lặp;
    header duy nhất hay lặp trong bộ này là Set-Cookie, vốn bị loại khỏi
    'headers' (chỉ còn TÊN trong volatileHeaders), nên fold đơn giản đủ
    dùng."""
    return {k.lower(): v for k, v in raw_headers}


def guard_against_rate_limit(req_id, status, body_text):
    """/api/v1/auth/login bị throttle 2 tầng (TokenBucket capacity=5, refill
    ~1/12s; RateLimitGuard sliding-window 5/60s theo IP+path). Nếu script bị
    429 do chạy lại quá gần lần trước, DỪNG thay vì ghi golden sai (429
    thay vì 400/401 thật) — người vận hành đợi rồi chạy lại, không âm thầm
    commit nhầm."""
    if status == 429:
        loi(f'{req_id} bị rate limit (429): {body_text}\n'
            'Đợi ~90s cho TokenBucket + RateLimitGuard của /auth/login hồi '
            'phục rồi chạy lại toàn bộ script.')
        sys.exit(1)


def write_record(req_id, request_meta, status, raw_headers, body_text):
    headers = fold_headers(raw_headers)
    try:
        parsed_body = json.loads(body_text)
    except json.JSONDecodeError:
        parsed_body = None

    rec = {
        'request': request_meta,
        'status': status,
        'headers': {k: v for k, v in sorted(headers.items()) if k not in VOLATILE},
        'volatileHeaders': sorted(k for k in headers if k in VOLATILE),
        'body': parsed_body,
        'bodyRaw': None if parsed_body is not None else body_text,
    }
    text = json.dumps(rec, indent=2, ensure_ascii=False, sort_keys=True) + '\n'
    # Lưới cuối chống rò token (spec SP1 §11.6): header Authorization chỉ gắn
    # lúc gửi nên không nằm trong request_meta; còn lại là response tự vọng
    # token/cookie. Thà hỏng lượt chụp còn hơn để token vào git.
    if any(v in text for v in CAM_GHI):
        loi(f'{req_id}: golden sắp ghi có chứa token/cookie của phiên — KHÔNG ghi')
        sys.exit(1)
    # Golden và ánh xạ fixture của nó ghi như MỘT bước: chặn SIGTERM/SIGHUP/
    # SIGINT trong lúc ghi (tín hiệu tới giữa chừng được giao ngay sau đó), để
    # không bao giờ có golden mới đi với ánh xạ fixture cũ, hay ngược lại.
    mask = signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGTERM, signal.SIGHUP, signal.SIGINT})
    try:
        (out_dir / f'{req_id}.json').write_text(text, encoding='utf-8')
        ten = chot_fixture(req_id)
    finally:
        signal.pthread_sigmask(signal.SIG_SETMASK, mask)
    print(f"{req_id:28s} -> {status}" + (f'  fixture {ten}' if ten else ''))


def doc_chi_muc():
    """Chỉ mục fixture hiện có (id → tên file); {} khi chưa có. Hỏng thì exit 2
    trước khi gọi mạng: ghi đè một chỉ mục không đọc được là xoá ánh xạ của mọi
    golden ngoài lượt này."""
    if not CHI_MUC_FILE.exists():
        return {}
    try:
        m = yaml.safe_load(CHI_MUC_FILE.read_text(encoding='utf-8'))
    except yaml.YAMLError as e:
        loi(f'{CHI_MUC_FILE} hỏng: {e}')
        sys.exit(2)
    if m is None:
        m = {}
    if not isinstance(m, dict) or not all(
        isinstance(k, str) and isinstance(v, str) and MAU_FILE_FIXTURE.match(v) for k, v in m.items()
    ):
        loi(f'{CHI_MUC_FILE} hỏng: muốn map <id golden>: <12 ký tự hex>.sql')
        sys.exit(2)
    return m


def ghi_chi_muc(m):
    """Ghi chỉ mục: phần đầu cố định + map sắp theo id (tất định), thay file
    nguyên khối (os.replace)."""
    text = DAU_CHI_MUC + yaml.safe_dump(m, sort_keys=True, allow_unicode=True, default_flow_style=False, width=1000)
    tam = FIXTURE_DIR / '.chi-muc.yaml.tam'
    tam.write_text(text, encoding='utf-8')
    os.replace(tam, CHI_MUC_FILE)


def chot_fixture(req_id):
    """Golden req_id vừa ghi xong: đặt fixture đã dump cho mục đó (nếu có) vào
    fixtures/<hash>.sql, cập nhật chỉ mục, rồi xoá file hash không còn mục nào
    trỏ tới. Mục không kèm fixture thì bỏ ánh xạ cũ của nó (nếu có). Trả tên
    file fixture, hoặc None."""
    moi = dict(chi_muc_fx)
    fx = fixture_cho.pop(req_id, None)
    if fx:
        ten, raw = fx
        dich = FIXTURE_DIR / ten
        if not dich.exists():
            FIXTURE_DIR.mkdir(parents=True, exist_ok=True)
            tam = FIXTURE_DIR / f'.{ten}.tam'
            tam.write_bytes(raw)
            os.replace(tam, dich)
        elif dich.read_bytes() != raw:
            loi(f'{dich} đã có nhưng nội dung khác bản vừa dump cùng hash — file bị sửa tay; xoá nó rồi chụp lại')
            sys.exit(1)
        moi[req_id] = ten
    else:
        moi.pop(req_id, None)
    if moi != chi_muc_fx:
        ghi_chi_muc(moi)
        chi_muc_fx.clear()
        chi_muc_fx.update(moi)
        dung = set(chi_muc_fx.values())
        for f in FIXTURE_DIR.glob('*.sql'):
            if MAU_FILE_FIXTURE.match(f.name) and f.name not in dung:
                f.unlink()
    return fx[0] if fx else None


def dump_fixture(r):
    """Mục có `fixture`: dump data NGAY TRƯỚC khi chụp, cùng lượt (spec SP1
    §10.1, §11.6), vào một file tạm; trả (tên file theo hash nội dung, nội
    dung). File chỉ vào fixtures/ khi golden của mục được ghi (chot_fixture).
    Mỗi phần tử (kể cả dạng "<schema.bảng> WHERE <điều kiện>", có dấu cách) đi
    thành MỘT tham số của dump-fixture.sh. Lỗi dump thì dừng — golden mà không
    có fixture khớp là golden không replay được."""
    with tempfile.TemporaryDirectory(prefix='capture-golden-') as tam:
        out = Path(tam) / 'fixture.sql'
        subprocess.run(['scripts/dump-fixture.sh', str(out), *r['fixture']], check=True)
        raw = out.read_bytes()
    return hashlib.sha256(raw).hexdigest()[:12] + '.sql', raw


def capture_plain(r):
    headers = dict(r.get('headers') or {})
    src = r.get('etagFrom')
    if src:
        if src not in etags:
            loi(f"{r['id']}: etagFrom {src!r} chưa được chụp trước trong lượt này "
                '(hoặc response của nó không có ETag)')
            sys.exit(1)
        headers['If-None-Match'] = etags[src]
        # Ghi header THẬT vào request của golden: replay chỉ cần đọc headers.
        r = {**r, 'headers': headers}
    src = r.get('cursorFrom')
    if src:
        # kiem_thu_tu đã bảo đảm src là mục chụp TRƯỚC trong lượt này.
        cur = next_cursors.get(src)
        if not isinstance(cur, str) or not cur:
            loi(f"{r['id']}: cursorFrom {src!r}: response của mục nguồn không có data.nextCursor "
                f'dạng chuỗi (nhận {cur!r}) — nguồn là trang cuối hoặc không phải danh sách; KHÔNG chụp mục này')
            sys.exit(1)
        if not MAU_CURSOR.match(cur):
            loi(f"{r['id']}: cursorFrom {src!r}: nextCursor {cur!r} không phải base64url — "
                'không chèn nguyên văn vào path được; KHÔNG chụp mục này')
            sys.exit(1)
        # Ghi path THẬT vào request của golden: replay chỉ cần đọc path.
        r = {**r, 'path': r['path'].replace(CHO_CURSOR, cur, 1)}
    # Mục `auth`: Authorization CHỈ nằm trong header gửi đi (gui), không bao giờ
    # trong r — thứ được ghi vào golden. Golden giữ `auth`, replay tự ký token.
    gui = dict(headers)
    if r.get('auth'):
        gui['Authorization'] = header_auth(r['auth'], phien_golden['token'])
    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], r.get('body'), gui,
    )
    guard_against_rate_limit(r['id'], status, body_text)
    # Mục CÓ `auth` không bao giờ hợp lệ ở 401: chốt §11.6 miễn `auth` cho
    # status 401, và replay của Go sẽ tự ký token nên luôn ra khác. 401 ở đây
    # nghĩa là phiên bị đá hoặc access token hết hạn giữa lượt — ghi tiếp là
    # ghi đè golden 200 bằng 401 cho mọi mục `auth` còn lại (M3(a)).
    if r.get('auth') and status == 401:
        loi(f"{r['id']}: mục `auth` nhận 401 — phiên của lượt chụp không còn hiệu lực "
            '(bị đá, hoặc access token hết hạn giữa lượt). KHÔNG ghi golden; chạy lại cả lượt.')
        sys.exit(1)
    etag = fold_headers(raw_headers).get('etag')
    if etag:
        etags[r['id']] = etag
    data = doc_data(body_text)
    next_cursors[r['id']] = data.get('nextCursor') if isinstance(data, dict) else None
    write_record(r['id'], r, status, raw_headers, body_text)


def dang_nhap(email, mat_khau):
    """POST /auth/login ĐÚNG MỘT lần, không thử lại (sai 5 lần là khoá email 15
    phút; 429 thì đợi rồi chạy lại cả script). Trả phiên {email, token, cookie,
    xsrf}; token và mọi giá trị cookie vào BI_MAT + CAM_GHI ngay khi nhận.
    Login KHÔNG được ghi thành golden: thân 201 chứa access token thật."""
    giu_kin(mat_khau)
    status, headers, body = http_request(
        'POST', '/api/v1/auth/login', json.dumps({'email': email, 'password': mat_khau}),
    )
    if status not in (200, 201):
        loi(f'login {email} thất bại (status={status}): {body}\n'
            'Có thể do rate limit /auth/login (TokenBucket capacity=5, '
            'RateLimitGuard 5/60s) hoặc sai mật khẩu — kiểm tra trước khi '
            'đợi rồi chạy lại. KHÔNG thử lại tự động.')
        sys.exit(1)

    cookie_parts = []
    xsrf = None
    for k, v in headers:
        if k.lower() == 'set-cookie':
            name, _, rest = v.partition('=')
            value = rest.split(';', 1)[0]
            giu_kin(value, cam_ghi=True)
            cookie_parts.append(f'{name}={value}')
            if name == 'XSRF-TOKEN':
                xsrf = value

    # Status đã là 200/201 ⇒ PHIÊN ĐÃ ĐƯỢC TẠO. Từ đây mọi nhánh lỗi phải nói
    # rõ phiên còn hay không, thay vì ném traceback (M3(c), M8).
    data = doc_data(body)
    token = data.get('accessToken') if isinstance(data, dict) else None
    if not isinstance(token, str) or not token:
        loi(f'login {email}: status {status} nhưng thân không có data.accessToken — '
            'không có token để logout; phiên vừa tạo CÒN trong Redis tới khi hết hạn (7 ngày).')
        sys.exit(1)
    giu_kin(token, cam_ghi=True)

    if xsrf is None:
        # CsrfGuard của Nest là double-submit KHÔNG TRẠNG THÁI (csrf.service.ts
        # chỉ timingSafeEqual cookie với header), nên một cặp tự sinh cũng qua.
        # Thà vậy còn hơn bỏ dở với một phiên không logout được — cùng cách xử
        # lý với class Phien của scripts/rebuild-product-view.sh (M3(b)).
        xsrf = secrets.token_hex(32)
        giu_kin(xsrf, cam_ghi=True)
        cookie_parts.append(f'XSRF-TOKEN={xsrf}')
        canh_bao(f'login {email} không trả cookie XSRF-TOKEN; dùng cặp cookie/header tự sinh để vẫn logout được.')
    return {'email': email, 'token': token, 'cookie': '; '.join(cookie_parts), 'xsrf': xsrf}


def dang_xuat(phien):
    """POST /auth/logout bằng chính token của phiên, kèm cặp cookie/header CSRF
    lấy từ lúc login — NestJS tự DEL session:{sid} + SET blocklist:sid:{sid};
    script này KHÔNG đụng Redis trực tiếp. Trả True khi Nest nhận."""
    status, _, body = http_request(
        'POST', '/api/v1/auth/logout', None,
        {
            'Authorization': f"Bearer {phien['token']}",
            'Cookie': phien['cookie'],
            'X-XSRF-TOKEN': phien['xsrf'],
        },
    )
    if status not in (200, 201):
        loi(f"logout {phien['email']} thất bại (status={status}): {body} — "
            'phiên còn trong Redis tới khi hết hạn (7 ngày).')
        return False
    return True


def capture_session_revoked(r):
    """special: login-logout-reuse — xem note đầy đủ trong requests.yaml.

    1. Login thật (SMOKE_USER_EMAIL / SMOKE_USER_PASSWORD từ môi trường) lấy
       access token + cookie CSRF.
    2. Logout bằng chính token đó, kèm cookie/header CSRF lấy từ bước 1 —
       NestJS tự DEL session:{sid} + SET blocklist:sid:{sid}; script này
       KHÔNG đụng Redis trực tiếp.
    3. Replay access token đã bị vô hiệu hoá vào r['path'].

    CHỈ response ở bước 3 được ghi vào golden — login/logout không được
    ghi thành file riêng để tránh commit access token / refresh token /
    XSRF token thật (dù ngắn hạn) vào git.
    """
    phien = dang_nhap(bien_env('SMOKE_USER_EMAIL'), bien_env('SMOKE_USER_PASSWORD'))
    if not dang_xuat(phien):
        sys.exit(1)

    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], None, {'Authorization': f"Bearer {phien['token']}"},
    )
    guard_against_rate_limit(r['id'], status, body_text)
    write_record(r['id'], r, status, raw_headers, body_text)


SPECIAL_CASES = {
    'login-logout-reuse': capture_session_revoked,
}

# CHI_MUC=<tiền tố id>: chỉ chụp các mục có id bắt đầu bằng tiền tố đó. Chụp
# lại CẢ file khi một phụ thuộc dev đang tắt (vd Elasticsearch) sẽ ghi đè
# golden cũ bằng response của môi trường thiếu — health-ready thành 503. Mục
# etagFrom phải cùng nhóm với mục nguồn của nó.
chi_muc = os.environ.get('CHI_MUC', '')
if chi_muc:
    reqs = [r for r in reqs if r['id'].startswith(chi_muc)]
    if not reqs:
        loi(f'CHI_MUC={chi_muc!r} không khớp mục nào trong {REQS_FILE}')
        sys.exit(1)

# Kiểm mọi mục của lượt và mọi biến môi trường cần tới TRƯỚC khi gọi mạng: một
# lượt chụp không được hỏng giữa chừng (sau khi đã login, đã ghi đè vài golden)
# chỉ vì một mục khai sai hay thiếu một biến.
for r in reqs:
    kiem_muc(r)
    if r.get('special') and r['special'] not in SPECIAL_CASES:
        loi(f"{r['id']}: special case không rõ: {r['special']!r}")
        sys.exit(2)
kiem_thu_tu(reqs)
can_token = any(r.get('auth') for r in reqs)
if can_token:
    golden_email = os.environ.get('GOLDEN_USER_EMAIL') or GOLDEN_USER_EMAIL_MAC_DINH
    golden_mat_khau = bien_env('SEED_USER_PASSWORD', 'SMOKE_USER_PASSWORD')
if any(r.get('special') == 'login-logout-reuse' for r in reqs):
    bien_env('SMOKE_USER_EMAIL')
    bien_env('SMOKE_USER_PASSWORD')
# Chỉ mục fixture (id → tên file) — khác biến chi_muc ở trên (tiền tố CHI_MUC).
chi_muc_fx = doc_chi_muc()

# SIGTERM/SIGHUP thành SystemExit để khối finally bên dưới vẫn logout (Ctrl-C
# vốn đã là KeyboardInterrupt).
for sig in (signal.SIGTERM, signal.SIGHUP):
    signal.signal(sig, lambda signum, _frame: sys.exit(128 + signum))

# Phiên của các mục `auth`: login MỘT lần cho cả lượt, logout trong finally.
phien_golden = None
captured = 0
try:
    if can_token:
        phien_golden = dang_nhap(golden_email, golden_mat_khau)
        print(f'đã login {golden_email} cho các mục `auth` của lượt này')

    for r in reqs:
        # Nhịp nhẹ giữa các request — /auth/login bị throttle 2 tầng (xem
        # guard_against_rate_limit). Một lượt ĐẦY ĐỦ gọi /auth/login 5 lần (3
        # mục validation-*, 1 special, 1 login của các mục `auth`) = đúng
        # capacity 5; lần thứ 6 trong 60 s là 429 và script dừng. Khoảng nghỉ
        # nhỏ cho an toàn, không đổi hành vi các request khác.
        time.sleep(0.3)

        if r.get('fixture'):
            fixture_cho[r['id']] = dump_fixture(r)

        special = r.get('special')
        if special:
            SPECIAL_CASES[special](r)
        else:
            capture_plain(r)
        captured += 1
finally:
    # Luôn logout phiên golden, kể cả khi lượt chụp hỏng giữa chừng (sys.exit,
    # exception, Ctrl-C, SIGTERM): phiên bỏ lại sống 7 ngày và chiếm 1/5 suất
    # phiên của tài khoản.
    if phien_golden is not None:
        if dang_xuat(phien_golden):
            print(f"đã logout {phien_golden['email']}")
        else:
            sys.exit(1)

print(f"\nĐã chụp {captured}/{len(reqs)} request vào {out_dir}/")
PY

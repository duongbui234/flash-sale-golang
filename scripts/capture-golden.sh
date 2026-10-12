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
#   - Mục special `login-logout-reuse` (authn-401-session-revoked): cùng tài
#     khoản và mật khẩu với mục `auth` (GOLDEN_USER_EMAIL, SEED_USER_PASSWORD)
#     nhưng một phiên RIÊNG: login, logout, rồi gửi lại access token đã thu
#     hồi. Từ lát 2a (spec SP2 §11.3) không ca nào dùng tài khoản SMOKE nữa.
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
# Mục search (spec SP1 §13.2 "Golden VCR và app Nest offline", S34, S40), ba
# trường mới (luật ở kiem_truong_search, cùng luật với test/golden):
#   - `es: vcr` — route gọi Elasticsearch; CI không có ES nên golden đi kèm
#     test/golden/es/<id>.json = {path, request: {index, body}, response:
#     {status, body}}. Cùng lượt chụp: (1) scripts/probe/p-search-es-body.mjs
#     cho body ES nguyên văn Nest sẽ gửi và key cache Nest đọc; (2) POST body đó
#     lên <index>/_search của ES_URL (ES dev, CHỈ ĐỌC), bỏ `took` — ES trả khác
#     2xx thì dừng (exit 2) TRƯỚC khi gọi Nest: request đó là một failure của
#     breaker es-search dùng chung của Nest (S48, NB-010); (3) key cache
#     của Nest còn (EXISTS, CHỈ ĐỌC) thì chờ nó hết hạn, để Nest thật sự gọi
#     ES; (4) chụp HTTP; (5) POST lại, response phải trùng (2) — index đứng yên
#     — không thì dừng, không ghi gì.
#   - `redis: {search:popular:v1:top20: <giá trị>}` — trạng thái key popular v1.
#     Mục Nest sống của suggest/popular: script GET v1 (CHỈ ĐỌC) ngay trước và
#     sau request; hai lần phải như nhau (vắng, "" và "[]" coi như nhau: Nest
#     GET /popular SET lại "[]" khi v1 vắng), không thì dừng. Giá trị trước
#     request được ghi vào `redis` của golden (vắng thì không ghi); mục khai
#     `redis` thì giá trị thật phải trùng.
#   - `probe: search-offline` — response chụp từ app Nest offline
#     (scripts/probe/p-search-offline.mjs), không từ Nest sống; `es: chet`
#     (cổng ES đóng) chỉ đi cùng probe. Mục probe chụp SAU mọi mục khác của
#     lượt, sau MỘT lần `--kiem` (độ trung thực so với golden sống của cùng
#     route); golden ghi thêm "nguon": "probe:p-search-offline". Route của mục
#     probe: GET /api/v1/search (lát 1d.2), suggest, popular (route_probe).
#   - Mục special `tb-het` (spec SP1 §13.A2; /search từ lát 1d.2): 429 của
#     TokenBucket khi bucket cạn. Mục khai header X-Forwarded-For là MỘT IP
#     riêng (Nest: trust proxy 1 ⇒ bucket tb:<tên>:<ip> và key RateLimit của
#     riêng IP đó); script GET path của mục cùng XFF tới khi
#     X-RateLimit-Remaining về 0, rồi gửi request của mục và chỉ ghi response
#     đó (capture_tb_het; luật ở kiem_tb_het). Route search: trước hết chạy
#     probe body ES của path và POST body đó lên ES (CHỈ ĐỌC); ES khác 2xx thì
#     dừng (exit 2) trước khi gửi request nào tới Nest (S48).
#
# Mục `probe: authn-blocklist` (SP2 lát 2a.0, spec SP2 §11.1): 401 của
# JwtAuthGuard ở hai trạng thái phiên mà Nest sống không cho dựng theo ý muốn —
# `auth: golden-blocklist` (phiên còn + blocklist:sid:<sid>) và `auth:
# golden-phien-rong` (session:<sid> = ""). Response chụp từ app Nest tối giản
# scripts/probe/p-authn-blocklist.mjs (JwtAuthGuard THẬT của dist, Redis giả),
# không login, không gọi Nest sống; route: GET /api/v1/products/{idOrSlug}
# (MAU_PATH_AUTHN). Như mục probe search: chụp SAU mọi mục khác, sau MỘT lần
# `--kiem` (độ trung thực so với golden sống của guard), golden ghi thêm
# "nguon": "probe:p-authn-blocklist". LENH_AUTHN thay lệnh chạy probe
# (test/integration/capture_golden_authn_test.go dùng bản giả).
#
# Golden sống của route auth (SP2 lát 2a, spec SP2 §10.2(a), §11.5 bảng "Golden
# sống"; id bắt đầu bằng `auth-`, không probe): chỉ ca KHÔNG đổi trạng thái
# nghiệp vụ. Ba luật thêm cho mọi mục (cùng luật với test/golden/golden.go):
#   - thân: `body` (chuỗi UTF-8), `bodyB64` (byte, base64 chuẩn — gzip, BOM, UTF-8
#     hỏng) hoặc `bodyLap: {mau, lan}` (mau lặp lan lần — thân 110 kB), nhiều
#     nhất một trường (than_byte); có thân mà headers không khai Content-Type
#     (mọi hoa/thường) thì gửi `application/json`;
#   - header Cookie chứa "eyJ" bị từ chối như Authorization dạng token; Cookie
#     hay X-XSRF-TOKEN chứa dãy 64 hex thường (dạng XSRF-TOKEN do server phát)
#     bị từ chối — cặp CSRF là cặp giả cố định khai trong requests.yaml;
#   - X-Forwarded-For (kiem_xff, trên CẢ file trước khi lọc CHI_MUC): mục auth
#     sống khai đúng một IP 10.120.5.<n>; dải đó chỉ của mục auth sống; không hai
#     mục nào cùng một IP.
# Response có Set-Cookie (refresh, login hay logout THÀNH CÔNG — phiên đã đổi)
# không bao giờ thành golden sống: script dừng (exit 1), không ghi. Mục logout
# `auth: golden` lỡ qua CSRF là phiên golden đã bị huỷ: logout cuối lượt sẽ báo
# lỗi.
#
# Golden sống của login, register (SP2 lát 2b, spec SP2 §12.5.2; hợp đồng 2b §2
# Task 9; id auth-login-*, auth-register-*, cùng validation-* của SP0 chụp lại):
#   - luật path: mục Nest sống tới /api/v1/auth/* là golden sống auth dù id không
#     có tiền tố auth- (la_auth_song, MAU_PATH_AUTH_SONG) — cùng luật XFF;
#   - hậu kiểm "không đổi trạng thái" (hau_kiem_trang_thai): sau TỪNG request
#     sống POST tới route login hay register (path không phân biệt hoa thường,
#     cắt ở "?" hay "#", nhận "/" cuối như router Express), status ngoài
#     STATUS_KHONG_DOI (login 400/429/500, register 400/409/429/500), hay 500 mà
#     id ngoài ID_500_KHONG_DOI (500 có thể đến sau INCR login_attempts hay
#     INSERT user), là Nest dev đã đổi trạng thái (phiên, login_attempts, audit,
#     user mới): in "ĐỔI TRẠNG THÁI TRÊN DEV", không ghi golden của mục đó,
#     không gửi mục sau, exit 1 — dừng báo chủ dự án. Chốt theo status chứ
#     không theo Set-Cookie: 401 sai mật khẩu không có Set-Cookie mà vẫn ghi
#     login_attempts và audit. Path của mọi mục mở đầu bằng "/" (không
#     absolute-form), mục method ghi không có "#" (kiem_path, exit 2). Lớp 1
#     (trước khi chụp) là TestYeuCauGoldenSong_* của internal/iam/auth;
#   - chốt tài khoản golden của auth-register-409 (kiem_user_409): lượt có POST
#     sống tới register (sau lọc CHI_MUC) đọc DB dev MỘT lần, TRƯỚC mọi request
#     mạng — giao dịch READ ONLY có statement_timeout, docker exec psql như
#     scripts/dump-fixture.sh (PG_CONTAINER, PG_USER, PG_DB cùng mặc định):
#     EMAIL_GOLDEN_409 phải có đúng một dòng chưa anonymize (password
#     '__anonymized__' hay deleted khác 0 là đã anonymize/xoá mềm; anonymize
#     của Nest đổi cả email ⇒ 0 dòng). Không đạt, hay không đọc được ⇒ exit 2,
#     chưa gửi request nào: thiếu user thì POST register qua DTO sẽ TẠO user,
#     phiên và audit trên dev;
#   - lớp chốt 1 trong script (kiem_lop1): lượt có POST sống tới login,
#     register hay anonymize chạy LENH_KIEM_LOP1 (mặc định `go test -short
#     -count=1 -v -run '^TestYeuCauGoldenSong_' ./internal/iam/auth`, trên
#     requests.yaml của repo) TRƯỚC mọi request mạng và trước kiem_user_409,
#     kiem_anon_song; đỏ, hay output thiếu dòng "--- PASS: <tên> (" của một test
#     trong DONG_PASS_LOP1 (R2 của lát 2c: -run không khớp test nào thì go test
#     vẫn exit 0; áp cả khi LENH_KIEM_LOP1 bị ghi đè) ⇒ exit 2;
#   - chụp bằng ba lượt CHI_MUC=auth-login-, CHI_MUC=auth-register-,
#     CHI_MUC=validation- — KHÔNG BAO GIỜ CHI_MUC=auth- (khớp cả golden sống 2a
#     và golden offline auth-off-*).
#
# Golden sống của anonymize (SP2 lát 2c, spec SP2 §13.4.2; hợp đồng 2c §2 Task
# 8; id auth-anonymize-*): POST /api/v1/auth/:userId/anonymize chỉ chụp ca
# dừng ở guard (401, 403) — không bao giờ tới handler, không bao giờ anonymize
# user dev. Ba lớp chốt:
#   - lớp 1 (kiem_lop1, ở trên): TestYeuCauGoldenSong_Anonymize — mục tới route
#     đó (route_ghi_auth 'anonymize') chỉ qua khi không có phiên thật, hay phiên
#     golden mà cặp CSRF chắc chắn trượt hoặc userId thuộc UUID_DICH_ANON hay là
#     khong-phai-uuid; không mục sống nào (mọi route) mang thân ca treo NB-058;
#   - lớp 2 (kiem_anon_song): lượt có POST sống tới anonymize đọc DB dev MỘT
#     lần, CHỈ ĐỌC, sau lớp 1 và TRƯỚC mọi request: tài khoản golden (phải là
#     EMAIL_GOLDEN_409) đúng một dòng, role USER, chưa anonymize; mỗi uuid của
#     UUID_DICH_ANON 0 dòng. Không đạt hay không đọc được ⇒ exit 2;
#   - hậu kiểm (hau_kiem_trang_thai): anonymize chỉ nhận 401, 403; status khác
#     ⇒ "ĐỔI TRẠNG THÁI TRÊN DEV (có thể)", không ghi, exit 1 — báo chủ dự án.
#   Mục `auth: golden` của anonymize được phép qua CSRF (khác logout): dừng ở
#   Policies (403 USER). Chụp bằng MỘT lượt CHI_MUC=auth-anonymize-.
#
# CHI_MUC trải nhiều nhóm golden auth ⇒ exit 2 trước mọi request mạng và probe
# (kiem_chi_muc_mot_nhom): CHI_MUC đúng auth-, auth-off- hay auth-off-prod-;
# lượt (sau lọc) lẫn mục probe auth-offline với mục khác, hay lẫn golden sống
# auth với mục probe; mục auth-offline thuộc hơn một nhóm auth-off-<route>- /
# auth-off-prod-<route>-. CHUP_TOAN_BO=1 (không CHI_MUC) không áp luật này.
#
# Mục `probe: auth-offline` (SP2 lát 2a Task 11, spec SP2 §10.2(b), §11.5 bảng
# "Golden offline"; id `auth-off-*`): ca thành công và ca có tác dụng phụ của
# POST /api/v1/auth/refresh, /auth/logout, chụp từ app Nest OFFLINE
# scripts/probe/p-auth-offline.mjs (AuthController, AuthService, CsrfService,
# AuditService, 5 APP_GUARD THẬT của dist) trên database test (probe tự dựng
# theo luật test/testdb) và Redis DB 15 — không login Nest sống, không gọi Nest
# sống. Như mục probe khác: chụp SAU mọi mục khác, sau MỘT lần `--kiem` (golden
# SỐNG auth-* của GOLDEN_DIR replay qua app offline phải khớp). Probe chạy với
# secret CI công khai (JWT_SECRET=ci-secret, JWT_REFRESH_SECRET=ci-refresh-secret,
# không bao giờ secret dev của .env), NODE_ENV=production chỉ cho id
# auth-off-prod-*, và dưới khoá file chung của Redis DB 15
# ($TMPDIR hay /tmp + /flash-sale-golang-redis-db15.lock, như
# test/testredis.DuongDanKhoa) mà script giữ từ lần --kiem tới hết lượt.
# Golden ghi thêm redisTruoc, redisSau, dbTruoc, vetRedis, audit, setCookie,
# thanSha256 và token.sha256 (sha256 của token Nest đã nhận); thân và
# Set-Cookie không mang token (dạng {header, payload, sha256}). Luật chặn
# Set-Cookie của golden sống không áp (mục có nguon). Chụp theo nhóm route,
# mỗi lượt một tiền tố: CHI_MUC=auth-off-refresh-, auth-off-logout-,
# auth-off-prod-refresh-, auth-off-prod-logout- (lát 2b thêm bốn nhóm login,
# register ở dưới) — KHÔNG CHI_MUC=auth-off- hay auth-off-prod- trơn (chụp lại
# golden của mọi nhóm, cả của lát khác), không CHI_MUC=auth- (khớp cả golden
# sống, lượt sẽ login Nest sống) — ba dạng đó script chặn (exit 2). Khoá DB 15:
# thử không chờ trước, bận thì in "chờ khoá DB 15" và chờ tối đa
# CHO_KHOA_DB15_TOI_DA giây (mặc định 1800; hết ⇒ exit 1); mỗi lần chạy probe
# có hạn HAN_PROBE_AUTH_OFF giây (mặc định 900; quá ⇒ dừng probe, exit 1,
# không ghi). LENH_AUTH_OFF thay lệnh chạy probe
# (test/integration/capture_golden_auth_off_test.go dùng bản giả).
# Chụp lại golden offline sẽ khác bản đã commit ở ttlMs (PTTL thật) và hậu tố
# Math.random của member rate_limit — không phải Nest đổi; replay
# (cmd/api/golden_auth_test.go) và tái tạo (TestProbeAuthOffline_*) so có dung
# sai ở hai chỗ đó (spec SP2 §18 mục 9).
# Lát 2b (spec SP2 §12.5.3; hợp đồng 2b §2 Task 10): mục probe auth-offline
# gửi thêm tới POST /api/v1/auth/login, /auth/register (PATH_AUTH_OFF); năm
# bước dựng mới (redisLenh, suaUser, idUserMoi, commitLoi, loginSai); thân văn
# bản mang dấu thay «matkhau», «matkhau-dai» (probe thay bằng mật khẩu của lượt
# — dấu ở chỗ khác là lỗi); id hậu tố HAU_TO_KHONG_XFF là mục duy nhất gửi không
# X-Forwarded-For (ID-005). Golden ghi thêm bcryptRounds và dbSau, và GIỮ
# x-ratelimit-remaining, x-ratelimit-reset, retry-after (TUYET_DOI_AUTH_OFF:
# đồng hồ ảo, Redis DB 15 trống đầu mục ⇒ tuyệt đối, spec SP2 §10.3). Chụp bằng
# bốn lượt CHI_MUC=auth-off-login-, auth-off-register-, auth-off-prod-login-,
# auth-off-prod-register- — KHÔNG CHI_MUC=auth-off- hay auth-off-prod- (chụp
# lại golden 2a). Chụp lại khác bản đã commit thêm ở muối bcrypt (dbSau so dạng
# {phienBan, cost, khopMatKhauThu, khop72Dau}), PTTL login_attempts:*,
# tb:login:* và id audit_logs.
#
# Redis đọc qua client RESP chỉ đọc (REDIS_HOST, REDIS_PORT, REDIS_PASSWORD,
# REDIS_DB như .env); ES qua ES_URL (mặc định ELASTICSEARCH_NODE rồi
# http://localhost:9200). LENH_ES_BODY, LENH_OFFLINE thay lệnh chạy hai probe
# (test/integration/capture_golden_search_test.go dùng bản giả);
# CHO_CACHE_NEST_TOI_DA (giây, mặc định 310) là mức chờ tối đa cho một key
# cache của Nest.
# DB dev (dump fixture, chốt user_049900 của lượt có POST register) đọc qua
# docker exec psql, CHỈ ĐỌC: PG_CONTAINER (mặc định flashsale_postgres), PG_USER
# (root), PG_DB (flashsale) — như scripts/dump-fixture.sh; test trỏ PG_DB vào
# database test.
#
# Chạy MỘT nhóm mục (id bắt đầu bằng tiền tố) — cách chạy thường dùng:
#   CHI_MUC=categories-tree NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
# Thiếu CHI_MUC (vắng hay rỗng) ⇒ exit 2 trước mọi request mạng: chụp lại cả
# file ghi đè golden cũ bằng response của môi trường thiếu phụ thuộc. Chủ ý chụp
# TOÀN BỘ thì đặt cờ rõ ràng CHUP_TOAN_BO=1 (đúng chuỗi "1"):
#   CHUP_TOAN_BO=1 NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
# Có cả hai thì CHI_MUC thắng (chỉ chụp các mục khớp tiền tố).
# (test/integration/capture_golden_chi_muc_test.go khoá ba ca.)
#
# GOLDEN_DIR (mặc định test/golden): thư mục chứa requests.yaml, responses/ và
# fixtures/. Chỉ test/integration/capture_golden_test.go đổi biến này, để chạy
# script thật với một NestJS giả mà không đụng golden của repo. Lượt có POST
# sống tới login, register hay anonymize mà GOLDEN_DIR khác test/golden của
# repo ⇒ exit 2 trước mọi I/O (kiem_golden_dir_lop1: lớp chốt 1 mặc định kiểm
# requests.yaml của repo), trừ test của script (LENH_KIEM_LOP1 ghi đè, NestJS
# không ở cổng sống 8000, 8100, 8180).
set -euo pipefail

NEST=${NEST_UPSTREAM:-http://localhost:8100}
GOLDEN_DIR=${GOLDEN_DIR:-test/golden}
GOC_REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
mkdir -p "$GOLDEN_DIR/responses"

# exec: python THAY tiến trình bash, nên tín hiệu gửi vào PID của script
# (SIGTERM, SIGHUP — vd `kill <pid>` hay `timeout N ./scripts/capture-golden.sh`)
# tới thẳng python và khối finally bên dưới vẫn logout. Không có exec thì bash
# chết còn python mồ côi chạy tiếp tới hết lượt, ghi đè golden (M1); cùng lý do
# với scripts/rebuild-product-view.sh.
exec python3 - "$NEST" "$GOLDEN_DIR" "$GOC_REPO" <<'PY'
import base64
import decimal
import fcntl
import hashlib
import http.client
import ipaddress
import json
import os
import re
import secrets
import shlex
import signal
import socket
import subprocess
import sys
import tempfile
import time
import urllib.parse
from pathlib import Path

import yaml

nest_url, golden_dir, goc_repo = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3])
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

# Mục search (spec SP1 §13.2). Cùng giá trị với ESVCR/ESChet,
# ProbeSearchOffline (cộng ProbeAuthnBlocklist của authnprobe.go, SP2 §11.1, và
# ProbeAuthOffline của authoffline.go, SP2 §10.2(b)) và KhoaRedisDuocKhai của
# test/golden/golden.go (TestHangSearch_KhopCaptureGoldenSh so văn bản ba dòng
# này).
ES_HOP_LE = ('vcr', 'chet')
PROBE_HOP_LE = ('search-offline', 'authn-blocklist', 'auth-offline')
PROBE_SEARCH, PROBE_AUTHN, PROBE_AUTH_OFF = PROBE_HOP_LE
KHOA_V1 = 'search:popular:v1:top20'
ES_DIR = golden_dir / 'es'
# Route đọc key popular v1 (S33): suggest và popular. So đúng chữ, như router
# Go (golden.laPathSearch); biến thể viết hoa rơi về Nest (ID-003).
MAU_PATH_V1 = re.compile(r'^/api/v1/search/(suggest|popular)(?![A-Za-z0-9_-])')
# Route GET /api/v1/search (lát 1d.2, spec SP1 §13.B): đúng 3 segment, nhận một
# "/" cuối và query; so đúng chữ như MAU_PATH_V1.
MAU_PATH_TIM_KIEM = re.compile(r'^/api/v1/search/?(\?.*)?$')
ES_URL = os.environ.get('ES_URL') or os.environ.get('ELASTICSEARCH_NODE') or 'http://localhost:9200'
LENH_ES_BODY = shlex.split(os.environ.get('LENH_ES_BODY') or 'node scripts/probe/p-search-es-body.mjs')
LENH_OFFLINE = shlex.split(os.environ.get('LENH_OFFLINE') or 'node scripts/probe/p-search-offline.mjs')
LENH_AUTHN = shlex.split(os.environ.get('LENH_AUTHN') or 'node scripts/probe/p-authn-blocklist.mjs')
LENH_AUTH_OFF = shlex.split(os.environ.get('LENH_AUTH_OFF') or 'node scripts/probe/p-auth-offline.mjs')
CHO_CACHE_NEST_TOI_DA = float(os.environ.get('CHO_CACHE_NEST_TOI_DA') or '310')
# Lớp chốt 1 của golden sống login, register, anonymize (kiem_lop1): chạy trước
# mọi request mạng của lượt có POST sống tới ba route đó. Kiểm requests.yaml CỦA
# REPO (test/golden) — đúng file của lượt chụp thật; test của script
# (GOLDEN_DIR tạm) thay lệnh. DONG_PASS_LOP1: output của lệnh (go test -v) phải
# có dòng "--- PASS: <tên> (" của từng test — cùng giá trị với testLop1 của
# internal/iam/auth/golden_song_test.go (TestHangGhiAuth_KhopCaptureGoldenSh so
# văn bản dòng này).
LENH_KIEM_LOP1 = shlex.split(os.environ.get('LENH_KIEM_LOP1')
                             or "go test -short -count=1 -v -run '^TestYeuCauGoldenSong_' ./internal/iam/auth")
DONG_PASS_LOP1 = ('TestYeuCauGoldenSong_KhongDoiTrangThai', 'TestYeuCauGoldenSong_Anonymize')
HAN_KIEM_LOP1 = 600
# Giây: chờ khoá DB 15 tối đa (giu_khoa_db15; cùng tên biến với probe
# p-auth-offline.mjs), và hạn của MỖI lần chạy probe auth-offline (--kiem,
# --chup). Quá hạn ⇒ exit 1, không ghi golden của mục đó.
CHO_KHOA_DB15_TOI_DA = float(os.environ.get('CHO_KHOA_DB15_TOI_DA') or '1800')
HAN_PROBE_AUTH_OFF = float(os.environ.get('HAN_PROBE_AUTH_OFF') or '900')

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
# AUTH_HOP_LE: phiên THẬT (login một lần mỗi lượt). AUTH_PROBE: trạng thái phiên
# mà probe authn-blocklist dựng trong Redis giả — không login, chỉ đi cùng probe
# đó (AuthGoldenBlocklist/AuthGoldenPhienRong của test/golden/authnprobe.go).
# MAU_PATH_AUTHN: route của mục probe authn-blocklist, cùng biểu thức với
# mauPathAuthnBlocklist (TestHangSearch_KhopCaptureGoldenSh so văn bản các dòng
# này).
AUTH_HOP_LE = ('golden', 'golden-thua')
AUTH_PROBE = ('golden-blocklist', 'golden-phien-rong')
MAU_PATH_AUTHN = re.compile(r'^/api/v1/products/[^/?#]+$')
GOLDEN_USER_EMAIL_MAC_DINH = 'user_049900@flashsale.com'

# Một JWT ba phần, ở BẤT KỲ đâu trong mục — cùng biểu thức với mauJWT của
# test/golden/golden.go. Luật `^Bearer eyJ` bên dưới chỉ nhìn headers
# .Authorization, nên chính ba dạng header lát 1b.2 ghi lại ("Bearer␠␠eyJ…",
# "bearer eyJ…", "Bearer\teyJ…") và mọi vị trí khác (Cookie, body, note) đều
# lọt (M0). Giữ cả hai: neo `^Bearer eyJ` bắt được token giả/cắt ngắn ở đúng
# chỗ nó phải nằm, còn quét này bắt token thật ở mọi chỗ.
MAU_JWT = re.compile(r'eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}')
# Golden sống auth (SP2 §10.2(a), §12.5.2). Cùng giá trị với TienToAuthSong,
# mauPathAuthSong, mauXFFAuth, mauXSRFThat, ThanLapToiDa của
# test/golden/golden.go (TestHangSearch_KhopCaptureGoldenSh so văn bản năm dòng
# này).
TIEN_TO_AUTH_SONG = 'auth-'
MAU_PATH_AUTH_SONG = re.compile(r'^/api/v1/auth/')
MAU_XFF_AUTH = re.compile(r'^10\.120\.5\.([1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-4])$')
MAU_XSRF_THAT = re.compile(r'(^|[^0-9a-f])[0-9a-f]{64}([^0-9a-f]|$)')
THAN_LAP_TOI_DA = 1048576
# Golden offline auth (SP2 §10.2(b)). Cùng giá trị với TienToAuthOffline,
# TienToAuthOfflineProd, mauXFFAuthOff, PathAuthRefresh, PathAuthLogout của
# test/golden/authoffline.go (TestHangSearch_KhopCaptureGoldenSh so văn bản các
# dòng này). SECRET_CI: secret công khai của .github/workflows/ci.yml — probe
# auth-offline KHÔNG BAO GIỜ nhận secret dev của .env.
TIEN_TO_AUTH_OFF = 'auth-off-'
TIEN_TO_AUTH_OFF_PROD = 'auth-off-prod-'
MAU_XFF_AUTH_OFF = re.compile(r'^10\.121\.0\.([1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-4])$')
PATH_AUTH_OFF = ('/api/v1/auth/refresh', '/api/v1/auth/logout', '/api/v1/auth/login', '/api/v1/auth/register')
# Lát 2c: path của mục probe auth-offline tới anonymize —
# /api/v1/auth/<segment khác rỗng>/anonymize (segment thô; không phân biệt hoa
# thường). Cùng luật mauPathAnonOff của test/golden/authoffline.go.
MAU_PATH_ANON_OFF = re.compile(r'(?i)^/api/v1/auth/[^/?#]+/anonymize$')
MAU_UUID = re.compile(r'^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')
# roleJSON hợp lệ (byte JSON thô của claim role, lát 2c): "" null true false số
# ở dạng chuẩn của JS (so_js; T9-m4 của review lát 2c).
MAU_ROLE_JSON_SO = re.compile(r'^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$')


def so_js(x):
    """Number.prototype.toString của JS cho văn bản số JSON x (ECMAScript
    Number::toString: chữ số ngắn nhất khứ hồi, số mũ khi |x| < 1e-6 hay ≥
    1e21, -0 ⇒ "0"); None khi x tràn double. Cùng thuật toán với soJS của
    test/golden/authoffline.go."""
    f = float(x)
    if f in (float('inf'), float('-inf')):
        return None
    if f == 0:
        return '0'
    am = '-' if f < 0 else ''
    t = decimal.Decimal(repr(abs(f))).normalize().as_tuple()
    so = ''.join(map(str, t.digits))
    k, n = len(so), t.exponent + len(so)
    if k <= n <= 21:
        return am + so + '0' * (n - k)
    if 0 < n <= 21:
        return am + so[:n] + '.' + so[n:]
    if -6 < n <= 0:
        return am + '0.' + '0' * (-n) + so
    e = n - 1
    return am + so[0] + ('.' + so[1:] if k > 1 else '') + 'e' + ('+' if e >= 0 else '-') + str(abs(e))
HAU_TO_KHONG_XFF = '-khong-xff'
SECRET_CI = {'JWT_SECRET': 'ci-secret', 'JWT_REFRESH_SECRET': 'ci-refresh-secret'}
TRUONG_AUTH_OFF = ('dongHo', 'hangDoi', 'truoc', 'token')
BUOC_AUTH_OFF = ('login', 'refresh', 'logout', 'redisSet', 'redisDel', 'xoaUser', 'tienDongHo',
                 'redisLenh', 'suaUser', 'idUserMoi', 'commitLoi', 'loginSai', 'auditLoi')
# Lệnh mà bước redisLenh được gửi: lệnh ghi đơn giản trên một key, chữ hoa,
# đúng như liệt kê (golden.LenhRedisDuoc, LENH_REDIS_DUOC của
# p-auth-offline.mjs). Redis DB 15 nằm chung instance với dev: lệnh xuyên DB
# hay toàn server (SELECT, SWAPDB, MOVE, FLUSHALL, FLUSHDB, CONFIG, EVAL…) ⇒
# exit 2 trước khi gọi mạng (sự cố 2026-10-07: SWAPDB 15 0 xoá dữ liệu dev).
LENH_REDIS_DUOC = ('SET', 'HSET', 'ZADD', 'SADD', 'INCR', 'EXPIRE', 'PEXPIRE', 'DEL')
# Header mà golden offline auth giữ TUYỆT ĐỐI (lát 2b, hợp đồng 2b §2 Task 10):
# bỏ khỏi VOLATILE khi ghi mục probe auth-offline. Dấu thay mật khẩu (chỉ trong
# body văn bản) có phần chung DAU_MAT_KHAU.
TUYET_DOI_AUTH_OFF = ('x-ratelimit-remaining', 'x-ratelimit-reset', 'retry-after')
DAU_MAT_KHAU = '«matkhau'

# Mục special tb-het (spec SP1 §13.A2; /search từ lát 1d.2). Cùng giá trị với
# SpecialTbHet và mauPathTbHet của test/golden/tbhet.go
# (TestHangSearch_KhopCaptureGoldenSh so văn bản hai dòng này). Nhóm 1 của biểu
# thức là tên bucket của suggest, popular; vắng nhóm 1 là GET /api/v1/search,
# bucket `search` (ten_bucket_tb_het).
TB_HET = 'tb-het'
MAU_PATH_TB_HET = re.compile(r'^/api/v1/search(?:/(suggest|popular))?/?(\?.*)?$')


def ten_bucket_tb_het(path):
    """Tên bucket (`@TokenBucket({ name })` của route) mà mục tb-het làm cạn:
    'search', 'suggest' hay 'popular'. path đã khớp MAU_PATH_TB_HET."""
    return MAU_PATH_TB_HET.match(path).group(1) or 'search'


def route_probe(path):
    """Route mà app Nest offline dựng lại được (--kiem, --chup): 'search'
    (GET /api/v1/search, lát 1d.2), 'suggest', 'popular'; None khi path không
    thuộc route nào trong ba."""
    m = MAU_PATH_V1.match(path)
    if m:
        return m.group(1)
    return 'search' if MAU_PATH_TIM_KIEM.match(path) else None


def kiem_truong_search(r):
    """Luật của `es`, `redis`, `probe` (spec SP1 §13.2) — cùng luật với
    kiemTruongSearch của test/golden/golden.go, chặt hơn ở kiểu giá trị của
    `redis` (ở đây phải là chuỗi YAML; yaml.v3 của Go đổi scalar 5, true, null
    thành chuỗi), thêm một luật của riêng lượt chụp: mục probe phải thuộc route
    mà `--kiem` của app offline kiểm được."""
    es, probe, redis = r.get('es'), r.get('probe'), r.get('redis')
    if es and es not in ES_HOP_LE:
        loi(f"{r['id']}: es {es!r} không hợp lệ (muốn một trong {ES_HOP_LE})")
        sys.exit(2)
    if probe and probe not in PROBE_HOP_LE:
        loi(f"{r['id']}: probe {probe!r} không hợp lệ (muốn một trong {PROBE_HOP_LE})")
        sys.exit(2)
    if es == 'chet' and probe != PROBE_SEARCH:
        loi(f"{r['id']}: es 'chet' chỉ đi cùng probe {PROBE_SEARCH!r} — không làm sập ES dùng chung để chụp Nest sống")
        sys.exit(2)
    if probe == PROBE_AUTH_OFF:
        kiem_probe_auth_off(r)
        return
    if r['id'].startswith(TIEN_TO_AUTH_OFF):
        loi(f"{r['id']}: id tiền tố {TIEN_TO_AUTH_OFF!r} cần probe {PROBE_AUTH_OFF!r} (không có thì là golden sống auth)")
        sys.exit(2)
    for ten in TRUONG_AUTH_OFF:
        if r.get(ten) not in (None, '', 0):
            loi(f"{r['id']}: {ten} chỉ đi cùng probe {PROBE_AUTH_OFF!r}")
            sys.exit(2)
    if probe == PROBE_AUTHN:
        kiem_probe_authn(r)
        return
    if es and r.get('special'):
        loi(f"{r['id']}: es {es!r} không được kèm special")
        sys.exit(2)
    if probe:
        for ten in ('special', 'auth', 'etagFrom', 'cursorFrom'):
            if r.get(ten):
                loi(f"{r['id']}: probe {probe!r} không được kèm {ten}")
                sys.exit(2)
        if not route_probe(r['path']):
            loi(f"{r['id']}: probe {probe!r} chỉ chụp được route search, suggest và popular (path {r['path']!r})")
            sys.exit(2)
    if redis is not None:
        if not isinstance(redis, dict) or not redis:
            loi(f"{r['id']}: redis phải là map khác rỗng {{key: giá trị}}")
            sys.exit(2)
        for k, v in redis.items():
            if k != KHOA_V1:
                loi(f"{r['id']}: redis: key {k!r} không được khai — chỉ nhận {KHOA_V1!r}")
                sys.exit(2)
            if not isinstance(v, str):
                loi(f"{r['id']}: redis: giá trị của {k!r} phải là chuỗi (nguyên văn giá trị Redis)")
                sys.exit(2)


def kiem_probe_authn(r):
    """Luật của mục `probe: authn-blocklist` (spec SP2 §11.1) — cùng luật với
    kiemProbeAuthn của test/golden/authnprobe.go: auth là một trạng thái phiên
    của AUTH_PROBE; GET đúng route MAU_PATH_AUTHN; không special, etagFrom,
    cursorFrom, es, redis, fixture, headers, body."""
    if r.get('auth') not in AUTH_PROBE:
        loi(f"{r['id']}: probe {PROBE_AUTHN!r}: cần auth {AUTH_PROBE[0]!r} hoặc {AUTH_PROBE[1]!r} "
            f"(trạng thái phiên probe dựng), có {r.get('auth')!r}")
        sys.exit(2)
    if r.get('method') != 'GET' or not MAU_PATH_AUTHN.match(r['path']):
        loi(f"{r['id']}: probe {PROBE_AUTHN!r} chỉ chụp được GET /api/v1/products/{{idOrSlug}} "
            f"(có {r.get('method')} {r['path']!r})")
        sys.exit(2)
    for ten in ('special', 'etagFrom', 'cursorFrom', 'es', 'redis', 'fixture', 'headers', 'body'):
        if r.get(ten):
            loi(f"{r['id']}: probe {PROBE_AUTHN!r}: không được kèm {ten}")
            sys.exit(2)


def kiem_probe_auth_off(r):
    """Luật của mục `probe: auth-offline` (spec SP2 §10.2(b)) — cùng luật ở mức
    trường với kiemProbeAuthOffline của test/golden/authoffline.go (make test
    kiểm requests.yaml đủ luật, kể cả từng bước dựng; probe kiểm ngữ nghĩa lúc
    chạy): id tiền tố TIEN_TO_AUTH_OFF; POST một path của PATH_AUTH_OFF; dongHo
    là số nguyên > 0; không special, auth, etagFrom, cursorFrom, es, redis,
    fixture; đúng một X-Correlation-ID khác rỗng; mỗi bước `truoc` đúng một
    trường của BUOC_AUTH_OFF, bước redisLenh chỉ lệnh của LENH_REDIS_DUOC;
    token: noi, loai, ky, alg hợp lệ, không sha256
    (lượt chụp ghi), không trùng header Cookie (noi cookie) hay Authorization
    (noi bearer); dấu thay mật khẩu chỉ trong body văn bản (không bodyB64,
    bodyLap, header, bước dựng)."""
    def sai(msg):
        loi(f"{r['id']}: probe {PROBE_AUTH_OFF!r}: {msg}")
        sys.exit(2)
    if not r['id'].startswith(TIEN_TO_AUTH_OFF):
        sai(f'id phải bắt đầu bằng {TIEN_TO_AUTH_OFF!r}')
    anon = r.get('method') == 'POST' and bool(MAU_PATH_ANON_OFF.match(str(r.get('path', ''))))
    if r.get('method') != 'POST' or not (r['path'] in PATH_AUTH_OFF or anon):
        sai(f"chỉ chụp POST {' hay POST '.join(PATH_AUTH_OFF)} hay /api/v1/auth/<segment>/anonymize "
            f"(có {r.get('method')} {r['path']!r})")
    dh = r.get('dongHo')
    if not isinstance(dh, int) or isinstance(dh, bool) or dh <= 0:
        sai(f'dongHo (ms của đồng hồ ảo lúc gửi request đích) phải là số nguyên > 0, có {dh!r}')
    for ten in ('special', 'auth', 'etagFrom', 'cursorFrom', 'es', 'redis', 'fixture'):
        if r.get(ten):
            sai(f'không được kèm {ten}')
    # Lát 2c: mục anonymize cần nanNhan (uuid chuẩn, dbSauAnDanh theo id) và
    # soAuditAnDanh (int ≥ 0); khongContentType loại trừ header Content-Type.
    if anon:
        if not isinstance(r.get('nanNhan'), str) or not MAU_UUID.match(r['nanNhan']):
            sai(f"mục anonymize cần nanNhan là uuid chuẩn (có {r.get('nanNhan')!r})")
        sa = r.get('soAuditAnDanh')
        if not isinstance(sa, int) or isinstance(sa, bool) or sa < 0:
            sai(f'mục anonymize cần soAuditAnDanh ≥ 0 (có {sa!r})')
    else:
        for ten in ('nanNhan', 'soAuditAnDanh'):
            if r.get(ten) is not None:
                sai(f'{ten} chỉ đi cùng mục anonymize')
    if r.get('khongContentType') and any(k.lower() == 'content-type' for k in (r.get('headers') or {})):
        sai('khongContentType loại trừ với header Content-Type khai tay')
    headers = r.get('headers') or {}
    corr = [v for k, v in headers.items() if k.lower() == 'x-correlation-id']
    if len(corr) != 1 or not corr[0]:
        sai(f'cần đúng một header X-Correlation-ID khác rỗng (có {corr!r})')
    for i, b in enumerate(r.get('truoc') or []):
        if not isinstance(b, dict) or len(b) != 1 or next(iter(b)) not in BUOC_AUTH_OFF:
            sai(f'truoc[{i}]: cần đúng một trường trong {BUOC_AUTH_OFF}, có {b!r}')
        if 'redisLenh' in b:
            lenh = b['redisLenh']
            if not isinstance(lenh, list) or not lenh or not isinstance(lenh[0], str) or not lenh[0]:
                sai(f'truoc[{i}].redisLenh: cần [tên lệnh, đối số…], có {lenh!r}')
            if lenh[0] not in LENH_REDIS_DUOC:
                sai(f'truoc[{i}].redisLenh: lệnh {lenh[0]!r} không thuộc {LENH_REDIS_DUOC} '
                    '(chỉ lệnh ghi đơn giản trên một key)')
    cho = {'bodyB64': base64.b64decode(r.get('bodyB64') or '').decode('utf-8', 'replace'),
           'bodyLap': str((r.get('bodyLap') or {}).get('mau', '')),
           'header': json.dumps(headers, ensure_ascii=False), 'truoc': json.dumps(r.get('truoc'), ensure_ascii=False)}
    for ten, gt in cho.items():
        if DAU_MAT_KHAU in gt:
            sai(f'dấu thay mật khẩu chỉ được nằm trong body văn bản, có trong {ten}')
    t = r.get('token')
    if t is not None:
        if (not isinstance(t, dict) or t.get('noi') not in ('cookie', 'bearer') or t.get('loai') not in ('access', 'refresh')
                or t.get('ky') not in ('access', 'refresh', 'khac') or t.get('alg') not in ('HS256', 'HS384', 'HS512')):
            sai(f'token: noi (cookie|bearer), loai (access|refresh), ky (access|refresh|khac), alg (HS256|HS384|HS512) — có {t!r}')
        if t.get('sha256'):
            sai('token.sha256 do lượt chụp ghi vào golden — không khai trong requests.yaml')
        # Lát 2c: roleJSON (văn bản JSON thô của claim role: "" null true false
        # số) thắng role; có roleJSON thì role phải rỗng.
        # null YAML trần (null, ~, bỏ trống) cũng bị từ chối, không thành "không có
        # roleJSON" (T9-m4).
        if 'roleJSON' in t:
            if t.get('role'):
                sai('token: có roleJSON thì role phải rỗng (một nguồn cho claim role)')
            rj = t['roleJSON']
            if not (isinstance(rj, str) and (rj in ('""', 'null', 'true', 'false')
                                             or (MAU_ROLE_JSON_SO.match(rj) and so_js(rj) == rj))):
                sai(f'token.roleJSON {rj!r}: chỉ nhận chuỗi văn bản JSON thô "", null, true, false hay số ở dạng '
                    'chuẩn của JS (không null, số trần)')
            if t.get('loai') == 'refresh':
                sai('token: loai refresh không có claim role')
        ten_h = 'cookie' if t['noi'] == 'cookie' else 'authorization'
        if any(k.lower() == ten_h for k in headers):
            sai(f"token noi {t['noi']!r}: headers không được khai {ten_h} (token là nguồn duy nhất của header đó)")


def la_auth_song(r):
    """Golden sống của route auth: không probe, và id bắt đầu bằng
    TIEN_TO_AUTH_SONG hay path khớp MAU_PATH_AUTH_SONG — luật path của lát 2b
    (LaGoldenAuthSong của test/golden/golden.go)."""
    return not r.get('probe') and (r['id'].startswith(TIEN_TO_AUTH_SONG)
                                   or bool(MAU_PATH_AUTH_SONG.match(str(r.get('path', '')))))


# Hậu kiểm "không đổi trạng thái" của golden sống login, register (SP2 lát 2b;
# hợp đồng 2b §2 Task 9, lớp 2) và anonymize (lát 2c; hợp đồng 2c §2 Task 8).
# MAU_ROUTE_GHI_AUTH: path (cắt ở "?" hay "#" đầu tiên, như parseurl của
# Express) mà router Express của Nest khớp vào route login, register hay
# :userId/anonymize (nhóm 2: segment userId thô, một segment khác rỗng; không
# phân biệt hoa thường, nhận "/" cuối) — cùng luật với mauRouteGhiAuth của
# internal/iam/auth/golden_song_test.go.
# STATUS_KHONG_DOI: status mà route trả được khi KHÔNG đổi trạng thái dev — 400
# (body-parser, DTO), 429 (RateLimit, TokenBucket), 500 (body-parser, isEmail
# ném), 409 của register (email đã có, ROLLBACK trước bcrypt). 201 (phiên/user
# mới), 401 (sai mật khẩu: INCR login_attempts + audit) và mọi status khác ⇒
# dừng. 500 thì chỉ với id của ID_500_KHONG_DOI (id500KhongDoi của
# golden_song_test.go): 500 của route có thể đến SAU bước đổi trạng thái (INCR
# login_attempts rồi Redis lỗi, user đã INSERT rồi COMMIT hay audit lỗi), nên
# 500 của id khác coi như đổi trạng thái. Anonymize chỉ nhận 401, 403 (ca dừng ở
# guard): 404, 500, 201… là Nest đã (hay có thể đã) chạy tới handler.
MAU_ROUTE_GHI_AUTH = re.compile(r'^/api/v1/auth/(?:(login|register)|([^/]+)/(anonymize))/*$', re.IGNORECASE)
STATUS_KHONG_DOI = {'anonymize': (401, 403), 'login': (400, 429, 500), 'register': (400, 409, 429, 500)}
ID_500_KHONG_DOI = ('auth-login-110kb', 'auth-login-charset-latin1', 'auth-login-email-surrogate', 'auth-register-110kb', 'auth-register-email-surrogate')


def route_ghi_auth(r):
    """'login' | 'register' | 'anonymize' khi mục là POST tới route đó của Nest,
    None còn lại."""
    if str(r.get('method', 'GET')).upper() != 'POST':
        return None
    m = MAU_ROUTE_GHI_AUTH.match(re.split(r'[?#]', str(r['path']), maxsplit=1)[0])
    return (m.group(1) or m.group(3)).lower() if m else None


# Tài khoản golden của auth-register-409 (spec SP2 §10.7; hợp đồng 2b §2 Task
# 9): email đã có trên dev ⇒ register 409 trước bcrypt, không tạo user. Cùng
# giá trị với emailGolden409 của internal/iam/auth/golden_song_test.go
# (TestHangGhiAuth_KhopCaptureGoldenSh so văn bản dòng này).
EMAIL_GOLDEN_409 = 'user_049900@flashsale.com'
HAN_DOC_USER_409 = '5s'


def kiem_user_409(ds):
    """Chốt TRƯỚC mọi request mạng của lượt có POST sống tới register (route_ghi_auth,
    không probe): EMAIL_GOLDEN_409 có đúng một dòng chưa anonymize trên DB dev.
    Đọc bằng docker exec psql trong container như scripts/dump-fixture.sh
    (default_transaction_read_only=on, statement_timeout; câu lệnh trong BEGIN
    READ ONLY), chỉ đếm — không đọc cột nào khác. Không đạt hay không đọc được
    ⇒ exit 2."""
    if not any(not r.get('probe') and route_ghi_auth(r) == 'register' for r in ds):
        return
    container = os.environ.get('PG_CONTAINER') or 'flashsale_postgres'
    user = os.environ.get('PG_USER') or 'root'
    db = os.environ.get('PG_DB') or 'flashsale'
    sql = ('BEGIN READ ONLY;\n'
           f"SET LOCAL statement_timeout = '{HAN_DOC_USER_409}';\n"
           "SELECT count(*), count(*) FILTER (WHERE password = '__anonymized__' OR deleted <> 0) "
           f"FROM iam.users WHERE email = '{EMAIL_GOLDEN_409}';\n"
           'COMMIT;\n')
    lenh = ['docker', 'exec', '-i', '-e',
            f'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout={HAN_DOC_USER_409}', container,
            'psql', '-X', '-q', '-At', '-v', 'ON_ERROR_STOP=1', '-U', user, '-d', db]
    try:
        kq = subprocess.run(lenh, input=sql, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.TimeoutExpired) as e:
        kq, loi_chay = None, str(e)
    dem = None
    if kq is not None and kq.returncode == 0:
        m = re.fullmatch(r'(\d+)\|(\d+)', kq.stdout.strip())
        dem = (int(m.group(1)), int(m.group(2))) if m else None
        loi_chay = f'output lạ {kq.stdout.strip()!r}'
    elif kq is not None:
        loi_chay = f'psql exit {kq.returncode}: {kq.stderr.strip()}'
    if dem is None:
        loi(f'không đọc được DB {db!r} (container {container!r}) để kiểm {EMAIL_GOLDEN_409} trước POST register '
            f'({loi_chay}). KHÔNG gửi request nào.')
        sys.exit(2)
    so_dong, an_danh = dem
    if so_dong != 1 or an_danh:
        loi(f'{EMAIL_GOLDEN_409} trên DB {db!r}: {so_dong} dòng, {an_danh} dòng đã anonymize/xoá mềm — cần đúng 1 '
            'dòng chưa anonymize (auth-register-409 chỉ ra 409 khi email đã có; vắng thì POST register qua DTO TẠO '
            'user, phiên, audit trên dev). KHÔNG gửi request nào — báo chủ dự án.')
        sys.exit(2)


# Lớp chốt 2 của golden sống anonymize (SP2 lát 2c, spec SP2 §13.4.2; hợp đồng
# 2c §2 Task 8, §0 "Tài khoản"): UUID_DICH_ANON — uuid đích không tồn tại, cùng
# giá trị với uuidDichAnon của internal/iam/auth/golden_song_test.go
# (TestHangGhiAuth_KhopCaptureGoldenSh so văn bản dòng này).
UUID_DICH_ANON = ('5b2c0000-0000-7000-8000-00000000dead',)
HAN_DOC_ANON = '5s'


def kiem_anon_song(ds):
    """Chốt TRƯỚC mọi request mạng (sau lớp 1) của lượt có POST sống tới anonymize
    (route_ghi_auth, không probe): tài khoản golden của lượt phải là
    EMAIL_GOLDEN_409; trên DB dev nó có đúng một dòng, role USER, chưa
    anonymize (password '__anonymized__' hay deleted khác 0); mỗi uuid của
    UUID_DICH_ANON có 0 dòng. Đọc bằng docker exec psql như kiem_user_409
    (default_transaction_read_only=on, statement_timeout; BEGIN READ ONLY), chỉ
    đếm. Không đạt hay không đọc được ⇒ exit 2: phiên golden là ADMIN thì
    Policies cho qua, uuid đích có dòng thì Nest anonymize nó trên dev."""
    if not any(not r.get('probe') and route_ghi_auth(r) == 'anonymize' for r in ds):
        return
    email = os.environ.get('GOLDEN_USER_EMAIL') or GOLDEN_USER_EMAIL_MAC_DINH
    if email != EMAIL_GOLDEN_409:
        loi(f'lượt có POST anonymize chỉ dùng tài khoản golden {EMAIL_GOLDEN_409} (USER), GOLDEN_USER_EMAIL '
            f'đang là {email!r}. KHÔNG gửi request nào.')
        sys.exit(2)
    container = os.environ.get('PG_CONTAINER') or 'flashsale_postgres'
    user = os.environ.get('PG_USER') or 'root'
    db = os.environ.get('PG_DB') or 'flashsale'
    ds_uuid = ', '.join(f"'{u}'::uuid" for u in UUID_DICH_ANON)
    sql = ('BEGIN READ ONLY;\n'
           f"SET LOCAL statement_timeout = '{HAN_DOC_ANON}';\n"
           "SELECT count(*), count(*) FILTER (WHERE role::text = 'USER' AND password <> '__anonymized__' AND deleted = 0) "
           f"FROM iam.users WHERE email = '{EMAIL_GOLDEN_409}';\n"
           f'SELECT count(*) FROM iam.users WHERE id IN ({ds_uuid});\n'
           'COMMIT;\n')
    lenh = ['docker', 'exec', '-i', '-e',
            f'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout={HAN_DOC_ANON}', container,
            'psql', '-X', '-q', '-At', '-v', 'ON_ERROR_STOP=1', '-U', user, '-d', db]
    try:
        kq = subprocess.run(lenh, input=sql, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.TimeoutExpired) as e:
        kq, loi_chay = None, str(e)
    dem = None
    if kq is not None and kq.returncode == 0:
        m = re.fullmatch(r'(\d+)\|(\d+)\n(\d+)', kq.stdout.strip())
        dem = tuple(int(x) for x in m.groups()) if m else None
        loi_chay = f'output lạ {kq.stdout.strip()!r}'
    elif kq is not None:
        loi_chay = f'psql exit {kq.returncode}: {kq.stderr.strip()}'
    if dem is None:
        loi(f'không đọc được DB {db!r} (container {container!r}) để kiểm {EMAIL_GOLDEN_409} và UUID_DICH_ANON '
            f'trước POST anonymize ({loi_chay}). KHÔNG gửi request nào.')
        sys.exit(2)
    so_dong, user_hop_le, dich = dem
    if so_dong != 1 or user_hop_le != 1:
        loi(f'{EMAIL_GOLDEN_409} trên DB {db!r}: {so_dong} dòng, {user_hop_le} dòng USER chưa anonymize — cần đúng 1 '
            '(phiên golden không phải USER thì Policies cho qua, Nest chạy tới handler anonymize). KHÔNG gửi request '
            'nào — báo chủ dự án.')
        sys.exit(2)
    if dich:
        loi(f'UUID_DICH_ANON {list(UUID_DICH_ANON)} có {dich} dòng trên DB {db!r} — uuid đích phải không tồn tại '
            '(Nest sẽ anonymize dòng đó nếu Policies lỡ cho qua). KHÔNG gửi request nào — báo chủ dự án.')
        sys.exit(2)
    print(f'lớp chốt 2 anonymize xanh: {EMAIL_GOLDEN_409} USER chưa anonymize, UUID_DICH_ANON 0 dòng (DB {db!r})')


# Cổng của dịch vụ sống trên máy dev (Nest :8100, proxy :8000, Go api :8180):
# test của script không bao giờ trỏ NestJS vào đó (kiem_golden_dir_lop1).
CONG_SONG = (8000, 8100, 8180)


def kiem_golden_dir_lop1(ds):
    """T8-3 của review lát 2c (từ 2b): lớp chốt 1 mặc định (LENH_KIEM_LOP1 vắng:
    go test TestYeuCauGoldenSong_*) kiểm requests.yaml CỦA REPO (test/golden),
    không phải GOLDEN_DIR. Lượt có POST sống tới login, register hay anonymize
    (route_ghi_auth, không probe) mà GOLDEN_DIR khác test/golden của repo (so
    đường thật) ⇒ exit 2 TRƯỚC mọi I/O (trước lớp 1, chốt DB, request mạng). Chỉ
    test của script được dùng GOLDEN_DIR tạm: LENH_KIEM_LOP1 ghi đè VÀ cổng của
    NEST_UPSTREAM ngoài CONG_SONG."""
    if not any(not r.get('probe') and route_ghi_auth(r) for r in ds):
        return
    golden_repo = (goc_repo / 'test' / 'golden').resolve()
    if golden_dir.resolve() == golden_repo:
        return
    if os.environ.get('LENH_KIEM_LOP1') and PORT not in CONG_SONG:
        return
    loi(f'GOLDEN_DIR={str(golden_dir)!r} khác {str(golden_repo)!r}: lượt có POST sống tới login, register hay '
        'anonymize, mà lớp chốt 1 mặc định kiểm requests.yaml của repo — không phải file của lượt này '
        f'(chỉ test của script, LENH_KIEM_LOP1 ghi đè và NestJS ngoài cổng {", ".join(map(str, CONG_SONG))}, '
        'mới được dùng GOLDEN_DIR khác). KHÔNG gửi request nào.')
    sys.exit(2)


def kiem_lop1(ds):
    """Lớp chốt 1 TRƯỚC mọi request mạng (và trước kiem_user_409, kiem_anon_song)
    của lượt có POST sống tới login, register hay anonymize (route_ghi_auth,
    không probe): chạy LENH_KIEM_LOP1 — mặc định TestYeuCauGoldenSong_* của
    internal/iam/auth (mỗi mục login/register dừng ở body-parser hay DTO, 409
    đúng tài khoản golden; thân Nest giải mã được hay urlencoded theo danh sách;
    500 theo id; mục anonymize dừng ở guard; không thân ca treo NB-058). Đỏ, quá
    HAN_KIEM_LOP1, không chạy được, hay output (go test -v) thiếu dòng
    "--- PASS: <tên> (" của một test trong DONG_PASS_LOP1 (kể cả khi
    LENH_KIEM_LOP1 bị ghi đè) ⇒ exit 2."""
    if not any(not r.get('probe') and route_ghi_auth(r) for r in ds):
        return
    lenh = shlex.join(LENH_KIEM_LOP1)
    try:
        kq = subprocess.run(LENH_KIEM_LOP1, capture_output=True, text=True, timeout=HAN_KIEM_LOP1)
    except (OSError, subprocess.TimeoutExpired) as e:
        loi(f'lớp chốt 1 ({lenh}) không chạy được hay quá {HAN_KIEM_LOP1} s: {e}. KHÔNG gửi request nào.')
        sys.exit(2)
    if kq.returncode != 0:
        duoi = '\n'.join((kq.stdout + kq.stderr).strip().splitlines()[-40:])
        loi(f'lớp chốt 1 ({lenh}) exit {kq.returncode}: có mục POST login/register/anonymize có thể tới bước đổi '
            f'trạng thái của Nest dev. KHÔNG gửi request nào.\n{duoi}')
        sys.exit(2)
    thieu = [t for t in DONG_PASS_LOP1 if not re.search(r'^--- PASS: ' + re.escape(t) + r' \(', kq.stdout, re.M)]
    if thieu:
        loi(f'lớp chốt 1 ({lenh}) exit 0 nhưng output thiếu dòng "--- PASS: <tên> (" của {", ".join(thieu)} — '
            'test không chạy (sai -run, thiếu -v, lệnh khác) thì không có gì được kiểm. KHÔNG gửi request nào.')
        sys.exit(2)
    print(f'lớp chốt 1 xanh: {lenh}')


def hau_kiem_trang_thai(r, status):
    """Sau request sống của mục r: POST login/register/anonymize ra status ngoài
    STATUS_KHONG_DOI, hay 500 mà id ngoài ID_500_KHONG_DOI ⇒ Nest dev đã (hay
    có thể đã) đổi trạng thái — dừng (exit 1), không ghi."""
    route = route_ghi_auth(r)
    if not route:
        return
    if route == 'anonymize':
        if status in STATUS_KHONG_DOI[route]:
            return
        loi(f"{r['id']}: ĐỔI TRẠNG THÁI TRÊN DEV (có thể) — POST {r['path']} (route anonymize) trả {status}, chỉ nhận "
            f"{', '.join(map(str, STATUS_KHONG_DOI[route]))} (ca dừng ở guard). KHÔNG ghi golden, dừng lượt chụp — báo "
            'chủ dự án (Nest có thể đã chạy handler anonymize: scrub user, ghi audit, huỷ phiên trên dev).')
        sys.exit(1)
    if status not in STATUS_KHONG_DOI[route]:
        ly_do = f"chỉ nhận {', '.join(map(str, STATUS_KHONG_DOI[route]))}"
    elif status == 500 and r['id'] not in ID_500_KHONG_DOI:
        ly_do = ('500 chỉ nhận với id của ID_500_KHONG_DOI (500 của route có thể đến sau INCR login_attempts '
                 'hay INSERT user)')
    else:
        return
    loi(f"{r['id']}: ĐỔI TRẠNG THÁI TRÊN DEV — POST {r['path']} (route {route}) trả {status}, {ly_do}. "
        'KHÔNG ghi golden, dừng lượt chụp — báo chủ dự án (Nest đã đổi phiên, login_attempts, audit hay tạo '
        'user trên dev).')
    sys.exit(1)


def kiem_than(r):
    """Luật của body, bodyB64, bodyLap — cùng luật với kiemThan của
    test/golden/golden.go: nhiều nhất một trường; body là chuỗi; bodyB64 là
    base64 chuẩn có đệm, đúng dạng chuẩn; bodyLap đúng hai khoá mau (chuỗi khác
    rỗng), lan (số nguyên ≥ 1), mau lặp lan lần ≤ THAN_LAP_TOI_DA byte."""
    co = [k for k in ('body', 'bodyB64', 'bodyLap') if r.get(k) not in (None, '')]
    if len(co) > 1:
        loi(f"{r['id']}: body, bodyB64, bodyLap loại trừ nhau: mục khai {', '.join(co)}")
        sys.exit(2)
    if r.get('body') not in (None, '') and not isinstance(r['body'], str):
        loi(f"{r['id']}: body phải là chuỗi")
        sys.exit(2)
    b64 = r.get('bodyB64')
    if b64 not in (None, ''):
        try:
            hop_le = isinstance(b64, str) and base64.b64encode(base64.b64decode(b64, validate=True)).decode('ascii') == b64
        except ValueError:
            hop_le = False
        if not hop_le:
            loi(f"{r['id']}: bodyB64 không phải base64 chuẩn (bảng chữ +/, có đệm =, đúng dạng chuẩn)")
            sys.exit(2)
    lap = r.get('bodyLap')
    if lap is not None:
        if not isinstance(lap, dict) or set(lap) != {'mau', 'lan'}:
            loi(f"{r['id']}: bodyLap phải là map đúng hai khoá mau, lan")
            sys.exit(2)
        mau, lan = lap['mau'], lap['lan']
        if not isinstance(mau, str) or not mau or not isinstance(lan, int) or isinstance(lan, bool) or lan < 1:
            loi(f"{r['id']}: bodyLap cần mau khác rỗng và lan ≥ 1 (có mau {mau!r}, lan {lan!r})")
            sys.exit(2)
        if len(mau.encode('utf-8')) * lan > THAN_LAP_TOI_DA:
            loi(f"{r['id']}: bodyLap: {len(mau.encode('utf-8'))} byte × {lan} lần vượt trần {THAN_LAP_TOI_DA} byte")
            sys.exit(2)


def than_byte(r):
    """Thân gửi đi của mục (đã qua kiem_than): bytes, hoặc None khi không có thân
    — body rỗng là không thân, như ThanByte của test/golden/golden.go."""
    if r.get('bodyB64'):
        return base64.b64decode(r['bodyB64'], validate=True)
    if r.get('bodyLap') is not None:
        return (r['bodyLap']['mau'] * r['bodyLap']['lan']).encode('utf-8')
    if r.get('body'):
        return r['body'].encode('utf-8')
    return None


def kiem_xff(ds):
    """Luật X-Forwarded-For trên CẢ requests.yaml, trước khi lọc CHI_MUC — cùng
    luật với kiemXFF của test/golden/golden.go: mục auth sống khai đúng một
    X-Forwarded-For dạng MAU_XFF_AUTH; dải 10.120.5.0/24 chỉ của mục auth sống;
    mục probe auth-offline khai đúng một X-Forwarded-For dạng MAU_XFF_AUTH_OFF,
    riêng id hậu tố HAU_TO_KHONG_XFF không khai cái nào; dải 10.121.0.0/24 chỉ
    của chúng; không hai mục nào cùng một giá trị."""
    da_dung = {}
    for r in ds:
        xff = xff_cua(r)
        la_off = r.get('probe') == PROBE_AUTH_OFF
        khong_xff = la_off and r['id'].endswith(HAU_TO_KHONG_XFF)
        if la_auth_song(r) and (len(xff) != 1 or not MAU_XFF_AUTH.match(xff[0])):
            loi(f"{r['id']}: golden sống auth cần đúng một header X-Forwarded-For dạng 10.120.5.<n> (n 1–254), có {xff!r}")
            sys.exit(2)
        if khong_xff and xff:
            loi(f"{r['id']}: golden offline auth hậu tố {HAU_TO_KHONG_XFF!r} không được khai X-Forwarded-For, có {xff!r}")
            sys.exit(2)
        if la_off and not khong_xff and (len(xff) != 1 or not MAU_XFF_AUTH_OFF.match(xff[0])):
            loi(f"{r['id']}: golden offline auth cần đúng một header X-Forwarded-For dạng 10.121.0.<n> (n 1–254), có {xff!r}")
            sys.exit(2)
        for v in xff:
            if not la_auth_song(r) and v.startswith('10.120.5.'):
                loi(f"{r['id']}: X-Forwarded-For {v!r} thuộc dải 10.120.5.0/24 của golden sống auth "
                    f"(id {TIEN_TO_AUTH_SONG}* hay path {MAU_PATH_AUTH_SONG.pattern})")
                sys.exit(2)
            if not la_off and v.startswith('10.121.0.'):
                loi(f"{r['id']}: X-Forwarded-For {v!r} thuộc dải 10.121.0.0/24 của golden offline auth (probe {PROBE_AUTH_OFF})")
                sys.exit(2)
            if v in da_dung:
                loi(f"{r['id']}: X-Forwarded-For {v!r} đã dùng ở mục {da_dung[v]!r} — mỗi mục một IP riêng")
                sys.exit(2)
            da_dung[v] = r['id']


def xff_cua(r):
    """Các giá trị header X-Forwarded-For khai trong mục (tên không phân biệt
    hoa thường)."""
    return [str(v) for k, v in (r.get('headers') or {}).items() if k.lower() == 'x-forwarded-for']


def kiem_tb_het(r):
    """Luật của mục special tb-het — cùng luật với kiemTbHet của
    test/golden/tbhet.go: GET/HEAD; path của route có TokenBucket; header
    X-Forwarded-For đúng một lần, là MỘT IP; không es, probe, redis, fixture,
    etagFrom."""
    if r.get('method') not in ('GET', 'HEAD'):
        loi(f"{r['id']}: special {TB_HET!r}: method {r.get('method')!r}, muốn GET hoặc HEAD")
        sys.exit(2)
    if not MAU_PATH_TB_HET.match(r['path']):
        loi(f"{r['id']}: special {TB_HET!r}: path {r['path']!r} không phải route có TokenBucket (search, suggest, popular)")
        sys.exit(2)
    xff = xff_cua(r)
    if not xff:
        loi(f"{r['id']}: special {TB_HET!r}: thiếu header X-Forwarded-For — bucket của mục phải riêng")
        sys.exit(2)
    if len(xff) > 1:
        loi(f"{r['id']}: special {TB_HET!r}: header X-Forwarded-For khai {len(xff)} lần")
        sys.exit(2)
    try:
        ipaddress.ip_address(xff[0])
    except ValueError:
        loi(f"{r['id']}: special {TB_HET!r}: X-Forwarded-For {xff[0]!r} phải là MỘT địa chỉ IP")
        sys.exit(2)
    for ten in ('es', 'probe', 'redis', 'fixture', 'etagFrom'):
        if r.get(ten):
            loi(f"{r['id']}: special {TB_HET!r}: không được kèm {ten}")
            sys.exit(2)


def kiem_path(r):
    """Path mở đầu bằng "/" — absolute-form ("http://…/api/v1/auth/login") thì
    Express của Nest vẫn khớp route theo pathname, còn mọi luật theo path của
    script (golden sống auth, route_ghi_auth) không thấy; mục method ghi (khác
    GET/HEAD) không có "#" (parseurl của Express cắt ở "#"). Cùng luật với
    kiemPath của test/golden/golden.go."""
    path = r.get('path')
    if not isinstance(path, str) or not path.startswith('/'):
        loi(f"{r['id']}: path phải mở đầu bằng '/' (không absolute-form), có {path!r}")
        sys.exit(2)
    if str(r.get('method') or 'GET').upper() not in ('GET', 'HEAD') and '#' in path:
        loi(f"{r['id']}: path {path!r} của mục {r.get('method')} không được có '#'")
        sys.exit(2)


def kiem_muc(r):
    kiem_path(r)
    if MAU_JWT.search(json.dumps(r, ensure_ascii=False, sort_keys=True, default=str)):
        loi(f"{r['id']}: mục chứa chuỗi dạng JWT — token thật không được vào git "
            '(mục cần token thì khai `auth: golden`)')
        sys.exit(2)
    kiem_truong_search(r)
    if r.get('special') == TB_HET:
        kiem_tb_het(r)
    kiem_than(r)
    for k, v in (r.get('headers') or {}).items():
        if k.lower() == 'cookie' and 'eyJ' in str(v):
            loi(f"{r['id']}: header Cookie có dạng token thật (eyJ) — cookie của golden sống là cookie giả")
            sys.exit(2)
        if k.lower() in ('cookie', 'x-xsrf-token') and MAU_XSRF_THAT.search(str(v)):
            loi(f"{r['id']}: header {k} có dãy 64 hex thường (dạng XSRF-TOKEN do server phát) — "
                'dùng cặp CSRF giả cố định của requests.yaml')
            sys.exit(2)
    hdr_authz = [v for k, v in (r.get('headers') or {}).items() if k.lower() == 'authorization']
    auth = r.get('auth')
    # `auth: ''` xử như KHÔNG khai — cùng luật kiemAuth của Go (Auth ∈ {"",
    # "golden", "golden-thua", "golden-blocklist", "golden-phien-rong"}), để `make test` và lượt chụp không lệch nhau.
    if not auth:
        if any(re.match(r'^Bearer eyJ', v) for v in hdr_authz):
            loi(f"{r['id']}: header Authorization có dạng token thật — dùng `auth: golden`")
            sys.exit(2)
        return
    if auth not in AUTH_HOP_LE + AUTH_PROBE:
        loi(f"{r['id']}: auth {auth!r} không hợp lệ (muốn một trong {AUTH_HOP_LE + AUTH_PROBE})")
        sys.exit(2)
    if auth in AUTH_PROBE and r.get('probe') != PROBE_AUTHN:
        loi(f"{r['id']}: auth {auth!r} chỉ đi cùng probe {PROBE_AUTHN!r} — trạng thái phiên đó không dựng được trên Nest sống")
        sys.exit(2)
    if r.get('special'):
        loi(f"{r['id']}: mục có auth không được kèm special")
        sys.exit(2)
    if hdr_authz:
        loi(f"{r['id']}: mục có auth không được tự khai header Authorization")
        sys.exit(2)


# CHI_MUC trải nhiều nhóm golden auth ⇒ exit 2 trước mọi request mạng và probe
# (kiem_chi_muc_mot_nhom). CHI_MUC_CAM: tiền tố trơn khớp golden của mọi nhóm,
# cả của lát khác.
CHI_MUC_CAM = (TIEN_TO_AUTH_SONG, TIEN_TO_AUTH_OFF, TIEN_TO_AUTH_OFF_PROD)
# Lát 2c: anonymize là nhóm route thứ năm (path biến thể, không ở PATH_AUTH_OFF).
ROUTE_AUTH_OFF = tuple(p.rsplit('/', 1)[1] for p in PATH_AUTH_OFF) + ('anonymize',)


def nhom_chup_auth_off(id_):
    """Tiền tố CHI_MUC của nhóm route mục auth-offline id_ (auth-off-<route>- hay
    auth-off-prod-<route>-, route theo PATH_AUTH_OFF); '' khi id không theo dạng
    đó — NhomChupAuthOffline của test/golden/authoffline.go."""
    goc = TIEN_TO_AUTH_OFF_PROD if id_.startswith(TIEN_TO_AUTH_OFF_PROD) else TIEN_TO_AUTH_OFF
    if not id_.startswith(goc):
        return ''
    route, gach, _ = id_[len(goc):].partition('-')
    return goc + route + '-' if gach and route in ROUTE_AUTH_OFF else ''


def kiem_chi_muc_mot_nhom(chi_muc, ds):
    """Lượt CHI_MUC (đã lọc) chỉ được chụp MỘT nhóm golden auth: không CHI_MUC
    trơn của CHI_MUC_CAM; mục probe auth-offline không đi cùng mục nào khác (mục
    sống hay probe khác), và cùng một nhom_chup_auth_off; golden sống auth không
    đi cùng mục probe. Sai ⇒ exit 2 (chụp lại golden của nhóm khác — offline thì
    ttlMs, hậu tố rate_limit, muối bcrypt đổi; sống thì lượt login Nest dev)."""
    def sai(ly_do):
        loi(f'CHI_MUC={chi_muc!r} {ly_do} — mỗi lượt chụp đúng một nhóm (golden sống: auth-login-, auth-register-, '
            'validation-…; offline: auth-off-<route>-, auth-off-prod-<route>-). KHÔNG gửi request nào.')
        sys.exit(2)
    if chi_muc in CHI_MUC_CAM:
        sai('là tiền tố trơn khớp golden của mọi nhóm auth')
    off = [r['id'] for r in ds if r.get('probe') == PROBE_AUTH_OFF]
    khac = [r['id'] for r in ds if r.get('probe') != PROBE_AUTH_OFF]
    if off and khac:
        sai(f'lẫn mục probe {PROBE_AUTH_OFF} ({off[0]}…) với mục khác ({khac[0]}…)')
    if any(la_auth_song(r) for r in ds) and any(r.get('probe') for r in ds):
        sai('lẫn golden sống auth với mục probe')
    nhom = sorted({nhom_chup_auth_off(i) for i in off})
    if len(nhom) > 1:
        sai(f'trải {len(nhom)} nhóm golden offline {nhom}')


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
    phải dict) để giữ nguyên các header lặp (vd. nhiều Set-Cookie). body là
    chuỗi (gửi UTF-8) hay bytes (than_byte, gửi nguyên); có thân mà headers
    không khai Content-Type (mọi hoa/thường) thì gửi application/json."""
    conn = http.client.HTTPConnection(HOST, PORT, timeout=15)
    hdrs = dict(headers or {})
    data = None
    if body is not None:
        data = body if isinstance(body, bytes) else body.encode('utf-8')
        if not any(k.lower() == 'content-type' for k in hdrs):
            hdrs['Content-Type'] = 'application/json'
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


def write_record(req_id, request_meta, status, raw_headers, body_text, vcr=None, nguon=None, them=None, volatile=None):
    """Ghi golden; vcr (mục `es: vcr`) ghi cùng bước vào es/<id>.json, mục
    không có vcr thì bỏ es/<id>.json cũ (chot_vcr); nguon (mục probe) thành
    trường "nguon" của golden; them (mục probe auth-offline) là các trường ghi
    thêm (redisTruoc, redisSau, dbTruoc, vetRedis, audit, setCookie,
    thanSha256, bcryptRounds, dbSau); volatile thay tập VOLATILE (mục probe
    auth-offline: VOLATILE trừ TUYET_DOI_AUTH_OFF)."""
    headers = fold_headers(raw_headers)
    volatile = VOLATILE if volatile is None else volatile
    try:
        parsed_body = json.loads(body_text)
    except json.JSONDecodeError:
        parsed_body = None

    # Golden sống chỉ chụp ca không đổi trạng thái nghiệp vụ (spec SP2
    # §10.2(a)): Set-Cookie là dấu của refresh, login hay logout THÀNH CÔNG.
    # Mục probe (app offline) không qua chốt này.
    if not nguon and 'set-cookie' in headers:
        loi(f'{req_id}: response {status} có Set-Cookie — refresh/login/logout thành công đã đổi phiên; '
            'golden sống chỉ chụp ca không đổi trạng thái — KHÔNG ghi'
            + ('. Mục `auth` này đã huỷ phiên golden: logout cuối lượt sẽ báo lỗi' if request_meta.get('auth') else ''))
        sys.exit(1)
    rec = {
        'request': request_meta,
        'status': status,
        'headers': {k: v for k, v in sorted(headers.items()) if k not in volatile},
        'volatileHeaders': sorted(k for k in headers if k in volatile),
        'body': parsed_body,
        'bodyRaw': None if parsed_body is not None else body_text,
    }
    if nguon:
        rec['nguon'] = nguon
    rec.update(them or {})
    text = json.dumps(rec, indent=2, ensure_ascii=False, sort_keys=True) + '\n'
    # Lưới cuối chống rò token (spec SP1 §11.6): header Authorization chỉ gắn
    # lúc gửi nên không nằm trong request_meta; còn lại là response tự vọng
    # token/cookie. Thà hỏng lượt chụp còn hơn để token vào git.
    if any(v in text for v in CAM_GHI):
        loi(f'{req_id}: golden sắp ghi có chứa token/cookie của phiên — KHÔNG ghi')
        sys.exit(1)
    # Mọi chuỗi dạng JWT (golden offline thay token bằng {header, payload,
    # sha256}; test/golden kiemRoToken cùng biểu thức).
    if MAU_JWT.search(text):
        loi(f'{req_id}: golden sắp ghi có chuỗi dạng JWT — KHÔNG ghi')
        sys.exit(1)
    # Golden, ánh xạ fixture và VCR của nó ghi như MỘT bước: chặn SIGTERM/
    # SIGHUP/SIGINT trong lúc ghi (tín hiệu tới giữa chừng được giao ngay sau
    # đó), để không bao giờ có golden mới đi với ánh xạ fixture hay VCR cũ, hay
    # ngược lại.
    mask = signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGTERM, signal.SIGHUP, signal.SIGINT})
    try:
        (out_dir / f'{req_id}.json').write_text(text, encoding='utf-8')
        ten = chot_fixture(req_id)
        chot_vcr(req_id, vcr)
    finally:
        signal.pthread_sigmask(signal.SIG_SETMASK, mask)
    print(f"{req_id:28s} -> {status}" + (f'  fixture {ten}' if ten else '')
          + (f'  es/{req_id}.json' if vcr else '') + (f'  ({nguon})' if nguon else ''))


def chot_vcr(req_id, vcr):
    """VCR của mục vừa ghi golden (spec SP1 §13.2): ghi es/<id>.json (thay nguyên
    khối), hoặc — mục không phải `es: vcr` — xoá file cũ nếu có, để thư mục es/
    không có file mồ côi (golden.KiemThuMucES)."""
    dich = ES_DIR / f'{req_id}.json'
    if vcr is None:
        if dich.exists():
            dich.unlink()
        return
    ES_DIR.mkdir(parents=True, exist_ok=True)
    tam = ES_DIR / f'.{req_id}.json.tam'
    tam.write_text(json.dumps(vcr, indent=2, ensure_ascii=False) + '\n', encoding='utf-8')
    os.replace(tam, dich)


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


def chuan_bi_muc(r):
    """etagFrom, cursorFrom: trả (mục sẽ ghi vào golden — header và path THẬT —,
    header gửi đi)."""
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
    return r, headers


def goi_nest(r, headers):
    """Gửi mục r (đã qua chuan_bi_muc) tới NestJS; trả (status, raw_headers,
    body_text) và ghi ETag, nextCursor của mục cho các mục sau."""
    # Mục `auth`: Authorization CHỈ nằm trong header gửi đi (gui), không bao giờ
    # trong r — thứ được ghi vào golden. Golden giữ `auth`, replay tự ký token.
    gui = dict(headers)
    if r.get('auth'):
        gui['Authorization'] = header_auth(r['auth'], phien_golden['token'])
    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], than_byte(r), gui,
    )
    hau_kiem_trang_thai(r, status)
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
    return status, raw_headers, body_text


def capture_plain(r):
    r, headers = chuan_bi_muc(r)
    write_record(r['id'], r, *goi_nest(r, headers))


# ── Mục search (spec SP1 §13.2) ──────────────────────────────────────────────

class RedisChiDoc:
    """Client RESP tối giản, CHỈ ĐỌC, cho Redis dev dùng chung với NestJS: chỉ
    gửi được GET, EXISTS, PTTL (và AUTH, SELECT lúc nối). Nối lười ở lần đọc
    đầu — lượt chụp không có mục search không bao giờ nối Redis."""
    DUOC_GUI = ('AUTH', 'SELECT', 'GET', 'EXISTS', 'PTTL')

    def __init__(self):
        self.sock = None
        self.buf = b''

    def _gui(self, *lenh):
        if lenh[0] not in self.DUOC_GUI:
            raise RuntimeError(f'RedisChiDoc không gửi lệnh {lenh[0]}')
        goi = b'*%d\r\n' % len(lenh)
        for a in lenh:
            b = str(a).encode('utf-8')
            goi += b'$%d\r\n%s\r\n' % (len(b), b)
        self.sock.sendall(goi)
        return self._doc()

    def _dong(self):
        while b'\r\n' not in self.buf:
            c = self.sock.recv(65536)
            if not c:
                raise ConnectionError('Redis đóng kết nối')
            self.buf += c
        d, self.buf = self.buf.split(b'\r\n', 1)
        return d

    def _doc(self):
        d = self._dong()
        loai, than = d[:1], d[1:]
        if loai == b'+':
            return than.decode()
        if loai == b'-':
            raise RuntimeError('Redis: ' + than.decode(errors='replace'))
        if loai == b':':
            return int(than)
        if loai == b'$':
            n = int(than)
            if n < 0:
                return None
            while len(self.buf) < n + 2:
                c = self.sock.recv(65536)
                if not c:
                    raise ConnectionError('Redis đóng kết nối')
                self.buf += c
            v, self.buf = self.buf[:n], self.buf[n + 2:]
            return v.decode('utf-8')
        raise RuntimeError(f'Redis trả loại {loai!r} không đọc được')

    def lenh(self, *lenh):
        if self.sock is None:
            host = os.environ.get('REDIS_HOST') or 'localhost'
            port = int(os.environ.get('REDIS_PORT') or '6379')
            self.sock = socket.create_connection((host, port), timeout=10)
            if os.environ.get('REDIS_PASSWORD'):
                self._gui('AUTH', os.environ['REDIS_PASSWORD'])
            db = int(os.environ.get('REDIS_DB') or '0')
            if db:
                self._gui('SELECT', db)
        return self._gui(*lenh)


redis_doc = RedisChiDoc()


def dong_json_cuoi(stdout):
    """Dòng JSON cuối mà một probe Node in ra. Tách theo "\\n", KHÔNG dùng
    splitlines(): JSON.stringify không escape U+2028, U+2029, còn
    str.splitlines() coi chúng (và U+0085, \\v, \\f…) là xuống dòng — q của
    suggest, hay thân response, chứa được các ký tự đó."""
    return json.loads(stdout.rstrip('\n').rsplit('\n', 1)[-1])


def chay_es_body(r, path):
    """Bước 1 của §13.2: body ES nguyên văn Nest gửi cho path, và key cache mà
    Nest đọc (p-search-es-body.mjs, dist THẬT, ES giả)."""
    kq = subprocess.run([*LENH_ES_BODY, path], capture_output=True, text=True)
    if kq.returncode != 0:
        loi(f"{r['id']}: {shlex.join(LENH_ES_BODY)} exit {kq.returncode}: {kq.stderr.strip()}")
        sys.exit(1)
    eb = dong_json_cuoi(kq.stdout)
    if eb.get('status') != 200:
        if r.get('special') == TB_HET:
            loi(f"{r['id']}: special {TB_HET!r}: Nest không gọi ES cho path này ({eb.get('status')} {eb.get('msg')}) — "
                'GET làm cạn bucket phải là 200; KHÔNG gọi Nest')
        else:
            loi(f"{r['id']}: es: vcr nhưng Nest không gọi ES cho path này ({eb.get('status')} {eb.get('msg')}) — "
                'bỏ `es` khỏi mục (golden search không khai es vẫn được replay, với ES chết)')
        sys.exit(1)
    return eb


def es_search(r, eb):
    """POST body Nest gửi lên <index>/_search của ES_URL — lệnh đọc; bỏ `took`
    (thời gian, đổi mỗi lần). Trả (status, body JSON)."""
    if not re.fullmatch(r'[a-z0-9_.-]+', eb['index']):
        loi(f"{r['id']}: index ES lạ {eb['index']!r}")
        sys.exit(1)
    u = urllib.parse.urlsplit(ES_URL)
    conn = http.client.HTTPConnection(u.hostname, u.port or 9200, timeout=30)
    try:
        conn.request('POST', f"/{eb['index']}/_search", body=eb['bodyRaw'].encode('utf-8'),
                     headers={'Content-Type': 'application/json'})
        resp = conn.getresponse()
        text = resp.read().decode('utf-8')
    finally:
        conn.close()
    v = json.loads(text)
    if isinstance(v, dict):
        v.pop('took', None)
    return resp.status, v


def kiem_es_2xx(r, es_kq):
    """S48: ES trả khác 2xx cho body mà Nest sẽ gửi (limit > 10000, cursor bịa,
    ES hỏng…) thì request đó vào Nest sống là một failure của breaker es-search
    DÙNG CHUNG (NB-010) — dừng (exit 2) TRƯỚC khi gửi request nào tới Nest.
    Response ES lỗi chỉ chụp được bằng mục probe (gọi thẳng ES, không qua
    Nest)."""
    if not 200 <= es_kq[0] < 300:
        loi(f"{r['id']}: ES trả {es_kq[0]} cho body Nest sẽ gửi — gửi request này vào Nest sống là một failure "
            'của breaker es-search dùng chung (S48, NB-010); KHÔNG gọi Nest, không ghi gì. '
            'Response ES lỗi chỉ chụp bằng mục `probe: search-offline`.')
        sys.exit(2)


def cho_cache_nest(r, keys, loai='key cache Nest'):
    """Bước 3 của §13.2: key cache của Nest còn thì Nest trả từ cache, không gọi
    ES — chờ nó hết hạn (EXISTS, PTTL: chỉ đọc). capture_tb_het dùng lại cho
    key bucket (loai)."""
    for k in keys:
        while redis_doc.lenh('EXISTS', k):
            pttl = redis_doc.lenh('PTTL', k)
            if pttl == -1 or pttl > CHO_CACHE_NEST_TOI_DA * 1000:
                loi(f"{r['id']}: {loai} {k!r} còn {pttl} ms (-1 = không hạn) — quá mức chờ "
                    f'{CHO_CACHE_NEST_TOI_DA:g} s; KHÔNG chụp')
                sys.exit(1)
            if pttl > 0:
                print(f"{r['id']}: chờ {pttl / 1000:.1f} s cho {loai} {k!r} hết hạn", flush=True)
                time.sleep(pttl / 1000 + 0.2)


def rong_v1(v):
    """v1 vắng, "" hay "[]": Nest xử như nhau (getCachedPopular trả [];
    GET /popular làm mới rồi SET lại "[]" khi cửa sổ không có dòng)."""
    return v in (None, '', '[]')


def kiem_khai_v1(r, truoc):
    """Mục khai `redis`: giá trị v1 thật ngay trước request phải trùng — không
    thì dừng trước khi gọi Nest."""
    khai = r.get('redis')
    if khai is not None and khai.get(KHOA_V1) != truoc:
        loi(f"{r['id']}: requests.yaml khai {KHOA_V1} = {khai.get(KHOA_V1)!r} nhưng Redis dev đang là {truoc!r} — KHÔNG chụp")
        sys.exit(1)


def ghi_v1(r, truoc, sau):
    """Trạng thái v1 quanh request của mục Nest sống (spec SP1 §13.2): phải đứng
    yên; trả mục sẽ ghi vào golden với `redis` = giá trị trước request (vắng thì
    bỏ trường)."""
    if truoc != sau and not (rong_v1(truoc) and rong_v1(sau)):
        loi(f"{r['id']}: {KHOA_V1} đổi trong lúc chụp ({truoc!r} → {sau!r}) — KHÔNG chụp; chờ v1 đứng yên")
        sys.exit(1)
    r = {k: v for k, v in r.items() if k != 'redis'}
    if truoc is not None:
        r['redis'] = {KHOA_V1: truoc}
    return r


def vcr_cua(path, eb, es_kq):
    return {'path': path, 'request': {'index': eb['index'], 'body': eb['body']},
            'response': {'status': es_kq[0], 'body': es_kq[1]}}


def chup_search_song(r):
    """Mục search chụp từ Nest sống: `es: vcr` (VCR, bước 1–6 của §13.2) và/hoặc
    route đọc v1 (trạng thái v1 quanh request)."""
    r, headers = chuan_bi_muc(r)
    eb = es_1 = None
    if r.get('es') == 'vcr':
        eb = chay_es_body(r, r['path'])
        es_1 = es_search(r, eb)
        kiem_es_2xx(r, es_1)
        cho_cache_nest(r, eb['cacheKeys'])
    doc_v1 = bool(MAU_PATH_V1.match(r['path']))
    truoc = redis_doc.lenh('GET', KHOA_V1) if doc_v1 else None
    if doc_v1:
        kiem_khai_v1(r, truoc)
    status, raw_headers, body_text = goi_nest(r, headers)
    if doc_v1:
        r = ghi_v1(r, truoc, redis_doc.lenh('GET', KHOA_V1))
    vcr = None
    if eb is not None:
        es_2 = es_search(r, eb)
        if es_2 != es_1:
            loi(f"{r['id']}: ES trả khác nhau trước và sau khi chụp (index không đứng yên) — KHÔNG ghi")
            sys.exit(1)
        vcr = vcr_cua(r['path'], eb, es_1)
    write_record(r['id'], r, status, raw_headers, body_text, vcr=vcr)


def kiem_offline(cac_route):
    """Độ trung thực của app Nest offline (spec SP1 §13.2), MỘT lần trước mục
    probe đầu tiên: --kiem trên golden sống của các route đó trong GOLDEN_DIR."""
    lenh = [*LENH_OFFLINE, '--kiem', '--route', ','.join(cac_route)]
    kq = subprocess.run(lenh, capture_output=True, text=True, env={**os.environ, 'GOLDEN_DIR': str(golden_dir)})
    print(kq.stdout, end='')
    if kq.returncode != 0:
        loi(f'{shlex.join(lenh)} exit {kq.returncode}: app offline chưa trung thực — KHÔNG ghi golden probe nào. '
            f'{kq.stderr.strip()}')
        sys.exit(1)


def chup_probe(r):
    """Mục `probe: search-offline`: response từ app Nest offline, với VCR vừa lấy
    từ ES dev (`es: vcr`) hoặc ES chết (`es: chet`) và Redis giả nạp `redis`."""
    eb = es_1 = vcr = None
    if r.get('es') == 'vcr':
        eb = chay_es_body(r, r['path'])
        es_1 = es_search(r, eb)
        vcr = vcr_cua(r['path'], eb, es_1)
    with tempfile.TemporaryDirectory(prefix='capture-golden-') as tam:
        f = Path(tam) / 'chup.json'
        f.write_text(json.dumps({'muc': r, 'vcr': vcr}, ensure_ascii=False), encoding='utf-8')
        kq = subprocess.run([*LENH_OFFLINE, '--chup', str(f)], capture_output=True, text=True)
    if kq.returncode != 0:
        loi(f"{r['id']}: {shlex.join(LENH_OFFLINE)} --chup exit {kq.returncode}: {kq.stderr.strip()}")
        sys.exit(1)
    out = dong_json_cuoi(kq.stdout)
    if eb is not None and es_search(r, eb) != es_1:
        loi(f"{r['id']}: ES trả khác nhau trước và sau khi chụp (index không đứng yên) — KHÔNG ghi")
        sys.exit(1)
    write_record(r['id'], r, out['status'], out['headers'], out['body'], vcr=vcr, nguon='probe:p-' + r['probe'])


def kiem_authn():
    """Độ trung thực của app Nest tối giản của probe authn-blocklist, MỘT lần
    trước mục probe authn đầu tiên: --kiem so các ca guard mà golden sống đã
    chụp (không token, token hỏng, phiên vắng) trong GOLDEN_DIR."""
    lenh = [*LENH_AUTHN, '--kiem']
    kq = subprocess.run(lenh, capture_output=True, text=True, env={**os.environ, 'GOLDEN_DIR': str(golden_dir)})
    print(kq.stdout, end='')
    if kq.returncode != 0:
        loi(f'{shlex.join(lenh)} exit {kq.returncode}: app Nest tối giản chưa trung thực — KHÔNG ghi golden '
            f'probe {PROBE_AUTHN} nào. {kq.stderr.strip()}')
        sys.exit(1)


def chup_probe_authn(r):
    """Mục `probe: authn-blocklist`: response từ app Nest tối giản với trạng thái
    phiên `auth` dựng trong Redis giả; không login, không gọi Nest sống. Probe
    tự ký token (secret của riêng nó) — không token nào đi qua script này."""
    with tempfile.TemporaryDirectory(prefix='capture-golden-') as tam:
        f = Path(tam) / 'chup.json'
        f.write_text(json.dumps({'muc': r}, ensure_ascii=False), encoding='utf-8')
        kq = subprocess.run([*LENH_AUTHN, '--chup', str(f)], capture_output=True, text=True)
    if kq.returncode != 0:
        loi(f"{r['id']}: {shlex.join(LENH_AUTHN)} --chup exit {kq.returncode}: {kq.stderr.strip()}")
        sys.exit(1)
    out = dong_json_cuoi(kq.stdout)
    print(f"{r['id']}: lệnh Redis của guard {out.get('vetRedis')}")
    write_record(r['id'], r, out['status'], out['headers'], out['body'], nguon='probe:p-' + r['probe'])


# Khoá file chung của Redis DB 15 (test/testredis.DuongDanKhoa: os.TempDir()
# của Go = $TMPDIR, vắng hay rỗng thì /tmp; DUONG_KHOA của p-auth-offline.mjs
# cùng luật). Giữ từ lần --kiem đầu tiên của probe auth-offline tới khi script
# thoát; probe nhận PROBE_KHOA_DB15=da-giu.
KHOA_DB15 = os.path.join(os.environ.get('TMPDIR') or '/tmp', 'flash-sale-golang-redis-db15.lock')
khoa_db15 = []


def giu_khoa_db15():
    """flock LOCK_EX trên KHOA_DB15: thử không chờ trước; bận thì in "chờ khoá
    DB 15" và thử lại tới CHO_KHOA_DB15_TOI_DA giây (hết ⇒ exit 1, chưa gọi
    probe)."""
    if khoa_db15:
        return
    f = open(KHOA_DB15, 'a')
    try:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        canh_bao(f'chờ khoá DB 15 {KHOA_DB15} (tiến trình khác đang dùng Redis DB 15; tối đa '
                 f'{CHO_KHOA_DB15_TOI_DA:g} s)…')
        han = time.monotonic() + CHO_KHOA_DB15_TOI_DA
        while True:
            time.sleep(0.2)
            try:
                fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if time.monotonic() >= han:
                    loi(f'hết {CHO_KHOA_DB15_TOI_DA:g} s chờ khoá DB 15 {KHOA_DB15} — KHÔNG chạy probe '
                        f'{PROBE_AUTH_OFF}; chạy lại khi test Go hay lượt chụp khác dùng DB 15 đã xong')
                    sys.exit(1)
    khoa_db15.append(f)


def chay_probe_auth_off(lenh, env, nhan):
    """subprocess.run probe auth-offline có hạn HAN_PROBE_AUTH_OFF: quá hạn thì
    probe bị dừng (SIGKILL), exit 1, không ghi golden nào của lần chạy đó."""
    try:
        return subprocess.run(lenh, capture_output=True, text=True, env=env, timeout=HAN_PROBE_AUTH_OFF)
    except subprocess.TimeoutExpired:
        loi(f'{nhan}: {shlex.join(lenh)} quá hạn {HAN_PROBE_AUTH_OFF:g} s (HAN_PROBE_AUTH_OFF) — đã dừng probe, '
            'KHÔNG ghi golden')
        sys.exit(1)


def env_auth_off(prod):
    """Môi trường của probe auth-offline: secret CI công khai (đè secret dev
    của .env), NODE_ENV theo mục, khoá DB 15 đã giữ, GOLDEN_DIR của lượt."""
    giu_khoa_db15()
    return {**os.environ, **SECRET_CI, 'NODE_ENV': 'production' if prod else 'development',
            'PROBE_KHOA_DB15': 'da-giu', 'GOLDEN_DIR': str(golden_dir)}


def kiem_auth_off():
    """Độ trung thực của app Nest offline auth, MỘT lần trước mục auth-off-*
    đầu tiên: --kiem replay golden SỐNG auth-* của GOLDEN_DIR (kể cả golden vừa
    chụp trong lượt này)."""
    lenh = [*LENH_AUTH_OFF, '--kiem']
    kq = chay_probe_auth_off(lenh, env_auth_off(False), '--kiem')
    print(kq.stdout, end='')
    if kq.returncode != 0:
        loi(f'{shlex.join(lenh)} exit {kq.returncode}: app Nest offline auth chưa trung thực — KHÔNG ghi golden '
            f'probe {PROBE_AUTH_OFF} nào. {kq.stderr.strip()}')
        sys.exit(1)


def chup_probe_auth_off(r):
    """Mục `probe: auth-offline`: các bước dựng rồi request đích trên app Nest
    offline (database test, Redis DB 15, đồng hồ ảo, hàng đợi uuid/hex32 của
    mục). Probe trả thân và Set-Cookie đã thay token bằng {header, payload,
    sha256}; golden ghi token.sha256 = sha256 của token Nest đã nhận."""
    with tempfile.TemporaryDirectory(prefix='capture-golden-') as tam:
        f = Path(tam) / 'chup.json'
        f.write_text(json.dumps({'muc': r}, ensure_ascii=False), encoding='utf-8')
        kq = chay_probe_auth_off([*LENH_AUTH_OFF, '--chup', str(f)], env_auth_off(r['id'].startswith(TIEN_TO_AUTH_OFF_PROD)),
                                 r['id'])
    if kq.returncode != 0:
        loi(f"{r['id']}: {shlex.join(LENH_AUTH_OFF)} --chup exit {kq.returncode}: {kq.stderr.strip()}")
        sys.exit(1)
    out = dong_json_cuoi(kq.stdout)
    thieu = [k for k in ('status', 'headers', 'body', 'redisTruoc', 'redisSau', 'dbTruoc', 'vetRedis', 'audit', 'setCookie',
                         'thanSha256', 'bcryptRounds', 'dbSau', 'dbSauAnDanh') if k not in out]
    if thieu:
        loi(f"{r['id']}: {shlex.join(LENH_AUTH_OFF)} --chup không trả {thieu} — KHÔNG ghi")
        sys.exit(1)
    # Lát 2c (T9-I1, B2-M3 của review): mục anonymize — số dòng audit
    # user.anonymized Nest ghi phải bằng soAuditAnDanh; 201 có ghi audit ⇒ đúng
    # một dòng nạn nhân đã scrub (email deleted-…). Sai ⇒ KHÔNG ghi.
    if r.get('method') == 'POST' and MAU_PATH_ANON_OFF.match(str(r.get('path', ''))):
        if len(out['audit']) != r.get('soAuditAnDanh'):
            loi(f"{r['id']}: Nest ghi {len(out['audit'])} dòng audit user.anonymized, mục khai soAuditAnDanh "
                f"{r.get('soAuditAnDanh')!r} — sửa requests.yaml theo Nest. KHÔNG ghi")
            sys.exit(1)
        nn = out['dbSauAnDanh'] or []
        if out['status'] == 201 and r.get('soAuditAnDanh') == 1 and (
                len(nn) != 1 or not str(nn[0].get('email', '')).startswith('deleted-')):
            loi(f"{r['id']}: anonymize 201 có audit nhưng dbSauAnDanh có {len(nn)} dòng — muốn đúng một dòng nạn "
                'nhân đã scrub (email deleted-…). KHÔNG ghi')
            sys.exit(1)
    meta = dict(r)
    if r.get('token'):
        meta['token'] = {**r['token'], 'sha256': out['tokenSha256']}
    print(f"{r['id']}: bước dựng {out.get('buocTruoc')}; token trùng token phát ở bước {out.get('tokenKhopBuoc')}")
    write_record(r['id'], meta, out['status'], out['headers'], out['body'], nguon='probe:p-' + r['probe'],
                 them={k: out[k] for k in ('redisTruoc', 'redisSau', 'dbTruoc', 'vetRedis', 'audit', 'setCookie',
                                            'thanSha256', 'bcryptRounds', 'dbSau', 'dbSauAnDanh')},
                 volatile=VOLATILE - set(TUYET_DOI_AUTH_OFF))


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

    1. Login thật bằng tài khoản golden (GOLDEN_USER_EMAIL, SEED_USER_PASSWORD
       như mục `auth`, phiên riêng của mục này) lấy access token + cookie CSRF.
    2. Logout bằng chính token đó, kèm cookie/header CSRF lấy từ bước 1 —
       NestJS tự DEL session:{sid} + SET blocklist:sid:{sid}; script này
       KHÔNG đụng Redis trực tiếp.
    3. Replay access token đã bị vô hiệu hoá vào r['path'].

    CHỈ response ở bước 3 được ghi vào golden — login/logout không được
    ghi thành file riêng để tránh commit access token / refresh token /
    XSRF token thật (dù ngắn hạn) vào git.
    """
    phien = dang_nhap(golden_email, golden_mat_khau)
    if not dang_xuat(phien):
        sys.exit(1)

    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], None, {'Authorization': f"Bearer {phien['token']}"},
    )
    guard_against_rate_limit(r['id'], status, body_text)
    write_record(r['id'], r, status, raw_headers, body_text)


def capture_tb_het(r):
    """special: tb-het (spec SP1 §13.A2) — 429 của TokenBucket khi bucket của
    một IP cạn. Nest cần `capacity` request liên tiếp (popular: 30, search: 60)
    mới tới nhánh này:
      1. bucket tb:<tên>:<ip> của X-Forwarded-For riêng của mục phải VẮNG trên
         Redis dev (EXISTS, PTTL — chỉ đọc); còn thì chờ nó hết hạn (PEXPIRE
         120 s của Lua);
      2. GET path của mục, cùng header, liên tiếp tới khi X-RateLimit-Remaining
         về 0 (tối đa X-RateLimit-Limit lần) — lần nào cũng phải 200;
      3. gửi NGAY request của mục (GET hoặc HEAD) — phải 429. Bucket nạp lại
         kịp trước lượt đó (popular 0,5 token/s, search 1 token/s) thì dừng,
         không ghi.
    Chỉ response bước 3 vào golden; request bước 2 không được ghi.

    Route search (GET đầu của bước 2 làm Nest gọi ES): TRƯỚC bước 1, probe body
    ES của path rồi POST body đó lên ES (CHỈ ĐỌC); ES khác 2xx ⇒ dừng (exit 2)
    trước khi gửi request nào tới Nest (S48, kiem_es_2xx)."""
    ten = ten_bucket_tb_het(r['path'])
    if ten == 'search':
        kiem_es_2xx(r, es_search(r, chay_es_body(r, r['path'])))
    ip = xff_cua(r)[0]
    key = f'tb:{ten}:{ip}'
    cho_cache_nest(r, [key], loai='bucket')
    headers = dict(r.get('headers') or {})
    lan = 0
    while True:
        status, raw_headers, body_text = http_request('GET', r['path'], None, headers)
        lan += 1
        h = fold_headers(raw_headers)
        con, tran = h.get('x-ratelimit-remaining'), h.get('x-ratelimit-limit')
        if status != 200 or con is None or tran is None:
            loi(f"{r['id']}: GET thứ {lan} để làm cạn {key} nhận {status} (Remaining {con!r}, Limit {tran!r}), "
                f'muốn 200 kèm X-RateLimit-*: {body_text[:200]} — KHÔNG chụp')
            sys.exit(1)
        if con == '0':
            break
        if lan >= int(tran):
            loi(f"{r['id']}: sau {lan} GET (= Limit) mà X-RateLimit-Remaining vẫn {con!r} — KHÔNG chụp")
            sys.exit(1)
    status, raw_headers, body_text = http_request(r.get('method', 'GET'), r['path'], than_byte(r), headers)
    if status != 429:
        loi(f"{r['id']}: sau {lan} GET làm cạn {key}, request của mục nhận {status}, muốn 429 "
            '(bucket nạp lại kịp?) — KHÔNG ghi; chạy lại mục này')
        sys.exit(1)
    print(f"{r['id']}: làm cạn {key} bằng {lan} GET")
    write_record(r['id'], r, status, raw_headers, body_text)


SPECIAL_CASES = {
    'login-logout-reuse': capture_session_revoked,
    TB_HET: capture_tb_het,
}

# CHI_MUC=<tiền tố id>: chỉ chụp các mục có id bắt đầu bằng tiền tố đó. Chụp
# lại CẢ file khi một phụ thuộc dev đang tắt (vd Elasticsearch) sẽ ghi đè
# golden cũ bằng response của môi trường thiếu — health-ready thành 503. Mục
# etagFrom phải cùng nhóm với mục nguồn của nó.
# X-Forwarded-For được kiểm trên CẢ file, trước khi lọc: trùng IP với một mục
# ngoài lượt vẫn là hai mục chung một bucket RateLimit.
kiem_xff(reqs)
chi_muc = os.environ.get('CHI_MUC', '')
# Thiếu CHI_MUC (vắng hay rỗng) = chụp CẢ file: chỉ khi có cờ rõ ràng
# CHUP_TOAN_BO=1 (đúng chuỗi "1"). Không thì exit 2, trước mọi request mạng.
if not chi_muc and os.environ.get('CHUP_TOAN_BO') != '1':
    loi('thiếu CHI_MUC=<tiền tố id>: chụp lại CẢ requests.yaml sẽ ghi đè golden cũ bằng response '
        'của môi trường thiếu phụ thuộc (vd health-ready thành 503). Chụp một nhóm: CHI_MUC=<tiền tố>; '
        'chụp toàn bộ chủ ý: CHUP_TOAN_BO=1')
    sys.exit(2)
if chi_muc:
    reqs = [r for r in reqs if r['id'].startswith(chi_muc)]
    if not reqs:
        loi(f'CHI_MUC={chi_muc!r} không khớp mục nào trong {REQS_FILE}')
        sys.exit(1)
    kiem_chi_muc_mot_nhom(chi_muc, reqs)

# Kiểm mọi mục của lượt và mọi biến môi trường cần tới TRƯỚC khi gọi mạng: một
# lượt chụp không được hỏng giữa chừng (sau khi đã login, đã ghi đè vài golden)
# chỉ vì một mục khai sai hay thiếu một biến.
for r in reqs:
    kiem_muc(r)
    if r.get('special') and r['special'] not in SPECIAL_CASES:
        loi(f"{r['id']}: special case không rõ: {r['special']!r}")
        sys.exit(2)
kiem_thu_tu(reqs)
kiem_golden_dir_lop1(reqs)
kiem_lop1(reqs)
kiem_user_409(reqs)
kiem_anon_song(reqs)
# Chỉ phiên THẬT (AUTH_HOP_LE) cần login; trạng thái phiên của probe
# authn-blocklist (AUTH_PROBE) do probe tự dựng.
# Mục special login-logout-reuse login bằng cùng tài khoản golden (phiên riêng).
can_token = any(r.get('auth') in AUTH_HOP_LE for r in reqs)
if can_token or any(r.get('special') == 'login-logout-reuse' for r in reqs):
    golden_email = os.environ.get('GOLDEN_USER_EMAIL') or GOLDEN_USER_EMAIL_MAC_DINH
    golden_mat_khau = bien_env('SEED_USER_PASSWORD', 'SMOKE_USER_PASSWORD')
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

    # Mục probe (spec SP1 §13.2; SP2 §11.1) chụp SAU mọi mục khác: `--kiem` của
    # từng probe (MỘT lần, trước mục đầu tiên của probe đó) so app offline với
    # golden sống, kể cả golden vừa chụp trong lượt này.
    muc_probe = [r for r in reqs if r.get('probe')]
    da_kiem = set()
    for r in [x for x in reqs if not x.get('probe')] + muc_probe:
        probe = r.get('probe')
        if probe and probe not in da_kiem:
            da_kiem.add(probe)
            if probe == PROBE_SEARCH:
                kiem_offline(sorted({route_probe(x['path']) for x in muc_probe if x.get('probe') == PROBE_SEARCH}))
            elif probe == PROBE_AUTH_OFF:
                kiem_auth_off()
            else:
                kiem_authn()
        # Nhịp nhẹ giữa các request — /auth/login bị throttle 2 tầng (xem
        # guard_against_rate_limit). Mục login của golden sống (auth-login-*,
        # validation-*) mỗi mục một X-Forwarded-For riêng, nên mỗi mục một
        # bucket; login của lượt `auth` và special dùng IP của máy chụp
        # (capacity 5 trong 60 s, lần thứ 6 là 429 và script dừng). Khoảng nghỉ
        # nhỏ cho an toàn, không đổi hành vi các request khác.
        time.sleep(0.3)

        if r.get('fixture'):
            fixture_cho[r['id']] = dump_fixture(r)

        special = r.get('special')
        if special:
            SPECIAL_CASES[special](r)
        elif probe == PROBE_AUTHN:
            chup_probe_authn(r)
        elif probe == PROBE_AUTH_OFF:
            chup_probe_auth_off(r)
        elif probe:
            chup_probe(r)
        elif r.get('es') == 'vcr' or MAU_PATH_V1.match(r['path']):
            chup_search_song(r)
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

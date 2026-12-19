#!/usr/bin/env node
// scripts/probe/p-auth-offline.mjs
//
// SP2 lát 2a, Task 11 (spec SP2 §10.2(b) "Golden offline", §11.5 bảng "Golden
// offline"; A2, A13, A27, A42, A43; hợp đồng 2a §2 "Task 11"): app NestJS
// OFFLINE cho golden của POST /api/v1/auth/refresh, /auth/logout mà Nest sống
// không cho chụp — refresh/logout thành công, dùng lại, sau logout, user bị xoá,
// đuổi phiên, perms vắng, phiên lạ, 429, production. scripts/capture-golden.sh
// gọi probe này cho mục `probe: auth-offline`; golden ghi
// "nguon": "probe:p-auth-offline". Mở rộng từ KS2 bang-chung/phien-token/
// nest-offline.cjs (AuthService thật, đồng hồ và uuid cố định) và
// dang-nhap/auth-app-offline.mjs (app tối giản quanh AuthController).
//
// Cách dựng (mẫu scripts/probe/p-search-offline.mjs; mọi class nạp từ
// backend/dist và node_modules của repo NestJS — KHÔNG sửa repo đó):
//   - THẬT: AuthController, AuthService, CsrfService, AuditService,
//     UserAnonymizationService; AuthzService (KHÔNG onModuleInit: mặt tiền chỉ
//     mượn getPermissionsForRole, enforcePermission); 5 APP_GUARD theo thứ tự
//     ADR-001 — JwtAuthGuard, RateLimitGuard, TokenBucketGuard (+
//     TokenBucketRedisStore, Lua thật), FeatureFlagGuard, CsrfGuard; PoliciesGuard
//     (route anonymize); ValidationPipe như main.ts; APP_FILTER
//     HttpExceptionFilter, APP_INTERCEPTOR TransformInterceptor +
//     LoggingInterceptor; middleware CorrelationId/DrainTracker/HttpMetrics
//     forRoutes('*'); enableCors, setGlobalPrefix('api/v1'), trust proxy 1,
//     apiHelmet, cookieParser; body-parser mặc định của Nest. JwtModule với
//     secret CI công khai. Không cron, không consumer, không Swagger.
//   - Prisma: PrismaService THẬT trên DATABASE TEST — PROBE_DATABASE_URL (Go dựng
//     bằng test/testdb + NapSeed: tên database phải là schema_selftest_<12 hex>),
//     hoặc, vắng biến đó, probe tự dựng một database cùng luật testdb
//     (CREATE DATABASE schema_selftest_<12 hex> TEMPLATE template0 trên
//     DIRECT_URL; db/schema.sql, test/testdb/seed/rbac.sql, auth-seed.sql) và
//     DROP khi xong. Không bao giờ chạm DB dev. Đầu mỗi mục nạp lại
//     auth-seed.sql (idempotent: dòng bị xoá hay sửa về đúng seed) rồi đặt
//     password của mọi tài khoản seed là bcrypt (cost 10) của một mật khẩu ngẫu
//     nhiên của lượt chạy (không in, không ghi).
//   - Redis: ioredis THẬT vào DB 15 (REDIS_HOST/PORT/PASSWORD; bỏ qua REDIS_DB).
//     Client của app được bọc sendCommand: ghi MỌI lệnh (kể cả lệnh trong
//     pipeline) của request đích, tên viết hoa, tham số String(x). FLUSHDB đầu
//     mỗi mục, sau khi CLIENT INFO của chính kết nối đó có db=15. Mọi người
//     dùng DB 15 đi dưới CÙNG khoá file
//     ${TMPDIR:-/tmp}/flash-sale-golang-redis-db15.lock
//     (test/testredis.DuongDanKhoa): bên gọi giữ khoá thì đặt
//     PROBE_KHOA_DB15=da-giu; không thì probe tự chạy lại chính nó dưới
//     `flock <khoá>` (chờ tối đa CHO_KHOA_DB15_TOI_DA giây). Redis DB 15 nằm
//     CHUNG instance với dev DB 0/1 của Nest (và dự án khác): app offline chỉ
//     gửi lệnh qua client DB 15, bước redisLenh chỉ lệnh của LENH_REDIS_DUOC.
//   - Đồng hồ: Date toàn cục thay bằng đồng hồ ảo — Date.now() và new Date()
//     không tham số trả msAo (đứng yên trong một request; Prisma ghi created_at
//     theo nó). crypto.randomUUID (sid) và crypto.randomBytes(32) (XSRF) lấy từ
//     hàng đợi của bước đang chạy; request đích phải dùng ĐÚNG hết hangDoi của
//     mục, không thiếu không thừa. Mọi request gửi X-Correlation-ID, nên
//     randomUUID chỉ cấp sid.
//   - Secret: chỉ chạy với secret CI công khai của .github/workflows/ci.yml
//     (JWT_SECRET=ci-secret, JWT_REFRESH_SECRET=ci-refresh-secret), không bao
//     giờ secret dev. NODE_ENV=production chỉ cho mục auth-off-prod-* (cookie
//     Secure); mục khác cần NODE_ENV khác production.
//
// Các chế độ (Task 11: --chup, --kiem; Task 12: --dua, --phuc-vu):
//   --chup <file.json>   file: {"muc": <mục probe auth-offline của requests.yaml>}.
//                        Chạy các bước `truoc`, dump Redis (redisTruoc), rồi gửi
//                        request đích (token dựng từ `token`, ký HMAC bằng secret
//                        CI). In MỘT dòng JSON cuối: {"status", "headers": [[tên,
//                        giá trị]…] (Set-Cookie thay bằng chỗ giữ), "body": thân
//                        đã thay JWT bằng {"$jwt":{header,payload,sha256}},
//                        "thanSha256", "setCookie": [CookieChuan], "vetRedis",
//                        "redisTruoc", "dbTruoc", "redisSau", "audit",
//                        "tokenSha256", "tokenKhopBuoc", "buocTruoc"}. Hỏng (bước
//                        login không 201, hàng đợi lệch, token.sha256 lệch) ⇒
//                        exit 1.
//   --kiem [--route refresh,logout,login,register,chung]
//                        KIỂM ĐỘ TRUNG THỰC: replay mọi golden SỐNG auth-* và
//                        validation-* (không probe) của $GOLDEN_DIR/responses
//                        qua app offline — thân theo luật ThanByte, Content-Type
//                        application/json chỉ khi headers chưa khai (mọi
//                        hoa/thường), X-Forwarded-For của golden; golden `auth:
//                        golden` thì login ở app offline rồi gửi Bearer — phải
//                        ra đúng status, mọi header không volatile và thân. Route
//                        theo path (validation-* tới /auth/login ⇒ login). Mỗi
//                        route refresh, logout, login, register cần ≥ 3 golden
//                        sống. Lệch hay thiếu ⇒ exit 1.
// capture-golden.sh chạy --kiem một lần trước khi ghi golden auth-off-* nào.
//   --dua <file.json>    ORACLE RACE NB-031 (spec SP2 §10.1 "vết race NB-031",
//                        §5.4; KS2 PT-C3, DN-C3): file {"ten", "nhanh",
//                        "xenKe": ["A:2","B:*","A:*"]}. Login (HTTP, đồng hồ
//                        ảo MS_LOGIN_DUA) phát R0, rồi HAI lời gọi
//                        AuthService.refreshTokens(R0) THẬT ở MS_DUA (khác giây
//                        login) — luồng A và B, mỗi luồng trong RequestContext
//                        riêng. Mọi lệnh Redis của hai luồng bị GIỮ ở
//                        sendCommand tới lượt: mỗi đoạn "L:n" cho luồng L chạy
//                        n lệnh ("*": tới khi xong), rồi chờ L dừng ở lệnh kế
//                        (hay xong) trước khi sang đoạn sau — nên SQL và audit
//                        giữa hai lệnh cũng rơi đúng chỗ. In MỘT dòng JSON:
//                        {"ten", "nhanh", "xenKe", "dongHoLogin", "dongHo",
//                        "cookie": {header, payload, sha256} (R0 dựng lại được
//                        bằng secret CI), "nguon", "redisTruoc", "ketQua":
//                        {A, B}, "vet": [{luong, lenh, traVe}], "audit":
//                        [{luong, …}], "redisSau", "sau": {accessThang}} —
//                        sau = JwtAuthGuard THẬT trên access của bên thắng.
//                        Đoạn hết mà còn luồng dở ⇒ exit 1.
//                        internal/iam/auth/testdata/dua-nb031.jsonl là output
//                        của chế độ này (một dòng mỗi ca).
//   --phuc-vu <cổng> --dieu-khien <cổng>
//                        APP CHO AUTHDIFF (spec SP2 §10.4, A44; hợp đồng 2a §2
//                        "Task 12"): app nghe 127.0.0.1:<cổng>, cổng điều khiển
//                        riêng nghe 127.0.0.1:<cổng điều khiển> (0 ⇒ hệ điều
//                        hành chọn). Sẵn sàng thì in MỘT dòng {"sanSang":true,
//                        "cong":…, "congDieuKhien":…}. Điều khiển (JSON):
//                          POST /__dieu-khien/dong-ho {"ms": n}  đặt đồng hồ ảo;
//                          POST /__dieu-khien/hang-doi {"uuid": […], "hex32": […]}
//                            thay hàng đợi;
//                          POST /__dieu-khien/xoa  chờ audit, kiểm db=15 rồi
//                            FLUSHDB, nạp lại seed + mật khẩu, xoá vết và hàng đợi;
//                          GET /__dieu-khien/vet  chờ audit, trả {"vet": [lệnh…],
//                            "hangDoi": {"uuid", "hex32" còn lại, "loi"}} rồi xoá
//                            vết và lỗi hàng đợi.
//                        Vết ghi MỌI lệnh của client app. Hàng đợi rỗng mặc định:
//                        lấy quá thì ghi lỗi (randomUUID, randomBytes(32) không
//                        được rơi về ngẫu nhiên thật mà không ai biết). Dừng khi
//                        stdin đóng hay nhận SIGTERM/SIGINT.
//
// Lát 2b, Task 10 (spec SP2 §12.5.3; hợp đồng 2b §2 Task 10) — --chup thêm:
//   - request đích POST /api/v1/auth/login, /auth/register;
//   - thân văn bản (body) mang dấu thay «matkhau» (mật khẩu của lượt) và
//     «matkhau-dai» (mật khẩu lượt + "x" tới đúng 100 ký tự), thay trước khi
//     gửi; dấu ở bodyB64, bodyLap, header hay bước dựng ⇒ hỏng;
//   - PROBE_BCRYPT_ROUNDS (mặc định 10): BCRYPT_ROUNDS của ConfigService giả và
//     cost băm mật khẩu seed; output ghi bcryptRounds;
//   - đầu mỗi mục (datLaiDB): xoá trigger thử, trả default cột id về
//     public.uuid_generate_v7(), nạp lại auth-seed.sql, xoaUserNgoaiSeed(), đặt
//     password của MỌI dòng iam.users = hash mật khẩu lượt;
//   - năm bước dựng: redisLenh [lệnh, đối số…] (MỘT lệnh trên DB 15; lỗi Redis
//     ⇒ hỏng), suaUser {id, status?, deleted?, password?}, idUserMoi <uuid>
//     (ALTER … SET DEFAULT tới hết request đích), commitLoi (constraint trigger
//     hoãn của spec SP2 §12.5.4 tới hết request đích), loginSai {email, lap}
//     (login mật khẩu SaiMatKhau1, mỗi lần phải 401 "Email hoặc mật khẩu không
//     chính xác"); bước login phải 201. dbTruoc ghi thêm "suaUser <uuid>
//     <cột>=<giá trị>…", "idUserMoi <uuid>", "commitLoi";
//   - output thêm "bcryptRounds" và "dbSau": dòng iam.users của email trong
//     thân (JSON, hay urlencoded khi thân không phải JSON) sau request đích,
//     password dạng {phienBan, cost, khopMatKhauThu, khop72Dau} với mật khẩu thử
//     = trường password (chuỗi) của thân, không có ⇒ mật khẩu lượt.
//
// Chế độ của lát 2b, Task 2 (spec SP2 §12.3, §12.5.4, §12.7 Task 2, §12.8 mục
// 1; hợp đồng 2b §2 "Task 2", §3 mục 4, 5). Mọi dòng JSON ra stdout; oracle mở
// đầu bằng dòng {"_dau": …} do chính probe in. XFF của probe: 10.122.0.<n>.
//   --do-sau [--route login,register] [--hinh mang,object,…]
//                        NGƯỠNG ĐỘ SÂU THÂN (ID-034): cha KHÔNG giữ khoá DB 15
//                        và không mở Redis; nhận PROBE_DATABASE_URL hay tự dựng
//                        database test. Mỗi điểm đo là MỘT tiến trình con mới
//                        (JIT lạnh) `--do-sau-mot`, chạy dưới flock riêng. Với
//                        mỗi (route, hình): tìm nhị phân trên [500, 4000] độ sâu
//                        nhỏ nhất mà ít nhất một trong 3 tiến trình ra 500 ⇒
//                        dòng "nguong"; T = min các ngưỡng; kiểm T−1 cho mọi
//                        (route, hình) bằng 5 tiến trình (có 500 ⇒ T := T−1, kiểm
//                        lại); kiểm 4000 (mọi hình, 3 lần) và 50000 (chỉ mang, 3
//                        lần) phải 500. Dòng {"loai":"diem"|"nguong"|"tomTat",…};
//                        một kiểm không đạt ⇒ vẫn in tomTat, exit 1.
//   --do-sau-mot <route> <hình> <độ sâu> <lần>
//                        Một điểm đo: FLUSHDB DB 15, gửi đúng MỘT POST
//                        /api/v1/auth/<route> với thân lồng sâu theo hình, in
//                        {"status","msg"}.
//   --dua-dangky         ORACLE ĐUA P2002 (NB-044): hai POST register THẬT (A, B)
//                        cùng email mới; móc query của pg ép lịch A BEGIN, A
//                        SELECT; B BEGIN, B SELECT; A INSERT, Redis, COMMIT; B
//                        INSERT ⇒ 23505 ⇒ ROLLBACK. In _dau rồi MỘT dòng.
//   --han-tx [--ca <tên>]
//                        ORACLE THỜI HẠN TRANSACTION của register (Prisma
//                        production: timeout 5000, maxWait 2000): năm ca
//                        het-han-luc-bam, het-han-sau-insert,
//                        insert-cho-khoa-rollback, insert-cho-khoa-commit,
//                        pool-can (cuối cùng: ca này để lại một kết nối "idle in
//                        transaction" trong pool của Prisma, NB-056). In _dau rồi
//                        mỗi ca một dòng; không ghi mốc ms.
// Lát 2c, Task 2(d) (spec SP2 §13.1 M2, §13.4.1; hợp đồng 2c §2 Task 2(d)):
//   --vet-policies       ORACLE VẾT CoQuyen (PoliciesGuard → AuthzService.enforcePermission,
//                        NB-049): tự đứng, không đọc requests.yaml. Năm ca cố định
//                        admin-lanh, admin-am, user-lanh, user-am, seller-am: mỗi ca
//                        FLUSHDB DB 15 (CLIENT INFO db=15), datLaiDB (nạp lại seed,
//                        xoaUserNgoaiSeed, mật khẩu lượt), login (XFF 10.122.1.<k>),
//                        ca "lanh" thì DEL perms:<role> (lệnh của LENH_REDIS_DUOC),
//                        rồi POST /api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/
//                        anonymize (uuid đích không tồn tại) với Bearer + cặp CSRF của
//                        login, thân {}, X-Correlation-ID vet-policies-<ca>. In _dau rồi
//                        mỗi ca {"ca","role","perm","status","msg","vet":[[lệnh, đối
//                        số…]…] (mọi lệnh của request đích trên perms:<role>, đúng thứ
//                        tự),"sqlQuyen" (số câu SQL đọc quyền — chỉ để đọc),"ttlSau"
//                        (TTL perms:<role> sau request, giây; không tất định ±3 s),
//                        "phanTu" (SCARD)}. Chốt thêm (exit 2 trước I/O):
//                        PROBE_CONG_APP (cổng nghe của app, mặc định 0) sai dạng hay
//                        ∈ {8000, 8100, 8180}; xoá NEST_UPSTREAM, GO_UPSTREAM trước
//                        khi nạp app; request chỉ tới 127.0.0.1:<cổng app vừa mở>.
// Id user mới (DB sinh) thay bằng «uid» (--han-tx) / «uidA» (--dua-dangky), và
// sha256 của refresh token phát cho id đó — kiểm lại bằng cách ký lại token với
// secret CI — thay bằng «hashRefresh» / «hashRefreshA»: oracle không phụ thuộc
// id ngẫu nhiên. Không ghi token, mật khẩu, hash mật khẩu.
//
// Không in, không ghi token, cookie, mật khẩu hay hash: thân, Set-Cookie và
// token ra ngoài đều ở dạng {header, payload, sha256}; vết và dump Redis chỉ có
// sha256 của refresh token (Nest không lưu token thô).
//
// Chạy (từ gốc repo Go; Node v24.15.0, backend đã build, .env đã nạp cho
// DIRECT_URL/REDIS_*):
//   JWT_SECRET=ci-secret JWT_REFRESH_SECRET=ci-refresh-secret NODE_ENV=development \
//     node scripts/probe/p-auth-offline.mjs --kiem
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// GOLDEN_DIR (mặc định test/golden), PROBE_DATABASE_URL, PROBE_NEST_LOG=1,
// PROBE_MAT_KHAU (authdiff: cùng mật khẩu của lượt cho app N và app G),
// PROBE_BCRYPT_ROUNDS (số nguyên 4–31, mặc định 10).
'use strict';

import { AsyncLocalStorage } from 'node:async_hooks';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';
import zlib from 'node:zlib';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-auth-offline: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(2);
}

// --vet-policies (lát 2c): app offline không biết, không nghe địa chỉ sống nào —
// xoá NEST_UPSTREAM, GO_UPSTREAM; cổng nghe PROBE_CONG_APP (mặc định 0 = ngẫu
// nhiên); sai dạng hay 8000, 8100, 8180 (proxy, Nest, Go sống) ⇒ exit 2 trước
// mọi I/O (cả trước khoá DB 15).
const CHE_DO_VET_POLICIES = process.argv.slice(2).includes('--vet-policies');
let CONG_APP_VET = 0;
if (CHE_DO_VET_POLICIES) {
  delete process.env.NEST_UPSTREAM;
  delete process.env.GO_UPSTREAM;
  const tho = process.env.PROBE_CONG_APP ?? '0';
  if (!/^[0-9]{1,5}$/.test(tho) || Number(tho) > 65535 || [8000, 8100, 8180].includes(Number(tho))) {
    console.error(`p-auth-offline: PROBE_CONG_APP=${JSON.stringify(tho)}: cần số 0–65535, không bao giờ 8000, 8100, 8180 (proxy, Nest, Go sống)`);
    process.exit(2);
  }
  CONG_APP_VET = Number(tho);
}

// Khoá file chung của Redis DB 15: $TMPDIR (vắng hay rỗng thì /tmp) +
// /flash-sale-golang-redis-db15.lock — đúng test/testredis.DuongDanKhoa
// (os.TempDir của Go) và KHOA_DB15 của scripts/capture-golden.sh. KHÔNG dùng
// os.tmpdir(): Node lùi về TMP, TEMP khi vắng TMPDIR, ra khoá khác Go/Python.
// Cha của --do-sau không giữ khoá (mỗi tiến trình con tự chạy dưới flock); cha
// chạy dưới khoá thì con chờ khoá mãi ⇒ exit 2. Tự giữ khoá: thử `flock -n`
// trước; bận thì in "chờ khoá DB 15" rồi `flock -w CHO_KHOA_DB15_TOI_DA` (giây,
// mặc định 1800; hết ⇒ exit 2).
const DUONG_KHOA = path.join(process.env.TMPDIR || '/tmp', 'flash-sale-golang-redis-db15.lock');
const LA_CHA_DO_SAU = process.argv.slice(2).includes('--do-sau');
if (LA_CHA_DO_SAU && process.env.PROBE_KHOA_DB15 === 'da-giu') {
  console.error('p-auth-offline: --do-sau không chạy dưới khoá DB 15 (PROBE_KHOA_DB15=da-giu) — mỗi tiến trình con tự giữ khoá');
  process.exit(2);
}
if (!LA_CHA_DO_SAU && process.env.PROBE_KHOA_DB15 !== 'da-giu') {
  const choToiDa = process.env.CHO_KHOA_DB15_TOI_DA || '1800';
  if (!/^[1-9][0-9]{0,5}$/.test(choToiDa)) {
    console.error(`p-auth-offline: CHO_KHOA_DB15_TOI_DA phải là số giây nguyên 1–999999, có ${JSON.stringify(choToiDa)}`);
    process.exit(2);
  }
  // flock -E: mã thoát khi khoá bận (-n) hay hết -w — khác mọi mã probe trả.
  const MA_BAN = 75;
  const chay = (cho) =>
    spawnSync('flock', [...cho, '-E', String(MA_BAN), DUONG_KHOA, process.execPath, ...process.argv.slice(1)], {
      stdio: 'inherit',
      env: { ...process.env, PROBE_KHOA_DB15: 'da-giu' },
    });
  let r = chay(['-n']);
  if (!r.error && r.status === MA_BAN) {
    console.error(`p-auth-offline: chờ khoá DB 15 ${DUONG_KHOA} (tiến trình khác đang dùng Redis DB 15; tối đa ${choToiDa} s)…`);
    r = chay(['-w', choToiDa]);
    if (!r.error && r.status === MA_BAN) {
      console.error(`p-auth-offline: hết ${choToiDa} s chờ khoá DB 15 ${DUONG_KHOA} — chạy lại khi test Go hay lượt chụp khác dùng DB 15 đã xong`);
      process.exit(2);
    }
  }
  if (r.error) console.error(`p-auth-offline: không chạy được flock ${DUONG_KHOA}: ${r.error.message}`);
  process.exit(r.status ?? 1);
}

const KHOA_ACCESS = 'ci-secret';
const KHOA_REFRESH = 'ci-refresh-secret';
// Secret của token.ky = "khac": không phải secret của server. Cùng chuỗi với
// golden.KhoaKyKhac (test/golden/authoffline.go).
const KHOA_KY_KHAC = 'khoa-khac-golden-offline-sp2a';
if (process.env.JWT_SECRET !== KHOA_ACCESS || process.env.JWT_REFRESH_SECRET !== KHOA_REFRESH) {
  console.error(
    'p-auth-offline: chỉ chạy với secret CI công khai (JWT_SECRET=ci-secret, ' +
      'JWT_REFRESH_SECRET=ci-refresh-secret) — không dùng secret dev',
  );
  process.exit(2);
}

// BCRYPT_ROUNDS của ConfigService giả (AuthService.register băm theo nó) và
// cost băm mật khẩu seed; golden ghi bcryptRounds, replay Go đặt
// cfg.BcryptRounds theo nó. Sai dạng ⇒ exit 2 trước mọi I/O.
const BCRYPT_ROUNDS = process.env.PROBE_BCRYPT_ROUNDS === undefined ? 10 : Number(process.env.PROBE_BCRYPT_ROUNDS);
if (!/^[0-9]+$/.test(process.env.PROBE_BCRYPT_ROUNDS ?? '10') || BCRYPT_ROUNDS < 4 || BCRYPT_ROUNDS > 31) {
  console.error('p-auth-offline: PROBE_BCRYPT_ROUNDS phải là số nguyên 4–31');
  process.exit(2);
}
// Lát 2b: mật khẩu sai cố định của bước loginSai (golden.MatKhauSai; hợp đồng
// 2b §0 "Tài khoản"), thông điệp 401 mà bước đó phải nhận, và hai dấu thay mật
// khẩu của thân (authdiff.DauMatKhau, DauMatKhauDai, DoDaiMatKhauDai).
const MAT_KHAU_SAI = 'SaiMatKhau1';
const MSG_SAI_MAT_KHAU = 'Email hoặc mật khẩu không chính xác';
const DAU_MAT_KHAU = '«matkhau»';
const DAU_MAT_KHAU_DAI = '«matkhau-dai»';
const DO_DAI_MAT_KHAU_DAI = 100;
// Lệnh mà bước redisLenh được gửi: lệnh ghi đơn giản trên một key, chữ hoa,
// đúng như liệt kê (golden.LenhRedisDuoc; LENH_REDIS_DUOC của
// capture-golden.sh). Redis DB 15 nằm chung instance với dev: lệnh xuyên DB
// hay toàn server (SELECT, SWAPDB, MOVE, FLUSHALL, FLUSHDB, CONFIG, EVAL…)
// không bao giờ được gửi (sự cố 2026-10-07: SWAPDB 15 0 xoá dữ liệu dev).
const LENH_REDIS_DUOC = ['SET', 'HSET', 'ZADD', 'SADD', 'INCR', 'EXPIRE', 'PEXPIRE', 'DEL'];

// ---- chốt NB-058: đầu (test/integration trích đoạn này chạy như hàm thuần) ----

// laCaTreoNB058 (lát 2c, spec SP2 §13.7 điểm 5; hợp đồng 2c §2 Task 8, §0 mục
// 6): cùng định nghĩa với authdiff.LaCaTreoNB058 (test/shadow/authdiff/treo.go).
// Thân (văn bản JSON) khớp MỘT trong hai luật (OR):
//   - luật object: ở bất kỳ tầng nào (kể cả dưới "__proto__", kể cả key trùng),
//     một object mà trong đó có key "$type" mang chuỗi đúng chữ "Decimal" VÀ key
//     "value" mở bằng "{" hay "[";
//   - luật ghép (B1-I1 của review lát 2c): sau giải escape, có token chuỗi (key
//     hay giá trị) đúng chữ "[object Decimal]" ở bất kỳ đâu VÀ key "$type" mang
//     chuỗi đúng chữ "Decimal" ở bất kỳ đâu — Ro của Prisma 7.8.0 ghép object
//     qua prototype nên hai key không cần chung một object.
// Bỏ MỘT BOM UTF-8 đầu; đúng MỘT giá trị gốc (giá trị thứ hai hay rác phía sau
// ⇒ false); JSON không hợp lệ ⇒ false. Nhận Buffer hay chuỗi. Ca treo Nest sau
// UPDATE (decimal.js lặp vô hạn) — không bao giờ gửi tới Nest.
function laCaTreoNB058(than) {
  let s = Buffer.isBuffer(than) ? than.toString('utf8') : String(than);
  if (s.charCodeAt(0) === 0xfeff) s = s.slice(1); // bỏ một BOM
  const n = s.length;
  let i = 0;
  // Bỏ khoảng trắng và dấu phân cách cấu trúc ":" "," (Decoder.Token của Go
  // trả token giá trị, không trả dấu phân cách).
  const trang = () => {
    while (i < n && (s[i] === ' ' || s[i] === '\t' || s[i] === '\n' || s[i] === '\r' || s[i] === ':' || s[i] === ',')) i++;
  };
  // Token kế: trả {d} cho delim { } [ ], {str} cho chuỗi, hay {sca:true}; null ⇒ hỏng.
  const token = () => {
    trang();
    if (i >= n) return { eof: true };
    const c = s[i];
    if (c === '{' || c === '}' || c === '[' || c === ']') {
      i++;
      return { d: c };
    }
    if (c === '"') {
      i++;
      let out = '';
      while (i < n) {
        const ch = s[i++];
        if (ch === '"') return { str: out };
        if (ch === '\\') {
          if (i >= n) return null;
          const e = s[i++];
          if (e === 'u') {
            if (i + 4 > n) return null;
            out += String.fromCharCode(parseInt(s.slice(i, i + 4), 16));
            i += 4;
          } else {
            out += { '"': '"', '\\': '\\', '/': '/', b: '\b', f: '\f', n: '\n', r: '\r', t: '\t' }[e] ?? '\0';
          }
        } else {
          out += ch;
        }
      }
      return null; // chuỗi không đóng
    }
    // số, true, false, null — đọc tới dấu phân cách
    const m = /^(-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?|true|false|null)/.exec(s.slice(i));
    if (!m) return null;
    i += m[0].length;
    return { sca: true };
  };
  // Mỗi tầng object: choKhoa (token kế là key), khoa, decimal, valueMo.
  const ngan = [];
  let co = false;
  let xongGoc = false;
  // Luật ghép: coTag ("[object Decimal]" ở bất kỳ đâu), coType ("$type":
  // "Decimal" ở bất kỳ đâu).
  let coTag = false;
  let coType = false;
  for (;;) {
    const t = token();
    if (!t) return false;
    if (t.eof) return xongGoc && (co || (coTag && coType));
    if (xongGoc) return false; // thêm giá trị sau giá trị gốc
    if (t.d === '}' || t.d === ']') {
      ngan.pop();
      xongGoc = ngan.length === 0;
      continue;
    }
    if (t.str === '[object Decimal]') coTag = true; // key hay giá trị
    const tren = ngan.length > 0 ? ngan[ngan.length - 1] : null;
    if (tren && tren.object && tren.choKhoa) {
      tren.khoa = t.str ?? null;
      tren.choKhoa = false;
      continue;
    }
    if (tren && tren.object) {
      if (typeof t.str === 'string' && tren.khoa === '$type' && t.str === 'Decimal') {
        tren.decimal = true;
        coType = true;
      }
      if ((t.d === '{' || t.d === '[') && tren.khoa === 'value') tren.valueMo = true;
      co = co || (tren.decimal && tren.valueMo);
      tren.choKhoa = true;
    }
    if (t.d === '{') ngan.push({ object: true, choKhoa: true, decimal: false, valueMo: false, khoa: '' });
    else if (t.d === '[') ngan.push({ object: false });
    else if (ngan.length === 0) xongGoc = true; // giá trị gốc là scalar
  }
}

// TRAN_GIAI_NEN: trần byte sau giải nén mà chốt quét (như tranGiaiNen của Go)
// — lớn hơn nhiều trần 100 KB của body-parser.
const TRAN_GIAI_NEN = 8 << 20;

// giaiUTF16, giaiUTF32: Buffer đọc như UTF-16/UTF-32 (be: big-endian) ra
// chuỗi; byte thừa cuối bỏ; giá trị ngoài Unicode hay surrogate (UTF-32) ⇒
// U+FFFD. BOM giữ — laCaTreoNB058 bỏ một BOM.
function giaiUTF16(b, be) {
  const c = Buffer.from(b.subarray(0, b.length - (b.length % 2)));
  if (be) c.swap16();
  return c.toString('utf16le');
}
function giaiUTF32(b, be) {
  let s = '';
  for (let i = 0; i + 4 <= b.length; i += 4) {
    const v = be ? b.readUInt32BE(i) : b.readUInt32LE(i);
    s += v > 0x10ffff || (v >= 0xd800 && v <= 0xdfff) ? String.fromCharCode(0xfffd) : String.fromCodePoint(v);
  }
  return s;
}

// loiChotNB058 (T9-3, B1-I1 của review lát 2c): thông điệp lỗi (luôn nhắc
// "NB-058") khi thân than (Buffer) gửi với header h (object tên ⇒ giá trị, tên
// không phân biệt hoa thường) là — hay có thể là — ca treo NB-058 theo văn bản
// mà body-parser của Nest đưa tới JSON.parse; null khi qua. Cùng luật với
// authdiff.ChotThanNB058, trừ hai chỗ JS dùng chính zlib của Node như
// body-parser: br được giải (Go từ chối), và giải nén lỗi (vd rác sau member
// gzip — body-parser 400) ⇒ chỉ byte thô (Go quét thêm phần đã giải).
//   - Content-Encoding (tách dấu phẩy, bỏ khoảng trắng, chữ thường; identity
//     và rỗng bỏ qua): gzip, x-gzip ⇒ gunzip; deflate ⇒ inflate (zlib); br ⇒
//     brotliDecompress; mã khác hay hơn một mã ⇒ từ chối.
//   - Charset (mọi Content-Type; chuẩn hoá như iconv-lite: chữ thường, bỏ ký tự
//     ngoài [0-9a-z]): utf16/ucs2 ⇒ quét thêm UTF-16 LE và BE; utf32/ucs4 ⇒ thêm
//     UTF-32 LE và BE; utf7 ⇒ từ chối; charset khác ⇒ chỉ byte thô.
function loiChotNB058(than, h) {
  if (!than || than.length === 0) return null;
  const dong = (ten) =>
    Object.entries(h ?? {})
      .filter(([k]) => k.toLowerCase() === ten)
      .map(([, v]) => String(v));
  const ma = dong('content-encoding')
    .flatMap((v) => v.split(','))
    .map((m) => m.trim().toLowerCase())
    .filter((m) => m !== '' && m !== 'identity');
  const ungVien = [than];
  if (ma.length > 1) {
    return `chốt NB-058: Content-Encoding hơn một mã ${JSON.stringify(ma)} — không suy được văn bản Nest thấy, từ chối`;
  }
  if (ma.length === 1) {
    const giai = { gzip: zlib.gunzipSync, 'x-gzip': zlib.gunzipSync, deflate: zlib.inflateSync, br: zlib.brotliDecompressSync }[ma[0]];
    if (!giai) return `chốt NB-058: Content-Encoding lạ ${JSON.stringify(ma[0])} — không giải được để quét ca treo, từ chối`;
    try {
      ungVien.push(giai(than, { maxOutputLength: TRAN_GIAI_NEN }));
    } catch {
      // body-parser cũng lỗi (400/413) trước JSON.parse: chỉ byte thô.
    }
  }
  let u16 = false;
  let u32 = false;
  for (const v of dong('content-type')) {
    const ten = v.toLowerCase().replace(/[^0-9a-z]/g, '');
    if (ten.includes('utf7')) {
      return `chốt NB-058: charset utf-7 (Content-Type ${JSON.stringify(v)}) — iconv-lite của Nest giải được, chốt không giải để quét ca treo, từ chối`;
    }
    u16 = u16 || ten.includes('utf16') || ten.includes('ucs2');
    u32 = u32 || ten.includes('utf32') || ten.includes('ucs4');
  }
  for (const b of ungVien) {
    const vb = [b];
    if (u16) vb.push(giaiUTF16(b, false), giaiUTF16(b, true));
    if (u32) vb.push(giaiUTF32(b, false), giaiUTF32(b, true));
    if (vb.some((x) => laCaTreoNB058(x))) {
      return 'chốt NB-058: thân là ca treo NB-058 (Decimal giả trong values: decimal.js của Nest lặp vô hạn sau UPDATE) — không bao giờ gửi';
    }
  }
  return null;
}

// ---- chốt NB-058: cuối ----

// loiLenhRedis: thông điệp lỗi của bước redisLenh thứ i, null khi hợp lệ.
// Hàm thuần — main() gọi cho CẢ danh sách bước trước khi mở database/Redis
// (exit 2), chayBuoc gọi lại ngay trước khi gửi.
function loiLenhRedis(lenh, i) {
  if (!Array.isArray(lenh) || lenh.length === 0 || typeof lenh[0] !== 'string' || lenh[0] === '') {
    return `truoc[${i}].redisLenh: cần [tên lệnh, đối số…]`;
  }
  if (!LENH_REDIS_DUOC.includes(lenh[0])) {
    return `truoc[${i}].redisLenh: lệnh ${lenh[0]} không thuộc ${LENH_REDIS_DUOC.join(', ')} (chỉ lệnh ghi đơn giản trên một key)`;
  }
  return null;
}

// loiLenhRedisMuc: lỗi đầu tiên trong mọi bước redisLenh của mục, null khi
// không có. redisLenh null/vắng = không phải bước redisLenh (golden do Go ghi
// có mọi trường của BuocTruoc, trường không dùng là null).
function loiLenhRedisMuc(muc) {
  for (const [i, b] of (Array.isArray(muc?.truoc) ? muc.truoc : []).entries()) {
    if (b && typeof b === 'object' && b.redisLenh !== undefined && b.redisLenh !== null) {
      const loi = loiLenhRedis(b.redisLenh, i);
      if (loi) return loi;
    }
  }
  return null;
}

const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GOLDEN_DIR = path.resolve(process.env.GOLDEN_DIR ?? path.join(REPO_GO, 'test', 'golden'));
const FILE_SCHEMA = path.join(REPO_GO, 'db', 'schema.sql');
const DIR_SEED = path.join(REPO_GO, 'test', 'testdb', 'seed');
const MAU_TEN_DB = /^schema_selftest_[0-9a-f]{12}$/;

// ---------------------------------------------------------------------------
// Đồng hồ ảo và hàng đợi — đặt TRƯỚC khi nạp Nest.

const DateThat = Date;
let msAo = DateThat.now();
globalThis.Date = new Proxy(DateThat, {
  construct(dich, ts, moi) {
    return Reflect.construct(dich, ts.length === 0 ? [msAo] : ts, moi);
  },
  apply() {
    return new DateThat(msAo).toString();
  },
  get(dich, k, nhan) {
    return k === 'now' ? () => msAo : Reflect.get(dich, k, nhan);
  },
});

const randomUUIDThat = crypto.randomUUID;
const randomBytesThat = crypto.randomBytes;
// hang: null ⇒ không cấp (giá trị thật); {uuid: [], hex32: [], loi: []} ⇒ cấp
// từ hàng đợi; hết hàng ⇒ ghi lỗi và trả giá trị thật (bước dựng thì không
// sao, request đích thì --chup hỏng).
let hang = null;
// --dua-dangky, --han-tx: mỗi luồng HTTP (luongHTTP) một hàng đợi riêng;
// request không thuộc luồng nào dùng `hang`.
let hangLuong = null;
function hangHienTai() {
  const l = hangLuong ? luongHTTP() : undefined;
  return l && hangLuong[l] ? hangLuong[l] : hang;
}
crypto.randomUUID = function (...a) {
  const h = hangHienTai();
  if (h) {
    if (h.uuid.length > 0) return h.uuid.shift();
    h.loi.push('randomUUID gọi khi hàng đợi uuid đã hết');
  }
  return randomUUIDThat.apply(crypto, a);
};
crypto.randomBytes = function (n, cb) {
  const h = n === 32 && typeof cb !== 'function' ? hangHienTai() : null;
  if (h) {
    if (h.hex32.length > 0) return Buffer.from(h.hex32.shift(), 'hex');
    h.loi.push('randomBytes(32) gọi khi hàng đợi hex32 đã hết');
  }
  return randomBytesThat.call(crypto, n, cb);
};

// ---------------------------------------------------------------------------
// Nest

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { ConfigService } = req('@nestjs/config');
const { JwtModule, JwtService } = req('@nestjs/jwt');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const Redis = req('ioredis').default;
const bcrypt = req('bcrypt');
const pg = createRequire(req.resolve('@prisma/adapter-pg'))('pg');

const { AuthController } = dist('modules/auth/auth.controller.js');
const { AuthService } = dist('modules/auth/auth.service.js');
// Nest 475ac71 (4c6c34b): AuthService cần RealtimeSessionRegistry. App offline
// không có gateway nào đăng ký namespace ⇒ disconnectSession không làm gì (như
// pod không mở Socket.IO); phần ngắt socket kiểm ở internal/platform/realtime.
const { RealtimeSessionRegistry } = dist('core/realtime/realtime-session.registry.js');
const { UserAnonymizationService } = dist('modules/auth/services/user-anonymization.service.js');
const { AuthzService } = dist('modules/authz/authz.service.js');
const { CsrfService } = dist('common/csrf/csrf.service.js');
const { CsrfGuard } = dist('common/csrf/csrf.guard.js');
const { AuditService } = dist('core/audit/audit.service.js');
const { RedisService } = dist('core/cache/redis.service.js');
const { PrismaService } = dist('core/database/prisma.service.js');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');
const { LoggingInterceptor } = dist('common/interceptors/logging.interceptor.js');
const { JwtAuthGuard } = dist('common/guards/jwt-auth.guard.js');
const { RateLimitGuard } = dist('common/guards/rate-limit.guard.js');
const { TokenBucketGuard } = dist('throttler/token-bucket.guard.js');
const { TokenBucketRedisStore } = dist('throttler/token-bucket-redis.store.js');
const { ThrottlerMetrics } = dist('throttler/throttler.metrics.js');
const { throttlerConfig } = dist('throttler/throttler.config.js');
const { FeatureFlagGuard } = dist('core/feature-flags/feature-flag.guard.js');
const { FeatureFlagsService } = dist('core/feature-flags/feature-flags.service.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { RequestContext } = dist('common/middleware/request-context.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// FRONTEND_URL của môi trường chụp golden sống (access-control-allow-origin).
const FRONTEND_URL = 'http://localhost:3000';

// Đúng tập VOLATILE của scripts/capture-golden.sh (lý do từng header ở đó).
const VOLATILE = new Set([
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
]);

// Tài khoản của test/testdb/seed/auth-seed.sql.
const EMAIL_SEED = [
  ...Array.from({ length: 30 }, (_, i) => `user_0499${41 + i}@flashsale.com`),
  'sp2-seller@flashsale.test',
  'sp2-admin@flashsale.test',
];
// Mật khẩu của lượt chạy: qua LoginDto (≥ 8 ký tự trong [A-Za-z0-9@$!%*?&], có
// chữ và số) — chữ "P", 32 hex, số "1"; hay PROBE_MAT_KHAU (authdiff sinh ngẫu
// nhiên mỗi lượt và đưa cùng giá trị cho app N và app G, để bước login của hai
// lượt gửi cùng byte). Không in, không ghi.
const MAU_MAT_KHAU = /^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/;
const MAT_KHAU = process.env.PROBE_MAT_KHAU ?? 'P' + randomBytesThat.call(crypto, 16).toString('hex') + '1';
if (!MAU_MAT_KHAU.test(MAT_KHAU)) {
  console.error('p-auth-offline: PROBE_MAT_KHAU không qua LoginDto (≥ 8 ký tự [A-Za-z0-9@$!%*?&], có chữ và số)');
  process.exit(2);
}
if (MAT_KHAU.length > DO_DAI_MAT_KHAU_DAI) {
  console.error(`p-auth-offline: PROBE_MAT_KHAU dài hơn ${DO_DAI_MAT_KHAU_DAI} ký tự`);
  process.exit(2);
}
// «matkhau-dai»: mật khẩu lượt + "x" tới đúng 100 ký tự (authdiff.MatKhauDai).
const MAT_KHAU_DAI = MAT_KHAU + 'x'.repeat(DO_DAI_MAT_KHAU_DAI - MAT_KHAU.length);
const HASH_MAT_KHAU = bcrypt.hashSync(MAT_KHAU, BCRYPT_ROUNDS);

// ---------------------------------------------------------------------------
// Database test

function urlCuaDB(goc, ten) {
  const u = new URL(goc);
  u.pathname = '/' + ten;
  return u.toString();
}

function tenDB(url) {
  return decodeURIComponent(new URL(url).pathname.replace(/^\//, ''));
}

async function voiClient(url, f) {
  const c = new pg.Client({ connectionString: url });
  await c.connect();
  try {
    return await f(c);
  } finally {
    await c.end();
  }
}

// Dựng database test như testdb.TaoDatabaseCoSchema + NapSeed(rbac.sql) +
// NapSeed(auth-seed.sql); trả {url, xoa}.
async function taoDBThu() {
  const goc = process.env.DIRECT_URL;
  if (!goc) throw new Error('thiếu DIRECT_URL (nạp .env) hoặc PROBE_DATABASE_URL');
  const ten = 'schema_selftest_' + randomBytesThat.call(crypto, 6).toString('hex');
  await voiClient(goc, (c) => c.query(`CREATE DATABASE ${ten} TEMPLATE template0`));
  const url = urlCuaDB(goc, ten);
  await voiClient(url, async (c) => {
    await c.query('SET check_function_bodies = off');
    await c.query(fs.readFileSync(FILE_SCHEMA, 'utf8'));
    await c.query(fs.readFileSync(path.join(DIR_SEED, 'rbac.sql'), 'utf8'));
    await c.query(fs.readFileSync(path.join(DIR_SEED, 'auth-seed.sql'), 'utf8'));
  });
  return { url, xoa: () => voiClient(goc, (c) => c.query(`DROP DATABASE IF EXISTS ${ten} WITH (FORCE)`)) };
}

let poolDB = null;

// Kiểm poolDB đang ở database test schema_selftest_<12 hex> trước một thao tác
// chỉ được chạy ở đó (trigger thử, ALTER default cột id, xoá user ngoài seed).
async function kiemDBThu(viec) {
  const ten = (await poolDB.query('SELECT current_database() AS ten')).rows[0].ten;
  if (!MAU_TEN_DB.test(ten)) throw new Error(`${viec}: database "${ten}" không phải database test`);
}

// Đầu mỗi mục (lát 2b, hợp đồng 2b §2 Task 10): xoá trigger thử của commitLoi,
// trả default cột id về public.uuid_generate_v7() (idUserMoi), xoá user ngoài
// seed, nạp lại auth-seed.sql (idempotent; sau khi xoá: user ngoài seed mang
// email của một dòng seed đã xoá sẽ chặn INSERT của seed — unique email), rồi
// đặt password của MỌI dòng iam.users là hash mật khẩu của lượt (như
// authdiff.DatMatKhauSeed).
async function datLaiDB() {
  await kiemDBThu('datLaiDB');
  await poolDB.query('DROP TRIGGER IF EXISTS thu_2b_commit_loi ON iam.users');
  await poolDB.query('DROP FUNCTION IF EXISTS public.thu_2b_commit_loi()');
  // Lát 2c: trigger INSERT audit lỗi (bước auditLoi) chỉ sống tới hết request
  // đích; dọn đầu mục kế, và xoá sạch audit của mục trước (anonymize đọc audit
  // theo (action, entity_id), không correlation_id — dòng mục trước không được
  // lẫn). Chỉ trên database test (kiemDBThu ở trên).
  await poolDB.query('DROP TRIGGER IF EXISTS thu_2c_audit_loi ON platform.audit_logs');
  await poolDB.query('DROP FUNCTION IF EXISTS public.thu_2c_audit_loi()');
  await poolDB.query('DELETE FROM platform.audit_logs');
  await poolDB.query('ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT public.uuid_generate_v7()');
  await xoaUserNgoaiSeed();
  await poolDB.query(fs.readFileSync(path.join(DIR_SEED, 'auth-seed.sql'), 'utf8'));
  await poolDB.query('UPDATE iam.users SET password = $1', [HASH_MAT_KHAU]);
}

// Xoá mọi dòng iam.users không có trong test/testdb/seed/auth-seed.sql (so
// theo id của file seed); chỉ trên database test schema_selftest_<12 hex> —
// kiểm tên trước. Trả số dòng đã xoá. Đầu mỗi ca của --dua-dangky, --han-tx.
async function xoaUserNgoaiSeed() {
  await kiemDBThu('xoaUserNgoaiSeed');
  const seed = fs.readFileSync(path.join(DIR_SEED, 'auth-seed.sql'), 'utf8');
  const ids = [...seed.matchAll(/^\s*\('([0-9a-f-]{36})',/gm)].map((m) => m[1]);
  if (ids.length === 0) throw new Error('xoaUserNgoaiSeed: không đọc được id nào trong auth-seed.sql');
  return (await poolDB.query('DELETE FROM iam.users WHERE NOT (id = ANY($1::uuid[]))', [ids])).rowCount;
}

// password ở dạng so được — cùng luật với authdiff.ChuanMatKhau: hash bcrypt
// (60 ký tự, "$2" + a|b|y + "$" + hai chữ số + "$") ⇒ {phienBan, cost,
// khopMatKhauThu, khop72Dau}; khác ⇒ {phienBan: "khac", cost 0, false, false}.
// Không ghi hash.
function chuanMatKhau(hash, thu) {
  const la =
    typeof hash === 'string' && hash.length === 60 && hash.startsWith('$' + '2') && 'aby'.includes(hash[2]) &&
    hash[3] === '$' && hash[6] === '$' && /^[0-9]{2}$/.test(hash.slice(4, 6));
  if (!la) return { phienBan: 'khac', cost: 0, khopMatKhauThu: false, khop72Dau: false };
  return {
    phienBan: hash.slice(1, 3),
    cost: Number(hash.slice(4, 6)),
    khopMatKhauThu: bcrypt.compareSync(thu, hash),
    khop72Dau: bcrypt.compareSync(Buffer.from(thu, 'utf8').subarray(0, 72), hash),
  };
}

// Dòng iam.users của một email (so phân biệt hoa thường) — cùng cột và thứ tự
// với authdiff.DocUser.
async function docUser(email, thu) {
  const { rows } = await poolDB.query(
    `SELECT id::text AS id, email, name, role::text AS role, status, deleted, password,
       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "createdAt",
       to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "updatedAt"
     FROM iam.users WHERE email = $1 ORDER BY id`,
    [email],
  );
  return rows.map(({ password, ...d }) => ({
    id: d.id,
    email: d.email,
    name: d.name,
    role: d.role,
    status: d.status,
    deleted: d.deleted,
    matKhau: chuanMatKhau(password, thu),
    createdAt: d.createdAt,
    updatedAt: d.updatedAt,
  }));
}

// Dòng iam.users của một id (dạng chuẩn) — cùng cột và thứ tự với
// authdiff.DocUserTheoID (DongUser cộng phone, avatar). Lát 2c: anonymize đọc
// nạn nhân THEO id (nanNhan), không theo email (email đổi sau scrub).
async function docUserAD(id, thu) {
  const { rows } = await poolDB.query(
    `SELECT id::text AS id, email, name, role::text AS role, status, deleted, password,
       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "createdAt",
       to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "updatedAt", phone, avatar
     FROM iam.users WHERE id = $1::text::uuid ORDER BY id`,
    [id],
  );
  return rows.map(({ password, ...d }) => ({
    id: d.id,
    email: d.email,
    name: d.name,
    role: d.role,
    status: d.status,
    deleted: d.deleted,
    matKhau: chuanMatKhauAD(password, thu),
    createdAt: d.createdAt,
    updatedAt: d.updatedAt,
    phone: d.phone,
    avatar: d.avatar,
  }));
}

// password dòng nạn nhân anonymize — cùng luật với authdiff.ChuanMatKhauAD
// (B2-M1 của review lát 2c): đúng "__anonymized__" ⇒ {phienBan: "anonymized"}
// (dạng riêng, phân biệt scrub đúng với scrub ghi chuỗi khác); còn lại như
// chuanMatKhau.
function chuanMatKhauAD(hash, thu) {
  if (hash === '__anonymized__') return { phienBan: 'anonymized', cost: 0, khopMatKhauThu: false, khop72Dau: false };
  return chuanMatKhau(hash, thu);
}

// Dòng audit user.anonymized theo entity_id (userId THÔ) — anonymize ghi audit
// correlation_id NULL (user-anonymization.service.ts:49-60), nên tra theo
// (action, entity_id). Cùng cột và thứ tự với authdiff.DocAudit.
async function docAuditAnDanh(entityId) {
  const { rows } = await poolDB.query(
    `SELECT user_id::text AS "userId", action, entity_type AS "entityType", entity_id AS "entityId",
       new_value::text AS nv, ip_address AS "ipAddress", user_agent AS "userAgent", correlation_id AS "correlationId",
       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "createdAt"
     FROM platform.audit_logs WHERE action = 'user.anonymized' AND entity_id = $1 ORDER BY created_at, id`,
    [entityId],
  );
  return rows.map(({ nv, ...d }) => ({
    userId: d.userId,
    action: d.action,
    entityType: d.entityType,
    entityId: d.entityId,
    newValue: nv === null ? null : JSON.parse(nv),
    ipAddress: d.ipAddress,
    userAgent: d.userAgent,
    correlationId: d.correlationId,
    createdAt: d.createdAt,
  }));
}

// Dòng audit của một correlation_id — cùng cột và thứ tự với authdiff.DocAudit.
async function docAudit(corr) {
  const { rows } = await poolDB.query(
    `SELECT user_id::text AS "userId", action, entity_type AS "entityType", entity_id AS "entityId",
       new_value::text AS nv, ip_address AS "ipAddress", user_agent AS "userAgent", correlation_id AS "correlationId",
       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "createdAt"
     FROM platform.audit_logs WHERE correlation_id = $1 ORDER BY created_at, id`,
    [corr],
  );
  return rows.map(({ nv, ...d }) => ({
    userId: d.userId,
    action: d.action,
    entityType: d.entityType,
    entityId: d.entityId,
    newValue: nv === null ? null : JSON.parse(nv),
    ipAddress: d.ipAddress,
    userAgent: d.userAgent,
    correlationId: d.correlationId,
    createdAt: d.createdAt,
  }));
}

// ---------------------------------------------------------------------------
// Redis DB 15

function tuyChonRedis() {
  if (!process.env.REDIS_HOST) throw new Error('thiếu REDIS_HOST (nạp .env)');
  if (process.env.REDIS_DB === '15') {
    // exit 2 (đối số/môi trường sai) ngay lúc nạp module: trước mọi kết nối.
    console.error('p-auth-offline: REDIS_DB = 15 trùng DB thử — không FLUSHDB DB của Nest/Go dev');
    process.exit(2);
  }
  return {
    host: process.env.REDIS_HOST,
    port: Number(process.env.REDIS_PORT || 6379),
    password: process.env.REDIS_PASSWORD || undefined,
    db: 15,
  };
}

const redisQuanTri = new Redis({ ...tuyChonRedis(), lazyConnect: true });
const redisApp = new Redis({ ...tuyChonRedis(), lazyConnect: true });

// Vết lệnh của client app: mọi lệnh (lệnh rời và lệnh của pipeline đều qua
// sendCommand) khi ghiVet bật.
let ghiVet = false;
const vet = [];
const sendCommandThat = redisApp.sendCommand;

function dongLenh(lenh) {
  return [String(lenh.name).toUpperCase(), ...lenh.args.map((x) => (Buffer.isBuffer(x) ? x.toString('utf8') : String(x)))];
}

// --dua: luồng (A/B) của lời gọi đang chạy, và bộ lập lịch giữ lệnh của luồng.
const alsDua = new AsyncLocalStorage();
let lapLich = null;

// --dua-dangky, --han-tx: vết theo luồng HTTP ({luong, lenh}; null ⇒ không
// ghi) và móc làm trễ MỘT lệnh ({khop(dòng lệnh), ms, daDung}: lệnh khớp đầu
// tiên được ghi vết ngay, gửi thật sau ms).
let vetHTTP = null;
let mocRedis = null;

redisApp.sendCommand = function (lenh, ...a) {
  if (ghiVet && lenh && lenh.name) vet.push(dongLenh(lenh));
  if (vetHTTP && lenh && lenh.name) vetHTTP.push({ luong: luongHTTP() ?? null, lenh: dongLenh(lenh) });
  if (mocRedis && !mocRedis.daDung && lenh && lenh.name && mocRedis.khop(dongLenh(lenh))) {
    mocRedis.daDung = true;
    setTimeout(() => sendCommandThat.call(this, lenh, ...a), mocRedis.ms);
    return lenh.promise;
  }
  const luong = lapLich && lenh && lenh.name ? alsDua.getStore() : undefined;
  if (luong) {
    // Command của ioredis tạo promise ngay khi dựng: trả nó bây giờ, gửi lệnh
    // thật khi bộ lập lịch cho tới lượt.
    lapLich.giu(luong, lenh, () => sendCommandThat.call(this, lenh, ...a));
    return lenh.promise;
  }
  return sendCommandThat.call(this, lenh, ...a);
};

async function kiemDB15(client) {
  const info = await client.call('CLIENT', 'INFO');
  if (!/(^| )db=15( |$)/.test(String(info).trim())) throw new Error(`kết nối Redis không ở DB 15: ${info}`);
}

async function flushDB15() {
  await kiemDB15(redisQuanTri);
  await kiemDB15(redisApp);
  await redisQuanTri.flushdb();
}

// Dump DB 15 — cùng dạng với authdiff.DumpRedis (KhoaRedis).
async function dumpRedis() {
  const keys = new Set();
  let con = '0';
  do {
    const [tiep, ds] = await redisQuanTri.scan(con, 'MATCH', '*', 'COUNT', 1000);
    con = tiep;
    for (const k of ds) keys.add(k);
  } while (con !== '0');
  const ra = [];
  for (const k of [...keys].sort()) {
    const kieu = await redisQuanTri.type(k);
    let giaTri;
    if (kieu === 'none') continue;
    if (kieu === 'string') giaTri = await redisQuanTri.get(k);
    else if (kieu === 'set') giaTri = await redisQuanTri.smembers(k);
    else if (kieu === 'list') giaTri = await redisQuanTri.lrange(k, 0, -1);
    else if (kieu === 'zset') {
      const phang = await redisQuanTri.zrange(k, 0, -1, 'WITHSCORES');
      giaTri = [];
      for (let i = 0; i < phang.length; i += 2) giaTri.push([phang[i], Number(phang[i + 1])]);
    } else if (kieu === 'hash') {
      const truong = await redisQuanTri.hkeys(k);
      const gt = truong.length ? await redisQuanTri.hmget(k, ...truong) : [];
      giaTri = truong.map((f, i) => [f, gt[i]]);
    } else throw new Error(`key ${k} kiểu ${kieu}: dump không đọc kiểu này`);
    const pttl = await redisQuanTri.pttl(k);
    ra.push({ key: k, kieu, giaTri, ttlMs: pttl < 0 ? -1 : pttl });
  }
  return ra;
}

// ---------------------------------------------------------------------------
// Luồng HTTP, móc pg và bcrypt (--dua-dangky, --han-tx)

// Luồng của request HTTP đang chạy: tra X-Correlation-ID trong RequestContext
// của Nest (CorrelationIdMiddleware dựng nó cho mỗi request; AuditService đọc
// correlation_id từ đó) — cùng ngữ cảnh async với câu SQL, lệnh Redis, bcrypt
// của request. Bảng rỗng ⇒ không luồng nào.
const luongTheoCorr = new Map();
function luongHTTP() {
  return luongTheoCorr.size === 0 ? undefined : luongTheoCorr.get(RequestContext.get()?.correlationId);
}

// Câu của transaction register theo chữ SQL mà adapter-pg gửi.
function loaiCau(sql) {
  const s = sql.trim();
  if (/^BEGIN\b/i.test(s)) return 'BEGIN';
  if (/^COMMIT\b/i.test(s)) return 'COMMIT';
  if (/^ROLLBACK\b/i.test(s)) return 'ROLLBACK';
  if (/^SELECT\b[\s\S]*\bFROM\s+"iam"\."users"/.test(s)) return 'userTheoEmail';
  if (/^INSERT\s+INTO\s+"iam"\."users"/.test(s)) return 'taoUser';
  return null;
}

// Móc Client.prototype.query của pg (module của @prisma/adapter-pg, cũng là
// module của poolDB): câu của một luồng HTTP đi qua mocSQL(luong, cau, goi) —
// cau là loaiCau (null ⇒ câu khác), goi() gửi câu thật; câu ngoài luồng
// (poolDB, phiên pg riêng, tx giữ pool) đi thẳng.
const queryThat = pg.Client.prototype.query;
let mocSQL = null;
// --vet-policies: đếm câu đọc iam.role_permissions / iam.permissions của
// request đích ({n}; null ⇒ không đếm).
let demSQLQuyen = null;
pg.Client.prototype.query = function (cfg, ...a) {
  const luong = mocSQL ? luongHTTP() : undefined;
  const sql = typeof cfg === 'string' ? cfg : cfg?.text;
  if (demSQLQuyen && typeof sql === 'string' && /"iam"\."(role_)?permissions"/.test(sql)) demSQLQuyen.n++;
  if (!luong || typeof sql !== 'string') return queryThat.call(this, cfg, ...a);
  return mocSQL(luong, loaiCau(sql), () => queryThat.call(this, cfg, ...a));
};

// bcrypt.hash của AuthService (dist nạp bcrypt qua __importStar với getter nên
// thấy bản thay): đếm theo luồng (demBam) và làm trễ trước khi băm (treBam ms).
const hashThat = bcrypt.hash;
let demBam = null;
let treBam = 0;
bcrypt.hash = async function (...a) {
  const luong = luongHTTP();
  if (luong && demBam) demBam[luong] = (demBam[luong] ?? 0) + 1;
  if (luong && treBam > 0) await new Promise((r) => setTimeout(r, treBam));
  return hashThat.apply(this, a);
};

// --han-tx: theo dõi $transaction(cb) của request đang đo — câu nào ném trước
// (batDau: cb chưa chạy; userTheoEmail, taoUser: câu trong cb; commit: cb đã
// xong), mã lỗi Prisma, id user mới, và cb còn đang chạy hay không.
let theoDoiTx = null;
const CAU_TX = { findUnique: 'userTheoEmail', create: 'taoUser' };

function txBoc(tx, td) {
  return new Proxy(tx, {
    get(d, k) {
      const v = Reflect.get(d, k, d);
      if (k !== 'user') return v;
      return new Proxy(v, {
        get(du, m) {
          const f = Reflect.get(du, m, du);
          if (typeof f !== 'function' || !CAU_TX[m]) return f;
          return async (...x) => {
            try {
              const kq = await f.apply(du, x);
              if (m === 'create') td.uid = kq?.id ?? null;
              return kq;
            } catch (e) {
              if (!td.cauLoi) Object.assign(td, { cauLoi: CAU_TX[m], ma: e?.code ?? null });
              throw e;
            }
          };
        },
      });
    },
  });
}

function bocTransaction(f, dich) {
  return (...a) => {
    const td = luongHTTP() ? theoDoiTx : null;
    if (!td || typeof a[0] !== 'function') return f.apply(dich, a);
    const cb = a[0];
    td.cb = 'chua';
    const p = f.call(
      dich,
      async (tx) => {
        td.cb = 'dang';
        try {
          const kq = await cb(txBoc(tx, td));
          td.cb = 'xong';
          return kq;
        } catch (e) {
          td.cb = 'nem';
          throw e;
        }
      },
      ...a.slice(1),
    );
    return p.catch((e) => {
      if (!td.cauLoi) Object.assign(td, { cauLoi: { chua: 'batDau', xong: 'commit' }[td.cb] ?? 'khac', ma: e?.code ?? null });
      throw e;
    });
  };
}

// ---------------------------------------------------------------------------
// JWT và Set-Cookie — cùng luật với test/shadow/authdiff (BieuDienJWT,
// ChuanSetCookie).

const bam = (s) => crypto.createHash('sha256').update(s).digest('hex');
const MAU_PHAN_JWT = /^[A-Za-z0-9_-]*$/;

function giaiB64url(s) {
  if (s.length % 4 === 1) return null;
  return Buffer.from(s, 'base64url');
}

function tachJWT(s) {
  const phan = s.split('.');
  if (phan.length !== 3 || !phan[0] || !phan[1] || !phan.every((p) => MAU_PHAN_JWT.test(p))) return null;
  const hb = giaiB64url(phan[0]);
  const pb = giaiB64url(phan[1]);
  if (!hb || !pb) return null;
  let header, payload;
  try {
    header = JSON.parse(hb.toString('utf8'));
    payload = JSON.parse(pb.toString('utf8'));
  } catch {
    return null;
  }
  if (header === null || typeof header !== 'object' || Array.isArray(header) || typeof header.alg !== 'string') return null;
  return { header, payload };
}

function bieuDienJWT(v) {
  if (Array.isArray(v)) return v.map(bieuDienJWT);
  if (v !== null && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, bieuDienJWT(x)]));
  if (typeof v === 'string') {
    const t = tachJWT(v);
    if (t) return { $jwt: { header: t.header, payload: t.payload, sha256: bam(v) } };
  }
  return v;
}

function dangGiaTri(v) {
  if (v === '') return '';
  if (/^[0-9a-f]{64}$/.test(v)) return 'hex64:' + bam(v);
  const t = tachJWT(v);
  if (t) {
    const p = t.payload;
    const loai = p && typeof p === 'object' && typeof p.tokenType === 'string' ? p.tokenType : '?';
    return `jwt:${loai}:${bam(v)}`;
  }
  return 'khac:' + bam(v);
}

function chuanSetCookie(dong) {
  return dong.map((d) => {
    const phan = d.split(';');
    const i = phan[0].indexOf('=');
    const ten = i < 0 ? phan[0] : phan[0].slice(0, i);
    const gt = i < 0 ? '' : phan[0].slice(i + 1);
    return { ten: ten.trim(), giaTri: dangGiaTri(gt.trim()), thuocTinh: phan.slice(1).map((x) => x.trim()) };
  });
}

// loiRoleJSON (T9-m4 của review lát 2c): token.roleJSON phải là CHUỖI văn bản
// JSON thô "", null, true, false hay một số ở dạng chuẩn của JS
// (JSON.stringify(JSON.parse(x)) === x) — cùng luật với golden.roleJSONHopLe;
// null JSON (null YAML trần) và số "5.0", "1e3", "-0" bị từ chối. null khi hợp lệ.
function loiRoleJSON(rj) {
  if (typeof rj !== 'string') return `roleJSON ${JSON.stringify(rj)} phải là chuỗi văn bản JSON thô (không null, số, bool trần)`;
  if (['""', 'null', 'true', 'false'].includes(rj)) return null;
  if (/^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$/.test(rj) && JSON.stringify(JSON.parse(rj)) === rj) return null;
  return `roleJSON ${JSON.stringify(rj)}: chỉ nhận "", null, true, false hay số ở dạng chuẩn của JS`;
}

// Token của mục: header {"alg","typ":"JWT"}, payload theo thứ tự sub, role, sid,
// tokenType, iat, exp (rỗng/vắng ⇒ không có claim), HMAC theo alg — cùng byte
// với golden.TokenGia.HeaderPayload + testauth.KyTho.
function dungToken(t) {
  const secret = { access: KHOA_ACCESS, refresh: KHOA_REFRESH, khac: KHOA_KY_KHAC }[t.ky];
  const thuat = { HS256: 'sha256', HS384: 'sha384', HS512: 'sha512' }[t.alg];
  if (!secret || !thuat) throw new Error(`token: ky ${t.ky} / alg ${t.alg} không hợp lệ`);
  const payload = {};
  if (t.sub) payload.sub = t.sub;
  // Claim role: roleJSON (lát 2c — văn bản JSON thô ""/null/số/true/false, đặt
  // cả khi falsy) thắng role (chuỗi khác rỗng). Thứ tự sub, role, sid,
  // tokenType giữ bằng cách chèn tuần tự.
  if (t.roleJSON !== undefined) {
    const loi = loiRoleJSON(t.roleJSON);
    if (loi) throw new Error(`token: ${loi}`);
    payload.role = JSON.parse(t.roleJSON);
  } else if (t.role) {
    payload.role = t.role;
  }
  for (const k of ['sid', 'tokenType']) if (t[k]) payload[k] = t[k];
  for (const k of ['iat', 'exp']) if (t[k] !== undefined && t[k] !== null) payload[k] = t[k];
  const tren =
    Buffer.from(JSON.stringify({ alg: t.alg, typ: 'JWT' })).toString('base64url') +
    '.' +
    Buffer.from(JSON.stringify(payload)).toString('base64url');
  return tren + '.' + crypto.createHmac(thuat, secret).update(tren).digest('base64url');
}

// ---------------------------------------------------------------------------
// App

const configGia = {
  get: (k) => ({ BCRYPT_ROUNDS })[k], // RateLimitGuard/LoggingInterceptor rơi về mặc định (100/60 s)
  getOrThrow: (k) => {
    if (k === 'JWT_REFRESH_SECRET') return KHOA_REFRESH;
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};
const nhatKy = [];
const winstonGia = Object.fromEntries(
  ['error', 'warn', 'info', 'debug', 'verbose'].map((lv) => [lv, (message, meta) => nhatKy.push({ level: lv, message, meta })]),
);
winstonGia.log = (level, message, meta) => nhatKy.push({ level, message, meta });
const khongLam = { inc() {}, observe() {}, set() {}, startTimer: () => () => {} };

// Audit là fire-and-forget (AuditService.log không trả promise): PrismaService
// được bọc để giữ promise của auditLog.create, rồi chờ hết trước khi đọc dòng
// audit.
const choAudit = new Set();
let prismaThat = null;
function prismaBoc() {
  return new Proxy(prismaThat, {
    get(dich, k) {
      const v = Reflect.get(dich, k, dich);
      if (k === '$transaction' && theoDoiTx && typeof v === 'function') return bocTransaction(v, dich);
      if (k === 'auditLog') {
        return new Proxy(v, {
          get(dl, m) {
            const f = Reflect.get(dl, m, dl);
            if (m !== 'create' || typeof f !== 'function') return typeof f === 'function' ? f.bind(dl) : f;
            return (...a) => {
              const luong = lapLich ? alsDua.getStore() : undefined;
              if (luong) lapLich.audit.push({ luong, ...dongAuditGoi(a[0]?.data ?? {}) });
              const p = f.apply(dl, a);
              const cho = Promise.resolve(p).then(
                () => {},
                () => {},
              );
              choAudit.add(cho);
              cho.finally(() => choAudit.delete(cho));
              return p;
            };
          },
        });
      }
      return typeof v === 'function' ? v.bind(dich) : v;
    },
  });
}

// AuthzService THẬT nhưng KHÔNG onModuleInit (đồng bộ RBAC lúc boot ghi DB):
// Nest gọi hook trên mọi provider, nên chỉ đưa ra mặt tiền hai method.
function authzMatTien() {
  const a = new AuthzService(prismaBoc(), { getClient: () => redisApp });
  return {
    getPermissionsForRole: (r) => a.getPermissionsForRole(r),
    enforcePermission: (r, p) => a.enforcePermission(r, p),
  };
}

async function dungApp(cong = 0) {
  class ProbeAuthModule {
    configure(consumer) {
      // Như AppModule.configure.
      consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
    }
  }
  Module({
    imports: [JwtModule.register({ secret: KHOA_ACCESS, signOptions: {} })],
    controllers: [AuthController],
    providers: [
      AuthService,
      RealtimeSessionRegistry,
      CsrfService,
      AuditService,
      UserAnonymizationService,
      { provide: AuthzService, useValue: authzMatTien() },
      { provide: PrismaService, useValue: prismaBoc() },
      { provide: RedisService, useValue: { getClient: () => redisApp } },
      { provide: ConfigService, useValue: configGia },
      { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
      TokenBucketRedisStore,
      { provide: ThrottlerMetrics, useValue: { decisions: khongLam, redisFailures: khongLam, redisLatency: khongLam } },
      { provide: throttlerConfig.KEY, useValue: throttlerConfig() },
      {
        provide: FeatureFlagsService,
        useValue: {
          isEnabled: async () => {
            throw new Error('probe: route auth không có @FeatureFlag');
          },
        },
      },
      DrainTracker,
      LifecycleMetrics,
      // Như AppModule.providers, rồi APP_GUARD của ThrottlerModule,
      // FeatureFlagsModule, CsrfModule — thứ tự ADR-001.
      { provide: APP_FILTER, useClass: HttpExceptionFilter },
      { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
      { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
      { provide: APP_GUARD, useClass: JwtAuthGuard },
      { provide: APP_GUARD, useClass: RateLimitGuard },
      { provide: APP_GUARD, useClass: TokenBucketGuard },
      { provide: APP_GUARD, useClass: FeatureFlagGuard },
      { provide: APP_GUARD, useClass: CsrfGuard },
    ],
  })(ProbeAuthModule);

  const app = await NestFactory.create(ProbeAuthModule, {
    logger: process.env.PROBE_NEST_LOG ? undefined : false,
    abortOnError: false,
  });
  // Như main.ts, cùng thứ tự.
  app.enableCors({ origin: FRONTEND_URL, credentials: true });
  app.setGlobalPrefix('api/v1');
  app.set('trust proxy', 1);
  app.use(apiHelmet);
  app.use(cookieParser());
  app.useGlobalPipes(new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true }));
  // main.ts gọi app.listen(port) không host ⇒ Node nghe '::' (hai ngăn xếp), kết
  // nối IPv4 hiện ra dạng ::ffff:<ip> (req.ip khi không X-Forwarded-For, ID-005).
  // Probe giữ dạng đó mà chỉ nghe loopback: '::ffff:127.0.0.1' (client gọi
  // 127.0.0.1 như cũ).
  // PROBE_NGHE: máy không có IPv6 (sandbox) không nghe được '::ffff:127.0.0.1'.
  await app.listen(cong, process.env.PROBE_NGHE || '::ffff:127.0.0.1');
  return app;
}

// Gửi đúng path thô, không pool kết nối; thân là Buffer hay null.
function goi(port, method, duong, headers, than) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host: '127.0.0.1', port, method, path: duong, headers, agent: false }, (res) => {
      const manh = [];
      res.on('data', (c) => manh.push(c));
      res.on('end', () => {
        const hs = [];
        for (let i = 0; i < res.rawHeaders.length; i += 2) hs.push([res.rawHeaders[i], res.rawHeaders[i + 1]]);
        resolve({ status: res.statusCode, headers: hs, raw: Buffer.concat(manh) });
      });
    });
    r.on('error', reject);
    if (than) r.write(than);
    r.end();
  });
}

// Thay dấu mật khẩu trong thân văn bản (authdiff.ThayDauMatKhau).
function thayDauMatKhau(s) {
  return s.split(DAU_MAT_KHAU_DAI).join(MAT_KHAU_DAI).split(DAU_MAT_KHAU).join(MAT_KHAU);
}

// Thân của mục theo luật golden.Request.ThanByte; dấu mật khẩu chỉ thay trong
// body văn bản (golden sống không có dấu nào).
function thanByte(r) {
  if (r.bodyB64) return Buffer.from(r.bodyB64, 'base64');
  if (r.bodyLap) return Buffer.from(r.bodyLap.mau.repeat(r.bodyLap.lan), 'utf8');
  if (r.body) return Buffer.from(thayDauMatKhau(r.body), 'utf8');
  return null;
}

// Trường chuỗi `ten` của thân request (đã thay dấu): thân JSON object ⇒
// v[ten] khi là chuỗi; thân không phải JSON ⇒ tham số đầu tiên của dạng
// urlencoded; không có ⇒ undefined. Cùng luật với truongThan của
// cmd/api/golden_auth_test.go.
function truongThan(than, ten) {
  if (!than) return undefined;
  const s = than.toString('utf8');
  let v;
  try {
    v = JSON.parse(s);
  } catch {
    return new URLSearchParams(s).get(ten) ?? undefined;
  }
  return v !== null && typeof v === 'object' && !Array.isArray(v) && typeof v[ten] === 'string' ? v[ten] : undefined;
}

function coHeader(h, ten) {
  return Object.keys(h).some((k) => k.toLowerCase() === ten.toLowerCase());
}

// Giá trị header (tên không phân biệt hoa thường) của mục; undefined khi vắng.
function headerCua(muc, ten) {
  return Object.entries(muc.headers ?? {}).find(([k]) => k.toLowerCase() === ten.toLowerCase())?.[1];
}

function headerGui(r, than) {
  const h = { ...(r.headers ?? {}) };
  // khongContentType (lát 2c): gửi thân mà KHÔNG tự thêm Content-Type (ca
  // than-khong-ct); loại trừ với header Content-Type khai tay.
  if (than && !r.khongContentType && !coHeader(h, 'Content-Type')) h['Content-Type'] = 'application/json';
  if (than) h['Content-Length'] = String(than.length);
  return h;
}

function setCookieCua(res) {
  return res.headers.filter(([k]) => k.toLowerCase() === 'set-cookie').map(([, v]) => v);
}

function giaTriCookie(res, ten) {
  for (const d of setCookieCua(res)) {
    const dau = d.split(';')[0];
    if (dau.startsWith(ten + '=')) return dau.slice(ten.length + 1);
  }
  return undefined;
}

// ---------------------------------------------------------------------------
// --chup

function datHang(h) {
  hang = { uuid: [...(h?.uuid ?? [])], hex32: [...(h?.hex32 ?? [])], loi: [] };
}

// hex32 tất định cho bước dựng không khai hangDoi.hex32 (CSRF không trạng thái:
// giá trị không vào Redis).
function hexDung(i, n) {
  return bam(`p-auth-offline:truoc:${i}:${n}`);
}

// Bước phát phiên gần nhất (login, refresh 201): access trong thân, refresh và
// XSRF trong Set-Cookie — chỉ giữ trong bộ nhớ, không in.
function ghiPhat(tt, res, i) {
  tt.phat = {
    access: JSON.parse(res.raw.toString('utf8')).data.accessToken,
    refresh: giaTriCookie(res, 'refreshToken'),
    xsrf: giaTriCookie(res, 'XSRF-TOKEN'),
    buoc: i,
  };
  tt.daPhat.push(tt.phat);
}

async function chayBuoc(port, muc, buoc, i, tt) {
  const corr = `${headerCua(muc, 'X-Correlation-ID')}-truoc-${i}`;
  const xff = headerCua(muc, 'X-Forwarded-For');
  const hCoBan = { 'X-Correlation-ID': corr, ...(xff ? { 'X-Forwarded-For': xff } : {}) };
  const datDongHo = (dh) => {
    if (dh) tt.dongHo = dh;
    msAo = tt.dongHo;
  };
  if (buoc.login) {
    datDongHo(buoc.login.dongHo);
    datHang(buoc.login.hangDoi);
    if (hang.hex32.length === 0) hang.hex32.push(hexDung(i, 0));
    const than = Buffer.from(JSON.stringify({ email: buoc.login.email, password: MAT_KHAU }));
    const h = { ...hCoBan, 'Content-Type': 'application/json', 'Content-Length': String(than.length) };
    const res = await goi(port, 'POST', '/api/v1/auth/login', h, than);
    const loi = [...hang.loi, ...(hang.uuid.length || hang.hex32.length ? ['hàng đợi của bước login còn thừa'] : [])];
    hang = null;
    if (res.status !== 201 || loi.length) {
      throw new Error(`truoc[${i}] login ${buoc.login.email}: status ${res.status} ${loi.join('; ')}`);
    }
    ghiPhat(tt, res, i);
    return `login ${buoc.login.email} ${res.status}`;
  }
  if (buoc.refresh || buoc.logout) {
    const b = buoc.refresh ?? buoc.logout;
    datDongHo(b.dongHo);
    const dem = {};
    for (let n = 0; n < (b.lap || 1); n++) {
      const h = { ...hCoBan };
      if (buoc.refresh) {
        if (tt.phat?.refresh) h.Cookie = `refreshToken=${tt.phat.refresh}`;
        datHang({ hex32: [hexDung(i, n)] });
      } else {
        if (tt.phat?.access) h.Authorization = `Bearer ${tt.phat.access}`;
        if (!b.khongCSRF && tt.phat?.xsrf) {
          h.Cookie = `XSRF-TOKEN=${tt.phat.xsrf}`;
          h['X-XSRF-TOKEN'] = tt.phat.xsrf;
        }
        datHang({});
      }
      const res = await goi(port, 'POST', buoc.refresh ? '/api/v1/auth/refresh' : '/api/v1/auth/logout', h, null);
      hang = null;
      if (buoc.refresh && res.status === 201) ghiPhat(tt, res, i);
      dem[res.status] = (dem[res.status] ?? 0) + 1;
    }
    const tom = Object.entries(dem).map(([s, n]) => `${s}×${n}`).join(' ');
    return `${buoc.refresh ? 'refresh' : 'logout'}${b.khongCSRF ? ' khongCSRF' : ''} ${tom}`;
  }
  if (buoc.redisSet) {
    const s = buoc.redisSet;
    if (s.ex > 0) await redisQuanTri.set(s.key, s.value, 'EX', s.ex);
    else await redisQuanTri.set(s.key, s.value);
    return `redisSet ${s.key}`;
  }
  if (buoc.redisDel) {
    await redisQuanTri.del(buoc.redisDel.key);
    return `redisDel ${buoc.redisDel.key}`;
  }
  if (buoc.xoaUser) {
    const { rowCount } = await poolDB.query('DELETE FROM iam.users WHERE id = $1::uuid', [buoc.xoaUser.id]);
    if (rowCount !== 1) throw new Error(`truoc[${i}] xoaUser ${buoc.xoaUser.id}: xoá ${rowCount} dòng`);
    tt.dbTruoc.push(`xoaUser ${buoc.xoaUser.id}`);
    return `xoaUser ${buoc.xoaUser.id}`;
  }
  if (buoc.tienDongHo) {
    tt.dongHo += buoc.tienDongHo;
    return `tienDongHo ${buoc.tienDongHo}`;
  }
  if (buoc.redisLenh) {
    // Chốt lần hai (main đã xét cả mục trước mọi I/O): lệnh ngoài
    // LENH_REDIS_DUOC không bao giờ tới Redis.
    const loi = loiLenhRedis(buoc.redisLenh, i);
    if (loi) throw new Error(loi);
    // Lỗi Redis (ReplyError) ném ⇒ lượt chụp hỏng (hợp đồng 2b §2 Task 10).
    await redisQuanTri.call(...buoc.redisLenh.map(String));
    return `redisLenh ${buoc.redisLenh.slice(0, 2).join(' ')}`;
  }
  if (buoc.suaUser) {
    const s = buoc.suaUser;
    const cot = [];
    const ts = [s.id];
    // status, deleted, password, rồi role (::iam."Role") — thứ tự của dbTruoc.
    for (const k of ['status', 'deleted', 'password', 'role']) {
      if (s[k] === undefined || s[k] === null) continue;
      ts.push(s[k]);
      cot.push([k, ts.length, k === 'role' ? `role = $${ts.length}::iam."Role"` : `${k} = $${ts.length}`]);
    }
    if (cot.length === 0) throw new Error(`truoc[${i}] suaUser: không có cột nào`);
    const { rowCount } = await poolDB.query(
      `UPDATE iam.users SET ${cot.map(([, , sql]) => sql).join(', ')} WHERE id = $1::uuid`,
      ts,
    );
    if (rowCount !== 1) throw new Error(`truoc[${i}] suaUser ${s.id}: sửa ${rowCount} dòng`);
    const d = `suaUser ${s.id}` + cot.map(([k]) => ` ${k}=${s[k]}`).join('');
    tt.dbTruoc.push(d);
    return d;
  }
  if (buoc.auditLoi) {
    // Lát 2c (spec SP2 §13.4.3): trigger BEFORE INSERT ON platform.audit_logs
    // RAISE EXCEPTION tới hết request đích — INSERT audit của anonymize lỗi
    // (ID-024). Chỉ database test; dọn ở datLaiDB đầu mục kế.
    await kiemDBThu('auditLoi');
    await poolDB.query(`CREATE FUNCTION public.thu_2c_audit_loi() RETURNS trigger LANGUAGE plpgsql
  AS $$ BEGIN RAISE EXCEPTION 'thu 2c: audit loi'; END $$`);
    await poolDB.query(`CREATE TRIGGER thu_2c_audit_loi BEFORE INSERT ON platform.audit_logs
  FOR EACH ROW EXECUTE FUNCTION public.thu_2c_audit_loi()`);
    tt.dbTruoc.push('auditLoi');
    return 'auditLoi';
  }
  if (buoc.idUserMoi) {
    if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(buoc.idUserMoi)) {
      throw new Error(`truoc[${i}] idUserMoi: ${buoc.idUserMoi} không phải uuid chữ thường`);
    }
    await kiemDBThu('idUserMoi');
    await poolDB.query(`ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT '${buoc.idUserMoi}'::uuid`);
    tt.dbTruoc.push(`idUserMoi ${buoc.idUserMoi}`);
    return `idUserMoi ${buoc.idUserMoi}`;
  }
  if (buoc.commitLoi) {
    // Constraint trigger hoãn của spec SP2 §12.5.4: INSERT qua, COMMIT lỗi P0001.
    await kiemDBThu('commitLoi');
    await poolDB.query(`CREATE FUNCTION public.thu_2b_commit_loi() RETURNS trigger LANGUAGE plpgsql
  AS $$ BEGIN RAISE EXCEPTION 'thu 2b: commit loi'; END $$`);
    await poolDB.query(`CREATE CONSTRAINT TRIGGER thu_2b_commit_loi AFTER INSERT ON iam.users
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2b_commit_loi()`);
    tt.dbTruoc.push('commitLoi');
    return 'commitLoi';
  }
  if (buoc.loginSai) {
    datDongHo(0);
    const lap = buoc.loginSai.lap || 1;
    for (let n = 0; n < lap; n++) {
      datHang({});
      const than = Buffer.from(JSON.stringify({ email: buoc.loginSai.email, password: MAT_KHAU_SAI }));
      const h = { ...hCoBan, 'Content-Type': 'application/json', 'Content-Length': String(than.length) };
      const res = await goi(port, 'POST', '/api/v1/auth/login', h, than);
      const loi = [...hang.loi, ...(hang.uuid.length || hang.hex32.length ? ['hàng đợi còn thừa'] : [])];
      hang = null;
      if (res.status !== 401 || msgCua(res) !== MSG_SAI_MAT_KHAU || loi.length) {
        throw new Error(`truoc[${i}] loginSai ${buoc.loginSai.email} lần ${n + 1}: status ${res.status} ${msgCua(res)} ${loi.join('; ')}`);
      }
    }
    return `loginSai ${buoc.loginSai.email} 401×${lap}`;
  }
  throw new Error(`truoc[${i}]: bước rỗng`);
}

// NODE_ENV phải khớp tiền tố id: auth-off-prod-* ⇔ production. Lệch ⇒ exit 2.
// main() gọi trước khi dựng database/Redis, nên lệch không chạm I/O.
function kiemNodeEnvMuc(id) {
  const prod = String(id).startsWith('auth-off-prod-');
  if ((process.env.NODE_ENV === 'production') !== prod) {
    const ne = process.env.NODE_ENV ?? '';
    console.error(`p-auth-offline: mục ${id}: NODE_ENV=${ne} — chỉ mục auth-off-prod-* chạy với NODE_ENV=production`);
    process.exit(2);
  }
}

async function chup(port, muc) {
  const prod = String(muc.id).startsWith('auth-off-prod-');
  kiemNodeEnvMuc(muc.id);
  if (muc.probe !== 'auth-offline' || !(muc.dongHo > 0)) {
    throw new Error(`mục ${muc.id}: không phải mục probe auth-offline`);
  }
  const anon = muc.method === 'POST' && /^\/api\/v1\/auth\/[^/?#]+\/anonymize$/i.test(muc.path);
  if (!['/api/v1/auth/refresh', '/api/v1/auth/logout', '/api/v1/auth/login', '/api/v1/auth/register'].includes(muc.path) && !anon) {
    throw new Error(`mục ${muc.id}: path ${muc.path} không phải refresh, logout, login, register, anonymize`);
  }
  const ngoaiBody = [muc.bodyB64 ? Buffer.from(muc.bodyB64, 'base64').toString('utf8') : '', muc.bodyLap?.mau ?? '',
    JSON.stringify(muc.headers ?? {}), JSON.stringify(muc.truoc ?? [])];
  if (ngoaiBody.some((x) => x.includes('«matkhau'))) {
    throw new Error(`mục ${muc.id}: dấu thay mật khẩu chỉ được nằm trong body văn bản`);
  }
  await flushDB15();
  await datLaiDB();
  const tt = { dongHo: 0, phat: null, daPhat: [], dbTruoc: [] };
  const buocTruoc = [];
  for (const [i, b] of (muc.truoc ?? []).entries()) buocTruoc.push(await chayBuoc(port, muc, b, i, tt));
  await Promise.all([...choAudit]); // audit của bước dựng ghi xong trước request đích
  const redisTruoc = await dumpRedis();

  const than = thanByte(muc);
  const h = headerGui(muc, than);
  let tokenSha256 = null;
  let tokenKhopBuoc = null;
  if (muc.token) {
    const tok = dungToken(muc.token);
    tokenSha256 = bam(tok);
    if (muc.token.sha256 && muc.token.sha256 !== tokenSha256) {
      throw new Error(`mục ${muc.id}: token.sha256 khác token dựng lại`);
    }
    const khop = tt.daPhat.find((p) => p.access === tok || p.refresh === tok);
    tokenKhopBuoc = khop ? khop.buoc : null;
    if (muc.token.noi === 'cookie') h.Cookie = `refreshToken=${tok}`;
    else h.Authorization = `Bearer ${tok}`;
  }
  msAo = muc.dongHo;
  datHang(muc.hangDoi);
  vet.length = 0;
  ghiVet = true;
  let res;
  try {
    res = await goi(port, muc.method, muc.path, h, than);
  } finally {
    ghiVet = false;
  }
  const loiHang = [
    ...hang.loi,
    ...(hang.uuid.length ? [`thừa ${hang.uuid.length} uuid`] : []),
    ...(hang.hex32.length ? [`thừa ${hang.hex32.length} hex32`] : []),
  ];
  hang = null;
  if (loiHang.length) throw new Error(`mục ${muc.id}: hàng đợi của request đích lệch: ${loiHang.join('; ')}`);
  await Promise.all([...choAudit]);
  // idUserMoi, commitLoi, auditLoi chỉ sống tới hết request đích.
  await poolDB.query('DROP TRIGGER IF EXISTS thu_2b_commit_loi ON iam.users');
  await poolDB.query('DROP FUNCTION IF EXISTS public.thu_2b_commit_loi()');
  await poolDB.query('DROP TRIGGER IF EXISTS thu_2c_audit_loi ON platform.audit_logs');
  await poolDB.query('DROP FUNCTION IF EXISTS public.thu_2c_audit_loi()');
  await poolDB.query('ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT public.uuid_generate_v7()');
  const vetRedis = vet.map((l) => [...l]);
  const redisSau = await dumpRedis();
  // Anonymize: audit theo (action, entity_id = userId thô), nạn nhân theo
  // nanNhan (id); login/register: audit theo correlation_id, dbSau theo email.
  let audit;
  let dbSau = [];
  let dbSauAnDanh = [];
  if (anon) {
    const idTho = decodeURIComponent(muc.path.split('/')[4] ?? '');
    audit = await docAuditAnDanh(idTho);
    if (muc.nanNhan) dbSauAnDanh = await docUserAD(muc.nanNhan, MAT_KHAU);
    // T9-I1 của review lát 2c: soAuditAnDanh = số dòng audit user.anonymized
    // Nest ghi; B2-M3: 201 có ghi audit ⇒ đúng một dòng nạn nhân đã scrub.
    if (audit.length !== muc.soAuditAnDanh) {
      throw new Error(`mục ${muc.id}: Nest ghi ${audit.length} dòng audit user.anonymized, mục khai soAuditAnDanh ` +
        `${muc.soAuditAnDanh} — sửa requests.yaml theo Nest`);
    }
    if (res.status === 201 && muc.soAuditAnDanh === 1 &&
        (dbSauAnDanh.length !== 1 || !String(dbSauAnDanh[0].email).startsWith('deleted-'))) {
      throw new Error(`mục ${muc.id}: anonymize 201 có audit nhưng dbSauAnDanh có ${dbSauAnDanh.length} dòng — ` +
        'muốn đúng một dòng nạn nhân đã scrub (email deleted-…)');
    }
  } else {
    audit = await docAudit(headerCua(muc, 'X-Correlation-ID'));
    const emailThan = truongThan(than, 'email');
    dbSau = emailThan === undefined ? [] : await docUser(emailThan, truongThan(than, 'password') ?? MAT_KHAU);
  }

  const thanTho = res.raw.toString('utf8');
  let body = thanTho;
  try {
    body = JSON.stringify(bieuDienJWT(JSON.parse(thanTho)));
  } catch {
    // thân không phải JSON: giữ nguyên văn (không có JWT nào)
  }
  return {
    status: res.status,
    headers: res.headers.map(([k, v]) => [k, k.toLowerCase() === 'set-cookie' ? '<setCookie>' : v]),
    body,
    thanSha256: crypto.createHash('sha256').update(res.raw).digest('hex'),
    setCookie: chuanSetCookie(setCookieCua(res)),
    vetRedis,
    redisTruoc,
    dbTruoc: tt.dbTruoc,
    redisSau,
    audit,
    tokenSha256,
    tokenKhopBuoc,
    buocTruoc,
    bcryptRounds: BCRYPT_ROUNDS,
    dbSau,
    dbSauAnDanh,
  };
}

// ---------------------------------------------------------------------------
// --kiem

// Route của golden sống theo path (lát 2b: validation-* tới /auth/login ⇒
// login; lát 2c: /api/v1/auth/<seg>/anonymize ⇒ anonymize); path khác ⇒ chung.
const ROUTE_KIEM = ['refresh', 'logout', 'login', 'register', 'anonymize', 'chung'];
function routeCua(p) {
  const duong = p.split('?')[0].split('#')[0];
  for (const r of ['refresh', 'logout', 'login', 'register']) if (duong === `/api/v1/auth/${r}`) return r;
  if (/^\/api\/v1\/auth\/[^/]+\/anonymize\/?$/i.test(duong)) return 'anonymize';
  return 'chung';
}

function headerOnDinh(ds) {
  const m = {};
  for (const [k, v] of ds) {
    const lk = k.toLowerCase();
    if (!VOLATILE.has(lk)) m[lk] = v;
  }
  return m;
}

function soVoiGolden(got, g) {
  const lech = [];
  if (got.status !== g.status) lech.push(`status ${got.status} ≠ ${g.status}`);
  const h = headerOnDinh(got.headers);
  for (const k of [...new Set([...Object.keys(h), ...Object.keys(g.headers)])].sort()) {
    if (h[k] !== g.headers[k]) lech.push(`header ${k}: ${JSON.stringify(h[k])} ≠ ${JSON.stringify(g.headers[k])}`);
  }
  const thanTho = got.raw.toString('utf8');
  if (g.bodyRaw !== null && g.bodyRaw !== undefined) {
    if (thanTho !== g.bodyRaw) lech.push(`body ${JSON.stringify(thanTho)} ≠ bodyRaw ${JSON.stringify(g.bodyRaw)}`);
  } else {
    let than;
    try {
      than = JSON.parse(thanTho);
    } catch {
      than = undefined;
    }
    // Golden sống nâng lên thân lỗi Nest 475ac71 không còn correlationId thật
    // của lượt chụp (ghi "<correlation-id>", test/golden/thanloi.go): thay id
    // của app offline bằng chỗ giữ đó — trừ "unknown" (lỗi ngoài ngữ cảnh phải
    // khớp đúng).
    if (g.body?.correlationId === '<correlation-id>' && than && typeof than.correlationId === 'string' && than.correlationId !== 'unknown') {
      than.correlationId = '<correlation-id>';
    }
    if (!isDeepStrictEqual(than, g.body)) lech.push(`body ${thanTho} ≠ ${JSON.stringify(g.body)}`);
  }
  if (setCookieCua(got).length > 0) lech.push('response có Set-Cookie — golden sống không bao giờ có');
  return lech;
}

async function kiem(port, cacRoute) {
  const thuMuc = path.join(GOLDEN_DIR, 'responses');
  const theoRoute = Object.fromEntries(cacRoute.map((r) => [r, []]));
  for (const ten of fs.readdirSync(thuMuc).sort()) {
    if (!(ten.startsWith('auth-') || ten.startsWith('validation-')) || !ten.endsWith('.json')) continue;
    const g = JSON.parse(fs.readFileSync(path.join(thuMuc, ten), 'utf8'));
    if (g.request.probe) continue;
    const r = routeCua(g.request.path);
    if (theoRoute[r]) theoRoute[r].push(g);
  }
  let hong = 0;
  for (const r of cacRoute) {
    const ds = theoRoute[r];
    if (r !== 'chung' && ds.length < 3) {
      console.log(`THIẾU  ${r}: ${ds.length} golden sống, cần ≥ 3 để kiểm độ trung thực`);
      hong++;
      continue;
    }
    for (const g of ds) {
      const muc = g.request;
      await flushDB15();
      msAo = DateThat.now();
      const than = thanByte(muc);
      const h = headerGui(muc, than);
      if (muc.auth) {
        if (muc.auth !== 'golden') throw new Error(`golden ${muc.id}: auth ${muc.auth} không dựng được ở app offline`);
        const xff = headerCua(muc, 'X-Forwarded-For');
        const tl = Buffer.from(JSON.stringify({ email: EMAIL_SEED[0], password: MAT_KHAU }));
        const res = await goi(
          port,
          'POST',
          '/api/v1/auth/login',
          { 'Content-Type': 'application/json', 'Content-Length': String(tl.length), ...(xff ? { 'X-Forwarded-For': xff } : {}) },
          tl,
        );
        if (res.status !== 201) throw new Error(`golden ${muc.id}: login ở app offline ra ${res.status}`);
        h.Authorization = `Bearer ${JSON.parse(res.raw.toString('utf8')).data.accessToken}`;
      }
      const got = await goi(port, muc.method, muc.path, h, than);
      const lech = soVoiGolden(got, g);
      console.log(`${lech.length === 0 ? 'KHỚP' : 'LỆCH'}  ${r}  ${muc.id}`);
      for (const l of lech) console.log(`      ${l}`);
      if (lech.length > 0) hong++;
    }
  }
  await Promise.all([...choAudit]);
  return { hong, dem: Object.fromEntries(cacRoute.map((r) => [r, theoRoute[r].length])) };
}

// ---------------------------------------------------------------------------
// --dua

// Ca race: tài khoản, sid, XSRF của login, hai mốc đồng hồ (refresh khác giây
// login nên token của bên thắng khác byte R0 — NB-032 không xen vào).
const EMAIL_DUA = 'user_049970@flashsale.com';
const SID_DUA = '5b2c51d0-0000-4000-8000-0000000d0310';
const HEX_DUA = bam('p-auth-offline:dua:xsrf');
const XFF_DUA = '10.121.0.201';
const UA_DUA = 'p-auth-offline-dua';
const MS_LOGIN_DUA = 1791170430250;
const MS_DUA = MS_LOGIN_DUA + 1500;
const MAU_DOAN = /^([AB]):(\*|[1-9][0-9]*)$/;

// Cột audit mà AuditService.log đưa vào prisma.auditLog.create, theo dạng
// audit.Muc của Go (spec SP2 §4.5).
function dongAuditGoi(d) {
  return {
    action: d.action,
    userId: d.userId ?? null,
    entityType: d.entityType,
    entityId: d.entityId,
    newValue: d.newValue ?? null,
    ipAddress: d.ipAddress ?? null,
    userAgent: d.userAgent ?? null,
    correlationId: d.correlationId ?? null,
  };
}

// Giá trị trả về của ioredis ở dạng JSON (Buffer ⇒ chuỗi UTF-8).
function traVeJSON(v) {
  if (Buffer.isBuffer(v)) return v.toString('utf8');
  if (Array.isArray(v)) return v.map(traVeJSON);
  return v === undefined ? null : v;
}

// Bộ lập lịch của --dua: lệnh của luồng A/B chờ ở giu() tới khi chay() cho
// lượt; chay() đi qua xenKe, mỗi đoạn "L:n" gửi n lệnh của L (chờ trả lời từng
// lệnh), rồi chờ L dừng ở lệnh kế hay xong.
function lapLichDua(xenKe) {
  const tt = { A: { cho: null, xong: false }, B: { cho: null, xong: false } };
  let danhThuc = null;
  const bao = () => {
    const f = danhThuc;
    danhThuc = null;
    if (f) f();
  };
  const ll = {
    vet: [],
    audit: [],
    giu(luong, lenh, gui) {
      if (tt[luong].cho) throw new Error(`luồng ${luong} gửi hai lệnh cùng lúc`);
      tt[luong].cho = { lenh, gui };
      bao();
    },
    xong(luong) {
      tt[luong].xong = true;
      bao();
    },
  };
  const doi = async (L) => {
    const han = DateThat.now() + 15000;
    while (!tt[L].cho && !tt[L].xong) {
      if (DateThat.now() > han) throw new Error(`luồng ${L} không gửi lệnh kế cũng không xong sau 15 s`);
      await new Promise((r) => {
        danhThuc = r;
        setTimeout(r, 200);
      });
    }
  };
  ll.chay = async () => {
    for (const doan of xenKe) {
      const m = MAU_DOAN.exec(doan);
      if (!m) throw new Error(`xenKe: đoạn "${doan}" không dạng A:n, B:n, A:*, B:*`);
      const L = m[1];
      const n = m[2] === '*' ? Infinity : Number(m[2]);
      for (let da = 0; da < n; da++) {
        await doi(L);
        if (tt[L].xong) break;
        const { lenh, gui } = tt[L].cho;
        tt[L].cho = null;
        gui();
        let traVe;
        try {
          traVe = traVeJSON(await lenh.promise);
        } catch (e) {
          traVe = { loi: String(e?.message ?? e) };
        }
        ll.vet.push({ luong: L, lenh: dongLenh(lenh), traVe });
      }
      await doi(L);
    }
    const dang = ['A', 'B'].filter((L) => !tt[L].xong);
    if (dang.length) throw new Error(`xenKe ${JSON.stringify(xenKe)} hết mà luồng ${dang.join(', ')} chưa xong`);
  };
  return ll;
}

// Phần header và payload (JSON thô) của một JWT.
function phanJWT(tok) {
  const [h, p] = tok.split('.');
  return { header: Buffer.from(h, 'base64url').toString('utf8'), payload: Buffer.from(p, 'base64url').toString('utf8') };
}

async function dua(app, port, ca) {
  if (typeof ca.ten !== 'string' || !/^[a-z0-9-]+$/.test(ca.ten)) throw new Error('--dua: "ten" phải là chuỗi [a-z0-9-]');
  if (!Array.isArray(ca.xenKe) || ca.xenKe.length === 0) throw new Error('--dua: "xenKe" phải là mảng khác rỗng');
  await flushDB15();
  await datLaiDB();
  const corr = `dua-nb031-${ca.ten}`;
  const tt = { dongHo: 0, phat: null, daPhat: [], dbTruoc: [] };
  const muc = { headers: { 'X-Correlation-ID': corr, 'X-Forwarded-For': XFF_DUA } };
  const login = { email: EMAIL_DUA, hangDoi: { uuid: [SID_DUA], hex32: [HEX_DUA] }, dongHo: MS_LOGIN_DUA };
  await chayBuoc(port, muc, { login }, 0, tt);
  await Promise.all([...choAudit]);
  const redisTruoc = await dumpRedis();
  const cookie = tt.phat.refresh;

  msAo = MS_DUA;
  hang = { uuid: [], hex32: [], loi: [] };
  const svc = app.get(AuthService);
  const ll = lapLichDua(ca.xenKe);
  const nguon = {};
  const ketQua = {};
  const tokenThang = {};
  const p = {};
  lapLich = ll;
  try {
    for (const L of ['A', 'B']) {
      nguon[L] = { ip: XFF_DUA, userAgent: UA_DUA, correlationId: `${corr}-${L}` };
      alsDua.run(L, () =>
        RequestContext.run({ correlationId: nguon[L].correlationId, ip: nguon[L].ip, userAgent: nguon[L].userAgent, startTime: msAo }, () => {
          p[L] = svc
            .refreshTokens(cookie)
            .then(
              (r) => {
                tokenThang[L] = r.accessToken;
                ketQua[L] = { status: 201, data: bieuDienJWT(r) };
              },
              (e) =>
                (ketQua[L] =
                  typeof e?.getStatus === 'function'
                    ? { status: e.getStatus(), msg: e.message }
                    : { status: 500, msg: 'Internal server error', loi: String(e?.message ?? e) }),
            )
            .finally(() => ll.xong(L));
        }),
      );
    }
    await ll.chay();
    await Promise.all([p.A, p.B]);
  } finally {
    lapLich = null;
  }
  const loiHang = hang.loi;
  hang = null;
  if (loiHang.length) throw new Error(`--dua ${ca.ten}: ${loiHang.join('; ')}`);
  await Promise.all([...choAudit]);
  const redisSau = await dumpRedis();

  // Bên thắng: access token của nó qua JwtAuthGuard THẬT (chỉ đọc Redis) —
  // phiên ma ⇒ "Token / Phiên…", thu hồi sạch ⇒ "Phiên đăng nhập…".
  let sau = null;
  const thang = ['A', 'B'].find((L) => ketQua[L].status === 201);
  if (thang) {
    const g = new JwtAuthGuard(app.get(JwtService), { getClient: () => redisApp }, { getAllAndOverride: () => false });
    const yc = { headers: { authorization: `Bearer ${tokenThang[thang]}` } };
    const ngCanh = {
      getType: () => 'http',
      getHandler: () => null,
      getClass: () => null,
      switchToHttp: () => ({ getRequest: () => yc }),
    };
    sau = {
      accessThang: await g.canActivate(ngCanh).then(
        () => 'qua',
        (e) => `${e?.getStatus?.() ?? 500} ${e?.message}`,
      ),
    };
  }
  return {
    ten: ca.ten,
    nhanh: ca.nhanh ?? null,
    xenKe: ca.xenKe,
    dongHoLogin: MS_LOGIN_DUA,
    dongHo: MS_DUA,
    cookie: { ...phanJWT(cookie), sha256: bam(cookie) },
    nguon,
    redisTruoc,
    ketQua: { A: ketQua.A, B: ketQua.B },
    vet: ll.vet,
    audit: ll.audit,
    redisSau,
    sau,
  };
}

// ---------------------------------------------------------------------------
// Lát 2b, Task 2: --do-sau, --do-sau-mot, --dua-dangky, --han-tx

// Dòng đầu của mọi oracle do probe sinh (hợp đồng 2b "Cách viết phần plan").
const DAU_ORACLE = { _dau: { node: NODE_CAN, script: 'scripts/probe/p-auth-offline.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } };
const inDong = (o) => process.stdout.write(JSON.stringify(o) + '\n');
const ngu = (ms) => new Promise((r) => setTimeout(r, ms));

const ROUTE_DO_SAU = ['login', 'register'];
const HINH_DO_SAU = ['mang', 'object', 'mang-trong-email', 'object-trong-key-la', 'xen-ke'];
const DO_SAU_TU = 500;
const DO_SAU_DEN = 4000;
const DO_SAU_RAT_LON = 50000;
const XFF_DO_SAU = '10.122.0.1';
const CORR_DO_SAU = 'p-auth-offline-do-sau';

// Thân JSON lồng d tầng (tính cả gốc) theo hình (hợp đồng 2b §2 Task 2).
function thanSau(hinh, d) {
  const mang = (n) => '['.repeat(n) + ']'.repeat(n);
  const doiTuong = (n) => '{"a":'.repeat(n - 1) + '{}' + '}'.repeat(n - 1);
  switch (hinh) {
    case 'mang':
      return mang(d);
    case 'object':
      return doiTuong(d);
    case 'mang-trong-email':
      return '{"email":' + mang(d - 1) + ',"password":"x"}';
    case 'object-trong-key-la':
      return '{"x":' + doiTuong(d - 1) + '}';
    case 'xen-ke': {
      // Tầng lẻ (gốc là tầng 1) là mảng, tầng chẵn là object.
      let s = d % 2 === 1 ? '[]' : '{}';
      for (let i = d - 1; i >= 1; i--) s = i % 2 === 1 ? '[' + s + ']' : '{"a":' + s + '}';
      return s;
    }
  }
  throw new Error(`hình lạ: ${hinh}`);
}

// Một điểm đo trong tiến trình lạnh: đúng MỘT request tới route.
async function doSauMot(port, route, hinh, d) {
  const than = Buffer.from(thanSau(hinh, d), 'utf8');
  const res = await goi(
    port,
    'POST',
    `/api/v1/auth/${route}`,
    {
      'Content-Type': 'application/json',
      'Content-Length': String(than.length),
      'X-Forwarded-For': XFF_DO_SAU,
      'X-Correlation-ID': CORR_DO_SAU,
    },
    than,
  );
  let msg = null;
  try {
    msg = JSON.parse(res.raw.toString('utf8')).msg ?? null;
  } catch {
    // thân không phải JSON: msg null
  }
  return { status: res.status, msg };
}

// Cha của --do-sau: mỗi điểm một tiến trình con (spawnSync, tuần tự); con nhận
// database qua PROBE_DATABASE_URL và tự chạy dưới flock (không PROBE_KHOA_DB15).
// Trả true khi mọi kiểm đạt.
function doSau(url, cacRoute, cacHinh) {
  const env = { ...process.env, PROBE_DATABASE_URL: url };
  delete env.PROBE_KHOA_DB15;
  const script = fileURLToPath(import.meta.url);
  const diem = (route, hinh, d, lan) => {
    const r = spawnSync(process.execPath, [script, '--do-sau-mot', route, hinh, String(d), String(lan)], {
      env,
      encoding: 'utf8',
      maxBuffer: 1 << 24,
    });
    const dong = (r.stdout ?? '').trim().split('\n').pop();
    if (r.status !== 0 || !dong) {
      throw new Error(`--do-sau-mot ${route} ${hinh} ${d} ${lan}: exit ${r.status} ${r.error?.message ?? ''}\n${(r.stderr ?? '').slice(-3000)}`);
    }
    const { status, msg } = JSON.parse(dong);
    inDong({ loai: 'diem', route, hinh, doSau: d, lan, status, msg });
    return status;
  };
  // n tiến trình ở độ sâu d; dungKhi500 ⇒ dừng ở lần 500 đầu. Trả các status.
  const loat = (route, hinh, d, n, dungKhi500) => {
    const ra = [];
    for (let lan = 1; lan <= n; lan++) {
      ra.push(diem(route, hinh, d, lan));
      if (dungKhi500 && ra.at(-1) === 500) break;
    }
    return ra;
  };
  const cap = cacRoute.flatMap((route) => cacHinh.map((hinh) => [route, hinh]));

  let T = Infinity;
  for (const [route, hinh] of cap) {
    let lo = DO_SAU_TU;
    let hi = DO_SAU_DEN;
    while (lo < hi) {
      const giua = Math.floor((lo + hi) / 2);
      if (loat(route, hinh, giua, 3, false).includes(500)) hi = giua;
      else lo = giua + 1;
    }
    inDong({ loai: 'nguong', route, hinh, nguong: hi });
    T = Math.min(T, hi);
  }
  let tatCa400 = false;
  for (;;) {
    let co500 = false;
    tatCa400 = true;
    for (const [route, hinh] of cap) {
      const st = loat(route, hinh, T - 1, 5, true);
      if (st.some((s) => s !== 400)) tatCa400 = false;
      if (st.includes(500)) {
        co500 = true;
        break;
      }
    }
    if (!co500) break;
    T -= 1;
  }
  let kiem4000 = true;
  for (const [route, hinh] of cap) if (!loat(route, hinh, DO_SAU_DEN, 3, false).every((s) => s === 500)) kiem4000 = false;
  let kiem50000 = true;
  for (const route of cacRoute) {
    if (cacHinh.includes('mang') && !loat(route, 'mang', DO_SAU_RAT_LON, 3, false).every((s) => s === 500)) kiem50000 = false;
  }
  inDong({ loai: 'tomTat', T, kiemT1: { lan: 5, tatCa400 }, kiem4000, kiem50000 });
  return tatCa400 && kiem4000 && kiem50000;
}

// sha256 của refresh token mà generateTokens phát cho (uid, sid) ở đồng hồ ảo
// ms: payload {sub, sid, tokenType, iat, exp = iat + 7 ngày}, HS256, secret CI.
function hashRefreshCua(uid, sid, ms) {
  const iat = Math.floor(ms / 1000);
  return bam(dungToken({ ky: 'refresh', alg: 'HS256', sub: uid, sid, tokenType: 'refresh', iat, exp: iat + 7 * 24 * 3600 }));
}

// Mọi lệnh SET refresh_token:* của vết phải ghi đúng h (hash ký lại); lệch ⇒
// thay dấu sẽ để lại hash phụ thuộc id ngẫu nhiên ⇒ lỗi.
function kiemHashRefresh(dsLenh, h, nhan) {
  for (const l of dsLenh) {
    if (l[0] === 'SET' && String(l[1]).startsWith('refresh_token:') && l[2] !== h) {
      throw new Error(`${nhan}: ${l[1]} ghi hash khác refresh token ký lại`);
    }
  }
}

// Thay mọi lần xuất hiện (theo chữ) của từng [từ, dấu] trong v.
function thayDau(v, cap) {
  let s = JSON.stringify(v);
  for (const [tu, dau] of cap) s = s.split(tu).join(dau);
  return JSON.parse(s);
}

const laKeyRateLimit = (lenh) => String(lenh[1] ?? '').startsWith('rate_limit:');

async function dangKyHTTP(port, email, ten, xff, corr) {
  const than = Buffer.from(JSON.stringify({ email, password: MAT_KHAU, name: ten }));
  return goi(
    port,
    'POST',
    '/api/v1/auth/register',
    { 'Content-Type': 'application/json', 'Content-Length': String(than.length), 'X-Forwarded-For': xff, 'X-Correlation-ID': corr },
    than,
  );
}

function msgCua(res) {
  try {
    return JSON.parse(res.raw.toString('utf8')).msg ?? null;
  } catch {
    return null;
  }
}

async function demDong(sql, thamSo) {
  return (await poolDB.query(sql, thamSo)).rows[0].n;
}

// --dua-dangky (NB-044, spec SP2 §12.5.4).
const EMAIL_DUA_DANGKY = 'sp2-dua-dangky@flashsale.test';
const MS_DUA_DANGKY = 1791257430250;
const LUONG_DUA_DANGKY = {
  A: { xff: '10.122.0.2', corr: 'dua-dangky-A', sid: '5b2c51d0-0000-4000-8000-0000000d0441' },
  B: { xff: '10.122.0.3', corr: 'dua-dangky-B', sid: null },
};
const HEX_DUA_DANGKY = bam('p-auth-offline:dua-dangky:xsrf');
const CHO_CONG_MS = 15000;

async function duaDangKy(port) {
  await flushDB15();
  await datLaiDB();
  await xoaUserNgoaiSeed();
  msAo = MS_DUA_DANGKY;
  const hangDoi = {
    A: { uuid: [LUONG_DUA_DANGKY.A.sid], hex32: [HEX_DUA_DANGKY] },
    B: { uuid: [], hex32: [] },
  };
  const sql = [];
  const vetL = [];
  const loiLich = [];
  const cong = (ten) => {
    const c = { ten, daMo: false };
    c.p = new Promise((r) => {
      c.mo = () => {
        c.daMo = true;
        r();
      };
    });
    return c;
  };
  const aSelect = cong('A SELECT xong');
  const bSelect = cong('B SELECT xong');
  const aCommit = cong('A COMMIT xong');
  const cho = (c) =>
    Promise.race([
      c.p,
      ngu(CHO_CONG_MS).then(() => {
        if (c.daMo) return;
        loiLich.push(`chờ "${c.ten}" quá ${CHO_CONG_MS} ms`);
        throw new Error(`--dua-dangky: chờ "${c.ten}" quá hạn`);
      }),
    ]);
  for (const L of ['A', 'B']) luongTheoCorr.set(LUONG_DUA_DANGKY[L].corr, L);
  hangLuong = Object.fromEntries(Object.entries(hangDoi).map(([L, h]) => [L, { uuid: [...h.uuid], hex32: [...h.hex32], loi: [] }]));
  demBam = { A: 0, B: 0 };
  vetHTTP = vetL;
  // Lịch: A INSERT chờ B SELECT xong; B INSERT chờ A COMMIT xong; B gửi khi A
  // SELECT xong. Ghi câu lúc gửi (sau khi qua cổng).
  mocSQL = async (luong, cau, goiCau) => {
    if (!cau) return goiCau();
    if (cau === 'taoUser') await cho(luong === 'A' ? bSelect : aCommit);
    const muc = { luong, cau, loi: '' };
    sql.push(muc);
    try {
      return await goiCau();
    } catch (e) {
      muc.loi = String(e?.code ?? 'khong-ma');
      throw e;
    } finally {
      if (cau === 'userTheoEmail') (luong === 'A' ? aSelect : bSelect).mo();
      if (luong === 'A' && cau === 'COMMIT') aCommit.mo();
    }
  };
  let res;
  let loiHang = [];
  let bcryptDem = null;
  try {
    const gui = (L) => dangKyHTTP(port, EMAIL_DUA_DANGKY, 'Dua', LUONG_DUA_DANGKY[L].xff, LUONG_DUA_DANGKY[L].corr);
    const pA = gui('A');
    await cho(aSelect);
    const pB = gui('B');
    res = { A: await pA, B: await pB };
    await Promise.all([...choAudit]);
  } finally {
    // Dọn MỌI trạng thái toàn cục của lượt đua cả ở đường lỗi (cổng quá hạn,
    // request lỗi): móc SQL và HTTP, hàng đợi theo luồng, bộ đếm bcrypt, bảng
    // luồng theo correlation id — không để lượt sau (hay finally của main)
    // thấy móc của lượt này.
    mocSQL = null;
    vetHTTP = null;
    loiHang = Object.entries(hangLuong ?? {}).flatMap(([L, h]) => [
      ...h.loi.map((l) => `${L}: ${l}`),
      ...(h.uuid.length || h.hex32.length ? [`${L}: hàng đợi còn thừa`] : []),
    ]);
    bcryptDem = demBam;
    hangLuong = null;
    demBam = null;
    luongTheoCorr.clear();
  }
  if (loiLich.length || loiHang.length) throw new Error(`--dua-dangky: ${[...loiLich, ...loiHang].join('; ')}`);

  const corrs = Object.values(LUONG_DUA_DANGKY).map((l) => l.corr);
  const ids = (await poolDB.query('SELECT id::text AS id FROM iam.users WHERE email = $1', [EMAIL_DUA_DANGKY])).rows.map((r) => r.id);
  const auditRegistered = await demDong(
    `SELECT count(*)::int AS n FROM platform.audit_logs WHERE action = 'user.registered' AND correlation_id = ANY($1)`,
    [corrs],
  );
  const redisSau = await dumpRedis();
  const ra = {
    ten: 'p2002',
    email: EMAIL_DUA_DANGKY,
    dongHo: MS_DUA_DANGKY,
    hangDoi,
    ketQua: { A: { status: res.A.status, msg: msgCua(res.A) }, B: { status: res.B.status, msg: msgCua(res.B) } },
    sql,
    vet: vetL.filter((v) => v.luong && !laKeyRateLimit(v.lenh)),
    bcrypt: bcryptDem,
    soUser: ids.length,
    auditRegistered,
    redisSau,
  };
  if (ids.length !== 1) return ra;
  // Id của A (bên thắng) và hash refresh token phát cho nó: kiểm hash bằng ký
  // lại token và bằng cookie A nhận được, rồi thay bằng dấu.
  const h = hashRefreshCua(ids[0], LUONG_DUA_DANGKY.A.sid, MS_DUA_DANGKY);
  const cookieA = giaTriCookie(res.A, 'refreshToken');
  if (cookieA !== undefined && bam(cookieA) !== h) throw new Error('--dua-dangky: refresh token của A khác token ký lại');
  kiemHashRefresh(ra.vet.map((v) => v.lenh), h, '--dua-dangky');
  return thayDau(ra, [
    [ids[0], '«uidA»'],
    [h, '«hashRefreshA»'],
  ]);
}

// --han-tx (spec SP2 §12.3 "Thời hạn transaction", §12.5.4).
const CA_HAN_TX = ['het-han-luc-bam', 'het-han-sau-insert', 'insert-cho-khoa-rollback', 'insert-cho-khoa-commit', 'pool-can'];
const MS_HAN_TX = 1791258030250;
const SID_HAN_TX = '5b2c51d0-0000-4000-8000-0000000d0b2b';
const HEX_HAN_TX = bam('p-auth-offline:han-tx:xsrf');
const SO_KET_NOI_PRISMA = 30; // PrismaPg max (core/database/prisma.service.ts)

async function hanTx(port, url, ca) {
  const tuyChon = prismaThat._engineConfig?.transactionOptions ?? {};
  const { maxWait, timeout } = tuyChon;
  if (maxWait !== 2000 || timeout !== 5000) {
    throw new Error(`--han-tx: transactionOptions của PrismaService = ${JSON.stringify(tuyChon)}, cần production {maxWait 2000, timeout 5000}`);
  }
  await flushDB15();
  await datLaiDB();
  await xoaUserNgoaiSeed();
  const n = CA_HAN_TX.indexOf(ca) + 1;
  const email = `sp2-han-tx-${ca}@flashsale.test`;
  const corr = `han-tx-${ca}`;
  msAo = MS_HAN_TX;
  const hangDoi = { uuid: [SID_HAN_TX], hex32: [HEX_HAN_TX] };
  const td = { cauLoi: null, ma: null, uid: null, cb: 'chua' };
  const sql = [];
  const vetL = [];
  let ngoai = null;
  const giu = [];
  try {
    if (ca === 'het-han-luc-bam') treBam = timeout + 1000;
    if (ca === 'het-han-sau-insert') {
      mocRedis = { khop: (l) => l[0] === 'SET' && String(l[1]).startsWith('session:'), ms: timeout + 1000, daDung: false };
    }
    if (ca.startsWith('insert-cho-khoa-')) {
      // Phiên pg riêng giữ khoá unique của email (INSERT chưa commit).
      ngoai = new pg.Client({ connectionString: url });
      await ngoai.connect();
      await ngoai.query('BEGIN');
      await ngoai.query(
        `INSERT INTO iam.users (email, password, name, role, status, deleted, created_at, updated_at)
         VALUES ($1, 'giu-cho-khong-phai-bcrypt', 'Ngoai', 'USER', 1, 0, now(), now())`,
        [email],
      );
    }
    if (ca === 'pool-can') {
      // Đủ SO_KET_NOI_PRISMA tx tương tác giữ mọi kết nối của pool PrismaPg tới
      // mốc maxWait + 3000 ms.
      let daGiu = 0;
      await new Promise((du, loi) => {
        for (let i = 0; i < SO_KET_NOI_PRISMA; i++) {
          giu.push(
            prismaThat
              .$transaction(
                async (tx) => {
                  await tx.$queryRawUnsafe('SELECT 1');
                  if (++daGiu === SO_KET_NOI_PRISMA) du();
                  await ngu(maxWait + 3000);
                },
                { maxWait: 60000, timeout: 60000 },
              )
              .catch((e) => loi(e)),
          );
        }
      });
    }
    luongTheoCorr.set(corr, 'dk');
    hangLuong = { dk: { uuid: [...hangDoi.uuid], hex32: [...hangDoi.hex32], loi: [] } };
    theoDoiTx = td;
    mocSQL = async (luong, cau, goiCau) => {
      if (cau) sql.push({ cau, cbDangChay: td.cb === 'dang' });
      return goiCau();
    };
    vetHTTP = vetL;
    const pRes = dangKyHTTP(port, email, 'Han Tx', `10.122.0.${10 + n}`, corr);
    const hen = ngoai
      ? ngu(timeout + 2000).then(() => ngoai.query(ca.endsWith('-commit') ? 'COMMIT' : 'ROLLBACK'))
      : Promise.resolve();
    const res = await pRes;
    await hen;
    await Promise.all(giu);
    await Promise.all([...choAudit]);
    // Như số đo của addendum: chờ thêm để tx bị bỏ vì maxWait (pool-can) kịp
    // lấy kết nối, BEGIN rồi trả về pool.
    await ngu(1500);
    const loiHang = hangLuong.dk.loi;
    if (loiHang.length) throw new Error(`--han-tx ${ca}: ${loiHang.join('; ')}`);
    const ra = {
      ca,
      email,
      hanTx: { cho: maxWait, tong: timeout },
      cauLoi: td.cauLoi,
      ma: td.ma,
      rollbackOHan: sql.some((c) => c.cau === 'ROLLBACK' && c.cbDangChay),
      status: res.status,
      msg: msgCua(res),
      setCookie: setCookieCua(res).length,
      vetRedis: vetL.filter((v) => v.luong === 'dk' && !laKeyRateLimit(v.lenh)).map((v) => v.lenh),
      soUser: await demDong('SELECT count(*)::int AS n FROM iam.users WHERE email = $1', [email]),
      soAuditRegistered: await demDong(
        `SELECT count(*)::int AS n FROM platform.audit_logs WHERE action = 'user.registered' AND correlation_id = $1`,
        [corr],
      ),
      idleInTransactionSau: await demDong(
        `SELECT count(*)::int AS n FROM pg_stat_activity
          WHERE datname = current_database() AND state = 'idle in transaction' AND pid <> pg_backend_pid()`,
      ),
      dongHo: MS_HAN_TX,
      hangDoi,
    };
    if (!td.uid) return ra;
    const h = hashRefreshCua(td.uid, SID_HAN_TX, MS_HAN_TX);
    kiemHashRefresh(ra.vetRedis, h, `--han-tx ${ca}`);
    return thayDau(ra, [
      [td.uid, '«uid»'],
      [h, '«hashRefresh»'],
    ]);
  } finally {
    treBam = 0;
    mocRedis = null;
    theoDoiTx = null;
    mocSQL = null;
    vetHTTP = null;
    hangLuong = null;
    luongTheoCorr.clear();
    await ngoai?.end().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// Lát 2c, Task 2(d): --vet-policies (oracle vết CoQuyen, spec SP2 §13.1 M2)

// Năm ca cố định, đúng thứ tự (hợp đồng 2c §2 Task 2(d)): tài khoản seed của
// test/testdb/seed/auth-seed.sql; "lanh" ⇒ DEL perms:<role> sau login.
const CA_VET_POLICIES = [
  { ca: 'admin-lanh', email: 'sp2-admin@flashsale.test', role: 'ADMIN', lanh: true },
  { ca: 'admin-am', email: 'sp2-admin@flashsale.test', role: 'ADMIN', lanh: false },
  { ca: 'user-lanh', email: 'user_049941@flashsale.com', role: 'USER', lanh: true },
  { ca: 'user-am', email: 'user_049941@flashsale.com', role: 'USER', lanh: false },
  { ca: 'seller-am', email: 'sp2-seller@flashsale.test', role: 'SELLER', lanh: false },
];
// Uuid đích không tồn tại (hợp đồng 2c §0 "Tài khoản": UUID_DICH_ANON).
const UUID_DICH_ANON = '5b2c0000-0000-7000-8000-00000000dead';
const PERM_VET = 'user:anonymize';

async function vetPolicies(port) {
  // Chỉ gửi tới app offline vừa mở.
  const goiApp = (cong, ...a) => {
    if (cong !== port) throw new Error(`--vet-policies: cổng ${cong} không phải cổng app offline ${port}`);
    return goi(cong, ...a);
  };
  const ra = [];
  for (const [i, c] of CA_VET_POLICIES.entries()) {
    await flushDB15();
    await datLaiDB();
    const xff = `10.122.1.${i + 1}`;
    const than = Buffer.from(JSON.stringify({ email: c.email, password: MAT_KHAU }));
    const dn = await goiApp(port, 'POST', '/api/v1/auth/login', {
      'Content-Type': 'application/json',
      'Content-Length': String(than.length),
      'X-Forwarded-For': xff,
      'X-Correlation-ID': `vet-policies-${c.ca}-login`,
    }, than);
    if (dn.status !== 201) throw new Error(`--vet-policies ${c.ca}: login ${c.email} status ${dn.status}`);
    const access = JSON.parse(dn.raw.toString('utf8')).data.accessToken;
    const xsrf = giaTriCookie(dn, 'XSRF-TOKEN');
    if (c.lanh) {
      const lenh = ['DEL', `perms:${c.role}`];
      const loi = loiLenhRedis(lenh, 0);
      if (loi) throw new Error(loi);
      await redisQuanTri.call(...lenh);
    }
    await Promise.all([...choAudit]);
    const thanDich = Buffer.from('{}');
    vet.length = 0;
    demSQLQuyen = { n: 0 };
    ghiVet = true;
    let res;
    try {
      res = await goiApp(port, 'POST', `/api/v1/auth/${UUID_DICH_ANON}/anonymize`, {
        Authorization: `Bearer ${access}`,
        Cookie: `XSRF-TOKEN=${xsrf}`,
        'X-XSRF-TOKEN': xsrf,
        'Content-Type': 'application/json',
        'Content-Length': String(thanDich.length),
        'X-Forwarded-For': xff,
        'X-Correlation-ID': `vet-policies-${c.ca}`,
      }, thanDich);
    } finally {
      ghiVet = false;
    }
    const sqlQuyen = demSQLQuyen.n;
    demSQLQuyen = null;
    const key = `perms:${c.role}`;
    ra.push({
      ca: c.ca,
      role: c.role,
      perm: PERM_VET,
      status: res.status,
      msg: msgCua(res),
      vet: vet.filter((l) => l[1] === key).map((l) => [...l]),
      sqlQuyen,
      ttlSau: await redisQuanTri.ttl(key),
      phanTu: await redisQuanTri.scard(key),
    });
  }
  return ra;
}

// ---------------------------------------------------------------------------
// --phuc-vu

function docThan(req) {
  return new Promise((resolve, reject) => {
    const manh = [];
    req.on('data', (c) => manh.push(c));
    req.on('end', () => resolve(Buffer.concat(manh).toString('utf8')));
    req.on('error', reject);
  });
}

function mangChuoi(v, ten) {
  if (v === undefined) return [];
  if (!Array.isArray(v) || !v.every((x) => typeof x === 'string')) throw new Error(`${ten} phải là mảng chuỗi`);
  return [...v];
}

// Cổng điều khiển của authdiff (xem đầu file). Lỗi ⇒ 400/500 {"loi": …}.
async function dieuKhien(req, res) {
  const tra = (st, v) => {
    res.writeHead(st, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(v));
  };
  try {
    const duong = `${req.method} ${req.url}`;
    if (duong === 'POST /__dieu-khien/dong-ho') {
      const { ms } = JSON.parse(await docThan(req));
      if (!Number.isSafeInteger(ms) || ms <= 0) return tra(400, { loi: 'ms phải là số nguyên dương' });
      msAo = ms;
      return tra(200, { ok: true });
    }
    if (duong === 'POST /__dieu-khien/hang-doi') {
      const h = JSON.parse(await docThan(req));
      hang = { uuid: mangChuoi(h.uuid, 'uuid'), hex32: mangChuoi(h.hex32, 'hex32'), loi: [] };
      return tra(200, { ok: true });
    }
    if (duong === 'POST /__dieu-khien/xoa') {
      await docThan(req);
      await Promise.all([...choAudit]);
      await flushDB15();
      await datLaiDB();
      vet.length = 0;
      hang = { uuid: [], hex32: [], loi: [] };
      return tra(200, { ok: true });
    }
    if (duong === 'GET /__dieu-khien/vet') {
      await Promise.all([...choAudit]);
      const ra = { vet: vet.map((l) => [...l]), hangDoi: { uuid: [...hang.uuid], hex32: [...hang.hex32], loi: hang.loi } };
      vet.length = 0;
      hang.loi = [];
      return tra(200, ra);
    }
    return tra(404, { loi: `không có ${duong}` });
  } catch (e) {
    return tra(500, { loi: String(e?.message ?? e) });
  }
}

// Chạy tới khi stdin đóng hay SIGTERM/SIGINT; trả về để main dọn dẹp.
async function phucVu(app, congDieuKhien) {
  hang = { uuid: [], hex32: [], loi: [] };
  ghiVet = true;
  const sv = http.createServer((req, res) => {
    dieuKhien(req, res);
  });
  await new Promise((resolve, reject) => {
    sv.once('error', reject);
    sv.listen(congDieuKhien, '127.0.0.1', resolve);
  });
  process.stdout.write(
    JSON.stringify({ sanSang: true, cong: app.getHttpServer().address().port, congDieuKhien: sv.address().port }) + '\n',
  );
  await new Promise((resolve) => {
    process.stdin.on('end', resolve);
    process.stdin.on('error', resolve);
    process.stdin.resume();
    process.once('SIGTERM', resolve);
    process.once('SIGINT', resolve);
  });
  ghiVet = false;
  await new Promise((resolve) => sv.close(resolve));
}

// ---------------------------------------------------------------------------

async function main() {
  const ts = process.argv.slice(2);
  const iChup = ts.indexOf('--chup');
  const iDua = ts.indexOf('--dua');
  const iPhucVu = ts.indexOf('--phuc-vu');
  const iDieuKhien = ts.indexOf('--dieu-khien');
  const cheDoKiem = ts.includes('--kiem');
  const iDoSauMot = ts.indexOf('--do-sau-mot');
  const cheDoDoSau = ts.includes('--do-sau');
  const cheDoDuaDangKy = ts.includes('--dua-dangky');
  const cheDoHanTx = ts.includes('--han-tx');
  const cheDoVetPolicies = ts.includes('--vet-policies');
  const laCong = (s) => /^[0-9]+$/.test(s ?? '') && Number(s) <= 65535;
  const giaTriSau = (co) => {
    const i = ts.indexOf(co);
    return i >= 0 ? (ts[i + 1] ?? '') : undefined;
  };
  // --do-sau: --route, --hinh (danh sách con, mặc định đủ); --do-sau-mot: bốn
  // đối số; --han-tx: --ca (một ca, mặc định cả năm theo thứ tự).
  const dsCon = (gt, du) => (gt === undefined ? du : gt.split(','));
  const routeDoSau = dsCon(giaTriSau('--route'), ROUTE_DO_SAU);
  const hinhDoSau = dsCon(giaTriSau('--hinh'), HINH_DO_SAU);
  const [rMot, hMot, dMot, lMot] = iDoSauMot >= 0 ? ts.slice(iDoSauMot + 1, iDoSauMot + 5) : [];
  const caHanTx = giaTriSau('--ca');
  const laSoNguyen = (x, tu, den) => /^[0-9]+$/.test(x ?? '') && Number(x) >= tu && Number(x) <= den;
  if (
    [iChup >= 0, iDua >= 0, iPhucVu >= 0, cheDoKiem, iDoSauMot >= 0, cheDoDoSau, cheDoDuaDangKy, cheDoHanTx, cheDoVetPolicies]
      .filter(Boolean).length !== 1 ||
    (iChup >= 0 && !ts[iChup + 1]) ||
    (iDua >= 0 && !ts[iDua + 1]) ||
    (iPhucVu >= 0 && (!laCong(ts[iPhucVu + 1]) || iDieuKhien < 0 || !laCong(ts[iDieuKhien + 1]))) ||
    (cheDoDoSau &&
      (routeDoSau.length === 0 ||
        hinhDoSau.length === 0 ||
        !routeDoSau.every((r) => ROUTE_DO_SAU.includes(r)) ||
        !hinhDoSau.every((h) => HINH_DO_SAU.includes(h)))) ||
    (iDoSauMot >= 0 &&
      (!ROUTE_DO_SAU.includes(rMot) ||
        !HINH_DO_SAU.includes(hMot) ||
        !laSoNguyen(dMot, 2, DO_SAU_RAT_LON) ||
        !laSoNguyen(lMot, 1, 1000))) ||
    (cheDoHanTx && caHanTx !== undefined && !CA_HAN_TX.includes(caHanTx))
  ) {
    console.error(
      'dùng: p-auth-offline.mjs --chup <file.json> | --kiem [--route refresh,logout,login,register,chung] | --dua <file.json>' +
        ' | --phuc-vu <cổng> --dieu-khien <cổng>' +
        ` | --do-sau [--route ${ROUTE_DO_SAU.join(',')}] [--hinh ${HINH_DO_SAU.join(',')}]` +
        ` | --do-sau-mot <${ROUTE_DO_SAU.join('|')}> <${HINH_DO_SAU.join('|')}> <độ sâu 2…${DO_SAU_RAT_LON}> <lần>` +
        ` | --dua-dangky | --han-tx [--ca ${CA_HAN_TX.join('|')}] | --vet-policies`,
    );
    process.exit(2);
  }
  if (iDoSauMot >= 0 || cheDoDoSau || cheDoDuaDangKy || cheDoHanTx || cheDoVetPolicies) {
    if (process.env.NODE_ENV === 'production') {
      console.error('p-auth-offline: --do-sau, --do-sau-mot, --dua-dangky, --han-tx, --vet-policies chạy với NODE_ENV khác production');
      process.exit(2);
    }
    // Prisma (log ['error'] của PrismaService ở production) in lỗi query bằng
    // console.log: chuyển sang stderr để stdout chỉ có dòng JSON của oracle.
    console.log = (...a) => console.error(...a);
  }
  if (iChup >= 0) {
    // Đọc mục trước khi dựng database/Redis để chốt NODE_ENV và lệnh của mọi
    // bước redisLenh chạy trước mọi I/O.
    const muc = JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8')).muc;
    kiemNodeEnvMuc(muc?.id);
    const loi = loiLenhRedisMuc(muc);
    if (loi) {
      console.error(`p-auth-offline: ${loi}`);
      process.exit(2);
    }
    // Lát 2c: ca treo NB-058 không bao giờ gửi (treo Nest sau UPDATE). Kiểm
    // thân (sau thay dấu; giải nén, giải mã như body-parser — loiChotNB058)
    // TRƯỚC khi mở database/Redis.
    const loiChot = loiChotNB058(thanByte(muc), muc?.headers);
    if (loiChot) {
      console.error(`p-auth-offline: mục ${muc?.id}: ${loiChot} — không gửi`);
      process.exit(2);
    }
  }
  let db = null;
  let url = process.env.PROBE_DATABASE_URL;
  if (url) {
    if (!MAU_TEN_DB.test(tenDB(url))) {
      console.error(
        `p-auth-offline: PROBE_DATABASE_URL trỏ vào database "${tenDB(url)}" — chỉ nhận database test schema_selftest_<12 hex>`,
      );
      process.exit(2);
    }
  } else {
    db = await taoDBThu();
    url = db.url;
  }
  if (cheDoDoSau) {
    // Cha: không Redis, không app; con tự giữ khoá DB 15.
    let dat = false;
    try {
      inDong(DAU_ORACLE);
      dat = doSau(url, routeDoSau, hinhDoSau);
    } finally {
      await db?.xoa();
    }
    process.exit(dat ? 0 : 1);
  }
  let app = null;
  let ma = 0;
  try {
    poolDB = new pg.Pool({ connectionString: url, max: 2 });
    prismaThat = new PrismaService({ getOrThrow: (k) => ({ DATABASE_URL: url, NODE_ENV: 'production' })[k] });
    await redisQuanTri.connect();
    await redisApp.connect();
    await flushDB15();
    await datLaiDB();
    app = await dungApp(iPhucVu >= 0 ? Number(ts[iPhucVu + 1]) : cheDoVetPolicies ? CONG_APP_VET : 0);
    const port = app.getHttpServer().address().port;
    if (iPhucVu >= 0) {
      if (process.env.NODE_ENV === 'production') throw new Error('--phuc-vu chạy với NODE_ENV khác production');
      await phucVu(app, Number(ts[iDieuKhien + 1]));
    } else if (iChup >= 0) {
      const { muc } = JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8'));
      process.stdout.write(JSON.stringify(await chup(port, muc)) + '\n');
    } else if (iDua >= 0) {
      if (process.env.NODE_ENV === 'production') throw new Error('--dua chạy với NODE_ENV khác production');
      const ca = JSON.parse(fs.readFileSync(ts[iDua + 1], 'utf8'));
      process.stdout.write(JSON.stringify(await dua(app, port, ca)) + '\n');
    } else if (iDoSauMot >= 0) {
      inDong(await doSauMot(port, rMot, hMot, Number(dMot)));
    } else if (cheDoDuaDangKy) {
      const dong = await duaDangKy(port);
      inDong(DAU_ORACLE);
      inDong(dong);
    } else if (cheDoHanTx) {
      const ds = [];
      for (const ca of caHanTx === undefined ? CA_HAN_TX : [caHanTx]) ds.push(await hanTx(port, url, ca));
      inDong(DAU_ORACLE);
      for (const d of ds) inDong(d);
    } else if (cheDoVetPolicies) {
      const ds = await vetPolicies(port);
      inDong(DAU_ORACLE);
      for (const d of ds) inDong(d);
    } else {
      if (process.env.NODE_ENV === 'production') {
        throw new Error('--kiem chạy với NODE_ENV khác production (golden sống chụp ở dev)');
      }
      const i = ts.indexOf('--route');
      const cacRoute = i >= 0 ? ts[i + 1].split(',') : ROUTE_KIEM;
      for (const r of cacRoute) if (!ROUTE_KIEM.includes(r)) throw new Error(`route lạ: ${r}`);
      const { hong, dem } = await kiem(port, cacRoute);
      const tom = Object.entries(dem).map(([r, n]) => `${r} ${n}`).join(', ');
      if (hong > 0) {
        console.log(`\n${hong} kiểm tra LỆCH hay THIẾU (${tom}): app offline chưa đủ trung thực, ` +
          'không được ghi golden auth-off-*.');
        ma = 1;
      } else {
        console.log(`\nKHỚP: app offline cho đúng response của mọi golden sống auth đã kiểm (${tom}).`);
      }
    }
  } finally {
    await app?.close().catch(() => {});
    await prismaThat?.$disconnect().catch(() => {});
    await poolDB?.end().catch(() => {});
    if (redisQuanTri.status === 'ready') {
      await flushDB15().catch(() => {});
    }
    redisQuanTri.disconnect();
    redisApp.disconnect();
    await db?.xoa();
  }
  process.exit(ma);
}

main().catch((e) => {
  console.error('LỖI', e && e.stack ? e.stack : e);
  process.exit(1);
});

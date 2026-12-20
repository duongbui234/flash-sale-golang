#!/usr/bin/env node
// scripts/probe/p-anonymize-ly-do.mjs
//
// SP2 lát 2c, Task 2(b) (spec SP2 §13.1 M7, §13.4.1, §13.7 điểm 5; hợp đồng 2c
// §2 Task 2(b)): CORPUS `reason` của POST /api/v1/auth/:userId/anonymize — Nest
// ghi audit new_value = K(Z(Ro({reason, anonymizedAt}))) của Prisma 7.8.0
// (runtime/client.js), rồi PG parse jsonb. Mỗi ca chạy anonymize THẬT của app
// Nest offline trên một nạn nhân riêng và ghi kết quả; Go (internal/iam/auth
// lydo.go, Task 6) so từng dòng. Dựng lại từ addendum
// bang-chung/k2c-anonymize-offline.mjs (app, nhóm ca a, g, h, i, x, y, z) và
// k2c-treo.mjs (ca treo NB-058 trong tiến trình con có hạn giờ cứng).
//
// App offline (mọi class nạp từ backend/dist và node_modules của repo NestJS —
// KHÔNG sửa repo đó): AuthController, AuthService, CsrfService, AuditService,
// UserAnonymizationService THẬT; AuthzService THẬT không onModuleInit (mặt tiền
// getPermissionsForRole, enforcePermission); PoliciesGuard (metadata của route);
// 5 APP_GUARD theo thứ tự ADR-001; ValidationPipe như main.ts; APP_FILTER
// HttpExceptionFilter; APP_INTERCEPTOR TransformInterceptor, LoggingInterceptor;
// middleware CorrelationId/DrainTracker/HttpMetrics forRoutes('*'); enableCors,
// setGlobalPrefix('api/v1'), trust proxy 1, apiHelmet, cookieParser. Prisma
// 7.8.0 + adapter-pg THẬT trên database thử. Redis là bản GIẢ trong bộ nhớ (lớp
// RedisGia): không kết nối Redis nào, bỏ qua REDIS_* (cách đọc A43 ở spec §13.7
// "Các điểm addendum tự quyết": corpus chỉ so new_value, status, trạng thái DB).
// Đồng hồ ảo đứng yên ở DONG_HO (new Date(), Date.now()), nên anonymizedAt của
// mọi ca là toISOString(DONG_HO).
//
// Cha / con:
//   - CHA (mặc định) giữ database thử, KHÔNG nạp app: nhận PROBE_DATABASE_URL
//     (tên phải là schema_selftest_<12 hex>) hay tự tạo database cùng luật trên
//     DIRECT_URL (db/schema.sql, test/testdb/seed/rbac.sql, auth-seed.sql) và
//     DROP … WITH (FORCE) trong finally. Kiểm current_database() trước mọi lệnh
//     ghi. Tự INSERT (hay đặt lại) nạn nhân của từng ca: id
//     5b2c0000-0000-7000-8000-0000000c<NNNN>, email
//     sp2-probe-anon-<NNNN>@flashsale.test (NNNN = vị trí 1-based của ca trong
//     danh sách đầy đủ) — không chờ seed nạn nhân của Task 9.
//   - CON (--con <id,…>, chỉ cha gọi) nạp app, đổi mật khẩu sp2-admin thành
//     một mật khẩu ngẫu nhiên của lượt (bcrypt cost 4, không in), login admin
//     QUA APP, rồi với từng ca in {"batDau":<id>}, gửi đúng một POST anonymize
//     (Bearer + cặp CSRF của login; XFF 10.122.2.1), in {"ketQua":<dòng>}.
//   - Ca thường chạy theo lô trong một tiến trình con; mỗi ca hạn 10 s từ
//     batDau (quá ⇒ cha SIGKILL lô, ghi ca đó "treo", chạy tiếp bằng tiến trình
//     mới). Ca "lạnh" (lồng sâu ≥ 3000: ngưỡng JIT, spec §13.7 điểm 2) chạy
//     riêng một tiến trình (login rồi đúng một request). Ca treo NB-058 (Decimal
//     giả có toStringTag trong values) và ca đối chứng của nó: MỖI ca một tiến
//     trình con riêng, spawnSync hạn --han-treo giây, killSignal SIGKILL; hết
//     hạn ⇒ cha ghi "treo", tự đọc dòng nạn nhân và audit, chờ kết nối của tiến
//     trình bị giết đóng hẳn rồi chạy ca kế. Không ca nào tới Nest sống.
//   - Cha giải stdout/stderr của con bằng StringDecoder (setEncoding('utf8')):
//     ký tự nhiều byte bị cắt ở ranh giới mảnh pipe được ghép lại, không thành
//     U+FFFD. Dòng giao thức không phải JSON ⇒ cha giết con, báo lỗi, vẫn DROP
//     database thử (finally). Môi trường của con bỏ mọi REDIS_* (con chỉ dùng
//     Redis giả); --con và --do-sau-mot thấy REDIS_* ⇒ exit 2 trước mọi I/O.
//   - Móc test PROBE_THU_DONG_HONG=1 (chỉ --con đọc): con in một dòng không phải
//     JSON trước ca đầu (TestProbeAnonymizeLyDo_DongGiaoThucHong_DropDB).
//
// Cờ id036 lấy bằng QUAN SÁT lời gọi yp thật của Prisma (không dò chữ trên
// thân): con bọc Date, Decimal của @prisma/client-runtime-utils, BigInt,
// Buffer.from(…, "base64"), JSON.parse trước khi nạp Prisma; chỉ tính lời gọi có
// khung `yp` (runtime/client.js) trong stack. yp với DateTime/Decimal, hay với
// BigInt/Bytes/Json mà value không phải chuỗi ⇒ id036 true (con in ngay
// {"quanSat":{"id","id036":true}} bằng ghi đồng bộ, nên ca bị giết vẫn có cờ).
//
// Ra stdout: dòng {"_dau":…} rồi mỗi ca một dòng, theo thứ tự danh sách (hợp
// đồng 2c §2 Task 2(b)):
//   {"id","thanB64","dongHo","status":201|500|null,"newValue"?,"loi"?,"scrub",
//    "audit","id036"}
// newValue = text tham số new_value mà Prisma gửi PG trong INSERT audit (có khi
// Prisma tuần tự xong, kể cả loi pg22P05, pg22P02, logNem); loi: nem (bộ tuần
// tự ném), quaSau (RangeError lồng sâu), pg22P05/pg22P02 (PG từ chối jsonb),
// logNem (String(reason) của dòng log ném sau khi xong), treo; scrub = dòng nạn
// nhân deleted = 1 sau request; audit = số dòng user.anonymized theo entity_id.
//
// Task 2(c) (spec §13.4.1 dòng "độ sâu reason", §13.7 điểm 2; hợp đồng 2c §2
// Task 2(c)) — NGƯỠNG ĐỘ SÂU reason (ID-034 mở rộng, T_a):
//   --do-sau [--hinh mang,…]
//                        Cha giữ database thử, KHÔNG nạp app. Mỗi điểm đo là MỘT
//                        tiến trình con lạnh mới (--do-sau-mot), không request nào
//                        chạy trước. Với mỗi hình (HINH_DO_SAU, độ sâu d = số mảng
//                        hay object theo định nghĩa M7, reason ở tầng 1): tìm nhị
//                        phân trên [2000, 5000] ([2000, 12000] với proto, proto-la)
//                        độ sâu nhỏ nhất mà ít nhất một trong 3 tiến trình ra 500
//                        ⇒ dòng nguong; T_a = min ngưỡng của chín hình gốc
//                        (HINH_GOC); kiểm T_a−1 cho MỌI hình gốc bằng 5 tiến trình
//                        (có 500 ⇒ T_a := T_a−1, kiểm lại); ghi T_a mỗi hình gốc 5
//                        tiến trình. Chín hình "-la" (HINH_LA, đợt sửa cuối 2c,
//                        T6-I1): cùng d container, phần trong cùng thêm một lá
//                        nguyên thuỷ (số 0) ở tầng d + 1; mỗi hình chặt quanh
//                        ngưỡng riêng: ngưỡng−1 ×8 phải 201, ghi ngưỡng ×8. 5000
//                        (mọi hình trừ proto, proto-la) và 12000 (proto, proto-la)
//                        ×3 phải 500; bốn ca cây không duyệt x05, x06, x07, x09
//                        (40 000 tầng, thân như corpus) phải 201. In _dau, rồi
//                        (khi xong, theo thứ tự đo) {"loai":"diem","hinh","doSau",
//                        "lan","status","loi"?,"khongTatDinh"} | {"loai":"nguong",
//                        "hinh","nguong"} | {"loai":"khongDuyet","ca","doSau":40000,
//                        "status"}, rồi {"loai":"tomTat","Ta","kiemTa1":{"lan":5,
//                        "tatCa201"},"kiemLa":{"lan":8,"tatCa201"},"kiem5000",
//                        "kiem12000Proto","khongDuyet40000"}; khongTatDinh = T_a ≤
//                        doSau < 5000 (proto, proto-la: < 12000). Một
//                        kiểm không đạt ⇒ vẫn in tomTat, exit 1. Tiến độ ra stderr.
//   --do-sau-mot <hình | x05…x09> <độ sâu> <lần>
//                        Một điểm: đặt lại nạn nhân 5b2c0000-0000-7000-8000-0000000c9999,
//                        dựng app, cắm phiên admin vào Redis giả và ký access bằng
//                        secret CI (KHÔNG login: không request nào trước), gửi đúng
//                        MỘT POST anonymize (XFF 10.122.2.2), in {"status","loi"?}.
//
// AN TOÀN (exit 2 trước mọi I/O): Node khác v24.15.0; secret khác secret CI
// công khai (JWT_SECRET=ci-secret, JWT_REFRESH_SECRET=ci-refresh-secret); TZ
// khác UTC (DateTime của Prisma theo TZ; tiến trình con chạy TZ=UTC);
// PROBE_CONG_APP (cổng nghe của app offline, mặc định 0 = ngẫu nhiên) sai dạng
// hay ∈ {8000, 8100, 8180}; PROBE_DATABASE_URL không phải
// schema_selftest_<12 hex>; đối số sai. NEST_UPSTREAM, GO_UPSTREAM bị xoá khỏi
// process.env trước khi nạp app; hàm gửi request chỉ nhận 127.0.0.1:<cổng app
// vừa mở>. Không in token, mật khẩu, hash.
//
// Chạy (gốc repo Go; Node v24.15.0, backend đã build, .env nạp cho DIRECT_URL):
//   JWT_SECRET=ci-secret JWT_REFRESH_SECRET=ci-refresh-secret TZ=UTC \
//     node scripts/probe/p-anonymize-ly-do.mjs [--ca <id,…>] [--han-treo <giây>]
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// PROBE_DATABASE_URL, PROBE_CONG_APP.
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const TEN = 'p-anonymize-ly-do';
function dung(msg) {
  console.error(`${TEN}: ${msg}`);
  process.exit(2);
}

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) dung(`cần Node ${NODE_CAN}, đang chạy ${process.version}`);

// ---------------------------------------------------------------------------
// Chốt an toàn — exit 2 trước mọi I/O.

const KHOA_ACCESS = 'ci-secret';
const KHOA_REFRESH = 'ci-refresh-secret';
if (process.env.JWT_SECRET !== KHOA_ACCESS || process.env.JWT_REFRESH_SECRET !== KHOA_REFRESH) {
  dung('chỉ chạy với secret CI công khai (JWT_SECRET=ci-secret, JWT_REFRESH_SECRET=ci-refresh-secret) — không dùng secret dev');
}
if (process.env.TZ !== 'UTC') {
  dung(`TZ phải là UTC (đang ${JSON.stringify(process.env.TZ ?? null)}): Prisma giải DateTime theo giờ địa phương`);
}
const CONG_CAM = [8000, 8100, 8180];
const CONG_APP_THO = process.env.PROBE_CONG_APP ?? '0';
if (!/^[0-9]{1,5}$/.test(CONG_APP_THO) || Number(CONG_APP_THO) > 65535 || CONG_CAM.includes(Number(CONG_APP_THO))) {
  dung(`PROBE_CONG_APP=${JSON.stringify(CONG_APP_THO)}: cần số 0–65535, không bao giờ 8000, 8100, 8180 (proxy, Nest, Go sống)`);
}
const CONG_APP = Number(CONG_APP_THO);
const MAU_TEN_DB = /^schema_selftest_[0-9a-f]{12}$/;
function tenDB(url) {
  try {
    return decodeURIComponent(new URL(url).pathname.replace(/^\//, ''));
  } catch {
    return '';
  }
}
if (process.env.PROBE_DATABASE_URL !== undefined && !MAU_TEN_DB.test(tenDB(process.env.PROBE_DATABASE_URL))) {
  dung(`PROBE_DATABASE_URL trỏ vào database "${tenDB(process.env.PROBE_DATABASE_URL)}" — chỉ nhận database test schema_selftest_<12 hex>`);
}
// App offline không bao giờ biết địa chỉ Nest/Go sống.
delete process.env.NEST_UPSTREAM;
delete process.env.GO_UPSTREAM;

// ---------------------------------------------------------------------------
// Danh sách ca (hàm thuần; dựng trước mọi I/O để kiểm đối số).

const BS = '\\';
const sau = (n) => '['.repeat(n) + ']'.repeat(n);
const lyDo = (r) => '{"reason":' + r + '}';
const kc = (v) => lyDo('{"__prismaRawParameters__":true,"values":' + v + '}');
const tag = (t, v) => '{"$type":' + JSON.stringify(t) + ',"value":' + v + '}';

function dungCa() {
  const ds = [];
  const them = (id, than, them2 = {}) => ds.push({ id, than: Buffer.isBuffer(than) ? than : Buffer.from(than, 'utf8'), ...them2 });

  // (a) thân và reason — addendum nhóm a (bỏ a01, a02, a04–a08, a29: ca thân
  // không phải JSON hay không có thân thật, không phải ca reason).
  them('a03-object-rong', '{}');
  them('a09-mang', '[]');
  them('a10-reason-vang-key-la', '{"x":1}');
  them('a11-reason-null', lyDo('null'));
  them('a12-reason-object', lyDo('{"b":1,"a":[1,2],"aa":"x"}'));
  them('a13-reason-so', lyDo('12'));
  them('a14-reason-so-chinh-xac', lyDo('0.1000000000000000055511151231257827'));
  them('a15-reason-1e400', lyDo('1e400'));
  them('a16-reason-am-0', lyDo('-0'));
  them('a17-reason-so-lon', lyDo('12345678901234567890'));
  them('a18-reason-nul', lyDo('"a' + BS + 'u0000b"'));
  them('a19-reason-surrogate', lyDo('"a' + BS + 'ud800b"'));
  them('a20-reason-utf8-hong', Buffer.concat([Buffer.from('{"reason":"a'), Buffer.from([0xff]), Buffer.from('b"}')]));
  them('a21-reason-trung-key', '{"reason":"a","reason":"b"}');
  them('a22-proto', '{"__proto__":{"reason":"x"}}');
  them('a23-reason-bool', lyDo('true'));
  them('a24-reason-chuoi', lyDo('"GDPR yêu cầu <x> & ' + BS + 'u2028"'));
  them('a25-reason-sau-mang-5000', lyDo(sau(5000)), { lanh: true });
  them('a26-reason-sau-mang-50000', lyDo(sau(50000)), { lanh: true });
  them('a27-reason-sau-object-3000', lyDo('{"a":'.repeat(3000) + '1' + '}'.repeat(3000)), { lanh: true });
  them('a28-reason-key-ngoai-bmp', lyDo('{"😀":1,"b":2,"10":3,"2":4}'));

  // (g) $type, toJSON, chuỗi 90 kB.
  them('g01-type-datetime', lyDo(tag('DateTime', '"2020-01-01T00:00:00.000Z"')));
  them('g02-type-json', lyDo(tag('Json', '"{' + BS + '"x' + BS + '":1}"')));
  them('g03-type-bigint', lyDo(tag('BigInt', '"5"')));
  them('g04-tojson', lyDo('{"toJSON":1,"a":2}'));
  them('g05-chuoi-90kb', lyDo('"' + 'x'.repeat(90000) + '"'));
  them('g06-type-bytes', lyDo(tag('Bytes', '"AAE="')));
  them('g07-type-decimal', lyDo(tag('Decimal', '"1.5"')));
  them('g08-type-param', lyDo(tag('Param', '"x"')));
  them('g09-type-fieldref', lyDo(tag('FieldRef', '{"_ref":"email","_container":"User"}')));
  them('g10-type-raw', lyDo(tag('Raw', '"x"')));
  them('g11-mang-type', lyDo('[' + tag('DateTime', '"2020-01-01T00:00:00.000Z"') + ']'));
  them('g12-proto-trong-reason', lyDo('{"__proto__":1,"a":2}'));
  them('g13-proto-object-trong-reason', lyDo('{"x":{"__proto__":{"y":1}},"b":[{"__proto__":null}]}'));
  them('g14-reason-nul-trong-key', lyDo('{"a' + BS + 'u0000":1}'));
  them('g15-reason-surrogate-cap', lyDo('"' + BS + 'ud83d' + BS + 'ude00"'));

  // (h) __proto__ trong reason.
  them('h01-proto-object', lyDo('{"__proto__":{"y":1}}'));
  them('h02-proto-null', lyDo('{"__proto__":null}'));
  them('h03-proto-mang', lyDo('{"__proto__":[1]}'));
  them('h04-proto-chuoi', lyDo('{"__proto__":"s","a":1}'));
  them('h05-proto-object-rong', lyDo('{"__proto__":{}}'));
  them('h06-proto-trong-mang', lyDo('[{"__proto__":{"y":1}}]'));
  them('h07-proto-long', lyDo('{"a":{"__proto__":{"y":1}}}'));
  them('h08-proto-object-va-key', lyDo('{"b":2,"__proto__":{"y":1},"a":1}'));
  them('h09-proto-so-va-key-so', lyDo('{"__proto__":5,"2":1,"1":0}'));
  them('h10-proto-object-co-tojson', lyDo('{"__proto__":{"toJSON":1}}'));

  // (i) String(reason) ở dòng log user-anonymization.service.ts:76.
  them('i01-tostring-so', lyDo('{"toString":1}'));
  them('i02-valueof-so', lyDo('{"valueOf":1}'));
  them('i03-mang-tostring', lyDo('[{"toString":1}]'));
  them('i04-tostring-valueof', lyDo('{"toString":"x","valueOf":"y"}'));
  them('i05-mang-long-tostring', lyDo('[[1,{"toString":{}}]]'));
  them('i06-mang-null', lyDo('[null,1,"a",[2,[3]]]'));

  // (x) bọc Raw/values dưới object giữ nguyên, cây không duyệt 40 000 tầng,
  // DateTime hợp lệ.
  them('x01-constructor-con-type', lyDo('{"constructor":5,"a":{"$type":"x"}}'));
  them('x02-proto-mang-con-type', lyDo('{"__proto__":[1],"a":{"$type":"x","b":1}}'));
  them('x03-proto-constructor-con-type', lyDo('{"__proto__":{"constructor":{"name":"X"}},"a":{"$type":"x"}}'));
  them('x04-constructor-con-kc', lyDo('{"constructor":5,"a":{"__prismaRawParameters__":true,"values":' + tag('BigInt', '"5"') + '}}'));
  them('x05-kc-key-thua-sau', lyDo('{"__prismaRawParameters__":true,"values":1,"x":' + sau(40000) + '}'));
  them('x06-tagged-key-thua-sau', lyDo('{"__prismaRawParameters__":true,"values":{"$type":"Enum","value":"E","x":' + sau(40000) + '}}'));
  them('x07-key-trung-ghi-de-sau', lyDo('{"a":' + sau(40000) + ',"a":1}'));
  them('x08-proto-kc-datetime', lyDo('{"__proto__":{"__prismaRawParameters__":true,"values":' + tag('DateTime', '"2020"') + '},"a":1}'));
  them('x09-kc-proto-kc-mang-sau', lyDo('{"__proto__":{"__prismaRawParameters__":true,"values":' + sau(40000) + '},"a":1}'));
  them('x10-kc-datetime-iso', kc(tag('DateTime', '"2020-01-01T00:00:00Z"')));

  // (y) lượt hai Z() trên kết quả Ro().
  them('y01-type-rong', lyDo('{"$type":""}'));
  them('y02-type-rong-long-mang', lyDo('{"a":[{"$type":""}]}'));
  them('y03-constructor-so-con-type-rong', lyDo('{"constructor":5,"a":{"$type":""}}'));
  them('y04-constructor-name-object', lyDo('{"constructor":{"name":"Object"},"__proto__":3,"a":1}'));
  them('y05-constructor-null-con-proto-null', lyDo('{"constructor":null,"a":{"__proto__":null}}'));
  them('y06-proto-mang-con-type-rong', lyDo('{"__proto__":[1],"a":{"$type":""}}'));
  them('y07-kc-bigint', kc(tag('BigInt', '"5"')));
  them('y08-kc-json', kc(tag('Json', '"{' + BS + '"b' + BS + '":2}"')));
  them('y09-kc-type-la', kc('{"$type":"x"}'));
  them('y10-kc-datetime-hong', kc(tag('DateTime', '"khong"')));
  them('y11-kc-bytes', kc(tag('Bytes', '"AAE="')));
  them('y12-kc-decimal', kc(tag('Decimal', '"1.50"')));
  them('y13-kc-bigint-hong', kc(tag('BigInt', '"x"')));
  them('y14-kc-enum', kc(tag('Enum', '"E"')));
  them('y15-kc-fieldref', kc(tag('FieldRef', '{}')));
  them('y16-type-rong-proto-object', lyDo('{"$type":"","__proto__":{"y":1}}'));
  them('y17-proto-type-bigint', lyDo('{"__proto__":' + tag('BigInt', '"5"') + ',"a":1}'));
  them('y18-proto-tojson', lyDo('{"__proto__":{"toJSON":1},"a":1}'));
  them('y19-kc-proto-object', kc('{"__proto__":{"y":1},"a":1}'));
  them('y20-kc-decimal-tag', kc('{"toStringTag":"[object Decimal]"}'));
  them('y21-kc-raw-params-long', kc('{"__prismaRawParameters__":true,"values":1}'));
  them('y22-kc-constructor-so', kc('{"constructor":5,"a":{"$type":"x"}}'));
  them('y23-proto-constructor', lyDo('{"__proto__":{"constructor":{"name":"X"}},"a":{"$type":""}}'));
  them('y24-kc-chuoi', kc('"s"'));
  them('y25-kc-null', kc('null'));

  // (z) nhánh Raw / kc / Fe của lượt một (bỏ z29–z31: role và HEAD, không phải
  // ca reason).
  them('z01-type-proto-object', lyDo('{"$type":"x","__proto__":{"y":1},"a":1}'));
  them('z02-type-proto-null-long', lyDo('{"$type":"x","a":{"__proto__":null}}'));
  them('z03-type-sau-3000', lyDo('{"$type":"x","a":' + sau(3000) + '}'), { lanh: true });
  them('z04-type-sau-6000', lyDo('{"$type":"x","a":' + sau(6000) + '}'), { lanh: true });
  them('z05-type-0-proto', lyDo('{"$type":0,"__proto__":{"y":1},"a":1}'));
  them('z06-mang-type-true-proto-null', lyDo('[{"$type":true,"__proto__":null}]'));
  them('z07-type-rong-proto-null', lyDo('{"$type":"","__proto__":null}'));
  them('z08-type-false-proto', lyDo('{"$type":false,"__proto__":{"y":1},"a":1}'));
  them('z09-type-null', lyDo('{"$type":null,"__proto__":{"y":1},"a":1}'));
  them('z10-type-object-proto-null', lyDo('{"$type":{},"__proto__":null}'));
  them('z11-type-mang-rong', lyDo('{"$type":[],"__proto__":5,"x":1}'));
  them('z12-type-long-trong-thuong', lyDo('{"a":{"$type":"x","__proto__":null},"__proto__":7,"b":1}'));
  them('z13-type-duoi-proto', lyDo('{"__proto__":{"$type":"x","__proto__":null},"a":1}'));
  them('z14-type-tostring', lyDo('{"$type":"x","toString":1}'));
  them('z15-decimal-tag', lyDo('{"toStringTag":"[object Decimal]"}'));
  them('z16-raw-params-values', lyDo('{"__prismaRawParameters__":true,"values":[1,2]}'));
  them('z17-raw-params-khong-values', lyDo('{"__prismaRawParameters__":true,"a":1}'));
  them('z18-raw-params-long', lyDo('{"a":{"__prismaRawParameters__":true,"values":"v"},"b":[{"__prismaRawParameters__":true}]}'));
  them('z19-type-chua-raw-params', lyDo('{"$type":"x","a":{"__prismaRawParameters__":true}}'));
  them('z20-decimal-tag-va-type', lyDo('{"toStringTag":"[object Decimal]","$type":"x"}'));
  them('z21-raw-params-va-type', lyDo('{"__prismaRawParameters__":true,"$type":"x","values":1}'));
  them('z22-decimal-vit', lyDo('{"s":1,"e":1,"d":[1]}'));
  them('z23-decimal-tag-trong-mang', lyDo('[1,{"toStringTag":"[object Decimal]"}]'));
  them('z24-raw-params-false', lyDo('{"__prismaRawParameters__":1,"values":2}'));
  them('z25-type-trong-type-proto-null', lyDo('{"$type":"x","a":{"$type":"y","__proto__":null}}'));
  them('z26-decimal-tag-duoi-type', lyDo('{"$type":"x","a":{"toStringTag":"[object Decimal]"}}'));
  them('z27-raw-params-values-proto-null', lyDo('{"__prismaRawParameters__":true,"values":{"__proto__":null}}'));
  them('z28-raw-params-top-sau', lyDo('{"__prismaRawParameters__":true,"values":' + sau(3000) + '}'), { lanh: true });

  // (t) NB-058 (spec §13.7 điểm 5; addendum k2c-treo.mjs): Decimal giả có
  // toStringTag trong values làm decimal.js lặp vô hạn SAU UPDATE. Mỗi ca, kể
  // cả đối chứng Decimal hợp lệ, một tiến trình con hạn --han-treo.
  const gia = (d) => kc(tag('Decimal', '{"toStringTag":"[object Decimal]","s":1,"e":7,"d":' + d + '}'));
  them('t01-doi-chung-decimal-hop-le', kc(tag('Decimal', '"1.50"')), { treo: true });
  them('t02-decimal-gia-d-1-0', gia('[1,0]'), { treo: true });
  them('t03-decimal-gia-d-null', gia('[null]'), { treo: true });
  them('t04-decimal-gia-d-false', gia('[false]'), { treo: true });

  // (s) ca sinh của spec §13.1 M7.
  // s1: mọi kiểu ở mọi tầng (t1 reason = v; t2 {"a":v}; t3 [v]; t4 {"a":[{"b":v}]}).
  const KIEU = [
    ['null', 'null'], ['true', 'true'], ['false', 'false'], ['so-0', '0'], ['so-am', '-1.5'], ['so-nho', '5e-324'],
    ['so-lon', '1e21'], ['chuoi', '"s"'], ['chuoi-rong', '""'], ['mang-rong', '[]'], ['mang', '[1,"a",null]'],
    ['object-rong', '{}'], ['object', '{"k":"v","1":2}'],
  ];
  const TANG = [['t1', (v) => v], ['t2', (v) => '{"a":' + v + '}'], ['t3', (v) => '[' + v + ']'], ['t4', (v) => '{"a":[{"b":' + v + '}]}']];
  for (const [tk, v] of KIEU) for (const [tt, f] of TANG) them(`s1-${tk}-${tt}`, lyDo(f(v)));

  // s2: __proto__ với mọi kiểu giá trị, ở reason, ở object con, lồng trong __proto__.
  const PROTO = [
    ['null', 'null'], ['true', 'true'], ['so', '0'], ['chuoi', '"s"'], ['mang-rong', '[]'], ['mang', '[1]'],
    ['object-rong', '{}'], ['object', '{"y":1}'], ['type-x', '{"$type":"x"}'], ['type-rong', '{"$type":""}'],
  ];
  for (const [tp, p] of PROTO) {
    them(`s2-proto-${tp}`, lyDo('{"__proto__":' + p + ',"a":1}'));
    them(`s2-proto-${tp}-con`, lyDo('{"b":{"__proto__":' + p + '}}'));
    them(`s2-proto-${tp}-long`, lyDo('{"__proto__":{"__proto__":' + p + '},"a":1}'));
  }

  // s3: $type truthy/falsy × __proto__ (vắng, object, null, nguyên thuỷ) × tầng.
  const TYPE = [
    ['x', '"x"'], ['so-1', '1'], ['true', 'true'], ['object', '{}'], ['mang', '[1]'],
    ['so-0', '0'], ['rong', '""'], ['false', 'false'], ['null', 'null'],
  ];
  const PROTO_T = [['khong', ''], ['object', ',"__proto__":{"y":1}'], ['null', ',"__proto__":null'], ['so', ',"__proto__":5']];
  for (const [tt, t] of TYPE) {
    for (const [tp, p] of PROTO_T) {
      const o = '{"$type":' + t + p + ',"v":2}';
      them(`s3-type-${tt}-proto-${tp}-t1`, lyDo(o));
      them(`s3-type-${tt}-proto-${tp}-t2`, lyDo('{"a":' + o + '}'));
    }
  }

  // s4: __prismaRawParameters__ × values mọi kiểu, gồm mọi $type tagged.
  for (const [tc, c] of [['true', 'true'], ['1', '1'], ['chuoi', '"true"'], ['false', 'false'], ['null', 'null']]) {
    them(`s4-co-${tc}`, lyDo('{"__prismaRawParameters__":' + c + ',"values":[1,{"a":2}]}'));
  }
  them('s4-values-vang', lyDo('{"__prismaRawParameters__":true}'));
  for (const [tv, v] of [
    ['null', 'null'], ['true', 'true'], ['so', '0'], ['chuoi', '"s"'], ['mang-rong', '[]'], ['mang', '[1,{"a":2}]'],
    ['object-rong', '{}'], ['object', '{"a":1,"b":[2]}'], ['proto', '{"__proto__":{"y":1},"a":1}'],
    ['constructor', '{"constructor":5,"a":{"$type":""}}'],
  ]) {
    them(`s4-values-${tv}`, kc(v));
  }
  for (const [tt, t, v] of [
    ['bigint-5', 'BigInt', '"5"'], ['bigint-am-lon', 'BigInt', '"-12345678901234567890"'], ['bigint-hex-cach', 'BigInt', '" 0x1f "'],
    ['bigint-rong', 'BigInt', '""'], ['bigint-hong', 'BigInt', '"x"'], ['bigint-thap-phan', 'BigInt', '"1.5"'],
    ['bytes', 'Bytes', '"AAE="'], ['bytes-thieu-dem', 'Bytes', '"AAE"'], ['bytes-ky-tu-la', 'Bytes', '"!!AA"'], ['bytes-rong', 'Bytes', '""'],
    ['json-object', 'Json', '"{' + BS + '"b' + BS + '":2}"'], ['json-mang', 'Json', '"[1,' + BS + '"x' + BS + '"]"'],
    ['json-chuoi', 'Json', '"' + BS + '"s' + BS + '""'], ['json-null', 'Json', '"null"'], ['json-hong', 'Json', '"x"'], ['json-rong', 'Json', '""'],
    ['datetime-iso', 'DateTime', '"2020-01-01T00:00:00.000Z"'], ['datetime-dia-phuong', 'DateTime', '"2020-01-01T00:00:00"'],
    ['datetime-nam', 'DateTime', '"2020"'], ['datetime-hong', 'DateTime', '"khong"'], ['datetime-rong', 'DateTime', '""'],
    ['decimal', 'Decimal', '"1.50"'], ['decimal-am-0', 'Decimal', '"-0"'], ['decimal-mu', 'Decimal', '"1e+3"'],
    ['decimal-0-1', 'Decimal', '"0.1"'], ['decimal-hong', 'Decimal', '"x"'],
    ['raw-chuoi', 'Raw', '"x"'], ['raw-object', 'Raw', '{"a":1}'], ['enum', 'Enum', '"E"'], ['enum-so', 'Enum', '5'],
    ['fieldref', 'FieldRef', '"x"'], ['param', 'Param', '"x"'], ['type-rong', '', '"x"'],
  ]) {
    them(`s4-${tt}`, kc(tag(t, v)));
  }
  // value không phải chuỗi của BigInt, Bytes, Json (ID-036 ở Go).
  for (const [tt, t, v] of [
    ['bigint-so', 'BigInt', '5'], ['bigint-true', 'BigInt', 'true'], ['bigint-mang-rong', 'BigInt', '[]'], ['bigint-mang', 'BigInt', '[7]'],
    ['bigint-null', 'BigInt', 'null'], ['bigint-object', 'BigInt', '{"a":1}'],
    ['bytes-mang', 'Bytes', '[1,2]'], ['bytes-so', 'Bytes', '5'], ['bytes-true', 'Bytes', 'true'], ['bytes-null', 'Bytes', 'null'],
    ['bytes-object', 'Bytes', '{"a":1}'], ['bytes-gia-mang', 'Bytes', '{"length":2,"0":1,"1":2}'],
    ['json-so', 'Json', '5'], ['json-true', 'Json', 'true'], ['json-null-that', 'Json', 'null'], ['json-mang-so', 'Json', '[1]'],
    ['json-object-that', 'Json', '{"a":1}'],
  ]) {
    them(`s4-khong-chuoi-${tt}`, kc(tag(t, v)));
  }
  them('s4-tagged-trong-mang', kc('[' + tag('BigInt', '"5"') + ',' + tag('Bytes', '"AAE="') + ']'));
  them('s4-tagged-trong-object-con', kc('{"a":' + tag('DateTime', '"2020"') + '}'));
  // ID-036 dương qua nhánh Array.map của Z (yp gọi từ e.map(Z) trong values):
  // DateTime, và BigInt có value không phải chuỗi, nằm trong mảng.
  them('s4-tagged-trong-mang-datetime', kc('[' + tag('DateTime', '"2020"') + ']'));
  them('s4-khong-chuoi-trong-mang-bigint-so', kc('[' + tag('BigInt', '5') + ']'));

  // s5: toStringTag, constructor (số, null, object có hay không có name).
  them('s5-tostringtag-decimal-va-key', lyDo('{"toStringTag":"[object Decimal]","a":1}'));
  them('s5-tostringtag-date', lyDo('{"toStringTag":"[object Date]"}'));
  them('s5-tostringtag-decimal-con', lyDo('{"a":{"toStringTag":"[object Decimal]"}}'));
  for (const [tc, c] of [
    ['so', '5'], ['null', 'null'], ['chuoi', '"s"'], ['true', 'true'], ['mang', '[]'], ['object-rong', '{}'],
    ['name-object', '{"name":"Object"}'], ['name-x', '{"name":"X"}'], ['name-so', '{"name":5}'],
  ]) {
    them(`s5-constructor-${tc}-t1`, lyDo('{"constructor":' + c + ',"a":{"$type":""}}'));
    them(`s5-constructor-${tc}-t2`, lyDo('{"b":{"constructor":' + c + ',"a":1}}'));
  }

  // s6: toString ở object con.
  them('s6-tostring-object-con', lyDo('{"a":{"toString":1}}'));
  them('s6-tostring-mang-long-2', lyDo('[[{"toString":1}]]'));
  them('s6-tostring-object', lyDo('{"toString":{}}'));
  them('s6-valueof-object', lyDo('{"valueOf":{}}'));
  them('s6-valueof-trong-mang', lyDo('[{"valueOf":1}]'));

  // s7: chuỗi 90 kB (ký tự 3 byte UTF-8; hai chuỗi trong mảng).
  them('s7-chuoi-90kb-ba-byte', lyDo('"' + 'ế'.repeat(30000) + '"'));
  them('s7-mang-hai-chuoi-45kb', lyDo('["' + 'x'.repeat(45000) + '","' + 'y'.repeat(45000) + '"]'));

  // s8: bọc Raw và values thô dưới object giữ nguyên; ba ca "không phải
  // ID-036" (tag Z không đi tới: dưới object giữ nguyên, trong value của
  // Enum/Raw, trong cây Raw).
  them('s8-giu-raw-proto-null', lyDo('{"constructor":5,"a":{"$type":"x","b":{"__proto__":null}}}'));
  them('s8-khong-id036-giu-kc-datetime', lyDo('{"constructor":5,"a":{"__prismaRawParameters__":true,"values":' + tag('DateTime', '"2020"') + '}}'));
  them('s8-khong-id036-enum-chua-datetime', kc(tag('Enum', tag('DateTime', '"2020"'))));
  them('s8-khong-id036-raw-chua-decimal', kc(tag('Raw', tag('Decimal', '"1"'))));
  them('s8-khong-id036-cay-raw-kc-datetime', lyDo('{"$type":"x","a":{"__prismaRawParameters__":true,"values":' + tag('DateTime', '"2020"') + '}}'));

  const daCo = new Set();
  for (const [i, c] of ds.entries()) {
    if (!/^[a-z0-9-]+$/.test(c.id) || daCo.has(c.id)) throw new Error(`id ca lạ hay trùng: ${c.id}`);
    daCo.add(c.id);
    c.so = i + 1;
  }
  if (ds.length > 8999) throw new Error('quá nhiều ca');
  return ds;
}

const CA = dungCa();
const CA_THEO_ID = new Map(CA.map((c) => [c.id, c]));

// Chín hình độ sâu (hợp đồng 2c §2 Task 2(c), chốt ở hợp đồng): d = độ sâu
// theo định nghĩa M7 (số mảng hay object), reason ở tầng 1; thân =
// {"reason":R}. Phần trong cùng là mảng rỗng, trừ object (lá 1) và xen với d
// chẵn (lá 1).
const HINH_GOC = ['mang', 'object', 'xen', 'type', 'raw', 'proto', 'giu', 'enum', 'json'];
// Đợt sửa cuối 2c (T6-I1): biến thể "-la" của mỗi hình — cùng d container, phần
// trong cùng chứa một lá nguyên thuỷ (số 0) ở tầng d + 1 (K = JSON.stringify
// với replacer của Prisma gọi replacer cho cả lá: tốn thêm một tầng stack).
const HINH_LA = HINH_GOC.map((h) => h + '-la');
const HINH_DO_SAU = [...HINH_GOC, ...HINH_LA];
// Bốn ca cây Prisma không duyệt (40 000 tầng), thân đúng corpus (addendum
// k2c-anonymize-offline.mjs dòng 867–871).
const KHONG_DUYET = ['x05-kc-key-thua-sau', 'x06-tagged-key-thua-sau', 'x07-key-trung-ghi-de-sau', 'x09-kc-proto-kc-mang-sau'];
function lyDoHinh(hinh, d) {
  const la = HINH_LA.includes(hinh);
  // n mảng lồng nhau; bản "-la" có số 0 ở trong cùng.
  const m = (n) => (la ? '['.repeat(n) + '0' + ']'.repeat(n) : sau(n));
  switch (la ? hinh.slice(0, -3) : hinh) {
    case 'mang':
      return m(d);
    case 'object':
      return '{"a":'.repeat(d) + (la ? '0' : '1') + '}'.repeat(d);
    case 'xen': {
      const k = Math.floor(d / 2);
      return '[{"a":'.repeat(k) + (d % 2 === 1 ? m(1) : la ? '0' : '1') + '}]'.repeat(k);
    }
    case 'type':
      return '{"$type":"x","a":' + m(d - 1) + '}';
    case 'raw':
      return '{"__prismaRawParameters__":true,"values":' + m(d) + '}';
    case 'proto':
      return '{"__proto__":' + m(d - 1) + '}';
    case 'giu':
      return '{"constructor":5,"a":' + m(d - 1) + '}';
    case 'enum':
      return '{"__prismaRawParameters__":true,"values":{"$type":"Enum","value":' + m(d) + '}}';
    case 'json':
      return '{"__prismaRawParameters__":true,"values":{"$type":"Json","value":"' + m(d) + '"}}';
  }
  throw new Error(`hình lạ: ${hinh}`);
}

// ---------------------------------------------------------------------------
// Đối số (exit 2 khi sai — trước mọi I/O).

const ts = process.argv.slice(2);
const giaTriSau = (co) => {
  const i = ts.indexOf(co);
  return i >= 0 ? (ts[i + 1] ?? '') : undefined;
};
const DUNG =
  'dùng: p-anonymize-ly-do.mjs [--ca <id,…>] [--han-treo <giây 1–600, mặc định 20>]' +
  ` | --do-sau [--hinh ${HINH_DO_SAU.join(',')}]` +
  ` | --do-sau-mot <${HINH_DO_SAU.join('|')}|${KHONG_DUYET.join('|')}> <độ sâu 2…50000; ca x: 40000> <lần 1…1000>`;
const cheDoCon = ts[0] === '--con';
const cheDoDoSau = ts[0] === '--do-sau';
const cheDoDoSauMot = ts[0] === '--do-sau-mot';
let chonCa = CA;
let hanTreo = 20;
let hinhDoSau = HINH_DO_SAU;
let diemMot = null;
const laSoNguyen = (x, tu, den) => /^[0-9]{1,6}$/.test(x ?? '') && Number(x) >= tu && Number(x) <= den;
if (cheDoDoSau) {
  if (!(ts.length === 1 || (ts.length === 3 && ts[1] === '--hinh'))) dung(DUNG);
  if (ts.length === 3) {
    hinhDoSau = ts[2].split(',');
    if (hinhDoSau.some((h) => !HINH_DO_SAU.includes(h)) || new Set(hinhDoSau).size !== hinhDoSau.length) dung(DUNG);
  }
} else if (cheDoDoSauMot) {
  const [h, d, l] = ts.slice(1);
  const dungDoSau = HINH_DO_SAU.includes(h) ? laSoNguyen(d, 2, 50000) : KHONG_DUYET.includes(h) && d === '40000';
  if (ts.length !== 4 || !dungDoSau || !laSoNguyen(l, 1, 1000)) dung(DUNG);
  diemMot = { hinh: h, doSau: Number(d), lan: Number(l) };
  // Một điểm cũng chỉ dùng Redis giả: không thừa kế REDIS_* của dev (cha --do-sau xoá trong envCon).
  const redis = Object.keys(process.env).filter((k) => k.startsWith('REDIS_'));
  if (redis.length) dung(`--do-sau-mot: môi trường có ${redis.sort().join(', ')} — bỏ REDIS_* (chỉ dùng Redis giả)`);
} else if (cheDoCon) {
  const ids = (ts[1] ?? '').split(',');
  if (ts.length !== 2 || ids.some((id) => !CA_THEO_ID.has(id))) dung(DUNG);
  chonCa = ids.map((id) => CA_THEO_ID.get(id));
  // Con chỉ dùng Redis giả: không bao giờ thừa kế REDIS_* của dev (cha xoá trong envCon).
  const redis = Object.keys(process.env).filter((k) => k.startsWith('REDIS_'));
  if (redis.length) dung(`--con: môi trường có ${redis.sort().join(', ')} — cha phải xoá REDIS_* (con chỉ dùng Redis giả)`);
} else {
  const biet = new Set(['--ca', '--han-treo']);
  for (let i = 0; i < ts.length; i += 2) if (!biet.has(ts[i]) || ts[i + 1] === undefined) dung(DUNG);
  const caTho = giaTriSau('--ca');
  if (caTho !== undefined) {
    const ids = caTho.split(',');
    const la = ids.filter((id) => !CA_THEO_ID.has(id));
    if (la.length) dung(`ca lạ: ${la.join(', ')} — ${DUNG}`);
    chonCa = CA.filter((c) => ids.includes(c.id));
  }
  const ht = giaTriSau('--han-treo');
  if (ht !== undefined) {
    if (!/^[0-9]{1,3}$/.test(ht) || Number(ht) < 1 || Number(ht) > 600) dung(DUNG);
    hanTreo = Number(ht);
  }
}

// ---------------------------------------------------------------------------
// Hằng chung, database.

const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const SCRIPT = fileURLToPath(import.meta.url);
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const DAU = { _dau: { node: NODE_CAN, script: 'scripts/probe/p-anonymize-ly-do.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } };
// Đồng hồ ảo của mọi request (ms lẻ để thấy ba chữ số của toISOString).
const DONG_HO = Date.UTC(2026, 9, 12, 3, 4, 5, 678);
const XFF = '10.122.2.1';
const XFF_DO_SAU = '10.122.2.2';
// Nạn nhân của --do-sau-mot (ngoài dải số của danh sách ca).
const SO_DO_SAU = 9999;
const ID_ADMIN = '5b2c0000-0000-7000-8000-000000000a01';
const EMAIL_ADMIN = 'sp2-admin@flashsale.test';
const HAN_CA_MS = 10000;
// Ghi đồng bộ một dòng JSON ra stdout — dòng giao thức của tiến trình con và
// dòng oracle của cha. stdout là pipe không chặn: EAGAIN ⇒ chờ 5 ms rồi ghi
// tiếp (process.stdout.write có thể còn đệm khi process.exit, mất đuôi dòng dài
// như thân 50 000 tầng); dùng được cả ngay trước khi event loop bị chặn ở ca
// treo.
const choNgan = new Int32Array(new SharedArrayBuffer(4));
function ghiDong(o) {
  const b = Buffer.from(JSON.stringify(o) + '\n', 'utf8');
  for (let i = 0; i < b.length; ) {
    try {
      i += fs.writeSync(1, b, i);
    } catch (e) {
      if (e.code !== 'EAGAIN') throw e;
      Atomics.wait(choNgan, 0, 0, 5);
    }
  }
}

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const pg = createRequire(req.resolve('@prisma/adapter-pg'))('pg');

const soNan = (so) => String(so).padStart(4, '0');
const idNan = (so) => `5b2c0000-0000-7000-8000-0000000c${soNan(so)}`;

async function voiClient(url, f) {
  const c = new pg.Client({ connectionString: url });
  c.__laQuanTri = true;
  await c.connect();
  try {
    return await f(c);
  } finally {
    await c.end();
  }
}

async function kiemDBThu(client, viec) {
  const ten = (await client.query('SELECT current_database() AS ten')).rows[0].ten;
  if (!MAU_TEN_DB.test(ten)) throw new Error(`${viec}: database "${ten}" không phải database test`);
}

// Database thử như testdb.TaoDatabaseCoSchema + NapSeed(rbac.sql, auth-seed.sql).
async function taoDBThu() {
  const goc = process.env.DIRECT_URL;
  if (!goc) throw new Error('thiếu DIRECT_URL (nạp .env) hoặc PROBE_DATABASE_URL');
  const ten = 'schema_selftest_' + crypto.randomBytes(6).toString('hex');
  if (!MAU_TEN_DB.test(ten)) throw new Error('tên database thử');
  await voiClient(goc, (c) => c.query(`CREATE DATABASE ${ten} TEMPLATE template0`));
  console.error(`${TEN}: database thử ${ten}`);
  const u = new URL(goc);
  u.pathname = '/' + ten;
  const url = u.toString();
  const xoa = async () => {
    await voiClient(goc, async (c) => {
      await c.query(`DROP DATABASE IF EXISTS ${ten} WITH (FORCE)`);
      const n = (await c.query('SELECT count(*)::int AS n FROM pg_database WHERE datname = $1', [ten])).rows[0].n;
      console.error(`${TEN}: đã DROP ${ten}, còn ${n}`);
    });
  };
  try {
    await voiClient(url, async (c) => {
      await kiemDBThu(c, 'nạp schema');
      await c.query('SET check_function_bodies = off');
      await c.query(fs.readFileSync(path.join(REPO_GO, 'db', 'schema.sql'), 'utf8'));
      for (const f of ['rbac.sql', 'auth-seed.sql']) await c.query(fs.readFileSync(path.join(REPO_GO, 'test', 'testdb', 'seed', f), 'utf8'));
    });
  } catch (e) {
    await xoa();
    throw e;
  }
  return { url, xoa };
}

// Đặt (hay đặt lại) nạn nhân của các ca: dòng USER chưa anonymize, xoá audit của nó.
async function datNanNhan(pool, ds) {
  await kiemDBThu(pool, 'datNanNhan');
  for (const so of ds) {
    const id = idNan(so);
    await pool.query("DELETE FROM platform.audit_logs WHERE action = 'user.anonymized' AND entity_id = $1", [id]);
    await pool.query(
      `INSERT INTO iam.users (id, email, password, name, phone, avatar, role, status, deleted, created_at, updated_at)
       VALUES ($1::uuid, $2, 'khong-phai-bcrypt', $3, $4, $5, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000')
       ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, password = EXCLUDED.password, name = EXCLUDED.name,
         phone = EXCLUDED.phone, avatar = EXCLUDED.avatar, role = EXCLUDED.role, status = 1, deleted = 0,
         created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at`,
      [id, `sp2-probe-anon-${soNan(so)}@flashsale.test`, `sp2 probe nạn nhân ${soNan(so)}`, `0911${soNan(so)}`, `https://anh.test/probe-${soNan(so)}.png`],
    );
  }
}

// Trạng thái DB của nạn nhân sau request: scrub (deleted = 1), số dòng audit.
async function trangThaiNan(pool, so) {
  const id = idNan(so);
  const u = (await pool.query('SELECT deleted FROM iam.users WHERE id = $1::uuid', [id])).rows[0];
  const a = (await pool.query("SELECT count(*)::int AS n FROM platform.audit_logs WHERE action = 'user.anonymized' AND entity_id = $1", [id])).rows[0].n;
  return { scrub: u?.deleted === 1, audit: a };
}

// ---------------------------------------------------------------------------
// CHA: điều phối tiến trình con, không nạp app.

// Môi trường của tiến trình con: như cha, trừ mọi REDIS_* (con chỉ dùng Redis giả,
// không bao giờ cần địa chỉ hay mật khẩu Redis dev).
function envCon(url) {
  const env = { ...process.env, PROBE_DATABASE_URL: url, TZ: 'UTC' };
  for (const k of Object.keys(env)) if (k.startsWith('REDIS_')) delete env[k];
  return env;
}

// Chờ mọi kết nối khác của database thử đóng (tiến trình con bị giết để lại
// kết nối tới khi máy chủ thấy socket đóng), tối đa 15 s.
async function choKetNoiDong(pool) {
  for (let i = 0; i < 150; i++) {
    const n = (await pool.query('SELECT count(*)::int AS n FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()')).rows[0].n;
    // pool của cha có tối đa 2 kết nối.
    if (n <= 1) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error('kết nối của tiến trình con bị giết chưa đóng sau 15 s');
}

async function dongTreo(pool, c, id036) {
  const tt = await trangThaiNan(pool, c.so);
  return { id: c.id, thanB64: c.than.toString('base64'), dongHo: DONG_HO, status: null, loi: 'treo', scrub: tt.scrub, audit: tt.audit, id036 };
}

// Một lô ca thường (hay một ca lạnh) trong MỘT tiến trình con; ca quá HAN_CA_MS
// ⇒ SIGKILL lô, ca đó "treo", phần còn lại chạy bằng tiến trình mới.
async function chayLo(ds, url, pool, kq) {
  let conLai = ds;
  while (conLai.length) {
    const ra = await new Promise((resolve, reject) => {
      const con = spawn(process.execPath, [SCRIPT, '--con', conLai.map((c) => c.id).join(',')], {
        env: envCon(url),
        stdio: ['ignore', 'pipe', 'pipe'],
      });
      const xong = new Map();
      const quanSat = new Set();
      let dangChay = null;
      let henGio = null;
      let biGiet = false;
      let hong = null;
      let loi = '';
      let du = '';
      const henKhoiDong = setTimeout(() => {
        biGiet = true;
        con.kill('SIGKILL');
      }, 120000);
      // StringDecoder: mảnh pipe (64 KiB) có thể cắt giữa một ký tự UTF-8 nhiều byte.
      con.stdout.setEncoding('utf8');
      con.stderr.setEncoding('utf8');
      con.stderr.on('data', (b) => (loi = (loi + b).slice(-6000)));
      con.stdout.on('data', (b) => {
        if (hong) return;
        du += b;
        let i;
        while ((i = du.indexOf('\n')) >= 0) {
          const dong = du.slice(0, i);
          du = du.slice(i + 1);
          if (!dong) continue;
          let o;
          try {
            o = JSON.parse(dong);
          } catch (e) {
            // Không ném trong handler (uncaught ⇒ bỏ qua finally ⇒ sót database
            // thử): giết con, để 'close' reject.
            hong = `dòng giao thức hỏng (${dong.length} ký tự): ${e.message.slice(0, 200)}`;
            clearTimeout(henGio);
            clearTimeout(henKhoiDong);
            con.kill('SIGKILL');
            return;
          }
          if (o.batDau) {
            clearTimeout(henKhoiDong);
            dangChay = o.batDau;
            clearTimeout(henGio);
            henGio = setTimeout(() => {
              biGiet = true;
              con.kill('SIGKILL');
            }, HAN_CA_MS);
          } else if (o.quanSat) {
            quanSat.add(o.quanSat.id);
          } else if (o.ketQua) {
            clearTimeout(henGio);
            xong.set(o.ketQua.id, o.ketQua);
            dangChay = null;
          }
        }
      });
      con.on('close', (ma, tinHieu) => {
        clearTimeout(henGio);
        clearTimeout(henKhoiDong);
        if (hong) return reject(new Error(`tiến trình con: ${hong}`));
        if (biGiet && dangChay) return resolve({ xong, treo: dangChay, quanSat });
        if (ma === 0 && xong.size === conLai.length) return resolve({ xong, treo: null, quanSat });
        reject(new Error(`tiến trình con exit ${ma} ${tinHieu ?? ''} (xong ${xong.size}/${conLai.length}):\n${loi}`));
      });
    });
    for (const [id, d] of ra.xong) kq.set(id, d);
    if (ra.treo) {
      const c = CA_THEO_ID.get(ra.treo);
      console.error(`${TEN}: ca ${c.id} quá ${HAN_CA_MS / 1000} s — giết lô, ghi treo`);
      kq.set(c.id, await dongTreo(pool, c, ra.quanSat.has(c.id)));
      await choKetNoiDong(pool);
    }
    conLai = conLai.filter((c) => !kq.has(c.id));
  }
}

// Ca có thể treo (NB-058) và đối chứng: một tiến trình con, spawnSync hạn cứng.
async function chayTreo(c, url, pool, kq) {
  const r = spawnSync(process.execPath, [SCRIPT, '--con', c.id], {
    env: envCon(url),
    encoding: 'utf8',
    timeout: hanTreo * 1000,
    killSignal: 'SIGKILL',
    maxBuffer: 1 << 26,
  });
  const dong = (r.stdout ?? '').split('\n').filter(Boolean).map((d) => JSON.parse(d));
  const ketQua = dong.find((o) => o.ketQua)?.ketQua;
  if (ketQua) {
    kq.set(c.id, ketQua);
    return;
  }
  if (r.signal !== 'SIGKILL') {
    throw new Error(`ca ${c.id}: tiến trình con exit ${r.status} ${r.signal ?? ''} ${r.error?.message ?? ''}:\n${(r.stderr ?? '').slice(-6000)}`);
  }
  console.error(`${TEN}: ca ${c.id} không trả sau ${hanTreo} s — SIGKILL, ghi treo`);
  kq.set(c.id, await dongTreo(pool, c, dong.some((o) => o.quanSat?.id === c.id)));
  await choKetNoiDong(pool);
}

async function chinhCha() {
  let db = null;
  let url = process.env.PROBE_DATABASE_URL;
  if (!url) {
    db = await taoDBThu();
    url = db.url;
  }
  const pool = new pg.Pool({ connectionString: url, max: 2 });
  pool.on('connect', (cl) => (cl.__laQuanTri = true));
  try {
    await datNanNhan(pool, chonCa.map((c) => c.so));
    const kq = new Map();
    let lo = [];
    const xongLo = async () => {
      if (lo.length) await chayLo(lo, url, pool, kq);
      lo = [];
    };
    for (const c of chonCa) {
      if (c.treo) {
        await xongLo();
        await chayTreo(c, url, pool, kq);
      } else if (c.lanh) {
        await xongLo();
        await chayLo([c], url, pool, kq);
      } else {
        lo.push(c);
      }
    }
    await xongLo();
    ghiDong(DAU);
    for (const c of chonCa) ghiDong(kq.get(c.id));
    console.error(`${TEN}: ${chonCa.length} ca`);
  } finally {
    await pool.end().catch(() => {});
    await db?.xoa();
  }
}

// ---------------------------------------------------------------------------
// CON: móc quan sát, app offline, chạy ca.

let msAo = DONG_HO;
let quanSat = null; // {id, id036} của ca đang chạy
let theoDoi = null; // {insert, newValue, loiPG, loiDV} của ca đang chạy

// Lời gọi đang xét là decode tagged scalar trong lượt tuần tự THAM SỐ Json
// (khung #p/#u của runtime/client.js — new_value), không phải decode kết quả
// truy vấn (vn.mapQueryEngineResult/unpack). Prisma đổi tên minified theo bản:
// 7.8 dùng yp/Z/gp; 7.10 dùng vp/Ae/Tp. Kiểm rẻ 6 khung trước, rồi đọc toàn
// stack để bỏ các lớp decode và tìm khung tham số ngoài cùng.
const MAU_CLIENT = String.raw`[^\n]*[\\/]@prisma[\\/]client[\\/]runtime[\\/]client\.js:\d+:\d+\)`;
const MAU_TAGGED = new RegExp(String.raw`\n\s+at (?:yp|vp) \(` + MAU_CLIENT);
const MAU_GOI_Z = new RegExp(String.raw`^\s+at #[pu] \(` + MAU_CLIENT);
function trongTaggedThamSo() {
  const han = Error.stackTraceLimit;
  Error.stackTraceLimit = 6;
  let s = new Error().stack;
  if (!MAU_TAGGED.test(s)) {
    Error.stackTraceLimit = han;
    return false;
  }
  Error.stackTraceLimit = Infinity;
  s = new Error().stack;
  Error.stackTraceLimit = han;
  const dong = s.split('\n');
  let i = dong.findIndex((d) => /^\s+at (?:yp|vp) \(/.test(d)) + 1;
  while (i < dong.length && /^\s+at (?:Z|gp|Ae|Tp|Array\.map) \(/.test(dong[i])) i++;
  return i < dong.length && MAU_GOI_Z.test(dong[i]);
}
function ghiId036() {
  if (!quanSat || quanSat.id036) return;
  quanSat.id036 = true;
  ghiDong({ quanSat: { id: quanSat.id, id036: true } });
}

function caiMoc() {
  // Đồng hồ ảo + DateTime của yp.
  const DateThat = Date;
  globalThis.Date = new Proxy(DateThat, {
    construct(dich, ts2, moi) {
      if (ts2.length > 0 && quanSat && trongTaggedThamSo()) ghiId036();
      return Reflect.construct(dich, ts2.length === 0 ? [msAo] : ts2, moi);
    },
    apply() {
      return new DateThat(msAo).toString();
    },
    get(dich, k, nhan) {
      return k === 'now' ? () => msAo : Reflect.get(dich, k, nhan);
    },
  });
  // BigInt, Bytes, Json của yp với value không phải chuỗi.
  const BigIntThat = BigInt;
  globalThis.BigInt = new Proxy(BigIntThat, {
    apply(dich, self, ts2) {
      if (quanSat && typeof ts2[0] !== 'string' && trongTaggedThamSo()) ghiId036();
      return Reflect.apply(dich, self, ts2);
    },
  });
  const fromThat = Buffer.from;
  Buffer.from = function (...ts2) {
    if (quanSat && ts2[1] === 'base64' && typeof ts2[0] !== 'string' && trongTaggedThamSo()) ghiId036();
    return fromThat.apply(this, ts2);
  };
  const parseThat = JSON.parse;
  JSON.parse = function (...ts2) {
    if (quanSat && typeof ts2[0] !== 'string' && trongTaggedThamSo()) ghiId036();
    return parseThat.apply(this, ts2);
  };
  // Decimal của @prisma/client-runtime-utils: thay exports (getter không sửa
  // được) bằng bản chép có Decimal bọc, TRƯỚC khi runtime/client.js nạp.
  const reqClient = createRequire(req.resolve('@prisma/client/runtime/client.js'));
  const duongUtils = reqClient.resolve('@prisma/client-runtime-utils');
  const utilsThat = reqClient(duongUtils);
  const boc = {};
  for (const k of Object.getOwnPropertyNames(utilsThat)) {
    const v = utilsThat[k];
    const giaTri =
      k === 'Decimal'
        ? new Proxy(v, {
            construct(dich, ts2, moi) {
              if (quanSat && trongTaggedThamSo()) ghiId036();
              return Reflect.construct(dich, ts2, moi);
            },
          })
        : v;
    Object.defineProperty(boc, k, { value: giaTri, enumerable: Object.getOwnPropertyDescriptor(utilsThat, k).enumerable });
  }
  reqClient.cache[duongUtils].exports = boc;
  // Câu INSERT audit của Prisma: tham số new_value và mã lỗi PG.
  const queryThat = pg.Client.prototype.query;
  pg.Client.prototype.query = function (cfg, ...a) {
    const sql = typeof cfg === 'string' ? cfg : cfg?.text;
    if (!theoDoi || this.__laQuanTri || typeof sql !== 'string' || !/^\s*INSERT\s+INTO\s+"platform"\."audit_logs"/.test(sql)) {
      return queryThat.call(this, cfg, ...a);
    }
    const vals = typeof cfg === 'object' && cfg ? cfg.values : a[0];
    const m = /\(([^)]*)\)\s*VALUES\s*\(([^)]*)\)/.exec(sql);
    const cot = m[1].split(',').map((x) => x.trim().replace(/"/g, ''));
    const choGiu = m[2].split(',')[cot.indexOf('new_value')];
    const so = /\$(\d+)/.exec(choGiu ?? '');
    if (!so || typeof vals?.[Number(so[1]) - 1] !== 'string') throw new Error(`INSERT audit lạ: ${sql.slice(0, 200)}`);
    theoDoi.insert = true;
    theoDoi.newValue = vals[Number(so[1]) - 1];
    const ghiLoi = (e) => {
      if (e && theoDoi) theoDoi.loiPG = e.code ?? 'khac';
    };
    // Prisma gọi Pool.query; pg-pool gọi Client.query với callback.
    const iCb = a.findIndex((x) => typeof x === 'function');
    if (iCb >= 0) {
      const cb = a[iCb];
      a[iCb] = function (e, ...r) {
        ghiLoi(e);
        return cb.call(this, e, ...r);
      };
    }
    const p = queryThat.call(this, cfg, ...a);
    if (p && typeof p.then === 'function') p.then(() => {}, ghiLoi);
    return p;
  };
}

// Redis GIẢ trong bộ nhớ: đủ lệnh của login, năm guard, PoliciesGuard,
// anonymize. Không kết nối mạng nào.
class RedisGia {
  constructor() {
    this.m = new Map();
    this.status = 'ready';
  }
  _lay(k, kieu) {
    const e = this.m.get(k);
    if (!e) return undefined;
    if (e.kieu !== kieu) throw new Error('WRONGTYPE');
    return e;
  }
  _zset(k) {
    let e = this._lay(k, 'zset');
    if (!e) this.m.set(k, (e = { kieu: 'zset', gt: [] }));
    return e;
  }
  async get(k) {
    return this._lay(k, 'string')?.gt ?? null;
  }
  async set(k, v) {
    this.m.set(k, { kieu: 'string', gt: String(v) });
    return 'OK';
  }
  async setex(k, s, v) {
    return this.set(k, v);
  }
  async getdel(k) {
    const v = await this.get(k);
    this.m.delete(k);
    return v;
  }
  async del(...ks) {
    let n = 0;
    for (const k of ks.flat()) if (this.m.delete(k)) n++;
    return n;
  }
  async incr(k) {
    const n = Number((await this.get(k)) ?? 0) + 1;
    this.m.set(k, { kieu: 'string', gt: String(n) });
    return n;
  }
  async expire() {
    return 1;
  }
  async sismember(k, x) {
    return this._lay(k, 'set')?.gt.includes(String(x)) ? 1 : 0;
  }
  async smembers(k) {
    return [...(this._lay(k, 'set')?.gt ?? [])];
  }
  async sadd(k, ...xs) {
    let e = this._lay(k, 'set');
    if (!e) this.m.set(k, (e = { kieu: 'set', gt: [] }));
    let n = 0;
    for (const x of xs.flat().map(String)) if (!e.gt.includes(x)) (e.gt.push(x), n++);
    return n;
  }
  async zadd(k, s, x) {
    const e = this._zset(k);
    const i = e.gt.findIndex((p) => p[0] === String(x));
    if (i >= 0) e.gt[i][1] = Number(s);
    else e.gt.push([String(x), Number(s)]);
    return i >= 0 ? 0 : 1;
  }
  async zrem(k, x) {
    const e = this._lay(k, 'zset');
    if (!e) return 0;
    const truoc = e.gt.length;
    e.gt = e.gt.filter((p) => p[0] !== String(x));
    return truoc - e.gt.length;
  }
  async zrange(k, a, b) {
    const e = this._lay(k, 'zset');
    if (!e) return [];
    const ds = [...e.gt].sort((x, y) => x[1] - y[1] || (x[0] < y[0] ? -1 : 1)).map((x) => x[0]);
    const cuoi = Number(b) < 0 ? ds.length + Number(b) : Number(b);
    return ds.slice(Number(a), cuoi + 1);
  }
  async zremrangebyscore(k, a, b) {
    const e = this._lay(k, 'zset');
    if (!e) return 0;
    const truoc = e.gt.length;
    e.gt = e.gt.filter((p) => !(p[1] >= Number(a) && p[1] <= Number(b)));
    return truoc - e.gt.length;
  }
  async zcard(k) {
    return this._lay(k, 'zset')?.gt.length ?? 0;
  }
  async script() {
    return 'sha-gia';
  }
  // TokenBucket (Lua) của route login: luôn cho qua (bucket không phải đối
  // tượng đo của corpus).
  async evalsha(sha, n, k, cap, rate, cost) {
    return [1, Number(cap) - Number(cost), 0];
  }
  async eval(script, n, k, cap, rate, cost) {
    return [1, Number(cap) - Number(cost), 0];
  }
  pipeline() {
    const r = this;
    const hang = [];
    const p = {};
    for (const f of ['zremrangebyscore', 'zcard', 'zadd', 'expire']) p[f] = (...a) => (hang.push([f, a]), p);
    p.exec = async () => {
      const ra = [];
      for (const [f, a] of hang) ra.push([null, await r[f](...a)]);
      return ra;
    };
    return p;
  }
}

let congApp = 0;
// Gửi một request tới app offline vừa mở — chỉ 127.0.0.1:<congApp>.
function goiApp(cong, method, duong, headers, than) {
  if (!congApp || cong !== congApp) throw new Error(`goiApp: cổng ${cong} không phải cổng app offline ${congApp}`);
  return new Promise((resolve, reject) => {
    const r = http.request({ host: '127.0.0.1', port: cong, method, path: duong, headers, agent: false }, (res) => {
      const manh = [];
      res.on('data', (c) => manh.push(c));
      res.on('end', () => resolve({ status: res.statusCode, headers: res.headers, raw: Buffer.concat(manh) }));
    });
    r.on('error', reject);
    if (than) r.write(than);
    r.end();
  });
}

async function dungAppCon(url, redisGia) {
  const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
  req('reflect-metadata');
  const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
  const { Module, ValidationPipe } = req('@nestjs/common');
  const { ConfigService } = req('@nestjs/config');
  const { JwtModule } = req('@nestjs/jwt');
  const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
  const cookieParser = req('cookie-parser');
  const { AuthController } = dist('modules/auth/auth.controller.js');
  const { AuthService } = dist('modules/auth/auth.service.js');
  const { RealtimeSessionRegistry } = dist('core/realtime/realtime-session.registry.js');
  const { UserAnonymizationService } = dist('modules/auth/services/user-anonymization.service.js');
  const { AuthzService } = dist('modules/authz/authz.service.js');
  const { PoliciesGuard } = dist('modules/authz/guards/policies.guard.js');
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
  const { apiHelmet } = dist('common/middleware/security-headers.js');
  const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
  const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
  const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
  const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

  // Lỗi của service (lớp, thông điệp) — phân loại nem / quaSau / logNem.
  const anonThat = UserAnonymizationService.prototype.anonymize;
  UserAnonymizationService.prototype.anonymize = async function (...a) {
    try {
      return await anonThat.apply(this, a);
    } catch (e) {
      if (theoDoi) theoDoi.loiDV = e;
      throw e;
    }
  };

  const prisma = new PrismaService({ getOrThrow: (k) => ({ DATABASE_URL: url, NODE_ENV: 'production' })[k] });
  const authz = new AuthzService(prisma, { getClient: () => redisGia });
  const khongLam = { inc() {}, observe() {}, set() {}, startTimer: () => () => {} };
  const winstonGia = Object.fromEntries(['error', 'warn', 'info', 'debug', 'verbose', 'log'].map((lv) => [lv, () => {}]));
  class ProbeLyDoModule {
    configure(consumer) {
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
      PoliciesGuard,
      {
        provide: AuthzService,
        useValue: { getPermissionsForRole: (r) => authz.getPermissionsForRole(r), enforcePermission: (r, p) => authz.enforcePermission(r, p) },
      },
      { provide: PrismaService, useValue: prisma },
      { provide: RedisService, useValue: { getClient: () => redisGia } },
      {
        provide: ConfigService,
        useValue: {
          get: (k) => ({ BCRYPT_ROUNDS: 10 })[k],
          getOrThrow: (k) => {
            if (k === 'JWT_REFRESH_SECRET') return KHOA_REFRESH;
            throw new Error(`probe: ConfigService giả không có ${k}`);
          },
        },
      },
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
      { provide: APP_FILTER, useClass: HttpExceptionFilter },
      { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
      { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
      { provide: APP_GUARD, useClass: JwtAuthGuard },
      { provide: APP_GUARD, useClass: RateLimitGuard },
      { provide: APP_GUARD, useClass: TokenBucketGuard },
      { provide: APP_GUARD, useClass: FeatureFlagGuard },
      { provide: APP_GUARD, useClass: CsrfGuard },
    ],
  })(ProbeLyDoModule);
  const app = await NestFactory.create(ProbeLyDoModule, { logger: false, abortOnError: false });
  app.enableCors({ origin: 'http://localhost:3000', credentials: true });
  app.setGlobalPrefix('api/v1');
  app.set('trust proxy', 1);
  app.use(apiHelmet);
  app.use(cookieParser());
  app.useGlobalPipes(new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true }));
  await app.listen(CONG_APP, '127.0.0.1');
  congApp = app.getHttpServer().address().port;
  return { app, prisma };
}

// Login admin qua app (mật khẩu lượt; bcrypt cost 4); trả Bearer và XSRF.
async function dangNhapAdmin(poolQT) {
  const bcrypt = req('bcrypt');
  const matKhau = 'P' + crypto.randomBytes(16).toString('hex') + '1';
  await kiemDBThu(poolQT, 'mật khẩu admin');
  const { rowCount } = await poolQT.query('UPDATE iam.users SET password = $1 WHERE email = $2', [bcrypt.hashSync(matKhau, 4), EMAIL_ADMIN]);
  if (rowCount !== 1) throw new Error(`database thử không có ${EMAIL_ADMIN} (nạp auth-seed.sql)`);
  const than = Buffer.from(JSON.stringify({ email: EMAIL_ADMIN, password: matKhau }));
  const res = await goiApp(congApp, 'POST', '/api/v1/auth/login', {
    'Content-Type': 'application/json',
    'Content-Length': String(than.length),
    'X-Forwarded-For': XFF,
    'X-Correlation-ID': 'ly-do-login-admin',
  }, than);
  if (res.status !== 201) throw new Error(`login admin: status ${res.status}`);
  const xsrf = [res.headers['set-cookie'] ?? []].flat().map((d) => /^XSRF-TOKEN=([^;]*)/.exec(d)?.[1]).find(Boolean);
  return { access: JSON.parse(res.raw.toString('utf8')).data.accessToken, xsrf };
}

// Gửi đúng một POST anonymize của ca tới nạn nhân của nó, phân loại kết quả.
async function chayCa(poolQT, phien, c, xff = XFF) {
  msAo = DONG_HO;
  quanSat = { id: c.id, id036: false };
  theoDoi = { insert: false, newValue: undefined, loiPG: null, loiDV: null };
  const res = await goiApp(congApp, 'POST', `/api/v1/auth/${idNan(c.so)}/anonymize`, {
    Authorization: `Bearer ${phien.access}`,
    Cookie: `XSRF-TOKEN=${phien.xsrf}`,
    'X-XSRF-TOKEN': phien.xsrf,
    'Content-Type': 'application/json',
    'Content-Length': String(c.than.length),
    'X-Forwarded-For': xff,
    'X-Correlation-ID': `ly-do-${c.id}`,
  }, c.than);
  const td = theoDoi;
  const id036 = quanSat.id036;
  quanSat = null;
  theoDoi = null;
  const tt = await trangThaiNan(poolQT, c.so);
  const dong = { id: c.id, thanB64: c.than.toString('base64'), dongHo: DONG_HO, status: res.status };
  if (td.insert) dong.newValue = td.newValue;
  if (res.status === 500) {
    const e = td.loiDV;
    if (td.insert && td.loiPG === '22P05') dong.loi = 'pg22P05';
    else if (td.insert && td.loiPG === '22P02') dong.loi = 'pg22P02';
    else if (td.insert && td.loiPG === null && tt.audit === 1 && e instanceof TypeError) dong.loi = 'logNem';
    else if (!td.insert && e && (e instanceof RangeError || /Maximum call stack size exceeded/.test(String(e.message)))) dong.loi = 'quaSau';
    else if (!td.insert && e && tt.scrub === true) dong.loi = 'nem';
    else throw new Error(`ca ${c.id}: 500 không phân loại được (insert ${td.insert}, PG ${td.loiPG}, audit ${tt.audit}, lỗi ${e?.constructor?.name})`);
  } else if (res.status !== 201 || !td.insert || td.loiPG !== null || tt.audit !== 1) {
    throw new Error(`ca ${c.id}: status ${res.status}, insert ${td.insert}, PG ${td.loiPG}, audit ${tt.audit}`);
  }
  Object.assign(dong, { scrub: tt.scrub, audit: tt.audit, id036 });
  return dong;
}

async function chinhCon() {
  const url = process.env.PROBE_DATABASE_URL;
  if (!url) throw new Error('--con cần PROBE_DATABASE_URL (cha đặt)');
  // stdout chỉ cho dòng giao thức; Prisma (log error ở production) in lỗi query
  // bằng console.log.
  console.log = (...a) => console.error(...a);
  caiMoc();
  const poolQT = new pg.Pool({ connectionString: url, max: 2 });
  poolQT.on('connect', (cl) => (cl.__laQuanTri = true));
  const redisGia = new RedisGia();
  let app = null;
  let prisma = null;
  try {
    await kiemDBThu(poolQT, 'con');
    ({ app, prisma } = await dungAppCon(url, redisGia));
    const phien = await dangNhapAdmin(poolQT);
    // Móc test (TestProbeAnonymizeLyDo_DongGiaoThucHong_DropDB): một dòng không phải JSON.
    if (process.env.PROBE_THU_DONG_HONG === '1') fs.writeSync(1, '{hỏng\n');
    for (const c of chonCa) {
      ghiDong({ batDau: c.id });
      ghiDong({ ketQua: await chayCa(poolQT, phien, c) });
    }
  } finally {
    await app?.close().catch(() => {});
    await prisma?.$disconnect().catch(() => {});
    await poolQT.end().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// Task 2(c): --do-sau (cha), --do-sau-mot (một điểm, tiến trình lạnh).

// Phiên admin cắm thẳng vào Redis giả (như JwtAuthGuard đọc) + perms:ADMIN ấm,
// access ký bằng secret CI ở đồng hồ ảo — không request login nào chạy trước.
function phienCam(redisGia) {
  const { JwtService } = req('@nestjs/jwt');
  const sid = crypto.randomUUID();
  redisGia.m.set(`session:${sid}`, {
    kieu: 'string',
    gt: JSON.stringify({ userId: ID_ADMIN, role: 'ADMIN', createdAt: DONG_HO, lastAuthAt: DONG_HO, lastSeenAt: DONG_HO }),
  });
  redisGia.m.set('perms:ADMIN', { kieu: 'set', gt: ['user:anonymize'] });
  const access = new JwtService({ secret: KHOA_ACCESS }).sign({ sub: ID_ADMIN, role: 'ADMIN', sid, tokenType: 'access' }, { expiresIn: '15m' });
  return { access, xsrf: crypto.randomBytes(32).toString('hex') };
}

async function chinhDoSauMot() {
  const url = process.env.PROBE_DATABASE_URL;
  if (!url) throw new Error('--do-sau-mot cần PROBE_DATABASE_URL (database thử có rbac.sql, auth-seed.sql)');
  console.log = (...a) => console.error(...a);
  caiMoc();
  const poolQT = new pg.Pool({ connectionString: url, max: 2 });
  poolQT.on('connect', (cl) => (cl.__laQuanTri = true));
  const redisGia = new RedisGia();
  let app = null;
  let prisma = null;
  try {
    await datNanNhan(poolQT, [SO_DO_SAU]);
    ({ app, prisma } = await dungAppCon(url, redisGia));
    const { hinh, doSau, lan } = diemMot;
    const than = KHONG_DUYET.includes(hinh) ? CA_THEO_ID.get(hinh).than : Buffer.from(lyDo(lyDoHinh(hinh, doSau)), 'utf8');
    const dong = await chayCa(poolQT, phienCam(redisGia), { id: `do-sau-${hinh}-${doSau}-${lan}`, so: SO_DO_SAU, than }, XFF_DO_SAU);
    ghiDong({ status: dong.status, ...(dong.loi ? { loi: dong.loi } : {}) });
  } finally {
    await app?.close().catch(() => {});
    await prisma?.$disconnect().catch(() => {});
    await poolQT.end().catch(() => {});
  }
}

// Cha của --do-sau: mỗi điểm một tiến trình con (spawnSync, tuần tự). Trả mã
// thoát: 0 khi mọi kiểm đạt, 1 khi không (vẫn in tomTat).
async function chinhDoSau() {
  let db = null;
  let url = process.env.PROBE_DATABASE_URL;
  if (!url) {
    db = await taoDBThu();
    url = db.url;
  }
  try {
    const env = envCon(url);
    const ghi = [];
    const mot = (hinh, d, lan) => {
      const r = spawnSync(process.execPath, [SCRIPT, '--do-sau-mot', hinh, String(d), String(lan)], {
        env,
        encoding: 'utf8',
        maxBuffer: 1 << 26,
        timeout: 120000,
        killSignal: 'SIGKILL',
      });
      const dong = (r.stdout ?? '').trim().split('\n').pop();
      if (r.status !== 0 || !dong) {
        throw new Error(`--do-sau-mot ${hinh} ${d} ${lan}: exit ${r.status} ${r.signal ?? ''}\n${(r.stderr ?? '').slice(-3000)}`);
      }
      const kq = JSON.parse(dong);
      console.error(`${TEN}: --do-sau ${hinh} ${d} lần ${lan}: ${kq.status}${kq.loi ? ' ' + kq.loi : ''}`);
      return kq;
    };
    const diem = (hinh, d, lan) => {
      const { status, loi } = mot(hinh, d, lan);
      ghi.push({ loai: 'diem', hinh, doSau: d, lan, status, ...(loi ? { loi } : {}) });
      return status;
    };
    // n tiến trình ở độ sâu d; dungKhi500 ⇒ dừng ở lần 500 đầu.
    const loat = (hinh, d, n, dungKhi500) => {
      const ra = [];
      for (let lan = 1; lan <= n; lan++) {
        ra.push(diem(hinh, d, lan));
        if (dungKhi500 && ra.at(-1) === 500) break;
      }
      return ra;
    };
    const laProto = (hinh) => hinh === 'proto' || hinh === 'proto-la';
    const tran = (hinh) => (laProto(hinh) ? 12000 : 5000);
    const goc = hinhDoSau.filter((h) => HINH_GOC.includes(h));
    const la = hinhDoSau.filter((h) => HINH_LA.includes(h));
    const nguong = new Map();
    for (const hinh of hinhDoSau) {
      let lo = 2000;
      let hi = tran(hinh);
      while (lo < hi) {
        const giua = Math.floor((lo + hi) / 2);
        if (loat(hinh, giua, 3, false).includes(500)) hi = giua;
        else lo = giua + 1;
      }
      ghi.push({ loai: 'nguong', hinh, nguong: hi });
      nguong.set(hinh, hi);
    }
    // T_a chỉ theo chín hình gốc (định nghĩa chủ dự án chốt, §13.7 điểm 2).
    let Ta = goc.length ? Math.min(...goc.map((h) => nguong.get(h))) : null;
    let tatCa201 = false;
    for (; goc.length; ) {
      let co500 = false;
      tatCa201 = true;
      for (const hinh of goc) {
        const st = loat(hinh, Ta - 1, 5, true);
        if (st.some((x) => x !== 201)) tatCa201 = false;
        if (st.includes(500)) {
          co500 = true;
          break;
        }
      }
      if (!co500) break;
      Ta -= 1;
    }
    for (const hinh of goc) loat(hinh, Ta, 5, false);
    // Hình "-la": chặt quanh ngưỡng riêng (8 tiến trình mỗi phía).
    let laTatCa201 = true;
    for (const hinh of la) {
      if (loat(hinh, nguong.get(hinh) - 1, 8, false).some((x) => x !== 201)) laTatCa201 = false;
      loat(hinh, nguong.get(hinh), 8, false);
    }
    let kiem5000 = true;
    for (const hinh of hinhDoSau.filter((h) => !laProto(h))) if (!loat(hinh, 5000, 3, false).every((x) => x === 500)) kiem5000 = false;
    let kiem12000Proto = true;
    for (const hinh of hinhDoSau.filter(laProto)) if (!loat(hinh, 12000, 3, false).every((x) => x === 500)) kiem12000Proto = false;
    let khongDuyet40000 = true;
    for (const ca of KHONG_DUYET) {
      const { status } = mot(ca, 40000, 1);
      ghi.push({ loai: 'khongDuyet', ca, doSau: 40000, status });
      if (status !== 201) khongDuyet40000 = false;
    }
    ghiDong(DAU);
    for (const x of ghi) ghiDong(x.loai === 'diem' ? { ...x, khongTatDinh: Ta !== null && Ta <= x.doSau && x.doSau < tran(x.hinh) } : x);
    ghiDong({
      loai: 'tomTat',
      Ta,
      kiemTa1: { lan: 5, tatCa201 },
      kiemLa: { lan: 8, tatCa201: laTatCa201 },
      kiem5000,
      kiem12000Proto,
      khongDuyet40000,
    });
    return (goc.length === 0 || tatCa201) && laTatCa201 && kiem5000 && kiem12000Proto && khongDuyet40000 ? 0 : 1;
  } finally {
    await db?.xoa();
  }
}

(cheDoCon ? chinhCon() : cheDoDoSau ? chinhDoSau() : cheDoDoSauMot ? chinhDoSauMot() : chinhCha())
  .then((ma) => process.exit(ma ?? 0))
  .catch((e) => {
    console.error('LỖI', e && e.stack ? e.stack : e);
    process.exit(1);
  });

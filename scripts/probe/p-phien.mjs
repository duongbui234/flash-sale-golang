#!/usr/bin/env node
// scripts/probe/p-phien.mjs
//
// SP2 lát 2a, Task 5 (spec SP2 §4.3 "Redis: key, kiểu, TTL", "Đọc phiên",
// "So refresh_token", "Vết lệnh theo thứ tự"; §5.4, §5.5; A18, A34, A38, A39;
// NB-032, NB-034, NB-037; KS2 M2 §2, §2.1, §5, PT-C3): mỗi primitive phiên
// của AuthService THẬT gửi lệnh Redis nào, theo thứ tự nào, đọc đồng hồ mấy
// lần, ghi giá trị gì? internal/platform/authn (BoPhien) phải ra y hệt; test
// Go đọc corpus probe này ghi, không chép tay vết lệnh.
//
// Oracle OFFLINE (mở rộng KS2 bang-chung/phien-token/nest-offline.cjs): code
// THẬT của dist — AuthService.generateTokens (auth.service.ts:199-249),
// revokeSession (:271-284), logout (:136-156), isRefreshTokenMatch (:255-260)
// với GETDEL như refreshTokens (:178-179) — trên JwtService THẬT (secret CI
// công khai), Redis GIẢ (Map) ghi MỌI lệnh, Date.now và crypto.randomUUID từ
// hàng đợi. AuthzService, AuditService, Prisma giả (generateTokens chỉ gọi
// getPermissionsForRole ở cuối — phần quyền là của iam/rbac, không thuộc
// BoPhien). Không nối Redis, Postgres hay Nest thật nào.
//
// Redis giả theo ngữ nghĩa Redis 7: string có TTL (giây, -1 khi không có);
// SET … EX n đặt lại TTL, SET không EX bỏ TTL, n phải là số nguyên > 0 (khác
// ⇒ lỗi "ERR value is not an integer or out of range" như Redis — logout với
// exp lẻ giây); ZADD giữ TTL; ZREM hết thành viên thì xoá key; ZRANGE xếp
// theo điểm rồi theo thành viên. Tham số ghi vào vết là String(x) như toArg
// của ioredis 5.10.1; giá trị GET trả là chuỗi UTF-8 đã giải như ioredis.
//
// Dòng 1: {"_dau":{"node","script","ghiChu"}} (hợp đồng 2a). Mỗi dòng sau:
//   {"loai":"phien","ten","ham","dongHo":[ms…],"uuid":[…],
//    "nguoiDung":{"id","role"},"sidCu"            (ham PhatHanh)
//    "sid","cookie":{"sub","sid","dongHoMs","sha256"} (LayVaXoaRefresh)
//    "sid","uid"                                  (ThuHoi)
//    "sid","uid","exp"?                           (DangXuat; exp vắng = undefined)
//    "truoc":[{"kieu":"string","khoa","giaTri"|"giaTriHex","ttl"} |
//             {"kieu":"zset","khoa","thanhVien":[[thành viên, điểm]…]}],
//    "vet":[["LỆNH", tham số…]…], "loi": <Nest ném?>,
//    "ketQua": {"sid","access":{header,payload,sha256},"refresh":{…}} (PhatHanh)
//              | {"khop": bool} (LayVaXoaRefresh) | {},
//    "sau":[{"khoa","kieu","giaTri","ttl"}…] (xếp theo key; zset: [[thành viên,
//          điểm]…] theo thứ tự ZRANGE)}
// dongHo: các giá trị Date.now trả, đúng số lần Nest đọc (probe kiểm số lần).
// Token và cookie không ghi thô (A42): chỉ header, payload, sha256; cookie của
// LayVaXoaRefresh dựng lại bằng KyRefresh(ci-refresh-secret, sub, sid, dongHoMs).
//
// Tất định. Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules;
// Node v24.15.0):
//   node scripts/probe/p-phien.mjs          # in tóm tắt, đối chiếu KS2 nest-offline.out
//   node scripts/probe/p-phien.mjs --ghi    # + ghi internal/platform/authn/testdata/phien-node.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-phien: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(1);
}

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const TESTDATA = path.join(REPO_GO, 'internal', 'platform', 'authn', 'testdata', 'phien-node.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { JwtService } = req('@nestjs/jwt');
const { Logger } = req('@nestjs/common');
const { AuthService } = req(path.join(NEST_BACKEND, 'dist', 'modules/auth/auth.service.js'));
Logger.overrideLogger(false);

const KHOA_ACCESS = 'ci-secret';
const KHOA_REFRESH = 'ci-refresh-secret';

// ---- đồng hồ và uuid từ hàng đợi ----
let hangDongHo = [];
let daDoc = [];
Date.now = () => {
  if (hangDongHo.length === 0) throw new Error('Date.now đọc quá số mốc đã cấp');
  const v = hangDongHo.shift();
  daDoc.push(v);
  return v;
};
let hangUUID = [];
crypto.randomUUID = () => {
  if (hangUUID.length === 0) throw new Error('randomUUID gọi quá số uuid đã cấp');
  return hangUUID.shift();
};

// ---- Redis giả ----
let kho = new Map(); // khoá → {kieu:'string', giaTri, ttl} | {kieu:'zset', tv: Map(thành viên → điểm), ttl}
let vet = [];
const ghiVet = (lenh, args) => vet.push([lenh, ...args.map((a) => String(a))]);
const loiKieu = () => new Error('WRONGTYPE Operation against a key holding the wrong kind of value');
const layChuoi = (k) => {
  const e = kho.get(k);
  if (e && e.kieu !== 'string') throw loiKieu();
  return e;
};
const layZset = (k) => {
  const e = kho.get(k);
  if (e && e.kieu !== 'zset') throw loiKieu();
  return e;
};
const xepZset = (e) => [...e.tv.entries()].sort((a, b) => a[1] - b[1] || (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
const redisGia = {
  async get(k) {
    ghiVet('GET', [k]);
    const e = layChuoi(k);
    return e ? e.giaTri : null;
  },
  async set(k, v, ...tuy) {
    ghiVet('SET', [k, v, ...tuy]);
    let ttl = -1;
    if (tuy.length) {
      if (tuy.length !== 2 || tuy[0] !== 'EX') throw new Error(`Redis giả: SET tuỳ chọn lạ ${tuy}`);
      // Redis 7 (t_string.c): string2ll ⇒ "not an integer"; ≤ 0 hay quá LLONG_MAX/1000 giây ⇒ "invalid expire time".
      const s = String(tuy[1]);
      const LLONG_MAX = 9223372036854775807n;
      if (!/^-?[0-9]+$/.test(s) || BigInt(s) > LLONG_MAX || BigInt(s) < -LLONG_MAX - 1n) {
        throw new Error('ERR value is not an integer or out of range');
      }
      if (BigInt(s) <= 0n || BigInt(s) > LLONG_MAX / 1000n) throw new Error("ERR invalid expire time in 'set' command");
      ttl = Number(s);
    }
    kho.set(k, { kieu: 'string', giaTri: String(v), ttl });
    return 'OK';
  },
  async getdel(k) {
    ghiVet('GETDEL', [k]);
    const e = layChuoi(k);
    if (!e) return null;
    kho.delete(k);
    return e.giaTri;
  },
  async del(...ks) {
    ghiVet('DEL', ks);
    let n = 0;
    for (const k of ks) if (kho.delete(k)) n++;
    return n;
  },
  async zadd(k, diem, tv) {
    ghiVet('ZADD', [k, diem, tv]);
    const e = layZset(k) ?? { kieu: 'zset', tv: new Map(), ttl: -1 };
    const moi = !e.tv.has(String(tv));
    e.tv.set(String(tv), Number(diem));
    kho.set(k, e);
    return moi ? 1 : 0;
  },
  async zcard(k) {
    ghiVet('ZCARD', [k]);
    const e = layZset(k);
    return e ? e.tv.size : 0;
  },
  async zrange(k, a, b) {
    ghiVet('ZRANGE', [k, a, b]);
    const e = layZset(k);
    if (!e) return [];
    const ds = xepZset(e).map((x) => x[0]);
    const n = ds.length;
    let tu = a < 0 ? Math.max(n + a, 0) : a;
    let den = b < 0 ? n + b : Math.min(b, n - 1);
    return tu > den ? [] : ds.slice(tu, den + 1);
  },
  async zrem(k, tv) {
    ghiVet('ZREM', [k, tv]);
    const e = layZset(k);
    if (!e || !e.tv.delete(String(tv))) return 0;
    if (e.tv.size === 0) kho.delete(k);
    return 1;
  },
};
const redisService = { getClient: () => redisGia };
const jwt = new JwtService({ secret: KHOA_ACCESS, signOptions: { expiresIn: undefined } });
const config = {
  get: () => undefined,
  getOrThrow: (k) => {
    if (k !== 'JWT_REFRESH_SECRET') throw new Error(`config giả: thiếu ${k}`);
    return KHOA_REFRESH;
  },
};
const authzGia = { getPermissionsForRole: async () => [] };
const auditGia = { log: () => {} };
// Nest 475ac71 (4c6c34b): RealtimeSessionRegistry.disconnectSession(sid) đứng
// giữa các lệnh Redis của logout, revokeSession và generateTokens (đuổi phiên
// cũ) — ghi vào vết như một dòng ["NGAT", sid] để khoá vị trí.
const realtimeGia = { disconnectSession: (sid) => ghiVet('NGAT', [sid]) };
const svc = new AuthService({}, jwt, redisService, authzGia, auditGia, config, realtimeGia);

const sha256 = (s) => crypto.createHash('sha256').update(s).digest('hex');
const phan = (tok) => {
  const [h, p] = tok.split('.');
  return { header: Buffer.from(h, 'base64url').toString('utf8'), payload: Buffer.from(p, 'base64url').toString('utf8'), sha256: sha256(tok) };
};
// Refresh token như generateTokens ký (auth.service.ts:205-208), dùng làm cookie.
const kyRefresh = (sub, sid, ms) => {
  hangDongHo = [ms];
  daDoc = [];
  const t = jwt.sign({ sub, sid, tokenType: 'refresh' }, { secret: KHOA_REFRESH, expiresIn: '7d' });
  if (hangDongHo.length !== 0) throw new Error('kyRefresh: không đọc đồng hồ');
  return t;
};

const napTruoc = (truoc) => {
  kho = new Map();
  for (const t of truoc) {
    if (t.kieu === 'string') {
      const v = t.giaTriHex !== undefined ? Buffer.from(t.giaTriHex, 'hex').toString('utf8') : t.giaTri;
      kho.set(t.khoa, { kieu: 'string', giaTri: v, ttl: t.ttl });
    } else {
      kho.set(t.khoa, { kieu: 'zset', tv: new Map(t.thanhVien.map(([m, d]) => [m, d])), ttl: -1 });
    }
  }
};
const dump = () =>
  [...kho.keys()].sort().map((k) => {
    const e = kho.get(k);
    if (e.kieu === 'string') return { khoa: k, kieu: 'string', giaTri: e.giaTri, ttl: e.ttl };
    return { khoa: k, kieu: 'zset', giaTri: xepZset(e).map(([m, d]) => [m, String(d)]), ttl: e.ttl };
  });

// ---- dữ liệu chung ----
const T = Date.UTC(2026, 9, 1, 0, 0, 0, 123); // 2026-10-01T00:00:00.123Z (như nest-offline.cjs)
const G = Math.floor(T / 1000);
const U1 = '019ea7e7-0000-7000-8000-00000000c1c1';
const sidA = (n) => `0199f000-0000-4000-8000-0000000000a${n}`;
const sidB = (n) => `0199f000-0000-4000-8000-0000000000b${n}`;
const S1 = sidA(1);
const phienJSON = (u, role, c, a, s) => JSON.stringify({ userId: u, role, createdAt: c, lastAuthAt: a, lastSeenAt: s });
const chuoi = (khoa, giaTri, ttl = 604800) => ({ kieu: 'string', khoa, giaTri, ttl });
const chuoiHex = (khoa, giaTriHex, ttl = 604800) => ({ kieu: 'string', khoa, giaTriHex, ttl });
const zset = (khoa, thanhVien) => ({ kieu: 'zset', khoa, thanhVien });
// phiên đầy đủ (session, refresh_token, zset) của sid tạo lúc ms.
const phienDu = (sid, ms, u = U1, role = 'USER') => [
  chuoi(`session:${sid}`, phienJSON(u, role, ms, ms, ms)),
  chuoi(`refresh_token:${sid}`, sha256(`gia-${sid}`)),
];
const BS = '\\';
const C = (...ma) => String.fromCharCode(...ma);

// Ca PhatHanh có phiên cũ: giá trị session:<S1> trước khi refresh (A38).
const PHIEN_CU = [
  ['hong', '{'],
  ['so-5', '5'],
  ['null', 'null'],
  ['mang', '[]'],
  ['chuoi', '"x"'],
  ['rong', ''],
  ['created-chuoi', '{"createdAt":"abc"}'],
  ['created-null-lastauth-so', '{"createdAt":null,"lastAuthAt":5}'],
  ['lastauth-null-created-so', '{"lastAuthAt":null,"createdAt":7}'],
  ['created-vo-cuc', '{"createdAt":1e400}'],
  ['so-am-0-va-le', '{"createdAt":-0,"lastAuthAt":1.50}'],
  ['object-xep-key', '{"createdAt":{"a":1,"10":[1.0,"<&>"]},"lastAuthAt":true}'],
  ['key-trung', '{"createdAt":1,"createdAt":2}'],
  ['nguoi-khac-va-thua-key', '{"userId":"khac","role":"ADMIN","createdAt":3,"lastSeenAt":4,"them":1}'],
  ['chi-lastseen', '{"lastSeenAt":42}'],
  ['surrogate-le', '{"createdAt":"' + BS + 'ud800","lastAuthAt":"' + BS + 'u2028<"}'],
  ['proto', '{"__proto__":{"createdAt":5}}'],
  ['so-lon', '{"createdAt":12345678901234567890}'],
  ['khoang-trang', ' {"createdAt" : 9 } '],
  ['bom', C(0xfeff) + '{"createdAt":9}'],
  ['ky-tu-2028-tho', '{"createdAt":"a' + C(0x2028) + 'b"}'],
];

const CA = [];
// 1. login (sidCu rỗng): KS2 nest-offline.out mục 1.
CA.push({ ten: 'phat-moi', ham: 'PhatHanh', dongHo: [T, T, T], uuid: [S1], u: { id: U1, role: 'USER' }, sidCu: '', truoc: [] });
// 2. refresh 2 s sau: KS2 mục 2; 2b cùng giây: mục 2b (NB-032).
const truocRefresh = [...phienDu(S1, T), zset(`user_sessions:${U1}`, [[S1, T]])];
CA.push({ ten: 'refresh-2s', ham: 'PhatHanh', dongHo: [T + 2000, T + 2000, T + 2000], u: { id: U1, role: 'USER' }, sidCu: S1, truoc: truocRefresh });
CA.push({
  ten: 'refresh-cung-giay',
  ham: 'PhatHanh',
  dongHo: [T + 2300, T + 2300, T + 2300],
  u: { id: U1, role: 'USER' },
  sidCu: S1,
  truoc: [chuoi(`session:${S1}`, phienJSON(U1, 'USER', T, T, T + 2000)), zset(`user_sessions:${U1}`, [[S1, T + 2000]])],
});
// 3. ba lần đọc đồng hồ vắt qua ranh giới giây (A34).
CA.push({ ten: 'ba-moc-vat-giay', ham: 'PhatHanh', dongHo: [(G + 1) * 1000 - 1, (G + 1) * 1000, (G + 1) * 1000 + 1], u: { id: U1, role: 'USER' }, sidCu: S1, truoc: truocRefresh });
// 4. role từ DB khác role trong phiên cũ; SELLER, ADMIN.
CA.push({ ten: 'role-seller', ham: 'PhatHanh', dongHo: [T + 5000, T + 5000, T + 5000], u: { id: U1, role: 'SELLER' }, sidCu: S1, truoc: truocRefresh });
CA.push({ ten: 'role-admin-phat-moi', ham: 'PhatHanh', dongHo: [T, T, T], uuid: [sidA(2)], u: { id: '5b2c0000-0000-7000-8000-000000000a01', role: 'ADMIN' }, sidCu: '', truoc: [] });
// 5. phiên cũ bẩn (A38).
for (const [ten, giaTri] of PHIEN_CU) {
  CA.push({ ten: `phien-cu-${ten}`, ham: 'PhatHanh', dongHo: [T + 3000, T + 3000, T + 3000], u: { id: U1, role: 'USER' }, sidCu: S1, truoc: [chuoi(`session:${S1}`, giaTri), zset(`user_sessions:${U1}`, [[S1, T]])] });
}
CA.push({
  ten: 'phien-cu-utf8-hong',
  ham: 'PhatHanh',
  dongHo: [T + 3000, T + 3000, T + 3000],
  u: { id: U1, role: 'USER' },
  sidCu: S1,
  // createdAt "a<FF>b", lastAuthAt "<E2 82>X": ioredis giải thành U+FFFD (maximal subpart).
  truoc: [
    chuoiHex(`session:${S1}`, Buffer.concat([Buffer.from('{"createdAt":"a'), Buffer.from([0xff]), Buffer.from('b","lastAuthAt":"'), Buffer.from([0xe2, 0x82]), Buffer.from('X"}')]).toString('hex')),
    zset(`user_sessions:${U1}`, [[S1, T]]),
  ],
});
CA.push({ ten: 'phien-ma-khong-session', ham: 'PhatHanh', dongHo: [T + 3000, T + 3000, T + 3000], u: { id: U1, role: 'USER' }, sidCu: S1, truoc: [zset(`user_sessions:${U1}`, [[S1, T]])] });
// 6. đuổi phiên (trần 5; NB-037: sid chết vẫn tính).
const nam = [1, 2, 3, 4, 5].map((i) => [sidB(i), T - 6000 + i * 1000]);
CA.push({
  ten: 'duoi-1-phien',
  ham: 'PhatHanh',
  dongHo: [T, T, T],
  uuid: [S1],
  u: { id: U1, role: 'USER' },
  sidCu: '',
  truoc: [...nam.flatMap(([s, d]) => phienDu(s, d)), zset(`user_sessions:${U1}`, nam)],
});
const bay = [1, 2, 3, 4, 5, 6, 7].map((i) => [sidB(i), T - 8000 + i * 1000]);
CA.push({
  ten: 'duoi-3-phien-co-sid-chet',
  ham: 'PhatHanh',
  dongHo: [T, T, T],
  uuid: [S1],
  u: { id: U1, role: 'USER' },
  sidCu: '',
  truoc: [...bay.filter((_, i) => i % 2 === 1).flatMap(([s, d]) => phienDu(s, d)), zset(`user_sessions:${U1}`, bay)],
});
CA.push({
  ten: 'duoi-diem-bang-nhau-xep-theo-ten',
  ham: 'PhatHanh',
  dongHo: [T, T, T],
  uuid: [S1],
  u: { id: U1, role: 'USER' },
  sidCu: '',
  truoc: [zset(`user_sessions:${U1}`, [['sid-e', T - 1], ['sid-c', T - 1], ['sid-a', T - 1], ['sid-d', T - 1], ['sid-b', T - 1]])],
});
CA.push({
  ten: 'duoi-chinh-phien-moi-khi-diem-cu-o-tuong-lai',
  ham: 'PhatHanh',
  dongHo: [T, T, T],
  uuid: [S1],
  u: { id: U1, role: 'USER' },
  sidCu: '',
  truoc: [...nam.flatMap(([s]) => phienDu(s, T)), zset(`user_sessions:${U1}`, nam.map(([s], i) => [s, T + 1000 * (i + 1)]))],
});
CA.push({
  ten: 'refresh-6-phien-zadd-cap-nhat',
  ham: 'PhatHanh',
  dongHo: [T + 9000, T + 9000, T + 9000],
  u: { id: U1, role: 'USER' },
  sidCu: S1,
  truoc: [...phienDu(S1, T), ...nam.flatMap(([s, d]) => phienDu(s, d)), zset(`user_sessions:${U1}`, [[S1, T], ...nam])],
});
// 7. LayVaXoaRefresh: GETDEL rồi isRefreshTokenMatch (A38).
const ck = { sub: U1, sid: S1, dongHoMs: T };
const cookie = kyRefresh(ck.sub, ck.sid, ck.dongHoMs);
const h = sha256(cookie);
for (const [ten, luu] of [
  ['dung', h],
  ['hex-hoa', h.toUpperCase()],
  ['du-1-ky-tu-hex', h + 'f'],
  ['du-1-byte', h + 'ff'],
  ['thieu-1-ky-tu', h.slice(0, 63)],
  ['rac-sau-64', h + 'zz'],
  ['rac-o-giua', h.slice(0, 10) + 'zz' + h.slice(12)],
  ['rong', ''],
  ['hash-khac', sha256('khac')],
  ['vang', undefined],
]) {
  CA.push({ ten: `lay-refresh-${ten}`, ham: 'LayVaXoaRefresh', dongHo: [], sid: S1, cookie: ck, truoc: luu === undefined ? [] : [chuoi(`refresh_token:${S1}`, luu)] });
}
CA.push({ ten: 'lay-refresh-utf8-hong', ham: 'LayVaXoaRefresh', dongHo: [], sid: S1, cookie: ck, truoc: [chuoiHex(`refresh_token:${S1}`, h.slice(0, 62) + 'e282')] });
// 8. ThuHoi = revokeSession.
CA.push({ ten: 'thu-hoi-du', ham: 'ThuHoi', dongHo: [], sid: S1, uid: U1, truoc: [...phienDu(S1, T), zset(`user_sessions:${U1}`, [[S1, T], [sidB(1), T - 1]])] });
CA.push({ ten: 'thu-hoi-phien-mat', ham: 'ThuHoi', dongHo: [], sid: S1, uid: U1, truoc: [] });
CA.push({ ten: 'thu-hoi-sau-dang-xuat-ttl-900', ham: 'ThuHoi', dongHo: [], sid: S1, uid: U1, truoc: [chuoi(`blocklist:sid:${S1}`, '1', 840)] });
CA.push({ ten: 'thu-hoi-uid-tho-khac-key', ham: 'ThuHoi', dongHo: [], sid: S1, uid: U1.toUpperCase(), truoc: [...phienDu(S1, T), zset(`user_sessions:${U1}`, [[S1, T]])] });
// 9. DangXuat = logout (exp − floor(now/1000)).
const truocDX = [...phienDu(S1, T), zset(`user_sessions:${U1}`, [[S1, T]])];
for (const [ten, exp] of [
  ['ttl-840', G + 900 - 60],
  ['token-cu-ttl-300', G + 300],
  ['khong-exp', undefined],
  ['ttl-0', G],
  ['het-han', G - 5],
  ['ttl-le', G + 839.5],
  ['ttl-qua-int64', 1e21],
  ['ttl-qua-han-redis', G + 1e16],
]) {
  CA.push({ ten: `dang-xuat-${ten}`, ham: 'DangXuat', dongHo: [T], sid: S1, uid: U1, exp, truoc: truocDX });
}
CA.push({ ten: 'dang-xuat-phien-da-mat', ham: 'DangXuat', dongHo: [T], sid: S1, uid: U1, exp: G + 840, truoc: [] });

// ---- chạy ----
const dongRa = [{ _dau: { node: NODE_CAN, script: 'scripts/probe/p-phien.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
const lech = [];
const daTen = new Set();
const ketQuaTheoTen = {};
for (const ca of CA) {
  if (daTen.has(ca.ten)) throw new Error(`trùng tên ca ${ca.ten}`);
  daTen.add(ca.ten);
  napTruoc(ca.truoc);
  vet = [];
  hangDongHo = [...ca.dongHo];
  daDoc = [];
  hangUUID = [...(ca.uuid ?? [])];
  const dong = { loai: 'phien', ten: ca.ten, ham: ca.ham, dongHo: ca.dongHo };
  if (ca.uuid) dong.uuid = ca.uuid;
  let ketQua = {};
  let loi = false;
  try {
    switch (ca.ham) {
      case 'PhatHanh': {
        dong.nguoiDung = ca.u;
        dong.sidCu = ca.sidCu;
        const r = await svc.generateTokens(ca.u.id, ca.u.role, ca.sidCu === '' ? undefined : ca.sidCu);
        const sid = JSON.parse(phan(r.accessToken).payload).sid;
        ketQua = { sid, access: phan(r.accessToken), refresh: phan(r.refreshToken) };
        break;
      }
      case 'LayVaXoaRefresh': {
        dong.sid = ca.sid;
        dong.cookie = { ...ca.cookie, sha256: sha256(cookie) };
        // refreshTokens :178-179: GETDEL rồi `!storedToken || !isRefreshTokenMatch`.
        const luu = await redisGia.getdel(`refresh_token:${ca.sid}`);
        ketQua = { khop: !(!luu || !svc.isRefreshTokenMatch(luu, cookie)) };
        break;
      }
      case 'ThuHoi':
        dong.sid = ca.sid;
        dong.uid = ca.uid;
        await svc.revokeSession(ca.uid, ca.sid, 'missing_session');
        break;
      case 'DangXuat':
        dong.sid = ca.sid;
        dong.uid = ca.uid;
        if (ca.exp !== undefined) dong.exp = ca.exp;
        await svc.logout(ca.uid, ca.sid, ca.exp);
        break;
      default:
        throw new Error(`ham lạ ${ca.ham}`);
    }
  } catch (e) {
    if (!String(e.message).startsWith('ERR ')) throw e;
    loi = true;
  }
  if (hangDongHo.length !== 0) lech.push(`${ca.ten}: Nest đọc Date.now ${daDoc.length} lần, đã cấp ${ca.dongHo.length}`);
  if (hangUUID.length !== 0) lech.push(`${ca.ten}: còn uuid chưa dùng`);
  dong.truoc = ca.truoc;
  dong.vet = vet;
  dong.loi = loi;
  dong.ketQua = ketQua;
  dong.sau = dump();
  ketQuaTheoTen[ca.ten] = dong;
  dongRa.push(dong);
}

// ---- đối chiếu KS2 nest-offline.out (cùng đầu vào: user, sid, đồng hồ) ----
const doiChieu = (ten, muon) => {
  const thuc = ketQuaTheoTen[ten].vet.map((l) => l.map((x) => (/^[0-9a-f]{64}$/.test(x) ? `<sha256:${x.slice(0, 8)}>` : x)).join(' '));
  const ok = JSON.stringify(thuc) === JSON.stringify(muon);
  console.log(`đối chiếu nest-offline.out ${ten}: ${ok ? 'trùng' : 'LỆCH'} (${muon.length} lệnh)`);
  if (!ok) lech.push(`${ten}: vết khác nest-offline.out\n  ${thuc.join('\n  ')}`);
};
const SJ = (c, a, s) => phienJSON(U1, 'USER', c, a, s);
doiChieu('phat-moi', [
  `SET session:${S1} ${SJ(1790812800123, 1790812800123, 1790812800123)} EX 604800`,
  `ZADD user_sessions:${U1} 1790812800123 ${S1}`,
  `SET refresh_token:${S1} <sha256:d22846fb> EX 604800`,
  `ZCARD user_sessions:${U1}`,
]);
doiChieu('refresh-2s', [
  `GET session:${S1}`,
  `SET session:${S1} ${SJ(1790812800123, 1790812800123, 1790812802123)} EX 604800`,
  `ZADD user_sessions:${U1} 1790812802123 ${S1}`,
  `SET refresh_token:${S1} <sha256:75694531> EX 604800`,
  `ZCARD user_sessions:${U1}`,
]);
doiChieu('refresh-cung-giay', [
  `GET session:${S1}`,
  `SET session:${S1} ${SJ(1790812800123, 1790812800123, 1790812802423)} EX 604800`,
  `ZADD user_sessions:${U1} 1790812802423 ${S1}`,
  `SET refresh_token:${S1} <sha256:75694531> EX 604800`,
  `ZCARD user_sessions:${U1}`,
]);
const nb032 = ketQuaTheoTen['refresh-2s'].ketQua.refresh.sha256 === ketQuaTheoTen['refresh-cung-giay'].ketQua.refresh.sha256 &&
  ketQuaTheoTen['refresh-2s'].ketQua.access.sha256 === ketQuaTheoTen['refresh-cung-giay'].ketQua.access.sha256;
console.log(`NB-032 refresh-2s và refresh-cung-giay: token trùng byte = ${nb032}`);
if (!nb032) lech.push('NB-032: hai lượt cùng giây không trùng byte');

const dem = {};
for (const ca of CA) dem[ca.ham] = (dem[ca.ham] ?? 0) + 1;
console.log(`ca: ${CA.length} — ${Object.entries(dem).map(([k, v]) => `${k} ${v}`).join(', ')}; Nest ném lỗi Redis: ${CA.filter((c) => ketQuaTheoTen[c.ten].loi).map((c) => c.ten).join(', ')}`);
if (lech.length) {
  for (const l of lech) console.log('LỆCH', l);
  process.exit(1);
}
if (GHI) {
  fs.writeFileSync(TESTDATA, dongRa.map((d) => JSON.stringify(d)).join('\n') + '\n');
  console.log('ghi', path.relative(REPO_GO, TESTDATA), `(${dongRa.length} dòng)`);
}

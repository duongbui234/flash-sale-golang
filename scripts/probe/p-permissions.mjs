#!/usr/bin/env node
// scripts/probe/p-permissions.mjs
//
// SP2 lát 2c, Task 1 (spec SP2 §13.1 M1, §13.4.1 dòng "hằng permission"; D14;
// hợp đồng soạn plan 2c §2 Task 1): @flash-sale/shared-types của NestJS khai
// những permission nào, theo thứ tự nào, role nào có quyền trực tiếp nào, và
// cấp bậc role ra sao? internal/platform/authz (62 hằng, TatCa) và iam/rbac
// (capBac, fixture rbac.sql) đối chiếu với snapshot probe này ghi; test Go
// không chép tay danh sách quyền.
//
// Oracle OFFLINE: nạp @flash-sale/shared-types bằng require từ package.json
// của backend Nest, tức bản dist (main ./dist/index.js) qua symlink
// node_modules/@flash-sale/shared-types ⇒ packages/shared-types. KHÔNG sửa
// repo Nest, không build, không đọc backend/.env, không mạng, không DB, không
// Redis: mọi net.Socket.prototype.connect bị thay bằng hàm ném lỗi trước khi
// nạp module.
//
// Ra stdout đúng một file JSON (hợp đồng 2c §2 Task 1), khoá theo thứ tự:
//   _dau             {"node","script","ghiChu"} (hợp đồng "Cách viết phần plan")
//   permissions      [[đường dẫn trong PERMISSIONS, khoá]…], thứ tự duyệt
//                    Object.entries của PERMISSIONS (= thứ tự PERMISSION_DEFS =
//                    thứ tự id của iam.permissions)
//   rolePermissions  {"ADMIN": "__ALL__", "SELLER": […], "USER": […]}, mảng
//                    theo thứ tự nguồn (ROLE_PERMISSIONS)
//   roleHierarchy    [[cha, con]…] (ROLE_HIERARCHY)
// Bố cục: một mục permissions mỗi dòng, một khoá của mảng role mỗi dòng.
//
// Tự kiểm TRƯỚC khi in (sai thì exit 1, không in gì ra stdout): Node
// v24.15.0; module nạp từ packages/shared-types/dist; PERMISSIONS phẳng ra
// đúng thứ tự khoá của PERMISSION_DEFS, 62 khoá, không trùng; mọi khoá của
// ROLE_PERMISSIONS (trừ ADMIN "__ALL__") có trong PERMISSIONS, không trùng;
// role đúng ADMIN, SELLER, USER; mỗi cặp ROLE_HIERARCHY là hai role đó; văn
// bản ra JSON.parse lại trùng object dựng.
//
// Tất định: không ngẫu nhiên, không ghi đường dẫn máy hay thời gian.
// Chạy (từ gốc repo Go; Node v24.15.0; cần dist của shared-types):
//   node scripts/probe/p-permissions.mjs > internal/platform/authz/testdata/permissions-node.json
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import net from 'node:net';
import path from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { createRequire } from 'node:module';

const NODE_CAN = 'v24.15.0';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const SCRIPT = 'scripts/probe/p-permissions.mjs';
const ROLE = ['ADMIN', 'SELLER', 'USER'];

function hong(msg) {
  console.error(`p-permissions: ${msg}`);
  process.exit(1);
}

if (process.argv.length !== 2) {
  console.error('p-permissions: dùng `node scripts/probe/p-permissions.mjs` (không tham số)');
  process.exit(2);
}
if (process.version !== NODE_CAN) hong(`cần Node ${NODE_CAN}, đang chạy ${process.version}`);
net.Socket.prototype.connect = function chan() {
  throw new Error('p-permissions: probe không được mở kết nối mạng');
};

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const duongModule = req.resolve('@flash-sale/shared-types');
if (!duongModule.endsWith(path.join('packages', 'shared-types', 'dist', 'index.js'))) {
  hong(`@flash-sale/shared-types không nạp từ packages/shared-types/dist: ${duongModule}`);
}
const st = req('@flash-sale/shared-types');

// PERMISSIONS phẳng theo thứ tự Object.entries (đường dẫn nối bằng ".").
const permissions = [];
(function di(o, duong) {
  for (const [k, v] of Object.entries(o)) {
    if (typeof v === 'string') permissions.push([[...duong, k].join('.'), v]);
    else di(v, [...duong, k]);
  }
})(st.PERMISSIONS, []);
const khoaDefs = [];
(function di(o) {
  for (const v of Object.values(o)) {
    if (v && typeof v === 'object' && 'key' in v) khoaDefs.push(v.key);
    else if (v && typeof v === 'object') di(v);
  }
})(st.PERMISSION_DEFS);
const khoa = permissions.map((p) => p[1]);
if (khoa.length !== 62) hong(`PERMISSIONS có ${khoa.length} khoá, muốn 62`);
if (new Set(khoa).size !== khoa.length) hong('PERMISSIONS có khoá trùng');
if (!isDeepStrictEqual(khoa, khoaDefs)) hong('thứ tự PERMISSIONS khác thứ tự khoá của PERMISSION_DEFS');

if (!isDeepStrictEqual(Object.keys(st.ROLE_PERMISSIONS), ROLE)) {
  hong(`ROLE_PERMISSIONS có role ${JSON.stringify(Object.keys(st.ROLE_PERMISSIONS))}`);
}
if (st.ROLE_PERMISSIONS.ADMIN !== '__ALL__') hong('ROLE_PERMISSIONS.ADMIN không phải "__ALL__"');
const rolePermissions = { ADMIN: '__ALL__' };
for (const role of ['SELLER', 'USER']) {
  const ds = [...st.ROLE_PERMISSIONS[role]];
  if (new Set(ds).size !== ds.length) hong(`ROLE_PERMISSIONS.${role} có khoá trùng`);
  const la = ds.filter((k) => !khoa.includes(k));
  if (la.length) hong(`ROLE_PERMISSIONS.${role} có khoá ngoài PERMISSIONS: ${la.join(', ')}`);
  rolePermissions[role] = ds;
}
const roleHierarchy = st.ROLE_HIERARCHY.map((c) => [...c]);
for (const c of roleHierarchy) {
  if (c.length !== 2 || !c.every((r) => ROLE.includes(r))) hong(`ROLE_HIERARCHY có cặp lạ ${JSON.stringify(c)}`);
}

const dau = { node: NODE_CAN, script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' };
const j = (x) => JSON.stringify(x);
const dong = ['{', `  "_dau": ${j(dau)},`, '  "permissions": ['];
permissions.forEach((p, i) => dong.push(`    ${j(p)}${i < permissions.length - 1 ? ',' : ''}`));
dong.push('  ],', '  "rolePermissions": {', `    "ADMIN": ${j(rolePermissions.ADMIN)},`);
['SELLER', 'USER'].forEach((role, r) => {
  dong.push(`    ${j(role)}: [`);
  rolePermissions[role].forEach((k, i) => dong.push(`      ${j(k)}${i < rolePermissions[role].length - 1 ? ',' : ''}`));
  dong.push(`    ]${r === 0 ? ',' : ''}`);
});
dong.push('  },', '  "roleHierarchy": [');
roleHierarchy.forEach((c, i) => dong.push(`    ${j(c)}${i < roleHierarchy.length - 1 ? ',' : ''}`));
dong.push('  ]', '}');
const vanBan = dong.join('\n') + '\n';
const muon = { _dau: dau, permissions, rolePermissions, roleHierarchy };
const doc = JSON.parse(vanBan);
if (!isDeepStrictEqual(doc, muon) || !isDeepStrictEqual(Object.keys(doc), Object.keys(muon)) ||
    !isDeepStrictEqual(Object.keys(doc.rolePermissions), ROLE)) {
  hong('văn bản ra không đọc lại đúng object dựng');
}

process.stdout.write(vanBan);
console.error(`p-permissions: ${khoa.length} permission; ADMIN __ALL__, SELLER ${rolePermissions.SELLER.length}, ` +
  `USER ${rolePermissions.USER.length}; roleHierarchy ${roleHierarchy.length} cặp; khoá dài nhất ` +
  `${Math.max(...khoa.map((k) => Buffer.byteLength(k)))} byte; Node ${process.version}`);

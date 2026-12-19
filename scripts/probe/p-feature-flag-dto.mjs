#!/usr/bin/env node
// scripts/probe/p-feature-flag-dto.mjs
//
// SP3 lát 3b, Task 2 (spec SP3 §9.3; plan 2026-11-14-sp3b Task 2): ValidationPipe
// của Nest cho CreateFeatureFlagDto, UpdateFeatureFlagDto ra gì với một thân
// đã JSON.parse? Schema thân của internal/featureflag (dto.go) phải ra y hệt;
// test của nó đọc corpus này, không chép tay kỳ vọng.
//
// Oracle OFFLINE như scripts/probe/p-auth-dto.mjs (cùng phiên bản thư viện,
// cùng tuỳ chọn main.ts:62-68, cùng định dạng dòng nhóm "dto"): DTO nạp từ
// backend/dist/modules/admin/dto/feature-flag.dto.js. Không mạng, không Redis, không DB.
//
// Dòng: {"id","nhom":"dto","dto":"create"|"update","thanB64","ketQua":
// "qua"|"400"|"500","msgJSON"?,"nem"?,"khongTatDinh":false}. Ca có kỳ vọng ghi
// tay (KS3b §1.2) được đối chiếu: lệch ⇒ in LỆCH ra stderr, exit 1.
//
// Chạy (từ gốc repo Go; Node v24.15.0):
//   node scripts/probe/p-feature-flag-dto.mjs > internal/platform/jsquery/testdata/feature-flag-dto.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NODE = 'v24.15.0';
const SCRIPT = 'scripts/probe/p-feature-flag-dto.mjs';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
if (process.version !== NODE) {
  console.error(`cần Node ${NODE}, đang chạy ${process.version}`);
  process.exit(1);
}
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
reqNest('reflect-metadata');
const { ValidationPipe } = reqNest('@nestjs/common');
const mod = reqNest(path.join(NEST_BACKEND, 'dist/modules/admin/dto/feature-flag.dto.js'));
const DTO = { create: mod.CreateFeatureFlagDto, update: mod.UpdateFeatureFlagDto };
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

const S = (...ma) => String.fromCharCode(...ma);
const J = (o) => JSON.stringify(o);
const SUR = S(0xd800);
const EMOJI = S(0xd83d, 0xde00);

async function chay(ten, than) {
  const v = than === '' ? undefined : JSON.parse(than);
  try {
    await pipe.transform(v, { type: 'body', metatype: DTO[ten], data: undefined });
    return { ketQua: 'qua' };
  } catch (e) {
    if (typeof e?.getStatus === 'function' && e.getStatus() === 400) {
      return { ketQua: '400', msgJSON: JSON.stringify(e.getResponse().message[0]), tatCaJSON: JSON.stringify(e.getResponse().message) };
    }
    if (e instanceof RangeError || e instanceof URIError) return { ketQua: '500', nem: e.name };
    throw e;
  }
}

const ca = []; // {id, dto, than, muon?}
const them = (id, d, than, muon) => ca.push({ id: `${d}-${id}`, dto: d, than, muon });
const MSG_NAME = 'name must be lowercase snake_case, start with letter, 3-64 chars';

// (1) Thân của KS3b §1.2, kèm kỳ vọng ghi tay (qua ⇒ "qua", 400 ⇒ "400 <msg>").
them('ks3b-toi-thieu', 'create', J({ name: 'ks_moi' }), 'qua');
them('ks3b-day-du', 'create', J({ name: 'ks_full', description: 'D', enabled: true, rolloutPercentage: 25, allowedUserIds: ['u1', 'u2'], allowedRoles: ['ADMIN', 'XYZ'], clientVisible: true, killSwitch: true }), 'qua');
them('ks3b-rong', 'create', J({}), `400 ${MSG_NAME}`);
them('ks3b-khong-than', 'create', '', `400 ${MSG_NAME}`);
them('ks3b-name-hoa', 'create', J({ name: 'Ks_x' }), `400 ${MSG_NAME}`);
them('ks3b-name-2', 'create', J({ name: 'ab' }), `400 ${MSG_NAME}`);
them('ks3b-name-3', 'create', J({ name: 'abc' }), 'qua');
them('ks3b-name-64', 'create', J({ name: 'a'.repeat(64) }), 'qua');
them('ks3b-name-65', 'create', J({ name: 'a'.repeat(65) }), `400 ${MSG_NAME}`);
them('ks3b-name-xuong-dong', 'create', J({ name: 'abc\n' }), `400 ${MSG_NAME}`);
them('ks3b-name-so', 'create', J({ name: 123 }), `400 ${MSG_NAME}`);
them('ks3b-desc-null', 'create', J({ name: 'ks_dn', description: null }), 'qua');
them('ks3b-desc-so', 'create', J({ name: 'ks_ds', description: 5 }), '400 description must be a string');
them('ks3b-enabled-chuoi', 'create', J({ name: 'ks_e', enabled: 'true' }), '400 enabled must be a boolean value');
them('ks3b-rollout-101', 'create', J({ name: 'ks_r', rolloutPercentage: 101 }), '400 rolloutPercentage must not be greater than 100');
them('ks3b-rollout-am', 'create', J({ name: 'ks_r', rolloutPercentage: -1 }), '400 rolloutPercentage must not be less than 0');
them('ks3b-rollout-le', 'create', J({ name: 'ks_r', rolloutPercentage: 1.5 }), '400 rolloutPercentage must be an integer number');
them('ks3b-rollout-chuoi', 'create', J({ name: 'ks_r', rolloutPercentage: '5' }), '400 rolloutPercentage must not be greater than 100');
them('ks3b-users-khong-mang', 'create', J({ name: 'ks_u', allowedUserIds: 'u1' }), '400 allowedUserIds must be an array');
them('ks3b-users-so', 'create', J({ name: 'ks_u', allowedUserIds: [1] }), '400 each value in allowedUserIds must be a string');
them('ks3b-users-null-phan-tu', 'create', J({ name: 'ks_u', allowedUserIds: [null] }), '400 each value in allowedUserIds must be a string');
them('ks3b-thua-truong', 'create', J({ name: 'ks_t', version: 9 }), '400 property version should not exist');
them('ks3b-than-mang', 'create', J([{ name: 'ks_moi' }]), '400 property 0 should not exist');
them('ks3b-loi-nhieu', 'create', J({ name: 'A', rolloutPercentage: 'x', enabled: 1 }), `400 ${MSG_NAME}`);
them('ks3b-ok', 'update', J({ expectedVersion: 1, enabled: true, rolloutPercentage: 10 }), 'qua');
them('ks3b-rong', 'update', J({ expectedVersion: 1 }), 'qua');
them('ks3b-thieu-version', 'update', J({ enabled: true }), '400 expectedVersion must not be less than 1');
them('ks3b-version-0', 'update', J({ expectedVersion: 0 }), '400 expectedVersion must not be less than 1');
them('ks3b-version-chuoi', 'update', J({ expectedVersion: '1' }), '400 expectedVersion must not be less than 1');
them('ks3b-version-null', 'update', J({ expectedVersion: null }), '400 expectedVersion must not be less than 1');
them('ks3b-version-lon', 'update', J({ expectedVersion: 2147483648 }), 'qua');
them('ks3b-name', 'update', J({ expectedVersion: 1, name: 'ks_z' }), '400 property name should not exist');
them('ks3b-desc-null', 'update', J({ expectedVersion: 1, description: null }), 'qua');
them('ks3b-enabled-null', 'update', J({ expectedVersion: 1, enabled: null }), 'qua');

// (2) Ma trận field × giá trị: mỗi field nhận từng giá trị, field bắt buộc
// khác giữ hợp lệ.
const NUL = S(0);
const GIA_TRI = {
  null: null, so0: 0, am1: -1, le: 1.5, so100: 100, so101: 101, tran: 2147483648, chuoiSo: '5', chuoiTrue: 'true',
  true: true, false: false, mang: [], mangSo: [1], mangNull: [null], mangTrung: ['x', 'x'], mangChuoi: ['a', 'b'],
  obj: {}, rong: '', nul: 'a' + NUL, dai64: 'a'.repeat(64), dai65: 'a'.repeat(65), xuongDong: 'abc\n', chuoi: 'abc',
  sur: 'a' + SUR, emoji: 'a' + EMOJI, soLon: 1e21, soAmKhong: -0, gachDuoi: 'a_b_1', soDau: '1ab',
};
const FIELD = {
  create: ['name', 'description', 'enabled', 'rolloutPercentage', 'allowedUserIds', 'allowedRoles', 'clientVisible', 'killSwitch'],
  update: ['expectedVersion', 'description', 'enabled', 'rolloutPercentage', 'allowedUserIds', 'allowedRoles', 'clientVisible', 'killSwitch'],
};
const NEN = { create: { name: 'ks_x' }, update: { expectedVersion: 1 } };
for (const [d, fs] of Object.entries(FIELD)) {
  for (const f of fs) {
    for (const [k, v] of Object.entries(GIA_TRI)) them(`${f}-${k}`, d, J({ ...NEN[d], [f]: v }));
    them(`${f}-vang`, d, J(Object.fromEntries(Object.entries(NEN[d]).filter(([x]) => x !== f))));
  }
}

// (3) Hình thân và tổ hợp lỗi nhiều field.
for (const d of Object.keys(DTO)) {
  them('than-null', d, 'null');
  them('than-so', d, '5');
  them('than-chuoi', d, '"x"');
  them('than-mang-rong', d, '[]');
  them('key-la', d, J({ ...NEN[d], la: 1 }));
  them('key-la-truoc', d, J({ la: 1, ...NEN[d] }));
  them('proto', d, '{"__proto__":{"x":1}}');
  them('constructor', d, J({ ...NEN[d], constructor: 1 }));
  them('key-sur', d, '{"a\\ud800":1}');
  them('loi-roles-va-users', d, J({ ...NEN[d], allowedRoles: 5, allowedUserIds: [1] }));
  them('loi-rollout-va-enabled', d, J({ ...NEN[d], rolloutPercentage: 'x', enabled: 'x' }));
  them('loi-ba-field', d, J({ ...NEN[d], description: 1, clientVisible: 1, killSwitch: 'no' }));
}
them('loi-name-va-version', 'create', J({ name: 'A', version: 1 }));
them('loi-version-va-name', 'update', J({ expectedVersion: 'x', name: 'y' }));

const ra = [J({ _dau: { node: NODE, script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
const lech = [];
const dem = {};
for (const c of ca) {
  const kq = await chay(c.dto, c.than);
  if (c.muon) {
    const duoc = kq.ketQua === 'qua' ? 'qua' : kq.ketQua === '500' ? `500 ${kq.nem}` : `400 ${JSON.parse(kq.msgJSON)}`;
    if (duoc !== c.muon) lech.push(`${c.id}: muốn ${c.muon}, được ${duoc}`);
  }
  dem[c.dto] = (dem[c.dto] ?? 0) + 1;
  ra.push(J({ id: c.id, nhom: 'dto', dto: c.dto, thanB64: Buffer.from(c.than, 'utf8').toString('base64'), ...kq, khongTatDinh: false }));
}
const ids = new Set(ca.map((c) => c.id));
if (ids.size !== ca.length) {
  console.error('p-feature-flag-dto: id trùng');
  process.exit(1);
}
console.log(ra.join('\n'));
console.error(`p-feature-flag-dto: ${ra.length} dòng (gồm _dau); ` + Object.entries(dem).map(([k, v]) => `${k}: ${v}`).join(', '));
if (lech.length) {
  for (const l of lech) console.error('LỆCH ' + l);
  process.exit(1);
}

#!/usr/bin/env node
// scripts/probe/p-co-mac-dinh.mjs
//
// SP6 lát 4: 5 cờ mà FeatureFlagsService.onModuleInit của Nest gieo lúc boot,
// với đúng giá trị mặc định mà nó điền (allowedUserIds, allowedRoles, …).
// Oracle offline: chạy chính onModuleInit của dist với repository giả ghi lại
// tham số upsertSeed. Không mạng, không DB, không Redis.
//
// Chạy (từ gốc repo Go; Node v24.15.0):
//   node scripts/probe/p-co-mac-dinh.mjs > internal/featureflag/testdata/co-mac-dinh-node.json
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';

const NODE = 'v24.15.0';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
if (process.version !== NODE) {
  console.error(`cần Node ${NODE}, đang chạy ${process.version}`);
  process.exit(1);
}
net.Socket.prototype.connect = () => {
  throw new Error('p-co-mac-dinh: probe không được mở kết nối mạng');
};
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
req('@nestjs/common').Logger.overrideLogger(false);
const { FeatureFlagsService } = req(path.join(NEST_BACKEND, 'dist/core/feature-flags/feature-flags.service.js'));

const co = [];
await new FeatureFlagsService({ upsertSeed: async (s) => void co.push(s) }, {}, {}, {}).onModuleInit();
if (co.length === 0) {
  console.error('p-co-mac-dinh: onModuleInit không gieo cờ nào');
  process.exit(1);
}
const dau = { node: NODE, script: 'scripts/probe/p-co-mac-dinh.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' };
process.stdout.write(`${JSON.stringify({ _dau: dau, co }, null, 2)}\n`);

#!/usr/bin/env node
// scripts/probe/p-msgpack.mjs — kỳ vọng mã hoá của notepack.io mà @socket.io/redis-adapter
// 8.3.0 của Nest dùng, cho internal/platform/realtime (SP5 lát 2).
//
//   node scripts/probe/p-msgpack.mjs > internal/platform/realtime/testdata/msgpack.jsonl
//
// Mỗi dòng: {"loai","gt" (số dạng chuỗi) | "n" (cỡ), "dai", "sha256"}.
import crypto from 'node:crypto';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(NEST_BACKEND + '/package.json');
const msgpack = createRequire(req.resolve('@socket.io/redis-adapter'))('notepack.io');
const ghi = (moTa, gt) => {
  const b = msgpack.encode(gt);
  console.log(JSON.stringify({ ...moTa, dai: b.length, sha256: crypto.createHash('sha256').update(b).digest('hex') }));
};
for (const n of [-2147483649, -2147483648, -32769, -32768, -129, -128, -33, -32, -1, 0, 1, 127, 128, 255, 256, 65535, 65536, 4294967295, 4294967296, 9007199254740991,
  1.5, -0.25, 0.1, NaN, Infinity, -Infinity]) ghi({ loai: 'so', gt: String(n) }, n);
for (const n of [0, 1, 31, 32, 255, 256, 65535, 65536]) ghi({ loai: 'chuoi', n }, 'a'.repeat(n));
ghi({ loai: 'chuoiViet', n: 1 }, 'Đến lượt bạn! 😀');
for (const n of [0, 1, 15, 16, 65535, 65536]) ghi({ loai: 'mang', n }, Array.from({ length: n }, () => 7));
for (const n of [0, 1, 15, 16, 300]) ghi({ loai: 'doi', n }, Object.fromEntries(Array.from({ length: n }, (_, i) => ['k' + i, i])));
for (const ms of [0, 1, 999, 1000, 1794625445678, 1794625445000, 4294967295000, 4294967295999, 4294967296000, 17179869183999, 17179869184000, 17179869184001, 253402300799999, -1, -1000, -62135596800000, -1794625445678]) ghi({ loai: 'ngay', gt: String(ms) }, new Date(ms));
ghi({ loai: 'dung' }, true);
ghi({ loai: 'sai' }, false);
ghi({ loai: 'null' }, null);

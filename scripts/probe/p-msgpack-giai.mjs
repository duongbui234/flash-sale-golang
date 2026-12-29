#!/usr/bin/env node
// scripts/probe/p-msgpack-giai.mjs — kỳ vọng GIẢI MÃ của notepack.io mà @socket.io/redis-adapter
// 8.3.0 của Nest dùng, cho internal/platform/realtime (SP6 lát 3).
//
//   node scripts/probe/p-msgpack-giai.mjs > internal/platform/realtime/testdata/giaima.jsonl
//
// Mỗi dòng {"ten","hex","json"}: json = JSON.stringify([decode(hex)]), tức đúng chữ mà
// socket.io-parser gửi cho client. Bọc mảng để undefined cũng ra chữ (null).
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(NEST_BACKEND + '/package.json');
const msgpack = createRequire(req.resolve('@socket.io/redis-adapter'))('notepack.io');
const ghi = (ten, b) => console.log(JSON.stringify({ ten, hex: Buffer.from(b).toString('hex'), json: JSON.stringify([msgpack.decode(Buffer.from(b))]) }));
const ma = (ten, gt) => ghi(ten, msgpack.encode(gt));
const tho = (ten, hex) => ghi(ten, Buffer.from(hex.replace(/ /g, ''), 'hex'));

for (const n of [-9007199254740991, -4294967296, -2147483649, -2147483648, -32769, -32768, -129, -128, -33, -32, -1, 0, -0, 1, 127, 128, 255, 256, 65535, 65536,
  4294967295, 4294967296, 9007199254740991, 1.5, -0.25, 0.1, 1e21, 1e-7, 123456789012345680000, NaN, Infinity, -Infinity]) ma('so ' + n, n);
tho('float32', 'ca 3fc00000');
tho('uint64 quá 2^53', 'cf ffffffffffffffff');
tho('int64 âm', 'd3 8000000000000000');
for (const s of ['', 'a', 'a'.repeat(31), 'a'.repeat(32), 'a'.repeat(256), 'Đến lượt bạn! 😀', '<a href="x">&\\</a>', '\u2028\u2029\u0000\b\f\n\r\t\u001f\u007f']) ma('chuỗi ' + s.length, s);
tho('chuỗi, cỡ 32 bit', 'db 00000003 616263');
tho('mảng, cỡ 32 bit', 'dd 00000002 01 a162');
tho('object, cỡ 32 bit', 'df 00000001 a161 c3');
for (const n of [0, 1, 15, 16]) ma('mảng ' + n, Array.from({ length: n }, (_, i) => i % 5));
for (const n of [0, 1, 15, 16, 300]) ma('object ' + n, Object.fromEntries(Array.from({ length: n }, (_, i) => ['k' + i, i])));
ma('null, bool', [null, true, false]);
ma('undefined trong mảng', [undefined, 1]);
ma('undefined trong object', { a: undefined, b: 1 });
for (const d of [0, 1, 999, 1000, 1766707200123, 4294967295000, 4294967296000, 17179869184000, 253402300799999, 253402300800000, -1, -1000, -62167219200001, NaN]) ma('Date ' + d, new Date(d));
tho('Date kiểu cũ (ext 0, 8 byte)', 'd7 00 0000019b5f0c3c7b');
tho('Date kiểu cũ, trước 1970', 'd7 00 ffffffffffffffff');
tho('undefined kiểu cũ', 'd4 00 00');
ma('notification:new', ['WHLSXf', { type: 2, data: ['notification:new', { id: '01900000-0000-7000-8000-000000000001', userId: 'u1', type: 'ORDER_SHIPPED', title: 'Đơn hàng <A&B>', message: 'đang giao',
  metadata: { orderId: 'o1', total: 99000.5 }, isRead: false, readAt: null, createdAt: new Date(1766707200123) }], nsp: '/notifications' }, { rooms: ['user:u1'], except: [], flags: {} }]);

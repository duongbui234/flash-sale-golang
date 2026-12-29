#!/usr/bin/env node
// scripts/probe/p-socket-adapter.mjs — gói mà @socket.io/redis-adapter 8.3.0 thật PUBLISH, cho
// internal/platform/realtime/cau.go (SP6 lát 3). Không cần Redis: pubClient giả chỉ ghi lại.
//
//   node scripts/probe/p-socket-adapter.mjs > internal/platform/realtime/testdata/adapter.jsonl
//
// Mỗi dòng {"ten","kenh","goi" (base64),"khung" (chuỗi client nhận; vắng với yêu cầu)}.
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(NEST_BACKEND + '/package.json');
const { Server } = req('socket.io');
const { createAdapter } = req('@socket.io/redis-adapter');
const { Encoder } = createRequire(req.resolve('socket.io'))('socket.io-parser');

let ghi = [];
const pub = { publish: (kenh, goi) => { ghi.push([kenh, Buffer.from(goi).toString('base64')]); return Promise.resolve(0); }, on() {}, listenerCount: () => 2 };
const sub = { psubscribe() {}, subscribe() {}, on() {}, listenerCount: () => 2 };
const io = new Server({ adapter: createAdapter(pub, sub) });
const fs = io.of('/flash-sale'), tb = io.of('/notifications');
const in1 = (ten, nsp, f, data) => {
  ghi = [];
  f();
  if (ghi.length !== 1) throw new Error(`${ten}: ${ghi.length} gói`);
  const khung = data && '4' + new Encoder().encode({ type: 2, nsp, data })[0];
  console.log(JSON.stringify({ ten, kenh: ghi[0][0], goi: ghi[0][1], ...(khung ? { khung } : {}) }));
};
const ngay = new Date(Date.UTC(2026, 11, 30, 1, 2, 3, 45));
const phat = (ten, ns, dich, ...data) => in1(ten, ns.name, () => dich.emit(...data), data);
phat('mot-phong', fs, fs.to('user:a'), 'checkout_ready', { campaignId: 'c1', expiresInSeconds: 300, message: 'Đến lượt bạn! 🎉' });
phat('nhieu-phong', fs, fs.to('user:a').to('user:b'), 'x', 1);
phat('except', fs, fs.to(['user:a', 'user:b']).except('session:s1'), 'x', 2);
phat('khong-phong', fs, fs, 'x', 3);
phat('khong-phong-except', fs, fs.except('user:b'), 'x', 4);
phat('phong-la', fs, fs.to('user:khong-co'), 'x', 5);
phat('ngay', tb, tb.to('user:a'), 'notification', { id: 'n1', title: 'Đơn "mới"', readAt: null, bo: undefined, createdAt: ngay, meta: { ds: [1, 2.5, -3, ngay, undefined] } });
phat('khong-du-lieu', fs, fs.to('user:a'), 'x');
phat('nhieu-tham-so', fs, fs.volatile.compress(false).to('user:a'), 'x', 1, 'hai', [null, true]);
in1('ngat-dong-het', '/flash-sale', () => fs.in('session:s1').disconnectSockets(true));
in1('ngat-mot-nsp', '/flash-sale', () => fs.in('session:s1').disconnectSockets());
in1('ngat-except', '/flash-sale', () => fs.in(['user:a', 'user:b']).except('session:s1').disconnectSockets(true));
in1('vao-phong', '/flash-sale', () => fs.in('user:a').socketsJoin('phong-moi'));
in1('roi-phong', '/flash-sale', () => fs.in('user:a').socketsLeave('user:a'));
in1('su-kien-may-chu', '/flash-sale', () => fs.serverSideEmit('x', 1));
process.exit(0);

#!/usr/bin/env node
// scripts/probe/p-socket-ngat.mjs
//
// R1 (Nest 475ac71, commit 4c6c34b): request ngắt socket mà Go gửi lên Redis
// (internal/platform/realtime) có ngắt được socket của một pod Socket.IO THẬT
// không? Dựng một "pod": socket.io 4.8.4 + @socket.io/redis-adapter 8.3.0 +
// node-redis 4 của node_modules repo Nest (như RedisIoAdapter: createAdapter
// không opts), hai namespace /notifications và /flash-sale như hai gateway;
// lúc connect, socket vào room `session:<sid>` (sid lấy từ query phien —
// không phải sid: engine.io dùng tên đó cho id phiên của nó) như
// gateway. Client là WebSocket có sẵn của Node nói giao thức engine.io v4 /
// socket.io v5 (repo Nest không có socket.io-client):
//   - socket A ở /notifications, phòng session:<SID_NGAT>;
//   - socket B ở /flash-sale, phòng session:<SID_NGAT>;
//   - socket C ở /notifications, phòng session:<SID_KHAC> (đối chứng).
// In {"sanSang":true} khi cả ba đã vào namespace, rồi chờ: A và B phải bị
// ngắt (gói "41" rồi đóng kết nối, close = true), C phải còn. In một dòng
// {"A":…,"B":…,"C":…} (true = bị ngắt) và thoát 0 nếu đúng kỳ vọng, 1 nếu
// không, sau tối đa 10 s.
//
// Chạy: NEST_BACKEND=… REDIS_HOST=localhost node scripts/probe/p-socket-ngat.mjs <SID_NGAT> <SID_KHAC>
// (internal/platform/realtime TestNgatPhien_PodSocketIOThat chạy nó.) Không
// chạm repo Nest, không ghi gì.
'use strict';

import http from 'node:http';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { Server } = req('socket.io');
const { createAdapter } = req('@socket.io/redis-adapter');
const { createClient } = req('redis');

const [SID_NGAT, SID_KHAC] = process.argv.slice(2);
if (!SID_NGAT || !SID_KHAC) {
  console.error('cần <SID_NGAT> <SID_KHAC>');
  process.exit(2);
}
const pub = createClient({ url: `redis://${process.env.REDIS_HOST ?? 'localhost'}:${process.env.REDIS_PORT ?? 6379}` });
const sub = pub.duplicate();
await Promise.all([pub.connect(), sub.connect()]);

const srv = http.createServer();
const io = new Server(srv, { adapter: createAdapter(pub, sub) });
for (const nsp of ['/notifications', '/flash-sale']) {
  io.of(nsp).on('connection', (s) => s.join(`session:${s.handshake.query.phien}`));
}
await new Promise((ok) => srv.listen(0, '127.0.0.1', ok));
const cong = srv.address().port;

function moSocket(nsp, sid) {
  return new Promise((ok, loi) => {
    const ws = new WebSocket(`ws://127.0.0.1:${cong}/socket.io/?EIO=4&transport=websocket&phien=${encodeURIComponent(sid)}`);
    const st = { ngat: false, vao: false, ws };
    ws.onmessage = (e) => {
      const m = String(e.data);
      if (m.startsWith('0')) ws.send(`40${nsp},`); // open của engine.io ⇒ CONNECT namespace
      else if (m === '2') ws.send('3'); // ping ⇒ pong
      else if (m.startsWith(`40${nsp},`)) {
        st.vao = true;
        ok(st);
      } else if (m.startsWith(`41${nsp},`)) st.ngat = true;
    };
    ws.onclose = () => {
      st.ngat = true;
    };
    ws.onerror = (e) => loi(new Error(String(e.message ?? e)));
  });
}
const A = await moSocket('/notifications', SID_NGAT);
const B = await moSocket('/flash-sale', SID_NGAT);
const C = await moSocket('/notifications', SID_KHAC);
// Adapter đã subscribe kênh request lúc dựng namespace (trước connect).
console.log(JSON.stringify({ sanSang: true }));

const han = Date.now() + 10_000;
while (Date.now() < han && !(A.ngat && B.ngat)) await new Promise((r) => setTimeout(r, 50));
await new Promise((r) => setTimeout(r, 300)); // C có bị ngắt nhầm không
const kq = { A: A.ngat, B: B.ngat, C: C.ngat };
console.log(JSON.stringify(kq));
for (const s of [A, B, C]) s.ws.close();
io.close();
await Promise.allSettled([pub.quit(), sub.quit()]);
process.exit(kq.A && kq.B && !kq.C ? 0 : 1);

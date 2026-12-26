#!/usr/bin/env node
// scripts/probe/p-socket-flash.mjs — một pod Nest tối thiểu với FlashSaleGateway,
// SocketAuthService, RealtimeSessionRegistry và RedisIoAdapter THẬT của dist, cùng ba tab
// socket.io-client của frontend nối vào. Dùng bởi TestSocketSong (cmd/api, SP5 lát 2): Go phát
// sự kiện, script in ra tab nào nhận được gì.
//
// REDIS_HOST, REDIS_PORT phải là Redis TẠM: adapter dùng kênh thật "socket.io…" và Pub/Sub
// không theo DB, nên trên Redis của dev gói sẽ tới cả pod Nest của dev.
//
// In {"sanSang":true}, chờ dòng "xong" trên stdin, rồi in {"nhan": {tab: [[tên, dữ liệu]…]}}.
//   a1, a2: hai tab của user A; b1: user B. a1 và b1 vào phòng chiến dịch CD.
'use strict';

import { createRequire } from 'node:module';
import readline from 'node:readline';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(NEST_BACKEND + '/package.json');
const reqFE = createRequire(NEST_BACKEND + '/../frontend/package.json');
req('reflect-metadata');
const dist = (f) => req('./dist/' + f);
const { Module } = req('@nestjs/common');
const { NestFactory } = req('@nestjs/core');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const Redis = req('ioredis').default ?? req('ioredis');
const { io } = reqFE('socket.io-client');
const { FlashSaleGateway } = dist('modules/flash-sale/realtime/flash-sale.gateway.js');
const { SocketAuthService } = dist('core/realtime/socket-auth.service.js');
const { RealtimeSessionRegistry } = dist('core/realtime/realtime-session.registry.js');
const { RedisIoAdapter } = dist('core/realtime/redis-io-adapter.js');
const { RedisService } = dist('core/cache/redis.service.js');

const [A, B, CD] = [process.env.USER_A, process.env.USER_B, process.env.CD];
if (!A || !B || !CD || !process.env.REDIS_PORT || process.env.REDIS_PORT === '6379') {
  console.error('p-socket-flash: thiếu USER_A, USER_B, CD, hay REDIS_PORT không phải Redis tạm');
  process.exit(2);
}
const redis = new Redis({ host: process.env.REDIS_HOST, port: Number(process.env.REDIS_PORT) });
const jwt = new JwtService({ secret: 'thu' });
const env = { REDIS_HOST: process.env.REDIS_HOST, REDIS_PORT: Number(process.env.REDIS_PORT), FRONTEND_URL: 'http://localhost:3000' };
const config = { get: (k) => env[k], getOrThrow: (k) => env[k] };

class ThuModule {}
Reflect.decorate([Module({
  providers: [FlashSaleGateway, SocketAuthService, RealtimeSessionRegistry, { provide: JwtService, useValue: jwt },
    { provide: RedisService, useValue: { getClient: () => redis } }, { provide: ConfigService, useValue: config }],
})], ThuModule);

const app = await NestFactory.create(ThuModule, { logger: false });
const adapter = new RedisIoAdapter(app);
await adapter.connectToRedis();
app.useWebSocketAdapter(adapter);
await app.listen(0, '127.0.0.1');
const cong = app.getHttpServer().address().port;

const nhan = {};
const tabs = {};
for (const [ten, user] of [['a1', A], ['a2', A], ['b1', B]]) {
  const sid = 'sid-' + ten;
  await redis.set('session:' + sid, '1', 'EX', 60);
  nhan[ten] = [];
  const s = io(`http://127.0.0.1:${cong}/flash-sale`, { transports: ['websocket'], auth: { token: jwt.sign({ sub: user, sid, tokenType: 'access' }, { expiresIn: 60 }) } });
  s.onAny((e, d) => nhan[ten].push([e, d]));
  await new Promise((ok, loi) => { s.on('connect', ok); s.on('connect_error', loi); });
  tabs[ten] = s;
}
await new Promise((r) => setTimeout(r, 200)); // handleConnection vào phòng user sau khi kiểm phiên
for (const t of ['a1', 'b1']) await new Promise((r) => { tabs[t].once('subscribed', r); tabs[t].emit('subscribe_campaign', { campaignId: CD }); });
for (const t of Object.keys(nhan)) nhan[t].length = 0;
console.log(JSON.stringify({ sanSang: true }));

for await (const dong of readline.createInterface({ input: process.stdin })) if (dong === 'xong') break;
await new Promise((r) => setTimeout(r, 400));
console.log(JSON.stringify({ nhan }));
process.exit(0);

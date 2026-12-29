#!/usr/bin/env node
// scripts/probe/p-socket-pod.mjs — một pod Nest tối thiểu: hai gateway, SocketAuthService,
// RealtimeSessionRegistry và RedisIoAdapter THẬT của dist. TestKichBanSocket (cmd/api, SP6 lát 3)
// dùng nó làm máy chủ socket bên Nest và làm bên phát sự kiện.
//
// REDIS_HOST, REDIS_PORT phải là Redis TẠM: adapter dùng kênh thật "socket.io…", Pub/Sub không
// theo DB, nên trên Redis của dev gói thử sẽ tới client thật.
//
// In {"cong": <cổng>}, rồi mỗi dòng stdin là một lệnh, làm xong in {"xong": true}:
//   {"phat": "checkout_ready"|…, "user", "cd", "duLieu"}    {"ngat": "<sid>"}
import { createRequire } from 'node:module';
import readline from 'node:readline';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
if (!process.env.JWT_SECRET || !process.env.REDIS_PORT || process.env.REDIS_PORT === '6379') {
  console.error('p-socket-pod: thiếu JWT_SECRET, hay REDIS_PORT không phải Redis tạm');
  process.exit(2);
}
const req = createRequire(NEST_BACKEND + '/package.json');
req('reflect-metadata');
const dist = (f) => req('./dist/' + f);
const { Module } = req('@nestjs/common');
const { NestFactory } = req('@nestjs/core');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const Redis = req('ioredis').default ?? req('ioredis');
const { FlashSaleGateway } = dist('modules/flash-sale/realtime/flash-sale.gateway.js');
const { NotificationGateway } = dist('modules/notification/realtime/notification.gateway.js');
const { SocketDispatcher } = dist('modules/notification/dispatchers/socket.dispatcher.js');
const { SocketAuthService } = dist('core/realtime/socket-auth.service.js');
const { RealtimeSessionRegistry } = dist('core/realtime/realtime-session.registry.js');
const { RedisIoAdapter } = dist('core/realtime/redis-io-adapter.js');
const { RedisService } = dist('core/cache/redis.service.js');

const env = { REDIS_HOST: process.env.REDIS_HOST, REDIS_PORT: Number(process.env.REDIS_PORT), FRONTEND_URL: 'http://localhost:3000' };
const redis = new Redis({ host: env.REDIS_HOST, port: env.REDIS_PORT });
class PodModule {}
Reflect.decorate([Module({
  providers: [FlashSaleGateway, NotificationGateway, SocketDispatcher, SocketAuthService, RealtimeSessionRegistry,
    { provide: JwtService, useValue: new JwtService({ secret: process.env.JWT_SECRET }) },
    { provide: RedisService, useValue: { getClient: () => redis } },
    { provide: ConfigService, useValue: { get: (k) => env[k], getOrThrow: (k) => env[k] } }],
})], PodModule);

const app = await NestFactory.create(PodModule, { logger: false });
app.enableCors({ origin: env.FRONTEND_URL, credentials: true });
const adapter = new RedisIoAdapter(app);
await adapter.connectToRedis();
app.useWebSocketAdapter(adapter);
await app.listen(0, '127.0.0.1');

const fs = app.get(FlashSaleGateway), tb = app.get(SocketDispatcher), phien = app.get(RealtimeSessionRegistry);
const phat = {
  stock_update: (l) => fs.broadcastStockUpdate(l.cd, l.duLieu.stocks),
  queue_position: (l) => fs.broadcastQueueUpdate(l.cd, l.duLieu),
  campaign_ended: (l) => fs.broadcastCampaignEnded(l.cd),
  checkout_ready: (l) => fs.notifyCheckoutReady(l.user, l.duLieu),
  order_result: (l) => fs.notifyOrderResult(l.user, l.duLieu),
  // createdAt là Date như Prisma trả về; adapter gửi nó bằng kiểu ngày của MessagePack.
  'notification:new': (l) => tb.sendNew(l.user, { ...l.duLieu, createdAt: new Date() }),
  'notification:unread-count': (l) => tb.sendUnreadCount(l.user, l.duLieu.count),
  'notification:read': (l) => tb.sendRead(l.user, l.duLieu.id),
};
console.log(JSON.stringify({ cong: app.getHttpServer().address().port }));
for await (const dong of readline.createInterface({ input: process.stdin })) {
  const l = JSON.parse(dong);
  if (l.ngat) phien.disconnectSession(l.ngat);
  else phat[l.phat](l);
  console.log(JSON.stringify({ xong: true }));
}
process.exit(0);

#!/usr/bin/env node
// scripts/vong-thong-bao-6l2.mjs — thử thông báo và email của SP6 lát 2 bằng binary Go thật
// trên STACK TẠM (Postgres, Redis, RabbitMQ của test, mailpit tự mở). Không chạm dev: gặp cổng
// hay container của dev thì thoát.
//
//   doi    năm đơn đi hết vòng đời qua HTTP: đơn thường, đơn huỷ, đơn hoàn tiền, đơn flash sale,
//          đơn quá hạn. Từng người nhận đúng tập thông báo, email, tin socket, mỗi thứ một lần;
//          rồi đọc và đánh dấu qua sáu route. Dưới 90 giây (chờ cron order-expiry).
//   kill   300 sự kiện, kill -9 sáu lần lúc đang ghi thông báo; phát lại cả 300 rồi kill thêm ba
//          lần lúc đang gửi thư: không mất, không lặp dòng nào. Khoảng 25 giây.
//   smtp   mailpit tắt 60 giây rồi sống lại ⇒ thư tới đủ; tắt quá 75 giây ⇒ FAILED, còn html;
//          gửi lại tay bằng câu SQL của runbook. Khoảng 110 giây.
//
// doi và kill dùng chung hàng đợi nên chạy lần lượt; smtp chạy cùng lúc với chúng được.
//
// Env: như test tích hợp (DATABASE_URL, REDIS_*, RABBITMQ_*, RABBITMQ_MGMT_URL,
// RABBITMQ_TEST_XOA_SACH=1 vì script xoá mọi hàng đợi của broker), NEST_BACKEND (pg, amqplib,
// socket.io), FRONTEND (thư mục có socket.io-client), API_BIN (binary dựng sẵn; không có thì tự
// dựng vào thư mục tạm). GIU=1 để lại database, log và mailpit.
//
// Thoát 0 khi mọi bước đạt, 1 khi có bước trượt, 2 khi sai tham số hay chưa đủ điều kiện.
import { execFileSync, spawn } from 'node:child_process';
import { randomBytes, randomUUID } from 'node:crypto';
import { mkdtempSync, openSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const e = process.env;
const GOC = new URL('..', import.meta.url).pathname;
const CONG = { doi: 25210, kill: 25220, smtp: 25230 }; // api; +2 SMTP, +3 API mailpit, +4 socket
const CONG_DEV = [1025, 5432, 5672, 6379, 6432, 8000, 8010, 8025, 8100, 8180, 9000, 9200, 15672];
const che = process.argv[2];
const dungLai = (s) => { console.error(s); process.exit(2); };

if (!Object.hasOwn(CONG, che ?? '')) dungLai('cần: doi | kill | smtp');
for (const k of ['DATABASE_URL', 'REDIS_HOST', 'REDIS_PORT', 'RABBITMQ_HOST', 'RABBITMQ_PORT', 'RABBITMQ_USER', 'RABBITMQ_PASS', 'RABBITMQ_MGMT_URL', 'NEST_BACKEND'])
  if (!e[k]) dungLai(`thiếu ${k}`);
if (e.RABBITMQ_TEST_XOA_SACH !== '1') dungLai('cần RABBITMQ_TEST_XOA_SACH=1: script xoá mọi hàng đợi của broker');
const pgURL = new URL(e.DATABASE_URL), mgmt = new URL(e.RABBITMQ_MGMT_URL);
for (const [ten, may, cong] of [['Postgres', pgURL.hostname, pgURL.port || 5432], ['Redis', e.REDIS_HOST, e.REDIS_PORT], ['RabbitMQ', e.RABBITMQ_HOST, e.RABBITMQ_PORT], ['RabbitMQ quản trị', mgmt.hostname, mgmt.port || 15672]])
  if (!['127.0.0.1', 'localhost'].includes(may) || CONG_DEV.includes(Number(cong))) dungLai(`${ten} ${may}:${cong} không phải stack tạm`);

const req = createRequire(join(e.NEST_BACKEND, 'package.json'));
const pg = req('pg'), amqp = req('amqplib');
const TAM = mkdtempSync(join(tmpdir(), `vong6l2-${che}-`));
const LOG = join(TAM, 'api.log'), DB = `vong6l2_${che}`, MAILPIT = `sp6t2-vong-${che}`;
const [C_API, C_SMTP, C_THU, C_IO] = [0, 2, 3, 4].map((n) => CONG[che] + n);
const FE = 'http://trang-web.test', MIEN = `${che}-${randomBytes(3).toString('hex')}.test`;

// ── Báo kết quả ─────────────────────────────────────────────────────────────

let truot = 0;
const batDau = Date.now();
const doi = (ten, dung, ct = '') => { truot += !dung; console.log(`${((Date.now() - batDau) / 1000).toFixed(1).padStart(6)} ${dung ? 'ĐẠT  ' : 'TRƯỢT'} ${ten}${ct === '' ? '' : ': ' + ct}`); return dung; };
const ngu = (ms) => new Promise((r) => setTimeout(r, ms));
/** Hỏi lại tới khi f() ra giá trị thật; hết giờ thì dừng cả vòng. */
async function cho(ten, giay, f, nhip = 200) {
  const t0 = Date.now();
  for (;;) {
    const v = await f();
    if (v) return v;
    if (Date.now() - t0 > giay * 1000) { doi(ten, false, `hết ${giay} s`); throw new Error('dừng ở: ' + ten); }
    await ngu(nhip);
  }
}
/** So hai danh sách không kể thứ tự; lệch thì in phần thiếu và phần thừa. */
function soTap(ten, co, muon) {
  const a = co.map((x) => JSON.stringify(x)).sort(), b = muon.map((x) => JSON.stringify(x)).sort();
  const thua = [...a], thieu = b.filter((x) => { const i = thua.indexOf(x); if (i >= 0) thua.splice(i, 1); return i < 0; });
  return doi(ten, !thieu.length && !thua.length, `${co.length}/${muon.length}${thieu.length ? `\n         thiếu ${thieu.slice(0, 4).join('\n               ')}` : ''}${thua.length ? `\n         thừa  ${thua.slice(0, 4).join('\n               ')}` : ''}`);
}

// ── Hạ tầng tạm ─────────────────────────────────────────────────────────────

let db, api, dungApi = false;
const sql = async (cau, ts) => (await db.query(cau, ts)).rows;
const so = async (cau, ts) => Number(Object.values((await sql(cau, ts))[0])[0]);

async function moDB() {
  const goc = new pg.Client({ connectionString: e.DATABASE_URL });
  await goc.connect();
  await goc.query(`DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`);
  await goc.query(`CREATE DATABASE ${DB} TEMPLATE template0`);
  await goc.end();
  pgURL.pathname = '/' + DB;
  db = new pg.Pool({ connectionString: pgURL.href, max: 4 });
  await db.query(readFileSync(join(GOC, 'db/schema.sql'), 'utf8'));
  await db.query('RESET ALL');
  await db.query(readFileSync(join(GOC, 'test/testdb/seed/rbac.sql'), 'utf8'));
  await db.end(); // bỏ search_path hai file trên đặt cho phiên
  db = new pg.Pool({ connectionString: pgURL.href, max: 4, options: '-c timezone=UTC' });
}
async function xoaDB() {
  await db?.end().catch(() => {});
  const goc = new pg.Client({ connectionString: e.DATABASE_URL });
  await goc.connect();
  await goc.query(`DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`);
  await goc.end();
}

const docker = (...a) => execFileSync('docker', a, { encoding: 'utf8', timeout: 30_000, stdio: ['ignore', 'pipe', 'pipe'] }).trim();
const mailpit = async (duong) => (await fetch(`http://127.0.0.1:${C_THU}/api/v1/${duong}`, { signal: AbortSignal.timeout(5000) })).json();
const mailpitSong = () => cho('mailpit trả lời', 15, () => mailpit('info').then(() => true, () => false));
async function moMailpit() {
  try { docker('rm', '-f', MAILPIT); } catch { /* chưa có */ }
  docker('run', '-d', '--name', MAILPIT, '-p', `127.0.0.1:${C_SMTP}:1025`, '-p', `127.0.0.1:${C_THU}:8025`, 'axllent/mailpit', '--max', '0');
  await mailpitSong();
}
const cacThu = async () => (await mailpit('messages?limit=5000')).messages.map((m) => ({ id: m.ID, mid: m.MessageID, toi: m.To[0].Address, tieuDe: m.Subject }));

const mgmtGoi = (duong, method = 'GET') => fetch(new URL('/api/' + duong, mgmt), { method, headers: { Authorization: 'Basic ' + Buffer.from(`${e.RABBITMQ_USER}:${e.RABBITMQ_PASS}`).toString('base64') } });
const hangDoi = async () => (await (await mgmtGoi('queues/%2F')).json()).map((q) => q.name);
async function xoaHangDoi() { for (const q of await hangDoi()) await mgmtGoi(`queues/%2F/${encodeURIComponent(q)}`, 'DELETE'); }
/** Tên và số tin của mọi hàng đợi còn tin. Hỏi qua AMQP: số của trang quản trị trễ vài giây. */
async function hangConTin() {
  const c = await amqp.connect({ hostname: e.RABBITMQ_HOST, port: Number(e.RABBITMQ_PORT), username: e.RABBITMQ_USER, password: e.RABBITMQ_PASS });
  try {
    const ch = await c.createChannel(), ra = [];
    for (const q of await hangDoi()) { const n = (await ch.checkQueue(q)).messageCount; if (n) ra.push(`${q} ${n}`); }
    return ra;
  } finally { await c.close(); }
}
const kiemHangRong = async (ten) => { const con = await hangConTin(); doi(ten, con.length === 0, con.join(', ')); };

const BIN = e.API_BIN ?? join(TAM, 'api');
function dungBin() {
  if (!e.API_BIN) execFileSync('nice', ['go', 'build', '-o', BIN, './cmd/api'], { cwd: GOC, stdio: 'inherit' });
}
async function moApi(workers) {
  const bi = () => randomBytes(24).toString('hex');
  const env = { PATH: e.PATH, HOME: TAM, TZ: 'UTC', NODE_ENV: 'development', PORT: String(C_API), FRONTEND_URL: FE, DATABASE_URL: pgURL.href, DIRECT_URL: pgURL.href,
    JWT_SECRET: bi(), JWT_REFRESH_SECRET: bi(), SHADOW_MIRROR_SECRET: bi(), REDIS_HOST: e.REDIS_HOST, REDIS_PORT: e.REDIS_PORT, REDIS_PASSWORD: e.REDIS_PASSWORD ?? '', REDIS_DB: '14',
    RABBITMQ_HOST: e.RABBITMQ_HOST, RABBITMQ_PORT: e.RABBITMQ_PORT, RABBITMQ_USER: e.RABBITMQ_USER, RABBITMQ_PASS: e.RABBITMQ_PASS, ELASTICSEARCH_NODE: 'http://127.0.0.1:9',
    BCRYPT_ROUNDS: '10', MOCK_PAYMENT_DELAY_MS: '200', RATE_LIMIT_MAX: '100000', THROTTLER_LOGIN_CAP: '1000', THROTTLER_CHECKOUT_CAP: '1000',
    FEATURE_FLAGS_PUBSUB_CHANNEL: `feature-flags:${DB}`, SMTP_HOST: '127.0.0.1', SMTP_PORT: String(C_SMTP), MAIL_FROM: 'FlashSale <no-reply@flash-sale.test>', GO_WORKERS_ON: workers };
  const log = openSync(LOG, 'a');
  dungApi = false;
  const p = (api = spawn(BIN, { cwd: TAM, env, stdio: ['ignore', log, log] }));
  p.on('exit', (ma, tin) => { p.het = true; if (!dungApi) console.log(`       api tự thoát (${ma ?? tin}), log ${LOG}`); });
  await cho('api sống', 20, async () => { if (p.het) throw new Error('api không boot, xem ' + LOG); return fetch(`http://127.0.0.1:${C_API}/api/v1/health/live`).then((r) => r.ok, () => false); }, 50);
}
/** Tắt và chờ process mất hẳn. SIGKILL là tắt đột ngột, SIGTERM là tắt êm. */
async function tatApi(tin) {
  if (!api || api.het) return;
  dungApi = true;
  api.kill(tin);
  await cho(`api tắt bằng ${tin}`, 40, () => api.het, 10);
}

// ── Dữ liệu chung ───────────────────────────────────────────────────────────

const SHOP = randomUUID(), SP = randomUUID(), SKU = randomUUID(), SKU_FS = randomUUID(), CD = randomUUID();
async function seedHang(ban) {
  await sql(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'Shop thử', now())`, [SHOP, ban]);
  await sql(`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ($1, $2, 'Áo thử', 'ao-thu', now())`, [SP, SHOP]);
  await sql(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes) VALUES ($1, $3, 'S1', 1250000, 1500000, '{}'), ($2, $3, 'S2', 900000, 900000, '{}')`, [SKU, SKU_FS, SP]);
  await sql(`INSERT INTO catalog.inventories (id, sku_id, total_stock, updated_at) VALUES ($1, $2, 100, now())`, [randomUUID(), SKU]);
  // Suất mua là hàng đã giữ sẵn trong kho: reserved_stock phải đủ cho mười suất.
  await sql(`INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, updated_at) VALUES ($1, $2, 100, 10, true, 50, 10, now())`, [randomUUID(), SKU_FS]);
}
const tien = (n) => Number(n).toLocaleString('vi-VN') + ' ₫'; // helper formatVnd của Nest

// ── HTTP ────────────────────────────────────────────────────────────────────

const loi5xx = [];
let soNguoi = 0;
class Nguoi {
  constructor(ten) { this.ten = ten; this.email = `${ten}@${MIEN}`; this.xff = `10.150.8.${20 + soNguoi++}`; this.cookie = new Map(); this.nhan = []; }
  async gui(method, path, than, khoa) {
    const h = { 'User-Agent': 'vong-thong-bao-6l2', 'X-Forwarded-For': this.xff }; // hạn mức đăng nhập tính theo IP
    if (this.token) h.Authorization = 'Bearer ' + this.token;
    if (this.cookie.size) h.Cookie = [...this.cookie].map(([k, v]) => `${k}=${v}`).join('; ');
    if (this.cookie.has('XSRF-TOKEN')) h['X-XSRF-TOKEN'] = decodeURIComponent(this.cookie.get('XSRF-TOKEN'));
    if (khoa) h['Idempotency-Key'] = khoa;
    if (than) h['Content-Type'] = 'application/json';
    const r = await fetch(`http://127.0.0.1:${C_API}/api/v1${path}`, { method, headers: h, body: than && JSON.stringify(than), signal: AbortSignal.timeout(30_000) });
    if (r.status >= 500) loi5xx.push(`${method} ${path} ${r.status}`);
    for (const c of r.headers.getSetCookie()) { const [k, ...v] = c.split(';')[0].split('='); this.cookie.set(k, v.join('=')); }
    const s = await r.text();
    let j = null;
    try { j = JSON.parse(s); } catch { /* không phải JSON */ }
    return { st: r.status, d: j?.data, loi: s.slice(0, 200) };
  }
  /** Gửi và đòi 2xx; không được thì dừng cả vòng. */
  async lam(ten, method, path, than, khoa) {
    const r = await this.gui(method, path, than, khoa);
    if (r.st < 200 || r.st > 299) { doi(`${this.ten}: ${ten}`, false, `${r.st} ${r.loi}`); throw new Error('dừng ở: ' + ten); }
    return r.d;
  }
  async dangKy(vai) {
    const mk = { email: this.email, password: 'MatKhau123' };
    await this.lam('đăng ký', 'POST', '/auth/register', { ...mk, name: this.ten });
    this.id = (await sql('SELECT id FROM iam.users WHERE email = $1', [this.email]))[0].id;
    if (vai) await sql('UPDATE iam.users SET role = $2 WHERE id = $1', [this.id, vai]);
    this.token = (await this.lam('đăng nhập', 'POST', '/auth/login', mk)).accessToken;
    return this;
  }
}

// ── doi ─────────────────────────────────────────────────────────────────────

/** Máy chủ Socket.IO như pod realtime: nhận PUBLISH của Go qua redis-adapter, phát tới client. */
async function moSocket(ds) {
  const { createClient } = req('redis'), { createAdapter } = req('@socket.io/redis-adapter'), { Server } = req('socket.io');
  const { io: noi } = createRequire(join(e.FRONTEND ?? '/khong-co', 'package.json'))('socket.io-client');
  const pub = createClient({ socket: { host: e.REDIS_HOST, port: Number(e.REDIS_PORT) }, password: e.REDIS_PASSWORD || undefined }), sub = pub.duplicate();
  await Promise.all([pub.connect(), sub.connect()]);
  const may = createServer(), io = new Server(may, { adapter: createAdapter(pub, sub) });
  io.of('/notifications').on('connection', (s) => s.join('user:' + s.handshake.auth.uid));
  await new Promise((r) => may.listen(C_IO, '127.0.0.1', r));
  const khach = await Promise.all(ds.map((n) => new Promise((r, x) => {
    const s = noi(`http://127.0.0.1:${C_IO}/notifications`, { transports: ['websocket'], auth: { uid: n.id }, forceNew: true });
    s.onAny((ten, than) => n.nhan.push([ten, than]));
    s.on('connect', () => r(s)).on('connect_error', x);
  })));
  return async () => { khach.forEach((s) => s.close()); await io.close(); await Promise.all([pub.quit(), sub.quit()]); };
}

async function vongDoi() {
  await xoaHangDoi();
  await moApi('outbox-publisher,order-expiry,stock-reservation,notification-dispatch,notification-email');
  const [ban, admin, ...mua] = await Promise.all([['ban', 'SELLER'], ['admin', 'ADMIN'], ['thuong'], ['huy'], ['hoan'], ['flash'], ['han']].map(([t, v]) => new Nguoi(t).dangKy(v)));
  const [thuong, huy, hoan, flash, han] = mua;
  await seedHang(ban.id);
  await sql(`INSERT INTO platform.feature_flags (name, enabled, rollout_percentage, kill_switch, updated_at, created_by_id, updated_by_id) VALUES ('flash_sale_kill_switch', true, 100, true, now(), $1, $1)`, [admin.id]);
  const mo = new Date(Date.now() - 60_000), dong = new Date(Date.now() + 3_600_000);
  await sql(`INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, created_by, updated_at) VALUES ($1, 'Vòng thử', 'vong-thu', $2, $3, 'ACTIVE', $4, now())`, [CD, mo.toISOString(), dong.toISOString(), admin.id]);
  await sql('INSERT INTO marketing.flash_sale_items (campaign_id, sku_id, flash_sale_price, allocated_stock, updated_at) VALUES ($1, $2, 99000, 10, now())', [CD, SKU_FS]);
  const { createClient } = req('redis');
  const rd = createClient({ socket: { host: e.REDIS_HOST, port: Number(e.REDIS_PORT) }, password: e.REDIS_PASSWORD || undefined, database: 14 });
  await rd.connect();
  const dat = { EX: 3600 };
  await rd.set(`flash:campaign:${CD}`, JSON.stringify({ id: CD, name: 'Vòng thử', slug: 'vong-thu', startTime: mo, endTime: dong, status: 'ACTIVE', maxUserPerSku: 1, queueBatchSize: 50, queueIntervalMs: 5000, items: [{ skuId: SKU_FS, flashSalePrice: '99000', allocatedStock: 10 }] }), dat);
  await rd.set(`flash:stock:${CD}:${SKU_FS}`, '10', dat);
  await rd.set(`flash:checkout:${CD}:${flash.id}`, '1', dat);
  await rd.quit();
  const dongSocket = await moSocket([ban, admin, ...mua]);

  // Mỗi người mua một đơn. `muon` ghi điều người đó phải nhận, viết tay từ spec §7.2.
  const datHang = async (n) => {
    await n.lam('thêm vào giỏ', 'POST', '/cart/items', { skuId: SKU, quantity: 1 });
    const o = await n.lam('đặt hàng', 'POST', '/checkout', { shippingAddress: { recipientName: 'Người Thử', recipientPhone: '0900000000', provinceCode: '01', districtCode: '001', wardCode: '00001', addressLine: 'Số 1' } }, randomUUID());
    n.don = { id: o.orders[0].id, so: o.orders[0].orderNumber, nhom: o.groupId };
    n.don.tong = tien((await sql('SELECT total_price FROM trading.orders WHERE id = $1', [n.don.id]))[0].total_price);
  };
  const trangThai = async (n) => (await sql('SELECT status FROM trading.orders WHERE id = $1', [n.don.id]))[0].status;
  const traTien = async (n) => {
    await n.lam('trả tiền', 'POST', '/payments', { groupId: n.don.nhom, provider: 'MOCK', returnUrl: FE + '/checkout/return' }, randomUUID());
    await cho(`${n.ten}: đơn sang PAID`, 15, async () => (await trangThai(n)) === 'PAID');
  };
  // Hai sự kiện của một đơn cách nhau một nhịp publisher, để thứ tự nhận khớp thứ tự làm.
  const nhanDu = (n, bao) => cho(`${n.ten}: thông báo thứ ${bao}`, 15, async () => (await so('SELECT count(*) FROM platform.notifications WHERE user_id = $1', [n.id])) >= bao);

  await Promise.all([
    (async () => {
      await datHang(thuong); await traTien(thuong);
      await ban.lam('xác nhận', 'PATCH', `/orders/${thuong.don.id}/confirm`, undefined, randomUUID());
      await ban.lam('giao', 'PATCH', `/orders/${thuong.don.id}/ship`, { trackingNumber: 'GHN-6L2', provider: 'GHN' }, randomUUID());
      await nhanDu(thuong, 3);
      await thuong.lam('nhận hàng', 'POST', `/orders/${thuong.don.id}/confirm-delivered`, undefined, randomUUID());
    })(),
    (async () => { await datHang(huy); await nhanDu(huy, 1); await huy.lam('huỷ', 'POST', `/orders/${huy.don.id}/cancel`, { reason: 'Đổi ý <b>không</b> mua' }, randomUUID()); })(),
    (async () => {
      await datHang(hoan); await traTien(hoan);
      await hoan.lam('huỷ đơn đã trả', 'POST', `/orders/${hoan.don.id}/cancel`, {}, randomUUID());
      const yc = await cho('hoan: có yêu cầu hoàn tiền', 10, async () => (await hoan.lam('xem yêu cầu hoàn', 'GET', '/refund-requests/me')).items[0]);
      hoan.yc = yc.id;
      await admin.lam('duyệt hoàn tiền', 'PATCH', `/admin/refund-requests/${yc.id}/approve`, { adminNote: 'vòng thử' }, randomUUID());
    })(),
    (async () => {
      const o = await flash.lam('mua flash sale', 'POST', `/flash-sale/campaigns/${CD}/purchase`, { skuId: SKU_FS, quantity: 1 }, randomUUID());
      const [d] = await sql('SELECT order_number, group_id FROM trading.orders WHERE id = $1', [o.id]);
      flash.don = { id: o.id, so: d.order_number, nhom: d.group_id, tong: tien(99000) };
      await traTien(flash);
    })(),
    (async () => { await datHang(han); await nhanDu(han, 1); await sql(`UPDATE trading.orders SET created_at = created_at - interval '16 minutes' WHERE id = $1`, [han.don.id]); })(),
  ]);
  doi('năm đơn đi hết các bước', true, mua.map((n) => n.don.so).join(', '));
  await cho('đơn quá hạn bị cron huỷ', 75, async () => (await trangThai(han)) === 'CANCELLED');

  const tb = (loai, tieuDe, noiDung, meta) => ({ loai, tieuDe, noiDung, meta: Object.entries(meta).sort() }); // jsonb không giữ thứ tự khoá
  const cua = (n) => ({ orderId: n.don.id, link: `/orders/${n.don.id}` });
  const daDat = (n) => tb('ORDER_PLACED', `Đơn hàng #${n.don.so} đã đặt thành công`, `Cảm ơn bạn! Tổng tiền: ${n.don.tong}.`, cua(n));
  const daTra = (n) => tb('ORDER_PAID', `Đã thanh toán đơn #${n.don.so}`, `Tổng tiền: ${n.don.tong}`, cua(n));
  const daHuy = (n, lyDo) => tb('ORDER_CANCELLED', `Đơn #${n.don.so} đã hủy`, `Lý do: ${lyDo}`, cua(n));
  thuong.muon = [daDat(thuong), daTra(thuong), tb('ORDER_SHIPPED', `Đơn #${thuong.don.so} đang được giao`, 'Mã vận đơn: GHN-6L2.', cua(thuong)),
    tb('ORDER_DELIVERED', `Đơn #${thuong.don.so} đã giao`, 'Cảm ơn bạn đã mua sắm! Nếu hài lòng, để lại đánh giá.', cua(thuong))];
  huy.muon = [daDat(huy), daHuy(huy, 'Đổi ý <b>không</b> mua')];
  hoan.muon = [daDat(hoan), daTra(hoan), daHuy(hoan, 'Bạn đã huỷ đơn'), tb('REFUND_APPROVED', `Hoàn tiền đơn #${hoan.don.so}`, `Số tiền: ${hoan.don.tong} đã được hoàn.`, { refundId: hoan.yc, link: `/orders/${hoan.don.id}` })];
  flash.muon = [daDat(flash), daTra(flash)];
  han.muon = [daDat(han), daHuy(han, 'Quá hạn thanh toán')];
  ban.muon = mua.map((n) => tb('SELLER_NEW_ORDER', `Đơn hàng mới #${n.don.so}`, `Tổng giá trị: ${n.don.tong}`, { orderId: n.don.id, link: `/dashboard/orders/${n.don.id}` }));
  admin.muon = [];
  const TIEU_DE_THU = { ORDER_PLACED: (s) => `[FlashSale] Đơn #${s} đã đặt`, ORDER_PAID: (s) => `[FlashSale] Đã thanh toán đơn #${s}`, ORDER_SHIPPED: (s) => `[FlashSale] Đơn #${s} đang được giao`,
    ORDER_CANCELLED: (s) => `[FlashSale] Đơn #${s} đã hủy`, REFUND_APPROVED: (s) => `[FlashSale] Hoàn tiền đơn #${s} thành công` };
  const thuMuon = mua.flatMap((n) => n.muon.filter((x) => TIEU_DE_THU[x.loai]).map((x) => ({ toi: n.email, tieuDe: TIEU_DE_THU[x.loai](n.don.so) })));
  const tong = [ban, ...mua].reduce((t, n) => t + n.muon.length, 0);

  await cho('đủ thông báo', 20, async () => (await so('SELECT count(*) FROM platform.notifications')) >= tong);
  await cho('gửi hết thư', 20, async () => (await so(`SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'SENT'`)) >= thuMuon.length);
  await cho('outbox phát hết', 20, async () => (await so(`SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED'`)) === 0);
  await ngu(2500); // thứ gì lặp thì đã kịp tới

  for (const n of [ban, admin, ...mua]) {
    const ds = await n.lam('đọc thông báo', 'GET', '/notifications?limit=50');
    soTap(`${n.ten}: thông báo qua API`, ds.items.map((x) => tb(x.type, x.title, x.body, x.metadata)), n.muon);
    const moi = n.nhan.filter(([t]) => t === 'notification:new').map(([, x]) => x);
    soTap(`${n.ten}: tin socket trùng dòng trong API`, moi.map((x) => [x.id, x.type, x.title, x.body, x.metadata, x.createdAt]), ds.items.map((x) => [x.id, x.type, x.title, x.body, x.metadata, x.createdAt]));
    const dem = n.nhan.filter(([t]) => t === 'notification:unread-count').map(([, x]) => x.count);
    doi(`${n.ten}: số chưa đọc`, (await n.lam('đếm', 'GET', '/notifications/unread-count')).count === n.muon.length && dem.length === n.muon.length && Math.max(0, ...dem) === n.muon.length, `socket ${JSON.stringify(dem)}`);
  }
  const thu = await cacThu();
  soTap('thư tới mailpit', thu.map(({ toi, tieuDe }) => ({ toi, tieuDe })), thuMuon);
  const loiThu = [];
  for (const t of thu) {
    const n = mua.find((x) => x.email === t.toi), { HTML, From } = await mailpit('message/' + t.id);
    if (!HTML.includes(`href="${FE}/orders/${n.don.id}"`) || !HTML.includes(n.don.so) || From.Address !== 'no-reply@flash-sale.test' || HTML.includes('<b>không</b>')) loiThu.push(`${t.toi} ${t.tieuDe}`);
  }
  doi('thư có link tới đơn, số đơn, người gửi, chữ người dùng đã thoát', loiThu.length === 0, loiThu.join('; '));

  const mot = (await thuong.lam('đọc', 'GET', '/notifications?limit=1&filter=unread')).items[0];
  await thuong.lam('đánh dấu một', 'PATCH', `/notifications/${mot.id}/read`);
  doi('đánh dấu đọc một', (await thuong.lam('đếm', 'GET', '/notifications/unread-count')).count === thuong.muon.length - 1);
  await thuong.lam('đánh dấu hết', 'PATCH', '/notifications/read-all');
  doi('đánh dấu đọc hết', (await thuong.lam('đếm', 'GET', '/notifications/unread-count')).count === 0);
  await kiemHangRong('hàng đợi và DLQ rỗng');
  doi('không có lỗi 5xx', loi5xx.length === 0, loi5xx.join(', '));
  await dongSocket();
  await tatApi('SIGTERM');
}

// ── kill ────────────────────────────────────────────────────────────────────

const SO_DON = 100;
/** Dòng phải có của mọi sự kiện, tính từ outbox và đơn: (sự kiện, người, loại). */
const PHAI_CO = `SELECT x.id::text, o.user_id, CASE x.event_type WHEN 'order.placed' THEN 'ORDER_PLACED' WHEN 'order.paid' THEN 'ORDER_PAID' ELSE 'ORDER_CANCELLED' END
    FROM platform.outbox_events x JOIN trading.orders o ON o.id::text = x.aggregate_id
  UNION ALL SELECT x.id::text, s.owner_id, 'SELLER_NEW_ORDER' FROM platform.outbox_events x JOIN trading.orders o ON o.id::text = x.aggregate_id JOIN catalog.shops s ON s.id = o.shop_id WHERE x.event_type = 'order.placed'`;
const CO = 'SELECT event_id, user_id, type::text FROM platform.notifications';

async function vongKill() {
  await xoaHangDoi();
  const ban = randomUUID();
  await sql(`INSERT INTO iam.users (id, email, password, name, role, updated_at) VALUES ($1, 'ban@${MIEN}', 'x', 'bán', 'SELLER', now())`, [ban]);
  await seedHang(ban);
  await sql(`INSERT INTO iam.users (email, password, name, updated_at) SELECT 'mua' || i || '@${MIEN}', 'x', 'mua', now() FROM generate_series(1, ${SO_DON}) i`);
  await sql(`INSERT INTO trading.orders (order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, updated_at)
    SELECT 'ORD-' || lpad(row_number() OVER (ORDER BY email)::text, 4, '0'), id, $1, 'Shop thử', 150000, 150000, '{}', now() FROM iam.users WHERE role = 'USER'`, [SHOP]);
  await sql(`INSERT INTO platform.outbox_events (aggregate_type, aggregate_id, event_type, payload)
    SELECT 'Order', o.id::text, k, jsonb_build_object('orderId', o.id, 'reason', 'auto-cancel-timeout') FROM trading.orders o, unnest(ARRAY['order.placed', 'order.paid', 'order.cancelled']) k`);
  const SU_KIEN = 3 * SO_DON, DONG = SU_KIEN + SO_DON;
  const demTB = () => so('SELECT count(*) FROM platform.notifications');
  const daGui = () => so(`SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'SENT'`);

  // Kill theo số dòng đã ghi, nên lần nào cũng trúng lúc đang làm dở. Chưa bật worker thư, để
  // giai đoạn sau còn đủ thư mà kill.
  const moc = [];
  for (const nguong of [10, 60, 120, 190, 260, 330]) {
    await moApi('outbox-publisher,notification-dispatch');
    await cho(`ghi tới ${nguong} dòng`, 20, async () => (await demTB()) >= nguong, 1);
    await tatApi('SIGKILL');
    moc.push(await demTB());
  }
  doi('sáu lần kill -9 lúc đang ghi thông báo', moc.every((n) => n < DONG), `dòng lúc chết ${moc.join(', ')} trên ${DONG}`);
  await moApi('outbox-publisher,notification-dispatch');
  await cho('ghi đủ thông báo', 30, async () => (await demTB()) >= DONG);
  await tatApi('SIGTERM');

  // Phát lại cả 300 sự kiện, cùng lúc gửi thư; chết ba lần khi có thư đang gửi dở.
  await sql(`UPDATE platform.outbox_events SET status = 'PENDING', published_at = NULL, next_retry_at = NULL`);
  const dangGui = () => so(`SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'QUEUED' AND attempts > 0 AND next_attempt_at > now()`);
  const giu = [];
  for (const nguong of [20, 100, 180]) {
    await moApi('outbox-publisher,notification-dispatch,notification-email');
    const truoc = giu.at(-1) ?? 0;
    await cho(`gửi tới ${nguong} thư`, 20, async () => (await daGui()) >= nguong && (await dangGui()) > truoc, 1);
    await tatApi('SIGKILL');
    giu.push(await dangGui());
  }
  doi('ba lần kill -9 lúc đang gửi thư', giu[0] > 0 && giu[1] > giu[0] && giu[2] > giu[1], `thư dở dang cộng dồn ${giu.join(', ')}`);
  await moApi('outbox-publisher,notification-dispatch,notification-email');
  await cho('phát lại hết', 30, async () => (await so(`SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED'`)) === 0);
  await cho('tiêu thụ hết', 30, async () => (await hangConTin()).length === 0);
  await ngu(1500); // vài tin cuối còn trong tay consumer

  doi('đủ dòng, không thừa', (await demTB()) === DONG, `${await demTB()}/${DONG}`);
  doi('mỗi (sự kiện, người) đúng một dòng, đúng loại', (await so(`SELECT count(*) FROM ((${PHAI_CO} EXCEPT ALL ${CO}) UNION ALL (${CO} EXCEPT ALL (${PHAI_CO}))) x`)) === 0);
  doi('mỗi sự kiện khử trùng một lần', (await so(`SELECT count(*) FROM platform.processed_events WHERE consumer = 'notification-dispatch'`)) === SU_KIEN);
  doi('mỗi thông báo của người mua đúng một thư', (await so('SELECT count(*) FROM platform.email_delivery_logs')) === SU_KIEN
    && (await so('SELECT count(DISTINCT notification_id) FROM platform.email_delivery_logs')) === SU_KIEN);

  // Thư đang gửi lúc chết bị giữ chỗ hai phút; tua đồng hồ của chúng thay vì ngồi chờ.
  await sql(`UPDATE platform.email_delivery_logs SET next_attempt_at = next_attempt_at - interval '2 minutes' WHERE status = 'QUEUED' AND attempts > 0`);
  await cho('gửi hết thư', 40, async () => (await daGui()) === SU_KIEN);
  const thu = await cacThu(), rieng = new Set(thu.map((t) => t.toi + t.tieuDe));
  doi('mọi thư đều tới', rieng.size === SU_KIEN, `${rieng.size}/${SU_KIEN}`);
  doi('thư lặp chỉ là thư đang gửi lúc kill, cùng Message-ID', thu.length - rieng.size <= giu.at(-1) && new Set(thu.map((t) => t.mid)).size === rieng.size, `${thu.length - rieng.size} thư lặp`);
  await kiemHangRong('hàng đợi và DLQ rỗng');
  await tatApi('SIGTERM');
}

// ── smtp ────────────────────────────────────────────────────────────────────

async function vongSmtp() {
  await moApi('notification-email');
  const xep = (nhom, n) => sql(`INSERT INTO platform.email_delivery_logs (to_email, subject, status, html, next_attempt_at, updated_at)
    SELECT '${nhom}' || i || '@${MIEN}', '${nhom} ' || i, 'QUEUED', '<p>thư ' || i || '</p>', now(), now() FROM generate_series(1, ${n}) i`);
  const dem = (nhom, dk) => so(`SELECT count(*) FROM platform.email_delivery_logs WHERE to_email LIKE '${nhom}%' AND ${dk}`);
  const toi = async (nhom) => (await cacThu()).filter((t) => t.toi.startsWith(nhom)).length;
  const N = 20;

  await xep('truoc', N);
  await cho('lúc máy chủ còn sống', 15, async () => (await dem('truoc', `status = 'SENT' AND html IS NULL AND provider_id <> ''`)) === N);
  doi('máy chủ sống: thư tới đủ', (await toi('truoc')) === N, `${N} thư`);

  docker('stop', '-t', '2', MAILPIT);
  const tat = Date.now(), giay = () => (Date.now() - tat) / 1000;
  await xep('lau', N); // phải sống qua hết 75 giây lùi dần rồi FAILED
  await ngu(20_000);
  await xep('ngan', N); // thấy máy chủ tắt đúng 60 giây
  await cho('thư đầu FAILED', 70, async () => (await dem('lau', `status = 'FAILED'`)) === N, 500);
  doi('tắt quá 75 giây: FAILED sau năm lần, còn html và lý do', giay() >= 75 && (await dem('lau', `status = 'FAILED' AND attempts = 5 AND html IS NOT NULL AND error_message <> '' AND next_attempt_at IS NULL`)) === N, `sau ${giay().toFixed(0)} giây`);
  doi('lý do không lộ địa chỉ người nhận', (await dem('', `error_message LIKE '%@%'`)) === 0, (await sql(`SELECT DISTINCT error_message l FROM platform.email_delivery_logs WHERE error_message IS NOT NULL`)).map((x) => x.l).join('; '));
  await ngu(Math.max(0, 80_000 - (Date.now() - tat)));
  doi('thư sau vẫn chờ', (await dem('ngan', `status = 'QUEUED'`)) === N);
  docker('start', MAILPIT);
  await mailpitSong();
  await cho('thư sau đi hết', 40, async () => (await dem('ngan', `status = 'SENT'`)) === N, 500);
  doi('sống lại sau 60 giây: thư tới đủ, mỗi thư một lần', (await toi('ngan')) === N && (await toi('lau')) === 0, `sau ${giay().toFixed(0)} giây`);

  await sql(`UPDATE platform.email_delivery_logs SET status = 'QUEUED', attempts = 0, next_attempt_at = now() AT TIME ZONE 'UTC', updated_at = now() AT TIME ZONE 'UTC' WHERE status = 'FAILED' AND html IS NOT NULL`);
  await cho('gửi lại tay', 15, async () => (await dem('lau', `status = 'SENT' AND html IS NULL`)) === N);
  doi('gửi lại tay thư FAILED: tới đủ', (await toi('lau')) === N);
  await tatApi('SIGTERM');
  const log = readFileSync(LOG, 'utf8');
  doi('log không có địa chỉ hay nội dung thư', !log.includes(MIEN) && !log.includes('<p>thư'));
}

// ── Chạy ────────────────────────────────────────────────────────────────────

let loi;
async function don() {
  await tatApi('SIGKILL').catch(() => {});
  if (e.GIU === '1') { console.log(`       giữ lại: database ${DB}, container ${MAILPIT}, ${TAM}`); await db?.end(); return; }
  await xoaDB().catch((x) => console.log('CẦN XOÁ TAY database', DB, x.message));
  try { docker('rm', '-f', MAILPIT); } catch { /* chưa mở */ }
  if (truot || loi) console.log(`       log của api: ${LOG}`); else rmSync(TAM, { recursive: true, force: true });
}
for (const tin of ['SIGINT', 'SIGTERM']) process.on(tin, () => don().finally(() => process.exit(1)));
try {
  await Promise.all([moDB(), moMailpit()]);
  dungBin();
  await { doi: vongDoi, kill: vongKill, smtp: vongSmtp }[che]();
} catch (x) {
  loi = x;
  console.log('       ' + (x.message.startsWith('dừng ở') ? x.message : x.stack));
}
await don();
console.log(truot || loi ? `HỎNG: ${truot} bước trượt` : 'XONG: mọi bước đạt');
process.exit(truot || loi ? 1 : 0);

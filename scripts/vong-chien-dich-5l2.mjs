#!/usr/bin/env node
// scripts/vong-chien-dich-5l2.mjs — bốn vòng THẬT của SP5, GHI DEV. Chỉ chạy khi chủ dự án
// đồng ý. Runbook: docs/runbook-sp5-lat2.md (don, chien-dich), runbook-sp5-lat3.md (quan-tri),
// runbook-sp5-lat4.md (mua).
//
//   don <skuId> <người 1>
//       đặt một đơn thường rồi huỷ: hàng phải về kệ đúng một lần. Khoảng 10 giây.
//   chien-dich <skuId> <người 1> <người 2> <người 3>
//       một chiến dịch 5 suất đi hết vòng đời, khoảng 9 phút:
//       ADMIN tạo, thêm SKU, lên lịch → nạp sẵn → mở bán → ba người vào phòng chờ, mỗi người
//       được gọi đúng một lần → người 1 mua rồi huỷ lúc đang bán (suất về kệ) → người 2 mua →
//       kết thúc (suất thừa về ngân sách) → người 2 huỷ (suất về ngân sách).
//   quan-tri <skuId>
//       sáu route quản trị của lát 3, dưới một phút: tạo → sửa → thêm SKU 5 suất → xoá →
//       thêm lại → lên lịch → huỷ. Không ai mua được: giờ mở hẹn sau một giờ, huỷ ngay.
//   mua <skuId> <người 1> <người 2> <người 3>
//       ba route người mua, khoảng 24 phút. Socket nối QUA PROXY như trang web: vào phòng chờ →
//       được gọi → người 1 mua 1 suất rồi trả tiền qua cổng MOCK, người 2 mua 2 suất rồi bỏ đó →
//       người 3 đòi quá hạn mức → đơn 2 tự huỷ sau 15,5–16,5 phút, suất về chiến dịch → kết thúc.
//
// Kho của SKU xong việc phải bằng lúc đầu. Để lại trên dev: một chiến dịch ENDED, các đơn
// CANCELLED (đơn thường 1, chiến dịch 2), dòng audit, outbox, thông báo của chúng. Vòng
// quan-tri để lại một chiến dịch CANCELLED, ba dòng audit và outbox của nó. Vòng mua để lại một
// đơn PAID kèm payment MOCK và một suất BÁN THẬT (ngân sách bớt 1, đã bán thêm 1, không lùi
// được), một đơn CANCELLED và một chiến dịch ENDED.
//
// Hỏng giữa chừng hay Ctrl-C thì script tự huỷ đơn còn treo, và huỷ chiến dịch nếu chưa nạp
// sẵn. Đã nạp sẵn thì không ai huỷ được nữa: để nó tự kết thúc, suất tự về ngân sách.
//
// Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
//   set -a; . ./.env; set +a
//   node scripts/vong-chien-dich-5l2.mjs --thu chien-dich <skuId> <email…>   # chỉ kiểm điều kiện, không ghi gì
//   node scripts/vong-chien-dich-5l2.mjs chien-dich <skuId> <email…>
//
// Biến: BASE (proxy, http://localhost:8010), GO (http://localhost:8180), NEST
// (http://localhost:8100), ADMIN_EMAIL (admin@flashsale.com), ADMIN_PASSWORD và VONG_PASSWORD
// (mặc định $SEED_USER_PASSWORD), PG_CT, REDIS_CT, RABBIT_CT (container, chỉ đọc), FRONTEND (thư
// mục có socket.io-client), FRONTEND_URL (gốc của returnUrl khi trả tiền).
//
// Thoát 0 khi mọi bước đạt, 1 khi có bước trượt, 2 khi sai tham số hay chưa đủ điều kiện.
import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { createRequire } from 'node:module';
import { isDeepStrictEqual } from 'node:util';

const e = process.env;
const BASE = e.BASE ?? 'http://localhost:8010', GO = e.GO ?? 'http://localhost:8180', NEST = e.NEST ?? 'http://localhost:8100';
const PG_CT = e.PG_CT ?? 'flashsale_postgres', REDIS_CT = e.REDIS_CT ?? 'flashsale_redis', RABBIT_CT = e.RABBIT_CT ?? 'flashsale_rabbitmq';
const MK = e.VONG_PASSWORD ?? e.SEED_USER_PASSWORD, MK_ADMIN = e.ADMIN_PASSWORD ?? e.SEED_USER_PASSWORD;
const SUAT = 5, TRUOC = 330, BAN = 180; // suất; giây tới giờ mở (Nest đòi hơn 5 phút); giây bán
const BAN_MUA = 1080; // vòng mua: đơn bỏ đó phải tự huỷ (hạn giữ 15 phút 30 giây, cron mỗi phút) khi còn đang bán
const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;

const doiSo = process.argv.slice(2);
const thu = doiSo[0] === '--thu' && !!doiSo.shift();
const [che, sku, ...emails] = doiSo;
const dungLai = (s) => { console.error(s); process.exit(2); };
const SO_NGUOI = { don: 1, 'chien-dich': 3, 'quan-tri': 0, mua: 3 };
if (!Object.hasOwn(SO_NGUOI, che ?? '') || !UUID.test(sku ?? '') || emails.length !== SO_NGUOI[che] || new Set(emails).size !== emails.length || !MK || !MK_ADMIN)
  dungLai('cần: [--thu] don <skuId> <email>, [--thu] chien-dich|mua <skuId> <email> <email> <email>, hay [--thu] quan-tri <skuId>; và SEED_USER_PASSWORD');
if (emails.some((x) => /admin|seller/i.test(x))) dungLai('người mua phải là tài khoản USER dự trữ');

// ── Đọc DB và Redis ─────────────────────────────────────────────────────────

const lenh = (args, env = {}) => execFileSync('docker', ['exec', ...Object.keys(env).flatMap((k) => ['-e', k]), ...args], { encoding: 'utf8', timeout: 10_000, env: { ...e, ...env } }).trim();
/** Một dòng SQL thành object (hay null), phiên chỉ đọc. */
const sql = (cau) => {
  const s = lenh([PG_CT, 'psql', '-X', '-q', '-At', '-U', 'root', '-d', 'flashsale', '-c', `SELECT row_to_json(x) FROM (${cau}) x`], { PGOPTIONS: '-c default_transaction_read_only=on -c statement_timeout=5s' });
  return s ? JSON.parse(s.split('\n')[0]) : null;
};
const redis = (...a) => lenh([REDIS_CT, 'redis-cli', '-n', e.REDIS_DB || '0', ...a], e.REDIS_PASSWORD ? { REDISCLI_AUTH: e.REDIS_PASSWORD } : {});
const khoaCua = (id) => redis('--scan', '--pattern', `flash:*:${id}*`).split('\n').filter(Boolean).sort();
const kho = () => sql(`SELECT total_stock ton, reserved_stock giu, flash_sale_stock ngan_sach, flash_sale_reserved fs_giu, flash_sale_sold fs_ban FROM catalog.inventories WHERE sku_id = '${sku}'`);
const gon = (k) => `ngân sách ${k.ngan_sach}, giữ ${k.fs_giu}, đã bán ${k.fs_ban}`;
/** Kho so với lúc đầu: giữ thêm `giu`, bán thêm `ban`, ngân sách bớt tổng hai số. */
const kiemKho = (dau, ten, giu, ban) => { const k = kho(); return doi(ten, k.fs_giu === dau.fs_giu + giu && k.fs_ban === dau.fs_ban + ban && k.ngan_sach === dau.ngan_sach - giu - ban, gon(k)); };

// ── Báo kết quả ─────────────────────────────────────────────────────────────

let truot = 0;
const doi = (ten, dung, ct = '') => { truot += !dung; console.log(`${new Date().toLocaleTimeString('vi')} ${dung ? 'ĐẠT  ' : 'TRƯỢT'} ${ten}${ct === '' ? '' : ': ' + ct}`); return dung; };
const ngu = (ms) => new Promise((r) => setTimeout(r, ms));
/** Hỏi lại tới khi f() ra giá trị thật; hết giờ thì dừng cả vòng. */
async function cho(ten, giay, f, ta = () => '') {
  const t0 = Date.now();
  for (;;) {
    const v = await f();
    if (v) { doi(ten, true, `${ta(v)}${ta(v) && ', '}sau ${((Date.now() - t0) / 1000).toFixed(1)} s`); return v; }
    if (Date.now() - t0 > giay * 1000) { doi(ten, false, `hết ${giay} s`); throw new Error('dừng ở: ' + ten); }
    await ngu(400);
  }
}

// ── HTTP ────────────────────────────────────────────────────────────────────

let soNguoi = 0;
const loi5xx = [];
class Nguoi {
  constructor(email) { this.email = email; this.xff = `10.150.7.${20 + soNguoi++}`; this.cookie = new Map(); this.nhan = []; }
  async gui(method, path, than, khoa) {
    const h = { 'X-Forwarded-For': this.xff, 'User-Agent': 'vong-chien-dich-5l2', 'X-Correlation-ID': `vong-${randomUUID().slice(0, 12)}` };
    if (this.token) h.Authorization = 'Bearer ' + this.token;
    if (this.cookie.size) h.Cookie = [...this.cookie].map(([k, v]) => `${k}=${v}`).join('; ');
    if (this.cookie.has('XSRF-TOKEN')) h['X-XSRF-TOKEN'] = decodeURIComponent(this.cookie.get('XSRF-TOKEN'));
    if (khoa) h['Idempotency-Key'] = khoa;
    if (than) h['Content-Type'] = 'application/json';
    const r = await fetch(`${BASE}/api/v1${path}`, { method, headers: h, body: than && JSON.stringify(than), signal: AbortSignal.timeout(30_000) });
    if (r.status >= 500) loi5xx.push(`${method} ${path} ${r.status}`);
    for (const c of r.headers.getSetCookie()) { const [k, ...v] = c.split(';')[0].split('='); this.cookie.set(k, v.join('=')); }
    const s = await r.text();
    let j = null;
    try { j = JSON.parse(s); } catch { /* thân rỗng hay không phải JSON */ }
    return { st: r.status, d: j?.data, ma: j?.code ?? j?.message ?? s.slice(0, 200) };
  }
  async vao(mk) {
    const r = await this.gui('POST', '/auth/login', { email: this.email, password: mk });
    if (r.st !== 201) throw new Error(`login ${this.email}: ${r.st} ${r.ma}`);
    this.token = r.d.accessToken;
    return this;
  }
  /** Gửi và đòi 2xx; không được thì dừng cả vòng. */
  async lam(ten, method, path, than, khoa) {
    const r = await this.gui(method, path, than, khoa);
    if (!doi(ten, r.st >= 200 && r.st < 300, r.st < 300 ? r.st : `${r.st} ${r.ma}`)) throw new Error('dừng ở: ' + ten);
    return r.d;
  }
  dem(ten) { return this.nhan.filter(([t]) => t === ten).length; }
}
const layJSON = async (goc, path) => (await fetch(goc + '/api/v1' + path, { headers: { 'X-Forwarded-For': '10.150.7.19' }, signal: AbortSignal.timeout(10_000) })).json();

// ── Dọn ─────────────────────────────────────────────────────────────────────

const donTreo = new Map(); // id đơn → người mua
const dangNhap = [];
let admin, cd, daDon = false;
const huyDon = async (n, id, ten) => { await n.lam(ten, 'POST', `/orders/${id}/cancel`, { reason: 'Đơn thử của vong-chien-dich-5l2' }, `vong-5l2-${randomUUID()}`); donTreo.delete(id); };
async function don() {
  if (daDon) return;
  daDon = true;
  for (const [id, n] of donTreo) await huyDon(n, id, `dọn: huỷ đơn ${id}`).catch((x) => console.log(`CẦN HUỶ TAY đơn ${id} của ${n.email}: ${x.message}`));
  const tt = cd && sql(`SELECT status, end_time FROM marketing.flash_sale_campaigns WHERE id = '${cd}'`);
  if (tt && ['DRAFT', 'SCHEDULED'].includes(tt.status)) {
    const r = await admin.gui('POST', `/flash-sale/campaigns/${cd}/cancel`);
    console.log(r.st < 300 ? 'dọn: đã huỷ chiến dịch, suất về ngân sách' : `CẦN HUỶ TAY chiến dịch ${cd}: ${r.st} ${r.ma}`);
  } else if (tt && !['ENDED', 'CANCELLED'].includes(tt.status)) console.log(`chiến dịch ${cd} đang ${tt.status}: tự kết thúc lúc ${tt.end_time} UTC, suất tự về ngân sách`);
  for (const n of dangNhap) { n.ws?.disconnect(); await n.gui('POST', '/auth/logout').catch(() => {}); }
}
for (const s of ['SIGINT', 'SIGTERM']) process.once(s, () => { console.log('\nbị ngắt, đang dọn'); don().finally(() => process.exit(1)); });
const vao = async (email, mk) => { const n = await new Nguoi(email).vao(mk); dangNhap.push(n); return n; };

// ── Vòng 1: đơn thường ──────────────────────────────────────────────────────

const nha = (id) => sql(`SELECT (SELECT count(*) FROM catalog.inventory_ledger WHERE order_id = '${id}' AND change_type = 'RELEASE') so,
  (SELECT count(*) FROM platform.outbox_events o JOIN platform.processed_events p ON p.event_id = o.id::text AND p.consumer = 'stock-reservation'
   WHERE o.event_type = 'order.cancelled' AND o.aggregate_id = '${id}') xu_ly`);

async function vongDon(dau) {
  const a = await vao(emails[0], MK);
  await a.lam('thêm 1 cái vào giỏ', 'POST', '/cart/items', { skuId: sku, quantity: 1 });
  const r = await a.lam('đặt đơn thường', 'POST', '/checkout', { shippingAddress: { recipientName: 'Người Mua Thử', recipientPhone: '0900000000', provinceCode: '01', districtCode: '001', wardCode: '00001', addressLine: 'Đơn thử của vong-chien-dich-5l2' } }, `vong-5l2-${randomUUID()}`);
  const { id } = r.orders[0];
  donTreo.set(id, a);
  doi('kho đang giữ thêm 1', kho().giu === dau.giu + 1, `${dau.giu} → ${kho().giu}`);
  await huyDon(a, id, 'huỷ đơn');
  await cho('hàng về kệ', 20, () => kho().giu === dau.giu, () => `đang giữ ${kho().giu}`);
  await ngu(2000);
  const n = nha(id);
  doi('trả đúng một lần', n.so === 1 && n.xu_ly === 1 && isDeepStrictEqual(kho(), dau), `ledger RELEASE ${n.so}, processed_events ${n.xu_ly}`);
}

// ── Chung cho hai vòng có người mua ─────────────────────────────────────────

const layIo = () => createRequire((e.FRONTEND ?? '/home/ddevtk/code/flash-sale/frontend') + '/package.json')('socket.io-client').io;
const chienDich = () => sql(`SELECT status, extract(epoch FROM start_time)::float8 * 1000 mo, extract(epoch FROM end_time)::float8 * 1000 ket FROM marketing.flash_sale_campaigns WHERE id = '${cd}'`);
// Trễ bao lâu so với giờ hẹn: lúc ghi outbox trừ giờ mở hay giờ kết thúc.
const tre = (loai, cot) => sql(`SELECT round(extract(epoch FROM o.created_at - c.${cot})::numeric, 2)::float8 s FROM platform.outbox_events o JOIN marketing.flash_sale_campaigns c ON c.id::text = o.aggregate_id
  WHERE o.event_type = '${loai}' AND c.id = '${cd}'`)?.s;
const suat = () => Number(redis('GET', `flash:stock:${cd}:${sku}`));
/** Đăng nhập, nối Socket.IO vào `goc`, vào phòng của chiến dịch đang chạy. */
async function nguoiMua(io, goc, email) {
  const n = await vao(email, MK);
  n.ws = io(goc + '/flash-sale', { transports: ['websocket'], auth: { token: n.token }, reconnection: false });
  n.ws.onAny((ten, d) => n.nhan.push([ten, d]));
  await new Promise((ok, loi) => { n.ws.on('connect', ok); n.ws.on('connect_error', loi); setTimeout(() => loi(new Error('socket không nối được')), 10_000).unref(); });
  await ngu(300); // vào phòng user sau khi kiểm phiên
  await new Promise((ok) => { n.ws.once('subscribed', ok); n.ws.emit('subscribe_campaign', { campaignId: cd }); });
  return n;
}

// ── Vòng 2: chiến dịch ──────────────────────────────────────────────────────

async function vongChienDich(dau, gia) {
  const io = layIo();
  const doiKho = (ten, giu, ban) => kiemKho(dau, ten, giu, ban);
  const cauHinh = () => JSON.parse(redis('GET', `flash:campaign:${cd}`) || '{}').status;

  admin = await vao(e.ADMIN_EMAIL ?? 'admin@flashsale.com', MK_ADMIN);
  const luc = Date.now();
  const c = await admin.lam('tạo chiến dịch', 'POST', '/flash-sale/campaigns', {
    name: 'Chiến dịch thử SP5 lát 2', slug: `thu-sp5-lat-2-${luc}`, startTime: new Date(luc + TRUOC * 1000).toISOString(), endTime: new Date(luc + (TRUOC + BAN) * 1000).toISOString(),
    maxUserPerSku: 1, queueBatchSize: 2, queueIntervalMs: 5000 });
  cd = c.id;
  await admin.lam(`thêm SKU, ${SUAT} suất giá ${gia}`, 'POST', `/flash-sale/campaigns/${cd}/items`, { items: [{ skuId: sku, flashSalePrice: gia, allocatedStock: SUAT }] });
  doiKho('mượn suất từ ngân sách', SUAT, 0);
  await admin.lam('lên lịch', 'POST', `/flash-sale/campaigns/${cd}/schedule`);
  console.log(`        chiến dịch ${cd}, slug ${c.slug}`);

  await ngu(500);
  await cho('nạp sẵn', Math.max(0, chienDich().mo - 300_000 - Date.now()) / 1000 + 5, () => chienDich().status === 'PRE_WARMING');
  doi('Redis đã có suất và cấu hình', suat() === SUAT && cauHinh() === 'PRE_WARMING', `suất ${suat()}, ${cauHinh()}, hạn ${redis('TTL', `flash:campaign:${cd}`)} s`);

  const mua = [];
  for (const m of emails) mua.push(await nguoiMua(io, NEST, m));
  doi('ba socket nối pod Nest, vào phòng chiến dịch', true);
  const [a, b] = mua;
  const som = await a.gui('POST', `/flash-sale/campaigns/${cd}/queue/join`);
  doi('chưa mở thì không vào được phòng chờ', som.st === 400, `${som.st} ${som.ma}`);

  await cho('mở bán', Math.max(0, chienDich().mo - Date.now()) / 1000 + 5, () => chienDich().status === 'ACTIVE', () => `trễ ${tre('flash_sale.campaign.activated', 'start_time')} s so với giờ hẹn`);
  doi('Redis sang ACTIVE', cauHinh() === 'ACTIVE', cauHinh());
  await Promise.all(mua.map((n, i) => n.lam(`người ${i + 1} vào phòng chờ`, 'POST', `/flash-sale/campaigns/${cd}/queue/join`)));
  await cho('cả ba được gọi', 15, () => mua.every((n) => n.dem('checkout_ready') > 0));
  doi('lượt phát vé là của Go', khoaCua(cd).some((k) => k.startsWith('flash:nhip:')));
  const vt = await Promise.all(mua.map((n) => n.gui('GET', `/flash-sale/campaigns/${cd}/queue/position`)));
  doi('ai cũng có vé', vt.every((r) => r.d?.status === 'CHECKOUT_READY'), vt.map((r) => r.d?.status).join(', '));
  doi('người xem thấy số chờ và số suất', mua.every((n) => n.dem('queue_position') && n.dem('stock_update')), JSON.stringify(a.nhan.findLast(([t]) => t === 'stock_update')?.[1].stocks));

  // Nợ của lát 1: so hai route đọc khi có chiến dịch đang bán.
  for (const p of ['/flash-sale/campaigns', `/flash-sale/campaigns/${cd}`, `/flash-sale/campaigns/${c.slug}`]) {
    const [g, n] = await Promise.all([layJSON(GO, p), layJSON(NEST, p)]);
    doi(`Go và Nest cùng trả lời GET ${p.replace(cd, '{id}').replace(c.slug, '{slug}')}`, g.data !== undefined && JSON.stringify(g) === JSON.stringify(n), `${JSON.stringify(g).length} byte`);
  }

  const muaMot = async (n, ten) => { const o = await n.lam(ten, 'POST', `/flash-sale/campaigns/${cd}/purchase`, { skuId: sku, quantity: 1 }, `vong-5l2-${randomUUID()}`); donTreo.set(o.id, n); return o.id; };
  const d1 = await muaMot(a, 'người 1 mua');
  doiKho('kho sau khi mua', SUAT - 1, 1);
  doi('Redis trừ suất', suat() === SUAT - 1, suat());
  await huyDon(a, d1, 'người 1 huỷ');
  await cho('suất về kệ của chiến dịch', 20, () => kho().fs_ban === dau.fs_ban && suat() === SUAT);
  doiKho('kho sau khi huỷ', SUAT, 0);
  doi('hạn mức người 1 về 0', Number(redis('GET', `flash:user_limit:${cd}:${sql(`SELECT id FROM iam.users WHERE email = '${emails[0]}'`).id}:${sku}`)) === 0);
  const d2 = await muaMot(b, 'người 2 mua');
  doiKho('kho sau khi người 2 mua', SUAT - 1, 1);
  if (chienDich().ket - Date.now() > 40_000)
    await cho('số đo trên /metrics của Go', 40, async () => (await (await fetch(GO + '/api/v1/metrics')).text()).split('\n').find((d) => d.startsWith('flash_sale_stock_remaining') && d.includes(cd) && d.endsWith(` ${SUAT - 1}`)));

  await cho('kết thúc', Math.max(0, chienDich().ket - Date.now()) / 1000 + 8, () => chienDich().status === 'ENDED', () => `trễ ${tre('flash_sale.campaign.ended', 'end_time')} s so với giờ hẹn`);
  await cho('Redis sạch khoá', 20, () => khoaCua(cd).length === 0);
  await cho('ai cũng được báo kết thúc', 5, () => mua.every((n) => n.dem('campaign_ended') > 0));
  doiKho('suất thừa về ngân sách', 0, 1);
  await huyDon(b, d2, 'người 2 huỷ sau khi kết thúc');
  await cho('suất về ngân sách', 20, () => kho().fs_ban === dau.fs_ban);
  await ngu(2000);
  doi('kho của SKU bằng lúc đầu', isDeepStrictEqual(kho(), dau), gon(kho()));
  doi('không có khoá Redis mồ côi', khoaCua(cd).length === 0, khoaCua(cd).join(' '));
  doi('mỗi người được gọi đúng một lần, báo kết thúc đúng một lần', mua.every((n) => n.dem('checkout_ready') === 1 && n.dem('campaign_ended') === 1),
    mua.map((n) => `${n.dem('checkout_ready')}/${n.dem('campaign_ended')}`).join(' '));
}

// ── Vòng 4: ba route người mua ──────────────────────────────────────────────

const dlq = () => lenh([RABBIT_CT, 'rabbitmqctl', '-q', 'list_queues', 'name', 'messages']).split('\n')
  .map((d) => d.split(/\s+/)).filter(([t]) => t.endsWith('.dlq')).reduce((t, [, n]) => t + Number(n), 0);
const trangThaiDon = (id) => sql(`SELECT status FROM trading.orders WHERE id = '${id}'`).status;

async function vongMua(dau, gia) {
  const io = layIo();
  const khoa = () => `vong-5l4-${randomUUID()}`;
  const dlqDau = dlq();
  admin = await vao(e.ADMIN_EMAIL ?? 'admin@flashsale.com', MK_ADMIN);
  const luc = Date.now();
  const c = await admin.lam('tạo chiến dịch', 'POST', '/flash-sale/campaigns', {
    name: 'Chiến dịch thử SP5 lát 4', slug: `thu-sp5-lat-4-${luc}`, startTime: new Date(luc + TRUOC * 1000).toISOString(), endTime: new Date(luc + (TRUOC + BAN_MUA) * 1000).toISOString(),
    maxUserPerSku: 2, queueBatchSize: 10, queueIntervalMs: 2000 });
  cd = c.id;
  await admin.lam(`thêm SKU, ${SUAT} suất giá ${gia}`, 'POST', `/flash-sale/campaigns/${cd}/items`, { items: [{ skuId: sku, flashSalePrice: gia, allocatedStock: SUAT }] });
  kiemKho(dau, 'mượn suất từ ngân sách', SUAT, 0);
  await admin.lam('lên lịch', 'POST', `/flash-sale/campaigns/${cd}/schedule`);
  console.log(`        chiến dịch ${cd}, slug ${c.slug}`);
  await ngu(500);
  await cho('nạp sẵn', Math.max(0, chienDich().mo - 300_000 - Date.now()) / 1000 + 5, () => chienDich().status === 'PRE_WARMING');

  const nguoi = [];
  for (const m of emails) nguoi.push(await nguoiMua(io, BASE, m));
  doi('ba socket nối qua proxy, vào phòng chiến dịch', true);
  const [a, b, x] = nguoi;
  await cho('mở bán', Math.max(0, chienDich().mo - Date.now()) / 1000 + 5, () => chienDich().status === 'ACTIVE', () => `trễ ${tre('flash_sale.campaign.activated', 'start_time')} s so với giờ hẹn`);

  const duong = `/flash-sale/campaigns/${cd}`;
  const tu = (r, st, ma) => [r.st === st && r.ma === ma, `${r.st} ${r.ma}`];
  doi('chưa được gọi thì không mua được', ...tu(await x.gui('POST', `${duong}/purchase`, { skuId: sku, quantity: 1 }, khoa()), 400, 'FLASH_SALE_CHECKOUT_TOKEN_MISSING'));
  await Promise.all(nguoi.map((n, i) => n.lam(`người ${i + 1} vào phòng chờ`, 'POST', `${duong}/queue/join`)));
  await cho('cả ba được gọi (checkout_ready tới socket)', 15, () => nguoi.every((n) => n.dem('checkout_ready') > 0));
  const vt = await Promise.all(nguoi.map((n) => n.gui('GET', `${duong}/queue/position`)));
  doi('ai cũng có vé', vt.every((r) => r.d?.status === 'CHECKOUT_READY'), vt.map((r) => r.d?.status).join(', '));

  const k1 = khoa();
  const d1 = await a.lam('người 1 mua 1 suất', 'POST', `${duong}/purchase`, { skuId: sku, quantity: 1 }, k1);
  donTreo.set(d1.id, a);
  const lai = await a.gui('POST', `${duong}/purchase`, { skuId: sku, quantity: 1 }, k1);
  doi('gửi lại cùng khoá ra đúng đơn đó', lai.st === 201 && lai.d.id === d1.id, `${lai.st} ${lai.d?.id ?? lai.ma}`);
  const d2 = await b.lam('người 2 mua 2 suất', 'POST', `${duong}/purchase`, { skuId: sku, quantity: 2 }, khoa());
  donTreo.set(d2.id, b);
  doi('quá hạn mức thì bị từ chối', ...tu(await x.gui('POST', `${duong}/purchase`, { skuId: sku, quantity: 3 }, khoa()), 409, 'FLASH_SALE_USER_LIMIT_EXCEEDED'));
  kiemKho(dau, 'kho sau hai đơn', SUAT - 3, 3);
  doi('Redis trừ đúng 3 suất', suat() === SUAT - 3, suat());
  await cho('hai người mua được báo thành công', 5, () => [a, b].every((n) => n.nhan.some(([t, d]) => t === 'order_result' && d.status === 'success')));

  await a.lam('người 1 tạo payment MOCK', 'POST', '/payments', { groupId: d1.groupId, provider: 'MOCK', returnUrl: (e.FRONTEND_URL ?? 'http://localhost:3000') + '/checkout/return' }, khoa());
  await cho('cổng MOCK xác nhận, đơn 1 sang PAID', 40, () => trangThaiDon(d1.id) === 'PAID');
  donTreo.delete(d1.id);

  console.log('        đơn 2 không trả tiền: chờ order-expiry huỷ, chừng 15 phút');
  await ngu(Math.max(0, Date.parse(d2.createdAt) + 890_000 - Date.now()));
  await cho('đơn 2 tự huỷ', 120, () => trangThaiDon(d2.id) === 'CANCELLED', () => `${Math.round((Date.now() - Date.parse(d2.createdAt)) / 1000)} s sau khi đặt`);
  donTreo.delete(d2.id);
  doi('vẫn đang bán', chienDich().status === 'ACTIVE', chienDich().status);
  await cho('2 suất về chiến dịch', 30, () => suat() === SUAT - 1 && kho().fs_ban === dau.fs_ban + 1);
  kiemKho(dau, 'kho sau khi đơn 2 huỷ', SUAT - 1, 1);
  const daBan = sql(`SELECT sold_count so FROM marketing.flash_sale_items WHERE campaign_id = '${cd}'`).so;
  const conSong = sql(`SELECT coalesce(sum(i.quantity), 0)::int so FROM trading.orders o JOIN trading.order_items i ON i.order_id = o.id
    WHERE o.status <> 'CANCELLED' AND i.sku_info->>'campaignId' = '${cd}'`).so;
  doi('sold_count bằng số suất trong đơn chưa huỷ', daBan === 1 && conSong === 1, `${daBan} / ${conSong}`);

  await cho('kết thúc', Math.max(0, chienDich().ket - Date.now()) / 1000 + 8, () => chienDich().status === 'ENDED', () => `trễ ${tre('flash_sale.campaign.ended', 'end_time')} s so với giờ hẹn`);
  await cho('Redis sạch khoá', 20, () => khoaCua(cd).length === 0);
  kiemKho(dau, 'suất thừa về ngân sách, còn đúng 1 suất đã bán thật', 0, 1);
  const k = kho();
  doi('kho thường không đổi, không số nào âm', k.ton === dau.ton && k.giu === dau.giu && Object.values(k).every((v) => v >= 0), `tồn ${k.ton}, đang giữ ${k.giu}; ${gon(k)}`);
  await cho('outbox không kẹt', 30, () => sql(`SELECT count(*)::int so FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at >= '${new Date(luc).toISOString()}'`).so === 0);
  doi('DLQ không tăng', dlq() === dlqDau, `${dlqDau} → ${dlq()}`);
  doi('không lượt nào 5xx', loi5xx.length === 0, loi5xx.join(', '));
}

// ── Vòng 3: sáu route quản trị ──────────────────────────────────────────────

async function vongQuanTri(dau, gia) {
  admin = await vao(e.ADMIN_EMAIL ?? 'admin@flashsale.com', MK_ADMIN);
  const luc = Date.now();
  const gio = (s) => new Date(luc + s * 1000).toISOString();
  const c = await admin.lam('tạo chiến dịch', 'POST', '/flash-sale/campaigns', {
    name: 'Chiến dịch thử SP5 lát 3', slug: `thu-sp5-lat-3-${luc}`, startTime: gio(3600), endTime: gio(3780) });
  cd = c.id;
  console.log(`        chiến dịch ${cd}, slug ${c.slug}`);
  const s = await admin.lam('sửa tên và hạn mức', 'PATCH', `/flash-sale/campaigns/${cd}`, { name: 'Chiến dịch thử SP5 lát 3 (đã sửa)', maxUserPerSku: 2 });
  doi('sửa trả đúng giá trị mới', s.name.endsWith('(đã sửa)') && s.maxUserPerSku === 2, `${s.maxUserPerSku}`);
  const them = () => admin.lam(`thêm SKU, ${SUAT} suất giá ${gia}`, 'POST', `/flash-sale/campaigns/${cd}/items`, { items: [{ skuId: sku, flashSalePrice: gia, allocatedStock: SUAT }] });
  const [it] = await them();
  kiemKho(dau, 'mượn suất từ ngân sách', SUAT, 0);
  await admin.lam('xoá item', 'DELETE', `/flash-sale/campaigns/${cd}/items/${it.id}`);
  kiemKho(dau, 'xoá item trả suất về', 0, 0);
  await them();
  kiemKho(dau, 'thêm lại', SUAT, 0);
  const l = await admin.lam('lên lịch', 'POST', `/flash-sale/campaigns/${cd}/schedule`);
  doi('đã hẹn', l.status === 'SCHEDULED', l.status);
  const h = await admin.lam('huỷ', 'POST', `/flash-sale/campaigns/${cd}/cancel`);
  doi('đã huỷ', h.status === 'CANCELLED', h.status);
  doi('kho của SKU bằng lúc đầu', isDeepStrictEqual(kho(), dau), gon(kho()));
  doi('không có khoá Redis của chiến dịch', khoaCua(cd).length === 0, khoaCua(cd).join(' '));
  await cho('nhật ký có đủ tạo, lên lịch, huỷ', 10,
    () => sql(`SELECT string_agg(action, ',' ORDER BY action) a FROM platform.audit_logs WHERE entity_type = 'FlashSaleCampaign' AND entity_id = '${cd}'`).a
      === 'flash_sale.campaign.cancelled,flash_sale.campaign.created,flash_sale.campaign.scheduled');
}

// ── Chạy ────────────────────────────────────────────────────────────────────

const dau = kho();
const gia = sql(`SELECT price::float8 g, status, (SELECT count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED', 'PRE_WARMING', 'ACTIVE')) dang FROM catalog.product_skus WHERE id = '${sku}'`);
const vuong = [];
if (!dau) vuong.push('SKU không có dòng kho');
else if (che === 'don' && dau.ton - dau.giu < 1) vuong.push('SKU hết hàng thường');
else if (che !== 'don' && dau.ngan_sach < SUAT) vuong.push(`SKU chỉ còn ${dau.ngan_sach} suất ngân sách, cần ${SUAT}`);
if ((che === 'chien-dich' || che === 'mua') && gia?.dang) vuong.push(`đang có ${gia.dang} chiến dịch hẹn hay mở`);
if (che === 'mua' && !sql(`SELECT 1 co FROM platform.feature_flags WHERE name = 'flash_sale_kill_switch' AND enabled AND rollout_percentage >= 100`))
  vuong.push('công tắc flash_sale_kill_switch chưa bật cho mọi người: purchase sẽ trả 503');
if (che !== 'don' && !(gia?.g >= 2)) vuong.push('giá SKU quá thấp');
if (che === 'don' && sql(`SELECT count(*) so FROM trading.cart_items i JOIN trading.carts c ON c.id = i.cart_id JOIN iam.users u ON u.id = c.user_id WHERE u.email = '${emails[0]}'`).so) vuong.push('giỏ của người mua phải trống');
for (const [ten, goc] of [['proxy', BASE], ['Go', GO], ['Nest', NEST]])
  if (!(await fetch(goc + '/api/v1/flash-sale/campaigns', { signal: AbortSignal.timeout(5000) }).then((r) => r.ok, () => false))) vuong.push(`${ten} (${goc}) không trả lời`);
if (vuong.length) dungLai('chưa đủ điều kiện: ' + vuong.join('; '));
console.log(`SKU ${sku}: tồn ${dau.ton}, đang giữ ${dau.giu}; flash sale ${gon(dau)}`);
if (thu) { console.log('đủ điều kiện; --thu nên không ghi gì'); process.exit(0); }

try {
  const nua = () => String(Math.floor(gia.g / 2));
  await { don: () => vongDon(dau), 'quan-tri': () => vongQuanTri(dau, nua()), 'chien-dich': () => vongChienDich(dau, nua()), mua: () => vongMua(dau, nua()) }[che]();
} catch (x) {
  truot++;
  console.log(x.message);
} finally {
  await don();
}
console.log(truot ? `${truot} bước TRƯỢT` : 'mọi bước ĐẠT');
process.exit(truot ? 1 : 0);

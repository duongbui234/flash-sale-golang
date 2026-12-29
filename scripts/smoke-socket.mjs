#!/usr/bin/env node
// scripts/smoke-socket.mjs — kiểm máy chủ Socket.IO sau proxy bằng socket.io-client của frontend
// (SP6 lát 3, docs/runbook-sp6-lat3.md). Không phát sự kiện nào lên Redis.
//
//   BASE=http://localhost:8010 MONG=go SMOKE_EMAIL=user_049991@flashsale.com node scripts/smoke-socket.mjs
//
// Env:
//   BASE            mặc định http://localhost:8010
//   MONG            go | nest: bên phải trả lời. Vắng thì chỉ in ra
//   SMOKE_EMAIL     bắt buộc; tài khoản USER dự trữ, như scripts/smoke-sp3.sh
//   SMOKE_PASSWORD  mặc định $SEED_USER_PASSWORD
//   SMOKE_XFF       X-Forwarded-For, mặc định 10.150.6.3 (login giới hạn theo IP)
//   GIU             giữ kết nối bao nhiêu giây trước khi đăng xuất, mặc định 0; từ 50 trở lên thì
//                   kiểm luôn ping. Mọi sự kiện nhận được trong lúc giữ đều in ra
//   NEST_BACKEND    mặc định /home/ddevtk/code/flash-sale/backend (lấy frontend/node_modules bên cạnh)
//
// Tác dụng phụ duy nhất: một lần login và logout của tài khoản smoke (2 dòng audit, khoá rate limit).
// Thoát 0 khi mọi ca đạt, 1 khi có ca trượt, 2 khi sai tham số hay login hỏng.
import { randomUUID } from 'node:crypto';
import { createRequire } from 'node:module';

const { BASE = 'http://localhost:8010', MONG, SMOKE_EMAIL, SEED_USER_PASSWORD, SMOKE_PASSWORD = SEED_USER_PASSWORD, SMOKE_XFF = '10.150.6.3', GIU = '0', NEST_BACKEND = '/home/ddevtk/code/flash-sale/backend' } = process.env;
if (!SMOKE_EMAIL || !SMOKE_PASSWORD || /admin|seller/.test(SMOKE_EMAIL) || (MONG && !['go', 'nest'].includes(MONG))) {
  console.error('cần SMOKE_EMAIL (tài khoản USER dự trữ) và SMOKE_PASSWORD hay SEED_USER_PASSWORD; MONG là go hay nest');
  process.exit(2);
}
const { Manager } = createRequire(NEST_BACKEND + '/../frontend/package.json')('socket.io-client');
const ngu = (ms) => new Promise((r) => setTimeout(r, ms));
let truot = 0;
const ca = (dat, ten, them = '') => { if (!dat) truot++; console.log((dat ? 'ĐẠT   ' : 'TRƯỢT ') + ten + (them && ': ' + them)); };
const doi = async (f, han = 5000) => { for (const het = Date.now() + han; Date.now() < het; await ngu(10)) if (f()) return true; return false; };

// Go từ chối polling (ID-064), Nest mở phiên polling: cách phân biệt chắc nhất từ bên ngoài.
const p = await fetch(BASE + '/socket.io/?EIO=4&transport=polling');
const ben = p.status === 400 && (await p.text()) === '{"code":0,"message":"Transport unknown"}' ? 'go' : p.status === 200 ? 'nest' : 'lạ, mã ' + p.status;
ca(MONG ? ben === MONG : ben === 'go' || ben === 'nest', 'bên trả lời', ben);

const H = { 'Content-Type': 'application/json', 'X-Forwarded-For': SMOKE_XFF };
const dn = await fetch(BASE + '/api/v1/auth/login', { method: 'POST', headers: H, body: JSON.stringify({ email: SMOKE_EMAIL, password: SMOKE_PASSWORD }) });
if (dn.status !== 201) {
  console.error('login: ' + dn.status + ' (cần 201)');
  process.exit(2);
}
const { accessToken } = (await dn.json()).data;
const cookie = dn.headers.getSetCookie().map((c) => c.split(';')[0]).join('; ');
const xsrf = /XSRF-TOKEN=([^;]*)/.exec(cookie)?.[1] ?? '';

const noi = (token) => {
  const m = new Manager(BASE, { transports: ['websocket'], autoConnect: false, reconnectionDelay: 500, reconnectionDelayMax: 1000 });
  const t = { nhat: [], s: {} };
  for (const n of ['/flash-sale', '/notifications']) {
    const s = (t.s[n] = m.socket(n, { auth: { token } }));
    s.on('connect', () => t.nhat.push(n + ' connect'));
    s.on('disconnect', (ly) => t.nhat.push(n + ' disconnect ' + ly));
    s.on('connect_error', (e) => t.nhat.push(n + ' connect_error ' + e.message));
    s.onAny((ten, d) => { t.nhat.push(n + ' ' + ten + ' ' + JSON.stringify(d)); console.log('      nhận ' + n + ' ' + ten + ' ' + JSON.stringify(d).slice(0, 200)); });
    s.connect();
  }
  t.co = (dau) => t.nhat.some((x) => x.startsWith(dau));
  return t;
};

const xau = noi('hỏng');
ca(await doi(() => xau.co('/flash-sale disconnect io server disconnect') && xau.co('/notifications disconnect io server disconnect')) && !xau.co('/flash-sale connect_error'),
  'token hỏng: nối được rồi bị ngắt, không phải connect_error');
for (const s of Object.values(xau.s)) s.disconnect();

const t = noi(accessToken), cd = randomUUID();
ca(await doi(() => t.co('/flash-sale connect') && t.co('/notifications connect')), 'nối hai namespace');
t.s['/flash-sale'].emit('subscribe_campaign', { campaignId: cd });
ca(await doi(() => t.co(`/flash-sale subscribed {"campaignId":"${cd}"}`)), 'subscribe_campaign');
t.s['/flash-sale'].emit('subscribe_campaign', { campaignId: 'x' });
ca(await doi(() => t.co('/flash-sale error {"reason":"INVALID_CAMPAIGN_ID"}')), 'subscribe_campaign với id sai');
await ngu(Math.max(1000, Number(GIU) * 1000));
ca(!t.nhat.some((x) => x.includes(' disconnect ') || x.includes('connect_error')), `còn nối sau ${GIU} giây`, t.nhat.filter((x) => x.includes('disconnect')).join('; '));

const luc = Date.now();
const dx = await fetch(BASE + '/api/v1/auth/logout', { method: 'POST', headers: { ...H, Authorization: 'Bearer ' + accessToken, 'X-XSRF-TOKEN': xsrf, Cookie: cookie } });
ca(dx.ok, 'logout', String(dx.status));
const ngat = await doi(() => t.co('/flash-sale disconnect io server disconnect') && t.co('/notifications disconnect io server disconnect'));
ca(ngat && Date.now() - luc < 2000, 'đăng xuất ngắt cả hai namespace', ngat ? Date.now() - luc + ' ms kể cả lượt HTTP' : t.nhat.join('; '));
console.log(truot ? `${truot} ca trượt` : 'mọi ca đạt');
process.exit(truot ? 1 : 0);

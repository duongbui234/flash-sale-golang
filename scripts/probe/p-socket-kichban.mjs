#!/usr/bin/env node
// scripts/probe/p-socket-kichban.mjs — bộ kịch bản socket của SP6 lát 3, chạy Y NGUYÊN với máy
// chủ Nest rồi máy chủ Go bằng socket.io-client 4.8.4 của frontend. TestKichBanSocket (cmd/api)
// chạy nó bốn lượt và so kết quả.
//
//   node p-socket-kichban.mjs <url qua proxy> <url thẳng máy chủ> [tat]
//
// Env: JWT_SECRET, REDIS_HOST, REDIS_PORT (Redis TẠM, nơi hai bên tra phiên).
// Khi cần phát sự kiện hay ngắt phiên, in {"lenh": …} rồi chờ một dòng trả lời trên stdin.
// Cuối cùng in {"ketQua": {ca: …}}. id, sid và giờ được thay bằng nhãn để so được giữa các lượt.
// Các ca chạy song song, nên cả bộ mất khoảng 50 giây (ca dài nhất chờ hết 45 giây không pong).
import { createHmac, randomUUID } from 'node:crypto';
import http from 'node:http';
import { createRequire } from 'node:module';
import readline from 'node:readline';

const [URL_PROXY, URL_THANG, CHE_DO] = process.argv.slice(2);
const { NEST_BACKEND = '/home/ddevtk/code/flash-sale/backend', JWT_SECRET, REDIS_HOST, REDIS_PORT } = process.env;
if (!URL_THANG || !JWT_SECRET || !REDIS_PORT || REDIS_PORT === '6379') {
  console.error('p-socket-kichban: thiếu url, JWT_SECRET, hay REDIS_PORT không phải Redis tạm');
  process.exit(2);
}
const reqFE = createRequire(NEST_BACKEND + '/../frontend/package.json');
const { Manager } = reqFE('socket.io-client');
const WebSocket = createRequire(createRequire(reqFE.resolve('socket.io-client')).resolve('engine.io-client'))('ws');
const Redis = createRequire(NEST_BACKEND + '/package.json')('ioredis');
const redis = new (Redis.default ?? Redis)({ host: REDIS_HOST, port: Number(REDIS_PORT) });

const ngu = (ms) => new Promise((r) => setTimeout(r, ms));
const doi = async (ten, f, han = 10_000) => {
  for (const het = Date.now() + han; !f(); await ngu(10)) if (Date.now() > het) throw new Error('chờ quá lâu: ' + ten);
};
const nhan = new Map(); // id thật → nhãn
const id = (ten) => { const x = randomUUID(); nhan.set(x, ten); return x; };
const che = (v) => {
  let s = JSON.stringify(v);
  for (const [x, ten] of nhan) s = s.replaceAll(x, ten).replaceAll(x.toUpperCase(), ten.toUpperCase());
  return JSON.parse(s.replace(/\\"sid\\":\\"[A-Za-z0-9_-]{20}\\"/g, '\\"sid\\":\\"S\\"').replace(/\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z/g, 'T'));
};

const b64 = (s) => Buffer.from(s).toString('base64url');
const ky = (p, khoa = JWT_SECRET) => {
  const x = b64('{"alg":"HS256","typ":"JWT"}') + '.' + b64(JSON.stringify(p));
  return x + '.' + createHmac('sha256', khoa).update(x).digest('base64url');
};
const giay = () => Math.floor(Date.now() / 1000);
// phien tạo một người dùng (hay thêm phiên cho người có sẵn) với phiên còn sống.
const phien = async (user = id('U'), { exp = giay() + 600, song = true, chan = false, ...them } = {}) => {
  const sid = id('SID');
  if (song) await redis.set('session:' + sid, '1', 'EX', 300);
  if (chan) await redis.set('blocklist:sid:' + sid, '1', 'EX', 300);
  return { user, sid, token: ky({ sub: user, sid, tokenType: 'access', iat: giay(), exp, ...them }) };
};

const traLoi = [];
const lenh = (l) => new Promise((r) => { traLoi.push(r); console.log(JSON.stringify({ lenh: l })); });
readline.createInterface({ input: process.stdin }).on('line', () => traLoi.shift()());

// tab là một thẻ trình duyệt: một Manager như SOCKET_MANAGER_OPTIONS của frontend, chờ nối lại
// ngắn hơn. nhat ghi mọi thứ client thấy, theo thứ tự.
const tab = (token, ds = ['/flash-sale'], khiNoi) => {
  const m = new Manager(URL_PROXY, { transports: ['websocket'], withCredentials: true, autoConnect: false, reconnectionDelay: 200, reconnectionDelayMax: 200, randomizationFactor: 0 });
  const t = { m, nhat: [], s: {}, token };
  for (const n of ds) {
    const s = t.s[n] = m.socket(n, { auth: (cb) => cb(t.token === undefined ? {} : { token: t.token }) });
    s.on('connect', () => { t.nhat.push([n, 'connect']); khiNoi?.(s); });
    s.on('disconnect', (ly) => t.nhat.push([n, 'disconnect', ly]));
    s.on('connect_error', (e) => t.nhat.push([n, 'connect_error', e.message]));
    s.onAny((...a) => t.nhat.push([n, ...a]));
  }
  t.co = (n, ...a) => t.nhat.some((x) => JSON.stringify(x.slice(0, a.length + 1)) === JSON.stringify([n, ...a]));
  t.noi = async () => {
    for (const s of Object.values(t.s)) s.connect();
    await doi('tab nối', () => ds.every((n) => t.co(n, 'connect') || t.co(n, 'connect_error')));
    await ngu(1000); // vào phòng xảy ra sau "connect", client không nhìn thấy
    return t;
  };
  t.dangKy = async (cd) => {
    const truoc = t.nhat.length;
    t.s['/flash-sale'].emit('subscribe_campaign', { campaignId: cd });
    await doi('subscribed', () => t.nhat.length > truoc);
  };
  return t;
};

// tho là client WebSocket thô: gửi lần lượt từng khung trong gui ("?x" = chờ tới khi nhận được
// khung bắt đầu bằng x; số = nghỉ), trả về mọi khung nhận được và kết nối còn hay đóng sau cho
// ms. Nest xử lý vài gói ở nhịp sau (process.nextTick), nên hai gói tới cùng lúc có thể bị coi
// là sai trạng thái; kịch bản chờ giữa hai gói như client thật.
const tho = async (gui, { cho = 1500, pong = true, headers = {}, q = 'EIO=4&transport=websocket', url = URL_PROXY } = {}) => {
  const ws = new WebSocket(url.replace('http', 'ws') + '/socket.io/?' + q, { headers });
  const nhat = [], luc = Date.now();
  let dong;
  ws.on('error', () => {});
  ws.on('message', (b, nhiPhan) => { const s = String(b); nhat.push(nhiPhan ? { nhiPhan: s } : s); if (s === '2' && pong) ws.send('3'); });
  ws.on('close', (ma) => { dong ??= { dong: ma, giay: 5 * Math.round((Date.now() - luc) / 5000) }; });
  ws.on('unexpected-response', (_, res) => {
    let s = '';
    res.on('data', (x) => (s += x)).on('end', () => (dong = { ma: res.statusCode, than: s, loai: res.headers['content-type'] }));
  });
  await doi('bắt tay', () => ws.readyState === 1 || dong);
  for (const g of gui) {
    if (typeof g === 'number') await ngu(g);
    else if (typeof g === 'string' && g[0] === '?') await doi('khung ' + g, () => dong || nhat.some((x) => String(x).startsWith(g.slice(1))));
    else if (ws.readyState === 1) ws.send(g);
  }
  for (const het = Date.now() + cho; !dong && Date.now() < het; ) await ngu(10);
  const ra = [...nhat, dong ?? 'còn mở'];
  ws.terminate();
  return ra;
};

const hoi = (method, duong, headers = {}) => new Promise((ok, loi) => {
  http.request(URL_THANG + duong, { method, headers, agent: false }, (res) => {
    let s = '';
    res.on('data', (x) => (s += x)).on('end', () => {
      const h = Object.fromEntries(['content-type', 'vary', 'access-control-allow-origin', 'access-control-allow-credentials', 'access-control-allow-methods', 'access-control-allow-headers'].filter((k) => res.headers[k]).map((k) => [k, res.headers[k]]));
      ok({ ma: res.statusCode, than: s.length > 300 ? 'dài' : s.replace(/"sid":"[^"]{20}"/, '"sid":"S"'), h });
    });
  }).on('error', loi).end();
});

const FS = '/flash-sale', TB = '/notifications';
const vao = (n, token) => `40${n},` + JSON.stringify({ token });
const dk = (cd, ...them) => `42${FS},` + JSON.stringify(['subscribe_campaign', { campaignId: cd }, ...them]);
const ca = {
  async 'su-kien'() {
    const cd = id('CD'), cd2 = id('CD2'), a = await phien(id('A')), b = await phien(id('B'));
    const [a1, a2, b1] = await Promise.all([tab(a.token, [FS, TB]).noi(), tab(a.token).noi(), tab(b.token, [FS, TB]).noi()]);
    await a1.dangKy(cd); await b1.dangKy(cd); await b1.dangKy(cd2);
    const stocks = { [id('SKU1')]: 5, [id('SKU2')]: 0, [id('SKU3')]: 70000 };
    await lenh({ phat: 'checkout_ready', user: a.user, duLieu: { campaignId: cd, expiresInSeconds: 300, message: 'Đến lượt bạn! 🎉' } });
    await lenh({ phat: 'stock_update', cd, duLieu: { campaignId: cd, stocks } });
    await lenh({ phat: 'queue_position', cd, duLieu: { totalInQueue: 1234, lastBatchSize: 50 } });
    await lenh({ phat: 'order_result', user: b.user, duLieu: { campaignId: cd, status: 'success', orderId: id('DON'), message: 'Đặt hàng thành công' } });
    await lenh({ phat: 'order_result', user: id('KHAC'), duLieu: { campaignId: cd, status: 'failed', message: 'của người khác' } });
    await lenh({ phat: 'notification:new', user: a.user, duLieu: { id: id('TB'), type: 'ORDER_PAID', title: 'Đơn "mới" <b>', body: 'a\u2028b', metadata: { orderId: id('DON2'), ds: [1, 2.5] } } });
    await lenh({ phat: 'notification:unread-count', user: a.user, duLieu: { count: 7 } });
    await lenh({ phat: 'notification:read', user: b.user, duLieu: { id: id('TB2') } });
    await lenh({ phat: 'campaign_ended', cd: cd2, duLieu: { campaignId: cd2 } });
    await lenh({ phat: 'campaign_ended', cd, duLieu: { campaignId: cd } });
    for (const t of [a1, b1]) await doi('campaign_ended', () => t.co(FS, 'campaign_ended', { ...t.nhat.at(-1)[2] }) && t.nhat.some((x) => x[1] === 'campaign_ended' && x[2].campaignId === cd));
    await doi('checkout_ready', () => a2.nhat.length >= 2);
    await ngu(500);
    return { a1: a1.nhat, a2: a2.nhat, b1: b1.nhat };
  },
  async 'dang-ky'() {
    const cd = id('CD'), t = await tab((await phien()).token).noi(), s = t.s[FS];
    let ack = 0;
    await t.dangKy(cd);
    s.emit('subscribe_campaign', { campaignId: cd, thua: 1 }, () => ack++);
    s.emit('unsubscribe_campaign', { campaignId: cd }, () => ack++);
    for (const x of [undefined, null, {}, 'x', 7, [], { campaignId: 7 }, { campaignId: '' }, { campaignId: cd + ' ' }, { campaignId: '00000000-0000-9000-8000-000000000000' }]) s.emit('subscribe_campaign', x);
    s.emit('subscribe_campaign');
    s.emit('subscribe_campaign', { campaignId: cd }, 1); // thừa tham số
    s.emit('unsubscribe_campaign', {});
    s.emit('khong-co', 1, () => ack++);
    s.emit('subscribe_campaign', { campaignId: cd.toUpperCase() }); // phòng của chữ hoa là phòng khác
    await doi('đủ trả lời', () => t.nhat.length >= 18);
    await lenh({ phat: 'queue_position', cd, duLieu: { totalInQueue: 1, lastBatchSize: 1 } });
    await ngu(500);
    return { nhat: t.nhat, ack };
  },
  async 'token-hong'() {
    const con = await phien(), ra = {};
    const ds = {
      'thiếu': undefined, 'null': null, 'rỗng': '', 'rác': 'a.b.c', 'số': 7, 'sai khoá': ky({ sub: con.user, sid: con.sid, tokenType: 'access', exp: giay() + 600 }, 'khac'),
      'refresh': (await phien(undefined, { tokenType: 'refresh' })).token, 'hết hạn': (await phien(undefined, { exp: giay() - 5 })).token,
      'mất phiên': (await phien(undefined, { song: false })).token, 'bị chặn': (await phien(undefined, { chan: true })).token,
      'thiếu sid': ky({ sub: con.user, tokenType: 'access', exp: giay() + 600 }), 'không exp': ky({ sub: con.user, sid: con.sid, tokenType: 'access' }), 'đúng': con.token,
    };
    await Promise.all(Object.entries(ds).map(async ([ten, tk]) => { ra[ten] = [(await tab(tk, [FS]).noi()).nhat, (await tab(tk, [TB]).noi()).nhat]; }));
    return Object.fromEntries(Object.keys(ds).map((k) => [k, ra[k]]));
  },
  // Khung thô mới cho thấy ai đóng kết nối: 41 chỉ một namespace, hay 41 hết rồi đóng.
  async 'token-hong-dong-gi'() {
    const { token } = await phien(), H = { Authorization: 'Bearer ' + token };
    const [fs, tb, caHaiTB, caHaiFS, header, headerThuong, gui41] = await Promise.all([
      tho([vao(FS, 'x')]), tho([vao(TB, 'x')]),
      tho([vao(FS, token), '?40' + FS, vao(TB, 'x')]), tho([vao(TB, token), '?40' + TB, vao(FS, 'x')]),
      tho([`40${FS},`, '?40', dk(id('CD'))], { headers: H }), tho([`40${FS},{}`, '?40'], { headers: { Authorization: 'bearer  ' + token } }),
      // Gói gửi tiếp vào namespace vừa bị rời làm hỏng cả kết nối.
      tho([vao(TB, token), '?40' + TB, vao(FS, 'x'), '?41' + FS, dk(id('CD'))]),
    ]);
    return { fs, tb, caHaiTB, caHaiFS, header, headerThuong, gui41 };
  },
  async 'het-han'() {
    const exp = giay() + 4, a = await phien(undefined, { exp }), t = await tab(a.token, [FS, TB]).noi();
    await doi('hết hạn', () => t.co(FS, 'disconnect') && t.co(TB, 'disconnect'));
    const tre = Date.now() - exp * 1000;
    return { nhat: t.nhat, dungHan: tre > -50 && tre < 1500 };
  },
  // Đăng xuất một phiên: mọi tab của phiên đó rời cả hai namespace, phiên khác của cùng người còn.
  async 'dang-xuat'() {
    const s1 = await phien(id('A')), s2 = await phien(s1.user);
    const [t1, t2, t3] = await Promise.all([tab(s1.token, [FS, TB]).noi(), tab(s1.token, [TB]).noi(), tab(s2.token, [FS, TB]).noi()]);
    await redis.del('session:' + s1.sid);
    const luc = Date.now();
    await lenh({ ngat: s1.sid });
    await doi('bị ngắt', () => t1.co(FS, 'disconnect') && t1.co(TB, 'disconnect') && t2.co(TB, 'disconnect'));
    const nhanh = Date.now() - luc < 1000;
    await ngu(500);
    const truocKhiVaoLai = structuredClone([t1.nhat, t2.nhat, t3.nhat]);
    // reconnectOnServerKick của frontend: lấy token mới rồi connect() từng namespace.
    t1.token = (await phien(s1.user)).token;
    for (const s of Object.values(t1.s)) s.connect();
    await doi('vào lại', () => t1.nhat.filter((x) => x[1] === 'connect').length === 4);
    await ngu(1000);
    await lenh({ phat: 'notification:unread-count', user: s1.user, duLieu: { count: 1 } });
    await doi('nhận lại', () => t1.co(TB, 'notification:unread-count'));
    return { truocKhiVaoLai, nhanh, sau: t1.nhat, conLai: t3.nhat };
  },
  // Mất mạng: client tự nối lại bằng token cũ, vẫn ở phòng của mình, phòng chiến dịch phải đăng ký lại.
  async 'noi-lai'() {
    const cd = id('CD'), a = await phien(), t = await tab(a.token, [FS, TB]).noi();
    await t.dangKy(cd);
    t.m.engine.transport.ws.terminate();
    await doi('nối lại', () => t.nhat.filter((x) => x[1] === 'connect').length === 4);
    await ngu(1000);
    await lenh({ phat: 'queue_position', cd, duLieu: { totalInQueue: 1, lastBatchSize: 1 } });
    await lenh({ phat: 'checkout_ready', user: a.user, duLieu: { campaignId: cd, expiresInSeconds: 1, message: 'sau' } });
    await doi('nhận lại', () => t.co(FS, 'checkout_ready'));
    await t.dangKy(cd);
    await lenh({ phat: 'queue_position', cd, duLieu: { totalInQueue: 2, lastBatchSize: 2 } });
    await doi('nhận phòng', () => t.co(FS, 'queue_position'));
    return t.nhat;
  },
  async 'tin-som'() { // như frontend: gửi subscribe ngay trong "connect", trước khi xác thực xong
    const cd = id('CD'), t = await tab((await phien()).token, [FS], (s) => s.emit('subscribe_campaign', { campaignId: cd })).noi();
    await lenh({ phat: 'queue_position', cd, duLieu: { totalInQueue: 1, lastBatchSize: 1 } });
    await doi('nhận phòng', () => t.co(FS, 'queue_position'));
    return t.nhat;
  },
  async 'namespace'() {
    const { token } = await phien(), t = await tab(token, [FS, '/la', '/']).noi();
    return { nhat: t.nhat.sort((a, b) => (String(a) < String(b) ? -1 : 1)), tho: await tho(['40/la,', '40', '?40{', '42["x"]', '40/flash-sale?a=1,']) };
  },
  async 'khung-hong'() {
    const { token } = await phien(), v = [vao(FS, token), '?40'], ra = {};
    const day = (n) => { const d = `42${FS},["x","`, c = '"]'; return d + 'a'.repeat(n - d.length - c.length) + c; };
    const ds = {
      'rác': ['rác'], 'rỗng': [''], '4': ['4'], 'ping của client': [...v, '2'], 'pong thừa': [...v, '3', '3'], 'open': [...v, '0'], 'đóng': [...v, '1'], 'noop': [...v, '6'],
      'upgrade': [...v, '5'], 'message lạ': [...v, '49'], 'json hỏng': [...v, `42${FS},["x"`], 'không phải mảng': [...v, `42${FS},{}`], 'chưa vào': [`42${FS},["x"]`], 'vào hai lần': [...v, vao(FS, token)],
      'auth hỏng': [`40${FS},{`], 'auth mảng': [`40${FS},[]`], 'ack': [...v, `43${FS},1[]`], 'rời rồi vào lại': [...v, `41${FS},`, 200, vao(FS, token)],
      'đúng trần': [...v, day(1e6)], 'quá trần': [...v, day(1e6 + 1)], 'khung nhị phân': [...v, Buffer.from([1, 2, 3])],
    };
    await Promise.all(Object.entries(ds).map(async ([ten, g]) => { ra[ten] = await tho(g); }));
    return Object.fromEntries(Object.keys(ds).map((k) => [k, ra[k]]));
  },
  async 'ping-co-pong'() { return tho([vao(FS, (await phien()).token)], { cho: 48_500 }); },
  async 'ping-khong-pong'() { return tho([vao(FS, (await phien()).token)], { cho: 55_000, pong: false }); },
  async 'khong-vao-namespace'() { return tho([], { cho: 55_000 }); },
  async 'http'() {
    const ds = [['GET', '?EIO=4'], ['GET', '?EIO=4&transport=la'], ['GET', '?EIO=4&transport=websocket'], ['POST', '?EIO=4&transport=websocket'], ['GET', '?EIO=4&transport=websocket&sid=khong-co'], ['OPTIONS', '?EIO=4&transport=websocket']];
    const ra = {};
    for (const [m, q] of ds) ra[m + ' ' + q] = await hoi(m, '/socket.io/' + q, { Origin: 'http://la.example', ...(m === 'OPTIONS' ? { 'Access-Control-Request-Headers': 'x-a' } : {}) });
    for (const q of ['EIO=4', 'EIO=4&transport=websocket&sid=khong-co']) ra['nâng cấp ' + q] = await tho([], { q, url: URL_THANG });
    return ra;
  },
  async 'http-polling'() { return { mo: await hoi('GET', '/socket.io/?EIO=4&transport=polling'), sid: await hoi('GET', '/socket.io/?EIO=4&transport=polling&sid=khong-co'), bundle: await hoi('GET', '/socket.io/socket.io.js'), nangCap: await tho([], { q: 'EIO=4&transport=polling', url: URL_THANG }) }; },
  async 'su-kien-nhi-phan'() { return tho([vao(FS, (await phien()).token), '?40', `451-${FS},["x",{"_placeholder":true,"num":0}]`]); },
  async 'eio-3'() { return tho([], { q: 'EIO=3&transport=websocket', url: URL_THANG }); },
};
// Máy chủ tắt: client phải thấy "transport close" và tự nối lại, không phải "io server disconnect".
const tat = {
  async 'tat'() {
    const t = await tab((await phien()).token, [FS, TB]).noi();
    let thu = 0;
    t.m.on('reconnect_attempt', () => thu++);
    await lenh({ tat: true });
    await doi('thấy đứt và thử lại', () => t.co(FS, 'disconnect') && t.co(TB, 'disconnect') && thu > 0);
    return t.nhat.filter((x) => x[1] !== 'connect_error');
  },
};

const kq = {};
const chay = Object.entries(CHE_DO === 'tat' ? tat : ca);
await Promise.all(chay.map(async ([ten, f]) => { try { kq[ten] = await f(); } catch (e) { kq[ten] = { loi: e.message }; } }));
console.log(JSON.stringify({ ketQua: che(Object.fromEntries(chay.map(([k]) => [k, kq[k]]))) }));
process.exit(0);

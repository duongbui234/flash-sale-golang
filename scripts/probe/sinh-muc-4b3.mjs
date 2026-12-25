#!/usr/bin/env node
// scripts/probe/sinh-muc-4b3.mjs — sinh test/golden/offline/tien.muc.jsonl:
// biến thể một bước cho các route lõi tiền của SP4b lát 3 trên seed
// test/testdb/seed/trading-ks4b3.sql (+ trading-ks4b3.redis.json).
//
//   node scripts/probe/sinh-muc-4b3.mjs test/golden/offline/tien.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan4b3.
import crypto from 'node:crypto';
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user2: [U('000000049945'), 'off-user2'], // không giỏ
  user3: [U('000000049942'), 'off-user3'], // không chọn dòng nào
  user4: [U('000000049943'), 'off-user4'], // giá lẻ cũ
  user5: [U('000000049948'), 'off-user5'], // ví rỗng
  user6: [U('000000049949'), 'off-user6'], // giỏ CHECKOUT
};

const dong = [];
function muc(id, method, path, { auth = 'USER', csrf = 'co', body, ct = JSON_CT, phien } = {}) {
  const m = { module: 'tien', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'tien-off-' + id, muc: m });
}
// Không token, token rác, CSRF lệch hay thiếu, ba role và mọi phiên thêm.
function caGuard(tien, method, path, body) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
  muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { auth: r, body });
  for (const p of Object.keys(PHIEN)) muc(`${tien}-${p}`, method, path, { phien: p, body });
}

// ── POST /checkout/preview-discount ───────────────────────────────────────
const XEM = '/checkout/preview-discount';
const xem = (id, body, opt = {}) => muc(`xem-${id}`, 'POST', XEM, { ...opt, body });
const ma = (...couponCodes) => ({ couponCodes });
caGuard('xem', 'POST', XEM, ma('NT10'));
const MOI_MA = ['NT10', 'NT125', 'NT33', 'NTCD', 'NTTAT', 'NTHET', 'NTSAP', 'NTCP', 'NTXOA', 'NTLUOT', 'NTCON', 'NTMIN', 'NTMIN1', 'NTVI', 'NTDUNG',
  'NTVIHET', 'TẾT 50%', 'S1A', 'S1B', 'S2P', 'S2CAO', 'S9', 'VC30', 'VC999', 'VCIT', 'VCPT', 'VCMIN', 'KHONGCO'];
for (const c of MOI_MA) xem(`ma-${c.toLowerCase().normalize('NFD').replace(/[^a-z0-9]+/g, '')}`, ma(c));
for (const c of ['NT125', 'S1A', 'VCIT', 'S2P']) xem(`gia-le-${c.toLowerCase()}`, ma(c), { phien: 'user4' });
xem('vi-rong-nhieu', ma('NT10', 'S1A', 'VC30'), { phien: 'user5' });
xem('nt-shop', ma('NT125', 'S1A'));
xem('shop-nt', ma('S1A', 'NT125'));
xem('nt-ship', ma('NT10', 'VCIT'));
xem('hai-shop', ma('S1A', 'S2P'));
xem('hai-shop-dao', ma('S2P', 'S1A'));
xem('du-ba-loai', ma('NT33', 'S1B', 'S2P', 'VC30'));
xem('shop-lam-hut-muc', ma('S1A', 'NTMIN'));
xem('hai-nen-tang', ma('NT10', 'NTCD'));
xem('hai-ship', ma('VCIT', 'VC30'));
xem('hai-ma-mot-shop', ma('S1A', 'S1B'));
xem('chan-nhieu', ma('KHONGCO', 'NTTAT', 'NTMIN1', 'S9', 'S2CAO', 'VCMIN', 'NTVI'));
xem('sai-xen-dung', ma('NTHET', 'NT10', 'KHONGCO', 'VC30'));
xem('ma-lap', ma('NT10', 'NT10'));
xem('ma-thuong', ma('nt10'));
xem('ma-thua-cach', ma(' NT10 '));
xem('ma-html', ma('<b>&"\u2028'));
xem('ma-emoji', ma('😀'));
xem('khong-ma', ma());
xem('ma-rong', ma(''));
xem('ma-rong-xen', ma('', 'NT10', ''));
xem('ma-20', { couponCodes: Array.from({ length: 20 }, (_, i) => `K${i}`) });
xem('ma-21', { couponCodes: Array.from({ length: 21 }, (_, i) => `K${i}`) });
xem('khong-truong', {});
xem('null', { couponCodes: null });
xem('chuoi', { couponCodes: 'NT10' });
xem('so', { couponCodes: 5 });
xem('object', { couponCodes: { 0: 'NT10' } });
xem('phan-tu-so', { couponCodes: ['NT10', 5] });
xem('phan-tu-null', { couponCodes: [null] });
xem('phan-tu-mang', { couponCodes: [['NT10']] });
xem('khoa-la', { couponCodes: ['NT10'], hacker: 1 });
xem('khoa-lap', '{"couponCodes":["KHONGCO"],"couponCodes":["NT10"]}');
xem('mang', [{ couponCodes: ['NT10'] }]);
xem('than-rong', '');
xem('json-hong', '{"couponCodes":[');
xem('text-plain', ma('NT10'), { ct: 'text/plain' });
muc('xem-khong-than', 'POST', XEM);
muc('xem-query', 'POST', XEM + '?couponCodes=NT10', { body: {} });
muc('xem-gach-cuoi', 'POST', XEM + '/', { body: ma('NT10') });
xem('user2-ma-sai', ma('KHONGCO'), { phien: 'user2' });
xem('user3-khong-ma', {}, { phien: 'user3' });

// ── Webhook: GET /webhooks/vnpay/ipn, POST /webhooks/{momo,mock}/ipn ────────
// Ký như p-chuky.mjs, bằng cùng bí mật THỬ.
const HMAC = (bam, khoa, s) => crypto.createHmac(bam, khoa).update(s).digest('hex');
const chuoiQuery = (o) => Object.entries(o).filter(([, v]) => v !== '' && v != null).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
  .map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&');
const TRUONG_MOMO = ['amount', 'extraData', 'message', 'orderId', 'orderInfo', 'orderType', 'partnerCode', 'payType', 'requestId', 'responseTime', 'resultCode', 'transId'];
const PAY = (c, k) => `01900000-0000-7000-8000-000000d0${c}${k}`;
const query = (o) => Object.entries(o).filter(([, v]) => v !== undefined).flatMap(([k, v]) => [].concat(v).map((x) => `${encodeURIComponent(k)}=${encodeURIComponent(x)}`)).join('&');
// Mỗi cổng: tên trường, thân gốc và cách ký. tt = [id, mã giao dịch, tiền, mã kết quả].
const CONG = {
  vnpay: { so: 1, id: 'vnp_TxnRef', gd: 'vnp_TransactionNo', tien: 'vnp_Amount', ma: 'vnp_ResponseCode', chuKy: 'vnp_SecureHash', nhan: 100,
    goc: { vnp_BankCode: 'NCB', vnp_OrderInfo: 'Thanh toan don hang ORD-4B3', vnp_PayDate: '20261114100405', vnp_TmnCode: 'THU4B3' },
    dung: { vnp_ResponseCode: '00', vnp_TransactionStatus: '00' }, hong: { vnp_ResponseCode: '24', vnp_TransactionStatus: '02' },
    ky: (o) => HMAC('sha512', 'bi-mat-thu-vnpay-4b3', chuoiQuery(o)) },
  momo: { so: 2, id: 'orderId', gd: 'transId', tien: 'amount', ma: 'resultCode', chuKy: 'signature', nhan: 1,
    goc: { partnerCode: 'MOMO', requestId: 'rq-1', orderInfo: 'Thanh toan don hang ORD-4B3', orderType: 'momo_wallet', message: 'Thành công.', payType: 'qr',
      responseTime: MS, extraData: '' },
    dung: { resultCode: 0 }, hong: { resultCode: 1006 },
    ky: (o) => HMAC('sha256', 'bi-mat-thu-momo-4b3', 'accessKey=khoa-truy-cap-thu' + TRUONG_MOMO.map((k) => `&${k}=${o[k] == null ? '' : String(o[k])}`).join('')) },
  mock: { so: 3, id: 'mock_TxnRef', gd: 'mock_TransactionNo', tien: 'mock_Amount', ma: 'mock_ResponseCode', chuKy: 'mock_SecureHash', nhan: 1,
    goc: { mock_PayDate: '20261114030405' },
    dung: { mock_ResponseCode: '00', mock_TransactionStatus: '00' }, hong: { mock_ResponseCode: '51', mock_TransactionStatus: '02' },
    ky: (o) => HMAC('sha256', 'bi-mat-thu-mock-4b3', chuoiQuery(o)) },
};
for (const [cong, C] of Object.entries(CONG)) {
  const G = (k = '001', kq = 'dung', them = {}) => ({ ...C.goc, [C.id]: PAY(C.so, k), [C.gd]: `GD${C.so}${k}`,
    [C.tien]: C.nhan === 100 ? '25000000' : cong === 'momo' ? 250000 : '250000', ...C[kq], ...them });
  const ky = (o) => ({ ...o, [C.chuKy]: C.ky(o) });
  const gui = (id, than, opt = {}) => {
    const ten = `${cong}-${id}`;
    if (cong === 'vnpay') muc(ten, 'GET', '/webhooks/vnpay/ipn?' + (typeof than === 'string' ? than : query(than)), { auth: null, csrf: 'khong', ...opt });
    else muc(ten, 'POST', `/webhooks/${cong}/ipn`, { auth: null, csrf: 'khong', ...opt, body: than });
  };
  const bo = (o, ...ks) => Object.fromEntries(Object.entries(o).filter(([k]) => !ks.includes(k)));

  // Mọi trạng thái payment × kết quả.
  for (const k of ['001', '002', '003', '004', '005', '006', '007', '008', '009', '011', '013'])
    for (const kq of ['dung', 'hong']) gui(`${kq}-${k}`, ky(G(k, kq)));
  const tien = (v) => (C.nhan === 100 ? String(v * 100) : String(v));
  gui('tien-le-dung', ky(G('010', 'dung', { [C.tien]: tien(250000.5) })));
  gui('tien-le-hong', ky(G('010', 'hong', { [C.tien]: tien(250000.5) })));
  gui('tien-lech', ky(G('001', 'dung', { [C.tien]: tien(249999) })));
  gui('tien-lech-hong', ky(G('001', 'hong', { [C.tien]: tien(1) })));
  gui('tien-le-0', ky(G('001', 'dung', { [C.tien]: tien(250000) + '.000' })));
  gui('tien-chu', ky(G('001', 'dung', { [C.tien]: 'abc' })));
  gui('tien-vang', ky(bo(G(), C.tien)));
  gui('tien-am', ky(G('001', 'dung', { [C.tien]: tien(-250000) })));
  gui('tien-vo-cuc', ky(G('001', 'dung', { [C.tien]: 'Infinity' })));
  // Thu muộn ghi nguyên số cổng báo: số lạ tới tận ràng buộc của bảng.
  for (const [t, v] of [['lech', tien(1)], ['khong', '0'], ['am', '-5'], ['be', '0.001'], ['nua', C.nhan === 100 ? '0.005' : '0.00005'], ['lon', '1e30'], ['sat', tien(999999999999999)],
    ['nan', 'NaN'], ['vo-cuc', 'Infinity'], ['chu', 'x'], ['vang', undefined]]) gui(`muon-tien-${t}`, ky(G('004', 'dung', { [C.tien]: v })));

  // Chữ ký.
  const that = ky(G());
  gui('ky-sai', { ...that, [C.chuKy]: that[C.chuKy].replace(/^./, (c) => (c === '0' ? '1' : '0')) });
  gui('ky-thieu', bo(that, C.chuKy));
  gui('ky-hoa', { ...that, [C.chuKy]: that[C.chuKy].toUpperCase() });
  gui('ky-ngan', { ...that, [C.chuKy]: that[C.chuKy].slice(0, 40) });
  gui('ky-doi-tien', { ...that, [C.tien]: tien(250001) });
  gui('ky-khoa-thua', { ...that, la: 'x' });

  // Mã payment.
  const P1 = PAY(C.so, '001');
  for (const [t, v] of [['chu', 'abc'], ['hoa', P1.toUpperCase()], ['khong-gach', P1.replaceAll('-', '')], ['ngoac', `{${P1}}`], ['urn', `urn:uuid:${P1}`],
    ['cach', ` ${P1}`], ['khong-co', PAY(C.so, '999')], ['rong', ''], ['cat', P1.slice(0, 35)]]) gui(`id-${t}`, ky(G('001', 'dung', { [C.id]: v })));
  gui('id-vang', ky(bo(G(), C.id)));
  gui('id-cong-khac', ky(G('001', 'dung', { [C.id]: PAY(C.so % 3 + 1, '001') })));

  // Mã giao dịch và mã kết quả đi vào DB, lý do, metadata, outbox.
  for (const [t, v] of [['vang', undefined], ['rong', ''], ['viet', 'Mã "đặc" <b>&\\ 😀\u2028'], ['nul', 'a\u0000b'], ['dai', 'x'.repeat(300)], ['da-dung', `CU-${C.so}002`]])
    gui(`gd-${t}`, ky(G('001', 'dung', { [C.gd]: v })));
  gui('dung-012-ma-001', ky(G('012', 'dung', { [C.gd]: `GD${C.so}001` })));
  gui('gd-da-dung-muon', ky(G('004', 'dung', { [C.gd]: `CU-${C.so}002` })));
  for (const [t, v] of [['vang', undefined], ['viet', 'Lỗi "x" <b>&'], ['nul', '2\u00004']]) gui(`ma-${t}`, ky(G('001', 'hong', { [C.ma]: v })));

  // Route công khai: token hỏng và phiên người dùng không đổi gì.
  gui('token-rac', ky(G()));
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  gui('co-phien', ky(G()), { auth: 'USER', csrf: 'khong' });
  gui('khong-gi', cong === 'vnpay' ? '' : {});
}
// Riêng VNPay: hình dạng query.
{
  const C = CONG.vnpay, g = { ...C.goc, vnp_TxnRef: PAY(1, '001'), vnp_TransactionNo: 'GD1001', vnp_Amount: '25000000', ...C.dung };
  const gui = (id, q) => muc(`vnpay-q-${id}`, 'GET', '/webhooks/vnpay/ipn?' + q, { auth: null, csrf: 'khong' });
  const lap = (k, ...vs) => { const o = { ...g, [k]: vs }; return query({ ...o, vnp_SecureHash: C.ky(o) }); };
  gui('lap-ghi-chu', lap('vnp_OrderInfo', 'a', 'b c'));
  gui('lap-id', lap('vnp_TxnRef', PAY(1, '001'), PAY(1, '001')));
  gui('lap-gd', lap('vnp_TransactionNo', '1', '2'));
  gui('lap-tien', lap('vnp_Amount', '25000000', '25000000'));
  gui('lap-ma', lap('vnp_ResponseCode', '00', '00'));
  const q = query({ ...g, vnp_SecureHash: C.ky(g) });
  gui('chu-ky-lap', `${q}&vnp_SecureHash=x`);
  gui('loai-ky', `${q}&vnp_SecureHashType=HmacSHA512`);
  gui('dau-cong', query({ ...g, vnp_SecureHash: C.ky({ ...g, vnp_OrderInfo: 'a b' }) }).replace(/vnp_OrderInfo=[^&]*/, 'vnp_OrderInfo=a+b'));
  gui('ma-hoa-hong', query({ ...g, vnp_SecureHash: C.ky({ ...g, vnp_OrderInfo: '%zz' }) }).replace(/vnp_OrderInfo=[^&]*/, 'vnp_OrderInfo=%zz'));
  gui('utf8-hong', query({ ...g, vnp_SecureHash: C.ky({ ...g, vnp_OrderInfo: '\ufffd' }) }).replace(/vnp_OrderInfo=[^&]*/, 'vnp_OrderInfo=%FF'));
  gui('doan-rong', `&${q.replaceAll('&', '&&')}&&`);
  gui('khong-bang', `${q}&la`);
  muc('vnpay-gach-cuoi', 'GET', `/webhooks/vnpay/ipn/?${q}`, { auth: null, csrf: 'khong' });
  muc('vnpay-khong-query', 'GET', '/webhooks/vnpay/ipn', { auth: null, csrf: 'khong' });
}
// Riêng MoMo và mock: hình dạng thân JSON. Thân form là ID-023 (Go không đọc).
for (const cong of ['momo', 'mock']) {
  const C = CONG[cong], duong = `/webhooks/${cong}/ipn`;
  const g = { ...C.goc, [C.id]: PAY(C.so, '001'), [C.gd]: 'GD-T', [C.tien]: 250000, ...C.dung };
  const ky = (o) => ({ ...o, [C.chuKy]: C.ky(o) });
  const gui = (id, body, opt = {}) => muc(`${cong}-t-${id}`, 'POST', duong, { auth: null, csrf: 'khong', body, ...opt });
  muc(`${cong}-t-khong-than`, 'POST', duong, { auth: null, csrf: 'khong' });
  gui('rong', '');
  gui('mang', '[]');
  gui('mang-long', [ky(g)]);
  gui('null', 'null');
  gui('json-hong', '{"a":');
  gui('text-plain', ky(g), { ct: 'text/plain' });
  gui('gd-so', ky({ ...g, [C.gd]: 4088878653 }));
  gui('gd-so-muon', ky({ ...g, [C.id]: PAY(C.so, '004'), [C.gd]: 4088878653 }));
  gui('gd-bool', ky({ ...g, [C.gd]: true }));
  gui('gd-mang', ky({ ...g, [C.gd]: ['a', 'b'] }));
  gui('gd-object', ky({ ...g, [C.gd]: { a: 1 } }));
  gui('gd-null', ky({ ...g, [C.gd]: null }));
  gui('id-so', ky({ ...g, [C.id]: 5 }));
  gui('id-mang', ky({ ...g, [C.id]: [PAY(C.so, '001')] }));
  gui('tien-chuoi', ky({ ...g, [C.tien]: '250000' }));
  gui('tien-null', ky({ ...g, [C.tien]: null }));
  gui('tien-mang', ky({ ...g, [C.tien]: [250000] }));
  gui('tien-e', JSON.stringify(ky(g)).replace(`:250000,`, ':2.5e5,'));
  gui('ma-so', ky({ ...g, [C.ma]: 51 }));
  gui('ma-null', ky({ ...g, [C.ma]: null }));
  gui('them-object', ky({ ...g, la: { a: [1, 2.50, null, { '2': 1, '1': 2 }] } }));
  gui('khoa-lap', JSON.stringify(ky(g)).replace('{', `{"${C.id}":"x",`));
  muc(`${cong}-gach-cuoi`, 'POST', duong + '/', { auth: null, csrf: 'khong', body: ky(g) });
}
for (const v of [0, '0', '00', 9000, 1000, 7000, 7002, 1003, 99, -1]) {
  const C = CONG.momo, o = { ...C.goc, orderId: PAY(2, '001'), transId: 88, amount: 250000, resultCode: v };
  muc(`momo-ma-${typeof v === 'string' ? 's' : 'n'}${String(v).replace('-', 'am')}`, 'POST', '/webhooks/momo/ipn', { auth: null, csrf: 'khong', body: { ...o, signature: C.ky(o) } });
}

const ra = process.argv[2];
if (!ra) {
  console.error('dùng: node scripts/probe/sinh-muc-4b3.mjs <file ra>');
  process.exit(2);
}
const trung = dong.map((d) => d.id).filter((id, i, a) => a.indexOf(id) !== i);
if (trung.length) {
  console.error('id trùng: ' + trung.join(', '));
  process.exit(1);
}
fs.writeFileSync(ra, dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.log(`sinh-muc-4b3: ${dong.length} biến thể → ${ra}`);

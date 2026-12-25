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
  user7: [U('000000049950'), 'off-user7'], // mọi lý do chặn của bước kiểm giỏ
  user8: [U('000000049951'), 'off-user8'], // hai shop xen kẽ, dữ liệu khó
  user9: [U('000000049952'), 'off-user9'], // sku_info NULL
  user10: [U('000000049953'), 'off-user10'], // hết hàng lúc giữ kho
};
// Phiên của USER 049941 với giờ đăng nhập khác nhau: chỉ POST /payments phân biệt.
const PHIEN_GIO = { cu: [U('000000049941'), 'off-cu'], bien: [U('000000049941'), 'off-bien'], 'khong-gio': [U('000000049941'), 'off-khong-gio'] };

const dong = [];
function muc(id, method, path, { auth = 'USER', csrf = 'co', body, ct = JSON_CT, phien, khoa } = {}) {
  const m = { module: 'tien', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien] ?? PHIEN_GIO[phien];
  if (khoa !== undefined) m.idemKey = khoa;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'tien-off-' + id, muc: m });
}
// Không token, token rác, CSRF lệch hay thiếu, ba role và mọi phiên thêm.
function caGuard(tien, method, path, body, them = {}) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body, ...them });
  muc(`${tien}-token-rac`, method, path, { auth: null, body, ...them });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body, ...them });
  muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body, ...them });
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { auth: r, body, ...them });
  for (const p of Object.keys(PHIEN)) muc(`${tien}-${p}`, method, path, { phien: p, body, ...them });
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

// ── POST /payments ───────────────────────────────────────────────────────────
{
  const TAO = '/payments', KHOA = 'khoa-4b3-01', TRA = 'http://localhost:3000/tra';
  const nhom = (k, c = 4) => `01900000-0000-7000-8000-00000009${c}${k}`;
  const goc = (k, provider = 'VNPAY', them = {}) => ({ groupId: nhom(k), provider, returnUrl: TRA, ...them });
  const tao = (id, body, opt = {}) => muc(`tao-${id}`, 'POST', TAO, { khoa: KHOA, ...opt, body });
  const bo = (o, k) => Object.fromEntries(Object.entries(o).filter(([x]) => x !== k));
  caGuard('tao', 'POST', TAO, goc('001'), { khoa: KHOA });
  for (const p of Object.keys(PHIEN_GIO)) tao(`phien-${p}`, goc('001'), { phien: p });

  // Ba cổng × số đơn, tiền lẻ, tiền lớn, mã đơn có dấu, ngoại tệ, locale.
  for (const c of ['VNPAY', 'MOMO', 'MOCK']) {
    const t = c.toLowerCase();
    for (const k of ['001', '002', '004', '005', '016', '017', '301', '302']) tao(`${t}-${k}`, goc(k, c));
    for (const locale of ['vn', 'en', null]) tao(`${t}-locale-${locale}`, goc('001', c, { locale }));
    // Còn payment PENDING: của cổng nào cũng dựng lại bằng cổng đó.
    for (const [k, v] of [['001', 1], ['001', 2], ['001', 3], ['012', 1], ['013', 1], ['013', 2]]) tao(`${t}-con-${v}${k}`, { ...goc(k, c), groupId: nhom(k, v) });
    for (const k of ['303', '304', '305', '306']) tao(`${t}-con-4${k}`, goc(k, c, { locale: 'en' }));
  }
  // Lỗi theo thứ tự kiểm.
  for (const k of ['010', '011', '012', '013', '014', '015', '999']) for (const c of ['VNPAY', 'MOCK']) tao(`loi-${k}-${c.toLowerCase()}`, goc(k, c));
  for (const [k, v] of [['002', 1], ['003', 2], ['005', 3], ['006', 1], ['007', 1], ['008', 2], ['010', 1]]) tao(`loi-${v}${k}`, { ...goc(k), groupId: nhom(k, v) });
  tao('nhom-hoa', { ...goc('001'), groupId: nhom('001').toUpperCase() });
  tao('nhom-hoa-khong-co', { ...goc('001'), groupId: nhom('9ab').toUpperCase() });
  tao('nguoi-khac-nhom-015', goc('015'), { phien: 'user2' });

  // Cổng MoMo giả: đơn mới (503) và payment PENDING (502, 500 ra thẳng).
  for (const k of ['101', '102', '103', '104', '105', '106', '107', '108', '141', '142', '143', '150', '201', '202', '203', '204', '205', '241', '242', '243', '250']) tao(`momo-gia-${k}`, goc(k, 'MOMO'));

  // Idempotency-Key.
  tao('khoa-vang', goc('001'), { khoa: undefined });
  for (const [t, khoa] of [['rong', ''], ['9', 'a'.repeat(9)], ['10', 'a'.repeat(10)], ['300', 'k'.repeat(300)], ['chua-xong', 'dang-chay-moi'], ['cu-30s', 'dang-chay-cu'], ['da-xong', 'da-xong-4b3']]) tao(`khoa-${t}`, goc('001'), { khoa });
  for (const [t, khoa] of [['chua-xong', 'dang-chay-moi'], ['da-xong', 'da-xong-4b3']]) tao(`khoa-${t}-khac-than`, goc('001', 'MOCK'), { khoa });
  tao('khoa-da-xong-dao-thu-tu', { returnUrl: TRA, provider: 'VNPAY', groupId: nhom('001') }, { khoa: 'da-xong-4b3' });
  tao('khoa-9-than-sai', {}, { khoa: 'a'.repeat(9) });
  tao('khoa-vang-than-sai', {}, { khoa: undefined });

  // DTO (đủ mọi kiểu ở corpus testdata/dto.jsonl).
  for (const k of ['groupId', 'provider', 'returnUrl']) {
    tao(`thieu-${k.toLowerCase()}`, bo(goc('001'), k));
    for (const [t, v] of [['null', null], ['so', 5], ['rong', ''], ['mang', [goc('001')[k]]]]) tao(`${k.toLowerCase()}-${t}`, goc('001', 'VNPAY', { [k]: v }));
  }
  for (const [t, v] of [['vi', 'vi'], ['hoa', 'VN'], ['rong', ''], ['so', 1]]) tao(`locale-${t}`, goc('001', 'VNPAY', { locale: v }));
  tao('provider-thuong', goc('001', 'vnpay'));
  for (const [t, v] of [['query', 'http://localhost:3000/tra?x=1&y=<2>'.replace('<2>', '%3C2%3E') + '#z'], ['khong-scheme', 'a.vn/x'], ['viet', 'https://đà-nẵng.vn/trả?về=1'], ['ftp', 'ftp://a.vn/x'], ['js', 'javascript:alert(1)'],
    ['cach', 'http://a.vn/ x'], ['nhay', `http://a.vn/"'\\`], ['nul', 'http://a.vn/\u0000'], ['surrogate', 'http://a.vn/\ud800'], ['emoji', 'http://a.vn/😀']]) for (const c of ['VNPAY', 'MOCK']) tao(`url-${t}-${c.toLowerCase()}`, goc('001', c, { returnUrl: v }));
  tao('khoa-la', goc('001', 'VNPAY', { hacker: 1 }));
  tao('khoa-lap', `{"provider":"MOMO","provider":"VNPAY","groupId":"${nhom('001')}","returnUrl":"${TRA}"}`);
  tao('mang', [goc('001')]);
  tao('than-rong', '');
  tao('json-hong', '{"groupId":');
  tao('text-plain', goc('001'), { ct: 'text/plain' });
  muc('tao-khong-than', 'POST', TAO, { khoa: KHOA });
  muc('tao-gach-cuoi', 'POST', TAO + '/', { khoa: KHOA, body: goc('001') });
  // IPN cho payment đầu tiên tạo ra trong một biến thể (id tất định): chuỗi tạo → trả tiền.
  const pid = '01a00000-0000-7000-8000-000000000001', v = CONG.vnpay, o = { ...v.goc, ...v.dung, vnp_TxnRef: pid, vnp_TransactionNo: 'GD-MOI', vnp_Amount: '25000000' };
  muc('vnpay-dung-moi-tao', 'GET', '/webhooks/vnpay/ipn?' + query({ ...o, vnp_SecureHash: v.ky(o) }), { auth: null, csrf: 'khong' });
  const h = { ...v.goc, ...v.hong, vnp_TxnRef: pid, vnp_TransactionNo: 'GD-MOI', vnp_Amount: '25000000' };
  muc('vnpay-hong-moi-tao', 'GET', '/webhooks/vnpay/ipn?' + query({ ...h, vnp_SecureHash: v.ky(h) }), { auth: null, csrf: 'khong' });
}

// ── POST /checkout ───────────────────────────────────────────────────────────
{
  const DAT = '/checkout', KHOA = 'khoa-dat-4b3';
  const DIA_CHI = { recipientName: 'Nguyễn Văn A', recipientPhone: '0901234567', provinceCode: '01', districtCode: '001', wardCode: '00001', addressLine: '15 Lê Thánh Tông', note: 'Gọi trước' };
  const goc = (them = {}) => ({ shippingAddress: DIA_CHI, ...them });
  const dat = (id, body, opt = {}) => muc(`dat-${id}`, 'POST', DAT, { khoa: KHOA, ...opt, body });
  const ten = (c) => c.toLowerCase().normalize('NFD').replace(/[^a-z0-9]+/g, '');
  caGuard('dat', 'POST', DAT, goc(), { khoa: KHOA });

  // Mã giảm giá: từng mã, ghép, qua couponCode, cả hai trường.
  for (const c of MOI_MA) dat(`ma-${ten(c)}`, goc(ma(c)));
  for (const c of ['NT10', 'KHONGCO', 'NTVI', '']) dat(`ma-cu-${ten(c) || 'rong'}`, goc({ couponCode: c }));
  dat('ma-cu-null', goc({ couponCode: null }));
  dat('ma-hai-noi', goc({ couponCode: 'S1A', ...ma('NT125', 'VCIT') }));
  dat('ma-hai-noi-trung', goc({ couponCode: 'NT10', ...ma('NT10') }));
  dat('ma-du-ba-loai', goc(ma('NT33', 'S1B', 'S2P', 'VC30')));
  dat('ma-dao', goc(ma('VC999', 'S2P', 'S1A', 'NTCD')));
  dat('ma-chan-nhieu', goc(ma('KHONGCO', 'NTTAT', 'NTMIN1', 'S9', 'S2CAO', 'VCMIN')));
  dat('ma-hai-nen-tang', goc(ma('NT10', 'NTCD')));
  dat('ma-rong-xen', goc(ma('', 'NT10', '')));
  dat('ma-toan-rong', goc(ma('')));
  dat('ma-khong', goc(ma()));
  dat('ma-con-mot-luot', goc(ma('NTCON')));
  for (const c of ['NT125', 'S1A', 'VCIT']) dat(`gia-le-${ten(c)}`, goc(ma(c)), { phien: 'user4' });
  // Ví rỗng: mã được tự nhận; đặt hỏng thì hai bên khác nhau đúng ở ví (ID-044).
  dat('vi-rong-nhan', goc(ma('NT10', 'S1A', 'VC30')), { phien: 'user5' });
  dat('vi-rong-mot', goc({ couponCode: 'NTCD' }), { phien: 'user5' });
  dat('id044-ma-sai-sau', goc(ma('NT10', 'KHONGCO')), { phien: 'user5' });
  dat('id044-ma-trung', goc({ couponCode: 'NT10', ...ma('NT10') }), { phien: 'user5' });
  dat('id044-het-hang', goc(ma('NT10', 'S1A')), { phien: 'user10' });
  dat('id044-chua-du-muc', goc(ma('S2CAO')), { phien: 'user10' });
  dat('id044-thieu-dia-chi', ma('NT10'), { phien: 'user5' });

  // Idempotency-Key của checkout: khoá riêng, lưu ở orders.idempotency_key.
  dat('khoa-vang', goc(), { khoa: undefined });
  for (const [t, khoa] of [['rong', ''], ['cach', '   '], ['cach-hai-dau', '  a b  '], ['255', 'k'.repeat(255)], ['256', 'k'.repeat(256)], ['dac-biet', `a%_\\'"<>:`], ['viet', 'khoá'], ['mot', 'x']]) dat(`khoa-${t}`, goc(), { khoa });
  dat('khoa-vang-than-sai', {}, { khoa: undefined });

  // Địa chỉ và thân (mọi kiểu giá trị ở corpus testdata/dto.jsonl).
  const dc = (them) => ({ shippingAddress: { ...DIA_CHI, ...them } });
  dat('dia-chi-vang', {});
  dat('dia-chi-null', { shippingAddress: null });
  dat('dia-chi-mang', { shippingAddress: [DIA_CHI] });
  dat('dia-chi-mang-rong', { shippingAddress: [] });
  dat('dia-chi-rong', { shippingAddress: {} });
  dat('dia-chi-khoa-la', dc({ hacker: 1 }));
  dat('dia-chi-toi-thieu', { shippingAddress: { recipientName: 'A', recipientPhone: '0901234567', provinceCode: '1', wardCode: '1', addressLine: 'a' } });
  dat('dia-chi-null-tuy-chon', dc({ districtCode: null, note: null }));
  dat('dia-chi-thu-tu', { shippingAddress: Object.fromEntries(Object.entries(DIA_CHI).reverse()) });
  dat('dia-chi-bien', dc({ recipientName: 'ă'.repeat(100), addressLine: '😀'.repeat(127), note: '<b>&"\\\u2028'.padEnd(500, 'x') }));
  dat('dia-chi-qua-bien', dc({ recipientName: 'a'.repeat(101), addressLine: 'a'.repeat(256), note: 'a'.repeat(501) }));
  dat('dia-chi-nul', dc({ note: 'a\u0000b' }));
  dat('dia-chi-surrogate', dc({ note: 'a\ud800b' }));
  dat('sdt-sai', dc({ recipientPhone: '1901234567' }));
  dat('khoa-la', goc({ hacker: 1 }));
  dat('khoa-lap', JSON.stringify(goc()).replace('{', '{"shippingAddress":{},'));
  dat('mang', [goc()]);
  dat('than-rong', '');
  dat('json-hong', '{"shippingAddress":');
  dat('text-plain', goc(), { ct: 'text/plain' });
  muc('dat-khong-than', 'POST', DAT, { khoa: KHOA });
  muc('dat-gach-cuoi', 'POST', DAT + '/', { khoa: KHOA, body: goc() });
  for (const p of ['cu', 'khong-gio']) dat(`phien-${p}`, goc(), { phien: p }); // checkout không đòi đăng nhập gần đây

  // Bước sau của chuỗi: nhóm đơn đầu tiên đặt ra trong một biến thể, rồi IPN cho
  // payment tạo từ nó (id theo dãy: ba dòng hàng của USER đứng trước).
  const NHOM = '0c000001-0000-4000-8000-000000000000';
  for (const c of ['VNPAY', 'MOCK']) muc(`tao-${c.toLowerCase()}-nhom-moi`, 'POST', '/payments', { khoa: 'khoa-tra-4b3', body: { groupId: NHOM, provider: c, returnUrl: 'http://localhost:3000/tra' } });
  const v = CONG.vnpay;
  for (const kq of ['dung', 'hong']) {
    const o = { ...v.goc, ...v[kq], vnp_TxnRef: '01a00000-0000-7000-8000-000000000004', vnp_TransactionNo: 'GD-DAT', vnp_Amount: '66000100' };
    muc(`vnpay-${kq}-sau-dat`, 'GET', '/webhooks/vnpay/ipn?' + query({ ...o, vnp_SecureHash: v.ky(o) }), { auth: null, csrf: 'khong' });
  }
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

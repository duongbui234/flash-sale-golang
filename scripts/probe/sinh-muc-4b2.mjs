#!/usr/bin/env node
// scripts/probe/sinh-muc-4b2.mjs — sinh test/golden/offline/trading.muc.jsonl:
// biến thể một bước cho 13 route chỉ đọc của SP4b lát 2 (đơn, thanh toán, hoàn
// tiền) trên seed test/testdb/seed/trading-ks4b2.sql (+ trading-ks4b2.redis.json).
//
//   node scripts/probe/sinh-muc-4b2.mjs test/golden/offline/trading.muc.jsonl
//
// Chuỗi nhiều bước (lật trang, cache thống kê, 429) nằm ở replaydiff.KichBan4b2.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const P = (s) => '01900000-0000-7000-8000-' + s;
const DON = (n) => P('000000a00' + n);
const PAY = (n) => P('000000d00' + n);
const HOAN = (n) => P('000000f00' + n);
const NHOM = (n) => P('000000090' + n);
const KHONG_CO = P('0000000fffff');
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user2: [U('000000049945'), 'off-user2', 'USER'], // không có gì
  user3: [U('000000049942'), 'off-user3', 'USER'], // 25 đơn
  chushop: [U('000000049944'), 'off-chushop', 'USER'], // role USER, chủ c0002
  seller2: [U('000000049946'), 'off-seller2', 'SELLER'], // SELLER không shop
};

const dong = [];
function muc(id, path, { auth = 'USER', phien } = {}) {
  const m = { module: 'trading', method: 'GET', path: '/api/v1' + path, auth, csrf: 'khong', msDongHo: MS };
  if (phien) [m.sub, m.sid, m.auth] = PHIEN[phien];
  dong.push({ id: 'gd-off-' + id, muc: m });
}
// Mọi route có guard: không token, token rác, ba role và bốn phiên thêm.
function caGuard(tien, path) {
  muc(`${tien}-khong-token`, path, { auth: null });
  muc(`${tien}-token-rac`, path, { auth: null });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, path, { auth: r });
  for (const p of Object.keys(PHIEN)) muc(`${tien}-${p}`, path, { phien: p });
}
const q = (o) => '?' + Object.entries(o).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&');
const b64 = (s) => Buffer.from(s, 'utf8').toString('base64url');
const idKhac = (tien, path, id, opt = {}) => {
  muc(`${tien}-id-hoa`, path(id.toUpperCase()), opt);
  muc(`${tien}-id-rac`, path('abc'), opt);
  muc(`${tien}-id-khong-gach`, path(id.replace(/-/g, '')), opt);
  muc(`${tien}-khong-co`, path(KHONG_CO), opt);
  muc(`${tien}-query-la`, path(id) + '?hacker=1', opt);
};

// ── GET /orders ───────────────────────────────────────────────────────────
caGuard('don', '/orders');
for (const l of ['1', '3', '100', '0', '101', '-1', 'abc', '1.5', '', '1e1', ' 5']) {
  muc(`don-limit-${b64(l) || 'rong'}`.toLowerCase(), '/orders' + q({ limit: l }));
}
for (const s of ['PENDING', 'PAID', 'PROCESSING', 'SHIPPED', 'DELIVERED', 'COMPLETED', 'CANCELLED', 'REFUNDED']) {
  muc(`don-status-${s.toLowerCase()}`, '/orders' + q({ status: s }));
}
muc('don-status-thuong', '/orders?status=paid');
muc('don-status-sai', '/orders?status=xyz');
muc('don-status-rong', '/orders?status=');
muc('don-status-lap', '/orders?status=PAID&status=PAID');
muc('don-statuses-csv', '/orders?statuses=PAID,SHIPPED');
muc('don-statuses-cach', '/orders?statuses=%20paid%20,%20shipped');
muc('don-statuses-lap', '/orders?statuses=PAID&statuses=shipped');
muc('don-statuses-rong', '/orders?statuses=');
muc('don-statuses-phay', '/orders?statuses=PAID,');
muc('don-statuses-sai', '/orders?statuses=PAID,xyz');
muc('don-status-va-statuses', '/orders?status=PENDING&statuses=PAID,PROCESSING');
muc('don-status-sai-va-statuses-sai', '/orders?status=x&statuses=y&limit=0');
muc('don-nhom-co', '/orders' + q({ groupId: NHOM('001') }));
muc('don-nhom-hoa', '/orders' + q({ groupId: NHOM('001').toUpperCase() }));
muc('don-nhom-khong-co', '/orders' + q({ groupId: KHONG_CO }));
muc('don-nhom-sai', '/orders?groupId=abc');
muc('don-nhom-nguoi-khac', '/orders' + q({ groupId: NHOM('001') }), { phien: 'user3' });
muc('don-scope-buyer', '/orders?scope=buyer');
muc('don-scope-hoa', '/orders?scope=SELLER', { auth: 'SELLER' });
muc('don-scope-sai', '/orders?scope=admin');
muc('don-scope-rong', '/orders?scope=');
const cuaShop = (id, them) => muc(`don-shop-${id}`, '/orders?scope=seller' + them, { auth: 'SELLER' });
cuaShop('tat-ca', '');
cuaShop('limit', '&limit=5');
cuaShop('status', '&status=SHIPPED');
cuaShop('statuses', '&statuses=PENDING,PAID');
cuaShop('status-va-statuses', '&status=SHIPPED&statuses=PAID');
cuaShop('nhom', '&groupId=' + NHOM('001'));
for (const [ten, opt] of Object.entries({ user: { auth: 'USER' }, admin: { auth: 'ADMIN' }, user2: { phien: 'user2' }, chushop: { phien: 'chushop' }, seller2: { phien: 'seller2' } })) {
  muc(`don-shop-cua-${ten}`, '/orders?scope=seller', opt);
}
muc('don-khoa-thua', '/orders?hacker=1');
muc('don-khoa-thua-nhieu', '/orders?b=1&a=2&limit=0');
muc('don-khoa-ngoac', '/orders?limit[]=5&status[x]=PAID');
muc('don-gach-cuoi', '/orders/');
const T1 = '2026-11-09T08:00:00.000Z';
const KHAC = P('0000000eeeee');
const conTro = {
  chu: b64('x'), ngoac: b64('{'), null: b64('null'), rac: '!!!', bom: b64('\ufeff{}'),
  du: b64(JSON.stringify({ id: DON('003'), createdAt: T1 })),
  'giua-nhom-trung': b64(JSON.stringify({ id: DON('004'), createdAt: T1 })),
  'cuoi-nhom-trung': b64(JSON.stringify({ id: DON('002'), createdAt: T1 })),
  'cuoi-danh-sach': b64(JSON.stringify({ id: DON('018'), createdAt: '2026-11-02T03:00:00.000Z' })),
  rong: b64('{}'), chuoi: b64('"abc"'), so: b64('1'), mang: b64('[]'),
  'ngay-x': b64(JSON.stringify({ id: KHAC, createdAt: 'x' })),
  'ngay-object': b64(JSON.stringify({ id: KHAC, createdAt: {} })),
  'ngay-mang-rong': b64(JSON.stringify({ id: KHAC, createdAt: [] })),
  'ngay-mang-so': b64(JSON.stringify({ id: KHAC, createdAt: [[2026]] })),
  'ngay-mang-1': b64(JSON.stringify({ id: KHAC, createdAt: ['2027'] })),
  'ngay-2026': b64(JSON.stringify({ id: KHAC, createdAt: '2026' })),
  'ngay-le': b64(JSON.stringify({ id: KHAC, createdAt: 1.9 })),
  'ngay-qua-lon': b64(JSON.stringify({ id: KHAC, createdAt: 8640000000000001 })),
  'ngay-lon-nhat': b64(JSON.stringify({ id: KHAC, createdAt: 8640000000000000 })),
  'ngay-am-lon': b64(JSON.stringify({ id: KHAC, createdAt: -8640000000000000 })),
  'ngay-nam-0': b64(JSON.stringify({ id: KHAC, createdAt: '0000-12-31T23:59:59.999Z' })),
  'ngay-nam-1': b64(JSON.stringify({ id: KHAC, createdAt: '0001-01-01T00:00:00.000Z' })),
  'ngay-nam-9999': b64(JSON.stringify({ id: KHAC, createdAt: '+010000-01-01T00:00:00.000Z' })),
  'ngay-null': b64(JSON.stringify({ id: KHAC, createdAt: null })),
  'ngay-0': b64(JSON.stringify({ id: KHAC, createdAt: 0 })),
  'ngay-true': b64(JSON.stringify({ id: KHAC, createdAt: true })),
  'ngay-so-le': b64(JSON.stringify({ id: KHAC, createdAt: 1794625445678.9 })),
  'ngay-chi-ngay': b64(JSON.stringify({ id: KHAC, createdAt: '2026-11-09' })),
  'ngay-dia-phuong': b64(JSON.stringify({ id: DON('003'), createdAt: '2026-11-09T08:00:00' })),
  'ngay-legacy': b64(JSON.stringify({ id: DON('003'), createdAt: 'Nov 9 2026 08:00:00 GMT' })),
  'ngay-vang': b64(JSON.stringify({ id: KHAC })),
  'id-vang': b64(JSON.stringify({ createdAt: T1 })),
  'id-so': b64(JSON.stringify({ id: 1, createdAt: T1 })),
  'id-null': b64(JSON.stringify({ id: null, createdAt: T1 })),
  'id-object': b64(JSON.stringify({ id: {}, createdAt: T1 })),
  'id-khong-uuid': b64(JSON.stringify({ id: 'abc', createdAt: T1 })),
  'id-hoa': b64(JSON.stringify({ id: DON('003').toUpperCase(), createdAt: T1 })),
  'id-khong-gach': b64(JSON.stringify({ id: DON('003').replace(/-/g, ''), createdAt: T1 })),
  'id-rong': b64(JSON.stringify({ id: '', createdAt: T1 })),
  'nguoi-khac': b64(JSON.stringify({ id: DON('103'), createdAt: '2026-11-01T00:00:00.000Z' })),
  'khoa-thua': b64(JSON.stringify({ x: 1, createdAt: T1, id: DON('003') })),
  'base64-thuong': Buffer.from(JSON.stringify({ id: DON('003'), createdAt: T1 })).toString('base64'),
  'rong-hoan-toan': '',
};
for (const [ten, c] of Object.entries(conTro)) muc(`don-cursor-${ten}`, '/orders' + q({ limit: 3, cursor: c }));
for (const ten of ['du', 'rong', 'ngay-x', 'ngay-nam-0', 'id-khong-uuid', 'chu', 'id-vang']) {
  muc(`don-shop-cursor-${ten}`, '/orders' + q({ scope: 'seller', cursor: conTro[ten] }), { auth: 'SELLER' });
  muc(`don-shop-user2-cursor-${ten}`, '/orders' + q({ scope: 'seller', cursor: conTro[ten] }), { phien: 'user2' });
}
muc('don-cursor-lap', `/orders?cursor=${conTro.du}&cursor=${conTro.du}`);
muc('don-cursor-rong-user2', '/orders' + q({ cursor: conTro.rong }), { phien: 'user2' });

// ── GET /orders/seller/stats ──────────────────────────────────────────────
caGuard('stats', '/orders/seller/stats');
muc('stats-query-la', '/orders/seller/stats?hacker=1', { auth: 'SELLER' });
muc('stats-gach-cuoi', '/orders/seller/stats/', { auth: 'SELLER' });

// ── GET /orders/{id}, /orders/{id}/timeline ───────────────────────────────
for (const [tien, duoi] of [['mot', ''], ['ls', '/timeline']]) {
  const path = (id) => `/orders/${id}${duoi}`;
  caGuard(tien, path(DON('001')));
  for (const n of ['002', '003', '004', '005', '006', '007', '008', '009', '010', '011', '016', '018']) muc(`${tien}-a${n}`, path(DON(n)));
  for (const [ten, opt] of Object.entries({ user: { auth: 'USER' }, seller: { auth: 'SELLER' }, admin: { auth: 'ADMIN' }, chushop: { phien: 'chushop' }, user2: { phien: 'user2' } })) {
    muc(`${tien}-shop-hai-${ten}`, path(DON('002')), opt);
    muc(`${tien}-mo-coi-${ten}`, path(DON('090')), opt);
  }
  muc(`${tien}-cua-user3`, path(DON('101')), { phien: 'user3' });
  idKhac(tien, path, DON('001'));
  muc(`${tien}-khong-co-admin`, path(KHONG_CO), { auth: 'ADMIN' });
  muc(`${tien}-gach-cuoi`, path(DON('001')) + '/');
}

// ── GET /payments/providers, GET /payments/{id} ───────────────────────────
caGuard('cong', '/payments/providers');
muc('cong-query-la', '/payments/providers?hacker=1');
muc('cong-gach-cuoi', '/payments/providers/');
const tt = (id) => `/payments/${id}`;
caGuard('tt', tt(PAY('001')));
for (let n = 2; n <= 20; n++) muc(`tt-d${String(n).padStart(3, '0')}`, tt(PAY(String(n).padStart(3, '0'))));
muc('tt-user3-cua-minh', tt(PAY('021')), { phien: 'user3' });
muc('tt-user-cua-user3', tt(PAY('021')));
muc('tt-admin-cua-user3', tt(PAY('021')), { auth: 'ADMIN' });
muc('tt-user-id-null-admin', tt(PAY('016')), { auth: 'ADMIN' });
idKhac('tt', tt, PAY('001'));

// ── GET /admin/payments ───────────────────────────────────────────────────
const AD = { auth: 'ADMIN' };
const ad = (id, them) => muc(`ad-${id}`, '/admin/payments' + (typeof them === 'string' ? them : q(them)), AD);
caGuard('ad', '/admin/payments');
for (const s of ['PENDING', 'COMPLETED', 'FAILED', 'EXPIRED', 'REFUNDED']) ad(`status-${s.toLowerCase()}`, { status: s });
ad('status-thuong', { status: 'completed' });
ad('status-rong', '?status=');
for (const p of ['VNPAY', 'MOCK', 'MOMO', 'vnpay']) ad(`provider-${p === 'vnpay' ? 'thuong' : p.toLowerCase()}`, { provider: p });
ad('user', { userId: U('000000049942') });
ad('user-hoa', { userId: U('000000049942').toUpperCase() });
ad('user-khong-co', { userId: KHONG_CO });
ad('user-sai', { userId: 'abc' });
ad('nhom', { groupId: NHOM('003') });
ad('nhom-sai', { groupId: 'abc' });
ad('nhieu-loc', { status: 'COMPLETED', provider: 'MOCK', groupId: NHOM('003') });
const tien = { nguyen: '100000', le: '200000.5', mu: '1e5', hex: '0x30D40', am: '-1', '0': '0', vo: 'Infinity', 'vo-am': '-Infinity', nan: 'NaN',
  chu: 'abc', rong: '', cach: ' 5', 'cham-dau': '.5', 'cham-cuoi': '5.', 'nhi-phan': '0b11', 'nho': '0.0001', 'nho-hon': '0.00001', lon: '1e30',
  'phay-duoi': '1_000', 'dau-cong': '+5' };
for (const [ten, v] of Object.entries(tien)) {
  ad(`tu-tien-${ten}`, { minAmount: v });
  ad(`den-tien-${ten}`, { maxAmount: v });
}
ad('tien-khoang', { minAmount: '100000', maxAmount: '275000.25' });
ad('tien-nguoc', { minAmount: '10', maxAmount: '1' });
ad('tien-lap', '?minAmount=1&minAmount=2');
ad('tien-den-lap', '?maxAmount=1&maxAmount=');
for (const [ten, v] of Object.entries({ ngay: '2026-11-10', iso: '2026-11-10T08:00:00.000Z', 'dia-phuong': '2026-11-10T08:00:00', 'mui-gio': '2026-11-10T10:00+07',
  tuan: '2026-W45', 'khong-co': '2026-02-31', my: '11/10/2026', rong: '', chu: 'abc', nam: '2026', 'nam-0': '0000-01-01', 'nam-1': '0001-01-01', thang: '2026-11', 'ms-dai': '2026-11-10T08:00:00.0009Z' })) {
  ad(`tu-ngay-${ten}`, { fromDate: v });
  ad(`den-ngay-${ten}`, { toDate: v });
}
ad('ngay-khoang', { fromDate: '2026-11-04', toDate: '2026-11-09' });
ad('ngay-lap', '?fromDate=2026-11-01&fromDate=2026-11-02');
for (const l of ['1', '3', '100', '0', '101', 'abc', '1.5', '']) ad(`limit-${b64(l) || 'rong'}`.toLowerCase(), { limit: l });
const gocCursor = { dung: PAY('003'), cuoi: PAY('021'), 'khong-co': KHONG_CO, rac: 'abc', hoa: PAY('003').toUpperCase(), 'khong-gach': PAY('003').replace(/-/g, ''), rong: '' };
for (const [ten, c] of Object.entries(gocCursor)) ad(`cursor-${ten}`, { limit: 3, cursor: c });
ad('cursor-ngoai-loc', { status: 'PENDING', cursor: PAY('003') });
ad('cursor-lap', `?cursor=${PAY('003')}&cursor=${PAY('004')}`);
ad('khoa-thua', '?hacker=1');
ad('gach-cuoi', '');
dong[dong.length - 1].muc.path = '/api/v1/admin/payments/';

// ── GET /admin/payments/{id}/transactions ─────────────────────────────────
const gdp = (id) => `/admin/payments/${id}/transactions`;
caGuard('gd', gdp(PAY('001')));
muc('gd-rong', gdp(PAY('002')), AD);
muc('gd-mot', gdp(PAY('016')), AD);
muc('gd-cua-user3', gdp(PAY('021')), AD);
idKhac('gd', gdp, PAY('001'), AD);
muc('gd-user-rac', gdp('abc'));

// ── GET /refund-requests/me, GET /admin/refund-requests ───────────────────
for (const [t, path, opt] of [['toi', '/refund-requests/me', {}], ['qt', '/admin/refund-requests', AD]]) {
  const m = (id, them) => muc(`${t}-${id}`, path + (typeof them === 'string' ? them : q(them)), opt);
  caGuard(t, path);
  for (const s of ['PENDING', 'APPROVED', 'REJECTED', 'CANCELLED']) m(`status-${s.toLowerCase()}`, { status: s });
  m('status-thuong', { status: 'pending' });
  m('status-sai', { status: 'xyz' });
  m('status-rong', '?status=');
  m('status-lap', '?status=PENDING&status=PENDING');
  for (const l of ['1', '3', '50', '51', '0', 'abc', '1.5', '']) m(`limit-${b64(l) || 'rong'}`.toLowerCase(), { limit: l });
  for (const [ten, c] of Object.entries({ dung: HOAN('003'), 'cuoi': HOAN('011'), 'nguoi-khac': HOAN('020'), 'khong-co': KHONG_CO, rac: 'abc',
    hoa: HOAN('003').toUpperCase(), 'khong-gach': HOAN('003').replace(/-/g, ''), rong: '' })) m(`cursor-${ten}`, { limit: 3, cursor: c });
  m('cursor-ngoai-loc', { status: 'APPROVED', cursor: HOAN('003') });
  m('cursor-lap', `?cursor=${HOAN('003')}&cursor=${HOAN('004')}`);
  m('khoa-thua', '?hacker=1');
  muc(`${t}-gach-cuoi`, path + '/', opt);
}

// ── GET /refund-requests/{id}, GET /admin/refund-requests/{id} ────────────
for (const [t, path, opt] of [['yc', (id) => `/refund-requests/${id}`, {}], ['qtm', (id) => `/admin/refund-requests/${id}`, AD]]) {
  caGuard(t, path(HOAN('001')));
  for (const n of ['002', '003', '004', '005', '006', '007', '008', '009', '010', '011', '020']) muc(`${t}-r${n}`, path(HOAN(n)), opt);
  idKhac(t, path, HOAN('001'), opt);
}
muc('yc-user3-cua-minh', '/refund-requests/' + HOAN('020'), { phien: 'user3' });
muc('yc-admin-cua-user3', '/refund-requests/' + HOAN('020'), AD);
muc('yc-khong-co-admin', '/refund-requests/' + KHONG_CO, AD);

// ── GET /webhooks/vnpay/return ────────────────────────────────────────────
const vnp = (id, them, opt = { auth: null }) => muc(`vnp-${id}`, '/webhooks/vnpay/return' + them, opt);
const DU = '?vnp_ResponseCode=00&vnp_TransactionStatus=00&vnp_TxnRef=p1&vnp_TransactionNo=123';
vnp('du', DU);
vnp('user', DU, {});
vnp('admin', DU, AD);
vnp('token-rac', DU);
dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
vnp('huy', '?vnp_ResponseCode=24&vnp_TxnRef=p1');
vnp('trang-thai-02', '?vnp_ResponseCode=00&vnp_TransactionStatus=02');
vnp('khong-query', '');
vnp('query-rong', '?');
vnp('txn-rong', '?vnp_TxnRef=');
vnp('txn-lap', '?vnp_TxnRef=a&vnp_TxnRef=b');
vnp('ma-lap', '?vnp_ResponseCode=00&vnp_ResponseCode=00&vnp_TransactionStatus=00');
vnp('ky-tu', '?vnp_TxnRef=%3Cb%3E%22%C3%A1');
vnp('tieng-viet', '?vnp_TxnRef=%E1%BA%A1');
vnp('phan-tram-hong', '?vnp_TxnRef=%zz');
vnp('utf8-hong', '?vnp_TxnRef=%ff');
vnp('dau-cong', '?vnp_TxnRef=a+b%2Bc');
vnp('khoa-la', '?hacker=1&x[y]=2');
vnp('khoa-ngoac', '?vnp_TxnRef[]=a&vnp_TransactionNo[x]=1');
vnp('khoa-hoa', '?VNP_TXNREF=a&vnp_txnref=b');
vnp('khong-dau-bang', '?vnp_TxnRef&vnp_ResponseCode=00');
vnp('ma-khoa', '?vnp%5FTxnRef=a');
vnp('gach-cuoi', '/' + DU);
vnp('u2028', '?vnp_TxnRef=%E2%80%A8');

const ra = process.argv[2];
if (!ra) {
  console.error('dùng: node scripts/probe/sinh-muc-4b2.mjs <file ra>');
  process.exit(2);
}
const trung = dong.map((d) => d.id).filter((id, i, a) => a.indexOf(id) !== i);
if (trung.length) {
  console.error('id trùng: ' + trung.join(', '));
  process.exit(1);
}
fs.writeFileSync(ra, dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.log(`sinh-muc-4b2: ${dong.length} biến thể → ${ra}`);

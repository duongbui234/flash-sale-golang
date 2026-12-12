#!/usr/bin/env node
// scripts/probe/sinh-muc-3c.mjs — sinh test/golden/offline/shop.muc.jsonl:
// biến thể một bước cho 11 route ghi/đọc-có-auth của lát 3c (shop seller/admin
// và đơn đăng ký seller) trên seed test/testdb/seed/shop-ks3c.sql.
//
//   node scripts/probe/sinh-muc-3c.mjs > test/golden/offline/shop.muc.jsonl
//
// Quy trình lát nhanh (docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md):
// mỗi route có ca thành công, ca auth/quyền/CSRF, ca biên DTO (lấy từ
// p-dto.mjs) và ca lỗi nghiệp vụ; chuỗi nhiều bước nằm ở replaydiff.KichBan3c.
const MS = 1794625445678;
const JSON_CT = 'application/json';

const SHOP_SELLER = '01900000-0000-7000-8000-0000000c0001';
const SHOP_BAN = '01900000-0000-7000-8000-0000000c0002';
const SHOP_NGHI = '01900000-0000-7000-8000-0000000c0003';
const DON_CHO = '01900000-0000-7000-8000-0000000ca001';
const DON_TU_CHOI = '01900000-0000-7000-8000-0000000ca002';
const DON_DUYET = '01900000-0000-7000-8000-0000000ca003';
const DON_CHO_2 = '01900000-0000-7000-8000-0000000ca004';
const DON_TRUNG_SHOP = '01900000-0000-7000-8000-0000000ca005';
const KHONG_CO = '01900000-0000-7000-8000-0000000cffff';

const dong = [];
function muc(id, method, path, { auth = 'ADMIN', csrf = 'co', body, ct = JSON_CT } = {}) {
  const m = { module: 'shop', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'shop-off-' + id, muc: m });
}

// Ca auth chung cho route cần quyền.
function caAuth(tien, method, path, body) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  if (method !== 'GET') muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
  if (method !== 'GET') muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
}

// ── POST /seller-application/apply (JwtAuthGuard) ─────────────────────────
const AP = '/seller-application/apply';
caAuth('ap', 'POST', AP, { shopName: 'X' });
muc('ap-user-du', 'POST', AP, { auth: 'USER', body: { shopName: 'Shop Mới', description: '<p>mô <b>tả</b></p><script>x</script>', taxCode: '0312' } });
muc('ap-user-ten', 'POST', AP, { auth: 'USER', body: { shopName: 'Chỉ tên' } });
muc('ap-seller', 'POST', AP, { auth: 'SELLER', body: { shopName: 'Seller nộp' } });
muc('ap-admin', 'POST', AP, { auth: 'ADMIN', body: { shopName: 'Admin nộp', taxCode: null } });
muc('ap-ten-html', 'POST', AP, { auth: 'USER', body: { shopName: '<b>Đậm</b> &amp; nhạt' } });
muc('ap-ten-script', 'POST', AP, { auth: 'USER', body: { shopName: '<script>x</script>' } });
muc('ap-ten-rong', 'POST', AP, { auth: 'USER', body: { shopName: '' } });
muc('ap-ten-dai', 'POST', AP, { auth: 'USER', body: { shopName: 'a'.repeat(256) } });
muc('ap-ten-255', 'POST', AP, { auth: 'USER', body: { shopName: 'a'.repeat(255) } });
muc('ap-ten-so', 'POST', AP, { auth: 'USER', body: { shopName: 12 } });
muc('ap-thieu-ten', 'POST', AP, { auth: 'USER', body: { description: 'x' } });
muc('ap-thua-truong', 'POST', AP, { auth: 'USER', body: { shopName: 'x', status: 'APPROVED' } });
muc('ap-mo-ta-null', 'POST', AP, { auth: 'USER', body: { shopName: 'x', description: null } });
muc('ap-ma-thue-so', 'POST', AP, { auth: 'USER', body: { shopName: 'x', taxCode: 123 } });
muc('ap-than-rong', 'POST', AP, { auth: 'USER' });
muc('ap-than-sai-json', 'POST', AP, { auth: 'USER', body: '{"shopName":' });
muc('ap-than-mang', 'POST', AP, { auth: 'USER', body: '[]' });

// ── GET /seller-application/me (JwtAuthGuard) ─────────────────────────────
const ME = '/seller-application/me';
caAuth('me', 'GET', ME);
for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`me-${r.toLowerCase()}`, 'GET', ME, { auth: r });
muc('me-csrf-thieu', 'GET', ME, { auth: 'USER', csrf: 'khong' });

// ── GET /seller-application/pending (seller_application:read) ─────────────
const PE = '/seller-application/pending';
caAuth('pe', 'GET', PE);
for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`pe-${r.toLowerCase()}`, 'GET', PE, { auth: r });
muc('pe-query-la', 'GET', PE + '?x=1');

// ── PATCH /seller-application/:id/approve (seller_application:update) ─────
const apv = (id) => `/seller-application/${id}/approve`;
caAuth('apv', 'PATCH', apv(DON_CHO));
muc('apv-cho', 'PATCH', apv(DON_CHO));
muc('apv-cho-2', 'PATCH', apv(DON_CHO_2));
muc('apv-da-duyet', 'PATCH', apv(DON_DUYET));
muc('apv-da-tu-choi', 'PATCH', apv(DON_TU_CHOI));
muc('apv-trung-shop', 'PATCH', apv(DON_TRUNG_SHOP));
muc('apv-khong-co', 'PATCH', apv(KHONG_CO));
muc('apv-id-sai', 'PATCH', apv('abc'));
muc('apv-user', 'PATCH', apv(DON_CHO), { auth: 'USER' });
muc('apv-seller', 'PATCH', apv(DON_CHO), { auth: 'SELLER' });
muc('apv-co-than', 'PATCH', apv(DON_CHO), { body: { status: 'REJECTED' } });

// ── PATCH /seller-application/:id/reject (seller_application:update) ──────
const rej = (id) => `/seller-application/${id}/reject`;
caAuth('rej', 'PATCH', rej(DON_CHO), { reason: 'x' });
muc('rej-cho', 'PATCH', rej(DON_CHO), { body: { reason: 'Thiếu <i>giấy phép</i>' } });
muc('rej-da-duyet', 'PATCH', rej(DON_DUYET), { body: { reason: 'thu hồi' } });
muc('rej-da-tu-choi', 'PATCH', rej(DON_TU_CHOI), { body: { reason: 'lần hai' } });
muc('rej-khong-co', 'PATCH', rej(KHONG_CO), { body: { reason: 'x' } });
muc('rej-id-sai', 'PATCH', rej('abc'), { body: { reason: 'x' } });
muc('rej-ly-do-rong', 'PATCH', rej(DON_CHO), { body: { reason: '' } });
muc('rej-ly-do-script', 'PATCH', rej(DON_CHO), { body: { reason: '<script>a</script>' } });
muc('rej-ly-do-so', 'PATCH', rej(DON_CHO), { body: { reason: 1 } });
muc('rej-thieu-than', 'PATCH', rej(DON_CHO));
muc('rej-thua-truong', 'PATCH', rej(DON_CHO), { body: { reason: 'x', status: 'PENDING' } });
muc('rej-user', 'PATCH', rej(DON_CHO), { auth: 'USER', body: { reason: 'x' } });

// ── GET /shops/me (shop:read) ─────────────────────────────────────────────
const SM = '/shops/me';
caAuth('sm', 'GET', SM);
for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`sm-${r.toLowerCase()}`, 'GET', SM, { auth: r });
muc('sm-query', 'GET', SM + '?a=1', { auth: 'SELLER' });

// ── PATCH /shops/me (shop:update) ─────────────────────────────────────────
caAuth('su', 'PATCH', SM, { name: 'x' });
muc('su-ten', 'PATCH', SM, { auth: 'SELLER', body: { name: 'Tên <b>mới</b>' } });
muc('su-mo-ta', 'PATCH', SM, { auth: 'SELLER', body: { description: '<p>ok</p><img src=x onerror=1>' } });
muc('su-ca-hai', 'PATCH', SM, { auth: 'SELLER', body: { name: 'N', description: 'D' } });
muc('su-rong', 'PATCH', SM, { auth: 'SELLER', body: {} });
muc('su-ten-null', 'PATCH', SM, { auth: 'SELLER', body: { name: null } });
muc('su-mo-ta-null', 'PATCH', SM, { auth: 'SELLER', body: { description: null } });
muc('su-ten-rong', 'PATCH', SM, { auth: 'SELLER', body: { name: '' } });
muc('su-ten-dai', 'PATCH', SM, { auth: 'SELLER', body: { name: 'b'.repeat(256) } });
muc('su-mo-ta-dai', 'PATCH', SM, { auth: 'SELLER', body: { description: 'c'.repeat(1001) } });
muc('su-thua-truong', 'PATCH', SM, { auth: 'SELLER', body: { status: 1 } });
muc('su-user', 'PATCH', SM, { auth: 'USER', body: { name: 'x' } });
muc('su-admin', 'PATCH', SM, { auth: 'ADMIN', body: { name: 'x' } });
muc('su-sai-json', 'PATCH', SM, { auth: 'SELLER', body: '{' });

// ── PATCH /shops/me/status (shop:update) ──────────────────────────────────
const SS = '/shops/me/status';
caAuth('ss', 'PATCH', SS, { status: 0 });
muc('ss-0', 'PATCH', SS, { auth: 'SELLER', body: { status: 0 } });
muc('ss-1-trung', 'PATCH', SS, { auth: 'SELLER', body: { status: 1 } });
muc('ss-am-1', 'PATCH', SS, { auth: 'SELLER', body: { status: -1 } });
muc('ss-2', 'PATCH', SS, { auth: 'SELLER', body: { status: 2 } });
muc('ss-chuoi', 'PATCH', SS, { auth: 'SELLER', body: { status: '0' } });
muc('ss-le', 'PATCH', SS, { auth: 'SELLER', body: { status: 0.5 } });
muc('ss-thieu', 'PATCH', SS, { auth: 'SELLER', body: {} });
muc('ss-null', 'PATCH', SS, { auth: 'SELLER', body: { status: null } });
muc('ss-user', 'PATCH', SS, { auth: 'USER', body: { status: 0 } });
muc('ss-admin', 'PATCH', SS, { auth: 'ADMIN', body: { status: 0 } });

// ── GET /shops/admin/list (shop:delete) ───────────────────────────────────
const SL = '/shops/admin/list';
caAuth('sl', 'GET', SL);
muc('sl-tron', 'GET', SL);
muc('sl-status-1', 'GET', SL + '?status=1');
muc('sl-status-am', 'GET', SL + '?status=-1');
muc('sl-status-0', 'GET', SL + '?status=0');
muc('sl-status-2', 'GET', SL + '?status=2');
muc('sl-status-chu', 'GET', SL + '?status=abc');
muc('sl-status-rong', 'GET', SL + '?status=');
muc('sl-owner', 'GET', SL + '?ownerId=5b2c0000-0000-7000-8000-000000000a02');
muc('sl-owner-sai', 'GET', SL + '?ownerId=abc');
muc('sl-trang-2', 'GET', SL + '?page=2&limit=2');
muc('sl-trang-0', 'GET', SL + '?page=0');
muc('sl-limit-101', 'GET', SL + '?limit=101');
muc('sl-limit-le', 'GET', SL + '?limit=1.5');
muc('sl-trang-xa', 'GET', SL + '?page=1000&limit=100');
muc('sl-query-la', 'GET', SL + '?sort=name');
muc('sl-user', 'GET', SL, { auth: 'USER' });
muc('sl-seller', 'GET', SL, { auth: 'SELLER' });

// ── PATCH /shops/admin/:id/ban (shop:delete) ──────────────────────────────
const ban = (id) => `/shops/admin/${id}/ban`;
caAuth('ban', 'PATCH', ban(SHOP_SELLER), { reason: 'x' });
muc('ban-ok', 'PATCH', ban(SHOP_SELLER), { body: { reason: 'Bán <b>hàng giả</b>' } });
muc('ban-nghi', 'PATCH', ban(SHOP_NGHI), { body: { reason: 'x' } });
muc('ban-da-ban', 'PATCH', ban(SHOP_BAN), { body: { reason: 'x' } });
muc('ban-khong-co', 'PATCH', ban(KHONG_CO), { body: { reason: 'x' } });
muc('ban-id-sai', 'PATCH', ban('abc'), { body: { reason: 'x' } });
muc('ban-ly-do-rong', 'PATCH', ban(SHOP_SELLER), { body: { reason: '' } });
muc('ban-ly-do-dai', 'PATCH', ban(SHOP_SELLER), { body: { reason: 'r'.repeat(501) } });
muc('ban-thieu-than', 'PATCH', ban(SHOP_SELLER));
muc('ban-seller', 'PATCH', ban(SHOP_SELLER), { auth: 'SELLER', body: { reason: 'x' } });
muc('ban-user', 'PATCH', ban(SHOP_SELLER), { auth: 'USER', body: { reason: 'x' } });

// ── PATCH /shops/admin/:id/unban (shop:delete) ────────────────────────────
const unban = (id) => `/shops/admin/${id}/unban`;
caAuth('unban', 'PATCH', unban(SHOP_BAN));
muc('unban-ok', 'PATCH', unban(SHOP_BAN));
muc('unban-chua-ban', 'PATCH', unban(SHOP_SELLER));
muc('unban-nghi', 'PATCH', unban(SHOP_NGHI));
muc('unban-khong-co', 'PATCH', unban(KHONG_CO));
muc('unban-id-sai', 'PATCH', unban('abc'));
muc('unban-co-than', 'PATCH', unban(SHOP_BAN), { body: { reason: 'x' } });
muc('unban-seller', 'PATCH', unban(SHOP_BAN), { auth: 'SELLER' });

const ids = new Set();
for (const d of dong) {
  if (ids.has(d.id)) throw new Error('trùng id ' + d.id);
  ids.add(d.id);
  process.stdout.write(JSON.stringify(d) + '\n');
}

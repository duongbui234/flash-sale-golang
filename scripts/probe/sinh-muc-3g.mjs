#!/usr/bin/env node
// scripts/probe/sinh-muc-3g.mjs — sinh test/golden/offline/review.muc.jsonl:
// biến thể một bước cho 11 route ghi review của lát 3g trên seed
// test/testdb/seed/review-ks3g.sql (+ review-ks3g.redis.json).
//
//   node scripts/probe/sinh-muc-3g.mjs test/golden/offline/review.muc.jsonl
//
// Quy trình lát nhanh (docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md);
// chuỗi nhiều bước nằm ở replaydiff.KichBan3g. Kiểm DTO chi tiết đã nằm ở
// corpus internal/catalog/review/testdata/dto.jsonl; ở đây chỉ vài ca đại diện.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const P = (s) => '01900000-0000-7000-8000-' + s;
const hx = (n) => n.toString(16).padStart(2, '0');
const I = (n) => P('0000003300' + hx(n));
const R = (n) => P('0000003400' + hx(n));
const KHONG_CO = P('0000003400ff');
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  seller2: [U('000000049944'), 'off-seller2'],
  user2: [U('000000049945'), 'off-user2'],
  user3: [U('000000049942'), 'off-user3'],
};
const MEDIA = (k) => 'http://minio.test:9000/flashsale/2026/11/01/' + k;

const dong = [];
function muc(id, method, path, { auth = 'USER', csrf = 'co', body, ct = JSON_CT, phien, ms, idem } = {}) {
  const m = { module: 'review', method, path: '/api/v1' + path, auth, csrf, msDongHo: ms ?? MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (idem !== undefined) m.idemKey = idem;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'rv-off-' + id, muc: m });
}
function caAuth(tien, method, path, { auth = 'USER', body, ghi = true, idem } = {}) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body, idem });
  muc(`${tien}-token-rac`, method, path, { auth: null, body, idem });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  if (ghi) {
    muc(`${tien}-csrf-lech`, method, path, { auth, csrf: 'lech', body, idem });
    muc(`${tien}-csrf-thieu`, method, path, { auth, csrf: 'khong', body, idem });
  }
}
function caRole(tien, method, path, opt = {}) {
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { ...opt, auth: r });
}
const tao = (n, them = {}) => ({ orderItemId: I(n), rating: 5, ...them });

// ── POST /reviews ─────────────────────────────────────────────────────────
caAuth('tao', 'POST', '/reviews', { body: tao(1), idem: 'k-auth' });
caRole('tao', 'POST', '/reviews', { body: tao(1), idem: 'k-role' });
muc('tao-khong-idem', 'POST', '/reviews', { body: tao(1) });
muc('tao-idem-rong', 'POST', '/reviews', { body: tao(1), idem: '' });
let k = 0;
const taoCa = (ten, body, opt = {}) => muc('tao-' + ten, 'POST', '/reviews', { body, idem: `k-${++k}`, ...opt });
taoCa('i1', tao(1));
taoCa('i1-binh-luan', tao(1, { rating: 4, comment: 'Hàng tốt, giao nhanh' }));
taoCa('i1-tu-tuc-nang', tao(1, { comment: 'đồ đéo ra gì' }));
taoCa('i1-tu-tuc-nhe', tao(1, { comment: 'shop ngu thật' }));
taoCa('i1-binh-luan-rong', tao(1, { comment: '' }));
taoCa('i1-anh-cho', tao(1, { images: [MEDIA('b.png')] }));
taoCa('i1-anh-xong', tao(1, { images: [MEDIA('a.png')] }));
taoCa('i1-anh-lech-co', tao(1, { images: [MEDIA('c.png')] }));
taoCa('i1-anh-hong', tao(1, { images: [MEDIA('d.png')] }));
taoCa('i1-anh-chua-len', tao(1, { images: [MEDIA('e.png')] }));
taoCa('i1-anh-s3-500', tao(1, { images: [MEDIA('loi.png')] }));
taoCa('i1-anh-khong-file', tao(1, { images: [MEDIA('cu.png')] }));
taoCa('i1-anh-nhieu', tao(1, { images: [MEDIA('b.png'), MEDIA('a.png'), MEDIA('e.png')] }));
taoCa('i1-anh-trung', tao(1, { images: [MEDIA('b.png'), MEDIA('b.png')] }));
taoCa('i1-video', tao(1, { videoUrl: MEDIA('v.mp4') }));
taoCa('i1-video-anh', tao(1, { images: [MEDIA('b.png')], videoUrl: MEDIA('v.mp4') }));
taoCa('i1-video-rong', tao(1, { videoUrl: '' }));
taoCa('i1-anh-host-sai', tao(1, { images: ['http://evil.test:9000/flashsale/2026/11/01/b.png'] }));
taoCa('i1-anh-cong-sai', tao(1, { images: ['http://minio.test:9001/flashsale/2026/11/01/b.png'] }));
taoCa('i1-anh-bucket-sai', tao(1, { images: ['http://minio.test:9000/khac/2026/11/01/b.png'] }));
taoCa('i1-anh-hoa', tao(1, { images: ['http://MINIO.test:9000/flashsale/2026/11/01/b.png'] }));
taoCa('i1-anh-https', tao(1, { images: ['https://minio.test:9000/flashsale/2026/11/01/b.png'] }));
taoCa('i1-anh-chi-bucket', tao(1, { images: ['http://minio.test:9000/flashsale/'] }));
taoCa('i1-video-host-sai', tao(1, { videoUrl: 'http://cdn.test/v.mp4' }));
taoCa('i1-anh-sai-truoc-tu-tuc', tao(1, { comment: 'đéo', images: ['http://cdn.test/a.png'] }));
taoCa('i4-sku-shop-khac', tao(4));
taoCa('i5-qua-han', tao(5));
taoCa('i6-chua-hoan-tat', tao(6));
taoCa('i7-khong-giao', tao(7));
taoCa('i8-da-hoan-tien', tao(8));
taoCa('i9-don-nguoi-khac', tao(9));
taoCa('i9-user2', tao(9), { phien: 'user2' });
taoCa('i10-hoan-tien-bi-tu-choi', tao(10));
taoCa('i11-da-danh-gia', tao(11));
taoCa('i12-bien-30-ngay', tao(12));
taoCa('i12-sau-bien', tao(12), { ms: MS + 1 });
taoCa('i13-don-khong-user', tao(13));
taoCa('khong-co-muc', { orderItemId: KHONG_CO, rating: 5 });
taoCa('admin-i1', tao(1), { auth: 'ADMIN' });
taoCa('rating-0', tao(1, { rating: 0 }));
taoCa('rating-chuoi', tao(1, { rating: '5' }));
taoCa('item-rac', { orderItemId: 'abc', rating: 5 });
taoCa('thua-truong', tao(1, { hacker: 1 }));
taoCa('than-rong', {});
taoCa('than-mang', []);
taoCa('than-null', 'null');
taoCa('than-hong', '{"orderItemId":');
taoCa('khong-than', undefined);
taoCa('text-plain', JSON.stringify(tao(1)), { ct: 'text/plain' });
// Idempotency (seed): k-dang-chay 409, k-treo chiếm lại, k-xong 201, k-xong-null.
const t10 = tao(10);
for (const key of ['k-dang-chay', 'k-treo', 'k-xong', 'k-xong-null']) muc('tao-idem-' + key, 'POST', '/reviews', { body: t10, idem: key });
muc('tao-idem-k-xong-dao-khoa', 'POST', '/reviews', { body: `{"rating":5,"orderItemId":"${I(10)}"}`, idem: 'k-xong' });
muc('tao-idem-k-xong-khoang-trang', 'POST', '/reviews', { body: `{ "orderItemId" : "${I(10)}", "rating" : 5 }`, idem: 'k-xong' });
muc('tao-idem-k-xong-than-khac', 'POST', '/reviews', { body: tao(10, { rating: 4 }), idem: 'k-xong' });
muc('tao-idem-k-dang-chay-than-khac', 'POST', '/reviews', { body: tao(1), idem: 'k-dang-chay' });
muc('tao-idem-k-xong-user2', 'POST', '/reviews', { body: { orderItemId: I(9), rating: 1 }, idem: 'k-xong', phien: 'user2' });
muc('tao-idem-k-xong-user2-than-khac', 'POST', '/reviews', { body: t10, idem: 'k-xong', phien: 'user2' });
muc('tao-idem-k-sua-o-post', 'POST', '/reviews', { body: { rating: 2 }, idem: 'k-sua' });
muc('tao-idem-k-dang-chay-het-khoa', 'POST', '/reviews', { body: t10, idem: 'k-dang-chay', ms: MS + 25_000 });
muc('tao-idem-k-dang-chay-dung-30s', 'POST', '/reviews', { body: t10, idem: 'k-dang-chay', ms: MS + 30_000 });
muc('tao-idem-k-treo-loi', 'POST', '/reviews', { body: tao(5), idem: 'k-treo' });
muc('tao-idem-dai', 'POST', '/reviews', { body: tao(1), idem: 'x'.repeat(300) });
muc('tao-idem-unicode-escape', 'POST', '/reviews', { body: `{"orderItemId":"${I(1)}","rating":5,"comment":"\\u0068i"}`, idem: 'k-esc' });

// ── GET /reviews/me ───────────────────────────────────────────────────────
caAuth('me', 'GET', '/reviews/me', { ghi: false });
caRole('me', 'GET', '/reviews/me');
muc('me-user2', 'GET', '/reviews/me', { phien: 'user2' });
muc('me-user3', 'GET', '/reviews/me', { phien: 'user3' });
['limit=1', 'limit=2', 'limit=50', 'sort=helpful', 'sort=highest', 'sort=lowest', 'sort=recent', 'rating=4', 'rating=5',
  'hasMedia=true', 'hasReply=true', 'limit=0', 'limit=51', 'sort=abc', 'rating=6', 'cursor=rac', 'cursor=', 'hacker=1',
  'limit=2&sort=lowest', 'hasMedia=false'].forEach((o, i) => muc(`me-q${i}`, 'GET', '/reviews/me?' + o));

// ── DELETE /reviews/:id ───────────────────────────────────────────────────
caAuth('xoa', 'DELETE', '/reviews/' + R(1));
caRole('xoa', 'DELETE', '/reviews/' + R(1));
[[1, 'r01'], [2, 'r02'], [4, 'r04-an'], [5, 'r05-da-xoa'], [6, 'r06-nguoi-khac'], [9, 'r09'], [11, 'r11']].forEach(([n, t]) =>
  muc('xoa-' + t, 'DELETE', '/reviews/' + R(n)));
muc('xoa-khong-co', 'DELETE', '/reviews/' + KHONG_CO);
muc('xoa-id-rac', 'DELETE', '/reviews/abc');
muc('xoa-id-hoa', 'DELETE', '/reviews/' + R(1).toUpperCase());
muc('xoa-user2-r06', 'DELETE', '/reviews/' + R(6), { phien: 'user2' });
muc('xoa-co-than', 'DELETE', '/reviews/' + R(1), { body: { x: 1 } });

// ── PATCH /reviews/:id ────────────────────────────────────────────────────
caAuth('sua', 'PATCH', '/reviews/' + R(1), { body: { rating: 2 } });
caRole('sua', 'PATCH', '/reviews/' + R(1), { body: { rating: 2 } });
const sua = (t, n, body, opt = {}) => muc('sua-' + t, 'PATCH', '/reviews/' + n, { body, ...opt });
sua('rating', R(1), { rating: 2 });
sua('rating-giu', R(1), { rating: 4 });
sua('binh-luan', R(1), { comment: 'Đã dùng một tuần' });
sua('binh-luan-null', R(1), { comment: null });
sua('binh-luan-rong', R(1), { comment: '' });
sua('tu-tuc', R(1), { comment: 'đéo tốt' });
sua('tu-tuc-nhe', R(1), { comment: 'ngu' });
sua('anh-them', R(1), { images: [MEDIA('b.png')] });
sua('anh-rong', R(1), { images: [] });
sua('anh-host-sai', R(1), { images: ['http://cdn.test/a.png'] });
sua('video', R(1), { videoUrl: MEDIA('v.mp4') });
sua('video-rong', R(1), { videoUrl: '' });
sua('than-rong', R(1), {});
sua('than-mang', R(1), []);
sua('than-null', R(1), 'null');
sua('khong-than', R(1), undefined);
sua('rating-sai', R(1), { rating: 9 });
sua('rating-sai-id-rac', 'abc', { rating: 9 });
sua('id-rac', 'abc', { rating: 2 });
sua('r02-het-han', R(2), { rating: 2 });
sua('r02-het-han-som', R(2), { rating: 2 }, { ms: MS - 2 });
sua('r03-du-lan', R(3), { rating: 2 });
sua('r04-an', R(4), { rating: 2 });
sua('r05-da-xoa', R(5), { rating: 2 });
sua('r06-nguoi-khac', R(6), { rating: 2 });
sua('r08-flagged-user2', R(8), { comment: 'xin lỗi' }, { phien: 'user2' });
sua('r08-flagged-user2-giu', R(8), { rating: 2 }, { phien: 'user2' });
sua('r09-anh-null', R(9), { rating: 2 });
sua('r09-anh-null-co-anh', R(9), { images: [MEDIA('b.png')] });
sua('r11-them-anh', R(11), { images: [MEDIA('cu.png'), MEDIA('b.png')] });
sua('r11-giu-anh', R(11), { images: [MEDIA('cu.png')] });
sua('r11-doi-video', R(11), { videoUrl: MEDIA('v.mp4') });
sua('r11-cung-video', R(11), { videoUrl: MEDIA('cu.mp4') });
sua('r11-rating', R(11), { rating: 1 });
sua('khong-co', KHONG_CO, { rating: 2 });
sua('idem-k-sua', R(1), { rating: 2 }, { idem: 'k-sua' });
sua('idem-k-sua-than-khac', R(1), { rating: 3 }, { idem: 'k-sua' });
sua('idem-k-sua-id-khac', R(11), { rating: 2 }, { idem: 'k-sua' });
sua('idem-moi', R(1), { rating: 3 }, { idem: 'k-moi' });
sua('idem-moi-loi', R(2), { rating: 3 }, { idem: 'k-moi' });
sua('idem-k-xong-cua-post', R(1), t10, { idem: 'k-xong' });
sua('idem-rong', R(1), { rating: 3 }, { idem: '' });

// ── POST /reviews/:id/reports ─────────────────────────────────────────────
caAuth('bc', 'POST', `/reviews/${R(10)}/reports`, { body: { reason: 'SPAM' } });
caRole('bc', 'POST', `/reviews/${R(10)}/reports`, { body: { reason: 'SPAM' } });
const bc = (t, n, body, opt = {}) => muc('bc-' + t, 'POST', `/reviews/${n}/reports`, { body, ...opt });
bc('r10-nguong', R(10), { reason: 'SPAM' });
bc('r10-nguong-chi-tiet', R(10), { reason: 'FAKE', detail: 'Không mua mà đánh giá' });
bc('r10-ngoai-cua-so', R(10), { reason: 'SPAM' }, { ms: Date.UTC(2026, 10, 14, 10, 0, 0, 1) });
bc('r10-bien-cua-so', R(10), { reason: 'SPAM' }, { ms: Date.UTC(2026, 10, 14, 10, 0, 0, 0) });
bc('r10-user3-trung', R(10), { reason: 'SPAM' }, { phien: 'user3' });
bc('r10-chinh-chu', R(10), { reason: 'SPAM' }, { phien: 'user2' });
bc('r06-trung', R(6), { reason: 'OTHER' });
bc('r06-user3', R(6), { reason: 'OFFENSIVE' }, { phien: 'user3' });
bc('r01-tu-bao-cao', R(1), { reason: 'SPAM' });
bc('r05-da-xoa', R(5), { reason: 'SPAM' }, { phien: 'user2' });
bc('r04-an', R(4), { reason: 'SPAM' }, { phien: 'user2' });
bc('r08-flagged', R(8), { reason: 'OFFTOPIC' });
bc('r07', R(7), { reason: 'SPAM' });
bc('khong-co', KHONG_CO, { reason: 'SPAM' });
bc('id-rac', 'abc', { reason: 'SPAM' });
bc('id-rac-than-sai', 'abc', { reason: 'x' });
bc('ly-do-sai', R(10), { reason: 'spam' });
bc('thieu-ly-do', R(10), {});
bc('chi-tiet-dai', R(10), { reason: 'OTHER', detail: 'a'.repeat(501) });
bc('chi-tiet-rong', R(10), { reason: 'OTHER', detail: '' });
bc('than-mang', R(10), []);
bc('than-mang-tu-bao-cao', R(1), []);
bc('than-mang-khong-co', KHONG_CO, []);
bc('khong-than', R(10), undefined);

// ── POST /reviews/:id/votes ───────────────────────────────────────────────
caAuth('vote', 'POST', `/reviews/${R(6)}/votes`);
caRole('vote', 'POST', `/reviews/${R(6)}/votes`);
const vote = (t, n, opt = {}) => muc('vote-' + t, 'POST', `/reviews/${n}/votes`, opt);
vote('r06', R(6));
vote('r06-user3-bo', R(6), { phien: 'user3' });
vote('r07-bo', R(7));
vote('r01-chinh-minh', R(1));
vote('r04-an', R(4));
vote('r05-da-xoa', R(5));
vote('r08-flagged', R(8));
vote('khong-co', KHONG_CO);
vote('id-rac', 'abc');
vote('co-than', R(6), { body: { x: 1 } });

// ── DELETE /reviews/:id/votes ─────────────────────────────────────────────
caAuth('bovote', 'DELETE', `/reviews/${R(7)}/votes`);
caRole('bovote', 'DELETE', `/reviews/${R(7)}/votes`);
const bovote = (t, n, opt = {}) => muc('bovote-' + t, 'DELETE', `/reviews/${n}/votes`, opt);
bovote('r07', R(7));
bovote('r06-chua-vote', R(6));
bovote('r06-user3', R(6), { phien: 'user3' });
bovote('r05-da-xoa', R(5));
bovote('r04-an', R(4));
bovote('khong-co', KHONG_CO);
bovote('id-rac', 'abc');

// ── GET /seller/reviews ───────────────────────────────────────────────────
caAuth('sl', 'GET', '/seller/reviews', { ghi: false });
caRole('sl', 'GET', '/seller/reviews');
muc('sl-seller2', 'GET', '/seller/reviews', { auth: 'SELLER', phien: 'seller2' });
muc('sl-admin-q', 'GET', '/seller/reviews?limit=1', { auth: 'ADMIN' });

// ── PATCH /seller/reviews/:id/reply ───────────────────────────────────────
caAuth('tl', 'PATCH', `/seller/reviews/${R(6)}/reply`, { auth: 'SELLER', body: { reply: 'Cảm ơn' } });
caRole('tl', 'PATCH', `/seller/reviews/${R(6)}/reply`, { body: { reply: 'Cảm ơn' } });
const tl = (t, n, body, opt = {}) => muc('tl-' + t, 'PATCH', `/seller/reviews/${n}/reply`, { auth: 'SELLER', body, ...opt });
tl('r06', R(6), { reply: 'Cảm ơn bạn đã ủng hộ' });
tl('r07-da-tra-loi', R(7), { reply: 'x' }, { phien: 'seller2' });
tl('r08-flagged', R(8), { reply: 'Shop xin lỗi' });
tl('r04-an', R(4), { reply: 'x' });
tl('r05-da-xoa', R(5), { reply: 'x' });
tl('r12-tra-loi-rong', R(12), { reply: 'Bổ sung' });
tl('r13-shop-da-xoa', R(13), { reply: 'x' }, { phien: 'seller2' });
tl('r14-seller2', R(14), { reply: 'Cảm ơn nhé' }, { phien: 'seller2' });
tl('r14-seller-khac', R(14), { reply: 'x' });
tl('r06-seller2-khac-shop', R(6), { reply: 'x' }, { phien: 'seller2' });
tl('admin-r06', R(6), { reply: 'Admin trả lời' }, { auth: 'ADMIN' });
tl('khong-co', KHONG_CO, { reply: 'x' });
tl('id-rac', 'abc', { reply: 'x' });
tl('id-rac-than-sai', 'abc', { reply: '' });
tl('rong', R(6), { reply: '' });
tl('dai', R(6), { reply: 'a'.repeat(1001) });
tl('vua-1000', R(6), { reply: 'á'.repeat(1000) });
tl('so', R(6), { reply: 1 });
tl('than-mang', R(6), []);
tl('than-mang-r07', R(7), [], { phien: 'seller2' });
tl('khong-than', R(6), undefined);

// ── GET /admin/reviews/queue ──────────────────────────────────────────────
caAuth('q', 'GET', '/admin/reviews/queue', { auth: 'ADMIN', ghi: false });
caRole('q', 'GET', '/admin/reviews/queue');
['limit=1', 'sort=lowest', 'rating=1', 'limit=0', 'cursor=rac', 'hasReply=true'].forEach((o, i) =>
  muc(`q-q${i}`, 'GET', '/admin/reviews/queue?' + o, { auth: 'ADMIN' }));

// ── PATCH /admin/reviews/:id/status ───────────────────────────────────────
caAuth('kd', 'PATCH', `/admin/reviews/${R(8)}/status`, { auth: 'ADMIN', body: { status: 'PUBLISHED' } });
caRole('kd', 'PATCH', `/admin/reviews/${R(8)}/status`, { body: { status: 'PUBLISHED' } });
const kd = (t, n, body, opt = {}) => muc('kd-' + t, 'PATCH', `/admin/reviews/${n}/status`, { auth: 'ADMIN', body, ...opt });
kd('r08-publish', R(8), { status: 'PUBLISHED' });
kd('r08-an', R(8), { status: 'HIDDEN' });
kd('r06-an', R(6), { status: 'HIDDEN' });
kd('r06-publish-trung', R(6), { status: 'PUBLISHED' });
kd('r04-publish', R(4), { status: 'PUBLISHED' });
kd('r04-an-trung', R(4), { status: 'HIDDEN' });
kd('r05-da-xoa', R(5), { status: 'PUBLISHED' });
kd('khong-co', KHONG_CO, { status: 'HIDDEN' });
kd('id-rac', 'abc', { status: 'HIDDEN' });
kd('flagged', R(6), { status: 'FLAGGED' });
kd('removed', R(6), { status: 'REMOVED' });
kd('thuong', R(6), { status: 'hidden' });
kd('thieu', R(6), {});
kd('than-mang', R(6), []);
kd('than-mang-r08', R(8), []);
kd('khong-than', R(6), undefined);

const ids = new Set();
for (const d of dong) {
  if (ids.has(d.id)) throw new Error('trùng id ' + d.id);
  ids.add(d.id);
}
fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.error(`${dong.length} mục`);

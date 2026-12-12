#!/usr/bin/env node
// scripts/probe/sinh-muc-3d2.mjs — sinh test/golden/offline/upload.muc.jsonl:
// biến thể một bước cho 7 route của lát 3d.2 (UploadController: presigned,
// confirm, DELETE :id, review-image, review-video; ShopController: logo
// upload-url, logo confirm) trên seed test/testdb/seed/upload-ks3d2.sql và
// MinIO giả của replaydiff.
//
//   node scripts/probe/sinh-muc-3d2.mjs > test/golden/offline/upload.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan3d2.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14T03:04:05.678Z
const JSON_CT = 'application/json';
const F = (n) => '01900000-0000-7000-8000-0000000f00' + String(n).padStart(2, '0');
const R = (n) => '01900000-0000-7000-8000-0000000f10' + String(n).padStart(2, '0');
const KHONG_CO = '01900000-0000-7000-8000-0000000fffff';

const dong = [];
function muc(id, method, path, { auth = 'SELLER', csrf = 'co', body, ct = JSON_CT } = {}) {
  const m = { module: 'upload', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'upl-off-' + id, muc: m });
}
// caAuth: 5 ca chặn ở guard; khongQuyen là role thiếu quyền của route.
function caAuth(tien, method, path, body, khongQuyen, auth = 'SELLER') {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-csrf-lech`, method, path, { auth, csrf: 'lech', body });
  muc(`${tien}-csrf-thieu`, method, path, { auth, csrf: 'khong', body });
  muc(`${tien}-${khongQuyen.toLowerCase()}`, method, path, { auth: khongQuyen, body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
}
const tep = (o) => ({ originalName: 'anh.png', mimeType: 'image/png', size: 1234, checksum: 'ck-moi', ...o });

// ── POST /upload/presigned ────────────────────────────────────────────────
const P = '/upload/presigned';
caAuth('ps', 'POST', P, tep({ type: 1 }), 'USER');
const ps = {
  'moi': tep({ type: 1 }),
  'moi-khong-duoi': tep({ type: 1, originalName: 'anh' }),
  'moi-duoi-rong': tep({ type: 1, originalName: 'anh.' }),
  'moi-nhieu-cham': tep({ type: 1, originalName: 'a.b.JPG' }),
  'moi-ten-unicode': tep({ type: 1, originalName: 'ảnh đẹp <1>.png' }),
  'moi-duoi-unicode': tep({ type: 1, originalName: 'x.ảnh' }),
  'moi-duoi-khoang': tep({ type: 1, originalName: 'x.a b+c&d' }),
  'moi-duoi-dai': tep({ type: 1, originalName: 'x.' + 'e'.repeat(1100) }),
  'moi-pdf': tep({ type: 5, mimeType: 'application/pdf', originalName: 'cv.pdf', size: 10485760 }),
  'moi-webm': tep({ type: 4, mimeType: 'video/webm', originalName: 'v.webm', size: 1 }),
  'moi-logo': tep({ type: 3, mimeType: 'image/webp' }),
  'moi-review-video': tep({ type: 9, mimeType: 'video/quicktime', originalName: 'v.mov' }),
  'trung-xong': tep({ type: 1, checksum: 'ck-xong' }),
  'trung-cho': tep({ type: 1, checksum: 'ck-cho' }),
  'trung-hong': tep({ type: 1, checksum: 'ck-hong' }),
  'trung-xong-sai-mime': tep({ type: 1, checksum: 'ck-xong', mimeType: 'image/gif' }),
  'type-0': tep({ type: 0 }), 'type-10': tep({ type: 10 }), 'type-chuoi': tep({ type: '1' }),
  'type-null': tep({ type: null }), 'type-le': tep({ type: 1.5 }), 'type-am-khong': tep({ type: -0 }),
  'mime-gif': tep({ type: 1, mimeType: 'image/gif' }),
  'mime-hoa': tep({ type: 1, mimeType: 'IMAGE/PNG' }),
  'mime-sai-loai': tep({ type: 2, mimeType: 'video/mp4' }),
  'co-vuot': tep({ type: 2, size: 1048577 }), 'co-bien': tep({ type: 1, size: 2097152 }),
  'co-vuot-1': tep({ type: 1, size: 2097153 }), 'co-khong-lo': tep({ type: 9, size: 1e20 }),
  'co-0': tep({ type: 1, size: 0 }), 'co-le': tep({ type: 1, size: 1.5 }), 'co-chuoi': tep({ type: 1, size: '1' }),
  'ten-rong': tep({ type: 1, originalName: '' }), 'ten-so': tep({ type: 1, originalName: 5 }),
  'checksum-thieu': { type: 1, originalName: 'a.png', mimeType: 'image/png', size: 1 },
  'thua-key': tep({ type: 1, userId: 'x' }),
};
for (const [k, b] of Object.entries(ps)) muc(`ps-${k}`, 'POST', P, { body: b });
muc('ps-admin', 'POST', P, { auth: 'ADMIN', body: tep({ type: 1 }) });
muc('ps-than-rong', 'POST', P, { body: {} });
muc('ps-than-sai-json', 'POST', P, { body: '{"type":' });
muc('ps-mime-surrogate', 'POST', P, { body: '{"type":1,"originalName":"a.png","mimeType":"image/\\ud800png","size":1,"checksum":"ck"}' });
muc('ps-mime-nul', 'POST', P, { body: '{"type":1,"originalName":"a.png","mimeType":"a\\u0000b","size":1,"checksum":"ck"}' });

// ── POST /upload/confirm ──────────────────────────────────────────────────
const C = '/upload/confirm';
const xn = (o) => ({ fileObjectId: F(2), entityType: 1, entityId: 'sp-9', ...o });
caAuth('xn', 'POST', C, xn(), 'USER');
const xnCa = {
  'cho': xn(), 'xong': xn({ fileObjectId: F(1) }), 'khong-co': xn({ fileObjectId: KHONG_CO }),
  'id-rac': xn({ fileObjectId: 'abc' }), 'id-hoa': xn({ fileObjectId: F(2).toUpperCase() }),
  'hong': xn({ fileObjectId: F(7) }), 'chua-len': xn({ fileObjectId: F(6) }), 'loi-s3': xn({ fileObjectId: F(9) }),
  'lech-co': xn({ fileObjectId: F(3) }), 'lech-mime': xn({ fileObjectId: F(4) }), 'khong-ct': xn({ fileObjectId: F(5) }),
  'video-sai-loai': xn({ fileObjectId: F(8) }), 'video-dung': xn({ fileObjectId: F(8), entityType: 4 }),
  'to-anh': xn({ fileObjectId: F(10) }), 'to-review': xn({ fileObjectId: F(10), entityType: 8 }),
  'xong-sai-loai': xn({ fileObjectId: F(1), entityType: 4 }),
  'entity-0': xn({ entityType: 0 }), 'entity-chuoi': xn({ entityType: '1' }),
  'file-rong': xn({ fileObjectId: '' }), 'file-so': xn({ fileObjectId: 2 }),
  'entity-id-rong': xn({ entityId: '' }), 'entity-id-unicode': xn({ entityId: 'sp-ả <x>' }),
  'thua-key': xn({ userId: 'x' }),
};
for (const [k, b] of Object.entries(xnCa)) muc(`xn-${k}`, 'POST', C, { body: b });
muc('xn-admin', 'POST', C, { auth: 'ADMIN', body: xn({ fileObjectId: F(14), entityType: 3 }) });
muc('xn-than-rong', 'POST', C, { body: {} });

// ── DELETE /upload/:id ────────────────────────────────────────────────────
const D = (id) => `/upload/${id}`;
caAuth('xoa', 'DELETE', D(R(3)), undefined, 'USER');
const xoaCa = {
  'ref-cuoi': R(1), 'ref-cuoi-2': R(2), 'con-ref': R(3), 's3-loi': R(5), 'da-xoa': R(6), 'deleted-2': R(7),
  'nguoi-khac': R(4), 'khong-co': KHONG_CO, 'rac': 'abc', 'hoa': R(3).toUpperCase(), 'chu-presigned': 'presigned',
};
for (const [k, id] of Object.entries(xoaCa)) muc(`xoa-${k}`, 'DELETE', D(id));
muc('xoa-admin-nguoi-khac', 'DELETE', D(R(4)), { auth: 'ADMIN' });
muc('xoa-co-than', 'DELETE', D(R(3)), { body: { x: 1 } });

// ── POST /upload/review-image và review-video ─────────────────────────────
for (const [tien, duong, goc] of [
  ['rvi', '/upload/review-image', { originalName: 'r.jpg', mimeType: 'image/jpeg', size: 5000, checksum: 'ck-rv' }],
  ['rvv', '/upload/review-video', { originalName: 'r.mp4', mimeType: 'video/mp4', size: 777777, checksum: 'ck-rv' }],
]) {
  const m = (o) => ({ ...goc, ...o });
  caAuth(tien, 'POST', duong, m(), 'SELLER', 'USER');
  const anh = tien === 'rvi';
  const ca = {
    'moi': m(), 'png': m({ mimeType: anh ? 'image/png' : 'video/quicktime', originalName: anh ? 'r.png' : 'r.mov' }),
    'mime-sai': m({ mimeType: anh ? 'video/mp4' : 'video/webm' }),
    'co-bien': m({ size: anh ? 5242880 : 52428800 }), 'co-vuot': m({ size: anh ? 5242881 : 52428801 }),
    'trung-xong': m({ checksum: 'ck-xong' }), 'trung-cho': m({ checksum: anh ? 'ck-cho' : 'ck-video' }),
    'trung-hong': m({ checksum: 'ck-hong' }), 'khong-duoi': m({ originalName: 'r' }),
    'duoi-unicode': m({ originalName: 'r.ảnh ?#' }), 'duoi-dai': m({ originalName: 'r.' + 'e'.repeat(1100) }),
    'co-type': m({ type: anh ? 8 : 9 }), 'co-0': m({ size: 0 }), 'co-chuoi': m({ size: '5' }),
    'ten-thieu': { mimeType: goc.mimeType, size: 1, checksum: 'x' }, 'mime-so': m({ mimeType: 1 }),
    'checksum-rong': m({ checksum: '' }),
  };
  for (const [k, b] of Object.entries(ca)) muc(`${tien}-${k}`, 'POST', duong, { auth: 'USER', body: b });
  muc(`${tien}-admin`, 'POST', duong, { auth: 'ADMIN', body: m() });
  muc(`${tien}-than-rong`, 'POST', duong, { auth: 'USER', body: {} });
}

// ── POST /shops/me/logo/upload-url ────────────────────────────────────────
const LU = '/shops/me/logo/upload-url';
const lg = (o) => ({ originalName: 'logo.webp', mimeType: 'image/webp', size: 4321, checksum: 'ck-lg', ...o });
caAuth('lu', 'POST', LU, lg(), 'USER');
const luCa = {
  'moi': lg(), 'png': lg({ mimeType: 'image/png', originalName: 'l.png' }), 'jpeg': lg({ mimeType: 'image/jpeg', originalName: 'l' }),
  'gif': lg({ mimeType: 'image/gif' }), 'co-bien': lg({ size: 1048576 }), 'co-vuot': lg({ size: 1048577 }),
  'trung-xong': lg({ checksum: 'ck-xong' }), 'trung-cho': lg({ checksum: 'ck-logo' }), 'trung-hong': lg({ checksum: 'ck-hong' }),
  'co-type': lg({ type: 3 }), 'co-0': lg({ size: 0 }), 'ten-rong': lg({ originalName: '' }), 'duoi-dai': lg({ originalName: 'l.' + 'x'.repeat(1100) }),
};
for (const [k, b] of Object.entries(luCa)) muc(`lu-${k}`, 'POST', LU, { body: b });
muc('lu-admin-bi-ban', 'POST', LU, { auth: 'ADMIN', body: lg() });
muc('lu-admin-bi-ban-than-sai', 'POST', LU, { auth: 'ADMIN', body: lg({ size: 0 }) });
muc('lu-admin-bi-ban-gif', 'POST', LU, { auth: 'ADMIN', body: lg({ mimeType: 'image/gif' }) });
muc('lu-than-rong', 'POST', LU, { body: {} });

// ── PATCH /shops/me/logo/confirm ──────────────────────────────────────────
const LC = '/shops/me/logo/confirm';
caAuth('lc', 'PATCH', LC, { fileObjectId: F(14) }, 'USER');
const lcCa = {
  'ok': F(14), 'to': F(15), 'png': F(2), 'xong': F(1), 'chua-len': F(6), 'hong': F(7), 'lech-mime': F(4),
  'video': F(8), 'khong-co': KHONG_CO, 'rac': 'abc', 'rong': '', 'so': 14,
};
for (const [k, id] of Object.entries(lcCa)) muc(`lc-${k}`, 'PATCH', LC, { body: { fileObjectId: id } });
muc('lc-admin-bi-ban', 'PATCH', LC, { auth: 'ADMIN', body: { fileObjectId: F(14) } });
muc('lc-thua-key', 'PATCH', LC, { body: { fileObjectId: F(14), logoUrl: 'http://x' } });
muc('lc-than-rong', 'PATCH', LC, { body: {} });

const out = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
if (process.argv[2]) fs.writeFileSync(process.argv[2], out);
else process.stdout.write(out);
process.stderr.write(`${dong.length} biến thể\n`);

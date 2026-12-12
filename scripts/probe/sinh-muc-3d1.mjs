#!/usr/bin/env node
// scripts/probe/sinh-muc-3d1.mjs — sinh test/golden/offline/product-image.muc.jsonl:
// biến thể một bước cho 3 route ghi ảnh sản phẩm của lát 3d.1 (POST
// /products/:productId/images, PATCH …/:imageId/main, DELETE …/:imageId) trên
// seed test/testdb/seed/product-image-ks3d.sql.
//
//   node scripts/probe/sinh-muc-3d1.mjs > test/golden/offline/product-image.muc.jsonl
//
// Quy trình lát nhanh (docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md);
// chuỗi nhiều bước nằm ở replaydiff.KichBan3d1.
import fs from 'node:fs';

const MS = 1794625445678;
const JSON_CT = 'application/json';
const SP = '01900000-0000-7000-8000-0000000d0001'; // shop SELLER, 3 ảnh
const SP_KHAC = '01900000-0000-7000-8000-0000000d0002'; // shop người khác
const SP_XOA = '01900000-0000-7000-8000-0000000d0003'; // deleted = 1
const SP_TRONG = '01900000-0000-7000-8000-0000000d0004'; // chưa ảnh, status 0
const SP_XOA2 = '01900000-0000-7000-8000-0000000d0005'; // deleted = 2
const KHONG_CO = '01900000-0000-7000-8000-0000000dffff';
const A1 = '01900000-0000-7000-8000-0000000e0001'; // main của SP
const A2 = '01900000-0000-7000-8000-0000000e0002';
const A3 = '01900000-0000-7000-8000-0000000e0003';
const A4 = '01900000-0000-7000-8000-0000000e0004'; // ảnh của SP_KHAC
const A5 = '01900000-0000-7000-8000-0000000e0005'; // ảnh của SP_XOA
const ANH_KHONG_CO = '01900000-0000-7000-8000-0000000effff';

const dong = [];
function muc(id, method, path, { auth = 'SELLER', csrf = 'co', body, ct = JSON_CT } = {}) {
  const m = { module: 'product-image', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'pimg-off-' + id, muc: m });
}
function caAuth(tien, method, path, body) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
  muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
  muc(`${tien}-user`, method, path, { auth: 'USER', body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
}

// ── POST /products/:productId/images ──────────────────────────────────────
const tao = (p) => `/products/${p}/images`;
const URL = 'http://localhost:9000/products/moi.png';
caAuth('tao', 'POST', tao(SP), { url: URL });
muc('tao-toi-thieu', 'POST', tao(SP), { body: { url: URL } });
muc('tao-du', 'POST', tao(SP), { body: { url: 'https://cdn.vn/a.jpg', alt: 'Ảnh <b>đẹp</b> & rõ', position: 7, isMain: false } });
muc('tao-main', 'POST', tao(SP), { body: { url: URL, isMain: true } });
muc('tao-main-sp-trong', 'POST', tao(SP_TRONG), { body: { url: URL, isMain: true, position: 1000 } });
muc('tao-main-false', 'POST', tao(SP), { body: { url: URL, isMain: false, alt: null, position: null } });
muc('tao-admin-sp-khac', 'POST', tao(SP_KHAC), { auth: 'ADMIN', body: { url: URL, isMain: true } });
muc('tao-seller-sp-khac', 'POST', tao(SP_KHAC), { body: { url: URL } });
muc('tao-sp-xoa', 'POST', tao(SP_XOA), { body: { url: URL } });
muc('tao-sp-xoa2', 'POST', tao(SP_XOA2), { body: { url: URL } });
muc('tao-admin-sp-xoa', 'POST', tao(SP_XOA), { auth: 'ADMIN', body: { url: URL } });
muc('tao-sp-khong-co', 'POST', tao(KHONG_CO), { body: { url: URL } });
muc('tao-sp-rac', 'POST', tao('abc'), { body: { url: URL } });
muc('tao-sp-hoa', 'POST', tao(SP.toUpperCase()), { body: { url: URL } });
muc('tao-sp-ngoac', 'POST', tao(`{${SP}}`), { body: { url: URL } });
muc('tao-sp-rac-than-sai', 'POST', tao('abc'), { body: { url: 'x y' } });
muc('tao-seller-sp-khac-than-sai', 'POST', tao(SP_KHAC), { body: {} });
// Biên DTO (cùng ca của p-dto.mjs, ở đây qua HTTP thật).
const dto = {
  'url-thieu': {}, 'url-null': { url: null }, 'url-so': { url: 1 }, 'url-rong': { url: '' },
  'url-js': { url: 'javascript:alert(1)' }, 'url-khong-giao-thuc': { url: 'localhost:9000/x' },
  'url-ten-tron': { url: 'abc' }, 'url-ftp': { url: 'ftp://a.vn/x' }, 'url-ws': { url: 'ws://a.vn' },
  'url-tuong-doi': { url: '//a.vn/x' }, 'url-gach-duoi': { url: 'http://a_b.vn/x' }, 'url-ipv6': { url: 'http://[::1]:9000/x' },
  'url-cong-sai': { url: 'http://a.vn:99999/x' }, 'url-the': { url: 'http://a.vn/<x>' }, 'url-khoang': { url: 'http://a.vn/ x' },
  'url-dai-2084': { url: 'https://a.vn/' + 'x'.repeat(2071) }, 'url-dai-2085': { url: 'https://a.vn/' + 'x'.repeat(2072) },
  'url-unicode': { url: 'http://điện.vn/ảnh.png' }, 'url-auth': { url: 'http://u:p@a.vn/x' }, 'url-hoa': { url: 'HTTPS://A.VN/X?Y#Z' },
  'alt-so': { url: URL, alt: 5 }, 'alt-255': { url: URL, alt: 'a'.repeat(255) }, 'alt-256': { url: URL, alt: 'a'.repeat(256) },
  'alt-emoji': { url: URL, alt: '😀'.repeat(255) }, 'alt-rong': { url: URL, alt: '' },
  'pos-am': { url: URL, position: -1 }, 'pos-1001': { url: URL, position: 1001 }, 'pos-le': { url: URL, position: 1.5 },
  'pos-chuoi': { url: URL, position: '3' }, 'pos-am-khong': { url: URL, position: -0 }, 'pos-0': { url: URL, position: 0 },
  'main-chuoi': { url: URL, isMain: 'true' }, 'main-so': { url: URL, isMain: 1 }, 'thua-key': { url: URL, productId: SP_KHAC },
  'hai-sai': { url: 1, alt: 2, position: 'x', isMain: 'y' },
};
for (const [k, b] of Object.entries(dto)) muc(`tao-${k}`, 'POST', tao(SP), { body: b });
muc('tao-than-rong', 'POST', tao(SP));
muc('tao-than-sai-json', 'POST', tao(SP), { body: '{"url":' });
muc('tao-than-mang', 'POST', tao(SP), { body: '[]' });
muc('tao-url-nul', 'POST', tao(SP), { body: '{"url":"http://a.vn/\\u0000x"}' });
muc('tao-alt-nul', 'POST', tao(SP), { body: `{"url":"${URL}","alt":"a\\u0000b"}` });
muc('tao-alt-surrogate', 'POST', tao(SP), { body: `{"url":"${URL}","alt":"a\\ud800b"}` });
muc('tao-url-surrogate', 'POST', tao(SP), { body: '{"url":"http://a.vn/\\ud800"}' });

// ── PATCH /products/:productId/images/:imageId/main ───────────────────────
const main = (p, a) => `/products/${p}/images/${a}/main`;
caAuth('main', 'PATCH', main(SP, A2));
muc('main-a2', 'PATCH', main(SP, A2));
muc('main-a3', 'PATCH', main(SP, A3));
muc('main-da-main', 'PATCH', main(SP, A1));
muc('main-admin-sp-khac', 'PATCH', main(SP_KHAC, A4), { auth: 'ADMIN' });
muc('main-seller-sp-khac', 'PATCH', main(SP_KHAC, A4));
muc('main-anh-sp-khac', 'PATCH', main(SP, A4));
muc('main-admin-anh-sp-khac', 'PATCH', main(SP, A4), { auth: 'ADMIN' });
muc('main-sp-xoa', 'PATCH', main(SP_XOA, A5));
muc('main-anh-khong-co', 'PATCH', main(SP, ANH_KHONG_CO));
muc('main-anh-rac', 'PATCH', main(SP, 'abc'));
muc('main-anh-hoa', 'PATCH', main(SP, A2.toUpperCase()));
muc('main-sp-rac', 'PATCH', main('abc', A2));
muc('main-sp-khong-co', 'PATCH', main(KHONG_CO, A2));
muc('main-sp-hoa', 'PATCH', main(SP.toUpperCase(), A3));
muc('main-co-than', 'PATCH', main(SP, A2), { body: { isMain: false, hacker: 1 } });
muc('main-seller-sp-khac-anh-rac', 'PATCH', main(SP_KHAC, 'abc'));

// ── DELETE /products/:productId/images/:imageId ───────────────────────────
const xoa = (p, a) => `/products/${p}/images/${a}`;
caAuth('xoa', 'DELETE', xoa(SP, A2));
muc('xoa-a2', 'DELETE', xoa(SP, A2));
muc('xoa-main', 'DELETE', xoa(SP, A1));
muc('xoa-admin-sp-khac', 'DELETE', xoa(SP_KHAC, A4), { auth: 'ADMIN' });
muc('xoa-seller-sp-khac', 'DELETE', xoa(SP_KHAC, A4));
muc('xoa-anh-sp-khac', 'DELETE', xoa(SP, A4));
muc('xoa-sp-xoa', 'DELETE', xoa(SP_XOA, A5));
muc('xoa-admin-sp-xoa', 'DELETE', xoa(SP_XOA, A5), { auth: 'ADMIN' });
muc('xoa-anh-khong-co', 'DELETE', xoa(SP, ANH_KHONG_CO));
muc('xoa-anh-rac', 'DELETE', xoa(SP, 'abc'));
muc('xoa-anh-hoa', 'DELETE', xoa(SP, A2.toUpperCase()));
muc('xoa-anh-ngoac', 'DELETE', xoa(SP, `{${A3}}`));
muc('xoa-sp-rac', 'DELETE', xoa('abc', A2));
muc('xoa-sp-khong-co', 'DELETE', xoa(KHONG_CO, A2));
muc('xoa-co-than', 'DELETE', xoa(SP, A3), { body: { x: 1 } });

const out = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
if (process.argv[2]) fs.writeFileSync(process.argv[2], out);
else process.stdout.write(out);
process.stderr.write(`${dong.length} biến thể\n`);

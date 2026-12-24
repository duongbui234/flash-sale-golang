#!/usr/bin/env node
// scripts/probe/sinh-muc-3e.mjs — sinh test/golden/offline/product.muc.jsonl:
// biến thể một bước cho 7 route ghi sản phẩm của lát 3e (POST /products,
// PATCH /products/:id, DELETE /products/:id, PATCH /products/:id/restore,
// PATCH /products/:id/skus/:skuId, POST /products/:id/attributes,
// POST /products/:id/skus) trên seed test/testdb/seed/product-ks3e.sql (+
// product-ks3e.redis.json).
//
//   node scripts/probe/sinh-muc-3e.mjs test/golden/offline/product.muc.jsonl
//
// Quy trình lát nhanh (docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md);
// chuỗi nhiều bước nằm ở replaydiff.KichBan3e.
import fs from 'node:fs';

const MS = 1794625445678;
const JSON_CT = 'application/json';
const P = (s) => '01900000-0000-7000-8000-' + s;
const SP = P('0000000d0001'); // shop SELLER, 2 thuộc tính, 2 SKU
const SP_KHAC = P('0000000d0002'); // shop c0004 (seller2)
const SP_XOA = P('0000000d0003'); // deleted = 1
const SP_TRONG = P('0000000d0004'); // không thuộc tính/SKU, status 0
const SP_XOA2 = P('0000000d0005'); // deleted = 2
const KHONG_CO = P('0000000dffff');
const SKU1 = P('0000000f0001');
const SKU2 = P('0000000f0002');
const SKU3 = P('0000000f0003'); // của SP_KHAC
const SKU4 = P('0000000f0004'); // của SP_XOA
const SKU_KHONG_CO = P('0000000fffff');
const CAT = P('000000001001');
const CAT2 = P('000000001002');
const CAT_KHONG_CO = P('00000000ffff');
const SHOP = P('0000000c0001');
const SHOP4 = P('0000000c0004');
const SHOP_KHOA = P('0000000c0005');
const SHOP_KHONG_CO = P('0000000cffff');
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
// Phiên của redis.json: [sub, sid].
const PHIEN = {
  seller2: [U('000000049944'), 'off-seller2'],
  seller3: [U('000000049945'), 'off-seller3'],
  seller4: [U('000000049946'), 'off-seller4'],
};

const dong = [];
function muc(id, method, path, { auth = 'SELLER', csrf = 'co', body, ct = JSON_CT, phien, sid } = {}) {
  const m = { module: 'product', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (sid) m.sid = sid;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'prod-off-' + id, muc: m });
}
function caAuth(tien, method, path, body) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
  muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
  muc(`${tien}-user`, method, path, { auth: 'USER', body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
}
// Ca RequireRecentAuth: phiên của SELLER (sub …0a02) với lastAuthAt khác nhau.
function caGanDay(tien, method, path, body) {
  for (const s of ['cu', 'bien', 'tao', 'tao-cu', 'khong', 'hong', 'chuoi', 'chuoi-rac', 'khong-so', 'mang', 'dung', 'null', 'mat']) {
    muc(`${tien}-phien-${s}`, method, path, { body, sid: 'off-' + s });
  }
}

// ── POST /products ────────────────────────────────────────────────────────
// Giá SKU là số nguyên đồng từ Nest 3533369 (@IsInt, QĐ4b-16): thân mẫu giá
// nguyên để các biến thể đi tới service; giá lẻ là biến thể riêng (*-gia-le*).
const sku = (ma, attrs, x = {}) => ({ sku: ma, price: 100000, originalPrice: 120000, attributes: attrs, stock: 10, ...x });
const TAO = {
  name: 'Áo thun',
  categoryId: CAT,
  attributes: [{ name: 'Màu', values: ['Đỏ', 'Xanh'] }, { name: 'Size', values: ['M', 'L'], position: 1 }],
  skus: [sku('AO-DO-M', { Màu: 'Đỏ', Size: 'M' }), sku('AO-XANH-L', { Size: 'L', Màu: 'Xanh' }, { price: 99000, stock: 0 })],
};
const tao = (x = {}) => ({ ...TAO, ...x });
caAuth('tao', 'POST', '/products', TAO);
caGanDay('tao', 'POST', '/products', TAO);
muc('tao-du', 'POST', '/products', { body: TAO });
muc('tao-mo-ta', 'POST', '/products', { body: tao({ description: '<p>Đẹp <b>lắm</b><script>x()</script><a href="javascript:1" onclick="y">l</a></p>' }) });
muc('tao-mo-ta-rong', 'POST', '/products', { body: tao({ description: '' }) });
muc('tao-mo-ta-null', 'POST', '/products', { body: tao({ description: null }) });
muc('tao-ten-the', 'POST', '/products', { body: tao({ name: '<b>Áo</b> & "quần" <i>x' }) });
muc('tao-ten-ky-hieu', 'POST', '/products', { body: tao({ name: '!!! ### ***' }) });
muc('tao-ten-dai', 'POST', '/products', { body: tao({ name: 'Ả'.repeat(300) }) });
muc('tao-ten-emoji', 'POST', '/products', { body: tao({ name: 'Áo 😀 đẹp ⚡ Ǆ ß İ' }) });
muc('tao-ten-chi-the', 'POST', '/products', { body: tao({ name: '<b></b>' }) });
muc('tao-ten-khoang', 'POST', '/products', { body: tao({ name: '   ' }) });
muc('tao-rong', 'POST', '/products', { body: tao({ attributes: [], skus: [] }) });
muc('tao-sku-khong-thuoc-tinh', 'POST', '/products', { body: tao({ attributes: [], skus: [sku('X-1', {})] }) });
muc('tao-sku-thieu-thuoc-tinh', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ' })] }) });
muc('tao-sku-thua-thuoc-tinh', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M', Kiểu: 'A' })] }) });
muc('tao-sku-sai-ten', 'POST', '/products', { body: tao({ skus: [sku('X-1', { màu: 'Đỏ', Size: 'M' })] }) });
muc('tao-sku-gia-tri-la', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Tím', Size: 9 })] }) });
muc('tao-sku-thu-tu-utf16', 'POST', '/products', { body: tao({ attributes: [{ name: 'Z', values: ['1'] }, { name: 'a', values: ['2'] }, { name: 'É', values: ['3'] }, { name: '😀', values: ['4'] }, { name: 'Ａ', values: ['5'] }], skus: [sku('X-1', { 'Ａ': 1, '😀': 1, É: 1, a: 1, Z: 1 })] }) });
muc('tao-thuoc-tinh-trung-ten', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: ['1'] }, { name: 'A', values: ['2'] }], skus: [sku('X-1', { A: '1' })] }) });
muc('tao-thuoc-tinh-khong-gia-tri', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: [] }], skus: [] }) });
muc('tao-thuoc-tinh-pos', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: ['1', '2', '3'], position: 7 }, { name: 'B', values: ['x'], position: -2 }], skus: [] }) });
muc('tao-thuoc-tinh-pos-lon', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: ['1'], position: 2147483648 }], skus: [] }) });
muc('tao-thuoc-tinh-pos-bien', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: ['1'], position: 2147483647 }, { name: 'B', values: ['1'], position: -2147483648 }], skus: [] }) });
muc('tao-hai-sku-trung', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }), sku('X-1', { Màu: 'Đỏ', Size: 'L' })] }) });
muc('tao-sku-trung-co-san', 'POST', '/products', { body: tao({ skus: [sku('DT-A-DO-M', { Màu: 'Đỏ', Size: 'M' })] }) });
muc('tao-gia-0', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 0, originalPrice: 0 })] }) });
muc('tao-gia-am-khong', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"X","price":-0,"originalPrice":-0.0,"attributes":{},"stock":-0}]}' });
muc('tao-gia-le', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 0.1 + 0.2, originalPrice: 12345.67895 })] }) });
muc('tao-gia-le-nua', 'POST', '/products', { body: tao({ skus: [sku('AO-DO-M', { Màu: 'Đỏ', Size: 'M' }), sku('AO-XANH-L', { Size: 'L', Màu: 'Xanh' }, { price: 99000.5, stock: 0 })] }) });
muc('tao-gia-goc-le', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { originalPrice: 120000.5 })] }) });
muc('tao-gia-le-am', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: -0.5, originalPrice: -1.25 })] }) });
muc('tao-gia-le-chuoi', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: '1.5', originalPrice: '2' })] }) });
muc('tao-gia-le-ten-rong', 'POST', '/products', { body: tao({ name: '', skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1.5 })] }) });
muc('tao-gia-nguyen-dang-le', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"X","price":100.000,"originalPrice":12e3,"attributes":{},"stock":1}]}' });
muc('tao-gia-nho', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1e-7, originalPrice: 5e-5 })] }) });
muc('tao-gia-bien', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 999999999999999.9, originalPrice: 99999999999999.99 })] }) });
muc('tao-gia-tran', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1e15 })] }) });
muc('tao-gia-1e21', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1e21 })] }) });
muc('tao-gia-tron-len', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"X","price":999999999999999.99999,"originalPrice":1,"attributes":{},"stock":1}]}' });
muc('tao-gia-mu', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"X","price":1.5E3,"originalPrice":2e+2,"attributes":{},"stock":1E1}]}' });
muc('tao-ton-lon', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { stock: 2147483648 })] }) });
muc('tao-ton-bien', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { stock: 2147483647 })] }) });
muc('tao-ton-lon-sku-2', 'POST', '/products', { body: tao({ skus: [sku('X-1', { Màu: 'Đỏ', Size: 'M' }), sku('X-2', { Màu: 'Đỏ', Size: 'L' }, { stock: 9e15 })] }) });
muc('tao-sku-ten-dai', 'POST', '/products', { body: tao({ skus: [sku('S'.repeat(500), { Màu: 'Đỏ', Size: 'M' })] }) });
muc('tao-sku-attr-long', 'POST', '/products', { body: tao({ attributes: [{ name: 'A', values: ['1'] }], skus: [sku('X-1', { A: { b: [1, null, true, 'x'], c: 1.5e300 } })] }) });
muc('tao-sku-attr-mang', 'POST', '/products', { body: tao({ attributes: [], skus: [sku('X-1', [])] }) });
muc('tao-sku-attr-mang-1', 'POST', '/products', { body: tao({ attributes: [{ name: '0', values: ['a'] }], skus: [sku('X-1', ['a'])] }) });
muc('tao-sku-attr-so-key', 'POST', '/products', { body: tao({ attributes: [{ name: '10', values: ['a'] }, { name: '2', values: ['b'] }, { name: 'b', values: ['c'] }], skus: [sku('X-1', { b: 'c', 10: 'a', 2: 'b' })] }) });
muc('tao-sku-attr-proto', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"__proto__","values":["x"]}],"skus":[{"sku":"X","price":1,"originalPrice":1,"attributes":{"__proto__":"x"},"stock":1}]}' });
muc('tao-shop-id-seller', 'POST', '/products', { body: tao({ shopId: SHOP4 }) });
muc('tao-admin-shop', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: SHOP4 }) });
muc('tao-admin-shop-khoa', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: SHOP_KHOA }) });
muc('tao-admin-thieu-shop', 'POST', '/products', { auth: 'ADMIN', body: TAO });
muc('tao-admin-shop-rong', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: '' }) });
muc('tao-admin-shop-khong-co', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: SHOP_KHONG_CO }) });
muc('tao-admin-shop-rac', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: 'abc' }) });
muc('tao-admin-shop-hoa', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: SHOP4.toUpperCase() }) });
muc('tao-admin-shop-so', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: 5 }) });
muc('tao-admin-shop-sai-sku', 'POST', '/products', { auth: 'ADMIN', body: tao({ shopId: SHOP_KHONG_CO, skus: [sku('X', {})] }) });
muc('tao-seller2', 'POST', '/products', { phien: 'seller2', body: TAO });
muc('tao-seller3-shop-khoa', 'POST', '/products', { phien: 'seller3', body: TAO });
muc('tao-seller4-khong-shop', 'POST', '/products', { phien: 'seller4', body: TAO });
muc('tao-seller4-sai-sku', 'POST', '/products', { phien: 'seller4', body: tao({ skus: [sku('X', {})] }) });
muc('tao-danh-muc-khong-co', 'POST', '/products', { body: tao({ categoryId: CAT_KHONG_CO }) });
muc('tao-danh-muc-2', 'POST', '/products', { body: tao({ categoryId: CAT2 }) });
muc('tao-danh-muc-hoa', 'POST', '/products', { body: tao({ categoryId: CAT2.toUpperCase() }) });
muc('tao-danh-muc-v4', 'POST', '/products', { body: tao({ categoryId: '9b2f1c4e-7a3d-4b6e-8f1a-2c3d4e5f6a7b' }) });
muc('tao-surrogate-ten', 'POST', '/products', { body: '{"name":"A\\ud800B","categoryId":"' + CAT + '","attributes":[],"skus":[]}' });
muc('tao-surrogate-gia-tri', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"M","values":["\\udc00x"]}],"skus":[]}' });
muc('tao-surrogate-sku-attr', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"M","values":["x"]}],"skus":[{"sku":"X","price":1,"originalPrice":1,"attributes":{"M":"\\ud800"},"stock":1}]}' });
muc('tao-surrogate-sku-ma', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"X\\ud800","price":1,"originalPrice":1,"attributes":{},"stock":1}]}' });
muc('tao-nul-ten', 'POST', '/products', { body: '{"name":"A\\u0000B","categoryId":"' + CAT + '","attributes":[],"skus":[]}' });
muc('tao-nul-gia-tri', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"M","values":["x","y\\u0000"]}],"skus":[]}' });
muc('tao-nul-ten-thuoc-tinh', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"M\\u0000","values":["x"]}],"skus":[]}' });
muc('tao-nul-sku-attr', 'POST', '/products', { body: '{"name":"A","categoryId":"' + CAT + '","attributes":[{"name":"M","values":["x"]}],"skus":[{"sku":"X","price":1,"originalPrice":1,"attributes":{"M":"a\\u0000"},"stock":1}]}' });
muc('tao-nul-mo-ta', 'POST', '/products', { body: '{"name":"A","description":"x\\u0000y","categoryId":"' + CAT + '","attributes":[],"skus":[]}' });
// Biên DTO qua HTTP thật (corpus đầy đủ ở internal/catalog/product/testdata/dto-ghi.jsonl).
const dtoTao = {
  'thieu-het': {}, 'ten-thieu': { ...TAO, name: undefined }, 'ten-rong': tao({ name: '' }), 'ten-so': tao({ name: 5 }),
  'danh-muc-rac': tao({ categoryId: 'abc' }), 'danh-muc-null': tao({ categoryId: null }), 'thuoc-tinh-obj': tao({ attributes: {} }),
  'thuoc-tinh-thieu': tao({ attributes: undefined }), 'sku-thieu': tao({ skus: undefined }), 'sku-null': tao({ skus: null }),
  'thuoc-tinh-phan-tu-so': tao({ attributes: [1] }), 'thuoc-tinh-gia-tri-rong': tao({ attributes: [{ name: 'A', values: [''] }] }),
  'thuoc-tinh-gia-tri-so': tao({ attributes: [{ name: 'A', values: [1, 'x'] }] }), 'thuoc-tinh-pos-le': tao({ attributes: [{ name: 'A', values: ['x'], position: 1.5 }] }),
  'sku-gia-am': tao({ skus: [sku('X', {}, { price: -1 })] }), 'sku-gia-chuoi': tao({ skus: [sku('X', {}, { price: '1' })] }),
  'sku-ton-le': tao({ skus: [sku('X', {}, { stock: 1.5 })] }), 'sku-attr-chuoi': tao({ skus: [sku('X', 'abc')] }),
  'sku-attr-null': tao({ skus: [sku('X', null)] }), 'sku-rong': tao({ skus: [{}] }), 'sku-ma-rong': tao({ skus: [sku('', {})] }),
  'shop-null': tao({ shopId: null }), 'thua-key': tao({ status: 0, deleted: 1, slug: 'x', id: SP }), 'hai-loi': tao({ name: '', skus: [{ price: -1 }] }),
};
for (const [k, b] of Object.entries(dtoTao)) muc(`tao-dto-${k}`, 'POST', '/products', { body: b });
muc('tao-than-rong', 'POST', '/products');
muc('tao-than-sai-json', 'POST', '/products', { body: '{"name":' });
muc('tao-than-mang', 'POST', '/products', { body: '[]' });
muc('tao-sai-content-type', 'POST', '/products', { body: JSON.stringify(TAO), ct: 'text/plain' });
muc('tao-dto-sai-seller4', 'POST', '/products', { phien: 'seller4', body: {} });

// ── PATCH /products/:id ───────────────────────────────────────────────────
const sp = (id) => `/products/${id}`;
caAuth('sua', 'PATCH', sp(SP), { name: 'Mới' });
caGanDay('sua', 'PATCH', sp(SP), { name: 'Mới' });
muc('sua-ten', 'PATCH', sp(SP), { body: { name: 'Điện thoại <b>B</b>' } });
muc('sua-mo-ta', 'PATCH', sp(SP), { body: { description: '<h1>x</h1><img src=x onerror=y>' } });
muc('sua-mo-ta-rong', 'PATCH', sp(SP), { body: { description: '' } });
muc('sua-mo-ta-null', 'PATCH', sp(SP), { body: { description: null } });
muc('sua-danh-muc', 'PATCH', sp(SP), { body: { categoryId: CAT2 } });
muc('sua-danh-muc-null', 'PATCH', sp(SP), { body: { categoryId: null } });
muc('sua-danh-muc-khong-co', 'PATCH', sp(SP), { body: { categoryId: CAT_KHONG_CO } });
muc('sua-ca-ba', 'PATCH', sp(SP), { body: { name: 'X', description: 'Y', categoryId: CAT2 } });
muc('sua-rong', 'PATCH', sp(SP), { body: {} });
muc('sua-khong-than', 'PATCH', sp(SP));
muc('sua-thua-key', 'PATCH', sp(SP), { body: { status: 0, slug: 'hack', shopId: SHOP4, deleted: 1 } });
muc('sua-ten-null', 'PATCH', sp(SP), { body: { name: null } });
muc('sua-ten-rong', 'PATCH', sp(SP), { body: { name: '' } });
muc('sua-ten-chi-the', 'PATCH', sp(SP), { body: { name: '<i></i>' } });
muc('sua-ten-so', 'PATCH', sp(SP), { body: { name: 1 } });
muc('sua-danh-muc-rac', 'PATCH', sp(SP), { body: { categoryId: 'abc' } });
muc('sua-surrogate', 'PATCH', sp(SP), { body: '{"name":"\\ud83d"}' });
muc('sua-nul', 'PATCH', sp(SP), { body: '{"name":"a\\u0000"}' });
muc('sua-than-mang', 'PATCH', sp(SP), { body: '[]' });
muc('sua-sp-trong', 'PATCH', sp(SP_TRONG), { body: { name: 'Giày mới' } });
muc('sua-sp-xoa', 'PATCH', sp(SP_XOA), { body: { name: 'Mũ mới' } });
muc('sua-sp-xoa2', 'PATCH', sp(SP_XOA2), { body: { name: 'T' } });
muc('sua-admin-sp-xoa', 'PATCH', sp(SP_XOA), { auth: 'ADMIN', body: { name: 'Mũ mới' } });
muc('sua-admin-sp-khac', 'PATCH', sp(SP_KHAC), { auth: 'ADMIN', body: { name: 'Q' } });
muc('sua-seller-sp-khac', 'PATCH', sp(SP_KHAC), { body: { name: 'Q' } });
muc('sua-seller2-sp-khac', 'PATCH', sp(SP_KHAC), { phien: 'seller2', body: { name: 'Q' } });
muc('sua-seller2-sp', 'PATCH', sp(SP), { phien: 'seller2', body: { name: 'Q' } });
muc('sua-seller3', 'PATCH', sp(SP), { phien: 'seller3', body: { name: 'Q' } });
muc('sua-sp-khong-co', 'PATCH', sp(KHONG_CO), { body: { name: 'Q' } });
muc('sua-admin-sp-khong-co', 'PATCH', sp(KHONG_CO), { auth: 'ADMIN', body: { name: 'Q' } });
muc('sua-admin-sp-khong-co-rong', 'PATCH', sp(KHONG_CO), { auth: 'ADMIN', body: {} });
muc('sua-sp-rac', 'PATCH', sp('abc'), { body: { name: 'Q' } });
muc('sua-admin-sp-rac', 'PATCH', sp('abc'), { auth: 'ADMIN', body: { name: 'Q' } });
muc('sua-sp-hoa', 'PATCH', sp(SP.toUpperCase()), { body: { name: 'Q' } });
muc('sua-sp-ngoac', 'PATCH', sp(`{${SP}}`), { body: { name: 'Q' } });
muc('sua-sp-khong-gach', 'PATCH', sp(SP.replace(/-/g, '')), { auth: 'ADMIN', body: { name: 'Q' } });
muc('sua-sp-rac-than-sai', 'PATCH', sp('abc'), { body: { name: '' } });

// ── DELETE /products/:id ──────────────────────────────────────────────────
caAuth('xoa', 'DELETE', sp(SP));
caGanDay('xoa', 'DELETE', sp(SP));
muc('xoa-sp', 'DELETE', sp(SP));
muc('xoa-sp-trong', 'DELETE', sp(SP_TRONG));
muc('xoa-sp-xoa', 'DELETE', sp(SP_XOA));
muc('xoa-sp-xoa2', 'DELETE', sp(SP_XOA2));
muc('xoa-admin-sp-xoa', 'DELETE', sp(SP_XOA), { auth: 'ADMIN' });
muc('xoa-admin-sp-khac', 'DELETE', sp(SP_KHAC), { auth: 'ADMIN' });
muc('xoa-seller-sp-khac', 'DELETE', sp(SP_KHAC));
muc('xoa-seller2-sp-khac', 'DELETE', sp(SP_KHAC), { phien: 'seller2' });
muc('xoa-sp-khong-co', 'DELETE', sp(KHONG_CO));
muc('xoa-admin-sp-khong-co', 'DELETE', sp(KHONG_CO), { auth: 'ADMIN' });
muc('xoa-sp-rac', 'DELETE', sp('abc'));
muc('xoa-admin-sp-rac', 'DELETE', sp('abc'), { auth: 'ADMIN' });
muc('xoa-sp-hoa', 'DELETE', sp(SP.toUpperCase()));
muc('xoa-admin-sp-hoa', 'DELETE', sp(SP.toUpperCase()), { auth: 'ADMIN' });
muc('xoa-co-than', 'DELETE', sp(SP), { body: { x: 1 } });

// ── PATCH /products/:id/restore ───────────────────────────────────────────
const kp = (id) => `/products/${id}/restore`;
caAuth('kp', 'PATCH', kp(SP_XOA));
caGanDay('kp', 'PATCH', kp(SP_XOA));
muc('kp-sp-xoa', 'PATCH', kp(SP_XOA));
muc('kp-sp-chua-xoa', 'PATCH', kp(SP));
muc('kp-sp-xoa2', 'PATCH', kp(SP_XOA2));
muc('kp-sp-trong', 'PATCH', kp(SP_TRONG));
muc('kp-admin-sp-xoa', 'PATCH', kp(SP_XOA), { auth: 'ADMIN' });
muc('kp-admin-sp-khac', 'PATCH', kp(SP_KHAC), { auth: 'ADMIN' });
muc('kp-seller-sp-khac', 'PATCH', kp(SP_KHAC));
muc('kp-sp-khong-co', 'PATCH', kp(KHONG_CO));
muc('kp-admin-sp-khong-co', 'PATCH', kp(KHONG_CO), { auth: 'ADMIN' });
muc('kp-sp-rac', 'PATCH', kp('abc'));
muc('kp-admin-sp-rac', 'PATCH', kp('abc'), { auth: 'ADMIN' });
muc('kp-sp-hoa', 'PATCH', kp(SP_XOA.toUpperCase()));
muc('kp-co-than', 'PATCH', kp(SP_XOA), { body: { deleted: 0 } });

// ── PATCH /products/:id/skus/:skuId ───────────────────────────────────────
const ss = (p, s) => `/products/${p}/skus/${s}`;
caAuth('ssku', 'PATCH', ss(SP, SKU1), { price: 5 });
caGanDay('ssku', 'PATCH', ss(SP, SKU1), { price: 5 });
muc('ssku-gia', 'PATCH', ss(SP, SKU1), { body: { price: 123456.789 } });
muc('ssku-gia-nguyen', 'PATCH', ss(SP, SKU1), { body: { price: 123456 } });
muc('ssku-gia-goc-le', 'PATCH', ss(SP, SKU1), { body: { originalPrice: 2000000.5 } });
muc('ssku-gia-le-ca-hai', 'PATCH', ss(SP, SKU1), { body: { price: 1.5, originalPrice: 2.5 } });
muc('ssku-gia-le-am', 'PATCH', ss(SP, SKU1), { body: { price: -0.5 } });
muc('ssku-gia-le-status', 'PATCH', ss(SP, SKU1), { body: { price: 7.5, status: 0 } });
muc('ssku-gia-mu', 'PATCH', ss(SP, SKU1), { body: '{"price":1E3,"originalPrice":2.0}' });
muc('ssku-gia-le-sku-khong-co', 'PATCH', ss(SP, SKU_KHONG_CO), { body: { price: 0.5 } });
muc('ssku-ca-ba', 'PATCH', ss(SP, SKU2), { body: { price: 1, originalPrice: 2, status: 0 } });
muc('ssku-status', 'PATCH', ss(SP, SKU1), { body: { status: 7 } });
muc('ssku-status-am', 'PATCH', ss(SP, SKU1), { body: { status: -1 } });
muc('ssku-status-lon', 'PATCH', ss(SP, SKU1), { body: { status: 2147483648 } });
muc('ssku-gia-tran', 'PATCH', ss(SP, SKU1), { body: { price: 1e15 } });
muc('ssku-gia-nho', 'PATCH', ss(SP, SKU1), { body: { originalPrice: 1e-7 } });
muc('ssku-gia-0', 'PATCH', ss(SP, SKU1), { body: { price: 0 } });
muc('ssku-rong', 'PATCH', ss(SP, SKU1), { body: {} });
muc('ssku-khong-than', 'PATCH', ss(SP, SKU1));
muc('ssku-thua-key', 'PATCH', ss(SP, SKU1), { body: { sku: 'HACK', productId: SP_KHAC, stock: 1 } });
muc('ssku-gia-null', 'PATCH', ss(SP, SKU1), { body: { price: null } });
muc('ssku-status-null', 'PATCH', ss(SP, SKU1), { body: { status: null } });
muc('ssku-gia-am', 'PATCH', ss(SP, SKU1), { body: { price: -1 } });
muc('ssku-gia-chuoi', 'PATCH', ss(SP, SKU1), { body: { price: '5' } });
muc('ssku-status-le', 'PATCH', ss(SP, SKU1), { body: { status: 1.5 } });
muc('ssku-than-mang', 'PATCH', ss(SP, SKU1), { body: '[]' });
muc('ssku-sku-sp-khac', 'PATCH', ss(SP, SKU3), { body: { price: 5 } });
muc('ssku-admin-sku-sp-khac', 'PATCH', ss(SP, SKU3), { auth: 'ADMIN', body: { price: 5 } });
muc('ssku-admin-sp-khac', 'PATCH', ss(SP_KHAC, SKU3), { auth: 'ADMIN', body: { price: 5 } });
muc('ssku-seller-sp-khac', 'PATCH', ss(SP_KHAC, SKU3), { body: { price: 5 } });
muc('ssku-seller2-sp-khac', 'PATCH', ss(SP_KHAC, SKU3), { phien: 'seller2', body: { status: 0 } });
muc('ssku-sp-xoa', 'PATCH', ss(SP_XOA, SKU4), { body: { price: 5 } });
muc('ssku-admin-sp-xoa', 'PATCH', ss(SP_XOA, SKU4), { auth: 'ADMIN', body: { status: 1 } });
muc('ssku-sku-khong-co', 'PATCH', ss(SP, SKU_KHONG_CO), { body: { price: 5 } });
muc('ssku-sku-rac', 'PATCH', ss(SP, 'abc'), { body: { price: 5 } });
muc('ssku-sku-hoa', 'PATCH', ss(SP, SKU1.toUpperCase()), { body: { price: 5 } });
muc('ssku-sp-rac', 'PATCH', ss('abc', SKU1), { body: { price: 5 } });
muc('ssku-admin-sp-rac', 'PATCH', ss('abc', SKU1), { auth: 'ADMIN', body: { price: 5 } });
muc('ssku-sp-khong-co', 'PATCH', ss(KHONG_CO, SKU1), { body: { price: 5 } });
muc('ssku-admin-sp-khong-co', 'PATCH', ss(KHONG_CO, SKU1), { auth: 'ADMIN', body: { price: 5 } });
muc('ssku-sp-hoa', 'PATCH', ss(SP.toUpperCase(), SKU1), { body: { price: 5 } });
muc('ssku-sku-rac-rong', 'PATCH', ss(SP, 'abc'), { body: {} });

// ── POST /products/:id/attributes ─────────────────────────────────────────
const tt = (p) => `/products/${p}/attributes`;
const TT = { name: 'Chất liệu', values: ['Cotton', 'Lụa'] };
caAuth('tt', 'POST', tt(SP), TT);
caGanDay('tt', 'POST', tt(SP), TT);
muc('tt-du', 'POST', tt(SP), { body: TT });
muc('tt-pos', 'POST', tt(SP), { body: { ...TT, position: 9 } });
muc('tt-pos-am', 'POST', tt(SP), { body: { ...TT, position: -3 } });
muc('tt-pos-lon', 'POST', tt(SP), { body: { ...TT, position: 2147483648 } });
muc('tt-pos-null', 'POST', tt(SP), { body: { ...TT, position: null } });
muc('tt-khong-gia-tri', 'POST', tt(SP), { body: { name: 'X', values: [] } });
muc('tt-trung-ten', 'POST', tt(SP), { body: { name: 'Màu', values: ['Vàng'] } });
muc('tt-gia-tri-trung', 'POST', tt(SP), { body: { name: 'X', values: ['a', 'a', 'A'] } });
muc('tt-sp-trong', 'POST', tt(SP_TRONG), { body: TT });
muc('tt-sp-xoa', 'POST', tt(SP_XOA), { body: TT });
muc('tt-sp-xoa2', 'POST', tt(SP_XOA2), { body: TT });
muc('tt-admin-sp-xoa', 'POST', tt(SP_XOA), { auth: 'ADMIN', body: TT });
muc('tt-admin-sp-khac', 'POST', tt(SP_KHAC), { auth: 'ADMIN', body: TT });
muc('tt-seller-sp-khac', 'POST', tt(SP_KHAC), { body: TT });
muc('tt-seller2-sp-khac', 'POST', tt(SP_KHAC), { phien: 'seller2', body: TT });
muc('tt-sp-khong-co', 'POST', tt(KHONG_CO), { body: TT });
muc('tt-admin-sp-khong-co', 'POST', tt(KHONG_CO), { auth: 'ADMIN', body: TT });
muc('tt-sp-rac', 'POST', tt('abc'), { body: TT });
muc('tt-admin-sp-rac', 'POST', tt('abc'), { auth: 'ADMIN', body: TT });
muc('tt-sp-hoa', 'POST', tt(SP.toUpperCase()), { body: TT });
muc('tt-surrogate', 'POST', tt(SP), { body: '{"name":"\\ud800","values":["x\\udfff"]}' });
muc('tt-nul', 'POST', tt(SP), { body: '{"name":"a","values":["\\u0000"]}' });
muc('tt-nul-ten', 'POST', tt(SP), { body: '{"name":"\\u0000","values":["x"]}' });
const dtoTT = {
  'thieu-het': {}, 'ten-rong': { name: '', values: ['x'] }, 'ten-so': { name: 1, values: ['x'] }, 'gia-tri-thieu': { name: 'x' },
  'gia-tri-chuoi': { name: 'x', values: 'a' }, 'gia-tri-rong': { name: 'x', values: ['a', ''] }, 'gia-tri-so': { name: 'x', values: [1] },
  'gia-tri-null': { name: 'x', values: [null] }, 'pos-le': { ...TT, position: 1.5 }, 'pos-chuoi': { ...TT, position: '1' },
  'thua-key': { ...TT, productId: SP_KHAC, id: SP },
};
for (const [k, b] of Object.entries(dtoTT)) muc(`tt-dto-${k}`, 'POST', tt(SP), { body: b });
muc('tt-than-mang', 'POST', tt(SP), { body: '[]' });
muc('tt-khong-than', 'POST', tt(SP));
muc('tt-sp-rac-than-sai', 'POST', tt('abc'), { body: {} });

// ── POST /products/:id/skus ───────────────────────────────────────────────
const ts = (p) => `/products/${p}/skus`;
const TS = sku('DT-A-XANH-L', { Màu: 'Xanh', Size: 'L' }, { price: 1050000, stock: 3 });
caAuth('ts', 'POST', ts(SP), TS);
caGanDay('ts', 'POST', ts(SP), TS);
muc('ts-du', 'POST', ts(SP), { body: TS });
muc('ts-dao-key', 'POST', ts(SP), { body: sku('X-1', { Size: 'M', Màu: 'Tím' }) });
muc('ts-thieu-attr', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ' }) });
muc('ts-thua-attr', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M', K: 1 }) });
muc('ts-attr-rong-sp-trong', 'POST', ts(SP_TRONG), { body: sku('G-1', {}) });
muc('ts-attr-sp-trong', 'POST', ts(SP_TRONG), { body: sku('G-1', { A: 1 }) });
muc('ts-trung-ma', 'POST', ts(SP), { body: sku('DT-A-DO-M', { Màu: 'Đỏ', Size: 'M' }) });
muc('ts-trung-ma-sp-khac', 'POST', ts(SP), { body: sku('QUAN-L', { Màu: 'Đỏ', Size: 'M' }) });
muc('ts-gia-tran', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { originalPrice: 1e16 }) });
muc('ts-gia-le', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1050000.25 }) });
muc('ts-gia-goc-le', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { originalPrice: 0.5 }) });
muc('ts-gia-le-ca-hai', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 99.99, originalPrice: 100.01 }) });
muc('ts-gia-le-sp-khong-co', 'POST', ts(KHONG_CO), { body: sku('X-1', {}, { price: 1.5 }) });
muc('ts-gia-nho', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { price: 1.23456789e-5 }) });
muc('ts-ton-lon', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { stock: 3000000000 }) });
muc('ts-ton-0', 'POST', ts(SP), { body: sku('X-1', { Màu: 'Đỏ', Size: 'M' }, { stock: 0 }) });
muc('ts-attr-long', 'POST', ts(SP), { body: sku('X-1', { Màu: ['Đỏ'], Size: { a: null } }) });
muc('ts-surrogate-attr', 'POST', ts(SP), { body: '{"sku":"X","price":1,"originalPrice":1,"attributes":{"Màu":"\\ud800","Size":"M"},"stock":1}' });
muc('ts-surrogate-key', 'POST', ts(SP), { body: '{"sku":"X","price":1,"originalPrice":1,"attributes":{"M\\ud800u":"a","Size":"M"},"stock":1}' });
muc('ts-surrogate-ma', 'POST', ts(SP), { body: '{"sku":"\\udfffX","price":1,"originalPrice":1,"attributes":{"Màu":"a","Size":"M"},"stock":1}' });
muc('ts-nul-attr', 'POST', ts(SP), { body: '{"sku":"X","price":1,"originalPrice":1,"attributes":{"Màu":"a\\u0000","Size":"M"},"stock":1}' });
muc('ts-nul-ma', 'POST', ts(SP), { body: '{"sku":"X\\u0000","price":1,"originalPrice":1,"attributes":{"Màu":"a","Size":"M"},"stock":1}' });
muc('ts-sp-xoa', 'POST', ts(SP_XOA), { body: sku('M-2', {}) });
muc('ts-sp-xoa2', 'POST', ts(SP_XOA2), { body: sku('M-2', {}) });
muc('ts-admin-sp-xoa', 'POST', ts(SP_XOA), { auth: 'ADMIN', body: sku('M-2', {}) });
muc('ts-admin-sp-khac', 'POST', ts(SP_KHAC), { auth: 'ADMIN', body: sku('Q-2', { Size: 'XL' }) });
muc('ts-seller-sp-khac', 'POST', ts(SP_KHAC), { body: sku('Q-2', { Size: 'XL' }) });
muc('ts-seller2-sp-khac', 'POST', ts(SP_KHAC), { phien: 'seller2', body: sku('Q-2', { Size: 'XL' }) });
muc('ts-sp-khong-co', 'POST', ts(KHONG_CO), { body: TS });
muc('ts-admin-sp-khong-co', 'POST', ts(KHONG_CO), { auth: 'ADMIN', body: TS });
muc('ts-sp-rac', 'POST', ts('abc'), { body: TS });
muc('ts-admin-sp-rac', 'POST', ts('abc'), { auth: 'ADMIN', body: TS });
muc('ts-sp-hoa', 'POST', ts(SP.toUpperCase()), { body: TS });
const dtoTS = {
  'thieu-het': {}, 'ma-rong': { ...TS, sku: '' }, 'gia-am': { ...TS, price: -0.01 }, 'gia-chuoi': { ...TS, price: '1' },
  'gia-nan': '{"sku":"X","price":NaN}', 'attr-null': { ...TS, attributes: null }, 'attr-chuoi': { ...TS, attributes: 'x' },
  'attr-mang': { ...TS, attributes: [] }, 'ton-le': { ...TS, stock: 0.5 }, 'ton-am': { ...TS, stock: -1 },
  'ton-chuoi': { ...TS, stock: '1' }, 'thua-key': { ...TS, productId: SP_KHAC, status: 0 }, 'gia-goc-thieu': { ...TS, originalPrice: undefined },
};
for (const [k, b] of Object.entries(dtoTS)) muc(`ts-dto-${k}`, 'POST', ts(SP), { body: b });
muc('ts-than-mang', 'POST', ts(SP), { body: '[]' });
muc('ts-khong-than', 'POST', ts(SP));
muc('ts-sp-rac-than-sai', 'POST', ts('abc'), { body: {} });

const ids = new Set();
for (const d of dong) {
  if (ids.has(d.id)) throw new Error('id trùng: ' + d.id);
  ids.add(d.id);
}
const out = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
if (process.argv[2]) fs.writeFileSync(process.argv[2], out);
else process.stdout.write(out);
process.stderr.write(`${dong.length} biến thể\n`);

#!/usr/bin/env node
// scripts/probe/p-isurl.mjs — corpus cho isURL của validator (bản THẬT trong
// node_modules của Nest) với ba bộ tuỳ chọn DTO dùng:
//   "tld0"       {require_tld:false}                         (product-image, payment)
//   "tld0proto"  {require_tld:false, require_protocol:true}   (review)
//   "macDinh"    {}                                          (refund)
// Ca: danh sách viết tay (biên từng nhánh của isURL/isFQDN/isIP) + ca ghép
// ngẫu nhiên có hạt giống cố định từ các mảnh "nguy hiểm".
// Ghi mỗi dòng {"u16":[đơn vị UTF-16], "tuyChon", "kq": bool}.
//
// Chạy (gốc repo Go):
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-isurl.mjs > internal/platform/jsquery/testdata/isurl.jsonl
'use strict';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const cv = req('class-validator');
const vpkg = createRequire(req.resolve('class-validator'))('validator/package.json');

const TUY_CHON = {
  tld0: () => ({ require_tld: false }),
  tld0proto: () => ({ require_tld: false, require_protocol: true }),
  macDinh: () => ({}),
};

const tay = [
  '', 'a', 'abc', 'localhost', 'http://localhost', 'http://localhost:9000/b/k.png', 'https://a.vn/x.png',
  'HTTP://A.VN', 'hTtPs://a.vn', 'ftp://a.vn', 'ftps://a.vn', 'ws://a.vn', 'javascript:alert(1)', 'mailto:a@b.c',
  'mailto:', 'Mailto:a@b.c', 'data:image/png;base64,xx', 'file:///etc/passwd', '//a.vn', '///a.vn', 'http:///a.vn',
  'http://', 'http:', 'http:/a.vn', 'http:a.vn', 'a.vn:80', 'a.vn:0', 'a.vn:65535', 'a.vn:65536', 'a.vn:080', 'a.vn:',
  'a.vn:-1', 'a.vn:8a', 'a.vn: 80', 'a.vn:80:90', 'localhost:9000', 'localhost:9000/x', 'user:pass@a.vn',
  'user@a.vn', '@a.vn', ':@a.vn', ':x@a.vn', 'x:@a.vn', 'a:b:c@a.vn', 'http://u:p@a.vn', 'http://u:p:q@a.vn',
  'http://@a.vn', 'http://:@a.vn', 'http://a@b@c.vn', 'javascript:%61%6c@a.vn', 'javascript:alert();@a.vn',
  'x:%41@a.vn', 'x:a%2@a.vn', 'x:a%zz@a.vn', 'abc:def', 'abc:1', 'abc:1/x', '1abc:x', 'a+b.c-d:x', 'a+b:/x',
  'http://1.2.3.4', 'http://256.1.1.1', 'http://01.2.3.4', 'http://1.2.3', 'http://1.2.3.4.5', 'http://0.0.0.0',
  'http://[::1]', 'http://[::1]:80', 'http://[::1]:0', 'http://[::1]:99999', 'http://[::1]x', 'http://[]',
  'http://[fe80::1%eth0]', 'http://[1:2:3:4:5:6:7:8]', 'http://[1:2:3:4:5:6:7:8:9]', 'http://[::ffff:1.2.3.4]',
  'http://[gg::1]', 'http://::1', 'http://[::1', 'http://a.vn/<x>', 'http://a.vn/ x', 'http://a.vn/\tx',
  'http://a.vn/\u00a0x', 'http://a.vn/\u2028', 'http://a.vn/\ufeff', 'http://a.vn#frag', 'http://a.vn?q=1',
  'http://a.vn?q=<', 'http://a.vn#@evil', 'http://a.vn?x@evil', 'http://a_b.vn', 'http://a-.vn', 'http://-a.vn',
  'http://a..vn', 'http://a.vn.', 'http://.a.vn', 'http://a.123', 'http://123', 'http://a.1b', 'http://xn--abc',
  'http://xn--ab.vn', 'http://Điện.vn', 'http://điện', 'http://ａ.vn', 'http://a.ｖｎ', 'http://😀.vn',
  'http://a.😀', 'http://a.©', 'http://a.ab©', 'http://\ud800.vn', 'http://a.vn/\ud800', 'http://a.v',
  'http://a.vn/' + 'x'.repeat(2060), 'http://a.vn/' + 'x'.repeat(2072), 'http://a.vn/' + 'x'.repeat(2071),
  'http://' + 'a'.repeat(63) + '.vn', 'http://' + 'a'.repeat(64) + '.vn', 'http://' + 'a'.repeat(64),
  'http://minio:9000/bucket/a.png', 'http://minio_1:9000/x', 'http://a.vn:80/x?y#z', 'http://a.vn:/x',
  'https://a.vn//x', 'https:a.vn', 'https:/a.vn', 'HTTPS:a.vn', 'git+ssh://a.vn', 'a.b:c@d.e', 'a/b:c@d',
  'x:y/z@a.vn', 'x://y', 'x://', '1://a', 'a.vn/path:with@at', 'a.vn?http://x', '#', '?', '/', 'http://#',
  'http://?', 'http://a.vn\\x', 'http://a.vn\\@b.vn', 'http://a b.vn', 'http://a.vn:8080:', 'http://a.vn::80',
  'http://[::1]:', 'http://[::1]:a', 'http://[::1]/x', 'http://[::1]?x', 'http://u@[::1]:80/x', 'http://1.1.1.1:80',
  'https://cdn.vn/image.jpg', 'https://picsum.photos/200', 'http://127.0.0.1:9000/products/a.jpg',
];

// Ghép ngẫu nhiên (LCG hạt cố định ⇒ tất định).
let hat = 20261212;
const rnd = (n) => { hat = (hat * 1103515245 + 12345) % 2147483648; return Math.floor(hat / 65536) % n; };
const MANH = ['http', 'https', 'ftp', 'HTTP', 'javascript', 'x', 'a', 'b', 'vn', 'localhost', ':', '//', '/', '@',
  '.', '-', '_', '%41', '%', '?', '#', '[', ']', '::1', '1.2.3.4', '80', '0', '65536', ' ', '\u00a0', '<', 'đ',
  'ａ', '😀', '\ud800', 'xn--', '123', 'mailto:', '+', 'u:p', ''];
const ghep = [];
for (let i = 0; i < 3000; i++) {
  let s = '';
  const n = 1 + rnd(8);
  for (let j = 0; j < n; j++) s += MANH[rnd(MANH.length)];
  ghep.push(s);
}

const da = new Set();
const ra = [];
for (const s of [...tay, ...ghep]) {
  if (da.has(s)) continue;
  da.add(s);
  const u16 = Array.from({ length: s.length }, (_, i) => s.charCodeAt(i));
  for (const [ten, f] of Object.entries(TUY_CHON)) ra.push({ u16, tuyChon: ten, kq: cv.isURL(s, f()) });
}
process.stdout.write(JSON.stringify({ _dau: { script: 'scripts/probe/p-isurl.mjs', node: process.version, validator: vpkg.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }) + '\n');
for (const d of ra) process.stdout.write(JSON.stringify(d) + '\n');

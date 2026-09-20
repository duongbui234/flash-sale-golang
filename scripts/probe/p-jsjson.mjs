#!/usr/bin/env node
// scripts/probe/p-jsjson.mjs
//
// SP1 lát 1b.2, Task 2 (spec §11.B "Serialization"; KS1b mảng detail §3.2):
// JSON.stringify(JSON.parse(text)) của V8 THẬT cho ra gì với từng ca biên của
// jsonb? Prisma trả cột Json qua JSON.parse, express res.json phát lại bằng
// JSON.stringify — nên đây đúng là byte Nest phát cho `skuAttributes` và
// `skus[].attributes`. internal/platform/jsjson phải ra y hệt; test bảng của
// nó đọc file probe này ghi, không chép tay giá trị kỳ vọng.
//
// Probe chỉ dùng JSON của chính Node, không nạp gì từ backend NestJS. Thứ tự
// key số nguyên, Number.prototype.toString và QuoteJSONString là luật của
// ECMAScript (well-formed JSON.stringify từ Node 12), không đổi theo phiên bản.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-jsjson.mjs         # chỉ in
//   node scripts/probe/p-jsjson.mjs --ghi   # in + ghi testdata
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'platform', 'jsjson', 'testdata', 'node-json.json');

// Mỗi ca: `vao` là VĂN BẢN JSON (đúng thứ PG in ra cho jsonb, hoặc một chuỗi
// hỏng). String.raw để "\u…" tới JSON.parse ở dạng escape, không bị JS đổi
// trước.
const R = String.raw;
const CAC_CA = [
  // ── object: thứ tự key ──
  { ten: 'key-so-nguyen-len-truoc', vao: R`{"a":"x","10":"y","Size":"M"}` },
  { ten: 'key-so-nguyen-tang-dan', vao: R`{"10":1,"2":2,"0":3,"b":4,"1":5}` },
  { ten: 'key-01-khong-phai-chi-so', vao: R`{"b":1,"01":2,"1":3}` },
  { ten: 'key-am-khong-phai-chi-so', vao: R`{"b":1,"-1":2,"1":3}` },
  { ten: 'key-4294967294-la-chi-so', vao: R`{"b":1,"4294967294":2,"5":3}` },
  { ten: 'key-4294967295-khong-phai-chi-so', vao: R`{"b":1,"4294967295":2,"5":3}` },
  { ten: 'key-4294967296-khong-phai-chi-so', vao: R`{"b":1,"4294967296":2,"9007199254740991":3,"5":4}` },
  { ten: 'key-dang-so-khac', vao: R`{"z":0,"1.5":1,"1e3":2," 1":3,"1 ":4,"+1":5,"00":6,"":7,"٣":8}` },
  { ten: 'key-trung-gia-tri-sau-thang', vao: R`{"a":1,"b":2,"a":3}` },
  { ten: 'key-trung-chi-so', vao: R`{"a":1,"2":2,"a":3,"2":4,"1":5}` },
  { ten: 'key-trung-qua-escape', vao: R`{"\u0061":1,"b":2,"a":{"x":1.0}}` },
  { ten: 'key-proto', vao: R`{"__proto__":1,"constructor":2,"toString":3}` },
  { ten: 'key-can-escape', vao: R`{"a\"b":1,"c\\d":2,"e\nf":3,"<k>&":4}` },
  { ten: 'thu-tu-pg-jsonb-that', vao: R`{"Size": "S", "Màu sắc": "Đỏ", "Chất liệu": "Silk"}` },
  { ten: 'seed-sp1b-305', vao: R`{"Size": "M", "10000": "x", "he_so": 1.0}` },
  { ten: 'long-nhau', vao: R`{"b":{"2":[{"10":1.0,"a":[]}],"1":{}},"3":[[1.50,{"9":null,"x":true}],false]}` },

  // ── số: Number.prototype.toString ──
  { ten: 'so-1.0', vao: '1.0' },
  { ten: 'so-1e21', vao: '1e21' },
  { ten: 'so-1e21-dang-pg', vao: '1000000000000000000000' },
  { ten: 'so-1e20', vao: '1e20' },
  { ten: 'so-ngay-duoi-1e21', vao: '999999999999999900000' },
  { ten: 'so-lam-tron-len-1e21', vao: '999999999999999999999' },
  { ten: 'so-1e-7', vao: '1e-7' },
  { ten: 'so-1e-7-dang-pg', vao: '0.0000001' },
  { ten: 'so-1e-6', vao: '0.000001' },
  { ten: 'so-1.5e-7', vao: '1.5e-7' },
  { ten: 'so-0.000001234', vao: '0.000001234' },
  { ten: 'so-17-chu-so', vao: '123456789012345680000' },
  { ten: 'so-20-chu-so-mat-chinh-xac', vao: '12345678901234567890' },
  { ten: 'so-2-mu-53-cong-1', vao: '9007199254740993' },
  { ten: 'so-am-0', vao: '-0' },
  { ten: 'so-am-0.0', vao: '-0.0' },
  { ten: 'so-am-nho-ve-0', vao: '-1e-400' },
  { ten: 'so-tran-duong', vao: '1e400' },
  { ten: 'so-tran-am', vao: '-1e400' },
  { ten: 'so-0.1', vao: '0.1' },
  { ten: 'so-0.30000000000000004', vao: '0.30000000000000004' },
  { ten: 'so-2.50', vao: '2.50' },
  { ten: 'so-199000.0000', vao: '199000.0000' },
  { ten: 'so-E-hoa-dau-cong', vao: '1E+2' },
  { ten: 'so-1e23', vao: '1e23' },
  { ten: 'so-1.2e21', vao: '1.2e21' },
  { ten: 'so-nho-nhat', vao: '5e-324' },
  { ten: 'so-lon-nhat', vao: '1.7976931348623157e308' },
  { ten: 'so-am-thap-phan', vao: '-123.456' },
  { ten: 'so-am-mu', vao: '-2.5e-10' },
  { ten: 'so-4.35', vao: '4.35' },
  { ten: 'so-0', vao: '0' },
  { ten: 'so-0e5', vao: '0e5' },
  { ten: 'so-100', vao: '100' },
  { ten: 'so-trong-mang', vao: '[1.0,1e21,1e-7,123456789012345680000,-0,2.50]' },

  // ── chuỗi: QuoteJSONString ──
  { ten: 'chuoi-html', vao: R`"<b>&</b> 'x'"` },
  { ten: 'chuoi-tieng-viet', vao: R`"Màu sắc: Đỏ — tiếng Việt"` },
  { ten: 'chuoi-u2028-u2029-escape', vao: R`"a\u2028b\u2029c"` },
  { ten: 'chuoi-u2028-u2029-tho', vao: '"a\u2028b\u2029c"' },
  { ten: 'chuoi-escape-thua', vao: R`"\u0041\/\u00e9\u007f"` },
  { ten: 'chuoi-dieu-khien', vao: R`"\u0000\u0001\u001f\b\f\n\r\t\"\\"` },
  { ten: 'chuoi-so-1.0-giu-nguyen', vao: R`"1.0"` },
  { ten: 'chuoi-cap-surrogate', vao: R`"\ud83d\ude00"` },
  { ten: 'chuoi-cap-surrogate-HOA', vao: R`"\uD83D\uDE00"` },
  { ten: 'chuoi-emoji-tho', vao: '"😀"' },
  { ten: 'chuoi-surrogate-cao-le', vao: R`"a\ud800b"` },
  { ten: 'chuoi-surrogate-thap-le', vao: R`"\udc00x"` },
  { ten: 'chuoi-surrogate-nguoc', vao: R`"\ude00\ud83d"` },
  { ten: 'chuoi-surrogate-cao-cuoi', vao: R`"\uDBFF"` },
  { ten: 'chuoi-surrogate-cao-roi-cap', vao: R`"\ud83d\ud83d\ude00"` },
  { ten: 'chuoi-rong', vao: '""' },

  // ── mảng, literal, khoảng trắng ──
  { ten: 'mang-rong', vao: '[]' },
  { ten: 'object-rong', vao: '{}' },
  { ten: 'mang-lan-kieu', vao: R`[null,true,false,"x",1,{"a":[]},[[]]]` },
  { ten: 'khoang-trang', vao: ' \t\r\n{ "x" : [ 1 , 2 ] , "y" : { } , "z" : null } \n' },
  { ten: 'null', vao: 'null' },
  { ten: 'true', vao: 'true' },

  // ── JSON.parse ném SyntaxError ⇒ Normalize trả lỗi ──
  { ten: 'loi-rong', vao: '' },
  { ten: 'loi-chi-khoang-trang', vao: '  ' },
  { ten: 'loi-thua-sau-gia-tri', vao: '1 2' },
  { ten: 'loi-phay-cuoi-mang', vao: '[1,]' },
  { ten: 'loi-phay-cuoi-object', vao: '{"a":1,}' },
  { ten: 'loi-thieu-phay', vao: '[1 2]' },
  { ten: 'loi-thieu-hai-cham', vao: '{"a" 1}' },
  { ten: 'loi-key-khong-ngoac', vao: '{a:1}' },
  { ten: 'loi-nhay-don', vao: "{'a':1}" },
  { ten: 'loi-so-0-dung-dau', vao: '01' },
  { ten: 'loi-so-thieu-phan-le', vao: '1.' },
  { ten: 'loi-so-thieu-phan-nguyen', vao: '.5' },
  { ten: 'loi-so-thieu-mu', vao: '1e' },
  { ten: 'loi-so-dau-cong', vao: '+1' },
  { ten: 'loi-so-hex', vao: '0x10' },
  { ten: 'loi-NaN', vao: 'NaN' },
  { ten: 'loi-Infinity', vao: 'Infinity' },
  { ten: 'loi-literal-cut', vao: 'nul' },
  { ten: 'loi-literal-HOA', vao: 'True' },
  { ten: 'loi-chuoi-chua-dong', vao: '"abc' },
  { ten: 'loi-chuoi-xuong-dong-tho', vao: '"a\nb"' },
  { ten: 'loi-chuoi-tab-tho', vao: '"a\tb"' },
  { ten: 'loi-escape-la', vao: R`"\x41"` },
  { ten: 'loi-escape-u-cut', vao: R`"\u12"` },
  { ten: 'loi-escape-u-khong-hex', vao: R`"\u12g4"` },
  { ten: 'loi-mang-chua-dong', vao: '[1' },
  { ten: 'loi-object-chua-dong', vao: '{"a":1' },
  { ten: 'loi-dong-thua', vao: '[]]' },
  { ten: 'loi-bom', vao: '\ufeff1' },
  { ten: 'loi-nbsp', vao: '\u00a01' },
  { ten: 'loi-comment', vao: '1 // x' },
];

// Số ngẫu nhiên TẤT ĐỊNH (LCG 32-bit), rải trên nhiều bậc độ lớn: khoá
// Number.prototype.toString ở cả ba dạng (nguyên, thập phân, mũ). Văn bản vào
// là dạng mũ đủ 17 chữ số có nghĩa, không phải String(x), để Go phải tự tìm
// biểu diễn ngắn nhất như V8.
let hat = 20260920;
const lcg = () => (hat = (Math.imul(hat, 1664525) + 1013904223) >>> 0);
for (let i = 0; i < 40; i++) {
  const phanDinhTri = (lcg() / 2 ** 32) * 9 + 1; // [1, 10)
  const mu = (lcg() % 61) - 30; // [-30, 30]
  const dau = lcg() % 4 === 0 ? -1 : 1;
  const x = dau * phanDinhTri * 10 ** mu;
  CAC_CA.push({ ten: `so-ngau-nhien-${String(i).padStart(2, '0')}`, vao: x.toExponential(16) });
}

const ketQua = [];
for (const ca of CAC_CA) {
  let ra = null;
  let loi = false;
  try {
    ra = JSON.stringify(JSON.parse(ca.vao));
  } catch (e) {
    if (!(e instanceof SyntaxError)) throw e;
    loi = true;
  }
  console.log(`${ca.ten.padEnd(36)} ${loi ? 'SyntaxError' : ra}`);
  ketQua.push({ ten: ca.ten, vao: ca.vao, ra, loi });
}

console.log(`\nNode ${process.version} (V8 ${process.versions.v8}), ${ketQua.length} ca`);

if (GHI) {
  // Không ghi phiên bản Node vào file: kết quả là luật ECMAScript, file phải
  // giống nhau trên mọi máy (plan kiểm bằng sha256sum).
  const doc = {
    nguon: 'scripts/probe/p-jsjson.mjs — JSON.stringify(JSON.parse(vao)) của Node THẬT; KHÔNG sửa tay',
    ca: ketQua,
  };
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, JSON.stringify(doc, null, 2) + '\n');
  console.log(`\nđã ghi ${path.relative(REPO_GO, RA)}`);
}

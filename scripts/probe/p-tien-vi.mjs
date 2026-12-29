#!/usr/bin/env node
// scripts/probe/p-tien-vi.mjs: kỳ vọng của helper formatVnd trong template thông báo Nest
// (notification-template.service.ts), cho internal/notification (SP6 lát 2). Cần đúng bản
// Node của Nest, vì chữ số theo dữ liệu ICU đi kèm Node.
//
//   node scripts/probe/p-tien-vi.mjs > internal/notification/testdata/tien-vi.jsonl
const formatVnd = (val) => { const n = Number(val); return Number.isFinite(n) ? `${n.toLocaleString('vi-VN')} ₫` : String(val); };
const ds = ['', '0', '-0', '0.0000', '1', '12', '999', '1000', '1234', '9999', '10000', '99999.0000', '100000', '1234567', '1234567.0000', '999999999999999.9999',
  '0.1', '0.12', '0.123', '0.1234', '0.0004', '0.0005', '0.0014', '0.0015', '0.0025', '1.0005', '1.0015', '1.0025', '2.5', '2.5555', '2.5545', '1234.5000', '1234.5678', '999.9995', '999.9994',
  '999999.9999', '90000.5', '90000.5000', '1.005', '1.4995', '8.3335', '8.3345', '-1', '-1234.5678', '-0.0004', '-0.0005', '-999.9995',
  '123456789012345.6789', '9007199254740993', '99999999999999999999', '1e20', '1e21', '1e22', '1.5e300', '1e-7', '5e-324', '1e400', '-1e400', 'NaN', 'Infinity', 'abc', '12abc', '1,000', ' 5 ', '0x10', 'null', '1_000', '+7', '.5', '5.', '1.7976931348623157e308'];
for (let i = 0; i < 200; i++) ds.push(((i * 7919 * 104729 + i) % 1e9 / 1e4 * (i % 3 + 1)).toFixed(4));
for (const x of ds) console.log(JSON.stringify({ vao: x, ra: formatVnd(x) }));

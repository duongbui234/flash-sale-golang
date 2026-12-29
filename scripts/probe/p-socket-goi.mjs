#!/usr/bin/env node
// scripts/probe/p-socket-goi.mjs — kỳ vọng ĐỌC gói của socket.io-parser 4.2.7 mà Nest dùng, cho
// internal/platform/realtime (SP6 lát 3).
//
//   node scripts/probe/p-socket-goi.mjs > internal/platform/realtime/testdata/goi.jsonl
//
// Mỗi dòng {"vao", "loi": true} hay {"vao","loai","nsp","data"} (data = JSON.stringify, vắng
// khi gói không có dữ liệu). "vao" là phần sau "4" của Engine.IO.
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(NEST_BACKEND + '/package.json');
const { Decoder } = createRequire(req.resolve('socket.io'))('socket.io-parser');

const duLieu = ['', '{}', '{"token":"a.b.c"}', '{"token":null}', '[]', '["subscribe_campaign",{"campaignId":"x"}]', '["e"]', '["e",1,null]', '[1,2]', '[null]', '[{}]', '[["e"]]',
  '["connect"]', '["connect_error"]', '["disconnect"]', '["disconnecting"]', '["newListener"]', '["removeListener"]', '["\\u0063onnect"]', '"chuoi"', 'null', 'true', '7', '{', '["e"', '["e"]x', ' ["e"]', '["e",1e999]',
  '["e",{"a":1,"a":2}]', "['e']", '[,]', '["\u2028"]', '["e\n"]'];
const dau = ['0', '1', '2', '3', '4', '7', '9', 'a', ' ', '-'];
const nsp = ['', '/flash-sale,', '/flash-sale', '/', '/,', '/a?b=1,', 'flash-sale,'];
const id = ['', '5', '12', '0', ' ', '-1'];
const ds = new Set(['', '0', '40', '2/flash-sale,', '2/flash-sale,3', '1/flash-sale,', '1/flash-sale,x', '1/flash-sale', '0/flash-sale,\t{}', '2/flash-sale,1 2["e"]']);
for (const d of dau) for (const n of nsp) for (const i of id) for (const j of duLieu) {
  // Tích đầy đủ quá dài: giữ mọi cặp với namespace chính, còn lại lấy thưa.
  if ((n === '/flash-sale,' && (i === '' || i === '5')) || (ds.size + d.length * 7 + j.length) % 9 === 0) ds.add(d + n + i + j);
}
for (const vao of ds) {
  const dec = new Decoder();
  let kq;
  dec.on('decoded', (p) => { kq = { vao, loai: p.type, nsp: p.nsp, ...(p.data === undefined ? {} : { data: JSON.stringify(p.data) }) }; });
  try { dec.add(vao); } catch { kq = { vao, loi: true }; }
  console.log(JSON.stringify(kq));
}

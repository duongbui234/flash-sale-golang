#!/usr/bin/env node
// scripts/probe/sinh-muc-sp4a.mjs — sinh test/golden/offline/worker-<tên>.muc.jsonl
// cho replay worker SP4a (spec SP4 §6.1–§6.2; plan SP4a Task 5): mỗi dòng
// {"id","buoc":[golden.BuocWorker…]} là một biến thể (replaydiff.DocMucWorker).
//
//   node scripts/probe/sinh-muc-sp4a.mjs <worker> [file]
//
// file mặc định test/golden/offline/worker-<worker>.muc.jsonl. Mỗi task SP4a
// 7–12 thêm một mục vào SINH. Payload cần đúng byte (số vượt 2^53, khoảng
// trắng) viết bằng tho('…'): văn bản được chép nguyên vào dòng.
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
export const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC, đồng hồ ảo mặc định như SP3

// tho: payload viết sẵn thành văn bản JSON, chép nguyên vào dòng.
class Tho {
  constructor(s) {
    JSON.parse(s); // phải là JSON hợp lệ
    this.s = s;
  }
}
export const tho = (s) => new Tho(s);

// message: bước đưa một message vào queue của worker.
export function message(worker, queue, routingKey, payload, { messageId, headers, ms = MS, ...them } = {}) {
  const b = { loai: 'message', worker, queue, routingKey, payload, msDongHo: ms, ...them };
  if (messageId !== undefined) b.messageId = messageId;
  if (headers !== undefined) b.headers = headers;
  return b;
}

// nhip: bước chạy một nhịp cron/publisher.
export const nhip = (worker, { ms = MS, ...them } = {}) => ({ loai: 'nhip', worker, msDongHo: ms, ...them });

// voBocConsumer: biến thể khử trùng chung của mọi consumer (spec SP4 §6.2) —
// cùng x-event-id gửi hai lần (lần hai ack bỏ qua), chỉ có messageId, không
// có cả hai (xử lý không khử trùng).
export function voBocConsumer(tien, worker, queue, routingKey, payload) {
  const m = (o) => message(worker, queue, routingKey, payload, o);
  return [
    { id: `${tien}-x-event-id-hai-lan`, buoc: [m({ messageId: 'e-1', headers: { 'x-event-id': 'e-1' } }), m({ messageId: 'e-1', headers: { 'x-event-id': 'e-1' } })] },
    { id: `${tien}-chi-message-id`, buoc: [m({ messageId: 'm-1' })] },
    { id: `${tien}-khong-id`, buoc: [m({}), m({})] },
  ];
}

// SINH: worker ⇒ () => [{id, buoc}]. id có dạng worker-<worker>-<ca>.
const SINH = {};

// dongCua tuần tự hoá một biến thể; payload Tho chép nguyên văn bản.
export function dongCua(bt) {
  const tho = [];
  const s = JSON.stringify(bt, (k, v) => {
    if (v instanceof Tho) {
      tho.push(v.s);
      return `\u0000tho${tho.length - 1}\u0000`;
    }
    return v;
  });
  return s.replace(/"\\u0000tho(\d+)\\u0000"/g, (_, i) => tho[Number(i)]);
}

function kiem(worker, ds) {
  const ids = new Set();
  for (const bt of ds) {
    if (!new RegExp(`^worker-${worker}-[a-z0-9-]+$`).test(bt.id)) throw new Error(`id lạ: ${bt.id}`);
    if (ids.has(bt.id)) throw new Error(`trùng id ${bt.id}`);
    ids.add(bt.id);
    if (!bt.buoc?.length) throw new Error(`${bt.id}: không có bước`);
    for (const b of bt.buoc) {
      if (b.worker !== worker) throw new Error(`${bt.id}: bước của worker ${b.worker}`);
      if (!['message', 'nhip'].includes(b.loai)) throw new Error(`${bt.id}: loai ${b.loai}`);
      if (b.loai === 'message' && !b.queue) throw new Error(`${bt.id}: message thiếu queue`);
      if (typeof b.msDongHo !== 'number') throw new Error(`${bt.id}: thiếu msDongHo`);
    }
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const worker = process.argv[2];
  if (!worker || !SINH[worker]) {
    console.error(`sinh-muc-sp4a: worker "${worker ?? ''}" chưa có bộ sinh; có: ${Object.keys(SINH).join(', ') || '(chưa có)'}`);
    process.exit(2);
  }
  const ds = SINH[worker]();
  kiem(worker, ds);
  const file = process.argv[3] ?? path.join(REPO_GO, 'test', 'golden', 'offline', `worker-${worker}.muc.jsonl`);
  fs.writeFileSync(file, ds.map(dongCua).join('\n') + '\n');
  console.error(`${ds.length} biến thể ⇒ ${file}`);
}

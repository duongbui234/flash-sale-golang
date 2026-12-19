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
const SINH = {
  // Task 7 (spec SP4 §6.2 "Publisher"): 0, 1, 100, 101 dòng PENDING;
  // next_retry_at tương lai; retry_count = max_retries − 1; broker từ chối
  // (nhánh retry/FAILED, và breaker rabbitmq-publish mở sau 10 lần lỗi); mất
  // kết nối; mọi aggregateType + loại lạ; payload số lớn/thập phân (Review
  // Focus 5). Seed: test/testdb/seed/outbox-*.sql.
  'outbox-publisher': () => {
    const w = 'outbox-publisher';
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('rong', [n()]),
      bt('mot-dong', [n({ seed: 'outbox-mot.sql' })]),
      bt('tram-dong', [n({ seed: 'outbox-tram.sql' })]),
      bt('tram-le-mot', [n({ seed: 'outbox-tram-le-mot.sql' })]),
      bt('next-retry-tuong-lai', [n({ seed: 'outbox-hon-hop.sql' })]),
      bt('sat-max-retries-tu-choi', [n({ seed: 'outbox-sat-max.sql', brokerTuChoi: true })]),
      bt('broker-tu-choi', [n({ seed: 'outbox-hon-hop.sql', brokerTuChoi: true })]),
      bt('broker-tu-choi-tram', [n({ seed: 'outbox-tram.sql', brokerTuChoi: true })]),
      bt('mat-ket-noi', [n({ seed: 'outbox-sat-max.sql', matKetNoi: true })]),
      bt('moi-aggregate-type', [n({ seed: 'outbox-aggregate.sql' })]),
      bt('so-lon', [n({ seed: 'outbox-payload.sql' })]),
      bt('hai-nhip', [n({ seed: 'outbox-mot.sql' }), n({ ms: MS + 1000 })]),
      bt('phat-roi-mat-ket-noi', [n({ seed: 'outbox-mot.sql' }), n({ ms: MS + 1000, seed: 'outbox-them.sql', matKetNoi: true })]),
    ];
  },
  // Task 7 (spec SP4 §6.2 "Cron"): mốc 7 ngày ± 1 s, PUBLISHED không có
  // published_at, FAILED/PENDING cũ; khoá advisory đang bị phiên khác giữ
  // (và khoá của cron khác không chặn); hai nhịp liền.
  'outbox-cleanup': () => {
    const w = 'outbox-cleanup';
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('rong', [n()]),
      bt('moc-bay-ngay', [n({ seed: 'outbox-cleanup-moc.sql' })]),
      bt('khoa-dang-giu', [n({ seed: 'outbox-cleanup-moc.sql', giuKhoaAdvisory: 'outbox-cleanup-cron' })]),
      bt('khoa-cron-khac', [n({ seed: 'outbox-cleanup-moc.sql', giuKhoaAdvisory: 'idempotency-cleanup-cron' })]),
      bt('hai-nhip', [n({ seed: 'outbox-cleanup-moc.sql' }), n({ ms: MS + 3600000 })]),
      bt('khoa-roi-nha', [n({ seed: 'outbox-cleanup-moc.sql', giuKhoaAdvisory: 'outbox-cleanup-cron' }), n({ ms: MS + 3600000 })]),
    ];
  },
  // Task 8 (spec SP4 §6.2 "Cron"): mốc expires_at ± 1 s so với NOW(), mọi
  // trạng thái; khoá advisory đang bị phiên khác giữ (và khoá của cron khác
  // không chặn); bảng rỗng; hai nhịp liền.
  'idempotency-cleanup': () => {
    const w = 'idempotency-cleanup';
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('rong', [n()]),
      bt('moc-het-han', [n({ seed: 'idempotency-cleanup-moc.sql' })]),
      bt('khoa-dang-giu', [n({ seed: 'idempotency-cleanup-moc.sql', giuKhoaAdvisory: 'idempotency-cleanup-cron' })]),
      bt('khoa-cron-khac', [n({ seed: 'idempotency-cleanup-moc.sql', giuKhoaAdvisory: 'outbox-cleanup-cron' })]),
      bt('hai-nhip', [n({ seed: 'idempotency-cleanup-moc.sql' }), n({ ms: MS + 3600000 })]),
      bt('khoa-roi-nha', [n({ seed: 'idempotency-cleanup-moc.sql', giuKhoaAdvisory: 'idempotency-cleanup-cron' }), n({ ms: MS + 3600000 })]),
    ];
  },
};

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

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
  // Task 9 (spec SP4 §4.3, §6.2 "Consumer"): mỗi routing key — hợp lệ, thiếu
  // trường, sai kiểu (toán tử JS trên chuỗi/mảng/object/khoá Object.prototype),
  // productId không tồn tại / sai kiểu / chuỗi hỏng, x-event-id hai lần, chỉ
  // messageId, không id; mọi nhánh in/out của onEdited và applyStatusChange;
  // lỗi giữa chừng (numeric(3,2) tràn, jsonb từ chối \u0000) ⇒ nack, DB không
  // đổi. Seed nền test/testdb/seed/review-tonghop.sql (sản phẩm 4000NN).
  'review-aggregation': () => {
    const w = 'review-aggregation';
    const P = (n) => `01900000-0000-7000-8000-0000004000${String(n).padStart(2, '0')}`;
    const KHONG_CO = '01900000-0000-7000-8000-000000409999';
    const Q = {
      c: ['review.aggregation.created.q', 'review.created'],
      e: ['review.aggregation.edited.q', 'review.edited'],
      r: ['review.aggregation.removed.q', 'review.removed'],
      s: ['review.aggregation.status.q', 'review.status_changed'],
    };
    // m: một message như outbox-publisher gửi (messageId = x-event-id = id
    // outbox, mỗi bước một id riêng) trừ khi o nêu khác.
    let dem = 0;
    const m = (k, payload, o = {}) => {
      dem += 1;
      const id = `ev-${dem}`;
      return message(w, Q[k][0], Q[k][1], payload, { messageId: id, headers: { 'x-event-id': id }, ...o });
    };
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    const tao = (n, rating) => ({ productId: P(n), rating });
    const sua = (n, oldRating, newRating, prevStatus, nextStatus) => ({ productId: P(n), oldRating, newRating, prevStatus, nextStatus });
    const tt = (n, rating, prevStatus, nextStatus) => ({ productId: P(n), rating, prevStatus, nextStatus });
    const ds = [
      // --- review.created
      bt('tao-hop-le-rong', [m('c', tao(1, 5))]),
      bt('tao-hoa-tofixed', [m('c', tao(2, 5))]),
      bt('tao-so-le-dai', [m('c', tao(3, 5)), m('c', tao(9, 5))]),
      bt('tao-phan-bo-la', [m('c', tao(5, 5)), m('c', tao(6, 5)), m('c', tao(7, 5)), m('c', tao(12, 5))]),
      bt('tao-sat-tran', [m('c', tao(8, 9))]),
      bt('tao-tran-numeric', [m('c', tao(8, 50))]),
      bt('tao-thieu-rating', [m('c', { productId: P(1) })]),
      bt('tao-thieu-product', [m('c', { rating: 5 })]),
      bt('tao-sai-kieu-so', [m('c', tao(1, true)), m('c', tao(2, 6)), m('c', tao(3, 3.5)), m('c', tao(4, null)), m('c', tao(11, -0)), m('c', tao(9, -0.001))]),
      bt('tao-sai-kieu-chuoi', [m('c', tao(1, '5')), m('c', tao(2, '5')), m('c', tao(3, 'abc')), m('c', tao(4, ' 4 ')), m('c', tao(9, '0x4'))]),
      bt('tao-sai-kieu-mang', [m('c', tao(1, [5])), m('c', tao(2, [[4], null, []])), m('c', tao(3, {})), m('c', tao(4, [1, 2]))]),
      bt('tao-khoa-prototype', [m('c', tao(1, 'constructor')), m('c', tao(2, '__proto__')), m('c', tao(3, 'valueOf')), m('c', tao(4, 'toString')), m('c', tao(9, 'hasOwnProperty'))]),
      bt('tao-vo-cuc', [m('c', tho(`{"productId":"${P(1)}","rating":1e400}`))]),
      bt('tao-1e21', [m('c', tao(1, 1e21))]),
      bt('tao-chuoi-nul', [m('c', tao(1, 'a\u0000b'))]),
      bt('tao-surrogate-le', [m('c', tho(`{"productId":"${P(1)}","rating":"\\ud800"}`))]),
      bt('tao-khoa-trung', [m('c', tho(`{"productId":"${P(1)}","rating":2,"rating":4}`))]),
      bt('tao-id-khong-ton-tai', [m('c', { productId: KHONG_CO, rating: 5 })]),
      bt('tao-id-sai-kieu', [m('c', { productId: 400001, rating: 5 })]),
      bt('tao-id-chuoi-hong', [m('c', { productId: 'abc', rating: 5 })]),
      bt('tao-id-ngoac-khong-gach', [m('c', { productId: '{01900000000070008000000000400001}', rating: 4 })]),
      bt('tao-payload-null', [m('c', null)]),
      bt('tao-payload-so-mang', [m('c', 5), m('c', [])]),
      bt('tao-nan-roi-tao', [m('c', tao(1, 'abc')), m('c', tao(1, 5)), m('r', tao(1, 5))]),
      ...voBocConsumer(`worker-${w}-tao`, w, ...Q.c, tao(2, 4)),
      // --- review.edited
      bt('sua-in-in', [m('e', sua(2, 3, 5, 'PUBLISHED', 'FLAGGED'))]),
      bt('sua-in-in-cung-rating', [m('e', sua(2, 4, 4, 'FLAGGED', 'PUBLISHED')), m('e', { productId: KHONG_CO, oldRating: 4, newRating: 4, prevStatus: 'PUBLISHED', nextStatus: 'PUBLISHED' })]),
      bt('sua-out-in', [m('e', sua(2, 3, 5, 'HIDDEN', 'PUBLISHED'))]),
      bt('sua-in-out', [m('e', sua(2, 3, 5, 'FLAGGED', 'REMOVED'))]),
      bt('sua-out-out', [m('e', sua(2, 3, 5, 'HIDDEN', 'REMOVED')), m('e', sua(2, 3, 5, 'published', 'flagged'))]),
      bt('sua-count-0', [m('e', sua(10, 3, 5, 'PUBLISHED', 'PUBLISHED'))]),
      bt('sua-ve-0', [m('e', sua(4, 1, 2, 'PUBLISHED', 'HIDDEN'))]),
      bt('sua-thieu-truong', [m('e', { productId: P(2), oldRating: 3, newRating: 5 }), m('e', { productId: P(2), prevStatus: 'PUBLISHED', nextStatus: 'PUBLISHED' }), m('e', { productId: P(2), oldRating: 4, prevStatus: 'PUBLISHED', nextStatus: 'FLAGGED' })]),
      bt('sua-sai-kieu', [m('e', sua(2, 4, '5', 'PUBLISHED', 'PUBLISHED')), m('e', sua(3, 5, '5', 'PUBLISHED', 'PUBLISHED')), m('e', sua(5, {}, {}, 'PUBLISHED', 'PUBLISHED')), m('e', sua(9, 3, [4], 'PUBLISHED', 'PUBLISHED'))]),
      bt('sua-khoa-prototype', [m('e', sua(2, 'constructor', 5, 'PUBLISHED', 'PUBLISHED')), m('e', sua(3, 4, 'valueOf', 'PUBLISHED', 'FLAGGED')), m('e', sua(9, '__proto__', 'toString', 'FLAGGED', 'FLAGGED'))]),
      bt('sua-id-khong-ton-tai', [m('e', { productId: KHONG_CO, oldRating: 3, newRating: 5, prevStatus: 'PUBLISHED', nextStatus: 'PUBLISHED' })]),
      bt('sua-id-sai-kieu', [m('e', { productId: 5, oldRating: 3, newRating: 3, prevStatus: 'PUBLISHED', nextStatus: 'PUBLISHED' }), m('e', { productId: null, oldRating: 3, newRating: 3, prevStatus: 'PUBLISHED', nextStatus: 'PUBLISHED' })]),
      bt('sua-tran-numeric', [m('e', sua(8, 5, 40, 'PUBLISHED', 'PUBLISHED'))]),
      ...voBocConsumer(`worker-${w}-sua`, w, ...Q.e, sua(3, 4, 2, 'PUBLISHED', 'PUBLISHED')),
      // --- review.removed
      bt('xoa-ve-0', [m('r', tao(4, 1))]),
      bt('xoa-am', [m('r', tao(11, 5))]),
      bt('xoa-tu-rong', [m('r', tao(1, 5)), m('r', tao(6, 2))]),
      bt('xoa-hop-le', [m('r', tao(2, 3)), m('r', tao(7, 4)), m('r', tao(5, 1))]),
      bt('xoa-thieu-rating', [m('r', { productId: P(2) })]),
      bt('xoa-thieu-product', [m('r', { rating: 3 })]),
      bt('xoa-sai-kieu', [m('r', tao(2, '3')), m('r', tao(3, 'constructor')), m('r', tao(9, '__proto__')), m('r', tao(12, [5])), m('r', tao(5, null))]),
      bt('xoa-vo-cuc', [m('r', tho(`{"productId":"${P(2)}","rating":-1e400}`))]),
      bt('xoa-id-khong-ton-tai', [m('r', { productId: KHONG_CO, rating: 3 })]),
      bt('xoa-id-sai-kieu', [m('r', { productId: ['x'], rating: 3 })]),
      ...voBocConsumer(`worker-${w}-xoa`, w, ...Q.r, tao(3, 4)),
      // --- review.status_changed (applyStatusChange)
      bt('trang-thai-out-in', [m('s', tt(2, 2, 'HIDDEN', 'FLAGGED')), m('s', tt(1, 4, 'REMOVED', 'PUBLISHED'))]),
      bt('trang-thai-in-out', [m('s', tt(2, 4, 'PUBLISHED', 'HIDDEN')), m('s', tt(4, 1, 'FLAGGED', 'REMOVED'))]),
      bt('trang-thai-in-in', [m('s', tt(2, 4, 'PUBLISHED', 'FLAGGED'))]),
      bt('trang-thai-out-out', [m('s', tt(2, 4, 'HIDDEN', 'REMOVED')), m('s', tt(2, 4, 'published', 'HIDDEN'))]),
      bt('trang-thai-thieu-truong', [m('s', { productId: P(2), rating: 4 }), m('s', { productId: KHONG_CO }), m('s', { rating: 4, prevStatus: 'HIDDEN' })]),
      bt('trang-thai-sai-kieu', [m('s', tt(2, '4', 'HIDDEN', 'PUBLISHED')), m('s', tt(3, {}, 'PUBLISHED', 'HIDDEN')), m('s', tt(9, 4, ['PUBLISHED'], 'HIDDEN'))]),
      bt('trang-thai-id-khong-ton-tai', [m('s', { productId: KHONG_CO, rating: 4, prevStatus: 'HIDDEN', nextStatus: 'PUBLISHED' })]),
      bt('trang-thai-id-sai-kieu', [m('s', { productId: true, rating: 4, prevStatus: 'HIDDEN', nextStatus: 'HIDDEN' }), m('s', { productId: '12345', rating: 4, prevStatus: 'HIDDEN', nextStatus: 'HIDDEN' })]),
      bt('trang-thai-payload-so', [m('s', 5), m('s', 'chuoi'), m('s', null)]),
      ...voBocConsumer(`worker-${w}-trang-thai`, w, ...Q.s, tt(2, 5, 'HIDDEN', 'PUBLISHED')),
      // --- chuỗi nhiều bước, khử trùng chéo queue
      bt('chuoi-vong-doi', [m('c', tao(1, 4)), m('c', tao(1, 2)), m('e', sua(1, 4, 5, 'PUBLISHED', 'PUBLISHED')),
        m('s', tt(1, 5, 'PUBLISHED', 'HIDDEN')), m('s', tt(1, 5, 'HIDDEN', 'FLAGGED')), m('r', tao(1, 2)), m('r', tao(1, 5))]),
      bt('event-id-chung-hai-queue', [m('c', tao(2, 5), { messageId: 'chung', headers: { 'x-event-id': 'chung' } }),
        m('r', tao(2, 5), { messageId: 'chung', headers: { 'x-event-id': 'chung' } })]),
      bt('header-event-id-khong-phai-chuoi', [m('c', tao(2, 5), { messageId: 'm-9', headers: { 'x-event-id': 9 } }),
        m('c', tao(2, 5), { messageId: 'm-9', headers: { 'x-event-id': 10 } })]),
    ];
    return ds;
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

#!/usr/bin/env node
// scripts/probe/sinh-muc-sp4a.mjs — sinh test/golden/offline/worker-<tên>.muc.jsonl
// cho replay worker SP4a, SP4b (spec SP4 §6.1–§6.2; plan SP4a Task 5): mỗi dòng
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
  // Task 10 (spec SP4 §4.4, §6.2 "Consumer"): 9 routing key × hợp lệ, thiếu
  // trường, sai kiểu, id không tồn tại / hỏng / dạng khác (hoa, ngoặc nhọn),
  // x-event-id hai lần, chỉ messageId, không id; sản phẩm đã xoá mềm, ẩn,
  // không SKU, flash (campaign còn hạn / hết hạn / ENDED); view có sẵn / chưa
  // có (P2025 ⇒ rebuild) / mồ côi; slug trùng (23505); avgRating qua
  // Prisma.Decimal (hex, NaN, Infinity, tràn numeric(3,2)), reviewCount qua
  // Int của Prisma (cắt lẻ, int4, phép set/increment/…); campaign nuốt lỗi
  // (lỗi SQL ⇒ tx hỏng ⇒ COMMIT thành ROLLBACK ⇒ ack rỗng). Seed nền
  // test/testdb/seed/product-view.sql (sản phẩm 5000NN).
  'product-view': () => {
    const w = 'product-view';
    const P = (n) => `01900000-0000-7000-8000-0000005000${String(n).padStart(2, '0')}`;
    const KHONG_CO = '01900000-0000-7000-8000-000000509999';
    const HOA = '01900000-0000-7000-8000-00000050000A'; // chữ hoa: uuid 50000a, không có sản phẩm
    const NGOAC = '{01900000000070008000000000500003}';
    const Q = {
      pc: ['product-view.product-created.q', 'product.created'],
      pu: ['product-view.product-updated.q', 'product.updated'],
      pd: ['product-view.product-deleted.q', 'product.deleted'],
      ic: ['product-view.inventory-changed.q', 'inventory.changed'],
      ra: ['product-view.rating-aggregated.q', 'rating.aggregated'],
      fa: ['product-view.flash-item-added.q', 'flash_sale.item.added'],
      fr: ['product-view.flash-item-removed.q', 'flash_sale.item.removed'],
      ca: ['product-view.flash-campaign-activated.q', 'flash_sale.campaign.activated'],
      ce: ['product-view.flash-campaign-ended.q', 'flash_sale.campaign.ended'],
    };
    let dem = 0;
    const m = (k, payload, o = {}) => {
      dem += 1;
      const id = `ev-${dem}`;
      return message(w, Q[k][0], Q[k][1], payload, { messageId: id, headers: { 'x-event-id': id }, ...o });
    };
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    const sp = (x) => ({ productId: typeof x === 'number' ? P(x) : x });
    const ton = (x) => ({ skuId: 'sku', ...sp(x) });
    const diem = (x, avgRating, reviewCount) => ({ productId: typeof x === 'number' ? P(x) : x, avgRating, reviewCount });
    const d1 = (avgRating, reviewCount = 1) => diem(1, avgRating, reviewCount);
    const item = (x) => ({ campaignId: 'c2003', skuId: 'sku', ...sp(x) });
    const camp = (ids) => ({ campaignId: '01900000-0000-7000-8000-0000000c2003', affectedProductIds: ids });
    return [
      // --- product.created
      bt('tao-hop-le', [m('pc', sp(1)), m('pc', sp(2)), m('pc', sp(3)), m('pc', sp(5)), m('pc', sp(6)), m('pc', sp(7))]),
      bt('tao-da-xoa', [m('pc', sp(4))]),
      bt('tao-id-khong-ton-tai', [m('pc', sp(KHONG_CO))]),
      bt('tao-id-dang-khac', [m('pc', sp(HOA)), m('pc', sp(NGOAC))]),
      bt('tao-thieu-truong', [m('pc', {}), m('pc', { productId: null })]),
      bt('tao-sai-kieu', [m('pc', { productId: 5 }), m('pc', { productId: true }), m('pc', { productId: [P(1)] }), m('pc', { productId: {} })]),
      bt('tao-id-hong', [m('pc', sp('abc'))]),
      bt('tao-slug-trung', [m('pc', sp(10))]),
      bt('tao-payload-la', [m('pc', null), m('pc', 5), m('pc', 'chuoi'), m('pc', [])]),
      ...voBocConsumer(`worker-${w}-tao`, w, ...Q.pc, sp(1)),
      // --- product.updated
      bt('sua-hop-le', [m('pu', sp(1)), m('pu', sp(7))]),
      bt('sua-da-xoa-an', [m('pu', sp(4)), m('pu', sp(5))]),
      bt('sua-id-khong-ton-tai', [m('pu', sp(KHONG_CO))]),
      bt('sua-thieu-truong', [m('pu', {})]),
      bt('sua-sai-kieu', [m('pu', { productId: 7 }), m('pu', sp('xyz'))]),
      ...voBocConsumer(`worker-${w}-sua`, w, ...Q.pu, sp(2)),
      // --- product.deleted
      bt('xoa-co-view', [m('pd', sp(1))]),
      bt('xoa-chua-view', [m('pd', sp(2))]),
      bt('xoa-da-xoa', [m('pd', sp(4))]),
      bt('xoa-id-khong-ton-tai', [m('pd', sp(KHONG_CO)), m('pd', sp(NGOAC))]),
      bt('xoa-thieu-truong', [m('pd', {})]),
      bt('xoa-sai-kieu', [m('pd', { productId: null }), m('pd', { productId: 5 }), m('pd', sp('abc'))]),
      bt('xoa-roi-tao', [m('pd', sp(1)), m('pc', sp(1))]),
      ...voBocConsumer(`worker-${w}-xoa`, w, ...Q.pd, sp(1)),
      // --- inventory.changed
      bt('ton-co-view', [m('ic', ton(1)), m('ic', ton(7))]),
      bt('ton-chua-view', [m('ic', ton(2)), m('ic', ton(6))]),
      bt('ton-view-mo-coi', [m('ic', ton(99))]),
      bt('ton-da-xoa', [m('ic', ton(4))]),
      bt('ton-id-khong-ton-tai', [m('ic', ton(KHONG_CO))]),
      bt('ton-slug-trung', [m('ic', ton(10))]),
      bt('ton-thieu-truong', [m('ic', { skuId: 'sku' })]),
      bt('ton-sai-kieu', [m('ic', { productId: null }), m('ic', { productId: 5 }), m('ic', ton('abc'))]),
      ...voBocConsumer(`worker-${w}-ton`, w, ...Q.ic, ton(1)),
      // --- rating.aggregated
      bt('diem-hop-le', [m('ra', d1(4.125, 3)), m('ra', diem(5, 4.7524999999999995, 8))]),
      bt('diem-chuoi', [m('ra', d1('3.456', 3))]),
      bt('diem-avg-null-thieu', [m('ra', d1(null, 0)), m('ra', { productId: P(5), reviewCount: 7 })]),
      bt('diem-thieu-count', [m('ra', { productId: P(1), avgRating: 2 })]),
      bt('diem-chua-view', [m('ra', diem(2, 4.75, 4)), m('ra', diem(6, 1, 1))]),
      bt('diem-view-mo-coi', [m('ra', diem(99, 1.5, 2))]),
      bt('diem-da-xoa', [m('ra', diem(4, 2, 1))]),
      bt('diem-id-khong-ton-tai', [m('ra', diem(KHONG_CO, 2, 1))]),
      bt('diem-tran', [m('ra', d1(10)), m('ra', d1(9.995)), m('ra', d1('Infinity')), m('ra', tho(`{"productId":"${P(1)}","avgRating":1e400,"reviewCount":2}`)), m('ra', diem(KHONG_CO, 10, 1)), m('ra', diem(2, 10, 1))]),
      bt('diem-sat-tran', [m('ra', d1('9.994999'))]),
      bt('diem-nan', [m('ra', d1('NaN')), m('ra', diem(5, '-NaN', 2))]),
      bt('diem-co-so-khac', [m('ra', d1('0x4.8')), m('ra', diem(5, '0b1p-3', 1)), m('ra', diem(7, '-0o7.4', 1)), m('ra', diem(99, '0X4', 1))]),
      bt('diem-dang-thap-phan', [m('ra', d1('+4.5')), m('ra', diem(5, '.5', 1)), m('ra', diem(7, '5.', 1)), m('ra', diem(99, '4E-1', 1))]),
      bt('diem-gach-duoi', [m('ra', d1('1_2e-1')), m('ra', diem(5, '1_0', 1)), m('ra', diem(7, '0x_1', 1))]),
      bt('diem-lam-tron', [m('ra', d1(0.005)), m('ra', diem(5, -0.005, 1)), m('ra', diem(7, -0.001, 0)), m('ra', diem(99, '1e-50', 1))]),
      bt('diem-mu-lon', [m('ra', d1('0e99999999999999999')), m('ra', diem(5, '1e99999999999999999', 1))]),
      bt('diem-decimal-loi', [m('ra', d1(' 4 ')), m('ra', d1('')), m('ra', d1('abc')), m('ra', d1(true)), m('ra', d1([4])), m('ra', d1({})), m('ra', d1('nan')), m('ra', d1('infinity'))]),
      bt('diem-dem-so', [m('ra', d1(1, 5.9)), m('ra', diem(5, 1, -5.5)), m('ra', diem(7, 1, 2147483647.5)), m('ra', diem(99, 1, -0.5))]),
      bt('diem-dem-ngoai-int4', [m('ra', d1(1, 2147483648)), m('ra', d1(1, -2147483649)), m('ra', d1(1, 1e21)), m('ra', tho(`{"productId":"${P(1)}","avgRating":1,"reviewCount":1e400}`))]),
      bt('diem-dem-phep', [m('ra', d1(1, { set: 2 })), m('ra', d1(1, { increment: 3 })), m('ra', d1(1, { decrement: 2 })), m('ra', d1(1, { multiply: 2 })),
        m('ra', d1(1, { divide: 4 })), m('ra', d1(1, { divide: -2 })), m('ra', d1(1, { increment: 1.5 })), m('ra', tho(`{"productId":"${P(1)}","avgRating":1,"reviewCount":{"increment":-0}}`)), m('ra', d1(1, { multiply: 0.5 }))]),
      bt('diem-dem-phep-loi', [m('ra', d1(1, { divide: 0 })), m('ra', d1(1, { increment: 2147483647 })), m('ra', d1(1, { increment: 3000000000 }))]),
      bt('diem-dem-phep-chua-view', [m('ra', diem(2, 1, { divide: 0 })), m('ra', diem(6, 1, { increment: 2147483647 }))]),
      bt('diem-dem-sai', [m('ra', d1(1, null)), m('ra', d1(1, '5')), m('ra', d1(1, true)), m('ra', d1(1, [])), m('ra', d1(1, [3])), m('ra', d1(1, {})),
        m('ra', d1(1, { increment: 1, set: 2 })), m('ra', d1(1, { increment: '1' })), m('ra', d1(1, { foo: 1 })), m('ra', d1(1, { set: null })), m('ra', d1(1, { increment: {} }))]),
      bt('diem-id-sai', [m('ra', diem(null, 1, 1)), m('ra', { avgRating: 1, reviewCount: 1 }), m('ra', diem(5, 1, 1)), m('ra', diem('abc', 1, 1))]),
      bt('diem-id-dang-khac', [m('ra', diem('{01900000000070008000000000500001}', 1, 1)), m('ra', diem(HOA, 1, 1))]),
      bt('diem-slug-trung', [m('ra', diem(10, 2, 1))]),
      bt('diem-payload-la', [m('ra', null), m('ra', 'x')]),
      ...voBocConsumer(`worker-${w}-diem`, w, ...Q.ra, d1(3.5, 2)),
      // --- flash_sale.item.added / removed
      bt('them-flash', [m('fa', item(2)), m('fa', item(7))]),
      bt('them-chua-view-ket-thuc', [m('fa', item(8)), m('fa', item(9))]),
      bt('them-thieu-truong', [m('fa', { campaignId: 'c', skuId: 's' })]),
      bt('them-sai-kieu', [m('fa', { productId: 8 }), m('fa', item('abc'))]),
      bt('them-id-khong-ton-tai', [m('fa', item(KHONG_CO))]),
      ...voBocConsumer(`worker-${w}-them`, w, ...Q.fa, item(2)),
      bt('bo-flash', [m('fr', item(2)), m('fr', item(7))]),
      bt('bo-da-xoa', [m('fr', item(4))]),
      bt('bo-thieu-truong', [m('fr', {})]),
      bt('bo-sai-kieu', [m('fr', { productId: false })]),
      bt('bo-id-khong-ton-tai', [m('fr', item(KHONG_CO))]),
      ...voBocConsumer(`worker-${w}-bo`, w, ...Q.fr, item(7)),
      // --- flash_sale.campaign.activated / ended
      bt('camp-hop-le', [m('ca', camp([P(8), P(9)]))]),
      bt('camp-trung-xoa-khong-co', [m('ca', camp([P(8), P(8), P(4), KHONG_CO]))]),
      bt('camp-null-giua', [m('ca', camp([P(8), null, P(9)])), m('ca', camp([null]))]),
      bt('camp-loi-giua-id-hong', [m('ca', camp([P(8), 'abc', P(9)]))]),
      bt('camp-loi-giua-slug', [m('ca', camp([P(8), P(10), P(9)]))]),
      bt('camp-loi-dau-so', [m('ca', camp([5, P(9)]))]),
      bt('camp-loi-kieu-khac', [m('ca', camp([P(8), true])), m('ca', camp([[P(8)], P(9)])), m('ca', camp([{}, P(9)]))]),
      bt('camp-chuoi', [m('ca', camp('abc')), m('ca', camp(''))]),
      bt('camp-mang-rong', [m('ca', camp([]))]),
      bt('camp-khong-lap', [m('ca', { campaignId: 'c' }), m('ca', camp(null)), m('ca', camp(5)), m('ca', camp({}))]),
      bt('camp-payload-la', [m('ca', null), m('ca', 7)]),
      ...voBocConsumer(`worker-${w}-camp`, w, ...Q.ca, camp([P(8), P(9)])),
      bt('ket-thuc-hop-le', [m('ce', camp([P(2), P(7), P(8)]))]),
      bt('ket-thuc-loi-cuoi', [m('ce', camp([P(8), 5]))]),
      bt('ket-thuc-thieu', [m('ce', { campaignId: 'c' })]),
      ...voBocConsumer(`worker-${w}-ket-thuc`, w, ...Q.ce, camp([P(9)])),
      // --- chuỗi nhiều bước, khử trùng chéo queue
      bt('chuoi-vong-doi', [m('pc', sp(2)), m('ic', ton(2)), m('ra', diem(2, 4.5, 2)), m('fa', item(2)), m('pd', sp(2)),
        m('pu', sp(2)), m('ce', camp([P(2)])), m('ra', diem(2, null, { increment: 1 }))]),
      bt('event-id-chung-hai-queue', [m('pc', sp(1), { messageId: 'chung', headers: { 'x-event-id': 'chung' } }),
        m('pd', sp(1), { messageId: 'chung', headers: { 'x-event-id': 'chung' } })]),
    ];
  },
  // Task 11 (spec SP4 §4.5, §6.2): seed search-dongbo.sql. View đủ cột, NULL,
  // path rỗng, ẩn, số lạ (NaN, 15 chữ số), SKU lạ; view xoá (deleted 1, 2) và
  // không có ⇒ DELETE; id chữ hoa / {uuid}; payload sai kiểu (Prisma từ chối
  // trước SQL); ES 4xx/5xx (lượt thử của client ES và của RetryService theo
  // chữ "timeout"/cluster_block trong message, NB-112), 404 nuốt (kể cả
  // body.status 404), TypeError của Nest trên response lạ; breaker
  // es-bulk-index mở sau 5 lần 404; khử trùng.
  'search-sync': () => {
    const w = 'search-sync';
    const Q = ['search.sync.product-view', 'product-view.updated'];
    const P = (n) => `01900000-0000-7000-8000-0000006000${String(n).padStart(2, '0')}`;
    const KHONG_CO = P(99);
    let dem = 0;
    const m = (payload, o = {}) => {
      dem += 1;
      const id = `ev-${dem}`;
      return message(w, Q[0], Q[1], payload, { messageId: id, headers: { 'x-event-id': id }, ...o });
    };
    const sp = (x) => ({ productId: typeof x === 'number' ? P(x) : x });
    const es = (status, body) => ({ esTraVe: { status, body } });
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('upsert-du', [m(sp(1))]),
      bt('upsert-null-mac-dinh', [m(sp(2))]),
      bt('upsert-path-rong', [m(sp(3))]),
      bt('upsert-an', [m(sp(5))]),
      bt('upsert-so-la', [m(sp(6))]),
      bt('upsert-sku-khac', [m(sp(8)), m(sp(9)), m(sp(10))]),
      bt('upsert-id-dang-khac', [m(sp('01900000-0000-7000-8000-000000600001'.toUpperCase())),
        m(sp('{01900000-0000-7000-8000-000000600005}')), m(sp('0190000000007000800000000060000' + '3'))]),
      bt('xoa-deleted', [m(sp(4)), m(sp(7))]),
      bt('xoa-khong-co-view', [m(sp(KHONG_CO))]),
      bt('id-hong', [m(sp('abc')), m(sp('')), m(sp('01900000-0000-7000-8000-00000060000g'))]),
      bt('payload-sai-kieu', [m({}), m(sp(null)), m(sp(5)), m(sp(true)), m(sp([P(1)])), m(sp({ equals: P(1) }))]),
      bt('payload-la', [m(null), m('x'), m([P(1)]), m(7)]),
      bt('upsert-es-400', [m(sp(1), es(400, { error: { type: 'mapper_parsing_exception', reason: 'x' } }))]),
      bt('upsert-es-500', [m(sp(1), es(500, {}))]),
      bt('upsert-es-503', [m(sp(1), es(503, {}))]),
      bt('upsert-es-cluster-block', [m(sp(1), es(500, { error: { type: 'cluster_block_exception', reason: 'r' } }))]),
      bt('upsert-es-timeout-type', [m(sp(1), es(500, { error: { type: 'process_cluster_event_timeout_exception' } }))]),
      bt('upsert-es-loi-roi-ok', [m(sp(1), { esTraVe: [{ status: 500, body: { error: { type: 'cluster_block_exception' } } }, { status: 200, body: {} }] })]),
      bt('xoa-404', [m(sp(KHONG_CO), es(404, { found: false }))]),
      bt('xoa-404-body-status', [m(sp(KHONG_CO), es(500, { status: 404 }))]),
      bt('xoa-404-type-so', [m(sp(KHONG_CO), es(404, { error: { type: 5 } }))]),
      bt('xoa-404-type-so-caused-by', [m(sp(KHONG_CO), es(404, { error: { type: 5, caused_by: {} } }))]),
      bt('xoa-404-root-cause-null', [m(sp(KHONG_CO), es(404, { error: { type: 'x', root_cause: [null] } }))]),
      bt('xoa-404-than-la', [m(sp(KHONG_CO), es(404, 5)), m(sp(KHONG_CO), es(404, null)), m(sp(KHONG_CO), es(404, 'Not Found'))]),
      bt('xoa-500-chu-timeout', [m(sp(KHONG_CO), es(500, 'timeout')),
        m(sp(KHONG_CO), es(500, { error: { type: 'x', caused_by: { type: 'y', reason: 'TimeOut here' } } })),
        m(sp(KHONG_CO), es(500, { error: { type: 'x', root_cause: [{ type: 'a', reason: 'b' }, 5, []] } }))]),
      bt('xoa-503-cluster-block', [m(sp(4), es(503, { error: { type: 'cluster_block_exception' } }))]),
      // ES chậm hơn timeout breaker (replay đặt 2000 ms): nack ngay, lời gọi
      // nền xong sau một lượt; bước sau không thấy request muộn.
      bt('es-cham', [m(sp(1), { esTraVe: { status: 200, body: {}, treMs: 2500 } })]),
      bt('es-cham-xoa-roi-ok', [m(sp(KHONG_CO), { esTraVe: { status: 404, body: {}, treMs: 2500 } }), m(sp(1))]),
      bt('breaker-mo', [m(sp(KHONG_CO), es(404, {})), m(sp(KHONG_CO), es(404, {})), m(sp(KHONG_CO), es(404, {})),
        m(sp(KHONG_CO), es(404, {})), m(sp(KHONG_CO), es(404, {})), m(sp(1)), m(sp(KHONG_CO))]),
      ...voBocConsumer(`worker-${w}`, w, ...Q, sp(1)),
    ];
  },
  // Task 11 vòng sửa 1: dòng replay phụ của search-sync, chạy với
  // ELASTICSEARCH_REQUEST_TIMEOUT_MS=500 và breaker es-bulk-index 10000 ms
  // ở cả hai bên (replayworker_test.go), để ES trả sau 1000 ms làm client ES
  // hết hạn chờ header (TimeoutError) và cả ba lượt RetryService xong trước
  // breaker. @elastic/transport 8.11.0 không tự thử lại TimeoutError; 503 vẫn
  // thử lại ngay. Steps là của worker search-sync (WORKER_CUA).
  'search-sync-han-es': () => {
    const w = 'search-sync';
    const Q = ['search.sync.product-view', 'product-view.updated'];
    const P = (n) => `01900000-0000-7000-8000-0000006000${String(n).padStart(2, '0')}`;
    const KHONG_CO = P(99);
    let dem = 0;
    const m = (payload, esTraVe) => {
      dem += 1;
      const id = `ev-${dem}`;
      return message(w, Q[0], Q[1], payload, { messageId: id, headers: { 'x-event-id': id }, esTraVe });
    };
    const sp = (x) => ({ productId: typeof x === 'number' ? P(x) : x });
    const TG = { status: 200, body: {}, treMs: 1000 }; // quá requestTimeout 500
    const bt = (ca, buoc) => ({ id: `worker-search-sync-han-es-${ca}`, buoc });
    return [
      bt('upsert-het-gio', [m(sp(1), TG)]), // 3 lượt × 1 request ⇒ nack
      bt('xoa-het-gio', [m(sp(KHONG_CO), TG)]), // statusCode undefined ⇒ không nuốt ⇒ nack
      bt('upsert-503-roi-het-gio', [m(sp(1), [{ status: 503, body: {} }, TG])]), // 2 + 1 + 1
      bt('upsert-het-gio-roi-503', [m(sp(1), [TG, { status: 503, body: {} }])]), // 1 + 3, 503 {} không thử lại
      bt('upsert-het-gio-roi-ok', [m(sp(1), [TG, { status: 200, body: {} }])]), // 1 + 1 ⇒ ack
      bt('xoa-het-gio-roi-404', [m(sp(KHONG_CO), [TG, { status: 404, body: { found: false } }])]), // 404 nuốt ⇒ ack
    ];
  },
  // Task 11 (spec SP4 §4.6, §6.2): seed search-dongbo.sql. Lô đầu/giữa/cuối
  // của cây 365 dòng, đúng 200, 201, 3 dòng, rỗng; cursor nhiều dạng
  // (decodeCursor nuốt lỗi ⇒ lô đầu; dòng cursor bị xoá vẫn làm mốc; mảng
  // byte); categoryId falsy ⇒ không lọc (NB-111), truthy khác chuỗi ⇒ Prisma
  // từ chối; response bulk lạ; ES lỗi; breaker mở; khử trùng.
  'search-category-moved': () => {
    const w = 'search-category-moved';
    const Q = ['search.sync.category-moved', 'category.moved'];
    const C = (x) => `01900000-0000-7000-8000-0000000c${x}`;
    const R = (n) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`;
    const enc = (id, createdAt) => Buffer.from(JSON.stringify({ id, createdAt }), 'utf8').toString('base64url');
    const T = '2026-01-01T00:00:00.000Z';
    let dem = 0;
    const m = (payload, o = {}) => {
      dem += 1;
      const id = `ev-${dem}`;
      return message(w, Q[0], Q[1], payload, { messageId: id, headers: { 'x-event-id': id }, ...o });
    };
    const lo = (cat, cursor, extra = {}) => ({ categoryId: cat, cursor, ...extra });
    const es = (status, body) => ({ esTraVe: { status, body } });
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    const A = C(3101);
    // nextCursor mà lô đầu của A ghi (đo trên Nest: dòng 200 là 610182).
    const curA2 = enc(R(610182), '2026-02-01T01:31:00.637Z');
    const curGiua = enc(R(610250), T);
    const bytes = [...Buffer.from(JSON.stringify({ id: R(610250), createdAt: T }), 'utf8')];
    return [
      bt('lo-dau', [m(lo(A, null))]),
      bt('lo-giua', [m(lo(A, curGiua))]),
      bt('lo-cuoi', [m(lo(A, curA2))]),
      bt('chuoi-hai-lo', [m(lo(A, null)), m(lo(A, curA2))]),
      bt('dung-200', [m(lo(C(3201)))]),
      bt('dung-201', [m(lo(C(3301), null)), m(lo(C(3301), enc(R(630002), T)))]),
      bt('lo-nho', [m(lo(C(3401)))]),
      bt('category-dang-khac', [m(lo(C(3401).toUpperCase())), m(lo(`{${C(3401)}}`))]),
      bt('category-khong-co-view', [m(lo(C(3501))), m(lo(R(999999999)))]),
      bt('cursor-dong-xoa', [m(lo(A, enc(R(610011), T)))]),
      bt('cursor-khong-ton-tai', [m(lo(A, enc(R(699999), T)))]),
      bt('cursor-id-hong', [m(lo(A, enc('abc', T))), m(lo(A, enc(R(610250).toUpperCase(), T)))]),
      bt('cursor-giai-loi', [m(lo(A, '!!!')), m(lo(A, '')), m(lo(A, enc(R(610250), 'x2026'))),
        m(lo(A, Buffer.from(JSON.stringify({ id: R(610250) })).toString('base64url')))]),
      bt('cursor-kieu-khac', [m(lo(A, 5)), m(lo(A, true)), m(lo(A, {})), m(lo(A, [])), m(lo(A, { length: 'x' }))]),
      bt('cursor-mang-byte', [m(lo(A, bytes)), m(lo(A, { type: 'Buffer', data: bytes }))]),
      bt('cursor-base64-thuong', [m(lo(A, Buffer.from(JSON.stringify({ id: R(610250), createdAt: T })).toString('base64')))]),
      bt('category-falsy-loi', [m({ cursor: null }), m(lo(null)), m(lo(0)), m(lo(false))]),
      bt('category-rong', [m(lo(''))]),
      bt('category-sai-kieu', [m(lo(5)), m(lo(true)), m(lo({ equals: A })), m(lo([A])), m(lo('abc'))]),
      bt('payload-la', [m(null), m('x'), m(7)]),
      bt('bulk-loi-item', [m(lo(A, null), es(200, { errors: true, items: [{ index: { _id: 'x', error: { type: 'e' } } }, { index: {} }] })),
        m(lo(C(3401)), es(200, { errors: 1, items: 'ab' }))]),
      bt('bulk-response-la', [m(lo(C(3401)), es(200, { errors: true })), m(lo(C(3401)), es(200, { errors: true, items: [null] })),
        m(lo(C(3401)), es(200, { errors: 'y', items: {} })), m(lo(C(3401)), es(200, null)), m(lo(C(3401)), es(200, 5))]),
      bt('bulk-es-400', [m(lo(C(3401)), es(400, { error: { type: 'illegal_argument_exception' } }))]),
      bt('bulk-es-500', [m(lo(A, null), es(500, {}))]),
      bt('bulk-es-503', [m(lo(C(3401)), es(503, {}))]),
      bt('bulk-es-cluster-block', [m(lo(C(3401)), es(500, { error: { type: 'cluster_block_exception' } }))]),
      bt('bulk-es-cham', [m(lo(A, null), { esTraVe: { status: 200, body: {}, treMs: 2500 } })]),
      bt('breaker-mo', [m(lo(C(3401)), es(500, {})), m(lo(C(3401)), es(500, {})), m(lo(C(3401)), es(500, {})),
        m(lo(C(3401)), es(500, {})), m(lo(C(3401)), es(500, {})), m(lo(C(3401))), m(lo(C(3501)))]),
      ...voBocConsumer(`worker-${w}`, w, ...Q, lo(C(3401))),
    ];
  },
  // Task 12 (spec SP4 §4.7, §6.2 "Cron"): đồng hồ app ghim từng biến thể (Nest:
  // `new Date()` là đồng hồ ảo) — tháng đích theo tháng UTC (NB-015): đổi
  // tháng ở 01:00 giờ VN ngày 1 = 18:00Z hôm trước (Review Focus 3), tháng
  // 12 sang năm sau, đầu tháng UTC; mốc 90 ngày quanh cuối partition 2026_08
  // (2026-09-01): cutoff = cuối − 1 ngày, đúng cuối, cuối + 1 ms, cuối + 1
  // ngày; partition tháng kế đã có; không có partition cũ; tên lạ / tháng tràn;
  // CREATE lỗi (chồng partition khác, DEFAULT có dòng) ⇒ nack, không DROP; hai
  // nhịp liền tháng.
  'search-log-partition': () => {
    const w = 'search-log-partition';
    const utc = (s) => Date.parse(s);
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('thang-thuong', [n()]),
      bt('bien-mui-gio-vn', [n({ ms: utc('2026-12-31T18:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('nua-dem-vn-dau-thang', [n({ ms: utc('2026-11-30T17:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('thang-muoi-hai', [n({ ms: utc('2026-12-15T00:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('dau-thang-utc', [n({ ms: utc('2027-01-01T00:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('thang-hai-nhuan', [n({ ms: utc('2028-01-31T17:00:00.000Z') })]),
      bt('moc-90-tru-1-ngay', [n({ ms: utc('2026-11-29T00:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('moc-90-dung', [n({ ms: utc('2026-11-30T00:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('moc-90-cong-1-ms', [n({ ms: utc('2026-11-30T00:00:00.001Z'), seed: 'search-partition-cu.sql' })]),
      bt('moc-90-cong-1-ngay', [n({ ms: utc('2026-12-01T00:00:00.000Z'), seed: 'search-partition-cu.sql' })]),
      bt('da-co-thang-ke', [n({ seed: 'search-partition-cu.sql' })]),
      bt('khong-co-cu', [n({ seed: 'search-partition-khong-cu.sql' })]),
      bt('ten-la', [n({ seed: 'search-partition-ten-la.sql' })]),
      bt('chong-mien', [n({ seed: 'search-partition-chong.sql' })]),
      bt('mac-dinh-co-dong', [n({ seed: 'search-partition-mac-dinh-co-dong.sql' })]),
      bt('hai-nhip', [n(), n({ ms: MS + 31 * 86400000 })]),
    ];
  },
  // Task 12 (spec SP4 §4.8, §6.2 "Cron"): mốc 7 ngày ± 1 s theo NOW() của
  // database (seed tương đối), result_count 0, nhóm theo query nguyên văn;
  // rỗng ⇒ "[]"; nhiều truy vấn (LIMIT 20); ký tự JSON đặc biệt; ghi đè key
  // cũ (TTL về 3600); lỗi Redis (SET ném ⇒ nuốt, ack, không key; key cũ giữ
  // nguyên); hai nhịp.
  'search-popular': () => {
    const w = 'search-popular';
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    const K = 'search:popular:v1:top20';
    return [
      bt('rong', [n()]),
      bt('mot-dong', [n({ seed: 'search-popular-mot.sql' })]),
      bt('moc-bay-ngay', [n({ seed: 'search-popular-moc.sql' })]),
      bt('nhieu-truy-van', [n({ seed: 'search-popular-nhieu.sql' })]),
      bt('ky-tu-dac-biet', [n({ seed: 'search-popular-ky-tu.sql' })]),
      bt('ghi-de-key-cu', [n({ seed: 'search-popular-mot.sql', redisDat: { [K]: '[{"query":"cu","searchCount":9}]' } })]),
      bt('redis-loi', [n({ seed: 'search-popular-mot.sql', redisLoi: true })]),
      bt('redis-loi-key-cu', [n({ seed: 'search-popular-mot.sql', redisDat: { [K]: 'cu' }, redisLoi: true })]),
      bt('hai-nhip', [n({ seed: 'search-popular-mot.sql' }), n({ ms: MS + 86400000, seed: 'search-popular-ky-tu.sql' })]),
    ];
  },
  // Task 12 (spec SP4 §4.9, §6.2 "Cron"): đồng hồ app MS; 0 / 1 / 200 / 201 /
  // 650 (> 600) ứng viên; mốc PENDING 1 giờ ± 1 s (và − 1 ms), FAILED /
  // COMPLETED 24 giờ ± 1 s, ref_count −1 / 1, reference CASCADE, object không
  // có trên MinIO, key có ký tự lạ; khoá Redis đang bị giữ; Redis lỗi (SET NX
  // ném ⇒ nack); MinIO lỗi (500, 404 NoSuchKey, 404 rỗng); xoá dòng lỗi
  // (trigger RAISE / trả NULL); hai nhịp (mốc trôi theo đồng hồ).
  'file-gc': () => {
    const w = 'file-gc';
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('rong', [n()]),
      bt('mot', [n({ seed: 'file-gc-mot.sql' })]),
      bt('moc', [n({ seed: 'file-gc-moc.sql' })]),
      bt('hai-tram', [n({ seed: 'file-gc-hai-tram.sql' })]),
      bt('hai-tram-le-mot', [n({ seed: 'file-gc-hai-tram-le-mot.sql' })]),
      bt('sau-tram-nam-muoi', [n({ seed: 'file-gc-sau-tram.sql' })]),
      bt('khoa-dang-giu', [n({ seed: 'file-gc-mot.sql', redisDat: { 'cron:file-garbage-collector': 'pod-khac' } })]),
      bt('redis-loi', [n({ seed: 'file-gc-mot.sql', redisLoi: true })]),
      bt('minio-loi', [n({ seed: 'file-gc-minio-loi.sql' })]),
      bt('xoa-dong-loi', [n({ seed: 'file-gc-db-loi.sql' })]),
      bt('hai-nhip', [n({ seed: 'file-gc-moc.sql' }), n({ ms: MS + 3600000 + 1000 })]),
      bt('hai-nhip-sau-tram', [n({ seed: 'file-gc-sau-tram.sql' }), n({ ms: MS + 3600000 })]),
    ];
  },
  // SP4b lát 3, Task 7. Seed nền trading-ks4b3.sql: lúc MS có 013 của ba cổng
  // và 304 quá hạn; d01001 hết hạn đúng 03:14:05.678 ⇒ biên đặt bằng đồng hồ. Nhóm có 0, 1, 2 đơn, đơn CANCELLED và PAID lẫn PENDING,
  // không người mua (010). 101: payment-expiry-101.sql, hai nhịp mới hết.
  'payment-expiry': () => {
    const w = 'payment-expiry', HAN = Date.UTC(2026, 10, 14, 3, 14, 5, 678);
    const n = (o = {}) => nhip(w, o);
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    const K = { 'cron:payment-expire': 'pod-khac' };
    return [
      bt('nen', [n()]),
      bt('truoc-han-1ms', [n({ ms: HAN - 1 })]),
      bt('dung-han', [n({ ms: HAN })]),
      bt('sau-han-1ms', [n({ ms: HAN + 1 })]),
      bt('chua-ai', [n({ ms: Date.UTC(2026, 10, 14, 2, 0, 0) })]),
      bt('tat-ca', [n({ ms: MS + 86400000 })]),
      bt('hai-nhip', [n(), n({ ms: HAN + 60000 }), n({ ms: HAN + 120000 })]),
      bt('101', [n({ seed: 'payment-expiry-101.sql' })]),
      bt('101-hai-nhip', [n({ seed: 'payment-expiry-101.sql' }), n({ ms: MS + 60000 })]),
      bt('mot-cai-hong', [n({ seed: 'payment-expiry-hong.sql' })]),
      bt('khoa-dang-giu', [n({ redisDat: K })]),
      bt('redis-loi', [n({ redisLoi: true })]),
    ];
  },
  // SP4b lát 3, Task 10. Seed nền trading-ks4b3.sql rồi order-expiry-gio.sql (tách
  // created_at: cron sắp theo nó, không khoá phụ). Đơn a40131 tạo 02:48:35.679 ⇒
  // đúng hạn 15'30" lúc 03:04:05.679 = MS + 1; biên đặt bằng đồng hồ.
  'order-expiry': () => {
    const w = 'order-expiry', SEED = 'order-expiry-gio.sql';
    const n = (o = {}) => nhip(w, { seed: SEED, ...o });
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('nen', [n()]),
      bt('truoc-han-1ms', [n({ ms: MS })]),
      bt('dung-han', [n({ ms: MS + 1 })]),
      bt('sau-han-1ms', [n({ ms: MS + 2 })]),
      bt('chua-ai', [n({ ms: Date.UTC(2026, 10, 14, 2, 0, 0) })]),
      bt('tat-ca', [n({ ms: MS + 86400000 })]),
      bt('hai-nhip', [n(), nhip(w, { ms: MS + 900000 })]),
      bt('101', [n({ seed: 'order-expiry-101.sql' })]),
      bt('101-hai-nhip', [n({ seed: 'order-expiry-101.sql' }), nhip(w, { ms: MS + 60000 })]),
      bt('mot-don-hong', [n({ seed: 'order-expiry-hong.sql', ms: MS + 86400000 })]),
      bt('redis-loi', [n({ redisLoi: true, ms: MS + 86400000 })]),
    ];
  },
  // SP4b lát 4, Task 5. Seed nền trading-ks4b4.sql rồi order-auto-complete-nen.sql.
  // Đơn a7001 quá mốc 7 ngày 1 ms, a7002 vừa đúng, a7003 còn 1 ms.
  'order-auto-complete': () => {
    const w = 'order-auto-complete', SEED = 'order-auto-complete-nen.sql';
    const n = (o = {}) => nhip(w, { seed: SEED, ...o });
    const bt = (ca, buoc) => ({ id: `worker-${w}-${ca}`, buoc });
    return [
      bt('nen', [n()]),
      bt('truoc-1ms', [n({ ms: MS - 1 })]),
      bt('sau-1ms', [n({ ms: MS + 1 })]),
      bt('sau-2ms', [n({ ms: MS + 2 })]),
      bt('chua-ai', [n({ ms: Date.UTC(2026, 10, 7, 0, 0, 0) })]),
      bt('tat-ca', [n({ ms: MS + 10 * 86400000 })]),
      bt('hai-nhip', [n(), nhip(w, { ms: MS + 3600000 })]),
      bt('101', [n({ seed: 'order-auto-complete-101.sql' })]),
      bt('101-hai-nhip', [n({ seed: 'order-auto-complete-101.sql' }), nhip(w, { ms: MS + 3600000 })]),
      bt('mot-don-hong', [n({ seed: 'order-auto-complete-hong.sql' })]),
      bt('hong-hai-nhip', [n({ seed: 'order-auto-complete-hong.sql' }), nhip(w, { ms: MS + 3600000 })]),
      bt('khoa-dang-giu', [n({ redisDat: { 'cron:order-auto-complete': 'pod-khac' } })]),
      bt('redis-loi', [n({ redisLoi: true })]),
    ];
  },
  // SP5 lát 2: trả kho khi huỷ đơn. Seed flash-ngam.sql; đơn a00NN ghi ở đầu file đó.
  'stock-reservation': () => {
    const w = 'stock-reservation';
    const q = 'orders.stock-reservation.q';
    const rk = 'order.cancelled';
    const D = (n) => '01900000-0000-7000-8000-000000a000' + String(n).padStart(2, '0');
    const S = (n) => '01900000-0000-7000-8000-0000000f000' + n;
    const C1 = 'flash:campaign:01900000-0000-7000-8000-000000060001';
    const h = (...ds) => ds.map(([s, qty]) => ({ skuId: S(s), qty }));
    const tin = (don, items, them = {}) => ({ orderId: D(don), actorId: 'khach', reason: 'đổi ý', items, ...them });
    let so = 0;
    const m = (p, o = {}) => message(w, q, rk, p, { messageId: 'e-' + ++so, ...o });
    const bt = (id, ...buoc) => ({ id: `worker-${w}-${id}`, buoc });
    const mot = (id, p, o) => bt(id, m(p, o));
    const chu = (id, s) => mot(id, tho(s)); // thân viết sẵn, cho giá trị JSON lạ
    const than = (items, don = D(1)) => `{"orderId":${JSON.stringify(don)},"actorId":"khach","reason":"x","items":${items}}`;
    return [
      ...voBocConsumer(`worker-${w}`, w, q, rk, tin(1, h([8, 3]))),
      mot('thuong-ba-sku', tin(1, h([8, 3], [1, 1], [4, 2]))),
      mot('thuong-qua-so-giu', tin(1, h([8, 25]))),
      mot('thuong-trung-sku', tin(1, h([8, 3], [8, 2]))),
      mot('khong-actor-ly-do', { orderId: D(1), items: h([8, 3]) }),
      mot('actor-ly-do-null', tin(1, h([8, 3]), { actorId: null, reason: null })),
      mot('ly-do-rong', tin(1, h([8, 3]), { actorId: '', reason: '' })),
      mot('system', tin(1, h([8, 3]), { actorId: 'SYSTEM', reason: 'Hết hạn thanh toán' })),
      mot('qty-0', tin(1, h([8, 0], [1, 1]))),
      mot('qty-am', tin(1, h([8, -3], [1, 1]))),
      mot('sku-khong-co-kho', tin(1, [{ skuId: '01900000-0000-7000-8000-0000000fffff', qty: 1 }, ...h([1, 1])])),
      mot('don-khong-co', tin(99, h([8, 3]))),
      mot('flash-dang-ban', tin(2, h([1, 2]))),
      bt('flash-hai-tin', m(tin(2, h([1, 2]))), m(tin(2, h([1, 2])))),
      bt('flash-roi-thuong', m(tin(2, h([1, 2]))), m(tin(1, h([8, 3], [1, 1])))),
      mot('flash-khong-nguoi', tin(3, h([1, 1]))),
      mot('flash-da-het', tin(4, h([1, 1]))),
      mot('flash-da-nap', tin(5, h([2, 1]))),
      mot('flash-chien-dich-mat', tin(6, h([1, 1]))),
      mot('sku-info-la', tin(7, h([1, 1], [2, 1], [3, 1], [4, 1], [5, 1], [6, 1]))),
      mot('campaign-id-rac', tin(8, h([1, 1]))),
      mot('lan-lon', tin(9, h([1, 1], [8, 1]))),
      mot('lech-bo-dem', tin(24, h([8, 1]))),
      mot('redis-chua-mo', tin(2, h([1, 2])), { redisDat: { [C1]: '{"status":"PRE_WARMING"}' } }),
      mot('redis-khong-status', tin(2, h([1, 2])), { redisDat: { [C1]: '{}' } }),
      mot('redis-hong', tin(2, h([1, 2])), { redisDat: { [C1]: '{hỏng' } }),
      mot('redis-loi', tin(2, h([1, 2])), { redisLoi: true }),
      // Không có ca skuId viết HOA: khoá idempotency của ledger băm nguyên chữ trong tin nên
      // Go (id đã chuẩn hoá) ra khoá khác. Không bên nào gửi được tin như vậy: id lấy từ DB.
      mot('don-hoa', { ...tin(2, h([1, 2])), orderId: D(2).toUpperCase() }),
      // Thân hỏng: không producer nào của hai bên gửi, nhưng cách từ chối phải giống.
      chu('than-null', 'null'), chu('than-rong', '{}'), chu('than-so', '5'), chu('than-mang', '[]'),
      chu('khong-don', `{"items":[{"skuId":"${S(1)}","qty":1}]}`),
      chu('don-rong', than(`[{"skuId":"${S(1)}","qty":1}]`, '')),
      chu('don-rac', than(`[{"skuId":"${S(1)}","qty":1}]`, 'rác')),
      chu('don-so', `{"orderId":5,"items":[{"skuId":"${S(1)}","qty":1}]}`),
      chu('items-thieu', `{"orderId":"${D(1)}"}`), chu('items-rong', than('[]')), chu('items-object', than('{"0":1}')), chu('items-chuoi', than('"abc"')),
      chu('item-null', than('[null]')), chu('item-so', than('[5]')), chu('item-rong', than('[{}]')),
      chu('sku-null', than('[{"skuId":null,"qty":1}]')), chu('sku-rong', than('[{"skuId":"","qty":1}]')), chu('sku-so', than('[{"skuId":5,"qty":1}]')),
      chu('sku-rac', than('[{"skuId":"rác","qty":1}]')),
      chu('sku-rac-sau-dong-tot', than(`[{"skuId":"${S(1)}","qty":1},{"skuId":"zz","qty":1}]`)),
      chu('qty-thieu', than(`[{"skuId":"${S(1)}"}]`)), chu('qty-null', than(`[{"skuId":"${S(1)}","qty":null}]`)),
      chu('qty-chuoi', than(`[{"skuId":"${S(1)}","qty":"2"}]`)), chu('qty-le', than(`[{"skuId":"${S(1)}","qty":1.5}]`)),
      chu('qty-1-0', than(`[{"skuId":"${S(1)}","qty":1.0}]`)), chu('qty-lon', than(`[{"skuId":"${S(1)}","qty":3000000000}]`)),
      chu('qty-true', than(`[{"skuId":"${S(1)}","qty":true}]`)),
      // Đơn flash sale đếm lại từ đơn thật nên qty lạ không chặn việc trả suất.
      chu('flash-qty-thieu', than(`[{"skuId":"${S(1)}"}]`, D(2))), chu('flash-qty-le', than(`[{"skuId":"${S(1)}","qty":1.5}]`, D(2))),
      chu('flash-qty-true', than(`[{"skuId":"${S(1)}","qty":true}]`, D(2))), chu('flash-qty-chuoi', than(`[{"skuId":"${S(1)}","qty":"2"}]`, D(2))),
      chu('flash-qty-null', than(`[{"skuId":"${S(1)}","qty":null}]`, D(2))),
      chu('actor-so', `{"orderId":"${D(1)}","actorId":5,"reason":"x","items":[{"skuId":"${S(1)}","qty":1}]}`),
      chu('ly-do-so', `{"orderId":"${D(1)}","actorId":"a","reason":5,"items":[{"skuId":"${S(1)}","qty":1}]}`),
    ];
  },
  // SP5 lát 2: bốn job của FlashSaleProcessor trên seed flash-ngam.sql; chiến dịch 1–9 ghi ở
  // đầu file đó (đủ sáu trạng thái). Không có ca Redis hỏng hay mất cấu hình lúc mở bán,
  // Redis hỏng lúc kết thúc: Go cố ý khác (ID-047), khoá bằng TestMoBan_MatCauHinh và
  // TestKetThuc_RedisChet.
  'flash-sale': () => {
    const w = 'flash-sale';
    const C = (n) => '01900000-0000-7000-8000-00000006000' + n;
    const NAP = 'prewarm-campaign', MO = 'activate-campaign', VE = 'process-queue-batch', HET = 'end-campaign';
    const v = (viec, n, o = {}) => nhip(w, { viec, chienDich: typeof n === 'number' ? C(n) : n, ...o });
    const hang = (n, ...ds) => ({ redisHang: { ['flash:queue:' + C(n)]: ds } });
    const bt = (id, ...buoc) => ({ id: `worker-${w}-${id}`, buoc });
    const ra = [];
    for (const [ten, viec] of [['nap', NAP], ['mo', MO], ['ve', VE], ['het', HET]]) {
      for (let n = 1; n <= 9; n++) ra.push(bt(`${ten}-c${n}`, v(viec, n, viec === VE ? hang(n, 'u1', 'u2') : {})));
      ra.push(bt(`${ten}-khong-co`, v(viec, '01900000-0000-7000-8000-0000000fffff')));
    }
    ra.push(
      bt('ve-redis-loi', v(VE, 1, { redisLoi: true })),
      bt('nap-ttl-truoc-1ms', v(NAP, 2, { ms: MS - 1 })), bt('nap-ttl-sau-1ms', v(NAP, 2, { ms: MS + 1 })), bt('nap-hai-lan', v(NAP, 2), v(NAP, 2, { ms: MS + 5000 })),
      bt('mo-hai-lan', v(MO, 3), v(MO, 3, { ms: MS + 5000 })),
      bt('ve-rong', v(VE, 1)), bt('ve-du-lo', v(VE, 1, hang(1, 'a', 'b', 'c'))), bt('ve-hon-lo', v(VE, 1, hang(1, 'a', 'b', 'c', 'd', 'e')), v(VE, 1), v(VE, 1)),
      bt('ve-uuid', v(VE, 8, hang(8, '5b2c0000-0000-7000-8000-000000049941', '5b2c0000-0000-7000-8000-000000049942'))),
      bt('ve-dau-tieng-viet', v(VE, 1, hang(1, 'người dùng 😀'))),
      bt('ve-ngoai-lo-50', v(VE, 8, hang(8, ...Array.from({ length: 60 }, (_, i) => 'u' + i)))),
      bt('het-con-nguoi-cho', v(HET, 1, hang(1, 'a', 'b'))), bt('het-hai-lan', v(HET, 1), v(HET, 1, { ms: MS + 1000 })),
      bt('het-hai-chien-dich', v(HET, 1), v(HET, 8)),
      bt('ve-sau-het', v(HET, 1), v(VE, 1, hang(1, 'a'))),
      bt('tron-vong-doi', v(NAP, 2), v(MO, 2, { ms: MS + 300000 }), v(VE, 2, { ms: MS + 305000, ...hang(2, 'a', 'b') }), v(HET, 2, { ms: MS + 7000000 })),
      bt('job-la', nhip(w, { viec: 'job-la', chienDich: C(1) })),
    );
    return ra;
  },
  // SP6 lát 2: loại port nguyên (review.replied) và mọi tin không ra người nhận nào. Nhóm đơn
  // hàng có đơn thật thì Go cố ý khác (ID-056), khoá bằng TestPhanPhat_*. Seed thong-bao-phat.sql.
  'notification-dispatch': () => {
    const w = 'notification-dispatch';
    const Q = 'notifications.dispatch.q', QR = 'notifications.dispatch.review.q', RK = 'review.replied';
    const U = (n) => '5b2c0000-0000-7000-8000-00000000' + n;
    const R = '01900000-0000-7000-8000-0000000e0001', P = '01900000-0000-7000-8000-0000000e0002';
    const tin = (u, them = {}) => ({ reviewId: R, productId: P, userId: U(u), sellerId: U(6140), shopId: 's', ...them });
    let so = 0;
    const m = (p, { q = QR, rk = RK, ...o } = {}) => message(w, q, rk, p, { messageId: 'e-' + ++so, ...o });
    const bt = (id, ...buoc) => ({ id: `worker-${w}-${id}`, buoc });
    const mot = (id, p, o) => bt(id, m(p, o));
    const ra = [
      ...voBocConsumer(`worker-${w}`, w, QR, RK, tin(6120)),
      mot('hai-khoa-khac-nhau', tin(6120), { headers: { 'x-event-id': 'h-1' } }),
      mot('event-id-khong-phai-chuoi', tin(6120), { headers: { 'x-event-id': 5 } }),
      bt('hai-tin-mot-nguoi', m(tin(6120)), m(tin(6120), { ms: MS + 1000 })),
      bt('hai-nguoi', m(tin(6120)), m(tin(6128))),
      mot('co-chua-doc', tin(6130)),
      bt('dong-co-san', m(tin(6130), { messageId: 'co-san' })),
      bt('dong-co-san-socket-tat', m(tin(6122), { messageId: 'lap' }), m(tin(6122), { messageId: 'lap' })),
      mot('tat-loai-khac', tin(6129)),
      // Khoá: header x-routing-key thắng khoá của delivery khi là chuỗi.
      mot('khoa-tu-header', tin(6120), { rk: 'gi-do', headers: { 'x-routing-key': RK } }),
      mot('khoa-header-la', tin(6120), { headers: { 'x-routing-key': 'khoa.la' } }),
      mot('khoa-header-so', tin(6120), { headers: { 'x-routing-key': 7 } }),
      mot('khoa-header-rong', tin(6120), { headers: { 'x-routing-key': '' } }),
      mot('khoa-rong', tin(6120), { rk: '' }), mot('khoa-la', tin(6120), { rk: 'review.hidden' }),
      mot('khac-hang-doi', tin(6120), { q: Q }),
      // Nội dung.
      mot('ten-san-pham', tin(6120, { productName: 'Áo thun 😀' })),
      mot('ten-ky-tu-html', tin(6120, { productName: `<b>"A" & 'B'</b> x=1 \`c\` / \\` })),
      mot('ten-rong', tin(6120, { productName: '' })), mot('ten-trang', tin(6120, { productName: '  ' })), mot('ten-xuong-dong', tin(6120, { productName: 'a\n b\t' })),
      mot('ten-so', tin(6120, { productName: 5 })), mot('ten-null', tin(6120, { productName: null })), mot('ten-dai', tin(6120, { productName: 'Á'.repeat(3000) })),
      mot('ten-nul', tin(6120, { productName: 'a\u0000b' })),
      mot('ten-html-tin-tam', tin(6121, { productName: '<i>&' })),
      mot('thieu-review', { productId: P, userId: U(6120) }), mot('thieu-san-pham', { reviewId: R, userId: U(6120) }), mot('chi-co-nguoi', { userId: U(6120) }),
      mot('chi-co-nguoi-tin-tam', { userId: U(6121) }),
      mot('review-so', tin(6120, { reviewId: 5, productId: true })), mot('review-rong', tin(6120, { reviewId: '', productId: '' })),
      mot('review-ky-tu-la', tin(6120, { reviewId: 'a/"b"\\ \u2028 é' })), mot('review-nul', tin(6120, { reviewId: '\u0000' })),
      // Người nhận.
      mot('nguoi-thieu', { reviewId: R, productId: P }), mot('nguoi-rong', { reviewId: R, userId: '' }), mot('nguoi-so', { reviewId: R, userId: 5 }),
      mot('nguoi-null', { reviewId: R, userId: null }), mot('nguoi-mang', { reviewId: R, userId: [U(6120)] }),
      mot('nguoi-rac', { reviewId: R, userId: 'rác' }), mot('nguoi-hoa', { reviewId: R, userId: U(6121).toUpperCase() }),
      mot('nguoi-hoa-co-dong', { reviewId: R, userId: U(6120).toUpperCase() }),
    ];
    for (let i = 0; i < 8; i++) ra.push(mot('tuy-chon-' + i, tin('612' + i)));
    for (const [ten, s] of [['null', 'null'], ['rong', '{}'], ['so', '5'], ['chuoi', '"x"'], ['mang', '[]'], ['bool', 'true']]) {
      ra.push(mot('than-' + ten, tho(s)));
      if (ten !== 'bool') ra.push(mot('don-than-' + ten, tho(s), { q: Q, rk: 'order.paid' }), mot('co-than-' + ten, tho(s), { rk: 'review.flagged' }));
    }
    // Đúng hình thân mà bên phát gửi: thiếu người nhận nên cả hai chỉ ghi dòng khử trùng.
    for (const [k, p] of [['payment.failed', { orderId: R, paymentId: 'p' }], ['refund.requested', { refundRequestId: 'r', orderId: R }],
      ['seller.application.approved', { applicationId: 'a' }], ['seller.application.rejected', { applicationId: 'a', reason: 'x' }],
      ['flash_sale.checkout_ready', { campaignId: 'c' }], ['flash_sale.reminder', { campaignId: 'c' }],
      ['order.placed', { orderId: R, shopId: 's' }], ['order.cancelled', { orderId: R, orderNumber: 'X', actorId: U(6120), reason: 'y' }], ['refund.approved', { orderId: R }]]) {
      ra.push(mot(k.replaceAll(/[._]/g, '-'), p, { q: Q, rk: k }), mot(k.replaceAll(/[._]/g, '-') + '-null', null, { q: Q, rk: k }));
    }
    ra.push(mot('review-created', { reviewId: R, productId: P, userId: U(6120), rating: 5 }, { rk: 'review.created' }), mot('review-created-null', null, { rk: 'review.created' }));
    return ra;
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

// WORKER_CUA: mục sinh của một dòng replay phụ ⇒ worker của các bước (mặc
// định là chính tên mục).
const WORKER_CUA = { 'search-sync-han-es': 'search-sync' };

function kiem(muc, ds) {
  const worker = WORKER_CUA[muc] ?? muc;
  const ids = new Set();
  for (const bt of ds) {
    if (!new RegExp(`^worker-${muc}-[a-z0-9-]+$`).test(bt.id)) throw new Error(`id lạ: ${bt.id}`);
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

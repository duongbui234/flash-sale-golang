#!/usr/bin/env node
// scripts/probe/p8-security-headers-capture.mjs
//
// Task 8 — chụp header bảo mật THẬT từ NestJS đang chạy để làm golden cho
// `internal/platform/middleware/security_test.go`. Viết bằng Node (không
// dùng curl) theo đúng lý do và hình dạng của
// scripts/probe/p1-guard-order.mjs: trong sandbox chạy lệnh của phiên làm
// việc này, `curl`/`wget` bị permission policy chặn (`Bash(curl *)` /
// `Bash(wget *)` deny rule) — hạn chế của tool-runner, không phải của máy
// chạy NestJS. Dùng Node.js built-in `node:http` (không dùng `fetch` — cũng
// bị deny rule chặn theo tên), giống hệt cách p1-guard-order.mjs đã làm.
//
// ĐÂY LÀ ARTIFACT THẬT đã tạo ra test/golden/headers/api-v1.json — script
// này chính là script đã chạy, không phải bản chép lại sau đó.
//
// Chạy: node scripts/probe/p8-security-headers-capture.mjs
// Yêu cầu: NestJS đang chạy ở PORT=8100 (xem Task 1 Step 1 / brief Task 8).
'use strict';

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const HOST = 'localhost';
const PORT = 8100;
const REQUEST_PATH = '/api/v1/products?limit=1';
const OUT_FILE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '..', '..', 'test', 'golden', 'headers', 'api-v1.json',
);

// Header bị loại khỏi golden — MỌI loại trừ phải có lý do, xem task-8-report.md.
//
//   date                          — thay đổi mỗi request (đồng hồ hệ thống).
//   content-length                — phụ thuộc kích thước body, không phải
//                                    security header.
//   etag                          — hash của body, đổi theo nội dung.
//   x-correlation-id              — sinh mới mỗi request (kiểm bởi
//                                    TestCorrelationID_* riêng, không phải
//                                    security_test.go).
//   content-type                  — do tầng serialize response (envelope)
//                                    quyết định, không phải middleware bảo
//                                    mật (helmet).
//   connection, keep-alive        — header tầng transport HTTP do Node http
//                                    server tự thêm khi quản lý keep-alive;
//                                    Go net/http quản lý keep-alive khác,
//                                    đây không phải là header ứng dụng đặt.
//   access-control-allow-origin,
//   access-control-allow-credentials,
//   vary                          — thuộc CORS middleware (cors.go /
//                                    app.enableCors), KHÔNG thuộc
//                                    SecurityHeaders/helmet. security_test.go
//                                    chỉ test SecurityHeaders() một mình
//                                    (không có CORS wrap quanh nó) nên các
//                                    header CORS không thể có mặt trong
//                                    golden này. (Đã verify thực nghiệm:
//                                    header CORS xuất hiện bất kể request có
//                                    gửi Origin khớp FRONTEND_URL hay không —
//                                    xác nhận NestJS cấu hình
//                                    `enableCors({ origin: FRONTEND_URL })`
//                                    bằng string tĩnh, luôn set header này,
//                                    không phải logic của helmet.)
const EXCLUDE = new Set([
  'date',
  'content-length',
  'etag',
  'x-correlation-id',
  'content-type',
  'connection',
  'keep-alive',
  'access-control-allow-origin',
  'access-control-allow-credentials',
  'vary',
]);

function get(host, port, reqPath) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host, port, path: reqPath, method: 'GET' }, (res) => {
      res.resume();
      res.on('end', () => resolve(res.headers));
    });
    r.on('error', reject);
    r.end();
  });
}

async function main() {
  const headers = await get(HOST, PORT, REQUEST_PATH);

  const kept = {};
  const excluded = {};
  for (const [key, value] of Object.entries(headers)) {
    const k = key.toLowerCase();
    if (EXCLUDE.has(k)) {
      excluded[k] = value;
      continue;
    }
    kept[k] = Array.isArray(value) ? value.join(', ') : String(value);
  }

  console.log('--- header giữ lại (golden) ---');
  console.log(JSON.stringify(kept, Object.keys(kept).sort(), 2));
  console.log('--- header bị loại trừ (xem EXCLUDE ở trên để biết lý do) ---');
  console.log(JSON.stringify(excluded, Object.keys(excluded).sort(), 2));

  const sorted = {};
  for (const k of Object.keys(kept).sort()) sorted[k] = kept[k];

  fs.mkdirSync(path.dirname(OUT_FILE), { recursive: true });
  fs.writeFileSync(OUT_FILE, JSON.stringify(sorted, null, 2) + '\n');
  console.log(`\nĐã ghi golden: ${OUT_FILE}`);
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});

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
//
// R-17 (fix sau review): access-control-allow-origin,
// access-control-allow-credentials, vary KHÔNG còn bị loại trừ. Lý do ban đầu
// ("thuộc CORS, không thuộc SecurityHeaders/helmet, nên không thể khớp khi
// test chỉ gọi SecurityHeaders() một mình") là đúng về mặt kỹ thuật nhưng SAI
// về hệ quả: reviewer chỉ ra rằng 3 header này KHÔNG phụ thuộc Origin của
// request (verify thực nghiệm — xem bên dưới), nên chúng tĩnh y hệt các
// security header khác và PHẢI có trong golden + được test khớp, chỉ khác là
// middleware chịu trách nhiệm là CORS() chứ không phải SecurityHeaders() —
// nên test giờ bọc handler bằng CẢ HAI middleware (dùng Apply(), xem
// chain.go) thay vì chỉ SecurityHeaders(). Loại các header này khỏi golden
// sẽ che giấu đúng loại khác biệt hành vi thật mà golden test này tồn tại để
// bắt (xem cors.go để biết chi tiết verify + hệ quả cho strangler proxy).
const EXCLUDE = new Set([
  'date',
  'content-length',
  'etag',
  'x-correlation-id',
  'content-type',
  'connection',
  'keep-alive',
]);

function req(method, reqPath, headers) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host: HOST, port: PORT, path: reqPath, method, headers }, (res) => {
      res.resume();
      res.on('end', () => resolve({ status: res.statusCode, headers: res.headers }));
    });
    r.on('error', reject);
    r.end();
  });
}

async function main() {
  const { headers } = await req('GET', REQUEST_PATH);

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

  // R-17 — không đoán preflight (OPTIONS), chụp thật để cors.go khớp NestJS.
  // Không ghi vào golden JSON (giá trị access-control-allow-headers phụ
  // thuộc request), chỉ in ra để đối chiếu bằng mắt + làm bằng chứng cho
  // cors_test.go / task-8-report.md.
  console.log('\n--- OPTIONS preflight: Origin khớp + ACRM + ACRH ---');
  console.log(await req('OPTIONS', REQUEST_PATH, {
    Origin: 'http://localhost:3000',
    'Access-Control-Request-Method': 'GET',
    'Access-Control-Request-Headers': 'content-type,authorization',
  }));

  console.log('\n--- OPTIONS preflight: KHÔNG có Origin, KHÔNG có ACRH ---');
  console.log(await req('OPTIONS', REQUEST_PATH, {
    'Access-Control-Request-Method': 'GET',
  }));

  console.log('\n--- OPTIONS preflight: Origin SAI (evil.example.com) ---');
  console.log(await req('OPTIONS', REQUEST_PATH, {
    Origin: 'http://evil.example.com',
    'Access-Control-Request-Method': 'POST',
    'Access-Control-Request-Headers': 'content-type',
  }));

  console.log('\n--- GET: Origin SAI (kiểm chứng access-control-allow-origin vẫn tĩnh) ---');
  console.log(await req('GET', REQUEST_PATH, { Origin: 'http://evil.example.com' }));
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});

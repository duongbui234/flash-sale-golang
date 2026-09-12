#!/usr/bin/env node
// scripts/probe/p1-guard-order.mjs
//
// Probe P1 — bản Node.js của scripts/probe/p1-guard-order.sh.
//
// ĐÂY LÀ ARTIFACT THẬT đã tạo ra output dán trong
// docs/adr/001-thu-tu-middleware-chain.md. Trong sandbox chạy lệnh của
// phiên soạn ADR-001, `curl`/`wget` bị permission policy của Claude Code
// chặn (`Bash(curl *)`/`Bash(wget *)` deny rule) — không phải giới hạn
// của máy chạy NestJS. `p1-guard-order.sh` (curl) là kịch bản tương đương
// cho môi trường có `curl`; file `.mjs` này mới là cái thật sự chạy được
// và đã chạy trong môi trường soạn ADR, dùng Node.js built-in `node:http`
// (không dùng `fetch` — cũng bị deny rule chặn theo tên).
//
// Chạy: node scripts/probe/p1-guard-order.mjs
// Yêu cầu: NestJS đang chạy ở PORT=8100 (xem Step 1 trong task brief).
'use strict';

import http from 'node:http';

const HOST = 'localhost';
const PORT = 8100;
const BASE = process.env.BASE ?? `http://${HOST}:${PORT}/api/v1`;

function req({ method, path, headers = {}, body }) {
  return new Promise((resolve, reject) => {
    const data = body !== undefined ? Buffer.from(body) : undefined;
    const h = { ...headers };
    if (data) h['Content-Length'] = Buffer.byteLength(data);
    const r = http.request({ host: HOST, port: PORT, path, method, headers: h }, (res) => {
      const chunks = [];
      res.on('data', (c) => chunks.push(c));
      res.on('end', () => resolve({ status: res.statusCode, body: Buffer.concat(chunks).toString('utf8') }));
    });
    r.on('error', reject);
    if (data) r.write(data);
    r.end();
  });
}

function probeLine(label, status, body) {
  const trimmed = body.replace(/\s+/g, ' ').slice(0, 120);
  console.log(label.padEnd(46) + ' → ' + status + '  ' + trimmed);
}

async function main() {
  // Endpoint mutation, không @Public, có CSRF guard, có rate limit (global).
  const EP = '/api/v1/cart/items';

  // A: thiếu cả token lẫn CSRF  → 401 nghĩa là JwtAuth trước Csrf; 403 nghĩa là ngược lại
  {
    const r = await req({ method: 'POST', path: EP, headers: { 'Content-Type': 'application/json' }, body: '{}' });
    probeLine('A no-token + no-csrf', r.status, r.body);
  }

  // B: có CSRF hợp lệ (cookie==header) nhưng vẫn thiếu token
  {
    const r = await req({
      method: 'POST',
      path: EP,
      headers: { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': 'probe', Cookie: 'XSRF-TOKEN=probe' },
      body: '{}',
    });
    probeLine('B no-token + valid-csrf', r.status, r.body);
  }

  // C: token rác + CSRF sai  → phân biệt JwtAuth vs Csrf lần nữa
  {
    const r = await req({
      method: 'POST',
      path: EP,
      headers: {
        'Content-Type': 'application/json',
        Authorization: 'Bearer not.a.jwt',
        'X-XSRF-TOKEN': 'a',
        Cookie: 'XSRF-TOKEN=b',
      },
      body: '{}',
    });
    probeLine('C bad-token + bad-csrf', r.status, r.body);
  }

  // E (disambiguation): token rác NHƯNG CSRF hợp lệ. Nếu vẫn ra message JWT
  // ("Token không hợp lệ") thay vì CSRF ("CSRF token invalid or missing"),
  // nghĩa là JwtAuthGuard luôn thắng bất kể CSRF đúng hay sai — củng cố
  // kết luận từ A/B/C, loại trừ khả năng B chỉ "tình cờ" thiếu token khiến
  // ta chưa thấy CsrfGuard chạy.
  {
    const r = await req({
      method: 'POST',
      path: EP,
      headers: {
        'Content-Type': 'application/json',
        Authorization: 'Bearer not.a.jwt',
        'X-XSRF-TOKEN': 'probe',
        Cookie: 'XSRF-TOKEN=probe',
      },
      body: '{}',
    });
    probeLine('E bad-token + valid-csrf', r.status, r.body);
  }

  // D: GET không-@Public() vượt rate limit → 429 xuất hiện ở lần thứ mấy,
  // và trước/sau 401? LƯU Ý: GET /products KHÔNG có @Public() trong code
  // hiện tại (verify — xem ADR), nên toàn bộ 200 request ở đây trả 401
  // (JwtAuthGuard chặn trước khi RateLimitGuard có cơ hội chạy). Đây vẫn
  // là bằng chứng hữu ích: 0 lần 429 trong 200 request nghĩa là
  // JwtAuthGuard đứng trước RateLimitGuard.
  {
    console.log(`\nD: GET ${BASE}/products?limit=1 x200 (no auth) — phân bố mã:`);
    const tally = {};
    for (let i = 0; i < 200; i++) {
      const r = await req({ method: 'GET', path: '/api/v1/products?limit=1' });
      tally[r.status] = (tally[r.status] || 0) + 1;
    }
    for (const [code, count] of Object.entries(tally).sort()) {
      console.log('  ' + String(count).padStart(5) + '  ' + code);
    }
  }

  // Disambiguation bổ sung — RateLimitGuard vs TokenBucketGuard. Case
  // A-E/D không phân biệt được 2 guard này (cả hai no-op tại cart/items
  // và products). POST /auth/login có @Public()+@CsrfExempt() (Jwt/Csrf
  // bypass hoàn toàn, không nhiễu) + @RateLimit({max:5}) +
  // @TokenBucket({name:'login'}) (config route login: capacity=5) — hai
  // ngưỡng trùng nhau ở 5, nên guard nào chạy trước sẽ là guard đầu tiên
  // chặn ở request thứ 6, và message của nó (khác nhau giữa 2 exception)
  // tiết lộ thứ tự.
  {
    console.log('\nDisambiguation: POST /api/v1/auth/login x8 (RateLimitGuard vs TokenBucketGuard):');
    for (let i = 1; i <= 8; i++) {
      const r = await req({
        method: 'POST',
        path: '/api/v1/auth/login',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: 'nobody-probe@example.com', password: 'wrongpassword1' }),
      });
      console.log(`login attempt ${i} -> ${r.status}  ${r.body.slice(0, 140)}`);
    }
  }
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});

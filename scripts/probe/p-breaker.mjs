#!/usr/bin/env node
// scripts/probe/p-breaker.mjs
//
// SP1 lát 1d.2, Task 1 (spec §13.B "Breaker", S41; KS1d Nn §1.1–1.2, BR-1,
// BR-2): máy trạng thái THẬT của breaker `es-search` của NestJS là gì? Probe
// chạy CircuitBreakerService THẬT (backend/dist, opossum 8.5.0 trong
// node_modules của Nest) với cấu hình `es-search` THẬT (resilienceConfig),
// action giả và đồng hồ giả (@sinonjs/fake-timers 15.4.0). Không chạm ES,
// Redis hay DB. Mỗi kịch bản dùng một service mới.
//
// Đây là bản chép của probe khảo sát `.superpowers/sdd/ks1d/bang-chung/hatang/
// breaker-probe.js` (KS1d), chỉ đổi cách nạp module sang ESM + createRequire
// và cho đổi gốc backend bằng biến môi trường. Kịch bản và dòng in giữ nguyên
// từng chữ: output phải trùng từng byte `breaker-probe.out.txt` của KS1d.
//
// Output (stdout) là ORACLE của internal/platform/breaker: test Go đọc
// testdata/opossum-8.5.0.out.txt (chính output này) và so vết của breaker Go
// với vết của opossum, ca S0–S11. Không chép tay giá trị kỳ vọng.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-breaker.mjs > internal/platform/breaker/testdata/opossum-8.5.0.out.txt
// Biến môi trường:
//   NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend);
//   FAKE_TIMERS  (mặc định <NEST_BACKEND>/../node_modules/.pnpm/
//                 @sinonjs+fake-timers@15.4.0/node_modules/@sinonjs/fake-timers).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const FAKE_TIMERS = process.env.FAKE_TIMERS ?? path.join(NEST_BACKEND, '..', 'node_modules', '.pnpm',
  '@sinonjs+fake-timers@15.4.0', 'node_modules', '@sinonjs', 'fake-timers');

const require = createRequire(path.join(NEST_BACKEND, 'package.json'));

// PROBE-OPOSSUM: chạy CircuitBreakerService THẬT (dist của Nest, opossum 8.5.0)
// với cấu hình 'es-search' THẬT (resilienceConfig), đồng hồ giả (@sinonjs/fake-timers),
// action giả. Không chạm ES/Redis/DB. Mỗi kịch bản dùng một service mới.
const FakeTimers = require(FAKE_TIMERS);
const clock = FakeTimers.install({ now: 0, toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
const DIST = path.join(NEST_BACKEND, 'dist');
const { CircuitBreakerService } = require(DIST + '/resilience/circuit-breaker.service.js');
const { resilienceConfig } = require(DIST + '/resilience/resilience.config.js');
const { Logger } = require('@nestjs/common');
Logger.overrideLogger(false); // tắt log Nest cho gọn; tự ghi sự kiện bên dưới

const cfg = resilienceConfig();
const noop = { inc() {}, set() {}, observe() {} };
const metrics = { cbCalls: noop, cbStateTransitions: noop, cbState: noop };
let T0 = 0;
const t = () => Date.now() - T0;
const log = (...a) => console.log(`[t=${String(t()).padStart(6)}ms]`, ...a);

let LAST = null;
function fresh(label) {
  if (LAST) { const b = LAST.breakers.get('es-search'); if (b) b.shutdown(); }
  console.log(`\n===== ${label} =====`);
  T0 = Date.now();
  const svc = new CircuitBreakerService(cfg, metrics);
  LAST = svc;
  let wired = false;
  const br = () => {
    const b = svc.breakers.get('es-search');
    if (b && !wired) {
      wired = true;
      for (const ev of ['open', 'halfOpen', 'close', 'timeout', 'reject'])
        b.on(ev, () => log(`EVENT ${ev} -> state=${svc.getState('es-search')}`));
    }
    return b;
  };
  return { svc, br };
}
// action giả: xong sau `ms` (đồng hồ giả); ok=false => reject như ES ResponseError
function act(ok, ms, tag) {
  return () => new Promise((res, rej) => setTimeout(() => {
    log(`  action ${tag} settled (${ok ? 'ok' : 'err'}) — chạy tới cùng, không bị huỷ`);
    ok ? res(tag) : rej(Object.assign(new Error('search_phase_execution_exception'), { name: 'ResponseError' }));
  }, ms));
}
function fire(ctx, ok, ms, tag) {
  const p = ctx.svc.fire('es-search', act(ok, ms, tag)).then(
    (v) => log(`fire ${tag}: RESOLVE ${v}`),
    (e) => log(`fire ${tag}: REJECT message=${JSON.stringify(e.message)} code=${e.code ?? '-'} name=${e.name}`),
  );
  ctx.br();
  return p;
}
function stats(ctx, note = '') {
  const s = ctx.br().stats;
  log(`  stats${note}: fires=${s.fires} failures=${s.failures} successes=${s.successes} rejects=${s.rejects} timeouts=${s.timeouts} state=${ctx.svc.getState('es-search')} isOpen=${ctx.svc.isOpen('es-search')}`);
}

(async () => {
  console.log('opossum', require('opossum/package.json').version, 'cfg es-search =', JSON.stringify(cfg.targets['es-search']));
  { const c = fresh('S0: tuỳ chọn thực tế của breaker es-search');
    fire(c, true, 10, 'x'); await clock.tickAsync(20);
    const o = c.br().options;
    log(JSON.stringify({ timeout: o.timeout, errorThresholdPercentage: o.errorThresholdPercentage, volumeThreshold: c.br().volumeThreshold, rollingCountTimeout: o.rollingCountTimeout, rollingCountBuckets: o.rollingCountBuckets, resetTimeout: o.resetTimeout, capacity: o.capacity, abortController: o.abortController ?? null, allowWarmUp: c.br().warmUp, errorFilter: String(o.errorFilter), cache: !!o.cache, coalesce: o.coalesce, enabled: c.br().enabled, name: c.br().name }));
  }
  { const c = fresh('S1: ngưỡng volume — 4 lỗi liên tiếp chưa mở, lỗi thứ 5 mở');
    for (let i = 1; i <= 5; i++) { fire(c, false, 10, 'F' + i); await clock.tickAsync(20); stats(c); }
  }
  { const c = fresh('S2: ngưỡng 50% là so sánh NGHIÊM (>): 3/6 chưa mở, 4/7 mở');
    const seq = [true, false, true, false, true, false, false];
    for (let i = 0; i < seq.length; i++) { fire(c, seq[i], 10, (seq[i] ? 'S' : 'F') + (i + 1)); await clock.tickAsync(20); stats(c); }
  }
  { const c = fresh('S3: OPEN -> gọi bị từ chối ngay (action KHÔNG chạy), reject cộng vào fires; 30s sau tự HALF_OPEN (không cần request)');
    for (let i = 1; i <= 5; i++) { fire(c, false, 10, 'F' + i); await clock.tickAsync(20); }
    fire(c, true, 10, 'R1'); await clock.tickAsync(20); stats(c, ' sau R1');
    await clock.tickAsync(29_880 - t()); stats(c, ' @29.88s');
    await clock.tickAsync(30_200 - t()); stats(c, ' @30.2s');
    console.log('--- HALF_OPEN: 1 lượt thử; lượt thứ 2 gửi lúc lượt thử còn chạy');
    fire(c, true, 300, 'TRIAL'); await clock.tickAsync(1);
    fire(c, true, 10, 'CONCURRENT'); await clock.tickAsync(400); stats(c, ' sau trial ok');
  }
  { const c = fresh('S4: HALF_OPEN, lượt thử lỗi -> OPEN lại, hẹn giờ 30s mới (bỏ qua volume)');
    for (let i = 1; i <= 5; i++) { fire(c, false, 10, 'F' + i); await clock.tickAsync(20); }
    await clock.tickAsync(30_100 - t());
    fire(c, false, 10, 'TRIAL-ERR'); await clock.tickAsync(50); stats(c);
    await clock.tickAsync(60_200 - t()); stats(c, ' @60.2s');
  }
  { const c = fresh('S5: timeout 1500ms — caller bị reject lúc 1500, action vẫn chạy tới 2500 (không huỷ), tính là failure+timeout');
    fire(c, true, 2500, 'SLOW'); await clock.tickAsync(3000); stats(c);
  }
  { const c = fresh('S6: timeout trong HALF_OPEN -> OPEN lại');
    for (let i = 1; i <= 5; i++) { fire(c, false, 10, 'F' + i); await clock.tickAsync(20); }
    await clock.tickAsync(30_100 - t());
    fire(c, true, 2000, 'TRIAL-SLOW'); await clock.tickAsync(2100); stats(c);
  }
  for (const at of [9_990, 10_001]) { const c = fresh(`S7${at < 10000 ? 'a' : 'b'}: cửa sổ = 10 bucket x 1000ms quay theo setInterval từ lúc TẠO breaker; 1 ok @0, 3 lỗi @0.9s, lỗi thứ 4 @${at}ms`);
    fire(c, true, 5, 'CREATE@0'); await clock.tickAsync(900 - t());
    for (let i = 1; i <= 3; i++) { fire(c, false, 5, 'F' + i + '@0.9s'); await clock.tickAsync(5); }
    stats(c, ' @~0.92s');
    await clock.tickAsync(at - 5 - t()); stats(c, ` @${at - 5}ms`);
    fire(c, false, 5, 'F4@' + at); await clock.tickAsync(10); stats(c, ' sau F4');
  }
  { const c = fresh('S9: sau HALF_OPEN->CLOSED, stats KHÔNG reset: reject trong 10s gần nhất vẫn nằm ở mẫu số');
    for (let i = 1; i <= 5; i++) { fire(c, false, 10, 'F' + i); await clock.tickAsync(20); }
    await clock.tickAsync(25_000 - t());
    for (let i = 1; i <= 10; i++) { fire(c, true, 5, 'R' + i); await clock.tickAsync(100); }
    await clock.tickAsync(30_100 - t());
    fire(c, true, 10, 'TRIAL'); await clock.tickAsync(20);
    for (let i = 1; i <= 3; i++) { fire(c, false, 10, 'F-after' + i); await clock.tickAsync(20); stats(c); }
  }
  { const c = fresh('S10: đồng thời — 5 request cùng bay, cả 5 lỗi: mở ở lỗi nào?');
    const ps = []; for (let i = 1; i <= 5; i++) ps.push(fire(c, false, 100 + i, 'P' + i));
    stats(c, ' lúc cả 5 đang bay');
    await clock.tickAsync(200); stats(c);
  }
  { const c = fresh('S11: sync throw? action là async nên throw thành reject; lỗi KHÔNG phải ES (TypeError) vẫn tính failure (không errorFilter)');
    for (let i = 1; i <= 5; i++) {
      const p = c.svc.fire('es-search', async () => { throw new TypeError("Cannot read properties of undefined (reading 'productId')"); })
        .catch((e) => log(`fire T${i}: REJECT ${e.name}: ${e.message}`));
      c.br(); await p; stats(c);
    }
  }
  clock.uninstall();
})();

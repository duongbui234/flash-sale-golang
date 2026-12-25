#!/usr/bin/env node
// scripts/probe/p-trangthai-don.mjs — bảng chuyển trạng thái đơn (SP4b lát 3):
// assertTransition THẬT của Nest (order/order-state-machine.js, dist) trên mọi
// cặp trạng thái. Mỗi dòng: {"tu","sang","loi": null | <thân exception>}.
//
//   node scripts/probe/p-trangthai-don.mjs > internal/trading/order/testdata/trang-thai.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { assertTransition, ORDER_TRANSITIONS } = req(path.join(NEST_BACKEND, 'dist/modules/order/order-state-machine.js'));
const ds = Object.keys(ORDER_TRANSITIONS);
for (const tu of ds) {
  for (const sang of ds) {
    let loi = null;
    try { assertTransition(tu, sang); } catch (e) { loi = { status: e.getStatus(), ...e.getResponse() }; }
    process.stdout.write(JSON.stringify({ tu, sang, loi }) + '\n');
  }
}

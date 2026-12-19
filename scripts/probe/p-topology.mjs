#!/usr/bin/env node
// scripts/probe/p-topology.mjs
//
// SP4a Task 2 (spec §3.1 "Topology"): bảng exchange/DLX/DLQ THẬT của Nest
// là gì? Probe nạp backend/dist/modules/messaging/topology.js (bản build của
// messaging/topology.ts ở Nest 475ac71) và in nguyên hai mảng
// RABBITMQ_EXCHANGES, RABBITMQ_QUEUES dưới dạng JSON — không đổi tên trường,
// không lọc trường, để test Go thấy được mọi option Nest truyền cho
// Golevelup (một option lạ chưa port sẽ làm test đỏ).
//
// Output (stdout) là ORACLE của bảng topology trong internal/platform/mq:
// test Go đọc testdata/topology-475ac71.json (chính output này) và so với
// Exchanges/DLQs/DLQBindings. Không chép tay giá trị kỳ vọng.
//
// Chạy (từ gốc repo Go; cần backend đã build):
//   node scripts/probe/p-topology.mjs > internal/platform/mq/testdata/topology-475ac71.json
// Biến môi trường:
//   NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const backend = process.env.NEST_BACKEND || '/home/ddevtk/code/flash-sale/backend';
const require = createRequire(path.join(backend, 'package.json'));
const topo = require(path.join(backend, 'dist/modules/messaging/topology.js'));

const out = {
    nguon: 'backend/dist/modules/messaging/topology.js (Nest 475ac71)',
    RABBITMQ_EXCHANGES: topo.RABBITMQ_EXCHANGES,
    RABBITMQ_QUEUES: topo.RABBITMQ_QUEUES,
};
process.stdout.write(JSON.stringify(out, null, 2) + '\n');

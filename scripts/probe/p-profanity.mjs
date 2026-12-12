#!/usr/bin/env node
// scripts/probe/p-profanity.mjs — corpus cho bản Go của ProfanityService (lát
// 3g): chạy ProfanityService THẬT của dist (onModuleInit đọc wordlist) trên các
// chuỗi mẫu, ghi {"vao","hits","score","co"} mỗi dòng.
//   NEST_BACKEND=… node scripts/probe/p-profanity.mjs > internal/catalog/review/testdata/profanity.jsonl
'use strict';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
reqNest('reflect-metadata');
const { ProfanityService } = reqNest(path.join(NEST_BACKEND, 'dist/modules/review/services/profanity.service.js'));
const p = new ProfanityService();
p.log = { log() {} };
p.onModuleInit();

const D = 'đ', NFD = (s) => s.normalize('NFD');
const vao = [
  '', 'hàng tốt', 'đồ ngu', 'NGU', 'ngu ngốc', 'ngủ', 'nguyên', 'ngu1', '1ngu', '_ngu_', 'ngu-', 'ĐỊT', NFD('địt mẹ'),
  NFD('đần độn'), 'đần', 'thằng ngu đần', 'thằng ngu đần óc chó', 'con đĩ', 'con  đĩ', 'chó chết', 'chó  chết', 'óc chó',
  'fuck', 'FUCK!', 'fucking', 'motherfuck', 'shit.', 'ſhit', 'ſtupid idiot dumb', 'stupid idiot', 'damn crap',
  'İdiot', 'idİot', 'ıdiot', 'K', 'a\uD800ngu\uD800b', '\uD800fuck', 'ngú', 'ngu ', '😀ngu😀', 'ngu٣',
  'ngu²', 'ⅫNGU', 'x'.repeat(10) + ' ngu', 'bitch cunt asshole', 'Cặc', 'BUỒI', 'đéo', 'đụ', 'lồn', `${D}ụ`,
  'đụ', 'NGU\nNGU', 'ngu\tđần\rthằng', 'ASSHOLE', 'ass hole', 'shitshit', 'shit shit', 'Ngu Đần Thằng',
];
process.stdout.write(JSON.stringify({ _dau: { script: 'scripts/probe/p-profanity.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }) + '\n');
for (const v of vao) {
  const r = p.scan(v);
  process.stdout.write(JSON.stringify({ vao: v, hits: r.hits, score: r.score, co: r.shouldFlag }) + '\n');
}

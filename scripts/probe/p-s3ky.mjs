#!/usr/bin/env node
// scripts/probe/p-s3ky.mjs — corpus chữ ký S3 của minio-js (bản THẬT trong
// node_modules của Nest) cho hai lời gọi MinioService dùng mà KHÔNG đi mạng:
//   "put"  presignedUrl('PUT', bucket, key, expires, undefined, date)
//          (presignedPutObject — client có region nên không hỏi ?location)
//   "post" presignedPostPolicy(policy) với Date giả (new Date() = ms)
// Mỗi dòng: cấu hình client + tham số + kết quả (hay tên lỗi). Khoá
// internal/platform/storage (TestKy_KhopCorpusMinioJS).
//
// Chạy (gốc repo Go):
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-s3ky.mjs > internal/platform/storage/testdata/ky.jsonl
'use strict';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const Minio = req('minio');
const DateThat = Date;

const CLIENT = [
  { endPoint: 'localhost', port: 9000, useSSL: false },
  { endPoint: 'MinIO.Local', port: 9000, useSSL: false },
  { endPoint: '127.0.0.1', port: 80, useSSL: false },
  { endPoint: 'minio', port: 443, useSSL: false },
  { endPoint: 's3.example.vn', port: 443, useSSL: true },
  { endPoint: 's3.example.vn', port: 80, useSSL: true },
  { endPoint: 's3.example.vn', port: 9443, useSSL: true },
  { endPoint: '::1', port: 9000, useSSL: false },
];
const KHOA = [
  ['rootadmin', 'rootpassword'],
  ['AK/X+=', 'sk with space/+='],
  ['ĐK', 'bí mật'],
];
const REGION = ['us-east-1', 'ap-southeast-1'];
const BUCKET = ['flashsale', 'b.with.dot'];
const UUID = '0a000000-0000-4000-8000-000000000001';
const DUOI = ['png', 'jpg', 'bin', 'tar.gz', 'a b', 'a+b', "x!'()*", '~-_.', 'a%20b', '%', 'a#b', 'a?b=c&d',
  'đ', 'Ảnh', '😀', 'a/b', 'a//b', ' ', '\u0001', '\n', '\t', 'q"q', 'b\\s', '<x>', '�', 'a;b,c:d@e$f',
  '[x]{y}|^`', ' ', ''];
const KEY = [];
for (const d of DUOI) KEY.push(`2026/12/12/${UUID}.${d}`);
KEY.push('2026/01/02/' + 'x'.repeat(1013)); // dài đúng 1024
KEY.push('2026/01/02/' + 'x'.repeat(1014)); // 1025 ⇒ lỗi tên
KEY.push('2026/01/02/' + '😀'.repeat(507)); // 11 + 1014 đơn vị UTF-16 ⇒ lỗi
KEY.push('');
const MS = [Date.UTC(2026, 11, 12, 15, 4, 5, 678), Date.UTC(2026, 0, 1, 0, 0, 0, 0), Date.UTC(2030, 1, 28, 23, 59, 59, 999)];
const MIME = ['image/png', 'video/mp4', 'image/jpeg'];
const MAX = [1048576, 52428800];

function giaDate(ms) {
  globalThis.Date = new Proxy(DateThat, {
    construct(dich, a, moi) {
      return Reflect.construct(dich, a.length === 0 ? [ms] : a, moi);
    },
    get(dich, k, nhan) {
      return k === 'now' ? () => ms : Reflect.get(dich, k, nhan);
    },
  });
}

const out = [];
let i = 0;
for (const c of CLIENT) {
  for (const [accessKey, secretKey] of KHOA) {
    for (const region of REGION) {
      const cl = new Minio.Client({ ...c, accessKey, secretKey, region });
      for (const bucket of BUCKET) {
        for (const key of KEY) {
          // Chọn tập con tất định để corpus vừa phải nhưng mọi trục đều phủ.
          i++;
          const dai = key.length >= 1000;
          if (dai && !(c === CLIENT[0] && accessKey === 'rootadmin')) continue;
          if (!dai && key !== '' && i % 7 !== 0 && !(bucket === 'flashsale' && region === 'us-east-1' && accessKey === 'rootadmin')) continue;
          const ms = MS[i % MS.length];
          const expires = [300, 1, 604800][i % 3];
          const dong = { kind: 'put', ...c, accessKey, secretKey, region, bucket, key, expires, ms };
          try {
            // presignedPutObject kiểm tên object rồi gọi presignedUrl (không
            // nhận ngày): gọi nó để lấy đúng lỗi, rồi ký lại với ngày cố định.
            await cl.presignedPutObject(bucket, key, expires);
            dong.kq = await cl.presignedUrl('PUT', bucket, key, expires, undefined, new DateThat(ms));
          } catch (e) {
            dong.loi = e.constructor.name;
          }
          out.push(dong);

          const mime = MIME[i % MIME.length];
          const max = MAX[i % MAX.length];
          const dp = { kind: 'post', ...c, accessKey, secretKey, region, bucket, key, ms, mime, min: 1, max, expMs: ms + 300000 };
          try {
            const p = cl.newPostPolicy();
            p.setBucket(bucket);
            p.setKey(key);
            p.setExpires(new DateThat(ms + 300000));
            p.setContentLengthRange(1, max);
            p.setContentType(mime);
            giaDate(ms);
            try {
              const { postURL, formData } = await cl.presignedPostPolicy(p);
              dp.kq = { postURL, formData: Object.entries(formData) };
            } finally {
              globalThis.Date = DateThat;
            }
          } catch (e) {
            dp.loi = e.constructor.name;
          }
          out.push(dp);
        }
      }
    }
  }
}
process.stdout.write(out.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.error(`p-s3ky: ${out.length} dòng`);

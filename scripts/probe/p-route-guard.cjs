#!/usr/bin/env node
// scripts/probe/p-route-guard.cjs
//
// SP2 lát 2c, Task 2(a) (spec SP2 §13.1 M5, §13.4.1; hợp đồng 2c §2 Task 2(a)):
// bảng route ↔ guard của NestJS, đọc từ CHÍNH backend/dist bằng DependenciesScanner
// của @nestjs/core 11.2.10 trên AppModule thật — không dựng provider, không
// bootstrap app, không đọc tay. Dựng từ KS2 bang-chung/authz/trich-route-guard.cjs
// (cột của bảng) và addendum bang-chung/k2c-thu-tu-guard.cjs (scanner, thứ tự
// APP_GUARD).
//
// Ghi (cờ --ra <thư mục>, một lần chạy ghi cả hai; file sinh bằng máy, tất định):
//   <thư mục>/nest-route-guards.json = {"_dau":{…},"routes":[{controller, handler,
//     method, path, public, csrfExempt, guards, permissions, ownership, roles,
//     rateLimit, tokenBucket, featureFlag}…]} — mỗi route một dòng, theo thứ tự
//     scanner (module theo container.getModules(), controller theo module,
//     method theo MetadataScanner.getAllMethodNames — đúng thứ tự RouterExplorer
//     của Nest đăng ký route); path dạng Express ("/api/v1/auth/:userId/anonymize").
//   <thư mục>/nest-app-guards.json = {"_dau":{…},"appGuards":[…]} — thứ tự APP_GUARD
//     của scanner.applicationProvidersApplyMap (thứ tự Nest chạy guard toàn cục).
// Cột đọc metadata như guard của Nest đọc: public (JwtAuthGuard), csrfExempt
// (CsrfGuard), permissions (PoliciesGuard), ownership (OwnershipGuard), rateLimit
// (RateLimitGuard), tokenBucket (TokenBucketGuard; tb:skip ⇒ null) đều
// getAllAndOverride([handler, class]); featureFlag chỉ handler (FeatureFlagGuard);
// roles getAllAndOverride như KS2; guards = guard cấp class rồi cấp method.
//
// AN TOÀN (chốt exit 2 trước mọi I/O mạng):
//   - env GIẢ: xoá toàn bộ process.env rồi đặt giá trị giả đủ cho Joi của
//     ConfigModule (Postgres, Redis, MinIO trỏ 127.0.0.1:9; JWT "gia"); KHÔNG đọc
//     backend/.env — process.chdir vào một thư mục tạm rỗng trước khi nạp
//     AppModule (envFilePath của Nest là đường dẫn tương đối);
//   - mọi net.Socket.prototype.connect bị CHẶN và ĐẾM; xong in stderr
//     "p-route-guard: net.connect = <n>"; n > 0 ⇒ exit 2, không ghi file nào.
//
// Chạy (gốc repo Go; Node v24.15.0; backend đã build):
//   node scripts/probe/p-route-guard.cjs --ra test/contract/testdata
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

const fs = require('node:fs');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const { createRequire } = require('node:module');

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-route-guard: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(2);
}

const ts = process.argv.slice(2);
const iRa = ts.indexOf('--ra');
if (iRa < 0 || !ts[iRa + 1] || ts.length !== 2) {
  console.error('dùng: p-route-guard.cjs --ra <thư mục>');
  process.exit(2);
}
// Đường dẫn ra tính theo thư mục gọi, trước khi chdir.
const THU_MUC_RA = path.resolve(ts[iRa + 1]);
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';

// env giả: không giữ biến nào của môi trường gọi (secret, DATABASE_URL thật…).
for (const k of Object.keys(process.env)) delete process.env[k];
Object.assign(process.env, {
  NODE_ENV: 'development',
  DATABASE_URL: 'postgresql://gia:gia@127.0.0.1:9/gia',
  DIRECT_URL: 'postgresql://gia:gia@127.0.0.1:9/gia',
  REDIS_HOST: '127.0.0.1',
  REDIS_PORT: '9',
  MINIO_ENDPOINT: '127.0.0.1',
  MINIO_PORT: '9',
  MINIO_ACCESS_KEY: 'gia',
  MINIO_SECRET_KEY: 'gia',
  MINIO_BUCKET: 'gia',
  JWT_SECRET: 'gia',
  JWT_REFRESH_SECRET: 'gia',
});

// Chặn và đếm mọi kết nối mạng (net.connect, net.createConnection, tls.connect,
// http.request đều đi qua net.Socket.prototype.connect).
let soKetNoi = 0;
net.Socket.prototype.connect = function () {
  soKetNoi++;
  this.destroy();
  return this;
};

// Thư mục làm việc tạm rỗng: dotenv của ConfigModule không thấy .env nào.
const THU_MUC_GOC = process.cwd();
const thuMucTam = fs.mkdtempSync(path.join(os.tmpdir(), 'p-route-guard-'));
process.chdir(thuMucTam);

const DAU = { node: NODE_CAN, script: 'scripts/probe/p-route-guard.cjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' };
const METHOD = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH', 'ALL', 'OPTIONS', 'HEAD', 'SEARCH'];

async function main() {
  const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
  req('reflect-metadata');
  const { AppModule } = req(path.join(NEST_BACKEND, 'dist', 'app.module.js'));
  const { NestContainer } = req('@nestjs/core/injector/container');
  const { DependenciesScanner } = req('@nestjs/core/scanner');
  const { MetadataScanner } = req('@nestjs/core/metadata-scanner');
  const { PathsExplorer } = req('@nestjs/core/router/paths-explorer');
  const { NoopGraphInspector } = req('@nestjs/core/inspector/noop-graph-inspector');
  const { ApplicationConfig } = req('@nestjs/core/application-config');
  const { APP_GUARD } = req('@nestjs/core');
  const C = req('@nestjs/common/constants');
  const phienBan = req('@nestjs/core/package.json').version;
  if (phienBan !== '11.2.10') throw new Error(`@nestjs/core ${phienBan}, cần 11.2.10`);

  const cfg = new ApplicationConfig();
  const container = new NestContainer(cfg);
  const scanner = new DependenciesScanner(container, new MetadataScanner(), NoopGraphInspector, cfg);
  await scanner.scan(AppModule);

  const appGuards = [];
  for (const e of scanner.applicationProvidersApplyMap) {
    if (e.type !== APP_GUARD) continue;
    const mod = container.getModules().get(e.moduleKey);
    const w = mod.providers.get(e.providerKey) ?? mod.injectables.get(e.providerKey);
    appGuards.push(w.metatype.name);
  }

  const meta = (k, t) => Reflect.getMetadata(k, t);
  const ghiDe = (k, h, cls) => {
    const v = meta(k, h);
    return v !== undefined ? v : meta(k, cls);
  };
  const ten = (ds) => (ds ?? []).map((g) => (typeof g === 'function' ? g.name : g?.constructor?.name ?? String(g)));
  const noi = (...phan) => {
    const p = ('/api/v1/' + phan.filter((x) => x && x !== '/').join('/')).replace(/\/+/g, '/');
    return p.length > 1 && p.endsWith('/') ? p.slice(0, -1) : p;
  };
  const paths = new PathsExplorer(new MetadataScanner());
  const routes = [];
  for (const mod of container.getModules().values()) {
    for (const w of mod.controllers.values()) {
      const cls = w.metatype;
      const duongCls = meta(C.PATH_METADATA, cls);
      const dsCls = Array.isArray(duongCls) ? duongCls : [duongCls];
      const guardCls = ten(meta(C.GUARDS_METADATA, cls));
      for (const r of paths.scanForPaths(cls.prototype, cls.prototype)) {
        const h = cls.prototype[r.methodName];
        const tbBo = ghiDe('tb:skip', h, cls);
        for (const pc of dsCls) {
          for (const pm of r.path) {
            routes.push({
              controller: cls.name,
              handler: r.methodName,
              method: METHOD[r.requestMethod],
              path: noi(pc, pm),
              public: !!ghiDe('isPublic', h, cls),
              csrfExempt: !!ghiDe('csrf_exempt', h, cls),
              guards: [...guardCls, ...ten(meta(C.GUARDS_METADATA, h))],
              permissions: ghiDe('require_permissions', h, cls) ?? null,
              ownership: ghiDe('resourceType', h, cls) ?? null,
              roles: ghiDe('roles', h, cls) ?? null,
              rateLimit: ghiDe('rate_limit_config', h, cls) ?? null,
              tokenBucket: tbBo ? null : (ghiDe('tb:options', h, cls) ?? null),
              featureFlag: meta('feature_flag', h) ?? null,
            });
          }
        }
      }
    }
  }

  // Chốt: không kết nối nào được phép (kể cả đã bị chặn).
  console.error(`p-route-guard: net.connect = ${soKetNoi}`);
  if (soKetNoi > 0) {
    console.error('p-route-guard: có kết nối mạng lúc quét — không ghi file');
    return 2;
  }
  const fileRoute = path.join(THU_MUC_RA, 'nest-route-guards.json');
  const fileApp = path.join(THU_MUC_RA, 'nest-app-guards.json');
  const vanBanRoute =
    `{"_dau":${JSON.stringify(DAU)},"routes":[\n` + routes.map((r) => JSON.stringify(r)).join(',\n') + '\n]}\n';
  const vanBanApp = JSON.stringify({ _dau: DAU, appGuards }) + '\n';
  fs.writeFileSync(fileRoute, vanBanRoute);
  fs.writeFileSync(fileApp, vanBanApp);
  console.error(`p-route-guard: ${routes.length} route, ${appGuards.length} APP_GUARD (@nestjs/core ${phienBan})`);
  return 0;
}

main()
  .then(
    (ma) => ma,
    (e) => {
      console.error('LỖI', e && e.stack ? e.stack.split('\n').slice(0, 8).join('\n') : e);
      return 1;
    },
  )
  .then((ma) => {
    process.chdir(THU_MUC_GOC);
    // Logger winston của dist tạo logs/ trong thư mục làm việc lúc nạp: xoá cả thư
    // mục tạm do chính probe tạo (mkdtemp ở trên).
    fs.rmSync(thuMucTam, { recursive: true, force: true });
    // Module của dist có thể giữ hẹn giờ: thoát ngay.
    process.exit(ma);
  });

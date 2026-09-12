// spike/engineio/client_notifications.js — THROWAWAY SPIKE CODE.
// Mô phỏng đúng useNotificationSocket.ts: namespace /notifications, KHÔNG chỉ định
// transports → socket.io-client dùng mặc định = HTTP long-polling trước, rồi upgrade
// lên websocket. Đây là đường KHÓ.
const { io } = require('/home/ddevtk/code/flash-sale/frontend/node_modules/socket.io-client');

const URL = process.env.SPIKE_URL || 'http://localhost:8300';
const t0 = Date.now();
const ms = () => String(Date.now() - t0).padStart(5, ' ');

// SPIKE_TRANSPORTS=polling → tắt upgrade, ép traffic đi hoàn toàn bằng long-polling.
const opts = { auth: { token: 'probe-token' }, reconnection: false };
if (process.env.SPIKE_TRANSPORTS) opts.transports = process.env.SPIKE_TRANSPORTS.split(',');
const s = io(`${URL}/notifications`, opts);

s.io.on('open', () => {
    const eng = s.io.engine;
    console.log(`[${ms()}ms] engine open, transport=${eng.transport.name} sid=${eng.id} upgrades=${JSON.stringify(eng._upgrades)}`);
    eng.on('packet', (p) => console.log(`[${ms()}ms] [eio <-] ${p.type} ${p.data === undefined ? '' : String(p.data).slice(0, 140)}`));
    eng.on('packetCreate', (p) => console.log(`[${ms()}ms] [eio ->] ${p.type} ${p.data === undefined ? '' : String(p.data).slice(0, 140)}`));
    eng.on('upgrading', (t) => console.log(`[${ms()}ms] UPGRADING -> ${t.name}`));
    eng.on('upgrade', (t) => console.log(`[${ms()}ms] UPGRADED  -> ${t.name}`));
    eng.on('upgradeError', (e) => console.log(`[${ms()}ms] UPGRADE ERROR ${e.message}`));
});

s.on('connect', () => {
    console.log(`[${ms()}ms] POLLING CONNECT OK, id=${s.id}, transport=${s.io.engine.transport.name}`);
    s.emit('ping_probe', { hello: 'world' });
});
s.on('notification:new', (n) => console.log(`[${ms()}ms] notification:new`, n));
s.on('connect_error', (e) => { console.log(`[${ms()}ms] FAIL connect_error: ${e.message}`); process.exit(1); });
s.on('disconnect', (r) => console.log(`[${ms()}ms] disconnect: ${r}`));

const RUN_MS = Number(process.env.SPIKE_RUN_MS || 8000);
setTimeout(() => {
    const t = s.io.engine && s.io.engine.transport && s.io.engine.transport.name;
    // Chụp trạng thái TRƯỚC khi close() — close() set connected=false, nếu đọc
    // sau thì exit code luôn là 1 dù test đã đạt.
    const wasConnected = s.connected;
    const want = process.env.SPIKE_TRANSPORTS ? process.env.SPIKE_TRANSPORTS.split(',')[0] : 'websocket';
    const ok = wasConnected && t === want;
    console.log(`[${ms()}ms] END connected=${wasConnected} transport=${t} PASS=${ok}`);
    s.close();
    process.exit(ok ? 0 : 1);
}, RUN_MS);

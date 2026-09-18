// spike/engineio/raw_wire.js — THROWAWAY SPIKE CODE.
// Bắt VERBATIM từng frame Engine.IO trên dây, kể cả frame OPEN (mà socket.io-client
// nuốt mất trước khi ta gắn listener được). Dùng `ws` lấy từ node_modules của
// frontend — chính là thư viện mà engine.io-client dùng ở môi trường node.
//
// Dùng để so sánh server Go (:8300) với server NestJS thật (:8100) frame-by-frame.
//   node raw_wire.js ws://localhost:8300 /flash-sale
//   node raw_wire.js ws://localhost:8100 /flash-sale
const WebSocket = require('/home/ddevtk/code/flash-sale/node_modules/.pnpm/ws@8.18.3/node_modules/ws');

const base = process.argv[2] || 'ws://localhost:8300';
const ns = process.argv[3] || '/flash-sale';
const runMs = Number(process.env.RAW_RUN_MS || 5000);

const url = `${base}/socket.io/?EIO=4&transport=websocket`;
console.log('DIAL', url, 'ns=', ns);
const ws = new WebSocket(url);
const t0 = Date.now();
const ms = () => String(Date.now() - t0).padStart(5, ' ');

ws.on('open', () => {
    console.log(`[${ms()}ms] TCP/WS OPEN`);
    // Socket.IO CONNECT kèm auth, đúng như socket.io-client sinh ra.
    const f = `40${ns},{"token":"probe-token"}`;
    console.log(`[${ms()}ms] -> ${JSON.stringify(f)}`);
    ws.send(f);
    setTimeout(() => {
        const e = `42${ns},["subscribe_campaign",{"campaignId":"probe"}]`;
        console.log(`[${ms()}ms] -> ${JSON.stringify(e)}`);
        ws.send(e);
    }, 200);
});
ws.on('message', (d) => {
    const s = d.toString();
    console.log(`[${ms()}ms] <- ${JSON.stringify(s)}`);
    if (s === '2') {
        console.log(`[${ms()}ms] -> ${JSON.stringify('3')}  (PONG)`);
        ws.send('3');
    }
});
ws.on('close', (c, r) => console.log(`[${ms()}ms] CLOSE code=${c} reason=${r}`));
ws.on('error', (e) => console.log(`[${ms()}ms] ERROR ${e.message}`));
setTimeout(() => { try { ws.close(); } catch {} process.exit(0); }, runMs);

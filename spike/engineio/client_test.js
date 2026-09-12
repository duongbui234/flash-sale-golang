// spike/engineio/client_test.js — THROWAWAY SPIKE CODE.
// Chạy bằng node, dùng socket.io-client ĐÃ CÀI trong frontend — không cài bản khác,
// vì mục đích là verify đúng phiên bản client mà FE dùng.
//
// Mô phỏng đúng cách SocketProvider.tsx kết nối: namespace /flash-sale,
// transports: ['websocket'], auth: { token }.
const { io } = require('/home/ddevtk/code/flash-sale/frontend/node_modules/socket.io-client');

const URL = process.env.SPIKE_URL || 'http://localhost:8300';
const results = {
    clientVersion: require('/home/ddevtk/code/flash-sale/frontend/node_modules/socket.io-client/package.json').version,
    handshakeOpen: null,   // nội dung frame Engine.IO OPEN server gửi
    connected: false,      // Socket.IO CONNECT tới namespace thành công
    socketId: null,
    gotStockUpdate: false,
    gotQueuePosition: false,
    serverPings: 0,        // số PING server gửi (Engine.IO v4: server chủ động)
    clientPongs: 0,        // số PONG client trả
    ackOk: false,
    ackPayload: null,
    errors: [],
};

const sock = io(`${URL}/flash-sale`, {
    transports: ['websocket'],
    auth: { token: 'probe-token' },
    reconnection: false,
});

// Soi thẳng vào tầng Engine.IO để chứng minh handshake + keepalive, không chỉ tin
// vào sự kiện cấp cao 'connect'.
sock.io.on('open', () => {
    const eng = sock.io.engine;
    results.handshakeOpen = {
        sid: eng.id,
        transport: eng.transport.name,
        pingInterval: eng._pingInterval,
        pingTimeout: eng._pingTimeout,
        upgrades: eng._upgrades,
    };
    eng.on('packet', (p) => {
        console.log('[eio <-]', p.type, p.data === undefined ? '' : String(p.data).slice(0, 120));
        if (p.type === 'ping') results.serverPings++;
    });
    eng.on('packetCreate', (p) => {
        console.log('[eio ->]', p.type, p.data === undefined ? '' : String(p.data).slice(0, 120));
        if (p.type === 'pong') results.clientPongs++;
    });
});

sock.on('connect', () => {
    results.connected = true;
    results.socketId = sock.id;
    console.log('connect OK, id =', sock.id);

    // client → server event (server sẽ log lại)
    sock.emit('subscribe_campaign', { campaignId: 'probe' });

    // ack round-trip: emit kèm callback
    sock.emit('unsubscribe_campaign', { campaignId: 'probe' }, (reply) => {
        results.ackOk = true;
        results.ackPayload = reply;
        console.log('ACK round-trip OK:', JSON.stringify(reply));
    });
});

sock.on('connect_error', (e) => {
    results.errors.push('connect_error: ' + e.message);
    console.log('connect_error:', e.message);
});
sock.on('disconnect', (r) => console.log('disconnect:', r));

sock.on('stock_update', (p) => { results.gotStockUpdate = true; console.log('stock_update:', p); });
sock.on('queue_position', (p) => { results.gotQueuePosition = true; console.log('queue_position:', p); });

const RUN_MS = Number(process.env.SPIKE_RUN_MS || 6000);
setTimeout(() => {
    console.log('\n=== KẾT QUẢ SPIKE (websocket-only, /flash-sale) ===');
    console.log(JSON.stringify(results, null, 2));
    const ok = results.connected
        && results.gotStockUpdate
        && results.gotQueuePosition
        && results.ackOk
        && results.serverPings > 0
        && results.clientPongs > 0;
    console.log('PASS =', ok);
    sock.close();
    process.exit(ok ? 0 : 1);
}, RUN_MS);

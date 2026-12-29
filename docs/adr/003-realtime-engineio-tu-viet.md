# ADR-003: Tự viết lớp Engine.IO/Socket.IO bằng Go — kết quả probe P2

## Bối cảnh

Ràng buộc **R1** của dự án: `frontend/` **không sửa một dòng**. Frontend nói
chuyện realtime qua `socket.io-client` trên hai namespace, và Socket.IO
**không phải** WebSocket thuần — nó là hai tầng protocol chồng lên nhau:

- **Engine.IO v4** (tầng dưới): handshake, đóng gói packet, ping/pong keepalive,
  hai transport (HTTP long-polling và WebSocket) cùng cơ chế upgrade giữa chúng.
- **Socket.IO v5** (tầng trên): namespace, ack/callback, room, binary.

Quyết định **D4** đã chốt: **tự viết** lớp này bằng Go, loại bỏ ba phương án
thay thế (dùng thư viện Go Socket.IO; giữ NestJS làm gateway realtime; sửa FE
sang WebSocket thuần). **R5** ghi rõ đây là sub-project rủi ro cao nhất và cần
spike sớm. Probe P2 này là **probe duy nhất trong toàn bộ kế hoạch có quyền đảo
một quyết định đã chốt**.

### Hai namespace, hai độ khó khác hẳn nhau

| Namespace | File frontend | Cấu hình transport | Độ khó |
|---|---|---|---|
| `/flash-sale` | `frontend/src/modules/realtime/context/SocketProvider.tsx:51-58` | `transports: ['websocket']` → **không polling, không upgrade** | dễ |
| `/notifications` | `frontend/src/modules/notifications/hooks/useNotificationSocket.ts:25` | **mặc định** → long-polling trước, rồi upgrade lên WebSocket | khó |

Cả hai auth bằng `auth: { token }`. Event đang dùng: `subscribe_campaign`,
`unsubscribe_campaign` (client→server); `queue_position`, `stock_update`,
`order_result`, `checkout_ready`, `campaign_ended` (server→client,
`/flash-sale`); `notification:new`, `notification:read`,
`notification:unread-count` (server→client, `/notifications`). Room đặt tên
`campaign:{campaignId}` và `user:{userId}`.

### Phiên bản client thật phải khớp

Không được verify bằng một bản `socket.io-client` tự cài — phải dùng **đúng bản
frontend đang ship**, vì revision protocol nằm trong các package con:

```
socket.io-client   4.8.3   (/home/ddevtk/code/flash-sale/node_modules/.pnpm/socket.io-client@4.8.3)
engine.io-client   6.6.4
socket.io-parser   4.2.6   → exports.protocol = 5   (Socket.IO protocol v5)
engine.io-parser   5.2.3   → exports.protocol = 4   (Engine.IO  protocol v4)
```

Trích verbatim (đã grep trong chính `node_modules` của frontend):

```
/.../socket.io-parser/build/cjs/index.js:26:exports.protocol = 5;
/.../engine.io-parser/build/cjs/index.js:164:exports.protocol = 4;
/.../engine.io-client/build/cjs/socket.js:173:        query.EIO = engine_io_parser_1.protocol;
```

Nghĩa là server Go phải nói **EIO=4 + Socket.IO v5**, đúng cặp mà server NestJS
hiện tại (`socket.io@^4.8.3`) đang nói.

## Phương pháp

Viết **hai** server spike Go (code vứt đi, nằm trong `spike/`, không bao giờ
import vào `internal/` hay `cmd/`), rồi bắn **chính `socket.io-client` của
frontend** vào:

| Artifact | Vai trò |
|---|---|
| `spike/engineio/main.go` | Server tối thiểu, **CHỈ** transport `websocket` (đường `/flash-sale`). 263 dòng (198 dòng code thuần). |
| `spike/engineio-poll/main.go` | Mở rộng: thêm **HTTP long-polling + transport upgrade** (đường `/notifications`). 461 dòng (374 dòng code thuần). |
| `spike/engineio/client_test.js` | Client `/flash-sale`, mô phỏng đúng `SocketProvider.tsx`. |
| `spike/engineio/client_notifications.js` | Client `/notifications`, mô phỏng đúng `useNotificationSocket.ts`. |
| `spike/engineio/raw_wire.js` | Bắt **verbatim** từng frame trên dây bằng `ws` thô — để so sánh server Go với server NestJS thật. |

Thư viện Go duy nhất được dùng: `github.com/coder/websocket v1.8.15` — chỉ cho
tầng WebSocket **thô** (RFC 6455). Không có một dòng thư viện Socket.IO nào; toàn
bộ Engine.IO/Socket.IO là tự viết.

**Oracle:** server NestJS thật đang chạy ở `:8100` được dùng làm chuẩn đối chiếu
frame-by-frame. Spike nghe ở `:8300`, không đụng tới `:8100`.

Không có một dòng nào dưới `frontend/` bị sửa (xác nhận ở cuối tài liệu).

## Bằng chứng (chạy thật, 2026-09-12)

### B1 — `/flash-sale` websocket-only: ĐẠT

Lệnh: `go run ./spike/engineio` rồi `node spike/engineio/client_test.js`.

```
[eio <-] message 0/flash-sale,{"sid":"spike-sid-1-nsp"}
connect OK, id = spike-sid-1-nsp
[eio ->] message 2/flash-sale,["subscribe_campaign",{"campaignId":"probe"}]
[eio ->] message 2/flash-sale,0["unsubscribe_campaign",{"campaignId":"probe"}]
[eio <-] message 3/flash-sale,0[{"ok":true,"echo":["unsubscribe_campaign",{"campaignId":"probe"}]}]
ACK round-trip OK: {"ok":true,"echo":["unsubscribe_campaign",{"campaignId":"probe"}]}
[eio <-] message 2/flash-sale,["stock_update",{"skuId":"probe","remaining":42}]
stock_update: { skuId: 'probe', remaining: 42 }
[eio <-] message 2/flash-sale,["queue_position",{"position":7,"campaignId":"probe"}]
queue_position: { position: 7, campaignId: 'probe' }
[eio <-] ping 
[eio ->] pong 
[eio <-] ping 
[eio ->] pong 
[eio <-] ping 
[eio ->] pong 

=== KẾT QUẢ SPIKE (websocket-only, /flash-sale) ===
{
  "clientVersion": "4.8.3",
  "handshakeOpen": {
    "sid": "spike-sid-1",
    "transport": "websocket",
    "pingInterval": 1500,
    "pingTimeout": 20000,
    "upgrades": []
  },
  "connected": true,
  "socketId": "spike-sid-1-nsp",
  "gotStockUpdate": true,
  "gotQueuePosition": true,
  "serverPings": 3,
  "clientPongs": 3,
  "ackOk": true,
  "ackPayload": {
    "ok": true,
    "echo": [
      "unsubscribe_campaign",
      {
        "campaignId": "probe"
      }
    ]
  },
  "errors": []
}
PASS = true
[eio ->] message 1/flash-sale,
disconnect: io client disconnect
```

Cùng phiên đó, log **phía server Go** — đây mới là bằng chứng cho việc server
thực sự *nhận* được event của client, chứ không chỉ client nghĩ là đã gửi:

```
2026/09/12 14:28:03 spike engine.io (websocket-only) listening :8300 pingInterval=1500ms
2026/09/12 14:28:04 -> "0{\"sid\":\"spike-sid-1\",\"upgrades\":[],\"pingInterval\":1500,\"pingTimeout\":20000,\"maxPayload\":1000000}"
2026/09/12 14:28:04 <- "40/flash-sale,{\"token\":\"probe-token\"}"
2026/09/12 14:28:04    CONNECT namespace=/flash-sale auth={"token":"probe-token"}
2026/09/12 14:28:04 -> "40/flash-sale,{\"sid\":\"spike-sid-1-nsp\"}"
2026/09/12 14:28:04 <- "42/flash-sale,[\"subscribe_campaign\",{\"campaignId\":\"probe\"}]"
2026/09/12 14:28:04    EVENT ns=/flash-sale ackID=-1 payload=["subscribe_campaign",{"campaignId":"probe"}]
2026/09/12 14:28:04 <- "42/flash-sale,0[\"unsubscribe_campaign\",{\"campaignId\":\"probe\"}]"
2026/09/12 14:28:04    EVENT ns=/flash-sale ackID=0 payload=["unsubscribe_campaign",{"campaignId":"probe"}]
2026/09/12 14:28:04 -> "43/flash-sale,0[{\"ok\":true,\"echo\":[\"unsubscribe_campaign\",{\"campaignId\":\"probe\"}]}]"
2026/09/12 14:28:04 -> "42/flash-sale,[\"stock_update\",{\"skuId\":\"probe\",\"remaining\":42}]"
2026/09/12 14:28:04 -> "42/flash-sale,[\"queue_position\",{\"position\":7,\"campaignId\":\"probe\"}]"
2026/09/12 14:28:05 -> "2"
2026/09/12 14:28:05 <- "3"
2026/09/12 14:28:05    keepalive: nhận PONG từ client
2026/09/12 14:28:07 -> "2"
2026/09/12 14:28:07 <- "3"
2026/09/12 14:28:07    keepalive: nhận PONG từ client
2026/09/12 14:28:08 -> "2"
2026/09/12 14:28:08 <- "3"
2026/09/12 14:28:08    keepalive: nhận PONG từ client
2026/09/12 14:28:10 <- "41/flash-sale,"
2026/09/12 14:28:10    DISCONNECT ns=/flash-sale
2026/09/12 14:28:10 -> "2"
2026/09/12 14:28:10 read: failed to get reader: failed to read frame header: read tcp 127.0.0.1:8300->127.0.0.1:34354: read: connection reset by peer
2026/09/12 14:28:10 !! từ chối transport="polling" (spike chỉ làm websocket) url=/socket.io/?EIO=4&transport=polling&t=2chulndh
```

(Dòng cuối cùng của log — `!! từ chối transport="polling"` — thuộc về B4 phía
dưới: cùng một tiến trình server phục vụ cả hai lần chạy nên log nằm chung file.)

`PASS = true`, exit code `0`. Sáu điểm verify đều xanh trong **một** lần chạy:

| Điểm verify | Bằng chứng |
|---|---|
| Handshake Engine.IO | `handshakeOpen` đọc được `sid`/`pingInterval`/`pingTimeout`/`upgrades` từ packet OPEN; server log dòng `-> "0{...}"` |
| Namespace CONNECT | `connect OK, id = spike-sid-1-nsp`; server log `CONNECT namespace=/flash-sale auth={"token":"probe-token"}` — payload `auth` tới nơi nguyên vẹn |
| Server→client event | `stock_update: { skuId: 'probe', remaining: 42 }`, `queue_position: {...}` |
| Client→server event | server log `EVENT ns=/flash-sale ackID=-1 payload=["subscribe_campaign",{"campaignId":"probe"}]` |
| Ping/pong keepalive | `serverPings: 3`, `clientPongs: 3`; server log ba cặp `-> "2"` / `<- "3"` |
| Ack round-trip | `ackOk: true`; server log `-> "43/flash-sale,0[...]"` đáp lại `<- "42/flash-sale,0[...]"` |

### B2 — Đối chiếu frame-by-frame với NestJS thật

Cùng một script `raw_wire.js` bắn vào hai server. **Trên: spike Go (:8300).
Dưới: NestJS thật (:8100).**

```
DIAL ws://localhost:8300/socket.io/?EIO=4&transport=websocket ns= /flash-sale
[    3ms] TCP/WS OPEN
[    3ms] -> "40/flash-sale,{\"token\":\"probe-token\"}"
[    4ms] <- "0{\"sid\":\"spike-sid-2\",\"upgrades\":[],\"pingInterval\":1500,\"pingTimeout\":20000,\"maxPayload\":1000000}"
[    4ms] <- "40/flash-sale,{\"sid\":\"spike-sid-2-nsp\"}"
[  204ms] -> "42/flash-sale,[\"subscribe_campaign\",{\"campaignId\":\"probe\"}]"
[  304ms] <- "42/flash-sale,[\"stock_update\",{\"skuId\":\"probe\",\"remaining\":42}]"
[  505ms] <- "42/flash-sale,[\"queue_position\",{\"position\":7,\"campaignId\":\"probe\"}]"
[ 1507ms] <- "2"
[ 1507ms] -> "3"  (PONG)
[ 3009ms] <- "2"
[ 3009ms] -> "3"  (PONG)
```

```
DIAL ws://localhost:8100/socket.io/?EIO=4&transport=websocket ns= /flash-sale
[    3ms] TCP/WS OPEN
[    3ms] -> "40/flash-sale,{\"token\":\"probe-token\"}"
[    4ms] <- "0{\"sid\":\"DNlIWaxcpTmZfncjAAAB\",\"upgrades\":[],\"pingInterval\":25000,\"pingTimeout\":20000,\"maxPayload\":1000000}"
[    5ms] <- "40/flash-sale,{\"sid\":\"psO0qyVLCJ6P4NtRAAAC\"}"
[    7ms] <- "41/flash-sale,"
[  205ms] -> "42/flash-sale,[\"subscribe_campaign\",{\"campaignId\":\"probe\"}]"
[  213ms] CLOSE code=1005 reason=
```

Wire format **trùng khớp hoàn toàn** về hình dạng: packet OPEN `0{...}` với
đúng 5 field (`sid`, `upgrades`, `pingInterval`, `pingTimeout`, `maxPayload`),
CONNECT trả về `40<ns>,{"sid":"..."}`, event là `42<ns>,["tên",payload]`.

Hai khác biệt, cả hai đều đã hiểu rõ:

1. `pingInterval` spike để 1500ms (cố ý, để quan sát nhiều chu kỳ keepalive trong
   một lần chạy ngắn); NestJS dùng 25000ms — giá trị là tham số, không phải protocol.
2. NestJS gửi thêm `41/flash-sale,` (DISCONNECT) ngay sau CONNECT, vì token
   `"probe-token"` không phải JWT hợp lệ. **Đây là một chi tiết contract quan
   trọng đo được:** khi auth fail, NestJS **không** dùng packet `44`
   (CONNECT_ERROR) — nó **nhận CONNECT rồi disconnect** (`40` rồi `41`). Bản Go
   phải bắt chước đúng hành vi này, không phải hành vi "đúng sách".

Handshake polling của NestJS, lấy qua HTTP GET bằng Node (vì `curl`/`wget` bị
chặn trong session này):

```
STATUS 200
HEADERS {
  "access-control-allow-origin": "http://localhost:3000",
  "vary": "Origin",
  "access-control-allow-credentials": "true",
  "content-type": "text/plain; charset=UTF-8",
  "content-length": "118",
  "cache-control": "no-store"
}
BODY "0{\"sid\":\"kZQrUMT3UCyD-MsyAAAA\",\"upgrades\":[\"websocket\"],\"pingInterval\":25000,\"pingTimeout\":20000,\"maxPayload\":1000000}"
```

### B3 — Keepalive: trong Engine.IO v4 **SERVER** là bên phải chủ động ping

Đây là cái bẫy lớn nhất tìm được, và code mẫu trong task brief ban đầu **làm
ngược** (nó trả PONG khi nhận PING từ client — đó là hành vi Engine.IO **v3**).
Ở v4, server gửi `"2"` mỗi `pingInterval`, client trả `"3"`; nếu server im lặng,
client tự ngắt sau `pingInterval + pingTimeout`.

Chứng minh bằng thực nghiệm: chạy server với `SPIKE_NO_PING=1
SPIKE_PING_INTERVAL=500 SPIKE_PING_TIMEOUT=1000` — vẫn quảng cáo pingInterval
trong handshake nhưng **cố tình không ping**:

```
[eio <-] message 0/flash-sale,{"sid":"spike-sid-1-nsp"}
connect OK, id = spike-sid-1-nsp
[eio ->] message 2/flash-sale,["subscribe_campaign",{"campaignId":"probe"}]
[eio ->] message 2/flash-sale,0["unsubscribe_campaign",{"campaignId":"probe"}]
[eio <-] message 3/flash-sale,0[{"ok":true,"echo":["unsubscribe_campaign",{"campaignId":"probe"}]}]
ACK round-trip OK: {"ok":true,"echo":["unsubscribe_campaign",{"campaignId":"probe"}]}
[eio <-] message 2/flash-sale,["stock_update",{"skuId":"probe","remaining":42}]
stock_update: { skuId: 'probe', remaining: 42 }
[eio <-] message 2/flash-sale,["queue_position",{"position":7,"campaignId":"probe"}]
queue_position: { position: 7, campaignId: 'probe' }
disconnect: ping timeout

=== KẾT QUẢ SPIKE (websocket-only, /flash-sale) ===
{
  "clientVersion": "4.8.3",
  "handshakeOpen": {
    "sid": "spike-sid-1",
    "transport": "websocket",
    "pingInterval": 500,
    "pingTimeout": 1000,
    "upgrades": []
  },
  "connected": true,
  "socketId": "spike-sid-1-nsp",
  "gotStockUpdate": true,
  "gotQueuePosition": true,
  "serverPings": 0,
  "clientPongs": 0,
  "ackOk": true,
  "ackPayload": {
    "ok": true,
    "echo": [
      "unsubscribe_campaign",
      {
        "campaignId": "probe"
      }
    ]
  },
  "errors": []
}
PASS = false
```

Exit code `1`. Client báo `disconnect: ping timeout` ngay sau khi nhận xong các
event, và kết quả cuối là `serverPings: 0`, `clientPongs: 0`, `PASS = false`. Ở
chế độ bình thường (B1) cùng script này cho `serverPings: 3 / clientPongs: 3` và
không có dòng `ping timeout`.

(Lưu ý đọc đúng bằng chứng: field `connected: true` trong JSON là cờ **chốt một
lần** lúc `connect` xảy ra, không phải trạng thái tại thời điểm in — bằng chứng
cho việc ngắt kết nối là dòng `disconnect: ping timeout` và exit code `1`.)

Hướng ping đã được xác định bằng đo, không phải bằng đọc tài liệu.

### B4 — `/notifications` với server **tối thiểu** (chỉ websocket): HỎNG, đúng như dự đoán

```
[   14ms] FAIL connect_error: xhr poll error
```

Phía server:

```
2026/09/12 14:28:10 !! từ chối transport="polling" (spike chỉ làm websocket) url=/socket.io/?EIO=4&transport=polling&t=2chulndh
```

Client dùng mặc định → mở `GET /socket.io/?EIO=4&transport=polling` trước tiên →
server tối thiểu không có handler → `connect_error: xhr poll error` sau 14ms, exit code `1`.
**Đây là kết quả mong đợi và là thông tin cần, không phải lỗi.** Nó xác định
chính xác biên giới: đường `/flash-sale` chạy, đường `/notifications` thì không,
nếu chỉ làm websocket.

### B5 — Sau khi tự viết long-polling + upgrade: `/notifications` CHẠY

Thay bằng `spike/engineio-poll` (thêm 176 dòng code thuần so với bản tối thiểu):

```
[   13ms] engine open, transport=polling sid=spike-poll-1 upgrades=["websocket"]
[   18ms] [eio <-] message 0/notifications,{"sid":"spike-poll-1-nsp"}
[   19ms] POLLING CONNECT OK, id=spike-poll-1-nsp, transport=polling
[   19ms] [eio ->] message 2/notifications,["ping_probe",{"hello":"world"}]
[   20ms] UPGRADING -> websocket
[   22ms] [eio <-] noop 
[   22ms] UPGRADED  -> websocket
[  318ms] [eio <-] message 2/notifications,["notification:unread-count",{"count":3}]
[  519ms] [eio <-] message 2/notifications,["notification:new",{"id":"probe-1","title":"Probe","body":"từ server Go"}]
[  520ms] notification:new { id: 'probe-1', title: 'Probe', body: 'từ server Go' }
[ 1515ms] [eio <-] ping 
[ 1515ms] [eio ->] pong 
[ 3017ms] [eio <-] ping 
[ 3017ms] [eio ->] pong 
[ 4517ms] [eio <-] ping 
[ 4517ms] [eio ->] pong 
[ 6010ms] END connected=true transport=websocket PASS=true
[ 6011ms] [eio ->] message 1/notifications,
[ 6012ms] disconnect: io client disconnect
```

Exit code `0` (`PASS=true`: client connect được **và** transport cuối cùng là
`websocket`).

Trình tự phía server, từ handshake tới upgrade xong — đây là phần đáng đọc kỹ
nhất của toàn bộ ADR này:

```
2026/09/12 14:29:52 HTTP GET /socket.io/ transport=polling sid=
2026/09/12 14:29:52 [spike-poll-1 poll ->] "0{\"maxPayload\":1000000,\"pingInterval\":1500,\"pingTimeout\":20000,\"sid\":\"spike-poll-1\",\"upgrades\":[\"websocket\"]}" (handshake)
2026/09/12 14:29:52 HTTP POST /socket.io/ transport=polling sid=spike-poll-1
2026/09/12 14:29:52 [spike-poll-1 poll <-] "40/notifications,{\"token\":\"probe-token\"}"
2026/09/12 14:29:52 [spike-poll-1 <-] "40/notifications,{\"token\":\"probe-token\"}"
2026/09/12 14:29:52 [spike-poll-1] CONNECT ns=/notifications auth={"token":"probe-token"}
2026/09/12 14:29:52 [spike-poll-1 queue+] "40/notifications,{\"sid\":\"spike-poll-1-nsp\"}"
2026/09/12 14:29:52 HTTP GET /socket.io/ transport=polling sid=spike-poll-1
2026/09/12 14:29:52 [spike-poll-1 poll ->] "40/notifications,{\"sid\":\"spike-poll-1-nsp\"}"
2026/09/12 14:29:52 HTTP GET /socket.io/ transport=websocket sid=spike-poll-1
2026/09/12 14:29:52 [spike-poll-1] bắt đầu UPGRADE polling -> websocket
2026/09/12 14:29:52 [spike-poll-1 ws <-] "2probe" (probe)
2026/09/12 14:29:52 [spike-poll-1 ws ->] "3probe" (probe pong)
2026/09/12 14:29:52 HTTP POST /socket.io/ transport=polling sid=spike-poll-1
2026/09/12 14:29:52 [spike-poll-1 poll <-] "42/notifications,[\"ping_probe\",{\"hello\":\"world\"}]"
2026/09/12 14:29:52 [spike-poll-1 <-] "42/notifications,[\"ping_probe\",{\"hello\":\"world\"}]"
2026/09/12 14:29:52 [spike-poll-1] EVENT ns=/notifications ackID=-1 payload=["ping_probe",{"hello":"world"}]
2026/09/12 14:29:52 HTTP GET /socket.io/ transport=polling sid=spike-poll-1
2026/09/12 14:29:52 [spike-poll-1 poll ->] "6"
2026/09/12 14:29:52 [spike-poll-1 ws <-] "5" (UPGRADE confirmed)
2026/09/12 14:29:52 [spike-poll-1 ws ->] "42/notifications,[\"notification:unread-count\",{\"count\":3}]" err=<nil>
2026/09/12 14:29:53 [spike-poll-1 ws ->] "42/notifications,[\"notification:new\",{\"id\":\"probe-1\",\"title\":\"Probe\",\"body\":\"từ server Go\"}]" err=<nil>
2026/09/12 14:29:54 [spike-poll-1 ws ->] "2" err=<nil>
2026/09/12 14:29:54 [spike-poll-1 <-] "3"
2026/09/12 14:29:54 [spike-poll-1] keepalive: PONG
```

Đọc được nguyên vẹn vòng đời của transport upgrade:
`GET ?transport=polling` (không sid) → OPEN kèm `upgrades:["websocket"]` →
`POST` mang gói CONNECT → `GET` long-poll nhận CONNECT reply →
`GET ?transport=websocket&sid=...` → `2probe` → `3probe` → **`6` (NOOP) đẩy vào
vòng poll đang bay để kết thúc nó** → `5` (UPGRADE) → từ đây mọi thứ đi bằng WebSocket.

### B6 — Long-polling **thuần** (tắt upgrade) cũng chạy

Quan trọng: nếu proxy/CDN chặn WebSocket thì client sẽ **ở lại** polling vĩnh
viễn, nên polling phải tự nó tải được traffic chứ không chỉ làm bàn đạp để
upgrade. Chạy lại với `transports: ['polling']`:

```
[   12ms] engine open, transport=polling sid=spike-poll-2 upgrades=[]
[   14ms] [eio <-] message 0/notifications,{"sid":"spike-poll-2-nsp"}
[   15ms] POLLING CONNECT OK, id=spike-poll-2-nsp, transport=polling
[   15ms] [eio ->] message 2/notifications,["ping_probe",{"hello":"world"}]
[  316ms] [eio <-] message 2/notifications,["notification:unread-count",{"count":3}]
[  517ms] [eio <-] message 2/notifications,["notification:new",{"id":"probe-1","title":"Probe","body":"từ server Go"}]
[  517ms] notification:new { id: 'probe-1', title: 'Probe', body: 'từ server Go' }
[ 1512ms] [eio <-] ping 
[ 1512ms] [eio ->] pong 
[ 3018ms] [eio <-] ping 
[ 3019ms] [eio ->] pong 
[ 4519ms] [eio <-] ping 
[ 4519ms] [eio ->] pong 
[ 5009ms] END connected=true transport=polling PASS=true
[ 5010ms] [eio ->] message 1/notifications,
[ 5012ms] disconnect: io client disconnect
```

`END connected=true transport=polling PASS=true`, exit code `0`. Event server→client
(`notification:unread-count`, `notification:new`) và ping/pong đều tới nơi qua
các vòng poll.

### B7 — Payload polling gộp nhiều packet (dấu phân cách RS `0x1e`)

Ba `emit` liên tiếp trong cùng một tick → engine.io gom vào **một** POST:

```
2026/09/12 14:30:03 [spike-poll-3 poll <-] "42/notifications,[\"e1\",{\"n\":1}]"
2026/09/12 14:30:03 [spike-poll-3 <-] "42/notifications,[\"e1\",{\"n\":1}]"
2026/09/12 14:30:03 [spike-poll-3] EVENT ns=/notifications ackID=-1 payload=["e1",{"n":1}]
2026/09/12 14:30:03 HTTP POST /socket.io/ transport=polling sid=spike-poll-3
2026/09/12 14:30:03 [spike-poll-3 poll <-] "42/notifications,[\"e2\",{\"n\":2}]\x1e42/notifications,0[\"e3\",{\"n\":3}]"
2026/09/12 14:30:03 [spike-poll-3 <-] "42/notifications,[\"e2\",{\"n\":2}]"
2026/09/12 14:30:03 [spike-poll-3] EVENT ns=/notifications ackID=-1 payload=["e2",{"n":2}]
2026/09/12 14:30:03 [spike-poll-3 <-] "42/notifications,0[\"e3\",{\"n\":3}]"
2026/09/12 14:30:03 [spike-poll-3] EVENT ns=/notifications ackID=0 payload=["e3",{"n":3}]
2026/09/12 14:30:03 [spike-poll-3 queue+] "43/notifications,0[{\"ok\":true,\"echo\":[\"e3\",{\"n\":3}]}]"
2026/09/12 14:30:03 [spike-poll-3 poll ->] "43/notifications,0[{\"ok\":true,\"echo\":[\"e3\",{\"n\":3}]}]"
```

Dòng có `\x1e` cho thấy verbatim hai packet nối nhau bằng record separator,
server tách đúng và trả ack `43` cho packet mang ack id.

### B8 — Ghép hai namespace trên **một** kết nối Engine.IO (multiplex)

Frontend hiện tại tạo hai `Manager` riêng (vì options khác nhau), nên chưa chạm
vào multiplex. Nhưng nếu options từng trùng nhau thì `socket.io-client` sẽ dồn
cả hai namespace vào một kết nối — nên phải thử:

```
--- TEST A: nhiều packet trong MỘT POST (payload nối bằng RS 0x1e) ---
[   15ms] connect, transport=polling
[   20ms] ack e3: {"ok":true,"echo":["e3",{"n":3}]}

--- TEST B: HAI namespace ghép trên MỘT kết nối Engine.IO (multiplex) ---
[ 2522ms] /flash-sale connect id=spike-poll-4-nsp
[ 2522ms] /notifications connect id=spike-poll-4-nsp
[ 2824ms] /flash-sale stock_update { skuId: 'probe', remaining: 42 }
[ 3025ms] /notifications notification:new { id: 'probe-1', title: 'Probe', body: 'từ server Go' }
[ 5017ms] END fs.connected=true nt.connected=true
```

Hai namespace connect được trên một kết nối, event tách đúng namespace. **Nhưng
lộ một lỗi của spike**: cả hai namespace nhận **cùng** một socket id
(`spike-poll-4-nsp`), vì spike lười dùng lại session id:

```
2026/09/12 14:30:06 [spike-poll-4 ws ->] "0{\"maxPayload\":1000000,\"pingInterval\":1500,\"pingTimeout\":20000,\"sid\":\"spike-poll-4\",\"upgrades\":[]}" err=<nil>
2026/09/12 14:30:06 [spike-poll-4 <-] "40/flash-sale,{\"token\":\"t\"}"
2026/09/12 14:30:06 [spike-poll-4] CONNECT ns=/flash-sale auth={"token":"t"}
2026/09/12 14:30:06 [spike-poll-4 ws ->] "40/flash-sale,{\"sid\":\"spike-poll-4-nsp\"}" err=<nil>
2026/09/12 14:30:06 [spike-poll-4 <-] "40/notifications,{\"token\":\"t\"}"
2026/09/12 14:30:06 [spike-poll-4] CONNECT ns=/notifications auth={"token":"t"}
2026/09/12 14:30:06 [spike-poll-4 ws ->] "40/notifications,{\"sid\":\"spike-poll-4-nsp\"}" err=<nil>
2026/09/12 14:30:06 HTTP POST /socket.io/ transport=polling sid=spike-poll-3
```

Socket.IO thật cấp **sid riêng cho từng namespace** (xem oracle ở B2: engine sid
`DNlIWaxcpTmZfncjAAAB` khác namespace sid `psO0qyVLCJ6P4NtRAAAC`). Đây là một
hạng mục việc còn lại đã được đặt tên, không phải dấu hiệu protocol bất khả thi.

### B9 — NOOP lúc upgrade: cần, nhưng **không** phải "thiếu là treo vĩnh viễn"

Bản nháp đầu của ADR này khẳng định rằng thiếu bước đẩy NOOP (mảnh số 8 ở mục
(c)) thì upgrade sẽ **treo vĩnh viễn**. Khi tự soát lại, khẳng định đó **chưa
từng được đo** — nên đã đo, và nó **sai**. Chạy server với `SPIKE_NO_NOOP=1`
(bỏ hẳn bước đẩy NOOP):

```
[   13ms] engine open, transport=polling sid=spike-poll-1 upgrades=["websocket"]
[   18ms] UPGRADING -> websocket
[   19ms] UPGRADED  -> websocket
[  518ms] [eio <-] message 2/notifications,["notification:new",{"id":"probe-1","title":"Probe","body":"từ server Go"}]
[  519ms] notification:new { id: 'probe-1', title: 'Probe', body: 'từ server Go' }
[ 6011ms] END connected=true transport=websocket PASS=true
```

Upgrade **vẫn xong** (exit code `0`). Trong một lần chạy khác cùng cấu hình, nó
xong ở mốc 320ms thay vì ~20ms — vì phải chờ packet tiếp theo (`notification:unread-count`
ở 300ms) kết thúc hộ vòng poll đang treo.

Cơ chế thật, đọc từ `engine.io-client/build/cjs/socket.js` và
`transports/polling.js`: `socket.io-client` gọi `polling.pause()` khi probe
thành công và **hoãn gói `5` (UPGRADE) cho tới khi vòng poll đang bay kết thúc**.
NOOP là cách server tham chiếu **chủ động** kết thúc vòng poll đó. Không có
NOOP thì vòng poll vẫn sẽ kết thúc — bởi packet kế tiếp, hoặc bởi timeout giữ
poll của chính server — nên hệ quả là **độ trễ upgrade phụ thuộc traffic**, chứ
không phải treo cứng.

Mức độ nghiêm trọng thật: với `pingInterval` 1500ms của spike thì chậm nhất là
~1.5s. Với giá trị production 25000ms và một namespace đang rảnh, cửa sổ đó có
thể lên tới ~25s — khoảng thời gian client kẹt ở polling dù websocket đã sẵn
sàng. Tức là vẫn **phải làm** NOOP, nhưng lý do là *độ trễ*, không phải *hỏng*.
(Câu cuối này là suy luận từ cơ chế, không phải phép đo: chưa dựng được kịch bản
có poll đang bay mà tuyệt đối không có packet nào theo sau.)

## Trả lời bốn câu hỏi của probe

### (a) Handshake websocket-only có chạy không?

**Có, chạy đầy đủ.** B1 cho `PASS = true` với cả sáu điểm verify trong một lần
chạy: handshake OPEN, namespace CONNECT, event server→client, event
client→server, ping/pong keepalive, ack round-trip. B2 cho thấy frame Go phát ra
trùng hình dạng với frame NestJS thật phát ra. Tốn 198 dòng code thuần.

### (b) Namespace / room / event có đúng không?

- **Namespace: đúng, đã đo.** `/flash-sale` và `/notifications` đều CONNECT
  được, event được định tuyến đúng namespace kể cả khi ghép chung một kết nối
  (B8). Payload `auth: { token }` tới server nguyên vẹn — log server B5 in ra
  `CONNECT ns=/notifications auth={"token":"probe-token"}`.
- **Event: đúng, hai chiều, đã đo.** Server→client (`stock_update`,
  `queue_position`, `notification:new`, `notification:unread-count`) và
  client→server (`subscribe_campaign`, `unsubscribe_campaign`, `ping_probe`)
  đều nhận đúng tên và payload.
- **Ack: đúng, đã đo.** Round-trip `42...0[...]` → `43...0[...]` chạy trên cả
  websocket (B1) lẫn polling (B7).
- **Room: CHƯA đo — và cố ý không đo.** Cần nói thẳng: spike **không** cài room.
  Lý do room không phải rủi ro protocol là vì **room không bao giờ xuất hiện trên
  dây**: `socket.join('campaign:x')` thuần túy là bookkeeping phía server
  (`map[room]→set[socket]`), client không biết và không cần biết mình ở room nào.
  Kiểm chứng được điều này trong chính các bản bắt frame verbatim ở B2/B5/B7:
  không có một byte nào nói về room. Cái frontend gửi lên là event
  `subscribe_campaign` — một event thường — và server tự dịch thành join. Vậy
  room là **công việc cấu trúc dữ liệu**, không phải công việc protocol.
  **Đây là lập luận, không phải phép đo**; cần xác nhận lại bằng conformance test
  ở SP6.

### (c) Long-polling + upgrade tốn thêm bao nhiêu việc, cụ thể?

Câu này **đã được đo chứ không ước lượng**: long-polling + upgrade đã được viết
xong và chạy được (B5, B6, B7). Chi phí thực tế: **+176 dòng code Go thuần**
(198 → 374 — số đo, không phải ước lượng), gồm đúng những mảnh sau:

| # | Mảnh việc | Trạng thái trong spike |
|---|---|---|
| 1 | Session store theo `sid` (map + mutex), vì ba HTTP request rời rạc phải chia sẻ state | xong |
| 2 | `GET /socket.io/?EIO=4&transport=polling` không `sid` → tạo session, trả `0{...}`, `Content-Type: text/plain; charset=UTF-8` | xong |
| 3 | `upgrades:["websocket"]` trong handshake — thiếu field này client sẽ **ở lại polling**, xem trích nguồn ngay dưới bảng | xong |
| 4 | `GET` có `sid` = vòng long-poll: treo request tới khi có packet hoặc hết hạn (hàng đợi + channel đánh thức) | xong |
| 5 | `POST` có `sid`: đọc body, **tách theo RS `0x1e`**, xử lý từng packet | xong |
| 6 | Ping loop dùng chung cho cả hai transport (ping đi vào hàng đợi polling, hoặc thẳng ra ws) | xong |
| 7 | Upgrade: nhận `2probe` trên ws → trả `3probe` | xong |
| 8 | **Đẩy `6` (NOOP) vào vòng poll đang treo để kết thúc nó.** Đây là mảnh không hiển nhiên nhất: `socket.io-client` gọi `polling.pause()` và **chỉ gửi `5` sau khi vòng poll đang bay kết thúc**. Thiếu bước này upgrade **không hỏng** nhưng bị hoãn tới khi có packet kế tiếp hoặc hết hạn giữ poll — xem B9 | xong |
| 9 | Nhận `5` (UPGRADE) → đổi transport, flush hàng đợi còn tồn sang ws | xong |
| 10 | CORS: echo `Origin` + `Access-Control-Allow-Credentials: true` + xử lý `OPTIONS` | viết rồi, **chưa verify bằng browser thật** |

Trích nguồn cho mảnh số 3 (đọc trong chính `engine.io-client` của frontend,
`build/cjs/socket.js` — đây là suy ra từ mã nguồn client, không phải phép đo):

```
593:        this._upgrades = [];
599:            for (let i = 0; i < this._upgrades.length; i++) {
600:                this._probe(this._upgrades[i]);
715:        this._upgrades = this._filterUpgrades(data.upgrades);
```

Client chỉ probe đúng những transport mà server liệt kê trong `upgrades` của
packet OPEN; trả mảng rỗng thì vòng lặp ở dòng 599 không chạy lần nào.

Những mảnh **chưa làm** và cần làm ở SP6 — đây là phần trung thực, không được bỏ
qua khi đọc kết luận:

| # | Mảnh việc còn lại | Vì sao cần |
|---|---|---|
| 11 | Sid riêng cho từng namespace | Lỗi đo được ở B8; Socket.IO thật cấp sid khác nhau cho mỗi namespace |
| 12 | Hết hạn session phía server (`pingTimeout`) + GC | Spike **không bao giờ** xóa session khi client biến mất → rò rỉ bộ nhớ |
| 13 | Gộp nhiều packet trong một response poll dưới ngưỡng `maxPayload` | Spike flush tất cả, không đếm byte |
| 14 | Packet nhị phân (tiền tố `b` + base64 ở polling; frame binary ở ws) | Chỉ cần nếu app gửi `Buffer`/`ArrayBuffer`; 9 event hiện tại nhìn đều là JSON — **cần xác nhận lại ở SP6** |
| 15 | Sticky session ở load balancer | Long-polling gồm 3 request HTTP rời nhau **phải** vào cùng một instance. Ràng buộc hạ tầng, không phải code |
| 16 | Tương thích `@socket.io/redis-adapter@^8.3.0` | NestJS đang fanout đa-instance qua Redis Pub/Sub (`backend/src/core/realtime/redis-io-adapter.ts`). **Trong cửa sổ strangler, Go và NestJS chạy song song** — nếu Go không nói đúng format kênh Redis của adapter này thì emit từ bên này không tới client nối vào bên kia. Đây là hạng mục rủi ro **lớn nhất còn lại**, và probe P2 **không** chạm tới nó |
| 17 | Semantics reconnect (`reconnectionAttempts: 5` ở `SocketProvider.tsx`) | Chưa đo |
| 18 | Auth fail phải trả `40` rồi `41` (không phải `44`) | Hành vi đo được từ oracle ở B2 |

### (d) D4 còn đứng vững không?

**Đứng vững. Không cần xem lại.**

Lập luận dựa trên cái đo được, không phải cái mong muốn:

1. Đường khó — cái duy nhất có khả năng đánh đổ D4 — **đã chạy trong phạm vi
   probe này**, không phải "về lý thuyết là làm được". `/notifications` connect
   bằng long-polling rồi upgrade lên websocket thành công (B5), và cũng chạy khi
   ép ở lại polling thuần (B6).
2. Tổng chi phí protocol đo được là **374 dòng code Go thuần** cho cả hai
   transport. Đây là quy mô một module bình thường, không phải một sub-project.
3. Wire format khớp với server NestJS thật, đối chiếu verbatim (B2).
4. Không phát hiện chỗ nào cần frontend thay đổi. **R1 không bị đe dọa.**

Vì (d) là "giữ nguyên", không cần trình bày phương án thay thế. Ghi lại cho đủ hồ
sơ: phương án "đổi `/notifications` sang `transports: ['websocket']`" **sẽ sửa
frontend, tức phá R1**, nên kể cả khi có ích cũng không phải quyết định của
agent — đó là quyết định của người dùng. May mắn là probe này không cần dùng tới
nó.

### Điều kiện đi kèm cho kết luận (d)

Kết luận trên **chỉ nói về khả thi của protocol**. Nó **không** nói rằng SP6 sẽ
dễ. Hai rủi ro còn nguyên, và không rủi ro nào trong số đó là rủi ro
Engine.IO/Socket.IO:

- **Hạng mục 16 (tương thích Redis adapter)** — rủi ro vận hành lớn nhất còn lại.
  Nếu hóa ra không tương thích, hệ quả **không** phải là đảo D4; hệ quả là trong
  cửa sổ strangler phải ghim mỗi namespace về đúng một backend (đường realtime
  không shadow được), hoặc phải tự viết thêm lớp bridge Redis. **Nên probe riêng
  trước khi mở SP6.**
- **Hạng mục 15 (sticky session)** — ràng buộc hạ tầng, đúng cho cả NestJS hiện
  tại, không phải cái mà bản Go làm tệ hơn.

## Quyết định

**Giữ nguyên D4: tự viết lớp Engine.IO/Socket.IO tối thiểu bằng Go.** Probe P2
đạt. Không mở lại ba lựa chọn đã loại ("dùng thư viện Go Socket.IO", "giữ NestJS
làm gateway realtime", "sửa FE sang WS thuần").

Hệ quả trực tiếp cho kế hoạch: mục gate ở cuối SP0 ("*Nếu ADR-003 kết luận không
khả thi → dừng, quay lại quyết định D4 với người dùng trước khi mở SP1*")
**không kích hoạt**. SP1 mở được.

## Hệ quả

1. **SP6 nhận được một bản đồ đường đi, không phải một tờ giấy trắng.** 18 hạng
   mục ở mục (c) là backlog đã đặt tên; 10 hạng mục đầu đã có bản chạy được trong
   `spike/` để tham chiếu khi viết bản thật trong `internal/`.
2. **Thư viện chốt cho tầng WebSocket thô: `github.com/coder/websocket`
   v1.8.15.** Một cảnh báo đã vấp phải khi viết spike: `Conn.Write` **không** an
   toàn khi ghi đồng thời từ nhiều goroutine — ping loop và read loop cùng ghi,
   nên bắt buộc phải có mutex ghi cho mỗi kết nối. Code mẫu trong brief thiếu chỗ
   này (nó `Write` từ một goroutine `go func()` song song với read loop).
3. **Cần một probe bổ sung cho tương thích Redis adapter (hạng mục 16) trước khi
   mở SP6.** Probe P2 không bao phủ nó.
4. **Code trong `spike/` là code vứt đi.** Đã ghi rõ ở dòng đầu mỗi file; hai
   server là hai `package main` riêng biệt nên về mặt kỹ thuật `internal/` và
   `cmd/` **không thể** import chúng dù muốn.
5. **`go.mod` được khởi tạo trong task này** với module path
   `github.com/ddevtk/flash-sale-golang`. Ngoài `coder/websocket` (do `spike/`
   dùng), `go mod tidy` còn kéo vào `jackc/pgx/v5` vì `db/gen/` — code sqlc sinh
   ra ở Task 2 — đang tồn tại trên đĩa dù bị `.gitignore`. Đã cố ý **giữ** pgx
   trong `go.mod`: bỏ nó ra thì `go build ./...` gãy ngay trên máy nào đã chạy
   `sqlc generate`. Task 4 sở hữu việc cấu hình module lần cuối.

**Cập nhật (ADR-004):** `spike/` giờ là module riêng
`github.com/ddevtk/flash-sale-golang/spike`, và `coder/websocket` đã rời
`go.mod` gốc (chỉ còn trong `spike/go.mod`). pgx ở lại `go.mod` gốc vì
`internal/platform/pg` và code sqlc dùng nó trực tiếp. Code sqlc giờ nằm ở
`internal/platform/platformdb/` và được commit.

## Khoảng trống đã biết

Nói thẳng những gì ADR này **không** chứng minh:

- Room chưa được cài và chưa được test (mục (b) là lập luận, chưa phải phép đo).
- CORS mới chỉ được viết, chưa verify bằng browser thật — client Node bỏ qua
  hoàn toàn CORS, nên bằng chứng ở B5/B6 **không** nói gì về CORS.
- Auth chưa thật: spike log token ra rồi chấp nhận mọi thứ. Chưa verify JWT.
- Chưa test reconnect, chưa test nhiều client đồng thời, chưa test tải.
- Chưa test binary payload.
- Chưa chạm tới tương thích Redis adapter (hạng mục 16).
- Không đo ở môi trường có proxy/CDN thật.

## Phụ lục: cách chạy lại

Từ ADR-004, `spike/` là Go module riêng (`spike/go.mod`), nằm ngoài `./...` của
module gốc. Lệnh cũ `go run ./spike/engineio` (dùng ở B1 ngày 2026-09-12) giờ
báo `main module (github.com/ddevtk/flash-sale-golang) does not contain package
.../spike/engineio`. Chạy từ gốc repo bằng `go -C spike run ./<server>` như
dưới đây. Đường dẫn file `.js` không đổi.

```bash
cd /home/ddevtk/code/flash-sale-golang

# B1 — websocket-only /flash-sale
go -C spike run ./engineio &
node spike/engineio/client_test.js; echo "exit=$?"

# B3 — chứng minh hướng ping của EIO v4
SPIKE_NO_PING=1 SPIKE_PING_INTERVAL=500 SPIKE_PING_TIMEOUT=1000 go -C spike run ./engineio &
node spike/engineio/client_test.js          # → disconnect: ping timeout

# B4 — /notifications trên server tối thiểu (phải HỎNG)
go -C spike run ./engineio &
node spike/engineio/client_notifications.js # → xhr poll error

# B5/B6 — /notifications trên server có long-polling (phải CHẠY)
go -C spike run ./engineio-poll &
node spike/engineio/client_notifications.js                           # polling → upgrade
SPIKE_TRANSPORTS=polling node spike/engineio/client_notifications.js  # polling thuần

# B9 — đo lại vai trò của NOOP lúc upgrade
SPIKE_NO_NOOP=1 go -C spike run ./engineio-poll &
node spike/engineio/client_notifications.js   # vẫn upgrade được, chỉ chậm hơn

# B2 — so sánh verbatim với NestJS thật
node spike/engineio/raw_wire.js ws://localhost:8300 /flash-sale
node spike/engineio/raw_wire.js ws://localhost:8100 /flash-sale
```

## Xác nhận ràng buộc

```
$ cd /home/ddevtk/code/flash-sale && git status --short -- frontend/
FRONTEND_SCOPED_DIRTY=0
```

Không một file nào dưới `frontend/` bị chạm tới. Server NestJS ở `:8100` vẫn
chạy sau khi probe xong; các container hạ tầng không bị đụng tới; spike ở `:8300`
đã dừng.

**Cập nhật (SP6 lát 3, 2026-12-30):** bản thật nằm ở `internal/platform/realtime`, và
`coder/websocket` v1.8.15 trở lại `go.mod` gốc (v1.8.16 trở lên đòi Go 1.26). Khác với lúc
viết spike:

- Frontend giờ dùng `transports: ['websocket']` cho cả hai namespace, nên polling, nâng cấp và
  sticky session (hạng mục 13, 15) bỏ hẳn: polling nhận 400 (ID-064).
- Hạng mục 16 đã đóng: Go nghe và phát đúng kênh của `@socket.io/redis-adapter` 8.3.0, đo hai
  chiều bằng `TestKichBanSocket`.
- Hạng mục 14: không sự kiện nào là nhị phân; gói nhị phân từ client bị từ chối (ID-068).
- Khoá ghi thay bằng một goroutine ghi và một hàng đợi có trần cho mỗi kết nối (ID-067).

# SP6 lát 3 — Máy chủ realtime Socket.IO Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go phục vụ `GET /socket.io/` thay Nest `7919b98`. `socket.io-client` của frontend chạy cùng một bộ kịch bản với hai bên và cho cùng kết quả.

**Architecture:** `internal/platform/realtime` có bốn lớp: Engine.IO trên WebSocket, gói Socket.IO, namespace và phòng, cầu nối Redis nói đúng `@socket.io/redis-adapter`. Mỗi kết nối có một goroutine đọc, một goroutine ghi và một hàng đợi có trần. Người phát không bao giờ chờ client. Handler gắn ngoài router chi. Go phát sự kiện như hiện nay (`BoPhat`, `BoNgat` lên Redis), nên client nối bên nào cũng nhận đủ.

**Tech Stack:** Go 1.25.0, `github.com/coder/websocket` v1.8.15, go-redis v9.22.0, prometheus; Node v24.15.0, `socket.io-client` 4.8.4 của frontend.

**Spec:** [`docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md`](../specs/2026-12-30-sp6-tat-nest-design.md) (§6 lát 3, §7.4, §8 mục 4 tới 7, §10).

## Global Constraints

- Oracle: Nest `7919b98`, `backend/src/core/realtime`, `modules/{flash-sale,notification}/realtime`; `socket.io` 4.8.4, `engine.io` 6.6.13, `socket.io-parser` 4.2.7, `redis-adapter` 8.3.0, `notepack.io` 3.0.1.
- `go.mod` thêm đúng một dependency. Bản v1.8.16 và v1.8.17 đòi Go 1.26, repo và CI ghim 1.25.0, nên dùng v1.8.15 (bản ADR-003 đã đo).
- `platform` không import context nào; chỉ `platform/clock` gọi `time.Now()`.
- `EIO=4`, `pingInterval` 25000, `pingTimeout` 20000, `maxPayload` 1000000, 45 giây phải vào một namespace.
- Trả `40` trước, xác thực sau. Token hỏng gửi `41`, không bao giờ `44`.
- Tắt máy không gửi `41`. Handler không qua rate limit, không vào bộ đếm drain.
- Test dùng Redis tạm. Tiền tố kênh trong test tích hợp khác `socket.io`; chỉ kịch bản Nest thật dùng kênh thật, và nó từ chối cổng 6379.
- `routes.yaml` không chuyển sang `go` trong lát này.

## Hành vi phải khớp

| Client làm | Máy chủ trả | Nguồn |
|---|---|---|
| `transport` khác `websocket` (cả polling) | 400 JSON `{"code":0,"message":"Transport unknown"}` | `engine.io/server.js` verify; polling là khác cố ý |
| websocket nhưng không nâng cấp | 400 JSON code 3 `Bad request` | verify |
| nối | `0{"sid","upgrades":[],"pingInterval":25000,"pingTimeout":20000,"maxPayload":1000000}` | `engine.io/socket.js` onOpen |
| im 25 giây | `2`; 20 giây không `3` thì đóng, gói khác gia hạn đúng một lần | schedulePing, onPacket |
| gửi `2`, khung nhị phân, gói lạ, JSON hỏng | đóng, khung đóng không mã | onError, onClose |
| `40/x,` namespace lạ | `44/x,{"message":"Invalid namespace"}`, giữ kết nối | `socket.io/client.js` connect |
| `40/flash-sale,{"token"}` | `40/flash-sale,{"sid"}` rồi mới xác thực | namespace `_doConnect` |
| token hỏng ở `/flash-sale` | `41/flash-sale,` và giữ kết nối | gateway `disconnect()` |
| token hỏng ở `/notifications`, token hết hạn, phiên bị thu hồi | `41` cho mọi namespace theo thứ tự vào, rồi đóng | `disconnect(true)` |
| gói cho namespace chưa vào, vào lần hai | đóng, không `41` | ondecoded "invalid state" |
| `subscribe_campaign`, `unsubscribe_campaign` | sự kiện `subscribed`, `unsubscribed`, `error`; không bao giờ ack | gateway, IoAdapter |
| event lạ, `43`, `42` rỗng | bỏ qua | |

Guard, interceptor và filter toàn cục của Nest không chạy ở gateway: `socket-module.js` dựng các context creator không có `config`.

## Review Focus

1. **Phiên đã đăng xuất mà socket còn sống:** đăng xuất đúng lúc đang vào phòng, hay token hỏng rồi vẫn còn trong phòng. Task 4, 5.
2. **Một client chậm làm chậm cả phòng, hay rò bộ nhớ:** hàng đợi đầy, client không đọc, client vào ra namespace liên tục. Task 3, 9.
3. **Rơi hay đảo sự kiện:** loạt dài lúc Redis bận, hai sự kiện cùng phòng đổi thứ tự, sự kiện tới sau `41`. Task 4, 5.
4. **Redis chớp rồi im:** đứt kết nối hay treo không RST thì phải tự nghe lại, không cần khởi động lại api. Task 5.
5. **Client làm mới token vô ích, hoặc không nối lại, khi deploy:** tắt máy phải ra `transport close`, không phải `io server disconnect`. Task 6, 8.

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/realtime/giaima.go` | giải MessagePack của notepack; ghi JSON như `JSON.stringify` |
| `internal/platform/realtime/goi.go` | đọc và ghi gói Socket.IO |
| `internal/platform/realtime/ketnoi.go` | một kết nối: vòng đọc, vòng ghi, ping, hàng đợi, đóng |
| `internal/platform/realtime/khonggian.go` | namespace, phòng, xác thực, hai lệnh của flash sale |
| `internal/platform/realtime/cau.go` | nghe Redis, nối lại, chuyển gói tới phòng, ngắt phiên |
| `internal/platform/realtime/maychu.go` | `MayChu`: bắt tay HTTP, metric, tắt máy |
| `internal/platform/authn/socket.go` | luật của `SocketAuthService` |
| `cmd/api/wire_realtime.go` | nối cấu hình, CORS, vòng đời; bọc ngoài router |
| `internal/proxy/proxy.go` | rule shadow gặp yêu cầu nâng cấp thì đi thẳng Nest |
| `scripts/probe/p-socket-kichban.mjs`, `p-socket-pod.mjs`, `cmd/api/kichban_socket_test.go` | bộ kịch bản và bên phát Nest |
| `cmd/api/tai_socket_test.go` | bài tải |

---

### Task 1: Giải MessagePack và ghi JSON

**Interfaces — Produces:**

```go
type khongCo struct{}                       // undefined của JS
func giaiMa(b []byte) (any, error)          // nil, bool, float64, string, thoiDiem, khongCo, []any, Doi
type thoiDiem float64                       // ms kể từ epoch, Date của JS
func ghiJSON(b []byte, v any) []byte        // = JSON.stringify
```

- [ ] **Step 1: Corpus** `scripts/probe/p-msgpack-giai.mjs` ghi `testdata/giaima.jsonl`: mỗi dòng `{hex, json}` do `notepack.io` mã hoá và `JSON.stringify(decode())` của Node. Có đủ mọi cỡ số, chuỗi, mảng, object, `Date` (32, 64, 96 bit, trước 1970, năm > 9999, `Invalid Date`), `null`, `true`, `undefined` trong mảng và object, `-0`, `NaN`, `1e21`, `1e-7`, `<>&`, U+2028, emoji, và một gói `notification:new` thật có `createdAt` là `Date`.
- [ ] **Step 2: Test hỏng** `TestGiaiMa_KhopNotepack`, `TestGiaiMa_HongKhongPanic` (cắt cụt mọi vị trí, thừa byte, độ dài khai 4 tỉ, lồng 100.000 tầng, dữ liệu nhị phân ⇒ lỗi), `FuzzGiaiMa`.
- [ ] **Step 3:** FAIL → viết (cỡ mảng và map không cấp phát theo số khai; trần 512 tầng) → PASS.
- [ ] **Step 4:** Commit `feat(sp6): giải messagepack của redis-adapter`.

### Task 2: Gói Socket.IO

**Interfaces — Produces:**

```go
type goiVao struct { loai byte; nsp string; duLieu json.RawMessage }
func docGoi(s []byte) (goiVao, error)       // phần sau "4" của Engine.IO; lỗi ⇒ đóng kết nối
func khungGoi(loai byte, nsp string, json []byte) []byte // "4"+loai+nsp+","+json, "/" thì bỏ nsp
```

- [ ] **Step 1: Corpus** `scripts/probe/p-socket-goi.mjs` đưa chuỗi qua `Decoder` thật, ghi `testdata/goi.jsonl` `{vao, loi | loai, nsp, data}`: mọi loại × có/không namespace × có/không id × dữ liệu đúng, sai kiểu, JSON hỏng, tên sự kiện bị cấm, tên là số.
- [ ] **Step 2: Test hỏng** `TestDocGoi_KhopParser` (gói nhị phân 5 và 6 là khác cố ý: Go báo lỗi), `TestKhungGoi_KhopParser`.
- [ ] **Step 3:** FAIL → viết → PASS. Commit `feat(sp6): đọc ghi gói socket.io`.

### Task 3: Kết nối

**Interfaces — Consumes:** Task 2. **Produces:**

```go
func (k *ketNoi) guiCho(o *oCam, khung []byte)  // không chặn; ổ đã rời hay kết nối đang đóng thì bỏ
func (k *ketNoi) ngatHet()                      // disconnect(true)
func (k *ketNoi) dongEm()                       // khung đóng không mã, không 41
func (k *ketNoi) catNgay()                      // cắt TCP
```

`oCam` là một socket: một kết nối trong một namespace. Khoá `k.mu` giữ danh sách ổ, hàng đợi và mốc ping. Thứ tự khoá: `khongGian.mu` trước, `k.mu` sau.

- [ ] **Step 1:** `go get github.com/coder/websocket@v1.8.15`; `git diff go.mod go.sum` chỉ có một module mới.
- [ ] **Step 2: Test hỏng** (client `coder/websocket` thô, hạn rút ngắn qua cấu hình): `TestBatTay_*` (bảng "Hành vi phải khớp", CORS không thuộc gói này), `TestPing_*` (đủ nhịp; không pong thì đóng; gia hạn một lần; pong tự ý hẹn lại; client gửi `2`), `TestKhungLa_Dong` (từng loại), `TestQuaCo_1009`, `TestKhongVaoNamespace_Dong`, `TestClientCham_HangDay_BiNgat`, `TestClientCham_KhongDoc_HetHanGhi`, `TestNgatHet_41DungThuTuRoiDong`, `TestDong_KhongRoGoroutine`.
- [ ] **Step 3:** FAIL → viết → PASS với `-race`. Trần hàng đợi 1024 gói, hạn ghi 10 giây.
- [ ] **Step 4:** Commit `feat(sp6): kết nối engine.io trên websocket`.

### Task 4: Namespace, xác thực, phòng

**Interfaces — Produces:**

```go
// authn: luật SocketAuthService
type PhienSocket struct { UserID, SID string; Exp float64 }
func (v *Verifier) XacThucSocket(ctx context.Context, token string) (PhienSocket, error)
func (v *Verifier) PhienConSong(ctx context.Context, sid string) (bool, error)
// realtime
type XacThuc interface {
	XacThucSocket(ctx context.Context, token string) (authn.PhienSocket, error)
	PhienConSong(ctx context.Context, sid string) (bool, error)
}
func (ns *khongGian) phat(phong, tru []string, khung []byte)
```

- [ ] **Step 1: Test hỏng** `TestXacThucSocket` (Redis DB 15): sai chữ ký, `alg` lạ, refresh token, thiếu `sid`, `exp` vắng, `exp` là chuỗi, hết hạn, `sub` rỗng, chỉ có `userId`, chỉ có `id`, phiên mất, phiên rỗng, blocklist, blocklist rỗng, Redis chết.
- [ ] **Step 2: Test hỏng** `TestVao_*`: 40 trước khi xác thực xong; token từ `auth`, từ header, `auth.token` null thì lấy header, token là số; hỏng ở từng namespace; hỏng khi có namespace kia; tin gửi lúc đang xác thực được trả lời sau khi đạt, bỏ khi hỏng, quá 1000 tin thì ngắt; `41` lúc đang xác thực rồi vào lại; thu hồi phiên giữa lúc vào phòng và lúc kiểm lại; token hết hạn; vào ra 1000 lần không rò phòng.
- [ ] **Step 3: Test hỏng** `TestChienDich_*`: hợp lệ, UUID hoa giữ nguyên chữ, thiếu, sai kiểu, `null`, thừa tham số, có id ack; rời phòng thì hết nhận; hai tab.
- [ ] **Step 4:** FAIL → viết → PASS với `-race`. Commit `feat(sp6): hai namespace và xác thực socket`.

### Task 5: Cầu nối Redis

**Interfaces — Produces:** `func (m *MayChu) BatDau(ctx context.Context) error` (trả về khi đã nghe được), `func (m *MayChu) DungNghe()`.

Đọc bằng `PubSub.ReceiveTimeout` trong một goroutine, không qua `Channel()`. 10 giây không tin thì gửi `PING`, thêm 10 giây im thì coi là đứt. Lỗi nào cũng đóng rồi nghe lại, chờ 100 ms tới 2 giây.

- [ ] **Step 1: Test hỏng** (Redis tạm, tiền tố riêng): `TestCau_BoPhatToiDungPhong`, `TestCau_GoiNest` (byte chụp từ adapter thật: một phòng, nhiều phòng, `except`, không phòng, `Date`), `TestCau_GoiHong_BoQua`, `TestCau_NgatPhien_TrongMotGiay` (cả JSON và msgpack; loại khác 4 bỏ qua; `close` false), `TestCau_LoatDai_KhongRoiKhongDao` (20.000 sự kiện), `TestCau_RedisDut_NgheLai` và `TestCau_RedisTreo_NgheLai` (proxy TCP cắt, treo).
- [ ] **Step 2:** FAIL → viết → PASS với `-race`. Commit `feat(sp6): cầu nối redis cho socket`.

### Task 6: Metric, tắt máy, nối vào api

**Interfaces — Produces:**

```go
func NewMayChu(ch CauHinh) *MayChu
func (m *MayChu) ServeHTTP(w http.ResponseWriter, r *http.Request)
func (m *MayChu) Tat(ctx context.Context) error // đóng mọi kết nối, không 41
func handlerAPI(d routerDeps, rt http.Handler) http.Handler // cmd/api: rt nhận "/socket.io/", còn lại buildRouter
```

Metric: `realtime_connections_open`, `realtime_slow_disconnects_total`.

- [ ] **Step 1: Test hỏng** `TestTat_KhongGui41`, `TestTat_ClientKhongDoc_TrongHan`, `TestTat_NoiMoiBiTuChoi`, `TestMetric_*`, `TestHandlerAPI_*` (đường `/socket.io/` không qua rate limit, drain, helmet, correlation; có đúng ba header CORS như Nest; `/socket.io` và đường khác vẫn vào chi).
- [ ] **Step 2:** FAIL → viết → PASS. `run()`: `BatDau` trước khi nhận HTTP, pha 1 `realtime-close`, pha 3 đóng phần nghe trước `redis-pub-close`.
- [ ] **Step 3: Ba cổng test của `cmd/api`** (route có trong chi, golden, hợp đồng guard) đọc `routes.yaml`: thêm danh sách route ngoài chi đúng một dòng, và `TestCatRealtime_BaCongVanXanh` chạy cả ba với rule đã chuyển `go`.
- [ ] **Step 4:** Commit `feat(sp6): gắn máy chủ realtime vào api`.

### Task 7: Proxy

- [ ] **Step 1: Test hỏng** trong `internal/proxy/proxy_ws_test.go`: nâng cấp đi đúng bên ở `nest` và `go`, tin hai chiều, giữ `Authorization` và query; `Reload` đổi bên cho kết nối mới, kết nối cũ ở lại bên cũ và vẫn nhận tin (cả cắt lẫn lùi); client đứt thì backend thấy đứt; rule `shadow` gặp nâng cấp thì đi Nest, không mirror.
- [ ] **Step 2:** FAIL ở ca shadow → sửa `proxy.go` → PASS.
- [ ] **Step 3:** `routes.yaml` thêm rule `GET /socket.io/` ở `mode: nest` ngay trước `*`: cắt và lùi là đổi một từ. Hành vi hiện tại không đổi.
- [ ] **Step 4:** Commit `feat(sp6): proxy chuyển tiếp websocket`.

### Task 8: Kịch bản `socket.io-client` thật

`p-socket-kichban.mjs <url>` chạy bằng `socket.io-client` của frontend và khung thô, tự ký JWT và gieo phiên. Khi cần phát hay ngắt phiên, nó in một lệnh; test Go chuyển lệnh cho **bên phát**: pod Nest (`p-socket-pod.mjs`, gateway và registry thật của `dist`) hoặc `BoPhat`, `BoNgat` của Go.

| Lượt | Máy chủ (sau proxy thật) | Bên phát |
|---|---|---|
| 1 | Nest | Nest |
| 2 | Nest | Go |
| 3 | Go | Nest |
| 4 | Go | Go |

- [ ] **Step 1:** Thử chạy `dist/main.js` nguyên vẹn trên hạ tầng tạm làm máy chủ Nest. Không chạy được thì dùng pod tối thiểu và ghi Ruling.
- [ ] **Step 2: Kịch bản:** 8 sự kiện (đúng người, đúng phòng, đúng byte dữ liệu); subscribe, unsubscribe, lỗi; hai tab; token hỏng ở từng namespace và ở cả hai trên một kết nối; token hết hạn; đăng xuất ngắt đúng phiên trong 1 giây; mất mạng rồi tự nối lại; làm mới token sau `io server disconnect`; không pong; không vào namespace; polling; namespace lạ; khung hỏng.
- [ ] **Step 3:** `TestKichBanSocket` (bật bằng `SOCKET_SONG_REDIS`) so bốn kết quả. Chỉ các mục trong bảng `khacCoY` được lệch, mỗi mục một mã `ID-`.
- [ ] **Step 4:** Commit `test(sp6): kịch bản socket nest và go`.

### Task 9: Bài tải

- [ ] **Step 1:** `TestTaiSocket` (bật bằng `TAI_SOCKET=1`, cần Redis tạm): 2.000 kết nối đọc và 50 không đọc, cùng phòng chiến dịch. Loạt `stock_update` 100 sự kiện/giây. Kiểm: độ trễ lớn nhất của người đọc < 1 giây; không mất, không đảo; 50 client chậm bị ngắt và metric đúng 50; đóng hết thì heap và số goroutine về mức đầu; tắt máy với 2.000 kết nối mở trong 27 giây.
- [ ] **Step 2:** Chạy một mình, khoảng một phút. Chạy `-race` cả gói `realtime`.
- [ ] **Step 3:** Commit `test(sp6): bài tải 2000 kết nối`.

### Task 10: Sổ, ADR, runbook, cổng cuối

- [ ] **Step 1:** `ID-064…`: không polling và bắt tay sai trả 400 sớm; kiểm lại phiên; giữ tin khi xác thực; client chậm bị ngắt; không nhận gói nhị phân. `NB-205…` cho lỗi Nest giữ nguyên, mỗi dòng có test khoá.
- [ ] **Step 2:** ADR-003 thêm mục kết quả SP6; sửa doc của gói `realtime`.
- [ ] **Step 3:** `docs/runbook-sp6-lat3.md` theo mẫu `docs/runbook-sp5-lat4.md`. Kiểm sau chỉ nối và đọc, không phát gói thử lên Redis dev.
- [ ] **Step 4:** Đọc lại toàn bộ diff theo Review Focus. `make test`, `make lint`, `kiemint.sh 3`, kịch bản và bài tải lần cuối.
- [ ] **Step 5:** Commit `docs(sp6): sổ và runbook lát 3`.

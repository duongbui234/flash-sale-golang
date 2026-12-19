# Linux, Docker/Kubernetes, Git và quy trình phát triển

## Đọc file này để làm gì

JD ghi "có kiến thức về Linux, Docker, Git và quy trình phát triển phần mềm", và phần mô tả công việc có "triển khai Docker/Kubernetes, HA, load balancing, backup/recovery", "unit test, code review, load test". Người phỏng vấn thường không hỏi định nghĩa suông mà hỏi tình huống: "service Go bị kill exit 137, bạn làm gì?", "pod nhận SIGTERM thì app phải làm gì?", "lỡ force-push mất commit thì cứu thế nào?".

File này giúp bạn:

- Hiểu Linux ở mức một backend dev cần (process, signal, file descriptor, cgroups, namespaces, epoll, OOM) và có bảng lệnh debug kèm "lệnh này trả lời câu hỏi gì".
- Viết được Dockerfile chuẩn cho dịch vụ Go và giải thích từng dòng (repo hiện **chưa có Dockerfile**, bản trong file này là đề xuất).
- Nắm Kubernetes đủ để nói về HA, probe, graceful shutdown, gắn với code shutdown 3 pha thật của dự án.
- Nói về Git và quy trình phát triển bằng ví dụ thật: spec → plan → implement, CI nhiều tầng, feature flag, rollback một dòng `routes.yaml`, postmortem sự cố readiness 503.

Quy ước nguồn: URL không có dấu † đã được mở và đọc trong phiên nghiên cứu (19/12/2026); URL có dấu † là trang chuẩn chưa mở lại trong phiên, nội dung ổn định nhưng nên kiểm lại khi trích nguyên văn.

Liên quan: goroutine, scheduler GMP, netpoller chi tiết ở [Kiến thức Go](02-kien-thuc-go.md) và [Concurrency, mạng và TLS](04-concurrency-network-tls.md); API, auth, OWASP ở [07](07-api-auth-owasp.md).

## Mục lục

1. [Linux cho backend](#1-linux-cho-backend)
2. [Docker](#2-docker)
3. [Kubernetes cơ bản cho JD](#3-kubernetes-cơ-bản-cho-jd)
4. [Git](#4-git)
5. [Quy trình phát triển](#5-quy-trình-phát-triển)

---

## 1. Linux cho backend

### 1.1 Process và thread: trong Linux đều là "task"

Linux tạo cả process lẫn thread bằng system call `clone()`. Khác nhau ở **cờ chia sẻ**:

- `fork()` (một dạng `clone` không chia sẻ gì quan trọng): process con có không gian địa chỉ riêng (copy-on-write), bảng file descriptor riêng.
- Thread: `clone()` với `CLONE_VM` (chung bộ nhớ), `CLONE_FILES` (chung bảng fd), `CLONE_SIGHAND` (chung handler signal), `CLONE_THREAD` (cùng nhóm thread, cùng PID nhìn từ ngoài)...

Nên trong `/proc/<pid>/task/` bạn thấy mỗi thread là một entry, và `top -H` hiện từng thread.

**Liên hệ Go**: một process Go có vài OS thread (M trong mô hình GMP) chạy hàng nghìn tới hàng triệu goroutine. Goroutine không phải thread của kernel: stack bắt đầu nhỏ (vài KB, tăng động), được scheduler của Go runtime chuyển trong user space, còn OS thread có stack lớn (thường cỡ MB) và context switch qua kernel. Khi goroutine chờ socket, nó "đỗ" trên netpoller (epoll) chứ không giữ thread (mục 1.8). So sánh chi tiết với event loop của Node và mô hình PHP-FPM: [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md).

### 1.2 Signal

| Signal | Số | Bắt được? | Ý nghĩa thường dùng |
|---|---|---|---|
| SIGHUP | 1 | Có | Gốc là "hangup" (mất terminal); daemon hay dùng để **nạp lại cấu hình** |
| SIGINT | 2 | Có | Ctrl-C |
| SIGQUIT | 3 | Có | Go runtime mặc định **in stack của mọi goroutine rồi thoát**, hữu ích khi debug deadlock |
| SIGKILL | 9 | **Không** | Giết ngay, không dọn dẹp |
| SIGTERM | 15 | Có | Yêu cầu kết thúc lịch sự; Docker/Kubernetes gửi khi dừng container |
| SIGSTOP | 19 | **Không** | Tạm dừng |

**Trong Go**:

```go
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
defer stop()
<-ctx.Done() // nhận SIGTERM hoặc SIGINT
// bắt đầu graceful shutdown
```

**Trong dự án**:

- [cmd/api/main.go](../../cmd/api/main.go) dùng `signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)` rồi chạy shutdown 3 pha. Comment giải thích vì sao dùng `context.Background()` chứ không dùng `ctx` của boot: `ctx` boot mang timeout, kế thừa nó sẽ biến "boot xong 30 giây" thành một SIGTERM giả.
- [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) bắt **SIGHUP để nạp lại `routes.yaml`** không cần restart. Đây là cơ chế cutover và rollback của cả cuộc migrate: đổi một dòng `mode: go` thành `mode: nest` rồi `kill -HUP <pid>`. Nạp lỗi (YAML hỏng, rule sai) thì **giữ nguyên bảng đang chạy** và log lỗi, nên một lần sửa file hỏng không làm gián đoạn routing.

```go
hup := make(chan os.Signal, 1)
signal.Notify(hup, syscall.SIGHUP)
go func() {
    for range hup {
        if err := table.Reload(routesPath); err != nil {
            logger.Error("nạp lại routes.yaml thất bại, GIỮ bảng cũ", slog.String("error", err.Error()))
            continue
        }
        logger.Info("đã nạp lại routes.yaml")
    }
}()
```

Chú ý channel có buffer 1: `signal.Notify` không chặn khi gửi, nếu channel đầy thì signal bị bỏ; buffer 1 đủ cho "có ít nhất một lần HUP đang chờ".

### 1.3 Exit code

| Exit code | Nghĩa thường gặp |
|---|---|
| 0 | Thành công |
| 1 | Lỗi chung (Go `os.Exit(1)`, `log.Fatal`) |
| 2 | Go: panic không được recover, hoặc lỗi dùng lệnh |
| 128 + n | Process bị kết thúc bởi signal số n |
| 130 | 128 + 2: SIGINT (Ctrl-C) |
| **137** | 128 + 9: **SIGKILL**, thường là bị **OOM kill** (vượt memory limit container) hoặc hết grace period rồi bị kill |
| **143** | 128 + 15: SIGTERM |

**Ví dụ thật từ dự án**: tài liệu chẩn đoán [readiness 503 ngày 16/11/2026](../superpowers/research/2026-11-16-readiness-503-diagnosis.md) ghi container Elasticsearch ở trạng thái `exited`, `ExitCode=143`, `OOMKilled=false`, `RestartCount=0`. Kết luận trong tài liệu: exit 143 phù hợp với kết thúc bằng SIGTERM, không phải OOM, nhưng không xác định được ai gửi tín hiệu. Đây là cách đọc exit code đúng mực: nói cái bằng chứng cho thấy, không suy diễn quá.

### 1.4 File descriptor và ulimit

Mỗi socket, file, pipe là một **file descriptor (fd)**. Giới hạn số fd mỗi process là `RLIMIT_NOFILE` (`ulimit -n`); vượt thì `accept`/`open` lỗi **EMFILE "too many open files"**.

Với server EDR giữ hàng chục nghìn kết nối agent lâu dài, đây là giới hạn đầu tiên đụng phải: 50.000 agent nghĩa là ít nhất 50.000 fd socket, cộng kết nối DB, Redis, file log.

```bash
ulimit -n                       # soft limit của shell hiện tại
cat /proc/<pid>/limits          # giới hạn thật của process đang chạy
ls /proc/<pid>/fd | wc -l       # số fd đang mở
lsof -p <pid> | head            # fd nào, trỏ tới đâu
```

- Từ **Go 1.19**, runtime tự nâng soft limit `RLIMIT_NOFILE` lên bằng hard limit khi khởi động. Hard limit vẫn do hệ thống đặt (systemd `LimitNOFILE=`, Docker `--ulimit nofile=`, Kubernetes theo runtime).
- Cần tính thêm: `net.core.somaxconn` (hàng đợi accept), bộ nhớ mỗi kết nối (buffer TLS, goroutine), keepalive để dọn kết nối chết.

### 1.5 /proc: cửa sổ nhìn vào kernel

| Đường dẫn | Cho biết |
|---|---|
| `/proc/<pid>/status` | VmRSS, VmSize, số thread, trạng thái |
| `/proc/<pid>/limits` | Giới hạn thật (fd, process, memory lock) |
| `/proc/<pid>/fd/` | Từng fd đang mở |
| `/proc/<pid>/task/` | Từng thread |
| `/proc/<pid>/environ` | Biến môi trường lúc khởi động (cần quyền) |
| `/proc/<pid>/oom_score`, `oom_score_adj` | Điểm OOM và mức điều chỉnh |
| `/proc/meminfo` | Bộ nhớ toàn máy, page cache |
| `/proc/loadavg` | Load average |

Tài liệu readiness 503 của dự án có một lưu ý đáng học: không suy ra endpoint Elasticsearch của Nest chỉ từ `/proc/environ`, vì ConfigModule còn nạp `.env` bên trong process; bằng chứng đúng là log của chính process đang chạy.

### 1.6 systemd

Khi chạy service trực tiếp trên VM (không container), systemd quản lý vòng đời:

```ini
# /etc/systemd/system/edr-api.service
[Unit]
Description=EDR API
After=network-online.target
Wants=network-online.target

[Service]
User=edr
Group=edr
ExecStart=/opt/edr/api
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=2
LimitNOFILE=200000
Environment=GOMEMLIMIT=900MiB
EnvironmentFile=/etc/edr/api.env
TimeoutStopSec=45
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/edr

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload && systemctl enable --now edr-api
systemctl reload edr-api        # gửi SIGHUP theo ExecReload
journalctl -u edr-api -f        # theo dõi log
journalctl -u edr-api --since "10 min ago" -p err
```

`TimeoutStopSec=45` đóng vai trò giống `terminationGracePeriodSeconds` của Kubernetes: quá hạn thì systemd gửi SIGKILL.

### 1.7 cgroups v2 và namespaces: nền của container

Container không phải máy ảo. Nó là process bình thường được kernel cô lập bằng hai cơ chế:

| Cơ chế | Câu hỏi | Ví dụ |
|---|---|---|
| **Namespaces** | Process **nhìn thấy** gì | `pid` (PID riêng, process đầu tiên là PID 1), `net` (card mạng, routing riêng), `mnt` (filesystem riêng), `uts` (hostname), `ipc`, `user` (map UID), `cgroup`, `time` |
| **cgroups** | Process **dùng được** bao nhiêu | CPU, memory, IO, số process |

cgroups v2 dùng một cây thống nhất. File quan trọng:

| File | Ý nghĩa |
|---|---|
| `cpu.max` | `quota period`, ví dụ `200000 100000` = 2 CPU |
| `memory.max` | Giới hạn cứng, vượt thì OOM kill trong cgroup |
| `memory.high` | Ngưỡng bắt đầu bị ép thu hồi bộ nhớ (throttle) |
| `pids.max` | Số process/thread tối đa |

**Liên hệ Go**: từ **Go 1.25**, nếu container có CPU limit thấp hơn số core máy, GOMAXPROCS mặc định bằng limit (làm tròn lên) và runtime cập nhật khi limit đổi (mục 2.6). Repo khai `go 1.25.0` nên được hưởng khi chạy trong container.

### 1.8 epoll và netpoller

`select`/`poll` quét toàn bộ danh sách fd mỗi lần gọi, chi phí tăng theo số fd. **epoll** để kernel giữ tập fd quan tâm và chỉ trả về fd **đã sẵn sàng**, chi phí theo số fd sẵn sàng, không theo tổng số fd. Đây là nền của mọi server mạng hiệu năng cao trên Linux (nginx, Node libuv, Go).

Go runtime có **netpoller** dùng epoll trên Linux: khi goroutine đọc socket chưa có dữ liệu, runtime đăng ký fd vào epoll, đỗ goroutine lại, và OS thread đi chạy goroutine khác; khi epoll báo fd sẵn sàng, goroutine được đưa lại vào hàng chạy. Vì vậy code Go viết kiểu blocking (`conn.Read`) mà vẫn phục vụ được rất nhiều kết nối với ít thread.

### 1.9 OOM killer và bộ nhớ

- **OOM killer**: khi hết bộ nhớ (toàn máy hoặc trong một cgroup vượt `memory.max`), kernel chọn process để giết theo `oom_score` (điều chỉnh bằng `/proc/<pid>/oom_score_adj`). Container bị kill vì vượt limit thường thoát **137**, Kubernetes hiện lý do `OOMKilled`.
- **RSS và VSZ**: VSZ (virtual size) là toàn bộ không gian địa chỉ đã ánh xạ, gồm cả vùng chưa từng chạm tới; RSS (resident set size) là phần đang thật sự nằm trong RAM. Process Go thường có VSZ lớn hơn RSS rất nhiều (runtime đặt trước vùng địa chỉ), nên **nhìn RSS** (và metric bộ nhớ của cgroup) khi đánh giá.
- **Page cache**: kernel dùng RAM rảnh để cache file đã đọc. `free` hiện cột `buff/cache` lớn là bình thường, `available` mới là con số "còn dùng được". PostgreSQL, Elasticsearch dựa nhiều vào page cache.
- **Go**: GC giải phóng heap nhưng trả bộ nhớ về OS có độ trễ; `GOMEMLIMIT` (Go 1.19) là giới hạn mềm cho GC, đặt dưới memory limit container để GC chạy mạnh hơn trước khi bị OOM kill (mục 2.6).

### 1.10 Quyền và capabilities

- `rwx` cho user/group/other; private key nên `chmod 600` và thuộc user chạy service.
- **Capabilities** chia nhỏ quyền root: `CAP_NET_BIND_SERVICE` cho phép bind cổng dưới 1024 mà không cần root. Container nên drop hết capabilities không cần.
- nftables là bộ thay thế iptables trên kernel mới (cùng nền netfilter).

### 1.11 Bảng lệnh debug: mỗi lệnh trả lời câu hỏi gì

| Lệnh | Trả lời câu hỏi |
|---|---|
| `ss -tlnp` | Process nào đang lắng nghe cổng nào? |
| `ss -tanp` | Có bao nhiêu kết nối, trạng thái gì (ESTABLISHED, TIME_WAIT, CLOSE_WAIT), của process nào? |
| `ss -tan state time-wait \| wc -l` | Có bị bão TIME_WAIT không (client mở đóng kết nối liên tục, không reuse)? |
| `lsof -p <pid>` | Process đang mở những file/socket nào? Có rò fd không? |
| `lsof -i :8180` | Ai đang dùng cổng 8180? |
| `strace -f -p <pid>` | Process đang kẹt ở system call nào (đọc socket, chờ futex, ghi file)? |
| `strace -c -p <pid>` | System call nào tốn nhiều thời gian nhất? |
| `top` / `htop` (`-H` cho thread) | Process nào ăn CPU/RAM? Load ra sao? |
| `vmstat 1` | Run queue (`r`) có dài không, có swap (`si/so`) không, CPU chờ IO (`wa`) bao nhiêu? |
| `iostat -x 1` | Đĩa có nghẽn không (`await`, `%util`)? |
| `free -h` | Còn bao nhiêu bộ nhớ dùng được (`available`), page cache bao nhiêu? |
| `df -h`, `du -sh *` | Đĩa đầy chưa, thư mục nào chiếm nhiều? |
| `journalctl -u svc -f`, `-p err` | Service log gì, có lỗi gì gần đây? |
| `dmesg -T \| grep -i -E "oom\|killed"` | Kernel có OOM kill process nào không? |
| `tcpdump -i any port 5432 -nn` | Gói tin có thật sự đi tới DB không? Ai reset kết nối? |
| `dig +short api.example.com` | DNS resolve ra IP nào? |
| `curl -v https://host/health` | Handshake TLS, header, status, thời gian từng phần ra sao? |
| `curl -v --resolve host:443:10.0.0.5 https://host/` | Gọi thẳng một backend cụ thể mà vẫn giữ SNI/Host đúng |
| `openssl s_client -connect host:443 -servername host` | Server trình cert gì, chain có đủ không, TLS version, cipher? |
| `openssl s_client -connect host:8443 -cert agent.crt -key agent.key -CAfile ca.crt` | mTLS: server có chấp nhận cert client không, lỗi ở phía nào? |
| `openssl x509 -in cert.pem -noout -text` | Cert hết hạn khi nào, SAN gồm gì, ai ký? |
| `docker inspect <container>` | Exit code, OOMKilled, restart policy, mount, env của container |

**Kịch bản debug mẫu: "Server Go chậm dần rồi lỗi too many open files"**

1. `cat /proc/<pid>/limits` xem giới hạn; `ls /proc/<pid>/fd | wc -l` xem số fd tăng theo thời gian không.
2. `ss -tanp | grep <pid> | awk '{print $1}' | sort | uniq -c`: nhiều `CLOSE_WAIT` nghĩa là **phía mình** không đóng kết nối (quên `resp.Body.Close()` trong Go là nguyên nhân kinh điển).
3. Lấy goroutine dump (SIGQUIT, hoặc pprof nếu có cổng debug nội bộ) để xem goroutine kẹt ở đâu.
4. Sửa: `defer resp.Body.Close()`, đặt timeout cho `http.Client`, giới hạn pool.

**Kịch bản debug mẫu: "Agent báo lỗi handshake mTLS"**

1. `openssl s_client -connect server:8443 -cert agent.crt -key agent.key -CAfile ca.crt` từ máy agent.
2. Đọc lỗi: `certificate verify failed` (agent không tin CA của server, hoặc server không tin CA của agent), `certificate has expired` (cert agent hết hạn, xem `openssl x509 -noout -dates`), `handshake failure` khi chưa gửi cert (server đòi cert client mà agent không gửi).
3. Kiểm đồng hồ hai máy (lệch giờ làm cert "chưa có hiệu lực").
4. Kiểm có proxy TLS inspection ở giữa không (cert server nhận được do proxy ký).

### Trong dự án (mục 1)

| Khái niệm | File | Ghi chú |
|---|---|---|
| SIGTERM/SIGINT | [cmd/api/main.go](../../cmd/api/main.go) | `signal.NotifyContext`, chạy shutdown 3 pha |
| SIGHUP reload | [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go), [routes.yaml](../../routes.yaml) | Nạp lỗi thì giữ bảng cũ |
| Đọc exit code, Docker state | [readiness 503](../superpowers/research/2026-11-16-readiness-503-diagnosis.md) | ES exit 143, OOMKilled=false |
| Không có | | pprof endpoint, systemd unit, cấu hình ulimit trong repo |

### Câu hỏi nhanh tự kiểm (mục 1)

1. Container thoát với mã 137 nghĩa là gì, kiểm thế nào?
2. Vì sao SIGKILL không thể dùng để graceful shutdown?
3. Nhiều kết nối ở trạng thái `CLOSE_WAIT` gợi ý lỗi ở phía nào?
4. Namespaces và cgroups khác nhau thế nào?
5. Vì sao Go phục vụ được nhiều kết nối với ít OS thread?

<details>
<summary>Đáp án</summary>

1. 128 + 9, bị SIGKILL; thường do OOM (vượt memory limit) hoặc hết grace period. Kiểm `docker inspect` (`OOMKilled`), `kubectl describe pod` (lý do `OOMKilled`), `dmesg` tìm dòng OOM.
2. SIGKILL không bắt được, process chết ngay, không chạy được code dọn dẹp. Graceful shutdown dựa vào SIGTERM.
3. Phía mình: đầu kia đã đóng, nhưng ứng dụng chưa gọi close (trong Go hay gặp khi quên đóng `resp.Body`).
4. Namespaces cô lập cái process nhìn thấy (PID, mạng, filesystem...); cgroups giới hạn tài nguyên process dùng được (CPU, RAM, IO, số process).
5. Goroutine chờ I/O được đỗ trên netpoller (epoll trên Linux), không giữ OS thread; scheduler của runtime chuyển goroutine trong user space.

</details>

Nguồn:
- clone(2): https://man7.org/linux/man-pages/man2/clone.2.html †
- signal(7): https://man7.org/linux/man-pages/man7/signal.7.html †
- os/signal, hành vi mặc định trong Go: https://pkg.go.dev/os/signal#hdr-Default_behavior_of_signals_in_Go_programs †
- getrlimit(2): https://man7.org/linux/man-pages/man2/getrlimit.2.html †
- proc(5): https://man7.org/linux/man-pages/man5/proc.5.html †
- Go 1.19 release notes (RLIMIT_NOFILE): https://go.dev/doc/go1.19#os-exec-extra-files †
- epoll(7): https://man7.org/linux/man-pages/man7/epoll.7.html †
- Go runtime netpoll_epoll.go: https://go.dev/src/runtime/netpoll_epoll.go †
- namespaces(7): https://man7.org/linux/man-pages/man7/namespaces.7.html †
- cgroups(7): https://man7.org/linux/man-pages/man7/cgroups.7.html †
- Kernel cgroup v2: https://docs.kernel.org/admin-guide/cgroup-v2.html †
- Kubernetes resource limits: https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/#how-pods-with-resource-limits-are-run †
- systemd.service: https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html †
- journalctl: https://www.freedesktop.org/software/systemd/man/latest/journalctl.html †
- ss(8): https://man7.org/linux/man-pages/man8/ss.8.html †
- strace(1): https://man7.org/linux/man-pages/man1/strace.1.html †
- tcpdump(1): https://www.tcpdump.org/manpages/tcpdump.1.html †
- capabilities(7): https://man7.org/linux/man-pages/man7/capabilities.7.html †
- nftables: https://wiki.nftables.org/wiki-nftables/index.php/What_is_nftables%3F †

---

## 2. Docker

**Nói thẳng trước:** repo flash-sale-golang **không có Dockerfile, `.dockerignore` hay file compose**. Ở dev, Go chạy bằng `go run`/binary trên máy (`make run-api`, `make run-proxy` trong [Makefile](../../Makefile)), còn hạ tầng dùng chung (PostgreSQL, PgBouncer cổng 6432, Redis, RabbitMQ, Elasticsearch, MinIO) chạy bằng `docker compose` nằm trong **repo NestJS**. Mọi Dockerfile và YAML trong file này là **đề xuất**.

### 2.1 Image, layer và cache

- **Image** là chồng các **layer** chỉ đọc; mỗi instruction trong Dockerfile (`RUN`, `COPY`, `ADD`) tạo một layer. **Container** là image cộng một layer ghi được ở trên cùng.
- **Cache**: Docker dùng lại layer nếu instruction và input không đổi. Một layer đổi thì **mọi layer sau mất cache**. Vì vậy copy `go.mod` + `go.sum` và chạy `go mod download` **trước** khi copy source: sửa code không làm tải lại dependency.
- `RUN --mount=type=cache,target=...` (BuildKit) giữ cache module và build giữa các lần build mà không đưa vào image.
- `.dockerignore` loại `.git`, file build, secret khỏi build context: build nhanh hơn và không vô tình copy secret vào image.

### 2.2 Dockerfile đề xuất cho dự án

Dự án có hai binary: `cmd/api` và `cmd/shadowproxy`. Bản dưới build `api`; proxy làm tương tự với `./cmd/shadowproxy`.

```dockerfile
# syntax=docker/dockerfile:1
# ĐỀ XUẤT: repo chưa có Dockerfile.

FROM golang:1.25 AS build
WORKDIR /src

# 1. Dependency trước: sửa code không làm mất cache layer này
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

# 2. Source sau
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# 3. Image chạy: không shell, không package manager, user không phải root
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
USER nonroot:nonroot
EXPOSE 8180
# exec form: /api là PID 1, nhận SIGTERM trực tiếp
ENTRYPOINT ["/api"]
```

```text
# .dockerignore (đề xuất)
.git
.github
.claude
.superpowers
docs
test/golden
**/*_test.go
*.env
.env*
```

Giải thích từng quyết định:

| Quyết định | Vì sao |
|---|---|
| Multi-stage | Stage build có toolchain Go (cỡ trăm MB), stage cuối chỉ có binary: image nhỏ, ít bề mặt tấn công |
| `CGO_ENABLED=0` | Binary tĩnh, không phụ thuộc libc, chạy được trên `distroless/static` hay `scratch` |
| `-trimpath` | Bỏ đường dẫn máy build khỏi binary (build tái lập, không lộ đường dẫn) |
| `-ldflags="-s -w"` | Bỏ symbol table và DWARF, binary nhỏ hơn (đổi lại khó debug bằng debugger) |
| `distroless/static:nonroot` | Không shell, không package manager; kẻ chiếm được process không có công cụ; chạy user không phải root |
| ENTRYPOINT dạng exec `["/api"]` | Dạng shell (`ENTRYPOINT /api`) bọc trong `/bin/sh -c`; shell là PID 1 và không chuyển tiếp signal, app không nhận SIGTERM, bị SIGKILL sau grace period |
| Không `HEALTHCHECK` dạng `curl` | Distroless không có curl; ở Kubernetes dùng probe `httpGet` |

**PID 1 và signal**: trong PID namespace, process PID 1 không có hành vi mặc định cho signal; SIGTERM không giết nó nếu nó không cài handler. Go cài handler qua `signal.NotifyContext` nên chạy làm PID 1 được. Nếu app không tự xử lý signal hay sinh process con, dùng `docker run --init` (chèn tini làm PID 1 để chuyển signal và dọn zombie).

**Múi giờ**: runbook cắt route của dự án yêu cầu container Go **cùng TZ với Nest** (route voucher, upload). Image distroless không có tzdata đầy đủ như máy dev, nên nếu cần TZ khác UTC thì phải mang theo dữ liệu múi giờ (ví dụ build với tag `timetzdata` để nhúng gói `time/tzdata` vào binary) và đặt biến `TZ`. Ngoài ra code dự án tự từ chối boot nếu `TimeZone` của phiên PostgreSQL khác UTC ([pg/selftest.go](../../internal/platform/pg/selftest.go)).

### 2.3 Docker Compose cho dev

Compose mô tả nhiều service cùng mạng. Mẫu cho một stack giống dev của dự án (đề xuất, thu gọn):

```yaml
services:
  postgres:
    image: postgres:16.15
    environment: { POSTGRES_USER: root, POSTGRES_PASSWORD: password, POSTGRES_DB: flashsale }
    volumes: [pgdata:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "root", "-d", "flashsale"]
      interval: 5s
      retries: 10
  pgbouncer:
    image: edoburu/pgbouncer   # ví dụ; repo Nest có cấu hình thật
    environment:
      DATABASE_URL: postgres://root:password@postgres:5432/flashsale
      POOL_MODE: transaction
    ports: ["6432:5432"]
    depends_on:
      postgres: { condition: service_healthy }
  redis:
    image: redis:7
  api:
    build: .
    environment:
      DATABASE_URL: postgres://root:password@pgbouncer:5432/flashsale
      REDIS_HOST: redis
    depends_on:
      pgbouncer: { condition: service_started }
      redis: { condition: service_started }
    restart: unless-stopped
volumes:
  pgdata:
```

Điểm hay hỏi:

- `depends_on` chỉ đợi container **khởi động**; muốn đợi sẵn sàng phải có `healthcheck` + `condition: service_healthy`. CI của dự án gặp đúng vấn đề này với service container Postgres: `pg_isready` qua Unix socket trả OK cả khi server tạm thời của entrypoint đang tắt, nên chuyển sang `-h 127.0.0.1` để chỉ server thật trả lời ([ci.yml](../../.github/workflows/ci.yml)).
- **Restart policy**: sự cố readiness 503 của dự án có một phần nguyên nhân là container Elasticsearch có restart policy `no` và service compose không khai `restart`; sau sự cố đổi thành `unless-stopped` (chi tiết ở mục 5.10).

### 2.4 Mạng

| Driver | Đặc điểm |
|---|---|
| bridge (mặc định) | Mạng ảo trên một host; **user-defined bridge** có DNS theo tên service (`postgres`, `redis`) |
| host | Dùng thẳng mạng của host, không cô lập cổng |
| none | Không mạng |
| overlay | Mạng nhiều host (Swarm) |

Trong container, `localhost` là chính container đó, không phải máy host. Lỗi kinh điển: app trong container cấu hình `DATABASE_URL=localhost:5432` rồi không kết nối được DB chạy ở container khác.

### 2.5 Volume và bind mount

- **Volume** do Docker quản lý (`pgdata:/var/lib/postgresql/data`), dùng cho dữ liệu cần sống lâu hơn container.
- **Bind mount** gắn thư mục host vào container, tiện cho dev (mount source), cẩn thận quyền file.
- Container nên coi filesystem là tạm thời; dữ liệu quan trọng phải ở volume hoặc dịch vụ ngoài. Tài liệu readiness 503 kiểm tra volume `es_data` giữ nguyên trước và sau khi start lại container, không recreate, không reindex.

### 2.6 Giới hạn tài nguyên và runtime Go

```bash
docker run --cpus=2 --memory=1g --ulimit nofile=200000:200000 \
  -e GOMEMLIMIT=900MiB edr-api:1.4.2
```

- **GOMAXPROCS (Go 1.25)**: nếu container có CPU limit (cgroup CPU bandwidth) thấp hơn số core, GOMAXPROCS mặc định bằng limit, làm tròn lên; runtime kiểm định kỳ và cập nhật khi limit đổi. Không dựa vào CPU request. Chỉ áp dụng khi không đặt biến `GOMAXPROCS`/không gọi `runtime.GOMAXPROCS`, và khi `go.mod` khai `go 1.25.0` trở lên. Trước 1.25, Go dùng số core của máy, container giới hạn 2 CPU trên máy 64 core sẽ có 64 P, gây throttle CPU và độ trễ đuôi cao.
- **GOMEMLIMIT (Go 1.19)**: giới hạn mềm cho GC. Đặt khoảng 90% memory limit để GC làm việc mạnh hơn khi gần chạm trần thay vì để kernel OOM kill. Không đặt bằng 100% limit vì không còn khoảng đệm cho bộ nhớ ngoài heap (stack goroutine, buffer).

### 2.7 Quét image và chuỗi cung ứng

- Quét lỗ hổng image: **Trivy**, **Docker Scout**.
- Image distroless giảm số package phải vá.
- Pin base image theo digest khi build release; ký image (cosign) và sinh SBOM là phần A03 Software Supply Chain trong [07](07-api-auth-owasp.md).

### 2.8 Secret trong container

- **Không** `COPY .env` hay `ENV JWT_SECRET=...` trong Dockerfile: secret nằm vĩnh viễn trong layer, ai pull image cũng đọc được.
- Truyền lúc chạy: biến môi trường từ secret manager, file mount (Kubernetes Secret, Docker secret).
- Secret cần lúc build (token kéo module private) dùng `RUN --mount=type=secret`, không để lại trong layer.

### Câu hỏi nhanh tự kiểm (mục 2)

1. Vì sao copy `go.mod`/`go.sum` trước khi copy source?
2. Vì sao ENTRYPOINT dạng shell làm graceful shutdown hỏng?
3. `CGO_ENABLED=0` để làm gì?
4. Go 1.25 thay đổi gì với GOMAXPROCS trong container?
5. Vì sao không nên đặt GOMEMLIMIT bằng đúng memory limit?

<details>
<summary>Đáp án</summary>

1. Để layer `go mod download` được cache; sửa code chỉ làm mất cache các layer sau, không tải lại dependency.
2. Shell `/bin/sh -c` là PID 1 và không chuyển tiếp SIGTERM cho app; app không biết phải dừng, hết grace period thì bị SIGKILL giữa chừng.
3. Build binary tĩnh không phụ thuộc libc, chạy được trên image tối giản (distroless static, scratch).
4. GOMAXPROCS mặc định theo CPU limit của cgroup (làm tròn lên) thay vì số core máy, và tự cập nhật khi limit đổi; cần `go 1.25.0` trong go.mod và không tự đặt GOMAXPROCS.
5. GOMEMLIMIT chỉ điều khiển heap do GC quản lý; còn stack, buffer, bộ nhớ ngoài heap. Đặt bằng limit thì không còn khoảng đệm, vẫn có thể bị OOM kill.

</details>

Nguồn:
- Go blog, container-aware GOMAXPROCS: https://go.dev/blog/container-aware-gomaxprocs
- Go GC guide, memory limit: https://go.dev/doc/gc-guide#Memory_limit †
- Docker multi-stage builds: https://docs.docker.com/build/building/multi-stage/ †
- Docker build cache: https://docs.docker.com/build/cache/ †
- Docker cache mounts: https://docs.docker.com/build/cache/optimize/#use-cache-mounts †
- .dockerignore: https://docs.docker.com/build/concepts/context/#dockerignore-files †
- Dockerfile ENTRYPOINT: https://docs.docker.com/reference/dockerfile/#entrypoint †
- docker run --init: https://docs.docker.com/reference/cli/docker/container/run/#init †
- pid_namespaces(7): https://man7.org/linux/man-pages/man7/pid_namespaces.7.html †
- Dockerfile HEALTHCHECK: https://docs.docker.com/reference/dockerfile/#healthcheck †
- Compose depends_on: https://docs.docker.com/reference/compose-file/services/#depends_on †
- Docker network drivers: https://docs.docker.com/engine/network/drivers/ †
- Docker volumes: https://docs.docker.com/engine/storage/volumes/ †
- Distroless: https://github.com/GoogleContainerTools/distroless †
- Trivy: https://trivy.dev/ †
- Docker Scout: https://docs.docker.com/scout/ †

---

## 3. Kubernetes cơ bản cho JD

JD có "triển khai Docker/Kubernetes, HA, load balancing, backup/recovery". Mục này đủ để nói chuyện về vận hành một dịch vụ Go trên Kubernetes, gắn với code lifecycle thật của dự án. Repo không có manifest Kubernetes; con số `terminationGracePeriodSeconds=45` lấy từ comment trong [lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go).

### 3.1 Các đối tượng chính

| Đối tượng | Vai trò |
|---|---|
| Pod | Một hoặc vài container chạy chung mạng và volume; đơn vị nhỏ nhất được lập lịch |
| Deployment | Quản lý ReplicaSet, giữ N bản sao pod, rolling update và rollback |
| StatefulSet | Pod có danh tính ổn định (tên, volume riêng): dùng cho DB, broker (Kafka, RabbitMQ), Elasticsearch |
| Service | Địa chỉ ổn định + cân bằng tải tới các pod: ClusterIP (nội bộ), NodePort, LoadBalancer, headless (không IP ảo, DNS trả từng pod, dùng cho client-side LB của gRPC) |
| Ingress | Định tuyến HTTP(S) từ ngoài vào Service theo host/path, terminate TLS |
| ConfigMap / Secret | Cấu hình và bí mật tách khỏi image; Secret mặc định chỉ base64 |
| HPA | Tự scale số pod theo CPU, memory hoặc metric tuỳ chỉnh |
| PodDisruptionBudget | Giới hạn số pod bị gián đoạn cùng lúc khi bảo trì node (drain) |

### 3.2 Liveness, readiness, startup probe

| Probe | Fail thì | Nên kiểm gì |
|---|---|---|
| **Liveness** | **Restart container** | Process còn sống và không kẹt (deadlock). **Không** kiểm dependency |
| **Readiness** | **Gỡ pod khỏi endpoints của Service** (không restart) | Có nhận traffic được không: dependency cần thiết, đang shutdown chưa |
| **Startup** | Tắt liveness/readiness cho tới khi app khởi động xong | Dùng cho app khởi động chậm |

Vì sao liveness không được kiểm DB: DB chết thì mọi pod cùng fail liveness, Kubernetes restart toàn bộ pod một cách vô ích, tạo cascade và bão kết nối khi DB vừa lên lại. Readiness mới là nơi phản ánh "có phục vụ được không".

**Trong dự án** ([internal/health](../../internal/health/module.go)):

- `GET /api/v1/health/live`: luôn 200 nếu process phục vụ được HTTP.
- `GET /api/v1/health/ready`: kiểm `SELECT 1` PostgreSQL, Redis PING, cờ kết nối RabbitMQ, cluster health Elasticsearch (`green`/`yellow` là up). Có indicator down thì **503**. Ngoài ra trả 503 **ngay khi pha 1 shutdown bắt đầu** ([readiness.go](../../internal/platform/lifecycle/readiness.go), `atomic.Bool`).
- `GET /api/v1/health` là alias của ready, giữ tương thích Nest.
- Response có `cache-control: no-cache, no-store, must-revalidate`.

Sự cố 16/11/2026 (mục 5.10) là ví dụ thật: ES dừng làm **readiness** 503 trên cả Nest, Go và proxy, còn **liveness** vẫn 200. Đúng thiết kế: nếu ES nằm trong liveness thì pod bị restart liên tục mà ES vẫn chết.

Câu hỏi đào sâu nên chuẩn bị: *"Search có FTS PostgreSQL dự phòng khi ES lỗi, vậy có nên để ES trong readiness không?"* Trả lời hợp lý: "Readiness hiện giữ nguyên hợp đồng của Nest. Nếu thiết kế lại, em tách dependency bắt buộc (PostgreSQL, Redis) khỏi dependency có fallback (ES): ES down chỉ giảm chất lượng search, nên đưa vào metric và alert chứ không gỡ pod khỏi rotation; nếu tất cả pod cùng mất ES mà cùng 503 thì toàn bộ API ngừng phục vụ dù phần lớn route không cần ES."

### 3.3 Graceful shutdown trên Kubernetes

Trình tự khi xoá pod (kiến thức chuẩn; trang pod-lifecycle không trả đủ nội dung trong phiên nghiên cứu nên chưa đối chiếu nguyên văn):

```text
t=0    Pod được đặt deletionTimestamp
       ├─ (song song, bất đồng bộ) gỡ pod khỏi endpoints của Service
       └─ chạy preStop hook
t=pre  preStop xong -> kubelet gửi SIGTERM cho container
       ... app tự dọn dẹp ...
t=45s  hết terminationGracePeriodSeconds (tính từ lúc bắt đầu xoá, gồm cả preStop)
       -> SIGKILL
```

Vì việc gỡ endpoints là bất đồng bộ, nếu app tắt ngay khi nhận SIGTERM thì vài giây đầu vẫn có request được định tuyến tới và bị lỗi. `preStop` sleep vài giây cho endpoints kịp cập nhật.

**Trong dự án**, ngân sách khớp `ShutdownService` của Nest ([shutdown.go](../../internal/platform/lifecycle/shutdown.go)):

```go
// K8s manifest đặt terminationGracePeriodSeconds=45 = 15s preStop + 2+20+5 + 3s đệm.
// ĐỔI CÁC HẰNG SỐ NÀY THÌ PHẢI ĐỔI CẢ MANIFEST.
const (
    Phase1Budget = 2 * time.Second  // ngừng nhận việc mới
    Phase2Budget = 20 * time.Second // drain việc đang bay
    Phase3Budget = 5 * time.Second  // đóng tài nguyên
)
```

| Pha | Ngân sách | Hook đăng ký trong `cmd/api` |
|---|---|---|
| 1 | 2s | `readiness-flip` (readiness 503), `http-stop-accepting` (`srv.Shutdown`) |
| 2 | 20s | `drain-http` (chờ bộ đếm request đang bay về 0), chờ các bộ ghi nền (audit, search_log) **sau** khi HTTP xong |
| 3 | 5s | `pg-close`, `redis-close`, `mq-close` |

45 = 15 (preStop) + 27 (2 + 20 + 5) + 3 (đệm). Mỗi pha chạy các hook **song song** bằng goroutine + `sync.WaitGroup`, giới hạn bằng `context.WithTimeout`, và `select` giữa "xong" và "hết hạn": hook treo không kéo dài pha, điều kiện để Kubernetes không SIGKILL giữa chừng. Thứ tự pha 2 có chủ đích: chờ HTTP xong rồi mới chờ bộ ghi search_log, vì request cuối vẫn có thể tạo việc ghi mới; chờ sớm thì bộ đếm có thể thấy 0, về sớm, và lần ghi rơi vào pha 3 khi pool PostgreSQL đã đóng (comment trong `cmd/api/wire.go`).

Proxy ([shadowproxy/main.go](../../cmd/shadowproxy/main.go)) đơn giản hơn: `srv.Shutdown(ctx)` có timeout rồi chờ các goroutine mirror còn bay.

### 3.4 Manifest mẫu (đề xuất)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 3
  strategy:
    type: RollingUpdate
    rollingUpdate: { maxSurge: 1, maxUnavailable: 0 }   # luôn đủ 3 pod phục vụ khi deploy
  selector:
    matchLabels: { app: api }
  template:
    metadata:
      labels: { app: api }
    spec:
      terminationGracePeriodSeconds: 45     # = 15 preStop + 27 ba pha + 3 đệm
      securityContext:
        runAsNonRoot: true
      containers:
      - name: api
        image: registry.example/flash-sale-api:1.4.2
        ports: [{ containerPort: 8180 }]
        env:
        - name: GOMEMLIMIT
          value: "900MiB"                   # khoảng 90% limit
        envFrom:
        - configMapRef: { name: api-config }
        - secretRef:    { name: api-secrets }
        resources:
          requests: { cpu: "500m", memory: 512Mi }
          limits:   { cpu: "2",    memory: 1Gi }  # Go 1.25: GOMAXPROCS = 2 tự động
        lifecycle:
          preStop:
            sleep: { seconds: 15 }          # action sleep: không cần binary sleep trong distroless
        startupProbe:
          httpGet: { path: /api/v1/health/live, port: 8180 }
          periodSeconds: 2
          failureThreshold: 30
        readinessProbe:
          httpGet: { path: /api/v1/health/ready, port: 8180 }
          periodSeconds: 5
          failureThreshold: 2
        livenessProbe:
          httpGet: { path: /api/v1/health/live, port: 8180 }
          periodSeconds: 10
          failureThreshold: 3
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          capabilities: { drop: ["ALL"] }
---
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: api
spec:
  minAvailable: 2
  selector:
    matchLabels: { app: api }
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: api
spec:
  scaleTargetRef: { apiVersion: apps/v1, kind: Deployment, name: api }
  minReplicas: 3
  maxReplicas: 10
  metrics:
  - type: Resource
    resource:
      name: cpu
      target: { type: Utilization, averageUtilization: 70 }
```

Ghi chú: Kubernetes có action `sleep` cho lifecycle hook (không cần binary `sleep` trong image); với phiên bản cluster cũ không có action này, dùng `httpGet` tới một endpoint chờ, hoặc xử lý độ trễ ngay trong app (dự án đã có pha 1 đánh dấu readiness 503 trước khi dừng nhận request).

### 3.5 HA, load balancing và dữ liệu

- **HA cho API stateless**: nhiều replica, trải trên nhiều node/zone (anti-affinity hoặc topology spread), PDB, readiness đúng, rolling update `maxUnavailable: 0`.
- **Load balancing**: Service ClusterIP cân bằng ở tầng kết nối (L4). HTTP/1.1 keep-alive và đặc biệt gRPC trên HTTP/2 có thể bị "ghim" vào một pod; cần headless Service + client-side LB hoặc proxy L7 (xem mục 2.11 của [07](07-api-auth-owasp.md)).
- **Stateful (DB, broker, ES)**: StatefulSet + PersistentVolume, hoặc dùng dịch vụ quản lý. Backup/recovery phải được **diễn tập khôi phục**, không chỉ có file backup.
- **Kênh agent EDR**: kết nối dài, deploy cần GOAWAY và client reconnect có backoff + jitter; scale theo số kết nối chứ không chỉ CPU.

### Câu hỏi nhanh tự kiểm (mục 3)

1. Readiness fail và liveness fail khác nhau thế nào về hậu quả?
2. Vì sao cần preStop sleep dù app đã xử lý SIGTERM?
3. Con số 45 giây trong dự án được tính thế nào?
4. Vì sao không đặt ES vào liveness?
5. StatefulSet khác Deployment ở điểm nào?

<details>
<summary>Đáp án</summary>

1. Readiness fail: pod bị gỡ khỏi endpoints, không nhận traffic mới, không restart. Liveness fail: container bị restart.
2. Gỡ pod khỏi endpoints là bất đồng bộ với việc gửi SIGTERM; preStop cho thời gian để các proxy/LB cập nhật, tránh request mới tới pod đang tắt.
3. 15 giây preStop + 27 giây ba pha (2 + 20 + 5) + 3 giây đệm.
4. ES chết thì mọi pod cùng fail liveness, bị restart vô ích mà ES vẫn chết; dependency thuộc về readiness hoặc metric/alert.
5. StatefulSet cho pod danh tính ổn định (tên có thứ tự, volume riêng gắn theo tên), khởi động và cập nhật có thứ tự; Deployment coi các pod là thay thế được cho nhau.

</details>

Nguồn:
- Kubernetes Pod lifecycle, termination: https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-termination †
- Kubernetes probes: https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/ †
- Kubernetes container lifecycle hooks (sleep action): https://kubernetes.io/docs/concepts/containers/container-lifecycle-hooks/#hook-handler-implementations †
- Kubernetes Deployments: https://kubernetes.io/docs/concepts/workloads/controllers/deployment/ †
- Kubernetes HPA: https://kubernetes.io/docs/tasks/run-application/horizontal-pod-autoscale/ †
- Kubernetes headless services: https://kubernetes.io/docs/concepts/services-networking/service/#headless-services †
- Kubernetes Secrets: https://kubernetes.io/docs/concepts/configuration/secret/ †
- Go blog, container-aware GOMAXPROCS: https://go.dev/blog/container-aware-gomaxprocs

---

## 4. Git

### 4.1 Mô hình dữ liệu: object và ref

Git là một kho **object** định danh bằng hash nội dung, cộng các **ref** trỏ vào object:

| Object | Chứa gì |
|---|---|
| blob | Nội dung một file (không có tên) |
| tree | Danh sách tên file/thư mục trỏ tới blob/tree con |
| commit | Trỏ tới một tree (ảnh chụp toàn bộ cây), commit cha, tác giả, người commit, message |
| tag (annotated) | Trỏ tới một commit, kèm tên, message, có thể có chữ ký |

- **Ref**: `refs/heads/master` (nhánh), `refs/tags/v1.0`, `refs/remotes/origin/master`. Một nhánh chỉ là con trỏ tới một commit, tạo nhánh gần như miễn phí.
- **HEAD**: ref đặc biệt trỏ tới nhánh hiện tại (hoặc thẳng một commit khi "detached HEAD").
- Vì commit chứa hash của cha và hash của tree, đổi bất kỳ thứ gì trong lịch sử đều làm đổi hash mọi commit sau đó. Đây là lý do "viết lại lịch sử" (rebase, amend) tạo commit mới chứ không sửa commit cũ.

### 4.2 Merge và rebase

```text
Trước:            A---B---C  master
                       \
                        D---E  feature

git merge feature (từ master):
                  A---B---C-------M  master
                       \         /
                        D---E----     (M là merge commit, giữ nguyên lịch sử)

git rebase master (từ feature):
                  A---B---C  master
                           \
                            D'--E'  feature   (D', E' là commit MỚI, hash mới)
```

| | Merge | Rebase |
|---|---|---|
| Lịch sử | Giữ đúng như đã xảy ra, có merge commit | Thẳng hàng, dễ đọc |
| Hash commit cũ | Không đổi | Đổi (tạo commit mới) |
| An toàn trên nhánh chung | An toàn | **Không rebase commit đã đẩy lên mà người khác đã dựa vào** |
| Giải xung đột | Một lần | Có thể nhiều lần (mỗi commit được áp lại) |

Quy tắc vàng (Pro Git): rebase nhánh cá nhân chưa chia sẻ thì thoải mái; nhánh người khác đã kéo về thì dùng merge hoặc revert.

### 4.3 Interactive rebase, cherry-pick, bisect

- `git rebase -i HEAD~5`: sửa 5 commit gần nhất trước khi chia sẻ: `squash`/`fixup` (gộp), `reword` (sửa message), `edit` (dừng để sửa), `drop` (bỏ), đổi thứ tự. Môi trường không hỗ trợ tương tác thì dùng `git commit --fixup <sha>` rồi `git rebase -i --autosquash`.
- `git cherry-pick <sha>`: áp thay đổi của một commit sang nhánh khác. Dùng để backport hotfix sang nhánh release cũ (với agent EDR on-prem, có thể phải hỗ trợ nhiều phiên bản song song).
- `git bisect`: tìm commit gây lỗi bằng tìm kiếm nhị phân. 1000 commit chỉ cần khoảng 10 bước.

```bash
git bisect start
git bisect bad HEAD           # bản hiện tại lỗi
git bisect good v1.3.0        # bản này còn tốt
git bisect run go test ./internal/search/ -run TestTimKiem   # tự động: exit 0 = good
git bisect reset
```

### 4.4 Revert, reset và reflog

| Lệnh | Làm gì | Khi nào |
|---|---|---|
| `git revert <sha>` | Tạo commit **mới** đảo ngược thay đổi | Nhánh chung, đã đẩy lên: an toàn, không viết lại lịch sử |
| `git reset --soft <sha>` | Di chuyển nhánh về sha, giữ thay đổi trong index (staged) | Gộp lại vài commit cục bộ |
| `git reset --mixed <sha>` (mặc định) | Di chuyển nhánh, giữ thay đổi trong working tree (unstaged) | Bỏ stage, làm lại commit |
| `git reset --hard <sha>` | Di chuyển nhánh, **bỏ mọi thay đổi** trong index và working tree | Vứt hết thay đổi cục bộ (cẩn thận) |

**Reflog** ghi lại mọi lần HEAD và ref cục bộ di chuyển. Lỡ `reset --hard` hay rebase hỏng, commit "mất" vẫn còn trong object store cho tới khi bị dọn:

```bash
git reflog                     # thấy: abc1234 HEAD@{2}: commit: feat: thêm idempotency
git branch cuu-ho abc1234      # hoặc git reset --hard HEAD@{2}
```

Reflog là **cục bộ**: không có trên remote, máy khác không cứu được bằng reflog của bạn.

### 4.5 Force push an toàn

- `git push --force` ghi đè ref remote bất kể trên đó có gì, có thể xoá commit người khác vừa đẩy.
- `git push --force-with-lease` chỉ ghi đè nếu ref remote **vẫn bằng giá trị mình biết** lần fetch gần nhất; có người đẩy thêm thì bị từ chối.
- Quy trình cẩn thận khi buộc phải viết lại lịch sử nhánh chung: thông báo trước, tạo backup (ví dụ `git bundle create backup.bundle --all`), viết lại, kiểm từng commit có tree giống bản cũ nếu chỉ đổi metadata, `--force-with-lease`, rồi hướng dẫn mọi người `git fetch && git reset --hard origin/<nhánh>`. Các mã commit cũ được trích trong tài liệu sẽ không còn đúng.

### 4.6 Conventional Commits và SemVer

**Conventional Commits 1.0.0**: `type(scope): mô tả`.

| Type | Ý nghĩa | Ảnh hưởng SemVer |
|---|---|---|
| `feat` | Tính năng mới | MINOR |
| `fix` | Sửa lỗi | PATCH |
| `feat!` hoặc footer `BREAKING CHANGE:` | Phá tương thích | MAJOR |
| `docs`, `test`, `refactor`, `chore`, `ci`, `perf` | Không đổi hành vi người dùng | Không bump (tuỳ quy ước) |

Dự án dùng dạng này, ví dụ các commit gần đây: `test(golden): corpus replaydiff 3c–3g phủ rule go (cách B)`, `docs(runbook): ...`.

**SemVer 2.0.0** `MAJOR.MINOR.PATCH`. Với Go module, major từ 2 trở lên phải đổi import path (`example.com/edr/v2`). Với agent EDR: SemVer cho agent + tương thích ngược giao thức (luật protobuf ở [07](07-api-auth-owasp.md)) + rollout theo vòng + rollback bằng chuyển con trỏ phiên bản, không xoá bản cũ.

### 4.7 Chiến lược nhánh

| Chiến lược | Mô tả | Hợp với |
|---|---|---|
| GitHub flow | Nhánh từ main → PR → review → merge → deploy | Web app giao liên tục, team vừa |
| Trunk-based | Commit nhỏ vào trunk thường xuyên, nhánh sống rất ngắn, feature flag che tính năng dở | Team ship nhanh, CI mạnh |
| GitFlow | `develop`, `feature/*`, `release/*`, `hotfix/*` | Sản phẩm phát hành theo phiên bản, hỗ trợ nhiều bản song song. Chính tác giả (2020) ghi chú web app giao liên tục nên dùng quy trình đơn giản hơn |

Với EDR: phần server có thể trunk-based hoặc GitHub flow; agent cài on-prem thường cần nhánh release để backport bản vá cho các phiên bản khách hàng còn chạy.

### 4.8 Quy trình Git trong dự án

- Nhánh chính là **`master`**.
- Giai đoạn SP1 tới SP3b dùng PR (ví dụ PR #45 merge vào `master` tại `efe72c4`, nhắc trong tài liệu readiness 503; [cutover-log](../cutover-log.md) có mục "PR cắt" cho từng route).
- Từ quy trình nhanh 12/2026 ([spec quy trình nhanh](../superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md)): mỗi module **một commit code lên master**, sau đó **một commit đổi `routes.yaml`** để cắt route khi dev sẵn sàng (HUP proxy, smoke). Thực chất là trunk-based với "feature flag" chính là `routes.yaml`: code Go đã nằm trên master nhưng traffic chỉ sang Go khi dòng `mode: go` được thêm.
- **CI là cổng**: mọi push chạy lint, unit, fuzz, integration, schema/sqlc drift (mục 5.3). Commit trực tiếp lên master chỉ chấp nhận được vì cổng tự động dày.

### Câu hỏi nhanh tự kiểm (mục 4)

1. Vì sao rebase làm đổi hash commit?
2. Revert và reset khác nhau thế nào, dùng cái nào trên nhánh chung?
3. Lỡ `git reset --hard` mất commit thì cứu thế nào?
4. `--force-with-lease` bảo vệ khỏi điều gì?
5. `git bisect run` dùng exit code thế nào?

<details>
<summary>Đáp án</summary>

1. Hash commit tính từ nội dung gồm hash commit cha; rebase đổi cha nên tạo commit mới với hash mới.
2. Revert tạo commit mới đảo ngược, không viết lại lịch sử: dùng trên nhánh chung. Reset di chuyển con trỏ nhánh, viết lại lịch sử: chỉ dùng cục bộ.
3. `git reflog` tìm hash commit trước khi reset, rồi `git branch <tên> <hash>` hoặc `git reset --hard <hash>`.
4. Ghi đè mất commit người khác vừa đẩy lên remote mà mình chưa fetch.
5. Exit 0 là good, 1 tới 127 (trừ 125) là bad, 125 là bỏ qua commit đó.

</details>

Nguồn:
- Pro Git, Rebasing (The Perils of Rebasing): https://git-scm.com/book/en/v2/Git-Branching-Rebasing †
- git-rebase: https://git-scm.com/docs/git-rebase †
- git-push --force-with-lease: https://git-scm.com/docs/git-push#Documentation/git-push.txt---force-with-leaseltrefnamegt †
- git-revert: https://git-scm.com/docs/git-revert †
- git-reset: https://git-scm.com/docs/git-reset †
- git-reflog: https://git-scm.com/docs/git-reflog †
- git-bisect: https://git-scm.com/docs/git-bisect †
- git-cherry-pick: https://git-scm.com/docs/git-cherry-pick †
- Trunk Based Development: https://trunkbaseddevelopment.com/ †
- GitHub flow: https://docs.github.com/en/get-started/using-github/github-flow †
- A successful Git branching model (GitFlow): https://nvie.com/posts/a-successful-git-branching-model/ †
- Conventional Commits 1.0.0: https://www.conventionalcommits.org/en/v1.0.0/ †
- Semantic Versioning 2.0.0: https://semver.org/ †
- Go module version numbering: https://go.dev/doc/modules/version-numbers †

---

## 5. Quy trình phát triển

### 5.1 Spec → plan → implement, và ADR

Quy trình của dự án là ví dụ cụ thể nhất bạn có để kể ở câu "quy trình phát triển của bạn thế nào":

| Bước | Ở đâu | Nội dung |
|---|---|---|
| Spec tổng | [2026-09-12-flash-sale-go-migration-design.md](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md) | Mục tiêu, ràng buộc, quyết định D1–D15 (vì sao sqlc + pgx, vì sao proxy tự viết...), chiến lược test, kỷ luật transaction §7.5 |
| Spec từng sub-project | `docs/superpowers/specs/` (SP1 read path, SP2 auth, SP3 mutation CRUD) | Thiết kế chi tiết, quyết định mở |
| Khảo sát | `docs/superpowers/research/` | Đo đạc hành vi Nest thật trước khi code (ví dụ khảo sát SP1, chẩn đoán readiness 503) |
| Plan | `docs/superpowers/plans/` | Từng task, từng bước, test nào đỏ trước |
| ADR | [docs/adr/](../adr/001-thu-tu-middleware-chain.md) | 001 thứ tự middleware, 002 pipeline snapshot DDL, 003 realtime tự viết, 004 bố cục thư mục |
| Sổ hợp đồng | [nest-bugs.md](../nest-bugs.md), [intentional-diffs.md](../intentional-diffs.md) | Lỗi Nest port nguyên (NB) và chỗ Go cố ý khác (ID) |
| Vận hành | [cutover-log.md](../cutover-log.md), [runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md) | Nhật ký cắt route, runbook cắt và rollback |

**ADR** (Architecture Decision Record, Michael Nygard): mỗi quyết định kiến trúc một file ngắn: bối cảnh, quyết định, hệ quả. Lợi ích: người sau biết **vì sao**, không chỉ biết **cái gì**. ADR-001 của dự án là ví dụ hay: thứ tự 5 guard toàn cục của Nest không suy ra được từ code (phụ thuộc thứ tự Nest resolve provider), nên **đo bằng probe** trên Nest đang chạy rồi chốt vào ADR; comment trong `csrf.go` trỏ ngược về ADR để không ai đổi thứ tự mà không cập nhật.

Quy trình cũng biết tự điều chỉnh: ngày 12/12/2026, quy trình "khảo sát → addendum → plan → nhiều PR" bị đánh giá là chậm cho các module CRUD còn lại, thay bằng **phiếu module một trang + corpus DTO tự sinh từ metadata Nest + replaydiff**, nhưng **giữ quy trình đầy đủ** cho route chạm ownership, xác thực lại, idempotency, outbox, tiền. Đây là câu trả lời tốt cho "bạn cân bằng tốc độ và chất lượng thế nào": giảm nghi thức ở chỗ rủi ro thấp, giữ ở chỗ rủi ro cao.

### 5.2 Kim tự tháp kiểm thử của dự án

Testing pyramid (Martin Fowler): nhiều unit test, ít integration, rất ít end-to-end. Dự án có thêm tầng đặc thù của migrate:

```text
                 /\        k6 load (dùng lại load-test/ của repo Nest, theo spec tổng)
                /  \       Shadow traffic thật: proxy mirror GET sang Go, differ so có cấu trúc
               /    \      Replaydiff: chạy cùng kịch bản lên Nest và Go, so response + dump DB + Redis
              /      \     Golden: response thật của Nest chụp lại, replay qua router Go
             /        \    Integration: PostgreSQL 16.15 + Redis 7 thật (CI service container)
            /          \   Arch test: luật phụ thuộc, luật SQL hằng (go/types)
           /____________\  Unit (-short), fuzz, corpus sinh từ Node thật
```

| Tầng | Ở đâu | Ví dụ |
|---|---|---|
| Unit | cạnh code, `go test ./... -short` | `TestTangDem_ExpireLoi_KeyKhongTTL` khoá NB-042 |
| Corpus từ Node thật | `testdata/*.jsonl` sinh bằng `scripts/probe/*.mjs` | bcrypt, JSON V8, query string, SigV4 của minio-js |
| Fuzz | `FuzzKiemCuPhap_KhopParse` (jsbody) | Vi sai bộ kiểm cú pháp và parser dựng cây |
| Arch | [test/arch](../../test/arch/rules_test.go) | `L6-sql`, handler không import pgx, `cmd/shadowproxy` không kéo driver DB |
| Integration | `make test-int` | Store với PostgreSQL thật, rate limit với Redis thật, advisory lock |
| Golden | `test/golden` | Response Nest chụp lại, so từng byte |
| Contract | `test/contract` | Cần server Go đang chạy (`GO_UPSTREAM`), không chạy trong CI |
| Replaydiff | `test/shadow/replaydiff` | SP3: 3c 1157 cặp, 3d.1 643, 3d.2 990, 3e 2375, 3f 2339, 3g 1759 cặp, đều 0 diff |
| Shadow | proxy mirror + `test/shadow/report`, `trafficgen` | So response GET thật giữa Nest và Go trước khi cắt |
| Ma trận xuyên backend | `cmd/api` với `RUN_CROSS_BACKEND=1` | X1–X8: login Nest, dùng token ở Go, refresh ở Go, dùng ở Nest |

Lưu ý trung thực: **chưa có benchmark so sánh hiệu năng Nest và Go**, không được nói "Go nhanh hơn X lần".

### 5.3 CI của dự án

[.github/workflows/ci.yml](../../.github/workflows/ci.yml), chạy trên mọi push và pull request, Go `1.25.0`:

| Job | Bước | Bảo vệ điều gì |
|---|---|---|
| `unit` | `make lint` = `go vet ./...` + gofmt (qua `find`, bỏ thư mục ẩn) + `scripts/lint-no-time-now.sh` | Lỗi tĩnh, format, cấm `time.Now()` ngoài `internal/platform/clock` (đồng hồ tiêm được, tránh lệch múi giờ) |
| | `make test` = `go test ./... -short` | Unit |
| | Fuzz `FuzzKiemCuPhap_KhopParse` 30 giây | Parser JSON không lệch giữa hai đường |
| `integration` | Service container `postgres:16.15` + `redis:7`, nạp `db/schema.sql`, `make test-int` | Store, rate limit, golden kèm fixture, replaydiff dump với DB thật |
| `schema-drift` | Checkout repo Nest bằng deploy key chỉ đọc, sinh lại `db/schema.sql` từ Prisma migrations, `make sqlc-drift` | Prisma đổi schema thành lỗi build thay vì lỗi runtime; code sqlc đã commit khớp `sqlc generate` (sqlc pin `v1.31.1`) |

Hai chi tiết đáng kể khi phỏng vấn, đều nằm trong comment của ci.yml và Makefile:

- **"Xanh im lặng" là kiểu hỏng tệ nhất**: bản đầu của job `schema-drift`, khi không checkout được repo Nest, kết thúc xanh mà không kiểm gì. Bản sửa phát `::warning::` và ghi vào job summary rằng drift **chưa được kiểm**.
- **Lệnh trong CI phải chạy đúng như local**: bản cũ chép lệnh gofmt vào YAML, chạy dưới bash thì đúng, nhưng cùng lệnh trong Makefile chạy bằng `/bin/sh` (dash) **luôn xanh** do lỗi cú pháp `read`. Sửa bằng cách CI gọi thẳng `make lint`.

**Đề xuất bổ sung** (dự án chưa có):

| Bổ sung | Vì sao |
|---|---|
| `go test -race` (ít nhất cho package có goroutine: proxy, mq, audit, search) | Race detector bắt data race lúc chạy; dự án nhiều goroutine nền (mirror, supervise AMQP, ghi audit) |
| `govulncheck ./...` | Lỗ hổng dependency mà code thực sự gọi tới (A03) |
| Coverage report | Thấy vùng chưa test, không đặt làm KPI cứng |
| Pin GitHub Actions theo commit SHA | Chống action bị chiếm quyền |
| Build và quét image (khi có Dockerfile) | Trivy, SBOM |

```yaml
  race:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.25.0' }
      - run: go test -race -short ./internal/proxy/... ./internal/platform/...
```

### 5.4 Code review

Theo Google engineering practices: reviewer ưu tiên **thiết kế, chức năng, độ phức tạp, test**, rồi mới tới đặt tên, style; thay đổi (CL) nên **nhỏ** để review được kỹ. Tự động hoá phần máy làm được (format, vet, lint, arch test) để con người tập trung vào logic. Với code concurrency: hỏi "goroutine này dừng khi nào?", "ai đóng channel?", "context có được truyền không?", "lỗi có bị nuốt không?".

### 5.5 Feature flag

Martin Fowler phân loại: release toggle (che tính năng dở), experiment toggle (A/B), ops toggle (tắt tính năng nặng khi quá tải), permission toggle (theo nhóm user). Flag không dọn sẽ thành nợ kỹ thuật.

**Trong dự án** ([featureflag/evaluator.go](../../internal/featureflag/evaluator.go)):

```go
func hashBucket(name, userID string) int {
    h := sha256.Sum256([]byte(name + ":" + userID))
    return int(binary.BigEndian.Uint32(h[:4]) % 100)
}
// danhGia: flag tắt => false; userID trong allowlist => true; role trong allowlist => true;
// rollout >= 100 => true; rollout <= 0 hoặc không có userID => false;
// còn lại: hashBucket(name, userID) < rollout_percentage
```

- Bucket **tất định** theo `name:userID`: cùng user luôn ở cùng nhóm (trải nghiệm ổn định), mỗi flag chia nhóm độc lập (vì có `name` trong hash).
- Bảng có CHECK `rollout_percentage` trong 0..100 và luật tên flag bằng regex.
- Cache cục bộ, vô hiệu hoá qua Redis Pub/Sub kênh `feature-flags:invalidate` ([invalidate.go](../../internal/featureflag/invalidate.go)).
- Ở tầng hạ tầng, `routes.yaml` của proxy đóng vai trò "flag" lớn nhất: chọn từng route đi Nest hay Go.

### 5.6 Release và rollback

- **Rollback càng rẻ càng tốt.** Trong dự án, rollback một route là **xoá một dòng (hoặc đổi `mode: nest`) trong `routes.yaml` rồi `kill -HUP` proxy**, không deploy lại, không restart. Runbook ghi thêm: dữ liệu Go đã ghi **không** bị hoàn tác, Nest đọc tiếp được vì cùng bảng, cùng dạng cột (replaydiff đã so cả trạng thái DB sau mỗi bước) ([runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md)).
- Cắt từng route, có allowlist từng route (cấm `*` ở mode shadow/go), route ghi đi thẳng nest → go vì proxy không mirror request khác GET/HEAD.
- Ở hệ thống thông thường: canary (1% → 10% → 100%), giữ bản cũ để chuyển con trỏ về, migration DB tương thích hai chiều (expand → migrate → contract) để rollback code không cần rollback schema.
- Với EDR: cập nhật agent/rule theo vòng, có chữ ký, có rollback version (A08 trong [07](07-api-auth-owasp.md)).

### 5.7 Observability

| Tín hiệu | Trong dự án |
|---|---|
| Metrics | Prometheus `client_golang` ([obs/obs.go](../../internal/platform/obs/obs.go)): counter request và histogram thời gian theo route, expose ở `/api/v1/metrics` |
| Logs | `log/slog` JSON ([log/log.go](../../internal/platform/log/log.go)), che PII bằng `MaskDeep`, access log |
| Correlation | `X-Correlation-ID` đọc từ request hoặc sinh mới, gắn vào log và trả lại trong response ([correlation.go](../../internal/platform/middleware/correlation.go)); cột `correlation_id` trong `audit_logs` |
| Health | `/health/live`, `/health/ready` |
| Traces | Chưa có tracing phân tán; outbox có cột `trace_context` (ID-040 ghi Go để null) |
| Profiling | Chưa có pprof endpoint |

Ba câu hỏi một hệ thống quan sát tốt phải trả lời nhanh: có lỗi không (metrics + alert), lỗi ở đâu (logs có correlation id), vì sao chậm (traces, profile).

### 5.8 SLO và cảnh báo

Định nghĩa SLI (ví dụ tỉ lệ request thành công, p99 latency), SLO (mục tiêu, ví dụ 99,9% request thành công trong 30 ngày), error budget (0,1% còn lại). Alert theo triệu chứng người dùng thấy (tỉ lệ lỗi, latency) thay vì theo nguyên nhân (CPU 80%). Với EDR thêm: số agent mất kết nối, độ trễ từ event tới alert, backlog hàng đợi telemetry.

### 5.9 Xử lý sự cố và postmortem blameless

Postmortem blameless (Google SRE Book): tập trung vào nguyên nhân hệ thống và cách phòng, không đổ lỗi cá nhân, để mọi người dám báo sự cố. Cấu trúc thường gặp: tóm tắt, tác động, dòng thời gian, nguyên nhân gốc, cái gì đúng, cái gì sai, hành động phòng ngừa có người chịu trách nhiệm.

### 5.10 Ví dụ thật: sự cố readiness 503 ngày 16/11/2026

Tài liệu: [docs/superpowers/research/2026-11-16-readiness-503-diagnosis.md](../superpowers/research/2026-11-16-readiness-503-diagnosis.md). Kể theo khung postmortem:

| Phần | Nội dung |
|---|---|
| Tác động | `/api/v1/health/ready` trả 503 trên Nest (`:8100`), Go (`:8180`) và proxy (`:8000`); liveness vẫn 200 |
| Phát hiện và chẩn đoán | Kiểm từng dependency độc lập: PostgreSQL (`SELECT 1` trong transaction READ ONLY), Redis PING, RabbitMQ (`ss` thấy kết nối ESTABLISHED, management API báo `running`), Elasticsearch: **kết nối bị từ chối**. Log Nest xác nhận chỉ ES down |
| Nguyên nhân trực tiếp | Container Elasticsearch đã dừng từ 08/10/2026 (`ExitCode=143`, `OOMKilled=false`), cổng 9200 không lắng nghe; không liên quan tới các thay đổi routing ngày 15–16/11 |
| Nguyên nhân hệ thống | Restart policy của container là `no`, service compose không khai `restart`: không có cơ chế tự khởi động lại. Ai gửi SIGTERM ngày 08/10 **chưa xác định** |
| Vì sao response không nói rõ ES | Chi tiết indicator nằm trong log; envelope HTTP chỉ có message chung `Service Unavailable Exception`, giữ hợp đồng Nest |
| Phục hồi | Được chủ dự án cho phép, chạy `docker start` **đúng một lần** trên container hiện có, giữ cấu hình và volume; script kiểm có deadline 120 giây; chỉ kiểm ứng dụng sau khi cluster ES `green` (trong lúc khởi động có lúc `red`). Hoàn tất trong 18,5 giây; không restart ứng dụng, không reindex, không recreate |
| Phòng ngừa | Đổi restart policy sang `unless-stopped` (cả container đang chạy và file compose ở repo Nest); thêm regression test Go `elasticsearch_ready_test.go` (lỗi mạng hoặc cluster `red` thì 503, `yellow`/`green` thì 200, phục hồi trên cùng handler, deadline và cancellation) |
| Còn mở | Nguyên nhân ES dừng ngày 08/10; chưa thử hành vi tự khởi động lại khi daemon gặp sự cố |
| Quy trình nếu tái diễn | Bật lại container hiện có, kiểm `/_cluster/health` trong 120 giây, kiểm readiness ba cổng; không tự xoá volume, recreate, reindex hay đổi cấu hình để che lỗi |

Bài học để kể:

- Chẩn đoán bằng bằng chứng (log của process đang chạy, Docker state, socket), không đoán từ cấu hình; ghi rõ cái chưa biết.
- Phục hồi tối thiểu, có giới hạn thời gian, có kiểm tra trước sau (fingerprint cấu hình, env, PID không đổi).
- Readiness đúng vai trò (gỡ khỏi rotation chứ không restart), nhưng cũng mở ra câu hỏi thiết kế: có nên để dependency có fallback (ES) làm cả API "không sẵn sàng" (mục 3.2).
- Sửa cả nguyên nhân hệ thống (restart policy) lẫn thêm test để không tái phát âm thầm.

### Câu hỏi nhanh tự kiểm (mục 5)

1. ADR khác spec ở điểm nào?
2. Vì sao commit thẳng lên master vẫn chấp nhận được trong dự án?
3. Kể ba bổ sung CI bạn đề xuất và lý do.
4. Rollback một route trong dự án làm thế nào, dữ liệu đã ghi thì sao?
5. Trong sự cố readiness 503, vì sao liveness vẫn 200 là đúng?

<details>
<summary>Đáp án</summary>

1. Spec mô tả thiết kế cả một phần việc; ADR ghi một quyết định cụ thể kèm bối cảnh và hệ quả, ngắn, bất biến theo thời gian (quyết định mới thì ADR mới).
2. Vì cổng tự động dày (lint, unit, fuzz, integration với DB thật, drift gate) và traffic chỉ sang Go khi có commit riêng đổi `routes.yaml`; code mới trên master chưa nhận traffic.
3. `-race` (nhiều goroutine nền), `govulncheck` (lỗ hổng dependency thật sự được gọi), pin Actions theo SHA (chuỗi cung ứng CI); thêm coverage và quét image khi có Dockerfile.
4. Xoá dòng hoặc đổi `mode: nest` trong `routes.yaml`, `kill -HUP` proxy, ghi vào cutover log. Dữ liệu Go đã ghi không hoàn tác, Nest đọc tiếp được vì cùng schema và replaydiff đã so trạng thái DB.
5. Liveness chỉ trả lời "process còn sống không"; process vẫn sống, chỉ dependency ES lỗi. Restart pod không sửa được ES.

</details>

Nguồn:
- Martin Fowler, Test Pyramid: https://martinfowler.com/bliki/TestPyramid.html †
- Go data race detector: https://go.dev/doc/articles/race_detector †
- Go fuzzing: https://go.dev/doc/security/fuzz/ †
- govulncheck: https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck †
- Martin Fowler, Feature Toggles: https://martinfowler.com/articles/feature-toggles.html †
- Michael Nygard, Documenting Architecture Decisions: https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions †
- Google SRE Book, Postmortem Culture: https://sre.google/sre-book/postmortem-culture/ †
- Google engineering practices, code review: https://google.github.io/eng-practices/review/ †
- Semantic Versioning: https://semver.org/ †
- GitHub Actions security hardening: https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions#using-third-party-actions †

---

## Tổng kết: khoảng trống và cách nói

| Khoảng trống | Cách nói thật | Lấp nhanh |
|---|---|---|
| Không có Dockerfile trong repo Go | "Hạ tầng dev chạy bằng compose ở repo Nest, Go chạy binary trực tiếp; em viết được Dockerfile multi-stage distroless như sau..." | Thêm Dockerfile theo mục 2.2, build và chạy thử |
| Không có manifest Kubernetes | "Code lifecycle đã thiết kế cho K8s: readiness flip, 3 pha 2/20/5 giây, grace 45 giây." | Manifest mục 3.4, thử trên kind/minikube |
| CI chưa có `-race`, `govulncheck` | "Hai bước em sẽ thêm đầu tiên." | Job mục 5.3 |
| Không có pprof, tracing | "Có metrics Prometheus, log JSON, correlation id; profiling em sẽ mở pprof trên cổng nội bộ." | Mục 5.3 của [07](07-api-auth-owasp.md) |
| Chưa benchmark Nest và Go | "Chưa đo nên em không đưa con số; mục tiêu là thay thế 1:1, k6 dùng lại bộ load test của Nest." | Chạy k6 qua proxy với hai mode |

Bộ câu hỏi luyện theo cấp: [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md), câu hỏi dự án và hành vi [13](13-cau-hoi-du-an-va-hanh-vi.md).

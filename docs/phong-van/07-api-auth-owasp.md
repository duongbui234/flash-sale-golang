# Thiết kế API (REST, gRPC), xác thực, phân quyền và OWASP Top 10

## Đọc file này để làm gì

JD của vị trí Backend Engineer, EDR Server yêu cầu "có khả năng thiết kế REST API, gRPC; hiểu biết về Authentication, Authorization và OWASP Top 10". Với một sản phẩm EDR, mảng này không phải phần phụ: server quản lý hàng nghìn tới hàng chục nghìn agent chạy quyền SYSTEM/root trên máy khách hàng, nhận lệnh từ console và đẩy lệnh xuống agent. Một lỗ phân quyền ở đây có thể biến hệ thống bảo vệ thành công cụ tấn công.

File này giúp bạn:

- Nắm cơ chế từ gốc (vì sao method này idempotent, vì sao JWT cần pin thuật toán, vì sao offset chậm, vì sao gRPC cần load balancing L7...).
- Có đoạn code Go đúng cú pháp để minh hoạ khi phỏng vấn viết bảng hoặc chia sẻ màn hình.
- Kể được dự án flash-sale-golang một cách trung thực: cái gì đã làm (JWT pin HMAC, CSRF constant-time, RBAC 62 quyền, ownership guard, recent-auth, rate limit Redis, Idempotency-Key...), cái gì chưa có (gRPC, kiểm `aud`/`iss`, govulncheck trong CI...).
- Chuẩn bị cho câu hỏi đào sâu: mỗi mục có "Câu hỏi nhanh tự kiểm"; bộ câu hỏi theo cấp ở [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md).

Quy ước nguồn: URL không có dấu † đã được mở và đọc trong phiên nghiên cứu (19/12/2026). URL có dấu † là trang chuẩn (RFC, tài liệu chính thức) chưa mở lại trong phiên, nội dung là kiến thức ổn định nhưng nên kiểm lại khi trích nguyên văn.

Liên quan: phần TLS/mTLS ở tầng giao thức (handshake, chứng chỉ, `tls.Config`) nằm ở [Concurrency, mạng và TLS](04-concurrency-network-tls.md); file này chỉ dùng mTLS dưới góc nhìn "xác thực máy". Phần PostgreSQL (index cho keyset, RLS ở tầng DB) xem thêm [PostgreSQL](05-postgresql.md).

## Mục lục

1. [REST API](#1-rest-api)
2. [gRPC và Protocol Buffers](#2-grpc-và-protocol-buffers)
3. [Authentication (xác thực)](#3-authentication-xác-thực)
4. [Authorization (phân quyền)](#4-authorization-phân-quyền)
5. [OWASP Top 10:2025 và OWASP API Security Top 10:2023](#5-owasp-top-102025-và-owasp-api-security-top-102023)
6. [Input validation, upload file, quản lý secret](#6-input-validation-upload-file-quản-lý-secret)
7. [Trong dự án: bảng đối chiếu và khoảng trống](#7-trong-dự-án-bảng-đối-chiếu-và-khoảng-trống)

---

## 1. REST API

### 1.1 Tư duy tài nguyên

REST (Representational State Transfer, Roy Fielding, 2000) mô hình hoá hệ thống thành **tài nguyên** có định danh (URI) và thao tác lên tài nguyên bằng một tập method có ngữ nghĩa chuẩn của HTTP. Thiết kế tốt bắt đầu từ danh từ, không phải động từ:

| Cách viết | Đánh giá | Lý do |
|---|---|---|
| `POST /api/v1/hosts/{id}/isolate` | Chấp nhận được | Hành động không ánh xạ gọn vào CRUD; nhiều API lớn dùng "custom method" kiểu này |
| `POST /api/v1/hosts/{id}/commands` với body `{"type":"isolate"}` | Tốt cho EDR | Lệnh là một tài nguyên có vòng đời (pending, sent, done, failed), tra cứu lại được, audit được |
| `GET /api/v1/getHostList` | Không nên | Động từ trong URL, trùng nghĩa với GET |
| `GET /api/v1/hosts?group=finance&os=windows` | Tốt | Lọc qua query string |
| `GET /api/v1/hosts/{id}/alerts` | Tốt | Quan hệ cha con rõ ràng |

Quy ước hay dùng: danh từ số nhiều, chữ thường, gạch nối (`host-groups`), lồng tối đa 2 cấp, ID không đoán được (UUID) để giảm rủi ro dò ID.

Trong dự án: các route có tiền tố `/api/v1` (ví dụ `GET /api/v1/categories/tree`, `POST /api/v1/auth/refresh`), giữ nguyên hợp đồng của NestJS vì frontend không được sửa.

### 1.2 Safe và idempotent theo RFC 9110

RFC 9110 (HTTP Semantics, 06/2022) định nghĩa hai tính chất khác nhau:

- **Safe**: client không yêu cầu đổi trạng thái server. Safe methods: `GET`, `HEAD`, `OPTIONS`, `TRACE`. Server vẫn có thể ghi log, tăng bộ đếm; "safe" nói về ý định của client.
- **Idempotent**: gửi N lần cho hiệu ứng lên trạng thái server như gửi 1 lần. Gồm các safe method cộng `PUT`, `DELETE`.

| Method | Safe | Idempotent | Dùng cho |
|---|---|---|---|
| GET | Có | Có | Đọc |
| HEAD | Có | Có | Như GET nhưng không body (kiểm tồn tại, lấy ETag) |
| OPTIONS | Có | Có | CORS preflight, liệt kê method |
| PUT | Không | Có | Thay toàn bộ tài nguyên tại URI đã biết |
| DELETE | Không | Có | Xoá |
| POST | Không | Không | Tạo mới, chạy hành động |
| PATCH | Không | Không (mặc định) | Sửa một phần |

Điểm hay bị hỏi: **idempotent không có nghĩa là cùng response**. `DELETE /hosts/123` lần 1 trả 204, lần 2 trả 404, nhưng trạng thái server sau lần 2 giống sau lần 1 (host không còn), nên vẫn idempotent.

Vì sao quan trọng: client, proxy và thư viện HTTP được phép tự retry request idempotent khi mất kết nối. POST không được retry mù, nên cần cơ chế Idempotency-Key (mục 1.9).

### 1.3 PUT và PATCH

- `PUT` gửi toàn bộ biểu diễn mới, field không gửi coi như bị xoá hoặc về mặc định. Idempotent.
- `PATCH` gửi phần thay đổi. Tính idempotent phụ thuộc định dạng patch: JSON Merge Patch (RFC 7396, `{"status":"isolated"}`) thường idempotent; JSON Patch (RFC 6902) với thao tác `add` vào cuối mảng thì không, vì mỗi lần gọi thêm một phần tử.

Trong Go, phân biệt "client không gửi field" với "client gửi null/0" là vấn đề thật khi làm PATCH: struct thường không phân biệt được. Cách hay dùng là con trỏ (`*string`), hoặc decode vào `map[string]json.RawMessage` rồi xét key nào có mặt.

```go
type PatchHost struct {
    Name  *string `json:"name"`  // nil: không đổi
    Group *string `json:"group"` // nil: không đổi
}
// Muốn phân biệt "gửi null để xoá" với "không gửi": decode thêm vào map.
func presentKeys(body []byte) (map[string]bool, error) {
    var m map[string]json.RawMessage
    if err := json.Unmarshal(body, &m); err != nil {
        return nil, err
    }
    keys := make(map[string]bool, len(m))
    for k := range m {
        keys[k] = true
    }
    return keys, nil
}
```

### 1.4 Status code cần thuộc

| Mã | Tên | Khi nào dùng | Ghi chú |
|---|---|---|---|
| 200 | OK | Đọc, sửa thành công có body | |
| 201 | Created | Tạo mới thành công | Kèm header `Location` trỏ tới tài nguyên mới |
| 202 | Accepted | Việc được nhận, chạy nền | Long-running operation (mục 1.13) |
| 204 | No Content | Thành công không body | DELETE, PUT không trả lại |
| 304 | Not Modified | `If-None-Match` khớp ETag | Tiết kiệm băng thông |
| 400 | Bad Request | Cú pháp sai, JSON hỏng | |
| 401 | Unauthorized | Thiếu hoặc sai xác thực | Thực chất là "unauthenticated"; kèm `WWW-Authenticate` |
| 403 | Forbidden | Biết là ai nhưng không có quyền | |
| 404 | Not Found | Không có tài nguyên | Có thể dùng thay 403 để không lộ sự tồn tại |
| 409 | Conflict | Xung đột trạng thái | Trùng unique, request cùng Idempotency-Key đang chạy |
| 412 | Precondition Failed | `If-Match` không khớp | Optimistic concurrency |
| 413 | Content Too Large | Body quá lớn | |
| 415 | Unsupported Media Type | Content-Type không hỗ trợ | |
| 422 | Unprocessable Content | Cú pháp đúng nhưng ngữ nghĩa sai | RFC 9110 đã đưa 422 vào chuẩn chính |
| 428 | Precondition Required | Server bắt buộc `If-Match` | RFC 6585 |
| 429 | Too Many Requests | Vượt rate limit | RFC 6585, kèm `Retry-After` |
| 500 | Internal Server Error | Lỗi không lường trước | Không lộ stack trace |
| 502 | Bad Gateway | Upstream trả lỗi | Proxy/gateway |
| 503 | Service Unavailable | Tạm không phục vụ | Readiness fail, quá tải, kèm `Retry-After` nếu biết |
| 504 | Gateway Timeout | Upstream không trả kịp | |

**401 hay 403?** 401: server không biết bạn là ai (không có token, token hết hạn, chữ ký sai). 403: server biết bạn là ai nhưng bạn không được làm việc này.

**404 thay 403?** RFC 9110 cho phép server trả 404 khi không muốn tiết lộ tài nguyên có tồn tại hay không. Với EDR đa tenant, `GET /hosts/{id}` của tenant khác nên trả 404 để kẻ tấn công không dò được ID hợp lệ.

Trong dự án: Go giữ đúng status của Nest. Ví dụ 403 `CSRF token invalid or missing` từ [csrf.go](../../internal/platform/authn/csrf.go); 401 `Token không hợp lệ` khi JWT sai; Ownership guard trả **403** khi không phải chủ ([chusohuu.go](../../internal/platform/guard/chusohuu.go)), không dùng 404. Đây là hành vi kế thừa từ Nest; nếu thiết kế mới em sẽ cân nhắc 404 cho tài nguyên của người khác.

### 1.5 Định dạng lỗi: RFC 9457 Problem Details

RFC 9457 (07/2023, thay thế RFC 7807) chuẩn hoá thân lỗi với media type `application/problem+json`. Các thành viên:

| Thành viên | Ý nghĩa |
|---|---|
| `type` | URI định danh loại lỗi, mặc định `about:blank` |
| `title` | Tóm tắt cố định cho loại lỗi (không đổi giữa các lần) |
| `status` | Mang tính tư vấn, phải trùng status HTTP thật |
| `detail` | Giải thích cho lần xảy ra này; client không nên parse |
| `instance` | URI định danh lần xảy ra |

Được phép thêm extension member (ví dụ `errors` cho lỗi validation, `traceId`); client phải bỏ qua member lạ. RFC 9457 §5 nhắc không đưa chi tiết nội bộ như stack trace vào problem details.

```go
type Problem struct {
    Type     string            `json:"type,omitempty"`
    Title    string            `json:"title"`
    Status   int               `json:"status"`
    Detail   string            `json:"detail,omitempty"`
    Instance string            `json:"instance,omitempty"`
    Errors   map[string]string `json:"errors,omitempty"`  // extension
    TraceID  string            `json:"traceId,omitempty"` // extension: correlation id
}

func writeProblem(w http.ResponseWriter, p Problem) {
    w.Header().Set("Content-Type", "application/problem+json")
    w.WriteHeader(p.Status)
    _ = json.NewEncoder(w).Encode(p)
}

// Dùng:
// writeProblem(w, Problem{
//     Type: "https://edr.example/problems/validation", Title: "Validation failed",
//     Status: 422, Errors: map[string]string{"group": "unknown host group"},
//     TraceID: correlationID(r.Context()),
// })
```

**Dự án dùng envelope riêng, không dùng RFC 9457.** Mọi response đi qua [envelope.go](../../internal/platform/httpx/envelope.go) với dạng `{"success": true|false, "data": ..., "msg": "..."}`. Key là `msg`, không phải `message`, vì đó là `ResponseDto` của Nest và frontend đọc `e.response?.data?.msg` để hiện toast. Đây là ràng buộc migrate: hợp đồng HTTP đóng băng, frontend không sửa. Cách trả lời khi bị hỏi: "Dự án em giữ envelope `{success,data,msg}` để tương thích frontend cũ. Nếu thiết kế API mới cho EDR, em sẽ dùng RFC 9457 vì có chuẩn, có `type` để client phân loại lỗi máy đọc được, và có chỗ cho `traceId` để đối chiếu log."

### 1.6 Phân trang: offset và keyset (cursor)

**Offset** (`LIMIT n OFFSET k`): đơn giản, nhảy trang được. Nhược điểm:

1. Hiệu năng: tài liệu PostgreSQL ghi rõ các dòng bị bỏ qua bởi OFFSET vẫn phải được tính trong server, nên OFFSET lớn kém hiệu quả. Trang 10.000 nghĩa là đọc rồi vứt 10.000 × n dòng.
2. Tính nhất quán: dữ liệu chèn thêm giữa hai lần gọi làm trùng hoặc sót dòng. Với bảng alert ghi liên tục, offset gần như chắc chắn sai.

**Keyset/cursor**: ghi nhớ khoá sắp xếp của dòng cuối trang trước, trang sau lấy các dòng "sau" khoá đó.

```sql
-- Index cùng thứ tự: (tenant_id, created_at DESC, id DESC)
SELECT id, severity, created_at
FROM alerts
WHERE tenant_id = $1
  AND (created_at, id) < ($2, $3)      -- so sánh row-value
ORDER BY created_at DESC, id DESC
LIMIT $4;
```

Điểm mấu chốt:

- **Cột tie-breaker duy nhất** (`id`) bắt buộc, vì nhiều dòng có thể cùng `created_at`. Thiếu nó thì nối trang bỏ sót hoặc lặp dòng.
- So sánh row-value `(a, b) < (x, y)` đi thẳng vào B-tree composite cùng thứ tự, chi phí không phụ thuộc trang sâu hay nông.
- Cursor trả cho client là chuỗi mờ (opaque), thường là base64url của JSON chứa khoá. Client không được tự dựng cursor.
- Nhược điểm: không nhảy trang tuỳ ý, không biết tổng số trang (đếm tổng là một query đắt riêng).

```go
type cursor struct {
    CreatedAt time.Time `json:"c"`
    ID        string    `json:"i"`
}

func encodeCursor(c cursor) string {
    b, _ := json.Marshal(c)
    return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
    var c cursor
    b, err := base64.RawURLEncoding.DecodeString(s)
    if err != nil {
        return c, err
    }
    err = json.Unmarshal(b, &c)
    return c, err
}
```

Nếu cần chống client sửa cursor (ví dụ cursor mang tenant), ký HMAC cursor hoặc chỉ dùng giá trị đã kiểm lại phía server.

**Trong dự án** ([pagination/cursor.go](../../internal/platform/pagination/cursor.go)):

- Format cursor: base64url **không padding** của `JSON.stringify({id, createdAt})`, đúng thứ tự key như `encodeCursor` của Nest.
- Chỉ `id` đi vào SQL; `createdAt` chỉ dùng để kiểm cursor hợp lệ. Lý do: Nest dùng kiểu cursor của Prisma (`cursor` + `skip: 1`).
- Cursor hỏng thì im lặng về trang 1 với status 200 (ghi ở NB-002 trong [sổ lỗi Nest](../nest-bugs.md)).
- Lỗi thiết kế kế thừa: NB-003, keyset kiểu Prisma lấy dòng của cursor làm mốc rồi `OFFSET 1`; nếu dòng mốc không còn thoả bộ lọc (bị ẩn, xoá mềm) thì `OFFSET 1` nuốt mất một dòng hợp lệ. Go port nguyên có test khoá, sửa sau cutover. Đây là ví dụ tốt để nói "vì sao keyset đúng phải so sánh trên giá trị khoá, không dựa vào vị trí".
- Index phục vụ listing: `idx_pv_listing ON catalog.product_view (status, deleted, created_at DESC, id DESC)` trong [db/schema.sql](../../db/schema.sql).

### 1.7 Lọc và sắp xếp: allowlist bắt buộc

Giá trị (`WHERE price > $1`) tham số hoá được. **Tên cột và hướng sắp xếp thì không**: không thể viết `ORDER BY $1`. Nếu ghép chuỗi `ORDER BY ` + `r.URL.Query().Get("sort")` thì là SQL injection. Cách đúng theo OWASP SQL Injection Prevention Cheat Sheet: ánh xạ qua allowlist.

```go
var sortAllowlist = map[string]string{
    "recent":     "created_at DESC, id DESC",
    "severity":   "severity DESC, created_at DESC, id DESC",
    "price_asc":  "min_price ASC, id ASC",
}

func orderBy(sort string) (string, error) {
    expr, ok := sortAllowlist[sort]
    if !ok {
        return "", fmt.Errorf("sort không hợp lệ: %q", sort)
    }
    return expr, nil // chuỗi literal do dev viết, không phải input
}
```

**Trong dự án** có ba lớp:

1. Sort là kiểu enum `SapXep` với bốn giá trị `recent`, `popular`, `price_asc`, `price_desc` ([productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go)), giá trị đã qua `IsEnum` ở DTO.
2. Tên định danh đi qua `pg.IdentQuote` ([pg/ident.go](../../internal/platform/pg/ident.go)), bọc `pgx.Identifier(parts).Sanitize()`: chuỗi lạ chỉ thành một tên không tồn tại (Postgres báo 42703), không bao giờ thành chữ SQL khác. FTS fallback ở [search/store_dynamic.go](../../internal/search/store_dynamic.go) dùng squirrel với `PlaceholderFormat(sq.Dollar)` để đánh số `$n`, `LIMIT` cũng bind.
3. Luật kiến trúc `L6-sql` trong [test/arch/rules_test.go](../../test/arch/rules_test.go): đối số chữ SQL của mọi sink DB phải là **hằng biên dịch**, riêng `store_dynamic.go` được dùng kết quả `ToSql()` của squirrel; squirrel chỉ được import trong `store_dynamic.go`. Luật kiểm bằng `go/types`, nên một `fmt.Sprintf` đưa vào `Query` sẽ làm test đỏ. Đây là điểm ăn tiền khi bị hỏi "làm sao bảo đảm cả team không viết SQL injection": em không dựa vào review, em biến nó thành test.

### 1.8 Versioning và vòng đời API

Ba cách phổ biến, không có RFC bắt buộc:

| Cách | Ví dụ | Ưu | Nhược |
|---|---|---|---|
| Path | `/api/v1/hosts` | Rõ, dễ route ở proxy, dễ cache | URI của cùng tài nguyên đổi theo version |
| Header/media type | `Accept: application/vnd.edr.v2+json` | URI ổn định | Khó test bằng trình duyệt, proxy cần hiểu header |
| Query | `?version=2` | Dễ thêm | Dễ quên, lẫn với tham số lọc |

Quan trọng hơn chọn cách là **chính sách deprecation**: thông báo trước, header `Deprecation` và `Sunset` (RFC 8594) để client biết ngày ngừng hỗ trợ, đo traffic còn dùng version cũ trước khi tắt.

```go
func deprecatedV1(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Sunset", "Sat, 31 Oct 2027 23:59:59 GMT")
        w.Header().Set("Link", `</api/v2/hosts>; rel="successor-version"`)
        next.ServeHTTP(w, r)
    })
}
```

Thay đổi tương thích ngược (thêm field response, thêm endpoint, thêm tham số tuỳ chọn) không cần version mới. Thay đổi phá vỡ (đổi tên field, đổi kiểu, đổi ngữ nghĩa, bỏ field) mới cần.

Trong dự án: `/api/v1`. Bản thân cuộc migrate là một bài học về "hợp đồng đóng băng": Go phải trả giống Nest tới từng byte, kể cả lỗi (sổ `docs/nest-bugs.md` có 106 dòng NB), và chỗ cố ý khác được đăng ký ở [intentional-diffs.md](../intentional-diffs.md).

### 1.9 Idempotency-Key cho POST

Bài toán: console gửi `POST /hosts/{id}/commands {"type":"isolate"}`, mạng chập chờn, client không nhận response nên gửi lại. Không có cơ chế chống lặp thì có thể tạo hai lệnh.

Mẫu của Stripe: client sinh UUID gửi trong header `Idempotency-Key`; server lưu kết quả lần đầu theo key và trả lại đúng kết quả đó cho các lần lặp; key hết hạn sau một thời gian. IETF có draft `draft-ietf-httpapi-idempotency-key-header` chuẩn hoá header này (409 khi request cùng key đang xử lý, 422 khi cùng key nhưng payload khác). Trạng thái RFC của draft này tính tới 12/2026 chưa được xác minh trong phiên nghiên cứu.

**Trong dự án** ([idempotency.go](../../internal/platform/idempotency/idempotency.go), dùng cho route ghi review ở lát 3g):

```text
Claim (một transaction):
  INSERT INTO idempotency_keys ... ON CONFLICT DO NOTHING
  ├─ chèn được          -> chạy handler như lần đầu
  └─ trùng key -> đọc dòng cũ:
       ├─ sha256(request) khác   -> 422
       ├─ COMPLETED              -> phát lại status + body đã lưu
       ├─ IN_PROGRESS, khoá < 30s -> 409
       └─ IN_PROGRESS, khoá cũ    -> chiếm lại, chạy như lần đầu
Complete (handler thành công): lưu COMPLETED + status + body
Release  (handler hoặc validation lỗi): DELETE dòng, client retry được
TTL: 24 giờ
```

Câu hỏi đào sâu hay gặp:

- *"Vì sao lưu hash request?"* Để phát hiện client dùng lại key cho payload khác (bug client hoặc tấn công), trả 422 thay vì trả nhầm kết quả cũ.
- *"Request đầu đang chạy thì sao?"* 409, client chờ rồi retry. Khoá có hạn 30 giây để process chết giữa chừng không giữ key mãi.
- *"Vì sao Release khi lỗi?"* Lỗi validation hay lỗi tạm thời không nên "đóng băng" key thành lỗi vĩnh viễn.
- *"Khác gì idempotent consumer ở MQ?"* Cùng ý tưởng ở tầng khác: HTTP dùng Idempotency-Key + UNIQUE; consumer MQ dùng bảng `platform.processed_events (event_id, consumer)` + `ON CONFLICT DO NOTHING`. Xem [MQ và search](06-mq-search.md).

### 1.10 ETag, If-Match và optimistic concurrency

Hai analyst cùng mở policy version 7, A lưu trước thành version 8, B lưu sau đè mất thay đổi của A (lost update). Giải pháp không cần khoá dài:

- `GET` trả `ETag: "7"`.
- `PUT/PATCH` gửi `If-Match: "7"`. Server chỉ cập nhật khi version hiện tại vẫn là 7, nếu không trả **412 Precondition Failed**.
- Server có thể bắt buộc `If-Match` bằng **428 Precondition Required** (RFC 6585).
- `If-None-Match` trên GET thì ngược lại: khớp ETag trả **304**, tiết kiệm băng thông.

```go
func (h *Handler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
    ifMatch := r.Header.Get("If-Match") // ví dụ `"7"`
    if ifMatch == "" {
        writeProblem(w, Problem{Title: "Precondition Required", Status: 428})
        return
    }
    ver, err := strconv.Atoi(strings.Trim(ifMatch, `"`))
    if err != nil {
        writeProblem(w, Problem{Title: "Bad If-Match", Status: 400})
        return
    }
    var newVer int
    err = h.pool.QueryRow(r.Context(),
        `UPDATE policies SET body = $1, version = version + 1
         WHERE id = $2 AND tenant_id = $3 AND version = $4
         RETURNING version`, body, id, tenantID, ver).Scan(&newVer)
    if errors.Is(err, pgx.ErrNoRows) {
        writeProblem(w, Problem{Title: "Precondition Failed", Status: 412})
        return
    }
    if err != nil {
        writeProblem(w, Problem{Title: "Internal Server Error", Status: 500})
        return
    }
    w.Header().Set("ETag", fmt.Sprintf(`"%d"`, newVer))
    w.WriteHeader(http.StatusNoContent)
}
```

Vì sao đúng dưới đồng thời: `UPDATE ... WHERE version = $4` là một câu lệnh nguyên tử; hai transaction cùng cập nhật dòng đó thì một bên chờ khoá dòng, khi bên kia commit, PostgreSQL đánh giá lại điều kiện `WHERE` trên phiên bản mới (Read Committed), `version` đã thành 8 nên bên sau không khớp dòng nào, trả `ErrNoRows`. Lưu ý `tenant_id = $3` trong cùng câu: kiểm ownership ngay trong query (mục 4.6).

Trong dự án: mẫu `UPDATE ... WHERE guard RETURNING` được dùng rộng (spec tổng §3.1 ghi Nest phải escape Prisma 63 lần cho các câu kiểu này). Dự án chưa có ETag/If-Match ở API.

### 1.11 Header cache

Định nghĩa trong RFC 9111 (HTTP Caching):

| Header | Dùng khi |
|---|---|
| `Cache-Control: no-store` | Dữ liệu nhạy cảm: token, PII, response chứa thông tin phiên. Không lưu ở đâu cả |
| `Cache-Control: private, max-age=60` | Dữ liệu theo user, chỉ trình duyệt được cache |
| `Cache-Control: public, max-age=300, s-maxage=600` | Dữ liệu công khai, CDN cache được (`s-maxage` cho cache chia sẻ) |
| `ETag` + `If-None-Match` | Revalidate rẻ, 304 khi không đổi |
| `Vary: Origin, Accept-Encoding` | Báo cache rằng response khác nhau theo header đó |

Trong dự án: endpoint health trả `cache-control: no-cache, no-store, must-revalidate` ([health/handler.go](../../internal/health/handler.go)), khớp Nest. Middleware CORS luôn đặt `Vary: Origin` ([cors.go](../../internal/platform/middleware/cors.go)).

### 1.12 Rate limit, 429 và header

- **429 Too Many Requests** + `Retry-After` là chuẩn (RFC 6585, RFC 9110).
- `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset` là quy ước phổ biến **không chuẩn**. IETF có draft `draft-ietf-httpapi-ratelimit-headers` định nghĩa field `RateLimit` và `RateLimit-Policy` (trạng thái RFC chưa xác minh).

Thuật toán hay gặp:

| Thuật toán | Ý tưởng | Ưu | Nhược |
|---|---|---|---|
| Fixed window | Đếm theo khung phút cố định (`INCR` + `EXPIRE`) | Rẻ | Dồn gấp đôi ở ranh giới khung |
| Sliding window log | Lưu mốc thời gian từng request (ZSET), đếm trong cửa sổ trượt | Chính xác | Tốn bộ nhớ theo số request |
| Token bucket | Xô có sức chứa, nạp token theo tốc độ; mỗi request tốn token | Cho phép burst có kiểm soát | Cần thao tác nguyên tử (Lua) |
| Leaky bucket | Hàng đợi chảy đều | Làm mượt tải | Thêm độ trễ |

**Trong dự án** ([ratelimit/](../../internal/platform/ratelimit/)):

- `ratelimit.go`: sliding window trên Redis ZSET, một ZSET cho mỗi `(subject, path)`. Một pipeline: `ZREMRANGEBYSCORE key 0 now-window` → `ZCARD` → `ZADD now` → `EXPIRE`. Quyết định dựa vào ZCARD đọc trước ZADD. Key và thứ tự lệnh khớp Nest tới từng ký tự vì hai backend đếm chung một key trong thời gian strangler.
- `tokenbucket.go` + [token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua): token bucket bằng Lua chạy nguyên tử trong Redis (`HMGET` tokens/updated, nạp theo thời gian trôi, trừ cost, `HMSET`, `PEXPIRE`). Thời gian `now` do client truyền vào ARGV để tránh thêm một vòng `TIME` trong cluster mode.
- Token bucket trả header `X-RateLimit-Limit/Remaining/Reset`, ghi thẳng vào map header để giữ đúng chữ hoa như Nest, vì `Header().Set` của Go canonical hoá thành `X-Ratelimit-*`. Sliding window chỉ trả 429 với thông điệp của Nest.
- **Redis lỗi thì fail-open**: log warn `rate limit: Redis lỗi, cho qua (fail-open)` rồi cho request đi. Đây là lựa chọn có chủ đích (khớp Nest) và là một ví dụ tốt cho câu hỏi OWASP A10 (mục 5): rate limit chọn fail-open vì ưu tiên sẵn sàng, còn kiểm quyền phải fail-closed.

### 1.13 Long-running operation và bulk

**LRO (Google AIP-151)**: thao tác dài (cách ly 10.000 host, thu gói forensic) không giữ HTTP request mở.

```text
POST /api/v1/operations/isolate   {"hostGroup":"finance"}
<- 202 Accepted
   Location: /api/v1/operations/7f3c...
GET /api/v1/operations/7f3c...
<- 200 {"state":"RUNNING","done":120,"total":10000}
...
<- 200 {"state":"SUCCEEDED","result":{...}}
```

Client poll hoặc nhận webhook. Operation là tài nguyên có ID, audit được, huỷ được (`POST /operations/{id}:cancel`).

**Bulk**: một request nhiều item, trả kết quả từng item (200 với mảng kết quả, hoặc 207 Multi-Status kiểu WebDAV). Bắt buộc giới hạn kích thước batch, nếu không thì rơi vào API4:2023 Unrestricted Resource Consumption.

```go
const maxBatch = 500

type BulkResult struct {
    ID     string `json:"id"`
    Status int    `json:"status"`
    Error  string `json:"error,omitempty"`
}

func (h *Handler) BulkTag(w http.ResponseWriter, r *http.Request) {
    var req struct {
        HostIDs []string `json:"hostIds"`
        Tag     string   `json:"tag"`
    }
    r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        writeProblem(w, Problem{Title: "Bad Request", Status: 400})
        return
    }
    if len(req.HostIDs) == 0 || len(req.HostIDs) > maxBatch {
        writeProblem(w, Problem{Title: "Batch size out of range", Status: 422})
        return
    }
    results := make([]BulkResult, 0, len(req.HostIDs))
    for _, id := range req.HostIDs {
        if err := h.svc.Tag(r.Context(), id, req.Tag); err != nil {
            results = append(results, BulkResult{ID: id, Status: 404, Error: "not found"})
            continue
        }
        results = append(results, BulkResult{ID: id, Status: 200})
    }
    w.Header().Set("Content-Type", "application/json")
    _ = json.NewEncoder(w).Encode(results)
}
```

### 1.14 OpenAPI và HATEOAS

- **OpenAPI Specification** là chuẩn mô tả REST API (bản 3.1 tương thích JSON Schema 2020-12). Dùng để sinh tài liệu, sinh client, kiểm request/response trong test (contract test).
- **HATEOAS** (response chứa link điều hướng) là ràng buộc của REST theo luận án Fielding, nhưng ít API thực tế làm đầy đủ. Biết để trả lời "API của bạn có thật sự RESTful không": đa số là "HTTP API theo phong cách REST".

Trong dự án: không có file OpenAPI. Hợp đồng được khoá bằng golden test (response thật của Nest chụp lại trong `test/golden/`) và contract test (`test/contract/`), một cách khoá hợp đồng chặt hơn OpenAPI ở chỗ so tới từng byte, nhưng không thay được vai trò tài liệu cho bên tích hợp.

### Trong dự án (tóm tắt mục 1)

| Khái niệm | File | Ghi chú |
|---|---|---|
| Envelope lỗi/thành công | [httpx/envelope.go](../../internal/platform/httpx/envelope.go) | `{success,data,msg}`, không theo RFC 9457 vì tương thích FE |
| Cursor pagination | [pagination/cursor.go](../../internal/platform/pagination/cursor.go) | base64url JSON `{id, createdAt}`; NB-002, NB-003 |
| Sort allowlist + quote định danh | [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go), [pg/ident.go](../../internal/platform/pg/ident.go), [test/arch/rules_test.go](../../test/arch/rules_test.go) | Enum `SapXep`, `IdentQuote`, luật `L6-sql` |
| Idempotency-Key | [idempotency.go](../../internal/platform/idempotency/idempotency.go) | 422/409/replay, TTL 24h |
| Rate limit | [ratelimit.go](../../internal/platform/ratelimit/ratelimit.go), [tokenbucket.go](../../internal/platform/ratelimit/tokenbucket.go) | Sliding window ZSET, token bucket Lua, fail-open |
| Chưa có | | ETag/If-Match, OpenAPI, LRO |

### Câu hỏi nhanh tự kiểm (mục 1)

1. DELETE lần hai trả 404 thì DELETE còn idempotent không?
2. Vì sao keyset cần cột tie-breaker?
3. Vì sao không thể viết `ORDER BY $1`, và dự án chặn SQL injection ở sort bằng gì?
4. Hai request cùng Idempotency-Key, payload khác nhau, server nên trả gì?
5. 412 và 428 khác nhau thế nào?

<details>
<summary>Đáp án</summary>

1. Còn. Idempotent nói về trạng thái server sau N lần gọi, không nói về response.
2. Vì nhiều dòng có thể cùng giá trị cột sắp xếp chính; thiếu cột duy nhất thì ranh giới trang mơ hồ, dẫn tới sót hoặc lặp dòng.
3. Tham số bind chỉ dành cho giá trị, không cho định danh. Dự án dùng enum `SapXep` (allowlist), `pg.IdentQuote` (bọc `pgx.Identifier.Sanitize`) và luật arch `L6-sql` bắt chữ SQL phải là hằng biên dịch.
4. 422 (theo draft IETF và theo cài đặt của dự án), vì key bị dùng lại cho một request khác.
5. 412: client gửi `If-Match` nhưng không khớp version hiện tại. 428: client không gửi điều kiện trong khi server bắt buộc.

</details>

Nguồn:
- RFC 9110 HTTP Semantics, §9.2 method properties, §13 conditional requests, §15 status codes: https://www.rfc-editor.org/rfc/rfc9110.html †
- RFC 9457 Problem Details: https://www.rfc-editor.org/rfc/rfc9457.html
- RFC 6585 (428, 429): https://www.rfc-editor.org/rfc/rfc6585.html †
- RFC 9111 HTTP Caching: https://www.rfc-editor.org/rfc/rfc9111.html †
- RFC 8594 Sunset: https://www.rfc-editor.org/rfc/rfc8594.html †
- PostgreSQL LIMIT/OFFSET: https://www.postgresql.org/docs/current/queries-limit.html †
- PostgreSQL row-wise comparison: https://www.postgresql.org/docs/current/functions-comparisons.html#ROW-WISE-COMPARISON †
- Use The Index, Luke, paging: https://use-the-index-luke.com/no-offset †
- OWASP SQL Injection Prevention Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/SQL_Injection_Prevention_Cheat_Sheet.html †
- Stripe idempotent requests: https://docs.stripe.com/api/idempotent_requests †
- IETF draft Idempotency-Key: https://datatracker.ietf.org/doc/draft-ietf-httpapi-idempotency-key-header/ †
- IETF draft RateLimit headers: https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/ †
- Google AIP-151 Long-running operations: https://google.aip.dev/151 †
- OWASP API Security Top 10 2023: https://api-security.owasp.org/editions/2023/en/0x11-t10/
- OpenAPI Specification: https://spec.openapis.org/oas/latest.html †
- Fielding dissertation, chương 5: https://ics.uci.edu/~fielding/pubs/dissertation/rest_arch_style.htm †

---

## 2. gRPC và Protocol Buffers

**Nói thẳng trước:** dự án flash-sale-golang **không có gRPC**. `go.mod` không có `google.golang.org/grpc`; chỉ có `google.golang.org/protobuf` ở dạng `// indirect` (bị kéo gián tiếp bởi một dependency khác), không có file `.proto` nào. Toàn bộ API là REST/JSON vì phải thay thế 1:1 backend NestJS. Mục này dạy kiến thức và một thiết kế mẫu cho kênh agent EDR, để khi bị hỏi bạn trả lời được theo kiểu: "Dự án em chưa dùng gRPC; em hiểu nó thế này; nếu làm kênh agent em sẽ thiết kế thế này."

### 2.1 gRPC là gì, vì sao chạy trên HTTP/2

gRPC là framework RPC: bạn định nghĩa service và message trong file `.proto`, công cụ `protoc` sinh code client/server cho nhiều ngôn ngữ, client gọi hàm như gọi hàm cục bộ. Dưới nắp:

- **Giao vận**: HTTP/2. Một kết nối TCP mang nhiều stream song song (multiplexing), header nén bằng HPACK, có flow control theo stream, và có **trailers** (header gửi sau body) để mang `grpc-status`, `grpc-message`.
- **Mã hoá**: Protocol Buffers (binary), gọn hơn JSON và parse nhanh hơn.
- **Deadline**: truyền trên dây bằng header `grpc-timeout` dưới dạng thời gian còn lại.

```text
Client                                  Server
  | HEADERS :path=/edr.agent.v1.AgentService/Heartbeat
  |         content-type=application/grpc, grpc-timeout=5S, authorization=...
  | DATA   [1 byte nén?][4 byte độ dài][protobuf message]
  |---------------------------------------------------->|
  |<----------------------------------------------------|
  | HEADERS :status=200
  | DATA   [protobuf response]
  | HEADERS (trailers) grpc-status=0
```

Vì trình duyệt không cho JavaScript truy cập framing HTTP/2 và trailers, gọi gRPC trực tiếp từ trình duyệt không được (mục 2.13).

### 2.2 Protobuf encoding: vì sao field 1–15 tốn một byte

Mỗi field trên dây được ghi dạng `tag + giá trị`. Tag là một varint chứa số field và kiểu wire (wire type, 3 bit). Varint dùng 7 bit dữ liệu mỗi byte, bit cao còn lại báo "còn byte sau". Trừ 3 bit wire type, một byte còn 4 bit cho số field, nên **field 1 đến 15 có tag 1 byte**, **16 đến 2047 có tag 2 byte**. Vì vậy hướng dẫn proto3 khuyên dành số 1–15 cho field xuất hiện thường xuyên.

Hệ quả thực tế:

- Trên dây **không có tên field**, chỉ có số. Đổi tên field không phá wire format (nhưng phá JSON và TextFormat, vốn dùng tên).
- Field scalar có giá trị mặc định (0, false, "") với implicit presence **không được ghi lên dây**. Sau khi parse, không phân biệt được "client đặt 0" với "client không đặt". Cần phân biệt thì dùng từ khoá `optional` hoặc wrapper type.

### 2.3 Quy tắc field number

| Quy tắc | Lý do |
|---|---|
| Field number từ 1 đến 536.870.911, duy nhất trong message | Giới hạn của định dạng |
| 19.000–19.999 dành cho implementation, `protoc` từ chối | Dành riêng |
| 1–15 cho field hay dùng | Tag 1 byte |
| **Không bao giờ đổi số** của field đang dùng | Đổi số tương đương xoá field cũ và thêm field mới; dữ liệu cũ bị hiểu sai |
| **Không bao giờ tái dùng số** của field đã xoá | Client cũ còn gửi số đó với kiểu cũ |
| Xoá field: `reserved` cả số lẫn tên | Số chặn tái dùng trên wire; tên chặn tái dùng trong JSON/TextFormat; không trộn tên và số trong cùng một câu `reserved` |

```proto
message HostInfo {
  reserved 4, 9 to 11;
  reserved "legacy_ip", "old_os";
  string agent_id = 1;
  string hostname = 2;
  OsType os = 3;
  // 4 đã xoá, không bao giờ dùng lại
  repeated string ip_addresses = 5;
}
```

### 2.4 Tiến hoá schema: an toàn và không an toàn

Với EDR, agent cài on-prem có thể không được cập nhật nhiều năm. Server mới phải nói chuyện được với agent cũ và ngược lại. Đây là chỗ protobuf mạnh, nếu tuân thủ luật:

| Thay đổi | An toàn trên wire? | Ghi chú |
|---|---|---|
| Thêm field mới (số mới) | Có | Bên cũ bỏ qua (giữ dạng unknown field) |
| Xoá field (reserve số và tên) | Có | Bên cũ gửi số đó thì bên mới coi là unknown |
| Thêm giá trị enum | Có | Bên cũ thấy giá trị lạ; code phải xử lý nhánh mặc định |
| Chuyển một field đơn vào một `oneof` mới | Có | |
| Đổi số field | Không | Dữ liệu bị hiểu thành field khác |
| Chuyển field vào `oneof` đã có | Không | |
| Đổi kiểu `int32` sang `string` | Không | Khác wire type |
| `int32`, `uint32`, `int64`, `uint64`, `bool` đổi qua lại | Tương thích nhưng có thể bị cắt giá trị | Cẩn thận tràn số |
| Đổi tên field | Có trên wire | Phá JSON, TextFormat, reflection theo tên |

### 2.5 Enum 0, presence và unknown fields

- **Enum**: giá trị đầu tiên bắt buộc là 0, đặt tên `XXX_UNSPECIFIED` (hoặc `XXX_UNKNOWN`), không mang nghĩa nghiệp vụ. Lý do: field enum không được set sẽ đọc ra 0; nếu 0 là `SEVERITY_LOW` thì "quên set" trông giống "mức thấp", một lỗi im lặng nguy hiểm cho EDR.

```proto
enum Severity {
  SEVERITY_UNSPECIFIED = 0;
  SEVERITY_LOW = 1;
  SEVERITY_MEDIUM = 2;
  SEVERITY_HIGH = 3;
  SEVERITY_CRITICAL = 4;
}
```

- **Unknown fields**: proto3 giữ field không biết khi parse và ghi lại khi serialize. Nhờ vậy một proxy hay service trung gian cũ chuyển tiếp message mới mà không làm rơi field. Nhưng nếu chuyển qua JSON hoặc copy từng field sang struct khác thì unknown field mất.
- **Presence**: field scalar có `optional` thì Go sinh con trỏ, phân biệt được "không set". Với cấu hình policy (ví dụ `max_cpu_percent`), "không set" (dùng mặc định) khác hẳn "set 0" (tắt).

### 2.6 Bốn kiểu RPC

| Kiểu | Cú pháp | Ví dụ EDR |
|---|---|---|
| Unary | `rpc Enroll(Req) returns (Resp)` | Đăng ký agent, heartbeat |
| Server streaming | `rpc Watch(Req) returns (stream Event)` | Console theo dõi alert realtime |
| Client streaming | `rpc Upload(stream Chunk) returns (Summary)` | Agent đẩy file forensic theo chunk |
| Bidirectional streaming | `rpc Session(stream Up) returns (stream Down)` | Telemetry lên, lệnh/policy xuống trên cùng kết nối |

Bidi stream là lý do lớn để chọn gRPC cho kênh agent: agent nằm sau NAT/firewall của khách hàng, server không chủ động mở kết nối vào được. Agent mở một stream đi ra, server dùng chính stream đó để đẩy lệnh xuống.

### 2.7 Deadline và cancellation

- **gRPC mặc định không có deadline**. Client không đặt thì có thể chờ vô hạn. Tài liệu gRPC khuyên luôn đặt deadline thực tế và kiểm bằng load test.
- Hết deadline: client nhận `DEADLINE_EXCEEDED`; phía server call bị huỷ (`CANCELLED`) và ứng dụng phải dừng việc đã spawn; việc dài phải định kỳ kiểm cancellation.
- **Lan truyền**: khi server gọi tiếp downstream, Go và Java lan truyền deadline mặc định; deadline gửi dạng thời gian còn lại để tránh lệch đồng hồ giữa máy.
- Trong grpc-go, deadline và cancel đi qua `context.Context` của handler. Truyền chính `ctx` đó vào pgx, HTTP client, Redis là cách lan truyền.

```go
// Client: luôn đặt deadline
ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
defer cancel()
resp, err := client.Heartbeat(ctx, &agentv1.HeartbeatRequest{AgentId: id})
if status.Code(err) == codes.DeadlineExceeded {
    // retry có backoff, hoặc báo lỗi
}

// Server: dùng ctx của handler cho mọi lời gọi xuống dưới
func (s *server) Heartbeat(ctx context.Context, req *agentv1.HeartbeatRequest) (*agentv1.HeartbeatResponse, error) {
    // ctx đã mang deadline của client; pgx sẽ huỷ query khi ctx hết hạn
    if _, err := s.pool.Exec(ctx,
        `UPDATE agents SET last_seen = now() WHERE id = $1`, agentIDFrom(ctx)); err != nil {
        if ctx.Err() != nil {
            return nil, status.FromContextError(ctx.Err()).Err()
        }
        return nil, status.Error(codes.Internal, "internal error")
    }
    return &agentv1.HeartbeatResponse{}, nil
}
```

Liên hệ dự án (cùng nguyên lý, khác giao thức): dự án truyền `r.Context()` xuống pgx/Redis, đặt `ReadHeaderTimeout` 10 giây, và dùng `context.WithoutCancel` + `WithTimeout` cho việc nền phải sống sót khi client ngắt (ghi audit, ghi search_log). Xem [Concurrency, mạng và TLS](04-concurrency-network-tls.md).

### 2.8 Status code của gRPC

| Mã | Số | Ý nghĩa | HTTP gần tương đương |
|---|---|---|---|
| OK | 0 | Thành công | 200 |
| CANCELLED | 1 | Bị huỷ (thường do client) | 499 (không chuẩn) |
| UNKNOWN | 2 | Lỗi không rõ | 500 |
| INVALID_ARGUMENT | 3 | Tham số sai | 400 |
| DEADLINE_EXCEEDED | 4 | Hết hạn | 504 |
| NOT_FOUND | 5 | Không tìm thấy | 404 |
| ALREADY_EXISTS | 6 | Đã tồn tại | 409 |
| PERMISSION_DENIED | 7 | Không có quyền | 403 |
| RESOURCE_EXHAUSTED | 8 | Hết quota, quá tải | 429 |
| FAILED_PRECONDITION | 9 | Trạng thái hệ thống không cho phép | 400/412 |
| ABORTED | 10 | Bị huỷ do xung đột (ví dụ tx) | 409 |
| OUT_OF_RANGE | 11 | Ngoài phạm vi | 400 |
| UNIMPLEMENTED | 12 | Không cài | 501 |
| INTERNAL | 13 | Lỗi nội bộ | 500 |
| UNAVAILABLE | 14 | Tạm thời không dùng được, nên retry | 503 |
| DATA_LOSS | 15 | Mất dữ liệu | 500 |
| UNAUTHENTICATED | 16 | Chưa xác thực | 401 |

Phân biệt hay bị hỏi: `UNAVAILABLE` thường là lỗi tạm thời, retry được (có backoff); `FAILED_PRECONDITION` thì retry vô ích cho tới khi trạng thái hệ thống đổi; `ABORTED` retry ở mức cao hơn (cả transaction). Lỗi giàu thông tin dùng `google.rpc.Status` với details như `BadRequest`, `RetryInfo`, `ErrorInfo`.

### 2.9 Metadata và interceptor

- **Metadata**: cặp key-value như HTTP header. Key kết thúc bằng `-bin` là giá trị binary. Dùng cho token, correlation id, phiên bản agent.
- **Interceptor**: middleware của gRPC. Có bốn loại (unary/stream × client/server). grpc-go nối chuỗi bằng `grpc.ChainUnaryInterceptor` và `grpc.ChainStreamInterceptor`. Dùng cho auth, logging, metrics, recover panic, rate limit.

So sánh với dự án: dự án dùng middleware `func(http.Handler) http.Handler` với chi v5, thứ tự được chốt bằng ADR ([ADR-001](../adr/001-thu-tu-middleware-chain.md)): đảo thứ tự JWT và CSRF làm 401 thành 403 khi thiếu cả hai. Interceptor gRPC cũng có bài toán thứ tự y hệt: recover phải ngoài cùng, auth trước logging nếu muốn log danh tính.

### 2.10 Keepalive và giới hạn message

- **Keepalive** gửi HTTP/2 PING để phát hiện kết nối chết và giữ NAT/proxy không cắt kết nối idle. Server có enforcement policy: client ping dày quá sẽ bị đóng bằng GOAWAY `too_many_pings`. Hai phía phải cấu hình khớp nhau.
- **Giới hạn message nhận mặc định của grpc-go là 4 MiB** (`grpc.MaxRecvMsgSize` ở server, `grpc.MaxCallRecvMsgSize` ở client). Payload lớn (memory dump, file nghi vấn) nên chia chunk qua client streaming, không nâng giới hạn vô tội vạ (mỗi message lớn chiếm bộ nhớ server).

Con số mặc định cụ thể của keepalive trong grpc-go không được đo lại trong phiên nghiên cứu; khi trả lời, nói nguyên lý và "em sẽ đọc tài liệu keepalive và đặt tường minh cả hai phía".

### 2.11 Load balancing: cái bẫy kinh điển

Một kết nối HTTP/2 sống lâu mang mọi request của client. Load balancer L4 (TCP) chỉ cân bằng **lúc mở kết nối**, nên mọi RPC của một client bị ghim vào một backend. Hậu quả: scale thêm pod mà tải không chia; pod mới gần như rảnh.

Giải pháp:

| Cách | Mô tả | Khi nào |
|---|---|---|
| Client-side LB | Client resolve nhiều địa chỉ (ví dụ DNS headless Service của Kubernetes) và dùng policy `round_robin` | Service nội bộ, client do mình viết |
| Proxy L7 hiểu HTTP/2 | Envoy, Linkerd cân bằng theo từng RPC | Không kiểm soát client, cần policy tập trung |
| Chấp nhận ghim + giới hạn tuổi kết nối | Server đặt tuổi tối đa kết nối, gửi GOAWAY để client mở lại | Kênh agent: mỗi agent một stream dài, phân bố đều theo số agent là đủ |

Với kênh agent EDR, "ghim" lại là điều mong muốn: một agent giữ một stream với một server. Vấn đề chuyển thành: khi một server chết hoặc deploy, hàng nghìn agent reconnect cùng lúc (mục 2.17).

### 2.12 Health checking và reflection

- Health API chuẩn `grpc.health.v1.Health`: `Check` (unary, cho LB/monitor) và `Watch` (streaming). Trạng thái `SERVING`/`NOT_SERVING` theo tên service; tên rỗng `""` nghĩa là cả server. Nên chuyển sang `NOT_SERVING` khi bắt đầu shutdown để LB ngừng gửi việc mới, giống cách dự án đánh dấu readiness 503 ngay pha 1 ([readiness.go](../../internal/platform/lifecycle/readiness.go)).
- Kubernetes hỗ trợ probe gRPC native (`grpc:` trong liveness/readiness probe) dùng chính health protocol này.
- **Server reflection** cho phép `grpcurl` liệt kê service và method. Tiện khi dev, nhưng nên tắt hoặc bảo vệ ở production (liên quan API9:2023 Improper Inventory Management).

### 2.13 Đưa gRPC ra trình duyệt và REST

| Công cụ | Làm gì |
|---|---|
| gRPC-Web + proxy (Envoy) | Trình duyệt gọi qua giao thức gRPC-Web, proxy dịch sang gRPC |
| grpc-gateway | Sinh reverse proxy REST/JSON từ annotation `google.api.http` trong `.proto` |
| Connect (connectrpc.com) | Một handler `net/http` chuẩn phục vụ cùng lúc giao thức gRPC, gRPC-Web và Connect, chạy trên cả HTTP/1.1 và HTTP/2 |

Một định nghĩa proto phục vụ được cả agent (gRPC) lẫn console/SOAR (REST/JSON) là phương án gọn cho EDR.

### 2.14 REST hay gRPC: bảng quyết định

| Tiêu chí | REST/JSON | gRPC |
|---|---|---|
| Client là trình duyệt, bên thứ ba, webhook | Tốt nhất | Cần gateway/gRPC-Web |
| Agent ↔ server, service ↔ service | Được | Tốt nhất |
| Streaming hai chiều | Phải dùng WebSocket/SSE riêng | Có sẵn |
| Schema chặt, sinh code nhiều ngôn ngữ | OpenAPI (tuỳ chọn) | Bắt buộc qua `.proto` |
| Băng thông lớn (telemetry) | JSON dài, parse chậm hơn | Binary gọn |
| Debug bằng curl, đọc bằng mắt | Dễ | Cần grpcurl, reflection |
| Cache HTTP, CDN | Dùng được | Không |
| Middlebox doanh nghiệp, TLS inspection | Ít vấn đề | Một số middlebox chặn hoặc làm hỏng HTTP/2 |
| Load balancing | L4 đủ | Cần L7 hoặc client-side |

Kết luận cho EDR: **gRPC trên mTLS cho kênh agent và service nội bộ; REST/JSON cho console web, SIEM, SOAR, tích hợp bên ngoài.**

### 2.15 Thiết kế mẫu: `.proto` cho agent EDR

```proto
syntax = "proto3";

package edr.agent.v1;

option go_package = "example.com/edr/gen/agent/v1;agentv1";

import "google/protobuf/timestamp.proto";

// Kênh agent <-> server. Enroll chạy trên TLS một chiều kèm enrollment token;
// mọi RPC còn lại yêu cầu mTLS với cert do CA của server cấp lúc Enroll.
service AgentService {
  // Unary: agent gửi CSR + enrollment token, nhận cert ngắn hạn.
  rpc Enroll(EnrollRequest) returns (EnrollResponse);

  // Unary: báo sống, kèm phiên bản và trạng thái để server biết cấu hình.
  rpc Heartbeat(HeartbeatRequest) returns (HeartbeatResponse);

  // Bidi: agent đẩy batch telemetry, server trả ack theo seq để agent xoá buffer.
  rpc StreamTelemetry(stream TelemetryBatch) returns (stream TelemetryAck);

  // Bidi: server đẩy lệnh/policy xuống, agent trả kết quả lên.
  rpc CommandChannel(stream CommandResult) returns (stream Command);
}

enum OsType {
  OS_TYPE_UNSPECIFIED = 0;
  OS_TYPE_WINDOWS = 1;
  OS_TYPE_LINUX = 2;
}

message EnrollRequest {
  string enrollment_token = 1;  // ngắn hạn, gắn tenant
  bytes csr_der = 2;            // agent tự sinh keypair, private key không rời máy
  string hostname = 3;
  OsType os = 4;
  string agent_version = 5;     // SemVer, dùng cho capability negotiation
  repeated string capabilities = 6;
}

message EnrollResponse {
  string agent_id = 1;
  bytes cert_der = 2;           // cert ngắn hạn, agent_id nằm trong SAN
  bytes ca_chain_der = 3;
  google.protobuf.Timestamp not_after = 4;
}

message HeartbeatRequest {
  string agent_version = 1;
  uint64 policy_version = 2;    // server so để biết cần đẩy policy mới không
  uint32 queued_events = 3;     // backlog trong buffer cục bộ
}

message HeartbeatResponse {
  uint32 next_heartbeat_seconds = 1; // server điều tiết nhịp, chống bão heartbeat
  bool policy_outdated = 2;
}

message Event {
  google.protobuf.Timestamp ts = 1;
  string type = 2;              // process_start, net_connect, file_write...
  bytes payload = 3;            // hoặc oneof các kiểu event cụ thể
}

message TelemetryBatch {
  reserved 4;
  reserved "legacy_host";
  uint64 seq = 1;               // tăng dần theo agent, dùng để ack và dedup
  repeated Event events = 2;
  uint32 dropped = 3;           // số event agent buộc phải bỏ khi buffer đầy
}

message TelemetryAck {
  uint64 acked_seq = 1;         // ack lũy tiến: mọi batch <= acked_seq đã lưu bền
}

message Command {
  string command_id = 1;        // UUID, agent dùng để chống thực thi lặp
  oneof kind {
    IsolateHost isolate = 2;
    KillProcess kill = 3;
    PolicyUpdate policy = 4;
  }
  google.protobuf.Timestamp expires_at = 10; // lệnh quá hạn thì agent bỏ
  bytes signature = 11;         // server ký lệnh nguy hiểm, agent verify
}

message IsolateHost { repeated string allow_ips = 1; }
message KillProcess { uint32 pid = 1; string image_sha256 = 2; }
message PolicyUpdate { uint64 version = 1; bytes policy = 2; }

message CommandResult {
  string command_id = 1;
  bool success = 2;
  string error = 3;
}
```

Điểm thiết kế cần nói được khi bị hỏi:

- `agent_id` **không** nằm trong `TelemetryBatch`: server lấy danh tính từ cert mTLS đã verify, không tin dữ liệu trong payload (chống agent giả danh agent khác).
- `seq` + ack lũy tiến: agent buffer cục bộ khi mất mạng, gửi lại khi kết nối lại; server dedup theo `(agent_id, seq)`. Đây là at-least-once cộng idempotent consumer, giống tinh thần Idempotency-Key ở REST.
- `command_id` cho phép agent bỏ qua lệnh đã thực thi; `expires_at` chống thực thi lệnh cũ khi agent offline lâu mới quay lại.
- Enum có `UNSPECIFIED = 0`, field đã xoá được `reserved` cả số lẫn tên.

### 2.16 Phác thảo server Go: mTLS, interceptor, health, shutdown

Đây là phác thảo minh hoạ (dự án không có code này). API dùng: `credentials.NewTLS`, `peer.FromContext`, `credentials.TLSInfo`, `health.NewServer`, `GracefulStop`.

```go
package agentserver

import (
    "context"
    "crypto/tls"
    "crypto/x509"
    "errors"
    "log/slog"
    "os"
    "time"

    "google.golang.org/grpc"
    "google.golang.org/grpc/codes"
    "google.golang.org/grpc/credentials"
    "google.golang.org/grpc/health"
    healthpb "google.golang.org/grpc/health/grpc_health_v1"
    "google.golang.org/grpc/keepalive"
    "google.golang.org/grpc/peer"
    "google.golang.org/grpc/status"

    agentv1 "example.com/edr/gen/agent/v1"
)

type agentKey struct{}

// Revoker trả true nếu cert (theo serial) đã bị thu hồi.
type Revoker interface {
    Revoked(agentID string, serial string) bool
}

func NewServer(certFile, keyFile, caFile string, svc agentv1.AgentServiceServer, rv Revoker) (*grpc.Server, *health.Server, error) {
    cert, err := tls.LoadX509KeyPair(certFile, keyFile)
    if err != nil {
        return nil, nil, err
    }
    caPEM, err := os.ReadFile(caFile)
    if err != nil {
        return nil, nil, err
    }
    pool := x509.NewCertPool()
    if !pool.AppendCertsFromPEM(caPEM) {
        return nil, nil, errors.New("không nạp được CA")
    }
    tlsCfg := &tls.Config{
        Certificates: []tls.Certificate{cert},
        ClientCAs:    pool,
        // Enroll cần TLS một chiều, nên thực tế tách Enroll ra listener/cổng
        // riêng; listener này bắt buộc cert client.
        ClientAuth: tls.RequireAndVerifyClientCert,
        MinVersion: tls.VersionTLS13,
    }
    id := identity{rv: rv}
    s := grpc.NewServer(
        grpc.Creds(credentials.NewTLS(tlsCfg)),
        grpc.ChainUnaryInterceptor(recoveryUnary, id.unary, loggingUnary),
        grpc.ChainStreamInterceptor(recoveryStream, id.stream),
        grpc.KeepaliveParams(keepalive.ServerParameters{
            Time:             2 * time.Minute,  // ping nếu idle 2 phút
            Timeout:          20 * time.Second, // không trả lời thì đóng
            MaxConnectionAge: 6 * time.Hour,    // buộc reconnect định kỳ để tải tự phân bố lại
        }),
        grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
            MinTime:             30 * time.Second, // client ping dày hơn sẽ bị GOAWAY
            PermitWithoutStream: true,
        }),
        grpc.MaxRecvMsgSize(8<<20), // nâng có chủ đích từ mặc định 4 MiB
    )
    agentv1.RegisterAgentServiceServer(s, svc)
    hs := health.NewServer()
    healthpb.RegisterHealthServer(s, hs)
    hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
    return s, hs, nil
}

type identity struct{ rv Revoker }

// agentFromPeer lấy danh tính từ cert ĐÃ VERIFY, không tin agent_id trong payload.
func (i identity) agentFromPeer(ctx context.Context) (string, error) {
    p, ok := peer.FromContext(ctx)
    if !ok {
        return "", status.Error(codes.Unauthenticated, "no peer")
    }
    ti, ok := p.AuthInfo.(credentials.TLSInfo)
    if !ok || len(ti.State.VerifiedChains) == 0 || len(ti.State.VerifiedChains[0]) == 0 {
        return "", status.Error(codes.Unauthenticated, "no verified cert")
    }
    leaf := ti.State.VerifiedChains[0][0]
    agentID := leaf.Subject.CommonName // hoặc URI SAN dạng spiffe://edr/agent/<id>
    if agentID == "" {
        return "", status.Error(codes.Unauthenticated, "empty identity")
    }
    if i.rv.Revoked(agentID, leaf.SerialNumber.String()) {
        return "", status.Error(codes.PermissionDenied, "revoked")
    }
    return agentID, nil
}

func (i identity) unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
    agentID, err := i.agentFromPeer(ctx)
    if err != nil {
        return nil, err
    }
    return h(context.WithValue(ctx, agentKey{}, agentID), req)
}

// wrappedStream thay Context() để handler stream thấy danh tính.
type wrappedStream struct {
    grpc.ServerStream
    ctx context.Context
}

func (w *wrappedStream) Context() context.Context { return w.ctx }

func (i identity) stream(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
    agentID, err := i.agentFromPeer(ss.Context())
    if err != nil {
        return err
    }
    ctx := context.WithValue(ss.Context(), agentKey{}, agentID)
    return h(srv, &wrappedStream{ServerStream: ss, ctx: ctx})
}

func recoveryUnary(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (resp any, err error) {
    defer func() {
        if r := recover(); r != nil {
            slog.ErrorContext(ctx, "panic", "method", info.FullMethod, "panic", r)
            err = status.Error(codes.Internal, "internal error") // fail closed, không lộ chi tiết
        }
    }()
    return h(ctx, req)
}

func recoveryStream(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) (err error) {
    defer func() {
        if r := recover(); r != nil {
            slog.ErrorContext(ss.Context(), "panic", "method", info.FullMethod, "panic", r)
            err = status.Error(codes.Internal, "internal error")
        }
    }()
    return h(srv, ss)
}

func loggingUnary(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
    start := time.Now()
    resp, err := h(ctx, req)
    agentID, _ := ctx.Value(agentKey{}).(string)
    slog.InfoContext(ctx, "rpc", "method", info.FullMethod, "agent", agentID,
        "code", status.Code(err).String(), "dur_ms", time.Since(start).Milliseconds())
    return resp, err
}

// Shutdown: báo NOT_SERVING, chờ RPC đang chạy trong hạn, quá hạn thì cắt.
func Shutdown(ctx context.Context, s *grpc.Server, hs *health.Server) {
    hs.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
    done := make(chan struct{})
    go func() { s.GracefulStop(); close(done) }()
    select {
    case <-done:
    case <-ctx.Done():
        s.Stop()
    }
}
```

Ghi chú: dự án cấm `time.Now` trong code nghiệp vụ (dùng `clock.NowUTC`, ép bằng [lint-no-time-now.sh](../../scripts/lint-no-time-now.sh)); phác thảo trên dùng `time.Now` cho gọn. `GracefulStop` chờ cả stream dài, nên với kênh agent phải kết hợp deadline (như trên) hoặc chủ động đóng stream; mẫu `select` giữa `done` và `ctx.Done()` giống hệt `runPhase` trong [lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go).

### 2.17 Đào sâu Senior: 100.000 agent

Câu hỏi kinh điển: "Thiết kế kênh agent cho 100k agent, một server chết thì sao?"

- **Reconnect storm**: 20k agent cùng mất kết nối và cùng reconnect gây bão TLS handshake (handshake tốn CPU). Agent phải dùng exponential backoff **có jitter** (ngẫu nhiên hoá thời điểm), server rate limit handshake mới, dùng TLS session resumption, scale-out trước khi tải dồn.
- **Backpressure**: HTTP/2 có flow control theo stream; server giữ hàng đợi có giới hạn cho mỗi agent, đầy thì trả `RESOURCE_EXHAUSTED` hoặc giảm nhịp qua `next_heartbeat_seconds`. Không bao giờ để hàng đợi vô hạn trong RAM.
- **Rolling deploy**: server gửi GOAWAY, `GracefulStop` có hạn, agent reconnect sang pod khác. `MaxConnectionAge` giúp tải tự cân bằng lại sau khi scale.
- **Tài nguyên mỗi kết nối**: mỗi stream tốn ít nhất một goroutine và buffer TLS; phải tính file descriptor (`LimitNOFILE`), bộ nhớ. Xem [Linux, Docker, Git](08-linux-docker-git.md).
- **Middlebox**: proxy doanh nghiệp làm TLS inspection sẽ phá mTLS (proxy không có private key của agent). Cần tài liệu yêu cầu bypass inspection cho domain của EDR, hoặc phương án dự phòng.
- **Đưa dữ liệu vào pipeline**: handler stream không ghi thẳng DB từng event; đẩy vào message queue (Kafka hoặc tương đương) rồi mới ack khi đã lưu bền, để ack mang nghĩa "không mất".

### Trong dự án (mục 2)

Không có gRPC, protobuf chỉ là dependency gián tiếp. Những phần liên quan có thể kể: middleware chain có thứ tự chốt bằng ADR (tương đương interceptor), `context` lan truyền xuống pgx/Redis, graceful shutdown có hạn từng pha, readiness 503 trước khi drain (tương đương `NOT_SERVING`). Cách lấp nhanh: tự viết một service gRPC nhỏ có mTLS, interceptor và health theo phác thảo 2.16, chạy `grpcurl` thử, đo bằng `ghz` hoặc k6 gRPC.

### Câu hỏi nhanh tự kiểm (mục 2)

1. Vì sao field 1–15 nên dành cho field hay dùng?
2. Xoá một field proto thế nào cho an toàn?
3. Deadline mặc định của gRPC là bao nhiêu?
4. Vì sao đặt gRPC sau một load balancer L4 không cân bằng tải?
5. Vì sao server lấy `agent_id` từ cert chứ không từ message?

<details>
<summary>Đáp án</summary>

1. Tag gồm số field và wire type mã hoá varint; với 3 bit wire type, số 1–15 vừa một byte.
2. Xoá field, thêm `reserved` cho cả số lẫn tên, không bao giờ tái dùng số đó.
3. Không có. Client phải tự đặt, server lan truyền qua `context`.
4. HTTP/2 giữ một kết nối sống lâu mang mọi RPC; L4 chỉ cân bằng khi mở kết nối nên mọi RPC của client bị ghim vào một backend. Cần client-side LB hoặc proxy L7.
5. Cert đã được TLS verify bằng CA của server nên là danh tính đáng tin; dữ liệu trong message do agent tự khai, một agent bị chiếm có thể giả danh agent khác.

</details>

Nguồn:
- Protocol Buffers proto3 language guide: https://protobuf.dev/programming-guides/proto3/
- gRPC core concepts: https://grpc.io/docs/what-is-grpc/core-concepts/ †
- gRPC over HTTP/2 protocol: https://github.com/grpc/grpc/blob/master/doc/PROTOCOL-HTTP2.md †
- gRPC deadlines: https://grpc.io/docs/guides/deadlines/
- gRPC status codes: https://grpc.io/docs/guides/status-codes/ †
- gRPC metadata: https://grpc.io/docs/guides/metadata/ †
- gRPC interceptors: https://grpc.io/docs/guides/interceptors/ †
- gRPC error handling: https://grpc.io/docs/guides/error/ †
- gRPC keepalive: https://grpc.io/docs/guides/keepalive/ †
- gRPC health checking: https://grpc.io/docs/guides/health-checking/
- gRPC reflection: https://grpc.io/docs/guides/reflection/ †
- gRPC load balancing: https://grpc.io/blog/grpc-load-balancing/ †
- State of gRPC-Web: https://grpc.io/blog/state-of-grpc-web/ †
- grpc-gateway: https://github.com/grpc-ecosystem/grpc-gateway †
- Connect: https://connectrpc.com/docs/introduction †
- grpc-go package: https://pkg.go.dev/google.golang.org/grpc †
- grpc-go examples: https://github.com/grpc/grpc-go/tree/master/examples/features †
- Kubernetes headless services: https://kubernetes.io/docs/concepts/services-networking/service/#headless-services †
- Kubernetes gRPC probe: https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/#define-a-grpc-liveness-probe †

---

## 3. Authentication (xác thực)

Authentication trả lời "bạn là ai"; authorization (mục 4) trả lời "bạn được làm gì". Hai lỗi kinh điển là trộn hai khái niệm, hoặc kiểm authn kỹ mà quên authz.

### 3.1 Lưu mật khẩu

**Hash, encrypt, encode khác nhau thế nào:**

| | Đảo ngược được? | Cần khoá? | Dùng cho |
|---|---|---|---|
| Encode (base64, hex) | Có, ai cũng làm được | Không | Biểu diễn dữ liệu, không bảo mật gì |
| Encrypt (AES-GCM) | Có, nếu có khoá | Có | Dữ liệu cần đọc lại (token bên thứ ba, PII) |
| Hash (SHA-256) | Không | Không | Toàn vẹn, định danh |
| Password hash (Argon2id, bcrypt) | Không, và cố ý chậm | Không (có salt) | Mật khẩu |

**Vì sao không dùng SHA-256 cho mật khẩu:** SHA-256 được thiết kế để nhanh. GPU tính hàng tỉ hash mỗi giây, nên khi DB bị lộ, kẻ tấn công thử từ điển cực nhanh. Password hash cố ý chậm và (với Argon2id, scrypt) tốn bộ nhớ, để mỗi lần thử đắt. **Salt** ngẫu nhiên riêng từng user làm hai người cùng mật khẩu ra hai hash khác nhau và vô hiệu bảng tra sẵn (rainbow table).

**Tham số theo OWASP Password Storage Cheat Sheet:**

| Thuật toán | Tham số tối thiểu | Ghi chú |
|---|---|---|
| Argon2id | m = 19456 KiB (19 MiB), t = 2, p = 1 | Lựa chọn đầu. Tương đương: 46 MiB/t=1, 12 MiB/t=3, 9 MiB/t=4, 7 MiB/t=5 |
| scrypt | N = 2^17, r = 8, p = 1 | Khi không có Argon2id |
| bcrypt | work factor ≥ 10 | Chỉ cho hệ cũ; **chỉ dùng 72 byte đầu**, phải tự ép giới hạn |
| PBKDF2 | HMAC-SHA256 600.000 vòng (HMAC-SHA512 220.000) | Khi cần tuân thủ FIPS-140 |

**Pepper**: một bí mật dùng chung cho mọi user (khác salt), lưu ngoài DB (vault, HSM), áp bằng HMAC trước hoặc sau khi băm. DB lộ mà pepper không lộ thì hash vô dụng với kẻ tấn công. Pepper không thay hash mạnh; đổi pepper buộc user đặt lại mật khẩu.

```go
package password

import (
    "crypto/rand"
    "crypto/subtle"
    "encoding/base64"
    "errors"
    "fmt"
    "strings"

    "golang.org/x/crypto/argon2"
)

const (
    argonTime    = 2
    argonMemKiB  = 19 * 1024
    argonThreads = 1
    argonKeyLen  = 32
)

// Hash trả chuỗi kiểu PHC để sau này đổi tham số mà vẫn verify được hash cũ.
func Hash(pw string) (string, error) {
    salt := make([]byte, 16)
    if _, err := rand.Read(salt); err != nil { // crypto/rand, không phải math/rand
        return "", err
    }
    key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemKiB, argonThreads, argonKeyLen)
    return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
        argonMemKiB, argonTime, argonThreads,
        base64.RawStdEncoding.EncodeToString(salt),
        base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify tính lại với tham số trong chuỗi và so constant-time.
// needRehash = true khi hash cũ dùng tham số yếu hơn hiện tại.
func Verify(encoded, pw string) (ok, needRehash bool, err error) {
    parts := strings.Split(encoded, "$")
    if len(parts) != 6 || parts[1] != "argon2id" {
        return false, false, errors.New("định dạng hash không hỗ trợ")
    }
    var m uint32
    var t uint32
    var p uint8
    if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
        return false, false, err
    }
    salt, err := base64.RawStdEncoding.DecodeString(parts[4])
    if err != nil {
        return false, false, err
    }
    want, err := base64.RawStdEncoding.DecodeString(parts[5])
    if err != nil {
        return false, false, err
    }
    got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
    ok = subtle.ConstantTimeCompare(got, want) == 1
    needRehash = ok && (m < argonMemKiB || t < argonTime)
    return ok, needRehash, nil
}
```

**Trong dự án** ([iam/auth/matkhau.go](../../internal/iam/auth/matkhau.go), [service.go](../../internal/iam/auth/service.go)):

- Dùng **bcrypt** (`golang.org/x/crypto/bcrypt`) vì phải đọc được hash do Nest (bcrypt 6.0.0) tạo ra trên cùng bảng user. Cost thật lấy từ `BCRYPT_ROUNDS` (khoảng 10 tới 14 theo luật Joi của Nest).
- Tự **cắt 72 byte** trước khi băm và trước khi so, vì Node cắt im lặng còn `x/crypto` trả `ErrPasswordTooLong` khi băm. Hash Go sinh ra có tiền tố `$2a$`, code đổi thành `$2b$` cho giống Node (thuật toán trùng nhau với đầu vào ngắn).
- **Chống dò user qua thời gian phản hồi (user enumeration timing)**: khi email không tồn tại, vẫn chạy bcrypt so với một **dummy hash cost 12** sinh lúc boot, để thời gian trả lời gần bằng trường hợp sai mật khẩu. Bước so mật khẩu chạy cả khi tài khoản đang bị khoá. Sổ lỗi ghi NB-040: user seed dev băm cost 10 nên email không tồn tại (cost 12) lại chậm hơn khoảng 4 lần, tạo kênh dò đảo chiều. Thêm ID-037: user có hash không phải bcrypt chuẩn (tài khoản đã ẩn danh hoá) trước đây trả 401 tức thì; Go so thêm với dummy để bịt kênh thứ hai này.
- Thông báo lỗi chung `Email hoặc mật khẩu không chính xác` cho cả hai trường hợp, đúng khuyến nghị OWASP.

Cách kể: "Dự án em dùng bcrypt vì phải tương thích hash của Nest trên cùng DB. Nếu làm mới em chọn Argon2id với tham số OWASP và lưu dạng PHC để rehash dần khi user đăng nhập."

### 3.2 Session phía server và JWT

| | Session server-side (cookie mang session id) | JWT tự chứa (stateless) |
|---|---|---|
| Lưu trạng thái | Redis/DB | Trong token, server chỉ cần khoá verify |
| Thu hồi tức thì | Dễ: xoá session | Khó: token sống tới `exp`, cần thêm state |
| Scale ngang | Cần store chung (Redis) | Không cần store khi verify |
| Kích thước request | Nhỏ (id) | Lớn hơn (claim + chữ ký) |
| Đọc nội dung | Không (id mờ) | Ai có token cũng đọc được claim (chỉ base64url) |
| Dùng giữa nhiều service | Service phải gọi store | Service nào có khoá/public key là verify được |

Thực tế đa số hệ thống kết hợp: **access token JWT ngắn hạn** để verify nhanh, **refresh token + session trong Redis** để thu hồi được. "JWT stateless nên không cần Redis" là câu trả lời sai nếu hệ thống cần logout hay khoá tài khoản tức thì.

### 3.3 Mô hình lai trong dự án

Dự án giữ nguyên mô hình của Nest, vì hai backend chạy song song phải hiểu phiên của nhau (đăng nhập ở Nest, dùng token ở Go, refresh ở Go, dùng lại ở Nest: ma trận xuyên backend X1–X8 trong `cmd/api/auth_xuyen_backend_test.go`).

```text
Đăng nhập thành công (PhatHanh, phien.go):
  SET session:<sid>        {userId, role, createdAt, lastAuthAt, lastSeenAt}  EX 604800 (7 ngày)
  ZADD user_sessions:<uid> <ts> <sid>
  SET refresh_token:<sid>  sha256(refresh token)                              EX 604800
  Nếu user có > 5 phiên: phiên cũ nhất bị DEL session + refresh_token,
                          SET blocklist:sid:<cũ> 1 EX 900

Mỗi request có access token (Middleware, session.go):
  1. Verify JWT (HS256, tokenType == "access", sub, sid)
  2. GET session:<sid>        vắng hoặc rỗng  -> 401 (phiên đã bị thu hồi)
  3. GET blocklist:sid:<sid>  có giá trị      -> 401
  4. Cho qua

Refresh (service.go LamMoi):
  1. Verify refresh JWT bằng JWT_REFRESH_SECRET (khoá riêng với access)
  2. GET session:<sid>             vắng -> thu hồi, 401
  3. GETDEL refresh_token:<sid>    vắng hoặc hash không khớp -> coi là DÙNG LẠI,
                                   thu hồi cả phiên, audit refresh_token_reuse_detected, 401
  4. Phát cặp token mới, ghi hash refresh mới (rotation)
```

Những điểm đáng nói:

- **Access token TTL 15 phút** (TTL blocklist 900 giây bằng `ACCESS_TOKEN_TTL_SECONDS`), refresh 7 ngày.
- **Refresh token lưu dạng hash SHA-256**, không lưu thô. Redis lộ thì kẻ tấn công không dùng được token. So bằng `subtle.ConstantTimeCompare`.
- **GETDEL nguyên tử**: đọc và xoá trong một lệnh, nên hai request dùng cùng một refresh token thì chỉ một bên thắng; bên kia thấy key đã mất, bị coi là reuse. Đây là cơ chế **rotation + reuse detection** mà RFC 9700 yêu cầu cho refresh token của public client.
- **Blocklist theo `sid`**, không theo token thô hay hash của token. OWASP JWT Cheat Sheet cảnh báo không key denylist theo token thô vì JWT malleability có thể tạo biến thể vẫn qua verify. Dùng `sid` (hoặc `jti`) là đúng.
- **Giới hạn 5 phiên mỗi user**: phiên thứ sáu đẩy phiên cũ nhất ra.
- Lỗi đã biết ghi trong sổ: NB-031 (hai refresh đồng thời cùng cookie có thể để lại "phiên ma": phiên còn mà blocklist cũng có, user kẹt 15 phút). Đây là chất liệu tốt khi bị hỏi về race condition trong auth.

### 3.4 JWT: cấu trúc và lỗi thường gặp (RFC 8725)

JWT ký (JWS) gồm `base64url(header).base64url(payload).base64url(signature)`. Header nói thuật toán (`alg`), payload chứa claim (`sub`, `exp`, `iat`, `iss`, `aud`, `jti` và claim riêng). **Chỉ được ký, không mã hoá**: ai có token cũng decode được payload. Đừng nhét dữ liệu nhạy cảm vào; cần bí mật thì dùng JWE.

| Lỗi | Mô tả | Phòng |
|---|---|---|
| `alg: none` | Token không chữ ký mà parser vẫn chấp nhận | Thư viện mới tắt mặc định; vẫn nên pin thuật toán |
| Algorithm confusion | Server dùng RS256 (public key để verify). Kẻ tấn công gửi token `alg: HS256` ký bằng chính public key đó làm HMAC secret; parser ngây thơ verify HMAC bằng "khoá" = public key và chấp nhận | RFC 8725 §3.1: chỉ chấp nhận thuật toán do server chỉ định, mỗi khoá một thuật toán |
| Secret yếu | HMAC key là chuỗi người nhớ được, bị brute-force offline | §3.5: key ngẫu nhiên CSPRNG, dài ít nhất bằng đầu ra hash (256 bit cho HS256) |
| Không kiểm `iss` | Token của hệ khác (cùng khoá) được chấp nhận | §3.8 |
| Không kiểm `aud` | Token cấp cho service A dùng được ở service B | §3.9; resource server phải từ chối token sai audience |
| Tin `kid`, `jku`, `x5u` | `kid` dùng để đọc file/SQL; `jku` trỏ tới URL kẻ tấn công kiểm soát (SSRF) | §3.10: sanitize `kid`, không tải khoá theo URL trong token |
| Token type confusion | Refresh token, ID token dùng được như access token | §3.11 explicit typing (`typ`); §3.12 luật kiểm các loại JWT cùng issuer phải loại trừ nhau |
| Không thu hồi được | Token bị lộ sống tới `exp` | `exp` ngắn + denylist theo `jti`/`sid` hoặc session allowlist |
| Lưu ở localStorage | XSS đọc được token | httpOnly cookie (mục 3.5) |

**Trong dự án** ([authn/jwt.go](../../internal/platform/authn/jwt.go)):

```go
tok, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
    if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
        return nil, fmt.Errorf("thuật toán ký không mong đợi: %v", t.Header["alg"])
    }
    return []byte(v.secret), nil
}, jwt.WithTimeFunc(now))
if err != nil || !tok.Valid {
    return nil, errBadToken
}
if c.TokenType != "access" { // refresh token không được dùng làm access token
    return nil, errBadToken
}
if c.Subject == "" || c.SID == "" {
    return nil, errBadToken
}
```

- **Pin họ HMAC trong keyfunc.** Comment trong code giải thích: `jwt.ParseWithClaims` gọi keyfunc với token **chưa** verify chữ ký, nên keyfunc là nơi duy nhất chặn alg confusion trước khi bất kỳ byte nào của chữ ký được tin.
- **Bắt buộc `tokenType == "access"`**: nếu không, refresh token (sống 7 ngày) dùng được như access token, leo thang thời hạn. Đây chính là RFC 8725 §3.12 dưới dạng claim riêng.
- `exp`, `nbf` nếu có phải là **số JSON** (`expTrongPayload`), giống `jsonwebtoken` của Nest; golang-jwt v5.3.1 tự nó còn nhận chuỗi số và null ở hai claim này.
- Đồng hồ tiêm qua `jwt.WithTimeFunc` để test tất định.
- Parse header `Authorization` port nguyên `split(' ')` của Nest: `"Bearer x thua"` cho ra token `"x"`.
- **Khoảng trống phải nói thật**: không kiểm `aud` và `iss`, dùng **HS256 với một `JWT_SECRET` chung** với Nest. Đây là ràng buộc của migrate (hai backend phải verify token của nhau). Với kiến trúc nhiều service như EDR, em sẽ chuyển sang ký bất đối xứng (EdDSA hoặc ES256) công bố qua JWKS để service chỉ giữ public key, thêm `iss`, `aud`, `jti`, và dùng các option của golang-jwt v5:

```go
tok, err := jwt.ParseWithClaims(raw, &c, keyFunc,
    jwt.WithValidMethods([]string{"EdDSA"}), // pin thuật toán (RFC 8725 §3.1)
    jwt.WithIssuer("edr-auth"),
    jwt.WithAudience("edr-api"),
    jwt.WithExpirationRequired(),
    jwt.WithLeeway(30*time.Second),
)
if err != nil || !tok.Valid || c.TokenType != "access" {
    // 401
}
```

### 3.5 Lưu token ở trình duyệt

| Nơi lưu | Rủi ro XSS | Rủi ro CSRF | Ghi chú |
|---|---|---|---|
| `localStorage` / `sessionStorage` | Cao: mọi JS cùng origin đọc được | Không (trình duyệt không tự gửi) | Một lỗ XSS là mất token |
| Cookie `HttpOnly` | Thấp: JS không đọc được | Có: trình duyệt tự gửi | Cần SameSite + token CSRF |
| Bộ nhớ JS (biến) + refresh trong httpOnly cookie | Trung bình | Chỉ ở endpoint refresh | Mẫu phổ biến cho SPA |

Dự án theo mẫu thứ ba: access token frontend giữ và gửi qua header `Authorization: Bearer`, refresh token nằm trong cookie httpOnly có path hẹp.

### 3.6 Thuộc tính cookie

| Thuộc tính | Tác dụng |
|---|---|
| `HttpOnly` | JS không đọc được, giảm hậu quả XSS |
| `Secure` | Chỉ gửi qua HTTPS |
| `SameSite=Strict` | Không gửi cookie trong mọi request khởi phát từ site khác |
| `SameSite=Lax` | Gửi khi điều hướng top-level bằng GET (bấm link), không gửi trong POST cross-site, iframe, fetch |
| `SameSite=None` | Luôn gửi (bắt buộc kèm `Secure`) |
| `Path` | Chỉ gửi cho đường dẫn khớp |
| `Domain` | Không đặt thì chỉ host hiện tại; đặt thì cả subdomain |
| Tiền tố `__Host-` | Bắt buộc `Secure`, `Path=/`, không `Domain`: chống subdomain ghi đè cookie |

**Trong dự án:**

| Cookie | HttpOnly | SameSite | Path | Secure | Hạn | File |
|---|---|---|---|---|---|---|
| `refreshToken` | Có | Lax | `/api/v1/auth/refresh` | Theo môi trường production | 7 ngày | [iam/auth/handler.go](../../internal/iam/auth/handler.go) |
| `XSRF-TOKEN` | **Không** (frontend phải đọc) | Strict | `/` | Theo môi trường production | 7 ngày | [authn/csrf.go](../../internal/platform/authn/csrf.go) |

Path hẹp của `refreshToken` nghĩa là trình duyệt chỉ gửi refresh token tới đúng endpoint refresh, không lộ ra mọi request API. Dự án không dùng tiền tố `__Host-` (giữ tên cookie của Nest).

### 3.7 CSRF

CSRF (Cross-Site Request Forgery): trang độc hại khiến trình duyệt của nạn nhân gửi request kèm cookie tới site của bạn. Chỉ nguy hiểm khi xác thực dựa vào thứ trình duyệt tự gửi (cookie). API chỉ dùng `Authorization: Bearer` từ JS thì không bị CSRF theo nghĩa cổ điển, nhưng endpoint dùng cookie (như refresh) thì có.

Các lớp phòng thủ theo OWASP CSRF Prevention Cheat Sheet:

| Kỹ thuật | Ý tưởng | Ghi chú |
|---|---|---|
| Synchronizer token | Server sinh token gắn phiên, nhúng vào form, kiểm khi submit | Stateful |
| Signed double-submit cookie | Token trong cookie và header, token được ký (HMAC gắn phiên) | OWASP khuyên bản có ký |
| Naive double-submit | Cookie và header chứa cùng giá trị ngẫu nhiên, server so khớp | Yếu hơn: subdomain có thể ghi cookie |
| Kiểm `Origin`/`Referer` | Từ chối request cross-origin không an toàn | |
| Fetch Metadata (`Sec-Fetch-Site`) | Trình duyệt hiện đại báo request đến từ đâu | |
| `SameSite` | Trình duyệt không gửi cookie cross-site | Defense-in-depth, không thay hoàn toàn token |

**Trong dự án** ([authn/csrf.go](../../internal/platform/authn/csrf.go)): double-submit **không trạng thái** (không gắn phiên hay user, không ký). Cookie `XSRF-TOKEN` (32 byte `crypto/rand`, hex) và header `X-XSRF-TOKEN` phải bằng nhau, so bằng `subtle.ConstantTimeCompare`; bỏ qua `GET/HEAD/OPTIONS`; sai thì 403 `CSRF token invalid or missing`. Vị trí trong chain sau JWT và RateLimit được chốt bằng [ADR-001](../adr/001-thu-tu-middleware-chain.md).

Đánh giá trung thực: đây là dạng "naive double-submit" theo phân loại OWASP. Nó được bù bởi `SameSite=Strict` trên `XSRF-TOKEN`, `SameSite=Lax` + path hẹp trên refresh cookie, và CORS chỉ trả một origin tĩnh (`FRONTEND_URL`, [cors.go](../../internal/platform/middleware/cors.go)). Nếu được sửa sau cutover, em sẽ ký token bằng HMAC gắn `sid`.

Từ **Go 1.25**, `net/http` có `http.CrossOriginProtection` chặn request cross-origin không an toàn dựa trên `Sec-Fetch-Site`/`Origin`, một cách chống CSRF không cần token (theo release notes Go 1.25, chưa mở lại trong phiên nghiên cứu; kiểm API trước khi dùng). Dự án khai `go 1.25.0` nên có thể dùng nếu muốn thêm lớp.

### 3.8 OAuth 2.0, RFC 9700 và OpenID Connect

**OAuth 2.0 là uỷ quyền truy cập** (cho app A gọi API thay mặt user), không phải giao thức đăng nhập. **OpenID Connect (OIDC)** xây trên OAuth thêm **ID Token** (một JWT nói "ai vừa đăng nhập").

Các luồng cần nhớ:

| Luồng | Dùng khi | Trạng thái |
|---|---|---|
| Authorization Code + PKCE | Web app, SPA, mobile đăng nhập user | Khuyến nghị |
| Client Credentials | Máy với máy (SOAR gọi API EDR) | Khuyến nghị |
| Device Authorization | Thiết bị không bàn phím | Dùng được |
| Implicit | SPA thời cũ | RFC 9700: SHOULD NOT |
| Resource Owner Password Credentials | App nhận thẳng mật khẩu user | RFC 9700: MUST NOT |

**PKCE** (Proof Key for Code Exchange): client sinh `code_verifier` ngẫu nhiên, gửi `code_challenge = BASE64URL(SHA256(code_verifier))` lúc xin authorization code; lúc đổi code lấy token phải gửi `code_verifier`. Kẻ chặn được authorization code (qua redirect bị lộ) không có verifier nên không đổi được token.

Các điểm chính của RFC 9700 (OAuth 2.0 Security BCP, 01/2025):

- Authorization server MUST hỗ trợ PKCE; public client MUST dùng, confidential client SHOULD dùng; dùng phương thức `S256`; chặn PKCE downgrade.
- Redirect URI so khớp chuỗi chính xác (trừ port localhost cho native app); không làm open redirector.
- Refresh token của public client MUST sender-constrained hoặc rotation.
- Access token nên giới hạn audience; resource server MUST từ chối token sai audience.
- Sender-constrained token: mTLS (RFC 8705, gắn token với fingerprint cert client) hoặc DPoP (RFC 9449, proof-of-possession ở tầng ứng dụng).

OAuth 2.1 (`draft-ietf-oauth-v2-1`) gom các khuyến nghị trên (PKCE bắt buộc, bỏ implicit và password grant); trạng thái RFC tính tới 12/2026 chưa được xác minh trong phiên nghiên cứu.

Ứng dụng EDR: console đăng nhập qua OIDC với IdP của khách hàng (SSO); SOAR/SIEM gọi API bằng client credentials, token có `aud` của API EDR, có thể ràng buộc mTLS.

Trong dự án: không có OAuth/OIDC. Đăng nhập bằng email/mật khẩu do chính hệ thống quản lý.

### 3.9 MFA và step-up (recent-auth)

- **MFA**: TOTP (RFC 6238) là dạng phổ biến; WebAuthn/passkeys chống phishing tốt hơn vì gắn với origin.
- **Step-up / re-authentication**: thao tác nhạy cảm đòi xác thực lại dù phiên còn hạn (OWASP Authentication Cheat Sheet). Với EDR: chạy script trên host, gỡ agent, cách ly hàng loạt.

**Trong dự án** ([guard/ganday.go](../../internal/platform/guard/ganday.go), [authn/ganday.go](../../internal/platform/authn/ganday.go)): guard `RecentAuth` cho mọi route ghi product (lát 3e). Đọc `lastAuthAt` trong `session:<sid>`; nếu không có hoặc quá **15 phút** (`CuaSoGanDayMs = 15 * 60 * 1000`) thì 401 `MsgCanDangNhapLai`, buộc đăng nhập lại. Phiên bị thu hồi thì 401 khác; lỗi Redis thì 500 (fail closed). Lưu ý `lastAuthAt` chỉ cập nhật khi đăng nhập, refresh giữ nguyên giá trị cũ (xem `jsonPhien` trong [phien.go](../../internal/platform/authn/phien.go)), nên refresh không "làm mới" độ tươi xác thực, đúng tinh thần step-up.

### 3.10 API key

Khi dùng API key cho tích hợp (script SOAR, CI của khách hàng):

- Sinh bằng CSPRNG, đủ dài (ví dụ 32 byte).
- Có **tiền tố** nhận diện (`edr_live_...`) để công cụ quét secret trên GitHub phát hiện khi bị lộ.
- **Lưu hash**, không lưu thô. SHA-256 là đủ vì key ngẫu nhiên entropy cao (khác mật khẩu do người chọn, vốn cần hash chậm).
- Có scope, hạn dùng, xoay vòng, thu hồi; ghi `last_used_at`.

```go
func NewAPIKey() (display string, hash [32]byte, err error) {
    b := make([]byte, 32)
    if _, err = rand.Read(b); err != nil {
        return "", hash, err
    }
    display = "edr_live_" + base64.RawURLEncoding.EncodeToString(b)
    hash = sha256.Sum256([]byte(display))
    return display, hash, nil // display chỉ hiện cho user một lần; DB lưu hash
}

func CheckAPIKey(presented string, stored [32]byte) bool {
    h := sha256.Sum256([]byte(presented))
    return subtle.ConstantTimeCompare(h[:], stored[:]) == 1
}
```

Trong thực tế lookup bằng hash (index trên cột hash) rồi so constant-time là đủ.

### 3.11 mTLS cho máy và agent

Với agent EDR, mật khẩu hay API key tĩnh đều kém: bị copy từ máy này sang máy khác là giả danh được. **mTLS** (mutual TLS) bắt cả client trình chứng chỉ; private key sinh trên máy agent và không rời máy.

Luồng enrollment điển hình:

```text
1. Bộ cài agent kèm enrollment token (ngắn hạn, gắn tenant).
2. Agent sinh keypair cục bộ, gửi CSR + token qua TLS một chiều (Enroll).
3. Server kiểm token, ký cert ngắn hạn (ví dụ 30 tới 90 ngày), agent_id nằm trong SAN.
4. Mọi kết nối sau dùng mTLS: tls.RequireAndVerifyClientCert + ClientCAs.
5. Gia hạn trước khi hết hạn qua kênh mTLS đang có.
6. Thu hồi: danh sách serial bị revoke kiểm trong interceptor, cộng cert ngắn hạn
   (nhanh và đơn giản hơn CRL/OCSP cho hệ nội bộ).
```

Xoay cert phía server không cần restart: dùng `tls.Config.GetCertificate` hoặc `GetConfigForClient` để nạp cert mới khi file đổi. Chi tiết handshake và cấu hình `tls.Config`: [Concurrency, mạng và TLS](04-concurrency-network-tls.md).

Trong dự án: **không có TLS/mTLS server trong code Go** (TLS chỉ có thể xuất hiện ở kết nối tới PostgreSQL nếu cấu hình). Đây là khoảng trống lớn nhất so với JD, nên chuẩn bị kỹ phác thảo ở mục 2.16 và luồng trên.

### 3.12 Chống brute force

OWASP Authentication Cheat Sheet: giới hạn theo **cả tài khoản lẫn IP**, khoá tạm hoặc tăng độ trễ, CAPTCHA sau vài lần sai, thông báo lỗi chung, thời gian phản hồi như nhau.

**Trong dự án** ([iam/auth/dem.go](../../internal/iam/auth/dem.go)):

- `login_attempts:email:<email>`: khoá khi đạt **5** lần sai, TTL 900 giây (15 phút).
- `login_attempts:ip:<ip>`: khoá khi đạt **20**, TTL 3600 giây (1 giờ).
- Sai thì `INCR`; nếu kết quả là 1 thì `EXPIRE`. Đúng thì `DEL` cả hai key.
- **NB-042**: `INCR` và `EXPIRE` là hai lệnh rời, không nguyên tử. Nếu `EXPIRE` lỗi (mạng chập ngay giữa hai lệnh), key không bao giờ hết hạn, tài khoản bị khoá vĩnh viễn tới khi xoá tay. Go port nguyên có test khoá (`TestTangDem_ExpireLoi_KeyKhongTTL`). Đây vừa là A07 (authentication) vừa là A10 (xử lý điều kiện bất thường) trong OWASP 2025.

Cách sửa sau cutover bằng Lua (một lệnh nguyên tử trên Redis):

```go
var incrWithTTL = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return n
`)

func bump(ctx context.Context, rdb *redis.Client, key string, ttlSec int) (int64, error) {
    return incrWithTTL.Run(ctx, rdb, []string{key}, ttlSec).Int64()
}
```

(`redis` ở đây là `github.com/redis/go-redis/v9`.) Một cách khác không cần Lua: `SET key 0 EX ttl NX` rồi `INCR`, nhưng vẫn là hai lệnh; Lua gọn và chắc hơn.

### 3.13 So sánh constant-time

So token, chữ ký, API key bằng `==` hoặc `bytes.Equal` dừng ở byte khác đầu tiên, nên thời gian phản hồi lộ ra số byte đúng (timing attack). Dùng:

- `crypto/subtle.ConstantTimeCompare(a, b)`: trả 1 khi bằng nhau; nếu độ dài khác thì trả 0 ngay (độ dài không phải bí mật trong đa số trường hợp).
- `crypto/hmac.Equal(mac1, mac2)` cho HMAC.

Dự án dùng `subtle.ConstantTimeCompare` ở CSRF ([csrf.go](../../internal/platform/authn/csrf.go)) và ở so hash refresh token ([phien.go](../../internal/platform/authn/phien.go)).

### Trong dự án (mục 3)

| Khái niệm | File | Trạng thái |
|---|---|---|
| JWT pin HMAC, tokenType, sub/sid bắt buộc | [authn/jwt.go](../../internal/platform/authn/jwt.go) | Có |
| Kiểm `aud`/`iss` | | Chưa có (ràng buộc dùng chung secret với Nest) |
| Session allowlist + blocklist | [authn/session.go](../../internal/platform/authn/session.go) | Có |
| Refresh rotation GETDEL + reuse detection, lưu hash | [authn/phien.go](../../internal/platform/authn/phien.go), [iam/auth/service.go](../../internal/iam/auth/service.go) | Có |
| CSRF double-submit constant-time | [authn/csrf.go](../../internal/platform/authn/csrf.go) | Có (bản không ký) |
| bcrypt + dummy hash chống timing | [iam/auth/matkhau.go](../../internal/iam/auth/matkhau.go) | Có |
| Brute force email/IP | [iam/auth/dem.go](../../internal/iam/auth/dem.go) | Có, kèm NB-042 |
| Recent-auth 15 phút | [guard/ganday.go](../../internal/platform/guard/ganday.go) | Có |
| OAuth/OIDC, MFA, API key, mTLS | | Chưa có |

### Câu hỏi nhanh tự kiểm (mục 3)

1. Vì sao bcrypt cần tự cắt hoặc chặn mật khẩu dài hơn 72 byte?
2. Alg confusion RS256 sang HS256 hoạt động thế nào và dự án chặn ở đâu?
3. Vì sao dự án bắt `tokenType == "access"`?
4. Refresh rotation phát hiện token bị trộm như thế nào?
5. SameSite có thay được token CSRF không?

<details>
<summary>Đáp án</summary>

1. bcrypt chỉ dùng 72 byte đầu; phần sau bị bỏ, hai mật khẩu khác nhau ở byte 73 trở đi ra cùng hash. Thư viện Go trả `ErrPasswordTooLong` khi băm, Node cắt im lặng; dự án cắt chủ động ở cả hai đường để đồng nhất.
2. Kẻ tấn công ký token HS256 bằng public key của server; parser chấp nhận mọi `alg` sẽ verify HMAC bằng public key đó và thấy hợp lệ. Dự án kiểm `t.Method.(*jwt.SigningMethodHMAC)` trong keyfunc, nơi duy nhất chạy trước khi tin chữ ký.
3. Để refresh token (sống 7 ngày, ký bằng khoá khác nhưng cùng cấu trúc claim) không dùng được như access token; RFC 8725 §3.12 yêu cầu luật kiểm các loại token loại trừ nhau.
4. Mỗi refresh token chỉ dùng được một lần (GETDEL). Nếu một token đã dùng bị trình lại, server thấy key không còn hoặc hash không khớp, coi là bị trộm và thu hồi cả phiên; cả kẻ trộm lẫn user thật đều phải đăng nhập lại.
5. Không hoàn toàn. SameSite là defense-in-depth: không bảo vệ trước subdomain cùng site, GET có tác dụng phụ, hay trình duyệt cũ; vẫn cần token hoặc kiểm Origin/Fetch Metadata.

</details>

Nguồn:
- OWASP Password Storage Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html
- OWASP JSON Web Token Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/JSON_Web_Token_Cheat_Sheet.html
- RFC 8725 JWT Best Current Practices: https://www.rfc-editor.org/rfc/rfc8725.html
- RFC 9700 OAuth 2.0 Security BCP: https://rfc-editor.org/rfc/rfc9700.html
- RFC 6749 §4.4 Client Credentials: https://www.rfc-editor.org/rfc/rfc6749.html#section-4.4 †
- OpenID Connect Core 1.0: https://openid.net/specs/openid-connect-core-1_0.html †
- IETF draft OAuth 2.1: https://datatracker.ietf.org/doc/draft-ietf-oauth-v2-1/ †
- golang-jwt v5 ParserOption: https://pkg.go.dev/github.com/golang-jwt/jwt/v5#ParserOption †
- x/crypto argon2: https://pkg.go.dev/golang.org/x/crypto/argon2 †
- x/crypto bcrypt: https://pkg.go.dev/golang.org/x/crypto/bcrypt †
- OWASP Session Management Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html †
- MDN Set-Cookie: https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/Set-Cookie †
- OWASP HTML5 Security Cheat Sheet (local storage): https://cheatsheetseries.owasp.org/cheatsheets/HTML5_Security_Cheat_Sheet.html#local-storage †
- OWASP CSRF Prevention Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html †
- Go 1.25 release notes (net/http CrossOriginProtection): https://go.dev/doc/go1.25#nethttppkgnethttp †
- OWASP Authentication Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html †
- OWASP Multifactor Authentication Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html †
- RFC 6238 TOTP: https://www.rfc-editor.org/rfc/rfc6238.html †
- OWASP REST Security Cheat Sheet (API keys): https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html#api-keys †
- crypto/subtle ConstantTimeCompare: https://pkg.go.dev/crypto/subtle#ConstantTimeCompare †
- crypto/tls Config: https://pkg.go.dev/crypto/tls#Config †

---

## 4. Authorization (phân quyền)

### 4.1 Nguyên tắc nền

Theo OWASP Authorization Cheat Sheet:

- **Deny by default**: không khai quyền thì từ chối, không phải cho qua.
- Kiểm quyền ở **mọi request, phía server**. Ẩn nút trên giao diện không phải phân quyền.
- **Least privilege**: user, service account, DB role chỉ có quyền tối thiểu cần thiết.
- Kiểm cả theo **chức năng** (user thường có gọi được API admin không) lẫn theo **đối tượng** (user có quyền với đúng bản ghi này không).
- Ghi log các lần bị từ chối để phát hiện dò quyền.

Trong dự án, "deny by default" được ép từ lúc dựng route: `guard.Perm()` gọi không có permission nào thì **panic** ngay lúc khởi động ("route Go khai Perm() rỗng là lỗi nối dây"), trong khi Nest coi metadata rỗng là cho qua. `guard.Ownership` thiếu dependency cũng panic lúc dựng route. Lỗi cấu hình phân quyền bị phát hiện khi boot, không phải khi bị khai thác.

### 4.2 RBAC

RBAC (Role-Based Access Control): user có role, role có tập permission, request đòi permission. Đơn giản, dễ audit, đủ cho đa số hệ thống.

**Trong dự án:**

- [authz/authz.go](../../internal/platform/authz/authz.go) khai **62 permission** dạng `resource:action` (`product:read`, `product:image:manage`, `payment:read`, `flash-sale:purchase`, `review:update:own`...), đúng thứ tự `PERMISSIONS` của package shared-types bên Nest, có snapshot test đối chiếu.
- Ba role: `ADMIN`, `SELLER`, `USER` (enum `iam."Role"` trong Postgres).
- Dữ liệu role → permission ở bảng `iam.role_permissions`, cache trong Redis dạng set `perms:<role>` ([iam/rbac/rbac.go](../../internal/iam/rbac/rbac.go)): cache hụt thì dựng lại bằng `MULTI; DEL; SADD; EXPIRE 3600; EXEC`.
- Guard [perm.go](../../internal/platform/guard/perm.go) (tương đương `PoliciesGuard` của Nest):
  - Không có user trong context: 403.
  - Role trong token không thuộc enum: 500, không gọi Checker (ID-025).
  - Duyệt từng permission theo thứ tự khai (**AND**), dừng ở quyền thiếu đầu tiên: 403 với thông điệp nêu role và quyền.
  - Checker lỗi (Redis lỗi): **500, không cho qua** (fail closed).
  - Role lấy **từ token**, không đọc lại DB mỗi request (NB-055 ghi hệ quả: đổi role trong DB chỉ có hiệu lực sau lần refresh hoặc login kế tiếp, tức trễ tối đa 15 phút theo hạn access token).

Cách các guard ghép lại ở route ghi product (trích [catalog/product/module.go](../../internal/catalog/product/module.go)):

```go
cuc := func(p authz.Permission, chu bool) func(http.Handler) http.Handler {
    buoc := []guard.Buoc{guard.JWTLai(), guard.RecentAuth(), guard.Perm(p)}
    if chu {
        buoc = append(buoc, guard.Ownership(authz.TaiNguyenSanPham))
    }
    return g.ProtectedCSRF(buoc...)
}
r.With(guard.KhongHuyCtx, cuc(authz.ProductCreate, false)).Post("/products", m.hg.tao)
r.With(guard.KhongHuyCtx, cuc(authz.ProductUpdate, true)).Patch("/products/{id}", m.hg.sua)
```

Thứ tự: guard toàn cục (JWT, RateLimit, CSRF) rồi JWT lại, RecentAuth, Perm, Ownership (trừ `POST /products` vì chưa có chủ). Validation thân chạy trong handler, sau mọi guard, đúng thứ tự `@UseGuards` của Nest.

Lỗ đã biết, ví dụ đắt giá cho phỏng vấn: **NB-047, USER có `payment:read`**, nên người mua gọi được `GET /admin/payments` và xem giao dịch thanh toán của người khác. Đây là Broken Access Control (A01) do **dữ liệu** phân quyền sai, không phải do code. Go port nguyên (dựng lại đúng 22 quyền của USER như Nest) có test khoá, route liên quan thuộc SP4, và sổ lỗi xếp nó ưu tiên sửa đầu tiên sau cutover.

Đào sâu: *"Biết là lỗ bảo mật sao không sửa ngay?"* Trả lời: "Set `perms:USER` nằm trong Redis dùng chung hai backend; sửa ở một phía làm hai backend phân quyền khác nhau trong thời gian strangler, và hợp đồng migrate là không đổi hai thứ một lúc. Em ghi NB có test khoá, xếp ưu tiên sửa đầu tiên sau cutover; nếu rủi ro production cao thì có thể chặn tạm route đó ở proxy, vì proxy là điểm định tuyến chung." Biết nói câu này cho thấy tư duy quản trị rủi ro, nhưng phải thừa nhận nó vẫn là lỗ đang mở.

### 4.3 ABAC

ABAC (Attribute-Based Access Control): quyết định dựa trên thuộc tính của user (phòng ban, tenant, cấp), tài nguyên (host group, mức nhạy cảm, chủ sở hữu), hành động và ngữ cảnh (giờ, IP, đã MFA chưa). Ví dụ EDR: "Analyst chỉ được chạy remote command trên host thuộc host group được giao, trong giờ làm việc, và phiên đã MFA trong 15 phút gần nhất."

RBAC thuần sẽ nổ số role ("analyst_finance", "analyst_hr"...), ABAC tránh được nhưng khó audit hơn ("ai được làm gì" phải tính ra từ luật).

```go
type Subject struct {
    UserID     string
    TenantID   string
    Role       string
    HostGroups map[string]bool
    MFAAt      time.Time
}

type Resource struct {
    TenantID  string
    HostGroup string
}

func CanRunCommand(s Subject, res Resource, now time.Time) bool {
    if s.TenantID != res.TenantID {
        return false // tenant luôn kiểm đầu tiên
    }
    if s.Role != "responder" && s.Role != "admin" {
        return false
    }
    if s.Role != "admin" && !s.HostGroups[res.HostGroup] {
        return false
    }
    return now.Sub(s.MFAAt) <= 15*time.Minute // step-up
}
```

### 4.4 ReBAC và Zanzibar

ReBAC (Relationship-Based): quyền suy ra từ quan hệ. Google Zanzibar (USENIX ATC 2019) lưu relation tuple dạng `object#relation@user`, ví dụ `doc:42#viewer@user:alice`, `folder:7#parent@doc:42`, và suy ra "alice xem được doc 42 vì là viewer của folder cha". Triển khai mã nguồn mở theo mô hình này: **OpenFGA**, **SpiceDB**. Hợp với chia sẻ kiểu Google Drive, tổ chức phân cấp (MSSP quản lý nhiều khách hàng, mỗi khách nhiều site).

### 4.5 Policy engine

| Công cụ | Dạng | Ghi chú |
|---|---|---|
| OPA (Open Policy Agent) | Ngôn ngữ Rego, chạy như sidecar/thư viện | Dự án CNCF graduated; dùng nhiều cho K8s admission |
| Casbin | Thư viện Go, model PERM | Hỗ trợ ACL/RBAC/ABAC bằng file model |
| Cedar | Ngôn ngữ policy của AWS, mã nguồn mở | Có công cụ phân tích policy |
| OpenFGA, SpiceDB | Dịch vụ ReBAC kiểu Zanzibar | Lưu tuple, trả lời "check" và "list objects" |

Khi nào cần: luật phân quyền thay đổi thường xuyên, nhiều service cần cùng một nguồn quyết định, cần audit/test policy tách khỏi code. Khi nào chưa cần: hệ một service, luật ổn định; một bảng role-permission như dự án là đủ.

### 4.6 BOLA/IDOR: lỗi số 1 thực tế

**IDOR** (Insecure Direct Object Reference), trong OWASP API Top 10 gọi là **API1:2023 BOLA** (Broken Object Level Authorization): endpoint nhận ID đối tượng nhưng không kiểm user có quyền với đúng đối tượng đó.

```text
GET /api/v1/hosts/8f2c.../commands   (của tenant B)
Authorization: Bearer <token hợp lệ của user tenant A>
-> 200 và trả dữ liệu tenant B   (lỗi BOLA)
```

Có token hợp lệ, có permission `host:read`, nhưng không phải host của mình. Kiểm role không bắt được lỗi này; phải kiểm **quan hệ user với đối tượng**.

Cách phòng tốt nhất là **kiểm ngay trong query**, để không thể quên:

```go
// Đúng: điều kiện sở hữu nằm trong WHERE; không có dòng thì 404
row := pool.QueryRow(ctx,
    `SELECT id, hostname, os FROM hosts WHERE id = $1 AND tenant_id = $2`,
    hostID, tenantID)
if err := row.Scan(&h.ID, &h.Hostname, &h.OS); errors.Is(err, pgx.ErrNoRows) {
    writeProblem(w, Problem{Title: "Not Found", Status: 404})
    return
}

// Sai: đọc theo id rồi mới kiểm, dễ quên ở một handler nào đó
// row := pool.QueryRow(ctx, `SELECT ... FROM hosts WHERE id = $1`, hostID)
```

**Trong dự án** ([guard/chusohuu.go](../../internal/platform/guard/chusohuu.go)): guard `Ownership(loai)` port `OwnershipGuard` của Nest, đặt sau `Perm`:

- Không có user: 403.
- Role `ADMIN` (claim trong token): cho qua, không đọc DB.
- Param `id` rỗng: 403.
- `s.Chu.LaChu(ctx, loai, userID, id)` đọc chủ sở hữu từ DB (iam/rbac đọc chéo catalog). Lỗi: **500 (fail closed)**. Không phải chủ: **403**.
- Dùng cho route ghi product (lát 3e) cùng `RecentAuth`, với `authz.TaiNguyenSanPham`.

Nhận xét khi bị hỏi: guard tách khỏi query nên có một khe TOCTOU lý thuyết (kiểm chủ rồi mới ghi trong một bước khác); và trả 403 làm lộ "tài nguyên có tồn tại". Thiết kế mới em sẽ đưa điều kiện sở hữu vào chính câu `UPDATE ... WHERE id = $1 AND owner_id = $2` và trả 404.

### 4.7 BFLA và BOPLA (mass assignment)

- **API5:2023 BFLA** (Broken Function Level Authorization): user thường gọi được chức năng admin, ví dụ `DELETE /api/v1/admin/agents/{id}` chỉ ẩn trên UI mà server không kiểm role. Phòng: mọi route admin gắn guard quyền, nhóm route admin dưới một router có guard chung, test tự động "USER gọi mọi route admin phải 403".
- **API3:2023 BOPLA** (Broken Object Property Level Authorization): lộ hoặc cho sửa field không được phép. Hai dạng:
  - Excessive data exposure: trả nguyên struct DB (có `password_hash`, `internal_notes`). Phòng: DTO output riêng.
  - Mass assignment: client gửi `{"role":"ADMIN"}` trong body cập nhật hồ sơ và server bind thẳng vào model. Phòng: DTO input allowlist, từ chối field lạ.

Trong dự án: [jsquery](../../internal/platform/jsquery/schema.go) tái hiện `ValidationPipe` của Nest với `{whitelist, forbidNonWhitelisted, transform}`: key không khai trong DTO bị **400** `property <key> should not exist`, nên không thể mass-assign field lạ. Handler ghi DTO output riêng, không trả struct sqlc thô. Role luôn lấy từ DB khi phát token (spec SP2 A21), không bao giờ từ input.

### 4.8 Multi-tenant và PostgreSQL Row-Level Security

EDR thường phục vụ nhiều khách hàng (hoặc một MSSP quản lý nhiều khách). Rò dữ liệu giữa tenant là sự cố nghiêm trọng nhất. Phòng nhiều lớp:

1. Mọi bảng nghiệp vụ có `tenant_id`, mọi index bắt đầu bằng `tenant_id`.
2. Tầng ứng dụng luôn `WHERE tenant_id = $n` (lấy tenant từ token, không từ input).
3. **RLS** làm lưới an toàn khi ai đó quên WHERE.
4. Test tự động cross-tenant.

```sql
ALTER TABLE alerts ENABLE ROW LEVEL SECURITY;
ALTER TABLE alerts FORCE ROW LEVEL SECURITY;  -- áp cả với chủ bảng
CREATE POLICY tenant_isolation ON alerts
  USING      (tenant_id = current_setting('app.tenant_id')::uuid)
  WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
```

```go
func withTenant(ctx context.Context, pool *pgxpool.Pool, tenantID string, fn func(pgx.Tx) error) error {
    tx, err := pool.Begin(ctx)
    if err != nil {
        return err
    }
    defer tx.Rollback(ctx) // no-op nếu đã Commit
    // is_local = true: chỉ sống tới hết transaction
    if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
        return err
    }
    if err := fn(tx); err != nil {
        return err
    }
    return tx.Commit(ctx)
}
```

Chi tiết dễ sai:

- **PgBouncer transaction mode**: một kết nối server có thể phục vụ client khác ở transaction sau. `SET` cấp session (không LOCAL) sẽ "rò" tenant sang client khác. `set_config(..., true)` hay `SET LOCAL` chỉ sống tới hết transaction nên an toàn. Dự án chạy sau PgBouncer transaction mode (`:6432` ở dev), lý do pool dùng `QueryExecModeCacheDescribe` (xem [PostgreSQL](05-postgresql.md)).
- Chủ bảng và role có `BYPASSRLS` hoặc superuser bỏ qua RLS, trừ khi `FORCE ROW LEVEL SECURITY` (áp cho chủ bảng). App không được kết nối bằng superuser.
- Bật RLS mà không có policy nào thì mặc định **từ chối hết**.
- `current_setting('app.tenant_id')` khi chưa set sẽ lỗi; có thể dùng `current_setting('app.tenant_id', true)` (trả NULL) để policy trả rỗng thay vì lỗi.

Vì sao RLS không thay được kiểm quyền ở app: RLS chỉ biết tenant/role DB, không biết luật nghiệp vụ (ownership trong tenant, trạng thái đơn, host group); app thường kết nối bằng một role chung. RLS là defense-in-depth chống quên WHERE.

Trong dự án: không có multi-tenant, không dùng RLS. Ownership kiểm ở guard và trong store.

### 4.9 Least privilege ở mọi tầng

- **DB**: role ứng dụng chỉ có `SELECT/INSERT/UPDATE/DELETE` trên schema cần thiết; role migrate riêng; bảng audit chỉ cho `INSERT`.
- **Container**: chạy non-root, filesystem read-only, drop capabilities (xem [Linux, Docker, Git](08-linux-docker-git.md)).
- **Secret**: mỗi service một credential riêng, xoay vòng được.
- **CI**: token CI quyền tối thiểu. Dự án dùng một **deploy key chỉ đọc** (`NEST_DEPLOY_KEY`) gắn trên repo Nest để job `schema-drift` checkout, comment trong [ci.yml](../../.github/workflows/ci.yml) ghi cách xoay key.

### 4.10 Audit log

**Ghi gì** (OWASP Logging Cheat Sheet): when (thời điểm), where (service, host, IP nguồn), who (user, service account, agent), what (hành động, đối tượng, giá trị cũ/mới), result (thành công/thất bại, lý do). **Không ghi** mật khẩu, token, khoá, PII không cần thiết. Chống log injection (encode CR/LF; dùng log có cấu trúc). Bảo vệ log khỏi sửa và truy cập trái phép.

**Chống sửa (tamper-evident)**:

- Append-only: role DB của app chỉ có `INSERT` trên bảng audit.
- Hash chain: mỗi bản ghi chứa hash của bản trước; sửa một dòng làm đứt chuỗi từ đó về sau.
- Đẩy gần realtime ra kho ngoài (SIEM, object storage WORM) để kẻ chiếm server không xoá được dấu vết.

```go
type AuditRecord struct {
    Seq      int64
    At       time.Time
    Actor    string
    Action   string
    Target   string
    Result   string
    PrevHash []byte
    Hash     []byte
}

func chain(prev []byte, r AuditRecord) []byte {
    h := sha256.New()
    h.Write(prev)
    fmt.Fprintf(h, "%d|%s|%s|%s|%s|%s",
        r.Seq, r.At.UTC().Format(time.RFC3339Nano), r.Actor, r.Action, r.Target, r.Result)
    return h.Sum(nil)
}
// Kiểm toàn vẹn: duyệt theo Seq, tính lại chain(prev, r) và so với r.Hash.
```

**Trong dự án** ([platform/audit/audit.go](../../internal/platform/audit/audit.go)):

- Bảng `platform.audit_logs` có `user_id, action, entity_type, entity_id, old_value, new_value (jsonb), ip_address, user_agent, correlation_id, created_at`.
- `old_value`/`new_value` đi qua bản port `maskPiiDeep` trước khi ghi; mask lỗi thì ghi NULL, **không bao giờ ghi bản chưa mask**.
- Ghi bằng goroutine **fire-and-forget** với `context.WithTimeout(context.WithoutCancel(ctx), 5s)`: không bị huỷ khi client ngắt, có hạn để không rò goroutine; lỗi INSERT chỉ log warn và nuốt (khớp Nest); panic trong goroutine được recover. Có bộ đếm việc để shutdown chờ các lần ghi còn bay.
- Sự kiện ghi: `user.login.success`, `user.login.failed` (kèm lý do `user_not_found`/`wrong_password`), `user.token.refreshed`, thu hồi với lý do `refresh_token_reuse_detected`... Audit của anonymize ghi thẳng trong transaction.
- Spec tổng §7.5 chỉ ra lỗi của Nest: `AuditService.log` lấy kết nối thứ hai trong lúc một transaction đang mở, dưới PgBouncer transaction mode có thể deadlock pool khi tải cao; spec định hướng phía Go gom audit vào context và flush **sau commit**, nhưng code hiện tại chưa làm như vậy (vẫn fire-and-forget như dòng trên) ([spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md)).
- **Khoảng trống**: không có cơ chế chống sửa (không hash chain, không đẩy ra kho ngoài), lỗi ghi bị nuốt. Với EDR, audit của remote command phải được bảo đảm (ghi trong cùng transaction với việc tạo lệnh, hoặc outbox), không fire-and-forget.

### 4.11 Thiết kế mẫu: phân quyền remote command cho EDR

```text
POST /api/v1/hosts/{id}/commands {"type":"run_script", ...}
  1. AuthN: JWT hợp lệ (iss, aud, exp, alg pin), phiên còn trong allowlist.
  2. RBAC: role có "command:run_script".
  3. Tenant + ABAC: host thuộc tenant của user và thuộc host group được giao (trong WHERE).
  4. Step-up: MFA trong 15 phút gần nhất, nếu không thì 401 kèm yêu cầu xác thực lại.
  5. Four-eyes cho lệnh nguy hiểm (gỡ agent, chạy script trên > N host): tạo yêu cầu,
     người thứ hai phê duyệt.
  6. Ghi lệnh + audit trong CÙNG transaction (hoặc outbox), Idempotency-Key chống tạo đôi.
  7. Lệnh gửi xuống agent có chữ ký server và expires_at; agent verify trước khi chạy.
  8. Kết quả từ agent cập nhật lệnh và audit; đẩy sự kiện ra SIEM.
```

### Câu hỏi nhanh tự kiểm (mục 4)

1. BOLA khác BFLA thế nào?
2. Vì sao kiểm ownership trong `WHERE` tốt hơn kiểm sau khi đọc?
3. Vì sao dùng `set_config(..., true)` thay vì `SET` khi chạy sau PgBouncer transaction mode?
4. Guard `Perm` của dự án xử lý thế nào khi Redis lỗi, và vì sao?
5. NB-047 thuộc hạng mục OWASP nào?

<details>
<summary>Đáp án</summary>

1. BOLA: có quyền với loại tài nguyên nhưng truy cập được đối tượng không phải của mình (kiểm theo đối tượng). BFLA: gọi được chức năng không được phép, ví dụ API admin (kiểm theo chức năng).
2. Không thể quên ở một handler, không có khe giữa kiểm và dùng, và kết quả "không tồn tại" lẫn "không phải của bạn" đều là không có dòng, trả 404 không lộ thông tin.
3. Transaction mode trả kết nối về pool sau mỗi transaction; `SET` cấp session sẽ dính sang client kế tiếp dùng kết nối đó. `is_local = true` giới hạn trong transaction.
4. Trả 500, không cho qua (fail closed), vì cho qua khi không kiểm được quyền là mở cửa cho mọi request trong lúc Redis lỗi.
5. A01:2025 Broken Access Control (trong API Top 10 gần với API5 BFLA vì USER gọi được route admin).

</details>

Nguồn:
- OWASP API Security Top 10 2023: https://api-security.owasp.org/editions/2023/en/0x11-t10/
- OWASP Authorization Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html †
- Zanzibar paper: https://research.google/pubs/zanzibar-googles-consistent-global-authorization-system/ †
- OpenFGA concepts: https://openfga.dev/docs/authorization-concepts †
- Open Policy Agent: https://www.openpolicyagent.org/docs/latest/ †
- Casbin: https://casbin.org/docs/overview †
- Cedar: https://www.cedarpolicy.com/ †
- PostgreSQL Row Security Policies: https://www.postgresql.org/docs/current/ddl-rowsecurity.html †
- PostgreSQL set_config: https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADMIN-SET †
- OWASP Logging Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html †

---

## 5. OWASP Top 10:2025 và OWASP API Security Top 10:2023

### 5.1 Danh sách 2025

OWASP Top 10 là danh sách nhận thức về các nhóm rủi ro phổ biến nhất của ứng dụng web, không phải checklist đầy đủ. Bản 2025 được công bố tại OWASP Global AppSec 11/2025 theo báo chí; trang chính thức không ghi ngày phát hành, danh sách dưới đây là danh sách trên trang chính thức tại 19/12/2026.

| ID | Tên | Thay đổi so với 2021 | Số CWE |
|---|---|---|---|
| A01 | Broken Access Control | Giữ #1; SSRF (A10:2021) gộp vào | 40 |
| A02 | Security Misconfiguration | Từ #5 lên #2 | 16 |
| A03 | Software Supply Chain Failures | Mở rộng từ A06:2021 Vulnerable and Outdated Components (dependency, build system, phân phối) | 5 |
| A04 | Cryptographic Failures | Từ #2 xuống #4 | 32 |
| A05 | Injection | Từ #3 xuống #5 (gồm từ XSS tới SQLi) | 38 |
| A06 | Insecure Design | Từ #4 xuống #6 | không ghi |
| A07 | Authentication Failures | Giữ #7, đổi tên từ "Identification and Authentication Failures" | 36 |
| A08 | Software or Data Integrity Failures | Giữ #8 | không ghi |
| A09 | Security Logging & Alerting Failures | Giữ #9, đổi tên (nhấn mạnh alerting) | 5 |
| A10 | Mishandling of Exceptional Conditions | MỚI: xử lý lỗi sai, lỗi logic, fail open | 24 |

Câu trả lời gọn cho "2025 khác 2021 thế nào": SSRF gộp vào Access Control; Misconfiguration lên #2; Supply Chain thành hạng mục riêng (mở rộng từ "components"); thêm A10 Exceptional Conditions; Logging nhấn mạnh Alerting; Crypto, Injection, Insecure Design tụt hạng.

### 5.2 A01 Broken Access Control

**Mô tả**: user làm được việc ngoài quyền: xem/sửa dữ liệu người khác (IDOR/BOLA), gọi chức năng admin (BFLA), leo thang quyền, sửa token/cookie để đổi quyền, CORS sai cho phép origin lạ đọc dữ liệu, và từ 2025 là **SSRF**.

**Ví dụ dự án**: **NB-047**, role USER có `payment:read` nên người mua đọc được `GET /admin/payments` và giao dịch của người khác ([nest-bugs.md](../nest-bugs.md)). Phòng thủ có sẵn: Perm guard (RBAC), Ownership guard (BOLA), RecentAuth (step-up), CORS chỉ trả một origin tĩnh `FRONTEND_URL` không bao giờ phản chiếu `Origin` của request ([cors.go](../../internal/platform/middleware/cors.go)).

**Phòng trong Go**: deny-by-default ở middleware; ownership trong query (`WHERE id = $1 AND tenant_id = $2`, mục 4.6); DTO input allowlist và DTO output riêng; test tự động "role thấp gọi route cao phải 403".

**SSRF** (nay thuộc A01): tính năng "fetch URL" (webhook, threat-intel feed, `jku` của JWT, tải file từ URL) bị lợi dụng gọi `169.254.169.254` (metadata cloud, lấy credential) hoặc dịch vụ nội bộ. Với EDR, tính năng "tích hợp threat intel từ URL" là bề mặt SSRF điển hình.

Sai lầm hay gặp: resolve hostname, kiểm IP, rồi mới gọi. Giữa hai lần resolve, DNS có thể đổi (DNS rebinding). Phải kiểm IP **tại thời điểm dial**, khi địa chỉ đã là IP:

```go
func ssrfSafeClient() *http.Client {
    d := &net.Dialer{
        Timeout: 5 * time.Second,
        Control: func(network, address string, _ syscall.RawConn) error {
            host, _, err := net.SplitHostPort(address) // address đã là IP sau resolve
            if err != nil {
                return err
            }
            ip, err := netip.ParseAddr(host)
            if err != nil {
                return err
            }
            if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
                ip.IsUnspecified() || ip.IsMulticast() {
                return fmt.Errorf("blocked destination %s", ip)
            }
            return nil
        },
    }
    return &http.Client{
        Timeout: 10 * time.Second,
        Transport: &http.Transport{
            DialContext: d.DialContext,
            Proxy:       nil, // không đi qua proxy môi trường, tránh vòng qua kiểm tra
        },
        // Không tự theo redirect: redirect có thể trỏ vào địa chỉ nội bộ
        CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
    }
}
```

Bổ sung: allowlist scheme (chỉ `https`) và host khi có thể, giới hạn kích thước response (`io.LimitReader`), không trả nguyên nội dung lỗi của upstream cho client. `169.254.169.254` thuộc link-local nên bị `IsLinkLocalUnicast` chặn.

### 5.3 A02 Security Misconfiguration

**Mô tả**: cấu hình mặc định không an toàn, tính năng debug bật ở production, thông báo lỗi lộ stack trace, header bảo mật thiếu, CORS quá rộng, dịch vụ quản trị mở ra Internet, thiếu timeout.

**Ví dụ dự án (điểm tốt)**:

- [middleware/security.go](../../internal/platform/middleware/security.go) tái hiện `helmet` của Nest, giá trị **chép nguyên văn từ header thật** Nest trả về (golden test so từng key), không đoán từ tài liệu:

```go
h.Set("Content-Security-Policy",
    "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';"+
        "font-src 'self' https: data:;img-src 'self' data:;object-src 'none';"+
        "script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';"+
        "upgrade-insecure-requests")
h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
h.Set("X-Content-Type-Options", "nosniff")
h.Set("X-Frame-Options", "DENY")
h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
h.Set("X-XSS-Protection", "0") // tắt bộ lọc XSS cũ của trình duyệt, theo khuyến nghị hiện đại
```

- `ReadHeaderTimeout: 10 * time.Second` ở cả `cmd/api` và `cmd/shadowproxy` chống Slowloris (client nhỏ giọt header giữ goroutine và kết nối vô hạn). Comment trong [shadowproxy/main.go](../../cmd/shadowproxy/main.go) nhấn mạnh proxy là bề mặt Internet của cả hệ.
- Không import `net/http/pprof` (gói này tự đăng ký `/debug/pprof/` vào `http.DefaultServeMux`, lộ nếu server public dùng mux mặc định).
- Config **fail-fast**: thiếu biến môi trường bắt buộc thì không boot; production từ chối `JWT_SECRET`/`JWT_REFRESH_SECRET` ngắn hơn 32 byte ([config.go](../../internal/platform/config/config.go)).
- Lỗi 500 trả envelope chung `Internal server error`, không lộ stack.

**Điểm cần lưu ý**: route `/api/v1/metrics` (Prometheus) được mount trong nhóm public của router (giống Nest, chỉ qua rate limit) trong `cmd/api/wire.go`. Khi lên production, em sẽ chặn route này ở ingress hoặc tách sang cổng nội bộ, vì metrics lộ tên route, tải, lỗi.

**Phòng trong Go**: mux riêng cho debug bind `127.0.0.1`; không dùng `DefaultServeMux` cho server public; đặt đủ timeout server và client; CORS allowlist, không phản chiếu Origin tuỳ ý kèm credentials (trình duyệt từ chối `*` khi có credentials, nhưng phản chiếu Origin bất kỳ thì không bị chặn).

```go
// pprof chỉ trên cổng nội bộ
debugMux := http.NewServeMux()
debugMux.HandleFunc("/debug/pprof/", pprof.Index)
debugMux.HandleFunc("/debug/pprof/profile", pprof.Profile)
go func() {
    _ = http.ListenAndServe("127.0.0.1:6060", debugMux) // không public
}()
```

### 5.4 A03 Software Supply Chain Failures

**Mô tả**: rủi ro đến từ dependency (thư viện có lỗ hổng, gói bị chiếm quyền, typosquatting), công cụ build, CI/CD, kênh phân phối artifact.

**Với EDR đặc biệt nặng**: server phân phối cập nhật xuống hàng chục nghìn endpoint chạy quyền SYSTEM/root. Một chuỗi cung ứng bị xâm nhập biến sản phẩm bảo mật thành "botnet hợp pháp".

**Go có sẵn gì**: `go.sum` ghi hash từng module; checksum database `sum.golang.org` xác minh module không bị thay đổi sau khi công bố; GOPROXY cache bất biến. `govulncheck` dùng Go vulnerability database và **phân tích lời gọi** để chỉ báo lỗ hổng mà code thực sự gọi tới, giảm false positive so với quét theo phiên bản.

**Ví dụ dự án**:

- Điểm tốt: chính sách hạn chế dependency. Lát 3d.2 tự ký AWS SigV4 bằng thư viện chuẩn thay vì thêm `minio-go`, vì "thêm dependency cần chủ dự án đồng ý" (comment đầu [storage/s3.go](../../internal/platform/storage/s3.go)). Công cụ sinh code `sqlc` được **pin cứng** `v1.31.1` trong CI để tránh trôi.
- Khoảng trống: CI **chưa chạy `govulncheck`**; GitHub Actions pin theo tag (`actions/checkout@v4`, `actions/setup-go@v5`), chưa pin theo commit SHA.

**Đề xuất thêm vào CI** (rẻ, giá trị cao):

```yaml
  vuln:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4      # nên pin theo commit SHA
      - uses: actions/setup-go@v5
        with: { go-version: '1.25.0' }
      - run: go install golang.org/x/vuln/cmd/govulncheck@latest
      - run: govulncheck ./...
```

Thêm nữa nếu có image: SBOM, ký image (cosign/Sigstore), SLSA provenance, quét image bằng Trivy (xem [Linux, Docker, Git](08-linux-docker-git.md)).

### 5.5 A04 Cryptographic Failures

**Mô tả**: dữ liệu nhạy cảm không mã hoá khi truyền/lưu, thuật toán yếu (MD5, SHA-1 cho mật khẩu, DES), khoá hardcode, sinh số ngẫu nhiên không an toàn, tự chế crypto.

**Phòng trong Go**:

- Số ngẫu nhiên cho token, salt, nonce: `crypto/rand`, **không** `math/rand`. Từ Go 1.24, `crypto/rand.Read` không trả lỗi (nguồn ngẫu nhiên hệ điều hành hỏng thì chương trình dừng), như comment trong `sinh.go` của dự án ghi.
- Mã hoá đối xứng: AEAD (AES-GCM, ChaCha20-Poly1305), không tự chế.
- TLS ≥ 1.2, ưu tiên 1.3 (`tls.Config.MinVersion`). Go 1.24 thêm module crypto FIPS 140-3 và bật mặc định trao đổi khoá hậu lượng tử lai X25519MLKEM768 trong `crypto/tls` (theo release notes, chưa mở lại trong phiên).
- Mật khẩu: Argon2id/bcrypt (mục 3.1).

```go
// Token ngẫu nhiên an toàn
func randomToken(n int) string {
    b := make([]byte, n)
    _, _ = rand.Read(b) // crypto/rand
    return base64.RawURLEncoding.EncodeToString(b)
}

// AES-GCM: nonce ngẫu nhiên, ghép vào đầu ciphertext
func seal(key, plaintext, aad []byte) ([]byte, error) {
    block, err := aes.NewCipher(key) // key 32 byte cho AES-256
    if err != nil {
        return nil, err
    }
    gcm, err := cipher.NewGCM(block)
    if err != nil {
        return nil, err
    }
    nonce := make([]byte, gcm.NonceSize())
    _, _ = rand.Read(nonce)
    return gcm.Seal(nonce, nonce, plaintext, aad), nil
}
```

**Ví dụ dự án**: token CSRF 32 byte `crypto/rand` (`Hex32NgauNhien` trong [authn/sinh.go](../../internal/platform/authn/sinh.go)); refresh token lưu dạng SHA-256 trong Redis; production bắt secret JWT ≥ 32 byte. Hạn chế đã biết: HS256 với một secret dùng chung hai backend (mục 3.4).

### 5.6 A05 Injection

**Mô tả**: dữ liệu không tin cậy được trình thông dịch hiểu thành lệnh: SQL, NoSQL/ES query DSL, OS command, LDAP, template, và **XSS** (HTML/JS trong trình duyệt).

**SQL injection, phòng trong Go**: pgx tham số hoá `$1`. pgx dùng extended protocol, giá trị gửi tách khỏi câu lệnh, nên không thể "thoát" ra khỏi chuỗi.

```go
// SAI: ghép chuỗi
q := fmt.Sprintf("SELECT * FROM hosts WHERE hostname = '%s'", r.URL.Query().Get("h"))
rows, err := pool.Query(ctx, q)

// ĐÚNG: tham số
rows, err := pool.Query(ctx, `SELECT id, hostname FROM hosts WHERE hostname = $1`, r.URL.Query().Get("h"))
```

Tên cột/hướng sort không tham số hoá được: allowlist (mục 1.7).

**Ví dụ dự án**: sqlc sinh code với tham số; SQL động chỉ ở `store_dynamic.go` dùng squirrel `$n`; định danh qua `pg.IdentQuote`; luật arch `L6-sql` buộc chữ SQL là hằng biên dịch ([test/arch/rules_test.go](../../test/arch/rules_test.go)). Query Elasticsearch dựng bằng **struct Go rồi `json.Marshal`**, không ghép chuỗi JSON; sort ES qua map allowlist `sapXepES` (`dungBodyTimKiem` trong [search/es_search.go](../../internal/search/es_search.go)).

**XSS, phòng trong Go**: `html/template` tự escape theo ngữ cảnh (HTML, attribute, JS, CSS, URL); `text/template` **không** escape. Kiểu `template.HTML` bỏ qua escape, chỉ dùng với nội dung tin cậy.

```go
var page = template.Must(template.New("p").Parse(`<p>Kết quả cho: {{.Q}}</p>`)) // html/template
// .Q = `<script>alert(1)</script>` sẽ được in thành &lt;script&gt;...
```

**Ví dụ dự án, lỗ đã biết NB-012**: trường `nameHighlight` của search là HTML không escape: `<mark>` bọc **tên sản phẩm thô**, tên chứa `<...>` đi nguyên văn. Test khoá: tên `Seed <b>` ra `<mark>Seed</mark> <b>`. Nếu frontend render bằng `dangerouslySetInnerHTML` hay tương đương thì seller đặt tên sản phẩm chứa script là stored XSS. Go port nguyên (hợp đồng đóng băng), đề xuất sửa: escape tên trước khi bọc `<mark>`, hoặc trả vị trí highlight thay vì HTML. Lưu ý: `json.Marshal` của Go escape `<` thành `\u003c` trong JSON, nhưng đó chỉ là cách viết trong JSON, trình duyệt parse ra vẫn là `<`, không phải biện pháp chống XSS.

**Command injection**: `exec.Command(name, args...)` không qua shell nên đối số không bị shell hiểu; tránh `exec.Command("sh", "-c", userInput)`. Với EDR, agent chạy script theo lệnh server là bề mặt cực nhạy: lệnh phải có chữ ký và allowlist loại lệnh.

**Log injection**: dùng `log/slog` structured, giá trị được encode, không thể chèn dòng log giả bằng `\n`.

### 5.7 A06 Insecure Design

**Mô tả**: lỗi nằm ở thiết kế, không phải ở cài đặt: thiếu threat modeling, thiếu giới hạn nghiệp vụ (bot vét hàng flash sale, brute force OTP, không giới hạn số lệnh cách ly), tin client.

**Ví dụ dự án**:

- **NB-010**: tham số `limit`, `minPrice`, `maxPrice` của search không có `@Max`, cursor là mảng JSON tuỳ ý. Một client ẩn danh làm Elasticsearch trả lỗi; **5 lỗi trong 10 giây mở circuit breaker 30 giây cho mọi người dùng**, đẩy toàn bộ search sang FTS PostgreSQL chậm hơn. Một cơ chế bảo vệ (breaker) trở thành công cụ DoS do thiết kế không phân biệt lỗi do input (4xx) với lỗi hệ thống. Đề xuất: `@Max` cho limit/giá, kiểm cursor, breaker bỏ qua 4xx do input; trong lúc chờ, chặn ở ingress. Hạng mục: A06, và API4:2023 Unrestricted Resource Consumption; cũng chạm A10 (xử lý lỗi).
- Điểm tốt: dự án có tài liệu thiết kế trước khi code (spec, plan, ADR) và sổ NB/ID, một dạng "threat model nhẹ" cho hành vi.

**Phòng**: threat modeling (STRIDE) cho luồng nhạy cảm; rate limit theo luồng nghiệp vụ; idempotency; giới hạn batch; four-eyes cho lệnh nguy hiểm.

### 5.8 A07 Authentication Failures

**Mô tả**: credential stuffing, brute force, mật khẩu yếu, lưu mật khẩu sai, session không hết hạn hoặc không thu hồi, JWT không kiểm đúng, lộ session id.

**Ví dụ dự án**: điểm tốt ở mục 3 (pin HMAC, tokenType, refresh rotation + reuse detection, dummy bcrypt, khoá theo email/IP). Lỗ đã biết **NB-042** (khoá vĩnh viễn khi `EXPIRE` lỗi), NB-041 (email phân biệt hoa thường), NB-031 (phiên ma khi hai refresh đồng thời).

### 5.9 A08 Software or Data Integrity Failures

**Mô tả**: tin dữ liệu hoặc code mà không kiểm toàn vẹn: cập nhật không ký, plugin không ký, deserialization dữ liệu không tin cậy, CI/CD bị chèn bước.

**Với EDR**: gói cập nhật agent, signature, rule phải **ký** (ví dụ Ed25519), khoá ký nằm trong HSM, agent verify trước khi áp dụng, có rollback; gói offline cũng phải mang chữ ký. `encoding/gob` không dành cho dữ liệu đối kháng.

```go
// Server (hệ thống build, khoá trong HSM): ký manifest của gói cập nhật
sig := ed25519.Sign(privKey, manifestBytes)

// Agent: public key nhúng sẵn trong binary agent
if !ed25519.Verify(pubKey, manifestBytes, sig) {
    return errors.New("cập nhật không hợp lệ: sai chữ ký")
}
// Kiểm thêm: phiên bản không thấp hơn bản đang chạy (chống rollback attack),
// hash từng file khớp manifest, rồi mới áp dụng.
```

**Ví dụ dự án**: drift gate `schema-drift` và `make sqlc-drift` bảo đảm code sinh và snapshot schema khớp nguồn (một dạng kiểm toàn vẹn build); job CI ghi cảnh báo to khi gate không chạy được thay vì "xanh im lặng" (comment trong [ci.yml](../../.github/workflows/ci.yml)). Không có ký artifact vì dự án chưa có image.

### 5.10 A09 Security Logging & Alerting Failures

**Mô tả**: không log sự kiện bảo mật, log có nhưng không ai cảnh báo, log thiếu ngữ cảnh để điều tra, log lộ dữ liệu nhạy cảm.

**Ví dụ dự án**:

- Log JSON bằng `log/slog`, correlation id `X-Correlation-ID` gắn vào mọi log của request ([middleware/correlation.go](../../internal/platform/middleware/correlation.go)), access log riêng.
- Audit login thành công/thất bại kèm lý do, refresh, thu hồi phiên ([audit.go](../../internal/platform/audit/audit.go)).
- Che PII: [platform/log/pii.go](../../internal/platform/log/pii.go) có `MaskDeep` che theo **tên trường** (email, phone, password, token, address...), chọn định dạng che theo tên trường chứ không theo nội dung (password chứa `@` vẫn thành `********`). Từng có lỗ **P6**: giá trị kiểu struct hoặc `map[string]string` đi thẳng xuống `JSONHandler` và lộ nguyên văn vì `MaskDeep` chỉ duyệt kiểu sinh từ JSON. Đã sửa ở lát 1d.1: chuẩn hoá bằng JSON round-trip (`chuanHoaJSON`, dùng `UseNumber` để giữ số lớn) trước khi che, có giới hạn độ sâu để map tự tham chiếu không làm tràn stack. Đây là câu chuyện tốt: phát hiện lỗ PII trong log trước khi mount route search đầu tiên.
- Rate limit log `throttler_deny`, `throttler_fail_open`.
- Khoảng trống: **alerting** (phần 2025 nhấn mạnh) chưa có trong repo: không có rule cảnh báo khi login fail tăng đột biến hay reuse detection xuất hiện; audit lỗi ghi bị nuốt.

**Phòng trong Go**:

```go
slog.WarnContext(ctx, "auth.refresh_reuse_detected",
    slog.String("sid", sid),
    slog.String("user_id", userID),
    slog.String("ip", clientIP),
    slog.String("correlation_id", cid),
)
// Đẩy log ra SIEM; alert rule: >N lần reuse_detected trong 5 phút, login fail theo IP tăng vọt...
```

### 5.11 A10 Mishandling of Exceptional Conditions

**Mô tả** (mới ở 2025): lỗi bị nuốt (`_ = err`), **fail-open** (lỗi kiểm quyền thì cho qua), panic làm sập process, transaction dở dang, trạng thái không nhất quán sau lỗi, thông báo lỗi lộ chi tiết.

**Ví dụ dự án, nên kể cả hai chiều**:

| Chỗ | Hành vi khi lỗi | Đánh giá |
|---|---|---|
| Perm guard, Ownership guard, RecentAuth | Redis/DB lỗi thì 500 | Fail closed, đúng |
| Rate limit (sliding window, token bucket) | Redis lỗi thì cho qua, log warn | Fail open có chủ đích (ưu tiên sẵn sàng, khớp Nest); cần alert khi xảy ra |
| `login_attempts` (NB-042) | `EXPIRE` lỗi thì key sống mãi, khoá vĩnh viễn | Lỗi xử lý điều kiện bất thường |
| Audit ghi lỗi | Log warn rồi nuốt | Chấp nhận cho audit đăng nhập; không chấp nhận cho audit remote command của EDR |
| Panic trong handler | [recover.go](../../internal/platform/middleware/recover.go) bắt, trả 500 chung | Đúng |
| Panic trong goroutine audit | recover riêng trong goroutine, bộ đếm vẫn giảm | Đúng (recover middleware không bắt được panic ở goroutine khác) |
| Đọc lại `routes.yaml` khi SIGHUP | File hỏng thì **giữ bảng cũ**, log lỗi | Đúng: lỗi cấu hình không làm gián đoạn routing |
| Circuit breaker ES (NB-010) | Lỗi do input cũng mở breaker | Thiết kế sai cách phân loại lỗi |

**Phòng trong Go**:

```go
// 1. Transaction: luôn defer Rollback (no-op sau Commit)
tx, err := pool.Begin(ctx)
if err != nil {
    return err
}
defer tx.Rollback(ctx)
// ... nghiệp vụ ...
return tx.Commit(ctx)

// 2. Fail closed khi không kiểm được quyền
ok, err := checker.CoQuyen(ctx, role, perm)
if err != nil {
    return status500() // KHÔNG cho qua
}
if !ok {
    return status403()
}

// 3. Recover trong goroutine tự spawn: panic ở goroutine không có recover làm sập cả process
go func() {
    defer func() {
        if r := recover(); r != nil {
            slog.Error("background panic", "panic", fmt.Sprintf("%T", r))
        }
    }()
    work()
}()
```

Thêm: `errcheck` hoặc `go vet` trong CI để bắt lỗi bị bỏ qua; timeout và circuit breaker cho mọi lời gọi ngoài; deadline budget xuyên service.

### 5.12 Ánh xạ sang OWASP API Security Top 10:2023

| API 2023 | Tên | Gần với Top 10:2025 | Ví dụ trong dự án hoặc EDR |
|---|---|---|---|
| API1 | Broken Object Level Authorization | A01 | Ownership guard; EDR: host của tenant khác |
| API2 | Broken Authentication | A07 | JWT pin HMAC, refresh rotation |
| API3 | Broken Object Property Level Authorization | A01 | jsquery `forbidNonWhitelisted` chặn mass assignment |
| API4 | Unrestricted Resource Consumption | A06, A10 | NB-010; jsbody giới hạn 100 kB; rate limit |
| API5 | Broken Function Level Authorization | A01 | Perm guard; NB-047 (USER gọi route admin) |
| API6 | Unrestricted Access to Sensitive Business Flows | A06 | Flash sale bị bot vét; EDR: cách ly hàng loạt |
| API7 | Server Side Request Forgery | A01 | Dialer kiểm IP lúc dial |
| API8 | Security Misconfiguration | A02 | Security headers, `/metrics` public |
| API9 | Improper Inventory Management | A02 | Route cũ không ai quản lý, reflection gRPC bật ở prod; dự án có `routes.yaml` allowlist từng route |
| API10 | Unsafe Consumption of APIs | A08, A05 | Tin response của API bên thứ ba (threat intel) mà không validate |

### Câu hỏi nhanh tự kiểm (mục 5)

1. SSRF trong bản 2025 nằm ở hạng mục nào?
2. Vì sao kiểm IP sau khi resolve DNS rồi mới gọi vẫn bị SSRF?
3. Cho một ví dụ fail-open hợp lý và một ví dụ fail-open nguy hiểm trong dự án.
4. Vì sao `json.Marshal` escape `<` không chống được NB-012?
5. `govulncheck` khác quét dependency theo phiên bản ở điểm nào?

<details>
<summary>Đáp án</summary>

1. A01 Broken Access Control.
2. DNS rebinding: lần resolve để kiểm và lần resolve khi dial có thể ra IP khác. Phải kiểm IP trong `net.Dialer.Control`, lúc địa chỉ đã là IP thật sẽ kết nối.
3. Hợp lý: rate limit cho qua khi Redis lỗi (ưu tiên sẵn sàng, có log). Nguy hiểm: nếu guard quyền cho qua khi Redis lỗi; dự án làm ngược lại (500).
4. `\u003c` chỉ là cách viết trong chuỗi JSON; sau khi frontend parse JSON, giá trị vẫn là `<b>`, render như HTML thì vẫn là thẻ HTML.
5. govulncheck phân tích đồ thị lời gọi và chỉ báo lỗ hổng mà code thực sự gọi tới hàm bị ảnh hưởng, nên ít false positive hơn.

</details>

Nguồn:
- OWASP Top 10:2025 Introduction: https://top10.owasp.org/2025/0x00_2025-Introduction/
- The Register về công bố Top 10 2025 (11/11/2025): https://www.theregister.com/2025/11/11/new_owasp_top_ten_broken/
- OWASP API Security Top 10 2023: https://api-security.owasp.org/editions/2023/en/0x11-t10/
- OWASP SSRF Prevention Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html †
- net.Dialer: https://pkg.go.dev/net#Dialer †
- net/http/pprof: https://pkg.go.dev/net/http/pprof †
- MDN CORS: https://developer.mozilla.org/en-US/docs/Web/HTTP/CORS †
- OWASP HTTP Headers Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/HTTP_Headers_Cheat_Sheet.html †
- net/http Server: https://pkg.go.dev/net/http#Server †
- Go Module Mirror and Checksum Database: https://go.dev/blog/module-mirror-launch †
- Go vulnerability management: https://go.dev/security/vuln/ †
- govulncheck: https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck †
- GitHub Actions security hardening (third-party actions): https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions#using-third-party-actions †
- SLSA: https://slsa.dev/ †
- crypto/rand: https://pkg.go.dev/crypto/rand †
- crypto/tls: https://pkg.go.dev/crypto/tls †
- Go 1.24 release notes: https://go.dev/doc/go1.24 †
- pgx v5: https://pkg.go.dev/github.com/jackc/pgx/v5 †
- html/template: https://pkg.go.dev/html/template †
- os/exec: https://pkg.go.dev/os/exec †
- OWASP Threat Modeling Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Threat_Modeling_Cheat_Sheet.html †
- crypto/ed25519: https://pkg.go.dev/crypto/ed25519 †
- encoding/gob (security note): https://pkg.go.dev/encoding/gob †
- OWASP Deserialization Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Deserialization_Cheat_Sheet.html †
- log/slog: https://pkg.go.dev/log/slog †
- pgx Tx: https://pkg.go.dev/github.com/jackc/pgx/v5#Tx †

---

## 6. Input validation, upload file, quản lý secret

### 6.1 Input validation

Nguyên tắc (OWASP Input Validation Cheat Sheet):

- Validate **phía server**, theo **allowlist** (cho phép cái đã biết), không blocklist.
- Kiểm cú pháp (kiểu, định dạng, độ dài) và ngữ nghĩa (ngày bắt đầu trước ngày kết thúc, ID thuộc tenant).
- **Giới hạn kích thước** mọi thứ: body, số phần tử mảng, độ sâu lồng, độ dài chuỗi, số tham số query.
- Từ chối field lạ để chặn mass assignment.
- Validation không thay escape đầu ra (XSS) hay tham số hoá (SQLi); nó là một lớp.

Bản stdlib tối thiểu cho một handler JSON:

```go
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
    if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
        return errUnsupportedMedia // 415
    }
    r.Body = http.MaxBytesReader(w, r.Body, 100<<10) // 100 KiB, vượt thì lỗi *http.MaxBytesError (413)
    dec := json.NewDecoder(r.Body)
    dec.DisallowUnknownFields() // field lạ là lỗi
    if err := dec.Decode(dst); err != nil {
        return err // 400
    }
    // Chỉ một giá trị JSON: `{"a":1}{"b":2}` phải bị từ chối
    if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
        return errors.New("body chứa nhiều hơn một giá trị JSON")
    }
    return nil
}

type CreateCommand struct {
    Type    string   `json:"type"`
    HostIDs []string `json:"hostIds"`
}

func (c CreateCommand) Validate() error {
    switch c.Type { // allowlist
    case "isolate", "release", "collect_triage":
    default:
        return fmt.Errorf("type không hợp lệ")
    }
    if len(c.HostIDs) == 0 || len(c.HostIDs) > 500 {
        return fmt.Errorf("hostIds phải có 1 tới 500 phần tử")
    }
    for _, id := range c.HostIDs {
        if _, err := uuid.Parse(id); err != nil {
            return fmt.Errorf("hostId không phải UUID")
        }
    }
    return nil
}
```

**Trong dự án**, vì phải khớp NestJS tới từng byte nên không dùng thẳng `encoding/json` cho thân request:

- [platform/jsbody](../../internal/platform/jsbody/jsbody.go): port body-parser của Express 5. Trần **100 kB (102400 byte) tính sau giải nén** (gzip/deflate), vượt thì 413; charset/encoding lạ thì 415. Parser **không đệ quy** (dùng ngăn xếp khung trên heap), nên JSON lồng rất sâu không làm tràn stack goroutine. Có **fuzz test vi sai** `FuzzKiemCuPhap_KhopParse` ([kiem_test.go](../../internal/platform/jsbody/kiem_test.go)) so bộ kiểm cú pháp với parser dựng cây trên byte ngẫu nhiên; CI chạy thêm 30 giây đột biến mỗi lần.
- [platform/jsquery](../../internal/platform/jsquery/than.go): tái hiện `ValidationPipe` `{whitelist, forbidNonWhitelisted, transform}`: key lạ thì 400 `property <key> should not exist`. Thân lồng từ **1272 tầng** (`DoSauToiDa`) trở lên trả 500, đúng ngưỡng đo được trên Nest (ID-034). Query string chỉ đọc 1000 đoạn đầu như `querystring.parse` của Node.
- Param path UUID qua `PathUUID` (tương đương `ParseUUIDPipe`).

Bài học khi kể: input validation không chỉ là "check field bắt buộc"; nó gồm giới hạn tài nguyên (100 kB, độ sâu, số key) để không bị DoS, và dự án khoá các giới hạn đó bằng corpus sinh từ Node thật cộng fuzz.

### 6.2 Upload file an toàn

Rủi ro: upload file thực thi rồi truy cập được (RCE), file quá lớn (DoS), giả MIME, path traversal qua tên file (`../../etc/passwd`), XSS qua SVG/HTML, malware phân phối lại.

Nguyên tắc (OWASP File Upload Cheat Sheet): allowlist extension và MIME; **kiểm magic bytes** (`http.DetectContentType` đọc 512 byte đầu); **đổi tên** file phía server; lưu ngoài webroot hoặc object storage; giới hạn kích thước; presigned URL hạn ngắn; quét malware; phục vụ file từ domain riêng với `Content-Disposition` phù hợp.

**Mẫu presigned upload** (client tải thẳng lên object storage, server không chuyển byte):

```text
1. Client  -> API: POST /upload/presigned {type, mimeType, size, checksum, originalName}
2. API: kiểm MIME allowlist + size theo loại; tạo/tìm bản ghi file (PENDING);
        sinh object key mới; ký URL PUT hoặc form POST (SigV4), hạn 300 giây
3. API    -> Client: URL/form đã ký
4. Client -> MinIO/S3: PUT/POST byte file (server không thấy byte)
5. Client  -> API: POST /upload/confirm {fileId}
6. API: StatObject trên storage, so size và content-type thực tế với khai báo,
        kiểm lại luật; khớp thì COMPLETED
```

**Trong dự án** ([platform/storage/storage.go](../../internal/platform/storage/storage.go), [s3.go](../../internal/platform/storage/s3.go), [internal/upload](../../internal/upload/handler.go)):

- MIME allowlist `image/jpeg`, `image/png`, `image/webp`; trần theo loại: ảnh sản phẩm 2 MiB, avatar và logo shop 1 MiB, banner và ảnh review 5 MiB...
- Object key do server sinh: `<thư mục theo ngày>/<uuid>.<đuôi>`, không dùng tên gốc làm đường dẫn, nên không có path traversal.
- Presigned hạn **300 giây** (`PRESIGNED_URL_EXPIRY`). Form POST kèm policy `content-length-range` từ 1 tới trần của loại và `Content-Type` cố định, nên storage tự từ chối file to hơn.
- Bước confirm `Stat` object thật: size khác khai báo thì 400 "Kích thước file không khớp", content-type khác thì 400 "Loại file không khớp".
- Khử trùng theo checksum (file đã COMPLETED cùng checksum thì dùng lại).
- **SigV4 tự viết bằng stdlib** (không thêm `minio-go`), byte URL ký khớp `minio-js` nhờ corpus `testdata/ky.jsonl`. SigV4 tóm tắt: dựng canonical request (method, path, query đã sắp, header đã ký, hash payload hoặc `UNSIGNED-PAYLOAD`), băm thành string-to-sign kèm scope `ngày/region/service/aws4_request`, khoá ký sinh bằng chuỗi HMAC `secret → ngày → region → service → aws4_request`, chữ ký là HMAC-SHA256 của string-to-sign. Secret không bao giờ rời server, URL ký chỉ dùng được cho đúng object, đúng method, trong đúng hạn.

Khoảng trống nên nói thật:

- Không kiểm **magic bytes**: content-type lúc confirm lấy từ metadata object, vốn do client đặt khi upload. Một file HTML/SVG đổi tên thành `image/png` vẫn qua. Cách lấp: đọc vài trăm byte đầu của object (range GET) và chạy `http.DetectContentType`, hoặc xử lý ảnh lại (decode và encode lại) ở worker.
- Đuôi file lấy từ tên gốc, không đối chiếu với MIME.
- Không quét malware (với EDR thì upload mẫu malware là tính năng, phải cô lập kho mẫu).
- Khử trùng theo checksum **client khai báo**: biết checksum của một file đã có là nhận được tham chiếu tới object đó mà không cần upload. Với ảnh công khai thì rủi ro thấp; với object riêng tư thì đây là kênh lộ cần cân nhắc (chỉ khử trùng trong phạm vi cùng chủ).

```go
// Kiểm magic bytes sau khi đọc vài trăm byte đầu của object
func sniffImage(head []byte) (string, bool) {
    ct := http.DetectContentType(head) // đọc tối đa 512 byte đầu
    switch ct {
    case "image/jpeg", "image/png", "image/webp":
        return ct, true
    }
    return ct, false
}
```

### 6.3 Quản lý secret

Nguyên tắc (OWASP Secrets Management Cheat Sheet):

- Không commit secret, không bake vào image, không log.
- Dùng secret manager (Vault, cloud KMS/Secrets Manager) hoặc Kubernetes Secret; lưu ý K8s Secret mặc định **chỉ base64**, cần bật encryption at rest và RBAC.
- Mỗi môi trường, mỗi service một secret; xoay vòng định kỳ và khi nghi lộ.
- Ứng dụng đọc secret lúc khởi động, fail-fast khi thiếu hoặc yếu.

**Trong dự án**:

- Secret đọc từ biến môi trường (`JWT_SECRET`, `JWT_REFRESH_SECRET`, `SHADOW_MIRROR_SECRET`, `MINIO_*`...). `config.Load` fail-fast khi thiếu; `SHADOW_MIRROR_SECRET` phải ≥ 32 byte; production bắt secret JWT ≥ 32 byte ([config.go](../../internal/platform/config/config.go)).
- Secret dev của JWT chép từ Nest vì hai backend phải verify token của nhau; comment trong config ghi phải xoay trước khi deploy thật.
- CI dùng giá trị test **không bí mật** ghi rõ "không dùng ở môi trường thật"; credential thật duy nhất là deploy key chỉ đọc trong GitHub Secrets ([ci.yml](../../.github/workflows/ci.yml)).
- Log che các khoá `password`, `token`, `secret`, `apiKey`, `refreshToken`... qua `MaskDeep`; handler auth ghi rõ không log token, cookie hay thân.

### Câu hỏi nhanh tự kiểm (mục 6)

1. Vì sao cần gọi `Decode` lần hai sau khi decode body JSON?
2. Presigned URL giúp gì cho bảo mật và hiệu năng?
3. Dự án kiểm content-type file upload thế nào, thiếu gì?
4. Kubernetes Secret có mã hoá dữ liệu không?

<details>
<summary>Đáp án</summary>

1. Để bảo đảm body chỉ chứa đúng một giá trị JSON; nếu không, `{"a":1}{"b":2}` hay rác phía sau vẫn được chấp nhận.
2. Byte file đi thẳng client tới storage, server không tốn băng thông và bộ nhớ; URL ký chỉ dùng cho một object, một method, trong thời hạn ngắn; secret của storage không rời server; policy POST giới hạn được kích thước.
3. Allowlist MIME khai báo, trần size theo loại, `Stat` so size và content-type thực tế với khai báo. Thiếu kiểm magic bytes vì content-type của object do client đặt.
4. Mặc định chỉ base64 trong etcd; phải bật encryption at rest và giới hạn RBAC.

</details>

Nguồn:
- OWASP Input Validation Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Input_Validation_Cheat_Sheet.html †
- net/http MaxBytesReader: https://pkg.go.dev/net/http#MaxBytesReader †
- encoding/json Decoder.DisallowUnknownFields: https://pkg.go.dev/encoding/json#Decoder.DisallowUnknownFields †
- OWASP File Upload Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html †
- net/http DetectContentType: https://pkg.go.dev/net/http#DetectContentType †
- OWASP Secrets Management Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html †
- Kubernetes Secrets: https://kubernetes.io/docs/concepts/configuration/secret/ †

---

## 7. Trong dự án: bảng đối chiếu và khoảng trống

### 7.1 Bảng khái niệm → file

| Khái niệm | File | Ghi chú ngắn |
|---|---|---|
| Envelope response | [httpx/envelope.go](../../internal/platform/httpx/envelope.go) | `{success,data,msg}` vì tương thích frontend |
| Cursor pagination | [pagination/cursor.go](../../internal/platform/pagination/cursor.go) | base64url JSON; NB-002, NB-003 |
| Sort allowlist, quote định danh, luật SQL hằng | [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go), [pg/ident.go](../../internal/platform/pg/ident.go), [test/arch/rules_test.go](../../test/arch/rules_test.go) | A05 |
| FTS fallback có tham số | [search/store_dynamic.go](../../internal/search/store_dynamic.go) | squirrel `$n`, LIMIT bind |
| Query ES dựng bằng struct | [search/es_search.go](../../internal/search/es_search.go) | Không ghép chuỗi JSON |
| Idempotency-Key | [idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go) | 422/409/replay, TTL 24h |
| Rate limit | [ratelimit/ratelimit.go](../../internal/platform/ratelimit/ratelimit.go), [tokenbucket.go](../../internal/platform/ratelimit/tokenbucket.go), [token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua) | Sliding window ZSET, token bucket Lua, fail-open |
| JWT | [authn/jwt.go](../../internal/platform/authn/jwt.go) | Pin HMAC, tokenType, sub/sid, exp số JSON |
| Session allowlist/blocklist | [authn/session.go](../../internal/platform/authn/session.go), [authn/middleware.go](../../internal/platform/authn/middleware.go) | Hai thông điệp 401 khác nhau |
| Phát phiên, rotation, GETDEL | [authn/phien.go](../../internal/platform/authn/phien.go), [iam/auth/service.go](../../internal/iam/auth/service.go) | Hash SHA-256, tối đa 5 phiên |
| CSRF | [authn/csrf.go](../../internal/platform/authn/csrf.go) | Double-submit, constant-time |
| Cookie refresh | [iam/auth/handler.go](../../internal/iam/auth/handler.go) | HttpOnly, Lax, path hẹp |
| Mật khẩu | [iam/auth/matkhau.go](../../internal/iam/auth/matkhau.go) | bcrypt, cắt 72 byte, dummy cost 12 |
| Brute force | [iam/auth/dem.go](../../internal/iam/auth/dem.go) | Email 5 lần/15 phút, IP 20 lần/1 giờ, NB-042 |
| RBAC | [authz/authz.go](../../internal/platform/authz/authz.go), [guard/perm.go](../../internal/platform/guard/perm.go), [iam/rbac/rbac.go](../../internal/iam/rbac/rbac.go) | 62 quyền, `perms:<role>`, fail closed |
| Ownership (BOLA) | [guard/chusohuu.go](../../internal/platform/guard/chusohuu.go) | ADMIN qua, không phải chủ 403 |
| Step-up | [guard/ganday.go](../../internal/platform/guard/ganday.go), [authn/ganday.go](../../internal/platform/authn/ganday.go) | 15 phút |
| Thứ tự middleware | [ADR-001](../adr/001-thu-tu-middleware-chain.md) | Đo bằng probe trên Nest |
| Security headers | [middleware/security.go](../../internal/platform/middleware/security.go) | Chép golden của helmet |
| CORS | [middleware/cors.go](../../internal/platform/middleware/cors.go) | Origin tĩnh, không phản chiếu |
| Recover panic | [middleware/recover.go](../../internal/platform/middleware/recover.go) | 500 chung, log stack |
| Correlation id | [middleware/correlation.go](../../internal/platform/middleware/correlation.go) | `X-Correlation-ID` |
| Che PII trong log | [log/pii.go](../../internal/platform/log/pii.go) | `MaskDeep`, P6 đã sửa |
| Audit | [audit/audit.go](../../internal/platform/audit/audit.go) | Fire-and-forget, mask, correlation id |
| Body JSON | [jsbody/jsbody.go](../../internal/platform/jsbody/jsbody.go) | 100 kB, không đệ quy, fuzz |
| DTO validation | [jsquery/than.go](../../internal/platform/jsquery/than.go), [jsquery/schema.go](../../internal/platform/jsquery/schema.go) | whitelist, forbidNonWhitelisted, độ sâu 1272 |
| Upload | [storage/storage.go](../../internal/platform/storage/storage.go), [storage/s3.go](../../internal/platform/storage/s3.go) | Presigned, SigV4 stdlib |
| Config/secret | [config/config.go](../../internal/platform/config/config.go) | Fail-fast, secret ≥ 32 byte ở production |
| Slowloris | [cmd/api/main.go](../../cmd/api/main.go), [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) | `ReadHeaderTimeout` 10s |
| Lỗ đã biết | [nest-bugs.md](../nest-bugs.md) | NB-047 (A01), NB-012 (A05), NB-010 (A06/API4), NB-042 (A07/A10) |

### 7.2 Khoảng trống so với JD và cách nói

| Khoảng trống | Cách nói thật | Cách lấp nhanh |
|---|---|---|
| Không có gRPC/protobuf | "Dự án em là REST vì thay thế 1:1 NestJS. Em nắm protobuf evolution, deadline, interceptor, LB L7; nếu làm kênh agent em thiết kế bidi stream trên mTLS như sau..." | Viết service nhỏ theo mục 2.15, 2.16; thử grpcurl, health probe |
| Không có TLS/mTLS server | "Code Go của em chưa terminate TLS; ở dev TLS do hạ tầng lo. Em hiểu luồng enrollment CSR, cert ngắn hạn, revoke trong interceptor..." | Dựng CA nội bộ, server `RequireAndVerifyClientCert`, debug bằng `openssl s_client` |
| JWT không kiểm `aud`/`iss`, HS256 secret chung | "Ràng buộc migrate: hai backend verify token của nhau. Sau cutover em sẽ chuyển EdDSA + JWKS, thêm iss/aud/jti." | Option `WithIssuer`, `WithAudience`, `WithValidMethods` |
| Không có `govulncheck` trong CI, Actions pin theo tag | "Đây là bước em sẽ thêm đầu tiên vì rẻ và giá trị cao." | Job `vuln` ở mục 5.4; pin SHA |
| CSRF double-submit không ký | "Bù bằng SameSite Strict/Lax, path hẹp, CORS origin tĩnh; sửa thì ký HMAC gắn sid." | HMAC token gắn `sid` |
| Upload không kiểm magic bytes | "Content-type do client đặt; em sẽ sniff 512 byte đầu hoặc re-encode ảnh." | `http.DetectContentType` |
| Audit không chống sửa, lỗi ghi bị nuốt | "Đủ cho audit đăng nhập; audit remote command của EDR phải ghi trong cùng tx và đẩy ra SIEM, có hash chain." | Bảng append-only, hash chain |
| `/api/v1/metrics` public | "Giống Nest; production em chặn ở ingress hoặc tách cổng nội bộ." | Ingress rule |
| Không có OAuth/OIDC, MFA, API key, multi-tenant/RLS | "Hệ thống tự quản lý tài khoản; em nắm PKCE, client credentials, RLS với `set_config(..., true)`." | Mục 3.8, 4.8 |

### 7.3 Câu chuyện nên kể (STAR ngắn)

- **Bảo mật trong migrate có hợp đồng đóng băng**: "Hợp đồng HTTP với frontend đóng băng, nên Go cố ý giống Nest kể cả lỗi. Mỗi lỗi bảo mật phát hiện được (NB-047 phân quyền, NB-012 XSS, NB-010 DoS breaker, NB-042 khoá vĩnh viễn) đều ghi vào sổ có test khoá, xếp ưu tiên sửa sau cutover. Lý do: không đổi hai thứ một lúc; nếu vừa đổi ngôn ngữ vừa đổi hành vi thì shadow diff không còn phân biệt được hồi quy với sửa lỗi."
- **Biến quy tắc bảo mật thành test**: "Thay vì dặn nhau đừng ghép SQL, em có luật arch `L6-sql` kiểm bằng `go/types` rằng chữ SQL phải là hằng biên dịch; thêm `fmt.Sprintf` vào `Query` là CI đỏ."
- **Chi tiết JWT**: "Keyfunc là nơi duy nhất chặn alg confusion vì golang-jwt gọi nó trước khi tin chữ ký; em còn bắt `tokenType` để refresh token 7 ngày không dùng làm access token được."

Bộ câu hỏi luyện theo cấp: [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md), câu hỏi dự án và hành vi [13](13-cau-hoi-du-an-va-hanh-vi.md), bảng đối chiếu JD [01](01-doi-chieu-jd.md). Tình huống dạng scenario: [50 câu cũ](../50-cau-phong-van-backend-vsec.md).

### Câu hỏi nhanh tự kiểm (mục 7)

1. Kể ba lỗ bảo mật đã biết của dự án và hạng mục OWASP tương ứng.
2. Khoảng trống nào nên lấp đầu tiên trước buổi phỏng vấn, và vì sao?

<details>
<summary>Đáp án</summary>

1. NB-047 (USER có `payment:read`, A01), NB-012 (`nameHighlight` không escape, A05 XSS), NB-010 (thiếu giới hạn input làm mở breaker cho mọi người, A06 và API4), NB-042 (`INCR`/`EXPIRE` rời, A07 và A10).
2. gRPC + mTLS, vì JD nêu trực tiếp "kết nối và quản lý agent qua TLS/mTLS" và "REST/gRPC API", và dự án chưa có; một service mẫu nhỏ đủ để nói bằng trải nghiệm thật thay vì lý thuyết.

</details>

Nguồn: các nguồn đã liệt kê ở mục 1 tới 6; dữ kiện dự án đọc trực tiếp từ repo (các file link ở bảng 7.1).

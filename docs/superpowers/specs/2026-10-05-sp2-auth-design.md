# SP2: Auth phát hành — thiết kế

- **Ngày:** 2026-10-05. **Nhánh:** `sp2-spec` (master `834382f` + khảo sát KS2).
- **Spec gốc:** [`2026-09-12-flash-sale-go-migration-design.md`](2026-09-12-flash-sale-go-migration-design.md), §9 dòng SP2. **Mẫu:** [spec SP1](2026-09-19-sp1-read-path-design.md).
- **Bố cục:** [ADR-004](../../adr/004-bo-cuc-thu-muc.md) (L2+). **Thứ tự guard:** [ADR-001](../../adr/001-thu-tu-middleware-chain.md).
- **Bằng chứng:** [khảo sát KS2](../research/2026-10-04-sp2-khao-sat.md), gọi tắt "KS2". Trích dẫn dạng `KS2 M<n> §x` (Mảng 1 `dang-nhap`, 2 `phien-token`, 3 `authz`, 4 `csrf-cookie-dto`, 5 `kiem-chung`) và mã phản biện `DN-C*`, `PT-C*`, `AZ-C*`, `CS-C*`, `KC-K*`. Khẳng định bị BÁC thì bản sửa trong KS2 là bản đúng. Bằng chứng thô ở `.superpowers/sdd/ks2/bang-chung/` (git bỏ qua).
- **Quyết định chủ dự án:** `.superpowers/sdd/ks2/quyet-dinh-chu-du-an.md` (QĐ1–QĐ7, 2026-10-04), chép nguyên ý vào §2. Thiết kế tổng thể được chủ dự án duyệt ngày 2026-10-05.
- Đường dẫn Nest tính từ `backend/src/`. Spec này **không chứa giá trị bí mật nào** (secret, mật khẩu, token, cookie, hash mật khẩu).

## 0. Quy trình

SP2 port 5 route `POST` của auth sang Go và **cắt từng route một**. Khác SP1 ở một điểm gốc: proxy **không bao giờ mirror** request khác GET/HEAD (`internal/proxy/proxy.go:334`, chốt cứng có test; KS2 M5 §1). Không có pha shadow. Mỗi route đi thẳng `nest → go` sau khi qua bộ kiểm chứng ở §10.

SP2 chia **3 lát** (QĐ6). Mỗi lát một plan, một PR lát, rồi **một PR cắt cho mỗi route**:

| Lát | Nội dung | Route cắt, theo thứ tự |
|---|---|---|
| **2a.0** | sửa message nhánh blocklist và phiên rỗng của Go (lệch đang sống ở 2 route đã cắt) | — |
| **2a** | phát token, refresh, logout, CSRF issue, `platform/jsbody`, `platform/audit`, `iam/rbac` phần đọc, golden offline, authdiff, test xuyên backend chiều login-ở-Nest | `POST /auth/refresh` → `POST /auth/logout` |
| **2b** | login, register (bcrypt, `login_attempts`, TokenBucket `login`, validator thân request), test xuyên backend chiều ngược | `POST /auth/login` → `POST /auth/register` |
| **2c** | RBAC/policies (`platform/authz`, `iam/rbac` phần kiểm quyền), anonymize | `POST /auth/:userId/anonymize` |

Spec này thiết kế **chi tiết lát 2a.0 và 2a** (§11), **lát 2b** (§12, addendum 2026-10-06) và **lát 2c** (§13, addendum 2026-10-12).

**Trình tự mỗi lát** (theo memory "Tự chạy tới PR", "Plan xong thì chạy SDD luôn"):
1. **Addendum spec.** Lát 2b, 2c: bổ sung chi tiết ngay trong file này (§12, §13), dựa trên bài học của lát trước và khảo sát bổ sung nếu cần. Addendum chỉ được **chi tiết hoá**, không đổi QĐ1–QĐ7 hay dòng A nào. Lát 2a.0 và 2a không cần addendum.
2. **Plan** bằng workflow (`writing-plans`), lưu ở `docs/superpowers/plans/`.
3. **SDD** (`subagent-driven-development`) chạy ngay sau plan, không hỏi lại cách thực thi.
4. **Cổng của PR lát:** CI xanh 3 job, cộng DoD riêng của lát. Push và mở PR lát.
5. **PR cắt từng route** sau khi PR lát merge: đổi **một dòng** `routes.yaml` sang `go`, kèm một dòng `docs/cutover-log.md`, bảng authdiff và output ma trận xuyên backend chạy trên đầu master (cổng QĐ7, §10.6). Không gộp hai route trong một PR cắt.

Lát sau bắt đầu khi PR lát trước đã merge; không phải chờ mọi route của lát trước cắt xong (state tương thích byte nên route của hai lát sống chung được, §4).

**Luật dừng hỏi chủ dự án.** Controller (và mọi tác tử SDD) dừng lại hỏi khi:
1. Cần khởi động, dừng, rebuild hay sửa NestJS, container, hay hạ tầng dùng chung.
2. Cần ghi DB dev, hay ghi Redis dev ngoài các đường đã liệt kê ở §10.7 (gọi API thật của Nest/Go, `DEL perms:USER` của X7, Redis DB 15).
3. Bằng chứng mới mâu thuẫn một dòng QĐ hoặc A ở §2, hay cần một mã ID/NB **không có** trong §9. Lệch nhỏ ở mô tả (dòng, tên hàm, chi tiết đã có trong KS2) thì controller sửa spec theo bằng chứng và ghi "Ghi chú sau plan" như SP1 §13.B, không dừng.
4. Cổng QĐ7 của một route không đạt sau hai vòng sửa Go.
5. Cần thêm dependency mới vào `go.mod` (thiết kế này không cần).
6. Phát hiện secret hay mật khẩu bị lộ thêm, hoặc một lỗi bảo mật mới mức cao của Nest.

## 1. Phạm vi, mục tiêu, DoD

### 1.1 Trong SP2

Mọi route có prefix `/api/v1`. Thứ tự guard theo ADR-001 cộng guard cục bộ (KS2 M3 §2, AZ-C1).

| # | Route | Guard (Nest) | Lát |
|---|---|---|---|
| 1 | `POST /auth/refresh` | `@Public` `@CsrfExempt` `@RateLimit(20/60 s)` | 2a |
| 2 | `POST /auth/logout` | JwtAuth (toàn cục) → RateLimit mặc định → CSRF → JwtAuth (`@UseGuards`) | 2a |
| 3 | `POST /auth/login` | `@Public` `@CsrfExempt` `@RateLimit(5/60 s)` `@TokenBucket('login')` + `LoginDto` | 2b |
| 4 | `POST /auth/register` | `@Public` `@CsrfExempt` `@RateLimit(10/60 s)` + `RegisterDto` | 2b |
| 5 | `POST /auth/:userId/anonymize` | JwtAuth → RateLimit → CSRF → JwtAuth → Policies(`user:anonymize`) | 2c |

Cơ chế đi kèm: phát và xoay JWT (trùng byte Nest), ghi allowlist `session:<sid>`, rotation `GETDEL refresh_token:<sid>` và phát hiện dùng lại, blocklist, trần 5 phiên, phát và xoá CSRF, body-parser của Express, `ValidationPipe` cho thân request, audit, đọc quyền RBAC và PoliciesGuard.

### 1.2 Ngoài SP2

| Hạng mục | Đi đâu | Lý do |
|---|---|---|
| `RequireRecentAuthGuard`, `OwnershipGuard` + strategy | SP3, cùng lát với route đầu tiên dùng (product write) | QĐ6; không route SP2 nào dùng (KS2 M3 §3–§4, K13) |
| Đồng bộ RBAC lúc boot (`AuthzService.onModuleInit`) | Nest giữ tới khi tắt Nest; sau đó seed/migration hoặc lệnh chạy một lần (SP6) | A28 |
| Sửa lỗi Nest ghi ở §9.1 | sau cutover, PR đổi hợp đồng | QĐ3, spec gốc §7.8 Rổ 2 |
| Route GET cần PoliciesGuard (`/shops/me`…) | SP3 | spec SP1 §1.2 |
| Xoay secret, gỡ secret khỏi lịch sử tài liệu | trước deploy thật (§15) | QĐ1 |

### 1.3 Mục tiêu và DoD của SP2

**Mục tiêu:** 5 route ở mode `go`, hai backend dùng chung state phiên trong suốt cửa sổ strangler mà không lệch hợp đồng.

**DoD SP2** (spec gốc §9 cộng QĐ7):
1. **Test xuyên backend** X1–X8 (§10.5) xanh 3 lần liên tiếp trên dev: login ở Nest → dùng token ở Go → refresh ở Go → dùng token mới ở Nest (X1), và chiều ngược lại (X2). Đóng ở lát 2b.
2. Mỗi route qua cổng QĐ7 (§10.6) trước PR cắt của nó.
3. Golden CI (sống và offline) xanh cho cả 5 route.
4. Mọi sai khác ở `docs/intentional-diffs.md`, mọi lỗi Nest port nguyên ở `docs/nest-bugs.md`, theo §9.
5. ADR-004 và `test/arch` cập nhật theo §3.4; spec gốc sửa theo §16.

### 1.4 Nguyên tắc

- **Hợp đồng đóng băng.** Mọi hành vi quan sát được phải khớp Nest, kể cả lỗi (spec gốc §7.8).
- **State dùng chung là hợp đồng.** JWT, key Redis, kiểu giá trị, TTL và **thứ tự lệnh Redis** phải trùng Nest, vì hai backend cùng ghi một Redis bằng chuỗi lệnh không nguyên tử (§4; KS2 R6, R9).
- **Port nguyên lỗi và ghi sổ** (QĐ3). Ngoại lệ đã duyệt có mã ID (§9.2).
- **Mọi chuỗi `msg` và status đến từ bản chụp** (golden sống hay offline), không từ suy đoán (spec gốc §5.1).

## 2. Sổ quyết định

"Chủ dự án (QĐn)" = quyết định ngày 2026-10-04. "Thiết kế duyệt" = thiết kế tổng thể chủ dự án "ok" ngày 2026-10-05. "Controller (KS2 Qn)" = controller chốt **theo khuyến nghị** của câu Qn trong KS2, được uỷ quyền trong thiết kế duyệt. "Controller" không kèm Qn = quyết định kỹ thuật mới của spec này, có lý do.

| Mã | Quyết định | Nguồn | § |
|---|---|---|---|
| A1 | **Secret JWT:** `JWT_REFRESH_SECRET` của Nest đã chép sang `.env` Go (2026-10-04; hai secret giờ khớp Nest, `.env` gitignore). `.env.example` ghi chú "phải khớp từng byte" cho cả hai (làm cùng commit spec này). Trước lần deploy thật đầu tiên: xoay cả hai secret; Go từ chối secret < 32 byte khi `NODE_ENV=production`; gỡ secret khỏi tài liệu ở lần sửa kế tiếp của từng file, không viết lại lịch sử git | Chủ dự án (QĐ1) | §4.1, §15 |
| A2 | **Dữ liệu thử cho đường thành công:** app Nest **offline** (AuthService, AuthController, guard, anonymize thật của `dist`) trên database test tự tạo (schema thật + seed tối thiểu: admin, user nạn nhân, RBAC) và Redis DB 15, theo mẫu S40. Dùng cho golden và parallel replay (so response + dump DB/Redis). **Không ghi DB dev** | Chủ dự án (QĐ2) | §10.2 |
| A3 | **Lỗi Nest ở auth:** port nguyên và ghi NB mọi lỗi hành vi (race refresh, 500 khi refresh token hỏng, token trùng byte trong cùng giây, refresh không kiểm user xoá/khoá, lỗi phiên phụ…); sửa sau cutover. **Ngoại lệ có ID:** anonymize gói trong transaction (ID-024); token thiếu hay lạ `role` bị từ chối, không được mọi quyền (ID-025) | Chủ dự án (QĐ3) | §9 |
| A4 | **Body urlencoded:** Go chỉ parse JSON. `application/x-www-form-urlencoded` được đối xử như thân không parse (login/register ra 400 của DTO như thân rỗng). Đóng lỗ login CSRF. Đăng ký ID-023 và NB-039 | Chủ dự án (QĐ4) | §5.3 |
| A5 | **JSON hỏng:** port bảng mẫu `SyntaxError.message` của V8, corpus sinh bằng Node 24.15 thật (như S37), golden diff = 0. `platform/jsbody` dùng chung cho mọi route ghi từ SP3 | Chủ dự án (QĐ5) | §5.3 |
| A6 | **Chia lát:** 2a = phát token + refresh + logout + CSRF issue + sửa message nhánh blocklist + golden offline + test xuyên backend chiều login-ở-Nest; 2b = login + register (bcrypt, `login_attempts`, TokenBucket `login`) + test chiều ngược; 2c = RBAC/policies (đọc perms, cache) + anonymize. Ownership và RequireRecentAuth dời sang SP3, cùng lát với route đầu tiên dùng | Chủ dự án (QĐ6) | §0, §11–§13 |
| A7 | **Cổng cắt route POST auth:** mỗi route ≥ 100 cặp đối chứng theo kịch bản (Nest và Go cùng kịch bản, môi trường thử tách biệt, mỗi biến thể ≥ 5) với 0 diff sau chuẩn hoá (response + dump Redis/DB); ma trận X1–X8 xanh 3 lần liên tiếp; golden CI xanh | Chủ dự án (QĐ7) | §10.6 |
| A8 | **Bố cục module:** `iam/auth` (route, chủ `iam.users`), `iam/rbac` (đọc quyền, cache `perms:<role>`; chủ `iam.permissions`, `iam.role_permissions`), `platform/audit` (ghi `platform.audit_logs`), `platform/authz` (PoliciesGuard, 2c), `platform/authn` mở rộng sang **phát hành** (ký JWT, ghi phiên, xoay, thu hồi, trần 5, blocklist, CSRF), package nền mới `platform/jsbody`; validate thân DTO bằng mở rộng `platform/jsquery` | Thiết kế duyệt | §3 |
| A9 | **Hợp đồng chung:** 4 route thành công trả **201**; logout trả `{success,msg}` **không có `data`**; `Set-Cookie` `refreshToken` rồi `XSRF-TOKEN` đúng thứ tự thuộc tính của cookie@0.7.2; logout xoá cookie như `res.clearCookie` của Express 5; lỗi body-parser không có `X-Correlation-ID`, không tiêu RateLimit/TokenBucket; RateLimit + TokenBucket `login` đúng thứ tự ADR-001 | Thiết kế duyệt | §5 |
| A10 | **ETag trên POST:** Go không phát; mở rộng ID-001 sang mọi response của route POST đã cắt, kể cả lỗi | Thiết kế duyệt (KS2 Q16) | §9.2 |
| A11 | **Mật khẩu:** bcrypt `golang.org/x/crypto` đọc `$2b$` của Node; register cắt mật khẩu về 72 byte rồi hash, ghi tiền tố `$2b$`; user không tồn tại so với **dummy hash hợp lệ cost 12** (khoảng 180 ms, giữ hồ sơ thời gian Nest), sinh lúc boot; ghi NB-040 cho kênh dò user | Thiết kế duyệt (KS2 Q14, Q15) | §6 |
| A12 | **`login_attempts`** cùng key (email nguyên văn, IP), ngưỡng (5, 20), TTL (900, 3600), luật `EXPIRE` chỉ khi `INCR` = 1; RateLimit override theo route; TokenBucket `login` | Thiết kế duyệt | §6 |
| A13 | **Kiểm chứng 4 tầng:** golden Nest sống cho ca lỗi/không đổi trạng thái; golden app Nest offline cho ca thành công và ca có tác dụng phụ (đồng hồ + uuid + ngẫu nhiên cố định, Go ra token trùng byte, vết lệnh Redis trùng thứ tự), CI chạy cả hai; đối chứng `authdiff`; ma trận xuyên backend chạy local `RUN_CROSS_BACKEND`, dán vào PR | Thiết kế duyệt (KS2 Q20, Q21) | §10 |
| A14 | **Tài khoản thử:** `user_049941…049970` authdiff; `049971…049980` ca khoá email; `049981…049990` xuyên backend; giữ `049900` golden (S18), `049901…049920` trafficgen. Không bao giờ dùng SMOKE `user_000006` | Thiết kế duyệt (KS2 Q22) | §10.7 |
| A15 | **Thứ tự cắt:** `refresh` → `logout` (2a); `login` → `register` (2b); `anonymize` (2c). KS2 M5 §4.2 đề xuất logout trước; thiết kế duyệt chọn refresh trước vì refresh là lõi phát hành và có lưu lượng lớn nhất (tín hiệu sau cắt mạnh), còn logout cần CSRF và Verifier hai lượt nên cắt sau khi lõi đã chạy thật | Thiết kế duyệt | §11.6 |
| A16 | **Vị trí body-parser:** middleware cấp mux, đứng **sau** `middleware.Base` (CORS, SecurityHeaders, CorrelationID) và **trước** `DecodeSegments`, cho mọi method khác GET/HEAD; GET vẫn theo ID-020. Lỗi gỡ `X-Correlation-ID` như `DecodeSegments` | Controller (KS2 Q6) | §5.3 |
| A17 | **Charset và encoding của thân JSON:** port `utf-8` (mặc định), BOM, `gzip`, `deflate` (zlib), trần 102400 byte sau giải nén, luật "charset không bắt đầu bằng `utf-`" ⇒ 500 và `utf-*` mà iconv-lite không biết ⇒ 500. Không port giải mã `utf-16*`, `utf-32*`, `utf-7*` và `br`: Go trả 500, đăng ký ID-026 | Controller (KS2 Q5) | §5.3 |
| A18 | **Port nguyên** trình tự lệnh Redis không nguyên tử của Nest (không MULTI, không Lua, không pipeline trừ pipeline của RateLimit đã có), refresh token hỏng ⇒ 500, và cả gói lỗi phiên phụ (§9.1); sửa sau cutover bằng một Lua dùng chung | Controller (KS2 Q7, Q8, Q10) | §4.3, §9.1 |
| A19 | **Lát 2a.0:** sửa ngay nhánh blocklist của Go (`internal/platform/authn/middleware.go:96` trả `"Unauthorized"`, Nest `Token / Phiên đăng nhập đã bị thu hồi`, `jwt-auth.guard.ts:64`) và coi `session:<sid>` = `""` là thiếu phiên như `if (!session)` của Nest (KS2 R20). PR riêng, trước phần còn lại của 2a. Đóng R-34 | Controller (KS2 Q9) | §11.1 |
| A20 | **Token ký đúng secret mà claim thiếu hay sai kiểu** (`sid`, `sub`, `iat`…): không port cách Nest ghép `undefined` vào key Redis; Go trả 401 như §4.2, không chạm Redis. Đăng ký ID-028 | Controller (KS2 Q10, M2 §8) | §4.2 |
| A21 | **`role` khuyết hay lạ** ở bước Policies (2c): Go trả 500 `Internal server error` như nhánh role lạ của Nest, không chạm Redis/DB (ID-025). Bất biến có test từ 2a: mọi access token Go phát có `role` ∈ {ADMIN, SELLER, USER} lấy từ DB | Controller (KS2 Q11) theo QĐ3 | §8.3 |
| A22 | **Anonymize:** `SELECT`, `UPDATE`, `INSERT audit` trong một transaction; huỷ phiên Redis sau `COMMIT` (ID-024) | Controller (KS2 Q12) theo QĐ3 | §8.4 |
| A23 | **Lỗi phân quyền của Nest** (`payment:read` của USER, thiếu `order:update`…): port nguyên, ghi NB; NB-047 (`payment:read`) đứng đầu danh sách sửa sau cutover | Controller (KS2 Q13) | §9.1 |
| A24 | **CSRF:** bộ đọc cookie riêng theo cookie@0.7.2 + cookie-parser (cookie đầu thắng, trim, bỏ nháy kép, `decodeURIComponent` khi có `%`, lỗi thì giữ thô, **không** bỏ cookie có byte lạ như `net/http`); header `X-XSRF-TOKEN` nối mọi dòng bằng `", "`; so trên chuỗi đọc theo latin1 như Node. Không port `j:<JSON>` của cookie-parser (ID-027) | Controller (KS2 Q17) | §7 |
| A25 | **`iam/rbac.QuyenCuaRole`** (= `getPermissionsForRole`: `SMEMBERS`, rỗng thì dựng lại rồi `SMEMBERS` lại) vào **2a**, vì refresh trả `permissions`. Phần kiểm quyền (`enforcePermission`, PoliciesGuard) ở 2c như QĐ6 | Controller (KS2 Q18) | §8.1, §11 |
| A26 | RequireRecentAuth, Ownership và test hợp đồng route↔guard cho chúng sang SP3. Test hợp đồng route↔guard (metadata Nest) bắt đầu ở 2c với PoliciesGuard | Controller (KS2 Q19) theo QĐ6 | §13 |
| A27 | **Redis DB 15** (logical DB trên Redis dev) cho app Nest offline, golden offline, authdiff và test cần FLUSH. `FLUSHDB` chỉ chạy sau khi kiểm client đang ở DB 15. CI dùng service `redis:7` riêng (cùng DB 15 cho đồng nhất) | Controller (KS2 Q23) | §10.2 |
| A28 | **Go không đồng bộ RBAC**, chỉ đọc. Nest vẫn là bên ghi `iam.permissions`/`iam.role_permissions` và warm cache lúc boot tới khi tắt Nest | Controller (KS2 Q24) | §8.1 |
| A29 | **Cache `perms:<role>`:** dựng lại bằng `MULTI` (`DEL` + một `SADD` + `EXPIRE 3600`) nguyên tử (ID-029); thứ tự từ `ORDER BY rp.id` theo **từng role**, rồi nối role con theo BFS, trùng thì giữ lần gặp đầu (ID-030); không tắt khi request là mirror (nội dung giống, idempotent), nên không mở rộng allowlist `platform/mirror` | Controller (KS2 Q25) | §8.1 |
| A30 | **ADR-004:** thêm `platform/jsbody` vào danh sách module đóng; validator thân request nằm trong `platform/jsquery` (không tạo `platform/jsval`); cạnh allowlist `iam/auth → iam/rbac`; router test ép CSRF trên mọi route Go method khác GET/HEAD | Controller (KS2 Q26) | §3.4 |
| A31 | `config` từ chối `JWT_SECRET`/`JWT_REFRESH_SECRET` < 32 byte khi `NODE_ENV=production` (làm ở 2a, vô hại ở dev). Lát nào sửa một file đang chứa secret hay mật khẩu dev (§15) thì gỡ giá trị khỏi file đó trong cùng PR | Controller (KS2 Q1, Q2) theo QĐ1 | §11.2, §15 |
| A32 | **Không có X9** (register xuyên backend): cần ghi DB dev, trái QĐ2. Register và anonymize thành công chỉ kiểm trên app offline (golden, authdiff) và bằng test bcrypt chéo Node↔Go | Controller (KS2 Q3) theo QĐ2 | §10 |
| A33 | `test/testauth` giữ là **oracle độc lập**: không gọi bộ ký production, để một lỗi ở bộ ký không tự xác nhận chính nó | Controller (KS2 M2 §10) | §4.1 |
| A34 | **Đồng hồ và bộ sinh tiêm được:** `routerDeps` có `Now`, `SinhSID`, `SinhHex32` (nil ⇒ `clock.NowUTC`, uuid v4 và 32 byte từ `crypto/rand`). Verifier dùng `jwt.WithTimeFunc`. Mỗi mốc đọc đồng hồ đúng chỗ Nest đọc (ký access, ký refresh, mốc phiên, `Expires` của cookie). Không có biến env nào bật đồng hồ giả trong binary | Controller | §4.1, §10 |
| A35 | **Logout chạy Verifier hai lượt** như Nest (`@UseGuards(JwtAuthGuard)` sau 5 guard toàn cục): vết lệnh có 2× `GET session` và 2× `GET blocklist`, và lượt hai có thể từ chối | Controller (KS2 M1 §1, AZ-C1) | §5.5 |
| A36 | **Audit:** `platform/audit` ghi fire-and-forget (goroutine, `context.WithoutCancel`, hạn 5 s, lỗi nuốt và log warn), chờ ở pha 2 shutdown như bộ ghi `search_log`; `created_at` = đồng hồ cắt ms; `ip_address` = `httpx.ClientIP`; `user_agent` = header có mặt (kể cả rỗng) hoặc `'unknown'`; `correlation_id` từ context; mask theo `maskPiiDeep` (UTF-16, `split('@')`), **không** dùng `log.MaskValue` | Controller (KS2 M1 §10, M5 §2.5) | §4.5 |
| A37 | Service của 5 route chạy dưới `context.WithoutCancel(r.Context())`: client ngắt không đổi tác dụng phụ, như Node | Controller (tiền lệ S53) | §11.3 |
| A38 | **Đọc state theo đúng code Nest:** phiên theo `parseSessionMetadata` (rỗng, JSON hỏng hay không phải object ⇒ chưa có; mốc giữ nguyên giá trị JSON khác null); `refresh_token` so theo `Buffer.from(hex)` của Node (giải mã hex tới cặp hỏng đầu, so độ dài rồi so hằng thời gian). Nhờ vậy giá trị rác trong hai key này không cần mã ID | Controller | §4.3 |
| A39 | **JSON phiên và payload JWT** ghi bằng bộ ghi byte theo `JSON.stringify`, không qua `json.Marshal` (ID-009: escape `<>&`, U+2028/2029) | Controller | §4.1, §4.3 |
| A40 | **Verify refresh token** theo `jsonwebtoken` 9.0.3: HS256/384/512, `exp`/`nbf` kiểm khi có và phải là number, `iat` không kiểm, không `RegisteredClaims` của golang-jwt; phân loại kết quả (hợp lệ / lỗi ⇒ 500 / `tokenType` sai ⇒ 401) khoá bằng corpus sinh từ thư viện thật | Controller (KS2 M2 §3.3, PT-C5) | §4.1 |
| A41 | `sid` = UUID **v4** từ `crypto/rand` (không v7); XSRF = 32 byte `crypto/rand`, hex thường | Controller (KS2 M5 §7 S5) | §4.1 |
| A42 | **Token không bao giờ nằm nguyên văn trong golden** hay requests: biểu diễn `{header, payload, sha256}`; golden offline ghi đồng hồ, hàng đợi uuid/ngẫu nhiên, Redis trước/sau, vết lệnh, dòng audit | Controller | §10.2 |
| A43 | App Nest offline dùng **Redis thật DB 15** (giữ ngữ nghĩa GETDEL, TTL, thứ tự listpack), ghi vết bằng cách bọc client ioredis; phía Go ghi vết bằng hook go-redis; vết chuẩn hoá theo §10.3 | Controller | §10.2 |
| A44 | **authdiff:** thư viện `test/shadow/authdiff` + test `cmd/api` bật bằng `RUN_AUTHDIFF`; đồng hồ ảo, uuid và ngẫu nhiên cố định ở cả hai phía; chạy tuần tự Nest offline rồi Go, mỗi bên một database test riêng, Redis DB 15 `FLUSHDB` giữa hai lượt; bước nào route chưa cắt thì phía "Go" gọi Nest offline (phân công sau cắt) | Controller | §10.4 |
| A45 | **Ma trận X** viết lại thành `cmd/api/auth_xuyen_backend_test.go` (Go chạy trong tiến trình, `RUN_CROSS_BACKEND`); xoá `test/integration/authn_cross_backend_test.go`. Tập con theo lát. X7 được `DEL perms:USER` trên Redis dev | Controller (KS2 M2 §9, M5 §3.4) | §10.5 |
| A46 | Proxy: `Reload` từ chối rule `shadow` có method khác GET (POST shadow vô ích và gây hiểu nhầm) | Controller (KS2 M5 §1.1) | §11.4 |
| A47 | **Runbook rollback:** Go log `sid` + `correlationId` của mọi lần phát phiên; script chỉ đọc kiểm định dạng `session:*`, `refresh_token:*`, score `user_sessions:*` sau cắt | Controller (KS2 M5 §4.3) | §11.6 |
| A48 | **Register (2b):** ghi phiên Redis trong transaction trước `COMMIT` như Nest (NB-045); audit `user.registered` **sau** `COMMIT` (spec gốc §7.5 ②, ID-031). Addendum 2b xác nhận | Controller (KS2 Q10) | §12 |
| A49 | **Giá trị thân request:** `jsbody.Value` mô phỏng giá trị JS (undefined, null, bool, number, chuỗi WTF-8, mảng, object theo thứ tự `Object.keys`); `jsquery` thêm schema cho thân request dùng lại thuật toán `Schema.Validate`; `isEmail` của validator 13.15.35 port và khoá bằng corpus Node; regex mật khẩu viết tay (RE2 không có lookahead) | Controller (KS2 M4 §6.1–6.2) | §5.3, §12 |
| A50 | **Fixture RBAC** cho DB test và CI: dump chỉ đọc `iam.permissions`, `iam.role_permissions` từ dev, `ORDER BY id` (giữ thứ tự vật lý = thứ tự id trên bảng mới nạp) | Controller (KS2 R27) | §8.1, §10.7 |
| A51 | **Cookie:** bộ đọc và bộ ghi riêng ở `platform/httpx`, không dùng `http.Cookie`; `Secure` theo `NODE_ENV=production` (`cfg.Env`), không theo `X-Forwarded-Proto` | Controller (KS2 M4 §2, M5 §7 S8) | §5.2 |
| A52 | **Header kiểu Node:** giá trị header dùng cho CSRF đọc theo latin1 (byte ≥ 0x80 thành U+0080–U+00FF) rồi so trên UTF-8; `User-Agent` và `Authorization` lấy dòng đầu (Node bỏ dòng trùng) | Controller | §7, §4.5 |

**Đối chiếu Q1–Q26 của KS2 → dòng A:**

| Q | Nội dung | A |
|---|---|---|
| Q1 | đồng bộ `JWT_REFRESH_SECRET` | A1, A31 |
| Q2 | secret dev và mật khẩu seed trong git | A1, A31 |
| Q3 | kiểm register/anonymize thành công ở đâu | A2, A32 |
| Q4 | urlencoded | A4 |
| Q5 | body-parser tới đâu | A5, A17 |
| Q6 | vị trí body-parser | A16 |
| Q7 | race hai refresh | A3, A18 |
| Q8 | refresh token hỏng ⇒ 500 | A3, A18 |
| Q9 | message nhánh blocklist | A19 |
| Q10 | gói lỗi phiên phụ, `sid` thiếu, thứ tự ghi register | A18, A20, A48 |
| Q11 | `role` khuyết/lạ | A3, A21 |
| Q12 | anonymize trong transaction | A3, A22 |
| Q13 | lỗi phân quyền Nest | A23 |
| Q14 | dummy hash | A11 |
| Q15 | hash do Go sinh | A11 |
| Q16 | ETag trên POST | A10 |
| Q17 | chỗ lệch CSRF | A24 |
| Q18 | chia lát | A6, A15, A25 |
| Q19 | dời RecentAuth/Ownership | A6, A26 |
| Q20 | cổng cắt route POST | A7 |
| Q21 | CI cho DoD, so dump Redis | A13, A43 |
| Q22 | dải tài khoản | A14 |
| Q23 | Redis DB 15 | A27 |
| Q24 | đồng bộ RBAC | A28 |
| Q25 | cache `perms`, thứ tự, mirror | A29 |
| Q26 | module mới theo ADR-004 | A30 |

## 3. Kiến trúc

### 3.1 Module và package

| Package | Lát | Trách nhiệm | Không làm |
|---|---|---|---|
| `internal/platform/jsbody` (mới) | 2a | body-parser của Express 5.2.1 / body-parser 2.2.2 chỉ cho JSON: middleware cấp mux, parser mô phỏng `JSON.parse` của V8, thông điệp `SyntaxError` theo V8, charset, nén, trần 100 kB, `From(ctx) Value` | không validate DTO; không parse urlencoded (A4) |
| `internal/platform/httpx` (mở rộng) | 2a | `cookie.go`: đọc cookie theo cookie@0.7.2 + cookie-parser, ghi `Set-Cookie` theo `res.cookie`/`res.clearCookie` của Express 5; `WriteCreatedKhongData` (logout); `ChuoiHeaderNode` (latin1 → UTF-8) | — |
| `internal/platform/authn` (mở rộng) | 2a.0, 2a | sửa Verifier (A19, A34, `User.Exp`); `token.go`: ký access/refresh trùng byte, verify refresh (A40); `phien.go`: một định nghĩa `SessionMeta`, ghi phiên (`generateTokens` phần Redis), xoay `GETDEL`, thu hồi (`revokeSession`), đăng xuất, đuổi phiên; `csrf.go`: kiểm theo A24, phát và xoá cookie `XSRF-TOKEN` | không gọi DB, không ghi audit, không trả `permissions` |
| `internal/platform/ratelimit` (mở rộng) | 2a, 2b | `Limiter.Voi(max, window)` override theo route; bucket `login` (2b); nhận `now` qua constructor | — |
| `internal/platform/guard` (mở rộng) | 2a, 2b, 2c | `PublicRL(max, window)`, `PublicRLTB(max, window, tên)` (2b), `ProtectedCSRF(bước…)` với bước `JWTLai()` (2a), `Perm(ps…)` (2c, PoliciesGuard cục bộ kiểu `guard.Buoc`) | — |
| `internal/platform/audit` (mới, đã có trong danh sách module đóng) | 2a | `Bo.Ghi(ctx, Muc)` fire-and-forget (A36), mask `maskPiiDeep`, sqlc `db/query/platform/audit.sql` → `platformdb`; `Cho(ctx)` cho pha 2 shutdown | không ghi audit của anonymize (iam/auth ghi thẳng trong tx, A22) |
| `internal/platform/authz` (mới, đã có trong danh sách module đóng) | 2c | phần dữ liệu của PoliciesGuard: `Permission` + 62 hằng (D14), `TatCa`, `RoleHopLe`, `Checker`, thông điệp (§13.1 M1); bước `Perm` nằm ở `platform/guard` | không SQL, không import context |
| `internal/iam/rbac` (mới) | 2a, 2c | `QuyenCuaRole(ctx, role)` (2a, A25); `CoQuyen(ctx, role, perm)` (2c); cache `perms:<role>` (A29); sqlc `db/query/iam/rbac.sql` | không đồng bộ RBAC (A28), không route |
| `internal/iam/auth` (mới) | 2a, 2b, 2c | `module.go` (Mount đường dẫn đầy đủ), `handler.go`, `service.go` (refresh, logout; login, register; anonymize), `store.go` (sqlc `db/query/iam/auth.sql`, `auth_anonymize.sql`) | không ký JWT trực tiếp (gọi `authn`) |
| `internal/iam/internal/iamdb` (sinh) | 2a | sqlc của context `iam` (`sqlc.yaml` thêm mục `iamdb`) | — |
| `cmd/api/wire_iam.go` (mới) | 2a, 2c | `mountIAM(r, d, g)`: dựng `rbac`, `audit`, `auth` (2a). Từ 2c, `rbac.Module` dựng một lần trong `buildMux` và truyền vào `mountIAM(r, d, g, q)`; cùng `q` làm `guard.Set.Quyen` khi `routerDeps.Quyen` nil (§13.1 M4) | — |

Cây thư mục sau 2a (chỉ phần mới):

```
internal/
├── platform/
│   ├── jsbody/{jsbody.go, parse.go, thongdiep_v8.go, giaima.go, testdata/}
│   ├── audit/{audit.go, mask.go}
│   ├── authn/{… token.go, phien.go, csrf.go}
│   └── httpx/{… cookie.go}
└── iam/
    ├── internal/iamdb/          (sqlc sinh)
    ├── auth/{module.go, handler.go, service.go, store.go, dto.go}
    └── rbac/{module.go, rbac.go, store.go}
db/query/iam/{auth.sql, rbac.sql}
db/query/platform/audit.sql
```

### 3.2 DAG import

Cạnh mới (mọi context luôn được import `platform/*`; platform không import context):

| Từ | Tới | Lát | Ghi chú |
|---|---|---|---|
| `iam/auth` | `iam/rbac` | 2a | **cạnh chéo module**, phải khai trong `allowlistADR004` với lý do: refresh/login/register trả `permissions`, như `AuthService` gọi `AuthzService.getPermissionsForRole` (`auth.service.ts:247`) |
| `iam/auth` | `platform/{authn, audit, httpx, jsbody, jsquery, clock, redis}` | 2a–2c | platform, luôn được |
| `iam/auth`, `iam/rbac` | `platform/authz` | 2c | `iam/auth` gắn `guard.Perm(authz.UserAnonymize)` khi `Mount`; `iam/rbac.CoQuyen` nhận `authz.Permission` (§13.1 M1–M3) |
| `platform/jsquery` | `platform/jsbody` | 2b | schema thân request đọc `jsbody.Value`; `jsbody` không import `jsquery` |
| `platform/jsbody` | `platform/httpx`, `platform/jsjson` | 2a | `jsjson.ChiSoMang` cho thứ tự `Object.keys` |
| `platform/authn` | `platform/httpx` | 2a | cookie |
| `platform/audit` | `platform/{platformdb, httpx, middleware, clock}` | 2a | `platformdb` được phép với `platform/**` (ADR-004 luật 8) |
| `platform/guard` | `platform/authz` | 2c | bước `Perm` |

- **`platform/mirror`:** allowlist (ADR-004 luật 11) **không đổi**. Route auth là POST nên không bao giờ là mirror; `iam/rbac` không tắt dựng lại cache khi mirror (A29).
- **`cmd/shadowproxy`:** không import package mới nào (luật 9). Thay đổi proxy ở 2a (A46) chỉ nằm trong `internal/proxy`.
- **Luật handler (L5):** `iam/auth/handler.go` không import pgx, `platform/pg` hay `iamdb`.

### 3.3 Sở hữu bảng

`db/ownership.yaml` **không đổi** (đã đúng từ ADR-004):
- `iam.users` → `iam/auth` (writer phụ: `iam/sellerapp` update role);
- `iam.permissions`, `iam.role_permissions` → `iam/rbac`;
- `platform.audit_logs` → `platform/audit`, writer `iam/auth` (insert) cho anonymize.

File query theo luật (c): `db/query/iam/auth.sql` (`iam/auth`), `db/query/iam/auth_anonymize.sql` (`iam/auth`, 2c: UPDATE `iam.users`, INSERT `platform.audit_logs`), `db/query/iam/rbac.sql` (`iam/rbac`), `db/query/platform/audit.sql` (`platform/audit`).

### 3.4 ADR-004 và `test/arch` cần sửa (lát 2a, cùng PR)

1. `test/arch/policy_test.go`: thêm `"platform/jsbody"` vào `moduleADR004` (comment: "SP2 lát 2a, spec SP2 §5.3: body-parser JSON của Express; không sở hữu bảng, không có file query"); thêm cạnh `{Tu: "iam/auth", Den: "iam/rbac", LyDo: …}` vào `allowlistADR004`.
2. ADR-004 §4: cây thư mục ghi `platform/jsbody`, `audit`, `authz` là đã có; §3.7 ghi cạnh mới. Không thêm ngoại lệ nào.
3. `sqlc.yaml`: mục `iamdb` (`queries: db/query/iam`, `out: internal/iam/internal/iamdb`) theo mẫu `catalogdb`.
4. `cmd/api/router_test.go`: luật mới (c) mọi route Go có method khác GET/HEAD và không thuộc danh sách miễn CSRF của Nest (5 route, KS2 M4 §1.3) trả 403 `CSRF token invalid or missing` khi JWT hợp lệ mà thiếu cặp CSRF; (d) danh sách miễn của Go là tập con của danh sách Nest.

## 4. State dùng chung Nest ↔ Go

Bảng này là **hợp đồng byte**. Người ghi là Nest hoặc Go, người đọc là bất kỳ bên nào (KS2 M5 §4.1).

### 4.1 JWT

| | Access token | Refresh token |
|---|---|---|
| Thư viện Nest | `@nestjs/jwt` 11.0.2 / `jsonwebtoken` 9.0.3, `sign` đồng bộ | như access |
| Secret | `JWT_SECRET` | `JWT_REFRESH_SECRET` (truyền qua `options.secret`, `auth.service.ts:203-208`) |
| Header (byte) | `{"alg":"HS256","typ":"JWT"}` | như access |
| Payload, thứ tự key | `sub, role, sid, tokenType, iat, exp` | `sub, sid, tokenType, iat, exp` (không có `role`) |
| `tokenType` | `"access"` | `"refresh"` |
| `iat` | `floor(Date.now()/1000)` đọc **lúc ký**, từng token một | như access |
| `exp − iat` | 900 (`'15m'` cứng ở `auth.service.ts:204`, đè `JWT_ACCESS_EXP`) | 604800 (`'7d'`) |
| Mã hoá | base64url không đệm | như access |
| Claim khác | không `jti`, `nbf`, `aud`, `iss`, `kid` | như access |
| Độ dài thường gặp | 295 ký tự | 277 ký tự |

- Hai token của một lượt phát có cùng `sid`. `sid` là UUID v4 (`randomUUID`) lúc login/register; refresh **giữ** `sid` (A41).
- Ký trùng byte: struct có đúng thứ tự field, HMAC-SHA256 trên byte UTF-8 của secret. Bẫy đã đo (KS2 KC-K4): nhúng `jwt.RegisteredClaims` đổi thứ tự thành `role, sid, tokenType, sub, exp, iat`; `jwt.MapClaims` sắp a-z. Payload ghi bằng bộ ghi `JSON.stringify` (A39). `sub`, `role`, `sid` đi từ DB và `randomUUID`, nên luôn ASCII.
- **Mốc đồng hồ** (A34): Nest đọc `Date.now()` riêng ở `sign` access, `sign` refresh, mốc phiên (`currentTimestamp`, `auth.service.ts:211`) và `res.cookie` (`Expires`). Go đọc đồng hồ tiêm vào ở đúng bốn chỗ đó, theo đúng thứ tự, để ca vắt qua ranh giới giây cho cùng kết quả.
- **Verify access** (Verifier SP0, giữ): họ HMAC, `exp` không leeway, `tokenType == "access"`, `sid` khác rỗng, rồi `GET session`, rồi `GET blocklist`. Thêm `jwt.WithTimeFunc(now)` (A34) và `User.Exp` (logout cần).
- **Verify refresh** (A40): `DocRefresh(secret, raw, now)` trả claims hoặc một trong hai lỗi: `ErrRefreshHong` (mọi lỗi verify ⇒ **500**) và `ErrRefreshSaiLoai` (`tokenType !== 'refresh'` ⇒ **401** `Refresh token không hợp lệ`). Bảng phân loại phải khớp corpus sinh từ `jsonwebtoken` 9.0.3 thật (`scripts/probe/p-jwt-verify.mjs`, §10.1), tối thiểu các ca của KS2 M2 §3.3: cookie không phải JWT, `a.b.c`, `alg:none`, alg ngoài HS*, sai chữ ký, access token làm cookie (secret khác), hết hạn (kể cả `tokenType=access`), `nbf` tương lai, `exp`/`nbf` không phải số, payload `null`/mảng/chuỗi, thiếu `exp`, HS384, HS512, `tokenType` thiếu/`"access"`/`"REFRESH"`.
- **Secret phải khớp từng byte** với Nest (A1). Bẫy: `backend/.env` của Nest dùng CRLF; chép theo cách dotenv đọc, không `source` bằng shell (KS2 DN-C2).
- **Oracle:** `test/testauth.MintAccess` giữ cài đặt riêng (A33). Thêm `MintRefresh` cùng kiểu, cũng độc lập.

### 4.2 Claim thiếu hay sai kiểu (ID-028)

Chỉ dựng được khi có secret. Nest ghép thẳng claim vào template literal: `sid` vắng ⇒ key `session:undefined`; số ⇒ `session:5`.

| Token | Nest | Go |
|---|---|---|
| refresh, `sid` hay `sub` không phải chuỗi khác rỗng | chạy tiếp với key ghép từ giá trị đó: `sid` vắng ⇒ `GET session:undefined` rỗng ⇒ thu hồi sid `undefined` (ghi `blocklist:sid:undefined`, audit) ⇒ 401 `Phiên đăng nhập đã bị thu hồi`; `sub` vắng mà `sid` thật ⇒ `GETDEL` tiêu `refresh_token` rồi `findUnique` với `id` undefined (kết quả chưa đo) | 401 `Phiên đăng nhập đã bị thu hồi`, **không** chạm Redis, không audit |
| access, `sub` vắng | cho qua (`req.user.id` undefined, subject rate limit `undefined`) | 401 `Token không hợp lệ` (SP0, giữ) |
| `iat` không phải số (access hay refresh) | không kiểm | access: golang-jwt từ chối ⇒ 401 `Token không hợp lệ`; refresh: theo corpus A40 (không kiểm, như Nest) |

### 4.3 Redis: key, kiểu, TTL

Mọi key dựng ở `platform/redis.Keys` (thêm `Perms(role)`).

| Key | Kiểu | Giá trị | TTL | Ghi / xoá |
|---|---|---|---|---|
| `session:<sid>` | string | JSON đúng thứ tự `{"userId","role","createdAt","lastAuthAt","lastSeenAt"}`, ba mốc là **số nguyên ms** | `EX 604800`, đặt lại mỗi refresh | ghi: login, register, refresh; xoá: logout, thu hồi, đuổi phiên, anonymize |
| `refresh_token:<sid>` | string | sha256 hex **thường** (64) của chuỗi refresh JWT | `EX 604800` | ghi như trên; refresh lấy bằng `GETDEL` |
| `user_sessions:<uid>` | zset | member `sid`, score `Date.now()` ms (bằng `lastSeenAt`) | **không TTL** (NB-037) | `ZADD` ở login/refresh/register; `ZREM` ở logout, thu hồi, đuổi phiên; anonymize `DEL` |
| `blocklist:sid:<sid>` | string | `"1"`; anonymize ghi `"anonymized"` | logout: `exp − floor(now/1000)` (chỉ khi > 0); thu hồi, đuổi phiên, anonymize: 900 | Verifier chỉ xét có hay không |
| `login_attempts:email:<email nguyên văn>` | string số | đếm lần sai | 900, chỉ khi `INCR` = 1 | xoá khi login đúng |
| `login_attempts:ip:<ip>` | string số | đếm lần sai | 3600, chỉ khi `INCR` = 1 | xoá khi login đúng từ IP đó |
| `tb:login:<ip>` | hash | `tokens` (float do Lua ghi), `updated` (ms) | `PEXPIRE` 120482 | Lua TokenBucket (Go đã có bản trùng byte) |
| `rate_limit:<ip>:<path>` / `rate_limit:<uid>:<path>` | zset | `<ms>-<6 ký tự>` | 61 | RateLimit |
| `perms:<role>` | set (listpack) | khoá quyền theo thứ tự `SADD` | 3600 | dựng lại khi `SMEMBERS` rỗng (2a) hay `SISMEMBER` = 0 (2c) |

**Đọc phiên** (A38, `parseSessionMetadata`, `auth.service.ts:262-269`): giá trị rỗng hay vắng ⇒ chưa có; JSON hỏng ⇒ chưa có; JSON không phải object ⇒ mọi field coi như vắng (`existingSession?.createdAt`). Khi refresh:
- `createdAt` = `cũ.createdAt ?? now`;
- `lastAuthAt` = `cũ.lastAuthAt ?? cũ.createdAt ?? now`;
- `lastSeenAt` = now.

`??` chỉ rơi khi giá trị là `null` hay vắng. Giá trị khác (kể cả chuỗi do người khác ghi) được ghi lại nguyên dạng `JSON.stringify` của nó: Go giữ `json.RawMessage` đã chuẩn hoá bằng `jsjson.Normalize`.

**Mốc phải là số ms.** Ghi chuỗi làm `RequireRecentAuthGuard` của Nest tính ra `NaN` và **cho qua**; ghi giây vào score làm phiên Go tạo luôn bị coi là cũ nhất và bị đá trước (KS2 R9). Có test bất biến.

**So `refresh_token`** (A38, `isRefreshTokenMatch`, `auth.service.ts:255-260`): giải hex của giá trị lưu và của `sha256(cookie)` như `Buffer.from(s, 'hex')` (dừng ở cặp hỏng đầu tiên), khác độ dài ⇒ lệch, cùng độ dài ⇒ `subtle.ConstantTimeCompare`.

**Vết lệnh theo thứ tự** (KS2 M2 §2.1, `auth.service.ts:135-283`). Không lượt nào dùng MULTI hay Lua. Mỗi dòng là một lệnh rời, chờ xong mới gửi lệnh sau, **trừ** pipeline của RateLimit (đã có) và hai `GET` song song của login. Thứ tự này là hợp đồng (A18): đổi thứ tự là sinh cách xen kẽ mới mà Nest chưa từng sinh.

```
REFRESH (thành công)
  ZREMRANGEBYSCORE rate_limit:<ip>:/api/v1/auth/refresh 0 <now−60000>   ┐ pipeline RateLimit
  ZCARD …; ZADD … <now> <now>-<6 ký tự>; EXPIRE … 61                    ┘ (20/60 s)
  GET session:<sid>
  GETDEL refresh_token:<sid>
  [SQL: user theo id = sub]
  [audit user.token.refreshed {sid}]          ← PG, fire-and-forget, TRƯỚC generateTokens
  GET session:<sid>                           ← đọc createdAt/lastAuthAt
  SET session:<sid> <json> EX 604800
  ZADD user_sessions:<uid> <nowMs> <sid>
  SET refresh_token:<sid> <sha256hex mới> EX 604800
  ZCARD user_sessions:<uid>
  [ZCARD = n > 5: ZRANGE user_sessions:<uid> 0 <n−6>;
     với từng sid cũ, tuần tự: ZREM user_sessions:<uid> <cũ>; DEL session:<cũ> refresh_token:<cũ>;
                               SET blocklist:sid:<cũ> 1 EX 900]
  SMEMBERS perms:<role từ DB>
  [rỗng: SQL nạp quyền (§8.1); MULTI; DEL perms:<role>; SADD perms:<role> k1 … kn; EXPIRE perms:<role> 3600; EXEC;
         SMEMBERS perms:<role>]                                           ← Nest không có MULTI/EXEC (ID-029)

REFRESH, phiên mất (missing_session)
  [RateLimit]; GET session:<sid> (nil)
  DEL session:<sid> refresh_token:<sid>; ZREM user_sessions:<sub> <sid>; SET blocklist:sid:<sid> 1 EX 900
  [audit user.refresh_token.reuse_detected {sid, reason: "missing_session"}]

REFRESH, dùng lại (GETDEL nil hoặc hash lệch)
  [RateLimit]; GET session:<sid>; GETDEL refresh_token:<sid>
  DEL …; ZREM …; SET blocklist:sid:<sid> 1 EX 900
  [audit … {sid, reason: "refresh_token_reuse_detected"}]

REFRESH, user không còn trong DB
  [RateLimit]; GET session; GETDEL refresh_token; [SQL nil] ⇒ 401, không thu hồi (refresh_token đã mất)

LOGOUT (thành công)
  GET session:<sid>; GET blocklist:sid:<sid>                          ← JwtAuthGuard toàn cục
  ZREMRANGEBYSCORE rate_limit:<uid>:/api/v1/auth/logout …; ZCARD; ZADD; EXPIRE 61   ← RateLimit 100/60 s
  GET session:<sid>; GET blocklist:sid:<sid>                          ← JwtAuthGuard lượt hai (A35)
  DEL session:<sid> refresh_token:<sid>
  ZREM user_sessions:<uid> <sid>
  SET blocklist:sid:<sid> 1 EX <exp − floor(now/1000)>                ← chỉ khi > 0
  [audit user.logout {sid}]

LOGIN (2b, thành công; không đọc session cũ vì không có existingSid; RL = pipeline RateLimit 5/60 s)
  ZREMRANGEBYSCORE rate_limit:<ip>:/api/v1/auth/login 0 <now−60000>; ZCARD; ZADD <now> <now>-<6>; EXPIRE 61
  EVALSHA aaf85aa75566f0f94d53665f884e56bb96504181 1 tb:login:<ip> 5 0.083 1 <nowMs>
  GET login_attempts:email:<email>
  GET login_attempts:ip:<ip>                                          ← Promise.all, gửi liền nhau
  [SQL user theo email] [bcrypt]
  DEL login_attempts:email:<email> login_attempts:ip:<ip>
  [audit user.login.success {ip}]
  SET session:<sid> <json> EX 604800; ZADD user_sessions:<uid> <nowMs> <sid>
  SET refresh_token:<sid> <sha256hex> EX 604800; ZCARD user_sessions:<uid>
  [n > 5: ZRANGE …; với từng sid cũ: ZREM; DEL session refresh_token; SET blocklist:sid 1 EX 900]
  SMEMBERS perms:<role> [rỗng: SQL; MULTI; DEL; SADD; EXPIRE 3600; EXEC; SMEMBERS]   ← ID-029

LOGIN SAI (2b; không có user / sai mật khẩu)
  [RL]; EVALSHA; GET email; GET ip; [SQL] [bcrypt]
  INCR login_attempts:email:<email>; [= 1] EXPIRE … 900
  INCR login_attempts:ip:<ip>;       [= 1] EXPIRE … 3600
  [audit user.login.failed {ip, reason}]

LOGIN BỊ KHOÁ (2b; email ≥ 5 hay ip ≥ 20)
  [RL]; EVALSHA; GET email; GET ip; [SQL] [bcrypt]            ← không lệnh nào nữa, không audit

LOGIN 400 / 500 của DTO (2b):  [RL]; EVALSHA                  ← không GET
LOGIN 429 RateLimit (2b):      [RL] (ZADD vẫn ghi)            ← không EVALSHA
LOGIN 429 TokenBucket (2b):    [RL]; EVALSHA (từ chối)

REGISTER (2b, thành công; RL = pipeline RateLimit 10/60 s; thứ tự A48; thời hạn tx ở §12.3)
  ZREMRANGEBYSCORE rate_limit:<ip>:/api/v1/auth/register 0 <now−60000>; ZCARD; ZADD; EXPIRE 61
  [SQL: BEGIN; user theo email; bcrypt; INSERT … RETURNING id, role]
  SET session:<sid> <json> EX 604800
  ZADD user_sessions:<uid mới> <nowMs> <sid>
  SET refresh_token:<sid> <sha256hex> EX 604800
  ZCARD user_sessions:<uid mới>                 ← = 1, không đuổi phiên
  SMEMBERS perms:USER [rỗng: dựng lại, MULTI (ID-029)]
  [SQL: COMMIT]
  [audit user.registered {email: maskPiiDeep}]    ← Go: sau COMMIT (ID-031); Nest gửi trước generateTokens

REGISTER 409:                   [RL]; [BEGIN; SELECT; ROLLBACK]          ← không lệnh Redis nào nữa
REGISTER INSERT lỗi:            [RL]; [BEGIN; SELECT; bcrypt; INSERT lỗi; ROLLBACK]
REGISTER COMMIT lỗi:            như thành công tới SMEMBERS; [COMMIT lỗi]; 500; Go không audit, Nest có (ID-031)
REGISTER hết hạn tx lúc băm:    [RL]; [BEGIN; SELECT; bcrypt …; ROLLBACK ở hạn]; INSERT không gửi; 500   ← không Redis
REGISTER hết hạn tx sau INSERT: lệnh Redis như thành công (kể cả dựng lại perms); [ROLLBACK ở hạn, xen giữa];
                                COMMIT không gửi; 500; Go không audit, Nest có (ID-031)
REGISTER pool cạn (maxWait):    [RL]                                     ← không SQL, không Redis; 500
REGISTER 400 / 500 DTO:         [RL]

ANONYMIZE (2c, 201; RL = pipeline RateLimit mặc định 100/60 s, subject adminId, path THÔ)
  GET session:<sidA>; GET blocklist:sid:<sidA>                        ← JwtAuthGuard toàn cục
  ZREMRANGEBYSCORE rate_limit:<adminId>:/api/v1/auth/<userId thô>/anonymize 0 <now−60000>
  ZCARD …; ZADD … <now> <now>-<6 ký tự>; EXPIRE … 61
  GET session:<sidA>; GET blocklist:sid:<sidA>                        ← JwtAuthGuard cục bộ (A35)
  SISMEMBER perms:ADMIN user:anonymize                                ← Policies
  [= 0: SQL nạp quyền ADMIN, SELLER, USER; MULTI; DEL perms:ADMIN; SADD perms:ADMIN k1 … k62;
        EXPIRE perms:ADMIN 3600; EXEC; SISMEMBER perms:ADMIN user:anonymize]   ← Nest ba lệnh rời (ID-029)
  [SQL: BEGIN; SELECT email, deleted; UPDATE; INSERT audit; COMMIT]   ← Nest ba câu rời, không BEGIN/COMMIT trong vết pg (ID-024)
  ZRANGE user_sessions:<userId thô> 0 -1
  [với từng sid: DEL session:<sid> refresh_token:<sid>; SETEX blocklist:sid:<sid> 900 anonymized]
  DEL user_sessions:<userId thô>                                      ← cả khi zset vắng
  [lệnh Redis lỗi: dừng khối, warn, vẫn 201]

ANONYMIZE 201 deleted = 1:   [guard]; [BEGIN; SELECT; ROLLBACK]              ← không Redis
ANONYMIZE 404:               [guard]; [BEGIN; SELECT (vắng); ROLLBACK]
ANONYMIZE 500 userId ≠ uuid: [guard]; [BEGIN; SELECT lỗi 22P02; ROLLBACK]
ANONYMIZE 500 thân Undefined:[guard]                                         ← kể cả dựng lại perms; không SQL ghi
ANONYMIZE 500 jsonLyDo lỗi (ném / quá sâu / ID-036): [guard]; [BEGIN; SELECT; ROLLBACK] ← Nest: SELECT; UPDATE; lỗi JS (ID-024),
                             hay 201 có Redis (ID-036), hay treo sau UPDATE (NB-058)
ANONYMIZE 500 UPDATE lỗi:    [guard]; [BEGIN; SELECT; UPDATE lỗi; ROLLBACK]   ← Nest: SELECT; UPDATE lỗi
ANONYMIZE 500 INSERT lỗi:    [guard]; [BEGIN; SELECT; UPDATE; INSERT lỗi; ROLLBACK] ← Nest: đã scrub (ID-024)
ANONYMIZE 500 String(reason) ném: như 201 tới DEL user_sessions, rồi 500
ANONYMIZE 403 Policies (USER, SELLER): GET×2; RL; GET×2; SISMEMBER perms:<role> user:anonymize;
                             [SQL]; MULTI; DEL; SADD (22 / 34); EXPIRE 3600; EXEC; SISMEMBER   ← mỗi 403 (NB-049)
ANONYMIZE 403 CSRF:          GET×2; RL                                       ← không chạm perms
ANONYMIZE 429:               GET×2; RL (ZADD vẫn ghi)
ANONYMIZE 401:               không lệnh (thiếu hay rác Bearer) | GET session (phiên mất) | GET×2 (blocklist)
ANONYMIZE 500 role khuyết / "" / null / ngoài enum (Go, ID-025): GET×2; RL; GET×2
                             ← Nest thêm SISMEMBER perms:<chuỗi>; khuyết ⇒ dựng perms:undefined (62) và chạy tiếp
```

### 4.4 SQL

SQL của Prisma (KS2 M1 §9, M2 §2.2, M3 §1.4, §5.2), dùng làm đối chiếu. Go **không** cần trùng văn bản câu lệnh, chỉ trùng kết quả, trừ chỗ ghi rõ.

```sql
-- refresh: user.findUnique({ where: { id } })
SELECT "iam"."users"."id", "iam"."users"."email", "iam"."users"."password", "iam"."users"."name",
       "iam"."users"."phone", "iam"."users"."avatar", "iam"."users"."role"::text, "iam"."users"."status",
       "iam"."users"."deleted", "iam"."users"."created_at", "iam"."users"."updated_at"
FROM "iam"."users" WHERE ("iam"."users"."id" = $1 AND 1=1) LIMIT $2 OFFSET $3
-- login/register: cùng câu với "email" = $1 (so phân biệt hoa thường)

-- register (trong BEGIN … COMMIT, READ COMMITTED)
INSERT INTO "iam"."users" ("email","password","name","role","status","deleted","created_at","updated_at")
VALUES ($1,$2,$3,CAST($4::text AS "iam"."Role"),$5,$6,$7,$8) RETURNING …
-- params: email, '$2b$<cost>$…', name, 'USER', 1, 0, <ms UTC>, <ms UTC>  (created_at = updated_at, đồng hồ app)

-- AuditService.log; cột user_id vắng khi undefined (login.failed)
INSERT INTO "platform"."audit_logs" ("user_id","action","entity_type","entity_id","new_value",
  "ip_address","user_agent","correlation_id","created_at") VALUES ($1,…,$9) RETURNING …

-- AuthzService.cacheRolePermissions: hai câu mỗi role, KHÔNG ORDER BY
SELECT "iam"."role_permissions"."id", "iam"."role_permissions"."role"::text, "iam"."role_permissions"."permission_id",
       "iam"."role_permissions"."created_at"
FROM "iam"."role_permissions" WHERE "iam"."role_permissions"."role" = CAST($1::text AS "iam"."Role") OFFSET $2
SELECT "iam"."permissions"."id", "iam"."permissions"."key", "iam"."permissions"."description", "iam"."permissions"."created_at"
FROM "iam"."permissions" WHERE "iam"."permissions"."id" IN ($1,…,$n) OFFSET $m

-- anonymize (2c; KS2 M3 §5.2; Node offline với PG thật): ba câu rời, không BEGIN/COMMIT
-- findUnique({ where: { id } }): cùng câu SELECT của refresh, params ["<userId thô>","1","0"]
UPDATE "iam"."users" SET "email" = $1, "name" = $2, "phone" = $3, "avatar" = $4, "password" = $5,
  "deleted" = $6, "status" = $7, "updated_at" = $8 WHERE ("iam"."users"."id" = $9 AND 1=1) RETURNING …
-- params: email ẩn danh, 'Deleted User', null, null, '__anonymized__', 1, 0, <ms UTC>, <userId thô>
INSERT INTO "platform"."audit_logs" ("user_id","action","entity_type","entity_id","new_value","created_at")
VALUES ($1,$2,$3,$4,$5,$6) RETURNING …
-- params: <userId thô>, 'user.anonymized', 'User', <userId thô>, <text của K(Z(Ro(…))), §13.1 M7>, <ms UTC>
```

Câu sqlc của Go (2a):

```sql
-- db/query/iam/auth.sql
-- name: UserTheoID :one
-- id bind dạng text để PG tự parse như Prisma: chuỗi không phải uuid ⇒ 22P02 ⇒ 500 (như Nest).
SELECT id, role::text AS role FROM iam.users WHERE id = sqlc.arg(id)::text::uuid;

-- db/query/iam/rbac.sql
-- name: KhoaQuyenCuaRole :many
-- ORDER BY rp.id thay thứ tự vật lý (ID-030); gọi một lần cho mỗi role trong chuỗi BFS.
SELECT p.key FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = rp.permission_id
WHERE rp.role = sqlc.arg(role)::text::iam."Role" ORDER BY rp.id;

-- db/query/platform/audit.sql
-- name: GhiAudit :exec
INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, new_value,
  ip_address, user_agent, correlation_id, created_at)
VALUES (sqlc.narg(user_id), $2, $3, $4, $5, $6, $7, $8, $9);
```

Câu sqlc của Go (2c) ở `db/query/iam/auth_anonymize.sql`: `UserChoAnDanh :one`, `AnDanhUser :execrows`, `GhiAuditAnDanh :exec`, chạy trong một transaction (ID-024); văn bản và luật bind ở §13.1 M6.

`created_at`, `updated_at` luôn là `clock` của app, cắt về ms, UTC (spec gốc §5.2 ①, S46).

### 4.5 `platform.audit_logs`

Bảng không có FK. `id` do DB sinh (`uuid_generate_v7()`). `old_value` luôn NULL ở auth.

| action | `user_id` | `entity_type` | `entity_id` | `new_value` | Lát |
|---|---|---|---|---|---|
| `user.token.refreshed` | uid (`sub`) | `User` | uid | `{"sid":"<sid>"}` | 2a |
| `user.refresh_token.reuse_detected` | uid (`sub`) | `User` | uid | `{"sid","reason":"missing_session"\|"refresh_token_reuse_detected"}` | 2a |
| `user.logout` | uid | `User` | uid | `{"sid"}` | 2a |
| `user.login.success` | uid | `User` | uid | `{"ip"}` | 2b |
| `user.login.failed` | **NULL** | `User` | **email như gửi** | `{"ip","reason":"wrong_password"\|"user_not_found"}` | 2b |
| `user.registered` | uid | `User` | uid | `{"email":<maskPiiDeep>}` | 2b |
| `user.anonymized` | uid | `User` | `userId` thô | `{"reason"?,"anonymizedAt"}`, `reason` tuần tự theo Prisma (§13.1 M7); `ip_address`, `user_agent`, `correlation_id` **NULL**, nên tìm dòng theo `(action, entity_id)`; không mask | 2c |

Cột chung (`AuditService.log`, `common/middleware/correlation-id.middleware.ts:10-21`):
- `ip_address` = `req.ip` (phần tử phải nhất của XFF; không XFF thì ID-005);
- `user_agent` = `req.headers['user-agent'] ?? 'unknown'`: header có mặt (kể cả rỗng) thì giữ, vắng thì `'unknown'`; Node bỏ dòng trùng nên lấy dòng đầu (A52);
- `correlation_id` = `X-Correlation-ID` của request hoặc `req-<uuid v4>` (middleware SP0 đã cùng luật);
- `created_at` = đồng hồ app, ms, UTC.

Mask `maskPiiDeep` cho `new_value` (`pii.masker.ts:24-27`): `split('@')` chỉ lấy hai phần đầu, giữ 2 **đơn vị UTF-16** đầu của phần trước `@`. `log.MaskValue` của Go lệch (SplitN, cắt byte) nên `platform/audit` có bản port riêng, kiểm bằng corpus Node (2b, vì chỉ `user.registered` có email).

Fire-and-forget (A36): lỗi INSERT bị nuốt ở cả hai bên. Test và authdiff tìm dòng audit theo `correlation_id`, chờ tối đa 2 s. Câu này không áp cho anonymize: `user.anonymized` ghi đồng bộ trong transaction (ID-024, §13.2), không qua `platform/audit`; test và authdiff tìm theo `(action, entity_id)`, không chờ.

## 5. Hợp đồng HTTP

### 5.1 Pipeline chung

| Bước | Nest (`main.ts`, `express-adapter.js`, `app.module.ts`) | Go |
|---|---|---|
| 1 | `cors` (`main.ts:33`): ACAO `http://localhost:3000`, ACAC `true`, `Vary: Origin`; OPTIONS ⇒ 204 ngay | `middleware.CORS` (SP0, đã có). OPTIONS của path auth đi Nest qua proxy (ID-004) |
| 2 | `apiHelmet` (`main.ts:58`) | `middleware.SecurityHeaders` (SP0, đã có) |
| 3 | `cookieParser()` không secret (`main.ts:59`) | không có bước toàn cục; đọc cookie tại chỗ dùng bằng `httpx.DocCookie` (§5.2) |
| 4 | body-parser `json` + `urlencoded` (đăng ký ở `init()`, sau mọi `app.use`) | `jsbody.Middleware` cấp mux (A16). `CorrelationID` của Go đã chạy trong `Base`, nên lỗi ở bước này gỡ `X-Correlation-ID` |
| 5 | middleware `forRoutes('*')`: CorrelationId (echo hoặc `req-<uuid>`), DrainTracker, HttpMetrics; decode segment dưới `/api/v1` | `DecodeSegments`, `RoutePath`, `GetHead` (SP1) |
| 6 | khớp route; không khớp ⇒ 404 `Cannot <M> <url>` | chi + `httpx.WriteRouteNotFound` (SP0) |
| 7 | 5 `APP_GUARD`: JwtAuth → RateLimit → TokenBucket → FeatureFlag → Csrf; rồi guard cấp class, rồi cấp method | `guard.Set` theo route (§5.4–§5.6) |
| 8 | `ValidationPipe` trên `@Body()` (chỉ register, login) | `jsquery` schema thân trong handler (2b) |
| 9 | thành công: `TransformInterceptor` ⇒ `{success:true,data,msg}`; lỗi: `HttpExceptionFilter` `@Catch()` ⇒ `{success:false,data:null,msg}`, lỗi không phải HttpException ⇒ 500 `Internal server error` | `httpx.WriteCreated`, `WriteCreatedKhongData`, `WriteErr`, `Fail` |
| 10 | Express gắn `ETag: W/"…"` cho **mọi** response JSON, kể cả POST và lỗi | không phát (A10, ID-001) |

Header mọi response route auth (golden SP0 đã khoá phần CORS và helmet): CORS, helmet, `Content-Type: application/json; charset=utf-8`, `X-Correlation-ID` (trừ lỗi body-parser). `X-RateLimit-*` chỉ có ở login (TokenBucket, §6.3). Anonymize: 401/403/404/500 có `X-Correlation-ID`, không `X-RateLimit-*`; 403 USER dài 84 byte (Node offline d01, §13.1 M3); Nest gắn `ETag` ở mọi response (ID-001).

### 5.2 Cookie

**Ghi** (`httpx.DatCookie`, `httpx.XoaCookie`; A51). Thứ tự thuộc tính của cookie@0.7.2 (`index.js:212-287`): `Max-Age; Domain; Path; Expires; HttpOnly; Secure; Partitioned; Priority; SameSite`. `http.Cookie.String()` của Go xếp `Path; Domain; Expires; Max-Age; …` và in `Max-Age=0` khi xoá, nên **không dùng**.

```
# refresh, login, register (201) — refreshToken luôn đứng trước XSRF-TOKEN
Set-Cookie: refreshToken=<JWT>; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=<now+7d>; HttpOnly; SameSite=Lax
Set-Cookie: XSRF-TOKEN=<64 hex>; Max-Age=604800; Path=/; Expires=<now+7d>; SameSite=Strict
# logout (201) — res.clearCookie của Express 5: expires=new Date(1), bỏ maxAge
Set-Cookie: refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; SameSite=Lax
Set-Cookie: XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT
```

- `Expires` = `new Date(Date.now() + 604800000).toUTCString()` (bỏ phần dưới giây); định dạng trùng `http.TimeFormat`. `Max-Age` = `floor(604800000/1000)`.
- Giá trị qua `encodeURIComponent` (JWT và hex không đổi).
- **Production** (`cfg.Env == "production"`): `; Secure` sau `HttpOnly`, trước `SameSite`, cho `refreshToken` lúc ghi và lúc xoá, và cho `XSRF-TOKEN` lúc ghi. Cookie `XSRF-TOKEN` lúc **xoá** không bao giờ có `Secure` hay `SameSite` (`csrf.service.ts:24-26`).
- Chỉ response **thành công** mới có `Set-Cookie`. Mọi response lỗi không có (KS2 CS-C1).
- Ghi bằng `w.Header().Add("Set-Cookie", …)` theo đúng thứ tự, trước `WriteHeader`.

**Đọc** (`httpx.DocCookie(r, tên) (string, bool)`; A24, A52). Mô phỏng `cookie@0.7.2 parse` sau `cookie-parser` 1.4.7:
1. Nối mọi dòng header `Cookie` bằng `"; "` như Node.
2. Đọc chuỗi theo latin1 như Node (`ChuoiHeaderNode`: byte ≥ 0x80 thành U+0080–U+00FF).
3. Tách theo `;`. Cặp không có `=` bị bỏ. Tên = trim. **Tên đầu tiên thắng**; cookie trùng tên về sau bị bỏ.
4. Giá trị = trim; bắt đầu **và** kết thúc bằng `"` (nháy kép ở cả hai đầu, cookie@0.7.2 `index.js:138`) thì bỏ ký tự đầu và cuối.
5. Có `%` thì `decodeURIComponent`; lỗi (escape hỏng, UTF-8 hỏng, surrogate) thì giữ thô. Giải mã giống `DecodePathParams` (`url.PathUnescape` + `utf8.ValidString`), không đổi `+` thành dấu cách.
6. **Không** bỏ cookie có byte ngoài `validCookieValueByte` như `net/http` (lớp lệch (e) của CS-C5 biến mất).
7. `j:<JSON>` giữ nguyên chuỗi (ID-027).

Corpus: `scripts/probe/p-cookie.mjs` chạy cookie-parser 1.4.7 thật trên danh sách header thô (các ca của KS2 M4 §1.4, §1.6, CS-C5 cộng biên trim/nháy/`%`/byte lạ/trùng tên/nhiều dòng), ghi `internal/platform/httpx/testdata/cookie-node.jsonl`.

### 5.3 Body-parser (`platform/jsbody`) và DTO

**Phạm vi** (A4, A16, A17). Middleware chạy cho mọi request có method khác GET và HEAD (OPTIONS không tới đây vì CORS trả trước). GET giữ ID-020. Kết quả để vào context: `jsbody.From(ctx)` trả `Value` (`Undefined` khi không parse).

| Trường hợp | Nest | Go |
|---|---|---|
| `Content-Type` là `application/json` (không phân biệt hoa thường, có tham số) | parse | parse |
| `application/x-www-form-urlencoded` | qs extended | **không parse**, `Undefined` (ID-023) |
| loại khác (`text/plain`, `application/vnd.api+json`, multipart), hay không có `Content-Type` | không parse, `req.body` undefined | `Undefined`, không đọc thân |
| JSON, không có thân (không `Content-Length`, không `Transfer-Encoding`) | không parse (`typeis.hasBody` sai) | `Undefined` (xem §14 về `Content-Length: 0`) |
| JSON, thân rỗng (`Content-Length: 0`) | `{}` | `{}` |
| JSON, chỉ khoảng trắng | 400 `Unexpected end of JSON input` | như Nest |
| BOM UTF-8 đầu thân | bỏ một BOM rồi parse | như Nest |
| ký tự đầu (sau `[ \t\n\r]`) khác `{`/`[` (strict) | 400, msg dựng bởi `createStrictSyntaxError` | như Nest |
| JSON hỏng | 400, msg = `SyntaxError.message` của V8 | như Nest (A5) |
| `Content-Length` > 102400, hoặc đọc vượt 102400 byte sau giải nén | 413 ⇒ **500** | như Nest |
| charset vắng hay `utf-8` | parse | parse |
| charset không bắt đầu bằng `utf-`, hoặc `utf-*` mà iconv-lite không biết (`utf-xyz`) | 415 ⇒ **500** | như Nest |
| charset `utf-16*`, `utf-32*`, `utf-7*` | iconv giải mã rồi parse | **500** (ID-026) |
| `Content-Encoding: identity`, `gzip`, `deflate` (zlib) | giải nén | như Nest (gzip: code tự đọc header gzip rồi giải bằng `compress/flate`, không dùng `compress/gzip`; deflate: `compress/zlib`) |
| `Content-Encoding: br` | giải nén | **500** (ID-026) |
| encoding lạ (`compress`) | 415 ⇒ **500** | như Nest |
| dữ liệu nén hỏng | lỗi không phải SyntaxError ⇒ **500** | như Nest |

Lỗi 400 và 500 ở bước này đều **không** có `X-Correlation-ID` (kể cả khi client gửi), không `X-RateLimit-*`, không tạo key `rate_limit`/`tb`, vẫn có CORS và helmet. Chỉ `SyntaxError` (và `URIError`) ra 400 vì `routes-resolver.mapExternalException` chỉ map hai loại này (KS2 CS-C4). Lỗi ⇒ 500 ghi NB-038.

**Giải mã UTF-8.** Byte UTF-8 hỏng được thay bằng U+FFFD theo luật "maximal subpart" của bộ giải mã Node (WHATWG), không theo `strings.ToValidUTF8` hay `utf8.DecodeRune` (hai cách đó đếm khác). Corpus khoá.

**Parser.** Mô phỏng `JSON.parse` của V8, không đệ quy (thân ≤ 100 kB nên độ sâu ≤ 102400):
- chuỗi lưu dạng WTF-8, giữ surrogate lẻ sinh từ escape unicode của JSON; `Value.ChuoiUTF8()` thay surrogate lẻ bằng U+FFFD như `Buffer.from(s, 'utf8')` khi cần ghi DB;
- object giữ thứ tự `Object.keys`: key là chỉ số mảng (`jsjson.ChiSoMang`) tăng dần trước, rồi key khác theo thứ tự chèn; key trùng giữ vị trí lần đầu, giá trị lần cuối; `__proto__` là key thường;
- số theo double của JS (`1e400` ⇒ +Infinity, giữ `-0`);
- vị trí trong thông điệp tính theo **đơn vị UTF-16** của chuỗi đã giải mã.

**Thông điệp V8** (A5). Bảng template `JSON.parse` của V8 13.6, gồm ít nhất các dạng đã chụp ở KS2:
- `Unexpected token '<c>', "<nguồn>" is not valid JSON` (nguồn dài thì cắt quanh vị trí, kèm `...`);
- `Unexpected end of JSON input`;
- `Expected property name or '}' in JSON at position N (line L column C)`;
- `Expected double-quoted property name in JSON at position N (line L column C)`;
- `Unexpected non-whitespace character after JSON at position N (line L column C)`;
- cùng các template `Expected ',' or '}'…`, `Expected ':'…`, `Unterminated string…`, `Bad control character…`, `Bad escaped character…`, `Bad Unicode escape…`, `No number after minus sign…`, `Exponent part is missing a number…`, `Unterminated fractional number…`.

Danh sách đủ, ngưỡng độ dài nguồn để cắt ngữ cảnh, số ký tự ngữ cảnh và luật `(line L column C)` lấy từ corpus, không đoán. `createStrictSyntaxError` của body-parser port nguyên: thay ký tự đầu không hợp lệ và mọi ký tự sau nó bằng `#`, lấy message V8 của chuỗi đó, rồi thay mỗi dãy `#` bằng đoạn nguồn cùng vị trí (vì vậy `null` ⇒ `Unexpected token 'n', "null" is not valid JSON`).

**Corpus** (theo mẫu S37). `scripts/probe/p-jsbody.mjs` chạy `body-parser` 2.2.2 và `JSON.parse` của Node **v24.15.0** (đọc từ `node_modules` của repo Nest, không sửa repo đó) trên danh sách đầu vào (byte base64 + `Content-Type` + `Content-Encoding`), ghi `internal/platform/jsbody/testdata/v8-json.jsonl`: lớp kết quả (ok / 400 / 500), `msg`, và giá trị đã parse (JSON có thẻ cho undefined, `-0`, ±Infinity, surrogate lẻ). Đầu vào gồm 40 ca của KS2 (`12-bodyparser-offline.cjs`, `17-v8-json-thong-diep.cjs`) và các ca sinh: mỗi template × đầu/giữa/cuối, nhiều dòng, emoji và ký tự BMP trước vị trí lỗi, độ dài nguồn quanh ngưỡng cắt ngữ cảnh, ký tự đầu strict, BOM, mọi charset ở bảng trên, biên 102400/102401, gzip/deflate hợp lệ và hỏng, lồng sâu 1 000/50 000 tầng, key trùng, key số, số biên, escape hỏng, ký tự điều khiển thô, UTF-8 hỏng. Header của file ghi phiên bản Node và dòng "Sinh từ Node — KHÔNG sửa tay". Test Go đọc corpus trong `-short`. Nest nâng Node thì sinh lại (§14).

**DTO thân request** (2b; A49). Không route 2a nào có `@Body()` DTO: refresh và logout bỏ qua thân sau khi parse. Thuật toán `ValidationPipe {whitelist, forbidNonWhitelisted, transform}` của Nest trên `jsbody.Value` (KS2 M1 §3, M4 §3.3):
1. `Undefined` hay `null` ⇒ `{}`.
2. Bỏ `__proto__`, `prototype`, `constructor` (`stripProtoKeys`), rồi bỏ 10 key mà instance có dạng hàm (`keyBoQua` của `jsquery` đã có đủ 13 key).
3. Lỗi whitelist `property <key> should not exist` đứng trước mọi lỗi field, theo thứ tự `Object.keys`. Thân là mảng: whitelist xét chỉ số `"0"`, `"1"`… (`[1]` ⇒ `property 0 should not exist`; `[]` như `{}`).
4. Field theo thứ tự khai báo; trong mỗi field, decorator viết dưới chạy trước; `msg` = lỗi đầu tiên.

| Field | Thứ tự kiểm ⇒ message |
|---|---|
| `email` | `IsNotEmpty` ⇒ `Email không được để trống`; `IsEmail` ⇒ `Email không hợp lệ` |
| `password` | `Matches` ⇒ `Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số` (mọi lỗi password ra câu này) |
| `name` (register) | `IsNotEmpty` ⇒ `Tên không được để trống`; `IsString` ⇒ `name must be a string` |

- `IsNotEmpty`: khác `''`, `null`, `undefined` (số, mảng, `false` đều qua).
- `IsEmail`: port `isEmail` của validator 13.15.35 với option mặc định (gồm `isFQDN`, `isByteLength`, độ dài 254 theo UTF-16), không trim, không hạ chữ. Email có surrogate lẻ làm `encodeURI` ném `URIError` ⇒ **500** (NB-046), nhưng chỉ khi chuỗi dài ≤ 254 đơn vị UTF-16 và, nếu surrogate lẻ chỉ nằm ở domain, phần user ≤ 64 byte; ngoài hai điều kiện đó `isEmail` trả `false` trước khi ném ⇒ 400 `Email không hợp lệ`. Đã ném thì ra 500 kể cả khi có lỗi whitelist hay field khác sai (Node offline, §12.1 M5). Corpus `scripts/probe/p-auth-dto.mjs` sinh từ ValidationPipe thật trên `RegisterDto`/`LoginDto` của `dist` (mở rộng 64 ca `isemail-offline.out` và ma trận `msg[0]` của KS2 M1 §3).
- Mật khẩu: `len ≥ 8`, mọi byte thuộc `[A-Za-z0-9@$!%*?&]`, có chữ, có số. Không trần độ dài (bcrypt chỉ dùng 72 byte đầu).

### 5.4 `POST /api/v1/auth/refresh` (2a)

**Guard** (`auth.controller.ts:76-93`): `guard.PublicRL(20, 60*time.Second)` = `DecodePathParams → RateLimit(20/60 s, subject IP) → handler`. Không JWT (kể cả có Bearer), không CSRF, không TokenBucket, không `X-RateLimit-*`. Key `rate_limit:<ip>:/api/v1/auth/refresh` (`EscapedPath`, nên `/refresh/` có key riêng như Nest).

**Đầu vào:** chỉ cookie `refreshToken` (`DocCookie`, so tên phân biệt hoa thường). Thân, `Authorization` bị bỏ qua (thân vẫn qua `jsbody`).

**Luồng** (`auth.service.ts:158-197`, `:199-249`):
1. Cookie vắng hay rỗng ⇒ 401 `Không có refresh token`.
2. `authn.DocRefresh` với `JWT_REFRESH_SECRET`: `ErrRefreshHong` ⇒ 500; `ErrRefreshSaiLoai` ⇒ 401 `Refresh token không hợp lệ` (không chạm Redis).
3. `sid`/`sub` không phải chuỗi khác rỗng ⇒ 401 `Phiên đăng nhập đã bị thu hồi` (ID-028).
4. `GET session:<sid>` rỗng ⇒ thu hồi (`missing_session`) ⇒ 401 `Phiên đăng nhập đã bị thu hồi`.
5. `GETDEL refresh_token:<sid>`: nil hay lệch (A38) ⇒ thu hồi (`refresh_token_reuse_detected`) ⇒ 401 `Refresh token không hợp lệ`.
6. `UserTheoID(sub)`: không có ⇒ 401 `User không tồn tại` (không thu hồi); lỗi PG (kể cả 22P02) ⇒ 500.
7. Audit `user.token.refreshed`.
8. Phát (`generateTokens` với `existingSid`): ký access (role từ DB), ký refresh, đọc phiên cũ, ghi phiên, `ZADD`, ghi `refresh_token`, `ZCARD` và đuổi phiên, `rbac.QuyenCuaRole(role)`.
9. 201 `{"success":true,"data":{"accessToken":"…","permissions":[…]},"msg":"Làm mới token thành công"}` + hai `Set-Cookie` (XSRF **mới**, kể cả khi refresh không cần XSRF cũ).

`uid` ở bước thu hồi là `sub` thô của token; `uid` ở bước phát là `id` từ DB (dạng chuẩn). Role luôn lấy từ DB, nên đổi role có hiệu lực ở lần refresh kế (NB-055).

**Bảng lỗi** (envelope `{"success":false,"data":null,"msg":…}`, không `Set-Cookie`):

| Ca | Status | msg | Tác dụng phụ |
|---|---|---|---|
| thân JSON hỏng / strict / quá 100 kB / charset lạ | 400 / 400 / 500 / 500 | V8 / V8 / `Internal server error` | không (trước RateLimit) |
| lượt thứ 21 trong 60 s cùng IP | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` | `ZADD` |
| không cookie; `refreshToken=`; `refreshToken=""`; chỉ khoảng trắng; cookie trùng tên mà cái đầu rỗng; tên khác hoa; token trong thân hay Bearer | 401 | `Không có refresh token` | `ZADD` |
| cookie không phải JWT, `alg:none`, alg lạ, sai chữ ký (kể cả access token), hết hạn, `nbf` tương lai, `exp`/`nbf` không phải số, payload `null` | **500** | `Internal server error` | `ZADD`; không chạm key phiên (NB-033) |
| chữ ký đúng (HS256/384/512), `tokenType` khác `refresh` | 401 | `Refresh token không hợp lệ` | `ZADD` |
| phiên mất (sau logout, sau thu hồi) | 401 | `Phiên đăng nhập đã bị thu hồi` | thu hồi: blocklist **900** (ghi đè TTL của logout) + audit `missing_session` (NB-034) |
| `refresh_token` vắng hay lệch (dùng lại) | 401 | `Refresh token không hợp lệ` | thu hồi + audit `refresh_token_reuse_detected` |
| user không còn trong DB | 401 | `User không tồn tại` | `refresh_token` đã mất, phiên còn |
| Redis hay PG lỗi | 500 | `Internal server error` | tuỳ bước |

**Hành vi port nguyên, có test:**
- Access token cũ vẫn dùng được tới `exp` sau refresh (cùng `sid`, phiên còn).
- Hai lượt phát cùng `sid` trong cùng giây `iat` ra token **trùng byte** token cũ; dùng lại tuần tự token đó không bị phát hiện tới lần xoay rơi vào giây khác (NB-032, DN-C4).
- Hai refresh đồng thời: luôn một 201 và một 401 `Refresh token không hợp lệ`; trạng thái sau đó tuỳ chỗ lệnh `DEL` của bên thua rơi vào (4 nhánh (a)–(d) của PT-C3; 7 lớp offline của DN-C3) (NB-031).
- Refresh không đọc blocklist: phiên "ma" (phiên còn + blocklist) vẫn refresh được 201.
- Refresh không kiểm `status`/`deleted` của user (NB-036).

### 5.5 `POST /api/v1/auth/logout` (2a)

**Guard** (`auth.controller.ts:95-117`; A35): `guard.ProtectedCSRF(guard.JWTLai())` = `DecodePathParams → JWT → RateLimit (mặc định 100/60 s, subject uid) → CSRF → JWT lượt hai → handler`. TokenBucket và FeatureFlag là no-op ở route này nên không có bước. Key `rate_limit:<uid>:/api/v1/auth/logout`.

**Luồng** (`auth.service.ts:136-156`):
1. `DEL session:<sid> refresh_token:<sid>`; `ZREM user_sessions:<uid> <sid>`.
2. `ttl = exp − floor(now/1000)`; `ttl > 0` thì `SET blocklist:sid:<sid> 1 EX <ttl>`. `exp` vắng (token không `exp`, chỉ dựng được khi có secret) ⇒ `NaN > 0` sai ⇒ không ghi. `ttl` gửi dưới dạng `String(number)` của JS.
3. Audit `user.logout`.
4. Hai `Set-Cookie` xoá (§5.2), 201 `{"success":true,"msg":"Đăng xuất thành công"}` (51 byte, **không có key `data`**; `httpx.WriteCreatedKhongData`).

**Bảng lỗi:**

| Ca | Status | msg | Ghi chú |
|---|---|---|---|
| thân JSON hỏng (kể cả không token) | 400 | V8 | trước JWT |
| không Bearer | 401 | `Token không tồn tại` | không `ZADD` |
| Bearer rác, Bearer là refresh token, hết hạn | 401 | `Token không hợp lệ` | JWT đứng trước CSRF |
| phiên đã logout, bị thu hồi, bị đá | 401 | `Phiên đăng nhập đã bị thu hồi` | không idempotent: logout lần hai ra đây |
| phiên còn nhưng có blocklist (phiên ma) | 401 | `Token / Phiên đăng nhập đã bị thu hồi` | A19 |
| lượt thứ 101 trong 60 s cùng uid | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` | |
| JWT đúng; thiếu CSRF, cookie khác header, chỉ có một vế | 403 | `CSRF token invalid or missing` | sau `ZADD`; phiên không đổi |
| JWT lượt hai từ chối (phiên bị xoá giữa hai lượt) | 401 | như lượt một | sau `ZADD` |
| Redis lỗi ở JWT | **500** | `Internal server error` | ID-006 (Nest 401 `Token không hợp lệ`) |

`Token / Phiên đăng nhập đã bị thu hồi` kéo dài bằng TTL blocklist (900 s): người dùng kẹt trong phiên ma không logout được (NB-031).

### 5.6 `POST /api/v1/auth/login` (2b)

**Guard** (`auth.controller.ts:60-74`): `guard.PublicRLTB(5, 60*time.Second, "login")` = `DecodePathParams → RateLimit(5/60 s, IP) → TokenBucket(login, IP) → handler`. Validation chạy trong handler, nên 400 vẫn tiêu ngân sách và có `X-RateLimit-*`.

**Thành công:** 201 `{"success":true,"data":{"accessToken","permissions"},"msg":"Đăng nhập thành công"}` + hai cookie + `X-RateLimit-Limit: 5`, `-Remaining`, `-Reset` (§6.3).

**Lỗi:**

| Ca | Status | msg |
|---|---|---|
| body-parser | 400/500 | như §5.3 |
| lượt thứ 6 trong 60 s cùng IP | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` (không `X-RateLimit-*`) |
| TokenBucket cạn (thực tế không xảy ra trước RateLimit, NB-043) | 429 | `Rate limit exceeded for 'login'. Retry after <n>s.` + `Retry-After` |
| DTO sai | 400 | ma trận §5.3 |
| email chứa surrogate lẻ (điều kiện ở §5.3); thân lồng quá sâu (ID-034, §12.8 mục 1) | 500 | `Internal server error` (có `X-RateLimit-*`) |
| `login_attempts:email` ≥ 5 (kiểm **sau** bcrypt) | 401 | `Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút.` |
| `login_attempts:ip` ≥ 20 | 401 | `IP bị tạm khóa do sai quá nhiều lần. Vui lòng thử lại sau 1 giờ.` |
| sai mật khẩu, hay không có user (so email phân biệt hoa thường) | 401 | `Email hoặc mật khẩu không chính xác` |

Luồng ở §4.3 và §6.

### 5.7 `POST /api/v1/auth/register` (2b)

**Guard:** `guard.PublicRL(10, 60*time.Second)`. Thành công 201, msg `Đăng ký thành công`, cùng dạng login, hai cookie (tự đăng nhập). Lỗi: body-parser; 429; DTO 400 (thứ tự field `email → password → name`); 409 `Email đã tồn tại` (đúng chuỗi, kiểm trước bcrypt, transaction rollback); hai request trùng email đồng thời ⇒ 500 (P2002/23505 không ai bắt, NB-044); email surrogate lẻ (điều kiện ở §5.3) hay thân lồng quá sâu (ID-034) ⇒ 500; transaction quá thời hạn hay pool cạn quá `maxWait` ⇒ 500 (§12.3). Chi tiết ở §12.

### 5.8 `POST /api/v1/auth/:userId/anonymize` (2c)

Xem §8.4.

## 6. Mật khẩu, `login_attempts`, TokenBucket `login`, RateLimit theo route

### 6.1 bcrypt (2b; A11)

| Hạng mục | Nest | Go |
|---|---|---|
| Thư viện | `bcrypt` 6.0.0 (native) | `golang.org/x/crypto/bcrypt`: `go.mod` đã có `golang.org/x/crypto v0.55.0` (indirect), chỉ chuyển thành direct, không thêm module mới (đúng bản KS2 đã đo) |
| So | `bcrypt.compare(pw, user?.password ?? DUMMY_HASH)`, **luôn chạy**, kể cả khi đã bị khoá | `CompareHashAndPassword`; **mọi lỗi** (hash quá ngắn, `__anonymized__`, hash giữ chỗ `!seed-s…` của 12 user dev) ⇒ sai mật khẩu, không 500 |
| User không tồn tại | `DUMMY_HASH` 55 ký tự (dạng bcrypt `2b`, cost 12) vẫn chạy đủ cost 12 (khoảng 171–180 ms) | **dummy hợp lệ** 60 ký tự, `$2b$`, cost **12 cố định** (như `DUMMY_HASH`, không theo `BCRYPT_ROUNDS`), sinh **lúc boot** từ 32 byte ngẫu nhiên; không chép chuỗi của Nest. Port ngây thơ trả lỗi sau khoảng 43 ns và mở kênh dò user mạnh hơn Nest (KS2 M4 §4) |
| Hash lúc register | `bcrypt.hash(pw, BCRYPT_ROUNDS ?? 12)`, Node cắt im lặng ở 72 byte, tiền tố `$2b$` | cắt `pw` về 72 byte đầu, `GenerateFromPassword(pw, cost)`, đổi tiền tố `$2a$` thành `$2b$` (thuật toán trùng với đầu vào ≤ 72 byte; Node kiểm được, KS2 `09-node-kiem-hash-go.out`) |
| Cost | `BCRYPT_ROUNDS` (Joi min 10, max 14, mặc định 12; dev không đặt) | config `BCRYPT_ROUNDS` cùng luật Joi |

Mật khẩu hợp lệ theo regex luôn là ASCII (§5.3), nên cắt 72 byte không chạm ranh giới rune.

Thời gian so (KS2 M4 §4): Node cost 10 khoảng 43 ms, cost 12 khoảng 171 ms; Go khoảng 46 ms và 183 ms. Hồ sơ thời gian vì vậy giữ như Nest, kể cả kênh dò đảo chiều trên dev (user seed cost 10, user không tồn tại cost 12; NB-040).

### 6.2 `login_attempts` (2b; A12)

Luồng nguyên văn `auth.service.ts:74-133`:
1. `GET login_attempts:email:<email nguyên văn>` và `GET login_attempts:ip:<ip>` gửi liền nhau (`Promise.all`); khoá email khi giá trị ≥ 5 (`parseInt`), khoá IP khi ≥ 20.
2. Tra user theo email (phân biệt hoa thường, không trim; NB-041).
3. bcrypt (§6.1).
4. Bị khoá email ⇒ 401 khoá email; nếu không, bị khoá IP ⇒ 401 khoá IP. Không `INCR`, không audit.
5. Sai: `INCR` email, `= 1` thì `EXPIRE 900`; `INCR` ip, `= 1` thì `EXPIRE 3600`; audit `user.login.failed`; 401 (NB-042).
6. Đúng: `DEL` hai key **của request này**; audit `user.login.success`; phát token.
7. Không kiểm `status`/`deleted` (NB-036). User đã anonymize không đăng nhập được chỉ vì email đã đổi và mật khẩu là `__anonymized__`.

`<ip>` = `httpx.ClientIP` (phần tử phải nhất của XFF). Không XFF thì Nest ghi `::ffff:127.0.0.1` (ID-005 mở rộng).

### 6.3 TokenBucket `login` (2b)

- Config: `THROTTLER_LOGIN_RATE` (mặc định 0.083) và `THROTTLER_LOGIN_CAP` (mặc định 5), theo Joi `THROTTLER_LOGIN_RATE` `min(0.001)`, `THROTTLER_LOGIN_CAP` `min(1)` (`config/env.validation.ts:103-104`); các bucket SP1 (search, suggest, popular) mới dùng `min(0.01)` cho rate (`:95-102`). Chỉ tier anon (route `@Public`).
- Key `tb:login:<ip>`; Lua và cách gọi `EVALSHA` dùng lại `platform/ratelimit` (SP1 §13.2); `PEXPIRE` = `ceil(cap/rate·2000)` = 120482 ms.
- Header `X-RateLimit-Limit: 5`, `-Remaining`, `-Reset` gắn trước handler, nên có ở 201, 400 DTO, 401 và 500 surrogate lẻ; không có ở 429 của RateLimit, ở lỗi body-parser.
- RateLimit 5/60 s đếm trước (kể cả request 400 và 429), nên TokenBucket thực tế không bao giờ chặn trước (NB-043, như NB-026).

### 6.4 RateLimit theo route (2a)

`ratelimit.Limiter.Voi(max int, window time.Duration)` trả middleware cùng pipeline với `Middleware()` (SP1 §7.3) nhưng ngưỡng riêng. Message 429 lấy `window` của override (`Quá nhiều request. Vui lòng thử lại sau 60 giây.`). Mirror: không áp, như cũ.

| Route | max / window | Subject |
|---|---|---|
| refresh | 20 / 60 s | IP |
| register | 10 / 60 s | IP |
| login | 5 / 60 s | IP |
| logout, anonymize | mặc định `RATE_LIMIT_MAX`/`RATE_LIMIT_WINDOW_MS` (100 / 60 s) | uid (JWT chạy trước) |

## 7. CSRF

### 7.1 Cơ chế (KS2 M4 §1)

Double-submit cookie **không trạng thái**: không lưu gì phía server, không gắn phiên hay user. Cặp cookie/header tự sinh vẫn qua; token do server phát cho user khác vẫn dùng được (CS-C2). Chỉ áp cho method khác GET/HEAD/OPTIONS trên route không `@CsrfExempt`, đứng **sau** RateLimit và cuối 5 guard toàn cục (ADR-001).

Miễn CSRF (`@CsrfExempt`, đúng 5 route ở dev): `POST /auth/register`, `/auth/login`, `/auth/refresh`, `/webhooks/momo/ipn`, `/webhooks/mock/ipn` (production còn 4). Go không gắn CSRF ở `PublicRL`/`PublicRLTB`, và router test (§3.4) ép phần còn lại.

### 7.2 Phát và xoá (2a)

- `authn.PhatCSRF(w, secure, now, sinh)`: 32 byte từ bộ sinh tiêm được `sinh` (nil ⇒ `crypto/rand`), hex thường, ghi cookie `XSRF-TOKEN` (`Max-Age=604800; Path=/; Expires=…; [Secure;] SameSite=Strict`, không HttpOnly). Gọi sau `Set-Cookie` của `refreshToken` ở refresh, login, register thành công.
- `authn.XoaCSRF(w)`: `XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT`. Gọi ở logout thành công.
- Không có route riêng để phát CSRF (`GET /auth/csrf` và biến thể đều 404 ở Nest).

### 7.3 Kiểm (`authn.CSRF()` viết lại, 2a; A24, A52)

1. Cookie: `httpx.DocCookie(r, "XSRF-TOKEN")` (§5.2).
2. Header: nối mọi dòng `X-XSRF-TOKEN` bằng `", "` như Node, đọc theo latin1 (`ChuoiHeaderNode`); vắng ⇒ `""`.
3. Qua khi cả hai khác rỗng, cùng độ dài **UTF-16**, và byte UTF-8 bằng nhau (`subtle.ConstantTimeCompare`), như `CsrfService.verify` (`csrf.service.ts:29-37`).
4. Không qua ⇒ 403 `CSRF token invalid or missing` (có `X-Correlation-ID`, không `X-RateLimit-*`).

Sửa comment trong code trỏ `csrf.guard.ts:29` thành `:33` (KS2 M4 §1.6).

### 7.4 Lệch của `CSRF()` SP0 và cách xử lý

| Lớp lệch (KS2 CS-C5) | Ví dụ | Sau 2a |
|---|---|---|
| (a) percent-encoding | cookie `%61%62%63` + header `abc`: Nest qua, SP0 403; cả hai thô `%61…`: Nest 403, SP0 qua | khớp (bước 5 của `DocCookie`) |
| (b) khoảng trắng đầu, tab | cookie `' tok'` + header `tok`: Nest qua (trim) | khớp (trim) |
| (c) `j:<JSON>` | `j:"tok"` + `tok`: Nest qua; `j:[116,111,107]` + `tok`: Nest qua | **không port** (ID-027) |
| (d) hai header `X-XSRF-TOKEN` | Nest nối `a, b`; SP0 lấy dòng đầu | khớp (nối `", "`) |
| (e) byte ngoài `validCookieValueByte` | `net/http` bỏ cookie rồi lấy cookie trùng tên kế tiếp; Nest giữ cookie đầu | khớp (bộ đọc riêng, cookie đầu thắng) |
| byte thô ≥ 0x80 trộn với `%XX` | cookie `%C3%A9` + header thô `C3 A9`: Nest khác độ dài ⇒ 403 | khớp (header đọc latin1) |

Test: ma trận 17 ca của KS2 M4 §1.4 trên router thật; corpus offline `scripts/probe/p-csrf.mjs` chạy cookie-parser 1.4.7 + `CsrfService.verify` của `dist` trên các cặp (cookie thô, header thô), ghi `internal/platform/authn/testdata/csrf-node.jsonl`, phủ đủ năm lớp trên. Ca `j:` khoá hành vi Go (ID-027).

## 8. RBAC, policies và anonymize

### 8.1 Nạp quyền và cache `perms:<role>` (`iam/rbac`)

**Dữ liệu** (KS2 M3 §1): không có bảng `roles`. Role là enum `iam."Role"` (ADMIN, SELLER, USER) ở `iam.users.role`. `iam.role_permissions(role, permission_id)` nối với `iam.permissions(key)`. Dev: 62 permission, 101 dòng (ADMIN 62, SELLER 17, USER 22). Cấp bậc `ROLE_HIERARCHY = [['ADMIN','SELLER'],['SELLER','USER']]`, duyệt BFS: ADMIN ⇒ ADMIN, SELLER, USER; SELLER ⇒ SELLER, USER; USER ⇒ USER. Quyền hiệu lực: USER 22, SELLER 34, ADMIN 62.

**`QuyenCuaRole(ctx, role)` (2a; A25)** = `getPermissionsForRole` (`authz.service.ts:47-56`):
1. `SMEMBERS perms:<role>`; khác rỗng ⇒ trả đúng thứ tự Redis trả.
2. Rỗng ⇒ dựng lại, rồi `SMEMBERS` lần nữa và trả.

**Dựng lại** (`cacheRolePermissions`, `:172-202`; A29):
1. Với mỗi role trong chuỗi BFS, chạy `KhoaQuyenCuaRole(role)` (`ORDER BY rp.id`, ID-030); gom vào một danh sách, trùng thì giữ lần gặp đầu (như `Array.from(new Set(...))`).
2. Danh sách rỗng ⇒ không ghi Redis (không cache âm, như Nest).
3. Khác rỗng ⇒ `MULTI; DEL perms:<role>; SADD perms:<role> k1 … kn; EXPIRE perms:<role> 3600; EXEC` (ID-029). Nest gửi ba lệnh rời.

**Thứ tự `permissions`** là hợp đồng với differ (FE chỉ dùng `.includes`). Redis 7.4 mã hoá set ≤ 128 phần tử, mỗi phần tử ≤ 64 byte, bằng listpack, nên `SMEMBERS` trả **thứ tự chèn**. Thứ tự hiện tại của Nest = thứ tự vật lý của `role_permissions` = thứ tự `id` (0 nghịch thế, KS2 AZ-C5), nên `ORDER BY rp.id` cho cùng kết quả hôm nay và hết bất định về sau. USER (22, đã chụp sống):

```
product:read, cart:read, cart:create, cart:update, cart:delete, order:read,
order:create, payment:read, payment:create, flash-sale:join, flash-sale:purchase,
notification:read, notification:update, notification_preference:manage,
review:create, review:read:own, review:update:own, review:delete:own,
review:vote, review:report, voucher:read, voucher:claim
```

SELLER = 17 key của SELLER theo `rp.id`, rồi 17 key USER chưa có, theo thứ tự USER. ADMIN = 62 key theo `rp.id` của ADMIN. Golden thứ tự cho ba role chụp từ app offline trên fixture RBAC (A50).

**Không đồng bộ** (A28): Go không chạy `onModuleInit` (62 upsert, warm cache). App Nest offline cũng không gọi `onModuleInit` để trạng thái Redis đầu kịch bản không bị warm cache làm bẩn.

**Mirror** (A29): không tắt dựng lại khi request là mirror; không đổi allowlist `platform/mirror`. SP2 không có route GET nào chạm `iam/rbac`; quy tắc này áp từ SP3.

**Race của Nest:** `DEL` → `SADD` không nguyên tử có thể làm request có quyền nhận 403 giả (tái hiện offline, chưa tái hiện sống; NB-049). Go dùng `MULTI` nên Go không tự sinh race; Nest vẫn có thể làm Go thấy key rỗng trong khe `DEL`→`SADD`, khi đó `QuyenCuaRole` dựng lại (đúng, chỉ tốn thêm SQL).

### 8.2 PoliciesGuard (`platform/authz` + `platform/guard` + `iam/rbac`, 2c)

- `@RequirePermissions(...perms)` (tên file là `check-policies.decorator.ts`): metadata method thay metadata class; AND theo thứ tự, dừng ở quyền thiếu đầu tiên. 109/142 route có đúng một permission (AZ-C2).
- `CoQuyen(ctx, role, perm)` = `enforcePermission`: `SISMEMBER perms:<role> <perm>`; = 1 ⇒ có; = 0 (thiếu quyền **hoặc** key hết hạn) ⇒ dựng lại (§8.1) rồi `SISMEMBER` lần nữa. **Mỗi 403 đều dựng lại cache** (Nest: 2 câu SQL với USER, 4 với SELLER, Node offline d01, d03; ADMIN lạnh 6 câu, d04) và đặt TTL về 3600 (NB-049). Go dựng bằng một câu JOIN mỗi role (`KhoaQuyenCuaRole`); số câu SQL không phải hợp đồng.
- Thông điệp: thiếu quyền ⇒ 403 `Permission denied: <role trong token> lacks '<perm>'`; có metadata mà không có user ⇒ 403 `User not authenticated` (không route nào đạt được); lỗi Redis/DB ⇒ 500.
- Vị trí: sau CSRF và sau JWT lượt hai (bước cục bộ). Route bị 403 vẫn đã `ZADD` RateLimit. HEAD bị từ chối ⇒ 403 thân rỗng: câu này dành cho route GET có Policies (SP3), không áp cho anonymize; `HEAD`/`GET` path anonymize ⇒ 404, không qua guard (d15, d22, z31).
- Role lấy từ token, không từ DB (NB-055).
- `guard.Perm(ps…)` là một bước kiểu `guard.Buoc` của `ProtectedCSRF`, nhận nhiều permission (§13.1 M3). 2c thêm test hợp đồng route↔guard: so mọi route của `chi.Walk(buildMux)` (kể cả route chưa có rule trong `routes.yaml`, §13.4.6) với `test/contract/testdata/nest-route-guards.json` (sinh bằng `scripts/probe/p-route-guard.cjs` từ `trich-route-guard.cjs` của KS2) và với thứ tự 5 `APP_GUARD` (AZ-C1).

### 8.3 Role khuyết hay lạ (A21, ID-025)

| `role` trong JWT hợp lệ | Nest | Go |
|---|---|---|
| ADMIN, SELLER, USER | bình thường | bình thường |
| claim vắng | Prisma bỏ điều kiện (câu `role_permissions` không có điều kiện `role`) ⇒ `perms:undefined` có 62 key ⇒ **mọi quyền**; anonymize chạy thật: 201, scrub (d06) | **500** `Internal server error` ở bước Policies, không chạm Redis/DB |
| `null`, `""`, `admin`, `"ADMIN "`, chuỗi lạ | gửi một `SISMEMBER perms:<chuỗi>`, hụt cache ⇒ `PrismaClientValidationError` ⇒ 500 (d07–d10, d14) | 500, không chạm Redis/DB, không `SISMEMBER` (golden ghi lệch vết) |
| không phải chuỗi (số, bool, object, mảng) | số (d11), bool (z29), object (z30) ⇒ 500 ở Policies, sau `ZADD`; `["ADMIN"]` ⇒ key `perms:ADMIN`: qua Policies khi cache ấm (d12, anonymize chạy thật), 500 khi lạnh (d13) | **401** `Token không hợp lệ` ở Verifier lượt một, trước `ZADD` (ID-028; §13.7 điểm 3) |

Chỉ đạt được khi có `JWT_SECRET`. Bất biến (test từ 2a): mọi access token Go phát có `role` lấy từ `iam.users.role` (enum), không bao giờ vắng hay rỗng. Struct claim không dùng `omitempty`. "Không chạm Redis/DB" ở bảng trên và ở ID-025 nghĩa là ở bước Policies: `ZADD` của RateLimit và `GET` của hai lượt JWT đã chạy trước.

### 8.4 `POST /api/v1/auth/:userId/anonymize` (2c; A22)

**Hợp đồng** (KS2 M3 §5):

| Mục | Giá trị |
|---|---|
| Guard | JWT → RateLimit (mặc định, `rate_limit:<adminId>:/api/v1/auth/<userId>/anonymize` với path **thô** `req.path`: `%7B…%7D`, `%62` giữ nguyên (f03, b14), như `EscapedPath`; mỗi path một bucket) → CSRF → JWT lượt hai → Policies(`user:anonymize`, chỉ ADMIN). **Không** RequireRecentAuth, không chặn tự anonymize hay anonymize ADMIN khác (NB-054) |
| `userId` | không `ParseUUIDPipe`; chuỗi sau khi Express decode (`DecodePathParams`) |
| Thân | kiểu inline `{ reason: string }` ⇒ `ValidationPipe` bỏ qua: key lạ, `reason` mọi kiểu JSON, thiếu `reason` đều nhận. Thân `Undefined` (không thân thật: không `Content-Length`, không `Transfer-Encoding`; `Content-Type` khác JSON/urlencoded; hay không `Content-Type`; a01, a06, a07) ⇒ `TypeError` ⇒ **500** sau mọi guard (đã `ZADD`, đã dựng lại `perms:ADMIN` nếu lạnh), trước SQL. Urlencoded: Nest parse bằng qs ⇒ 201 và ghi thật (a04 `reason=abc` ⇒ `new_value.reason = "abc"`; a05 urlencoded rỗng ⇒ 201); 500 ở urlencoded là của Go (ID-023) |
| 201 | `{"success":true,"data":{"message":"User <userId thô> anonymized"},"msg":"Thao tác thành công"}`; user đã `deleted = 1` ⇒ 201 như vậy, không ghi gì |
| 404 | `User <userId thô> not found` |
| 500 | `userId` không parse được thành uuid (22P02); thân `Undefined`; lỗi DB; `reason` có `\u0000` hay surrogate lẻ ⇒ INSERT audit lỗi (22P05, 22P02) sau UPDATE (a18, a19, g14); `reason` làm bộ tuần tự Prisma ném ⇒ 500 sau UPDATE (§13.1 M7: h02, y01, y05, y09, y13, y15, z07, z15); `reason` lồng sâu ⇒ `RangeError` sau UPDATE (a25–a27, z03, z28); UPDATE trùng email ẩn danh ⇒ 23505, không ghi (c02, NB-057); `String(reason)` ném ở dòng log `user-anonymization.service.ts:76` ⇒ 500 **sau** khi đã scrub, audit, huỷ phiên (i01, i03–i05, z14). Ba ca `reason` đầu: Nest đã scrub, không audit, phiên còn; Go ROLLBACK, không scrub (ID-024, ID-034) |
| 401 / 403 | `Token không tồn tại`, `Token không hợp lệ`; `CSRF token invalid or missing`; `Permission denied: USER lacks 'user:anonymize'` |
| Header | 401/403/404/500 có `X-Correlation-ID`, không `X-RateLimit-*`; 403 USER dài 84 byte (d01); Nest gắn `ETag` ở mọi response, Go không (ID-001) |

**Luồng Go** (đủ bước và thứ tự ở §13.2; Nest: ba câu rời, không transaction; Go: một transaction, ID-024):
1. `BEGIN`; `SELECT email, deleted FROM iam.users WHERE id = $1::text::uuid`. Không có ⇒ `ROLLBACK`, 404. `deleted = 1` ⇒ `ROLLBACK`, 201. Không `FOR UPDATE` (port: hai anonymize đồng thời ⇒ hai UPDATE, hai dòng audit).
   - Trước UPDATE: `jsonLyDo(reason)` (§13.1 M7) lỗi (`errLyDoQuaSau`, `errLyDoNem`, `errLyDoID036`) ⇒ `ROLLBACK`, 500, không scrub, không audit, không Redis (ID-024, ID-034, ID-036). `jsonLyDo` tính một lần trước `BEGIN` (hàm thuần, không đọc đồng hồ); lỗi chỉ trả ở đây, sau ba nhánh SELECT, nên thứ tự 404 → 201 idempotent → 500 trùng Nest (§13.2 bước 3–4; §20 mục 21).
2. `UPDATE iam.users SET email = 'deleted-<sha256(email từ DB)[:16]>@anonymized.local', name = 'Deleted User', phone = NULL, avatar = NULL, password = '__anonymized__', deleted = 1, status = 0, updated_at = <clock ms>`.
3. `INSERT platform.audit_logs (user_id = <uuid chuẩn hoá>, action 'user.anonymized', entity_type 'User', entity_id = <userId thô>, new_value = {"reason":<byte jsonLyDo đã tính, tuần tự như Prisma (§13.1 M7), vắng thì bỏ key>,"anonymizedAt":"<toISOString()>"}, created_at = <clock ms>)`; `ip_address`, `user_agent`, `correlation_id` NULL; không mask.
4. `COMMIT`.
5. Redis, best-effort (lỗi chỉ log warn; Go: `auth: huỷ phiên của anonymize lỗi`, §13.2 bước 8; Nest: `Failed to invalidate sessions for <id>: <err>`): `ZRANGE user_sessions:<userId thô> 0 -1`; với từng sid: `DEL session:<sid> refresh_token:<sid>`, `SETEX blocklist:sid:<sid> 900 anonymized`; rồi `DEL user_sessions:<userId thô>`. Lệnh Redis lỗi ⇒ khối dừng (`ZRANGE` lỗi ⇒ không `DEL` zset), vẫn 201 (e03); zset vắng ⇒ vẫn `DEL` (e01); sid mồ côi (phiên đã mất) ⇒ vẫn `DEL` + `SETEX` (e04). Lệnh là `SETEX`, không `SET … EX`.
6. Nest log `User <userId> anonymized (reason="<reason>")` sau khối Redis (reason là object thì in `[object Object]`); `String(reason)` có thể ném ⇒ 500 sau khi đã scrub, audit, huỷ phiên (dòng 500 ở trên). Go port nhánh ném (`chuoiJSNem`, §13.1 M7) nhưng log `auth.an_danh` không ghi nội dung `reason` (§13.7, phần tự quyết).

`userId` viết hoa, có `{}` hay không gạch nối: PG khớp được user nên scrub thành công, nhưng key Redis dựng từ chuỗi thô không khớp zset (lưu uuid chữ thường), nên phiên không bị huỷ (NB-053, port nguyên). `new_value` **không** phải giá trị JSON nguyên dạng của thân (chữ cũ ở đây và ở KS2 M3 §6.1 sai): Nest ghi `K(Z(Ro(…)))` của Prisma (§13.1 M7), nên số theo double (`1e400` ⇒ `null`, `-0` ⇒ `0`), key trùng lấy cuối, UTF-8 hỏng ⇒ U+FFFD, key `__proto__` bị bỏ ở object thường nhưng giữ nguyên trong cây có `$type` truthy (Raw), `__prismaRawParameters__: true` thay bằng `values`, object có `$type` chuỗi được giải tagged, bọc Raw dưới object giữ nguyên in nguyên. Go tuần tự hoá từ `jsbody.Value` theo M7, trừ giải `DateTime`/`Decimal` (ID-036) (vắng ⇒ bỏ key, `null` ⇒ `null`), không dùng byte thô của thân.

### 8.5 Dời sang SP3 (A26)

`RequireRecentAuth` (`session.lastAuthAt ?? createdAt`, cửa sổ 900 000 ms, 401 `Vui lòng đăng nhập lại để thực hiện thao tác nhạy cảm`) và `Ownership` (ADMIN bỏ qua; param `id`; 403 `Bạn không có quyền sở hữu tài nguyên này`; `:id` không phải uuid ⇒ 500) làm cùng lát SP3 có route product write đầu tiên. Bằng chứng ở KS2 M3 §3–§4. SP2 chỉ để sẵn `SessionMeta` dùng chung (§4.3) và thứ tự bước tường minh của `guard.ProtectedCSRF`.

## 9. Lỗi Nest port nguyên và sai khác có chủ đích

Mã dưới đây **đã giữ chỗ**. Dòng được thêm vào `docs/nest-bugs.md` / `docs/intentional-diffs.md` ở PR của lát có test khoá nó, đúng thứ tự mã. Không mã nào dùng lại.

### 9.1 Sổ lỗi Nest mới (`docs/nest-bugs.md`)

| Mã | Phạm vi (lát) | Hành vi Nest | Go | Bằng chứng | Đề xuất sửa (sau cutover) |
|---|---|---|---|---|---|
| NB-031 | refresh (2a) | Hai refresh đồng thời cùng cookie: luôn 201 + 401; bên thua chạy `revokeSession` xen giữa `generateTokens` của bên thắng ⇒ phiên ma (phiên còn + blocklist 900 s: mọi access token 401 `Token / Phiên…`, logout bị chặn, `createdAt`/`lastAuthAt` có thể bị reset) hoặc thu hồi sạch, tuỳ thời điểm | port nguyên trình tự lệnh | KS2 DN-C3, PT-C3, KC-K3; `auth.service.ts:171-182, 225, 271-276` | Lua dùng chung: chỉ ghi lại phiên khi phiên còn và chưa có blocklist |
| NB-032 | refresh (2a); login, register (2b) | Token tất định theo giây, không `jti`: phát lại cùng `sid` trong cùng giây ra token trùng byte; xoay vòng không đổi token; dùng lại tuần tự không bị phát hiện tới lần xoay khác giây | port nguyên (ký trùng byte) | DN-C4, KC-K4 | thêm `jti` ngẫu nhiên |
| NB-033 | refresh (2a) | Refresh token hỏng, sai chữ ký, hết hạn, `alg:none`, `nbf` tương lai… ⇒ 500 (lỗi `jsonwebtoken` không map sang 401) | port nguyên | PT-C5, DN-C5 | bắt lỗi verify ⇒ 401 |
| NB-034 | refresh (2a) | Refresh sau logout hay sau thu hồi: ghi audit `user.refresh_token.reuse_detected` (`missing_session`) và đặt lại TTL blocklist về 900 | port nguyên | KS2 M2 §2.1, B8 | không thu hồi lại khi phiên đã mất |
| NB-035 | refresh, logout (2a) | Logout chạy song song refresh để lại `refresh_token:<sid>` mồ côi 7 ngày, hoặc làm phiên sống lại sau khi logout | port nguyên | PT probe E | như NB-031 |
| NB-036 | refresh (2a); login (2b) | Refresh và login không kiểm `status`/`deleted`: user bị khoá hay đã anonymize vẫn refresh xoay vòng được | port nguyên | KS2 M2 §2.2, M3 §5.2 | kiểm `status = 1 AND deleted = 0` |
| NB-037 | phiên (2a) | `user_sessions:<uid>` không TTL: sid chết vẫn tính vào trần 5; zset mồ côi tích luỹ; đuổi phiên không ghi audit | port nguyên | KS2 M2 §2, R12 | dọn sid chết trước `ZCARD`; TTL zset |
| NB-038 | mọi route Go có thân, method ≠ GET/HEAD (2a) | Lỗi body-parser không phải `SyntaxError` (quá 100 kB, charset/encoding lạ, nén hỏng) ⇒ 500 thay vì 413/415/400; lỗi body-parser không có `X-Correlation-ID` | port nguyên (trừ phần ID-026) | CS-C4 | map đúng status, đặt correlation trước body-parser |
| NB-039 | login, register (2b) | Nhận thân urlencoded (qs extended) và trả 201 kèm `Set-Cookie` dù `Origin` lạ ⇒ login CSRF qua form HTML khả thi | **không port** → ID-023 | KS2 M4 C13 | chỉ nhận JSON |
| NB-040 | login (2b) | `DUMMY_HASH` cost 12 trong khi user seed dev cost 10 ⇒ user không tồn tại chậm hơn khoảng 4 lần (kênh dò đảo chiều) | port hồ sơ thời gian (dummy hợp lệ cost 12) | KS2 M4 §4, K10 | rehash khi login, hoặc dummy cùng cost với hash thật |
| NB-041 | login, register (2b) | Email phân biệt hoa thường, không trim, ở tra cứu, unique và key `login_attempts:email` | port nguyên | KS2 M1 §4, §7 | chuẩn hoá email (đổi dữ liệu) |
| NB-042 | login (2b) | `INCR` rồi `EXPIRE` không nguyên tử (EXPIRE lỗi thì key sống mãi); bị khoá thì không đếm, không audit | port nguyên | `auth.service.ts:126-133` | Lua `INCR`+`EXPIRE` |
| NB-043 | login (2b) | TokenBucket `login` gần như không bao giờ chặn vì RateLimit 5/60 s chặn trước; `X-RateLimit-*` báo TokenBucket | port nguyên | KS2 M1 §1, L7 | gộp hai cơ chế |
| NB-044 | register (2b) | Hai request trùng email đồng thời ⇒ P2002 không ai bắt ⇒ 500 | port nguyên | KS2 M1 §7 | map 23505 ⇒ 409 |
| NB-045 | register (2b) | Ghi phiên Redis và audit `user.registered` **trước** `COMMIT` (audit trên kết nối khác): `COMMIT` lỗi để lại phiên và dòng audit mồ côi | port phần Redis; audit sau `COMMIT` → ID-031 | KS2 M1 §7, M5 §2.6 | ghi Redis và audit sau `COMMIT` |
| NB-046 | login, register (2b) | Email chứa surrogate lẻ ⇒ `encodeURI` của validator ném `URIError` ⇒ 500 | port nguyên | KS2 M4 §3.3, C9 | coi là email sai (400) |
| NB-047 | RBAC (2a dữ liệu; route ở SP4) | USER có `payment:read` ⇒ đọc được `GET /admin/payments` (200) và `/admin/payments/:id/transactions`. **Bảo mật, sửa đầu tiên** | port nguyên (dữ liệu `perms` dùng chung) | KS2 M3 §2.1, C8 | gỡ `payment:read` khỏi USER, tách quyền admin |
| NB-048 | RBAC (route ở SP4) | USER thiếu `order:update` ⇒ người mua nhận 403 ở 4 route FE có gọi (cancel, confirm-delivered, refund-request, huỷ refund) | port nguyên | KS2 M3 §0 ý 11 | thêm quyền hay đổi permission của route |
| NB-049 | policies (2c) | Mỗi 403 policy dựng lại `perms:<role>` (DEL + SADD + EXPIRE + 2–4 câu SQL), đặt TTL về 3600, khuếch đại tải DB (640 path/1,4 s không 429); dựng lại không nguyên tử ⇒ có thể 403 giả | port phần dựng lại mỗi 403; phần không nguyên tử → ID-029 | AZ-C3, AZ-C4 | chỉ dựng lại khi key vắng; Lua/MULTI |
| NB-050 | policies (2c) | JWT hợp lệ thiếu `role` ⇒ mọi quyền (anonymize thực thi với token thiếu `role`, d06); `role: ["ADMIN"]` được quyền ADMIN khi `perms:ADMIN` ấm (d12); `role` lạ ⇒ 500 | **không port** phần thiếu `role` → ID-025; `role` không phải chuỗi ⇒ 401 ở Verifier → ID-028 | KS2 M3 §1.5 | từ chối token thiếu role |
| NB-051 | RBAC (2a) | Thứ tự `permissions` = thứ tự vật lý của `role_permissions` (không `ORDER BY`): đổi khi heap sắp lại hay planner đổi | **không port** → ID-030 | AZ-C5 | `ORDER BY` |
| NB-052 | anonymize (2c) | Ba câu rời, không transaction: INSERT audit lỗi thì user đã bị scrub mà phiên sống mãi; gọi lại trả về sớm vì `deleted = 1`. Đạt được qua HTTP, không cần lỗi hạ tầng: `reason` có NUL, surrogate lẻ, lồng sâu, hay làm bộ tuần tự Prisma ném (`__proto__: null` **ngoài** cây `$type` truthy, `$type: ""`, `toStringTag` Decimal…) (a18, a19, a25, h02, y01, z15); trong cây `$type` truthy, `__proto__: null` không lỗi (z02, z06) | **không port** → ID-024 | KS2 M3 §5.2 | transaction |
| NB-053 | anonymize (2c) | `userId` viết hoa, có `{}` hay không gạch nối: scrub thành công nhưng không huỷ phiên (key Redis theo chuỗi thô) | port nguyên | KS2 M3 §5.2, C14 | dùng `user.id` từ DB cho key Redis |
| NB-054 | anonymize (2c) | Thân `Undefined` (không CL/TE, hay `Content-Type` khác JSON/urlencoded) ⇒ 500 (client thật gửi `Content-Length: 0` ⇒ 201); `reason` không validate, không mask, vào log; `reason` có key `toString` ⇒ 500 sau khi đã scrub, audit, huỷ phiên (dòng log `:76`; i01, z14); không RequireRecentAuth; không chặn tự anonymize hay anonymize ADMIN khác | port nguyên (log của Go không ghi nội dung `reason`, §13.7) | KS2 M3 §5.1, C13 | DTO, recent-auth, chặn tự anonymize |
| NB-055 | policies (2c) | Policies dùng `role` trong access token: đổi role trong DB chỉ có hiệu lực sau refresh hay login (tối đa 15 phút) | port nguyên | KS2 M3 §0 ý 2 | đọc role từ phiên hay DB |
| NB-056 | register (2b), mọi interactive transaction của Prisma ở production | Prisma 7.8 production (`maxWait` 2 s < `connectionTimeoutMillis` 10 s): transaction bị bỏ vì quá `maxWait` vẫn nằm trong hàng chờ pool; khi có kết nối thì chạy `BEGIN` rồi trả kết nối về pool mà không `ROLLBACK` (`@prisma/client` 7.8.0 `runtime/client.js` `o.then(s => s.rollback())`; `@prisma/adapter-pg` `PgTransaction.rollback()` chỉ `release()`). Kết nối kẹt `idle in transaction`; câu lệnh sau dùng kết nối đó chạy trong transaction đang mở, không tự commit ⇒ có thể mất ghi | **không port** → ID-035 (lỗi an toàn dữ liệu, ngoại lệ QĐ3; chủ dự án chốt 2026-10-06) | §12 mục 9 (Node offline: sau ca pool cạn, pool còn `idle in transaction=1`) | `ROLLBACK` (hay huỷ hẳn) transaction đã bị bỏ trước khi trả kết nối |
| NB-057 | anonymize (2c) | Email ẩn danh tất định theo email gốc (`deleted-<sha256(email)[:16]>@anonymized.local`). User A anonymize xong, user B đăng ký lại cùng email gốc, anonymize B ⇒ UPDATE 23505 (`users_email_key`) ⇒ 500, không ghi gì, lặp lại mãi | port nguyên (ROLLBACK, 500) | Node offline c02; `db/schema.sql:2116` | thêm hậu tố ngẫu nhiên hay id vào email ẩn danh |
| NB-058 | anonymize (2c) | `reason` có `{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":{"toStringTag":"[object Decimal]","s":…,"e":…,"d":[1,0]}}}` (hay `d:[null]`, `d:[false]`) ⇒ `Z()` của Prisma gọi `new Decimal(value)`, decimal.js chép `s`/`e`/`d` rồi `toJSON` lặp vô hạn **sau UPDATE**. Request không trả, event loop bị chặn với mọi request khác, user đã scrub, không audit, phiên còn. Chỉ ADMIN gửi được (hay token ký đúng thiếu `role`, hay `role: ["ADMIN"]` khi `perms:ADMIN` ấm: NB-050) | **không port** ⇒ ID-036 (500 trước UPDATE); chủ dự án chốt 2026-10-12 (§13.7 điểm 5) | Node offline mục 10 (`k2c-treo.out`); review-2 §4.1 (`@prisma/client-runtime-utils` `index.js:2151`, `:1248`) | không nhận `__prismaRawParameters__` hay `$type` từ dữ liệu người dùng; validate `reason` là chuỗi |

Thứ tự ưu tiên sửa sau cutover (bổ sung vào thứ tự của spec SP1 §13.6): NB-047 (bảo mật), NB-031 (người dùng kẹt 15 phút), NB-050 (đã chặn ở Go nhưng còn ở Nest tới khi tắt), NB-039.

### 9.2 Sai khác có chủ đích (`docs/intentional-diffs.md`)

**Mã mới:**

| Mã | Phạm vi (lát) | NestJS | Go | Lý do | Xem lại khi |
|---|---|---|---|---|---|
| ID-023 | mọi route Go phục vụ có thân, method ≠ GET/HEAD (2a; quan sát được ở login, register, anonymize) | `application/x-www-form-urlencoded` parse bằng qs extended (mảng, object lồng, trần 1000 tham số và 32 tầng ⇒ 500, charset chỉ `utf-8`/`iso-8859-1`, trần 100 kB ⇒ 500) | không đọc thân, `Undefined`: login/register ra 400 `Email không được để trống`, anonymize ra 500, refresh/logout bỏ qua | QĐ4: đóng lỗ login CSRF (NB-039); FE chỉ gửi JSON | có client cần form |
| ID-024 | anonymize (2c) | ba câu rời, không transaction | `SELECT`/`UPDATE`/`INSERT audit` trong một transaction, huỷ phiên sau `COMMIT`. Ca đạt được qua HTTP mà Go ROLLBACK (không scrub) còn Nest scrub nửa vời (đã scrub, không audit, phiên còn): `reason` có NUL, surrogate lẻ, làm bộ tuần tự Prisma ném, lồng sâu (độ sâu: Go 500 trước UPDATE, ID-034); cộng INSERT/COMMIT lỗi hạ tầng | QĐ3 (NB-052) | — |
| ID-025 | Policies (2c) | `role` khuyết ⇒ mọi quyền | `role` khuyết hay chuỗi ngoài enum ⇒ 500 ở bước Policies, không chạm Redis/DB ở bước đó (`ZADD` của RateLimit và `GET` của hai lượt JWT đã chạy trước) | QĐ3 (NB-050); chỉ đạt được khi có secret | — |
| ID-026 | thân JSON của mọi route Go phục vụ (2a) | charset `utf-16*`, `utf-32*`, `utf-7*` và `Content-Encoding: br` được giải mã rồi parse | 500 `Internal server error` | không có dependency stdlib cho brotli và iconv; FE luôn gửi JSON UTF-8 không nén | có client gửi các dạng này |
| ID-027 | cookie `XSRF-TOKEN` (logout và mọi route CSRF), cookie `refreshToken` (refresh) (2a) | cookie-parser đổi giá trị `j:<JSON>` thành giá trị JSON (falsy thì giữ chuỗi): `j:"x"` thành `x`, `j:[120]` qua CSRF với header `x`, `j:{}` làm refresh 500 (`jwt must be a string`) | giữ chuỗi `j:…` nguyên văn | kẻ tấn công phải tự đặt được cookie; FE không bao giờ tạo dạng này | — |
| ID-028 | access token (Verifier) và refresh token ký đúng secret mà claim thiếu hay sai kiểu (2a) | ghép `undefined`/`String(x)` vào key Redis (`session:undefined`…); access thiếu `sub` vẫn qua; `iat` không kiểm | refresh: `sid`/`sub` không phải chuỗi khác rỗng ⇒ 401 `Phiên đăng nhập đã bị thu hồi`, không chạm Redis; access: thiếu `sub` hay `iat` sai kiểu ⇒ 401 `Token không hợp lệ`; access: `role` không phải chuỗi (số, bool, mảng, object) ⇒ 401 `Token không hợp lệ` ở Verifier, mọi route Protected; A21 "lạ" = chuỗi ngoài enum (2c, §13.7 điểm 3) | chỉ dựng được khi có secret; không ghi key rác vào Redis dùng chung | — |
| ID-029 | dựng lại `perms:<role>` (2a: refresh; 2b: login, register; 2c: Policies) | `DEL`, `SADD`, `EXPIRE` ba lệnh rời | `MULTI … EXEC` | xoá race 403 giả do Go tự sinh (NB-049); nội dung và TTL giống | — |
| ID-030 | thứ tự `permissions` (2a) | thứ tự vật lý `role_permissions` | `ORDER BY rp.id` mỗi role, nối BFS | hết bất định; hôm nay trùng (AZ-C5) | Nest đổi cách nạp |
| ID-031 | register (2b) | audit `user.registered` ghi trên kết nối khác, trước `COMMIT` | ghi sau `COMMIT` | spec gốc §7.5 ② (tránh deadlock pool), NB-045 | — |
| ID-032 | echo `X-Correlation-ID` mọi route Go phục vụ (2a, đợt sửa cuối) | hai dòng rỗng (dòng rỗng cuối) ⇒ echo `", "` | net/http cắt OWS hai đầu ⇒ `","`; context và audit vẫn `", "` | RFC 9110 §5.5 (OWS không mang nghĩa), net/http luôn cắt | — |
| ID-033 | `refresh_token:<sid>` chứa ký tự ngoài ASCII, chỉ khi ghi Redis tay (2a, đợt sửa cuối) | `Buffer.from(s,'hex')` ép từng đơn vị UTF-16 về uint8 ⇒ có thể khớp | giải theo byte UTF-8 ⇒ không khớp (chặt hơn) | không đạt được qua API | — |
| ID-034 | thân request lồng sâu tới route có DTO (2b: login, register; về sau mọi route `@Body()` DTO); anonymize (2c): độ sâu `reason` theo định nghĩa M7 (§13.1), T_a = 2272 cố định, 500 trước UPDATE | 500 từ độ sâu phụ thuộc hình dạng và JIT (~1218–3692 tầng); anonymize: `RangeError` của bộ tuần tự Prisma sau UPDATE, ngưỡng theo hình và JIT | 500 khi độ sâu ≥ T cố định (ngưỡng lạnh nhỏ nhất đo bằng app offline), trước whitelist | Nest không tất định; chủ dự án chốt 2026-10-06 (§12.8); anonymize chốt 2026-10-12 (§13.7 điểm 2) | Nest đổi ValidationPipe/class-transformer |
| ID-035 | register (2b); mọi transaction Go về sau | quá `maxWait` ⇒ 500, kết nối vẫn `BEGIN` rồi trả pool không `ROLLBACK` (NB-056) | `Acquire` quá hạn ⇒ 500, không `BEGIN`; transaction lỗi luôn `ROLLBACK` trước khi trả kết nối | an toàn dữ liệu (NB-056), ngoại lệ QĐ3; chủ dự án chốt 2026-10-06 | Prisma sửa lỗi |
| ID-036 | anonymize (2c): `reason` mà lượt `Z()` của Prisma giải tagged `DateTime`/`Decimal`, hay `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi | `new Date(value)` (phụ thuộc `TZ` của tiến trình), `new Decimal(value)` (có dạng treo, NB-058), ép kiểu `Buffer.from`/`BigInt`/`String`; ghi `new_value` rồi 201, hay ném sau UPDATE, hay treo | 500 `Internal server error` trước UPDATE, ROLLBACK, không scrub, không Redis. Lệch status trong corpus: y10, y12, x08, x10 (Nest 201) | port 1:1 không làm được (treo, `TZ`); tiền lệ ID-034 (Nest không tất định ⇒ Go 500 tất định trước khi ghi); chỉ ADMIN cố tình gửi mới tới được (hay token ký đúng thiếu `role`, hay `role: ["ADMIN"]` khi cache ấm: NB-050); chủ dự án chốt 2026-10-12 (§13.7 điểm 5) | có client hợp lệ cần các tag này |

**Mở rộng dòng có sẵn** (sửa cột Phạm vi/Go của dòng cũ, ghi lát):
- **ID-001:** thêm "mọi response của route POST đã cắt (refresh, logout từ 2a; login, register 2b; anonymize 2c), kể cả lỗi và lỗi body-parser". POST không bao giờ ra 304, nên chỉ khác header `ETag`.
- **ID-005:** thêm key `rate_limit:<ip>:/api/v1/auth/*`, `tb:login:<ip>`, `login_attempts:ip:<ip>`, cột `audit_logs.ip_address` và `new_value.ip` (không XFF: Nest `::ffff:127.0.0.1`, Go `127.0.0.1`).
- **ID-006:** ghi rõ áp cho logout và anonymize (route Protected mới).
- **ID-008:** thêm route auth: Redis sập ⇒ cả hai 500, Nest sau khoảng vài chục giây (ioredis thử lại), Go nhanh hơn.

ID-020 (GET có thân) giữ nguyên: `jsbody` không chạy cho GET/HEAD (A16).

## 10. Kiểm chứng

POST không shadow được (A13). Lưới đỡ gồm corpus nền (V0) và bốn tầng V1–V4 của A13, từ rẻ tới đắt:

| Tầng | Nội dung | Chạy ở | Cổng |
|---|---|---|---|
| V0 | corpus sinh từ Node + test đơn vị/tích hợp (§10.1) | CI | PR lát |
| V1 | golden Nest **sống**: ca lỗi, ca không đổi trạng thái nghiệp vụ (§10.2) | CI (replay), local (chụp) | PR lát, PR cắt |
| V2 | golden app Nest **offline**: ca thành công và ca có tác dụng phụ, kèm vết lệnh Redis, Redis trước/sau, dòng audit (§10.2) | CI (replay), local (chụp) | PR lát, PR cắt |
| V3 | đối chứng `authdiff` (§10.4) | local | QĐ7: ≥ 100 cặp/route, mỗi biến thể ≥ 5, 0 diff |
| V4 | ma trận xuyên backend X (§10.5) | local, Nest sống | QĐ7: xanh 3 lần liên tiếp |

### 10.1 Corpus và test nền

Mọi corpus sinh bằng script trong `scripts/probe/` chạy Node v24.15.0 với `node_modules`/`dist` của repo Nest (không sửa repo đó), ghi `testdata/*.jsonl` có header "Sinh từ Node — KHÔNG sửa tay", test Go chạy trong `-short`.

| Corpus / test | Script / nơi | Khoá | Lát |
|---|---|---|---|
| body-parser + V8 | `p-jsbody.mjs` → `internal/platform/jsbody/testdata/v8-json.jsonl` | §5.3 | 2a |
| cookie-parser | `p-cookie.mjs` → `internal/platform/httpx/testdata/cookie-node.jsonl` | §5.2 | 2a |
| CSRF | `p-csrf.mjs` → `internal/platform/authn/testdata/csrf-node.jsonl` | §7.3, §7.4 | 2a |
| `jsonwebtoken.verify` | `p-jwt-verify.mjs` → `internal/platform/authn/testdata/jwt-verify.jsonl`. Không ghi token thô: mỗi ca ghi header và payload (JSON), nhãn khoá ký (secret CI access, refresh, hay khoá sai), cách làm hỏng (đổi alg, bỏ chữ ký, thêm đệm…) và sha256 của token Node đã verify; test Go dựng lại token từ các phần đó, kiểm sha256 rồi mới verify | §4.1 | 2a |
| ký trùng byte | test so `KyAccess`/`KyRefresh` với token `jsonwebtoken.sign` của cùng claims và đồng hồ (corpus trên) và với `testauth` | §4.1 | 2a |
| thứ tự `permissions` 3 role | integration `iam/rbac` trên fixture RBAC: thành viên, thứ tự, TTL 3600, `OBJECT ENCODING` = listpack, `MULTI` | §8.1 | 2a |
| vết race NB-031 | unit `platform/authn` với Redis giả có hook giữa các lệnh: bốn nhánh (a)–(d) của PT-C3; oracle là vết của app offline với cùng thứ tự xen kẽ (`p-auth-offline.mjs --dua`) | §5.4 | 2a |
| bất biến state | test: mốc phiên là số nguyên ms; score zset là ms; `refresh_token` 64 hex thường; token Go phát có `role` hợp lệ | §4.3, §8.3 | 2a |
| `maskPiiDeep` | `p-pii.mjs` → `internal/platform/audit/testdata/mask-node.jsonl` | §4.5 | 2b |
| DTO `msg[0]`, `isEmail` | `p-auth-dto.mjs` → `internal/platform/jsquery/testdata/auth-dto.jsonl` | §5.3 | 2b |
| bcrypt chéo | Node kiểm hash Go sinh (`$2b$`, cắt 72 byte), Go kiểm hash Node; dummy cost 12 | §6.1 | 2b |
| route↔guard | `p-route-guard.cjs` → `test/contract/testdata/nest-route-guards.json` + thứ tự `APP_GUARD` | §8.2 | 2c |
| hằng permission | `p-permissions.mjs` → `internal/platform/authz/testdata/permissions-node.json` (snapshot `@flash-sale/shared-types`) | §8.2, §13.1 M1 | 2c |
| `reason` của anonymize, độ sâu | `p-anonymize-ly-do.mjs` → `internal/iam/auth/testdata/ly-do-node.jsonl`; `--do-sau` → `do-sau-ly-do-node.jsonl` | §8.4, §13.1 M7 | 2c |
| oracle `CoQuyen` | `p-auth-offline.mjs --vet-policies` → `internal/iam/rbac/testdata/coquyen-nest.jsonl` | §8.2, §13.1 M2 | 2c |

### 10.2 Golden

**(a) Golden sống** (V1). Chụp bằng `scripts/capture-golden.sh` từ Nest `:8100`, cùng harness SP1. Chỉ ca **không đổi trạng thái nghiệp vụ** (KS2 M5 §2.7: chạy hai lần trùng byte). Tác dụng phụ chấp nhận được: `ZADD rate_limit`, `perms` bị dựng lại. Thêm vào harness:
- mục POST có `body` và `headers` (đã có), cho phép header `Cookie` mang giá trị **giả** (`refreshToken=abc`, cặp `XSRF-TOKEN` 64 ký tự cố định do requests.yaml khai). Chốt mới: header `Cookie` có dạng JWT thật (`eyJ`) bị từ chối như header `Authorization`.
- `auth: golden` cho logout (đăng nhập `user_049900` một lần mỗi lượt, logout cuối lượt, như SP1 §11.6). Không chụp sống logout **thành công** hay refresh thành công.
- mỗi mục một XFF `10.120.5.<n>`.

**(b) Golden offline** (V2; A2, A42, A43). Chụp bằng app Nest offline, golden ghi `"nguon": "probe:p-auth-offline"` (mẫu S40).

**App Nest offline** `scripts/probe/p-auth-offline.mjs` (mở rộng từ `nest-offline.cjs` và `auth-app-offline.mjs` của KS2):
- **Thật**, nạp từ `backend/dist` và `node_modules`: `AuthController`, `AuthService`, `CsrfService`, `AuditService`, `AuthzService` (**không** gọi `onModuleInit`), `UserAnonymizationService` (2c), 5 `APP_GUARD` theo thứ tự ADR-001, `PoliciesGuard` (2c), `ValidationPipe` như `main.ts:62-68`, `HttpExceptionFilter`, `TransformInterceptor`, middleware `CorrelationId`/`DrainTracker`/`HttpMetrics` `forRoutes('*')`, `enableCors`, `apiHelmet`, `cookieParser`, `trust proxy 1`, `setGlobalPrefix('api/v1')`, body-parser mặc định của Nest. `JwtModule` dùng secret CI (env của probe). Không cron, không consumer, không Swagger.
- **Prisma:** `PrismaService` thật trên **database test** tạo bằng `test/testdb` (schema `db/schema.sql` + seed `test/testdb/seed/rbac.sql`, `test/testdb/seed/auth-seed.sql`; §10.7, §18 mục 1). Không bao giờ trỏ vào DB dev. `PrismaService` dựng với `NODE_ENV: 'production'` (`main()` của `scripts/probe/p-auth-offline.mjs`, chỉ để tắt log query), nên interactive transaction của register trong app offline dùng mặc định Prisma (`timeout` 5 s, `maxWait` 2 s), không phải 300 s/10 s của Nest dev (`core/database/prisma.service.ts:20-31`; số đo ở §12.3). Request thường xong trong khoảng 150 ms nên golden và authdiff không lộ khác biệt này. `ConfigService` giả trả `BCRYPT_ROUNDS` = 10 (`configGia` của probe; 2b đọc `PROBE_BCRYPT_ROUNDS`, §12.5.3).
- **Redis:** ioredis thật vào Redis dev **DB 15** (A27). Client được bọc để ghi vết mọi lệnh (tên, tham số, kết quả), kể cả lệnh trong pipeline. `FLUSHDB` đầu mỗi mục, sau khi kiểm client ở DB 15.
- **Đồng hồ và ngẫu nhiên:** thay `Date` toàn cục (`Date.now()` và `new Date()` không tham số, để Prisma ghi `created_at`/`updated_at` theo đồng hồ ảo); `crypto.randomUUID` lấy từ hàng đợi (sid); `crypto.randomBytes(32)` lấy từ hàng đợi (XSRF). Mọi request gửi `X-Correlation-ID`, nên `randomUUID` chỉ cấp `sid`.
- **Bốn chế độ:**
  - `--chup <file>`: chạy các bước dựng (`truoc`), rồi request đích; in JSON một dòng.
  - `--kiem`: kiểm độ trung thực: replay mọi golden **sống** của route auth qua app offline, phải ra đúng status, header không volatile và thân. Mỗi route cần ≥ 3 golden sống. `capture-golden.sh` chạy `--kiem` trước khi ghi golden offline nào.
  - `--phuc-vu <cổng>`: server HTTP cho authdiff (§10.4), kèm cổng điều khiển riêng (`/__dieu-khien/dong-ho`, `/hang-doi`, `/xoa`) chỉ nghe `127.0.0.1`.
  - `--dua`: chạy hai refresh với thứ tự xen kẽ chỉ định, in vết (oracle cho test race).

**Định dạng mục offline** (trường mới, đọc strict như SP1):

| Trường | Ý nghĩa |
|---|---|
| `probe: auth-offline` | nguồn |
| `dongHo` | mốc ms của đồng hồ ảo lúc gửi request đích; mỗi bước `truoc` có thể `tienDongHo` |
| `hangDoi` | `{uuid: […], hex32: […]}` cấp cho request đích |
| `truoc` | danh sách bước dựng chạy trên app offline: `login` (2a: Nest phát phiên), `refresh`, `logout`, `redisSet` / `redisDel` (ghi hay xoá thẳng một key, như dựng phiên ma hay xoá `perms:USER`), `xoaUser <id>`, `tienDongHo <ms>` |
| `token` | thay cho cookie/Bearer thật: `{noi: cookie\|bearer, loai: access\|refresh, sub, role?, sid, iat, exp, tokenType, ky: access\|refresh\|khac, alg}`; replay ký lại bằng `testauth` với secret CI, và **kiểm sha256 trùng** giá trị Nest đã dùng (ghi lúc chụp) trước khi gửi |

Golden ghi thêm: `redisTruoc` (dump sau các bước dựng), `dbTruoc` (thao tác DB của bước dựng, chỉ `xoaUser`), `vetRedis` (lệnh của request đích), `redisSau`, `audit` (dòng có `correlation_id` của request đích; anonymize ghi `correlation_id` NULL nên tìm theo `(action, entity_id)`, §13.2). Token trong response và `Set-Cookie` ghi dạng `{header, payload, sha256}` (A42); XSRF ghi `{hex64, sha256}`.

**Replay trên CI** (`cmd/api/golden_auth_test.go`, skip ở `-short`): dựng DB test từ schema + `auth-seed.sql` + `dbTruoc`, nạp `redisTruoc` vào Redis DB 15 (service `redis:7` của CI), dựng `buildRouter` với `Now`, `SinhSID`, `SinhHex32` lấy từ golden, gửi request, rồi so: status; header không volatile; thân (cấu trúc + lá tuyệt đối, token so theo biểu diễn); `Set-Cookie` theo §10.3; `vetRedis` (hook go-redis); `redisSau`; `audit` (chờ ≤ 2 s). Mục nào Go cố ý khác (ID) thì khai trong `lechCoChuY` với kỳ vọng lệch, như SP1.

**Golden do 2a.0 thêm cho route Go đã cắt** (probe `authn-blocklist`): `authn-401-blocklisted` và `authn-401-session-rong` (§11.1).

### 10.3 Chuẩn hoá

Áp cho golden offline, authdiff và X (KS2 M5 §3.3):
- **Status, thân:** tuyệt đối. Thân so có cấu trúc, lá tuyệt đối, đúng kiểu (D12); thêm so byte khi thân không chứa ký tự mà ID-009 escape.
- **Token:** header đúng byte; thứ tự key payload; `sub`/`role`/`tokenType`/`sid`; `exp − iat`; `sid` khớp UUID v4. Golden và authdiff (đồng hồ ảo, bộ sinh cố định) so **trùng byte** (sha256). X so bằng oracle: ký lại bằng secret dev từ `.env` rồi so trùng byte.
- **`Set-Cookie`:** đúng thứ tự dòng; mỗi dòng gồm tên, dạng giá trị (`jwt:refresh`/`hex64`/rỗng) và danh sách thuộc tính đúng thứ tự cookie@0.7.2. Golden và authdiff so `Expires` tuyệt đối; X so `Expires − Date = Max-Age` (dung sai ±1 s).
- **Header:** bỏ `Date`, `Connection`, `Keep-Alive`, `Content-Length` (thân đã so); `ETag` có ở Nest, vắng ở Go (ID-001); `X-Correlation-ID` bằng giá trị gửi đi hoặc vắng (lỗi body-parser); `X-RateLimit-*` tuyệt đối khi mỗi lượt dùng XFF mới, `-Reset` so với đồng hồ.
- **Vết lệnh Redis:** chỉ lệnh của request đích; bỏ lệnh mức kết nối (`HELLO`, `CLIENT`, `SELECT`, `PING`); tên lệnh và từ khoá tuỳ chọn (`EX`, `NX`) không phân biệt hoa thường; số so theo giá trị; bỏ `MULTI`/`EXEC` quanh dựng lại `perms` (ID-029); member `rate_limit` so phần `<ms>-`, bỏ 6 ký tự ngẫu nhiên.
- **Dump Redis:** mọi key của DB 15 (golden, authdiff) hay key của tài khoản và sid đang thử (X): kiểu, giá trị (set theo thứ tự `SMEMBERS`, zset theo score), TTL dung sai ±3 s (Redis đếm TTL theo đồng hồ thật). `session` so 5 key đúng thứ tự, số nguyên ms; `refresh_token` = sha256 của cookie.
- **Audit:** so mọi cột trừ `id`. Golden, authdiff: `created_at` tuyệt đối (đồng hồ ảo). X: trong khoảng thời gian của bước. Anonymize tìm dòng audit theo `(action, entity_id)` vì `correlation_id` NULL (§13.4).
- **DB** (2b, 2c): dump dòng chạm tới của `iam.users` (theo email hay id) và `platform.audit_logs` (theo `correlation_id`; anonymize theo `(action, entity_id)`). Anonymize dump dòng `iam.users` của nạn nhân theo id, có `phone`, `avatar` (`authdiff.DocUserTheoID`, §13.4.4). Hash mật khẩu so dạng `$2b$<cost>$` + kiểm bcrypt với mật khẩu thử, không so byte (salt ngẫu nhiên).

### 10.4 authdiff (V3; A44)

**Vị trí:** thư viện `test/shadow/authdiff` (kịch bản, chuẩn hoá, so sánh, báo cáo) + test `cmd/api/authdiff_test.go` (cần `buildRouter`), bật bằng `RUN_AUTHDIFF=1`, skip báo to khi tắt. Không chạy trên CI (cần Node và `dist`).

**Cách chạy một cặp:**
1. Tạo hai database test (`test/testdb`): `N` và `G`, cùng schema + `auth-seed.sql`; đặt mật khẩu của tài khoản thử bằng hash sinh lúc chạy (§10.7).
2. **Lượt N:** `FLUSHDB` Redis 15; app Nest offline `--phuc-vu` trên DB `N`; chạy mọi bước của kịch bản vào app; sau mỗi bước ghi response và dump Redis + dòng audit/DB của bước.
3. **Lượt G:** `FLUSHDB` Redis 15; `buildRouter` trên DB `G`; chạy cùng kịch bản. Bước nào gọi route **chưa cắt** ở lát đang xét (2a: login) thì gửi vào app Nest offline trỏ DB `G` và Redis 15, đúng phân công sau cắt.
4. Hai lượt dùng cùng đồng hồ ảo, cùng hàng đợi uuid/hex, cùng `X-Correlation-ID`, cùng XFF. So từng bước theo §10.3. Một **cặp** = một lần route đích chạy ở N và ở G với kết quả so được.

**Kịch bản** là dữ liệu Go, mỗi kịch bản khai route đích và biến thể. Mỗi cặp dùng một tài khoản và một XFF riêng, đồng hồ bắt đầu ở mốc khác nhau (đổi vị trí so với ranh giới giây). Biến thể tối thiểu của 2a ở §11.5. Báo cáo: bảng `route × biến thể × số cặp × diff`, exit khác 0 khi có diff hay thiếu ngưỡng. PR cắt dán bảng này.

Race (NB-031) **không** nằm trong authdiff: kết quả phụ thuộc thời điểm, khoá bằng test interleaving (§10.1).

### 10.5 Ma trận xuyên backend (V4; A45)

`cmd/api/auth_xuyen_backend_test.go`, bật bằng `RUN_CROSS_BACKEND=1` (CI không bật). N = Nest sống `:8100`; G = `buildRouter` trong tiến trình, dùng `.env` (secret khớp Nest, DB và Redis dev). Đồng hồ thật. GET ở Go: `GET /api/v1/products/<id seed 5b1b…>` (Protected). GET ở Nest: `GET /api/v1/notifications/unread-count` (cần JWT, ở lại Nest tới SP6). Mọi lượt phát cách nhau ≥ 1,1 s trừ X4. `t.Cleanup` luôn logout (hoặc dùng lại token để kích thu hồi nếu logout bị chặn) rồi kiểm `ZCARD user_sessions:<uid> = 0` và không còn `session:`/`refresh_token:` của sid đã tạo.

| Mã | Kịch bản | Kỳ vọng | Lát |
|---|---|---|---|
| X1 | login@N → GET@G (A0) → refresh@G (R0) → GET@N (A1) → GET@G (A0 cũ) → logout@G (A1, XSRF của refresh@G) → GET@N (A1) → refresh@N (R1) | 201, 200, 201 (cùng sid, giữ `createdAt`/`lastAuthAt`, TTL 604800, `refresh_token` = sha256(R1), audit `user.token.refreshed`), 200, 200, 201, 401 `Phiên…`, 401 `Phiên…` + audit `missing_session` | 2a |
| X2 | đảo vai N↔G của X1 (login@G …) | như X1 | 2b |
| X3 | login@N → refresh@G (R0→R1) → refresh@N (R0); và biến thể login@N → refresh@N (R0→R1) → refresh@G (R0) | 401 `Refresh token không hợp lệ`, phiên bị xoá, blocklist 900; GET bằng A1 ở bên kia ⇒ 401 `Phiên…` | 2a |
| X4 | login@N rồi refresh@G **trong cùng giây** `iat` (thử lại tới khi cùng giây) | cookie và access mới **trùng byte** cái cũ; `refresh_token` giữ hash cũ | 2a |
| X5 | 3 login@N + 3 login@G cùng tài khoản | `ZCARD` = 5; phiên score nhỏ nhất bị xoá, blocklist 900 | 2b |
| X6 | XSRF do N phát (login@N) ⇒ logout@G; XSRF do G phát (refresh@G) ⇒ logout@N | 201 cả hai (CSRF không trạng thái) | 2a |
| X7 | `DEL perms:USER` → refresh@G (Go dựng lại) → login@N; rồi `DEL perms:USER` → login@N (Nest dựng lại) → refresh@G | hai mảng `permissions` trùng thứ tự; `TYPE`/`OBJECT ENCODING`/TTL như nhau | 2a |
| X8 | tài khoản dải khoá: 4 lần sai xen kẽ N/G, lần sai thứ 5, rồi login **đúng** mật khẩu ở G | lần cuối 401 `Tài khoản bị tạm khóa…`; `login_attempts:email` = 5, TTL tính từ lần sai đầu | 2b |

X7 là chỗ duy nhất test ghi thẳng Redis dev (`DEL perms:USER`): key dựng lại được, nội dung không đổi, và Nest tự `DEL`+`SADD` ở mỗi 403 policy. Test kiểm nội dung sau khi dựng bằng 22 phần tử như §8.1.

Hai refresh đồng thời (thông điệp blocklist) **không** nằm trong ma trận (§10.4).

### 10.6 Cổng QĐ7 cho từng PR cắt (A7)

| Route | authdiff | Ma trận X (3 lần liên tiếp) | Golden CI |
|---|---|---|---|
| refresh (2a) | ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff | X1, X3, X4, X6, X7 | V1 + V2 xanh |
| logout (2a) | như trên | X1, X3, X4, X6, X7 | như trên |
| login (2b) | như trên | X1–X8 | như trên |
| register (2b) | như trên (cả hai bên trên DB test) | X1–X8 | như trên |
| anonymize (2c) | như trên | X1–X8 (hồi quy) | như trên |

Ở 2a, X2, X5, X8 chưa chạy được vì cần login ở Go. QĐ7 vì vậy áp **tập con khả thi** cho hai route 2a, và đủ X1–X8 từ 2b. Đây là cách đọc QĐ7 của controller (§17).

### 10.7 Tài khoản, XFF và ghi trên dev (A14)

| Dải | Dùng cho | Ghi chú |
|---|---|---|
| `user_049900` | golden sống `auth: golden` | giữ S18 |
| `user_049901…049920` | trafficgen SP1 | giữ |
| `user_049941…049970` | authdiff | chỉ là **dòng seed trong DB test** (`auth-seed.sql`, id `5b2c0000-0000-7000-8000-0000000499NN`), không chạm tài khoản dev |
| `user_049971…049980` | X8 (khoá email 15 phút) | xoay vòng, mỗi lượt một tài khoản |
| `user_049981…049990` | X1–X7 | mỗi X một tài khoản |
| `user_049991…049999` | dự trữ | |

- Mật khẩu tài khoản dev đọc từ `SEED_USER_PASSWORD` trong `.env` (gitignore). Tài khoản trong DB test có mật khẩu sinh ngẫu nhiên mỗi lượt, hash lúc chạy; không hash hay mật khẩu nào vào repo.
- `auth-seed.sql` (idempotent, chỉ cho DB test): tài khoản authdiff (USER), `sp2-seller@flashsale.test` (SELLER), `sp2-admin@flashsale.test` (ADMIN, id `5b2c0000-0000-7000-8000-000000000a01`), nạn nhân anonymize (2c thêm `sp2-anon-001…120@flashsale.test`, `sp2-admin-2` và dòng trùng email, §13.4.3; hôm nay chưa có), cột `password` để giá trị giữ chỗ không phải bcrypt cho tới khi harness đặt. Fixture RBAC đi kèm (A50). `docUser` của probe và `authdiff.DocUser` hôm nay chưa đọc `phone`, `avatar`; 2c thêm (§13.4.3, §13.4.4).
- XFF: golden sống `10.120.5.<n>`; X `10.120.9.<n>`; authdiff `10.121.<a>.<b>` (chỉ trong môi trường offline).
- **Ghi trên dev được phép:** request API thật vào Nest `:8100` và Go trong tiến trình (golden sống, X); `DEL perms:USER` của X7; mọi thao tác trên Redis **DB 15** và database test. Không ghi gì khác vào DB dev hay Redis DB 0.

### 10.8 CI

- Job `unit` (`-short`): mọi corpus §10.1, router test (CSRF), test arch.
- Job `integration`: golden sống + golden offline replay (`cmd/api`), integration `iam/rbac`, `platform/audit`, `platform/authn` trên Postgres và `redis:7` của CI (DB 15). Secret là giá trị CI công khai trong `ci.yml`.
- `RUN_CROSS_BACKEND` và `RUN_AUTHDIFF` không bật trên CI; output local dán vào PR lát và PR cắt, như S34.

## 11. Lát 2a.0 và 2a (chi tiết, đủ để soạn plan)

**Điều kiện vào:**
1. Spec này được duyệt; master có KS2.
2. `.env` Go có `JWT_SECRET` và `JWT_REFRESH_SECRET` trùng Nest (A1, đã làm 2026-10-04; plan kiểm lại bằng độ dài + `sha256[:8]`, không in giá trị).
3. `dist` của Nest khớp `src` (build 2026-10-03 trở về sau), vì mọi probe offline nạp `dist`.
4. Redis dev có DB 15 trống hay chỉ chứa dữ liệu thử (plan kiểm `DBSIZE` trước lần `FLUSHDB` đầu tiên và dừng nếu thấy key lạ).

### 11.1 Lát 2a.0: message nhánh blocklist và phiên rỗng (A19)

PR nhỏ, merge **trước** phần còn lại của 2a, vì lệch đang sống ở `GET /api/v1/products` và `/products/{idOrSlug}` (mode go; KS2 PT-C4).

| Việc | Chi tiết |
|---|---|
| Sửa Go | `internal/platform/authn/middleware.go`: nhánh `sessionBlocklisted` trả 401 `Token / Phiên đăng nhập đã bị thu hồi`. `session.go`: `GET session:<sid>` ra chuỗi rỗng ⇒ `sessionMissing` (Nest `if (!session)`). Viết lại comment `middleware.go:83-95` theo bằng chứng sống |
| Probe | `scripts/probe/p-authn-blocklist.mjs`: app Nest tối giản (mẫu `p-health-down.mjs`) với `JwtAuthGuard` thật của `dist`, Redis giả (Map, đủ cho hai lệnh `GET` của guard; probe nhỏ này không phải app offline của A43), một controller giả ở `GET /api/v1/products/:idOrSlug`. Chụp hai ca: phiên + blocklist; phiên = `""` |
| Golden | `authn-401-blocklisted`, `authn-401-session-rong` (`probe: authn-blocklist`, `"nguon": "probe:p-authn-blocklist"`). Trường `auth` thêm hai giá trị: `golden-blocklist` (replay ghi phiên + `blocklist:sid`) và `golden-phien-rong` (replay ghi `session:<sid>` = `""`). Ghi chú golden trích bằng chứng sống KS2 (L5, PT-C4) |
| Test | `test/integration/authn_session_test.go:153-185` đọc message từ golden thay vì khoá `"Unauthorized"` |
| Tài liệu | Sửa ghi chú "không thể xảy ra" ở `test/golden/requests.yaml:139-160` và `request.note` của `authn-401-session-revoked.json`. **Gỡ mật khẩu seed** khỏi hai file này (A31): ghi chú, và thân ba mục `validation-*` của `requests.yaml` (đổi sang mật khẩu giả cùng dạng, chụp lại ba golden đó; response không phụ thuộc giá trị mật khẩu). Ghi R-34 đã đóng |

**DoD 2a.0:** CI xanh; golden replay của hai mục mới xanh trên router thật; `grep` cả repo không còn chuỗi `"Unauthorized"` làm message 401 của authn; `requests.yaml` và golden không còn mật khẩu seed.

### 11.2 Nền của 2a

| # | Package | Việc |
|---|---|---|
| N1 | `platform/config` | từ chối `JWT_SECRET`/`JWT_REFRESH_SECRET` < 32 byte khi `NODE_ENV=production` (A31); test |
| N2 | `cmd/api`, `platform/{authn,ratelimit}` | tiêm đồng hồ và bộ sinh (A34): `routerDeps.Now`, `SinhSID`, `SinhHex32`; `authn.NewVerifier(cfg, rdb, now)` dùng `jwt.WithTimeFunc`; `ratelimit.New`/`NewTokenBucket` nhận `now` (nil ⇒ `clock.NowUTC`). Luật 7 (chỉ `clock` gọi `time.Now`) giữ nguyên |
| N3 | `platform/httpx` | `cookie.go` (§5.2) + corpus; `WriteCreatedKhongData`; `ChuoiHeaderNode` |
| N4 | `platform/jsbody` | §5.3 đủ, gồm corpus V8 (A5); mount ở `buildMux`: `r.Use(d.Obs.Middleware(), jsbody.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.RoutePath, chimw.GetHead)` |
| N5 | `platform/authn` | `token.go` (ký, `DocRefresh` + corpus); `phien.go` (`SessionMeta`, `PhatHanh`, `DocPhien`, `LayVaXoaRefresh`, `ThuHoi`, `DangXuat`, đuổi phiên) đúng vết §4.3; `User.Exp`; `csrf.go` viết lại (§7.3) + `PhatCSRF`/`XoaCSRF` + corpus |
| N6 | `platform/ratelimit` | `Limiter.Voi(max, window)` (§6.4) |
| N7 | `platform/guard` | `PublicRL(max, window)`; `ProtectedCSRF(bước…)` = `DecodePathParams → JWT → RateLimit → CSRF → bước`; `JWTLai()` chạy lại Verifier (A35). Comment đầu package cập nhật thứ tự ADR-001 |
| N8 | `platform/audit` | §4.5 (A36); `Cho(ctx)` đăng ký qua `routerDeps.ChoPha2` |
| N9 | `platform/redis` | `Keys.Perms(role)` |
| N10 | `iam/rbac` | `QuyenCuaRole` (§8.1) + sqlc `rbac.sql` + integration thứ tự 3 role |
| N11 | `sqlc.yaml`, `test/arch`, ADR-004 | §3.4 |

### 11.3 Module `iam/auth` (2a)

```go
// internal/iam/auth/module.go
func (m *Module) Mount(r chi.Router) {
	r.With(m.g.PublicRL(20, time.Minute)).Post("/auth/refresh", m.h.refresh)
	r.With(m.g.ProtectedCSRF(guard.JWTLai())).Post("/auth/logout", m.h.logout)
}
```

- `Deps{Pool, Redis, Guards guard.Set, Audit *audit.Bo, Quyen *rbac.Module, Cfg, Now, SinhSID, SinhHex32, Logger}`. `New` tự gọi `iamdb.New(d.Pool)`. Phụ thuộc `rbac` khai bằng interface nhỏ ở phía dùng (`quyen interface{ QuyenCuaRole(ctx, role string) ([]string, error) }`).
- `handler.go` chỉ làm HTTP: đọc cookie, gọi service, ghi cookie và envelope. Lỗi đi qua `httpx.Fail` với sentinel + `UserMessager` mang chuỗi đã chụp.
- `service.go`: `LamMoi(ctx, cookie)`, `DangXuat(ctx, user)`; chạy dưới `context.WithoutCancel` (A37). Mỗi lần phát phiên log info `auth.phat_phien` với `sid`, `userId`, `correlationId` (A47); không log token, cookie hay thân.
- `store.go`: `UserTheoID` (§4.4).
- `cmd/api/wire_iam.go`: `mountIAM(r, d, g)` dựng `audit.New`, `rbac.New`, `auth.New` rồi `Mount`; gọi từ `buildMux` sau `mountSearch`.
- `.env.example`: thêm `SEED_USER_PASSWORD=` (cho X), bỏ `SMOKE_USER_*` cùng lúc xoá test cũ.

### 11.4 Proxy và `routes.yaml`

- `internal/proxy` (A46): `Reload`/`parseRules` từ chối rule `mode: shadow` có method khác GET, kèm test. Chốt runtime ở `proxy.go:334` giữ nguyên.
- PR lát **không** thêm rule auth nào: mọi route auth vẫn rơi vào `*` ⇒ nest.
- PR cắt thêm đúng một dòng, đứng trước `*`:

```yaml
- match: "POST /api/v1/auth/refresh"
  mode: go
```

OPTIONS của path này vẫn đi Nest (ID-004); HEAD/GET đi Nest (404 ở cả hai).

### 11.5 Kiểm chứng của lát 2a

**Golden sống** (V1), id tiền tố `auth-`:

| Route | Mục |
|---|---|
| refresh | không cookie; `refreshToken=`; `refreshToken=""`; cookie trùng tên mà cái đầu rỗng; tên `RefreshToken`; cookie rác (500); `refreshToken=j:{}` (500); thân `{`, `null`, `"abc"`, `{"a":1} x` (400, không `X-Correlation-ID`); thân 110 kB (500); `charset=latin1` (500); gzip hỏng (500); gzip hợp lệ, BOM, `text/plain` (đều 401 `Không có refresh token`) |
| logout | không token; Bearer rác; thân `{` không token (400); Bearer rác + thân `{` (400); `auth: golden` + thiếu CSRF, cookie khác header, chỉ header, cặp `%61%62%63` (403) |
| chung | `POST /api/v1/khong-ton-tai` thân `{` (400) và `{}` (404); `DELETE /api/v1/auth/logout` (404) |

**Golden offline** (V2), id tiền tố `auth-off-`:

| Route | Mục |
|---|---|
| refresh | ok (khác giây); ok cùng giây (trùng byte); dùng lại (401 + thu hồi); sau logout (401 `missing_session`, blocklist ghi đè 900); user bị xoá; HS512 `tokenType=access` (401); thiếu `sid` (ID-028, `lechCoChuY`); đuổi phiên (zset 6 sid); `perms:USER` vắng (dựng lại; vết bỏ `MULTI`/`EXEC`); role SELLER và ADMIN (thứ tự 34 và 62 quyền); 429; phiên JSON hỏng, phiên là `5`, `createdAt` là chuỗi (A38); `refresh_token` hex chữ hoa (khớp như Nest) |
| logout | ok (blocklist 900); token cũ 600 s (TTL 300); phiên ma (401 `Token / Phiên…`); lần hai (401); 429; token không `exp` (201, không ghi blocklist); cặp CSRF tự sinh `x` (201); cookie `j:"x"` (ID-027, `lechCoChuY`) |
| production | refresh ok và logout ok với `NODE_ENV=production` ở app offline và `cfg.Env = production` ở Go: khoá vị trí `Secure` trong `Set-Cookie` (chưa từng probe sống, KS2 M1 §13) |

**authdiff** (V3), biến thể tối thiểu; mỗi biến thể ≥ 5 cặp, mỗi route ≥ 100 cặp:

| Route | Biến thể |
|---|---|
| refresh | ok khác giây; ok cùng giây; không cookie; cookie rỗng; cookie rác; access làm cookie (500); hết hạn (500); `tokenType` sai (401); dùng lại; sau logout; user bị xoá; đuổi phiên; `perms` vắng; SELLER; ADMIN; thân `{`; thân 110 kB; gzip hợp lệ; 429 |
| logout | ok; token cũ; không token; Bearer rác; refresh token làm Bearer; lần hai; phiên ma; thiếu CSRF; cookie khác header; chỉ header; `%61%62%63`; hai header `X-XSRF-TOKEN`; cặp tự sinh; thân `{`; 429; token không `exp` |

Bước login trong mọi kịch bản 2a chạy trên app Nest offline ở cả hai lượt (A44).

**Ma trận X** (V4): X1, X3, X4, X6, X7, xanh 3 lần liên tiếp trên đầu nhánh, dán output vào PR lát.

### 11.6 Thứ tự cắt, quan sát, rollback (A15, A47)

1. **PR cắt refresh:** dòng `routes.yaml` + dòng `docs/cutover-log.md` (với route POST, cột `match` ghi số cặp authdiff, cột `diff` ghi diff authdiff, ghi chú ghi "X1,X3,X4,X6,X7 ×3"); bảng authdiff và output X chạy trên đầu master; `kill -HUP` proxy sau merge.
2. **Quan sát sau cắt** (24 giờ trên dev): log `auth.phat_phien` của Go; `test/shadow/kiemphien` (mới, `package main`, **chỉ đọc**, Redis dev DB 0): `SCAN` `session:*` (JSON 5 key đúng thứ tự, ba mốc số nguyên ms), `refresh_token:*` (64 hex thường), `user_sessions:*` (score ≥ 10^12); exit 1 khi có vi phạm. Chạy ngay sau cắt và trước PR cắt kế.
3. **PR cắt logout:** cùng quy trình, sau khi refresh đã chạy ổn.
4. **Rollback:** revert đúng dòng `routes.yaml` + `kill -HUP`. State **không** hoàn tác: phiên Go tạo sống 7 ngày, blocklist ≤ 15 phút, audit vĩnh viễn, cookie trình duyệt 7 ngày. Vì state tương thích byte (§4), Nest đọc tiếp được. Thuộc tính cookie sai (`Path`, `SameSite`) sẽ để lại cookie trùng tên 7 ngày, nên golden khoá thuộc tính đúng y trước khi cắt (KS2 M5 §4.3). Nếu Go từng ghi state hỏng: lấy danh sách `sid` từ log, thu hồi bằng lệnh `kiemphien -thu-hoi` (đúng chuỗi lệnh `revokeSession`); lệnh này ghi Redis dev nên chỉ chạy khi chủ dự án duyệt lúc sự cố (§0 luật 2).

### 11.7 Trình tự task gợi ý và DoD

Thứ tự gợi ý cho plan 2a (2a.0 là plan và PR riêng):
1. N1, N2 (config, đồng hồ, bộ sinh).
2. N3 cookie + corpus.
3. N4 `jsbody` + corpus V8 + mount; golden sống body-parser.
4. N5 phần ký/verify + corpus `jsonwebtoken`; `testauth.MintRefresh`.
5. N5 phần phiên + test vết, bất biến, race (a)–(d).
6. N5 CSRF + corpus; N6, N7; router test CSRF (§3.4).
7. N8 audit; N9, N10 `rbac` + fixture RBAC (A50).
8. N11 + module `iam/auth` (refresh, logout) + `wire_iam.go`.
9. App offline `p-auth-offline.mjs` (`--chup`, `--kiem`, `--phuc-vu`, `--dua`) + `auth-seed.sql` + harness golden mới + golden offline + replay CI.
10. authdiff (thư viện + test `cmd/api`).
11. Ma trận X (thay test cũ), `kiemphien`.
12. Proxy `Reload`; dòng NB/ID (§9) cho 2a; spec gốc (§16); memory tiến độ.

**DoD PR lát 2a:**
1. CI xanh 3 job; golden sống và offline của refresh, logout xanh; corpus §10.1 (phần 2a) xanh.
2. Mọi luật `test/arch` xanh với module và cạnh mới; router test CSRF xanh.
3. authdiff trên đầu nhánh: refresh và logout mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff; bảng dán vào PR.
4. X1, X3, X4, X6, X7 xanh 3 lần liên tiếp; output dán vào PR.
5. Dòng NB-031…NB-038, NB-047, NB-048, NB-051 và ID-023, ID-026…ID-030 cùng các mở rộng ID-001, ID-005, ID-006, ID-008 đã thêm, mỗi dòng có test khoá.
6. `kiemphien` chạy sạch trên dev trước khi mở PR.
7. Không file nào trong PR chứa secret, token, cookie hay hash thật (quét như KS2).

**DoD mỗi PR cắt** (refresh, rồi logout): cổng §10.6 chạy lại trên đầu master; dòng `cutover-log`; `kiemphien` sạch sau cắt.

## 12. Lát 2b: login và register

Lát 2b port `POST /api/v1/auth/login` và `POST /api/v1/auth/register` sang Go, rồi cắt từng route theo thứ tự login → register (A15). Lát 2a đã merge (PR #26–#29) và hai route của nó đã ở mode `go` (PR #30 refresh, #31 logout). 2b dùng lại nguyên nền 2a: `platform/jsbody` (Value lười, §18 mục 11), `platform/audit`, `iam/rbac.QuyenCuaRole`, `authn.BoPhien.PhatHanh` (nhánh `sidCu` rỗng đã có sẵn cho 2b), cookie và CSRF của `httpx`/`authn`, `testredis.DB15`, app offline `p-auth-offline.mjs`, `test/shadow/authdiff`, ma trận X. Mục này thay §12 cũ và chỉ chi tiết hoá §5.6, §5.7, §6, §10 cho 2b. Không đổi QĐ1–QĐ7 hay dòng A nào. Chỗ cần mã mới hay chạm QĐ nằm ở §12.8.

**Nguồn.** Nest: đường dẫn tính từ `backend/src/` (như §0). KS2 M1 §3–§10, M4 §3.2–§3.4, §4, §6.2, M5 §2, §3.4, §5; bằng chứng thô `.superpowers/sdd/ks2/bang-chung/{dang-nhap,csrf-cookie-dto,kiem-chung}/`. Bài học 2a: ledger `.superpowers/sdd/2026-10-05-sp2a-token-refresh-logout/progress.md`, `docs/cutover-log.md` mục "Route auth POST", §18.

**"Node offline"** trong mục này là phép kiểm chạy lại lúc soạn addendum (2026-10-06), Node v24.15.0 trên `dist` và `node_modules` của repo Nest, không gọi `:8100`, không Redis (mục 9 dùng Redis giả trong bộ nhớ), không DB trừ mục 9 (một database test tạm `schema_selftest_<12 hex>` dựng như `p-auth-offline.mjs`, xoá sau khi đo). Kịch bản nằm ở scratchpad của phiên soạn, không vào repo; plan dựng lại thành probe chính thức. Đã kiểm:
1. `ValidationPipe` 11.1.19 thật trên `LoginDto`/`RegisterDto` của `dist`: thân mảng, `constructor`/`prototype`/`__proto__`/`toString`, key có surrogate lẻ, thứ tự key số (kể cả `4294967295`), email surrogate kèm lỗi khác, `name` các kiểu (§12.1 M5).
2. `isEmail` 13.15.35: điều kiện ném `URIError`, `"@x.com`, TLD có `©`, `ſ`, fullwidth, `xn-…` (§12.1 M5).
3. Ngưỡng `RangeError` khi thân lồng sâu, qua `ValidationPipe` trần và qua một app NestFactory tối giản (Express + body-parser + `ValidationPipe`) gửi HTTP thật (§12.8 mục 1).
4. `bcrypt` 6.0.0: `genSaltSync(10.5)`, `(10.9)` ⇒ cost 10, `(14.9)` ⇒ cost 14; `compare` với hash rỗng, `__anonymized__`, giữ chỗ ⇒ `false` trong 0 ms, không ném; hash của mật khẩu 100 ký tự khớp 72 ký tự đầu, không khớp 71.
5. `maskPiiDeep` của `dist` trên email thường, có nháy kép, unicode, nhiều `@`, ký tự ngoài BMP (§12.1 M6).
6. `parseInt` trên giá trị `login_attempts` lạ (§12.1 M8).
7. `pg-protocol` `serialize.bind` (pg của `@prisma/adapter-pg`) với chuỗi có surrogate lẻ: byte gửi đi là `EF BF BD` (U+FFFD). Chưa đi qua engine Prisma; plan xác nhận bằng golden offline (§12.5.3).
8. Express của Nest với `trust proxy 1`: XFF có byte `E9` ⇒ `req.ip` kết thúc bằng U+00E9, ghi ra UTF-8 là `C3 A9` (§12.1 M2).
9. Prisma 7.8.0 + `@prisma/adapter-pg` 7.8.0 với `PrismaService`, `AuthController`, `AuthService`, `AuditService`, `AuthzService` thật của `dist`, `ValidationPipe` như `main.ts`, `HttpExceptionFilter`, `TransformInterceptor`: thời hạn interactive transaction của register ở cấu hình production và dev, năm ca (§12.3).

**Quy ước an toàn** (bài học Task 10 lát 2a). Addendum, plan, golden, corpus và báo cáo không chứa chuỗi khớp regex hash bcrypt `\$2[aby]\$[0-9]{2}\$` hay JWT `eyJ…`. Hash biểu diễn dạng `{phienBan, cost, khopMatKhauThu}`. Mật khẩu trong thân golden và kịch bản là dấu thay `«matkhau»`.

**Sửa mô tả theo bằng chứng** (không đổi QĐ hay A; đã áp vào các mục gốc khi sửa theo review 1 của addendum, danh sách giữ làm vết):
1. §6.3: Joi của `THROTTLER_LOGIN_RATE` là `min(0.001)`, không phải `0.01` (`config/env.validation.ts:104`); `THROTTLER_LOGIN_CAP` `min(1)` (`:103`). Hai bucket search/suggest/popular mới là `0.01` (`:95-102`).
2. §5.3 dòng `IsEmail` (và bảng lỗi §5.6, §5.7): email có surrogate lẻ ra 500 chỉ khi chuỗi ≤ 254 đơn vị UTF-16, và nếu surrogate nằm ở domain thì chỉ khi phần user ≤ 64 byte. Có lỗi whitelist hay field khác sai vẫn ra 500 (Node offline; §12.1 M5).
3. §10.2(b): seed ở `test/testdb/seed/` (§18 mục 1); app offline trả `BCRYPT_ROUNDS` = 10 qua `ConfigService` giả (`configGia` của `scripts/probe/p-auth-offline.mjs`), và dựng `PrismaService` với `NODE_ENV: 'production'` (`main()` của probe, chỉ để tắt log query). Vì vậy transaction tương tác của register trong app offline chạy với mặc định Prisma (timeout 5 s, maxWait 2 s), không phải 5 phút/10 s của Nest dev (`core/database/prisma.service.ts:20-31`).
4. §4.3: khối LOGIN thêm các vết lỗi, khối REGISTER thay "xem §12" và có các ca thời hạn tx; §12.2, §12.3 trỏ về đó.
5. §14 dòng "`name` chứa surrogate lẻ": đã xác minh ở tầng pg (mục 7 trên) ⇒ DB nhận U+FFFD; golden offline `auth-off-register-ten-surrogate` khoá đầu-cuối.
6. §14 dòng "JSON lồng rất sâu": ngưỡng phụ thuộc trạng thái JIT ⇒ §12.8 mục 1 (ID-034).
7. §14 thêm dòng rò kết nối của Prisma khi bỏ tx vì `maxWait` (Node offline mục 9).

**Điều kiện vào:**
1. Addendum này đã ghép vào spec trên `sp2b-spec`; master có PR #31 (`2e39574`).
2. `.env` Go có `JWT_SECRET`, `JWT_REFRESH_SECRET` khớp Nest và `SEED_USER_PASSWORD` (có từ 2026-10-06). Plan kiểm bằng độ dài + `khop|lech`, không in giá trị.
3. `dist` Nest khớp tiến trình `:8100` (mục tiền đề của cutover-log).
4. Redis DB 15 trống hay chỉ có dữ liệu thử (`DBSIZE` trước lần `FLUSHDB` đầu tiên của lát).
5. Chủ dự án đã trả lời §12.8.

### 12.1 Nền của 2b

| # | Package | Việc |
|---|---|---|
| M1 | `platform/config` | `BCRYPT_ROUNDS` (Joi 10–14, mặc định 12, lấy phần nguyên); `THROTTLER_LOGIN_RATE` (≥ 0.001, mặc định 0.083), `THROTTLER_LOGIN_CAP` (≥ 1, mặc định 5) |
| M2 | `platform/ratelimit` | bucket `login` trong `CauHinhTokenBucket`; subject IP đọc theo latin1 như Node ở cả `Limiter` lẫn `TokenBucket` |
| M3 | `platform/guard` | `PublicRLTB(max, window, ten)` |
| M4 | `platform/httpx` | `ChuoiJSONNode` (chuyển từ `jsbody`); `WriteErr` ghi msg WTF-8 như `JSON.stringify` |
| M5 | `platform/jsquery` | schema thân request trên `jsbody.Value` (`than.go`), `isEmail` của validator 13.15.35 (`email.go`), kiểm độ sâu; corpus `p-auth-dto.mjs` |
| M6 | `platform/audit` | `MaskPiiDeep` (`mask.go`), gọi trong `Bo.Ghi`; corpus `p-pii.mjs` |
| M7 | `iam/auth` | `matkhau.go`: băm, so, dummy; corpus `p-bcrypt.mjs` |
| M8 | `iam/auth` | `dem.go`: `login_attempts`, `parseIntJS`; corpus `p-login-dem.mjs` |
| M9 | `db/query/iam/auth.sql`, `iam/auth/store.go` | sqlc `UserTheoEmail`, `TaoUser`; transaction đăng ký và thời hạn `hanTx` (§12.3) |
| M10 | `iam/auth` | `dto.go` (`schemaDangNhap`, `schemaDangKy`), `service.DangNhap`, `service.DangKy`, `handler.login`, `handler.register`, `Mount` (§12.2–§12.4) |
| M11 | `cmd/api` | `routerDeps.DummyBcrypt` (sinh ở `run()` bằng `auth.SinhDummy`, M7); `publicRoutes`, `csrfMienGo`; `testDeps()` |
| M12 | `go.mod` | `golang.org/x/crypto v0.55.0` thành direct (`go mod tidy`); không thêm module (§0 luật 5) |

**M1. Config.**
- `BCRYPT_ROUNDS`: đọc bằng `soJoi("BCRYPT_ROUNDS", 12, 10)` đã có, cộng chặn `> 14` ⇒ không boot, như Joi `number().min(10).max(14).default(12)` (`config/env.validation.ts:43`). Lưu `BcryptRounds float64`. Cost dùng để băm là phần nguyên `int(math.Trunc(f))`: node-bcrypt ép `rounds` về số nguyên không dấu (Node offline: 10.5 và 10.9 ⇒ cost 10, 14.9 ⇒ cost 14). `.env` dev không đặt ⇒ 12.
- `THROTTLER_LOGIN_RATE`: `soJoi(…, 0.083, 0.001)`; `THROTTLER_LOGIN_CAP`: `soJoi(…, 5, 1)` (`env.validation.ts:103-104`, `throttler/throttler.config.ts:39-41`). `soJS` vẫn in đúng như `String(number)` vì 0.001 ≥ 1e-6; sửa comment `tokenbucket.go:124-127` (đang ghi "rate >= 0.01").

**M2. RateLimit và TokenBucket.**
- `CauHinhTokenBucket` thêm `"login": {Anon: HanMuc{Capacity: c.ThrottlerLoginCap, Rate: c.ThrottlerLoginRate}}`. Không có tier `Auth`: config Nest chỉ khai `anon`, và route `@Public` không có `req.user` (`throttler/token-bucket.guard.ts:66-83`), nên key luôn `tb:login:<ip>`. `PEXPIRE` = `ceil(5/0.083·2000)` = 120482 ms (Lua dùng chung, `token_bucket.lua`).
- **Subject IP theo latin1.** Nest dùng `req.ip`: Node đọc byte header theo latin1, ioredis ghi key bằng UTF-8. Go đang dùng byte thô của `httpx.ClientIP` (`ratelimit.go:117`, `tokenbucket.go:199`). Node offline: XFF có byte `E9` ⇒ key Nest chứa `C3 A9`, key Go chứa `E9`. Sửa Go cho khớp Node: subject = `httpx.ChuoiHeaderNode(httpx.ClientIP(r))` ở cả hai middleware, như `audit.NguonTu` đã làm. Áp cho mọi route (không cần mã mới; cùng loại với Task 14 lát 2a). `login_attempts:ip:<ip>` dùng đúng chuỗi này (`audit.Nguon.IP`). Chỉ lộ khi XFF có byte ≥ 0x80; ingress luôn ghi ASCII.

**M3. `guard.PublicRLTB`.**

```go
// PublicRLTB cho route @Public() @CsrfExempt() @RateLimit({max, windowMs})
// @TokenBucket({name}) (login, auth.controller.ts:60-64):
// DecodePathParams → Limiter.Voi(max, window) → TB.Middleware(ten) → handler.
func (s Set) PublicRLTB(max int, window time.Duration, ten string) func(http.Handler) http.Handler
```

Không JWT (Bearer bị bỏ qua, subject là IP), không CSRF. 400, 401, 500 của handler có `X-RateLimit-*`; 429 của RateLimit và lỗi body-parser không có (§6.3, KS2 M1 §1). Comment đầu package thêm bộ thứ sáu.

**M4. Envelope lỗi mang chuỗi WTF-8.** Chuyển `jsbody.chuoiJSON` thành `httpx.ChuoiJSONNode(b *bytes.Buffer, s string)` (escape theo `QuoteJSONString`: `"`, `\`, `\b \f \n \r \t`, `\u00XX`, surrogate lẻ ⇒ `\udXXX` chữ thường). `httpx.WriteErr` gặp msg không phải UTF-8 hợp lệ thì ghi envelope bằng hàm đó, như `jsbody.ghiLoi` đang làm; `jsbody` gọi lại hàm chung. Lý do: lỗi whitelist mang nguyên key, mà key có thể chứa surrogate lẻ. Node offline: `{"\ud800":1,…}` ⇒ `property \ud800 should not exist`; `JSON.stringify` ghi `"property \ud800 should not exist"`. msg là UTF-8 hợp lệ thì vẫn qua `json.Marshal` như cũ (ID-009 áp cho `<`, `>`, `&`, U+2028/2029 trong key).

**M5. Schema thân request (`platform/jsquery`, A30, A49).** File `than.go`, `email.go`; cạnh `platform/jsquery → platform/jsbody` (§3.2). Chữ ký dự kiến:

```go
type CheckThan struct{ /* dat, msg */ }
func IsNotEmptyThan(msg string) CheckThan              // v !== '' && v !== null && v !== undefined
func IsStringThan(msg string) CheckThan                // typeof v === 'string'
func IsEmailThan(msg string) CheckThan                 // chuỗi && isEmail(v, {}); ném ⇒ ErrEmailURI
func MatchesThan(dat func(u []uint16) bool, msg string) CheckThan
func MinLengthThan(n int, msg string) CheckThan        // isLength của validator (đếm code point, như DoDaiIsLength)
type FieldThan struct {
	Name   string
	Checks []CheckThan // thứ tự BÁO LỖI: decorator viết dưới đứng trước
}
type SchemaThan struct{ Fields []FieldThan }
func (s SchemaThan) Validate(v jsbody.Value) (Than, error)
type Than struct{ /* field → jsbody.Value */ }
func (t Than) Lay(name string) jsbody.Value
var ErrEmailURI = errors.New("jsquery: isEmail ném URIError (surrogate lẻ)") // ⇒ 500, NB-046
var ErrThanQuaSau = errors.New("jsquery: thân lồng quá sâu")                 // ⇒ 500, §12.8 mục 1
```

Lỗi 400 là `loiThan{msg}` (`Is(httpx.ErrBadRequest)`, `UserMessage()` = msg, có thể WTF-8 ⇒ M4). Thuật toán, theo `@nestjs/common/pipes/validation.pipe.js` 11.1.19 :60-80, :161-189 và `class-validator` 0.14.4 `cjs/validation/ValidationExecutor.js:67-80`, `:84-92`:
1. `Undefined` hay `null` ⇒ object rỗng (`toEmptyIfNil`).
2. Độ sâu ≥ ngưỡng ⇒ `ErrThanQuaSau`, trước mọi lỗi khác (theo quyết định §12.8 mục 1). Tính lặp, không đệ quy.
3. Danh sách key: object ⇒ `v.Keys()` (thứ tự `Object.keys`); mảng ⇒ `"0"…"n−1"`, mọi field coi như `undefined`. Node offline: `[]` ⇒ `Email không được để trống`; `[1,2]` ⇒ `property 0 should not exist`.
4. Bỏ im lặng 13 key `keyBoQua`. Node offline: `constructor: 0`, `constructor: null`, `prototype: 1`, `toString: 1`, `__proto__: {…}` cùng email và mật khẩu hợp lệ đều qua.
5. Ghi nhận lỗi whitelist ĐẦU theo thứ tự key, chưa trả. Node offline: `{"b":1,"10":2,"2":3}` ⇒ `property 2`; `{"b":1,"4294967295":2,"4294967294":3}` ⇒ `property 4294967294` (`4294967295` không phải chỉ số mảng).
6. Chạy mọi field theo thứ tự, mọi check của field (không `stopAtFirstError`), ghi nhận lỗi field đầu. `IsEmailThan` gặp trường hợp ném ⇒ trả ngay `ErrEmailURI`, kể cả khi đã có lỗi whitelist hay field khác sai. Node offline: `{"x":1,"email":"a\ud800@x.co",…}` ⇒ ném; email surrogate kèm password sai ⇒ ném.
7. Có lỗi whitelist ⇒ 400 lỗi đó; không thì 400 lỗi field đầu; không lỗi ⇒ `Than`.

Hai DTO (`modules/auth/dto/register.dto.ts:6-21`, `login.dto.ts:4` = `OmitType(RegisterDto, ['name'])`):

| Field | Checks theo thứ tự báo lỗi |
|---|---|
| `email` | `IsNotEmptyThan("Email không được để trống")`, `IsEmailThan("Email không hợp lệ")` |
| `password` | `MatchesThan(matKhauHopLe, "Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số")`, `IsNotEmptyThan("Mật khẩu không được để trống")`, `MinLengthThan(8, "Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số")`, `IsStringThan("password must be a string")` |
| `name` (register) | `IsNotEmptyThan("Tên không được để trống")`, `IsStringThan("name must be a string")` |

`matKhauHopLe` thay regex `/^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/` (RE2 không có lookahead): ≥ 8 đơn vị UTF-16, mọi đơn vị thuộc `[A-Za-z0-9@$!%*?&]`, có chữ, có số. Lớp ký tự chỉ có ASCII nên surrogate hay ký tự xuống dòng đều trượt (Node offline: password có surrogate lẻ ⇒ 400, không ném). Node offline xác nhận thêm: `name` là `0`, `false`, `[]` ⇒ `name must be a string`; `name` có surrogate lẻ ⇒ qua; email `true`, `{}`, `"  "` ⇒ `Email không hợp lệ`; key `role` ở register ⇒ `property role should not exist`.

`isEmail` port `validator/lib/isEmail.js:66-170`, `isFQDN.js`, `isByteLength.js` (13.15.35, option mặc định), làm trên đơn vị UTF-16:
1. Dài hơn 254 đơn vị ⇒ `false`.
2. Tách theo `@`: domain là phần cuối, user là các phần trước nối lại bằng `@`.
3. `isByteLength(user, max 64)` rồi `isByteLength(domain, max 254)`, nối bằng OR ngắn mạch. Độ dài là số byte của `encodeURI(s)`; chuỗi có surrogate lẻ làm `encodeURI` ném. Hệ quả (Node offline): surrogate ở user ⇒ ném (cả khi user > 64 byte); surrogate ở domain ⇒ ném chỉ khi user ≤ 64 byte, user dài hơn ⇒ `false` (400); chuỗi có surrogate mà dài 255 đơn vị ⇒ `false`, dài 254 ⇒ ném; chuỗi có surrogate lẻ mà không có `@` ⇒ ném (domain là cả chuỗi, user rỗng). Không có surrogate lẻ thì không bao giờ ném: `abc` ⇒ `false`.
4. `isFQDN(domain)` với `require_tld`, không `_`, không TLD số, nhãn ≤ 63, chặn fullwidth `U+FF01–FF5E`, không `-` ở đầu hay cuối nhãn. Regex cờ `i` không `u`: chỉ gập hoa thường ASCII. Node offline: `a@x.c©m` ⇒ `false`; `a@x.ſs`, `ſ@x.com`, `a@x.éé` ⇒ `true`; `a@x.xn--` ⇒ `false`; `a@x.xn-1` ⇒ `true`; `a@😀.com` ⇒ `true` (cặp surrogate hợp lệ ở domain qua được); `a@ｘ.com` ⇒ `false`.
5. user bắt đầu VÀ kết thúc bằng `"` ⇒ bỏ hai đầu rồi khớp `quotedEmailUserUtf8`. Một ký tự `"` vừa là đầu vừa là cuối: Node offline `"@x.com` và `""@x.com` đều `true`.
6. Còn lại: tách theo `.`, mỗi phần khớp `emailUserUtf8Part` (không chứa `D800–DFFF`, nên local part không có ký tự ngoài BMP; KS2 `isemail-offline.out`: `😀@x.com` ⇒ `false`).

**M6. `maskPiiDeep` (`platform/audit/mask.go`, A36).** `func MaskPiiDeep(gt json.RawMessage) (json.RawMessage, error)` port `common/pii/pii.masker.ts:12-50` với danh sách 23 tên của `pii.constants.ts:12-39`:
- Đi cây JSON (jsjson, giữ thứ tự key). Key thuộc danh sách (so đúng chữ) ⇒ `maskValue(key, v)`; không thì đệ quy. Mảng đệ quy từng phần tử.
- `maskValue`: `null` ⇒ `""`; số, bool ⇒ `String(v)` rồi xét tiếp; object, mảng ⇒ `"********"`. Key khớp `/email/i` và chuỗi có `@` ⇒ `split('@')` lấy phần 0 và 1, giữ 2 đơn vị UTF-16 đầu của phần 0 (≤ 2 thì giữ nguyên), rồi `***@` + phần 1. Key khớp `/phone|cmnd|cccd|idnumber/i` và ≥ 4 đơn vị ⇒ 2 đầu + `****` + 4 cuối. Còn lại `"********"`.
- Node offline: `foo@bar.com` ⇒ `fo***@bar.com`; `a@x.co` ⇒ `a***@x.co`; `"a@b"@x.com` ⇒ `"a***@b"`; `abc@x@y.com` ⇒ `ab***@x`; `nguyễn@x.com` ⇒ `ng***@x.com`; `a😀@x.com` ⇒ cắt giữa cặp surrogate (`a\ud83d***@x.com`). Ca cuối không tới được từ register (bước 6 của isEmail), nhưng Go vẫn làm theo đơn vị UTF-16 và corpus khoá.
- `Bo.Ghi` gọi mask cho mọi `NewValue`, như `core/audit/audit.service.ts:37-38`. Byte của 2a không đổi: `sid`, `reason`, `ip` không thuộc danh sách (`ip` chỉ nằm trong `PII_LOG_ONLY_MASK`, cho log).
- Warn khi INSERT audit lỗi chỉ ghi `action` và SQLSTATE, không ghi chữ lỗi pgx: chữ đó có thể chứa giá trị cột, mà `entity_id` của `user.login.failed` là email (minor Task 7 lát 2a). Log không phải hợp đồng.

**M7. bcrypt (`iam/auth/matkhau.go`, A11, §6.1).**

```go
func bamMatKhau(pw string, cost int) (string, error) // pw[:72] (ASCII), GenerateFromPassword, đổi tiền tố "$2a$" thành "$2b$"
func khopMatKhau(hash, pw string) bool               // pw[:72], CompareHashAndPassword; MỌI lỗi ⇒ false
func SinhDummy() (string, error)                     // 32 byte crypto/rand → hex → bamMatKhau(…, 12)
```

- Dummy: sinh một lần lúc boot, cost 12 cố định (A11), khoảng 180 ms. `auth.New` không trả error (`module.go:59`), nên `run()` (`cmd/api/main.go`) gọi `auth.SinhDummy()` trước `buildRouter`; lỗi ⇒ `run` trả lỗi, không boot. Giá trị đi qua `routerDeps.DummyBcrypt` → `auth.Deps.DummyBcrypt`; `auth.New` gặp chuỗi rỗng ⇒ panic (lỗi wiring, test bắt được). Test: `testDeps()` và helper của package `auth` sinh một lần mỗi tiến trình với cost 4, không ghi vào repo.
- `khopMatKhau` cắt 72 byte trước khi so. Node so theo 72 byte đầu (Node offline mục 4); x/crypto v0.55.0 hiện không kiểm độ dài khi so, cắt để không phụ thuộc điều đó.
- Hash rỗng, `__anonymized__`, giữ chỗ `!seed-…`, `khong-phai-bcrypt` ⇒ `false`, không 500 (Node offline: Node cũng `false` trong 0 ms).
- Hồ sơ thời gian giữ như Nest (NB-040). Go không giới hạn số phép băm song song như threadpool 4 luồng của Node (§14): theo dõi CPU ở phiên tải (§12.6).

**M8. `login_attempts` (`iam/auth/dem.go`, A12, §6.2).**

```go
func (s *service) docDem(ctx context.Context, keyEmail, keyIP string) (khoaEmail, khoaIP bool, err error)
func (s *service) tangDem(ctx context.Context, keyEmail, keyIP string) error
func (s *service) xoaDem(ctx context.Context, keyEmail, keyIP string) error
func parseIntJS(s string) (float64, bool) // parseInt(s) không radix; false = NaN
```

- `docDem`: `GET login_attempts:email:<email>` rồi `GET login_attempts:ip:<ip>`, tuần tự, đúng thứ tự. Lệnh thứ hai vẫn gửi khi lệnh đầu lỗi; lỗi xét sau khi cả hai trả. Nest gửi hai lệnh liền nhau qua `Promise.all` trên một kết nối (`auth.service.ts:80`), nên thứ tự trên dây như nhau. Không pipeline, không MULTI (A18).
- Khoá: `!!v && parseInt(v) >= 5` (email), `>= 20` (ip) (`auth.service.ts:81-82`). `parseIntJS`: bỏ khoảng trắng đầu theo `StrWhiteSpaceChar` (dùng lại bảng của `jsquery.ToNumber`), dấu `+`/`-`, tiền tố `0x`/`0X` ⇒ cơ số 16, đọc chữ số tới ký tự hỏng đầu tiên, không chữ số nào ⇒ NaN (không khoá). Node offline: `"5abc"` ⇒ 5; `"0x14"` ⇒ 20; `"5.9"` ⇒ 5; NBSP + `"5"` ⇒ 5; `"1e3"` ⇒ 1; `"-5"` ⇒ −5; `"abc"` ⇒ NaN. Giá trị lạ chỉ có khi ghi Redis tay; port để ra cùng kết quả.
- `tangDem` (`auth.service.ts:126-134`): `INCR email`; kết quả = 1 ⇒ `EXPIRE email 900`; `INCR ip`; = 1 ⇒ `EXPIRE ip 3600`. Gửi bằng `rdb.Do` với số giây dạng chuỗi như ioredis. `INCR` trên giá trị không phải số nguyên ⇒ lỗi Redis ⇒ 500, không audit.
- `xoaDem`: một lệnh `DEL <email> <ip>` (`auth.service.ts:112`).
- Key email là `ChuoiUTF8()` của email: đã qua isEmail nên không có surrogate lẻ, nhưng có thể có cặp surrogate ở domain (`a@😀.com`), ghi thành 4 byte UTF-8 như ioredis. Key ip là `audit.Nguon.IP` (M2).

**M9. SQL và transaction.** `db/query/iam/auth.sql` thêm:

```sql
-- name: UserTheoEmail :one
-- findUnique({ where: { email } }) (auth.service.ts:50, :85): so phân biệt hoa thường,
-- không trim (NB-041), không lọc status/deleted (NB-036).
SELECT id, role::text AS role, password FROM iam.users WHERE email = sqlc.arg(email);

-- name: TaoUser :one
-- user.create (auth.service.ts:57-59): role, status, deleted gửi tường minh như Prisma;
-- created_at = updated_at = đồng hồ app cắt ms UTC (KS2 M1 §9). id do DB sinh.
INSERT INTO iam.users (email, password, name, role, status, deleted, created_at, updated_at)
VALUES (sqlc.arg(email), sqlc.arg(password), sqlc.arg(name), 'USER', 1, 0, sqlc.arg(luc), sqlc.arg(luc))
RETURNING id, role::text AS role;
```

`store.go`:

```go
// khoUser (store.go:31) thêm userTheoEmail và batDauDangKy; *store và kho giả của test (khoGia) cài cả hai.
func (s *store) userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error) // pool, Acquire hạn pg.HanLayKetNoi
type txDangKy interface {
	userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error)
	taoUser(ctx context.Context, email, hash, ten string, luc time.Time) (authn.NguoiDung, error)
	commit(ctx context.Context) error
	rollback(ctx context.Context) error
}
type hanTx struct{ cho, tong time.Duration } // maxWait, timeout của interactive transaction Prisma (§12.3)
func (s *store) batDauDangKy(ctx context.Context, h hanTx) (txDangKy, error) // Acquire hạn h.cho, BEGIN (READ COMMITTED), hẹn giờ h.tong
var errTxHetHan = errors.New("auth: transaction đăng ký quá thời hạn") // câu tx và commit sau hạn, không gửi SQL ⇒ 500
```

`txDangKy` là interface nhỏ để test đua P2002 và test thời hạn tx chèn điểm dừng (§12.5.4, §12.5.7). Không map 23505 ⇒ 409 (NB-044; `httpx/errmap.go:62-70` đã cấm map máy móc). `luc` đọc đồng hồ một lần cho cả hai cột.

### 12.2 Luồng login

**Guard** (`auth.controller.ts:60-74`): `khongHuyCtx` (A37, bọc cả chuỗi guard như §18 mục 10) → `guard.PublicRLTB(5, time.Minute, "login")`.

**Luồng Go** (`handler.login`, `service.DangNhap`; Nest `auth.controller.ts:69-74`, `auth.service.ts:74-124`, `:199-249`):
0. `jsbody.Middleware` (cấp mux, A16): lỗi cú pháp ⇒ 400 thông điệp V8, quá 100 kB hay charset lạ ⇒ 500. Không `X-Correlation-ID`, không RateLimit, không `X-RateLimit-*`.
1. RateLimit 5/60 s, subject IP (M2). Lượt thứ 6 ⇒ 429 `Quá nhiều request. Vui lòng thử lại sau 60 giây.`, vẫn `ZADD`, không `X-RateLimit-*`.
2. TokenBucket `login`: `EVALSHA`, gắn `X-RateLimit-Limit: 5`, `-Remaining`, `-Reset` trước khi quyết. Bị từ chối ⇒ 429 `Rate limit exceeded for 'login'. Retry after <n>s.` + `Retry-After` (thực tế không xảy ra trước RateLimit, NB-043). Lua chỉ trả `resetMs` > 0 khi từ chối, nên `Retry-After` chỉ có ở 429 này.
3. Handler: `jsbody.From` (dựng cây lười, SAU guard) → `schemaDangNhap.Validate` ⇒ 400 hay 500 (`ErrEmailURI`, `ErrThanQuaSau`). Có `X-RateLimit-*`.
4. `ng := audit.NguonTu(r)`; `ip := ng.IP`. Service chạy dưới `context.WithoutCancel`.
5. `docDem` (GET email, GET ip).
6. `userTheoEmail` (lỗi PG ⇒ 500).
7. `khopMatKhau(user?.password ?? dummy)`, luôn chạy, kể cả khi đã bị khoá.
8. Khoá email ⇒ 401 khoá email; không thì khoá IP ⇒ 401 khoá IP. Không INCR, không audit.
9. Không có user hay sai mật khẩu ⇒ `tangDem`; audit `user.login.failed` (`user_id` NULL, `entity_id` = email như gửi, `new_value` `{"ip","reason"}`, reason `user_not_found` khi không có user, `wrong_password` khi sai); 401 `Email hoặc mật khẩu không chính xác`.
10. Đúng ⇒ `xoaDem`; audit `user.login.success` (`user_id` = `entity_id` = id từ DB, `{"ip"}`); `PhatHanh(u, "")` (sid mới); log `auth.phat_phien` (A47); `QuyenCuaRole(role từ DB)`.
11. 201: `DatCookie(refreshToken)`, `PhatCSRF`, `{"success":true,"data":{"accessToken","permissions"},"msg":"Đăng nhập thành công"}`.

Lỗi Redis hay PG ở bước nào trả 500 ở bước đó, không chạy bước sau. Audit `login.success` đã gửi trước `PhatHanh`, nên `PhatHanh` lỗi vẫn để lại dòng audit, như Nest (`auth.service.ts:115-123`). Không kiểm `status`/`deleted` (NB-036).

**Vết Redis:** các khối LOGIN của §4.3 (thành công, sai, bị khoá, 400/500 DTO, 429 RateLimit, 429 TokenBucket). Addendum ghép vào đó để §4.3 là nguồn duy nhất.

**SQL:** `UserTheoEmail`; dựng lại `perms` (`KhoaQuyenCuaRole` mỗi role, kết nối riêng của `iam/rbac`); `GhiAudit`.

**Mốc đồng hồ** (A34). Go đọc `Now` tiêm vào theo thứ tự sau. Golden offline và authdiff giữ đồng hồ ảo đứng yên trong một request (§18 mục 5), nên khác biệt về chỗ đọc của audit không lộ.

| Kết quả | Lần đọc của Go | Ghi chú Nest |
|---|---|---|
| 201 | 9: RateLimit; TB (ARGV Lua); TB (`X-RateLimit-Reset`); audit `created_at` (đồng bộ); ký access; ký refresh; mốc phiên; `Expires` refreshToken; `Expires` XSRF | Nest đọc thêm 2 lần chỉ cho metric của TB (`token-bucket-redis.store.ts:37`, `:66`); Prisma đọc `created_at` của audit SAU ba lần đọc đồng bộ của `generateTokens` |
| 401 sai | 4: RateLimit; TB ×2; audit | |
| 401 khoá | 3: RateLimit; TB ×2 | |
| 400 / 500 DTO | 3 | |
| 429 RateLimit | 1 | |

**Bảng lỗi** (envelope `{"success":false,"data":null,"msg":…}`, không `Set-Cookie`, KS2 CS-C1):

| Ca | Status | msg | `X-RateLimit-*` | Tác dụng phụ | Nguồn |
|---|---|---|---|---|---|
| thân JSON hỏng / strict / quá 100 kB / charset lạ | 400 / 400 / 500 / 500 | V8 / V8 / `Internal server error` | không | không (trước RateLimit) | §5.3 |
| lượt thứ 6 trong 60 s cùng IP | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` | không | `ZADD` | KS2 `l7-429.out` |
| TokenBucket cạn | 429 | `Rate limit exceeded for 'login'. Retry after <n>s.` + `Retry-After` | có | `ZADD`, Lua | `throttler.exceptions.ts:11` |
| DTO sai | 400 | ma trận M5 | có | `ZADD`, Lua | KS2 `dto-offline.out`, `l0-dto.out` |
| email có surrogate lẻ (điều kiện M5) | 500 | `Internal server error` | có | `ZADD`, Lua | KS2 `11-lone-surrogate.out`; Node offline |
| thân lồng quá sâu | 500 | `Internal server error` | có | `ZADD`, Lua | §12.8 mục 1 |
| `login_attempts:email` ≥ 5 (xét sau bcrypt) | 401 | `Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút.` | có | không INCR, không audit | `auth.service.ts:92-94` |
| `login_attempts:ip` ≥ 20 | 401 | `IP bị tạm khóa do sai quá nhiều lần. Vui lòng thử lại sau 1 giờ.` | có | như trên | `:95-97` |
| sai mật khẩu, không có user | 401 | `Email hoặc mật khẩu không chính xác` | có | INCR, EXPIRE, audit | `:99-109`; KS2 `l3-saimk-l6-kick.out` |
| `INCR` lên giá trị không phải số; Redis hay PG lỗi | 500 | `Internal server error` | có | tuỳ bước | M8 |

Sai khác có chủ đích áp vào: ID-001 (`ETag`), ID-005 (không XFF: `login_attempts:ip:::ffff:127.0.0.1`, `tb:login:::ffff:127.0.0.1`, `ip_address`, `new_value.ip`), ID-008 (Redis sập), ID-023 (urlencoded ⇒ `Undefined` ⇒ 400 `Email không được để trống`; Nest parse `qs` và có thể 201).

### 12.3 Luồng register

**Guard** (`auth.controller.ts:45-58`): `khongHuyCtx` → `guard.PublicRL(10, time.Minute)`. Không TokenBucket, không `X-RateLimit-*`.

**Luồng Go** (`handler.register`, `service.DangKy`; Nest `auth.service.ts:48-72`; A48):
1. RateLimit 10/60 s ⇒ lượt 11 trả 429 (`ZADD` vẫn ghi).
2. Handler: `jsbody.From` → `schemaDangKy.Validate` ⇒ 400 (thứ tự field email → password → name) hay 500.
3. `ng := audit.NguonTu(r)`; service chạy dưới `context.WithoutCancel`.
4. `batDauDangKy(hanTx)`: lấy kết nối với hạn `maxWait` (production 2 s, khác 10 s; quá hạn ⇒ 500, không SQL, không Redis), `BEGIN` READ COMMITTED (interactive tx của Prisma không đặt isolation, KS2 M1 §7), rồi hẹn giờ `timeout` tính từ lúc `BEGIN` xong (production 5 s, khác 300 s; mục "Thời hạn transaction" dưới đây).
5. `userTheoEmail` trong tx; có ⇒ `ROLLBACK`, 409 `Email đã tồn tại` (`httpx.ErrConflict`), chưa băm.
6. `bamMatKhau(password, cost từ BCRYPT_ROUNDS)`, giữ kết nối trong lúc băm như Nest (`:54-55`).
7. `taoUser(email.ChuoiUTF8(), hash, name.ChuoiUTF8(), now())`. Lỗi (23505 khi đua, NB-044; `errTxHetHan` khi đã quá hạn; 22021 khi `name` có NUL…) ⇒ `ROLLBACK`, 500.
8. `PhatHanh(u, "")` trước `COMMIT` (NB-045). Log `auth.phat_phien` ngay sau `PhatHanh`, để sid của phiên có thể mồ côi vẫn có trong log (A47).
9. `QuyenCuaRole(role)` vẫn trước `COMMIT`: `getPermissionsForRole` nằm trong `generateTokens` (`:247`), tức trong callback `$transaction`. SQL dựng lại chạy trên kết nối khác của pool, như `iam/rbac` của Go.
10. Lỗi ở bước 8 hay 9 ⇒ `ROLLBACK`, 500 (Prisma rollback khi callback ném); lệnh Redis đã gửi thì giữ nguyên, như Nest.
11. `COMMIT`; lỗi (kể cả `errTxHetHan`: quá hạn thì không gửi `COMMIT`) ⇒ 500, phiên Redis mồ côi như Nest.
12. Audit `user.registered` (`user_id` = `entity_id` = id mới, `new_value` = `MaskPiiDeep({"email": <email>})`) SAU `COMMIT` (ID-031). Nest gửi audit trên kết nối khác, trước `generateTokens`, tức trước `COMMIT` (`:62-68`).
13. 201: hai cookie, `{"success":true,"data":{"accessToken","permissions"},"msg":"Đăng ký thành công"}` (tự đăng nhập).

**Thời hạn transaction (đã đo, Node offline mục 9 đầu §12).** `$transaction(cb)` của register không truyền option (`auth.service.ts:49`), nên dùng `transactionOptions` của client (`core/database/prisma.service.ts:20-31`): `NODE_ENV` khác `production` ⇒ `timeout` 300000 ms, `maxWait` 10000 ms; `production` ⇒ mặc định Prisma 7.8 `timeout` 5000 ms, `maxWait` 2000 ms. Client dựng thật đọc lại đúng hai cặp này (`{"maxWait":10000,"timeout":300000}`, `{"maxWait":2000,"timeout":5000}`). Pool `PrismaPg`: `max` 30, `connectionTimeoutMillis` 10000 (`:14-19`). Cơ chế (`@prisma/client` 7.8.0 `runtime/client.js`, bộ quản lý transaction): hẹn giờ `timeout` bắt đầu khi `BEGIN` xong; tới hạn thì gửi `ROLLBACK` và trả kết nối ngay, không chờ callback; callback JS chạy tiếp, nên lệnh Redis nằm trước câu tx kế tiếp vẫn chạy; câu tx kế tiếp hay `COMMIT` ném P2028 mà không gửi SQL.

Năm ca đo ở cấu hình production trên register thật của `dist`. Mốc ms tính từ lúc gửi request; `BEGIN` xong ở khoảng 20 ms.

| Ca | Câu lỗi, mã | Response | Redis | DB sau |
|---|---|---|---|---|
| hết hạn lúc băm (bcrypt trễ 6 s) | `ROLLBACK` gửi ở 5023 ms (5001 ms sau `BEGIN` xong) khi callback còn băm; `tx.user.create` ném P2028 `A query cannot be executed on an expired transaction`, INSERT không tới DB | 500 `Internal server error`, không `Set-Cookie` | không lệnh nào | không user, không audit |
| hết hạn sau INSERT (lệnh Redis đầu của `generateTokens` trễ 6 s) | INSERT xong; `ROLLBACK` ở 5025 ms; callback chạy tiếp; `COMMIT` không gửi, ném P2028 `A commit cannot be executed on an expired transaction` | 500 | đủ 9 lệnh: `SET session`, `ZADD`, `SET refresh_token`, `ZCARD`, `SMEMBERS`, rồi dựng lại `perms` vì Redis giả trống (`DEL`, `SADD`, `EXPIRE`, `SMEMBERS`; SQL dựng lại chạy ngoài tx) | không user; audit `user.registered` có (Nest gửi trước, trên kết nối khác) |
| INSERT đang chờ khoá unique lúc tới hạn (phiên khác giữ INSERT cùng email chưa commit tới 7 s rồi `ROLLBACK`) | `ROLLBACK` xếp hàng sau INSERT trên cùng kết nối; INSERT trả thành công cho callback ở 7004 ms, rồi `ROLLBACK` chạy; `COMMIT` ném P2028 như ca trên | 500 | 9 lệnh | không user; audit có |
| như trên, phiên kia `COMMIT` | INSERT ném P2002 (23505) ở 7007 ms | 500 | không | dòng của phiên kia; không audit |
| pool cạn (30/30 kết nối bận) | không câu SQL nào; ném P2028 `Unable to start a transaction in the given time` ở 2015 ms (dev: 10014 ms, `maxWait` 10 s thắng `connectionTimeoutMillis` cùng 10 s) | 500 | không | không user, không audit |

Ở cấu hình dev, bcrypt trễ 6 s vẫn ra 201 (hạn 300 s).

**Go port theo `cfg.Env`** (như `isProduction` của `prisma.service.ts:20`):
- `hanTx{cho, tong}`: `cfg.Env == "production"` ⇒ `{2 s, 5 s}`; khác ⇒ `{10 s, 300 s}`. `Deps.HanTx` khác zero thì đè (chỉ cho test).
- `batDauDangKy(ctx, h)`: `Acquire` với hạn `h.cho` (dev trùng `pg.HanLayKetNoi`); quá hạn ⇒ lỗi ⇒ 500, không SQL, không Redis, không audit. Rồi `BEGIN`; hẹn giờ `h.tong` bắt đầu khi `BEGIN` xong, chạy theo thời gian thật như `setTimeout` của Node, không theo đồng hồ tiêm (A34 chỉ áp cho mốc ghi ra dữ liệu).
- Tới hạn khi tx còn mở: bộ hẹn giờ đánh dấu tx hết hạn, chờ câu tx đang chạy (nếu có) trả, rồi gửi `ROLLBACK` và trả kết nối về pool, không chờ service. `pgx.Conn` không dùng đồng thời được, nên mọi thao tác của `txDangKy` và bộ hẹn giờ đi qua một mutex. Câu đang chạy lúc tới hạn vẫn trả kết quả thật cho service.
- Sau hạn: `userTheoEmail`, `taoUser` trong tx và `commit` trả `errTxHetHan` ngay, không gửi SQL; `rollback` không làm gì. Service xử lý như mọi lỗi PG: 500 ở đúng bước đó, tác dụng phụ của các bước trước giữ nguyên.
- Vết Go vì vậy trùng Nest ở cả năm ca, trừ audit `user.registered`: Go chỉ ghi sau `COMMIT` thành công (ID-031), nên không có dòng nào ở các ca trên; Nest có ở ca INSERT đã chạy.
- Không mô phỏng chỗ rò kết nối của Prisma ở ca pool cạn (§14).

**Vết Redis:** các khối REGISTER của §4.3 (thành công, 409, INSERT lỗi, COMMIT lỗi, hết hạn tx lúc băm, hết hạn tx sau INSERT, pool cạn, 400/500 DTO).

**SQL** (khớp KS2 `auth-app-offline.out`): `BEGIN`; `UserTheoEmail`; `TaoUser`; `COMMIT` hay `ROLLBACK`; ngoài tx: `KhoaQuyenCuaRole` (khi dựng lại), `GhiAudit`.

**Mốc đồng hồ:** 201 đọc 8 lần: RateLimit; `luc` của `TaoUser`; ký access; ký refresh; mốc phiên; audit (sau `COMMIT`); `Expires` refreshToken; `Expires` XSRF. Nest có cùng thứ tự: Prisma đọc `Date` cho audit sau ba lần đọc đồng bộ của `generateTokens` (KS2 `auth-app-offline.out`: phiên 446, audit 447). 409 đọc 1 lần; INSERT lỗi đọc 2 lần.

**Bảng lỗi:**

| Ca | Status | msg | Tác dụng phụ | Nguồn |
|---|---|---|---|---|
| body-parser | 400 / 500 | như §5.3 | không | §5.3 |
| lượt thứ 11 trong 60 s cùng IP | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` | `ZADD` | `auth.controller.ts:48` |
| DTO sai | 400 | ma trận M5 | `ZADD` | KS2 `dto-offline.out`, `11-lone-surrogate.out` |
| email surrogate lẻ, thân lồng quá sâu | 500 | `Internal server error` | `ZADD` | M5, §12.8 mục 1 |
| email đã có (đúng chuỗi) | 409 | `Email đã tồn tại` | không bcrypt, `ROLLBACK` | `auth.service.ts:51`; KS2 M5 §2.7 |
| hai request trùng email đồng thời | 500 | `Internal server error` | bên thua: bcrypt, không Redis, không audit | NB-044 |
| `name` chứa NUL, PG lỗi | 500 | `Internal server error` | `ROLLBACK` | suy từ code; golden offline đo |
| Redis lỗi sau INSERT, `COMMIT` lỗi | 500 | `Internal server error` | lệnh Redis đã gửi thì giữ | NB-045 |
| transaction quá `timeout` (production 5 s, khác 300 s) | 500 | `Internal server error` | tới hạn trước INSERT: không Redis; sau INSERT: Redis đã ghi, không user (`ROLLBACK` ở hạn); Nest có audit khi INSERT đã chạy, Go không (ID-031) | Node offline mục 9 |
| pool cạn quá `maxWait` (production 2 s, khác 10 s) | 500 | `Internal server error` | không SQL, không Redis, không audit | Node offline mục 9 |

`email` và `name` ghi DB bằng `ChuoiUTF8()`: surrogate lẻ thành U+FFFD như pg của Nest (Node offline mục 7). Email đã qua isEmail nên không có surrogate lẻ; cặp surrogate ở domain (`a@😀.com`) thì có và ghi thành 4 byte UTF-8 như pg. `name` không trim, không trần độ dài (`"   "` hợp lệ).

### 12.4 Module, route và proxy

```go
// internal/iam/auth/module.go
func (m *Module) Mount(r chi.Router) {
	r.With(khongHuyCtx, m.g.PublicRL(20, time.Minute)).Post("/auth/refresh", m.h.refresh)
	r.With(khongHuyCtx, m.g.ProtectedCSRF(guard.JWTLai())).Post("/auth/logout", m.h.logout)
	r.With(khongHuyCtx, m.g.PublicRLTB(5, time.Minute, "login")).Post("/auth/login", m.h.login)
	r.With(khongHuyCtx, m.g.PublicRL(10, time.Minute)).Post("/auth/register", m.h.register)
}
```

- `Deps` dùng `Cfg` đã có (`module.go:37`): cost băm = `int(math.Trunc(d.Cfg.BcryptRounds))` (M1), `hanTx` theo `d.Cfg.Env` (§12.3); không thêm field cost. `Deps` thêm `DummyBcrypt string` (M7) và `HanTx` (chỉ cho test; zero ⇒ theo `Cfg.Env`). `service.kho` đã có: mở rộng interface `khoUser` (`store.go:31`) với `userTheoEmail`, `batDauDangKy` (M9), không thêm field mới; `service` thêm `dummy`. `auth.New` không trả error (`module.go:59`): dummy sinh ở `run()` (M7), `New` gặp `DummyBcrypt` rỗng thì panic. `handler` chỉ làm HTTP: `jsbody.From`, validate, `audit.NguonTu`, gọi service, ghi cookie và envelope. Thông điệp là hằng có trích nguồn (`auth.controller.ts:50,66`, `auth.service.ts:51,93,96,108`, `register.dto.ts:6-21`).
- `cmd/api/wire_iam.go`: truyền `d.Cfg`, `d.DummyBcrypt`; mọi thứ khác như 2a.
- **CSRF:** login và register là `@Public() @CsrfExempt()` (`auth.controller.ts:46-47, 61-62`; KS2 M4 §1.3). `PublicRLTB`, `PublicRL` không gắn CSRF. `csrfMienGo` (`cmd/api/csrf_router_test.go:64`) thêm hai mục, vẫn ⊆ `csrfMienNest` (luật (d)); luật (c) không bắt hai route này.
- `publicRoutes` (`cmd/api/router_test.go:79`) thêm hai mục: thiếu token vẫn không ra 401 `Token không tồn tại` (luật (b)).
- `test/arch`: không module mới. Cạnh `platform/jsquery → platform/jsbody` là platform → platform, luôn được (§3.2).
- `test/contract/golden_replay_test.go:49-51`: bỏ `validation-key-la`, `validation-missing-required`, `validation-bad-format` khỏi `notServedYet`.
- **Proxy:** PR lát không thêm rule. PR cắt login thêm đúng một dòng trước `*`:

```yaml
- match: "POST /api/v1/auth/login"
  mode: go
```

PR cắt register thêm `POST /api/v1/auth/register` cùng cách. OPTIONS của path vẫn đi Nest (ID-004). GET, HEAD, `PATCH`, `DELETE` của path đi Nest và ra 404 ở cả hai (KS2 M4 §1.5: `PATCH /auth/login` ⇒ 404). Không bao giờ khai `shadow` (A46).

### 12.5 Kiểm chứng của lát 2b

Bài học 2a áp nguyên:
- golden offline và oracle không tất định ở `ttlMs` và hậu tố `Math.random` của member `rate_limit` (`rate-limit.guard.js:44`). 2b thêm: salt bcrypt (cột `password`), `PTTL` của `login_attempts:*` và `tb:login:*`, `id` của `audit_logs`. Replay và tái tạo so có dung sai ở các chỗ này; plan không hứa sha256 tất định cho `auth-off-*` hay oracle mới;
- mọi người dùng Redis DB 15 đi dưới khoá file chung (§18 mục 2);
- khối sinh corpus hay oracle tự `mkdir -p` thư mục đích;
- golden gửi `X-Correlation-ID` thì replay đòi echo đúng (luật header Node, echo latin1, §18 mục 8);
- A37 bọc cả chuỗi guard: test `ClientNgatTruocGuard` cho login (vẫn `ZADD`, vẫn Lua, sai mật khẩu vẫn `INCR`) và register (vẫn `COMMIT`).

#### 12.5.1 Corpus Node và test nền (V0)

Mọi corpus: Node v24.15.0, `dist`/`node_modules` của repo Nest, header "Sinh từ Node — KHÔNG sửa tay", đọc trong `-short`.

| Corpus | Script → file | Nội dung tối thiểu |
|---|---|---|
| DTO `msg[0]` | `scripts/probe/p-auth-dto.mjs` → `internal/platform/jsquery/testdata/auth-dto.jsonl` | `ValidationPipe` 11.1.19 thật (cấu hình `main.ts:62-68`) trên `LoginDto`, `RegisterDto` của `dist`, đầu vào là kết quả `JSON.parse` (thẻ cho surrogate lẻ). Kết quả: `qua` / `{"400": msg}` / `"500"`. Gồm ma trận KS2 M1 §3 (`dto-offline.out` 80 ca, `keys*-offline.out`), các ca Node offline của M5, mảng, 13 key miễn, key số biên `4294967294/5`, surrogate ở key, user, domain, quanh biên 64/254, ca độ sâu theo §12.8 mục 1 |
| `isEmail` | cùng script, nhóm `email-*` | `isEmail(s, {})` thật ⇒ `true`/`false`/`"nem"`. 64 ca `isemail-offline.out` cộng ca sinh: mỗi lớp ký tự biên của bốn regex (U+00A0/A1/A8/A9/AA, D7FF, D800–DFFF, E000, F8FF/F900, FDCF/FDD0, FDEF/FDF0, FFEF/FFF0, FF01–FF5E, khoảng trắng JS), nháy kép (`"`, `""`, có escape), nhãn 63/64, TLD `xn-…`, số, `_`, `-` ở đầu/cuối, chữ hoa ASCII và ngoài ASCII, độ dài user 64/65 byte, tổng 254/255 đơn vị, cặp surrogate ở domain (`a@😀.com` ⇒ `true`) và ở user (`😀@x.com` ⇒ `false`), chuỗi không có `@` có và không có surrogate lẻ (`abc` ⇒ `false`). Tối thiểu 1 000 ca |
| `maskPiiDeep` | `scripts/probe/p-pii.mjs` → `internal/platform/audit/testdata/mask-node.jsonl` | `maskPiiDeep` của `dist` trên `{email: …}` (mọi email hợp lệ của corpus trên, cộng ca Node offline M6), key PII khác (`phone`, `id_number`, `password`…), giá trị null/số/bool/object/mảng, object lồng, key thường |
| bcrypt chéo | `scripts/probe/p-bcrypt.mjs` → `internal/iam/auth/testdata/bcrypt-node.jsonl` | Node băm mật khẩu thử (công khai, độ dài 8/71/72/73/100) ở cost 4 và 10. File ghi `{matKhau, phienBan, cost, muoi22, bam31}`; test Go ghép lại, không bao giờ ghi chuỗi hash liền. Go kiểm khớp, khớp 72 byte đầu, không khớp 71. Chiều Go → Node: plan chạy `p-bcrypt.mjs --kiem <file tạm>` một lần (Node offline) trên hash Go sinh, ghi kết quả vào thân commit (như KS2 `09-node-kiem-hash-go.out`) |
| `parseInt` | `scripts/probe/p-login-dem.mjs` → `internal/iam/auth/testdata/parseint-node.jsonl` | `parseInt(v)` và hai phép khoá ≥ 5, ≥ 20 trên chuỗi lạ (khoảng trắng JS, dấu, `0x`, thập phân, mũ, rỗng, ký tự điều khiển) |

Test nền Go (đặt tên gợi ý): `TestSchemaThan_KhopCorpusNode`, `TestIsEmail_KhopCorpusNode`, `TestMaskPiiDeep_KhopCorpusNode` (và `Bo.Ghi` của 2a không đổi byte), `TestKhopMatKhau_HashNode`, `TestBamMatKhau_TienTo2bVaCat72`, `TestDummy_Cost12HopLe` (NB-040: `bcrypt.Cost` = 12, so không trả `ErrHashTooShort`), `TestParseIntJS_KhopCorpusNode`, `TestWriteErr_MsgWTF8NhuJSONStringify`, `TestConfig_BcryptRounds_NhuJoi` (vắng ⇒ 12; 9, 15 ⇒ không boot; 10.9 ⇒ 10), `TestCauHinhTokenBucket_Login`, `TestRateLimit_SubjectLatin1` (byte `E9` ⇒ key chứa `C3 A9`, cả Limiter lẫn TokenBucket).

#### 12.5.2 Golden sống (V1)

Chụp từ Nest `:8100` bằng `scripts/capture-golden.sh` kèm `CHI_MUC` (`auth-login-`, `auth-register-`). Chỉ ca không đổi trạng thái nghiệp vụ; tác dụng phụ chấp nhận được: `ZADD rate_limit`, Lua `tb:login`. Mỗi mục một XFF `10.120.5.<n>` chưa dùng. Không ca nào sai mật khẩu hay email chưa có (ghi `login_attempts`, audit) hay đăng ký thành công (ghi DB dev).

| Route | Mục |
|---|---|
| login | `{}`; `[]`; không thân; `text/plain`; thiếu password; email `123`; email `" a@b.co"`; password 7 ký tự; password unicode; key `foo`; key `name`; `{"b":1,"10":2,"2":3}`; `__proto__` + password không qua DTO (`"Ab1"` như KS2: 400 DTO, không tới `login_attempts`, không audit); email surrogate lẻ (500, có `X-RateLimit-*`); urlencoded `email[]=a` (Nest 400 `Email không hợp lệ`; `lechCoChuY`, Go 400 `Email không được để trống`, ID-023); thân `{`, `null` (400, không `X-Correlation-ID`, không `X-RateLimit-*`); 110 kB (500); `charset=latin1` (500); gzip hợp lệ chứa `{}` (400 DTO) |
| register | `{}`; thiếu `name`; `name: 5`; `name: ""`; email sai; key `role`; password không số; email surrogate lẻ (500); 409 `user_049900@flashsale.com` (password giả hợp lệ, `name` có); urlencoded `email[]=a` (`lechCoChuY`, ID-023); thân `{` (400); 110 kB (500) |
| SP0 | chụp lại `validation-key-la`, `validation-missing-required`, `validation-bad-format` bằng harness mới (XFF riêng, cùng thân giả) và đưa vào replay |

- `X-RateLimit-Limit` không volatile; `-Remaining`, `-Reset`, `Retry-After`, `ETag` volatile như tập `VOLATILE` đã có.
- **Replay CI:** golden login mang `X-RateLimit-Limit` nên cần Redis: replay ở `TestGoldenFixture_ReplayRouterThat` (Redis DB 15), không ở `-short`. Golden register (không TB) replay được ở cả hai; ca 409 cần DB.
- **DB cho 409:** thêm vào `test/testdb/seed/auth-seed.sql` (sinh bằng máy, chỉ DB test) dòng `user_049900@flashsale.com`, id `5b2c0000-0000-7000-8000-000000049900`, `password` giữ chỗ không phải bcrypt. Replay golden `auth-register-*` chạy trên DB test nạp `rbac.sql` + `auth-seed.sql`, KHÔNG dùng `dump-fixture.sh` (dump `iam.users` của dev sẽ mang hash vào repo). App offline `--kiem` dùng cùng seed, nên 409 cũng ra 409 ở đó.
- `--kiem` mở rộng `--route login,register`; mỗi route ≥ 3 golden sống.

#### 12.5.3 Golden offline (V2)

Chụp bằng `p-auth-offline.mjs --chup`, id tiền tố `auth-off-login-`, `auth-off-register-`, `auth-off-prod-`; golden ghi `"nguon": "probe:p-auth-offline"`.

**Mở rộng app offline và định dạng mục:**
- Thân request đích có dấu thay `«matkhau»` (và `«matkhau-dai»` = mật khẩu của lượt đệm tới 100 ký tự hợp lệ), probe và replay thay bằng mật khẩu của lượt. Không mật khẩu thật nào trong golden.
- Bước `truoc` mới, mọi bước chỉ chạy trên Redis DB 15 hay database `schema_selftest_<12 hex>` (chốt tên như 2a):
  - `redisLenh: [lệnh, đối số…]`: một lệnh ghi đơn giản trên một key của DB 15, chỉ trong allowlist 8 lệnh `authdiff.LenhRedisDuoc` (`SET`, `HSET`, `ZADD`, `SADD`, `INCR`, `EXPIRE`, `PEXPIRE`, `DEL`; chữ hoa, đúng như liệt kê; cùng danh sách ở `golden.LenhRedisDuoc`, `LENH_REDIS_DUOC` của `scripts/capture-golden.sh` và `p-auth-offline.mjs`, test khoá bằng nhau) — vd. `HSET tb:login:<ip> tokens 0 updated <ms>`, `SET login_attempts:email:<e> 5 EX 900`, `SET … "0x14"`. Lệnh ngoài danh sách (xuyên DB hay toàn server: `SWAPDB`, `SELECT`, `MOVE`, `FLUSHALL`, `FLUSHDB`, `CONFIG`, `EVAL`…) bị từ chối trước khi gửi (script và probe: exit 2 trước khi mở kết nối; Go: lỗi của bước dựng) (§19 mục 10);
  - `suaUser: {id, status?, deleted?, password?}` (`password` chỉ nhận chuỗi giữ chỗ không phải bcrypt);
  - `idUserMoi: <uuid>`: `ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT '<uuid>'::uuid` trước request đích, trả về `public.uuid_generate_v7()` sau đó. Nhờ vậy `sub` của token, key `user_sessions:<uid>` và audit tất định, so trùng byte như A44. Không dùng ở ca đua (§12.5.4);
  - `commitLoi: true`: tạo constraint trigger hoãn (§12.5.4) trước, xoá sau request đích;
  - `loginSai: {email, lap?}`: login với mật khẩu sai `lap` lần (mặc định 1), mỗi lần nhận 401 (bước `login` của `chayBuoc` bắt 201).
  - Bước `dangKy` dự kiến ở bản soạn không cần (ca `trung` dùng email seed có sẵn), không có trong `BUOC_AUTH_OFF`.
- `bcryptRounds`: probe đọc `PROBE_BCRYPT_ROUNDS` (mặc định 10 như hiện nay) và ghi vào golden. Replay đặt `cfg.BcryptRounds` theo đó.
- `dbSau` (mới): dòng `iam.users` của email trong thân request đích (so phân biệt hoa thường, `docUser` của probe, cùng cột và thứ tự với `authdiff.DocUser`; thân không có email ⇒ `[]`). Cột `password` ghi `matKhau: {phienBan, cost, khopMatKhauThu, khop72Dau}` (§10.3 mục DB): `khopMatKhauThu` là bcrypt khớp mật khẩu của thân (vắng thì mật khẩu của lượt), `khop72Dau` là khớp 72 byte đầu của nó (ca `mat-khau-dai`); hash không phải bcrypt ⇒ `{phienBan: "khac", cost: 0, …false}`. Dòng `platform.audit_logs` theo `correlation_id` nằm ở trường `audit` như 2a, không ở `dbSau`.
- Đầu mỗi mục: nạp lại seed, xoá mọi user ngoài seed, trả default cột `id`, xoá trigger thử (bước đặt lại hiện có chỉ `ON CONFLICT DO UPDATE`, không xoá dòng thừa).
- `--kiem` mở rộng như §12.5.2.

| Route | Mục |
|---|---|
| login | `ok` (USER); `seller` (34 quyền); `admin` (62); `perms-vang` (dựng lại; vết bỏ `MULTI`/`EXEC`); `dem-cu` (email = 3, ip = 7 ⇒ `DEL` trả 2); `duoi-phien` (5 login trước, `tienDongHo 60001` rồi login thứ 6 ⇒ đuổi phiên cũ nhất, blocklist 900); `user-khoa` (`status 0`, `deleted 1` ⇒ 201, NB-036); `sai-mat-khau`; `sai-dem-4` (email = 4 ⇒ `INCR` = 5, không `EXPIRE`, giữ TTL cũ); `khong-co-user` (`entity_id` = email lạ, `user_not_found`); `email-hoa` (key riêng, NB-041); `khoa-email-that` (5 bước `loginSai`, `tienDongHo 60001`, lần 6 đúng mật khẩu ⇒ 401 khoá); `khoa-email` (`redisLenh` = 5); `khoa-ip` (= 20, sai mật khẩu); `khoa-ca-hai` (thắng: khoá email); `dem-hex` (ip = `"0x14"` ⇒ khoá IP); `dem-la` (email = `"abc"`, sai mật khẩu ⇒ `INCR` lỗi ⇒ 500, không audit); `429` (bước `loginSai` `lap` 5 cùng IP, request đích là lượt 6 ⇒ 429 RateLimit: vẫn `ZADD`, không `EVALSHA`, không `X-RateLimit-*`); `tb-can` (`HSET tokens 0` ⇒ 429 TB + `Retry-After`); `dto` (`{}`, có `X-RateLimit-*`, không `GET`); `email-surrogate` (500); `sau-mang-t1`, `sau-object-t1` (T − 1 tầng ⇒ 400 DTO như Nest lạnh), `sau-4000`, `sau-50000` (500; §12.8 mục 1, T đo ở Task 2 của §12.7); `urlencoded` (thân urlencoded đúng mật khẩu: Nest 201 + `Set-Cookie`, Go 400 `Email không được để trống`; `lechCoChuY` ID-023); `khong-xff` (`lechCoChuY` ID-005: key `login_attempts:ip:`, `tb:login:`, `ip_address`, `new_value.ip`) |
| register | `ok` (`idUserMoi`; dòng `iam.users`, audit `{"email":"us***@…"}`, vết); `mat-khau-dai` (100 ký tự: hash khớp cả 100 lẫn 72 đầu); `perms-vang`; `ten-surrogate` (DB nhận U+FFFD; chốt §14); `email-quoted` (`"a@b"@…` ⇒ mask `"a***@b"`); `email-unicode` (`nguyễn@…` ⇒ `ng***@…`); `email-hoa` (email seed viết hoa ⇒ 201, NB-041); `trung` (409, không bcrypt, `ROLLBACK`, không Redis); `ten-nul` (500, `ROLLBACK`, không Redis); `commit-loi` (500; Redis đã ghi, NB-045; Nest có dòng audit, Go không: `lechCoChuY` ID-031); `429` (bước `redisLenh` `ZADD` mười member vào `rate_limit:<ip>:/api/v1/auth/register` rồi `EXPIRE` 61; request đích là lượt 11 ⇒ 429, vẫn `ZADD`); `dto` (`{}`); `email-surrogate` (500); `urlencoded` (`lechCoChuY` ID-023) |
| production | `auth-off-prod-login-ok`, `auth-off-prod-register-ok` (`NODE_ENV=production`, `cfg.Env = production`: vị trí `Secure`) |

Replay CI: `cmd/api/golden_auth_test.go` (job `integration`) dựng DB test + `dbTruoc`, đặt `password` của tài khoản seed bằng bcrypt (Go sinh, cost `bcryptRounds` của mục) của mật khẩu lượt thay cho `«matkhau»` (như `BenGo` của authdiff, §12.5.5), nạp `redisTruoc`, `SCRIPT LOAD` Lua token bucket trước request (như `onModuleInit` của `TokenBucketRedisStore`, `token-bucket-redis.store.ts:27-34`), để `vetRedis` có đúng một `EVALSHA` chứ không thêm `EVAL` khi Redis CI trống. So status, header không volatile, thân, `Set-Cookie`, `vetRedis`, `redisSau`, `dbSau`, audit theo §10.3.

#### 12.5.4 DB test, trigger tạm cho `COMMIT` lỗi, đua P2002

- **Trigger** (chỉ trên database `schema_selftest_<12 hex>`; probe và Go kiểm tên DB trước):

```sql
CREATE FUNCTION public.thu_2b_commit_loi() RETURNS trigger LANGUAGE plpgsql
  AS $$ BEGIN RAISE EXCEPTION 'thu 2b: commit loi'; END $$;
CREATE CONSTRAINT TRIGGER thu_2b_commit_loi AFTER INSERT ON iam.users
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2b_commit_loi();
```

  Trigger hoãn chỉ chạy lúc `COMMIT`, nên INSERT qua, Redis đã ghi, rồi `COMMIT` lỗi `P0001`. Dọn bằng `DROP TRIGGER`, `DROP FUNCTION` sau mục. Không dùng `pg_temp` (trigger gọi từ phiên khác).
- **Đua P2002 (NB-044).** Hai `DangKy` cùng email mới, lịch tất định: A `BEGIN`, `SELECT` (vắng); B `BEGIN`, `SELECT` (vắng, A chưa commit); A INSERT, Redis, `COMMIT`; B INSERT ⇒ 23505 ⇒ `ROLLBACK`, 500. Kỳ vọng: A 201, B 500; chỉ có lệnh Redis của A; một dòng `iam.users`; một dòng `user.registered`; B đã chạy bcrypt.
  - Oracle: `p-auth-offline.mjs --dua-dangky` giữ query `COMMIT` của A và `INSERT` của B bằng hook trên query của pg (mẫu `--dua`) ⇒ `internal/iam/auth/testdata/dua-dangky.jsonl` (một dòng, sinh có `mkdir -p`). Sinh ở Task 2 (§12.7), trước task cài register; tái tạo bằng `TestProbeAuthOffline_DuaDangKyTaiTaoOracle` (`test/integration/probe_auth_offline_test.go`, dung sai như §18 mục 9).
  - Go: `TestDangKy_DuaP2002_KhopOracle` (`internal/iam/auth`, Postgres DB test + Redis DB 15) chèn điểm dừng qua `txDangKy`. Không đặt `idUserMoi` ở ca này (hai INSERT cùng id sẽ đụng khoá chính trước).
- `TestDangKy_CommitLoi_PhienMoCoiKhongAudit` (ID-031, NB-045) và `TestDangKy_AuditSauCommit` (thứ tự: audit chỉ được gửi sau khi `commit` trả nil).
- **Oracle thời hạn tx** (§12.3). `p-auth-offline.mjs --han-tx` chạy register thật của app offline (cấu hình production, 5 s/2 s) qua năm ca: bcrypt trễ `timeout` + 1 s; lệnh Redis đầu của `generateTokens` trễ `timeout` + 1 s; một phiên `pg` riêng giữ INSERT cùng email chưa commit tới `timeout` + 2 s rồi `ROLLBACK`, hay rồi `COMMIT`; 30 tx giữ đủ pool `PrismaPg` tới `maxWait` + 3 s. Mỗi ca một dòng `internal/iam/auth/testdata/han-tx-node.jsonl`: câu tx lỗi, mã (`P2028`/`P2002`), có `ROLLBACK` ở hạn không, status, msg, vết lệnh Redis (chuẩn hoá §10.3), số dòng `iam.users` của email, số dòng audit `user.registered`. Không ghi mốc ms. Sinh ở Task 2 (§12.7); tái tạo bằng `TestProbeAuthOffline_HanTxTaiTaoOracle`.

#### 12.5.5 authdiff (V3)

`TestAuthdiff_2b` (`cmd/api/authdiff_test.go`, `RUN_AUTHDIFF=1`). Phía G gọi Go cho MỌI route: refresh, logout đã cắt; login, register là route của lát (phân công sau cắt, A44). `RouteChuaCat` của 2b rỗng. `TestAuthdiff_2a` chạy lại làm hồi quy với bước login ở G cũng là Go (refresh 133, logout 112 cặp, 0 diff). Mỗi biến thể 7 cặp. Mỗi bên một database cho cả lượt.
- `BenGo` đặt `password` của tài khoản seed trên DB của G = bcrypt (cost 10, sinh bằng Go) của mật khẩu lượt.
- `cfg.BcryptRounds` = `PROBE_BCRYPT_ROUNDS` của app N.
- Thao tác dựng mới chạy trên DB của từng bên: `RedisLenh`, `SuaUser`, `IDUserMoi` (uuid khác nhau theo cặp, cùng giá trị ở N và G).
- Dump DB: dòng `iam.users` theo email của cặp (password ở dạng `{phienBan, cost, khopMatKhauThu}`).

| Route | Biến thể (≥ 5 cặp mỗi biến thể) | Cặp |
|---|---|---|
| login | `ok`, `ok-seller`, `ok-admin`, `ok-perms-vang`, `ok-dem-cu`, `ok-duoi-phien`, `ok-user-khoa`, `sai-mat-khau`, `sai-dem-4`, `khong-co-user`, `email-khac-hoa`, `khoa-email` (đúng mật khẩu), `khoa-ip` (đúng mật khẩu), `khoa-ca-hai`, `dem-hex`, `dem-la-500`, `dto-400`, `email-surrogate-500`, `than-ngoac`, `429`, `tb-can` | 21 × 7 = 147 |
| register | `ok`, `ok-mat-khau-dai`, `ok-perms-vang`, `ok-ten-surrogate`, `ok-ten-khoang-trang`, `ok-email-hoa`, `ok-email-quoted`, `trung-email`, `dto-thieu-ten`, `dto-email-sai`, `dto-key-la`, `dto-mang`, `email-surrogate-500`, `ten-nul-500`, `than-ngoac`, `429` | 16 × 7 = 112 |

Ca có mã sai khác (`urlencoded`, `khong-xff`, `commit-loi`) và ca độ sâu không nằm trong authdiff: chúng khoá ở golden offline với `lechCoChuY`. Đua P2002 khoá bằng test lịch tất định (§12.5.4).

#### 12.5.6 Ma trận xuyên backend (V4)

`cmd/api/auth_xuyen_backend_test.go` thêm X2, X5, X8 và mở rộng X4, X7. N là Nest sống `:8100`, G là router Go trong tiến trình với `.env` dev. Ghi trên dev chỉ qua request API thật (kể cả `login_attempts`, audit `user.login.*` do login@G ghi) và `DEL perms:USER` của X7 (§10.7). Không có X9 (A32).

| Mã | Tài khoản | Kịch bản | Kỳ vọng |
|---|---|---|---|
| X2 | `user_049986` | login@G → GET@N (A0) → refresh@N (R0) → GET@G (A1) → GET@N (A0 cũ) → logout@N (A1, XSRF của refresh@N) → GET@G (A1) → refresh@G (R1) | như X1; audit `user.login.success` do Go ghi, `ip_address` = XFF |
| X4 (thêm) | `user_049989` | login@G rồi refresh@N trong cùng giây `iat` (thử lại tới khi cùng giây) | cookie và access mới trùng byte cái cũ (NB-032 phần login) |
| X5 | `user_049987` (thứ tự N,G,N,G,N,G), `user_049988` (G,N,G,N,G,N) | 6 login cách nhau ≥ 1,1 s | `ZCARD` = 5; phiên score nhỏ nhất bị xoá bởi backend của lượt thứ 6, blocklist 900; access của phiên đó ⇒ 401 `Phiên đăng nhập đã bị thu hồi` ở cả N và G |
| X7 (thêm) | `user_049985` | `DEL perms:USER` → login@G (Go dựng lại) → login@N; rồi `DEL perms:USER` → login@N → login@G | hai mảng 22 quyền trùng thứ tự; `TYPE`, `OBJECT ENCODING`, TTL như nhau |
| X8 | xoay vòng `user_049971…049980` | sai@N, sai@G, sai@N, sai@G, sai@N (lượt 5 vẫn `Email hoặc mật khẩu không chính xác`), rồi đúng mật khẩu@G | lượt cuối 401 `Tài khoản bị tạm khóa…`; `login_attempts:email` = 5, TTL ≤ 900 và ≥ 900 − (thời gian từ lần sai đầu) − 3 s; 5 dòng `user.login.failed` (`user_id` NULL, `wrong_password`); `ZCARD` = 0 |

- **XFF mỗi lần login.** Login bị chặn ở lượt 6 trong 60 s cùng IP (RateLimit 5/60 s, đếm cả 400 và 401) và có TokenBucket `login` cap 5, nạp 0,083 token/s; key dùng chung giữa N và G. Lát 2a cấp một XFF cho cả kịch bản (`capXFF`, `auth_xuyen_backend_test.go:433-448`, gọi ở `:516`), nên X5 (12 login) và X7 (3 login cũ ở `:265`, `:279`, `:287` cộng 4 login mới) sẽ ra 429. Luật 2b: **mỗi request login, ở N hay G, đúng hay sai, lấy XFF mới bằng `capXFF` ngay trước khi gửi** (X4 lấy trước `choDauGiay`, để lệnh EXISTS không lấn vào giây `iat`). GET, refresh, logout sau đó dùng XFF của lần login gần nhất. Mỗi XFF vì vậy nhận 1 login (RateLimit 1/5, TokenBucket còn ≥ 4 token), ≤ 2 refresh (ngưỡng 20/60 s) và `login_attempts:ip` ≤ 1 (chỉ X8 sai). `audit_logs.ip_address` và `new_value.ip` so với XFF của chính request login đó.
- **Đủ XFF.** Số login mỗi lượt: X1 1, X2 1, X3 2, X4 ≤ 10 (≤ 5 lần thử mỗi chiều), X5 12, X6 2, X7 7, X8 6; tổng ≤ 41, cổng `-count=3` ≤ 123. `capXFF` bỏ XFF còn key `rate_limit` (61 s), `tb:login` (120,5 s) hay `login_attempts:ip` (1 giờ, ≤ 5 XFF mỗi lượt, đều do X8), nên dải 254 địa chỉ đủ. Hết XFF sạch ⇒ Fatal như hiện nay.
- **X8.** Tài khoản chọn là tài khoản đầu tiên của dải có `login_attempts:email:<email>` vắng (GET chỉ đọc). Hết tài khoản rảnh ⇒ Fatal kèm thời điểm khoá hết hạn. Khoá 15 phút để nguyên (không ghi Redis dev ngoài API); `Cleanup` không cần logout vì không có phiên.
- **Một subtest mỗi mã.** Phần thêm của X4 (login@G → refresh@N, tài khoản `user_049989`) chạy trong thân subtest `X4` sau phần 2a; phần thêm của X7 (4 login) chạy trong thân subtest `X7`; hai tài khoản của X5 cùng trong subtest `X5`. Không `t.Run` con. `TestAuthXuyenBackend` gọi X1…X8 theo thứ tự.
- `049990` dự trữ; smoke dùng `user_04999x` (§12.6).
- Lệnh cổng: `go test ./cmd/api -run 'TestAuthXuyenBackend/X[1-8]$' -count=3 -v`. Đạt khi có 24 dòng `--- PASS: TestAuthXuyenBackend/X<n>` (8 × 3), không đếm theo `ok`. **DoD SP2 mục 1 đóng ở đây.**

#### 12.5.7 Test Go của route (trọng tâm review)

- Vết và đồng hồ trên router thật (Redis DB 15, DB test): `TestAuthLogin_RouterThat_VetVaDongHo` (9 lần đọc), `TestAuthLogin_RouterThat_NhanhLoi` (khoá, sai, 400, 500 surrogate, `INCR` lỗi, 429 RateLimit không `EVALSHA`), `TestAuthRegister_RouterThat_VetVaDongHo` (8 lần), `TestAuthRegister_RouterThat_409KhongBcrypt`.
- A37: `TestAuthLogin_RouterThat_ClientNgatTruocGuard_VanDem`, `TestAuthRegister_RouterThat_ClientNgatTruocGuard_VanCommit`.
- NB-032: `TestDangNhap_RoiLamMoiCungGiay_TrungByte`, `TestDangKy_RoiLamMoiCungGiay_TrungByte` (đồng hồ giả).
- NB-042: `TestTangDem_ExpireLoi_KeyKhongTTL` (hook Redis làm `EXPIRE` lỗi ⇒ key không TTL, 500).
- Thời hạn tx (§12.3), Postgres DB test + Redis DB 15, `hanTx` tiêm nhỏ (vd. `cho` 200 ms, `tong` 300 ms), móc `bamMatKhau` chậm, móc Redis chậm, phiên `pg` riêng giữ khoá email, pool cạn: `TestDangKy_HanTx_KhopOracle` (năm ca của `han-tx-node.jsonl`: câu lỗi, status, msg, vết Redis, dòng `iam.users`; audit theo ID-031, Go không có dòng nào), `TestDangKy_HetHan_RollbackDungHan` (`ROLLBACK` tới DB ở hạn, không chờ service: phiên khác chèn được cùng email trong lúc service còn băm), `TestHanTx_TheoEnv` (`production` ⇒ 2 s/5 s; `development`, `test` ⇒ 10 s/300 s).
- Luật router: `TestRouter_RoutePublicKhongTra401`, `TestRouter_RouteKhongPublicTra401` (`cmd/api`) và luật (c)/(d) gồm hai route mới; `TestPublicRLTB_ThuTu` (429 RateLimit không chạm TB; 400 handler có `X-RateLimit-*`).
- Bất biến 2a vẫn áp: token Go phát có `role` hợp lệ, mốc phiên số nguyên ms, `refresh_token` 64 hex thường.

### 12.6 Thứ tự cắt, quan sát, rollback

Cùng runbook "Route auth POST" của `docs/cutover-log.md`; plan thêm mục "lát 2b: login rồi register" vào đó.

1. **PR cắt login** (sau khi PR lát 2b merge):
   - tiền đề như 2a: `dist` đúng tiến trình `:8100`, Node v24.15.0, `SEED_USER_PASSWORD`, target Prometheus `flash-sale-api-go` UP, Go api `:8180` chạy lại từ master;
   - cổng QĐ7 chạy trên đầu master: secret khớp; `TestAuthdiff_2b` (login ≥ 100 cặp) và `TestAuthdiff_2a` (hồi quy), 0 diff, không dòng "SAI KỲ VỌNG"; `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle,DuaDangKyTaiTaoOracle,HanTxTaiTaoOracle}` đều `--- PASS`; X1–X8 ×3 (24 dòng PASS); golden CI xanh; `kiemphien` SẠCH;
   - một dòng `routes.yaml`, một dòng bảng cutover-log (cột `match` = số cặp authdiff của login, `diff` = 0, ghi chú "X1–X8 ×3"); merge xong `kill -HUP` proxy.
   - Smoke: trước HUP `POST :8180/api/v1/auth/login` thân `{}` ⇒ 400 `Email không được để trống` + `X-RateLimit-Limit: 5`. Sau HUP qua `:8000` cùng request ⇒ không `ETag` (ID-001). Một vòng login@Go qua `:8000` bằng `user_049991` ⇒ 201, hai `Set-Cookie`, 22 quyền; refresh rồi logout qua `:8000`.
2. **Quan sát sau cắt login trên dev: phiên tải chủ động** thay 24 giờ (chủ dự án chốt 2026-10-06). 20 tài khoản `user_049901…049920`, mỗi tài khoản một XFF, chạy đồng thời, ≤ 5 login mỗi 60 s mỗi IP. Mỗi tài khoản: một login sai mật khẩu, login đúng (xoá bộ đếm), refresh vài lần, logout. Cộng 10 login email không tồn tại `sp2-khong-co-<n>@flashsale.test` (đường dummy cost 12; để lại `login_attempts:email` ≤ 15 phút và audit `user_not_found`, đều qua API).
   - Đạt khi: 0 lỗi 5xx; mọi response login không `ETag`; counter `http_requests_total` của Go khớp số request; audit `user.login.success` = số login đúng, `user.login.failed` = số login sai, `ip_address` là XFF; `login_attempts:email` của 20 tài khoản vắng sau login đúng; `ZCARD user_sessions` = 0 sau logout; `kiemphien` SẠCH.
   - Ghi p50/p95 của login (bcrypt cost 10 của user seed, cost 12 của dummy) và CPU của Go api (bcrypt không giới hạn song song, §14).
   - `kiemphien` mở rộng (chỉ đọc): `login_attempts:*` là số nguyên ≥ 1, có TTL (≤ 900 với email, ≤ 3600 với ip).
3. **PR cắt register** sau khi login chạy ổn: cùng cổng (`TestAuthdiff_2b` register ≥ 100 cặp; X1–X8 ×3 hồi quy). Smoke: trước HUP `:8180` thân `{}` ⇒ 400; sau HUP qua `:8000` register `user_049900@flashsale.com` ⇒ 409 `Email đã tồn tại`, không `ETag` (không ghi DB). Phiên tải sau cắt: theo §12.8 mục 2.
4. **Rollback:** revert đúng dòng `routes.yaml` + `kill -HUP`, thêm dòng `go → nest`. State không hoàn tác:
   - phiên Go tạo sống 7 ngày; blocklist ≤ 15 phút; `login_attempts:*` ≤ 1 giờ; `tb:login:*` ≤ 2 phút; audit vĩnh viễn; cookie trình duyệt 7 ngày;
   - **user do Go đăng ký ở lại `iam.users`**: tiền tố `$2b$`, cost `BCRYPT_ROUNDS`, `created_at` = `updated_at` ms. Nest đăng nhập được (bcrypt chéo đã khoá, §12.5.1);
   - phiên mồ côi của register `COMMIT` lỗi (NB-045) tra bằng log `auth.phat_phien`, thu hồi bằng `kiemphien -thu-hoi` khi chủ dự án duyệt (ghi Redis dev, luật dừng 2);
   - Go từng ghi dòng `iam.users` hỏng thì sửa cần ghi DB dev ⇒ dừng hỏi chủ dự án. Golden khoá đúng dạng cột trước khi cắt.

### 12.7 Trình tự task gợi ý và DoD

Thứ tự gợi ý cho plan 2b. Cột "Cần": `NODE` = Node 24.15 + `dist` offline; `NEST` = Nest `:8100` sống; `DB15` = Redis DB 15 và database test (dưới khoá file chung, §18 mục 2). Nguyên tắc: thứ gì đo trên Nest (ngưỡng T, oracle đua, oracle thời hạn tx) được đo ở Task 2, trước task dùng nó.

| # | Task | Phụ thuộc | Cần | Track |
|---|---|---|---|---|
| 1 | Nền: M1 config, M2 bucket `login` + subject latin1, M3 `PublicRLTB`, M4 envelope WTF-8, M12 `go.mod` | — | DB15 | giai đoạn 0 |
| 2 | Probe và oracle Node offline, không cần code Go của 2b (app offline 2a đã có `AuthController` thật với route register): (a) `p-auth-offline.mjs --do-sau`: thân lồng sâu tới login và register, mỗi điểm đo một tiến trình lạnh, mọi hình dạng của corpus ⇒ `internal/platform/jsquery/testdata/do-sau-node.jsonl`, chốt T = ngưỡng nhỏ nhất (§12.8 mục 1); (b) `--dua-dangky` ⇒ `dua-dangky.jsonl` + `TestProbeAuthOffline_DuaDangKyTaiTaoOracle` (§12.5.4); (c) `--han-tx` ⇒ `han-tx-node.jsonl` + `TestProbeAuthOffline_HanTxTaiTaoOracle` (§12.3, §12.5.4) | — | NODE, DB15 | giai đoạn 0, song song với 1 |
| 3 | M5 schema thân + `isEmail` + độ sâu (T của Task 2); corpus `p-auth-dto.mjs` | 1 (M4), 2 (a) | NODE | song song A |
| 4 | M6 `maskPiiDeep` trong `Bo.Ghi`; corpus `p-pii.mjs` | 1 | NODE | song song B |
| 5 | M7 bcrypt + `SinhDummy` (sinh ở `run()`); corpus `p-bcrypt.mjs`, kiểm chiều Go → Node | 1 | NODE | song song C |
| 6 | M8 `login_attempts` + `parseIntJS`; corpus `p-login-dem.mjs`; M9 sqlc `UserTheoEmail`, `TaoUser`, `txDangKy`, `hanTx` + integration | 1 | NODE, DB15 | song song D |
| 7 | Login: `dto.go`, `service.DangNhap`, `handler.login`, `Mount`, `wire_iam.go`, `publicRoutes`, `csrfMienGo`, test login của §12.5.7 | 3, 4, 5, 6 | DB15 | tuyến tính |
| 8 | Register: `service.DangKy`, `handler.register`, `COMMIT` lỗi, đua P2002 phần Go (so `dua-dangky.jsonl`), thời hạn tx (so `han-tx-node.jsonl`), test register của §12.5.7 | 2 (b, c), 7 | DB15 | tuyến tính |
| 9 | Golden sống V1: `auth-login-*`, `auth-register-*`, chụp lại `validation-*`, dòng seed `user_049900`, gỡ `notServedYet` | 7, 8 | NEST, DB15 | tuyến tính |
| 10 | App offline: bước `truoc` mới, `«matkhau»`, `bcryptRounds`, `dbSau`, đặt lại DB, `--kiem` login/register; golden offline + replay CI | 2 (cùng file probe), 9 (`--kiem` cần ≥ 3 golden sống mỗi route) | NODE, DB15 | tuyến tính |
| 11 | authdiff `TestAuthdiff_2b` + hồi quy `TestAuthdiff_2a` với G = Go | 10 | NODE, DB15 | tuyến tính |
| 12 | Ma trận X: X2, X4 thêm, X5, X7 thêm, X8, luật XFF mỗi lần login (§12.5.6); `kiemphien` kiểm `login_attempts` | 7, 11 | NEST | tuyến tính |
| 13 | Sổ NB/ID; spec gốc; runbook cutover-log mục 2b; memory | mọi task | DB15 (cổng) | cuối |

- **Song song:** Task 1 và 2 chạy cùng lúc (giai đoạn 0). Sau Task 1, bốn track A–D (Task 3–6) chạy song song; Task 3 chờ thêm T của Task 2. Từ Task 7 trở đi tuyến tính.
- **Cần Nest `:8100`:** Task 9, 12. **Cần Node offline:** Task 2, 3, 4, 5, 6, 10, 11. Task 2 không gọi `:8100`.
- **Đo trước khi dùng:** T (Task 2) có trước M5 (Task 3); `dua-dangky.jsonl` và `han-tx-node.jsonl` (Task 2) có trước test register (Task 8). Hành vi thời hạn tx đã đo ở addendum (Node offline mục 9); Task 2 đưa nó thành oracle tái tạo được, Task 8 cài theo §12.3.

Bài học quy trình của 2a áp cho plan 2b:
- **Workflow tạo worktree từ master, không từ nhánh spec.** Hợp đồng soạn plan ghi GỐC = commit cuối của `sp2b-spec` (spec + addendum). Bước đầu của mỗi track: `git merge --ff-only <GỐC>` (worktree mới) hay `git reset --hard <GỐC>` (worktree tái dùng), rồi kiểm `git merge-base --is-ancestor <GỐC> HEAD`. Thiếu bước này thì track chạy trên cây không có addendum.
- **Bộ kiểm byte của plan và `ap-khoi.py`.** Plan sinh từ cây thực nghiệm chạy xanh, kiểm bằng bộ kiểm byte (`kiem_plan_ghep.py` của 2a). Implementer áp khối bằng `ap-khoi.py` theo Step, không chép từ cây tham chiếu. Ngoại lệ có chủ đích như ruling Task 11/12 lát 2a: file sinh không tất định (golden `auth-off-login-*`, `auth-off-register-*`, oracle `dua-dangky.jsonl`, số đo `do-sau-node.jsonl`) lấy từ cây tham chiếu và kiểm theo dung sai, không theo sha256. Khối sinh có `mkdir -p`. Khối cổng không có dòng `cd` vào worktree soạn plan.
- Task 9 và 12 gọi Nest `:8100`, kiểm secret trước; cổng không nghe thì chờ (30 s/lần, tối đa 30 phút) rồi BLOCKED phần đó.
- Mọi `make test-int` chạy `env -u RUN_CROSS_BACKEND -u RUN_AUTHDIFF`.

**DoD PR lát 2b:**
1. CI xanh 3 job; golden sống và offline của login, register xanh; corpus §12.5.1 xanh.
2. `test/arch` xanh; router test luật (b), (c), (d) xanh với hai route mới.
3. authdiff trên đầu nhánh: login ≥ 100 cặp, register ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff; `TestAuthdiff_2a` hồi quy 0 diff; bảng dán vào PR.
4. X1–X8 xanh 3 lần liên tiếp (24 dòng PASS); output dán vào PR. DoD SP2 mục 1 đóng.
5. Sổ `docs/nest-bugs.md`: NB-032 (phần login, register), NB-036 (phần login), NB-039…NB-046, NB-056. `docs/intentional-diffs.md`: ID-031, ID-034, ID-035; mở rộng ID-001 (login, register), ID-005 (`rate_limit:<ip>:/api/v1/auth/login`, `rate_limit:<ip>:/api/v1/auth/register`, `tb:login`, `login_attempts:ip`, `ip_address`, `new_value.ip`), ID-008 (login, register: Redis sập), ID-023 (hiệu ứng ở login, register), ID-029 (Phạm vi thêm login, register; cột Test thêm test dựng lại `perms` của 2b, vd. `auth-off-login-perms-vang`, `auth-off-register-perms-vang`, bên cạnh test 2a). Mỗi dòng có test khoá nó (§12.5).
6. Probe và oracle: `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle,DuaDangKyTaiTaoOracle,HanTxTaiTaoOracle}` đều `--- PASS`.
7. Thời hạn tx của register: `TestDangKy_HanTx_KhopOracle`, `TestDangKy_HetHan_RollbackDungHan`, `TestHanTx_TheoEnv` xanh.
8. `kiemphien` sạch trên dev trước khi mở PR.
9. Quét bí mật trên mọi file của diff: giá trị `.env`, regex JWT, regex hash bcrypt ⇒ rỗng.

**DoD mỗi PR cắt** (login, rồi register): cổng §10.6 chạy lại trên đầu master; dòng cutover-log; smoke §12.6; phiên tải đạt; `kiemphien` sạch sau cắt.

### 12.8 Điểm chủ dự án đã chốt (2026-10-06)

1. **Thân request lồng sâu tới login/register ⇒ ID-034 (phương án (a)).** Nest 500 (`RangeError` của `stripProtoKeys`/class-transformer đệ quy) ở độ sâu phụ thuộc hình dạng và trạng thái JIT (tiến trình lạnh: mảng ~1218–1269 tầng, object ~2186; nóng: ~3332–3692; số đo Node offline của addendum). Go: 500 `Internal server error` khi độ sâu thân (số tầng mảng/object, tính cả gốc) ≥ T cố định, kiểm trước whitelist; T = ngưỡng lạnh nhỏ nhất đo bằng app offline trên các hình dạng của corpus (đo ở Task 2 của §12.7, trước task cài M5; dự kiến ~1200). Corpus khoá T − 1 (400 như Nest lạnh) và ≥ 4000, 50000 (500); dải giữa ghi `khongTatDinh`, không so. Dòng ID-034 vào sổ cùng test ở plan 2b.
2. **Phiên tải chủ động sau khi cắt register KHÔNG tạo user trên DB dev (phương án (a), giữ QĐ2/A32).** Chỉ chạy đường không ghi DB: 400 (DTO), 409 (email seed có sẵn, vd. `user_049900@flashsale.com`), 429, cộng login/refresh/logout như phiên tải login. Đường 201 có bằng chứng ở golden offline V2 và authdiff V3 (Nest thật chạy offline trên DB test) cùng bcrypt chéo; register 201 thật đầu tiên trên Go là lần người dùng thật đăng ký.
3. **Rò kết nối của Prisma khi bỏ transaction vì `maxWait` ⇒ ghi sổ NB-056, Go KHÔNG port ⇒ ID-035** (an toàn dữ liệu, ngoại lệ QĐ3). Prisma 7.8 ở production (`maxWait` 2 s < `connectionTimeoutMillis` 10 s): transaction bị bỏ vẫn nằm trong hàng chờ pool; có kết nối thì `BEGIN` rồi trả kết nối về pool không `ROLLBACK` — kết nối kẹt `idle in transaction`, câu sau dùng nó có thể mất ghi (§14). Go: `Acquire` với hạn `maxWait` (production 2 s, khác 10 s); quá hạn ⇒ 500 như Nest mà không câu SQL nào (không `BEGIN`); transaction lỗi hay quá `timeout` luôn `ROLLBACK` rồi mới trả kết nối. Status, msg, vết Redis như Nest. Test khoá ở dòng ID-035 của `docs/intentional-diffs.md`.

Các điểm còn lại addendum tự quyết vì chỉ sửa Go cho khớp Nest hay chi tiết hoá (không chạm QĐ/A):
- subject IP theo latin1 của RateLimit/TokenBucket (M2);
- envelope WTF-8 (M4);
- thời hạn transaction theo `cfg.Env` (§12.3): đã đo bằng Node offline (mục 9 đầu §12), Go mô phỏng đủ năm ca; riêng chỗ rò kết nối của Prisma khi bỏ tx vì `maxWait` không mô phỏng — chủ dự án đã chốt 2026-10-06, mục 3 ở trên;
- dummy tiêm cho test (M7);
- Joi `0.001` (sửa mô tả 1).

## 13. Lát 2c: RBAC/policies và anonymize

Lát 2c port `POST /api/v1/auth/:userId/anonymize` sang Go cùng phần **kiểm quyền** của RBAC (PoliciesGuard), rồi cắt route đó (A15). Đây là route đầu tiên chạy Policies đầu-cuối ở Go và là route cuối của SP2. Lát 2a, 2b đã merge và đã cắt: refresh (#30), logout (#31), login (#33), register (#34); master `3208c27`. 2c dùng lại nguyên nền đã có: `guard.ProtectedCSRF(guard.JWTLai())` của logout, `iam/rbac` (`QuyenCuaRole`, `dungLai` bằng `MULTI`), `platform/jsbody` (Value lười, §18 mục 11), `httpx.ChuoiJSONNode` và bộ ghi `JSON.stringify` của `platform/audit` (`ghiMask`, `soJS`), `testredis.DB15`, `test/testdb`, app offline `p-auth-offline.mjs`, `test/shadow/authdiff`, ma trận X, `kiemphien`. Mục này thay §13 cũ và chỉ chi tiết hoá §5.8, §8.2–§8.4, §10 cho 2c. Không đổi QĐ1–QĐ7 hay dòng A nào. Các điểm cần mã mới hay chạm chữ một dòng A đã được chủ dự án chốt ngày 2026-10-12, ghi ở §13.7; chỗ chữ spec cũ sai hay thiếu so với bằng chứng nằm ở §13.8.

**Nguồn.** Nest, đường dẫn từ `backend/src/`: `modules/auth/auth.controller.ts:119-128`; `modules/auth/services/user-anonymization.service.ts:27-77`; `modules/authz/authz.service.ts:31-57`, `:172-236`; `modules/authz/guards/policies.guard.ts:15-33`; `modules/authz/decorators/check-policies.decorator.ts:4`, `:15`; `common/guards/jwt-auth.guard.ts`, `rate-limit.guard.ts:26-45`; `common/csrf/csrf.guard.ts:17-36`; APP_GUARD ở `app.module.ts:133-134`, `throttler/throttler.module.ts:16`, `core/feature-flags/feature-flags.module.ts:21`, `common/csrf/csrf.module.ts:8`; `packages/shared-types/src/permissions.ts:29-283` (repo Nest). Prisma `@prisma/client` 7.8.0 `runtime/client.js`: dòng 2 `Fe` (nhận Decimal), dòng 10 `Ro`/`ko`/`Rc`/`kc` (lượt tuần tự thứ nhất của tham số), dòng 11 `fp`/`gp`/`Z`/`yp`/`K` (lượt hai và `JSON.stringify`); `@prisma/client-runtime-utils` 7.8.0 `dist/index.js:255-257` (`isObjectEnumValue`, khoá Symbol), `:2321-2323` (`isDecimalInstance`). KS2 M3 §0–§2, §5, §6, §8, phần B, H, L, phụ lục "Mảng 3 — authz"; bằng chứng thô `.superpowers/sdd/ks2/bang-chung/{authz,phan-bien-C1,phan-bien-C2,phan-bien-C3,phan-bien-authz-C4,phan-bien-c5}/`. Bài học 2b: ledger `.superpowers/sdd/2026-10-06-sp2b-login-register/progress.md`, §19, `docs/cutover-log.md` mục "Route auth POST" và "Lát 2b".

**"Node offline"** trong mục này là phép kiểm chạy lúc soạn addendum (2026-10-11; lượt sửa 1 và 2 ngày 2026-10-12), Node v24.15.0 trên `dist` và `node_modules` của repo Nest. Không gọi `:8100`, không mở kết nối Redis nào (Redis là bản giả trong bộ nhớ, ghi vết từng lệnh), Postgres chỉ là database tạm `schema_selftest_<12 hex>` tạo bằng `CREATE DATABASE … TEMPLATE template0` như `test/testdb` (schema `db/schema.sql`, `test/testdb/seed/rbac.sql`, `auth-seed.sql`, cộng ba dòng nạn nhân), kiểm tên trước mọi lệnh ghi, `DROP … WITH (FORCE)` khi xong. Kịch bản và output nằm ở `.superpowers/sdd/2026-10-11-sp2c-rbac-anonymize/addendum/bang-chung/` (git bỏ qua); plan dựng lại thành probe chính thức. Đã kiểm:
1. `k2c-anonymize-offline.mjs` → `k2c-anonymize-offline.out`, `k2c.jsonl`, `k2c-g.out`, `k2c-h.out`, `k2c-i.out`, `k2c-z.out`, `k2c-y.out`. App Nest offline dựng như `p-auth-offline.mjs`: `AuthController`, `UserAnonymizationService`, `AuthzService` thật (không `onModuleInit`), `PoliciesGuard`, 5 APP_GUARD theo thứ tự ADR-001, `ValidationPipe` như `main.ts`, `HttpExceptionFilter`, `TransformInterceptor`, middleware `forRoutes('*')`, `cookieParser`, `apiHelmet`, `trust proxy 1`. Prisma 7.8.0 + adapter-pg 7.8.0 thật trên database tạm. Request HTTP gửi thô qua socket để điều khiển `Content-Length`/`Transfer-Encoding`. Mỗi lớp `canActivate` của guard được bọc để ghi thứ tự chạy; câu SQL ghi qua móc `pg.Client.prototype.query`; mỗi lần đọc `Date` ghi kèm khung gọi. Các nhóm ca: (a) thân và `reason`, 29 ca; (b) dạng `userId`, 14 ca; (c) lỗi ghi, 2 ca; (d) Policies, role, CSRF, HEAD/GET, 23 ca; (e) vết Redis, 4 ca; (f) thứ tự guard, key `rate_limit`, 429, 3 ca; (g) `reason` có `$type`, `toJSON`, chuỗi 90 kB, 15 ca; (h) `__proto__` trong `reason`, 10 ca; (i) `String(reason)` ở dòng log, 6 ca; (z) nhánh Raw/`kc`/`Fe` của lượt một, role bool và object, HEAD, 31 ca; (y) lượt hai `Z()`, 25 ca; (x) bọc Raw dưới object giữ nguyên, cây Prisma không duyệt ở 40 000 tầng, giải `DateTime` hợp lệ, 10 ca (`k2c-x.out`).
2. `k2c-do-sau-cha.mjs` → `k2c-do-sau.out`, `k2c-do-sau-hinh2.out`, `k2c-do-sau-hinh3.out`: ngưỡng độ sâu của `reason` làm anonymize 500, mỗi điểm đo một tiến trình Node lạnh, tìm nhị phân, lặp 3 lần quanh ngưỡng. Cùng file: PG 16.14 (`max_stack_depth` 2MB) tự nhận jsonb mảng/object 10 000 tầng, từ chối 50 000 tầng (`54001 stack depth limit exceeded`).
3. `k2c-do-sau-nong.mjs` → `k2c-do-sau-nong.out`, `k2c-do-sau-nong2.out`, `k2c-do-sau-nong3.out`, `k2c-do-sau-nong4.out`: như mục 2, mỗi tiến trình chạy trước 0, 30 hay 150 request làm nóng.
4. `k2c-thu-tu-guard.cjs` → `k2c-thu-tu-guard.out`: `DependenciesScanner` của `@nestjs/core` 11.1.19 trên `AppModule` thật của `dist`, không dựng provider, env giả để Joi qua (không đọc `backend/.env`), mọi `net.connect` bị chặn. Ra thứ tự APP_GUARD và metadata của route anonymize.
5. `k2c-shared-types.cjs` → `k2c-shared-types.out`: `@flash-sale/shared-types` (dist, qua symlink trong `node_modules` của backend) so với `test/testdb/seed/rbac.sql`.
6. `k2c-go-proxy-khong-than.go.txt` → `.out` (Go 1.25, chỉ stdlib, loopback): `httputil.ReverseProxy` như `internal/proxy` chuyển POST không thân tới upstream thế nào.
7. `k2c-go-jwt-role.go.txt` → `.out` (golang-jwt v5.3.1 từ module cache, `GOPROXY=off`): struct `claims` của `platform/authn` (`Role string`) gặp `role` không phải chuỗi.
8. `k2c-client-cl0.mjs` → `.out` (loopback): Node `http.request` và Python `http.client` gửi POST không thân với `Content-Length: 0`.
9. `k2c-kiem-db.mjs` → `k2c-kiem-db-con-lai.out`: sau các lượt, đọc `pg_database` trong giao dịch `READ ONLY` có `statement_timeout`: không database thử nào còn lại. Mọi lượt của lần sửa 1 và 2 cũng in "đã DROP … còn: 0" (`*.stderr`).
10. `k2c-treo.mjs` → `k2c-treo.out` (NB-058). Cha tạo database thử, rồi chạy mỗi ca trong một tiến trình con `k2c-anonymize-offline.mjs` (`K2C_THAN`) với `spawnSync` hạn 20 s, `SIGKILL`; sau đó tự đọc dòng nạn nhân và audit.
    - Đối chứng `Decimal` `"1.50"`: 201 sau 0,6 s.
    - `Decimal` giả `toStringTag` với `d:[1,0]` và `d:[null]`: không trả, bị giết ở 20 s. Nạn nhân đã scrub (`deleted = 1`, `password = __anonymized__`), 0 dòng audit.

**Quy ước an toàn** (bài học 2b; sự cố 2026-10-07, §19 mục 10; package doc `test/testredis`; mục "An toàn hạ tầng thật" của hướng dẫn SDD):
- Redis DB 15 nằm chung instance với dev DB 0/1 và một dự án Laravel. Bước dựng tuỳ ý của golden offline và authdiff chỉ nhận 8 lệnh của `authdiff.LenhRedisDuoc`. Ca đỏ của mọi chốt an toàn (lệnh cấm, DB sai, tên database sai, chốt golden sống anonymize ở §13.4.2, chốt anonymize của harness X ở §13.4.5, chốt của probe mới ở §13.4.1) chỉ chạy ở hàm thuần hay với Redis/Postgres trỏ `127.0.0.1:9`.
- Anonymize **không bao giờ** chạy thành công trên DB dev trong lát này (QĐ2, A32). Đường 201 chỉ có trên database `schema_selftest_<12 hex>`.
- Mọi lượt gửi request có thể ghi tới dev, dù backend là Nest hay Go (golden sống anonymize, smoke, phiên tải; sau khi cắt, Go ghi vào cùng DB dev), đi sau một chốt **chỉ đọc** (giao dịch `READ ONLY` có `SET LOCAL statement_timeout`) và một hậu kiểm theo status, như `kiem_user_409` của 2b.
- Addendum, plan, golden, corpus, oracle và báo cáo không chứa chuỗi khớp `\$2[aby]\$[0-9]{2}\$` hay `eyJ…`. Token biểu diễn `{header, payload, sha256}`; mật khẩu trong thân là `«matkhau»`.

**Điều kiện vào:**
1. Addendum này đã ghép vào spec trên nhánh `sp2c-spec`; master có PR #34 (`3208c27`).
2. `.env` Go có `JWT_SECRET`, `JWT_REFRESH_SECRET` khớp Nest và `SEED_USER_PASSWORD` (độ dài + `khop|lech`, không in giá trị).
3. `dist` Nest khớp tiến trình `:8100`. Lúc soạn, tiến trình `node --enable-source-maps dist/main` khởi động lại 2026-10-11 16:59:53, vẫn chạy `dist` build 2026-10-03 11:25. Plan kiểm lại giờ khởi động và `git log` repo Nest trước task cần `NEST`; build lại thì chụp lại `nest-route-guards.json` (§14).
4. Redis DB 15 trống hay chỉ có dữ liệu thử (`DBSIZE` trước lần `FLUSHDB` đầu tiên của lát).
5. Chủ dự án đã trả lời §13.7.

### 13.1 Nền của 2c

| # | Package | Việc |
|---|---|---|
| M1 | `platform/authz` (mới, đã có trong `moduleADR004`) | `Permission` + 62 hằng + `TatCa`, `RoleHopLe`, `Checker`, thông điệp; snapshot `p-permissions.mjs` (D14) |
| M2 | `iam/rbac` | `CoQuyen(ctx, role, p)` = `enforcePermission` (§8.2) + integration so oracle vết của Task 2(d) |
| M3 | `platform/guard` | `Set.Quyen authz.Checker`; bước `Perm(ps…)` kiểu `guard.Buoc`; ID-025 |
| M4 | `cmd/api` | `routerDeps.Quyen authz.Checker` (nil ⇒ `rbac.Module`); `guards(d, ck)`; `testDeps()` có `Checker` giả đọc snapshot M1 |
| M5 | `cmd/api`, `test/contract/testdata` | test hợp đồng route↔guard duyệt `chi.Walk` với `nest-route-guards.json` và `nest-app-guards.json` (A26, AZ-C1) |
| M6 | `db/query/iam/auth_anonymize.sql`, `iam/auth/store.go` | sqlc `UserChoAnDanh`, `AnDanhUser`, `GhiAuditAnDanh`; transaction `batDauAnDanh` (ID-024) |
| M7 | `iam/auth/lydo.go` | `new_value` theo hai lượt tuần tự của Prisma (`jsonLyDo`), `String(reason)` ném (`chuoiJSNem`), độ sâu (§13.7 điểm 2); corpus `p-anonymize-ly-do.mjs` |
| M8 | tài liệu | ADR-001 (tên test của `Perm`); ADR-004 không đổi (cạnh `platform/guard → platform/authz` là platform → platform) |

**M1. `platform/authz`** (A8, A26; "không SQL, không import bounded context").

```go
// internal/platform/authz/authz.go
type Permission string

const (
	ProductRead   Permission = "product:read"
	// … đủ 62 hằng, tên theo đường dẫn PERMISSIONS (PRODUCT_IMAGE.MANAGE ⇒ ProductImageManage,
	// REVIEW.READ_OWN ⇒ ReviewReadOwn, FLASH_SALE.JOIN ⇒ FlashSaleJoin)
	UserAnonymize Permission = "user:anonymize" // permissions.ts:191-196
)

var TatCa = []Permission{ /* 62, đúng thứ tự PERMISSION_DEFS (= thứ tự id của iam.permissions) */ }

// RoleHopLe: role ∈ enum iam."Role" {ADMIN, SELLER, USER}, so đúng chữ.
func RoleHopLe(role string) bool

// Checker là phần dữ liệu của PoliciesGuard (= AuthzService.enforcePermission); iam/rbac cài.
type Checker interface {
	CoQuyen(ctx context.Context, role string, p Permission) (bool, error)
}

func MsgThieuQuyen(role string, p Permission) string // "Permission denied: <role> lacks '<p>'" (policies.guard.ts:29)
const MsgChuaXacThuc = "User not authenticated"        // policies.guard.ts:24 (không route nào đạt được)
```

- Snapshot (D14: `shared-types` giữ viết tay, Go đối chiếu bằng golden): `scripts/probe/p-permissions.mjs` nạp `@flash-sale/shared-types` của `dist` qua `node_modules` của backend, ghi `internal/platform/authz/testdata/permissions-node.json` (header "Sinh từ Node — KHÔNG sửa tay"): danh sách `[đường dẫn, key]` theo thứ tự `PERMISSIONS`, `ROLE_PERMISSIONS`, `ROLE_HIERARCHY`. Probe không mở kết nối mạng hay DB.
- Test: `TestPermission_KhopSharedTypes` (62 hằng, tên ↔ đường dẫn, thứ tự `TatCa`, không trùng); `TestRoleHopLe` (`"admin"`, `"ADMIN "`, `""` ⇒ false).
- Node offline mục 5: 62 khoá, không trùng; thứ tự id của fixture `rbac.sql` trùng thứ tự `PERMISSION_DEFS`; `ROLE_PERMISSIONS` của USER (22), SELLER (17), ADMIN (`__ALL__`, 62) trùng fixture theo `rp.id`; `ROLE_HIERARCHY = [["ADMIN","SELLER"],["SELLER","USER"]]`; key dài nhất 30 byte (listpack ≤ 64 byte, §8.1). `iam/rbac` thêm `TestCapBac_KhopSharedTypes` và `TestFixtureRBAC_KhopSharedTypes` đọc cùng snapshot (đường dẫn testdata tương đối), vì `platform/authz` không import được `iam/rbac`.

**M2. `iam/rbac.CoQuyen`** (§8.2, A25 phần kiểm quyền, A29, NB-049).

```go
// CoQuyen = enforcePermission (authz.service.ts:31-42): SISMEMBER perms:<role> <p>; = 1 ⇒ true.
// = 0 (thiếu quyền HAY key vắng) ⇒ dungLai(role) — MULTI; DEL; SADD k1…kn; EXPIRE 3600; EXEC (ID-029) —
// rồi SISMEMBER lần nữa. Lỗi Redis/SQL ⇒ error (500); lỗi ở dungLai ⇒ không SISMEMBER lần hai.
// Không cache âm, không cache trong tiến trình. Bên gọi bảo đảm RoleHopLe(role).
func (m *Module) CoQuyen(ctx context.Context, role string, p authz.Permission) (bool, error)
```

- Mỗi 403 dựng lại `perms:<role>` và đặt TTL về 3600 (NB-049 port nguyên). Node offline ca d01, d03: Nest gửi `SISMEMBER`, rồi 2 câu SQL (USER) hay 4 (SELLER), `DEL`, một `SADD` (22 hay 34 phần tử), `EXPIRE … 3600`, `SISMEMBER`. ADMIN lạnh: 6 câu (d04). Go dựng bằng `KhoaQuyenCuaRole` một câu JOIN mỗi role (USER 1, SELLER 2, ADMIN 3); số câu SQL không phải hợp đồng.
- Oracle vết: Task 2(d) chạy `p-auth-offline.mjs --vet-policies` (app offline thật, Redis DB 15 dưới khoá file, database test) cho ADMIN lạnh, ADMIN ấm, USER 403 lạnh và ấm, SELLER 403. Chế độ này **tự đứng**, không qua danh sách path của golden (`p-auth-offline.mjs:1255` hôm nay chỉ nhận bốn route) và không cần code của Task 9: gửi `POST /api/v1/auth/<uuid đích không tồn tại>/anonymize` với cặp CSRF; ADMIN ra 404 (SELECT, không ghi gì), USER/SELLER ra 403. Kết quả ghi `internal/iam/rbac/testdata/coquyen-nest.jsonl` (vết lệnh của `PoliciesGuard`, kết quả, TTL sau). Tái tạo bằng `TestProbeAuthOffline_VetPoliciesTaiTaoOracle`. Vết không viết tay và không chờ golden offline của Task 9.
- Integration (Redis DB 15 + database test nạp `rbac.sql`): `TestCoQuyen_TrungCache_MotLenh`, `TestCoQuyen_HutCache_DungLaiRoiHoiLai`, `TestCoQuyen_ThieuQuyen_DungLaiMoiLan_TTL3600` (NB-049), `TestCoQuyen_LoiRedis_500`; ba test đầu so vết (sau `ChuanVet`) với `coquyen-nest.jsonl`.

**M3. `guard.Perm`** (§8.2, A21, ID-025).

```go
type Set struct {
	Verifier *authn.Verifier
	Limiter  *ratelimit.Limiter
	TB       *ratelimit.TokenBucket
	Quyen    authz.Checker // 2c: PoliciesGuard
}

// Perm là PoliciesGuard cục bộ (@UseGuards(…, PoliciesGuard) + @RequirePermissions(ps…)), kiểu guard.Buoc:
// chạy sau CSRF và sau JWTLai trong ProtectedCSRF. User của context (lượt JWT gần nhất) vắng ⇒ 403
// MsgChuaXacThuc; !authz.RoleHopLe(user.Role) ⇒ 500 Internal server error, không gọi Checker (ID-025); với
// từng p theo thứ tự: Checker lỗi ⇒ 500; false ⇒ 403 MsgThieuQuyen(user.Role, p), dừng (AND, dừng ở quyền
// thiếu đầu tiên); đủ ⇒ next.
func Perm(ps ...authz.Permission) Buoc
```

- 403 qua `httpx.Fail` (có `X-Correlation-ID`, không `X-RateLimit-*`). Node offline d01: 403 USER dài 84 byte, có `X-Correlation-ID` và `ETag` (Go không phát, ID-001).
- Lỗi CSRF thắng lỗi quyền vì `Perm` đứng sau `Verifier.CSRF()` (d16, d17: 403 CSRF, không `SISMEMBER`).
- `Perm` gặp `Set.Quyen == nil` lúc dựng route ⇒ panic (lỗi nối dây, như `DummyBcrypt`). Comment đầu package `guard` cập nhật "2c: Perm(ps…)".
- M3 chỉ phụ thuộc interface `authz.Checker`; test của Task 1 dùng `Checker` giả tại chỗ. Test: `TestPerm_ThieuQuyen403`, `TestPerm_RoleKhongHopLe500_KhongGoiChecker` (`""`, `"admin"`, `"ADMIN "`, `"GHOST"`), `TestPerm_CheckerLoi500`, `TestPerm_NhieuQuyen_DungOQuyenThieuDau`, `TestProtectedCSRF_PermSauJWTLai` (thứ tự JWT → RateLimit → CSRF → JWT → Perm; ZADD trước 403 policy; CSRF thắng policy).

**M4. Nối dây (`cmd/api`)** (làm sau M2: `rbac.Module` chỉ thoả `authz.Checker` khi có `CoQuyen`).

```go
// cmd/api/wire.go
type routerDeps struct {
	// …
	// Quyen: Checker của guard.Perm. nil ⇒ rbac.Module dựng trong buildMux (main.go để nil);
	// testDeps() đặt checkerGia đọc internal/platform/authz/testdata/permissions-node.json.
	Quyen authz.Checker
}
```

- `buildMux` dựng `q := rbac.New(…)` một lần; `ck := d.Quyen`, nil ⇒ `ck = q`; `g := guards(d, ck)` gán `Set.Quyen = ck`; `mountIAM(r, d, g, q)` đưa cùng `q` vào `auth.Deps.Quyen` (`QuyenCuaRole` của refresh, login, register). Không dựng hai `rbac.Module`.
- `checkerGia` (file test của `cmd/api`): tính tập quyền hiệu lực của ba role từ `ROLE_PERMISSIONS` + BFS `ROLE_HIERARCHY` của snapshot M1, ghi mọi lời gọi `(role, p)` cho luật (h) của M5. Không dùng `quyenNest` của `iam/rbac` (biến trong file test của package khác, `internal/iam/rbac/quyen_nest_test.go:14`).
- `iam/auth` import `platform/authz` để lấy hằng `authz.UserAnonymize`.

**M5. Test hợp đồng route↔guard** (A26, §8.2, AZ-C1; KS2 M3 §6.2 mục 1).
- `scripts/probe/p-route-guard.cjs` dựng từ `trich-route-guard.cjs` của KS2 và `k2c-thu-tu-guard.cjs` (Node offline mục 4): `DependenciesScanner` trên `AppModule` của `dist`, env giả, chặn và đếm `net.connect`, **không** đọc `backend/.env`; có lần kết nối nào ⇒ exit 2. Ghi `test/contract/testdata/nest-route-guards.json` (142 route: method, path Express, `public`, `csrfExempt`, `guards`, `permissions`, `rateLimit`, `tokenBucket`, `featureFlag`) và `nest-app-guards.json` (`["JwtAuthGuard","RateLimitGuard","TokenBucketGuard","FeatureFlagGuard","CsrfGuard"]`, Node offline mục 4). Route anonymize trong JSON (KS2 `route-guard.json`, khớp lần chạy mục 4): `guards ["JwtAuthGuard","PoliciesGuard"]` cấp method, `permissions ["user:anonymize"]`, không `public`, không `csrfExempt`, không `rateLimit`, không `@HttpCode`, không `@ResponseMessage`. Test: `TestProbeRouteGuard_TaiTaoJSON`, `TestProbeRouteGuard_KhongKetNoi` (Postgres/Redis trong env trỏ `127.0.0.1:9`; stderr không có dấu kết nối, số lần `net.connect` = 0).
- `TestHopDongRouteGuard_KhopNest` (`cmd/api`, không hạ tầng; `testDeps()` có `checkerGia`; Redis là `redisPhienGia` của `cmd/api/csrf_router_test.go:175-200` cộng bộ đếm lệnh):
  - (e) chiều `routes.yaml` ⇒ Go: mỗi rule `go`/`shadow` (trừ `*`) ứng đúng một mục JSON (đổi `:x` ↔ `{x}`, so theo vị trí segment) và một route `chi.Walk`;
  - (f)–(i) duyệt **`chi.Walk(buildMux)`**, tức mọi route Go dù đã có rule hay chưa. Nhờ vậy anonymize được kiểm ngay ở PR lát. Route Go không có mục JSON ⇒ đỏ;
  - (f) `public` của JSON ⇔ route Go thiếu token không ra 401 (luật (b) đối chiếu `publicRoutes` với JSON);
  - (g) `csrfExempt` của JSON ⇔ `csrfMienGo` (luật (c), (d) đối chiếu với JSON thay danh sách tay);
  - (h) `permissions` khác null ⇒ request JWT hợp lệ **role ADMIN** (`__ALL__`, nên `Perm` không dừng ở quyền thiếu) + cặp CSRF tới route Go làm `checkerGia` nhận đúng **cả dãy** permission theo thứ tự; `null` ⇒ không lời gọi nào. Thêm một lượt role USER kiểm `Perm` dừng ở quyền USER thiếu đầu tiên (review-2 N7);
  - (i) `guards` có `JwtAuthGuard` cục bộ ⇔ Go chạy Verifier hai lượt: đếm `GET session:<sid>` trên `redisPhienGia` (2 lần, so với 1 ở route chỉ có JWT toàn cục);
  - (j) `nest-app-guards.json` trùng hằng mới `guard.ThuTuToanCuc` (thứ tự mà comment package và `ProtectedCSRF` theo; test hành vi thứ tự đã có từ 2a).
- Path có param dùng lại `samplePath`/`sampleParamValues` (`cmd/api/router_test.go:110`, `:275`), như luật (c) đã làm.

**M6. SQL và transaction** (A22, ID-024, ID-035).

```sql
-- db/query/iam/auth_anonymize.sql
-- name: UserChoAnDanh :one
-- findUnique({ where: { id } }) (user-anonymization.service.ts:28): id bind dạng text để PG tự parse như
-- Prisma — hoa, {…}, không gạch, gạch lạ đều khớp; khác ⇒ 22P02 ⇒ 500. KHÔNG FOR UPDATE (port nguyên:
-- hai anonymize đồng thời ⇒ hai UPDATE, hai dòng audit, như ba câu rời của Nest).
SELECT email, deleted FROM iam.users WHERE id = sqlc.arg(id)::text::uuid;

-- name: AnDanhUser :execrows
-- user.update (:35-46); updated_at = đồng hồ app cắt ms UTC (Prisma @updatedAt). Email trùng ⇒ 23505 ⇒ 500.
-- 0 dòng ⇒ 500 như P2025 của Prisma (hôm nay không đạt được vì không có xoá cứng).
UPDATE iam.users SET email = sqlc.arg(email), name = 'Deleted User', phone = NULL, avatar = NULL,
  password = '__anonymized__', deleted = 1, status = 0, updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: GhiAuditAnDanh :exec
-- auditLog.create (:49-60): user_id = uuid CHUẨN HOÁ của id thô, entity_id = id THÔ; ip_address,
-- user_agent, correlation_id NULL; new_value gửi dạng text cho PG parse jsonb như Prisma (NUL ⇒ 22P05,
-- surrogate lẻ ⇒ 22P02, như Nest).
INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, new_value, created_at)
VALUES (sqlc.arg(id)::text::uuid, 'user.anonymized', 'User', sqlc.arg(id_tho),
        sqlc.arg(new_value)::text::jsonb, sqlc.arg(luc));
```

```go
// store.go — khoUser thêm batDauAnDanh; *store và khoGia của test cài.
type txAnDanh interface {
	userChoAnDanh(ctx context.Context, idTho string) (email string, deleted int32, co bool, err error)
	anDanhUser(ctx context.Context, idTho, emailMoi string, luc time.Time) (soDong int64, err error)
	ghiAuditAnDanh(ctx context.Context, idTho string, newValue []byte, luc time.Time) error
	commit(ctx context.Context) error
	rollback(ctx context.Context) error
}
// batDauAnDanh: Acquire hạn pg.HanLayKetNoi (10 s = connectionTimeoutMillis của pool PrismaPg mà mỗi câu
// rời của Nest chờ; quá hạn ⇒ lỗi, không SQL, 500), rồi BEGIN (READ COMMITTED). Không hẹn giờ tổng:
// Nest không mở interactive transaction nên không có timeout/maxWait của Prisma.
func (s *store) batDauAnDanh(ctx context.Context) (txAnDanh, error)
```

- Mọi lỗi trong tx ⇒ `ROLLBACK` rồi mới trả kết nối (ID-035). `COMMIT` lỗi ⇒ 500, không lệnh Redis nào.
- Integration (database test): dạng `userId` hoa, `{…}`, không gạch, gạch lạ khớp; `khong-phai-uuid`, `%20<uuid>`, 31 hex, `urn:uuid:…` ⇒ 22P02 (Node offline b04, b10, b11, b13; KS2 `pg-uuid-forms.txt`); 23505 ở UPDATE (c02); `new_value` có `\u0000` hay surrogate lẻ ⇒ lỗi PG ⇒ ROLLBACK, dòng user không đổi (a18, a19, g14); constraint trigger hoãn trên `platform.audit_logs` ⇒ `COMMIT` lỗi ⇒ ROLLBACK; UPDATE 0 dòng ⇒ 500.

**M7. `reason` và `new_value`** (`iam/auth/lydo.go`).

Nest ghi `new_value` = `K(Z(Ro({reason, anonymizedAt})))` của Prisma 7.8.0 (`runtime/client.js`), rồi PG parse jsonb. Mọi lần tra thuộc tính dưới đây là tra theo chuỗi prototype của JS; với object từ `JSON.parse` thì chỉ còn thuộc tính riêng (key `__proto__` của JSON là thuộc tính riêng bình thường, không phải prototype).

*Lượt một `Ro(v)`* (dòng 10, `Ro`/`ko`/`Rc`/`kc`; dòng 2, `Fe`), kiểm theo đúng thứ tự:
1. `null`, bool, số, chuỗi ⇒ giữ. Mảng ⇒ từng phần tử qua `Ro` (`Rc`).
2. Object có `__prismaRawParameters__ === true` ⇒ thay bằng giá trị `values` **thô** (không qua `Ro`; vắng ⇒ `undefined`: key cha bị bỏ, trong mảng thành `null`) (`kc`; z16–z18, z21; `__prismaRawParameters__: 1` không tính, z24).
3. Object có `toStringTag === "[object Decimal]"` ⇒ `Decimal.isDecimal` đúng ⇒ `e.toFixed is not a function` (TypeError) (`Fe`; z15, z20, z23). Khoá Symbol của `isObjectEnumValue` và các phép `instanceof` khác không đạt được từ JSON.
4. Object có `$type` truthy theo JS (chuỗi khác rỗng, số khác 0, `true`, object, mảng) ⇒ bọc Raw: giữ object gốc nguyên vẹn, **không duyệt con** (`ko`: `t.shouldWrapRawValues()&&e.$type`, mặc định true; review-1 C1; z01, z02, z06, z10–z12, z19, z25, z26). `$type` falsy (`0`, `""`, `false`, `null`) đi bước 5 (z05, z07–z09).
5. Object khác ⇒ object mới `r`, duyệt `for…in` (thứ tự `Object.keys`), gán `r[k] = Ro(con)`. Key `__proto__` theo luật gán của JS: giá trị object hay mảng ⇒ thành prototype của `r` (không ra output); `null` ⇒ prototype null; nguyên thuỷ ⇒ bỏ (g12, h01, h03–h10).

*Lượt hai `Z(x)`* trên kết quả lượt một (dòng 11, `fp`/`gp`/`Z`/`yp`):
1. `null`, nguyên thuỷ ⇒ giữ. Mảng ⇒ từng phần tử. Bọc Raw mà `Z` **đi tới** ⇒ mở bọc: trả object gốc, dừng (`yp` `case "Raw"`).
2. Object có `$type` là chuỗi (riêng hay **thừa kế** qua prototype của bước 5) ⇒ giải tagged (`yp`): `Raw`, `Enum` ⇒ `value` thô; `Json` ⇒ `JSON.parse(value)`; `BigInt` ⇒ `BigInt(value)`; `Bytes` ⇒ `Buffer.from(value, "base64")`; `DateTime` ⇒ `new Date(value)`; `Decimal` ⇒ `new Decimal(value)`; `FieldRef` hay chuỗi khác, kể cả `""` ⇒ ném. Năm đường tới đây:
   - `$type: ""` ở object thường ⇒ `Unknown tagged value` ⇒ 500 (y01, y02, y16, z07);
   - cây `values` thô của lượt một bước 2 (y07 BigInt ⇒ `"5"`, y08 Json ⇒ `{"b":2}`, y09 lạ ⇒ 500, y10 DateTime hỏng ⇒ `null`, y11 Bytes ⇒ `"AAE="`, y12 Decimal `"1.50"` ⇒ `"1.5"`, y13 BigInt hỏng ⇒ 500, y14 Enum ⇒ `"E"`, y15 FieldRef ⇒ 500);
   - `__proto__` có `$type` truthy ⇒ prototype là bọc Raw ⇒ cả object cha bị thay bằng object `__proto__` gốc (y17, z13);
   - `__proto__` mang object `kc` ⇒ prototype là cây `values` thô ⇒ cha thừa kế mọi `$type` của nó và bị giải (x08: `DateTime` `"2020"` ⇒ `"2020-01-01T00:00:00.000Z"`); `values` là mảng ⇒ prototype mảng ⇒ bước 3 (x09);
   - `__proto__` mang object thường có `$type: ""` ⇒ cha thừa kế `""` ⇒ `Unknown tagged value` (review-2 N6).
3. `x.constructor` (theo chuỗi prototype; key riêng `constructor` thắng) khác null mà `.name !== "Object"` ⇒ giữ nguyên `x` **đúng như kết quả lượt một**, không duyệt con (y03, y06, y22, y23). Hệ quả (review-2 N1):
   - bọc Raw của con **không được mở**: `K` in nguyên `{"$type":"Raw","value":<gốc>}` (x01–x03);
   - cây `values` thô của con in thô, không giải tagged (x04: `{"$type":"BigInt","value":"5"}` giữ nguyên).

   Prototype null ⇒ `constructor` là `undefined` ⇒ `Cannot read properties of undefined (reading 'name')` (h02, y05).
4. Còn lại ⇒ dựng lại bằng `Object.keys` + gán (`gp`), `__proto__` theo cùng luật gán của bước 5 lượt một (y19, z27).

*Giải tagged ở Go* (chủ dự án chốt 2026-10-12, §13.7 điểm 5; ID-036, NB-058):
- **Port như Nest:**
  - `Raw`, `Enum` ⇒ `value` thô;
  - `FieldRef` và tag lạ ⇒ ném;
  - `BigInt`, `Bytes`, `Json` khi `value` là **chuỗi JSON**:
    - `BigInt`: `StringToBigInt`: khoảng trắng JS hai đầu, rỗng ⇒ 0, `0x`/`0o`/`0b`, sai ⇒ ném; `K` in chuỗi thập phân;
    - `Bytes`: base64 lỏng của `Buffer`; `K` in lại base64 chuẩn;
    - `Json`: `JSON.parse` đầy đủ của V8, không strict như body-parser; sai ⇒ ném; kết quả không qua `Z` nữa, `K` in lại.
- **Không port: Go trả 500 trước UPDATE** (`errLyDoID036`; kiểm ngay sau SELECT, cùng chỗ với độ sâu, nên không scrub). Điều kiện xét **đúng theo đường `Z` đi tới `yp`** (bước 2 lượt hai), không theo chữ trên thân. ID-036 áp khi `zPrisma` thật sự giải tagged:
  - `DateTime`, `Decimal`, ở bất kỳ dạng `value` nào;
  - `BigInt`, `Bytes`, `Json` có `value` không phải chuỗi.
- **Không phải ID-036**, Go port như Nest (201, in thô), vì `Z` không đi tới các tag này (review-3 m1):
  - `$type` `DateTime`/`Decimal` trong cây Raw (g01, g07, g11);
  - tag nằm dưới object giữ nguyên (bước 3), ví dụ `{"constructor":5,"a":{kc DateTime}}` ⇒ `{"$type":"DateTime","value":"2020"}`;
  - tag nằm trong `value` của `Enum`/`Raw` (in thô, `Z` không đi vào).
- **Nest ở các ca không port:**
  - `DateTime` ⇒ `new Date(value)`. Kết quả phụ thuộc `TZ` của tiến trình: dạng không offset hiểu theo giờ địa phương; máy dev chạy `Asia/Ho_Chi_Minh`, CI chạy UTC (review-2 §4.1).
  - `Decimal` ⇒ decimal.js. Dạng giả có `toStringTag` làm `digitsToString` lặp vô hạn **sau UPDATE**: request không bao giờ trả, event loop bị chặn (NB-058; Node offline mục 10: user đã scrub, 0 dòng audit, tiến trình con bị giết sau 20 s).
  - `BigInt`, `Bytes`, `Json` nhận mảng, bool, array-like (review-2 §4.1).
- **Lệch so với Nest:**
  - trong corpus lượt 1: y10 (`DateTime` hỏng, Nest 201 ghi `null`) và y12 (`Decimal` `"1.50"`, Nest 201 ghi `"1.5"`), tức 2/105 ca;
  - lượt 2 thêm x08, x10: Nest 201 ghi chuỗi ISO;
  - mọi ca khác mà `Z` giải `DateTime`/`Decimal` và Nest không ném.
- **Ca treo không bao giờ được gửi tới Nest sống**, kể cả `:8100`. Corpus chạy ca treo trong tiến trình con riêng có hạn giờ cứng, như `k2c-treo.mjs` (§13.4.1).

*`K`* = `JSON.stringify` với BigInt ⇒ chuỗi số, mảng byte ⇒ base64; Date ⇒ ISO hay `null`; Decimal ⇒ `toJSON`. Số theo double của JS: `0.1000000000000000055511151231257827` ⇒ `0.1`, `12345678901234567890` ⇒ `12345678901234567000`, `1e400` ⇒ `null`, `-0` ⇒ `0` (a14–a17). Key trùng lấy giá trị cuối (a21); byte UTF-8 hỏng ⇒ U+FFFD (a20); key số đứng trước theo `Object.keys` (a28). Chuỗi WTF-8: surrogate lẻ ⇒ escape `\udXXX` ⇒ PG từ chối (a19); `\u0000` ⇒ PG `22P05 unsupported Unicode escape sequence` (a18, cả trong key: g14); cặp surrogate hợp lệ ⇒ giữ (g15).

*Ném* ở bất kỳ bước nào (TypeError của `Fe` hay `constructor`, `Unknown tagged value`, FieldRef, BigInt hay JSON hỏng) và *lồng sâu* (`RangeError: Maximum call stack size exceeded` trong `Ro`/`Rc`, trong `Z`, hay trong `JSON.stringify` của cây Raw) đều xảy ra **sau UPDATE** ⇒ Nest 500, user đã scrub, không audit, phiên còn.

*Độ sâu* (sửa theo review-2 N3) = số tầng lồng nhau lớn nhất mà Prisma **thật sự đi vào** khi chạy `Ro`, `Z` và `K` trên `reason`, tính vị trí của `reason` là tầng 1:
- `Ro` đi vào mọi con của mảng và object thường, kể cả giá trị của `__proto__`. Không đi vào cây Raw. Không đi vào object `kc`: trả `values` ngay, và `values` thay chỗ object `kc`.
- `Z` đi vào mảng, object được dựng lại (`gp`) và cây `values` thô. Dừng ở bọc Raw (mở rồi trả), ở object giữ nguyên (bước 3), và ở object tagged: kết quả `yp` thay chỗ object đó **ở cùng tầng**, `Z` không đi vào `value` (vì vậy hình `enum`, `json` có ngưỡng 2272 như mảng).
- `K` (`JSON.stringify`) đi vào mọi thuộc tính riêng của kết quả cuối, gồm cây Raw, bọc Raw chưa mở, object giữ nguyên, kết quả `Enum`/`Raw`/`Json`. Không đi vào prototype.
- Mọi giá trị `K` thăm chiếm một tầng, kể cả lá nguyên thuỷ (số, chuỗi, `null`, bool) và BigInt: mảng d tầng có lá số ở trong cùng sâu d + 1 (đo: hình `mang-la` Nest lạnh 500 ở d = 2271 = T_a − 1). Riêng lá Bytes (Uint8Array — kết quả tag `Bytes` được `Z` giải) chiếm **128 tầng** (`tangLaByteLyDo`): replacer của `K` đổi nó sang base64 bằng `Buffer.from(…).toString("base64")` ngay tại tầng đó, tốn thêm stack (đo `Ro`/`Z`/`K` thật của Prisma 7.8.0 trên Node v24.15.0 thuần, lạnh: Δ 96–97 tầng; ấm 3–5); Bytes ở tầng t ⇒ lỗi khi t + 127 ≥ T_a. Tag `Bytes` không được giải (trong cây Raw, dưới object giữ nguyên) chỉ là object thường. Thuộc tính `undefined` hay hàm mà `K` bỏ vẫn tính ở tầng + 1 (`K` gọi replacer cho nó trước khi bỏ; cách đếm thận trọng, chỉ làm Go 500 sớm hơn). Sửa ở đợt sửa cuối lát 2c (§20 mục 17).

Không tính:
- key khác `values` của object `kc` (x05);
- key khác `$type`/`value` của object tagged (x06);
- giá trị bị key trùng ghi đè (x07; `jsbody.Value` vốn chỉ giữ giá trị cuối);
- cây `values` gắn làm prototype mà không ai in (x09).

Cả bốn ca trên: Nest 201 ở 40 000 tầng (Node offline mục 1, nhóm x).

Go đếm tầng ngay trong ba lượt mô phỏng (mỗi lượt đệ quy mang biến tầng), chạm T_a ⇒ `errLyDoQuaSau`. `jsonLyDo` **không** dùng lại `jsquery.DoSau` (`internal/platform/jsquery/than.go:223`), vì hàm đó bỏ cây con mà `stripProtoKeys` xoá, còn anonymize không qua bước đó.

Ngưỡng 500 theo định nghĩa này, đo ở tiến trình lạnh, lặp 3/3 quanh ngưỡng (Node offline mục 2):

| Hình | Dựng | Ngưỡng |
|---|---|---|
| mảng | — | 2272 |
| object | — | 2507 |
| xen kẽ mảng-object | — | 2642 (độ sâu chẵn; 2641 chưa đo) |
| `type` | object `$type` truthy chứa mảng | 2273 |
| `raw` | `values` là mảng; `values` thay chỗ object `kc`, nên độ sâu = N − 1 của cách dựng | 2272 |
| `proto` | mảng dưới `__proto__` | 2791 |
| `giu` | object giữ nguyên do `constructor` chứa mảng | 2273 |
| `enum` | `values` là `{"$type":"Enum","value":<mảng>}` | 2272 |
| `json` | `values` là `{"$type":"Json","value":"<mảng>"}` | 2272 |

Nóng (Node offline mục 3, 150 request trước):
- mảng 2272 ⇒ 201, 3000 ⇒ 500;
- object 3500 ⇒ 201, 5000 ⇒ 500;
- xen 4000 ⇒ 500;
- `type` 2273 ⇒ 201, 3500 ⇒ 500; `raw` ở độ sâu định nghĩa 2272 (N = 2273 của cách dựng) ⇒ 201, 3500 ⇒ 500;
- `giu`, `enum`, `json` ở ngưỡng lạnh ⇒ 201, 3500 ⇒ 500;
- `proto` 8000 ⇒ 201, 12 000 ⇒ 500 (lạnh: 6000…50 000 ⇒ 500).

Ngưỡng phụ thuộc hình và JIT như ID-034 (§13.7 điểm 2). Ngưỡng lạnh nhỏ nhất vẫn là **2272**, nên T_a không đổi.

Số trong bảng là số container d của bộ dựng `--do-sau` (ngưỡng lạnh của Nest). Chín hình "-la" (cùng d container, trong cùng thêm lá số `0`), ngưỡng Go theo định nghĩa trên và dải lệch mới (object [2271, 2507)): §20 mục 17. `mang-la` ở d = 2271 có độ sâu 2272 = T_a theo định nghĩa trên, nên T_a vẫn không đổi.

**Hình chưa đo:** bọc Raw dưới object giữ nguyên, chỉ `Z` duyệt (`__proto__` trong `values`), object dưới Raw. Các hình này chỉ có thể lệch theo chiều Nest 201, Go 500, trong khoảng từ 2272 tới ngưỡng thật của hình. Không có chiều ngược (Nest 500, Go 201): ngưỡng từng lượt với mảng thuần đều ≥ 2272 (`K` = 2272 ở hình `json`, `Z` ≥ 2272 ở hình `raw`, `Ro` ≥ 2272), với object thuần đều ≥ 2507, và hình trộn nằm giữa hai mức (review-3 §3). Task 2(c) có thể thêm hai hình H1 (bọc Raw dưới object giữ) và H3 (chỉ `Z` duyệt) vào `--do-sau`.

```go
// lydo.go
// giaTriJS: mô hình object JS tối thiểu cho hai lượt: null | bool | số | chuỗi (WTF-8) | mảng | object (key theo
// thứ tự chèn, prototype: mặc định | null | *giaTriJS) | bocRaw (jsbody.Value gốc CHƯA mở: K in
// {"$type":"Raw","value":<gốc>}) | goc (jsbody.Value gốc đã mở hay values thô: K in nguyên) | undefined |
// tagged đã giải (BigInt, byte). Không có dạng Date, Decimal: gặp ⇒ errLyDoID036.
func roPrisma(v jsbody.Value) (giaTriJS, error) // lượt một, đúng thứ tự bước 1–5
func zPrisma(x giaTriJS) (giaTriJS, error)      // lượt hai, tra $type và constructor theo chuỗi prototype
func ghiK(b *bytes.Buffer, x giaTriJS) error    // JSON.stringify + replacer K

// jsonLyDo = ghiK(zPrisma(roPrisma(v))). Ba lượt đếm tầng; chạm nguongSauLyDo ⇒ errLyDoQuaSau (§13.7 điểm 2).
// Mọi chỗ Nest ném ⇒ errLyDoNem. Giải DateTime/Decimal, hay BigInt/Bytes/Json có value không phải chuỗi
// ⇒ errLyDoID036 (§13.7 điểm 5). Cả ba lỗi ⇒ 500 trước UPDATE.
func jsonLyDo(v jsbody.Value) ([]byte, error)

// newValueAnDanh: {"reason":<jsonLyDo>,"anonymizedAt":"<toISOString>"}; reason Undefined, hay Ro trả
// undefined (kc không có values) ⇒ bỏ key (a10, a03, z17); null ⇒ "reason":null (a11).
func newValueAnDanh(reason jsbody.Value, luc time.Time) ([]byte, error)

// chuoiJSNem: String(reason) của dòng log user-anonymization.service.ts:76 có ném TypeError không, xét trên
// object GỐC của JSON.parse (Prisma không đổi biến reason). Object có key "toString" (không bao giờ gọi
// được vì từ JSON) ⇒ ném; mảng ⇒ ném khi một phần tử (đệ quy qua mảng) ném; còn lại không (object lồng
// trong object in "[object Object]", không duyệt con).
func chuoiJSNem(reason jsbody.Value) bool
```

- Bộ ghi chuỗi và số dùng chung với `audit.ghiMask` (`platform/audit/mask.go:84-140`): `httpx.ChuoiJSONNode`, `soJS` (`Number::toString`). Plan tách phần ghi thành hàm xuất (`platform/jsbody` hay `platform/httpx`) để `audit` và `iam/auth` cùng gọi; không chép code.
- `chuoiJSNem`: Node offline i01, i03–i05, z14 ⇒ 500 SAU khi đã scrub, ghi audit và huỷ phiên; i02 (`valueOf` lẻ), i06 (mảng có `null`) ⇒ 201. Go port nguyên: kiểm sau khối Redis, ném ⇒ 500 (NB-054 mở rộng chữ, §13.8).
- Corpus `scripts/probe/p-anonymize-ly-do.mjs` chạy anonymize thật của app offline trên danh sách `reason`, với Redis giả trong bộ nhớ (cách đọc A43 ở mục tự quyết §13.7) và database test. Danh sách gồm nhóm a, g, h, i, x, y, z ở trên cộng ca sinh:
  - mọi kiểu ở mọi tầng;
  - `__proto__` với mọi kiểu giá trị, lồng trong `__proto__`;
  - `$type` truthy và falsy × (`__proto__` object, null, nguyên thuỷ) ở mọi tầng;
  - `__prismaRawParameters__` × `values` mọi kiểu, gồm mọi `$type` tagged;
  - `toStringTag`, `constructor` (số, null, object có hay không có `name`);
  - `toString` ở object con;
  - chuỗi 90 kB;
  - bọc Raw và `values` thô dưới object giữ nguyên (x01–x04);
  - cây Prisma không duyệt ở độ sâu 40 000 (x05–x07, x09);
  - `DateTime`/`Decimal` hợp lệ và `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi (Nest kết quả gì, Go `errLyDoID036`);
  - ca treo NB-058 (Decimal giả `d:[1,0]`, `d:[null]`), mỗi ca một tiến trình con riêng có hạn giờ cứng: hết hạn ⇒ giết, ghi `loi: "treo"`, cha tự đọc dòng nạn nhân và audit rồi đặt lại DB.

  Các ca khác chạy trong một tiến trình con với hạn mỗi request 10 s; hết hạn thì cha giết tiến trình đó, đánh dấu ca `treo` và chạy tiếp bằng tiến trình mới. Probe không bao giờ gửi ca nào tới `:8100`.
  Kết quả ghi `internal/iam/auth/testdata/ly-do-node.jsonl`, mỗi dòng `{than, status, newValue | loi: "nem"|"quaSau"|"pg22P05"|"pg22P02"|"logNem"|"treo", scrub, audit, id036}`; `newValue` là text tham số gửi PG; `id036: true` đánh dấu ca Go phải trả 500 trước UPDATE dù Nest 201 hay treo. **Cờ `id036` lấy bằng cách quan sát lời gọi `yp` thật**, không dò chữ trên thân (review-3 m1). Probe móc hàm giải tagged của Prisma trong app offline: bọc `Date`, `Decimal` của runtime-utils, `BigInt`, `Buffer.from`, `JSON.parse` toàn cục, rồi chỉ tính lời gọi có khung `yp` trong stack. Lời gọi `yp` với `DateTime`/`Decimal`, hay với `BigInt`/`Bytes`/`Json` mà `value` không phải chuỗi ⇒ `id036: true`. Ba ca "không phải ID-036" của M7 (tag trong cây Raw g01/g07/g11, tag dưới object giữ nguyên, tag trong `value` của `Enum`) có trong corpus với `id036: false`. Tiến trình con của probe chạy với **`TZ=UTC`** (review-3 m2), nên `newValue` của mọi ca `DateTime` không phụ thuộc máy chạy; probe từ chối chạy khi `TZ` khác `UTC`. Probe **tự đứng** (review-2 N4): tự `INSERT` các dòng nạn nhân của nó vào database thử như `k2c` (không chờ seed `sp2-anon-NNN` của Task 9). Độ sâu tách ra Task 2(c), mỗi điểm một tiến trình lạnh không có bước nào chạy trước. Test: `TestJsonLyDo_KhopCorpusNode`, `TestChuoiJSNem_KhopCorpusNode`.

**M8. Tài liệu.** ADR-001 mục "Hệ quả" đã có đoạn guard cục bộ từ 2a (`docs/adr/001-thu-tu-middleware-chain.md:272-286`); 2c thêm tên test của `Perm` và câu "lỗi CSRF thắng lỗi quyền" trỏ `TestProtectedCSRF_PermSauJWTLai`. ADR-004 và `test/arch` không đổi: `platform/authz` đã trong `moduleADR004`, cạnh mới đều là platform → platform hay context → platform.

### 13.2 Luồng anonymize

**Guard** (`auth.controller.ts:119-121`; Node offline f01, mục 4): `khongHuyCtx` (A37) → `guard.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.UserAnonymize))` = `DecodePathParams → JWT → RateLimit (mặc định 100/60 s, subject uid) → CSRF → JWT lượt hai → Perm`. Trace thật của Nest: `JwtAuthGuard > RateLimitGuard > TokenBucketGuard > FeatureFlagGuard > CsrfGuard > JwtAuthGuard > PoliciesGuard`; TokenBucket, FeatureFlag no-op. Key `rate_limit:<adminId>:<path thô>`: đúng `adminId` (`sub` của token) như §8.4 ghi (f01, d01 cho USER), và path chưa decode (`rate-limit.guard.ts:28`, `:41`: `req.path`; f03: `…/%7B<uuid>%7D/anonymize`), như `EscapedPath` của Go. Mỗi path một bucket riêng: 100 lượt mỗi nạn nhân, không phải 100 anonymize mỗi admin.

**Luồng Go** (`handler.anonymize`, `service.AnDanh`; Nest `auth.controller.ts:125-127`, `user-anonymization.service.ts:27-77`):
0. `jsbody.Middleware` (A16): lỗi cú pháp ⇒ 400 V8, quá 100 kB hay charset lạ ⇒ 500, trước mọi guard (a29).
1. Guard như trên. 401 trước 429 trước 403 CSRF trước Policies.
2. Handler: `idTho := chi.URLParam(r, "userId")` (đã decode một lần bởi `DecodePathParams`, b14). `v := jsbody.From(ctx)`: `Undefined` (không thân thật, `Content-Type` không phải JSON, urlencoded theo ID-023) ⇒ 500 `Internal server error` như `TypeError` của `dto.reason`, sau mọi guard, không SQL (a01, a06, a07). Mảng ⇒ `reason` vắng (a09). Object ⇒ `reason` = giá trị của key `"reason"` nếu có (key trùng lấy cuối; `{"__proto__":{"reason":…}}` ⇒ vắng, a22).
3. Service chạy dưới `context.WithoutCancel`. `batDauAnDanh`; `userChoAnDanh(idTho)`: lỗi (22P02…) ⇒ ROLLBACK, 500; không có ⇒ ROLLBACK, 404 `User <idTho> not found`; `deleted = 1` ⇒ ROLLBACK, 201 (b05: Nest chỉ một câu SELECT, không Redis). Ba nhánh này trả ngay, bỏ bước 4–9: `reason` lạ hay sâu không đổi kết quả của chúng, vì Nest `return` trước khi chạm `reason` (`:29-30`). Ngược lại, thân `Undefined` (bước 2) thắng cả 404: `TypeError` ném ở controller trước khi gọi service.
4. `jsonLyDo(reason)` (M7): `errLyDoQuaSau`, `errLyDoNem` hay `errLyDoID036` ⇒ ROLLBACK, 500. Nest: lỗi JS sau UPDATE (đã scrub; ID-024), hay 201/treo ở nhánh `DateTime`/`Decimal` (ID-036, NB-058). Go không scrub. Làm sau SELECT để thứ tự 404 / 201-idempotent / 500 trùng Nest.
5. `emailMoi = "deleted-" + hex(sha256(email từ DB))[:16] + "@anonymized.local"`; `anDanhUser(idTho, emailMoi, luc1)`. Lỗi (23505, NB-057) hay 0 dòng ⇒ ROLLBACK, 500.
6. `ghiAuditAnDanh(idTho, newValueAnDanh(reason, luc2), luc3)`. Lỗi PG ⇒ ROLLBACK, 500 (Nest: đã scrub, không audit, phiên còn; ID-024).
7. `COMMIT`; lỗi ⇒ 500, không Redis.
8. Redis best-effort (`:62-74`): `ZRANGE user_sessions:<idTho> 0 -1`; với từng sid theo thứ tự trả về: `DEL session:<sid> refresh_token:<sid>`, `SETEX blocklist:sid:<sid> 900 anonymized` (lệnh `SETEX`, không `SET … EX`); rồi `DEL user_sessions:<idTho>`. Lỗi ở lệnh nào ⇒ dừng khối, log warn, đi tiếp (e03: `ZRANGE` lỗi ⇒ không `DEL` zset, vẫn 201). Zset vắng ⇒ vẫn `DEL` (e01). Sid trong zset mà phiên đã mất ⇒ vẫn `DEL` + `SETEX` (e04). Key theo `idTho` nên dạng hoa, `{…}`, không gạch không khớp zset (lưu uuid thường) ⇒ phiên không bị huỷ (NB-053; b01–b03, b07, b12).
9. `chuoiJSNem(reason)` ⇒ 500 (mọi tác dụng phụ đã xong, như Nest; i01, z14). Không ⇒ 201 `{"success":true,"data":{"message":"User <idTho> anonymized"},"msg":"Thao tác thành công"}` (`transform.interceptor.ts:21`: không `@ResponseMessage`; không `@HttpCode` ⇒ 201). Không `Set-Cookie`, không `X-RateLimit-*`.
10. Log info `auth.an_danh` (`userId` thô, `correlationId`, số phiên đã huỷ), không ghi nội dung `reason` (§13.7, phần tự quyết).

**Vết Redis và SQL** (ghép vào §4.3 thay dòng "ANONYMIZE (2c): xem §8.4"):

```
ANONYMIZE (2c, 201; RL = pipeline RateLimit mặc định 100/60 s, subject adminId, path THÔ)
  GET session:<sidA>; GET blocklist:sid:<sidA>                        ← JwtAuthGuard toàn cục
  ZREMRANGEBYSCORE rate_limit:<adminId>:/api/v1/auth/<userId thô>/anonymize 0 <now−60000>
  ZCARD …; ZADD … <now> <now>-<6 ký tự>; EXPIRE … 61
  GET session:<sidA>; GET blocklist:sid:<sidA>                        ← JwtAuthGuard cục bộ (A35)
  SISMEMBER perms:ADMIN user:anonymize                                ← Policies
  [= 0: SQL nạp quyền ADMIN, SELLER, USER; MULTI; DEL perms:ADMIN; SADD perms:ADMIN k1 … k62;
        EXPIRE perms:ADMIN 3600; EXEC; SISMEMBER perms:ADMIN user:anonymize]   ← Nest ba lệnh rời (ID-029)
  [SQL: BEGIN; SELECT email, deleted; UPDATE; INSERT audit; COMMIT]   ← Nest ba câu rời, không BEGIN/COMMIT trong vết pg (ID-024)
  ZRANGE user_sessions:<userId thô> 0 -1
  [với từng sid: DEL session:<sid> refresh_token:<sid>; SETEX blocklist:sid:<sid> 900 anonymized]
  DEL user_sessions:<userId thô>                                      ← cả khi zset vắng
  [lệnh Redis lỗi: dừng khối, warn, vẫn 201]

ANONYMIZE 201 deleted = 1:   [guard]; [BEGIN; SELECT; ROLLBACK]              ← không Redis
ANONYMIZE 404:               [guard]; [BEGIN; SELECT (vắng); ROLLBACK]
ANONYMIZE 500 userId ≠ uuid: [guard]; [BEGIN; SELECT lỗi 22P02; ROLLBACK]
ANONYMIZE 500 thân Undefined:[guard]                                         ← kể cả dựng lại perms; không SQL ghi
ANONYMIZE 500 jsonLyDo lỗi (ném / quá sâu / ID-036): [guard]; [BEGIN; SELECT; ROLLBACK] ← Nest: SELECT; UPDATE; lỗi JS (ID-024),
                             hay 201 có Redis (ID-036), hay treo sau UPDATE (NB-058)
ANONYMIZE 500 UPDATE lỗi:    [guard]; [BEGIN; SELECT; UPDATE lỗi; ROLLBACK]   ← Nest: SELECT; UPDATE lỗi
ANONYMIZE 500 INSERT lỗi:    [guard]; [BEGIN; SELECT; UPDATE; INSERT lỗi; ROLLBACK] ← Nest: đã scrub (ID-024)
ANONYMIZE 500 String(reason) ném: như 201 tới DEL user_sessions, rồi 500
ANONYMIZE 403 Policies (USER, SELLER): GET×2; RL; GET×2; SISMEMBER perms:<role> user:anonymize;
                             [SQL]; MULTI; DEL; SADD (22 / 34); EXPIRE 3600; EXEC; SISMEMBER   ← mỗi 403 (NB-049)
ANONYMIZE 403 CSRF:          GET×2; RL                                       ← không chạm perms
ANONYMIZE 429:               GET×2; RL (ZADD vẫn ghi)
ANONYMIZE 401:               không lệnh (thiếu hay rác Bearer) | GET session (phiên mất) | GET×2 (blocklist)
ANONYMIZE 500 role khuyết / "" / null / ngoài enum (Go, ID-025): GET×2; RL; GET×2
                             ← Nest thêm SISMEMBER perms:<chuỗi>; khuyết ⇒ dựng perms:undefined (62) và chạy tiếp
```

**Mốc đồng hồ** (A34). 201 đọc 6 lần, đúng thứ tự Nest (Node offline d04 ghi khung gọi của từng lần đọc; khung trong thư viện ở `node_modules` gốc của repo Nest, tức `jsonwebtoken` và Prisma, hiện là `?`): Verifier lượt một (`exp`; `jsonwebtoken` đọc `Date.now()`), RateLimit (`rate-limit.guard.js:42`), Verifier lượt hai, `updated_at` (Prisma `@updatedAt`, `new Date()`), `anonymizedAt` (`user-anonymization.service.js:53`), `created_at` của audit (Prisma, `new Date()`). Ba mốc cuối lấy riêng (`luc1`, `luc2`, `luc3`). Golden offline và authdiff giữ đồng hồ ảo đứng yên trong một request (§18 mục 5). `updated_at`, `created_at` cắt ms, UTC; `anonymizedAt` theo `toISOString()` (ms ba chữ số, `Z`). 403 Policies đọc 3 lần (JWT, RateLimit, JWT); 403 CSRF và 429 đọc 2 lần; 401 đọc 0–1 lần (Verifier).

**Transaction và thời hạn** (ID-024, ID-035). Một transaction `READ COMMITTED` cho SELECT, UPDATE, INSERT audit; huỷ phiên Redis sau `COMMIT`. Không hẹn giờ tổng (Nest không có interactive transaction, ba câu rời không giới hạn thời gian); hạn duy nhất là `Acquire` ≤ `pg.HanLayKetNoi` (10 s). Không `FOR UPDATE`, `UPDATE … WHERE id` không thêm `deleted = 0`: hai anonymize đồng thời cùng nạn nhân ⇒ cả hai 201, hai dòng audit, như Nest (suy từ code `:28-60`; row lock của UPDATE thứ nhất chỉ làm câu thứ hai chờ tới `COMMIT`). Khoá dòng giữ trong vài ms giữa UPDATE và COMMIT; SELECT của refresh/login không bị chặn (MVCC). Audit ghi đồng bộ trong transaction, không qua `platform/audit` (không fire-and-forget, không "chờ tối đa 2 s" của §4.5).

**Bảng lỗi** (envelope `{"success":false,"data":null,"msg":…}`, không `Set-Cookie`, không `X-RateLimit-*`):

| Ca | Status | msg | Tác dụng phụ Nest | Go | Nguồn |
|---|---|---|---|---|---|
| thân JSON hỏng / strict / quá 100 kB / charset lạ | 400 / 400 / 500 / 500 | V8 / V8 / `Internal server error` | không (trước guard) | như Nest | a29, §5.3 |
| thân `utf-16*`, `utf-32*`, `utf-7*`, `Content-Encoding: br` | Nest 201 (giải mã rồi ghi; suy từ §5.3, golden `utf16` đo) | | ghi | 500 trước guard (ID-026) | §5.3 |
| không Bearer; Bearer rác, refresh, hết hạn | 401 | `Token không tồn tại`; `Token không hợp lệ` | không `ZADD` | như Nest | d18, d19; KS2 A1–A4 |
| phiên mất / bị thu hồi / phiên ma | 401 | `Phiên đăng nhập đã bị thu hồi`; `Token / Phiên…` | | như Nest | b08 (gọi lại sau tự anonymize), A19 |
| lượt 101 trong 60 s cùng adminId, cùng path | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` | `ZADD` | như Nest | f02 |
| thiếu hay lệch CSRF | 403 | `CSRF token invalid or missing` | `ZADD`; không chạm `perms` | như Nest; cookie `j:<JSON>` theo ID-027 | d16, d17, d20 |
| JWT lượt hai từ chối | 401 | như lượt một | sau `ZADD` | như Nest | A35 |
| role USER, SELLER | 403 | `Permission denied: <role> lacks 'user:anonymize'` | `ZADD`; dựng lại `perms:<role>` | như Nest (`MULTI`, ID-029) | d01–d03, d21, d23 |
| role khuyết | Nest 201 | — | `perms:undefined` 62 key, **anonymize chạy thật** | 500, không `SISMEMBER` (ID-025) | d06 |
| role `null`, `""`, `admin`, `"ADMIN "`, `GHOST` | 500 | `Internal server error` | `SISMEMBER perms:<chuỗi>` | 500, không `SISMEMBER` (ID-025) | d07–d10, d14 |
| role không phải chuỗi | Nest 500 (số d11, bool z29, object z30); mảng `["ADMIN"]`: 201 khi `perms:ADMIN` ấm (d12), 500 khi lạnh (d13) | | sau `ZADD` | 401 `Token không hợp lệ` ở Verifier, trước `ZADD` (§13.7 điểm 3) | Node offline mục 7 |
| thân `Undefined` (không thân thật, `text/plain`, không `Content-Type`) | 500 | `Internal server error` | sau guard; không SQL ghi | như Nest | a01, a06, a07 |
| urlencoded | Nest 201 (ghi) | | `reason` từ qs | 500 (ID-023) | a04, a05 |
| `userId` không parse thành uuid | 500 | `Internal server error` | SELECT 22P02 | như Nest | b04, b10, b11, b13 |
| user không tồn tại | 404 | `User <userId thô> not found` | SELECT | như Nest | b06 |
| `deleted = 1` | 201 | — | chỉ SELECT | như Nest | b05 |
| `reason` làm bộ tuần tự Prisma ném (M7: `__proto__: null` ngoài cây Raw, `$type: ""`, `toStringTag` Decimal, `constructor` hỏng, tagged lạ hay hỏng trong `values`) | 500 | `Internal server error` | đã scrub, không audit, phiên còn | ROLLBACK, không scrub (ID-024) | h02, y01, y05, y09, y13, y15, z07, z15 |
| `reason` lồng sâu | 500 | `Internal server error` | như dòng trên (RangeError) | 500 trước UPDATE từ T_a (ID-034 mở rộng, §13.7 điểm 2) | a25–a27, z03, z04, z28; Node offline mục 2, 3 |
| giải `DateTime`/`Decimal` hợp lệ; `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi | Nest 201 (hay 500 nếu ném) | — | ghi và huỷ phiên như 201 | 500 trước UPDATE, không scrub (ID-036) | y10, y12, x08, x10 |
| `Decimal` giả có `toStringTag` trong `values` | Nest không trả (treo) | — | đã scrub, không audit, event loop bị chặn (NB-058) | 500 trước UPDATE (ID-036) | Node offline mục 10 |
| `reason` có `\u0000` hay surrogate lẻ (giá trị hay key) | 500 | `Internal server error` | như dòng trên (PG từ chối jsonb) | ROLLBACK, không scrub (ID-024) | a18, a19, g14 |
| INSERT audit lỗi (hạ tầng) | 500 | `Internal server error` | như dòng trên; gọi lại ⇒ 201 không huỷ phiên | ROLLBACK (ID-024) | c01; NB-052 |
| UPDATE trùng email ẩn danh (23505) | 500 | `Internal server error` | không ghi (NB-057) | ROLLBACK | c02; §13.7 điểm 4 |
| lệnh Redis lỗi sau ghi | 201 | — | warn, khối Redis dừng | như Nest | e03 |
| `String(reason)` ném | 500 | `Internal server error` | đã scrub, audit, huỷ phiên | như Nest | i01, i03–i05, z14 |
| `userId` hoa, `{…}`, không gạch, gạch lạ | 201 | `User <userId thô> anonymized` | scrub; phiên không bị huỷ (NB-053) | như Nest | b01–b03, b07, b12 |
| tự anonymize; ADMIN khác | 201 | — | phiên của admin bị huỷ (request sau 401); không chặn (NB-054) | như Nest | b08, b09 |
| Redis lỗi ở bước JWT | Nest 401, Go 500 | Nest `Token không hợp lệ`, Go `Internal server error` | | ID-006 | §5.5 |
| Redis sập, PG lỗi khác | 500 | `Internal server error` | tuỳ bước | 500 (ID-008: Go trả nhanh hơn) | |
| `GET` path anonymize | 404 | `Cannot GET …` | không qua guard | proxy đưa về Nest; router Go cũng 404 | d22 |
| `HEAD` path anonymize | 404 | thân rỗng, `Content-Length: 109` (thân dựng là `Cannot HEAD …`) | không qua guard | như trên | d15, z31 |

Sai khác có chủ đích áp vào: ID-001 (`ETag`), ID-006, ID-008, ID-023 (urlencoded), ID-024, ID-025, ID-026 (`utf-16*`, `br`), ID-027 (cookie `j:` ở CSRF), ID-028 (role không phải chuỗi), ID-029, ID-034 (độ sâu `reason`), ID-036 (giải `DateTime`/`Decimal`); chủ dự án chốt 2026-10-12 (§13.7).

### 13.3 Module, route, proxy và sqlc

```go
// internal/iam/auth/module.go
func (m *Module) Mount(r chi.Router) {
	r.With(khongHuyCtx, m.g.PublicRL(20, time.Minute)).Post("/auth/refresh", m.h.refresh)
	r.With(khongHuyCtx, m.g.ProtectedCSRF(guard.JWTLai())).Post("/auth/logout", m.h.logout)
	r.With(khongHuyCtx, m.g.PublicRLTB(5, time.Minute, "login")).Post("/auth/login", m.h.login)
	r.With(khongHuyCtx, m.g.PublicRL(10, time.Minute)).Post("/auth/register", m.h.register)
	r.With(khongHuyCtx, m.g.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.UserAnonymize))).
		Post("/auth/{userId}/anonymize", m.h.anonymize)
}
```

- `Deps.Quyen` giữ `*rbac.Module` (M4 truyền cùng `q`; `guard.Set.Quyen` là `routerDeps.Quyen` hay `q`). `service` thêm `AnDanh(ctx, idTho string, than jsbody.Value) error`; lỗi qua sentinel + `UserMessager` (`User <id> not found`). `handler.anonymize` chỉ làm HTTP; thông điệp là hằng có trích nguồn (`user-anonymization.service.ts:29`, `auth.controller.ts:127`, `transform.interceptor.ts:21`).
- `routes.yaml`: PR lát không thêm rule. PR cắt thêm đúng một dòng trước `*`:

```yaml
- match: "POST /api/v1/auth/{userId}/anonymize"
  mode: go
```

  Proxy so trên path escape, placeholder khớp mọi segment khác rỗng, rule `go` phân biệt hoa thường (ID-003: `/AUTH/…/ANONYMIZE` về Nest). `OPTIONS`, `GET`, `HEAD`, `PATCH`, `DELETE` của path đi Nest. Không bao giờ khai `shadow` (A46).
- `cmd/api/csrf_router_test.go`: anonymize không thuộc `csrfMienGo`; luật (c) bắt route này. `publicRoutes` không đổi (luật (b): thiếu token ⇒ 401).
- `db/ownership.yaml` không đổi: `platform.audit_logs` đã có writer `iam/auth insert` cho anonymize; `iam.users` thuộc `iam/auth`.

### 13.4 Kiểm chứng của lát 2c

Bài học 2a, 2b áp nguyên:
- golden offline và oracle không tất định ở `ttlMs`, hậu tố `Math.random` của member `rate_limit`, `id` của `audit_logs`; replay và tái tạo so có dung sai ở đó;
- mọi người dùng Redis DB 15 đi dưới khoá file chung (§18 mục 2); khối sinh tự `mkdir -p`;
- `lechCoChuYAuth`: mục lệch cố ý **so đầy đủ khi status hai bên bằng nhau, chỉ bỏ trường đã khai** (ledger 2b Task 10 Important 1);
- golden gửi `X-Correlation-ID` thì replay đòi echo đúng;
- A37 bọc cả chuỗi guard: `TestAuthAnonymize_RouterThat_ClientNgatTruocGuard_VanCommit`.

Ba điều riêng của 2c:
- **Audit anonymize không có `correlation_id`** (NULL, a02…; KS2 M3 §5.2). Golden offline, replay và test tìm dòng audit theo `action = 'user.anonymized' AND entity_id = <userId thô>`, và đầu mỗi mục golden xoá sạch `platform.audit_logs` (§13.4.3), nên dòng của mục trước không lẫn vào.
- **POST không thân.** Python `http.client`, Node `http.request` và `net/http` client đều gửi `Content-Length: 0` cho POST không thân; proxy `:8000` cũng vậy (Node offline mục 6, 8). Replay golden của Go dựng request bằng `httptest.NewRequest(…, nil)` (`cmd/api/golden_auth_test.go:671-673`), không có header nào ⇒ `jsbody` coi là không thân ⇒ `Undefined`. Anonymize là route đầu tiên mà khác biệt này đổi kết quả (500 thay 201), nên replay đặt `Content-Length: 0` cho POST/PUT/PATCH không thân. "Không thân thật" chỉ kiểm bằng test router gửi request thô (§13.4.6).
- **Không `Content-Type`.** Probe (`p-auth-offline.mjs:1062`) và replay Go (`cmd/api/golden_auth_test.go:679-681`) tự thêm `Content-Type: application/json` khi có thân. Định dạng mục golden thêm cờ `khongContentType: true` để cả hai bên gửi thân mà không có header đó (mục `than-khong-ct`); cờ loại trừ với header `Content-Type` khai tay.

#### 13.4.1 Corpus Node và test nền (V0)

| Corpus | Script → file | Nội dung tối thiểu |
|---|---|---|
| hằng permission | `scripts/probe/p-permissions.mjs` → `internal/platform/authz/testdata/permissions-node.json` | `PERMISSIONS` (đường dẫn, key, thứ tự), `ROLE_PERMISSIONS`, `ROLE_HIERARCHY` (M1) |
| route↔guard | `scripts/probe/p-route-guard.cjs` → `test/contract/testdata/nest-route-guards.json`, `nest-app-guards.json` | 142 route, 5 APP_GUARD (M5) |
| `reason` | `scripts/probe/p-anonymize-ly-do.mjs` → `internal/iam/auth/testdata/ly-do-node.jsonl` | M7, mọi nhóm đã liệt kê |
| độ sâu `reason` | `p-anonymize-ly-do.mjs --do-sau` → `internal/iam/auth/testdata/do-sau-ly-do-node.jsonl` | chín hình của M7 (mảng, object, xen, `type`, `raw`, `proto`, `giu`, `enum`, `json`), độ sâu theo định nghĩa M7; T_a − 1 và T_a mỗi hình (5 tiến trình lạnh, không bước nào chạy trước); ≥ 5000 (mọi hình trừ `proto`) và ≥ 12 000 (`proto`) ⇒ 500; dải giữa `khongTatDinh`; bốn ca cây không duyệt ở 40 000 tầng ⇒ 201 (x05–x07, x09) |
| vết `CoQuyen` | `p-auth-offline.mjs --vet-policies` → `internal/iam/rbac/testdata/coquyen-nest.jsonl` | M2 |

**Chốt an toàn của probe mới** (như `p-auth-offline.mjs`, `TestProbeAuthOffline_ChotAnToanExit2TruocIO`):
- `p-anonymize-ly-do.mjs` chỉ chạy với secret CI công khai (exit 2 với secret khác);
- database: nhận `PROBE_DATABASE_URL` có tên `schema_selftest_<12 hex>` hay tự tạo database cùng luật, kiểm `current_database()` trước mọi lệnh ghi, `DROP` khi xong;
- không mở kết nối Redis nào (Redis giả), bỏ qua `REDIS_*`;
- không có địa chỉ Nest sống nào: app offline nghe loopback cổng ngẫu nhiên, probe từ chối biến môi trường trỏ `:8100`/`:8180`;
- **ca treo** (NB-058, mẫu `k2c-treo.mjs`):
  - tiến trình cha giữ database và không nạp app;
  - mỗi ca có thể treo chạy trong một tiến trình con riêng, `spawnSync` có `timeout` (mặc định 20 s) và `killSignal: 'SIGKILL'`;
  - hết hạn ⇒ cha ghi `loi: "treo"`, tự đọc dòng nạn nhân và audit, đặt lại DB rồi chạy ca kế;
  - các ca thường chạy theo lô trong một tiến trình con, mỗi request có hạn 10 s; hết hạn thì cha giết lô và chạy tiếp bằng tiến trình mới.

Ca đỏ: `TestProbeAnonymizeLyDo_ChotAnToanExit2TruocIO` (`test/integration`; secret dev, tên database sai, `DIRECT_URL` trỏ `127.0.0.1:9`), exit 2 trước mọi I/O, stderr không có dấu kết nối. `TestProbeAnonymizeLyDo_CaTreoBiGiet` (database test, hạn 3 s): chạy **cùng hạn** ca đối chứng `Decimal` `"1.50"` và ca NB-058. Đối chứng phải ra 201 (nếu không, test báo "máy quá chậm cho hạn 3 s", không kết luận treo); ca NB-058 ra `loi: "treo"`; probe vẫn thoát 0 và database thử bị DROP (review-3 m6). `p-route-guard.cjs`: `TestProbeRouteGuard_KhongKetNoi` (M5). `p-permissions.mjs` không I/O mạng.

Test nền Go:
- `TestPermission_KhopSharedTypes`, `TestRoleHopLe`, `TestCapBac_KhopSharedTypes`, `TestFixtureRBAC_KhopSharedTypes`;
- `TestJsonLyDo_KhopCorpusNode`, `TestJsonLyDo_DoSau_KhopCorpusNode`, `TestChuoiJSNem_KhopCorpusNode`, `TestNewValueAnDanh_VangNullGiaTri`, `TestEmailAnDanh_Sha256Dau16`.

Tái tạo (đưa vào regex cổng của cutover-log, §13.5): `TestProbePermissions_TaiTaoSnapshot`, `TestProbeRouteGuard_TaiTaoJSON`, `TestProbeAnonymizeLyDo_TaiTaoCorpus`, `TestProbeAuthOffline_VetPoliciesTaiTaoOracle`. File độ sâu không tất định ở dải giữa nên không có test tái tạo, như `do-sau-node.jsonl` của 2b.

#### 13.4.2 Golden sống (V1)

Chụp từ Nest `:8100` bằng `scripts/capture-golden.sh` với `CHI_MUC=auth-anonymize-` (không bao giờ `auth-`). Chỉ 401 và 403, tức ca dừng ở guard và không đổi trạng thái nghiệp vụ. Tác dụng phụ chấp nhận được: `ZADD rate_limit:<uid>`, và ở 403 policy Nest dựng lại `perms:USER` (`DEL`, `SADD`, `EXPIRE` qua API, §10.7). Mỗi mục một XFF `10.120.5.<n>` chưa dùng. Cặp CSRF là cặp giả cố định đã có (`gia-xsrf-golden-song-sp2a-khong-do-server-phat-…`), không 64 hex.

| id | Request | Kỳ vọng |
|---|---|---|
| `auth-anonymize-khong-token` | không Bearer | 401 `Token không tồn tại` |
| `auth-anonymize-bearer-rac` | `Bearer abc.def.ghi` | 401 `Token không hợp lệ` |
| `auth-anonymize-csrf-thieu` | `auth: golden`, không cặp CSRF | 403 CSRF |
| `auth-anonymize-csrf-lech` | `auth: golden`, cookie X, header X' | 403 CSRF |
| `auth-anonymize-user-403` | `auth: golden` + cặp CSRF khớp, thân `{}`, `userId` = uuid đích không tồn tại | 403 `Permission denied: USER lacks 'user:anonymize'` |
| `auth-anonymize-user-403-khong-uuid` | như trên, `userId` = `khong-phai-uuid` | 403 (Policies đứng trước handler) |
| `auth-anonymize-user-403-text-plain` | như trên, thân `text/plain` | 403 (Policies trước `TypeError` của thân) |

**Luật không đổi trạng thái** (thêm vào `capture-golden.sh`, cùng ba lớp như 2b):
- Lớp chốt 1, trước mọi request mạng: `TestYeuCauGoldenSong_Anonymize` (`internal/iam/auth`). Xét mọi mục sống tới `POST /api/v1/auth/<x>/anonymize` (không phân biệt hoa thường, nhận "/" cuối). Mục chỉ được qua khi thuộc một trong các dạng sau:
  - không có `auth` (dừng ở JWT hay body-parser);
  - `auth: golden-blocklist` hay `auth: golden-phien-rong` (dừng ở JWT, 401);
  - `auth: golden` mà cặp CSRF thiếu hay lệch;
  - `auth: golden` với `userId` thuộc `UUID_DICH_ANON` (danh sách uuid đích không tồn tại, vd `5b2c0000-0000-7000-8000-00000000dead`) hay là chuỗi `khong-phai-uuid`.

  Chế độ `auth:` khác ⇒ đỏ. Vì vậy kể cả khi Policies lỡ cho qua, Nest chỉ ra 404 hay 500 trước mọi câu ghi.
- Lớp chốt 2 (`kiem_anon_song`, chỉ đọc, `docker exec … psql` trong `BEGIN READ ONLY` có `SET LOCAL statement_timeout`, như `kiem_user_409`): `user_049900@flashsale.com` đúng một dòng, `role = 'USER'`, chưa anonymize; mỗi uuid của `UUID_DICH_ANON` có 0 dòng trong `iam.users`. Không đạt hay không đọc được ⇒ exit 2, không gửi request nào.
- Hậu kiểm (`hau_kiem_trang_thai` mở rộng): `route_ghi_auth` nhận `anonymize`; `STATUS_KHONG_DOI['anonymize'] = (401, 403)`; status khác (404, 500, 201…) ⇒ "ĐỔI TRẠNG THÁI TRÊN DEV (có thể)", không ghi golden, dừng, exit 1, báo chủ dự án.
- Mục `auth: golden` của anonymize được phép qua CSRF (khác logout, nơi qua CSRF là huỷ phiên golden).
- Ca đỏ của ba lớp chạy ở hàm thuần hay Nest giả/`127.0.0.1:9` (`test/integration/capture_golden_*_test.go`).
- `--kiem` mở rộng `--route anonymize` (≥ 3 golden sống, đủ với 7 mục trên).
- **Replay:**
  - 401 và 403 CSRF chạy ở job `unit` (`TestRouter_KhopGoldenAuthSong_KhongCanHaTang`, phiên giả);
  - 403 Policies chạy ở hai nơi: job `unit` với `checkerGia`, và job `integration` (`TestGoldenFixture_ReplayRouterThat`) với `rbac` thật trên Redis DB 15 và database test nạp `rbac.sql` + `auth-seed.sql`, như §12.5.2.
- 400 của body-parser và 404 của `GET`/`HEAD` path anonymize không cần golden sống riêng: golden offline `than-ngoac` và test router `TestAuthAnonymize_RouterThat_GetHead404` khoá chúng (Node offline a29, d15, d22, z31).

#### 13.4.3 Golden offline (V2)

Chụp bằng `p-auth-offline.mjs --chup`, id tiền tố `auth-off-anonymize-`, `"nguon": "probe:p-auth-offline"`. Không có biến thể production (route không ghi cookie).

**Mở rộng app offline và định dạng mục:**
- `PATH_AUTH_OFF` nhận `/api/v1/auth/<segment>/anonymize`.
- Phiên admin: bước `login` với `sp2-admin@flashsale.test` (login dựng `perms:ADMIN` ấm); `token` của request đích là access của phiên đó. Nạn nhân có phiên: một hay nhiều bước `login` nạn nhân.
- **Token có `role` lạ** (review-1 I4). `golden.TokenGia.Role string` dùng `""` cho "claim vắng" (`test/golden/authoffline.go:223-251`), nên không dựng được `role` rỗng, `null`, số. Thêm trường `roleJSON` (`json.RawMessage`, mặc định vắng):
  - vắng ⇒ luật cũ: `Role` khác rỗng ⇒ claim chuỗi, rỗng ⇒ không có claim;
  - có ⇒ đúng byte JSON đó ở vị trí claim `role` (`""`, `null`, `5`, `true`, `["ADMIN"]`), và `Role` phải rỗng.

  Probe (`dungToken`), `TokenGia.HeaderPayload` và `kiemTokenGia` cùng đọc luật này. `roleJSON` phải là một giá trị JSON hợp lệ, không chứa `"` hay `\` ngoài cặp nháy của chuỗi rỗng, để giữ cùng byte ở hai bên.
- **`khongContentType: true`** (§13.4): gửi thân không có `Content-Type` ở cả probe lẫn replay.
- **Nạn nhân và audit theo mục** (review-1 I6):
  - mục khai `nanNhan: <uuid>` (dạng chuẩn); `dbSau` đọc dòng `iam.users` theo id đó, kể cả khi path dùng dạng hoa hay không parse được;
  - đầu mỗi mục, `datLaiDB` của probe (`p-auth-offline.mjs:506`) và bước đặt lại của replay chạy thêm `DELETE FROM platform.audit_logs`, chỉ trên database thử (kiểm `current_database()` khớp `schema_selftest_<12 hex>` trước câu xoá);
  - `audit` đọc theo `(action, entity_id)`, và kỳ vọng số dòng khai trong mục.
- Bước mới `auditLoi: true`: trigger `BEFORE INSERT ON platform.audit_logs` `RAISE EXCEPTION`, chỉ trên database thử (kiểm tên trước), dọn ở `datLaiDB` đầu mục. `suaUser` thêm `role?` (ADMIN/SELLER/USER, ghi bằng `::iam."Role"`).
- `dbSau` của anonymize thêm cột `phone`, `avatar` (`docUser` hiện thiếu hai cột này).
- Seed (`test/testdb/seed/auth-seed.sql`, sinh bằng máy, chỉ DB test):
  - `sp2-anon-001…sp2-anon-120@flashsale.test`: USER, id `5b2c0000-0000-7000-8000-00000000b001…b120`, `phone` `0900000NNN`, `avatar` `https://anh.test/NNN.png`, `name` `sp2 nạn nhân NNN`;
  - dòng id `5b2c0000-0000-7000-8000-00000000bfff`, `name` `sp2 trùng email`, email = `deleted-<sha256("sp2-anon-120@flashsale.test")[:16]>@anonymized.local`, để `sp2-anon-120` luôn ra 23505;
  - `sp2-admin-2@flashsale.test` (ADMIN, id `…000000000a03`).

  Cột `password` giữ chỗ như cũ.
- Replay CI (`TestGoldenAuthOffline_ReplayRouterThat`): như 2b, cộng `Content-Length: 0` cho POST không thân, `khongContentType`, `roleJSON`, xoá audit đầu mục và so `dbSau`/`audit` theo `nanNhan`.

| Nhóm | Mục |
|---|---|
| 201 | `ok` (2 phiên nạn nhân, `perms:ADMIN` ấm); `perms-lanh` (`redisDel perms:ADMIN`; vết bỏ `MULTI`/`EXEC`); `khong-phien`; `ba-phien`; `sid-mo-coi` (`redisDel session:<sid>` trước); `reason-vang` (`{}`); `reason-null`; `reason-object`; `reason-so-js` (`[0.1000000000000000055511151231257827, 12345678901234567890, 1e400, -0, 1e21, 5e-324]`); `reason-chuoi-la` (`bodyB64`: byte FF, U+2028, `<`, emoji); `reason-proto` (`{"__proto__":{"y":1},"a":1}` ⇒ `{"a":1}`); `reason-type-proto` (z01: Raw giữ `__proto__`); `reason-type-proto-null` (z02); `reason-proto-type` (y17: object cha bị thay); `reason-constructor` (y03: giữ nguyên, không giải `$type: ""` con); `reason-raw-params` (z16); `reason-raw-params-tagged` (y07 BigInt, y08 Json, y11 Bytes); `reason-giu-raw` (x01: bọc Raw in nguyên); `reason-cay-khong-duyet` (x05: 40 000 tầng ngoài `values`, 201); `reason-mang-null` (`[null,1,"a",[2,[3]]]`); `cl0` (`Content-Length: 0`); `than-mang` (`[]`); `userid-hoa`, `userid-ngoac`, `userid-khong-gach`, `userid-gach-la` (scrub, phiên còn; NB-053); `tu-anonymize` (admin tự xoá: phiên admin bị huỷ); `admin-khac` (`sp2-admin-2`); `da-xoa` (`suaUser deleted 1`: chỉ SELECT) |
| 4xx/5xx | `than-ngoac` (400, trước guard); `khong-ton-tai` (404); `userid-khong-uuid`, `userid-cach-dau` (500 ở SELECT); `than-text-plain`, `than-khong-ct` (`khongContentType`; 500 sau guard); `trung-email` (`sp2-anon-120`, 23505); `log-tostring` (500 sau khi xong); `user-403`, `seller-403` (vết dựng lại `perms`); `thieu-csrf`; `sau-logout` (401); `429` (`redisLenh ZADD` 100 member + `EXPIRE 61`) |
| `lechCoChuY` | `urlencoded` (ID-023: Nest 201 ghi, Go 500); `utf16` (ID-026: Nest 201 ghi, Go 500 trước guard); `audit-loi` (`auditLoi`; ID-024: Nest scrub + phiên còn, Go không scrub); `reason-nul`, `reason-surrogate`, `reason-proto-null`, `reason-type-rong`, `reason-decimal-tag` (thân đúng z15 `{"reason":{"toStringTag":"[object Decimal]"}}`: `Fe` ném ở lượt một, không phải dạng NB-058) (ID-024); `reason-sau-mang-50000`, `reason-sau-proto-50000` (ID-024: cả hai bên 500 ở mọi trạng thái JIT đã đo, Nest đã scrub); `role-vang` (ID-025: Nest 201 ghi + `perms:undefined`, Go 500); `role-rong`, `role-null`, `role-thuong` (ID-025: cùng 500, Nest có `SISMEMBER`; `roleJSON`); `role-so` (`roleJSON: 5`; ID-028, §13.7 điểm 3: Nest 500 sau `ZADD`, Go 401 trước `ZADD`); `reason-datetime`, `reason-decimal` (x10, y12; ID-036: Nest 201 ghi, Go 500 trước UPDATE) |

- Mục `lechCoChuY` khai đúng trường lệch (`boQua`); status bằng nhau thì so đầy đủ phần còn lại.
- Ca treo NB-058 **không** có golden: `--chup` sẽ treo. Nó chỉ nằm trong corpus Task 2(b), chạy ở tiến trình con có hạn giờ.
- **Chốt cơ học** (review-3 m5): hàm thuần `laCaTreoNB058(than)` trả true khi thân có object `$type: "Decimal"` với `value` là object, nằm ở `values` của `kc` hay mang qua `__proto__`. Hàm được gọi trước khi gửi ở `--chup` của `p-auth-offline.mjs` (exit 2), ở `golden.Request` khi nạp `requests.yaml` (lỗi), và ở bộ dựng kịch bản authdiff (lỗi). Test bảng thuần: `TestLaCaTreoNB058` (Go) và ca tương ứng trong test exit 2 của probe; gồm z15 (`false`), y12 (`false`), NB-058 `d:[1,0]` (`true`), dạng mang qua `__proto__` (`true`).
- Golden **không** đặt mục ở sát ngưỡng độ sâu (review-1 I7). T_a − 1 và T_a nằm ở corpus `do-sau-ly-do-node.jsonl` (Task 2(c)), đo bằng tiến trình lạnh không có bước dựng nào chạy trước. Lý do: `--chup` chạy các bước `login` trước request đích, tức là đã làm nóng.

#### 13.4.4 authdiff (V3)

`TestAuthdiff_2c` (`cmd/api/authdiff_test.go`, `RUN_AUTHDIFF=1`). Phía G là Go cho mọi route (refresh, logout, login, register đã cắt; anonymize là route của lát); `RouteChuaCat` rỗng. Mỗi biến thể 7 cặp.

- **Database và nạn nhân.** Mỗi bên một database cho cả lượt, và nạn nhân không dùng lại:
  - biến thể ghi lấy `sp2-anon-NNN` theo cặp (`001…112`);
  - `trung-email` dùng `sp2-anon-120` (không ghi);
  - tài khoản USER của `user-403`, `da-xoa` xoay vòng `user_049941…049970`.
- **Dump mỗi bước:**
  - response;
  - Redis DB 15;
  - dòng `iam.users` của nạn nhân **theo id** (`authdiff.DocUserTheoID`, thêm `phone`, `avatar`; password dạng `{phienBan, cost, …}` hay `khac`);
  - dòng audit theo `(action, entity_id)`. Mỗi cặp một nạn nhân và một chuỗi `userId` thô riêng, nên các cặp không lẫn nhau. Số dòng audit kỳ vọng khai theo biến thể.
- `TestAuthdiff_2a`, `TestAuthdiff_2b` chạy lại làm hồi quy.

| Biến thể | Ghi DB | Cặp |
|---|---|---|
| `ok`, `ok-perms-lanh`, `ok-khong-phien`, `ok-ba-phien`, `ok-reason-vang`, `ok-reason-null`, `ok-reason-object`, `ok-reason-so-js`, `ok-reason-chuoi-la`, `ok-reason-proto`, `ok-reason-type-proto`, `ok-reason-raw-params`, `ok-than-mang`, `ok-userid-hoa`, `ok-userid-ngoac`, `xong-500-tostring` | có (16 × 7 = 112 nạn nhân) | 112 |
| `da-xoa`, `khong-ton-tai`, `userid-khong-uuid`, `than-text-plain`, `trung-email`, `user-403`, `seller-403`, `thieu-csrf`, `khong-token`, `token-rac`, `sau-logout`, `than-ngoac`, `429` | không | 13 × 7 = 91 |
| **Tổng anonymize** | | **203** |

Ca có mã sai khác không nằm trong authdiff; golden offline khoá chúng với `lechCoChuY`. Đó là các ca urlencoded, `utf16`, `audit-loi`, NUL, surrogate, bộ tuần tự Prisma ném, độ sâu, role khuyết, lạ hay không phải chuỗi, và ID-036. Ca treo NB-058 không có ở cả golden lẫn authdiff; bộ dựng kịch bản gọi `laCaTreoNB058` và từ chối nó. Thân vắng thật khoá bằng test router (§13.4.6).

#### 13.4.5 Ma trận xuyên backend (V4)

Không thêm mã X. Lý do:
- anonymize 201/404 trên dev cần tài khoản ADMIN và ghi DB dev, trái QĐ2/A32;
- state dùng chung mà Policies đọc chỉ là `perms:<role>`. `CoQuyen` gọi đúng `dungLai` mà X7 đã khoá hai chiều (Go dựng, Nest đọc và ngược lại, cùng 22 phần tử, cùng thứ tự, `TYPE`, `OBJECT ENCODING`, TTL); `SISMEMBER` trên cùng tập không thêm gì để thử;
- 403 USER không đổi state ngoài `ZADD` và dựng lại `perms`: golden sống, test router và smoke §13.5 đã đủ.

**Chốt anonymize trong harness X** (review-1 Minor 18). Harness `cmd/api/auth_xuyen_backend_test.go` cầm secret dev nên ký được token ADMIN. Thêm hàm thuần `kiemPathKhongAnonymize(method, path)`, gọi trước mọi request gửi tới N hay G: path khớp `^/api/v1/auth/[^/]+/anonymize/?$` (không phân biệt hoa thường, sau khi cắt `?`/`#`) ⇒ `t.Fatal`, không gửi. Ca đỏ: `TestKiemPathKhongAnonymize` (hàm thuần, không mạng).

Cổng: `go test ./cmd/api -run 'TestAuthXuyenBackend/X[1-8]$' -count=3 -v` chạy lại làm hồi quy, đạt khi có 24 dòng `--- PASS` (luật XFF mỗi lần login và giới hạn X8 như §12.5.6, runbook 2b).

#### 13.4.6 Test Go của route (trọng tâm review)

- Vết, SQL và đồng hồ trên router thật (Redis DB 15, database test): `TestAuthAnonymize_RouterThat_VetVaDongHo` (201, 6 lần đọc, vết khớp khối §13.2, `BEGIN … COMMIT`), `TestAuthAnonymize_RouterThat_NhanhLoi` (404, 500 ở SELECT, 23505, NUL, surrogate, bộ tuần tự ném, độ sâu, `String(reason)` ném sau khi xong, `deleted = 1`, 403 USER/SELLER với vết dựng lại `perms`, 403 CSRF, 429).
- `TestAuthAnonymize_RouterThat_ThanVangThat_500`: request thô qua socket, không `Content-Length`, không `Transfer-Encoding`, `Content-Type: application/json` ⇒ 500; cùng request có `Content-Length: 0` ⇒ 201 (Node offline a01, a02; `TestDoc_ContentLength0VaKhongThan_ServerThat` của 2a đã khoá tầng `jsbody`).
- ID-024: `TestAnDanh_InsertLoi_RollbackKhongScrubKhongRedis`, `TestAnDanh_LyDoNem_RollbackKhongScrub`, `TestAnDanh_CommitLoi_KhongRedis`, `TestAnDanh_RedisLoiSauCommit_Van201`, `TestAnDanh_UpdateKhongDong_500`.
- ID-036: `TestAnDanh_LyDoID036_RollbackKhongScrub` (y10, y12, x08, x10 ⇒ 500, không UPDATE, không Redis) và `TestJsonLyDo_KhongPhaiID036_InTho` (tag trong cây Raw, dưới object giữ nguyên, trong `value` của `Enum` ⇒ 201, in thô); ID-036 cũng nằm trong danh sách nhánh của `TestAuthAnonymize_RouterThat_NhanhLoi` (review-3 m11).
- NB-053: `TestAnDanh_UserIdHoa_ScrubMaKhongHuyPhien`. NB-054: `TestAnDanh_TuAnonymize_HuyPhienChinhMinh`.
- A37: `TestAuthAnonymize_RouterThat_ClientNgatTruocGuard_VanCommit`.
- Đua: `TestAnDanh_HaiRequestDongThoi_HaiAudit` (không `FOR UPDATE`, như Nest).
- ID-025: `TestAuthAnonymize_RouterThat_RoleKhongHopLe_500_KhongSISMEMBER`. ID-028 (theo §13.7 điểm 3): `TestAuthAnonymize_RouterThat_RoleKhongPhaiChuoi_401` (token ký bằng `testauth.KyTho`).
- Luật router:
  - (b), (c), (d) với route mới;
  - `TestHopDongRouteGuard_KhopNest` (M5): xanh với route anonymize từ Task 7, luật (h) phủ `user:anonymize`;
  - `TestAuthAnonymize_RouterThat_GetHead404`: `GET` ⇒ 404 `Cannot GET …`; `HEAD` ⇒ 404 thân rỗng, như `Content-Length: 109` của Nest với thân dựng `Cannot HEAD …`; không qua guard.
- Bất biến 2a vẫn áp: token Go phát có `role` hợp lệ; mốc phiên số nguyên ms; `refresh_token` 64 hex thường.

### 13.5 Thứ tự cắt, quan sát, rollback

Cùng runbook "Route auth POST" của `docs/cutover-log.md`; plan thêm mục "Lát 2c: anonymize".

1. **PR cắt anonymize** (sau khi PR lát 2c merge):
   - tiền đề như 2b: `dist` đúng tiến trình `:8100` (điều kiện vào mục 3), Node v24.15.0, `SEED_USER_PASSWORD`, target Prometheus `flash-sale-api-go` UP, Go api `:8180` chạy lại từ master (refresh, logout, login, register gián đoạn ngắn: làm lúc dev vắng rồi chạy lại smoke của bốn route);
   - cổng QĐ7 trên đầu master:
     - secret khớp;
     - `TestAuthdiff_2c` (anonymize ≥ 100 cặp, 203 dự kiến) và hồi quy `TestAuthdiff_2a`, `TestAuthdiff_2b`: 0 diff, không "SAI KỲ VỌNG";
     - `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle,DuaDangKyTaiTaoOracle,HanTxTaiTaoOracle,VetPoliciesTaiTaoOracle}`, `TestProbePermissions_TaiTaoSnapshot`, `TestProbeRouteGuard_TaiTaoJSON`, `TestProbeAnonymizeLyDo_TaiTaoCorpus` đều `--- PASS`;
     - X1–X8 ×3 (24 PASS);
     - golden CI xanh;
     - `kiemphien` SẠCH;
   - một dòng `routes.yaml`, một dòng bảng cutover-log (cột `match` = số cặp authdiff của anonymize, `diff` = 0, ghi chú "X1–X8 ×3"); merge xong `kill -HUP` proxy.
2. **Smoke, không ghi DB dev** (theo §13.7 điểm 1):
   - Chốt chỉ đọc trước: mọi uuid đích có 0 dòng trong `iam.users` dev; tài khoản smoke `user_049991` (dự trữ) có `role = 'USER'`.
   - Trước HUP: `POST :8180/api/v1/auth/<uuid đích>/anonymize` không token ⇒ 401 `Token không tồn tại`.
   - Sau HUP: cùng request qua `:8000` ⇒ 401, không `ETag` (ID-001).
   - Login@Go `user_049991` qua `:8000` ⇒ anonymize với Bearer + cặp CSRF do login phát, tới uuid đích ⇒ 403 `Permission denied: USER lacks 'user:anonymize'`, không `ETag`; thiếu CSRF ⇒ 403 CSRF; logout dọn phiên. Tác dụng phụ: `ZADD rate_limit:<uid>`, Go dựng lại `perms:USER` (`MULTI`), audit login/logout.
   - Không có request ADMIN nào (chủ dự án chốt 2026-10-12, §13.7 điểm 1).
3. **Quan sát sau cắt.** FE không gọi route này (KS2 M3 §5.1), nên không có traffic tự nhiên.
   - **Chốt chỉ đọc trước phiên tải** (cùng câu lệnh với smoke): mọi uuid đích có 0 dòng trong `iam.users` dev; 20 tài khoản `user_049901…049920` đều có `role = 'USER'` và chưa anonymize. Không đạt ⇒ dừng, không gửi request nào.
   - Phiên tải chủ động thay 24 giờ: 20 tài khoản đó, mỗi tài khoản một XFF: login, vài anonymize USER tới uuid đích (403), một lượt thiếu CSRF (403), một lượt không token (401), logout.
   - Đạt khi:
     - 0 lỗi 5xx; không `ETag`;
     - counter `http_requests_total` của Go khớp số request;
     - số dòng `iam.users` và số dòng audit `user.anonymized` trên dev không đổi (đếm trong giao dịch `READ ONLY` trước và sau);
     - `ZCARD user_sessions` = 0 sau logout;
     - `kiemphien` SẠCH. `kiemphien` mở rộng (chỉ đọc): `blocklist:sid:*` có giá trị `1` hay `anonymized` và có TTL.
   - **Ngưỡng rollback:** bất kỳ 5xx nào không giải thích được; bất kỳ status nào khác 401/403 ở phiên tải (vì mọi request đều là USER hay không token); bất kỳ dòng `user.anonymized` mới trên dev.
4. **Rollback:** revert đúng dòng `routes.yaml` + `kill -HUP`, thêm dòng `go → nest`. State không hoàn tác: user Go đã scrub ở lại (cùng dạng cột Nest ghi, khoá bằng `dbSau` và authdiff; Nest gặp `deleted = 1` thì trả 201 idempotent); audit vĩnh viễn; `blocklist:sid:<sid> anonymized` ≤ 15 phút; không cookie nào. Go từng ghi dòng hỏng thì sửa cần ghi DB dev ⇒ dừng hỏi chủ dự án (luật dừng 2).

### 13.6 Trình tự task gợi ý và DoD

Cột "Cần":
- `NODE` = Node 24.15 + `dist` offline;
- `DBTHU` = database test `schema_selftest_<12 hex>`;
- `DB15` = Redis DB 15 dưới khoá file chung;
- `NEST` = Nest `:8100` sống.

Nguyên tắc như 2b: thứ gì đo trên Nest (snapshot, bảng route↔guard, corpus `reason`, ngưỡng độ sâu, vết `CoQuyen`) được đo ở Task 2, trước task dùng nó. Không task nào phụ thuộc task sau nó (review-1 I1).

| # | Task | Phụ thuộc | Cần | Track |
|---|---|---|---|---|
| 1 | Nền platform: M1 `platform/authz` + snapshot `p-permissions.mjs`; M3 `guard.Perm`, `Set.Quyen` trên interface `authz.Checker`, test với `Checker` giả tại chỗ. Không đổi `cmd/api` | — | NODE | giai đoạn 0 |
| 2 | Probe và oracle Node offline, không cần code Go của 2c, kèm test chốt an toàn: (a) `p-route-guard.cjs` ⇒ hai JSON; (b) `p-anonymize-ly-do.mjs` ⇒ `ly-do-node.jsonl` (tự thêm dòng nạn nhân; ca treo trong tiến trình con có hạn giờ); (c) `--do-sau` ⇒ `do-sau-ly-do-node.jsonl` (mỗi điểm một tiến trình lạnh); (d) `p-auth-offline.mjs --vet-policies` ⇒ `coquyen-nest.jsonl` (tự đứng, gửi tới uuid đích không tồn tại). Cả bốn không cần code Go của 2c và không phụ thuộc Task 9 | — | (a) NODE; (b), (c) NODE, DBTHU; (d) NODE, DBTHU, DB15 | giai đoạn 0, song song 1 |
| 3 | M2 `rbac.CoQuyen` + integration so `coquyen-nest.jsonl` | 1, 2 (d) | DB15, DBTHU | track A |
| 4 | M4 nối dây (`routerDeps.Quyen`, `checkerGia`) + M5 test hợp đồng route↔guard trên các route hiện có | 2 (a), 3 | — | track A, sau 3 |
| 5 | M6 sqlc `auth_anonymize.sql`, store tx + integration | 1 | DBTHU | track B |
| 6 | M7 `jsonLyDo`, `newValueAnDanh`, `chuoiJSNem`, độ sâu | 2 (b, c) | — | track C |
| 7 | Route anonymize: service, handler, `Mount`; test §13.4.6; `TestHopDongRouteGuard_KhopNest` xanh với anonymize | 4, 5, 6 | DB15, DBTHU | tuyến tính |
| 8 | Golden sống V1 + ba lớp chốt | 7 | NEST, DB15, DBTHU | tuyến tính |
| 9 | App offline: path, `roleJSON`, `khongContentType`, `nanNhan` + xoá audit đầu mục, `auditLoi`, `suaUser.role`, `dbSau` theo id, seed nạn nhân; golden offline + replay CI (`Content-Length: 0`) | 2, 8 | NODE, DBTHU, DB15 | tuyến tính |
| 10 | authdiff `TestAuthdiff_2c` (`DocUserTheoID`) + hồi quy 2a, 2b | 9 | NODE, DBTHU, DB15 | tuyến tính |
| 11 | Ma trận X hồi quy ×3; chốt `kiemPathKhongAnonymize`; `kiemphien` kiểm `blocklist:sid:*` | 7, 10 | NEST | tuyến tính |
| 12 | Sổ NB/ID; spec gốc (§9 dòng SP2: xong khi 5 route ở `go`); ADR-001 tên test; runbook cutover-log mục 2c (regex cổng gồm các test tái tạo mới); memory | mọi task | DB15 (cổng) | cuối |

- **Song song:**
  - Task 1 và 2 chạy cùng lúc.
  - Sau Task 1 có ba track:
    - A: Task 3 (chờ thêm 2(d)) rồi Task 4 (chờ thêm 2(a));
    - B: Task 5;
    - C: Task 6 (chờ thêm 2(b), 2(c)).
  - Từ Task 7 tuyến tính.
- **Cần Nest `:8100`:** Task 8, 11. Task 2 không gọi `:8100`.

Bài học quy trình của 2a, 2b áp nguyên:
- worktree tạo từ master rồi `merge --ff-only <GỐC>` (GỐC = commit cuối của `sp2c-spec`), và kiểm `merge-base --is-ancestor`;
- plan sinh từ cây thực nghiệm chạy xanh, kiểm bằng bộ kiểm byte; implementer áp khối bằng `ap-khoi.py`;
- file sinh không tất định (golden `auth-off-anonymize-*`, ngưỡng độ sâu) lấy từ cây tham chiếu và kiểm theo dung sai;
- khối cổng không `cd` vào worktree soạn plan;
- mọi `make test-int` chạy `env -u RUN_CROSS_BACKEND -u RUN_AUTHDIFF`;
- Task 8, 11 kiểm secret trước; cổng không nghe thì chờ (30 s/lần, tối đa 30 phút) rồi BLOCKED.

**DoD PR lát 2c:**
1. CI xanh 3 job; golden sống và offline của anonymize xanh; corpus §13.4.1 xanh.
2. `test/arch` xanh; router test luật (b), (c), (d) và `TestHopDongRouteGuard_KhopNest` (gồm anonymize) xanh.
3. authdiff trên đầu nhánh: anonymize ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff; `TestAuthdiff_2a`, `TestAuthdiff_2b` hồi quy 0 diff; bảng dán vào PR.
4. X1–X8 ×3 (24 dòng PASS); output dán vào PR.
5. **Sổ:**
   - `docs/nest-bugs.md`:
     - NB-049, NB-053, NB-055;
     - NB-050, kèm `["ADMIN"]` cache ấm;
     - NB-052, kèm "đạt được qua HTTP";
     - NB-054, kèm `String(reason)` và chữ "thân Undefined";
     - NB-057 (email ẩn danh trùng; golden và authdiff `trung-email`), NB-058 (`Decimal` giả treo Nest; khoá ở corpus, ca treo trong tiến trình con có hạn giờ).
   - `docs/intentional-diffs.md`:
     - ID-024 (cột Go ghi các ca đạt qua HTTP), ID-025;
     - mở rộng ID-001, ID-006, ID-008 (anonymize);
     - mở rộng ID-023 (anonymize: urlencoded Nest 201, Go 500; golden `auth-off-anonymize-urlencoded`);
     - mở rộng ID-026 (golden `auth-off-anonymize-utf16`), ID-027 (anonymize dùng chung CSRF), ID-029 (Policies; test `CoQuyen`);
     - mở rộng ID-028 (`role` không phải chuỗi ⇒ 401 ở Verifier), ID-034 (anonymize, T_a = 2272);
     - ID-036 (giải `DateTime`/`Decimal`, `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi ⇒ 500 trước UPDATE; golden `reason-datetime`, `reason-decimal`, corpus `id036`).

   Mỗi dòng có test khoá nó (§13.4).
6. Probe và oracle: các `TestProbeAuthOffline_*` của 2a, 2b, `VetPoliciesTaiTaoOracle`, ba test tái tạo của §13.4.1 và các test chốt an toàn của probe mới đều `--- PASS`.
7. `kiemphien` sạch trên dev trước khi mở PR.
8. Quét bí mật trên mọi file của diff: giá trị `.env`, regex JWT, regex hash bcrypt ⇒ rỗng.

**DoD PR cắt anonymize:** cổng §10.6 chạy lại trên đầu master; dòng cutover-log; smoke §13.5; phiên tải đạt; `kiemphien` sạch sau cắt. **DoD SP2 xong** khi 5 route ở mode `go` (§1.3).

### 13.7 Điểm chủ dự án đã chốt (2026-10-12)

Tiêu chí dùng để chấm: (1) khớp Nest 1:1 ở mức quan sát được (status, msg, vết, state); (2) an toàn dữ liệu dev (QĐ2, A32, luật dừng 2); (3) tất định và kiểm được bằng golden/authdiff; (4) rủi ro hồi quy route đã cắt; (5) tiền lệ đã chốt. Phân tích phương án giữ lại làm vết.

1. **Kiểm sau khi cắt anonymize mà không anonymize user dev thật** (luật dừng 2).
   - (a) **Mặc định theo A32** ("register và anonymize thành công chỉ kiểm trên app offline"), không cần chọn: smoke và phiên tải chỉ đi đường không ghi DB (401, 403 CSRF, 403 Policies của USER qua `:8000` tới uuid không tồn tại, sau chốt chỉ đọc). Đường 201/404/500 dựa trên golden offline và authdiff (Nest thật chạy offline trên database test).
   - (c) Tạo nạn nhân riêng trên DB dev rồi anonymize thật: **bị A32/QĐ2 loại**, không phải phương án.
   - (b) Chủ dự án tự gửi **một** request bằng tài khoản ADMIN dev tới một uuid không tồn tại, sau chốt chỉ đọc (lệnh dưới), để nhận 404 mà không ghi `iam.users`.

     ```bash
     docker exec -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale -c 'BEGIN READ ONLY' -c "SET LOCAL statement_timeout = '5s'" -c "SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-00000000dead'::uuid" -c 'COMMIT'
     ```

   - Khuyến nghị lúc soạn: (a), (b) tuỳ chọn.
   - **Chủ dự án chốt 2026-10-12:**
     - kiểm sau cắt chỉ đi đường không ghi DB: 401, 403 CSRF, 403 Policies của USER tới uuid không tồn tại, sau chốt chỉ đọc;
     - **không có request ADMIN nào**, tức không làm (b);
     - §13.5 mục 2, 3 theo đúng chốt này.

2. **`reason` lồng sâu** (Node offline mục 2, 3; a25–a27). Nest: `RangeError` trong bộ tuần tự JSON của Prisma **sau UPDATE** ⇒ 500, user đã scrub, không audit, phiên còn. Ngưỡng theo hình và trạng thái JIT ở M7.
   - (a) Mở rộng ID-034 sang anonymize: Go 500 khi độ sâu `reason` (định nghĩa M7) ≥ T_a cố định, kiểm sau SELECT, trước UPDATE: không scrub, hợp ID-024.
   - (b) Không mô phỏng: Go ghi tới khi PG từ chối (khoảng > 10 000 tầng); status khác Nest ở dải lớn ⇒ cần mã ID mới.
   - Khuyến nghị lúc soạn: (a).
   - **Chủ dự án chốt 2026-10-12: (a).** Cụ thể:
     - ID-034 mở rộng sang anonymize;
     - T_a = 2272, cố định, là ngưỡng lạnh nhỏ nhất của corpus, đo lại ở Task 2(c);
     - kiểm trước UPDATE.

     Cùng tiền lệ T của ID-034 ở lát 2b, nơi T cũng là ngưỡng lạnh nhỏ nhất (§12.8 mục 1, §19 mục 1). Corpus khoá:
     - T_a − 1 ⇒ 201 ở mọi hình;
     - ≥ 5000 (mọi hình trừ `proto`) và ≥ 12 000 (`proto`) ⇒ 500;
     - dải giữa ghi `khongTatDinh`.

     **Dải lệch so với Nest lạnh** (Nest 201, Go 500), theo số đo của M7:
     - mảng: không lệch;
     - object: 2272–2506;
     - xen: 2272–2640 (2641 chưa đo);
     - `type`: đúng 2272;
     - `raw`: theo định nghĩa độ sâu của M7, `values` thay chỗ object `kc`, nên ngưỡng là 2272 và không lệch (review-2 §5 ghi "đúng 2272" theo định nghĩa cũ);
     - `proto`: 2272–2790;
     - `giu`: đúng 2272;
     - `enum`, `json`: không lệch.

     Ở trạng thái nóng (150 request trước), Nest 201 xa hơn: mảng < 3000; object < 5000; xen < 4000; `type`, `raw`, `giu`, `enum`, `json` < 3500; `proto` tới 8000 (500 ở 12 000).

     **Hình chưa đo** (bọc Raw dưới object giữ nguyên, chỉ `Z` duyệt, object dưới Raw) chỉ có thể lệch theo chiều Nest 201, Go 500, trong khoảng từ 2272 tới ngưỡng thật; không có chiều ngược (M7, review-3 §3). Các hình review-2 N3 (key ngoài `values`, key thừa của object tagged, key trùng bị ghi đè, cây `values` làm prototype) **không còn lệch** vì định nghĩa độ sâu M7 không đếm chúng: x05–x07, x09 ra 201 ở cả hai bên.

     Định nghĩa độ sâu M7 sửa ở đợt sửa cuối lát 2c (lá nguyên thuỷ mà `K` thăm chiếm một tầng; T_a giữ 2272; dải lệch theo số đo mới): xem §20 mục 17.

3. **`role` không phải chuỗi trong JWT ký đúng** (số, bool, mảng, object; chỉ dựng được khi có secret).
   - Nest: `perms:${role}` ⇒ số/bool/object ⇒ 500 ở Policies (sau `ZADD`); `["ADMIN"]` ⇒ key `perms:ADMIN` ⇒ qua Policies khi cache ấm (anonymize chạy thật), 500 khi lạnh (d11–d13, z29, z30). NB-050 thêm ý: `role: ["ADMIN"]` được **quyền ADMIN** khi `perms:ADMIN` đang ấm (d12), cùng loại leo thang với `role` khuyết.
   - Go hôm nay (SP0, mọi route Protected): golang-jwt không giải được `claims.Role string` ⇒ 401 `Token không hợp lệ` ở Verifier lượt một, trước `ZADD` (Node offline mục 7). A21 viết "`role` khuyết hay lạ ⇒ 500 ở bước Policies", nên chữ A21 và hành vi Verifier lệch nhau ở ca này.
   - (a) Giữ 401 ở Verifier, ghi vào cột Go của ID-028. (b) Verifier nhận `role` mọi kiểu để `Perm` trả 500 (ID-025).
   - Khuyến nghị lúc soạn: (a).
   - **Chủ dự án chốt 2026-10-12: (a).**
     - Giữ 401 ở Verifier.
     - Ghi vào cột Go của ID-028: "access: `role` không phải chuỗi ⇒ 401 `Token không hợp lệ`, mọi route Protected".
     - Chữ "lạ" trong A21 hiểu là **chuỗi nằm ngoài enum** (ID-025).
     - Golden `role-so` (`roleJSON: 5`) và test `TestAuthAnonymize_RouterThat_RoleKhongPhaiChuoi_401` khoá chốt này.

4. **Email ẩn danh trùng ⇒ 500 vĩnh viễn** (c02).
   - Email ẩn danh tất định theo email gốc (`deleted-<sha256(email)[:16]>@anonymized.local`). User A anonymize xong, email gốc được giải phóng, user B đăng ký lại cùng email, anonymize B ⇒ UPDATE 23505 ⇒ 500, không ghi gì, lặp lại mãi.
   - (a) Cấp NB mới (ngoài dải giữ chỗ §9.1; luật dừng 3). (b) Gộp vào chữ NB-054.
   - Khuyến nghị lúc soạn: (a).
   - **Chủ dự án chốt 2026-10-12: (a), cấp NB-057; Go port nguyên** (23505 ⇒ ROLLBACK ⇒ 500). Đề xuất sửa sau cutover: thêm hậu tố ngẫu nhiên hay id vào email ẩn danh. Golden `trung-email` và authdiff `trung-email` khoá.

5. **Nhánh giải tagged của `Z()` qua `values` của `__prismaRawParameters__`** (review-2 N2, §4). Bằng chứng cho thấy port 1:1 không làm được:
   - `Decimal` giả (`toStringTag`) làm decimal.js lặp vô hạn **sau UPDATE**: Nest treo event loop, user đã scrub (Node offline mục 10);
   - `DateTime` theo `new Date` phụ thuộc `TZ` của tiến trình, nên corpus tái tạo khác giữa máy dev và CI;
   - `BigInt`, `Bytes`, `Json` nhận `value` không phải chuỗi theo luật ép kiểu riêng.

   Các phương án (review-2 §4.3; số ca lệch status trên 105 ca `reason` của corpus lượt 1):

   | Phương án | Ca lệch | Ghi chú |
   |---|---|---|
   | (a) port trọn | 0 | không làm được 1:1 ngoài corpus (treo, `TZ`); cỡ 1,5–2 k dòng Go |
   | (b) port hai lượt, trừ giải `DateTime`/`Decimal` (500 trước UPDATE) | 2 (y10, y12) | — |
   | (b′) (b), cộng chặn `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi | vẫn 2 | — |
   | (c) 500 với mọi key đặc biệt | 56 | — |
   | (d) bỏ hẳn nhánh `kc` | 17 | — |

   - Khuyến nghị lúc soạn: (b′).
   - **Chủ dự án chốt 2026-10-12: (b′).** Port hai lượt `Ro`/`Z` của Prisma, **trừ** phần giải tagged:
     - khi `Z` giải tagged (`yp`) `DateTime`/`Decimal` ở bất kỳ dạng `value` nào, hay `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi ⇒ Go 500 **trước UPDATE** (không scrub), kiểm ngay sau SELECT, cùng chỗ với kiểm độ sâu. Tag mà `Z` không đi tới (trong cây Raw, dưới object giữ nguyên, trong `value` của `Enum`/`Raw`) không thuộc ID-036 (M7);
     - cấp **ID-036** cho lệch này. Hôm nay lệch 2/105 ca so với Nest (y10: `DateTime` hỏng, Nest ghi `null`, 201; y12: `Decimal` `"1.50"`, Nest ghi `"1.5"`, 201), cộng x08, x10 của lượt 2;
     - cấp **NB-058** cho lỗi Nest treo (`Decimal` giả làm decimal.js lặp vô hạn sau UPDATE, chặn event loop). Go không port;
     - `BigInt`, `Bytes`, `Json` có `value` là chuỗi, `Enum`, `Raw`, `FieldRef` vẫn port như M7;
     - ca treo **không bao giờ** được gửi tới Nest sống, kể cả `:8100`. Corpus offline chạy nó trong tiến trình con riêng có hạn giờ cứng (M7, §13.4.1, mẫu `k2c-treo.mjs`).

**Các điểm addendum tự quyết** (chi tiết hoá hay sửa Go cho khớp Nest, không chạm QĐ/A; chủ dự án có thể bác):
- **Port nguyên hai lượt tuần tự của Prisma cho `reason`** (M7), trừ phần giải tagged đã chốt ở điểm 5. Gồm:
  - Raw khi `$type` truthy (review-1 C1), kể cả bọc Raw in nguyên dưới object giữ nguyên (review-2 N1);
  - `__prismaRawParameters__` thay bằng `values`;
  - `toStringTag` Decimal ném;
  - kiểm `constructor` của `Z()`.

  Đây là hành vi Nest, không cần mã.
- **Định nghĩa độ sâu** chỉ đếm phần cây Prisma thật sự duyệt hoặc tuần tự (review-2 N3). Đây là chi tiết hoá của ID-034 mở rộng (điểm 2), không thêm lệch.
- **Cách đọc A43.** A43 ("app Nest offline dùng Redis thật DB 15") ràng buộc app của golden offline và authdiff, nơi vết lệnh và dump Redis được so. Corpus `reason` (Task 2(b), 2(c)) chạy app offline với Redis giả trong bộ nhớ, vì nó chỉ so `new_value`, status và trạng thái DB, không so vết hay dump Redis. Redis giả cũng giữ probe ngoài instance Redis dùng chung (sự cố 2026-10-07). Oracle vết `CoQuyen` (Task 2(d)) so vết nên chạy trên DB 15 thật.
- Không mở rộng ID-023 cho "thân vắng": `jsbody` phân biệt được (2a), và qua proxy POST không thân tới cả hai backend thành `Content-Length: 0` (Node offline mục 6). §14 dòng đầu đóng.
- Kiểm `reason` (`jsonLyDo` ném, độ sâu, ID-036) sau SELECT, trước UPDATE; `String(reason)` ném ⇒ 500 sau khi xong (port nguyên, NB-054 mở rộng chữ).
- Log của Go không ghi nội dung `reason` (`auth.an_danh` chỉ có `userId`, `correlationId`, số phiên). Log không phải hợp đồng (tiền lệ §12.1 M6); NB-054 đã ghi lỗi "reason vào log" của Nest. Thay chữ §8.4 bước 6 "Log … như Nest".
- Không `FOR UPDATE`; không hẹn giờ tổng của tx; `Acquire` ≤ `pg.HanLayKetNoi`; `AnDanhUser :execrows`, 0 dòng ⇒ 500.
- Không thêm mã X (§13.4.5); thêm chốt `kiemPathKhongAnonymize` cho harness X.
- Định dạng golden: seed nạn nhân, `nanNhan` + xoá audit đầu mục, `roleJSON`, `khongContentType`, bước `auditLoi`, `suaUser.role`, `DocUserTheoID`, replay gửi `Content-Length: 0`.
- Golden sống 403 Policies làm Nest dựng lại `perms:USER` trên Redis dev qua API (đã chấp nhận ở §13 cũ và §10.7).

### 13.8 Sửa mô tả theo bằng chứng

Không đổi QĐ hay A; áp vào mục gốc khi ghép addendum, danh sách giữ làm vết.
1. **§8.4 dòng "Thân":** "Thân `Undefined` (không gửi, hay loại không parse kể cả urlencoded) ⇒ `TypeError` ⇒ 500 trước khi ghi gì" sai một nửa. Nest parse urlencoded bằng qs ⇒ 201 và ghi thật (a04 `reason=abc` ⇒ `new_value.reason = "abc"`; a05 urlencoded rỗng ⇒ 201); 500 ở urlencoded là của Go (ID-023). `Undefined` chỉ khi không thân thật (không `Content-Length`, không `Transfer-Encoding`), `Content-Type` khác JSON/urlencoded, hay không `Content-Type` (a01, a06, a07). 500 này đến **sau mọi guard** (đã `ZADD`, đã dựng lại `perms:ADMIN` nếu lạnh), trước SQL.
2. **§8.4 dòng "500":** thêm các ca sau:
   - `reason` có `\u0000` hay surrogate lẻ ⇒ INSERT audit lỗi (22P05, 22P02) sau UPDATE (a18, a19, g14);
   - `reason` làm bộ tuần tự Prisma ném ⇒ 500 sau UPDATE (M7: h02, y01, y05, y09, y13, y15, z07, z15);
   - `reason` lồng sâu ⇒ `RangeError` sau UPDATE (a25–a27, z03, z28);
   - UPDATE trùng email ẩn danh ⇒ 23505, không ghi (c02);
   - `String(reason)` ném ở dòng log `user-anonymization.service.ts:76` ⇒ 500 **sau** khi đã scrub, audit, huỷ phiên (i01, i03–i05, z14).
3. **§8.4 bước 3 và câu cuối** ("`new_value` = giá trị JSON nguyên dạng", "`reason` giữ bằng `json.RawMessage`"; cả KS2 M3 §6.1): sai. Nest ghi `K(Z(Ro(…)))` của Prisma (M7). Một số hệ quả:
   - số theo double, `1e400` ⇒ `null`, `-0` ⇒ `0`;
   - key trùng lấy cuối; UTF-8 hỏng ⇒ U+FFFD;
   - key `__proto__` bị bỏ **ở object thường**, nhưng giữ nguyên trong cây có `$type` truthy (Raw, review-1 C1);
   - `__prismaRawParameters__: true` thay bằng `values`;
   - object có `$type` chuỗi được giải tagged; bọc Raw dưới object giữ nguyên in nguyên (review-2 N1).

   Go tuần tự hoá từ `jsbody.Value` theo M7, trừ giải `DateTime`/`Decimal` (ID-036) (vắng ⇒ bỏ key, `null` ⇒ `null`), không dùng byte thô của thân.
4. **§8.4 bước 1:** thêm "không `FOR UPDATE`" (port: hai anonymize đồng thời ⇒ hai audit).
5. **§8.4 bước 5:** thêm: lệnh Redis lỗi ⇒ khối dừng (ZRANGE lỗi ⇒ không `DEL` zset) và vẫn 201 (e03); zset vắng ⇒ vẫn `DEL` (e01); sid mồ côi ⇒ vẫn `DEL` + `SETEX` (e04); lệnh là `SETEX`, không `SET … EX`.
6. **§8.4 bước 6:** dòng log nằm sau khối Redis và có thể ném (mục 2); Go không ghi nội dung `reason` (§13.7, phần tự quyết).
7. **§8.4 dòng "Guard":** key `rate_limit:<adminId>:<path>` dùng path **thô** (`req.path`): `%7B…%7D`, `%62` giữ nguyên (f03, b14), như `EscapedPath`. Mỗi path một bucket.
8. **§8.2:**
   - Câu "HEAD bị từ chối ⇒ 403 thân rỗng" không áp cho anonymize. `HEAD`/`GET` path anonymize ⇒ 404, không qua guard (d15, d22, z31). Câu này dành cho route GET có Policies (SP3).
   - "`guard.Perm(p)` là một `Step`" ⇒ `guard.Perm(ps…)` kiểu `guard.Buoc`, nhận nhiều permission.
   - Tiêu đề "PoliciesGuard (`platform/authz`, 2c)" ⇒ "PoliciesGuard (`platform/authz` + `platform/guard` + `iam/rbac`, 2c)".
9. **§8.2 "Mỗi 403 đều dựng lại cache (2 câu SQL với USER, 4 với SELLER)":** đúng (d01, d03); thêm ADMIN lạnh 6 câu (d04). Go một câu JOIN mỗi role; số câu SQL không phải hợp đồng.
10. **§8.3 bảng:**
    - Dòng "claim vắng": thêm "anonymize chạy thật: 201, scrub, `perms:undefined` 62 key; câu `role_permissions` không có điều kiện `role`" (d06).
    - Dòng `null`/`""`/lạ: Nest gửi một `SISMEMBER perms:<chuỗi>` rồi mới 500 (d07–d10, d14); Go không gửi (ID-025) ⇒ golden ghi lệch vết.
    - Thêm dòng "role không phải chuỗi" theo §13.7 điểm 3 (số d11, bool z29, object z30 ⇒ 500; `["ADMIN"]` d12/d13).
11. **§8.3/ID-025 "không chạm Redis/DB":** hiểu là ở bước Policies; `ZADD` của RateLimit và `GET` của hai lượt JWT đã chạy trước.
12. **§4.3:** khối "ANONYMIZE (2c): xem §8.4" thay bằng khối vết §13.2.
13. **§4.4:** thêm SQL Prisma của anonymize (KS2 M3 §5.2; Node offline với PG thật: SELECT `LIMIT $2 OFFSET $3` = `["<id>","1","0"]`, UPDATE 8 cột + `WHERE id`, INSERT 6 cột) và sqlc Go (M6).
14. **§4.5:**
    - dòng `user.anonymized`: `new_value` theo M7; tìm dòng audit theo `(action, entity_id)` vì `correlation_id` NULL;
    - "Test và authdiff tìm dòng audit theo `correlation_id`, chờ tối đa 2 s" không áp cho anonymize: audit ghi đồng bộ trong transaction (§13.2).
15. **§10.3 mục "Audit"/"DB":** anonymize tìm audit theo `(action, entity_id)`; dump `iam.users` của anonymize theo id, có `phone`, `avatar`.
16. **§10.7:** `sp2-anon-NNN` chưa có trong `auth-seed.sql` (2c thêm, §13.4.3); `docUser`/`authdiff.DocUser` chưa có `phone`, `avatar`.
17. **§14 dòng đầu** (`Content-Length: 0`): đã đo ở 2a (`TestDoc_ContentLength0VaKhongThan_ServerThat`, `internal/platform/jsbody/jsbody_test.go:339-358`): Go phân biệt được, không cần mở rộng ID-023. Thêm: qua proxy `:8000` POST không thân thành `Content-Length: 0` ở cả hai backend (Node offline mục 6); replay golden Go phải gửi `Content-Length: 0` (§13.4). Đổi lát xử lý thành "đóng (2a đo; 2c dùng)".
18. **§14:**
    - dòng "Bảng route→guard là ảnh chụp dist 2026-10-03": thêm "Nest `:8100` khởi động lại 2026-10-11 16:59:53, vẫn `dist` 2026-10-03 11:25; plan kiểm lại";
    - thêm dòng **độ sâu `reason`** (lát 2c; ngưỡng phụ thuộc hình và JIT, §13.7 điểm 2);
    - thêm dòng **nhánh tuần tự đặc biệt của Prisma** (lát 2c; port theo corpus M7, trừ giải `DateTime`/`Decimal` ⇒ ID-036; ca treo NB-058 chỉ chạy offline trong tiến trình con có hạn giờ; sinh lại corpus khi Nest nâng Prisma).
19. **§13 cũ / §16 "sửa ADR-001 phần guard cục bộ":** đã làm ở 2a (`docs/adr/001-thu-tu-middleware-chain.md:272-286`); 2c chỉ thêm tên test của `Perm`.
20. **§9.1:**
    - NB-052: thêm "đạt được qua HTTP, không cần lỗi hạ tầng: `reason` có NUL, surrogate lẻ, lồng sâu, hay làm bộ tuần tự Prisma ném (`__proto__: null` **ngoài** cây `$type` truthy, `$type: ""`, `toStringTag` Decimal…)" (a18, a19, a25, h02, y01, z15). Trong cây `$type` truthy, `__proto__: null` không lỗi (z02, z06).
    - NB-054: chữ "Thiếu thân ⇒ 500" sửa thành "thân `Undefined` (không CL/TE, hay `Content-Type` khác JSON/urlencoded) ⇒ 500", vì client thật gửi `Content-Length: 0` ⇒ 201. Thêm "`reason` có key `toString` ⇒ 500 sau khi đã scrub, audit, huỷ phiên (dòng log `:76`)" (i01, z14).
    - NB-050: thêm "anonymize thực thi với token thiếu `role`" (d06) và "`role: ["ADMIN"]` được quyền ADMIN khi `perms:ADMIN` ấm" (d12).
    - Thêm **NB-057** và **NB-058** vào bảng §9.1 sau NB-056, đúng thứ tự mã (mục 25, 26). Câu "Mã NB-031…NB-056 do spec SP2 §9.1 giữ chỗ" nằm ở `docs/nest-bugs.md:15`, không ở spec: đổi thành "…NB-058" lúc ghi sổ (Task 12), không phải lúc ghép spec.
21. **§9.2 ID-024 cột Go:** ghi các ca đạt được qua HTTP mà Go ROLLBACK còn Nest scrub nửa vời: NUL, surrogate lẻ, bộ tuần tự Prisma ném, độ sâu; cộng INSERT/COMMIT lỗi hạ tầng.
22. **§3.1:**
    - dòng `platform/authz` ("PoliciesGuard: … `Checker`, bước `Perm`"): bước `Perm` nằm ở `platform/guard`; `platform/authz` có `Permission`, `TatCa`, `RoleHopLe`, `Checker`, thông điệp;
    - dòng `cmd/api/wire_iam.go` ("`mountIAM(r, d, g)`: dựng `rbac`, `audit`, `auth`"): từ 2c, `rbac.Module` dựng trong `buildMux` và truyền vào `mountIAM(r, d, g, q)` (M4).
23. **§10.1:** thêm dòng `p-permissions.mjs` (snapshot permission, 2c), `p-anonymize-ly-do.mjs` (corpus `reason`, độ sâu; 2c), `p-auth-offline.mjs --vet-policies` (oracle `CoQuyen`, 2c); dòng `p-route-guard.cjs` đã có.
24. **§5.1, §8.4 header:** 401/403/404/500 của anonymize có `X-Correlation-ID`, không `X-RateLimit-*`; 403 USER dài 84 byte (d01); `ETag` ở mọi response Nest (ID-001).
25. **§9.1, dòng mới NB-057** (chủ dự án chốt 2026-10-12, §13.7 điểm 4):

    | Mã | Phạm vi (lát) | Hành vi Nest | Go | Bằng chứng | Đề xuất sửa (sau cutover) |
    |---|---|---|---|---|---|
    | NB-057 | anonymize (2c) | Email ẩn danh tất định theo email gốc (`deleted-<sha256(email)[:16]>@anonymized.local`). User A anonymize xong, user B đăng ký lại cùng email gốc, anonymize B ⇒ UPDATE 23505 (`users_email_key`) ⇒ 500, không ghi gì, lặp lại mãi | port nguyên (ROLLBACK, 500) | Node offline c02; `db/schema.sql:2116` | thêm hậu tố ngẫu nhiên hay id vào email ẩn danh |

26. **§9.1, dòng mới NB-058** (chủ dự án chốt 2026-10-12, §13.7 điểm 5):

    | Mã | Phạm vi (lát) | Hành vi Nest | Go | Bằng chứng | Đề xuất sửa (sau cutover) |
    |---|---|---|---|---|---|
    | NB-058 | anonymize (2c) | `reason` có `{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":{"toStringTag":"[object Decimal]","s":…,"e":…,"d":[1,0]}}}` (hay `d:[null]`, `d:[false]`) ⇒ `Z()` của Prisma gọi `new Decimal(value)`, decimal.js chép `s`/`e`/`d` rồi `toJSON` lặp vô hạn **sau UPDATE**. Request không trả, event loop bị chặn với mọi request khác, user đã scrub, không audit, phiên còn. Chỉ ADMIN gửi được (hay token ký đúng thiếu `role`, hay `role: ["ADMIN"]` khi `perms:ADMIN` ấm: NB-050) | **không port** ⇒ ID-036 (500 trước UPDATE); chủ dự án chốt 2026-10-12 (§13.7 điểm 5) | Node offline mục 10 (`k2c-treo.out`); review-2 §4.1 (`@prisma/client-runtime-utils` `index.js:2151`, `:1248`) | không nhận `__prismaRawParameters__` hay `$type` từ dữ liệu người dùng; validate `reason` là chuỗi |

    Đề xuất của addendum, **không** thuộc quyết định 5 và chưa được chủ dự án chốt: thứ tự ưu tiên sửa sau cutover đặt NB-058 ngay sau NB-047, vì một request làm sập Nest (review-3 m9). Ghi vào sổ chỉ khi chủ dự án đồng ý.
27. **§9.2, dòng mới ID-036** (chủ dự án chốt 2026-10-12, §13.7 điểm 5), sau ID-035. Câu "`ID-023`…`ID-035` là mã spec SP2 §9.2" nằm ở `docs/intentional-diffs.md:9`, không ở spec: đổi thành "…`ID-036`" lúc ghi sổ (Task 12):

    | Mã | Phạm vi (lát) | NestJS | Go | Lý do | Xem lại khi |
    |---|---|---|---|---|---|
    | ID-036 | anonymize (2c): `reason` mà lượt `Z()` của Prisma giải tagged `DateTime`/`Decimal`, hay `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi | `new Date(value)` (phụ thuộc `TZ` của tiến trình), `new Decimal(value)` (có dạng treo, NB-058), ép kiểu `Buffer.from`/`BigInt`/`String`; ghi `new_value` rồi 201, hay ném sau UPDATE, hay treo | 500 `Internal server error` trước UPDATE, ROLLBACK, không scrub, không Redis. Lệch status trong corpus: y10, y12, x08, x10 (Nest 201) | port 1:1 không làm được (treo, `TZ`); tiền lệ ID-034 (Nest không tất định ⇒ Go 500 tất định trước khi ghi); chỉ ADMIN cố tình gửi mới tới được (hay token ký đúng thiếu `role`, hay `role: ["ADMIN"]` khi cache ấm: NB-050); chủ dự án chốt 2026-10-12 (§13.7 điểm 5) | có client hợp lệ cần các tag này |

28. **§9.2, mở rộng dòng có sẵn** (chủ dự án chốt 2026-10-12):
    - ID-028, cột Go: thêm "access: `role` không phải chuỗi (số, bool, mảng, object) ⇒ 401 `Token không hợp lệ` ở Verifier, mọi route Protected; A21 'lạ' = chuỗi ngoài enum" (§13.7 điểm 3);
    - ID-034, phạm vi: thêm "anonymize (2c): độ sâu `reason` theo định nghĩa M7, T_a = 2272 cố định, 500 trước UPDATE"; cột Nest thêm "RangeError của bộ tuần tự Prisma sau UPDATE, ngưỡng theo hình và JIT" (§13.7 điểm 2).

## 14. Chưa xác minh, rủi ro, và lát xử lý

| Điều chưa biết / rủi ro | Lát | Cách xử lý |
|---|---|---|
| `net/http` có phân biệt "không có thân" với `Content-Length: 0` không (Nest: `Undefined` và `{}`; chỉ lộ ở anonymize: 500 và 201) | đóng (2a đo; 2c dùng) | **đã đo ở 2a** (`TestDoc_ContentLength0VaKhongThan_ServerThat`, `internal/platform/jsbody/jsbody_test.go:339-358`): Go phân biệt được, không cần mở rộng ID-023. Qua proxy `:8000`, POST không thân thành `Content-Length: 0` ở cả hai backend (Node offline mục 6 của §13); replay golden Go phải gửi `Content-Length: 0` (§13.4) |
| JSON lồng rất sâu tới login/register: `stripProtoKeys` và class-transformer của Nest đệ quy ⇒ `RangeError` ⇒ 500, ngưỡng phụ thuộc hình dạng và trạng thái JIT | 2b | **đã chốt:** ID-034, §12.8 mục 1 (Go 500 từ độ sâu T cố định, T đo ở Task 2 của §12.7; corpus khoá T − 1 và ≥ 4000, dải giữa `khongTatDinh`) |
| `name` chứa surrogate lẻ khi register thành công (KS2 R15) | 2b | **đã xác minh ở tầng pg** (Node offline mục 7 của §12): byte gửi đi là `EF BF BD` (U+FFFD); Go ghi `ChuoiUTF8()`; golden offline `auth-off-register-ten-surrogate` khoá đầu-cuối (§12.5.3) |
| Prisma 7.8 ở production (`maxWait` 2 s nhỏ hơn `connectionTimeoutMillis` 10 s): tx bị bỏ vì `maxWait` vẫn nằm trong hàng chờ của pool; khi có kết nối thì chạy `BEGIN` rồi trả kết nối về pool mà không `ROLLBACK` (`@prisma/client` 7.8.0 `runtime/client.js`: `o.then(s => s.rollback())`; `@prisma/adapter-pg` `PgTransaction.rollback()` chỉ `release()`). Node offline mục 9 của §12: sau ca pool cạn, pool còn `idle in transaction=1`. Câu lệnh sau dùng kết nối đó chạy trong transaction đang mở (không tự commit). Dev (`maxWait` = `connectionTimeoutMillis` = 10 s) không rò: pool hết hạn chờ cùng lúc | 2b | Go không mô phỏng: `Acquire` quá hạn thì không `BEGIN`. Hệ quả ở Nest chưa đo. Chủ dự án chốt 2026-10-06: ghi sổ NB-056, Go không port ⇒ ID-035 |
| Template V8 đổi khi Nest nâng Node | khi nâng | sinh lại corpus §10.1 (`p-jsbody.mjs`), như S37 |
| `Secure` của cookie ở production chưa probe sống | 2a | golden offline `NODE_ENV=production` (§11.5) |
| Khoá email/IP, `User không tồn tại`, register 201, anonymize 201 chưa probe sống | 2a–2c | golden offline + authdiff (QĐ2) |
| Race NB-031 khi hai backend cùng sống: cùng trình tự lệnh nên cùng tập kết quả; độ trễ Go khác Node làm phân bố nhánh (a)–(d) khác | 2a | chấp nhận (cùng lớp kết quả); test X chạy tuần tự, không song song |
| Test xoay vòng chập chờn vì token tất định theo giây (KS2 R8) | 2a | mọi lượt phát cách ≥ 1,1 s; X4 thử lại tới khi cùng giây |
| Thứ tự `perms` phụ thuộc listpack (≤ 128 phần tử, ≤ 64 byte): CI `redis:7` mặc định cùng cấu hình | 2a | integration kiểm `OBJECT ENCODING` = listpack, đỏ nếu khác |
| Nest dựng lại `perms` không nguyên tử làm Go thấy key rỗng | 2a | Go dựng lại (đúng, thêm SQL); không phải lỗi hợp đồng |
| `X-Correlation-ID` gửi hai dòng: Node nối `", "`, Go (SP0) lấy dòng đầu; ảnh hưởng `audit_logs.correlation_id` | 2a | đo trong corpus header; lệch thì đăng ký mở rộng một ID có sẵn hay ID mới (luật dừng 3) |
| Redis sập ở route auth: độ trễ Nest (ioredis thử lại) khác Go | 2a | mở rộng ID-008, không probe sống |
| bcrypt ở Go không bị giới hạn bởi threadpool 4 luồng như Node: dưới tải, nhiều phép so chạy song song hơn | 2b | không đổi hợp đồng; theo dõi CPU khi load test |
| Bảng route→guard là ảnh chụp `dist` 2026-10-03; Nest `:8100` khởi động lại 2026-10-11 16:59:53, vẫn `dist` 2026-10-03 11:25 | 2c | plan kiểm lại giờ khởi động và `dist`; bước sinh JSON chạy lại mỗi khi Nest đổi guard hay permission |
| Độ sâu `reason` của anonymize: Nest `RangeError` sau UPDATE, ngưỡng phụ thuộc hình và trạng thái JIT | 2c | **đã chốt:** ID-034 mở rộng, §13.7 điểm 2 (T_a = 2272 cố định, kiểm trước UPDATE; corpus khoá T_a − 1 và ≥ 5000, ≥ 12 000 với hình `proto`; dải giữa `khongTatDinh`) |
| Nhánh tuần tự đặc biệt của Prisma cho `reason` (`$type`, `__prismaRawParameters__`, `toStringTag`, `constructor`, `__proto__`) | 2c | port theo corpus M7 (§13.1), trừ giải `DateTime`/`Decimal` (và `BigInt`/`Bytes`/`Json` có `value` không phải chuỗi) ⇒ ID-036; ca treo NB-058 chỉ chạy offline trong tiến trình con có hạn giờ; sinh lại corpus khi Nest nâng Prisma |
| Cookie sai thuộc tính dính 7 ngày sau rollback (KS2 R5) | 2a | golden khoá thuộc tính đúng y trước PR cắt |
| Redis DB 15 dùng chung giữa các lượt chạy song song của nhiều tác tử | 2a | khoá tiến trình (file lock) quanh mỗi lượt golden/authdiff; một lượt một lúc |
| CORS/OPTIONS cho path auth khi tắt Nest (ID-004) | trước tắt Nest | ngoài SP2 |
| Metric HTTP của Go (`obs` đứng trước `jsbody`) đếm cả lỗi body-parser, `HttpMetrics` của Nest thì không (nó chạy sau body-parser) | 2a | chỉ là metric, không phải hợp đồng HTTP; ghi chú cạnh ID-022 khi thêm dòng |

## 15. Việc trước lần deploy thật đầu tiên (QĐ1)

1. Xoay **cả hai** `JWT_SECRET` và `JWT_REFRESH_SECRET` thành giá trị ngẫu nhiên ≥ 32 byte, đặt **cùng giá trị** ở Nest và Go trong cùng một lần deploy. Mọi phiên đang có phải đăng nhập lại.
2. Kiểm Go từ chối secret < 32 byte khi `NODE_ENV=production` (làm ở 2a, A31) bằng một lần boot thử.
3. Xoay `SHADOW_MIRROR_SECRET` (cùng danh sách từ SP1 §7.6).
4. Gỡ secret và mật khẩu dev khỏi tài liệu ở lần sửa kế tiếp của từng file, không viết lại lịch sử git: `docs/adr/001-thu-tu-middleware-chain.md`, `docs/adr/001-env-fixes.patch`, `docs/superpowers/plans/2026-09-12-sp0-nen-tang.md`, `test/golden/requests.yaml` và `test/golden/responses/authn-401-session-revoked.json` (cả hai gỡ ở 2a.0, §11.1). **Đã làm ở PR 2a.0 cho cả năm file** (thêm `docs/superpowers/plans/2026-09-19-sp1b1-nen-duong-dan-4-route.md` có mật khẩu seed); quét `git grep -F` theo giá trị `.env` ra 0 file. Đổi mật khẩu seed dev chỉ khi repo có thể công khai (KS2 Q2).
5. `NODE_ENV=production` ở cả hai backend; kiểm `Set-Cookie` có `Secure` đúng vị trí (golden production của §11.5).
6. Kiểm ingress ghi XFF và proxy trong suốt (S8), để key `rate_limit`, `login_attempts:ip`, `tb:login` và `audit_logs.ip_address` trùng giữa hai backend.
7. `NODE_ENV`: Go chỉ so đúng chữ `production` (`cfg.Env == "production"`). `.env` lưu CRLF cho ra `"production\r"` ⇒ Go chạy như non-production (cookie không `Secure`, secret ngắn vẫn qua kiểm A31), còn Nest thì tuỳ nguồn: Nest tự đọc file `.env` qua dotenv (bỏ `\r` cuối dòng) nên vẫn boot ở production — Go và Nest lệch IM LẶNG; chỉ khi `\r` nằm sẵn trong env tiến trình thì Joi `valid('development', 'production', 'test')` (`env.validation.ts`) mới từ chối boot. Kiểm enum như Joi (và bỏ `\r`) ở một PR riêng trước lần deploy thật.

## 16. Sửa tài liệu khác (làm ở PR 2a.0 hay 2a, không ở commit spec này)

- **Spec gốc §9, dòng SP2:** phạm vi bỏ "ownership strategy, require-recent-auth" (sang dòng SP3, QĐ6); DoD thêm cổng QĐ7 và trỏ về spec này.
- **Spec gốc §5.3:** claim theo thứ tự `sub, role, sid, tokenType, iat, exp` (refresh không `role`); cookie đúng thuộc tính §5.2; CSRF so sau cookie-parser (§7.3).
- **Spec gốc §4.3 và §5.4:** dòng `cookieParser()` → `httpx.DocCookie`; dòng `ValidationPipe` → `platform/jsbody` + `platform/jsquery` (không `DecodeStrict` cho thân auth, KS2 M4 §6.1).
- **Spec gốc §6.6:** bước (2) "≥ 200 request shadow" chỉ cho GET; route POST dùng cổng QĐ7.
- **ADR-004:** §3.4 của spec này.
- **ADR-001, mục Hệ quả:** guard cục bộ (`@UseGuards`) chạy **sau** cả 5 guard toàn cục, nên `JwtAuthGuard` chạy hai lượt ở logout và anonymize (AZ-C1); lỗi CSRF luôn thắng lỗi quyền. **Đã làm ở 2a** (`docs/adr/001-thu-tu-middleware-chain.md:272-286`); 2c chỉ thêm tên test của `Perm` (§13.1 M8).

## 17. Điểm chủ dự án nên xem kỹ

1. **A25:** phần **đọc** `perms` (kể cả dựng lại cache khi key vắng) vào lát 2a, sớm hơn chữ "2c = RBAC" của QĐ6, vì `refresh` trả `permissions` và key `perms:*` thường hết TTL trên dev. Phần **kiểm quyền** vẫn ở 2c.
2. **§10.6:** cổng QĐ7 của hai route 2a dùng **tập con** X1, X3, X4, X6, X7, vì X2, X5, X8 cần login ở Go (2b). Đủ X1–X8 từ 2b.
3. **X7** là lần duy nhất test ghi thẳng Redis dev: `DEL perms:USER` (§10.5).
4. **Mã sai khác do controller thêm** (ngoài QĐ3, QĐ4): ID-026 (`br`, `utf-16*`… ⇒ 500), ID-027 (`j:` của cookie-parser), ID-028 (claim thiếu/sai kiểu), ID-029 (`MULTI`), ID-030 (`ORDER BY rp.id`), ID-031 (audit register sau `COMMIT`).
5. **A21:** `role` khuyết hay lạ ⇒ **500** (không phải 403), để chỉ ca "khuyết" khác Nest.
6. **A19:** 2a.0 là PR riêng, sửa hành vi của hai route đã cắt (khớp lại Nest, không cần ID).
7. **A44:** authdiff dùng đồng hồ ảo và bộ sinh cố định ở cả hai phía, nên so **trùng byte** thay cho chuẩn hoá theo thời gian thật; hành vi theo thời gian thật được kiểm ở ma trận X.

## 18. Ghi chú sau plan 2a (controller, 2026-10-05)

Plan: `docs/superpowers/plans/2026-10-05-sp2a-token-refresh-logout.md` (13 task, soạn bằng workflow dựng code thật; cây tham chiếu `sp2a-exp-lin` 3bde135 → 9b4c21e). Mọi chỗ plan lệch chữ spec §11 có bằng chứng trong mục "Quyết định khi soạn" của task, liệt kê ở "Cách đọc plan" → "Chỗ plan lệch chữ spec §11". Chữ spec theo plan ở các điểm sau:

1. **Hợp đồng soạn plan §3:** seed DB test ở `test/testdb/seed/{rbac.sql,auth-seed.sql}` (thay `test/golden/fixtures/`, §10.2(b), §11.5); race NB-031 ở `internal/iam/auth/dua_test.go` (thay `platform/authn`, §11.5); `GhiAudit` bind `user_id` dạng `text::uuid` (§4.4); mật khẩu tài khoản dev lấy từ `SEED_USER_PASSWORD`, vắng thì `SMOKE_USER_PASSWORD` (không dùng tài khoản SMOKE, §10.7).
2. **Redis DB 15 (A27):** mọi người dùng DB 15 (golden search, golden probe authn, `testredis.DB15`, probe Node/Python) đi dưới **một khoá file** `os.TempDir()/flash-sale-golang-redis-db15.lock`; khoá Redis `golden:replay-search:khoa` bỏ. Khoá theo `TMPDIR`: hai tiến trình khác `TMPDIR` không chia khoá (máy dev và CI để trống ⇒ `/tmp`).
3. **§4.1 Verifier:** "Verifier SP0, giữ" thêm một điều: `exp`/`nbf` có mặt mà không phải số JSON ⇒ 401 `Token không hợp lệ` (trùng `jsonwebtoken` 9.0.3 ⇒ JwtAuthGuard 401; chỉ dựng được khi có secret). golang-jwt cắt `exp` và `nbf` về giây trước khi so: `exp` = E,5 thì Go từ chối từ giây E, Nest từ E + 1; `nbf` = N,5 thì Go nhận từ giây N, Nest từ N + 1 — cửa sổ lệch một giây, sớm hơn giá trị claim dưới 1 s (chỉ dựng được khi có secret; Nest luôn ký số nguyên) — giữ, đăng ký ở ID-028 (mở rộng; `TestParseAccessToken_DongHoTiem_ExpNbfLeGiay_ID028`).
4. **§4.2 / ID-028 (`iat` của access):** golang-jwt v5.3.1 từ chối `iat` là `"abc"`, `true` nhưng **nhận** `"123"` và `null`; lời ID-028 trong sổ viết đúng phạm vi đo được.
5. **§4.5 audit, đồng hồ:** Go đọc `now()` đồng bộ trong `audit.Bo.Ghi`; Prisma của Nest đọc `Date` sau phần đồng bộ của `log()`. Hai bên chỉ khác khi đồng hồ chạy trong cùng một request, nên golden offline và authdiff giữ đồng hồ ảo **đứng yên trong một request**. Refresh 201 đọc đồng hồ 8 lần, logout 201 đọc 5 lần (tính cả audit).
6. **§11.3 module:** `auth.New` và `rbac` dựng `iamdb.Queries` trên kết nối lấy với hạn `pg.HanLayKetNoi` (10 s như Nest), không `iamdb.New(d.Pool)` một lần.
7. **§4.1 payload refresh không phải object:** đo trên `jsonwebtoken` 9.0.3 chỉ `null` là "hỏng" (500); mảng, chuỗi, số, boolean ⇒ `ErrRefreshSaiLoai` (401) — plan theo corpus.
8. **§14 `X-Correlation-ID` nhiều dòng — phán quyết controller (luật dừng 3): SỬA GO cho khớp Node; echo theo latin1 đã sửa; riêng OWS cuối ⇒ ID-032.** Đo ở Task 2: Node nối các dòng bằng `", "` (`a`,`b` ⇒ `a, b`; dòng rỗng rồi `b` ⇒ `", b"`), đọc byte theo latin1 rồi echo giữ byte latin1 như Express `res.send` (`0xE9` ⇒ `E9`; đo trên NestFactory offline, `p-cid-echo.mjs`); Go (SP0) lấy dòng đầu. Lý do chọn sửa: mục tiêu thay Nest 1:1 và QĐ3 (port nguyên hành vi); `httpx.HeaderNode` (Task 2) đã cho đúng giá trị Node nên sửa nhỏ; golden SP1 không có ca nhiều dòng nên không đổi; `audit_logs.correlation_id` khớp Nest mà không cần lệch. Làm thành **Task 14** của SDD lát 2a (sau Task 13; brief trong ledger SDD): `middleware.CorrelationID` dùng `httpx.HeaderNode(r, "X-Correlation-ID")` (vắng hay `""` ⇒ `req-<uuid>`), `audit.NguonTu` lấy correlation id từ context **không** giải latin1 lần nữa.
9. **Golden offline và oracle đua không tất định trọn vẹn:** golden `auth-off-*` (Task 11) và oracle `internal/iam/auth/testdata/dua-nb031.jsonl` (Task 12) khác nhau giữa hai lượt sinh ở `ttlMs` (PTTL thật) và hậu tố `Math.random` của member `rate_limit` (`rate-limit.guard.js:44`); mọi trường khác trùng. Replay (`TestGoldenAuthOffline_ReplayRouterThat`) và tái tạo (`TestProbeAuthOffline_ChupTaiTaoGolden`, `TestProbeAuthOffline_DuaTaiTaoOracle`) so có dung sai ở hai chỗ đó. SDD lấy bản lúc soạn plan (phán quyết trong ledger SDD), không lấy lượt chụp lại. Khối sinh oracle của plan thiếu `mkdir -p internal/iam/auth/testdata` trước lệnh sinh.
10. **Đợt sửa cuối SDD lát 2a:** A37 phủ cả chuỗi guard của route auth — `Mount` bọc `context.WithoutCancel` (`khongHuyCtx`) NGOÀI `PublicRL`/`ProtectedCSRF(JWTLai())`, nên client ngắt khi guard đang chạy không còn làm logout 500 với phiên còn nguyên (`TestAuthLogout_RouterThat_ClientNgatTruocGuard_VanThuHoi`, `TestAuthRefresh_RouterThat_ClientNgatTruocGuard_VanXoay`); `http.Server` của api có `ReadTimeout` 300 s = `server.requestTimeout` mặc định của Node (`TestServerAPI_TimeoutNhuNode`); IdleTimeout để 0 nên net/http cũng đóng kết nối keep-alive rảnh sau 300 s (shadowproxy giữ kết nối rảnh 90 s nên không ảnh hưởng).
11. **§5.3 `jsbody` dựng `Value` lười (phương án (b) của khảo sát bộ nhớ, chủ dự án chốt 2026-10-06; tiền đề trước PR cắt route auth):** `Middleware` chỉ kiểm cú pháp rồi để byte thân vào context; `From(ctx)` dựng `Value` ở lần gọi đầu và nhớ cho cả request. Câu "Kết quả để vào context" ở §5.3 hiểu theo nghĩa này; chữ ký `From` và kiểu `Value` không đổi. Bộ kiểm (`kiemCuPhap`) là parser dựng cây với cờ `chiKiem`: cùng máy trạng thái, cùng code báo lỗi, nên 400/500 trùng từng byte. Thân đã qua kiểm mà dựng lỗi là bất biến bị vỡ, nên `From` panic `errBatBien` (`middleware.Recover` ⇒ 500, log Error) chứ không trả `Undefined`. Thân identity có Content-Length được đọc vào slice đúng cỡ, không qua bộ đệm 32 KB của `io.Copy`; chunked, gzip và deflate giữ đường cũ. Middleware với thân 100 KB tệ nhất cấp tối đa khoảng 351 000 byte (≈ 343 KiB) thay vì 8–13 MB; slice thân cấp sẵn theo Content-Length (≤ trần 102 401 byte) nên một kết nối khai Content-Length lớn rồi gửi chậm giữ tối đa 100 KB tới hết `ReadTimeout` 300 s (bản cũ giữ bộ đệm 32 KB) (`TestMiddleware_CapPhat_ChanHoiQuy`: trần 3,5× cỡ thân + 4 KB, ≤ 40 alloc). Vi sai bộ kiểm với parser dựng cây chạy trên corpus V8, trên tập thân sinh và qua `FuzzKiemCuPhap_KhopParse` (job `unit` của CI fuzz thêm 30 s).

## 19. Ghi chú sau plan 2b (controller, 2026-10-07)

Plan: `docs/superpowers/plans/2026-10-06-sp2b-login-register.md` (13 task, soạn bằng workflow dựng code thật; cây tham chiếu `sp2b-exp-lin` 21d21aa → ec7e065). Mọi chỗ plan lệch chữ §12 có bằng chứng trong "Quyết định khi soạn" của task, liệt kê ở "Cách đọc plan" → "Chỗ plan lệch chữ spec §12". Chữ spec theo plan ở các điểm sau:

1. **T của ID-034 = 1272** (đo bằng app offline, tiến trình lạnh: mảng 1272, xen kẽ 1567, object 2189; §12.8 mục 1 dự kiến ~1200). `DoSau` bỏ cây con mà `stripProtoKeys` xoá trước khi đệ quy (`__proto__`, `prototype`, `constructor` truthy) — controller chấp nhận (hợp đồng 2b §3 mục 9). Cây con dưới `toString`, `valueOf`…: Nest qua ở 4000 tầng, 500 ở 50000, nên dải không tất định của ID-034 rộng hơn ~3692 ở các hình đó; corpus ghi `khongTatDinh` cho dải này.
2. **§12.1 M4:** `httpx.WriteErr` ghi tay (`ChuoiJSONNode`) chỉ chuỗi WTF-8; chuỗi có byte hỏng khác vẫn `json.Marshal` (giữ chữ ID-010). `jsbody.ghiLoi` bỏ (Middleware gọi thẳng `WriteErr`). `.env.example` ghi `THROTTLER_LOGIN_RATE`, `THROTTLER_LOGIN_CAP`, `BCRYPT_ROUNDS`.
3. **§12.1 M5:** thêm `jsbody.Value.CacCap` để `DoSau` chạy O(n) (thân 100 kB nhiều key tới route public). `MinLengthThan` đếm như `isLength` trên đơn vị UTF-16.
4. **§12.1 M6:** `MaskPiiDeep` đọc cây bằng `jsbody.Parse`; mask lỗi ⇒ `new_value` NULL + warn `AuditLog mask failed`; JSON `null` ⇒ cột NULL.
5. **§12.1 M7:** `khopMatKhau` chỉ nhận hash bcrypt dạng chuẩn (như `strcmp` của Node); `bamMatKhau` từ chối cost ngoài [4, 31]; cost = `int(math.Trunc(BCRYPT_ROUNDS))` khoá ở `TestNew_CostVaHanTx` (Task 8).
6. **§12.3, §12.5.7 thời hạn transaction:** test chạy theo bộ hẹn giờ tiêm (thời gian ảo, hợp đồng 2b §5 mục 1) thay chữ "thời gian thật, hạn nhỏ". Hai lệch có mã khoá cứng: audit ở ca hết hạn (ID-031), `idle in transaction` ở ca pool cạn (NB-056, ID-035).
7. **§12.5.2 golden sống:** golden auth (cả refresh, logout của 2a) replay trên database test chỉ đọc nạp `rbac.sql` + `auth-seed.sql`; trước khi chụp kiểm chỉ đọc `user_049900` trên DB dev; hai lớp chốt "không đổi trạng thái dev".
8. **§12.5.3 golden offline:** app offline nghe `::ffff:127.0.0.1` để `req.ip` không XFF ra như Nest dev (ID-005); replay đặt `DatMatKhauSeed` trước `dbTruoc`; thân 4000/50000 tầng gửi gzip.
9. **Review Focus dòng 4** thêm Task 8 vào nhóm chủ (hợp đồng §4 ghi Task 5, 1, 7, 10).
10. **Sự cố 2026-10-07 và luật an toàn hạ tầng.** Lượt sửa của Task 10 chạy một ca đỏ "lệnh cấm" của bước `redisLenh` khi chưa có chốt: `SWAPDB 15 0` tới Redis dev dùng chung (DB 15 của test nằm chung instance với dev DB 0/1 của Nest và một dự án Laravel) và xoá dữ liệu DB 0; chủ dự án khôi phục trực tuyến từ bản RDB trước sự cố (`RESTORE` key không TTL đang vắng). Từ đó: (a) bước dựng tuỳ ý trên Redis (golden offline, authdiff) chỉ nhận allowlist 8 lệnh `authdiff.LenhRedisDuoc` — một nguồn, ba nơi khoá bằng nhau (§12.5.3); (b) lệnh xuyên DB hay toàn server (`SWAPDB`, `MOVE`, `FLUSHALL`, `SELECT` khác 15, `CONFIG SET`, `DEBUG`, `EVAL` lạ…) cấm với Redis thật, kể cả dạng tưởng vô hại; (c) ca đỏ của chốt an toàn (lệnh cấm, DB sai, tên database sai) chỉ ở hàm thuần hay với Redis/Postgres trỏ địa chỉ chết `127.0.0.1:9` — "thấy đỏ trước" trên hạ tầng thật khi chưa có chốt là cấm; (d) nghi đã chạm dev: dừng, chỉ đọc (`INFO commandstats`, `SCAN`), báo chủ dự án. Luật nằm ở package doc `test/testredis` và đầu phần "Route auth POST" của `docs/cutover-log.md` (áp cho mọi lát).

## 20. Ghi chú sau plan 2c (controller, 2026-10-12)

Plan: `docs/superpowers/plans/2026-10-12-sp2c-rbac-anonymize.md` (12 task, soạn bằng workflow dựng code thật; cây tham chiếu `sp2c-exp-lin` 4163e20 → 84e1df9, GỐC1 = `c8abaf5`, **T_a = 2272** đo lại khớp §13.7 điểm 2). Mọi chỗ plan lệch chữ §13 có bằng chứng trong "Quyết định khi soạn" của task, liệt kê ở "Cách đọc plan" → "Chỗ plan lệch chữ spec §13". Không chỗ nào chạm QĐ1–QĐ7, A1–A52 hay quyết định §13.7. Chữ spec theo plan ở các điểm sau:

1. **§13.1 M1:** snapshot `internal/platform/authz/testdata/permissions-node.json` có khoá đầu `_dau`, rồi `permissions`, `rolePermissions` (ADMIN là chuỗi `"__ALL__"` = cả 62 khoá theo thứ tự), `roleHierarchy`; bố cục nhiều dòng (117 dòng, tất định). Tên 62 hằng kiểm bằng `go/parser` trên `authz.go`. `TestCapBac_KhopSharedTypes`, `TestFixtureRBAC_KhopSharedTypes` làm ở Task 1, file riêng `internal/iam/rbac/sharedtypes_test.go`.
2. **§13.1 M3:** `httpx` thêm sentinel `httpx.ErrForbidden` (⇒ 403, msg mặc định `Forbidden`); `guard.Perm` trả `loiQuyen` (Is `ErrForbidden`, mang msg đã chụp của Nest). `guard.Perm()` không permission panic ngay khi gọi (`guard: Perm cần ít nhất một permission`); `Set.Quyen` nil panic lúc dựng route. `guard.ThuTuToanCuc` kiểu `[5]string` (khoá thêm bằng `TestThuTuToanCuc_KhopCommentPackage`). Role ngoài enum ⇒ 500 bằng lỗi chữ cố định, không đưa role của token vào log.
3. **§13.1 M5:** `test/contract/testdata/nest-route-guards.json` dạng `{"_dau","routes"}` (giữ `ownership`, `roles` của KS2); `nest-app-guards.json` dạng `{"_dau","appGuards"}` thay mảng trần. `csrfMienNest` của test cmd/api dựng từ `nest-route-guards.json`. Test hợp đồng route↔guard đòi ít nhất một route có permission (`so.hQuyen ≥ 1`, từ Task 7).
4. **§13.1 M6:** `store.hanLayAnDanh` tiêm được (0 ⇒ `pg.HanLayKetNoi`) để test pool cạn không chờ 10 s; `txAD` không mutex, không hẹn giờ tổng (Nest không mở interactive transaction); helper test `chenNanNhanThu`, `moTxAD`.
5. **§13.1 M7:** hàm ghi số JS là `httpx.SoJSNode` (chuyển nguyên `audit.soJS` sang `platform/httpx`, làm ở Task 1); `emailAnDanh` và `TestJsonLyDo_KhongPhaiID036_InTho` ở Task 6. Corpus `internal/iam/auth/testdata/ly-do-node.jsonl` (375 dòng) có một ca hỏng do probe, không do Nest: `s7-chuoi-90kb-ba-byte` có U+FFFD vì tiến trình cha giải từng mảnh stdout của tiến trình con bằng `toString('utf8')`; test của Task 6 nhận bản sạch hay bản hỏng đúng dạng cắt mảnh, chỉ cho id này; `TestProbeAnonymizeLyDo_TaiTaoCorpus` có thể lệch đúng dòng đó. Đã sửa ở đợt sửa cuối (mục 16): probe giải bằng `StringDecoder`, corpus sinh lại, test bỏ ngoại lệ s7.
6. **§13.4.1 oracle Node:** dòng `ly-do-node.jsonl` thêm `id`, `dongHo`, dùng `thanB64` thay `than`, `status` null khi treo, `newValue` có mặt cả ở `pg22P05`/`pg22P02`/`logNem`; corpus bỏ các ca không phải `reason` (a01, a02, a04–a08, a29, z29–z31), thêm t01–t04; cờ `id036` chỉ tính lời gọi `yp` của lượt `Z` tuần tự tham số. `coquyen-nest.jsonl` chốt năm ca, `vet` chỉ lệnh trên `perms:<role>`, `ttlSau` giây (không tất định). Probe thêm `--do-sau-mot`, `--han-treo`, `--ca`, chốt cổng `PROBE_CONG_APP`; bỏ `NEST_UPSTREAM`/`GO_UPSTREAM`; thêm `TestProbeAnonymizeLyDo_DoSauMot_BienTa`; bảng chín hình chốt đúng bộ dựng của addendum, riêng `raw` dựng theo độ sâu định nghĩa và `xen` nhận độ sâu lẻ.
7. **§13.7 điểm 2, dải lệch hình `xen`:** file đo (`do-sau-ly-do-node.jsonl`) cho **2272–2641**; chữ §13.7 ghi 2272–2640 vì lúc chốt chưa đo 2641. ID-034 trong sổ ghi theo file đo. Các hình khác giữ như §13.7.
8. **§13.4.2 golden sống:** lớp chốt 2 chặt hơn — ở lượt có POST anonymize, `GOLDEN_USER_EMAIL` phải là `user_049900`. `authdiff.LaCaTreoNB058` (export, `test/shadow/authdiff`) dời từ Task 9 sang Task 8 để lớp chốt 1 chặn ca treo trước mọi request tới `:8100`; định nghĩa rộng hơn §13.4.3 (`$type` = `Decimal` với `value` object/mảng ở bất kỳ tầng nào; bỏ BOM UTF-8 đầu; đòi đúng một giá trị gốc). R1 đọc tên charset từ chính lỗi của `jsbody.Doc`; R1, R2 làm ở Task 8 trước lượt chụp.
9. **§13.4.3 golden offline:** golden thêm `nanNhan`, `soAuditAnDanh`, `dbSauAnDanh []authdiff.DongUserAD` (thay "`dbSau` thêm `phone`, `avatar`") để byte golden 2b không đổi; `DongUserAD`/`DocUserTheoID`/`SoDongUserAD` làm ở Task 9 (golden offline dùng trước authdiff). `TokenGia.RoleJSON` kiểu `RoleJSONRaw` (yaml.v3 không nạp scalar vào `json.RawMessage`; byte giống hệt) và chỉ nhận `""`, `null`, số, `true`, `false` (ca mảng/object khoá ở `TestAuthAnonymize_RouterThat_RoleKhongPhaiChuoi_401`). Replay anonymize dùng `rbac` thật (`d.Quyen = nil`); `lechCoChuYAuth` thêm `goVetAnon`, `goKhongGhi`, `goKhongEcho` cho 17 ca lệch có mã. Task 9 là một commit gộp phần A và phần B. Đợt sửa cuối (T9-m4): `roleJSON` số chỉ nhận dạng chuẩn của JS (`JSON.stringify(JSON.parse(x)) === x`: `-3.2e4`, `5.0`, `1e3` bị từ chối) và `null` YAML trần bị từ chối (Go, Python, JS).
10. **§13.4.4 authdiff:** `Ben` thêm `AuditAnDanh`; 10 biến thể không ghi nhắm `NanNhanDuTru` thay uuid đích; `datLaiDB` Go của `BenGo` xoá trigger `thu_2c_audit_loi` và `platform.audit_logs` như app offline; `SoCapMoiBienThe = 7` (29 biến thể, 203 cặp). Octet XFF của authdiff anonymize là `70 + ThuTu`. "Dump mỗi bước" của §13.4.4: response và Redis dump mỗi bước; dòng `iam.users` của nạn nhân và audit `user.anonymized` đọc một lần sau bước đích của cặp, tương đương (review Task 10, m2).
11. **§13.4.5 ma trận X:** chốt `kiemPathKhongAnonymize` rộng hơn chữ (`/*$` thay `/?$`, mọi method, path không mở bằng `/` ⇒ lỗi), thêm `TestXuyenBackend_MoiRequestQuaChotAnonymize` (cây cú pháp); `kiemphien` kiểm `blocklist:sid:*`; khối kiểm X8 rảnh là bản Python (không `redis-cli -n`).
12. **§9.2 ID-001:** trỏ golden `auth-anonymize-*` và `headerVolatile` của authdiff (test router `TestAuthAnonymize_RouterThat_NhanhLoi` không kiểm `ETag`).
13. **Hằng của lát:** uuid đích không tồn tại duy nhất `5b2c0000-0000-7000-8000-00000000dead`; dải XFF 2c theo hợp đồng soạn plan (golden sống `10.120.5.75–81`, offline `10.121.0.69–97`/`100–129`, probe `10.122.1/2.x`, router test `10.121.240–249.x`, PR cắt `10.128.0/1.x`). Kiểm Nest trước bước cần `:8100` bằng HEAD Nest + giờ build `dist` + `args` tiến trình (không so `lstart` với hằng). Quét bí mật và `INFO commandstats` ở cổng mọi task.
14. **Ngoài plan (controller):** NB-040 "kênh hai" — chủ dự án chốt 2026-10-12: Go chạy thêm so sánh dummy (cost 12) khi hash không phải bcrypt rồi 401 như cũ, cấp **ID-037** (cố ý khác Nest về thời gian; HTTP và state không đổi; test đếm lời gọi so sánh, không đo thời gian); làm ở PR nhỏ riêng sau PR cắt anonymize. Memory cập nhật sau merge. Đã làm ở PR riêng sau cắt anonymize (ID-037, test `TestDangNhap_ID037_HashLaSoThemDummy` ở `iam/auth`: đếm lời gọi `service.khop` — email vắng một lần dummy, hash bcrypt một lần hash user và không dummy, hash không phải bcrypt chuẩn hash user rồi đúng một lần dummy; 401, vết Redis/SQL/audit như cũ).
15. **§13.1 M2 (review Task 3, m1):** `TestCoQuyen_LoiRedis_500` là test unit với Redis giả (`internal/iam/rbac/coquyen_test.go`), không phải integration; integration chỉ có ba test so vết với `coquyen-nest.jsonl`. Không có ca lỗi của Redis thật (vd `WRONGTYPE`).
16. **Đợt sửa cuối — probe và corpus `reason` (T2-I1, T2-m2…m5, T6-m1, T6-m2):** `p-anonymize-ly-do.mjs` giải stdout, stderr của tiến trình con bằng `setEncoding('utf8')` (StringDecoder) thay `toString('utf8')` từng mảnh; dòng giao thức hỏng ⇒ giết con, database thử vẫn DROP (`TestProbeAnonymizeLyDo_DongGiaoThucHong_DropDB`); con không thừa kế `REDIS_*` (`TestProbeAnonymizeLyDo_ConKhongThuaKeRedis`); phân loại `nem` đòi `scrub` true. `ly-do-node.jsonl` sinh lại (Node v24.15.0, offline, hai lượt trùng sha256; 377 dòng): `s7-chuoi-90kb-ba-byte` hết U+FFFD (`newValue` = 30 000 `ế`); thêm hai ca id036 trong mảng (`s4-tagged-trong-mang-datetime`, `s4-khong-chuoi-trong-mang-bigint-so`); mọi dòng khác trùng từng byte. Test Task 6 so s7 từng byte như mọi ca (bản sạch tính độc lập từ `thanB64`); `TestProbeAnonymizeLyDo_TaiTaoCorpus` hết chập chờn.
17. **Đợt sửa cuối — định nghĩa độ sâu (T6-I1 ruling (b), T2-m1; sửa §13.1 M7, ID-034):** đo trên app offline, tiến trình lạnh, thêm chín hình "-la" (cùng d container như hình gốc, trong cùng thêm lá số `0`). `mang-la` = **2271 = T_a − 1** (Nest 500 ở 2271 container + lá, 11/11; 2270 + lá ⇒ 201, 11/11): `K` thăm lá nên lá chiếm một tầng. Định nghĩa M7 sửa theo đó (mọi giá trị `K` thăm chiếm một tầng, kể cả lá nguyên thuỷ và BigInt; lá Bytes chiếm 128 tầng — lượt sửa Bytes sau re-review F1: replacer đổi Uint8Array sang base64 tốn Δ 96–97 tầng khi lạnh (Prisma 7.8.0 thuần, mảng rỗng qua tới 2314, có lá Bytes chỉ tới 2217), nên tính một tầng để Nest 500 sau UPDATE / Go 201 ở dải ~[2175, 2270] container + Bytes; 128 là cận bảo thủ chủ đích (không đo thêm trên app offline), Go 500 từ 2144 container + Bytes, chỉ sớm hơn Nest; thuộc tính `undefined`/hàm mà `K` bỏ tính ở tầng + 1). **T_a giữ 2272** (`nguongSauLyDo`); quyết định §13.7 điểm 2 không đổi. Ngưỡng theo số container d (Go: tìm nhị phân trên `jsonLyDo`):

    | Hình | Nest lạnh | Go | Lệch (Nest 201, Go 500) |
    |---|---|---|---|
    | mảng | 2272 | 2272 | — |
    | object (lá `1` sẵn ở trong cùng) | 2507 | 2271 | [2271, 2507) |
    | xen | 2642 | 2272 | [2272, 2642) |
    | `type` | 2273 | 2272 | 2272 |
    | `raw` | 2272 | 2272 | — |
    | `proto` | 2791 | 2272 | [2272, 2791) |
    | `giu` | 2273 | 2272 | 2272 |
    | `enum` | 2272 | 2272 | — |
    | `json` | 2272 | 2272 | — |
    | `mang-la` | 2271 | 2271 | — |
    | `object-la` | 2507 | 2271 | [2271, 2507) |
    | `xen-la` | 2642 | 2271 | [2271, 2642) |
    | `type-la` | 2272 | 2271 | 2271 |
    | `raw-la` | 2271 | 2271 | — |
    | `proto-la` (lá dưới `__proto__` chỉ `Ro` thấy) | 2791 | 2272 | [2272, 2791) |
    | `giu-la` | 2272 | 2271 | 2271 |
    | `enum-la` | 2271 | 2271 | — |
    | `json-la` | 2271 | 2271 | — |

    Chín ngưỡng Nest của hình gốc trùng lần đo trước. Dải lệch đổi so với chữ §13.7 điểm 2: object [2271, 2507) (trước 2272–2506), thêm các hình "-la". Bất biến khoá bằng test: mọi hình ngưỡng Go ≤ ngưỡng lạnh Nest (không có chiều Nest 500, Go 201); `mang`, `mang-la` Go = Nest (`TestJsonLyDo_DoSau_KhopCorpusNode`, mười tám hình; `TestJsonLyDo_LaTinhMotTangTrongK`; `TestProbeAnonymizeLyDo_DoSauMot_BienTa` thêm `mang` T_a ⇒ 500 và `mang-la` ngưỡng − 1 ⇒ 201, ngưỡng ⇒ 500). `do-sau-ly-do-node.jsonl` sinh lại (không tất định). Golden offline và authdiff 2c không đổi ca nào.
18. **Đợt sửa cuối — `soAuditAnDanh` (T9-I1):** nghĩa là số dòng audit `user.anonymized` của Nest trong golden offline; kiểm `len(rec.Audit) == *SoAuditAnDanh` ở `kiemGoldenAuthOffline` (`test/golden/authoffline.go`, chạy cả `-short`), ở `--chup` (JS) và ở `capture-golden.sh`; các mục `requests.yaml` khai sai được sửa theo golden Nest.
19. **Đợt sửa cuối — so `new_value` theo giá trị số chính xác (T10-I1, B2-I1; V2, V3):** `jsonBang` (`test/shadow/authdiff`) decode `UseNumber` và so số bằng `big.Rat.SetString` (giá trị thập phân chính xác: `1e+21` bằng `1000000000000000000000`; `0.1` khác `0.1000000000000000055511151231257827`), không float64, không so byte; dùng chung cho V3 (`AuditAnDanh`) và V2 (`cmd/api/golden_auth_test.go`). Lý do: probe lưu `newValue` sau `JSON.parse`/`JSON.stringify` (golden ghi `1e+21`, `5e-324`) còn `new_value::text` của PG ở dạng thập phân thường.
20. **Đợt sửa cuối — chốt NB-058 mở rộng (B1-I1, T8-1, T9-3, T10-1):** `authdiff.LaCaTreoNB058` (Go) và `laCaTreoNB058` (`p-auth-offline.mjs`) thêm luật, OR với luật cũ: sau giải escape, thân có token chuỗi `"[object Decimal]"` ở bất kỳ đâu và key `$type` mang giá trị `"Decimal"` ở bất kỳ đâu ⇒ treo (bắt ca ghép prototype qua `__proto__`, kể cả hai tầng và object ghép trong mảng). Trước khi gọi chốt (lớp 1 golden sống, loader golden, `--chup`, bộ dựng authdiff): giải `Content-Encoding` gzip/deflate (JS giải cả `br`); `br` phía Go (stdlib không có) ⇒ từ chối như treo; mã lạ khác ⇒ từ chối. Charset `utf-16`, `utf-16le`, `utf-16be`, `utf-32*` ⇒ giải rồi quét; `utf-7` và `Content-Encoding` nhiều giá trị ⇒ từ chối (chặt hơn brief, chưa golden/kịch bản nào dùng); charset khác ⇒ quét byte thô. Chưa phủ (để sau): thân urlencoded dựng thành hình Decimal giả (`qs` lồng key) — chỉ có thể treo app offline, không tới dev (lớp 1 khoá 7 mục sống, uuid đích ⇒ 404).
21. **Đợt sửa cuối — `jsonLyDo` một lần, ngoài transaction (A-1, T7-m2; áp vào §13.2 bước 4, 6 và §8.4):** `service.AnDanh` gọi `jsonLyDo(reason)` một lần trước `batDauAnDanh` (hàm thuần, không đọc đồng hồ); lỗi chỉ trả sau ba nhánh SELECT (lỗi, 404, `deleted = 1`), nên thứ tự 404 → 201 idempotent → 500 và vết SQL/đồng hồ không đổi; `newValueAnDanh(lyDo, luc2)` nhận byte đã tính, không tuần tự lại. Test: `TestAnDanh_JsonLyDoMotLanTruocTx`; test vết của Task 5, 7, 9, 10 xanh không đổi kỳ vọng.
22. **Đợt sửa cuối — tầng so sánh và chốt lượt sống (T8-3, B2-M2):** `capture-golden.sh` từ chối (exit 2 trước mọi I/O) lượt có POST sống tới login, register hay anonymize mà `GOLDEN_DIR` khác `test/golden` của repo (lớp chốt 1 kiểm `requests.yaml` của repo); chỉ test của script, với `LENH_KIEM_LOP1` ghi đè và NestJS ngoài cổng sống 8000/8100/8180, mới được dùng `GOLDEN_DIR` khác. Số dòng audit: V2 đòi `count(*)` toàn `platform.audit_logs` của Go bằng số dòng audit của golden, V3 so `count(*)` toàn bảng giữa Nest và Go (bắt dòng audit thừa ngoài bộ lọc `(action, entity_id)`).

# Khảo sát SP3 lát 3b — feature-flags admin (KS3b)

Ngày 2026-11-14. Viết trên nhánh `sp3b-spec`, tách từ master `fdc82c9`, sau khi lát 3a cắt đủ 4 route.

**Phạm vi:** đủ để viết addendum 3b của spec SP3 và plan của lát. Gồm 5 route admin (3 ghi, 2 GET) và nguy cơ #5 của thiết kế tổng §6.5 (cache L1 của flag, invalidate qua Pub/Sub). `GET /feature-flags/bootstrap` (public) chỉ được lập bản đồ ở §4.

## Nguồn sự thật và cách làm

**Nguồn sự thật** là dist NestJS build 2026-10-03, như KS3. Mọi probe chạy trên app Nest offline dựng quanh các thành phần THẬT: `FeatureFlagsAdminController`, `FeatureFlagsService`, `FeatureFlagsRepository`, `FeatureFlagsCache`, `FeatureFlagsPubSub`, `AuditService`. App có 5 APP_GUARD theo ADR-001, ValidationPipe, filter và interceptor như `main.ts`.

**Môi trường:**
- Database thử `schema_selftest_<12 hex>`, dựng từ `db/schema.sql` + `rbac.sql` + `auth-seed.sql`, DROP khi xong.
- Redis DB 15, dưới khoá file chung.
- Pub/Sub dùng channel riêng `ks3b-probe:feature-flags:invalidate:<hex>` qua `FEATURE_FLAGS_PUBSUB_CHANNEL`. Channel mặc định là kênh toàn server Redis: publish vào đó sẽ xoá L1 của Nest dev.
- DB và Redis dev không bị chạm.
- **Mỗi ca dựng lại app**, để L1 rỗng như vừa khởi động; `onModuleInit` lại warm L1 từ PG và seed 5 flag DEFAULT.

**Seed thêm** (id cố định):

| Flag | Trạng thái |
|---|---|
| `ks_a` | `enabled=false`, v1, description `A` |
| `ks_b` | description NULL, `enabled=true`, rollout 30, users `{u1}`, roles `{SELLER}`, `clientVisible`, v3 |
| `ks_kill` | `killSwitch`, `enabled=true`, rollout 100, v1 |

**Bằng chứng thô** ở `.superpowers/sdd/ks3b/bang-chung/` (git bỏ qua):
- `p-ff.mjs`: probe.
- `kq.jsonl`: 85 ca đơn hoặc chuỗi, cộng 4 ca đua × 10 lượt. Mỗi ca gồm status, thân, dump `platform.feature_flags` và `platform.audit_logs`, khoá Redis, message Pub/Sub.
- `ket-qua-n.jsonl`: 14 ca `null`, NUL và `%FF` bổ sung.

**Nhãn bằng chứng:** **[ĐO]** là đã chạy trên dist thật; **[CODE]** là chỉ đọc source.

---

## Mảng 1 — Hợp đồng HTTP

### 1.1 Route và guard **[ĐO]**

| Route | Thành công | Quyền |
|---|---|---|
| `GET /api/v1/admin/feature-flags` | 200 `{data: [...], total}` sắp `name` ASC, đọc thẳng PG | `feature_flag:manage` |
| `GET /api/v1/admin/feature-flags/:name` | 200 `{data: flag}`; **vắng ⇒ 200 `{data: null}`**, không 404 | như trên |
| `POST /api/v1/admin/feature-flags` | 201 `{data: flag}` | như trên |
| `PATCH /api/v1/admin/feature-flags/:name` | 200 `{data: flag}` | như trên |
| `DELETE /api/v1/admin/feature-flags/:name` | **204, thân rỗng, không `Content-Type`** | như trên |

- Guard cấp class: `JwtAuthGuard` (lặp lại) rồi `PoliciesGuard`, giống category, nên Go gắn được bằng `ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage))` (`FeatureFlagManage` đã có ở `internal/platform/authz/authz.go:86`). GET đi `Protected` không CSRF.
- Thứ tự lỗi đo được trùng 3a: không token ⇒ 401 `Token không tồn tại`; ghi thiếu CSRF ⇒ 403 `CSRF token invalid or missing` (cả ADMIN); USER/SELLER ⇒ 403 `Permission denied: USER lacks 'feature_flag:manage'`, đứng trước DTO 400. ADMIN gọi GET không CSRF ⇒ 200.
- Thân thành công lồng hai tầng `data`: interceptor bọc `{data: …}` của controller thành `{success, data: {data: …}, msg}`. Trường flag theo thứ tự cột Prisma, ngày dạng ISO có ms và `Z`.
- `:name` không validate. `%FF` ⇒ 400 `Failed to decode param '%FF'` (Express). `ks%5Fa` được giải mã thành `ks_a`. Chữ hoa không khớp ⇒ `null`/404.
- Đường có gạch chéo cuối `/admin/feature-flags/` ⇒ 200 danh sách. Query lạ bị bỏ qua.

### 1.2 DTO **[ĐO]**

Hai DTO ở `modules/admin/dto/feature-flag.dto.ts` dùng các ràng buộc `IsString`, `Matches` (thông báo riêng), `IsBoolean`, `IsInt`, `Min`, `Max`, `IsArray`, `IsString({each})`, `IsOptional`. **Validator Go (`platform/jsquery`) chưa có `IsArray` hay `each`, và chưa có `Matches` kèm thông báo riêng**, nên cần một corpus Node theo mẫu `p-category-dto.mjs`.

Các điểm đáng chú ý (msg là thông báo đầu tiên trong mảng):

| Thân | Kết quả |
|---|---|
| `{}`, không thân, `name` số hoặc null, chữ hoa, 2 ký tự, 65 ký tự, bắt đầu bằng số, có `-`, `"abc\n"` | 400 `name must be lowercase snake_case, start with letter, 3-64 chars` |
| `name` 3 ký tự, 64 ký tự | 201 |
| `rolloutPercentage: "5"` | 400 `rolloutPercentage must not be greater than 100` (không phải "must be an integer") |
| PATCH thiếu `expectedVersion`, `0`, `"1"`, `null` | 400 `expectedVersion must not be less than 1` |
| `expectedVersion: 2147483648` | qua DTO ⇒ Prisma ⇒ **500** |
| `allowedUserIds: [null]`, `[1]` | 400 `each value in allowedUserIds must be a string` |
| `allowedUserIds: "u1"` | 400 `allowedUserIds must be an array` |
| `allowedRoles: ["ADMIN", "", "a b"]`, `allowedUserIds: ["x", "x"]` | 201: không kiểm enum hay uuid, giữ phần tử trùng |
| Thừa field (`version` khi create, `name` khi update) | 400 `property … should not exist` |
| Thân mảng | 400 `property 0 should not exist` |
| urlencoded `enabled=true` | 400 `enabled must be a boolean value` |
| `description: null` (create, update) | 201/200, ghi NULL |

### 1.3 Lỗi 500 **[ĐO]**

| Ca | Nguyên nhân |
|---|---|
| Create trùng `name` (seed hoặc DEFAULT) | P2002 không được ánh xạ |
| NUL (`\u0000`) trong `description` hoặc `allowedUserIds` | PG `invalid byte sequence 0x00` |
| PATCH hoặc DELETE `:name` chứa `%00` | như trên |
| PATCH `{expectedVersion: 1, <field>: null}` với `enabled`, `rolloutPercentage`, `allowedUserIds`, `allowedRoles`, `clientVisible`, `killSwitch` | `@IsOptional` bỏ qua null nên Prisma nhận `Argument … must not be null`. Báo **cả khi flag không tồn tại**, vì lỗi validate của Prisma xảy ra trước truy vấn |
| `expectedVersion` > int32 | Prisma `Value out of range` |

Ngược lại, GET `:name` chứa `%00` ⇒ **200 `{data: null}`**, vì `FeatureFlagsCache.get` nuốt lỗi PG (`metrics.evalErrors` rồi trả null) và không ghi cache âm.

Create gửi `null` cho các field optional ⇒ 201, vì service dùng `?? false` / `?? []`.

---

## Mảng 2 — Dữ liệu, cache, Pub/Sub

### 2.1 Ghi DB **[ĐO + CODE]**

- **Create:** INSERT. `id` lấy `uuid_generate_v7()` của DB. `version` 1. `created_at` và `updated_at` theo đồng hồ client của Prisma. `created_by_id` = `updated_by_id` = user. Ràng buộc CHECK của PG (`name` theo regex, `rollout` 0–100) trùng với DTO nên không bao giờ tới được.
- **Update:** ba lệnh, **không transaction**:
  1. `findByName` (before);
  2. `updateMany WHERE name AND version = expected` với `version + 1`, `updated_by_id`, `updated_at`;
  3. `findByName` (after).

  `count = 0` ⇒ `findByName` lần nữa: vắng ⇒ 404 `Feature flag "<name>" not found`; còn ⇒ 409 `Version mismatch: expected X, got Y. Refresh và thử lại.`. PATCH `{expectedVersion}` không có field nào vẫn tăng version, ghi audit và publish.
- **Delete:** `findByName` (before) rồi `deleteMany`. `count = 0` ⇒ 404, không audit, không publish.

### 2.2 Audit **[ĐO]**

`AuditService.log` ghi kiểu fire-and-forget (`.catch` rồi log lỗi), nên request không chờ.

| Thao tác | `action` | `old_value` | `new_value` |
|---|---|---|---|
| create | `feature_flag.created` | NULL | flag |
| update | `feature_flag.updated` | before (null nếu before vắng) | after |
| delete | `feature_flag.deleted` | before | NULL |

- `new_value`/`old_value` là jsonb với 10 khoá: `id, name, description, enabled, rolloutPercentage, allowedUserIds, allowedRoles, clientVisible, killSwitch, version`.
- `entity_type` là `FeatureFlag`, `entity_id` là id của flag.
- `ip_address` là IP đã qua `trust proxy 1`; `user_agent` và `correlation_id` lấy từ header.
- `maskPiiDeep` **không** che email hay số điện thoại nằm trong `description` hay `allowedUserIds` (ca `c-users-email`). Go đã có `platform/audit` kèm mask; plan phải kiểm lại trên đúng ca này.
- Kill switch: nếu `killSwitch` đúng và `enabled` đổi thì service tăng metric và `Logger.warn`. **[CODE]**, không đo được qua winston giả.

### 2.3 Cache hai tầng và Pub/Sub ★ **[ĐO]**

- **L1** là `Map` trong tiến trình, kèm một tập tên âm (`l1Negative`). Khi khởi động nó warm toàn bộ từ PG, và **không có TTL**: chỉ bị xoá khi chính instance đó ghi, hoặc khi nhận message Pub/Sub.
- **L2** là hash Redis `feature-flags:cache` (field = name, value = JSON đủ trường Prisma). Mỗi lần ghi L2 đều đặt `EXPIRE 60` cho **cả hash**.
- **`get(name)`** đi L1 ⇒ L1 âm ⇒ `HGET` L2 ⇒ `findByName` PG.
  - PG có ⇒ ghi L1 + `HSET` + `EXPIRE 60`.
  - PG vắng ⇒ ghi L1 âm, không ghi L2.
  - Vì L1 đã warm, GET một flag có sẵn từ lúc boot **không chạm Redis**. Ca `r-vang-roi-tao-roi-get` (GET vắng ⇒ POST ⇒ GET) mới thấy `HSET` L2.
- **Invalidate** sau mỗi lần ghi thành công: xoá L1 và L1 âm của chính instance ⇒ `HDEL feature-flags:cache <name>` ⇒ `PUBLISH <kênh> <json>`.
  - Kênh lấy từ `FEATURE_FLAGS_PUBSUB_CHANNEL`, mặc định `feature-flags:invalidate`.
  - Payload đúng thứ tự khoá `{"flagName","version","action"}`:

| Thao tác | Payload |
|---|---|
| create | `{"flagName":"ks_moi","version":1,"action":"updated"}` (action là `updated`, không có `created`) |
| update | `{"flagName":"ks_a","version":2,"action":"updated"}` |
| delete | `{"flagName":"ks_b","version":4,"action":"deleted"}` (version = before + 1, không phải giá trị nào trong DB) |

- **Subscriber** chỉ đọc `flagName`, xoá L1 và L1 âm. Nó dùng kết nối Redis riêng, không chọn DB; Pub/Sub vốn không phân DB.
- **L1 cũ khi DB đổi mà không có invalidate** (ca `r-get-roi-ngoai-sua-roi-get`): UPDATE trực tiếp `description` ⇒ GET `:name` vẫn trả `A` cũ, còn GET danh sách trả `ngoai` mới.

### 2.4 Ai đọc flag **[CODE]**

| Người đọc | Đường đọc | Ghi chú |
|---|---|---|
| `FlashSaleOrderService` (`flash-sale-order.service.ts:95`) | L1 | `isEnabled('flash_sale_kill_switch', {userId})` trên **đường đặt đơn flash-sale**, SP5 |
| `FeatureFlagGuard` (APP_GUARD) | — | chưa route nào gắn `@FeatureFlag` (ADR-001, `guard.go:31`) |
| `GET /admin/feature-flags/:name` | L1 | |
| `GET /feature-flags/bootstrap` (public) | `findAll()` thẳng PG | không qua cache |
| `GET /admin/feature-flags` | `findAll()` thẳng PG | không qua cache |

⇒ **Nguy cơ #5, nói rõ cho 3b:** khi Go thành người ghi, mỗi lần ghi Go phải `HDEL` L2 và `PUBLISH` đúng kênh, đúng payload. Nếu thiếu, L1 của Nest (không TTL) giữ giá trị cũ **vô thời hạn**. Ví dụ: admin tắt `flash_sale_kill_switch` qua Go, nhưng Nest vẫn bán. Phía Go không giữ L1 (xem QĐ-b2) nên lát này **chưa cần subscribe**. Subscribe chỉ bắt buộc khi Go có người đọc giữ L1 (SP5).

### 2.5 Seed DEFAULT khi khởi động **[ĐO]**

`onModuleInit` upsert 5 flag của `feature-flags.defaults.ts`:
- `create` khi vắng, với `created_by_id` = `00000000-0000-0000-0000-000000000000`;
- `update: {description}` khi đã có, nên **mỗi lần Nest khởi động đều ghi `updated_at` của 5 flag này**, kể cả khi không có gì đổi.

Go không seed: lúc Nest còn sống thì không cần. Khi tắt Nest phải chuyển seed sang Go hoặc migration (ghi nhận cho SP cuối).

### 2.6 Race (10 lượt mỗi ca) **[ĐO]**

| Ca | Kết quả |
|---|---|
| Hai PATCH cùng `expectedVersion` | 10/10 đúng một 200 và một 409. DB v2 theo bên thắng, một audit, một publish (`updateMany` có điều kiện version là nguyên tử) |
| Hai POST cùng `name` | 9/10 một 201 và một **500** (P2002), một audit, một publish |
| Hai DELETE | 10/10 một 204 và một 404, một audit, một publish |
| DELETE song song PATCH | 9/10 204 + 404 |

Lượt còn lại của ca thứ hai và thứ tư có 403 `ADMIN lacks 'feature_flag:manage'`. Đó là NB-049: hai request cùng dựng lại `perms:ADMIN` lạnh. Go đã xử lý bằng ID-029, nên không phải lỗi của flag.

Update và delete đọc `before` ngoài transaction, nên trong lúc đua `old_value` của audit có thể không đúng với bản bị ghi đè. **[CODE]**, không lộ trong 10 lượt.

### 2.7 Ứng viên NB / ID

| | Hành vi | Đề xuất |
|---|---|---|
| a | Create trùng `name` ⇒ 500 (kể cả khi đua) | port nguyên (QĐ3-5) |
| b | NUL trong chuỗi ⇒ 500; GET `%00` ⇒ 200 null | port nguyên |
| c | PATCH field optional = null ⇒ 500, kể cả flag vắng | port nguyên |
| d | `expectedVersion` > int32 ⇒ 500 | port nguyên |
| e | GET `:name` vắng ⇒ 200 `{data: null}` | port nguyên |
| f | GET `:name` trả L1 cũ vô thời hạn khi DB đổi ngoài luồng | không port: Go không có L1 (QĐ-b2) ⇒ ID mới |
| g | Mỗi lần boot ghi `updated_at` của 5 flag DEFAULT | ghi NB; Go không seed (§2.5) |
| h | Create publish `action: "updated"`; delete publish `version` bịa (before + 1) | port nguyên: payload là hợp đồng với subscriber của Nest |
| i | `allowedRoles` không kiểm enum, `allowedUserIds` không kiểm uuid, giữ phần tử trùng | port nguyên |

---

## Mảng 3 — Kiểm chứng

### 3.1 Dùng lại từ 3a

- `p-offline.mjs` thêm mục `feature-flags` vào bảng `MODULE`.
- `replaydiff` với `KichBan3b`.
- golden offline `feature-flags-off-*`.
- `p-feature-flag-dto.mjs` cho corpus `jsquery`.

### 3.2 Phải thêm

1. **Trạng thái L1 trong app offline.** `--phuc-vu` sống suốt phiên, mà replaydiff đặt lại DB giữa các ca **không qua invalidate**, nên L1 của Nest sẽ giữ dữ liệu ca trước (đúng cơ chế f). Lệnh `xoa` của cổng điều khiển phải warm lại L1 (gọi `FeatureFlagsCache.warmL1()` hoặc dựng lại app). Seed DEFAULT phải nằm trong SQL seed chung cho cả hai bên, vì Go không seed.
2. **So Pub/Sub.** `BenNest`/`BenGo` subscribe một kênh thử riêng cho mỗi bên (Go đọc `FEATURE_FLAGS_PUBSUB_CHANNEL`), rồi so danh sách message theo thứ tự. Redis dump đã có, thêm luật cho hash `feature-flags:cache` (TTL ±3 s như `SoRedis`).
3. **So audit.** Dump `platform.audit_logs`, bỏ `id` và `created_at`. Audit ghi bất đồng bộ nên trước khi dump phải chờ audit được ghi xong.
4. **Kiểm chéo backend (nguy cơ #5).** Go ghi ⇒ L1 của một instance Nest đang sống bị xoá. Kiểm bằng app offline subscribe đúng kênh, hoặc bằng ca X như `TestAuthXuyenBackend` (Nest `:8100` sống, kênh mặc định, chỉ trên DB thử). Đây là điều kiện cắt route ghi đầu tiên.

---

## Mảng 4 — Bản đồ

- **Module Go mới:** `db/ownership.yaml:216` ghi owner `featureflag`. Đề xuất `internal/platform/featureflag` (hay `internal/featureflag`): store sqlc, service (create, update, delete, list, get), handler, `Invalidator` (`HDEL` + `PUBLISH`).
- **Bootstrap public** `GET /feature-flags/bootstrap` cũng nằm trong module này:
  - đọc `findAll`, tính `evaluateFlag` (SHA-256 bucket);
  - trả `evaluatedAt` = `new Date()`, là trường volatile;
  - parse JWT kiểu best-effort, token lỗi coi như ẩn danh.

  Route này không có trong bản đồ KS3 §4.2 (đó là GET public chứ không phải GET có xác thực) và chưa có rule trong `routes.yaml`.

## Câu hỏi cho chủ dự án

1. **QĐ-b1, ghi phải invalidate như Nest:** mỗi lần Go ghi thành công thì `HDEL` L2 rồi `PUBLISH` đúng kênh và payload (§2.3); kiểm chéo backend là điều kiện cắt. KS3b đề xuất **có**, vì đây là nguy cơ #5.
2. **QĐ-b2, GET `:name` ở Go:**
   - (a) đọc thẳng PG, không L1, không L2. Response trùng Nest trừ ca f. Redis chỉ lệch ở ca "flag sinh sau boot", nơi Nest `HSET` L2 còn Go thì không.
   - (b) đọc qua L2 như nhánh hụt L1 của Nest.
   - (c) L1 kèm subscriber.

   KS3b đề xuất **(a)**: đơn giản, luôn mới, không cần subscriber trong 3b. Lệch ghi thành ID.
3. **Lỗi 500 và hành vi lạ a–e, g–i:** port nguyên theo QĐ3-5? KS3b đề xuất **có**.
4. **`GET /feature-flags/bootstrap`:** gộp vào 3b (đi shadow như SP1) hay để sau? KS3b đề xuất **gộp**, vì cùng module và evaluator sẽ cần cho SP5.
5. **Thứ tự cắt và cách kiểm GET:** đề xuất POST → PATCH → DELETE (cổng route ghi §4.4), rồi các GET. Spec SP3 §1.3 đòi GET có xác thực đi shadow ≥ 200 request. Trên dev việc đó cần token **ADMIN**. Hai cách:
   - (i) cho phép dùng một tài khoản ADMIN seed chỉ cho GET qua proxy shadow;
   - (ii) thay shadow bằng replaydiff offline cho GET (không chạm dev).

   KS3b nghiêng về **(ii)**, vì luật hiện tại không cho request ADMIN trên dev.

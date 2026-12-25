# SP4b — Giao dịch: giỏ hàng, checkout, đơn, thanh toán, hoàn tiền (addendum của spec SP4)

- **Ngày:** 2026-12-24
- **Spec cha:** `docs/superpowers/specs/2026-12-20-sp4-trading-design.md` (§9 là khung SP4b; spec này thay chỗ "addendum chi tiết viết sau"). Spec tổng: `docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md`.
- **Trạng thái:** đã duyệt 2026-12-24 (chủ dự án: "Duyệt, viết plan Nest"). Plan viết theo từng lát (§11), plan đầu tiên là đợt sửa Nest.
- **Khảo sát làm nền:** đọc code Nest `475ac71` (`backend/src/modules/{cart,checkout,order,payment,refund,saga,voucher,stock,jobs,messaging}`), `routes.yaml`, các khối Go đã có. Mọi số dòng dưới đây là của Nest `475ac71`.

## 0. Bối cảnh và lý do

Sau SP3 và SP4a, 78/142 route và cả 10 worker không đụng tiền đã chạy Go trên dev (`docs/cutover-log.md`). Còn lại 35 route giao dịch đi theo rule cuối `* → nest` của `routes.yaml` cùng phần chạy ngầm của chúng. Đây là phần cuối có tiền thật trước flash sale (SP5).

Mục tiêu vẫn như các SP trước: Go thay Nest mà người dùng không thấy khác, cắt từng route trên dev, lùi được. Khác SP trước ở một điểm: khi đọc code giao dịch, khảo sát tìm ra 5 lỗi tiền và bảo mật nặng (§5), nên chủ dự án chọn **sửa ở Nest trước rồi port bản đã sửa** thay vì port nguyên. Oracle của SP4b vì vậy là Nest sau đợt sửa, không phải `475ac71`.

## 1. Quyết định của chủ dự án (2026-12-24)

| Mã | Quyết định |
|---|---|
| **QĐ4b-1** | 5 lỗi tiền/bảo mật (§5.1–§5.5) sửa ở **Nest trước**, rồi port bản đã sửa sang Go. Chủ dự án duyệt từng commit Nest. |
| **QĐ4b-2** | IPN báo thành công sau khi đơn hết hạn: **chặn từ gốc** (hạn thanh toán không vượt hạn đơn); ca lọt thì đánh dấu "cần hoàn" để admin hoàn tay. Không tự hoàn, không hồi sinh đơn. |
| **QĐ4b-3** | Huỷ đơn đã trả tiền (PAID, PROCESSING): huỷ được, **tự tạo một yêu cầu hoàn tiền chờ admin duyệt**. |
| **QĐ4b-4** | Hoàn một đơn trong nhóm: **hoàn đúng tiền của đơn đó** (`totalPrice`, đã gồm phí ship và phần voucher chia cho đơn), cộng dồn trên payment; hoàn đủ cả nhóm mới sang REFUNDED và nhả voucher. |
| **QĐ4b-5** | Chia lát **theo luồng tiền**, trong mỗi lát cắt từng route: giỏ hàng → chỉ đọc → lõi tiền → thao tác đơn → hoàn tiền. |
| **QĐ4b-6** | Bỏ job BullMQ `reservation-expiry`, **chỉ dùng cron `order-expiry`** (đơn bị huỷ trễ tối đa ~1 phút). Bỏ D13 (asynq) cho SP4b; SP5 quyết lại cho hàng đợi flash sale. Mock confirm là hẹn giờ trong tiến trình, chỉ ngoài production. |
| **QĐ4b-7** | Thêm `stock-reservation`, `order-expiry`, `payment-expiry`, `order-auto-complete` vào `NEST_WORKERS_OFF`, **gộp vào commit Nest đầu tiên** của đợt sửa. |
| **QĐ4b-8** | Consumer trả kho `stock-reservation` **để sang SP5** cùng phần flash sale. |
| **QĐ4b-9** | Cổng thanh toán: replay so Go với Nest bằng **cổng giả**. Chủ dự án tự chạy một lượt **sandbox VNPay trên máy mình** trước khi cắt lát lõi tiền; lượt đó không chặn spec, plan hay code. |
| **QĐ4b-10** | Voucher phần trăm: **làm tròn xuống** tiền giảm tới đồng, sửa ở Nest. |
| **QĐ4b-11** | **Sửa cả NB-047 và NB-048** trong đợt sửa Nest (thay cho "port nguyên, sửa sau cutover" của spec SP4 §9). |
| **QĐ4b-12** | (duyệt phần 1) Gọi cổng hoàn tiền mà kết quả không rõ (timeout, mất kết nối, trả lời không đọc được) thì **giữ PENDING**, không nhả số đã giữ, không cho duyệt lại; admin chốt tay bằng một route admin mới (§5.3). |
| **QĐ4b-13** | (duyệt phần 2) Mock confirm cắt **cùng `POST /payments`** (nó được hẹn trong `MockProvider.createPayment`, `mock.provider.ts:37-53`), không cùng checkout. |
| **QĐ4b-14** | (duyệt phần 3) DoD có test: cổng hoàn tiền không trả lời rõ ⇒ REFUND giữ PENDING, số đã giữ không bị nhả, duyệt lại bị chặn và không gọi cổng lần hai; chốt "thất bại" mới nhả, chốt "thành công" thì hoàn tất. |
| **QĐ4b-15** | (duyệt phần 4) Plan viết **theo từng lát**, mỗi lát một file; đợt sửa Nest là plan đầu tiên; lát sau viết khi lát trước đã làm và cắt xong. |
| **QĐ4b-16** | (câu hỏi sau đọc thử) Giá SKU và tiền voucher **phải là số nguyên đồng**, số lẻ trả 400 (phần trăm của voucher vẫn nhận số lẻ); sửa ở cả Nest lẫn Go vì route ghi sản phẩm và voucher đã chạy Go (§5.6). |

## 2. Mục tiêu, không phải mục tiêu, phản mục tiêu

**Mục tiêu**
- Port 35 route (§6) và 3 cron (`order-expiry`, `payment-expiry`, `order-auto-complete`) sang Go, khớp Nest sau đợt sửa (0 diff trên cổng replay, trừ 2 sai khác cố ý ở §10).
- Sửa 5 lỗi tiền/bảo mật, làm tròn voucher, NB-047, NB-048 ở Nest trước, để dev hết lỗi sớm và oracle vẫn so được 0 diff.
- Cắt từng route trên dev, lùi được bằng `routes.yaml`; worker bật Go trước, tắt Nest sau như SP4a.

**Không phải mục tiêu**
- Flash sale (route mua flash sale, Lua, `inventories.flash_sale_*`, consumer `stock-reservation`): SP5.
- Hoàn tiền tự động qua cổng, hồi sinh đơn, truy vấn trạng thái cổng tự động.
- Sửa các lỗi nhỏ ở §10.2 (port nguyên, ghi `nest-bugs.md`).
- Hàng đợi job (asynq hay tự viết).

**Phản mục tiêu** (làm được mà vẫn là thất bại)
- Có bất kỳ đường nào hoàn tiền hai lần, hay thu tiền mà không có đơn mà không ai biết.
- Bán quá kho khi Go và Nest cùng nhận checkout.
- Go "sửa thêm" hành vi Nest ngoài danh sách đã duyệt, làm replay phải bỏ qua ca.
- Cắt một lát mà không lùi được.

## 3. Ràng buộc

- Chung DB và Redis với Nest suốt thời gian cắt. Mọi ghi của Go theo đúng luật Nest: tăng `version` khi Nest tăng, `updated_at` bằng đồng hồ app cắt tới ms, cùng câu UPDATE có điều kiện trên `catalog.inventories`.
- Hai bên dùng **cùng chuỗi** `endpoint` của idempotency (`platform.idempotency_keys`) và **cùng key, cùng giá trị** khoá Redis của cron (`cron:payment-expire`, `cron:order-auto-complete`), để chạy chồng vẫn khử trùng.
- Quy ước repo: commit thẳng master, tác giả và committer `duongbui234`, không Co-Authored-By, `pull --rebase`, không force-push. Không đụng dev; mọi bước trên dev là của chủ dự án.
- Commit vào repo Nest (`duongbui234/flash-sale`) là luật dừng 8 của spec SP4 §0: chỉ các commit của §5 đã được duyệt.
- Kiến trúc Go: luật `test/arch` (ADR-004, `so-huu-dong`, `L6-sql`), sqlc, `pg.HanTx` cho hàm tự mở tx (R-12 của SP4a).

## 4. Các cách đã cân nhắc

| Quyết định | Các cách | Chọn | Vì sao |
|---|---|---|---|
| Lỗi Nest | port nguyên, sửa sau cutover / chỉ sửa trong Go / sửa ở Nest trước | sửa ở Nest trước | dev hết lỗi sớm; oracle vẫn 0 diff; SP4b chưa chụp golden nên đổi oracle còn rẻ |
| IPN trễ | chặn từ gốc + hoàn tay / tự hoàn qua job / hồi sinh đơn | chặn từ gốc | đơn giản, không gọi cổng tự động, mọi lần trả tiền ra qua tay admin |
| Huỷ đơn đã trả | tạo yêu cầu hoàn / hoàn ngay qua cổng / không cho huỷ | tạo yêu cầu hoàn | dùng lại luồng duyệt sẵn có, nhất quán với QĐ4b-2 |
| Hoàn trong nhóm | hoàn từng đơn cộng dồn / mỗi payment một lần / chỉ hoàn cả nhóm | hoàn từng đơn | cần cho QĐ4b-3; không hoàn oan đơn shop khác |
| Chia lát | theo luồng tiền / đọc trước ghi sau / lõi tiền một đợt | theo luồng tiền | rủi ro tăng dần, worker đi cùng lát, lùi từng route |
| Job hết hạn | chỉ cron / asynq / ZSET tự viết | chỉ cron | cron đã huỷ đúng các đơn đó; bỏ được thư viện và quy trình xả BullMQ |
| Cờ Nest | gộp một commit / mỗi lát một commit / không cờ | gộp một commit | ít lần deploy Nest; cắt như SP4a |
| Consumer trả kho | SP5 / SP4b cả hai nhánh / nhánh thường + chuyển nhánh flash | SP5 | SP4b không đụng Lua và kho flash sale |
| Kiểm cổng | cổng giả + một lượt sandbox / sandbox cố định / chỉ cổng giả | cổng giả + một lượt sandbox (chủ dự án tự chạy) | trả lời được 2 câu chỉ cổng thật trả lời (hoàn một phần, `%20`) mà không giữ tunnel |
| Voucher % | làm tròn xuống / nửa lên / giữ số lẻ | làm tròn xuống | hết lệch tiền ở IPN; khách không được giảm quá mức voucher |
| NB-047/048 | sửa cả hai / chỉ NB-047 / để sau | sửa cả hai | lỗ bảo mật đóng sớm; người mua tự làm được luồng của QĐ4b-3/4 |

## 5. Đợt sửa Nest (lát 0)

Mỗi sửa có test jest khoá lại. Ba commit, chủ dự án duyệt từng cái trước khi push:

- **Commit 1:** quyền (§5.7), cờ (§5.8), idempotency checkout (§5.1), khoá cron tự hoàn tất (§5.9).
- **Commit 2:** IPN trễ (§5.2), làm tròn voucher và chặn số lẻ ở đầu vào (§5.6). Kèm một commit Go cùng lát cho phần chặn số lẻ (§5.6).
- **Commit 3:** mảng hoàn tiền (§5.3, §5.4, §5.5), route chốt PENDING và ngày giao dịch gốc khi hoàn qua VNPay (§5.3).

Sau khi push, chủ dự án deploy lên dev **trước lát 1**. Golden của SP4b chụp từ commit cuối của đợt này: **Oracle SP4b = Nest `3ed244e`** (§5.10). Runbook deploy: [`docs/runbook-sp4b-lat0.md`](../../runbook-sp4b-lat0.md).

### 5.1 Idempotency của checkout gắn với user

- **Lỗi:** `checkout.service.ts:315-319` tìm đơn cũ bằng `idempotencyKey startsWith key + '_'`, không lọc user ⇒ user khác gửi cùng key nhận nguyên đơn của người kia.
- **Sửa:** key lưu thành `<userId>:<key>_<shopId>`; tìm theo tiền tố `<userId>:<key>_`. User khác gửi trùng key thì tạo đơn mới. Ký tự `%`, `_` trong key không được làm phình phép tìm (thoát wildcard hay so bằng điều kiện đúng — người làm chọn, có test).
- **Test:** hai user cùng key ⇒ hai bộ đơn riêng; cùng user cùng key ⇒ trả lại đơn cũ.

### 5.2 IPN trễ (QĐ4b-2)

- **Lỗi:** webhook ghi payment COMPLETED rồi bỏ qua đơn không còn PENDING (`payment.service.ts:390-391`) ⇒ thu tiền mà đơn đã bị huỷ do hết hạn.
- **Sửa, chặn từ gốc:** `payments.expired_at` = min(bây giờ + `PAYMENT_TIMEOUT_MINUTES`, hạn sớm nhất của các đơn trong nhóm). Hạn đơn = `created_at + 15'30"` (như cron `order-expiry`). `vnp_ExpireDate` gửi VNPay lấy đúng mốc này (MoMo xem dưới). Hiện `vnpay.provider.ts:41-42` tự đặt hạn `now + 15'` mỗi lần dựng URL, và nhánh trả lại payment PENDING (`payment.service.ts:145-166`) dựng URL mới với hạn mới: cả hai phải dùng `payments.expired_at` đã kẹp (quyết định của luồng thiết kế), nếu không URL dựng lại sẽ vượt hạn đơn. Nhóm có đơn đã hết hạn thì không tạo payment (lỗi 4xx; mã lỗi người làm chọn, có test).
- **Sửa, phần lọt:** IPN thành công mà có đơn trong nhóm không còn PENDING thì payment vẫn COMPLETED như cũ, thêm `metadata.needsRefund = true` (giữ các khoá `metadata` sẵn có), log mức error và tăng một metric (tên người làm chọn). Admin hoàn bằng `POST /admin/payments/:id/refund`; route này phải nhận được payment có `needsRefund` dù đơn đã CANCELLED.
- **Sửa, phần lọt khi payment đã EXPIRED hay FAILED** (quyết định của luồng thiết kế, theo đúng QĐ4b-2): hiện nay IPN báo thành công cho payment EXPIRED/FAILED chỉ log `AUTO_REFUND_NEEDED` rồi trả `00 Already processed` (`payment.service.ts:287-296`), và #21 từ chối mọi payment không COMPLETED (`:470`) ⇒ tiền đã thu không hoàn được qua route nào. Sau khi kẹp `expired_at` theo hạn đơn, cron `payment-expiry` thường tới trước IPN nên đây là đường lọt chính. Sửa: payment giữ trạng thái EXPIRED/FAILED, ghi `metadata.needsRefund = true`, ghi một dòng `payment_transactions` WEBHOOK SUCCESS với số tiền cổng báo, log error + metric; vẫn trả `00` cho cổng như hiện nay.
- **#21 nhận payment có `needsRefund`** dù trạng thái COMPLETED, EXPIRED hay FAILED và dù đơn đã CANCELLED; hoàn đủ số đã thu; xong thì payment sang REFUNDED và gỡ cờ (`needsRefund = false`, giữ vết trong `metadata`).
- **MoMo:** Nest không gửi hạn cho MoMo (`momo.provider.ts:55-82`; `PROVIDER_EXPIRY_MS` chỉ đặt `expiresAt` cục bộ). Không thêm trường chưa kiểm vào request MoMo; thanh toán MoMo trễ đi đường `needsRefund` ở trên (quyết định của luồng thiết kế).
- **Không đổi schema** (quyết định của luồng thiết kế: dùng `metadata`, không thêm cột hay trạng thái).
- **Test:** hạn payment bị kẹp bởi hạn đơn; IPN thành công sau khi đơn huỷ ⇒ `needsRefund`, metric tăng, đơn vẫn CANCELLED; IPN thành công cho payment EXPIRED ⇒ `needsRefund`, dòng WEBHOOK, #21 hoàn được.

### 5.3 Hoàn hai lần và kết quả không rõ (QĐ4b-12, QĐ4b-14)

- **Lỗi:** kiểm "chưa hoàn" ở dòng 476, gọi cổng ở dòng 533, khoá `version` mãi ở dòng 556-570 ⇒ hai admin (hay #21 và #34) gọi cổng hai lần.
- **Sửa, giành quyền trước khi gọi cổng:** trong một tx ngắn: CAS `payments` theo `version` và trạng thái COMPLETED, kiểm `refunded_amount + số định hoàn ≤ amount`, cộng trước số định hoàn vào `refunded_amount`, ghi `payment_transactions` REFUND PENDING. Thua CAS ⇒ 409, không gọi cổng.
- **Sau khi gọi cổng:**
  - cổng trả **thành công rõ ràng** ⇒ REFUND SUCCESS; đơn đích sang REFUNDED nếu đơn đang ở trạng thái cho phép (PAID, DELIVERED, COMPLETED); đơn đã CANCELLED **giữ CANCELLED** (CANCELLED là trạng thái cuối, `order-state-machine.ts:30`; không thêm chuyển CANCELLED → REFUNDED — quyết định của luồng thiết kế), tiền hoàn ghi trên payment và yêu cầu hoàn; payment sang REFUNDED nếu `refunded_amount = amount` (nhả voucher lúc đó, §5.4);
  - cổng **từ chối rõ ràng** ⇒ REFUND FAILED, trừ lại số đã giữ. "Rõ ràng" là một **danh sách cho phép** mã từ chối của từng cổng (VNPay `vnp_ResponseCode`, MoMo `resultCode`), lập trong plan lát 0 từ tài liệu cổng; mã đang xử lý (MoMo 1000, 7000, 8000, 9000…) và mọi mã ngoài danh sách là **không rõ**. Request **chưa gửi** (breaker đang mở, kiểm tra cục bộ trước khi gửi thất bại) cũng tính là FAILED vì cổng chưa nhận gì;
  - **kết quả không rõ** (timeout, mất kết nối, HTTP lỗi, trả lời không đọc được, mã ngoài danh sách cho phép, ném lỗi) ⇒ REFUND giữ PENDING, số đã giữ giữ nguyên, log error + metric; mọi yêu cầu hoàn mới cho payment có REFUND PENDING bị từ chối (409) và không gọi cổng. Hiện provider không ném mà gói timeout thành `success:false` với `NETWORK_ERROR` (`vnpay.provider.ts:136-145`) hay `HTTP_ERROR` (`momo.provider.ts:223-231`); interface provider (`payment-provider.interface.ts:97`) đổi để phân biệt ba kết cục: thành công, từ chối rõ ràng, không rõ.
- **Ngày giao dịch gốc khi hoàn qua VNPay** (chủ dự án không phản đối đưa vào commit 3): `vnp_TransactionDate` phải là `vnp_CreateDate` của lượt `pay` gốc, Nest đang gửi lúc gọi hoàn (`vnpay.provider.ts:103`). Nest **chưa lưu** ngày đó: CHARGE chỉ ghi `groupId`, `provider`, `returnUrl` và `paymentUrl` lần đầu (`payment.service.ts:232-248`), IPN không trả `vnp_CreateDate`, và nhánh trả lại PENDING dựng URL mới với `vnp_CreateDate` mới mà không ghi gì. Sửa (quyết định của luồng thiết kế): `vnp_CreateDate` của mọi URL cho một payment = `payments.created_at` (định dạng giờ VN tới giây), cả lần đầu lẫn lúc dựng lại; khi hoàn, `vnp_TransactionDate` = `payments.created_at` cùng định dạng. Không cần cột hay khoá `metadata` mới. Payment VNPay tạo trước bản sửa: lấy `vnp_CreateDate` từ `paymentUrl` của dòng CHARGE (đúng với URL đầu, có thể sai nếu khách trả bằng URL dựng lại; chấp nhận vì VNPay trên dev chưa từng chạy thật). `RefundRequest` thêm trường ngày gốc; MoMo không dùng.
- **Liên kết với yêu cầu hoàn:** giao dịch REFUND ghi `refundRequestId` (trong `rawRequest`) khi đi từ #34 hay từ luồng huỷ đơn đã trả. #34 gặp kết quả không rõ ⇒ trả 502 với mã lỗi riêng (người làm đặt), yêu cầu hoàn giữ PENDING. Chốt SUCCESS ⇒ yêu cầu sang APPROVED (`refundedAmount`, `providerRefundId`), ghi outbox `refund.approved` như nhánh thành công của #34; chốt FAILED ⇒ yêu cầu giữ PENDING, admin duyệt lại được (quyết định của luồng thiết kế).
- **Route mới chốt tay** (cả Nest lẫn Go): `PATCH /admin/payments/:id/refund-transactions/:txnId/resolve` thân `{ "result": "SUCCESS" | "FAILED", "note": string }` (đường dẫn và tên trường người làm chốt trong plan lát 0). Quyền `refund:manage`, RequireRecentAuth, rate limit như #21, ghi audit. Chỉ nhận REFUND đang PENDING (khác ⇒ 409). SUCCESS ⇒ như nhánh thành công; FAILED ⇒ như nhánh từ chối. Admin xác minh trên trang merchant của cổng trước khi chốt; route không gọi cổng (`getPaymentStatus` của VNPay còn là stub).
- **Test:** hai lượt duyệt song song ⇒ cổng bị gọi đúng một lần; cổng timeout ⇒ PENDING, duyệt lại 409 không gọi cổng, chốt FAILED nhả, chốt SUCCESS hoàn tất.

### 5.4 Hoàn từng đơn (QĐ4b-4)

- **Lỗi:** có `targetOrderId` mà vẫn ghi `refundedAmount = payment.amount` và cả payment REFUNDED (dòng 563-564); hoàn lần hai bị chặn bởi `ALREADY_REFUNDED`.
- **Sửa:** số hoàn = `totalPrice` của đơn đích (luồng yêu cầu, luồng huỷ đơn đã trả) hay phần còn lại của payment (luồng #21 không đơn đích: hoàn các đơn PAID/PROCESSING còn lại, như hiện nay). Cộng dồn `refunded_amount`; payment giữ COMPLETED tới khi `refunded_amount = amount` thì sang REFUNDED; `voucher.release` chỉ chạy lúc đó. VNPay gửi `vnp_TransactionType = '03'` khi hoàn một phần, `'02'` khi hoàn đủ phần còn lại bằng toàn bộ payment; MoMo gửi đúng số tiền.
- **Test:** nhóm 2 đơn, hoàn đơn A ⇒ payment COMPLETED, `refunded_amount = A`, voucher chưa nhả; hoàn đơn B ⇒ REFUNDED, voucher nhả.

### 5.5 Huỷ đơn đã trả tiền (QĐ4b-3)

- **Lỗi:** máy trạng thái cho PAID, PROCESSING → CANCELLED (`order-state-machine.ts:25-27`) mà `transition()` không hoàn tiền.
- **Sửa:** trong cùng tx huỷ đơn PAID/PROCESSING, tạo một `refund_requests` PENDING cho đơn đó. **Chủ yêu cầu là người mua của đơn**, kể cả khi admin huỷ (vì #34 tìm payment bằng `findRefundablePayment(groupId, req.userId)`, `refund.service.ts:139, :240-245`, và người mua phải thấy yêu cầu ở `/refund-requests/me`); lý do lấy từ lý do huỷ, kèm ai huỷ trong audit. Luồng duyệt (#34) nhận thêm đơn CANCELLED có payment COMPLETED và bỏ qua cửa sổ 7 ngày kể từ `delivered_at` cho ca này. Đơn PENDING huỷ như cũ (không có tiền để hoàn).
- **Người mua không huỷ được yêu cầu tự tạo này:** `PATCH /refund-requests/:id/cancel` trả 409 khi đơn của yêu cầu đã CANCELLED (đơn CANCELLED có tiền chỉ có thể đến từ luồng này), vì huỷ nó thì tiền kẹt mà `create()` chỉ nhận đơn DELIVERED/COMPLETED (quyết định của luồng thiết kế; không đổi schema).
- **Lưu ý:** unique `(order_id, status)` không partial của `refund_requests` (§10.2) — người làm kiểm ca đã có yêu cầu PENDING cho đơn đó (không tạo trùng).
- **Test:** huỷ đơn PAID ⇒ CANCELLED + một yêu cầu PENDING; duyệt ⇒ hoàn đúng `totalPrice` đơn đó.

### 5.6 Làm tròn voucher phần trăm (QĐ4b-10)

- **Lỗi:** `computeDiscountAmount` lấy `subtotal × % / 100` không làm tròn (`discount-calculator.ts:139-141`) ⇒ tổng đơn lẻ ⇒ MoMo `Math.round`, VNPay `toFixed(0)` của URL thanh toán (`vnpay.provider.ts:45`) lệch số trong DB ⇒ IPN `AMOUNT_MISMATCH`, payment kẹt.
- **Sửa:** làm tròn xuống tới đồng (`ROUND_DOWN`, 0 chữ số lẻ) ngay sau phép tính phần trăm, trước khi so `maxDiscount`.
- **Chặn số lẻ ở đầu vào (QĐ4b-16):** các nguồn số lẻ khác là giá SKU (`@IsNumber()`, `create-product.dto.ts:44-52`, `update-sku.dto.ts:5-15`) và tiền của voucher (`@IsNumberString()`, `create-admin-voucher.dto.ts:22-24`, `create-seller-voucher.dto.ts:20-22`). Mọi đơn là VND (`checkout.service.ts:223`), nên luật là **số tiền phải là số nguyên đồng**, gửi số lẻ thì 400:
  - SKU: `price`, `originalPrice` khi tạo sản phẩm (`POST /products`, SKU con), thêm SKU (`POST /products/:id/skus`), sửa SKU (`PATCH /products/:id/skus/:skuId`);
  - voucher (admin và seller, chỉ khi tạo; `UpdateVoucherDto` không có trường tiền): `maxDiscount`, `minOrderValue`, và `discountValue` **khi `type = FIXED_AMOUNT`**. Với `type = PERCENTAGE`, `discountValue` là phần trăm, giữ nhận số lẻ (12,5 hợp lệ); tiền giảm ra đồng chẵn nhờ làm tròn ở trên. Luật theo `type` là kiểm tra chéo trường, đặt ở service (hay `ValidateIf`); thông điệp lỗi người làm đặt, nhưng thân lỗi 400 phải giống nhau ở Nest và Go.
  - Không thêm kiểm tra khác (ví dụ trần 100% cho phần trăm hiện không có): ngoài phạm vi.
- **Phải sửa cả Go, trong lát 0:** các route ghi sản phẩm, SKU và voucher đã chạy Go trên dev (`routes.yaml`: `POST /products`, `POST /products/:id/skus`, `PATCH /products/:id/skus/:skuId`, `POST /admin/vouchers`, `POST /dashboard/vouchers`), nên chỉ sửa Nest thì người dùng vẫn nhập được số lẻ. Go đổi validate trong `internal/catalog/product` (`dto_ghi.go`) và `internal/marketing/voucher` (`dto.go`, service) **trong cùng lát 0, sau commit 2 của Nest**: chụp lại golden các route đó từ Nest đã sửa (thêm ca số lẻ cho từng trường), chạy lại replaydiff đủ cổng SP3 §4.4 cho các route đó, rồi chủ dự án deploy Go cùng đợt với Nest. Hai bên trả cùng thân lỗi nên thứ tự deploy không quan trọng; chừng nào Go chưa deploy thì dev vẫn nhận số lẻ.
- **Dữ liệu lẻ có sẵn trên dev:** luật mới không sửa dữ liệu cũ. Chủ dự án chạy câu chỉ đọc dưới đây trên dev; có dòng thì xử lý riêng (sửa tay hay bỏ), không thuộc commit nào:
  ```sql
  SELECT 'sku' AS bang, id::text, price, original_price AS phu FROM catalog.product_skus
   WHERE price <> trunc(price) OR original_price <> trunc(original_price)
  UNION ALL
  SELECT 'coupon', id::text, discount_value, coalesce(max_discount, min_order_value) FROM marketing.coupons
   WHERE (type = 'FIXED_AMOUNT' AND discount_value <> trunc(discount_value))
      OR max_discount <> trunc(max_discount) OR min_order_value <> trunc(min_order_value)
  UNION ALL
  SELECT 'cart_item', id::text, price, NULL FROM trading.cart_items
   WHERE price <> trunc(price);
  ```
  (`cart_items.price` là giá chụp lúc thêm vào giỏ, nên giỏ cũ có thể còn số lẻ dù SKU đã sửa.)
- Giá flash sale (`flashSalePrice`, `add-items.dto.ts:30`) cũng nhận số lẻ; thuộc SP5, ghi lại để SP5 áp cùng luật.
- **Test:** 12,5% của 99.999 ⇒ 12.499; bộ ca biên dùng lại làm corpus so Node với Go (§8).

### 5.7 NB-047, NB-048 (QĐ4b-11)

- **NB-047, tách quyền admin** (như đề xuất sửa trong `nest-bugs.md`; quyết định của luồng thiết kế sau đọc thử): `payment:read` còn gác hai route của người mua `GET /payments/providers`, `GET /payments/:id` (`payment.controller.ts:80, :88`), và SELLER thừa kế quyền USER qua `ROLE_HIERARCHY`; gỡ `payment:read` khỏi USER sẽ làm hỏng trang thanh toán. Nên: thêm một quyền admin mới (tên người làm đặt, ví dụ `payment:read-all`) cho `GET /admin/payments` và `GET /admin/payments/:id/transactions` (`admin/refund.controller.ts:66, :74`); ADMIN là `__ALL__` nên tự có; USER và SELLER giữ `payment:read` cho hai route người mua.
- **NB-048:** thêm `order:update` cho USER (dữ liệu `role_permissions`, seed và migration của Nest, `PERMISSION_DEFS`/`ROLE_PERMISSIONS` của `shared-types`).
- `POST /orders/:id/cancel`, `POST /orders/:id/confirm-delivered`, `POST /orders/:id/refund-request`, `PATCH /refund-requests/:id/cancel` dùng được với người mua.
- **Test khoá:** `PATCH /orders/:id/confirm` và `PATCH /orders/:id/ship` vẫn chỉ seller của đơn hay admin (USER không phải seller ⇒ 403/404 như service hiện có); USER và SELLER đọc `GET /admin/payments`, `/admin/payments/:id/transactions` ⇒ 403; USER vẫn đọc được `GET /payments/providers` và `GET /payments/:id` của mình.
- Go: `perms:USER` dựng theo bản mới (test `TestQuyenCuaRole_*`, `TestFixtureRBAC_KhopNest`, `TestAuthXuyenBackend/X7` cập nhật theo); `nest-bugs.md` đánh dấu NB-047, NB-048 "ĐÃ SỬA ở Nest <commit>".

### 5.8 Cờ `NEST_WORKERS_OFF` (QĐ4b-7)

Thêm 4 tên vào `WORKER_NAMES` của `common/workers-off.ts`: `stock-reservation` (consumer bị loại khỏi `providers` lúc nạp module), `order-expiry`, `payment-expiry`, `order-auto-complete` (dòng đầu mỗi nhịp `if (isWorkerOff(...)) return;`). Joi nhận tên mới. Go **không** thêm 3 tên cron ở lát 0: `payment-expiry` và `order-expiry` khai vào `internal/platform/worker` ở lát 3, `order-auto-complete` ở lát 4, cùng worker thật (§6). Lý do (quyết định khi viết plan lát 0): khai tên trước khi có worker cho phép bật `GO_WORKERS_ON` một tên không làm gì, rồi tắt Nest là mất cron. `stock-reservation` chỉ có ở Nest tới SP5.

### 5.9 Khoá Redis của cron tự hoàn tất (quyết định của luồng thiết kế)

`order-auto-complete` nhả `cron:order-auto-complete` bằng `DEL` không điều kiện ⇒ có thể xoá khoá của bên kia khi chạy chồng. Sửa: giá trị khoá là token ngẫu nhiên, nhả bằng Lua so-giá-trị-rồi-xoá như `cron:payment-expire`. Go port bản đã sửa.

### 5.10 Kết quả đợt sửa (để port ở lát 3-5)

**Oracle SP4b = Nest `3ed244e`** (master `duongbui234/flash-sale`, 2026-12-25). Golden, replaydiff và corpus của lát 1-5 lấy từ bản này, không phải `475ac71`.

| Repo | Commit | Nội dung |
|---|---|---|
| Nest | `3876bc3` | vá `pnpm audit` bằng `overrides:` trong `pnpm-workspace.yaml`: cross-spawn 7.1.2, domutils 4.1.2, engine.io 6.6.13, ws 8.23.4, mysql2 3.27.0 |
| Nest | `48d6b38` | commit 1: `payment:read-all` (NB-047), `order:update` cho USER (NB-048), idempotency `<userId>:<key>_<shopId>` so khớp đúng, 4 tên worker mới, khoá auto-complete |
| Nest | `3533369` | commit 2: kẹp hạn thanh toán theo hạn đơn, `needsRefund`, `PAYMENT_ORDER_EXPIRED`, làm tròn xuống voucher %, chặn số lẻ |
| Nest | `e2b92af` | commit 3: mảng hoàn tiền (§5.3-§5.5) |
| Nest | `ac2302d` | sau soát cuối: tra cổng trước khi giữ tiền hoàn (cổng không đăng ký ⇒ 400 `UNSUPPORTED_PROVIDER`, không giữ tiền, không ghi REFUND) |
| Nest | `3ed244e` | registry nhận đủ mọi provider (Nest bỏ qua `multi: true`, trước đây chỉ giữ provider khai cuối: dev chỉ MOCK, production chỉ MOMO). Chủ dự án duyệt 2026-12-25 |
| Go | `ae35344` | dữ liệu quyền và golden theo `48d6b38` |
| Go | `ea2bc74` | chặn số lẻ ở giá SKU và tiền voucher theo `3533369` (replaydiff 3e, 3f 0 diff) |
| Go | `257916d` | test bảng cho luật FIXED_AMOUNT số nguyên |

Không đổi schema, không thêm biến env (ngoài tên mới mà `NEST_WORKERS_OFF` nhận).

**Hành vi thêm ngoài chữ của §5.2-§5.5.** Có test jest khoá ở Nest; lát sau port **có chủ đích**, đừng "sửa" về đúng chữ spec:

- **(a) IPN thành công thua cuộc đua với `payment-expiry`** (payment đổi sang EXPIRED/FAILED giữa lúc xử lý webhook, CAS thua): đi đường IPN trễ như §5.2 (`needsRefund`, dòng WEBHOOK SUCCESS, trả `00`) thay vì `02`. Trả `02` khiến cổng ngừng gửi mà tiền đã thu không còn dấu vết để hoàn.
- **(b) `POST /payments`:** 409 `PAYMENT_ORDER_EXPIRED` kiểm **trước** nhánh trả lại payment PENDING. URL dựng lại dùng hạn `min(payments.expired_at, hạn đơn sớm nhất)`, nên payment tạo trước bản sửa cũng bị kẹp.
- **(c) #21 không đơn đích, payment có `needsRefund`:** payment COMPLETED (nhóm lẫn đơn còn sống và đơn đã huỷ) chỉ hoàn các đơn CANCELLED **chưa có** yêu cầu hoàn PENDING; danh sách đơn đã hoàn ghi ở `payment_transactions.raw_request.coveredOrderIds` (để #34 sau đó không hoàn lại). Payment EXPIRED/FAILED hoàn đủ số đã thu.
- **(d) #21 (và #34, dùng chung `PaymentService.refund`):** đơn sẽ bị chuyển mà không sang REFUNDED được (ví dụ PROCESSING) ⇒ 400 `REFUND_ORDER_NOT_REFUNDABLE` kèm `orderIds`, **trước** khi giành quyền và gọi cổng. Không có kiểm này thì cổng hoàn xong mà ghi nhận hỏng, REFUND kẹt PENDING.
- **(e) Route chốt tay** từ chối 409 `REFUND_TXN_IN_FLIGHT` (kèm `resolvableAt`, ISO) khi giao dịch hoàn còn trẻ hơn timeout HTTP refund lớn nhất của các cổng + 30 s: lượt gọi cổng có thể còn chạy.
- **(f)** Người mua tạo được yêu cầu hoàn cho một đơn sau khi đơn khác cùng nhóm đã được hoàn (payment còn COMPLETED, `refunded_amount > 0`).
- **(h) `GET /payments/providers`** (từ `3ed244e`): ngoài production trả `VNPAY`, `MOMO`, `MOCK`; production trả `VNPAY`, `MOMO` (trước đó chỉ một cổng). Cửa sổ `REFUND_TXN_IN_FLIGHT` ở (e) tính trên mọi cổng đăng ký: mặc định 30 s + 30 s = 60 s. Golden lát 2 của route này chụp từ `3ed244e`.
- **(g)** Log error của IPN trễ đổi chữ `AUTO_REFUND_NEEDED` → `PAYMENT_LATE_SUCCESS` (chủ dự án sửa alert nếu có, runbook lát 0).

**Mã lỗi mới.** Thân lỗi đi qua bộ lọc lỗi chung của Nest như mọi lỗi khác; dưới đây là `code`, HTTP và trường thêm ngoài `code`/`message` (lấy từ code `e2b92af`, chụp golden ở lát port để có byte chính xác).

| Mã | HTTP | Ở đâu | Trường thêm |
|---|---|---|---|
| `PAYMENT_ORDER_EXPIRED` | 409 | `POST /payments`, nhóm có đơn đã qua hạn `created_at + 15'30"` | — |
| `VOUCHER_AMOUNT_NOT_INTEGER` | 400 | `POST /admin/vouchers`, `POST /dashboard/vouchers`: `FIXED_AMOUNT` có `discountValue` lẻ (kiểm ở service; Go đã port ở `ea2bc74`) | — |
| `REFUND_IN_PROGRESS` | 409 | #21, #34: đã có REFUND PENDING cho payment, hay thua CAS lúc giành quyền | — |
| `REFUND_AMOUNT_EXCEEDED` | 400 | #21, #34: `refunded_amount + số hoàn > amount` | — |
| `REFUND_ORDER_NOT_REFUNDABLE` | 400 | #21, #34: mục (d) | `orderIds` |
| `REFUND_OUTCOME_UNKNOWN` | 502 | #21, #34: kết quả cổng không rõ, REFUND giữ PENDING | `refundTransactionId` |
| `REFUND_TXN_NOT_FOUND` | 404 | route chốt tay: không có REFUND `txnId` của payment `id` | — |
| `REFUND_TXN_NOT_PENDING` | 409 | route chốt tay (giao dịch không còn PENDING); cả khi ghi nhận kết quả mà giao dịch đã bị chốt | — |
| `REFUND_TXN_IN_FLIGHT` | 409 | route chốt tay: mục (e) | `resolvableAt` |
| `REFUND_REQUEST_LOCKED` | 409 | `PATCH /refund-requests/:id/cancel`: yêu cầu PENDING của đơn CANCELLED (§5.5) | — |
| `REFUND_NOT_SENT` | — | không phải mã HTTP: `errorCode` của kết cục DECLINED khi chưa gửi được (không đọc được ngày gốc VNPay); ra 422 `REFUND_FAILED` với `providerErrorCode: "REFUND_NOT_SENT"` | — |

Thông điệp validate chặn số lẻ: SKU `"<trường> must be an integer number"` (`@IsInt`), tiền voucher `"<trường> must be an integer number string"`. Route chốt tay chốt ở `PATCH /admin/payments/:id/refund-transactions/:txnId/resolve`, thân `{ "result": "SUCCESS" | "FAILED", "note": string 1-500 }`, quyền `refund:manage`, RequireRecentAuth, rate limit 5/60 s, audit `payment.refund.resolve`.

**Metric và log** (registry mặc định, lộ ở `/api/v1/metrics` của Nest):

- `payment_late_success_total{provider,reason}`, `reason` ∈ `order_not_pending` | `payment_expired` | `payment_failed`; log error `PAYMENT_LATE_SUCCESS — …`.
- `refund_unknown_outcome_total{provider}`; log error `REFUND_OUTCOME_UNKNOWN — …`.

## 6. Lát và thứ tự cắt (QĐ4b-5)

Trong mỗi lát cắt từng route qua cổng route ghi của SP3 §4.4. Đếm đủ 35.

| Lát | Route | Worker / thứ đi cùng |
|---|---|---|
| **0** | đợt sửa Nest (§5) | chủ dự án deploy lên dev |
| **1 Giỏ hàng (7)** | `GET /cart`, `GET /cart/validation`, `POST /cart/items`, `PATCH /cart/items/:id`, `PATCH /cart/items/:id/select`, `DELETE /cart/items/:id`, `DELETE /cart` | — |
| **2 Chỉ đọc (13)** | `GET /orders`, `GET /orders/seller/stats` (ghi cache Redis `stats:seller:*` 60 s), `GET /orders/:id`, `GET /orders/:id/timeline`, `GET /payments/providers`, `GET /payments/:id`, `GET /admin/payments`, `GET /admin/payments/:id/transactions`, `GET /refund-requests/me`, `GET /refund-requests/:id`, `GET /admin/refund-requests`, `GET /admin/refund-requests/:id`, `GET /webhooks/vnpay/return` | route tĩnh trước route `:id` cùng tiền tố (§7.5) |
| **3 Lõi tiền (6)** | theo thứ tự: `POST /checkout/preview-discount` → `GET /webhooks/vnpay/ipn`, `POST /webhooks/momo/ipn`, `POST /webhooks/mock/ipn` → `POST /payments` → `POST /checkout` | cùng `POST /payments`: cron `payment-expiry`, mock confirm (QĐ4b-13). Cùng `POST /checkout`: cron `order-expiry`, dòng `saga_states`. **Điều kiện trước lát:** chủ dự án đã chạy lượt sandbox VNPay (§9) |
| **4 Thao tác đơn (4)** | `POST /orders/:id/cancel`, `PATCH /orders/:id/confirm`, `PATCH /orders/:id/ship`, `POST /orders/:id/confirm-delivered` | cron `order-auto-complete`. Huỷ đơn đã trả tạo yêu cầu hoàn (§5.5) ngay ở lát này |
| **5 Hoàn tiền (5 + 1 mới)** | `POST /orders/:id/refund-request`, `PATCH /refund-requests/:id/cancel`, `PATCH /admin/refund-requests/:id/approve`, `PATCH /admin/refund-requests/:id/reject`, `POST /admin/payments/:id/refund`, route chốt PENDING (§5.3) | — |

Ghi chú:
- **Webhook cắt trước tạo payment** (quyết định của luồng thiết kế): Go xử lý được payment do Nest tạo (chung DB, chung secret), là bước nhỏ nhất của lõi tiền; checkout để cuối vì nặng nhất.
- **Thứ gắn với tiến trình đã tạo ra nó:** job BullMQ `reservation-expiry` (Nest enqueue lúc checkout; sau khi checkout sang Go thì không có job mới, job cũ tự hết trong 15'30", cron `order-expiry` vẫn bao), mock confirm (payment do Nest tạo do BullMQ của Nest xác nhận), dòng saga (bên tạo đơn ghi).
- `POST /webhooks/mock/ipn` chỉ tồn tại khi `NODE_ENV !== 'production'`; ở production cả hai bên trả 404 (port nguyên).
- Consumer `stock-reservation` ở Nest tới SP5: đơn huỷ bên Go vẫn ghi outbox `order.cancelled`, publisher Go (SP4a) đẩy lên `orders.events`, consumer Nest trả kho.

## 7. Phía Go

### 7.1 Module (ADR-004)

- `internal/trading/{cart,checkout,order,payment,refund,saga}`; cổng trong `internal/trading/payment/provider/{vnpay,momo,mock}`.
- Kho thường (giữ, nhả, xác nhận bán, ledger): `internal/catalog/stock`.
- Voucher: thêm validate, consume, release và bộ tính giảm giá (`DiscountCalculator`, Hamilton cho phần platform) vào `internal/marketing/voucher` (đã có CRUD).
- Cập nhật `db/ownership.yaml` theo luật `test/arch`.

### 7.2 Worker

Thêm `order-expiry` (mỗi phút, `SELECT … FOR UPDATE SKIP LOCKED LIMIT 100` trong một tx 30 s/chờ 5 s), `payment-expiry` (mỗi phút, khoá Redis `cron:payment-expire` UUID EX 50 NX + Lua nhả, lô 100, mỗi payment một tx 8 s), `order-auto-complete` (mỗi giờ, khoá Redis theo §5.9, lô 100, mỗi đơn một tx) vào `GO_WORKERS_ON`, dùng lại `internal/platform/cron` và khoá của SP4a. Mock confirm: hẹn giờ trong tiến trình (`MOCK_PAYMENT_DELAY_MS`, ký HMAC-SHA256 kiểu VNPay, gọi thẳng xử lý webhook MOCK), chỉ dựng khi không phải production; restart thì hẹn giờ mất như job lỡ (payment hết hạn qua `payment-expiry`).

### 7.3 Tiền

`shopspring/decimal`. Sau §5.6 tiền giảm của voucher phần trăm là đồng chẵn (các nguồn số lẻ khác xem §5.6); cột DB vẫn `numeric` 4 chữ số lẻ như Nest, trả về JSON theo đúng dạng Nest (`toFixed(4)` ở các chỗ Nest dùng). Phép chia của Hamilton và pro-rata phải khớp decimal.js trên corpus §8.

### 7.4 Port nguyên như Nest

- Hạn transaction: checkout theo hạn mặc định `PrismaService` (`pg.HanTxTheoEnv`), webhook 10 s ReadCommitted, `order-expiry` 30 s/5 s, hết hạn từng payment 8 s.
- Breaker `vnpay-charge` (chỉ refund dùng), `momo-charge` (create, refund, query), env `RESILIENCE_*` như Nest.
- Token bucket `checkout` (sức chứa 10, nạp 0,166/s, `throttler.config.ts:42-45`); rate limit từng route như Nest (`/payments` 10/60 s, IPN 100/1 s, …).
- Thứ tự guard thật: controller khai guard ở cấp class (payment, admin payment, refund, admin refund) chạy PoliciesGuard **trước** RequireRecentAuthGuard, ngược với các route SP3.
- Biến env `VNPAY_*`, `MOMO_*`, `MOCK_*`, `PAYMENT_*` theo luật Joi của Nest (`config/env.validation.ts:46-63`; `MOMO_*` Nest không khai Joi, `getOrThrow` lúc gọi — Go giữ hành vi lúc gọi).
- Chữ ký VNPay (HMAC-SHA512, sort khoá ASCII, `encodeURIComponent`, bỏ giá trị rỗng, ngày cộng tay +7 h) và MoMo (HMAC-SHA256 chuỗi thô thứ tự cố định) khớp Nest từng byte; `vnp_NotifyUrl` gửi khi có `VNPAY_IPN_URL` như Nest.
- Số đơn `ORD-<YYYYMMDD UTC>-<6 hex>`, phí ship 30.000, giá đơn theo giá snapshot trong giỏ, `GET /cart` tạo giỏ nếu chưa có.
- Saga: một dòng `saga_states` RUNNING sau commit checkout, best-effort, nuốt lỗi.
- Đơn flash sale do Nest tạo vẫn đi qua đường đơn, thanh toán và cron của Go trong SP4b: chuyển sang COMPLETED vẫn bỏ qua dòng hàng flash sale như Nest (`order.service.ts:115-118`).
- P2002 ra 500 và các lỗi nhỏ ở §10.2.

### 7.5 Route tĩnh cạnh route `:id`

`/orders/seller/stats` cạnh `/orders/:id`, `/refund-requests/me` cạnh `/refund-requests/:id`, `/payments/providers` cạnh `/payments/:id`: cắt cùng lát, route tĩnh trước, để proxy không đẩy nhầm (ID-003). `/orders/:id/refund-request` (lát 5) nằm dưới tiền tố `/orders`: thứ tự rule trong `routes.yaml` phải để route này thắng rule `/orders/:id` hay `*` đúng như ý.

## 8. Kiểm chứng

### 8.1 Oracle và harness

Nest sau commit cuối của §5 (`3ed244e`, §5.10), dựng offline bằng `scripts/probe/p-offline.mjs --module …` như SP3/SP4a. Harness thêm:
- cổng VNPay, MoMo giả (HTTP), ghi lại request (đường dẫn, thân, chữ ký) để so;
- đồng hồ tiêm cho `vnp_CreateDate`, `vnp_ExpireDate`, `expired_at`, `paidAt`, mốc cron;
- UUID (`uuidv7`, `randomUUID`) và `randomBytes(3)` của số đơn chạy tất định;
- mock với `MOCK_PAYMENT_FAIL_RATE = 0`.

### 8.2 Cổng mỗi route

- Route ghi: cổng SP3 §4.4 — replaydiff ≥100 cặp/route, ≥5 cặp mỗi biến thể, 0 diff; golden offline xanh trong CI; smoke trước và sau khi chuyển route; hồi quy `TestAuthdiff_*`.
- GET có ghi (`GET /cart`, `GET /cart/validation`, `DELETE /cart` tạo giỏ; seller stats ghi cache): replay offline như QĐ3b-5.
- Cron: replay theo mốc biên như SP4a (hạn đơn ±1 s, hạn payment ±1 s, DELIVERED + 7 ngày ±1 s, khoá Redis đang giữ).

### 8.3 DoD (spec tổng §9, spec SP4 §9, cộng QĐ4b-14)

1. **Oversell:** N checkout song song trên một SKU còn S ⇒ đúng S thành công, `reserved_stock ≤ total_stock`, ledger khớp. Chạy cả khi Go và Nest cùng nhận checkout.
2. **Chữ ký:** VNPay và MoMo khớp Nest từng byte trên một bộ ca có dấu cách, tiếng Việt, ký tự đặc biệt, số lớn.
3. **Làm tròn:** corpus voucher (phần trăm, cố định, max, nhiều shop, Hamilton) khớp Node.
4. **Đua tiền:** hai admin duyệt cùng lúc (cả #21 lẫn #34) ⇒ cổng bị gọi một lần; IPN trùng không ghi hai lần.
5. **Hoàn tiền không rõ kết quả** (QĐ4b-14): cổng timeout/trả lời hỏng ⇒ REFUND PENDING, số giữ không nhả, duyệt lại 409 không gọi cổng; chốt FAILED nhả, chốt SUCCESS hoàn tất.
6. **Bù trừ:** cron `order-expiry` và `payment-expiry` huỷ đúng đơn/payment hết hạn (phần consumer trả kho kiểm ở SP5, QĐ4b-8).
7. **Parallel replay** xanh trên mọi lát.

## 9. Cắt trên dev và việc của chủ dự án

- Từng route đổi `routes.yaml` sang `go`, lùi bằng cách đổi lại `nest`. Worker: bật Go (`GO_WORKERS_ON`) trước, tắt Nest (`NEST_WORKERS_OFF`) sau, như runbook SP4a. Mỗi lần cắt một dòng `docs/cutover-log.md`; runbook viết theo từng lát (plan của lát đó).
- **Việc của chủ dự án:**
  1. Duyệt và (sau khi push) deploy 3 commit Nest của §5 lên dev trước lát 1.
  2. Trước lát 3, chạy một lượt sandbox VNPay trên máy mình qua tunnel (ngrok vào proxy, IPN `/api/v1/webhooks/vnpay/ipn`): trả tiền, nhận IPN, hoàn một phần. Ghi lại kết quả 6 điểm:
     - host thanh toán mới `sandbox.vnpaytest.vn` (mặc định trong `.env.example` và `env.validation.ts` của Nest vẫn là `sandbox.vnpayment.vn`); host của API hoàn tiền chưa xác nhận;
     - hoàn một phần `vnp_TransactionType = '03'` có được nhận;
     - chữ ký khi `vnp_OrderInfo` có dấu cách (Nest mã hoá `%20`, mẫu VNPay dùng `+`);
     - `vnp_NotifyUrl` (tài liệu VNPay không có tham số này; IPN khai ở merchant) có làm sai chữ ký;
     - hoàn tiền với `vnp_TransactionDate` = `vnp_CreateDate` của lượt trả gốc (bản sửa ở §5.3) được nhận;
     - URL dựng lại sau vài phút mà vẫn giữ `vnp_CreateDate` cũ (= `created_at` của payment, §5.3) vẫn trả được.
     Kết quả lượt này quyết định có phải sửa chữ ký hay loại hoàn tiền (sửa ở Nest trước, rồi Go, theo QĐ4b-1).
  3. Chạy câu SQL chỉ đọc ở §5.6 trên dev và xử lý dòng lẻ (nếu có) trước lát 3.
  4. Cắt từng route theo runbook từng lát.
- Trạng thái dev lúc viết spec (theo lời chủ dự án và `cutover-log`, chưa kiểm trên dev): Go chạy binary trước `a83c480`; `NODE_ENV` của Nest trên dev chưa rõ (quyết định Mock có chạy được không).

## 10. Sai khác cố ý và lỗi port nguyên

### 10.1 Ghi vào `docs/intentional-diffs.md` trước khi code lát liên quan

- **ID-043 (lát 3):** bỏ job `reservation-expiry`; đơn hết hạn bị huỷ bởi cron `order-expiry` mỗi phút, trễ tối đa ~1 phút so với Nest (QĐ4b-6).
- **ID-044 (lát 3):** voucher auto-claim trong checkout chạy trong cùng tx với đơn; checkout rollback thì claim cũng mất (Nest: claim ngoài tx, sống sót rollback — Rổ 3 ① của spec tổng §7.5, spec SP4 §9).

Mọi thứ khác 0 diff so với Nest sau đợt sửa.

### 10.2 Lỗi nhỏ port nguyên, ghi `docs/nest-bugs.md` (NB-114 trở đi, ở lát có test khoá)

- Mọi P2002 của Prisma ra 500 (filter không map), gồm hai request khác key cùng nhóm tạo payment, hai request cùng key checkout song song.
- Hai request đầu tiên song song có thể tạo hai giỏ ACTIVE (không unique `(user_id) WHERE status='ACTIVE'`); `findFirst` không `orderBy`.
- Voucher CAS theo `version` ⇒ đua cùng coupon báo hết lượt giả; mã trùng giữa `couponCodes` và `couponCode` ⇒ 409.
- Unique `(order_id, status)` không partial của `refund_requests` ⇒ huỷ yêu cầu lần hai ra 500.
- Lớp 2 khử trùng webhook không có tác dụng (`provider_ref` không unique, `payment.prisma:78`); an toàn nhờ lớp 1 và 3.
- `ReservationExpiryProcessor` so chuỗi `VERSION_MISMATCH` không bao giờ khớp (chỉ còn ý nghĩa với job Nest cũ).
- Ledger `ON CONFLICT DO NOTHING` sau UPDATE kho; cache stats DEL trước khi tx ngoài commit; `order-expiry` một lỗi rollback cả lô (Rổ 2 đã ghi).
- `GET /webhooks/vnpay/return` không kiểm chữ ký, không ghi gì.
- Payment lỗi (IPN thất bại) huỷ luôn đơn.
- Notification đọc `buyerId` không có trong payload (SP6).

## 11. Plan

Viết bằng superpowers:writing-plans, **mỗi lát một file** trong `docs/superpowers/plans/`:
1. Lát 0 — đợt sửa Nest (3 commit repo Nest, test jest, cập nhật `perms:USER` và test RBAC phía Go, `nest-bugs.md`, chặn số lẻ phía Go kèm golden và replaydiff lại các route ghi sản phẩm/voucher). Tên 3 cron phía Go khai ở lát 3/4 cùng worker thật, không ở lát 0 (§5.8).
2. Lát 1 — giỏ hàng (kèm phần harness chung của SP4b ở §8.1 dùng được cho mọi lát).
3. Lát 2 — chỉ đọc.
4. Lát 3 — lõi tiền.
5. Lát 4 — thao tác đơn.
6. Lát 5 — hoàn tiền.

Harness cổng VNPay/MoMo giả, `randomBytes(3)` của số đơn và mock confirm (§8.1) dời sang plan lát 3 và 5, nơi có code dùng tới; lát 1 chỉ làm phần nó dùng.

Plan lát sau viết khi lát trước đã làm và cắt xong trên dev (QĐ4b-15).

## 12. Để người làm quyết

- Tên lỗi, mã lỗi và metric mới (§5.2, §5.3), đường dẫn và thân của route chốt PENDING (§5.3).
- Cách thoát wildcard trong tìm idempotency (§5.1).
- Tên file SQL, package con, tên test.
- Cách chụp golden cho cổng giả (định dạng nhật ký request).
- Chia nhỏ commit Go trong mỗi lát.

## 13. Rủi ro

| Rủi ro | Xử lý |
|---|---|
| Sửa ở Nest làm lệch hành vi đang chạy trên dev | test jest cho từng sửa; chủ dự án duyệt từng commit; deploy trước lát 1, quan sát trước khi cắt |
| Sandbox VNPay khác tài liệu (host, `03`, `%20`, `vnp_NotifyUrl`, ngày gốc khi hoàn, `vnp_CreateDate` giữ nguyên khi dựng lại URL) | lượt thử của chủ dự án trước lát 3; sửa ở Nest trước rồi Go |
| Chạy chồng Go/Nest trên cùng bảng | CAS `version`/UPDATE có điều kiện như Nest; cùng chuỗi idempotency, cùng khoá Redis; oversell test chạy khi hai bên cùng nhận checkout |
| Số học decimal.js khác shopspring | corpus §8.3 mục 3; sau §5.6 số ra cổng là đồng chẵn |
| REFUND PENDING tồn đọng | metric + log error; route chốt tay; runbook lát 5 có câu SQL liệt kê |
| Dữ liệu giá lẻ cũ trên dev (SKU, voucher, giỏ) vẫn ra tổng lẻ | câu SQL chỉ đọc ở §5.6; chủ dự án xử lý trước lát 3 |
| Mock không chạy trên dev nếu `NODE_ENV=production` | xác định ở lát 3; khi đó kiểm luồng thanh toán bằng sandbox |

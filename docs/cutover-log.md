# Nhật ký cắt route (strangler)

Mỗi lần đổi mode một route trong `routes.yaml` (sang `go`, hoặc về `nest` khi rollback) là **một PR riêng**, đổi **đúng một dòng** `routes.yaml` và thêm **đúng một dòng** vào bảng dưới (spec gốc §6.6, spec SP1 §10.4).

Cột số liệu chép từ `go run ./test/shadow/report -since <mốc phiên> -require "<rule>" -min 200 -min-2xx 150` của phiên shadow đạt ngưỡng: match ≥ 200, diff = 0, go_error = 0, và (từ lát 1b, DoD spec SP1 §11.A) ≥ 150 match có status Nest 2xx — để một phiên toàn 404 không "đạt". Ghi số match 2xx (`match_2xx`) vào cột "Ghi chú". Tree (lát 1a) chạy trước khi có cờ này. Cột "skip" là tổng `skip_429` + `skip_304` + `skip_nest_error`. `skip_nest_error` là request mà leg Nest lỗi (client huỷ, Nest sập hay từ chối kết nối): proxy không mirror nên không có gì để so, và dòng này không tính vào ngưỡng. Nếu `skip_nest_error` lớn bất thường, ghi lý do ở cột "Ghi chú". Output đầy đủ của report dán vào PR.

Rollback: revert đúng dòng `routes.yaml`, rồi `kill -HUP <pid shadowproxy>`, rồi thêm một dòng mới ở đây với Mode `go → nest` và lý do.

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
|---|---|---|---|---|---|---|---|---|---|
| 2026-09-19 | `GET /api/v1/categories/tree` | shadow → go | 300 | 0 | 0 | 0 | 0 | #5 | Phiên shadow MOC `2026-09-19T09:36:29Z` trên HEAD `42235ad` (PR #4): trafficgen 300 request (GET, `/` cuối, `?x=1`, HEAD, Bearer rác, `If-None-Match`), 20 IP; `report -require … -min 200` exit 0. 6 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/categories/{id}/breadcrumb` | shadow → go | 300 | 0 | 0 | 0 | 0 | #7 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `categories-breadcrumb`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 270 (Nest 2xx 270, 4xx 15, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 14 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/shops/{id}` | shadow → go | 300 | 0 | 0 | 0 | 0 | #8 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `shops-id`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 254 (Nest 2xx 254, 4xx 31, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 19 golden NestJS thật khớp trong CI. |

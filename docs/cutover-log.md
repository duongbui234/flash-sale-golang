# Nhật ký cắt route (strangler)

Mỗi lần đổi mode một route trong `routes.yaml` (sang `go`, hoặc về `nest` khi rollback) là **một PR riêng**, đổi **đúng một dòng** `routes.yaml` và thêm **đúng một dòng** vào bảng dưới (spec gốc §6.6, spec SP1 §10.4).

Cột số liệu chép từ `go run ./test/shadow/report -since <mốc phiên> -require "<rule>" -min 200` của phiên shadow đạt ngưỡng: match ≥ 200, diff = 0, go_error = 0. Cột "skip" là tổng `skip_429` + `skip_304`. Output đầy đủ của report dán vào PR.

Rollback: revert đúng dòng `routes.yaml`, rồi `kill -HUP <pid shadowproxy>`, rồi thêm một dòng mới ở đây với Mode `go → nest` và lý do.

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
|---|---|---|---|---|---|---|---|---|---|

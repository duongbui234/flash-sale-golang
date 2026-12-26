# Runbook SP5 lát 0 — deploy đợt sửa flash sale của Nest lên dev

Chỉ Nest đổi. Không cắt route hay worker nào, không đổi schema, biến env hay gói phụ thuộc. Lệnh chỉ đọc trừ chỗ đánh dấu **GHI DEV — chỉ làm khi chủ dự án đồng ý**. Spec: [`2026-12-26-sp5-flash-sale-design.md`](superpowers/specs/2026-12-26-sp5-flash-sale-design.md) §5.

## 1. Những gì được deploy

| Commit Nest | Nội dung | Thấy khác ở đâu |
|---|---|---|
| `6322865` | khoá chiến dịch khi mua, quản trị, đối soát | mua đúng lúc chiến dịch đóng ⇒ 400 thay vì ra đơn; bấm huỷ lần hai ⇒ 400 |
| `4fbf1ee` | đơn flash sale có `group_id` | tạo được thanh toán cho đơn mới; đơn cũ không sửa lại |
| `b3212fc` | hai tên worker mới trong `NEST_WORKERS_OFF`. **Oracle SP5** | không gì, khi cờ giữ nguyên |

**Giữ nguyên `NEST_WORKERS_OFF`** (13 tên). Chưa thêm `flash-sale`, `flash-sale-metrics`: Go chưa chạy hai việc này trước lát 2, thêm bây giờ là chiến dịch không mở được.

## 2. Kiểm trước (chỉ đọc)

```bash
cd /home/ddevtk/code/flash-sale-golang
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
q "SELECT status, count(*) FROM marketing.flash_sale_campaigns GROUP BY 1"   # mong: rỗng
git -C ../flash-sale log -1 --format='%h %s'                                 # mong: b3212fc
grep -c '^NEST_WORKERS_OFF=.*order-auto-complete' ../flash-sale/backend/.env  # mong: 1
```

Có chiến dịch `SCHEDULED`, `PRE_WARMING` hay `ACTIVE` thì đợi nó xong: khởi động lại giữa lúc bán làm rớt WebSocket của người đang chờ.

## 3. Deploy — GHI DEV — chỉ làm khi chủ dự án đồng ý

Các route còn ở Nest gián đoạn vài giây; route đã cắt không ảnh hưởng.

```bash
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH
cd /home/ddevtk/code/flash-sale
cp -a backend/dist /home/ddevtk/code/flash-sale-golang/bin/nest-dist.3ed244e   # bản để lùi
pnpm build:shared && pnpm --filter backend build

PN=$(ss -ltnpH 'sport = :8100' | grep -oP 'pid=\K[0-9]+' | head -1); kill "$PN"
while ss -ltnH 'sport = :8100' | grep -q .; do sleep 0.5; done
cd backend && setsid nohup node dist/main >> /home/ddevtk/code/flash-sale-golang/bin/logs/nest.log 2>&1 < /dev/null &
```

## 4. Kiểm sau (chỉ đọc)

```bash
for u in flash-sale/campaigns categories/tree; do curl -s -o /dev/null -w "$u %{http_code}\n" "http://localhost:8010/api/v1/$u"; done   # mong: 200 cả hai
sed 's/\x1b\[[0-9;]*m//g' /home/ddevtk/code/flash-sale-golang/bin/logs/nest.log | tail -200 | grep -E ' ERROR |successfully started'            # mong: chỉ dòng "successfully started"
docker exec flashsale_redis redis-cli --scan --pattern 'flash:*' | wc -l                                                                    # mong: 0
```

Phần khoá chỉ thấy được khi có chiến dịch thật. Dev không có chiến dịch nào, nên lượt này chỉ chứng minh Nest lên lành; phần kho dựa vào 15 ca `flash-sale-races.int-spec.ts`. Thử bằng chiến dịch thật để tới lúc cắt lát 2 (spec §9, cần duyệt riêng).

## 5. Lùi — GHI DEV

Dừng Nest như mục 3, rồi trong repo Nest: `rm -r backend/dist && cp -a /home/ddevtk/code/flash-sale-golang/bin/nest-dist.3ed244e backend/dist`, bật lại. Không có dữ liệu nào phải sửa: đơn đã nhận `group_id` vẫn đúng với bản cũ.

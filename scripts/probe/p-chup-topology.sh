#!/usr/bin/env bash
# scripts/probe/p-chup-topology.sh — chụp topology RabbitMQ mà Nest THẬT khai
# lúc khởi động, làm fixture test/golden/rabbitmq-topology-475ac71.json cho
# test/integration/rabbitmq_sp4a_test.go (spec SP4 §6.3 ý 1, plan SP4a Task 13).
#
# Cách làm: khởi động `node dist/main.js` của Nest trên một broker TRẮNG (vhost
# /), chờ Golevelup khai xong exchange/DLQ (RABBITMQ_EXCHANGES,
# RABBITMQ_QUEUES) và queue của mọi @RabbitSubscribe, đọc management API
# (/api/exchanges, /api/queues, /api/bindings), chỉ giữ trường CẤU HÌNH (tên,
# loại, durable, auto_delete, internal, exclusive, arguments, binding) rồi in
# JSON đã sắp ra stdout. Trường runtime (message, consumer, node, phiên bản,
# policy...) bị bỏ để fixture chụp trên RabbitMQ 3.12 khớp broker 3.13 của CI.
#
# Sau đó chụp thêm thuộc tính của MỘT message outbox mà publisher Nest gửi
# (khoá "tin_nhan_outbox"): khai queue tạm p-chup.thuoc-tinh.q bind vào
# search.events (routing key p-chup.thuoc-tinh, không consumer Nest nào nghe),
# chèn một dòng outbox PENDING (id 990001, aggregateType SearchSync), lấy
# message qua /api/queues/.../get. Cố định cho ruling R-4 (không content-type)
# và D12 (body JSON.stringify của payload jsonb).
#
# Cuối cùng dừng Nest và XOÁ mọi queue/exchange không mặc định của vhost / để
# broker trắng lại (đầu script đã đòi broker trắng, nên không xoá nhầm gì).
#
# Dùng (chỉ chạy tay ở local, CI không chạy):
#   RABBITMQ_TEST_XOA_SACH=1 \   # đồng ý xoá sạch vhost / của broker THỬ
#   NEST_BACKEND=/đường/dẫn/flash-sale/backend \   # checkout 475ac71, đã build dist
#   NEST_DB_URL=postgresql://root@127.0.0.1:5432/topo_probe \   # database NHÁP đã nạp db/schema.sql
#   scripts/probe/p-chup-topology.sh > test/golden/rabbitmq-topology-475ac71.json
# Biến tuỳ chọn: RABBITMQ_URI (amqp://guest:guest@127.0.0.1:5672),
# RABBITMQ_MGMT_URL (http://127.0.0.1:15672), RABBITMQ_MGMT_USER/PASS
# (guest/guest), REDIS_HOST (127.0.0.1), NEST_COMMIT (475ac71).
#
# Nest cần Postgres và Redis thật; ES (127.0.0.1:9) và MinIO cố ý không với
# tới: ProductIndexBootstrap chỉ log lỗi ES, không chặn khởi động hay topology.
# Database nháp vì Nest chạy cron thật (outbox publisher mỗi giây...) — không
# trỏ vào database dùng chung.
set -euo pipefail

: "${NEST_BACKEND:?NEST_BACKEND chưa set (thư mục backend của repo Nest)}"
: "${NEST_DB_URL:?NEST_DB_URL chưa set (database NHÁP đã nạp db/schema.sql)}"
AMQP_URI=${RABBITMQ_URI:-amqp://guest:guest@127.0.0.1:5672}
MGMT=${RABBITMQ_MGMT_URL:-http://127.0.0.1:15672}
MGMT_AUTH="${RABBITMQ_MGMT_USER:-guest}:${RABBITMQ_MGMT_PASS:-guest}"
COMMIT=${NEST_COMMIT:-475ac71}
CONG_NEST=${CONG_NEST:-18765}

log() { echo "p-chup-topology: $*" >&2; }

# 0. Rào chắn TRƯỚC mọi thứ khác: script xoá mọi queue/exchange của vhost /
# (bước dọn). Hai lớp, cùng luật moBroker của rabbitmq_sp4a_test.go:
# RABBITMQ_TEST_XOA_SACH phải đúng "1" (broker dev cũng nghe ở
# localhost:5672/15672 trên máy dev, loopback thôi không phân biệt được), và cả
# URL AMQP lẫn management phải ở loopback (localhost, 127.0.0.0/8, ::1).
if [ "${RABBITMQ_TEST_XOA_SACH:-}" != "1" ]; then
  log "RABBITMQ_TEST_XOA_SACH=1 chưa set — script XOÁ mọi queue/exchange của vhost /; chỉ đặt biến này khi broker là broker THỬ dùng riêng, không bao giờ broker dev"
  exit 1
fi
for bien in "RABBITMQ_URI=$AMQP_URI" "RABBITMQ_MGMT_URL=$MGMT"; do
  python3 -c 'import ipaddress, sys, urllib.parse
ten, _, raw = sys.argv[1].partition("=")
try:
    h = urllib.parse.urlsplit(raw).hostname or ""
except ValueError:
    h = ""
ok = h == "localhost"
if not ok:
    try:
        ok = ipaddress.ip_address(h).is_loopback
    except ValueError:
        ok = False
if not ok:
    print(f"p-chup-topology: {ten} trỏ tới {h!r}: chỉ chạy trên broker thử ở loopback (localhost, 127.0.0.0/8, ::1)", file=sys.stderr)
    sys.exit(1)' "$bien" || exit 1
done

that=$(git -C "$NEST_BACKEND" rev-parse --short=7 HEAD)
if [ "$that" != "$COMMIT" ]; then
  log "Nest ở $that, cần $COMMIT"
  exit 1
fi
[ -f "$NEST_BACKEND/dist/main.js" ] || { log "thiếu $NEST_BACKEND/dist/main.js (chưa build)"; exit 1; }

mgmt() { curl -fsS -u "$MGMT_AUTH" -H 'content-type: application/json' "$@"; }

tmp=$(mktemp -d)
nest_pid=""
don_dep() {
  if [ -n "$nest_pid" ] && kill -0 "$nest_pid" 2>/dev/null; then
    kill "$nest_pid" 2>/dev/null || true
    for _ in $(seq 1 30); do kill -0 "$nest_pid" 2>/dev/null || break; sleep 1; done
    kill -9 "$nest_pid" 2>/dev/null || true
  fi
  psql -q "$NEST_DB_URL" -c "DELETE FROM platform.outbox_events WHERE id = 990001" >/dev/null 2>&1 || true
  # Broker trắng lại: xoá mọi queue và exchange không mặc định của vhost /.
  mgmt "$MGMT/api/queues/%2F" | python3 -c 'import json,sys,urllib.parse
for q in json.load(sys.stdin): print(urllib.parse.quote(q["name"], safe=""))' |
    while read -r q; do mgmt -X DELETE "$MGMT/api/queues/%2F/$q" >/dev/null || true; done
  mgmt "$MGMT/api/exchanges/%2F" | python3 -c 'import json,sys,urllib.parse
for e in json.load(sys.stdin):
    if e["name"] and not e["name"].startswith("amq."): print(urllib.parse.quote(e["name"], safe=""))' |
    while read -r e; do mgmt -X DELETE "$MGMT/api/exchanges/%2F/$e" >/dev/null || true; done
  rm -rf "$tmp"
}
# Tới khi biết broker trắng chỉ dọn thư mục tạm: don_dep xoá mọi queue/exchange
# của vhost /, nên chỉ được gài SAU khi bước 1 qua.
trap 'rm -rf "$tmp"' EXIT

# 1. Broker phải trắng: không queue, chỉ exchange mặc định.
mgmt "$MGMT/api/queues/%2F" > "$tmp/q0.json"
mgmt "$MGMT/api/exchanges/%2F" > "$tmp/e0.json"
python3 - "$tmp/q0.json" "$tmp/e0.json" <<'PY' || { log "broker không trắng (vhost / còn queue hay exchange tự khai)"; exit 1; }
import json, sys
q = json.load(open(sys.argv[1]))
e = [x for x in json.load(open(sys.argv[2])) if x["name"] and not x["name"].startswith("amq.")]
sys.exit(1 if q or e else 0)
PY
trap don_dep EXIT

# 2. Khởi động Nest (env tối thiểu; MinIO/ES cố ý chết).
log "khởi động Nest $COMMIT (log: $tmp/nest.log)"
(
  cd "$NEST_BACKEND"
  exec env -i PATH="$PATH" HOME="$HOME" NODE_ENV=production PORT="$CONG_NEST" \
    DATABASE_URL="$NEST_DB_URL" DIRECT_URL="$NEST_DB_URL" \
    REDIS_HOST="${REDIS_HOST:-127.0.0.1}" RABBITMQ_URI="$AMQP_URI" \
    MINIO_ENDPOINT=127.0.0.1 MINIO_PORT=9 MINIO_ACCESS_KEY=x MINIO_SECRET_KEY=y MINIO_BUCKET=flashsale \
    JWT_SECRET=p-chup-topology JWT_REFRESH_SECRET=p-chup-topology-refresh \
    ELASTICSEARCH_NODE=http://127.0.0.1:9 \
    node dist/main.js
) > "$tmp/nest.log" 2>&1 &
nest_pid=$!

# 3. Chờ khởi động xong rồi chờ topology đứng yên (3 lần đọc liền nhau như
# nhau, có consumer).
for i in $(seq 1 90); do
  grep -q 'Nest application successfully started' "$tmp/nest.log" && break
  kill -0 "$nest_pid" 2>/dev/null || { log "Nest thoát sớm:"; tail -50 "$tmp/nest.log" >&2; exit 1; }
  [ "$i" = 90 ] && { log "Nest không khởi động sau 90 s"; tail -50 "$tmp/nest.log" >&2; exit 1; }
  sleep 1
done
truoc="" ; giong=0
for i in $(seq 1 60); do
  dem=$(mgmt "$MGMT/api/overview" | python3 -c 'import json,sys
t=json.load(sys.stdin)["object_totals"]; print(t["queues"], t["exchanges"], t["consumers"])')
  nb=$(mgmt "$MGMT/api/bindings/%2F" | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))')
  hien="$dem $nb"
  if [ "$hien" = "$truoc" ] && [ "$(echo "$dem" | cut -d' ' -f3)" != 0 ]; then
    giong=$((giong + 1)); [ "$giong" -ge 3 ] && break
  else
    giong=0
  fi
  truoc=$hien
  [ "$i" = 60 ] && { log "topology không đứng yên sau 60 s ($hien)"; exit 1; }
  sleep 1
done
log "topology đứng yên: queues exchanges consumers bindings = $hien"

mgmt "$MGMT/api/exchanges/%2F" > "$tmp/exchanges.json"
mgmt "$MGMT/api/queues/%2F" > "$tmp/queues.json"
mgmt "$MGMT/api/bindings/%2F" > "$tmp/bindings.json"
mgmt "$MGMT/api/overview" > "$tmp/overview.json"

# 4. Một message outbox thật của Nest.
mgmt -X PUT "$MGMT/api/queues/%2F/p-chup.thuoc-tinh.q" -d '{"durable":false,"auto_delete":false}' >/dev/null
mgmt -X POST "$MGMT/api/bindings/%2F/e/search.events/q/p-chup.thuoc-tinh.q" -d '{"routing_key":"p-chup.thuoc-tinh"}' >/dev/null
psql -v ON_ERROR_STOP=1 -q "$NEST_DB_URL" -c "INSERT INTO platform.outbox_events
  (id, aggregate_type, aggregate_id, event_type, payload)
  VALUES (990001, 'SearchSync', 'p-chup-aggregate', 'p-chup.thuoc-tinh',
          '{\"n\": 12345678901234567, \"p\": \"100.0000\", \"s\": \"ă\", \"x\": [1.50, null, true]}')"
for i in $(seq 1 30); do
  mgmt -X POST "$MGMT/api/queues/%2F/p-chup.thuoc-tinh.q/get" \
    -d '{"count":1,"ackmode":"ack_requeue_false","encoding":"auto"}' > "$tmp/msg.json"
  python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1])) else 1)' "$tmp/msg.json" && break
  [ "$i" = 30 ] && { log "không nhận được message outbox sau 30 s"; tail -50 "$tmp/nest.log" >&2; exit 1; }
  sleep 1
done

# 5. Lọc trường cấu hình, sắp, in.
python3 - "$tmp" "$COMMIT" <<'PY'
import json, sys
d, commit = sys.argv[1], sys.argv[2]
ld = lambda f: json.load(open(f"{d}/{f}.json"))
ex = sorted(
    ({k: e[k] for k in ("name", "type", "durable", "auto_delete", "internal", "arguments")}
     for e in ld("exchanges") if e["name"] and not e["name"].startswith("amq.")),
    key=lambda e: e["name"])
qs = sorted(
    ({k: q[k] for k in ("name", "durable", "auto_delete", "exclusive", "arguments")} for q in ld("queues")),
    key=lambda q: q["name"])
bs = sorted(
    ({k: b[k] for k in ("source", "destination", "destination_type", "routing_key", "arguments")}
     for b in ld("bindings") if b["source"]),
    key=lambda b: (b["source"], b["destination"], b["destination_type"], b["routing_key"]))
m = ld("msg")[0]
props = dict(m["properties"])
if "timestamp" in props:
    props["timestamp"] = "<có>"
# OpenTelemetry của Nest gắn traceparent (giá trị ngẫu nhiên mỗi lần) kể cả
# khi không export; Go không có OTel (ID-040, ruling R-5) — test bỏ qua khoá
# này, fixture chỉ ghi là có.
hd = dict(props.get("headers") or {})
for k in ("traceparent", "tracestate"):
    if k in hd:
        hd[k] = "<trace: bỏ qua, ID-040>"
if "headers" in props:
    props["headers"] = hd
out = {
    "nguon": {
        "nest": commit,
        "chup_bang": "scripts/probe/p-chup-topology.sh",
        "rabbitmq_luc_chup": ld("overview")["rabbitmq_version"],
        "ghi_chu": "chỉ trường cấu hình; timestamp và traceparent của message chỉ ghi có/không",
    },
    "exchanges": ex,
    "queues": qs,
    "bindings": bs,
    "tin_nhan_outbox": {
        "exchange": m["exchange"],
        "routing_key": m["routing_key"],
        "payload": m["payload"],
        "payload_encoding": m["payload_encoding"],
        "properties": props,
    },
}
print(json.dumps(out, indent=2, sort_keys=True, ensure_ascii=False))
PY
log "xong"

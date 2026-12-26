#!/usr/bin/env bash
# scripts/do-tai-listing.sh — đo tải trước khi shadow route listing
# GET /api/v1/products (spec SP1 §12.B "Đo tải trước khi shadow", spec gốc
# §7.1 điều kiện 2). Ba bước: nền (chỉ NestJS) → shadow → bậc thang 2/5/10 rps
# chỉ request nặng (trafficgen -chi-nang), mỗi bậc 60 giây.
#
#   scripts/do-tai-listing.sh do <thư-mục> <bước> <pid-go-api|-> -- <lệnh> [đối số…]
#     Chạy <lệnh> (thường là trafficgen) và lấy mẫu mỗi giây trong lúc nó
#     chạy, cộng DO_TAI_DEM giây trước và sau. Ghi:
#       <thư-mục>/<bước>.tsv  một dòng mỗi mẫu (cột ở dưới);
#       <thư-mục>/<bước>.out  stdout + stderr của <lệnh> (vẫn in ra màn hình);
#       <thư-mục>/<bước>.moc  mốc UTC bắt đầu/kết thúc của <lệnh>, exit của nó.
#     Exit bằng exit của <lệnh>; 2 khi sai tham số; 1 khi không đọc được
#     SHOW POOLS hay pg_stat_database (khi đó <lệnh> không chạy).
#   scripts/do-tai-listing.sh tom-tat <thư-mục> <bước> [<bước-nền>]
#     In đỉnh và trung bình từng chỉ số, chỉ tính các mẫu trong khoảng mốc của
#     <lệnh>; số của trafficgen (status, p50/p95/p99); rồi so với ngưỡng bật
#     `sample` nguyên văn spec §12.B. p95 so với p95 của <bước-nền>. In số mẫu
#     NA của từng nguồn trong khoảng đó; ngưỡng chưa chạm mà nguồn của nó có
#     mẫu NA là "không đo đủ", không phải "không". Khoảng lệnh T giây có ít
#     hơn 90 % × T mẫu (vòng lấy mẫu lỡ giây: một lần đọc chậm mà không lỗi
#     không để lại mẫu NA nào) thì mọi ngưỡng đo bằng mẫu chưa chạm cũng là
#     "không đo đủ"; p95 do trafficgen đo nên không bị ảnh hưởng. Exit 0:
#     không chạm ngưỡng nào; 3: chạm ít nhất một ngưỡng; 2: sai tham số, thiếu
#     file, hoặc thiếu số đo để kết luận (kể cả "không đo đủ").
#
# Cột của .tsv:
#   t_ms        epoch, mili giây, bước 10 ms. Đồng hồ hệ thống chỉ đọc một lần
#               lúc đầu, sau đó đếm theo /proc/uptime (xem bay_gio);
#   cl_active, cl_waiting, sv_active, sv_idle, maxwait_us
#               SHOW POOLS của PgBouncer, cộng mọi dòng của database PG_DB;
#               maxwait_us = max của maxwait·10⁶ + maxwait_us;
#   xact, wait_us
#               SHOW STATS (luỹ kế): total_xact_count, total_wait_time — thời
#               gian client chờ server, bắt cả lúc chờ lọt giữa hai mẫu;
#   temp_bytes, temp_files
#               pg_stat_database của PG_DB (luỹ kế);
#   pg_cpu_pct  CPUPerc của `docker stats --no-stream` cho container Postgres
#               (100 = một core): CPU trung bình của khoảng một giây mà
#               docker stats tự đo, bắt đầu ngay sau t_ms;
#   rss_kb      VmRSS của pid Go api; "-" khi bước không có pid.
# Không đọc được thì "NA". Mỗi lần đọc SHOW POOLS/SHOW STATS hay
# pg_stat_database có hạn 5 giây (DOC_HAN): quá hạn thì mẫu đó NA ở mọi cột
# của nguồn, và vòng lấy mẫu không treo theo docker exec.
#
# CHỈ ĐỌC. SHOW POOLS/SHOW STATS trên console admin của PgBouncer: user và mật
# khẩu lấy từ DATABASE_URL (URL của PgBouncer), mật khẩu đi vào container qua
# biến môi trường, không qua dòng lệnh, không in ra. Một SELECT
# pg_stat_database trong giao dịch READ ONLY có SET LOCAL statement_timeout.
# docker stats --no-stream. /proc/<pid>/status. Không khởi động hay dừng
# container, không ghi DB.
#
# Biến môi trường: DATABASE_URL (bắt buộc cho lệnh do; nạp .env),
# PGBOUNCER_CONTAINER (flashsale_pgbouncer), PGBOUNCER_PORT (6432, cổng trong
# container), PG_CONTAINER (flashsale_postgres), PG_USER (root), PG_DB
# (flashsale), DO_TAI_DEM (3 giây), DO_TAI_KEO_DAI (5: số mẫu liên tiếp để một
# lần vượt ngưỡng CPU hay file tạm được gọi là "kéo dài").
set -euo pipefail

PGBOUNCER_CONTAINER=${PGBOUNCER_CONTAINER:-flashsale_pgbouncer}
PGBOUNCER_PORT=${PGBOUNCER_PORT:-6432}
PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}
DO_TAI_DEM=${DO_TAI_DEM:-3}
# DOC_HAN: hạn (giây) của một lần đọc pools/tam_bytes. Vòng lấy mẫu gọi hai
# hàm này nối tiếp nhau (cpu chạy nền), nên một lần docker exec treo không có
# hạn sẽ làm lỡ mọi giây sau nó mà không để lại mẫu NA nào. -k 1: docker CLI
# không thoát khi nhận TERM thì KILL sau 1 giây.
DOC_HAN=5

COT=$'t_ms\tcl_active\tcl_waiting\tsv_active\tsv_idle\tmaxwait_us\txact\twait_us\ttemp_bytes\ttemp_files\tpg_cpu_pct\trss_kb'

cach_dung() {
  cat >&2 <<'EOF'
cách dùng:
  scripts/do-tai-listing.sh do <thư-mục> <bước> <pid-go-api|-> -- <lệnh> [đối số…]
  scripts/do-tai-listing.sh tom-tat <thư-mục> <bước> [<bước-nền>]
EOF
  exit 2
}

# loi <exit> <thông báo…>
loi() {
  local ma=$1
  shift
  echo "do-tai: $*" >&2
  exit "$ma"
}

# pools: một dòng "cl_active cl_waiting sv_active sv_idle maxwait_us xact
# wait_us" (cách nhau bằng tab). Cột tìm theo TÊN ở dòng tiêu đề của từng bảng,
# không theo vị trí: thứ tự cột đổi giữa các bản PgBouncer. Quá DOC_HAN giây
# thì NA.
pools() {
  local ra
  if ra=$(timeout -k 1 "$DOC_HAN" docker exec -e PGPASSWORD "$PGBOUNCER_CONTAINER" psql -X -q -A -F '|' -P footer=off \
      -h 127.0.0.1 -p "$PGBOUNCER_PORT" -U "$PGB_USER" -d pgbouncer -c 'SHOW POOLS' -c 'SHOW STATS' 2>/dev/null); then
    awk -F'|' -v db="$PG_DB" '
      $1 == "database" {
        bang++
        split("", c)
        for (i = 1; i <= NF; i++) c[$i] = i
        if (bang == 1) ok = ("cl_active" in c) && ("cl_waiting" in c) && ("sv_active" in c) && ("sv_idle" in c) &&
                            ("maxwait" in c) && ("maxwait_us" in c)
        else ok = (bang == 2) && ("total_xact_count" in c) && ("total_wait_time" in c)
        next
      }
      ok && bang == 1 && $c["database"] == db {
        np++; ca += $c["cl_active"]; cw += $c["cl_waiting"]; sa += $c["sv_active"]; si += $c["sv_idle"]
        w = $c["maxwait"] * 1000000 + $c["maxwait_us"]
        if (w > mw) mw = w
      }
      ok && bang == 2 && $c["database"] == db { ns++; xa += $c["total_xact_count"]; wt += $c["total_wait_time"] }
      END {
        if (np && ns) printf "%.0f\t%.0f\t%.0f\t%.0f\t%.0f\t%.0f\t%.0f\n", ca, cw, sa, si, mw, xa, wt
        else print "NA\tNA\tNA\tNA\tNA\tNA\tNA"
      }' <<<"$ra"
  else
    printf 'NA\tNA\tNA\tNA\tNA\tNA\tNA\n'
  fi
}

# tam_bytes: "temp_bytes temp_files" (tab) của PG_DB, hoặc NA (kể cả khi quá
# DOC_HAN giây).
tam_bytes() {
  local ra
  if ra=$(timeout -k 1 "$DOC_HAN" docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' "$PG_CONTAINER" \
      psql -X -q -At -F '|' -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DB" 2>/dev/null <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout = '2s';
SELECT temp_bytes, temp_files FROM pg_stat_database WHERE datname = current_database();
COMMIT;
SQL
  ) && [[ $ra =~ ^[0-9]+\|[0-9]+$ ]]; then
    printf '%s\t%s\n' "${ra%|*}" "${ra#*|}"
  else
    printf 'NA\tNA\n'
  fi
}

# cpu <file>: ghi CPUPerc (bỏ dấu %) của container Postgres vào <file>, qua
# file tạm rồi đổi tên: <file> có mặt nghĩa là lần gọi đã xong. docker stats
# --no-stream mất 1–2 giây (nó chờ daemon lấy hai mẫu cách nhau một giây), lâu
# hơn nhịp lấy mẫu, nên lay_mau chạy mỗi lần gọi ở nền và các lần gọi chồng
# lên nhau.
cpu() {
  timeout 10 docker stats --no-stream --format '{{.CPUPerc}}' "$PG_CONTAINER" 2>/dev/null | head -n 1 |
    tr -d '%' >"$1.tam" || true
  mv "$1.tam" "$1"
}

# rss <pid|->: VmRSS (kB) của pid, "-" khi không có pid, NA khi không đọc được.
rss() {
  local v
  [ "$1" = "-" ] && { echo "-"; return; }
  v=$(awk '/^VmRSS:/ { print $2 }' "/proc/$1/status" 2>/dev/null) || v=NA
  [[ $v =~ ^[0-9]+$ ]] || v=NA
  echo "$v"
}

# bay_gio: đặt GIO_MS = epoch mili giây. Đồng hồ hệ thống có thể bị chỉnh giữa
# chừng (NTP, máy ảo CI), làm vòng lấy mẫu ngủ sai nhịp và mẫu rơi ra ngoài mốc.
# Nên chỉ hỏi `date` lần đầu để lấy GOC_MS; từ đó đếm theo /proc/uptime, đồng hồ
# không bao giờ bị chỉnh. Gọi lần đầu trước khi tách tiến trình con, để vòng lấy
# mẫu và mốc của lệnh dùng chung một gốc.
GOC_MS=
GIO_MS=
bay_gio() {
  local up
  read -r up _ </proc/uptime
  up=$((10#${up/./} * 10))
  [ -n "$GOC_MS" ] || GOC_MS=$(($(date +%s%3N) - up))
  GIO_MS=$((GOC_MS + up))
}

# lay_mau <tsv> <pid|-> <file-dừng> <thư-mục-tạm>: mỗi giây một mẫu, tới khi
# <file-dừng> xuất hiện. Mẫu k được ghi vào <tsv> khi CPU của nó đã về, đúng
# thứ tự k; có file dừng thì không lấy mẫu mới, ghi nốt các mẫu còn chờ rồi
# thoát.
lay_mau() {
  local tsv=$1 pid=$2 dung=$3 tam=$4 k=0 ra=1 t0=0 con c
  printf '%s\n' "$COT" >"$tsv"
  while :; do
    if [ ! -e "$dung" ]; then
      bay_gio
      t0=$GIO_MS
      k=$((k + 1))
      cpu "$tam/cpu.$k" &
      printf '%s\t%s\t%s' "$t0" "$(pools)" "$(tam_bytes)" >"$tam/mau.$k"
      rss "$pid" >"$tam/rss.$k"
    fi
    while [ "$ra" -le "$k" ] && [ -e "$tam/cpu.$ra" ]; do
      c=$(cat "$tam/cpu.$ra")
      [[ $c =~ ^[0-9]+(\.[0-9]+)?$ ]] || c=NA
      printf '%s\t%s\t%s\n' "$(cat "$tam/mau.$ra")" "$c" "$(cat "$tam/rss.$ra")" >>"$tsv"
      rm -f "$tam/cpu.$ra" "$tam/mau.$ra" "$tam/rss.$ra"
      ra=$((ra + 1))
    done
    if [ -e "$dung" ]; then
      [ "$ra" -gt "$k" ] && break
      sleep 0.2
    else
      bay_gio
      con=$((t0 + 1000 - GIO_MS))
      if [ "$con" -gt 0 ]; then
        sleep "$(printf '%d.%03d' $((con / 1000)) $((con % 1000)))"
      fi
    fi
  done
  wait
}

MAU_PID=
DUNG=
TAM=
# dung_lay_mau: báo vòng lấy mẫu dừng (nó xong nốt mẫu đang lấy) rồi dọn thư
# mục tạm. Chạy cả khi script thoát giữa chừng (trap EXIT).
dung_lay_mau() {
  if [ -n "$MAU_PID" ]; then
    touch "$DUNG"
    wait "$MAU_PID" 2>/dev/null || true
    MAU_PID=
  fi
  if [ -n "$TAM" ]; then
    rm -f "$TAM/dung"
    rmdir "$TAM" 2>/dev/null || true
    TAM=
  fi
}

cmd_do() {
  [ $# -ge 5 ] && [ "$4" = "--" ] || cach_dung
  local dir=$1 buoc=$2 pid=$3 bd_ms kt_ms bd kt ma so
  shift 4
  [[ $buoc =~ ^[A-Za-z0-9._-]+$ ]] || loi 2 "tên bước '$buoc' chỉ được gồm chữ, số, '.', '_', '-'"
  if [ "$pid" != "-" ]; then
    [[ $pid =~ ^[0-9]+$ ]] && [ -r "/proc/$pid/status" ] ||
      loi 2 "pid Go api '$pid' không tồn tại (bước không có Go thì truyền '-')"
  fi
  [[ $DO_TAI_DEM =~ ^[0-9]+$ ]] || loi 2 "DO_TAI_DEM='$DO_TAI_DEM' phải là số giây nguyên"
  [ -n "${DATABASE_URL:-}" ] || loi 2 "thiếu DATABASE_URL (URL của PgBouncer; nạp .env: set -a && . ./.env && set +a)"
  PGB_USER=$(python3 -c 'import os, urllib.parse as u; print(u.unquote(u.urlsplit(os.environ["DATABASE_URL"]).username or ""))')
  PGPASSWORD=$(python3 -c 'import os, urllib.parse as u; print(u.unquote(u.urlsplit(os.environ["DATABASE_URL"]).password or ""))')
  export PGPASSWORD
  [ -n "$PGB_USER" ] || loi 2 "DATABASE_URL không có user"

  # Thử hai nguồn số đo trước: không đọc được thì không bắn request nào.
  [[ $(pools) != NA* ]] ||
    loi 1 "không đọc được SHOW POOLS/SHOW STATS qua console admin $PGBOUNCER_CONTAINER:$PGBOUNCER_PORT"
  [[ $(tam_bytes) != NA* ]] || loi 1 "không đọc được pg_stat_database qua $PG_CONTAINER"

  mkdir -p "$dir"
  TAM=$(mktemp -d)
  DUNG=$TAM/dung
  trap dung_lay_mau EXIT
  bay_gio
  lay_mau "$dir/$buoc.tsv" "$pid" "$DUNG" "$TAM" &
  MAU_PID=$!
  sleep "$DO_TAI_DEM"

  bay_gio
  bd_ms=$GIO_MS
  set +e
  "$@" 2>&1 | tee "$dir/$buoc.out"
  ma=${PIPESTATUS[0]}
  set -e
  bay_gio
  kt_ms=$GIO_MS
  bd=$(date -u -d "@$((bd_ms / 1000))" +%Y-%m-%dT%H:%M:%SZ)
  kt=$(date -u -d "@$((kt_ms / 1000))" +%Y-%m-%dT%H:%M:%SZ)
  printf 'bat_dau\t%s\t%s\nket_thuc\t%s\t%s\nexit\t%s\n' "$bd" "$bd_ms" "$kt" "$kt_ms" "$ma" >"$dir/$buoc.moc"

  sleep "$DO_TAI_DEM"
  dung_lay_mau
  trap - EXIT
  so=$(($(wc -l <"$dir/$buoc.tsv") - 1))
  echo "do-tai: bước $buoc: lệnh exit $ma, $bd → $kt; $so mẫu ($buoc.tsv)"
  exit "$ma"
}

cmd_tom_tat() {
  [ $# -eq 2 ] || [ $# -eq 3 ] || cach_dung
  python3 - "$@" <<'PY'
import os
import re
import sys

COT = ["t_ms", "cl_active", "cl_waiting", "sv_active", "sv_idle", "maxwait_us", "xact", "wait_us",
       "temp_bytes", "temp_files", "pg_cpu_pct", "rss_kb"]
# MB theo SI (10⁶ byte): 512 MB và 200 MB/s nhỏ hơn 512 MiB và 200 MiB/s,
# nên ngưỡng chặt hơn cách hiểu theo MiB.
MB = 1_000_000


def loi(s):
    print("do-tai: " + s, file=sys.stderr)
    sys.exit(2)


thu_muc, buoc = sys.argv[1], sys.argv[2]
nen = sys.argv[3] if len(sys.argv) > 3 else None
kd = os.environ.get("DO_TAI_KEO_DAI", "5")
if not re.fullmatch(r"[1-9][0-9]*", kd):
    loi(f"DO_TAI_KEO_DAI={kd!r} phải là số nguyên dương (số mẫu liên tiếp)")
KEO_DAI = int(kd)


def doc(b, duoi):
    p = os.path.join(thu_muc, f"{b}.{duoi}")
    try:
        with open(p, encoding="utf-8") as f:
            return f.read()
    except OSError:
        loi(f"thiếu {p}: chạy 'scripts/do-tai-listing.sh do' cho bước {b} trước")


def moc(b):
    m = {}
    for d in doc(b, "moc").splitlines():
        f = d.split("\t")
        m[f[0]] = f[1:]
    try:
        return m["bat_dau"][0], int(m["bat_dau"][1]), m["ket_thuc"][0], int(m["ket_thuc"][1]), int(m["exit"][0])
    except (KeyError, IndexError, ValueError):
        loi(f"{b}.moc hỏng")


RE_TRE = re.compile(r"^trafficgen: độ trễ 2xx p50 ([0-9.]+) ms, p95 ([0-9.]+) ms, p99 ([0-9.]+) ms "
                    r"\((\d+) response\)$", re.M)


def phan_muoi(s):
    return round(float(s) * 10)


# Mẫu.
dong = doc(buoc, "tsv").splitlines()
if not dong or dong[0].split("\t") != COT:
    loi(f"{buoc}.tsv: dòng đầu phải là tên cột {' '.join(COT)}")
mau, khong_pid = [], True
for so, d in enumerate(dong[1:], 2):
    f = d.split("\t")
    if len(f) != len(COT):
        loi(f"{buoc}.tsv dòng {so}: {len(f)} cột, muốn {len(COT)}")
    m = {}
    for k, v in zip(COT, f):
        if v in ("NA", "-"):
            m[k] = None
            continue
        try:
            m[k] = float(v)
        except ValueError:
            loi(f"{buoc}.tsv dòng {so}: cột {k} = {v!r} không phải số")
    if m["t_ms"] is None:
        loi(f"{buoc}.tsv dòng {so}: thiếu t_ms")
    khong_pid = khong_pid and f[-1] == "-"
    mau.append(m)

bd, bd_ms, kt, kt_ms, ma = moc(buoc)
w = [i for i, m in enumerate(mau) if bd_ms <= m["t_ms"] <= kt_ms]
if not w:
    loi(f"{buoc}.tsv: không có mẫu nào trong khoảng lệnh chạy {bd} → {kt}")
# Thiếu mẫu: vòng lấy mẫu chạy mỗi giây một mẫu, nhưng một lần đọc chậm (dưới
# DOC_HAN, nên không NA) làm lỡ các giây sau nó mà không để lại dấu vết nào.
# Khoảng lệnh T giây có ít hơn 90 % × T mẫu thì coi như không đo đủ. Biên 90 %:
# bốn bước đo thật của lát 1c.2 (2026-09-28) có 99,4–100,3 % (62 mẫu cho 62,4 s
# … 127 mẫu cho 127,7 s), còn một mẫu mà cả hai lần đọc chậm gần hết hạn (gần
# 5 + 5 giây) trong bước 60 giây đã lỡ khoảng 9 giây, 15 %. So bằng số nguyên:
# len(w) < 0,9 × (kt_ms − bd_ms) / 1000.
THIEU_GIAY = len(w) * 10_000 < (kt_ms - bd_ms) * 9


def gia_tri(k):
    return [mau[i][k] for i in w if mau[i][k] is not None]


def dinh(k):
    v = gia_tri(k)
    return max(v) if v else None


def tb(k):
    v = gia_tri(k)
    return sum(v) / len(v) if v else None


def tang(k):
    # Cột luỹ kế: tăng từ mẫu ngay trước khoảng (nếu có) tới mẫu cuối khoảng.
    idx = ([w[0] - 1] if w[0] > 0 else []) + w
    v = [mau[i][k] for i in idx if mau[i][k] is not None]
    return v[-1] - v[0] if len(v) >= 2 else None


def toc(k):
    # Đơn vị/giây giữa hai mẫu liền nhau mà mẫu sau nằm trong khoảng.
    r = []
    for i in w:
        if i == 0:
            continue
        a, b = mau[i - 1], mau[i]
        dt = (b["t_ms"] - a["t_ms"]) / 1000
        r.append((b[k] - a[k]) / dt if a[k] is not None and b[k] is not None and dt > 0 else None)
    return r


def dai_nhat(ds, dk):
    tot = cur = 0
    for x in ds:
        cur = cur + 1 if x is not None and dk(x) else 0
        tot = max(tot, cur)
    return tot


def so(x, dang):
    return "?" if x is None else format(x, dang)


print(f"bước {buoc}: {len(w)} mẫu trong lúc lệnh chạy {bd} → {kt} ({(kt_ms - bd_ms) / 1000:.1f} s), lệnh exit {ma}")

# Cột của từng nguồn số đo: một lần đọc hỏng thì cả nguồn ra NA ở mẫu đó.
NGUON = {
    "pools": ["cl_active", "cl_waiting", "sv_active", "sv_idle", "maxwait_us", "xact", "wait_us"],
    "tam": ["temp_bytes", "temp_files"],
    "cpu": ["pg_cpu_pct"],
    "rss": ["rss_kb"],
}


def mau_na(*nguon):
    # Số mẫu trong khoảng lệnh mà một cột bất kỳ của các nguồn này là NA.
    cot = [k for n in nguon for k in NGUON[n]]
    return sum(1 for i in w if any(mau[i][k] is None for k in cot))


na_pool, na_tam, na_cpu, na_rss = mau_na("pools"), mau_na("tam"), mau_na("cpu"), mau_na("rss")
print(f"mẫu NA trong khoảng lệnh: SHOW POOLS/STATS {na_pool}, temp_bytes {na_tam}, CPU {na_cpu}, "
      + ("RSS không đo (bước không có pid Go)" if khong_pid else f"RSS {na_rss}"))
if THIEU_GIAY:
    print(f"thiếu mẫu: {len(w)} mẫu cho {(kt_ms - bd_ms) / 1000:.1f} s lệnh chạy, dưới 90 % số giây "
          f"({(kt_ms - bd_ms) * 9 / 10_000:.1f}): vòng lấy mẫu bị treo hay chậm, giây thiếu mẫu có thể là giây đỉnh")

out = doc(buoc, "out")
tg = re.search(r"^trafficgen: kịch bản .*, (\d+) request, (\d+) lỗi transport$", out, re.M)
st = re.findall(r"^  (\d{3}): (\d+)$", out, re.M)
tre = RE_TRE.search(out)
if tg:
    dong_tg = (f"trafficgen: {tg[1]} request, {tg[2]} lỗi transport; status "
               + (", ".join(f"{a}: {b}" for a, b in st) or "không có"))
else:
    dong_tg = "trafficgen: không thấy dòng tổng kết"
if tre:
    dong_tg += f"; 2xx p50 {tre[1]} ms, p95 {tre[2]} ms, p99 {tre[3]} ms ({tre[4]} response)"
print(dong_tg)

cw, mw, sa = dinh("cl_waiting"), dinh("maxwait_us"), dinh("sv_active")
co_pool = None not in (cw, mw, sa)
if co_pool:
    print(f"pgbouncer: cl_active đỉnh {so(dinh('cl_active'), '.0f')}, TB {so(tb('cl_active'), '.1f')}; "
          f"cl_waiting đỉnh {cw:.0f}, TB {so(tb('cl_waiting'), '.2f')}; maxwait đỉnh {mw / 1e6:.6f} s; "
          f"sv_active đỉnh {sa:.0f}, TB {so(tb('sv_active'), '.1f')}; sv_idle đỉnh {so(dinh('sv_idle'), '.0f')}")
    xa, cho = tang("xact"), tang("wait_us")
    print(f"pgbouncer (SHOW STATS): {so(xa, '.0f')} transaction, client chờ server tổng "
          f"{so(None if cho is None else cho / 1000, '.1f')} ms")
else:
    print("pgbouncer: không có mẫu SHOW POOLS nào đọc được")

cpu_d, cpu_tb = dinh("pg_cpu_pct"), tb("pg_cpu_pct")
toc_tam = toc("temp_bytes")
tam_d = max((x for x in toc_tam if x is not None), default=None)
tam_tong = tang("temp_bytes")
print(f"postgres: CPU đỉnh {so(None if cpu_d is None else cpu_d / 100, '.2f')} core, "
      f"TB {so(None if cpu_tb is None else cpu_tb / 100, '.2f')} core; "
      f"file tạm +{so(None if tam_tong is None else tam_tong / MB, '.1f')} MB, "
      f"đỉnh {so(None if tam_d is None else tam_d / MB, '.1f')} MB/s")

rss_d = dinh("rss_kb")
if khong_pid:
    print("go api: không đo RSS (bước không có pid Go)")
else:
    print(f"go api: RSS đỉnh {so(None if rss_d is None else rss_d * 1024 / MB, '.1f')} MB, "
          f"TB {so(None if tb('rss_kb') is None else tb('rss_kb') * 1024 / MB, '.1f')} MB")

# Ngưỡng bật sample, nguyên văn spec §12.B. Trạng thái: True = CHẠM, False =
# không, "na" = không áp dụng, None = không đo được (không mẫu nào), "thieu" =
# chưa chạm trên các mẫu đo được nhưng nguồn của ngưỡng có mẫu NA trong khoảng
# lệnh, hoặc ngưỡng đo bằng mẫu (mau) mà khoảng lệnh thiếu mẫu (THIEU_GIAY):
# đỉnh có thể rơi đúng vào mẫu NA hay giây bị lỡ (nguồn hay hỏng hay chậm nhất
# lúc tải đỉnh), nên không được kết luận "không". Đã chạm trên các mẫu đo được
# thì vẫn là CHẠM.
kq = []


def xet(nhan, tt, ct, na=0, mau=True):
    ly_do = []
    if na:
        ly_do.append(f"{na} mẫu NA")
    if mau and THIEU_GIAY:
        ly_do.append(f"thiếu giây ({len(w)} mẫu/{(kt_ms - bd_ms) / 1000:.1f} s)")
    if tt is False and ly_do:
        tt = "thieu"
    kq.append((nhan, tt, ct, ", ".join(ly_do)))


if co_pool:
    xet("cl_waiting > 0 hoặc maxwait ≥ 1 s", cw > 0 or mw >= 1_000_000,
        f"cl_waiting đỉnh {cw:.0f}, maxwait đỉnh {mw / 1e6:.6f} s", na_pool)
    xet("đỉnh sv_active ≥ 10/20", sa >= 10, f"đỉnh {sa:.0f}", na_pool)
else:
    xet("cl_waiting > 0 hoặc maxwait ≥ 1 s", None, "không có mẫu SHOW POOLS")
    xet("đỉnh sv_active ≥ 10/20", None, "không có mẫu SHOW POOLS")

# p95 lấy từ dòng độ trễ của trafficgen (mọi response 2xx), không từ vòng lấy
# mẫu: thiếu mẫu không làm nó thiếu số đo.
if nen is None:
    xet("p95 Nest ≥ 1,2× nền", "na", "không có bước nền để so", mau=False)
else:
    tre_nen = RE_TRE.search(doc(nen, "out"))
    if not tre or not tre_nen:
        xet("p95 Nest ≥ 1,2× nền", None, "thiếu dòng độ trễ 2xx của trafficgen", mau=False)
    else:
        a, b = phan_muoi(tre[2]), phan_muoi(tre_nen[2])
        xet("p95 Nest ≥ 1,2× nền", a * 10 >= b * 12,
            f"p95 {tre[2]} ms / {tre_nen[2]} ms của bước {nen} = {a / b if b else float('inf'):.3f}×", mau=False)

if khong_pid:
    xet("RSS Go ≥ 512 MB", "na", "bước không có Go api")
elif rss_d is None:
    xet("RSS Go ≥ 512 MB", None, "không đọc được VmRSS")
else:
    xet("RSS Go ≥ 512 MB", rss_d * 1024 >= 512 * MB, f"đỉnh {rss_d * 1024 / MB:.3f} MB", na_rss)

if cpu_d is None or tam_d is None:
    xet("Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài", None, "thiếu mẫu CPU hoặc temp_bytes")
else:
    k_cpu = dai_nhat([mau[i]["pg_cpu_pct"] for i in w], lambda x: x > 200)
    k_tam = dai_nhat(toc_tam, lambda x: x > 200 * MB)
    xet("Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài", k_cpu >= KEO_DAI or k_tam >= KEO_DAI,
        f"dài nhất {k_cpu} mẫu liên tiếp > 2 core, {k_tam} khoảng liên tiếp > 200 MB/s; "
        f"kéo dài = ≥ {KEO_DAI}", mau_na("cpu", "tam"))

print("ngưỡng bật sample (spec §12.B):")
ten = {True: "CHẠM", False: "không", "na": "không áp dụng", None: "KHÔNG ĐO ĐƯỢC"}
for nhan, tt, ct, ly_do in kq:
    nhan_tt = f"không đo đủ: {ly_do}" if tt == "thieu" else ten[tt]
    print(f"  {nhan}: {nhan_tt} ({ct})")
cham = [n for n, tt, _, _ in kq if tt is True]
thieu = [n for n, tt, _, _ in kq if tt is None or tt == "thieu"]
if cham:
    print(f"kết luận: CHẠM {len(cham)} ngưỡng — {'; '.join(cham)}")
    sys.exit(3)
if thieu:
    print(f"kết luận: chưa kết luận được — thiếu số đo cho: {'; '.join(thieu)}")
    sys.exit(2)
print("kết luận: không chạm ngưỡng nào")
PY
}

case "${1:-}" in
  do)
    shift
    cmd_do "$@"
    ;;
  tom-tat)
    shift
    cmd_tom_tat "$@"
    ;;
  *) cach_dung ;;
esac

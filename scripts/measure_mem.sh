#!/usr/bin/env bash
# portal 资源占用测量
#
# 统一内存口径:
#   RSS  —— 进程驻留物理内存(含共享页,会高估独占量)
#   PSS  —— 按比例分摊共享页后的内存(系统总量核算用这个)
#   USS  —— 进程独占物理内存(真实开销)
#   Peak —— 运行期间 RSS 峰值(VmHWM)
#
# 用法:
#   scripts/measure_mem.sh <pid> [间隔秒数] [采样次数]
# 例:
#   scripts/measure_mem.sh 12345 5 12    # 每 5 秒采样,共 12 次(1 分钟)

set -uo pipefail

PID="${1:-}"
INTERVAL="${2:-5}"
COUNT="${3:-6}"

if [[ -z "$PID" ]]; then
  echo "用法: $0 <pid> [间隔秒] [次数]" >&2
  exit 2
fi
if [[ ! -r "/proc/$PID/status" ]]; then
  echo "错误: 进程 $PID 不存在或不可读" >&2
  exit 1
fi

# smaps_rollup 一次给出 RSS/PSS/USS,比逐条解析 smaps 快得多
has_rollup=0
[[ -r "/proc/$PID/smaps_rollup" ]] && has_rollup=1

printf "%-6s %9s %9s %9s %9s %9s\n" "时刻" "RSS(MB)" "PSS(MB)" "USS(MB)" "峰值" "堆(MB)"
printf "%s\n" "------------------------------------------------------------"

for ((i = 1; i <= COUNT; i++)); do
  if [[ ! -r "/proc/$PID/status" ]]; then
    echo "进程已退出" >&2
    exit 0
  fi

  rss=$(awk '/^VmRSS:/{printf "%.2f", $2/1024}' "/proc/$PID/status")
  peak=$(awk '/^VmHWM:/{printf "%.2f", $2/1024}' "/proc/$PID/status")

  if [[ $has_rollup -eq 1 ]]; then
    pss=$(awk '/^Pss:/{printf "%.2f", $2/1024}' "/proc/$PID/smaps_rollup")
    uss=$(awk '/^Private_Clean:|^Private_Dirty:/{s+=$2} END{printf "%.2f", s/1024}' "/proc/$PID/smaps_rollup")
    # 匿名脏页 ≈ Go 堆(代码页是 Private_Clean,可被内核回收)
    heap=$(awk '/^Private_Dirty:/{printf "%.2f", $2/1024}' "/proc/$PID/smaps_rollup")
  else
    pss="-"; uss="-"; heap="-"
  fi

  printf "%-6s %9s %9s %9s %9s %9s\n" "${i}" "$rss" "$pss" "$uss" "$peak" "$heap"

  [[ $i -lt $COUNT ]] && sleep "$INTERVAL"
done

echo
echo "口径说明:"
echo "  RSS  驻留物理内存(含共享页,会高估)"
echo "  PSS  按比例分摊共享页 —— 系统总量核算用这个"
echo "  USS  独占物理内存 —— 本进程真实开销"
echo "  峰值 VmHWM,运行期间 RSS 最大值"
echo "  堆   匿名脏页 ≈ Go 堆;Go 保留堆页待复用而非立刻还给 OS,"
echo "       所以 USS 不会随空闲下降 —— 这不是泄漏。"

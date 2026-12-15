#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p stats
lane() {
  local cores="$1" kind="$2"; shift 2
  export BENCH_CORES="$cores"
  for round in 1 2 3;do
    for n in "$@";do
      variants='v1 v2'
      if (( (round + n/8) % 2 == 0 ));then variants='v2 v1';fi
      for t in $variants;do
        file="stats/r-$round-$n-$kind-$t"
        if ! [ -s "$file" ];then
          for retry in 1 2 3; do
            if bash run.sh "$t" "$n" "$kind" > "$file.tmp" 2>&1 && grep -q "^STREAM $n " "$file.tmp" && [ "$(wc -l < "$file.tmp")" -ge 2 ];then
                mv "$file.tmp" "$file"
                break
            fi
            if [ "$retry" = 3 ];then tail "$file.tmp";exit 1;fi
          done
        fi
        sed "s/^/$round $t $kind $n /" "$file"
      done
    done
  done
}
lane 0-2 find 1200 5000 20000 >find.log & a=$!
lane 3-5 normal 496 1200 5000 20000 >normal.log & b=$!
lane 7,14,15 tabs 1200 >tabs.log & e=$!
bash wheels.sh >wheels.log & f=$!
bash go.sh >go.out & g=$!
for pid in "$a" "$b" "$e" "$f" "$g";do wait "$pid";done
cat find.log normal.log tabs.log >results.log
wc -l results.log wheels.log go.out

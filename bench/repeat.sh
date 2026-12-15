#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
sed 's/830,460,0,23/830,460,0,23;830,460,0,-23;830,460,0,23;830,460,0,-23/' frame.sh >wheels-frame.sh
export SPEC=chat=chat,bench-scroll,bench-scroll,bench-scroll,bench-scroll
for round in 1 2 3;do
 for n in 1200; do
   variants='v1 v2'
   if (( (round + n/8) %2==0 ));then variants='v2 v1';fi
   for t in $variants;do
    for retry in 1 2 3;do
       if taskset -c 10-13 xvfb-run -a -s '-screen 0 1680x1050x24' bash wheels-frame.sh "$t" "$n" >"repeat-wheel-$round-$n-$t" 2>&1 && [ "$(grep -c '^\[bench-scroll' "repeat-wheel-$round-$n-$t")" = 4 ];then break;fi
       if [ "$retry" = 3 ];then tail "repeat-wheel-$round-$n-$t"; exit 1;fi
    done
    awk -v label="$round $t $n" '/^\[bench-scroll\]/{print label,++i,$0}' "repeat-wheel-$round-$n-$t"
   done
 done
done

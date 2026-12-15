set -eu
cd "$(dirname "$0")"
for r in 1 2 3 4 5;do
 if ((r%2));then pair='before after';else pair='after before';fi
 for t in $pair;do
 taskset -c 6 ./go-$t -test.run '^$' -test.bench 'BenchmarkStreamCost' -test.benchtime=120ms -test.benchmem >go-$r-$t
 grep '^Benchmark' go-$r-$t|sed "s/^/$r $t /"
 done
done

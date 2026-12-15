from statistics import median
r=[line.split() for line in open('control.log') if ' STREAM ' in line]
for t in ('v1','v2'):
 rows=[x for x in r if x[1]==t]
 assert len(rows)==3
 print(t,'event p50, total p50, total p95 (ms)', *[round(median(int(x[j]) for x in rows)/1e6,4) for j in (7,11,12)])

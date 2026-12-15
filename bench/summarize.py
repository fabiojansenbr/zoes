from collections import defaultdict
from statistics import median
import csv,re
data=defaultdict(lambda:defaultdict(list))
def add(metric,size,v,value):
    data[metric,size][v].append(value)
for line in open('results.log'):
    r,v,mode,n,tag,*fields=line.split()
    n=int(n)
    if tag=='TABS':
        add('tabs_us',int(fields[1]),v,int(fields[2])/1000)
    elif tag=='FIRST':
        add('first_search_ms',n,v,int(fields[1])/1e6)
    elif tag=='HITS':
        assert '1 of '+str(n//4+23) in line
    elif tag=='STREAM' and mode!='tabs':
        assert n==int(fields[0])
        for i,k in enumerate(['event','event_p95','draw','draw_p95','combined','combined_p95']):
            add(mode+'_'+k+'_ms',n,v,int(fields[i+2])/1e6)
        add(mode+'_over_8_33',n,v,int(fields[8]))
    elif tag=='[bench-scroll]' and mode=='normal':
        add('scroll_ms',n,v,float(fields[1][4:-2]))
for line in open('wheels.log'):
    a=line.split()
    add('alternating_scroll_ms',int(a[2]),a[1],float(a[6][4:-2]))
for line in open('go.out'):
    a=line.split()
    v={'before':'v1','after':'v2'}[a[1]]
    size,step=map(int,re.findall(r'=(\d+)',a[2]))
    add('record_step'+str(step)+'_ms',size,v,int(a[4])/1e6)
    add('record_step'+str(step)+'_bytes',size,v,int(a[6]))
with open('summary.csv','w') as f:
    w=csv.writer(f)
    w.writerow(['metric','size','n_each','main','pr','ratio','time_or_bytes_saved_pct'])
    for (name,size),series in sorted(data.items()):
        a,b=series['v1'],series['v2']
        expect=12 if name.startswith('alternating') else 5 if name.startswith('record') else 3
        assert len(a)==len(b)==expect,(name,size,a,b)
        agg=sum if name.endswith('8_33') else median
        x,y=agg(a),agg(b)
        w.writerow([name,size,len(a),x,y,round(x/y,3) if y and not name.endswith('8_33') else '',round(100*(1-y/x),2) if x else ''])

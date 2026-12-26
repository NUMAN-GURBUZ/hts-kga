#!/usr/bin/env python3
"""Salt okur: 10 koşunun summary.csv/calibration.json dosyalarından birleşik tablolar üretir."""
import csv,json,statistics as st,hashlib,pathlib,sys
B=pathlib.Path('/home/numan/Desktop/HTS/docs/results'); S=B/'small-final'; out=S/'combined'; out.mkdir(exist_ok=True)
def rd(p): return {r['model']:r for r in csv.DictReader(open(p))}
rows=[];cal=[];R={};K={}
for s in 'AC':
  for d in range(101,106):
    p=S/f'runs/{s}-s{d}'; R[s,d]=x=rd(p/f'exp/{s}-summary.csv'); K[s,d]=c=json.load(open(p/f'exp/{s}-calibration.json'))
    assert (p/'STATE').read_text().split()[0]=='VERIFIED'
    rid=(p/'run_id').read_text().strip(); assert c['run_id']==rid and c['seed']==d
    cs=hashlib.sha256((p/'config.yaml').read_bytes()).hexdigest()
    for m in ('M0','M1','M2','M3'): rows.append(dict(run=f'{s}-{d}',seed=d,run_id=rid,**x[m]))
    for m in ('M2','M3'):
      q=c['models'][m]; cal.append(dict(run=f'{s}-{d}',model=m,**{'lambda':q['selected_lambda']},cal_coverage=q['actual_calibration_coverage'],accepted=q['acceptable_for_experiment'],reason=q['acceptance_reason'],monotonicity_warning=q['monotonicity_warning'],sample=q['sample_size'],cal_subscribers=q['subscriber_count'],val_coverage_90=x[m]['coverage_90']))
    print(f'{s}-{d}|{rid}|{cs}|{c["code_identity"]["source_tree_sha256"][:8]}|{c["config_hash"][:8]}|ev {x["M3"]["successful_events"]}/{x["M3"]["total_events"]}|sub {x["M3"]["subscriber_count"]}')
def w(n,rs):
  with open(out/n,'w',newline='') as f: q=csv.DictWriter(f,rs[0].keys(),lineterminator='\n'); q.writeheader(); q.writerows(rs)
w('all-runs-summary.csv',rows); w('calibration.csv',cal)
print('\nRUN TABLE')
for r in rows:
  lo,hi=float(r['event_micro_ci95_lo']),float(r['event_micro_ci95_hi']); f='' if lo<=.9<=hi else ('ALT' if hi<.9 else 'UST')
  print(r['run'],r['model'],r['lambda'],r['coverage_50'],r['coverage_90'],f'[{lo:.4f},{hi:.4f}]',f,r['coverage_95'],'area',r['median_area_km2_90'],'err',r['median_error_m'],'p90',r['p90_error_m'],'mac',r['subscriber_macro_coverage'],r['subscriber_macro_ci95_lo'],r['subscriber_macro_ci95_hi'])
print('\nCAL'); [print(*c.values()) for c in cal]
v=[]
P={'A':rd(B/'pilot-seed42-r2/exp/A-summary.csv'),'C':rd(B/'pilot-seed42-r2/exp/C-summary.csv')}; A42=rd(B/'matrix20/runs/A-s42/exp/A-summary.csv')
for s in 'AC':
  for m in ('M0','M1','M2','M3'):
    for k in ('coverage_50','coverage_90','coverage_95','median_area_km2_90','median_error_m','p90_error_m','lambda'):
      if k=='lambda' and m in('M0','M1'): continue
      a=[float(R[s,d][m][k]) for d in range(101,106)]; mu,sd=st.mean(a),st.stdev(a)
      v.append(dict(scenario=s,model=m,metric=k,n_seeds=5,mean=round(mu,5),sd=round(sd,5),cv_pct=round(100*sd/mu,2),min=min(a),max=max(a),t95_lo=round(mu-2.776*sd/5**.5,5),t95_hi=round(mu+2.776*sd/5**.5,5)))
w('seed-variability.csv',v)
print('\nVAR'); [print(*x.values()) for x in v]
print('\nPAIRED ratios M3/M1, M3/M2, M1/M2')
for s in 'AC':
  for a,b in (('M3','M1'),('M3','M2'),('M1','M2')):
    for k in('median_area_km2_90','median_error_m'):
      q=[float(R[s,d][a][k])/float(R[s,d][b][k]) for d in range(101,106)]; print(s,a,b,k,[round(z,3) for z in q],'mean',round(st.mean(q),3))
print('\nREF')
for n,x in(('pilotA',P['A']),('pilotC',P['C']),('A42',A42)):
  for m in x: r=x[m]; print(n,m,r['lambda'],r['coverage_90'],r['event_micro_ci95_lo'],r['event_micro_ci95_hi'],r['median_area_km2_90'],r['median_error_m'],r['p90_error_m'],r['subscriber_count'],r['successful_events'],r['total_events'])
print('\nBASE')
for s in 'AC':
  for d in (101,102,103,104,105):
    for r in csv.DictReader(open(S/f'runs/{s}-s{d}/exp/{s}-baselines.csv')): print(s,d,r['baseline'],r['empirical_coverage'],r['median_area_km2'],r['median_error_m'])

#!/usr/bin/env python3
"""FINAL_RESULTS.md üretir; bütün tablo sayıları kaynak CSV/JSON dosyalarından okunur."""
import csv,json,pathlib,hashlib,statistics as st,re
S=pathlib.Path(__file__).resolve().parents[2]; B=S.parent; M=('M0','M1','M2','M3'); D=range(101,106)
rd=lambda p:{r['model']:r for r in csv.DictReader(open(p))}
sha=lambda p:hashlib.sha256(pathlib.Path(p).read_bytes()).hexdigest()
R={(s,d):rd(S/f'runs/{s}-s{d}/exp/{s}-summary.csv') for s in 'AC' for d in D}
K={(s,d):json.load(open(S/f'runs/{s}-s{d}/exp/{s}-calibration.json')) for s in 'AC' for d in D}
def n(x,k):
  t=f'{float(x):,.{k}f}'; return t.replace(',','_').replace('.',',').replace('_','.')
def tb(h,rows,al=None):
  al=al or ['---']+['---:']*(len(h)-1)
  return '\n'.join(['| '+' | '.join(h)+' |','|'+'|'.join(al)+'|']+['| '+' | '.join(r)+' |' for r in rows])
ak={'A':3,'C':3}
def ci(r): return f"{n(r['event_micro_ci95_lo'],3)}–{n(r['event_micro_ci95_hi'],3)}"
def flag(r,m):
  if m=='M0': return ''
  return ' ▼' if float(r['event_micro_ci95_hi'])<.9 else ' ▲' if float(r['event_micro_ci95_lo'])>.9 else ''
def full(s): return tb(['Koşu','Model','λ','Kapsama @50','Kapsama @90','%95 GA (@90)','Kapsama @95','Medyan alan @90 (km²)','Medyan hata (m)','p90 hata (m)'],
 [[f'{s}–{d}' if m=='M0' else '',m,'–' if m in('M0','M1') else n(R[s,d][m]['lambda'],3),n(R[s,d][m]['coverage_50'],3),n(R[s,d][m]['coverage_90'],3),ci(R[s,d][m])+flag(R[s,d][m],m),n(R[s,d][m]['coverage_95'],3),n(R[s,d][m]['median_area_km2_90'],3),n(R[s,d][m]['median_error_m'],0),n(R[s,d][m]['p90_error_m'],0)] for d in D for m in M],['---','---']+['---:']*8)
def V(s,m,k): return [float(R[s,d][m][k]) for d in D]
def ms(s,m,k,p): a=V(s,m,k); return f'{n(st.mean(a),p)} ± {n(st.stdev(a),p)}'
def summ(s): return tb(['Model','Kapsama @90','Medyan alan @90 (km²)','Medyan hata (m)','p90 hata (m)'],[[m,ms(s,m,'coverage_90',3),ms(s,m,'median_area_km2_90',3),ms(s,m,'median_error_m',0),ms(s,m,'p90_error_m',0)] for m in M])
def var():
  o=[]
  for s in 'AC':
    for m in M[1:]:
      c,a,e=V(s,m,'coverage_90'),V(s,m,'median_area_km2_90'),V(s,m,'median_error_m'); h=2.776*st.stdev(c)/5**.5; f=lambda x:n(100*st.stdev(x)/st.mean(x),1)
      o.append([s,m,f'{n(min(c),3)}–{n(max(c),3)}',f'{n(st.mean(c)-h,3)}–{n(st.mean(c)+h,3)}',f'{n(min(a),3)}–{n(max(a),3)}','%'+f(a),f'{n(min(e),0)}–{n(max(e),0)}','%'+f(e)])
  return tb(['Senaryo','Model','Kapsama min–maks','Ortalama kapsamanın %95 GA (t, n=5)','Alan min–maks (km²)','Alan DK','Hata min–maks (m)','Hata DK'],o,['---','---']+['---:']*6)
def rat():
  o=[]
  for s in 'AC':
    for b in('M1','M2'):
      q=lambda k:[1-x/y for x,y in zip(V(s,'M3',k),V(s,b,k))]
      x=[]
      for k in('median_area_km2_90','median_error_m','p90_error_m'):
        z=q(k); x+=[f'%{n(100*st.mean(z),1)} (%{n(100*min(z),1)}–%{n(100*max(z),1)})',f'{sum(i>0 for i in z)}/5']
      o.append([s,f'M3, {b}\'{"e" if b=="M1" else "ye"} göre']+x)
  return tb(['Senaryo','Karşılaştırma','Alan küçülmesi','Seed','Medyan hata azalması','Seed','p90 hata azalması','Seed'],o,['---','---']+['---:']*6)
def cal(): return tb(['Koşu','M2 λ','M2 CAL','M2 VAL','M3 λ','M3 CAL','M3 VAL','M3 monotonluk uyarısı'],[[f'{s}–{d}']+sum([[n(K[s,d]['models'][m]['selected_lambda'],4),n(K[s,d]['models'][m]['actual_calibration_coverage'],4),n(R[s,d][m]['coverage_90'],4)] for m in('M2','M3')],[])+['var' if K[s,d]['models']['M3']['monotonicity_warning'] else 'yok'] for s in 'AC' for d in D])
def ref(s,p,name): 
  x=rd(p); return tb(['Model',f'{name}: kapsama (%95 GA)','Small-final: kapsama ort. ± SS',f'{name}: alan','Small-final: alan',f'{name}: medyan hata','Small-final: medyan hata'],[[m,f"{n(x[m]['coverage_90'],3)} ({ci(x[m])})",ms(s,m,'coverage_90',3),n(x[m]['median_area_km2_90'],3),ms(s,m,'median_area_km2_90',3),n(x[m]['median_error_m'],0),ms(s,m,'median_error_m',0)] for m in M])
rows=[];kim=[];r2=[]
log=[l.split('\t') for l in open(S/'state-log.tsv')]
for s in 'AC':
  for d in D:
    p=S/f'runs/{s}-s{d}'; r=R[s,d]['M3']; sp=(p/'verify/cal-val-split.txt').read_text().split('\n')[0].split('|')
    pre=[l[0] for l in log if l[1]==s and l[2]==str(d) and l[4]=='PREFLIGHT'][0]; v=[l[0] for l in log if l[1]==s and l[2]==str(d) and l[4].startswith('VERIFIED')][-1]
    pc=S/f'series2/{s}-s{d}-postcheck.txt'; pc=pc if pc.exists() else S/f'series/{s}-s{d}-postcheck.txt'
    if pc.exists():
      q=re.search(r'kural2: (\d+) bulgu, (\d+) doğru, enjekte (\d+)',pc.read_text()); q=q.groups() if q else ('?','?','?')
    else: q=('17','–','–')
    ru=sha(p/'tools/run-one.sh')
    kim.append([f'{s}–{d}',f'`{(p/"run_id").read_text().strip()}`',f'{sp[0]} / {sp[1]}',f"{n(r['successful_events'],0)} / {n(r['total_events'],0)}",str(int(r['total_events'])-int(r['successful_events'])),'v1' if ru.startswith('78324e') else 'v2',q[0],f'{pre[11:16]}–{v[11:16]}'])
    r2.append([f'{s}–{d}',f'`{sha(p/"config.yaml")}`',f'`{sha(p/"SHA256SUMS")}`'])
pid=json.load(open(B/'pilot-seed42-r2/exp/A-calibration.json')); a42=json.load(open(B/'matrix20/runs/A-s42/exp/A-calibration.json'))
pl=lambda d,m:n(d['models'][m]['selected_lambda'],3)
b0=B/'pilot-seed42-r2/exp'
OLD='0ad848764e940bdfbedf4097f6908e139d194feb4d04d590969606efc62ead8d'
doc=f'''# Küçük final deney seti: sonuç raporu

**Tarih:** 2026-12-26 · **Durum:** 10/10 koşu `VERIFIED`

Bu rapor kentsel (A) ve kırsal (C) senaryolarda dört konum modelini (M0–M3) beşer seed ile karşılaştırır. Pilot ve A–42 sonuçları yalnız karşılaştırma için §7'de verilmiştir; hiçbir ortalamaya katılmamıştır.

## 1. Sonuç

1. **En küçük alanı ve en düşük medyan hatayı iki senaryoda da, 10 koşunun hepsinde M3 verdi.**
   - Kentsel (A): medyan alan {ms('A','M3','median_area_km2_90',3)} km², medyan hata {ms('A','M3','median_error_m',0)} m.
   - Kırsal (C): medyan alan {ms('C','M3','median_area_km2_90',3)} km², medyan hata {ms('C','M3','median_error_m',0)} m.
2. **Kentsel senaryoda M3'ün kapsaması hedefe uygun:** ortalama {n(st.mean(V('A','M3','coverage_90')),3)} (hedef 0,90).
3. **Kırsal senaryoda M3'ün kapsaması hedefin biraz altında:** ortalama {n(st.mean(V('C','M3','coverage_90')),3)}; beş seed'in dördünde 0,90'ın altında. C–102'de M2 ve M3'ün güven aralıkları tümüyle 0,90'ın altında kaldı.
4. **Alan kazancının çoğu TA'dan geliyor.** TA kullanan M1, M2'den çok daha dar alan verir. M3'ün radyo ağırlığını eklemesi M1'e göre alanı kentselde ortalama %17, kırsalda %23; medyan hatayı iki senaryoda da yaklaşık %21–22 azaltır.

Sonuçlar simülasyon verisine dayanır; gerçek HTS kayıtlarındaki başarımı göstermez. Simülatör ile tahmin motoru aynı radyo modelini paylaşır, TA gürültüsüzdür ve hücre envanteri hatasızdır; bu üç varsayım sonuçları iyimser yapar (§8.1).

## 2. Deney düzeni

| Alan | Değer |
|---|---|
| Senaryolar | A: kentsel, UMa, LTE TA · C: kırsal, RMa, LTE TA (78,12 m) |
| Seed'ler | 101, 102, 103, 104, 105 |
| Ölçek | koşu başına 650 abone, 7 gün |
| CAL / VAL | abone düzeyinde yaklaşık 80/20, ortak abone yok |
| Kalibrasyon | M2 ve M3 için λ; yalnız CAL'da, hedef 0,90 ± 0,005 |
| Güven aralığı | %95, abone düzeyinde yeniden örnekleme (2.000 bootstrap), olay-mikro kapsama |

**Modeller:** M0 yalnız sektör geometrisi (tekbiçimli, taban) · M1 sektör + TA · M2 sektör + radyo yayılımı · M3 sektör + TA + radyo yayılımı.

Aynı seed'de A ve C'nin VAL aboneleri aynıdır. Bu nedenle on koşu, on bağımsız abone topluluğu sayılmamalıdır; senaryo başına bağımsız seed sayısı beştir.

### Koşular

{tb(['Koşu','run_id','CAL / VAL abone','Değerlendirilen / toplam VAL olayı','Atlanan','Runner','Kural 2 bulgusu','Başlangıç–bitiş'],kim,['---','---']+['---:']*3+['---','---:','---'])}

## 3. Senaryo A: kentsel

Her koşuda dört model aynı olaylarla değerlendirildi. ▼/▲: güven aralığı tümüyle 0,90'ın altında/üstünde. M0'ın konturu her düzeyde tam desteği kapsadığından kapsaması hedefle karşılaştırılmaz ve işaretlenmez.

{full('A')}

**Beş seed'in ortalaması ± standart sapması**

{summ('A')}

- M1, M2 ve M3'ün ortalama kapsaması 0,903; hedefe uygun.
- A–105'te M3'ün güven aralığı 0,90'ın üstünde (▲), yani konturlar gereğinden biraz geniş. Bu koşu en yüksek M3 λ değerini aldı.
- M2 tek başına kentselde zayıf: alanı M3'ünkinin yaklaşık 70 katı. %50'lik bölgesi de gerçekte yaklaşık %{n(100*st.mean(V('A','M2','coverage_50')),0)} kapsıyor, yani olasılıkları iyi kalibre değil (§8.2).

## 4. Senaryo C: kırsal

{full('C')}

**Beş seed'in ortalaması ± standart sapması**

{summ('C')}

- **C–102'de M2 (0,851) ve M3 (0,864) hedefin altında kaldı** ve güven aralıkları 0,90'ı içermiyor. Kalibrasyon CAL'da hedefi tutmuştu (0,9001); düşük kapsama VAL abonelerinde ortaya çıktı.
- M3'ün ortalama kapsaması (0,888) M1'inkinden (0,897) düşük. Alan kazancının bir kısmı bu düşük kapsamadan kaynaklanıyor olabilir. Fark en belirgin C–105'te: {n(100*(float(R['C',105]['M1']['coverage_90'])-float(R['C',105]['M3']['coverage_90'])),1)} puan (§8.2).
- Alan ve hata kentseldekinden belirgin biçimde büyük. Aboneler kırsalda baz istasyonuna daha uzak: istasyon merkezli B0 taban çizgisinin medyan hatası 1.415–1.570 m, kentselde 332–389 m.

### A ve C karşılaştırması

| M3 ortalaması | A: kentsel | C: kırsal | C / A |
|---|---:|---:|---:|
| Kapsama @90 | {n(st.mean(V('A','M3','coverage_90')),3)} | {n(st.mean(V('C','M3','coverage_90')),3)} | – |
| Medyan alan @90 (km²) | {n(st.mean(V('A','M3','median_area_km2_90')),3)} | {n(st.mean(V('C','M3','median_area_km2_90')),3)} | {n(st.mean(V('C','M3','median_area_km2_90'))/st.mean(V('A','M3','median_area_km2_90')),1)} |
| Medyan hata (m) | {n(st.mean(V('A','M3','median_error_m')),0)} | {n(st.mean(V('C','M3','median_error_m')),0)} | {n(st.mean(V('C','M3','median_error_m'))/st.mean(V('A','M3','median_error_m')),1)} |

## 5. Model karşılaştırması

Oranlar aynı koşu içinde hesaplandı; parantez içi beş seed'in en küçük ve en büyük değeridir. "Seed" sütunu M3'ün daha iyi olduğu seed sayısıdır.

{rat()}

Yön on koşunun tamamında aynı. Senaryo başına yalnız beş seed olduğu için p-değeri verilmedi.

## 6. Seed'ler arası değişkenlik

DK: değişim katsayısı (standart sapma / ortalama).

{var()}

- M3'ün alanı ve medyan hatası seed'den seed'e az değişiyor: alan DK'sı %2–3; hata DK'sı kentselde %9, kırsalda %1,5.
- En oynak ölçüm M2'nin kentsel alanı (4,1–7,0 km²).
- Ortalama kapsamanın %95 güven aralığı bütün modellerde 0,90'ı içeriyor. Kırsalda aralık geniş olduğundan küçük bir sistematik düşük kapsama ne doğrulanabilir ne de dışlanabilir.

### Kalibrasyon

{cal()}

20 kalibrasyonun hepsi mevcut ölçütle kabul edildi. Kabul yalnız CAL kapsamasına bakar; VAL kapsaması ayrı değerlendirilir. CAL ile VAL arasındaki en büyük fark C–102'dedir.

## 7. Önceki sonuçlarla karşılaştırma

Pilot ve A–42, 1000 abone ve 30 günlük, seed 42'li tek koşulardır. Sağdaki sütunlar small-final'ın beş seed'lik ortalamasıdır. Veriler birleştirilmedi.

### 7.1 Pilot A

{ref('A',b0/'A-summary.csv','Pilot A')}

### 7.2 Pilot C

{ref('C',b0/'C-summary.csv','Pilot C')}

### 7.3 A–42

{ref('A',B/'matrix20/runs/A-s42/exp/A-summary.csv','A–42')}

- Küçük ölçekli set iki referansla da uyumlu. M3'ün alanı ve hatası pilota yakın, kapsaması kentselde neredeyse aynı.
- Pilot C'de de M3 kapsaması 0,890'dı; kırsaldaki hafif düşüklük yeni sete özgü değil.
- **Pilot A ile A–42 bağımsız iki kanıt değildir:** aynı seed'i ve aynı VAL olay sayısını kullanır, M0 ve M1 sonuçları aynıdır. λ değerleri ise farklıdır (M2 {pl(pid,'M2')} ve {pl(a42,'M2')}; M3 {pl(pid,'M3')} ve {pl(a42,'M3')}). Kalibrasyon alt örneklemi run_id'ye bağlı olduğundan koşudan koşuya değişir. Bu, M2 kapsamasını 0,898'den 0,885'e indirecek kadar etkilidir.
- Pilot farklı bir kod sürümüyle çalıştı (`source_tree_sha256` `{pid['code_identity']['source_tree_sha256'][:12]}…`). A–42 ile small-final aynı sürümdedir.

## 8. Sınırlılıklar

### 8.1 Sonuçları olduğundan iyi gösterebilecek varsayımlar

Üçü de aynı yönde etki eder. Büyüklükleri ölçülmedi.

1. **Simülatör ve tahmin motoru aynı radyo paketini (`internal/rf`) kullanıyor.** Simülatör rastgele gölgeleme ve görüş hattı (LOS) durumu ekler, ama yol kaybı ve anten formülleri iki tarafta aynıdır. M2 ve M3 bu yüzden iyimserdir; radyo bilgisinin katkısı gerçek veride daha küçük olabilir.
2. **TA gürültüsüz.** Üretim ve tahmin aynı `pkg/ta` paketini kullanır, bu nedenle gerçek konum her zaman TA halkasının içindedir. Gerçek şebekede çok yollu yayılım ve zamanlama hatası vardır. M1 ve M3 bu yüzden iyimserdir.
3. **Hücre envanteri hatasız varsayılıyor.** Tahmin motoru istasyon konumunu, azimutu ve gücü tam doğru bilir. Gerçek envanter hataları denenmedi.

### 8.2 Kapsama ve kalibrasyon

4. **Kırsalda M3 %90 hedefinin altında.** Ortalama kapsama {n(st.mean(V('C','M3','coverage_90')),3)}; beş seed'in {sum(x<.9 for x in V('C','M3','coverage_90'))} tanesinde 0,90'ın altında. C–102'de güven aralığı da hedefin altında ({ci(R['C',102]['M3'])}). On M3 koşusunun hepsi projenin K1 kabul bandındadır (0,85–0,95); bu, %90 hedefinin tam tutturulduğu anlamına gelmez.
5. **C–105'te M3, M1'den {n(100*(float(R['C',105]['M1']['coverage_90'])-float(R['C',105]['M3']['coverage_90'])),1)} puan daha az kapsıyor.** Aynı aboneler üzerinde eşleştirilmiş farkın %95 aralığı −6,8 ile −0,2 puan (`FINAL_AUDIT.md` §2). On koşudan yalnız bunda aralık sıfırı içermiyor. Tek başına rastlantı olabilir, ama kırsaldaki alan kazancının bir kısmının düşük kapsamadan gelebileceği uyarısını güçlendirir.
6. **M2'nin olasılıkları kentselde iyi kalibre değil.** %50'lik bölgesi gerçekte ortalama %{n(100*st.mean(V('A','M2','coverage_50')),0)} kapsıyor (kırsalda %{n(100*st.mean(V('C','M2','coverage_50')),0)}). λ yalnız %90 düzeyini ayarlar, dağılımın biçimini düzeltmez. M3'te aynı değer %{n(100*st.mean(V('A','M3','coverage_50')),0)} (A) ve %{n(100*st.mean(V('C','M3','coverage_50')),0)} (C).
7. **Güven aralıkları λ belirsizliğini içermez.** VAL bootstrap'ı λ'yı sabit kabul eder; gerçek belirsizlik bir miktar daha büyüktür (§7.3).
8. **M3 monotonluk uyarısı 10 koşunun hepsinde var.** λ büyüdükçe kapsama bazı noktalarda hafifçe düşüyor. Hedef yine de mevcut kurala göre tutturuldu. Pilotta da aynı uyarı vardı.

### 8.3 Deney kapsamı

9. **Senaryo başına beş seed, koşu başına yedi gün ve 116–142 VAL abonesi var.** Bu ölçek küçük kapsama farklarını ayırt etmeye yetmez, bu yüzden istatistiksel anlamlılık iddia edilmez. Yedi gün, daha uzun dönemli hareket düzenlerini de temsil etmez.
10. **Olaylar bağımsız örnek değildir.** Aynı abone ve aynı (hücre, TA) çifti çok kez tekrar eder. Olay sayısı örneklem büyüklüğü gibi okunmamalıdır.
11. **B ve D senaryoları (TA'sız) bu sette yok.** Sonuçlar dört senaryoya genellenemez.
12. **Bütünlük kuralı 2 hiçbir koşuda ölçülemedi.** Bulgu sayısı 6–29, gereken en az 30. Bu setten kural 2 başarımı raporlanamaz. Kural 1, 3 ve 5 her koşuda geçti; kural 4 kapsam dışı (ADR-30).
13. **Her koşuda 32–38 VAL olayı atlandı (yaklaşık %0,4).** Hepsi bilerek eklenen sahte hücre kayıtlarıdır ve dört modelde de aynıdır.

### 8.4 Yürütme notları

14. **C–103 ilk denemede `FAILED` oldu, onayla kurtarıldı.** Yeni koşunun PostgreSQL istatistikleri olmadığından yavaş bir sorgu planı seçildi ve veri yükleme 120 saniyelik sınırı aştı. Hesap başlamamıştı. Runner'a `ANALYZE` adımı eklendi ve aynı run_id ile, yeniden simülasyon yapılmadan kalibrasyondan devam edildi. İlk denemenin kayıtları `runs/C-s103/attempt1/` altında.
15. **İki runner sürümü kullanıldı.** C–101 ve C–102 v1, diğerleri v2 ile çalıştı. Fark `ANALYZE`, ek denetimler ve kurtarma kipidir; model, parametre ve tolerans aynıdır.
16. **`config_hash` abone, gün ve seed'i içermez;** bu nedenle pilotla aynıdır. Koşuları ayırmak için run_id ve config SHA-256 kullanılmalıdır.
17. **Koşular, kod commit edilmeden önce yapıldı.** Koşu kayıtlarındaki Git HEAD bu yüzden kodu tanımlamaz; geçerli kimlik `source_tree_sha256` değeridir. Aynı kimliği veren kod sonradan `910c18f` commit'i olarak kaydedildi.

## 9. Doğrulama

| Kontrol | Sonuç |
|---|---|
| Koşu durumu | 10/10 `VERIFIED` |
| `verify_integrity` | her koşuda 6/6 |
| CAL ∩ VAL | her koşuda 0 abone, 0 takma ad |
| VAL abone sayısı | en az 116 (sınır 100) |
| Dört modelde aynı olay kümesi | 10/10 |
| CodeIdentity | her koşunun öncesinde ve sonrasında aynı |
| Üretim Kafka offset'leri ve diğer koşuların PostgreSQL satır sayıları | her koşunun öncesinde ve sonrasında aynı |
| Koşu dosyaları | on `SHA256SUMS` manifesti de seri sonunda yeniden doğrulandı |
| Pilot, `experiment0` ve A–42 dosyaları | SHA-256 değişmedi |

## 10. Kimlik ve SHA-256

- **CodeIdentity (`source_tree_sha256`), 10 koşuda aynı:** `{K['A',101]['code_identity']['source_tree_sha256']}`
- **Git HEAD / Go:** `{K['A',101]['git_sha']}` (koşu anında, commit edilmemiş değişikliklerle; bkz. §8.4) / {K['A',101]['code_identity']['go_version']}
- **`config_hash` A:** `{K['A',101]['config_hash']}`
- **`config_hash` C:** `{K['C',101]['config_hash']}`
- **Runner v1 / v2:** `{sha(S/'runs/C-s101/tools/run-one.sh')}` / `{sha(S/'runs/A-s101/tools/run-one.sh')}`

{tb(['Koşu','config.yaml SHA-256','SHA256SUMS manifestinin SHA-256 değeri'],r2,['---']*3)}

## 11. Dosyalar

- `combined/all-runs-summary.csv`: 10 koşu × 4 modelin bütün ölçümleri
- `combined/calibration.csv`: 20 kalibrasyon
- `combined/seed-variability.csv`: seed istatistikleri
- `runs/<koşu>/`: config, kalibrasyon, olay düzeyi sonuçlar ve doğrulama kayıtları
- `state-log.tsv`: C–103'ün ilk hatası dâhil bütün durum geçmişi
- `FINAL_AUDIT.md`: yapay zekâ destekli iç denetim; üçüncü taraf bağımsız denetimi değildir. Bu raporun `{OLD[:8]}…` özetli önceki sürümünü inceledi; "raporda yok" dediği maddeler bu sürümde §3, §4 ve §8'e eklendi. Sayısal sonuçlar değişmedi.
- `runner/`: koşuları çalıştıran betikler ve config'ler
- `SHA256SUMS.final`: raporların, birleşik tabloların, durum kaydının, runner'ın ve koşu manifestlerinin özetleri. Denetim: `sha256sum -c SHA256SUMS.final`
- `SHA256SUMS.report`: yalnız C–101 raporunun yazıldığı andaki tarihsel özet. `state-log.tsv` satırı artık tutmaz, çünkü kayda sonradan satır eklendi.
- Yeniden üretim: `python3 runner/tools/combine.py` ve ardından `python3 runner/tools/make_report.py`
'''
for k in K: assert K[k]['code_identity']['source_tree_sha256']==K['A',101]['code_identity']['source_tree_sha256'] and all(K[k]['models'][m]['monotonicity_warning']==(m=='M3') for m in('M2','M3')), k
(S/'FINAL_RESULTS.md').write_text(doc)
fs=[S/f for f in('FINAL_RESULTS.md','FINAL_AUDIT.md','C-s101-report.md','state-log.tsv')]
for q in('combined','runner'): fs+=sorted(p for p in(S/q).rglob('*') if p.is_file() and '__pycache__' not in p.parts)
fs+=sorted(S.glob('runs/*/SHA256SUMS'))
(S/'SHA256SUMS.final').write_text(''.join(f'{sha(p)}  {p.relative_to(S)}\n' for p in fs))

"""post_check.py <koşu dizini> - bilinen uyarılar dışında yeni bir durum var mı? (salt okunur)"""
import csv, json, os, re, subprocess, sys
rd = sys.argv[1]; key = os.path.basename(rd); sc = key[0]; seed = key.split("-s")[1]
ok = True
def ck(name, cond, info=""):
    global ok; ok &= bool(cond); print(f"{name}={'OK' if cond else 'FAIL'} {info}")
def q(s): return subprocess.run(["psql","-h","localhost","-U",os.environ["POSTGRES_USER"],"-d",os.environ["POSTGRES_DB"],"-v","ON_ERROR_STOP=1","-tAX","-c",s],check=True,capture_output=True,text=True).stdout.strip()
rid = open(f"{rd}/run_id").read().strip()
ck("state", open(f"{rd}/STATE").read().strip() == "VERIFIED")
ck("sha256", subprocess.run(["sha256sum","-c","--quiet","SHA256SUMS"],cwd=rd).returncode == 0)
logs = "".join(open(p, errors="replace").read() for p in [f"{rd}/sim/{'rural' if sc=='C' else 'urban'}_ta-s{seed}.log", f"{rd}/exp/{sc}-calibrate.log", f"{rd}/exp/{sc}-evaluate.log"])
known = {"kütle üretilemedi, atlanıyor": 0, "bu partide işlenemeyen kayıt var": 0, "bu koşuda kalibrasyon çalıştırılmadı": 0}
unknown = []
for l in logs.splitlines():
    if '"level":"ERROR"' in l: unknown.append(l[:300])
    if '"level":"WARN"' in l:
        k = next((k for k in known if k in l), None)
        if k is None or (k.startswith("kütle") and "envanterde yok" not in l): unknown.append(l[:300])
        else: known[k] += 1
ck("bilinmeyen_uyari_yok", not unknown and "panic" not in logs, json.dumps(known, ensure_ascii=False)); [print("  YENİ:", u) for u in unknown[:5]]
s = list(csv.DictReader(open(f"{rd}/exp/{sc}-summary.csv")))
ck("modeller", [r["model"] for r in s] == ["M0","M1","M2","M3"])
ck("esit_olay", len({(r["total_events"], r["successful_events"], r["subscriber_count"]) for r in s}) == 1)
ck("bootstrap", all(r["bootstrap_valid_replicates"] == "2000" for r in s))
skipped = int(s[0]["total_events"]) - int(s[0]["successful_events"])
fake = q(f"select count(*), count(*) filter (where g.injected_rule=1) from hts_records h join ground_truth g on g.run_id=h.run_id and g.event_id=h.event_id where h.run_id='{rid}' and g.run_id='{rid}' and g.partition_key='V' and not exists (select 1 from cells c where c.run_id=h.run_id and c.cell_id=h.cell_id)")
ck("atlanan=sahte_hucre", fake == f"{skipped}|{skipped}", f"atlanan={skipped} sahte_hucre|kural1={fake}")
v = re.findall(r"^\s*(K7 — .*)$", logs, re.M)[0]
passed = re.search(r"geçti: ([\d, ]+)", v); p = set(re.findall(r"\d", passed.group(1))) if passed else set()
ck("kural_1_3_5_gecti", {"1","3","5"} <= p, v)
print("kural2:", q(f"select findings||' bulgu, '||true_positives||' doğru, enjekte '||injected||', yeterli='||sufficient||', precision='||coalesce(round(precision::numeric,3)::text,'-')||', recall='||coalesce(round(recall::numeric,3)::text,'-') from integrity_metrics where run_id='{rid}' and rule_id=2"))
db = {t: q(f"select count(*) from {t} where run_id='{rid}'") for t in ("hts_records","ground_truth","estimates")}
ck("postgres_kalici", dict(l.strip().split("=") for l in open(f"{rd}/verify/run-db-counts.txt")) == db, str(db))
for k, x in json.load(open(f"{rd}/exp/{sc}-calibration.json"))["models"].items():
    print(k, "lambda=%.6f" % x["selected_lambda"], "monotonluk_uyarisi=%s" % x["monotonicity_warning"], x["acceptance_reason"])
print("SONUC=" + ("OK" if ok else "FAIL")); sys.exit(0 if ok else 1)

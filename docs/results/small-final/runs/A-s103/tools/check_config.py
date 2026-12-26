"""check_config.py <taban.yaml> <yeni.yaml> [seed] - yalnız izinli alanlar değişmiş mi?"""
import sys, yaml
def flat(o, p=""):
    if isinstance(o, dict):
        r = {}
        for k, v in o.items(): r.update(flat(v, f"{p}{k}."))
        return r
    return {p[:-1]: o}
a, b = (flat(yaml.safe_load(open(x))) for x in sys.argv[1:3])
want = {"simulation.agents": 650, "simulation.duration_days": 7}
if len(sys.argv) > 3: want["run.seed"] = int(sys.argv[3])
diff = {k: (a.get(k), b.get(k)) for k in sorted(set(a) | set(b)) if a.get(k) != b.get(k)}
for k, v in diff.items(): print(f"{k}: {v[0]} -> {v[1]}")
print(f"karsilastirilan_alan={len(set(a)|set(b))} degisen={len(diff)}")
sys.exit(0 if {k: v[1] for k, v in diff.items()} == want else 1)

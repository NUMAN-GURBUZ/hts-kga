"""check_results.py <meta> <calibration> <run_id> <seed> <codeid> - meta sözleşmesi + kalibrasyon kabulü"""
import json, sys
meta, cal, rid, seed, cid = sys.argv[1:6]
m, c = json.load(open(meta)), json.load(open(cal))
dg = c.get("manifest_sha256") or ""
ck = {
 "experiment_run_id": m.get("experiment_run_id") == rid,
 "calibration_same_run": m.get("calibration_run_id") == rid and c.get("calibration_run_id") == rid,
 "seed": str(m.get("seed")) == seed and str(m.get("experiment_seed")) == seed and str(c.get("seed")) == seed,
 "cross_seed_evaluation_false": m.get("cross_seed_evaluation") is False,
 "equal_evaluated_event_sets": m.get("equal_evaluated_event_sets") is True,
 "include_angular_false": m.get("include_angular") is False,
 "strict_model_validity": m.get("strict_model_validity") is True,
 "validation_subscribers_sufficient": m.get("validation_subscribers_sufficient") is True,
 "manifest_digest": len(dg) == 64 and m.get("calibration_manifest_sha256") == dg,
 "lambda_source": str(m.get("lambda_source", "")).startswith("calibration_file"),
 "code_identity": all((x.get("code_identity") or {}).get("source_tree_sha256") == cid for x in (m, c)),
 "models_M0_M3": all(f'"{x}"' in json.dumps(m.get("models")) for x in ("M0", "M1", "M2", "M3")),
 "calibrated_models": sorted(c["models"]) == ["M2", "M3"],
}
for k, x in c["models"].items():
    ck[f"{k}_target_met"] = x["target_met"] is True
    ck[f"{k}_acceptable"] = x["acceptable_for_experiment"] is True
    ck[f"{k}_criteria"] = x["target_coverage"] == 0.9 and x["coverage_tolerance"] == 0.005
    ck[f"{k}_lambda_locked"] = m["model_lambdas"][k] == x["selected_lambda"]
for k, v in ck.items(): print(f"{k}={'OK' if v else 'FAIL'}")
for k, x in c["models"].items():
    print(k, {f: x[f] for f in ("selected_lambda","coverage_at_selected_lambda","converged","discrete_straddle","monotonicity_warning","local_monotone","acceptance_reason","subscriber_count","sample_size")})
print("evaluated_event_count=%s subscriber_count=%s config_hash=%s" % (m.get("evaluated_event_count"), m.get("subscriber_count"), m.get("config_hash")))
sys.exit(0 if all(ck.values()) else 1)

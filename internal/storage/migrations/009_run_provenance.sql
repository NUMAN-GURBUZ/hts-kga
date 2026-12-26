-- ==============================================================================
-- Migration 009 — Koşu kökeni (provenance): config_hash ve code_identity
-- Faz 2.3 · ADR-35 · ADR-38 · ADR-42
--
-- SORUN: `validateRunCompatibility` bir koşuyu yalnızca dört alanla kabul
-- ediyordu: finished_at, scenario, morphology, seed. Bu dördü, Faz 2.1 öncesi
-- (29 Temmuz 2026) üretilmiş koşularda da sağlanıyor. Yani eski, `git_sha =
-- 'unknown'` ve `model_validity IS NULL` olan A–D koşuları pilot ablation
-- deneyine sessizce girebiliyordu.
--
-- Eski koşuların neden uygun olmadığı:
--   • 3GPP V19.5.0 LOS/NLOS ayrı geçerlilik kuralları yoktu (Faz 2.1).
--   • `max_support_km` kırpması yoktu — r_max kentselde 6,1 km, kırsalda
--     29,1 km ile modelin dışdeğerleme aralığındaydı.
--   • `search_width_deg` config'de yoktu (ADR-36 öncesi).
--   • `git_sha = 'unknown'`: hangi kodun ürettiği bilinmiyor.
--
-- KARAR: Eski satırlara DOKUNULMAZ (silinmez, güncellenmez). Bunun yerine
-- koşunun kökenini taşıyan iki sütun eklenir ve pilot kapısı bunların
-- varlığını ZORUNLU kılar. Böylece eski koşular veri olarak korunurken pilot
-- için otomatik ve kanıtlanabilir biçimde geçersiz olurlar.
--
-- İki sütun da NULL olabilir: NULL = "bu koşu köken bilgisi yazılmadan
-- üretildi" demektir ve pilot kipinde fail-closed redde yol açar. Varsayılan
-- (non-pilot) kipte davranış değişmez — geriye dönük uyumluluk korunur.
-- ==============================================================================

ALTER TABLE run_config
    ADD COLUMN IF NOT EXISTS config_hash   TEXT,
    ADD COLUMN IF NOT EXISTS code_identity JSONB;

COMMENT ON COLUMN run_config.config_hash IS
    'Faz 2.3: calibration.ConfigHashOf() ile üretilen 64 haneli SHA-256 '
    'parmak izi. Senaryonun fiziksel, 3GPP V19.5.0 geçerlilik, TA çözünürlük, '
    'analiz ve kalibrasyon parametrelerini kapsar. Deney, aktif config''in '
    'hash''iyle eşleşmeyen koşuyu pilot kipinde reddeder. '
    'NULL = köken yazılmadan üretilmiş koşu (Faz 2.3 öncesi).';

COMMENT ON COLUMN run_config.code_identity IS
    'ADR-35 / Faz 2.3: pkg/codeid Identity JSON''u — git_head, worktree_dirty, '
    'tracked_diff_sha256, source_tree_sha256, go_version. Koşuyu üreten kaynak '
    'ağacının kimliğidir. NULL = bilinmiyor (Faz 2.3 öncesi koşular).';

-- Pilot kipinde uygun koşuları hızlı bulmak için kısmi indeks.
CREATE INDEX IF NOT EXISTS run_config_provenance_idx
    ON run_config (scenario, seed)
    WHERE config_hash IS NOT NULL AND code_identity IS NOT NULL;

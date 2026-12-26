-- ==============================================================================
-- Migration 008 — Yayılım modeli geçerlilik raporu
-- T-E09-05 · ADR-38
--
-- SORUN: Yayılım modellerinin TR 38.901 geçerlilik aralığı çalışma zamanında
-- hiç denetlenmiyordu. `rf.CheckValidity` dört koşulu da (d_2D, f_c, h_BS,
-- h_UT) biliyordu ama sıcak yol maliyeti yüzünden hiçbir yerden çağrılmıyordu.
-- Yerine geçen `warnModelValidity` yalnızca mesafeye bakıyor ve ölçütü
-- standarttan değil **senaryo config'inden** (`radio.d_max_km`) alıyordu —
-- yani config'i değiştiren biri uyarıyı sessizce kapatabilirdi.
--
-- ÖLÇÜLEN DURUM (Sprint 5 r_max değerleriyle):
--   kentsel  UMa · d_2D = 6.125 m  > sınır 5.000 m
--   kırsal   RMa · d_2D = 29.098 m > sınır 10.000 m
--
-- Yani DÖRT senaryonun DÖRDÜ de modelin dışdeğerleme (extrapolation) yaptığı
-- aralıkta koşuyor. Bu, planın risk tablosunda öngörülmüş bilinen bir teknik
-- borçtur; yeni bir hata değildir.
--
-- KARAR (ADR-38): koşu durdurulmaz, rapor **veriye yazılır**.
--   • Durdurmak dört senaryodan ikisini imkânsız kılardı.
--   • Sessiz geçmek K2/K3'ün kırsal sayılarının garantisiz olduğunu gizlerdi.
--   • Doğrusu: ölç, logla, sakla, raporda taşı.
--
-- Sütun NULL olabilir: eski koşularda denetim hiç koşmadı ve o koşuların
-- "temiz" sayılması yanlış olurdu. NULL = bilinmiyor, '{}' = denetlendi.
-- ==============================================================================

ALTER TABLE run_config
    ADD COLUMN IF NOT EXISTS model_validity JSONB;

COMMENT ON COLUMN run_config.model_validity IS
    'ADR-38: koşu başında yapılan TR 38.901 geçerlilik denetiminin raporu. '
    'issues=[] ise tüm hücreler standardın aralığındadır; dolu ise model o '
    'koşuda dışdeğerleme yapmıştır ve sonuçlar bu notla birlikte okunmalıdır. '
    'NULL = denetim koşmadı (Sprint 9 öncesi koşular).';

-- ==============================================================================
-- verify_integrity — 6. denetim: geçerlilik raporu var mı (ADR-38)
--
-- Denetim, ihlalin kendisini FAIL saymaz: kırsal senaryoların dışdeğerleme ile
-- koşması bilinen ve kabul edilmiş bir durumdur. Saydığı şey raporun
-- **yazılmış olmasıdır** — yani sonucun bu bilgiyle birlikte okunabilir
-- olması. Rapor yoksa SKIP değil WARN döner: "bilmiyoruz" ile "temiz" aynı
-- şey değildir.
--
-- 005 ve 006'daki dört denetim aynen korunur; bu dosya yalnızca sonuna bir
-- denetim ekler. Fonksiyon gövdesi 006'dan kopyalanmıştır (CREATE OR REPLACE
-- tam gövde ister).
-- ==============================================================================
CREATE OR REPLACE FUNCTION verify_integrity(p_run_id UUID)
RETURNS TABLE (
    check_name  TEXT,
    status      TEXT,
    count       BIGINT
) LANGUAGE plpgsql AS $$
BEGIN
    -- Denetim 1: hts_records'ta olup ground_truth'ta olmayan event_id'ler
    RETURN QUERY
    SELECT
        'hts_records_without_ground_truth'::TEXT,
        CASE WHEN count(*) = 0 THEN 'OK' ELSE 'FAIL' END,
        count(*)
    FROM hts_records h
    LEFT JOIN ground_truth g USING (run_id, event_id)
    WHERE h.run_id = p_run_id
      AND g.event_id IS NULL;

    -- Denetim 2: ground_truth'ta olup hts_records'ta olmayan (kural 4 hariç)
    RETURN QUERY
    SELECT
        'ground_truth_without_hts_records'::TEXT,
        CASE WHEN count(*) = 0 THEN 'OK' ELSE 'FAIL' END,
        count(*)
    FROM ground_truth g
    LEFT JOIN hts_records h USING (run_id, event_id)
    WHERE g.run_id = p_run_id
      AND h.event_id IS NULL
      AND g.injected_rule IS DISTINCT FROM 4;

    -- Denetim 3: yayınlanan kayıt sayısı ile yazılan kayıt sayısı (ADR-23)
    RETURN QUERY
    WITH declared AS (
        SELECT published_events FROM run_config WHERE run_id = p_run_id
    ),
    stored AS (
        SELECT count(*) AS n FROM hts_records WHERE run_id = p_run_id
    )
    SELECT
        'published_vs_stored_records'::TEXT,
        CASE
            WHEN declared.published_events IS NULL THEN 'SKIP'
            WHEN declared.published_events = stored.n THEN 'OK'
            ELSE 'FAIL'
        END,
        stored.n
    FROM declared, stored;

    -- Denetim 4: estimates = 5 × analiz edilen olay (ADR-14 örneklemesi)
    RETURN QUERY
    WITH declared AS (
        SELECT analyzed_events FROM run_config WHERE run_id = p_run_id
    ),
    est AS (
        SELECT count(*) AS n FROM estimates WHERE run_id = p_run_id
    )
    SELECT
        'estimates_per_analyzed_event'::TEXT,
        CASE
            WHEN declared.analyzed_events IS NULL OR declared.analyzed_events = 0 THEN 'SKIP'
            WHEN est.n = 5 * declared.analyzed_events THEN 'OK'
            ELSE 'FAIL'
        END,
        est.n
    FROM declared, est;

    -- Denetim 5: bütünlük akış fazı tüm kayıtları inceledi mi (ADR-31)
    -- Denetim adı ve mantığı 006'dan DEĞİŞMEDEN taşınmıştır; ad değişikliği
    -- denetimi tüketen testleri ve raporları sessizce bozardı.
    RETURN QUERY
    WITH declared AS (
        SELECT published_events, inspected_records FROM run_config WHERE run_id = p_run_id
    )
    SELECT
        'inspected_vs_published_records'::TEXT,
        CASE
            WHEN declared.inspected_records IS NULL THEN 'SKIP'
            WHEN declared.published_events  IS NULL THEN 'SKIP'
            WHEN declared.inspected_records = declared.published_events THEN 'OK'
            ELSE 'FAIL'
        END,
        coalesce(declared.inspected_records, 0)
    FROM declared;

    -- Denetim 6: yayılım modeli geçerlilik raporu yazılmış mı (ADR-38)
    RETURN QUERY
    WITH declared AS (
        SELECT model_validity FROM run_config WHERE run_id = p_run_id
    )
    SELECT
        'model_validity_recorded'::TEXT,
        CASE
            WHEN declared.model_validity IS NULL THEN 'WARN'
            WHEN jsonb_array_length(COALESCE(declared.model_validity->'issues', '[]'::jsonb)) = 0 THEN 'OK'
            ELSE 'INFO'   -- dışdeğerleme var ama kayıtlı ve bilinçli (ADR-38)
        END,
        jsonb_array_length(COALESCE(declared.model_validity->'issues', '[]'::jsonb))::BIGINT
    FROM declared;
END;
$$;

COMMENT ON FUNCTION verify_integrity IS
    'ADR-01 + ADR-23 + ADR-31 + ADR-38 bütünlük denetimi. '
    'FAIL = gerçek hata; WARN = eksik kayıt; INFO = bilinen ve kayıtlı durum; '
    'SKIP = sayaç henüz yazılmamış.';

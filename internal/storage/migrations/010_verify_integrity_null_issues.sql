-- ==============================================================================
-- Migration 010 — verify_integrity 6. denetimi: JSON `null` dayanıklılığı
-- Faz 2.3 · ADR-38
--
-- SORUN (Faz 2.3'te entegrasyon testleri ilk kez canlı koştuğunda ortaya çıktı):
--
--   ERROR: cannot get array length of a scalar (SQLSTATE 22023)
--
-- `ValidityReport.Issues` Go'da bir dilimdir. İhlal yoksa nil kalır ve JSON'a
-- `"issues": null` olarak serileşir. 008'deki
--
--     COALESCE(model_validity->'issues', '[]'::jsonb)
--
-- ifadesi yalnızca ANAHTAR YOK iken (`->` SQL NULL döndürür) devreye girer.
-- Anahtar var ve değeri JSON `null` ise COALESCE onu olduğu gibi geçirir,
-- `jsonb_array_length(null::jsonb)` ise hata verir.
--
-- NEDEN BUGÜNE KADAR GÖRÜNMEDİ: strict `max_support_km` kırpması öncesinde
-- HER koşu en az bir geçerlilik ihlali taşıyordu (kentsel 6,6 km / kırsal
-- 30,9 km out-of-domain). `issues` hiçbir zaman boş olmadı. İlk TEMİZ
-- rapor — yani Faz 2.1 kırpmasıyla üretilecek ilk pilot koşusu — hatayı
-- tetikleyecekti ve `make verify-integrity` pilot protokolünün parçasıdır.
--
-- İKİ TARAFLI DÜZELTME:
--   • Go  : CheckInventoryMode artık `Issues: []ValidityIssue{}` ile başlar,
--           yani yeni koşular `"issues": []` yazar.
--   • SQL : bu dosya. Zaten YAZILMIŞ `null` değerlere ve elle eklenmiş
--           raporlara karşı denetimi dayanıklı kılar; tek taraflı düzeltme
--           mevcut satırları kırık bırakırdı.
--
-- 005/006/008'deki altı denetimin beşi DEĞİŞMEDEN taşınmıştır (CREATE OR
-- REPLACE tam gövde ister); yalnızca 6. denetim normalleştirme ekler.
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
    --
    -- 010 DÜZELTMESİ: `COALESCE(x->'issues', '[]')` yalnızca anahtar YOK ise
    -- devreye girer. Anahtar var ama değeri JSON `null` ise (Go'da nil dilim
    -- böyle serileşir) COALESCE onu değiştirmez ve jsonb_array_length
    -- "cannot get array length of a scalar" ile patlar. Tipe bakarak
    -- normalleştirmek gerekir.
    RETURN QUERY
    WITH declared AS (
        SELECT model_validity FROM run_config WHERE run_id = p_run_id
    ),
    norm AS (
        SELECT
            declared.model_validity AS mv,
            CASE
                WHEN jsonb_typeof(declared.model_validity->'issues') = 'array'
                    THEN declared.model_validity->'issues'
                ELSE '[]'::jsonb
            END AS issues
        FROM declared
    )
    SELECT
        'model_validity_recorded'::TEXT,
        CASE
            WHEN norm.mv IS NULL THEN 'WARN'
            WHEN jsonb_array_length(norm.issues) = 0 THEN 'OK'
            ELSE 'INFO'   -- dışdeğerleme var ama kayıtlı ve bilinçli (ADR-38)
        END,
        jsonb_array_length(norm.issues)::BIGINT
    FROM norm;
END;
$$;

COMMENT ON FUNCTION verify_integrity IS
    'ADR-01 + ADR-23 + ADR-31 + ADR-38 bütünlük denetimi (migration 010). '
    'FAIL = gerçek hata; WARN = eksik kayıt; INFO = bilinen ve kayıtlı durum; '
    'SKIP = sayaç henüz yazılmamış. 6. denetim JSON null issues değerine '
    'dayanıklıdır.';

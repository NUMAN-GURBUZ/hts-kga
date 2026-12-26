// ADR-05 · ADR-23 — Koşu yaşam döngüsü sütunları.
//
// `run_config` satırı koşu **başlarken** açılır (InsertRun, T-E02-06); bu
// dosya koşu ilerledikçe güncellenen alanları yönetir:
//
//	finished_at       simülasyon tamamlandı (ADR-04 önkoşulu)
//	published_events  Kafka'ya yayınlanan kayıt sayısı (ADR-23 denetim 3)
//	analyzed_events   örnekleme sonrası analiz edilen olay sayısı (ADR-23 denetim 4)
//	lambda            kalibre edilen λ* (ADR-02)
//
// Neden ayrı yazılıyorlar: her biri farklı bir servis tarafından, farklı
// zamanda belirlenir. Tek bir "koşu bitti" güncellemesi, sayıları bilmeyen
// servisin diğerini beklemesini gerektirirdi.

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// CompleteRun, simülasyonun tamamlandığını işaretler.
//
// `finished_at` yalnızca burada yazılır: yarım kalan bir koşuda NULL kalır ve
// doğrulama önkoşulu (ADR-04) çalışmayı reddeder. Bu, yarım veri üzerinde
// hesaplanmış bir metriğin sessizce rapora girmesini engelleyen ilk savunmadır.
func (p *Pool) CompleteRun(ctx context.Context, runID uuid.UUID, publishedEvents int64) error {
	if runID == uuid.Nil {
		return fmt.Errorf("koşu tamamlama: run_id boş (ADR-05)")
	}
	if publishedEvents < 0 {
		return fmt.Errorf("koşu tamamlama: yayınlanan kayıt sayısı negatif (%d)", publishedEvents)
	}

	tag, err := p.pool.Exec(ctx, `
        UPDATE run_config
           SET finished_at = now(), published_events = $2
         WHERE run_id = $1::uuid`, runID.String(), publishedEvents)
	if err != nil {
		return fmt.Errorf("koşu tamamlanamadı (%s): %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("koşu tamamlanamadı: run_config satırı yok (%s)", runID)
	}
	return nil
}

// SetAnalyzedEvents, analiz motorunun işlediği olay sayısını yazar (ADR-23).
//
// Örnekleme (ADR-14) yüzünden bu sayı `hts_records`'tan küçüktür; bütünlük
// denetimi `estimates = 5 × analyzed_events` beklentisini buradan kurar.
func (p *Pool) SetAnalyzedEvents(ctx context.Context, runID uuid.UUID, analyzed int64) error {
	if analyzed < 0 {
		return fmt.Errorf("analiz sayacı: negatif değer (%d)", analyzed)
	}
	tag, err := p.pool.Exec(ctx, `
        UPDATE run_config SET analyzed_events = $2 WHERE run_id = $1::uuid`,
		runID.String(), analyzed)
	if err != nil {
		return fmt.Errorf("analiz sayacı yazılamadı (%s): %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("analiz sayacı yazılamadı: run_config satırı yok (%s)", runID)
	}
	return nil
}

// SetModelValidity, koşu başındaki yayılım modeli geçerlilik raporunu yazar
// (ADR-38).
//
// Rapor JSON olarak saklanır; sütun NULL kalırsa denetim hiç koşmamış demektir
// ve `verify_integrity` bunu WARN olarak raporlar — "bilmiyoruz" ile "temiz"
// aynı şey değildir.
//
// Durdurma kararı burada DEĞİL, çağıranda verilir (Faz 2.1): ana senaryolar
// `strict_model_validity: true` ile koşar ve `cmd/simulator` ihlal bulursa
// koşuyu hiç başlatmaz; yalnızca out-of-domain duyarlılık config'leri uyarıyla
// sürer. Bu fonksiyonun işi raporu saklamaktır, kapıyı uygulamak değil.
//
// Yazmanın amacı sonucun bu bilgiyle birlikte okunabilmesidir: `issues: []`
// "denetlendi, temiz", NULL ise "denetlenmedi" anlamına gelir.
func (p *Pool) SetModelValidity(ctx context.Context, runID uuid.UUID, report any) error {
	if runID == uuid.Nil {
		return fmt.Errorf("geçerlilik raporu: run_id boş (ADR-05)")
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("geçerlilik raporu serileştirilemedi (%s): %w", runID, err)
	}

	tag, err := p.pool.Exec(ctx, `
        UPDATE run_config SET model_validity = $2::jsonb WHERE run_id = $1::uuid`,
		runID.String(), string(payload))
	if err != nil {
		return fmt.Errorf("geçerlilik raporu yazılamadı (%s): %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("geçerlilik raporu yazılamadı: run_config satırı yok (%s)", runID)
	}
	return nil
}

// SetLambda, kalibre edilen λ*'ı yazar (ADR-02).
func (p *Pool) SetLambda(ctx context.Context, runID uuid.UUID, lambda float64) error {
	if !(lambda > 0) {
		return fmt.Errorf("λ yazımı: pozitif olmalı (%g)", lambda)
	}
	tag, err := p.pool.Exec(ctx, `
        UPDATE run_config SET lambda = $2 WHERE run_id = $1::uuid`,
		runID.String(), lambda)
	if err != nil {
		return fmt.Errorf("λ yazılamadı (%s): %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("λ yazılamadı: run_config satırı yok (%s)", runID)
	}
	return nil
}

// RunStatus, bir koşunun yaşam döngüsü durumudur.
type RunStatus struct {
	RunID           uuid.UUID
	Scenario        string
	Seed            int64
	Lambda          *float64
	StartedAt       time.Time
	FinishedAt      *time.Time
	PublishedEvents *int64
	AnalyzedEvents  *int64
	// InspectedRecords, bütünlük akış fazının incelediği kayıt sayısıdır
	// (ADR-31/7). NULL = S4 bu koşuda koşmadı.
	InspectedRecords *int64
	// Morphology, senaryo profilidir (ADR-17).
	Morphology string

	// ─── Köken (provenance) alanları — Faz 2.3, migration 009 ───────────────
	//
	// Bu dört alan "bu koşuyu hangi kod, hangi config üretti?" sorusunu
	// yanıtlar. Pilot ana matrisi (HTS_PILOT_MAIN_MATRIX=true) dördünü de
	// zorunlu kılar; biri eksikse deney fail-closed reddedilir. Varsayılan
	// kipte yokluk tolere edilir, böylece eski koşular üzerinde teşhis
	// çalışmaları yapılabilmeye devam eder.

	// GitSHA, `run_config.git_sha` sütunudur. Faz 2.3 öncesi koşularda
	// "unknown" yazar — yani üretici kod bilinmiyor.
	GitSHA string
	// ModelValidity, ADR-38 geçerlilik raporunun ham JSON'udur.
	// nil = sütun NULL = denetim hiç koşmadı (migration 008 öncesi koşu).
	ModelValidity []byte
	// ConfigJSON, koşuyu üreten senaryonun `config_yaml` JSONB içeriğidir.
	ConfigJSON []byte
	// ConfigHash, calibration.ConfigHashOf() parmak izidir (migration 009).
	// "" = sütun NULL.
	ConfigHash string
	// CodeIdentity, pkg/codeid Identity JSON'udur (migration 009).
	// nil = sütun NULL.
	CodeIdentity []byte
}

// Finished, simülasyonun tamamlanıp tamamlanmadığını bildirir.
func (s RunStatus) Finished() bool { return s.FinishedAt != nil }

// RunStatusOf, koşunun durumunu okur.
func (p *Pool) RunStatusOf(ctx context.Context, runID uuid.UUID) (RunStatus, error) {
	var s RunStatus
	var gitSHA *string
	var configHash *string
	err := p.pool.QueryRow(ctx, `
        SELECT run_id, scenario, morphology, seed, lambda, started_at, finished_at,
               published_events, analyzed_events, inspected_records,
               git_sha, model_validity, config_yaml, config_hash, code_identity
          FROM run_config
         WHERE run_id = $1::uuid`, runID.String()).
		Scan(&s.RunID, &s.Scenario, &s.Morphology, &s.Seed, &s.Lambda, &s.StartedAt, &s.FinishedAt,
			&s.PublishedEvents, &s.AnalyzedEvents, &s.InspectedRecords,
			&gitSHA, &s.ModelValidity, &s.ConfigJSON, &configHash, &s.CodeIdentity)
	if err != nil {
		return RunStatus{}, fmt.Errorf("koşu durumu okunamadı (%s): %w", runID, err)
	}
	if gitSHA != nil {
		s.GitSHA = *gitSHA
	}
	if configHash != nil {
		s.ConfigHash = *configHash
	}
	return s, nil
}

// SetRunProvenance, koşunun köken bilgisini yazar (migration 009, Faz 2.3).
//
// Simülatör koşu başında çağırır. `configHash` aktif senaryonun
// `calibration.ConfigHashOf()` parmak izi, `codeIdentity` ise `pkg/codeid`
// Identity değeridir. İkisi birlikte "bu veriyi hangi kod, hangi parametrelerle
// üretti?" sorusunu yanıtlar ve pilot uyumluluk kapısının dayanağıdır.
//
// Sütunlar yalnızca **ileri** yazılır: eski koşuların NULL kökeni bu yolla
// sonradan doldurulmaz, çünkü o koşuların gerçek kökeni bilinmiyor ve
// uydurulmuş bir hash onları sahte biçimde pilot-uygun yapardı.
func (p *Pool) SetRunProvenance(ctx context.Context, runID uuid.UUID, configHash string, codeIdentity any) error {
	if runID == uuid.Nil {
		return fmt.Errorf("koşu kökeni: run_id boş (ADR-05)")
	}
	if len(configHash) != 64 {
		return fmt.Errorf("koşu kökeni: config_hash 64 haneli SHA-256 olmalı (%d karakter)", len(configHash))
	}
	payload, err := json.Marshal(codeIdentity)
	if err != nil {
		return fmt.Errorf("koşu kökeni: code_identity serileştirilemedi (%s): %w", runID, err)
	}

	tag, err := p.pool.Exec(ctx, `
        UPDATE run_config
           SET config_hash = $2, code_identity = $3::jsonb
         WHERE run_id = $1::uuid`, runID.String(), configHash, string(payload))
	if err != nil {
		return fmt.Errorf("koşu kökeni yazılamadı (%s): %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("koşu kökeni yazılamadı: run_config satırı yok (%s)", runID)
	}
	return nil
}

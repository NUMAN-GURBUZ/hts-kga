# Sonuç Dosyalarının Dizini

**Güncel bilimsel sonuç yalnız [`small-final/`](small-final/FINAL_RESULTS.md) klasöründedir.**
Diğerleri tarihsel kayıttır: geliştirme sürecini belgeler, nihai sonuçlarla
birleştirilmez ve yerlerine kullanılmaz.

## Güncel

| Dosya | İçerik |
|---|---|
| [`small-final/FINAL_RESULTS.md`](small-final/FINAL_RESULTS.md) | 10 koşu (A ve C × 5 seed), M0–M3 karşılaştırması, sınırlılıklar |
| [`small-final/FINAL_AUDIT.md`](small-final/FINAL_AUDIT.md) | Yapay zekâ destekli iç denetim; üçüncü taraf bağımsız denetimi değildir |
| [`demo-script.md`](demo-script.md) | Gösterim metni (A–101 koşusu) |

## Tarihsel referans

| Yol | Ne zaman, ne için | Neden güncel değil |
|---|---|---|
| [`pilot-seed42-r2/`](faz3-pilot-report.md) | Aralık 2026 pilotu: 4 senaryo, 1000 abone, 30 gün, tek seed | Farklı kod sürümü, tek seed. B ve D için eldeki son ölçümdür |
| `pilot-seed42/` | Pilotun ilk denemesi | Reddedildi; kök nedeni migration 011 ile giderildi |
| [`matrix20/runs/A-s42/`](matrix20/A-s42-recovery-report.md) | Bırakılan 80 koşuluk planın tek tamamlanan koşusu (A–42) | Pilot A ile aynı veri; bağımsız kanıt değildir |
| [`delivery-report.md`](delivery-report.md), `experiment0/` | Eylül 2026: tek λ = 1,046875, çok olaylı birleştirme | Sonraki düzeltmeler öncesi |
| [`final-project-review.md`](final-project-review.md) | Temmuz 2026 incelemesi, güncelleme notlarıyla | İlk sürümün durumu |
| `sprint5-report.md` … `sprint8-report.md` | Sprint kapanış raporları | K1'in ilk (tutmayan) ölçümü buradadır |
| `faz23-…` ile `faz35-…`, `readiness-faz32/`, `final-pilot-readiness/`, `secret-removal-*`, `system-readiness-report.md` | Hazırlık, güvenlik ve test kanıtları | Faz bazında kayıt |

## Depoda bulunmayan dosyalar

- **Pilot (`pilot-seed42-r2/exp/`):** olay düzeyindeki sekiz büyük dosya (toplam
  yaklaşık 540 MB) yalnız deney makinesindedir. Özet, kalibrasyon ve günlükler
  depodadır. Büyük dosyaların SHA-256 değerleri
  [`pilot-seed42-r2/99-end/outputs.sha256`](pilot-seed42-r2/99-end/outputs.sha256)
  içindedir; bu yüzden o liste klonda eksik dosya bildirir.
- **A–43:** yarım kalmış koşu. Hiçbir sonuca katılmadı ve depoya eklenmedi.
- **`ablation-A-*`:** ADR-42'nin 100 olaylık ön denemesinin çıktıları. Tablosu
  [ADR-42 §6](../architecture/adr/ADR-42-model-ablation-variants.md)'dadır.

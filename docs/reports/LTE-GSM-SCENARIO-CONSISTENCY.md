# LTE / GSM ve TA Çözünürlüğü Doküman Tutarlılık Kaydı (Faz 2.1 Bölüm 4)

## 1. Onaylanan Bilimsel Karar

- **Ana 2×2 Deney Matrisi (Senaryo A, B, C, D):**
  - **Senaryo A (`configs/urban_ta.yaml`)** ve **Senaryo C (`configs/rural_ta.yaml`)** ortak olarak **LTE Timing Advance (`78.12 m/adım`, `pkg/ta/ta.go`)** kullanır.
  - Böylece `(Kentsel / Kırsal) × (TA Var / TA Yok)` faktöriyel tasarımında morfoloji değişimi ile radyo erişim teknolojisi (4G LTE vs 2G GSM) birbirine karışmaz (*confounding* önlenir).
- **Ayrı GSM Duyarlılık Deneyi (`configs/sensitivity_rural_gsm_ta.yaml`):**
  - **GSM (`550.0 m/adım`, `900/1800 MHz`)** ana matrise dâhil edilmez; yalnızca kaba 2G TA kuantalamasının M1 ve M3 alan daralmasına etkisini ölçen ayrı bir duyarlılık senaryosu olarak tutulur.

## 2. Tespit Edilen Hatalı GSM / 550 m / 554 m İfadeleri ve Koruma Durumu

| Dosya | Satır | Tespit Edilen İfade | Durum / Aksiyon |
|---|---|---|---|
| `tubitak_2209a_gorseller/create_figure3.py` | 236 | Senaryo C kutusunda `• GSM TA Çözünürlüğü (550 m)` | **Resmî teslim edilmiş başvuru dosyasıdır; üzerine YAZILMADI.** |
| `tubitak_2209a_gorseller/sekil3_m90_dogrulama.svg` | 227 | Senaryo C kutusunda `• GSM TA Çözünürlüğü (550 m)` | **Resmî teslim edilmiş başvuru görselidir; üzerine YAZILMADI.** |
| `docs/reports/ADR-42-VALIDATION-AUDIT.md` | 99, 132 | Satır 99: `(R, Q)` yönünün sehven `"kuzey yarısını"` olarak yazılması (gerçekte `y = 1.5·R·r` gereği güney yarı-dilimidir); Satır 132: LTE Senaryo A altında `"TA ölçüm belirsizliği (adım başına ~554 m)"` ifadesi (LTE `78.12 m` yerine eski GSM `553.85 m` metninin karışması) | Geçmiş tarihli denetim kaydı arşiv bütünlüğü için silinmedi; düzeltme bu tutarlılık kaydında belgelenmiştir. |

*(Not: `tubitak_2209a_gorseller/create_figure2.py` ve `sekil2_geometri.svg` içindeki `"LTE: 78,12 m · GSM: 550 m"` ifadeleri genel kuramsal TA formülü açıklaması olup `pkg/ta/ta.go` sabitleriyle uyumludur.)*

## 3. Güncel Bitirme Tezi Görsel ve Metin Önerisi

- Bitirme tezinde resmî başvuru görseli yerine `docs/thesis_visuals/create_figure3_lte.py` tarafından üretilen **`docs/thesis_visuals/sekil3_m90_dogrulama_lte.svg`** kullanılmalıdır.
- Önerilen tez metni açıklaması:
  > *"Ana deney matrisinde (Senaryo A–D), kentsel (UMa) ve kırsal (RMa) morfoloji farkını radyo erişim teknolojisi farkıyla karıştırmamak amacıyla TA-etkin her iki senaryoda da (Senaryo A ve Senaryo C) 3GPP LTE Timing Advance çözünürlüğü ($\Delta d_{\text{LTE}} = 78{,}12\text{ m}$) kullanılmıştır. Yayılım ve geçerlilik sınırları için 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026, Tablo 7.4.1-1: UMa LOS/NLOS $\le 5\text{ km}$, RMa LOS $\le 10\text{ km}$, RMa NLOS $\le 5\text{ km}$; karma destek $\le 5\text{ km}$) esas alınmıştır. 2G GSM Timing Advance çözünürlüğünün ($\Delta d_{\text{GSM}} = 550{,}0\text{ m}$) konum belirsizliğine etkisi ise ana faktöriyel matristen bağımsız bir duyarlılık deneyi (`sensitivity_rural_gsm_ta.yaml`) olarak ayrıca değerlendirilmiştir."*


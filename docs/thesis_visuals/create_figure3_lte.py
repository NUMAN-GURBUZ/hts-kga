# Faz 2.1 Bölüm 4 — Güncel Bitirme Tezi Şekil 3 Üreticisi (LTE 78,12 m Tutarlılığı)
#
# ÖNEMLİ KORUMA NOTU:
# Teslim edilmiş resmî TÜBİTAK 2209-A başvuru dosyaları olan
# `tubitak_2209a_gorseller/create_figure3.py` ve `sekil3_m90_dogrulama.svg`
# dosyalarına KESİNLİKLE dokunulmamıştır. Bu betik, bitirme tezi ve güncel
# akademik dokümanlar için Senaryo A ve Senaryo C'de ortak LTE TA (78,12 m)
# ve 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) <= 5 km in-domain bilgisini kullanan ayrı görseli üretir.
import os

output_dir = os.path.dirname(os.path.abspath(__file__))
os.makedirs(output_dir, exist_ok=True)

svg_content = """<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1440 820" width="1440" height="820" style="background:#ffffff; font-family:'Segoe UI',-apple-system,BlinkMacSystemFont,Roboto,Helvetica,Arial,sans-serif;">
  <defs>
    <filter id="cardShadow" x="-5%" y="-5%" width="110%" height="110%">
      <feDropShadow dx="0" dy="3" stdDeviation="4" flood-color="#0f172a" flood-opacity="0.06"/>
    </filter>
  </defs>

  <!-- Üst Başlık Alanı -->
  <rect x="0" y="0" width="1440" height="80" fill="#f8fafc"/>
  <line x1="0" y1="80" x2="1440" y2="80" stroke="#cbd5e1" stroke-width="1.5"/>
  <text x="50" y="38" font-size="20" font-weight="700" fill="#0f172a">Şekil 3. M@90 Olasılık Bölgesi (Tie-Inclusive HPD) ve Ground Truth Doğrulama Ayrımı</text>
  <text x="50" y="62" font-size="13" font-weight="500" fill="#475569">Bitirme Tezi Güncel Şeması: Abone-Ayrık C/V Bölmesi, LTE TA (78,12 m) Ana Matrisi ve 3GPP TR 38.901 (≤ 5 km) Geçerlilik Çerçevesi</text>
  <rect x="1220" y="24" width="170" height="32" rx="6" fill="#dbeafe"/>
  <text x="1305" y="45" font-size="12" font-weight="600" fill="#1e40af" text-anchor="middle">Güncel Tez Şeması</text>

  <!-- PANEL A: MODEL İÇİ KESTİRİM (Tie-Inclusive HPD) -->
  <g transform="translate(45, 105)">
    <rect width="430" height="630" rx="10" fill="#ffffff" stroke="#2563eb" stroke-width="1.5" filter="url(#cardShadow)"/>
    <path d="M 0 10 C 0 4.5 4.5 0 10 0 L 420 0 C 425.5 0 430 4.5 430 10 L 430 46 L 0 46 Z" fill="#eff6ff"/>
    <line x1="0" y1="46" x2="430" y2="46" stroke="#bfdbfe" stroke-width="1"/>
    <rect x="14" y="12" width="24" height="24" rx="4" fill="#2563eb"/>
    <text x="26" y="28" font-size="12" font-weight="700" fill="#ffffff" text-anchor="middle">A</text>
    <text x="46" y="29" font-size="13.5" font-weight="700" fill="#1e3a8a">MODELİN İÇSEL GÜVEN BÖLGESİ</text>
    <text x="415" y="28" font-size="10.5" font-weight="600" fill="#2563eb" text-anchor="end">Kör Analiz</text>

    <text x="20" y="72" font-size="11.5" font-weight="700" fill="#0f172a">1. Tie-Inclusive HPD Üst-Seviye Kümesi</text>
    <text x="20" y="90" font-size="11" fill="#475569">Ortak 180° aday bölgesinde hücreler yoğunluğa göre sıralanır;</text>
    <text x="20" y="106" font-size="11" fill="#475569">sınır yoğunluğu <tspan font-weight="700" fill="#1d4ed8">p*_α</tspan> ile eşit hücrelerin tamamı dâhil edilir.</text>

    <g transform="translate(20, 125)">
      <rect width="390" height="150" rx="6" fill="#f8fafc" stroke="#e2e8f0" stroke-width="1"/>
      <text x="15" y="22" font-size="10.5" font-weight="700" fill="#334155">C_α = { c ∈ R : P(c) ≥ p*_α }  (Yön Yanlılığı Yoktur)</text>
      <rect x="30" y="45" width="22" height="85" fill="#1d4ed8" rx="2"/>
      <rect x="58" y="55" width="22" height="75" fill="#2563eb" rx="2"/>
      <rect x="86" y="65" width="22" height="65" fill="#3b82f6" rx="2"/>
      <rect x="114" y="75" width="22" height="55" fill="#60a5fa" rx="2"/>
      <rect x="142" y="85" width="22" height="45" fill="#93c5fd" rx="2"/>
      <rect x="170" y="92" width="22" height="38" fill="#93c5fd" rx="2"/>
      <rect x="198" y="98" width="22" height="32" fill="#bfdbfe" rx="2"/>
      <rect x="226" y="98" width="22" height="32" fill="#bfdbfe" rx="2"/>
      <rect x="254" y="112" width="18" height="18" fill="#cbd5e1" rx="2"/>
      <rect x="278" y="116" width="18" height="14" fill="#e2e8f0" rx="2"/>
      <rect x="302" y="120" width="18" height="10" fill="#e2e8f0" rx="2"/>
      <rect x="326" y="123" width="18" height="7" fill="#e2e8f0" rx="2"/>
      <rect x="350" y="125" width="18" height="5" fill="#e2e8f0" rx="2"/>
      <line x1="250" y1="35" x2="250" y2="135" stroke="#dc2626" stroke-width="1.8" stroke-dasharray="4,3"/>
      <text x="253" y="46" font-size="9.5" font-weight="700" fill="#dc2626">p*_0.90 Eşiği</text>
      <line x1="20" y1="130" x2="380" y2="130" stroke="#94a3b8" stroke-width="1"/>
      <text x="130" y="144" font-size="9.5" font-weight="700" fill="#1d4ed8">Seçilen Hücreler (Gerçek Kütle ≥ 0,90)</text>
      <text x="310" y="144" font-size="9" fill="#64748b">Kalan</text>
    </g>

    <text x="20" y="300" font-size="11.5" font-weight="700" fill="#0f172a">2. Mekânsal M@90 Bölgesinin Oluşumu</text>
    <text x="20" y="318" font-size="11" fill="#475569">M0 tam destek bölgesini verirken M1–M3 kanıt bileşenleri</text>
    <text x="20" y="334" font-size="11" fill="#475569">(LTE TA halkası + 3GPP RF/komşu baskınlığı) alanı daraltır.</text>

    <g transform="translate(20, 350)">
      <rect width="390" height="160" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
      <path d="M 110 50 C 170 30, 240 40, 270 70 C 290 100, 260 130, 200 135 C 150 140, 90 120, 85 90 Z" fill="#dbeafe" stroke="#2563eb" stroke-width="2"/>
      <text x="180" y="85" font-size="12" font-weight="700" fill="#1e40af" text-anchor="middle">M@90 Kestirim Bölgesi</text>
      <text x="180" y="102" font-size="9.5" fill="#2563eb" text-anchor="middle">Ortak 180° Destek · r_max ≤ 5 km (In-Domain)</text>
    </g>

    <rect x="20" y="525" width="390" height="85" rx="6" fill="#f1f5f9" stroke="#cbd5e1" stroke-width="1"/>
    <text x="30" y="545" font-size="11" font-weight="700" fill="#1e293b">Centroid ve MAP Ayrımı:</text>
    <text x="30" y="563" font-size="10.5" fill="#475569">• M0 tekbiçimli dağılımında mod tekil değildir; Centroid bir</text>
    <text x="40" y="579" font-size="10.5" fill="#475569">MAP tahmini değil, tam desteğin sonsal beklenen değeridir.</text>
    <text x="30" y="597" font-size="10.5" font-weight="600" fill="#b91c1c">• Analiz çekirdeği Ground Truth konumunu GÖRMEZ (K6).</text>
  </g>

  <!-- PANEL B: DIŞSAL DOĞRULAMA (BAĞIMSIZ VAL ABONELERİ) -->
  <g transform="translate(505, 105)">
    <rect width="430" height="630" rx="10" fill="#ffffff" stroke="#d97706" stroke-width="1.5" filter="url(#cardShadow)"/>
    <path d="M 0 10 C 0 4.5 4.5 0 10 0 L 420 0 C 425.5 0 430 4.5 430 10 L 430 46 L 0 46 Z" fill="#fffbeb"/>
    <line x1="0" y1="46" x2="430" y2="46" stroke="#fde68a" stroke-width="1"/>
    <rect x="14" y="12" width="24" height="24" rx="4" fill="#d97706"/>
    <text x="26" y="28" font-size="12" font-weight="700" fill="#ffffff" text-anchor="middle">B</text>
    <text x="46" y="29" font-size="13.5" font-weight="700" fill="#92400e">GROUND TRUTH İLE DIŞSAL DOĞRULAMA</text>
    <text x="415" y="28" font-size="10.5" font-weight="600" fill="#d97706" text-anchor="end">C_abone ∩ V_abone = ∅</text>

    <text x="20" y="72" font-size="11.5" font-weight="700" fill="#0f172a">1. Bağımsız 'V' Abone Kümesinde Kapsama Testi</text>
    <text x="20" y="90" font-size="11" fill="#475569">Kalibrasyonda hiç görülmemiş doğrulama abonelerinin</text>
    <text x="20" y="106" font-size="11" fill="#475569">gerçek konumu sınanır: <tspan font-weight="700" fill="#d97706">hücre(p_true) ∈ C_0.90 ?</tspan></text>

    <g transform="translate(20, 125)">
      <rect width="390" height="150" rx="6" fill="#f0fdf4" stroke="#86efac" stroke-width="1.2"/>
      <rect x="15" y="12" width="130" height="20" rx="3" fill="#16a34a"/>
      <text x="80" y="26" font-size="10" font-weight="700" fill="#ffffff" text-anchor="middle">DURUM 1: KAPSANDI</text>
      <text x="155" y="27" font-size="11" font-weight="700" fill="#166534">p_true ∈ M@90 (Başarılı)</text>
      <path d="M 60 70 C 90 50, 140 60, 160 85 C 170 110, 140 130, 100 130 C 70 130, 45 110, 45 90 Z" fill="#dbeafe" stroke="#2563eb" stroke-width="1.5"/>
      <circle cx="110" cy="90" r="6" fill="#dc2626" stroke="#ffffff" stroke-width="2"/>
      <text x="125" y="94" font-size="10.5" font-weight="700" fill="#dc2626">p_true</text>
      <text x="210" y="75" font-size="10.5" fill="#14532d">• Gerçek konum HPD bölgesi</text>
      <text x="220" y="90" font-size="10.5" fill="#14532d">içinde yer alır.</text>
      <text x="210" y="110" font-size="10" font-weight="600" fill="#16a34a">➔ Olay-Mikro ve Abone-Makro +1</text>
    </g>

    <g transform="translate(20, 290)">
      <rect width="390" height="150" rx="6" fill="#fef2f2" stroke="#fca5a5" stroke-width="1.2"/>
      <rect x="15" y="12" width="145" height="20" rx="3" fill="#dc2626"/>
      <text x="87" y="26" font-size="10" font-weight="700" fill="#ffffff" text-anchor="middle">DURUM 2: KAPSANAMADI</text>
      <text x="170" y="27" font-size="11" font-weight="700" fill="#991b1b">p_true ∉ M@90 (Iskalama)</text>
      <path d="M 60 70 C 90 50, 140 60, 160 85 C 170 110, 140 130, 100 130 C 70 130, 45 110, 45 90 Z" fill="#dbeafe" stroke="#2563eb" stroke-width="1.5"/>
      <circle cx="185" cy="115" r="6" fill="#dc2626" stroke="#ffffff" stroke-width="2"/>
      <text x="195" y="119" font-size="10.5" font-weight="700" fill="#dc2626">p_true</text>
      <text x="210" y="70" font-size="10.5" fill="#7f1d1d">• Gerçek konum %90 konturu</text>
      <text x="220" y="85" font-size="10.5" fill="#7f1d1d">dışında kalır.</text>
      <text x="210" y="105" font-size="10" font-weight="600" fill="#dc2626">➔ Abone-kümeli bootstrap %95 GA</text>
      <text x="220" y="120" font-size="10" font-weight="600" fill="#dc2626">ile belirsizlik ölçülür.</text>
    </g>

    <rect x="20" y="455" width="390" height="155" rx="6" fill="#fffbeb" stroke="#fde68a" stroke-width="1"/>
    <text x="30" y="478" font-size="11.5" font-weight="700" fill="#92400e">İstatistiksel Değerlendirme Protokolü:</text>
    <text x="30" y="500" font-size="10.5" fill="#78350f">• M0–M3 aynı 'V' olay kümesinde eşit koşullarda değerlendirilir.</text>
    <rect x="30" y="510" width="370" height="26" rx="4" fill="#ffffff" stroke="#cbd5e1"/>
    <text x="215" y="527" font-size="10.5" font-weight="700" fill="#0f172a" text-anchor="middle">Event-Micro Coverage + Subscriber-Macro Coverage (Cluster CI)</text>
    <text x="30" y="555" font-size="10.5" fill="#78350f">• B0 (360° daire) ve B1 (65° sektör) deterministik taban</text>
    <text x="40" y="572" font-size="10.5" fill="#78350f">çizgileri M0–M3 olasılıksal modellerinden ayrı raporlanır.</text>
    <text x="30" y="595" font-size="10" font-weight="600" fill="#b45309">➔ Olay bağımsızlığı varsayılmaz; abone kümesi korunur.</text>
  </g>

  <!-- PANEL C: ANA DENEY MATRİSİ (LTE 78,12 m TUTARLILIĞI) -->
  <g transform="translate(965, 105)">
    <rect width="430" height="630" rx="10" fill="#ffffff" stroke="#16a34a" stroke-width="1.5" filter="url(#cardShadow)"/>
    <path d="M 0 10 C 0 4.5 4.5 0 10 0 L 420 0 C 425.5 0 430 4.5 430 10 L 430 46 L 0 46 Z" fill="#f0fdf4"/>
    <line x1="0" y1="46" x2="430" y2="46" stroke="#bbf7d0" stroke-width="1"/>
    <rect x="14" y="12" width="24" height="24" rx="4" fill="#16a34a"/>
    <text x="26" y="28" font-size="12" font-weight="700" fill="#ffffff" text-anchor="middle">C</text>
    <text x="46" y="29" font-size="13.5" font-weight="700" fill="#14532d">KALİBRASYON VE ANA DENEY MATRİSİ</text>
    <text x="415" y="28" font-size="10.5" font-weight="600" fill="#16a34a" text-anchor="end">2×2 Faktöriyel</text>

    <text x="20" y="72" font-size="11.5" font-weight="700" fill="#0f172a">1. Model Bazlı Kalibrasyon Kabul Protokolü ('C' Kümesi)</text>
    <text x="20" y="90" font-size="11" fill="#475569">M2 ve M3 modelleri her morfolojide ayrı kalibre edilir;</text>
    <text x="20" y="106" font-size="11" fill="#475569">hedefi (≥ 0,90) karşılayan en küçük λ* seçilir:</text>

    <g transform="translate(20, 120)">
      <rect width="390" height="52" rx="6" fill="#f0fdf4" stroke="#86efac" stroke-width="1"/>
      <circle cx="20" cy="26" r="6" fill="#16a34a"/>
      <text x="35" y="22" font-size="11" font-weight="700" fill="#14532d">TargetMet (Tam Uyum: 0 ≤ Aşım ≤ 0,005)</text>
      <text x="35" y="38" font-size="10" fill="#166534">ε_λ = 0,01 yakınsamış · AcceptableForExperiment = true</text>

      <rect y="60" width="390" height="52" rx="6" fill="#fffbeb" stroke="#fde68a" stroke-width="1"/>
      <circle cx="20" cy="86" r="6" fill="#d97706"/>
      <text x="35" y="82" font-size="11" font-weight="700" fill="#92400e">DiscreteStraddle (Ayrık Basamak Sıçraması)</text>
      <text x="35" y="98" font-size="10" fill="#b45309">Yalnızca CAL abone-kümeli %95 GA ile uyumluysa kabul edilir</text>

      <rect y="120" width="390" height="52" rx="6" fill="#fef2f2" stroke="#fca5a5" stroke-width="1"/>
      <circle cx="20" cy="146" r="6" fill="#dc2626"/>
      <text x="35" y="142" font-size="11" font-weight="700" fill="#991b1b">Reddedilen Kalibrasyon (Hedef Altı veya Aşırı Sıçrama)</text>
      <text x="35" y="158" font-size="10" fill="#b91c1c">Hedef altı alt uç (&lt; 0,90) hiçbir zaman seçilmez</text>
    </g>

    <text x="20" y="320" font-size="11.5" font-weight="700" fill="#0f172a">2. Ana Deneyde Sınanacak 4 Senaryo (Ortak RAT: LTE)</text>
    <text x="20" y="338" font-size="11" fill="#475569">Morfoloji × TA etkisi saf olarak ölçülür (GSM ayrı duyarlılıktır):</text>

    <g transform="translate(20, 350)">
      <rect width="188" height="64" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
      <text x="12" y="20" font-size="11" font-weight="700" fill="#1e293b">Senaryo A (Kentsel, TA'lı)</text>
      <text x="12" y="36" font-size="9.5" fill="#475569">• UMa (LOS/NLOS ≤ 5 km)</text>
      <text x="12" y="50" font-size="9.5" font-weight="600" fill="#1d4ed8">• LTE TA Çözünürlüğü (78,12 m)</text>

      <rect x="202" y="0" width="188" height="64" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
      <text x="214" y="20" font-size="11" font-weight="700" fill="#1e293b">Senaryo B (Kentsel, TA'sız)</text>
      <text x="214" y="36" font-size="9.5" fill="#475569">• UMa (LOS/NLOS ≤ 5 km)</text>
      <text x="214" y="50" font-size="9.5" fill="#475569">• TA Yok (M1 = M0, M3 = M2)</text>

      <rect y="72" width="188" height="64" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
      <text x="12" y="92" font-size="11" font-weight="700" fill="#1e293b">Senaryo C (Kırsal, TA'lı)</text>
      <text x="12" y="108" font-size="9.5" fill="#475569">• RMa Karma (Destek ≤ 5 km)</text>
      <text x="12" y="122" font-size="9.5" font-weight="600" fill="#1d4ed8">• LTE TA Çözünürlüğü (78,12 m)</text>

      <rect x="202" y="72" width="188" height="64" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
      <text x="214" y="92" font-size="11" font-weight="700" fill="#1e293b">Senaryo D (Kırsal, TA'sız)</text>
      <text x="214" y="108" font-size="9.5" fill="#475569">• RMa Karma (Destek ≤ 5 km)</text>
      <text x="214" y="122" font-size="9.5" fill="#475569">• TA Yok (M1 = M0, M3 = M2)</text>
    </g>

    <rect x="20" y="500" width="390" height="110" rx="6" fill="#f0fdf4" stroke="#bbf7d0" stroke-width="1"/>
    <text x="30" y="522" font-size="11" font-weight="700" fill="#14532d">Ayrılan Duyarlılık Deneyleri (Ana Matris Dışı):</text>
    <text x="30" y="542" font-size="10" fill="#166534">1. GSM 2G TA Duyarlılığı: 550,0 m adım (`sensitivity_rural_gsm_ta.yaml`)</text>
    <text x="30" y="560" font-size="10" fill="#166534">2. Out-of-Domain RMa Duyarlılığı: 30,9 km (`sensitivity_rural_*_out_of_domain.yaml`)</text>
    <text x="30" y="582" font-size="9.5" font-weight="600" fill="#15803d">Resmî TÜBİTAK başvuru dosyaları arşiv bütünlüğü için korunmuştur.</text>
  </g>

  <rect x="45" y="750" width="1350" height="48" rx="6" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>
  <text x="60" y="771" font-size="11" font-weight="700" fill="#334155">Metodolojik Not:</text>
  <text x="165" y="771" font-size="11" fill="#475569">Bu şema Faz 2.1 bilimsel kararlarını yansıtan güncel bitirme tezi tasarım diyagramıdır; deneysel sayısal sonuç içermez.</text>
  <text x="60" y="788" font-size="11" fill="#475569">3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 uyarınca RMa LOS ≤ 10 km ve RMa NLOS ≤ 5 km olduğundan karma kırsal ana deney desteği 5 km ile sınırlandırılmıştır.</text>
</svg>
"""

svg_file = os.path.join(output_dir, "sekil3_m90_dogrulama_lte.svg")
with open(svg_file, "w", encoding="utf-8") as f:
    f.write(svg_content)
print(f"Saved updated thesis SVG: {svg_file}")


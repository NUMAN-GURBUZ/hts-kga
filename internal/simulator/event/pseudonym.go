// T-E02-15 — Abone ve cihaz takma adları (E-08, ADR-15).
//
// Kayıtlarda gerçek kimlik bulunmaz: hem `hts_records` hem raporlar yalnızca
// HMAC-SHA256 ile üretilmiş takma adlar taşır.
//
// # İki aşama, tek nedenle
//
// Simülatörde gerçek bir MSISDN yoktur; ajanın sıra numarası vardır. Yine de
// önce **deterministik sahte bir MSISDN** üretilir (905XXXXXXXXX), sonra o
// HMAC'lenir. Doğrudan `agent_id` HMAC'lemek de çalışırdı ama:
//
//   - S6 bütünlük kuralları ve raporlar gerçek bir numara biçimi üzerinde
//     çalışmış olur; şema ve sorgular üretim verisiyle aynı şekli görür,
//   - takma adın girdisi, gerçek bir sistemde ne olacaksa ona benzer kalır —
//     tasarımın savunulabilirliği artar.
//
// # Tuz
//
// HMAC anahtarı `.env`'deki `HMAC_SALT` değerinden gelir; config dosyasında
// **değildir** (plan BÖLÜM L). Aynı tuzla aynı ajan her koşuda aynı takma adı
// alır — K10 için gereklidir. Tuz değişirse tüm takma adlar değişir, bu
// beklenen davranıştır.
package event

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"unicode"
)

// SaltEnvVar, HMAC tuzunun okunacağı ortam değişkenidir (plan BÖLÜM L).
const SaltEnvVar = "HMAC_SALT"

// KeyVersionEnvVar, gizli tuzdan türetilmeyen, açıkça yönetilen anahtar sürüm
// etiketinin okunacağı ortam değişkenidir (Faz 1.3 Bölüm 6).
//
// Neden `HMAC(HMAC_SALT, probe)` YERİNE açık `HMAC_KEY_VERSION` kullanılır:
//   - Tuzdan türetilen sabit bir PRF etiketi, farklı ortamlarda/yayınlarda aynı
//     tuzla üretilmiş veri kümelerinin birbirine bağlanabilmesine (cross-dataset
//     linkability) ve düşük entropili bir tuz seçilmişse çevrimdışı sözlük
//     doğrulama kâhinine (offline dictionary oracle) yol açar.
//   - `HMAC_KEY_VERSION` (ör. "v1", "exp-2026-v1") gizli tuzla hiçbir matematiksel
//     bağ taşımaz; sıfır bilgi sızdırır ve yanlışlıkla ham tuzun kendisinin
//     verilmesi durumunda fail-closed olarak reddedilir.
const KeyVersionEnvVar = "HMAC_KEY_VERSION"

// DefaultKeyVersion, ortamda `HMAC_KEY_VERSION` belirtilmediğinde kullanılan
// gizli olmayan varsayılan sürüm etiketidir.
const DefaultKeyVersion = "v1"

// minSaltLen, kabul edilen en kısa tuzdur.
//
// 32 bayt, HMAC-SHA256'nın blok boyutunun altındaki anahtarların sıfırla
// doldurulduğu aralığın dışında kalır; kısa bir tuz takma adı tahmin
// edilebilir kılardı.
const minSaltLen = 32

// msisdnCountryPrefix, üretilen sahte numaraların ülke ve operatör önekidir.
//
// 90 (TR) + 5 (mobil) + 3 haneli operatör kodu yerine sabit "50" kullanılır:
// gerçek bir operatöre işaret etmemesi kasıtlıdır.
const msisdnCountryPrefix = "9050"

// Pseudonymizer, ajan kimliklerinden takma ad üretir.
//
// Değişmezdir; eşzamanlı kullanımda güvenlidir.
type Pseudonymizer struct {
	salt       []byte
	keyVersion string
}

// ValidateKeyVersion, açıkça yönetilen `HMAC_KEY_VERSION` etiketinin geçerli,
// kısa ve gizli `HMAC_SALT` değerinden bağımsız olduğunu doğrular.
func ValidateKeyVersion(keyVersion string, rawSalt []byte) (string, error) {
	v := strings.TrimSpace(keyVersion)
	if v == "" {
		v = DefaultKeyVersion
	}
	if len(v) > 32 {
		return "", fmt.Errorf("takma ad: %s en fazla 32 karakter olmalı (%d karakter; gizli anahtar yazmayın)",
			KeyVersionEnvVar, len(v))
	}
	for _, r := range v {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("takma ad: %s boşluk veya kontrol karakteri içeremez", KeyVersionEnvVar)
		}
	}
	if len(rawSalt) > 0 && v == strings.TrimSpace(string(rawSalt)) {
		return "", fmt.Errorf("takma ad: %s gizli %s değeriyle aynı olamaz", KeyVersionEnvVar, SaltEnvVar)
	}
	return v, nil
}

// ResolveKeyVersionFromEnv, ortam değişkenlerinden gizli olmayan `HMAC_KEY_VERSION`
// etiketini güvenli biçimde çözümler (ham `HMAC_SALT` değerini döndürmez).
func ResolveKeyVersionFromEnv(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	return ValidateKeyVersion(getenv(KeyVersionEnvVar), []byte(getenv(SaltEnvVar)))
}

// NewPseudonymizer, verilen tuzla varsayılan sürüm etiketli (`v1`) üretici kurar.
func NewPseudonymizer(salt []byte) (*Pseudonymizer, error) {
	return NewPseudonymizerWithVersion(salt, DefaultKeyVersion)
}

// NewPseudonymizerWithVersion, verilen tuz ve açık anahtar sürüm etiketiyle üretici kurar.
func NewPseudonymizerWithVersion(salt []byte, keyVersion string) (*Pseudonymizer, error) {
	if len(salt) < minSaltLen {
		return nil, fmt.Errorf("takma ad: tuz en az %d bayt olmalı (%d bayt verildi) — "+
			"%s ortam değişkenini ayarlayın", minSaltLen, len(salt), SaltEnvVar)
	}
	kv, err := ValidateKeyVersion(keyVersion, salt)
	if err != nil {
		return nil, err
	}
	return &Pseudonymizer{
		salt:       append([]byte(nil), salt...),
		keyVersion: kv,
	}, nil
}

// NewPseudonymizerFromEnv, tuzu ve açık anahtar sürüm etiketini ortamdan okuyarak kurar.
func NewPseudonymizerFromEnv() (*Pseudonymizer, error) {
	salt := os.Getenv(SaltEnvVar)
	if salt == "" {
		return nil, fmt.Errorf("takma ad: %s ortam değişkeni boş — .env dosyasını kontrol edin",
			SaltEnvVar)
	}
	return NewPseudonymizerWithVersion([]byte(salt), os.Getenv(KeyVersionEnvVar))
}

// MSISDN, ajan kimliğinden deterministik sahte telefon numarası üretir.
//
// Biçim: 9050 + 8 hane (ajan kimliğinden). 1000 ajanlık koşuda çakışma yoktur;
// sıra numarası doğrudan kullanıldığı için tersine çevrilebilir — gizlilik
// takma adın kendisinden değil, HMAC'ten gelir.
func MSISDN(agentID int) string {
	return fmt.Sprintf("%s%08d", msisdnCountryPrefix, agentID)
}

// IMEI, ajan kimliğinden deterministik sahte cihaz kimliği üretir.
//
// 15 hanelidir; enjeksiyon kural 5 (sahtecilik) cihaz değişimini bu alan
// üzerinden modeller, bu yüzden NULL bırakılmaz.
func IMEI(agentID int) string {
	return fmt.Sprintf("35%013d", agentID)
}

// PseudoMSISDN, abone takma adını döndürür (hts_records.pseudo_msisdn).
//
// Kafka'da `hts.records` anahtarı da budur: aynı abonenin tüm kayıtları aynı
// partition'a düşer, böylece S4'ün hız/yörünge kuralları sıra görebilir.
func (p *Pseudonymizer) PseudoMSISDN(agentID int) string {
	return p.digest(MSISDN(agentID))
}

// PseudoIMEI, cihaz takma adını döndürür (hts_records.pseudo_imei).
func (p *Pseudonymizer) PseudoIMEI(agentID int) string {
	return p.digest(IMEI(agentID))
}

// PseudoIMEIFor, verilen cihaz kimliğinin takma adını döndürür.
//
// Enjeksiyon kural 5, ajanın kendi cihazı yerine başka bir cihaz kimliği
// yazar; bu yüzden ham değeri alan bir giriş noktası gerekir.
func (p *Pseudonymizer) PseudoIMEIFor(imei string) string {
	return p.digest(imei)
}

// KeyVersion, açıkça yönetilen ve gizli `HMAC_SALT` değerinden matematiksel
// olarak tamamen bağımsız olan anahtar sürüm etiketini (`HMAC_KEY_VERSION`,
// örn. "v1") döndürür. Tuzdan türetilmiş hiçbir özet/PRF içermez.
func (p *Pseudonymizer) KeyVersion() string {
	if p.keyVersion == "" {
		return DefaultKeyVersion
	}
	return p.keyVersion
}

// digest, HMAC-SHA256 alıp onaltılık gösterime çevirir.
//
// Çıktı 64 karakterdir ve şemadaki VARCHAR(64) sınırına tam oturur.
func (p *Pseudonymizer) digest(value string) string {
	mac := hmac.New(sha256.New, p.salt)
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

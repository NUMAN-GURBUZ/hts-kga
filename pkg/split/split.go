// Package split, sentetik aboneleri kalibrasyon ('C') ve doğrulama ('V')
// kümelerine ayırır.
//
// # Tek Kanonik Kimlik Sözleşmesi (`pseudo_msisdn`, Faz 1.2)
//
// Üretim ve deney boru hattının tamamında (`event.Builder` → `ground_truth`,
// `driver.Consumer` → `sampling.Policy`, `calibration` ve `ablation`) kullanılan
// **tek kanonik bölme kimliği** `hts_records.pseudo_msisdn` (HMAC-SHA256 abone
// takma adı) değeridir.
//
// Ayrı bir `agent_id` hash isim uzayı (`OfAgent`) bilinçli olarak **sunulmaz**:
// iki farklı kimlik türünün iki ayrı özet uzayına sahip olması, aynı abonenin
// iki bileşende farklı kümelere atanması riskini doğururdu. Tek kanonik kimlik
// sayesinde:
//
//	C_subscribers ∩ V_subscribers = ∅   ⟺   C_agents ∩ V_agents = ∅
//
// garantisi derleme zamanında kilitlenir.
//
// # HMAC_SALT ve Çoklu Tohum (Multi-Seed) Davranışı
//
//   - `pseudo_msisdn = HMAC-SHA256(HMAC_SALT, MSISDN(agent_id))` olduğundan,
//     bölme sonucu koşu tohumu (`seed`) yanında kullanılan `HMAC_SALT` değerine
//     de dolaylı olarak bağlıdır: `HMAC_SALT` değiştirilirse takma adlar ve
//     dolayısıyla C/V ataması değişir. Aynı koşu içinde simülatör ve analiz
//     motoru aynı `hts_records.pseudo_msisdn` dizgesini okuduğu için aralarında
//     sapma oluşması imkânsızdır.
//   - Ham `HMAC_SALT` anahtarı veya tuzdan türetilmiş sabit bir PRF özeti
//     hiçbir zaman loglara, manifeste veya veritabanına yazılmaz; tuz sürümünü
//     izlemek için açıkça yönetilen, gizli olmayan `HMAC_KEY_VERSION` etiketi
//     (`Pseudonymizer.KeyVersion`) kullanılır.
//   - Farklı bağımsız simülasyon tohumlarında (`seed_1 ≠ seed_2`), `seed` 8
//     baytlık big-endian sonek olarak SHA-256 özetine katıldığından abone
//     atamaları istatistiksel olarak bağımsız 80/20 dağılır (~0,32 geçiş oranı).
//
// # Dondurulmuş tanım (v2)
//
//	u     = SHA-256( "hts-split-v2:sub:" ‖ pseudo_msisdn ‖ seed_be[8] )[0:8] → [0,1)
//	bölüm = u < calibration_ratio ? 'C' : 'V'
package split

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
)

const (
	// Version, kalibrasyon ve deney meta verilerinde saklanan veri bölme
	// sözleşmesi sürümüdür.
	Version = "subscriber-sha256-v2"

	// ModeSubscriber, kanonik `pseudo_msisdn` tabanlı abone bazlı bölme kipidir.
	ModeSubscriber = "subscriber_pseudo_msisdn"

	domainSubscriber = "hts-split-v2:sub:"
)

// ErrInvalidSubscriberKey, boş, yalnızca boşluk içeren veya kontrol/boşluk
// karakteri barındıran geçersiz abone kimliklerinde döndürülür (fail-closed).
var ErrInvalidSubscriberKey = errors.New("bölümleme: abone kimliği (pseudo_msisdn) boş veya geçersiz")

// ValidateSubscriberKey, kanonik abone kimliğinin (`pseudo_msisdn`) boş
// olmadığını ve boşluk/kontrol karakteri içermediğini doğrular.
func ValidateSubscriberKey(subscriberKey string) error {
	if subscriberKey == "" || strings.TrimSpace(subscriberKey) == "" {
		return ErrInvalidSubscriberKey
	}
	for _, r := range subscriberKey {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("%w: boşluk veya kontrol karakteri içeremez", ErrInvalidSubscriberKey)
		}
	}
	return nil
}

// Partition, bir abonenin (ve tüm olaylarının) düştüğü kümedir.
type Partition byte

const (
	// Calibration, λ'nın aranacağı kümedir (ADR-02).
	Calibration Partition = 'C'
	// Validation, nihai ölçümün yapılacağı bağımsız kümedir (K1–K3, ADR-42).
	Validation Partition = 'V'
)

// Valid, bölümün tanımlı olup olmadığını bildirir.
func (p Partition) Valid() bool { return p == Calibration || p == Validation }

// String, bölümün tek harfli gösterimini döndürür.
func (p Partition) String() string {
	if !p.Valid() {
		return fmt.Sprintf("Partition(%d)", byte(p))
	}
	return string(byte(p))
}

// DefaultCalibrationRatio, plan BÖLÜM L'deki calibration.split_ratio
// varsayılanıdır (80/20).
const DefaultCalibrationRatio = 0.80

const (
	mantissaShift = 12
	mantissaScale = 1.0 / (1 << 52)
)

// Splitter, sabit tohum ve kalibrasyon oranına bağlı kanonik abone bölümleyicisidir.
type Splitter struct {
	seed      int64
	seedBytes [8]byte
	ratio     float64
}

// New, koşu tohumu ve kalibrasyon oranından bir bölümleyici kurar.
func New(seed int64, calibrationRatio float64) (Splitter, error) {
	if math.IsNaN(calibrationRatio) || calibrationRatio < 0 || calibrationRatio > 1 {
		return Splitter{}, fmt.Errorf(
			"bölümleme: kalibrasyon oranı [0,1] aralığında olmalı (%g)", calibrationRatio)
	}
	s := Splitter{seed: seed, ratio: calibrationRatio}
	binary.BigEndian.PutUint64(s.seedBytes[:], uint64(seed))
	return s, nil
}

// Seed, bölümleyicinin koşu tohumunu döndürür.
func (s Splitter) Seed() int64 { return s.seed }

// Ratio, kalibrasyon oranını döndürür.
func (s Splitter) Ratio() float64 { return s.ratio }

// AssignSubscriber, kararlı abone takma adından (`pseudo_msisdn`) abonenin
// bölümünü güvenli biçimde döndürür; geçersiz veya boş anahtarı reddeder (fail-closed).
func (s Splitter) AssignSubscriber(subscriberKey string) (Partition, error) {
	if err := ValidateSubscriberKey(subscriberKey); err != nil {
		return 0, err
	}
	if s.uniformValidated(subscriberKey) < s.ratio {
		return Calibration, nil
	}
	return Validation, nil
}

// OfSubscriber, doğrulanmış kararlı abone takma adının (`pseudo_msisdn`) hangi
// kümeye düştüğünü döndürür. Geçersiz anahtar programlama hatasıdır ve panikler;
// dış girdi sınırlarında `AssignSubscriber` kullanılmalıdır.
func (s Splitter) OfSubscriber(subscriberKey string) Partition {
	if s.UniformSubscriber(subscriberKey) < s.ratio {
		return Calibration
	}
	return Validation
}

// UniformSubscriber, abone takma adının [0,1) aralığındaki deterministik
// bölümleme koordinatını döndürür.
func (s Splitter) UniformSubscriber(subscriberKey string) float64 {
	if err := ValidateSubscriberKey(subscriberKey); err != nil {
		panic(fmt.Sprintf("split: UniformSubscriber geçersiz anahtar ile çağrıldı: %v", err))
	}
	return s.uniformValidated(subscriberKey)
}

func (s Splitter) uniformValidated(subscriberKey string) float64 {
	h := sha256.New()
	_, _ = h.Write([]byte(domainSubscriber))
	_, _ = h.Write([]byte(subscriberKey))
	_, _ = h.Write(s.seedBytes[:])
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	v := binary.BigEndian.Uint64(sum[:8])
	return float64(v>>mantissaShift) * mantissaScale
}

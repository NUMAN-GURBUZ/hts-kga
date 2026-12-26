// Topic adlarının çözümü — Faz 2.4 Bölüm 3.
//
// # Kapatılan açık
//
// Topic adları derleme sabiti olduğu için entegrasyon testleri **üretim
// topic'lerini** kullanıyordu: `hts.records` ve `hts.groundtruth`. Testler
// işlevsel olarak geçiyordu ve DB tarafı Faz 2.3'te ayrı `hts_kga_test`
// veritabanına alınmıştı, ama Kafka tarafında ayrım yoktu. Sonuçları:
//
//   - Test mesajları üretim topic'lerinde kalıyordu. Analiz motoru ya da
//     bütünlük servisi daha sonra ayağa kalktığında, pilot koşusuna ait
//     olmayan run_id'li mesajları tüketip onlar için estimate üretebilirdi.
//   - Bir test tüketici grubu üretim offset'lerini ilerletebilirdi.
//   - "Testler üretim verisine dokunmuyor" iddiası Kafka için kanıtlanamıyordu.
//
// # Karar
//
// Topic adları çalışma zamanında çözülür. Üretim varsayılanları DEĞİŞMEDİ;
// değişen tek şey, bir önek verildiğinde adların ondan türetilmesidir.
//
//	HTS_KAFKA_TOPIC_PREFIX=hts.test.<run>.   → hts.test.<run>.records
//	                                            hts.test.<run>.groundtruth
//	(tanımsız)                                → hts.records · hts.groundtruth
//
// # Fail-closed test kipi
//
// `HTS_KAFKA_TEST_MODE=1` verildiğinde önek ZORUNLUDUR ve `hts.test.` ile
// başlamak zorundadır. Önek yoksa veya üretim adını gösteriyorsa çözüm
// **hata döner** — üretim topic'lerine sessizce geri düşmek, kapatılmak
// istenen açığın ta kendisidir.
package kafka

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Topic adları (plan C.2, scripts/kafka-setup.sh ile birebir).
//
// Bu iki sabit ÜRETİM adlarıdır ve değişmez. Yapılandırılabilirlik
// `Topics`/`TopicsFromEnv` üzerinden sağlanır; sabitler varsayılan olarak
// kalır ki önek verilmediğinde davranış bugünküyle aynı olsun.
const (
	// TopicRecords, operatör kayıtlarıdır. Anahtar: pseudo_msisdn.
	//
	// Anahtar seçimi keyfi değildir: aynı abonenin tüm kayıtları aynı
	// partition'a düşer, böylece S4'ün hız ve yörünge kuralları kayıtları
	// sırayla görebilir. Rastgele anahtarda sıra partition'lar arasına
	// dağılır ve ardışıklık kaybolurdu.
	TopicRecords = "hts.records"

	// TopicGroundTruth, gerçek konum kayıtlarıdır. Anahtar: agent_id.
	//
	// S2 ve S4 principal'leri bu topic'e ACL ile kapalıdır (kör test,
	// katman 1).
	TopicGroundTruth = "hts.groundtruth"
)

// TestTopicPrefix, test topic'lerinin zorunlu önek kökü.
//
// Tek bir köke bağlanması bilinçlidir: temizlik ve ACL kuralları "bu ad
// gerçekten bir test topic'i mi?" sorusunu tek bir dize karşılaştırmasıyla
// yanıtlayabilir. Serbest önek, üretim adını da "önek" sayabilirdi.
const TestTopicPrefix = "hts.test."

// EnvTopicPrefix, topic önekini taşıyan ortam değişkenidir.
const EnvTopicPrefix = "HTS_KAFKA_TOPIC_PREFIX"

// EnvTestMode, fail-closed test kipini açan ortam değişkenidir.
const EnvTestMode = "HTS_KAFKA_TEST_MODE"

// topicSuffixRecords / topicSuffixGroundTruth, önekli adların son parçasıdır.
const (
	topicSuffixRecords     = "records"
	topicSuffixGroundTruth = "groundtruth"
)

// validTopicRe, Kafka'nın kabul ettiği karakter kümesidir.
var validTopicRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)

// Topics, bir koşumun kullanacağı topic adlarıdır.
//
// Değişmezdir; eşzamanlı kullanımda güvenlidir.
type Topics struct {
	// Records, HTS kayıtlarının topic'i.
	Records string
	// GroundTruth, gerçek konum kayıtlarının topic'i.
	GroundTruth string
}

// ProductionTopics, üretim adlarını döndürür.
func ProductionTopics() Topics {
	return Topics{Records: TopicRecords, GroundTruth: TopicGroundTruth}
}

// TopicsForPrefix, verilen önekten topic adları türetir.
//
// Önek boşsa üretim adları döner.
func TopicsForPrefix(prefix string) Topics {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return ProductionTopics()
	}
	return Topics{
		Records:     prefix + topicSuffixRecords,
		GroundTruth: prefix + topicSuffixGroundTruth,
	}
}

// IsProduction, adların üretim topic'leri olduğunu bildirir.
func (t Topics) IsProduction() bool {
	return t.Records == TopicRecords || t.GroundTruth == TopicGroundTruth
}

// IsTest, her iki adın da test önekiyle başladığını bildirir.
//
// "Herhangi biri" değil "her ikisi": yarı izole bir yapılandırma izole
// değildir ve en tehlikeli hâldir — bir topic test, diğeri üretim.
func (t Topics) IsTest() bool {
	return strings.HasPrefix(t.Records, TestTopicPrefix) &&
		strings.HasPrefix(t.GroundTruth, TestTopicPrefix)
}

// All, iki adı dilim olarak döndürür (topic kurulumu ve temizlik için).
func (t Topics) All() []string { return []string{t.Records, t.GroundTruth} }

// Validate, adların Kafka için geçerli ve birbirinden farklı olduğunu denetler.
func (t Topics) Validate() error {
	for _, name := range t.All() {
		if !validTopicRe.MatchString(name) {
			return fmt.Errorf("kafka topic adı geçersiz: %q (izinli: [a-zA-Z0-9._-], 1-249 karakter)", name)
		}
	}
	if t.Records == t.GroundTruth {
		// Aynı topic, kör testi anlamsız kılardı: ground truth ile HTS
		// kayıtları aynı akışta taşınırsa ACL ayrımı yapılamaz.
		return fmt.Errorf("kafka topic adları aynı olamaz (%q): kayıt ve ground truth ayrı akışlarda taşınır", t.Records)
	}
	return nil
}

// String, günlük için okunabilir gösterimdir.
func (t Topics) String() string {
	return fmt.Sprintf("records=%s groundtruth=%s", t.Records, t.GroundTruth)
}

// TopicsFromEnv, ortam değişkenlerinden topic adlarını çözer.
//
// Davranış:
//
//	test kipi kapalı, önek yok   → üretim adları
//	test kipi kapalı, önek var   → önekten türetilmiş adlar
//	test kipi AÇIK,   önek yok   → HATA (fail-closed)
//	test kipi AÇIK,   önek var ama `hts.test.` ile başlamıyor → HATA
//
// `getenv` nil ise `os.Getenv` kullanılır (testler enjekte edebilir).
func TopicsFromEnv(getenv func(string) string) (Topics, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	prefix := strings.TrimSpace(getenv(EnvTopicPrefix))
	testMode := isTruthyEnv(getenv(EnvTestMode))

	if testMode {
		if prefix == "" {
			return Topics{}, fmt.Errorf(
				"kafka test kipi: %s zorunludur ama tanımlı değil — üretim topic'lerine "+
					"(%s / %s) geri düşülmez (fail-closed, Faz 2.4)",
				EnvTopicPrefix, TopicRecords, TopicGroundTruth)
		}
		if !strings.HasPrefix(prefix, TestTopicPrefix) {
			return Topics{}, fmt.Errorf(
				"kafka test kipi: %s=%q %q ile başlamalıdır — test topic'leri tek bir kökten "+
					"türetilir ki temizlik ve ACL kuralları onları üretimden ayırt edebilsin",
				EnvTopicPrefix, prefix, TestTopicPrefix)
		}
	}

	t := TopicsForPrefix(prefix)
	if err := t.Validate(); err != nil {
		return Topics{}, err
	}
	if testMode && !t.IsTest() {
		// Buraya normalde düşülmez; önek denetimi zaten garanti eder. Yine de
		// bırakıldı: sözleşme değişirse sessizce üretime düşmek yerine durur.
		return Topics{}, fmt.Errorf(
			"kafka test kipi: çözülen adlar test topic'i değil (%s)", t)
	}
	return t, nil
}

// isTruthyEnv, bayrak değerini yorumlar.
func isTruthyEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "evet":
		return true
	}
	return false
}

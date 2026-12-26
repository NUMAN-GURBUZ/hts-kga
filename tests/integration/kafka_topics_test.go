package integration

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

// Kafka test topic izolasyonu — Faz 2.4 Bölüm 3.
//
// # Kapatılan açık
//
// Entegrasyon testleri üretim topic'lerini (`hts.records`,
// `hts.groundtruth`) kullanıyordu. İşlevsel olarak geçiyorlardı ama:
//
//   - Test mesajları üretim topic'lerinde kalıyordu. Daha sonra ayağa kalkan
//     bir analiz motoru, pilot koşusuna ait OLMAYAN run_id'li mesajları
//     tüketip onlar için estimate üretebilirdi.
//   - Bir test tüketici grubu üretim offset'lerini ilerletebilirdi.
//   - "Testler üretim verisine dokunmuyor" iddiası Kafka için kanıtlanamıyordu.
//
// # Çözüm
//
// Her test KENDİ topic'lerini kurar: `hts.test.<uuid>.records` ve
// `hts.test.<uuid>.groundtruth`. Topic adları `kafka.TopicsFromEnv` ile
// çözülür ve `HTS_KAFKA_TEST_MODE=1` altında önek yoksa çözüm **hata verir**
// — üretim adlarına sessiz geri düşüş yoktur.
//
// Temizlik yalnızca `hts.test.` önekiyle başlayan adları siler; ad denetimi
// silmeden ÖNCE yapılır.

// envKafkaTestPrefix, Makefile'ın verdiği test önekidir.
const envKafkaTestPrefix = kafka.EnvTopicPrefix

// testTopicSet, bir testin kendi topic'leridir.
type testTopicSet struct {
	kafka.Topics
	admin *kadm.Client
}

// requireTestTopics, teste özel topic'leri çözer, oluşturur ve temizliğini kurar.
//
// Fail-closed: `HTS_KAFKA_TEST_MODE` açık değilse ya da önek `hts.test.` ile
// başlamıyorsa test DURUR. Atlanmaz — atlamak, izolasyonun kurulu olmadığı
// bir ortamda testlerin yeşil görünmesine yol açardı.
func requireTestTopics(t *testing.T) testTopicSet {
	t.Helper()

	brokers := requireKafka(t)

	// 1) Ortam sözleşmesini doğrula. Bu çağrı, test kipinde üretim adlarına
	//    geri düşmeyi reddeden kodun ta kendisidir.
	envTopics, err := kafka.TopicsFromEnv(os.Getenv)
	if err != nil {
		t.Fatalf("kafka topic izolasyonu kurulamadı: %v\n"+
			"entegrasyon testleri `make test-integration` ile koşturulmalıdır "+
			"(HTS_KAFKA_TEST_MODE=1 ve HTS_KAFKA_TOPIC_PREFIX=%s… verir)", err, kafka.TestTopicPrefix)
	}
	if envTopics.IsProduction() {
		t.Fatalf("kafka topic izolasyonu YOK: çözülen adlar üretim topic'leri (%s)", envTopics)
	}

	// 2) Teste özel benzersiz önek: aynı koşumdaki testler birbirinin
	//    mesajlarını görmemeli.
	base := strings.TrimSpace(os.Getenv(envKafkaTestPrefix))
	unique := base + strings.ReplaceAll(uuid.NewString(), "-", "")[:12] + "."
	topics := kafka.TopicsForPrefix(unique)
	if err := topics.Validate(); err != nil {
		t.Fatalf("test topic adları geçersiz: %v", err)
	}
	if !topics.IsTest() {
		t.Fatalf("test topic adları %q ile başlamıyor: %s", kafka.TestTopicPrefix, topics)
	}

	// 3) Topic'leri oluştur (broker'da auto-create kapalı).
	opts, err := kafka.ClientOptions(brokers, kafka.CredentialsFromEnv())
	if err != nil {
		t.Fatalf("kafka istemci seçenekleri: %v", err)
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		t.Fatalf("kafka admin bağlantısı: %v", err)
	}
	admin := kadm.NewClient(cl)
	t.Cleanup(cl.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := admin.CreateTopics(ctx, 4, -1, nil, topics.All()...)
	if err != nil {
		t.Fatalf("test topic'leri oluşturulamadı: %v", err)
	}
	for _, r := range resp {
		if r.Err != nil && !strings.Contains(r.Err.Error(), "already exists") {
			t.Fatalf("test topic'i oluşturulamadı (%s): %v", r.Topic, r.Err)
		}
	}

	// 4) Temizlik — ad denetimi SİLMEDEN ÖNCE.
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, name := range topics.All() {
			if !strings.HasPrefix(name, kafka.TestTopicPrefix) {
				// Buraya düşülmesi imkânsız olmalı; yine de bırakıldı:
				// yanlış bir ad üretilirse üretim topic'i SİLİNMEZ.
				t.Errorf("temizlik reddedildi: %q test öneki (%q) taşımıyor",
					name, kafka.TestTopicPrefix)
				continue
			}
			if _, err := admin.DeleteTopics(c, name); err != nil {
				t.Logf("test topic'i silinemedi (%s): %v — kalıcı artık bırakılıyor", name, err)
			}
		}
	})

	t.Logf("test topic'leri: %s", topics)
	return testTopicSet{Topics: topics, admin: admin}
}

// productionOffsets, üretim topic'lerinin uç offset'lerini okur.
//
// Dönen eşleme `topic/partition → offset` biçimindedir. Topic yoksa boş döner.
func productionOffsets(t *testing.T, admin *kadm.Client) map[string]int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	out := map[string]int64{}
	ends, err := admin.ListEndOffsets(ctx, kafka.TopicRecords, kafka.TopicGroundTruth)
	if err != nil {
		t.Fatalf("üretim topic offset'leri okunamadı: %v", err)
	}
	ends.Each(func(o kadm.ListedOffset) {
		if o.Err != nil {
			return
		}
		out[fmt.Sprintf("%s/%d", o.Topic, o.Partition)] = o.Offset
	})
	return out
}

// TestKafkaIsolation_TestTopicsAreUsed, izolasyonun kurulu olduğunu ve
// çözülen adların üretim adları OLMADIĞINI sınar.
func TestKafkaIsolation_TestTopicsAreUsed(t *testing.T) {
	ts := requireTestTopics(t)

	if ts.IsProduction() {
		t.Fatalf("test üretim topic'lerini kullanıyor: %s", ts.Topics)
	}
	if !ts.IsTest() {
		t.Fatalf("topic adları test öneki taşımıyor: %s", ts.Topics)
	}
	for _, name := range ts.All() {
		if name == kafka.TopicRecords || name == kafka.TopicGroundTruth {
			t.Errorf("test topic'i üretim adıyla çakışıyor: %s", name)
		}
	}
	if ts.Records == ts.GroundTruth {
		t.Error("kayıt ve ground truth aynı topic'e düşüyor — ACL ayrımı yapılamaz")
	}
}

// TestKafkaIsolation_FailsClosedWithoutPrefix, test kipinde önek yoksa
// çözümün ÜRETİME GERİ DÜŞMEDİĞİNİ sınar.
//
// Bu testin önemi: izolasyonun kendisi bir koda dayanıyor ve o kodun
// gevşetilmesi sessizce fark edilmezdi.
func TestKafkaIsolation_FailsClosedWithoutPrefix(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"test kipi açık, önek yok", map[string]string{
			kafka.EnvTestMode: "1",
		}},
		{"test kipi açık, önek üretim adı", map[string]string{
			kafka.EnvTestMode:    "1",
			kafka.EnvTopicPrefix: "hts.",
		}},
		{"test kipi açık, önek yanlış kök", map[string]string{
			kafka.EnvTestMode:    "1",
			kafka.EnvTopicPrefix: "deneme.",
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := kafka.TopicsFromEnv(func(k string) string { return tc.env[k] })
			if err == nil {
				t.Fatalf("çözüm hata vermedi ve %s döndürdü — fail-closed değil", got)
			}
			t.Logf("reddedildi: %v", err)
		})
	}

	// Test kipi KAPALI iken üretim adları meşrudur: üretim servisleri böyle koşar.
	prod, err := kafka.TopicsFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatalf("test kipi kapalıyken çözüm başarısız: %v", err)
	}
	if !prod.IsProduction() {
		t.Errorf("test kipi kapalıyken üretim adları beklenirdi: %s", prod)
	}
}

// TestKafkaIsolation_ProductionTopicsUntouched, bir test akışının üretim
// topic'lerine mesaj YAZMADIĞINI offset karşılaştırmasıyla kanıtlar
// (Bölüm 3.6).
func TestKafkaIsolation_ProductionTopicsUntouched(t *testing.T) {
	ts := requireTestTopics(t)

	before := productionOffsets(t, ts.admin)
	if len(before) == 0 {
		t.Log("uyarı: üretim topic'leri yok ya da offset okunamadı — " +
			"karşılaştırma boş kümeler üzerinden yapılacak")
	}

	// Test topic'ine gerçek mesaj yaz.
	brokers := requireKafka(t)
	producer, err := kafka.NewProducer(brokers)
	if err != nil {
		t.Fatalf("kafka.NewProducer: %v", err)
	}
	defer producer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	msgs := make([]kafka.Message, 0, 20)
	for i := 0; i < 10; i++ {
		msgs = append(msgs,
			kafka.Message{Topic: ts.Records, Key: []byte("sub"), Value: []byte(`{"t":"rec"}`)},
			kafka.Message{Topic: ts.GroundTruth, Key: []byte("agent"), Value: []byte(`{"t":"gt"}`)},
		)
	}
	if err := producer.Publish(ctx, msgs...); err != nil {
		t.Fatalf("test topic'ine yayın: %v", err)
	}

	// Test topic'lerine gerçekten yazıldı mı?
	testEnds, err := ts.admin.ListEndOffsets(ctx, ts.All()...)
	if err != nil {
		t.Fatalf("test topic offset'leri: %v", err)
	}
	var written int64
	testEnds.Each(func(o kadm.ListedOffset) {
		if o.Err == nil {
			written += o.Offset
		}
	})
	if written != int64(len(msgs)) {
		t.Errorf("test topic'lerinde %d mesaj görünüyor, %d yazıldı", written, len(msgs))
	}

	// Üretim offset'leri DEĞİŞMEMELİ.
	after := productionOffsets(t, ts.admin)
	for key, off := range after {
		if prev, ok := before[key]; !ok {
			t.Errorf("üretim topic partition'ı testten sonra belirdi: %s (offset %d)", key, off)
		} else if off != prev {
			t.Errorf("ÜRETİM TOPIC'İ DEĞİŞTİ: %s offset %d → %d (test üretime yazdı)",
				key, prev, off)
		}
	}
	for key := range before {
		if _, ok := after[key]; !ok {
			t.Errorf("üretim topic partition'ı kayboldu: %s", key)
		}
	}
	t.Logf("üretim offset'leri değişmedi (%d partition denetlendi) · test topic'lerine %d mesaj yazıldı",
		len(before), written)
}

// TestKafkaIsolation_ProductionWriteIsDeniedByBroker, izolasyonun yalnızca
// adlandırma sözleşmesine değil **broker yetkisine** dayandığını kanıtlar.
//
// Faz 2.4'te `svc_test` principal'inin üretim topic'lerindeki Read/Write
// ACL'leri kaldırıldı (`scripts/kafka-setup.sh`). Describe korundu: offset
// kanıtı onu gerektiriyor ve meta veri mesaj içeriği açığa çıkarmaz.
//
// Yani bir test yanlışlıkla üretim topic adını kullansa bile broker reddeder.
// Adlandırmaya güvenen bir izolasyon, bir satırlık hatayla delinebilirdi.
func TestKafkaIsolation_ProductionWriteIsDeniedByBroker(t *testing.T) {
	brokers := requireKafka(t)
	if !kafka.CredentialsFromEnv().Enabled() {
		t.Skip("SASL kimliği tanımlı değil; ACL denetimi anlamsız (broker yetki uygulamıyor)")
	}

	producer, err := kafka.NewProducer(brokers)
	if err != nil {
		t.Fatalf("kafka.NewProducer: %v", err)
	}
	defer producer.Close()

	for _, topic := range []string{kafka.TopicRecords, kafka.TopicGroundTruth} {
		t.Run(topic, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			err := producer.Publish(ctx, kafka.Message{
				Topic: topic,
				Key:   []byte("izolasyon-denetimi"),
				Value: []byte(`{"t":"bu mesaj uretime YAZILMAMALI"}`),
			})
			if err == nil {
				t.Fatalf("svc_test üretim topic'ine (%s) YAZABİLDİ — ACL izolasyonu delinmiş; "+
					"make seed-kafka koşturulmuş mu?", topic)
			}
			// Yetki hatası beklenir; başka bir hata da yazmayı engeller ama
			// gerekçesi farklıdır ve görünür olmalıdır.
			msg := err.Error()
			if !strings.Contains(strings.ToUpper(msg), "AUTHORIZ") &&
				!strings.Contains(strings.ToUpper(msg), "UNKNOWN_TOPIC") {
				t.Logf("yazma reddedildi ama gerekçe yetki hatası görünmüyor: %v", err)
			}
			t.Logf("reddedildi (%s): %v", topic, err)
		})
	}
}

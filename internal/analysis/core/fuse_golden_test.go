package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"testing"

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ─── Birleştirme altın vektörü (AC13) ─────────────────────────────────────────
//
// # Neden ızgaranın tamamı saklanmıyor
//
// Bir birleşik posterior on binlerce hücre taşır; hepsini dosyaya gömmek testi
// okunamaz kılar ve bir hücrelik kaymayı bile anlamsız bir diff'e çevirir.
// Bunun yerine üç düzeyde özet saklanır:
//
//	sayısal   d, hücre sayısı, α, entropi, en yüksek kütle
//	geometrik kontur alanları ve merkez
//	kimlik    tüm (hücre, kütle) çiftlerinin SHA-256 özeti
//
// Özet, kütlenin **bit düzeyinde** değişmediğini garanti eder (hash), ama
// bir regresyon olduğunda hangi boyutta olduğunu da söyler (sayısal alanlar).

// massDigest, kütle haritasının sıra-bağımsız kriptografik özetidir.
//
// Hücreler (r, q) sırasına dizilir ve kütleler IEEE-754 bit deseniyle
// yazılır: ondalık gösterime çevirmek, son bitlerdeki bir değişikliği
// gizleyebilirdi.
func massDigest(m map[geo.Axial]float64) string {
	cells := make([]geo.Axial, 0, len(m))
	for c := range m {
		cells = append(cells, c)
	}
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].R != cells[j].R {
			return cells[i].R < cells[j].R
		}
		return cells[i].Q < cells[j].Q
	})

	h := sha256.New()
	buf := make([]byte, 8)
	for _, c := range cells {
		binary.BigEndian.PutUint64(buf, uint64(int64(c.Q)))
		h.Write(buf)
		binary.BigEndian.PutUint64(buf, uint64(int64(c.R)))
		h.Write(buf)
		binary.BigEndian.PutUint64(buf, math.Float64bits(m[c]))
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fuseGolden, saklanan altın değerlerdir.
//
// # Bu sayılar nereden geliyor
//
// Şebeke `buildNetwork(urbanProfile())` ile deterministik olarak kurulur
// (109 site × 3 sektör, sabit kafes). Kayıtlar envanterin ilk sitesinin iki
// sektöründen, TA'sız. λ ve arama genişliği aşağıda açıkça yazılıdır.
//
// Değerler bir kez üretilip DONDURULMUŞTUR. Değişmeleri, `Estimate`,
// `Contours`, `Polygonize`, ızgara ya da birleştirme matematiğinden birinin
// değiştiği anlamına gelir — hangisi olduğu sayısal alanlardan okunur.
type fuseGoldenCase struct {
	name string
	// Girdi
	cellIdx        []int
	taValues       []*int
	lambda         float64
	searchWidthDeg float64
	alpha          AlphaModel
	// Beklenen
	distinct   int
	cellCount  int
	alphaUsed  float64
	digest     string
	entropy    float64
	peakMass   float64
	c90AreaKM2 float64
}

// # Vektörler ADR-39 ile YENİDEN DONDURULDU (2026-09-02)
//
// `DefaultOptions`ın `IncludeAngular` varsayılanı `true` → `false` oldu, yani
// kütle formu `w_ang · w_rad · w_nbr`'den `w_rad · w_nbr`'ye geçti. Kütle
// haritaları bu yüzden değişti — **beklenen** bir golden değişikliğidir,
// bir regresyon değil.
//
//	                        eski (w_ang açık)   yeni (w_ang kapalı)
//	d=1  entropi                  6,06490            6,28136
//	     C90 km²                 24,1957            30,6678
//	d=2  entropi                  3,58376            3,60615
//	     C90 km²                  1,79498            1,84938
//	d=2 α  entropi                5,60557            5,62163
//	     C90 km²                 14,1945            14,5752
//
// Yön tutarlıdır: `w_ang` kütleyi hüzme eksenine sıkıştırıyordu; kalkınca
// posterior yayvanlaşıyor (entropi ↑) ve konturlar büyüyor (alan ↑).
// Hücre sayıları DEĞİŞMEDİ (1095 / 366 / 366): arama bölgesi ve TA halkaları
// `w_ang`'dan bağımsızdır, değişen yalnızca bölge içindeki ağırlıklardır.

func TestFuse_GoldenVectors(t *testing.T) {
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)

	cases := []fuseGoldenCase{
		{
			name: "d=1 · TA yok", cellIdx: []int{0}, taValues: []*int{nil},
			lambda: 1.046875, searchWidthDeg: 180,
			distinct: 1, alphaUsed: 1, cellCount: 1095,
			digest:  "5cdd127705cde53b31aa36e96f29027a6150cc1f63b7070a6588a41a53f31c6f",
			entropy: 6.28135852540036, peakMass: 0.00894036808415876,
			c90AreaKM2: 30.6678363772352,
		},
		{
			name: "d=2 · aynı site · TA yok", cellIdx: []int{0, 1}, taValues: []*int{nil, nil},
			lambda: 1.046875, searchWidthDeg: 180,
			distinct: 2, alphaUsed: 1, cellCount: 366,
			digest:  "d5a323074371ea89bf82443bbb8249ace6bdaeac817186aa38a7a66d61502ac1",
			entropy: 3.60615284970066, peakMass: 0.0779645924344307,
			c90AreaKM2: 1.84937568806523,
		},
		{
			name: "d=2 · α = 0,265 (Faz 3A-2 ölçümü)", cellIdx: []int{0, 1}, taValues: []*int{nil, nil},
			lambda: 1.046875, searchWidthDeg: 180,
			alpha:    AlphaModel{ByDistinct: map[int]float64{2: 0.265}},
			distinct: 2, alphaUsed: 0.265, cellCount: 366,
			digest:  "a6c74cae27facac7049a620d98c40790724784a33c4c8f3f654ae190b48b2568",
			entropy: 5.6216349985717, peakMass: 0.0128125267573624,
			c90AreaKM2: 14.5752388535846,
		},
	}

	for i := range cases {
		tc := cases[i]
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(p)
			cfg.Lambda = tc.lambda
			opts := FuseOptions{Options: DefaultOptions(cfg, 8), Alpha: tc.alpha}
			opts.SearchWidthDeg = tc.searchWidthDeg

			recs := make([]Record, len(tc.cellIdx))
			for j, idx := range tc.cellIdx {
				recs[j] = obsRecord(inv, idx, tc.taValues[j])
			}

			got, err := Fuse(Timed(recs), inv, grid, opts)
			if err != nil {
				t.Fatalf("Fuse: %v", err)
			}
			shapes, err := FusedShapes(got, inv, grid, []float64{0.90})
			if err != nil {
				t.Fatalf("FusedShapes: %v", err)
			}

			digest := massDigest(got.Mass)
			ent := entropy(got.Mass)
			peak := 0.0
			for _, v := range got.Mass {
				if v > peak {
					peak = v
				}
			}

			// Altın değer henüz yazılmamışsa üret ve rapor et.
			if tc.digest == "" {
				t.Logf("ALTIN DEĞER ÜRETİLDİ — koda yazılmalı:\n"+
					"  cellCount:  %d,\n  digest:     %q,\n  entropy:    %.15g,\n"+
					"  peakMass:   %.15g,\n  c90AreaKM2: %.15g,",
					got.CellCount, digest, ent, peak, shapes[0].AreaKM2)
				return
			}

			if got.DistinctCount != tc.distinct {
				t.Errorf("d = %d, %d bekleniyordu", got.DistinctCount, tc.distinct)
			}
			if got.Alpha != tc.alphaUsed {
				t.Errorf("α = %g, %g bekleniyordu", got.Alpha, tc.alphaUsed)
			}
			if got.CellCount != tc.cellCount {
				t.Errorf("hücre sayısı %d, %d bekleniyordu", got.CellCount, tc.cellCount)
			}
			if digest != tc.digest {
				t.Errorf("kütle özeti değişti:\n  bulunan  %s\n  beklenen %s\n"+
					"  (entropi %.9g vs %.9g · tepe %.9g vs %.9g · C90 %.9g vs %.9g km²)",
					digest, tc.digest, ent, tc.entropy, peak, tc.peakMass,
					shapes[0].AreaKM2, tc.c90AreaKM2)
			}
			if math.Abs(shapes[0].AreaKM2-tc.c90AreaKM2) > 1e-9 {
				t.Errorf("C90 alanı %.9g km², %.9g bekleniyordu", shapes[0].AreaKM2, tc.c90AreaKM2)
			}
		})
	}
}

var _ = fmt.Sprintf

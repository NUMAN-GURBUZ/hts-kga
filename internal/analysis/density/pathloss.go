// Package density, olasılık kütlesinin ağırlık bileşenlerini üretir:
// açısal (w_ang), radyal (w_rad) ve komşu kısıtı (w_nbr).
//
// Paketin tamamı **deterministiktir**: gölgelemenin gerçekleşmiş değerini
// bilmez, yalnızca envanterdeki parametrelerden ve σ_eff'ten olasılık
// hesaplar (ADR-03, ADR-19). Bu bilgi asimetrisi çalışmanın ana iddiasıdır;
// ADR-20 import kısıtı onu kod düzeyinde korur.
package density

import (
	"errors"
	"fmt"
	"math"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ErrOutOfDomain, 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 LOS/NLOS geçerlilik
// sınırlarını aşan bir hücre veya aday nokta saptandığında döndürülen hatadır.
var ErrOutOfDomain = errors.New("out-of-domain 3GPP yayılım modeli kullanımı")

// MixedPathLossDB, LOS durumu bilinmeyen bir bağ için yol kaybını döndürür
// (ADR-19).
//
// Hesabın kendisi internal/rf içindedir: aynı karışım, simülatörün r_max
// önhesabında da (T-E02-05) kullanılır. İki taraf ayrı yazsaydı arama bölgesi
// ile kapsama olasılığı ayrışırdı — bu sarmalayıcı, çağrı yerini analiz
// katmanında okunur tutar.
func MixedPathLossDB(model rf.PathLossModel, link rf.Link, utHeightM float64) float64 {
	return rf.MixedPathLossDB(model, link, utHeightM)
}

// ReceivedPowerDBm, gölgelemesiz alınan gücü döndürür:
//
//	P(p) = EIRP − PL_karışım(d) − A_hüzme(φ, θ)
//
// ADR-03'ün Δ(p) marjı ve ADR-18'in kapsama olasılığı bu değerden hesaplanır.
// Gölgeleme kasten dâhil değildir: analiz gerçekleşmiş değeri bilmez, onun
// dağılımını (σ_eff) kullanır.
func ReceivedPowerDBm(cell params.Cell, p geo.Point, utHeightM float64) float64 {
	d := p.Sub(cell.Site)
	d2D := math.Hypot(d.X, d.Y)

	link := rf.Link{
		D2DM:    d2D,
		HBSm:    cell.AntHeightM,
		HUTm:    utHeightM,
		FreqMHz: cell.FreqMHz,
	}
	pathLoss := MixedPathLossDB(cell.Model, link, utHeightM)

	offAxis := 0.0
	if d.X != 0 || d.Y != 0 {
		offAxis = rf.WrapAngleDeg(rf.BearingDeg(d.X, d.Y) - cell.AzimuthDeg)
	}
	elevation := rf.ElevationDeg(cell.AntHeightM-utHeightM, d2D)
	beamLoss := rf.AntennaAttenuationDB(offAxis, elevation, cell.BeamWidthDeg, cell.TiltDeg)

	return cell.EIRPdBm - pathLoss - beamLoss
}

// ReceivedPowerDBmChecked, strict model-validity açıkken bağın hem LOS hem NLOS
// bileşenlerinin 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 geçerlilik aralığında olduğunu
// doğruladıktan sonra gölgelemesiz alınan gücü döndürür.
//
// Out-of-domain bir hücre veya aday noktaya LOS/NLOS ağırlığı hesaplanarak
// sessizce devam edilmesine izin vermez (Faz 2.1 Bölüm 2).
func ReceivedPowerDBmChecked(cell params.Cell, p geo.Point, utHeightM float64) (float64, error) {
	d := p.Sub(cell.Site)
	d2D := math.Hypot(d.X, d.Y)

	// clampDistance TR 38.901 alt sınırı olan 10 m'nin altını kırptığından,
	// geçerlilik kontrolü modelin fiilen çalıştığı mesafede yapılır.
	evalD2D := d2D
	if evalD2D < cell.Model.Range().MinD2DM {
		evalD2D = cell.Model.Range().MinD2DM
	}

	link := rf.Link{
		D2DM:    evalD2D,
		HBSm:    cell.AntHeightM,
		HUTm:    utHeightM,
		FreqMHz: cell.FreqMHz,
	}
	if err := rf.CheckMixedValidity(cell.Model, link); err != nil {
		return 0, fmt.Errorf("%w (hücre %s): %v", ErrOutOfDomain, cell.ID, err)
	}

	pathLoss := MixedPathLossDB(cell.Model, rf.Link{
		D2DM:    d2D,
		HBSm:    cell.AntHeightM,
		HUTm:    utHeightM,
		FreqMHz: cell.FreqMHz,
	}, utHeightM)

	offAxis := 0.0
	if d.X != 0 || d.Y != 0 {
		offAxis = rf.WrapAngleDeg(rf.BearingDeg(d.X, d.Y) - cell.AzimuthDeg)
	}
	elevation := rf.ElevationDeg(cell.AntHeightM-utHeightM, d2D)
	beamLoss := rf.AntennaAttenuationDB(offAxis, elevation, cell.BeamWidthDeg, cell.TiltDeg)

	return cell.EIRPdBm - pathLoss - beamLoss, nil
}

// NormalCDF, standart normal dağılım fonksiyonudur Φ(x).
//
// ADR-03 ve ADR-18'in ortak yapı taşıdır. erfc üzerinden hesaplanır: doğrudan
// seri açılımı uç değerlerde duyarlılık kaybeder.
func NormalCDF(x float64) float64 {
	return 0.5 * math.Erfc(-x/math.Sqrt2)
}

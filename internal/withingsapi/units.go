package withingsapi

import (
	"encoding/json"
	"math/big"
)

const (
	UnitsMetric   = "metric"
	UnitsImperial = "imperial"
)

var unitsParam = Param{Name: "units", Type: "string",
	Enum: []EnumValue{
		{Value: UnitsMetric, Description: "kg, m, °C, m/s as Withings sends them"},
		{Value: UnitsImperial, Description: "lb, in (with feet_inches), °F, ft/s; the metric value stays in each record"},
	},
	Description: "Unit system of the decoded values. Default: metric. With imperial, every converted record also carries " +
		"metric:{value,unit} next to raw; percentages, bpm, mmHg and unitless values are never converted."}

type MetricValue struct {
	Value json.Number `json:"value"`
	Unit  string      `json:"unit"`
}

type FeetInches struct {
	Feet   int64       `json:"feet"`
	Inches json.Number `json:"inches"`
}

type conversion struct {
	unit   string
	factor *big.Rat
	offset *big.Rat
}

func rat(s string) *big.Rat {
	r, _ := new(big.Rat).SetString(s)
	return r
}

const imperialPlaces = 2

var imperialConversions = map[string]conversion{
	"kg":  {"lb", new(big.Rat).Inv(rat("0.45359237")), new(big.Rat)},
	"m":   {"in", new(big.Rat).Inv(rat("0.0254")), new(big.Rat)},
	"°C":  {"°F", rat("9/5"), rat("32")},
	"m/s": {"ft/s", new(big.Rat).Inv(rat("0.3048")), new(big.Rat)},
}

func unitsOf(value string) string {
	if value == UnitsImperial {
		return UnitsImperial
	}
	return UnitsMetric
}

func roundedHundredths(r *big.Rat) *big.Int {
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(imperialPlaces), nil)))
	num := new(big.Int).Abs(scaled.Num())
	den := scaled.Denom()
	q := new(big.Int).Add(new(big.Int).Mul(num, big.NewInt(2)), den)
	q.Quo(q, new(big.Int).Mul(den, big.NewInt(2)))
	if scaled.Sign() < 0 {
		q.Neg(q)
	}
	return q
}

func convertValue(value json.Number, unit, units string) (json.Number, string, *FeetInches, bool) {
	conv, convertible := imperialConversions[unit]
	if units != UnitsImperial || !convertible {
		return value, unit, nil, false
	}
	r, parsed := new(big.Rat).SetString(value.String())
	if !parsed {
		return value, unit, nil, false
	}
	r.Mul(r, conv.factor).Add(r, conv.offset)
	hundredths := roundedHundredths(r)
	var parts *FeetInches
	if conv.unit == "in" && hundredths.Sign() >= 0 {
		feet, inches := new(big.Int).QuoRem(hundredths, big.NewInt(1200), new(big.Int))
		parts = &FeetInches{Feet: feet.Int64(), Inches: Decimal(json.Number(inches.String()), -imperialPlaces)}
	}
	return Decimal(json.Number(hundredths.String()), -imperialPlaces), conv.unit, parts, true
}

func convertMeasure(m *Measure, units string) {
	value, unit, parts, converted := convertValue(m.Value, m.Unit, units)
	if !converted {
		return
	}
	m.Metric = &MetricValue{Value: m.Value, Unit: m.Unit}
	m.Value, m.Unit, m.FeetInches = value, unit, parts
}

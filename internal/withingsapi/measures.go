package withingsapi

import (
	"bytes"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MeasureType describes one `measure getmeas` measure type: the stable key the
// curated commands use and the unit of the decoded value.
type MeasureType struct {
	ID   int    `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Unit string `json:"unit"`
}

// MeasureTypes is every type the vendor spec lists (docs/API-ENDPOINTS.md
// section 9). Units marked "code" are classifications, not quantities. A test
// keeps this table in step with the registry's meastype enum.
var MeasureTypes = []MeasureType{
	{1, "weight", "Weight", "kg"},
	{4, "height", "Height", "m"},
	{5, "fat_free_mass", "Fat Free Mass", "kg"},
	{6, "fat_ratio", "Fat Ratio", "%"},
	{8, "fat_mass_weight", "Fat Mass Weight", "kg"},
	{9, "diastolic_bp", "Diastolic Blood Pressure", "mmHg"},
	{10, "systolic_bp", "Systolic Blood Pressure", "mmHg"},
	{11, "heart_pulse", "Heart Pulse", "bpm"},
	{12, "temperature", "Temperature", "°C"},
	{54, "spo2", "SpO2", "%"},
	{71, "body_temperature", "Body Temperature", "°C"},
	{73, "skin_temperature", "Skin Temperature", "°C"},
	{76, "muscle_mass", "Muscle Mass", "kg"},
	{77, "hydration", "Hydration", "kg"},
	{88, "bone_mass", "Bone Mass", "kg"},
	{91, "pulse_wave_velocity", "Pulse Wave Velocity", "m/s"},
	{123, "vo2_max", "VO2 max", "ml/min/kg"},
	{130, "afib_result", "Atrial fibrillation result (ECG)", "code"},
	{135, "qrs_interval", "QRS interval duration", "ms"},
	{136, "pr_interval", "PR interval duration", "ms"},
	{137, "qt_interval", "QT interval duration", "ms"},
	{138, "qtc_interval", "Corrected QT interval duration", "ms"},
	{139, "afib_ppg_result", "Atrial fibrillation result (PPG)", "code"},
	{147, "urinary_ph", "Urinary pH", "pH"},
	{148, "urine_specific_gravity", "Urine Specific Gravity", ""},
	{151, "urinary_nitrites", "Urinary Nitrites", "µmol/L"},
	{155, "vascular_age", "Vascular age", "years"},
	{167, "nerve_health_score_feet", "Nerve Health Score Conductance 2 electrodes Feet", "score"},
	{168, "extracellular_water", "Extracellular Water", "kg"},
	{169, "intracellular_water", "Intracellular Water", "kg"},
	{170, "visceral_fat", "Visceral Fat", ""},
	{173, "fat_free_mass_segments", "Fat Free Mass for segments", "kg"},
	{174, "fat_mass_segments", "Fat Mass for segments", "kg"},
	{175, "muscle_mass_segments", "Muscle Mass for segments", "kg"},
	{182, "blood_glucose", "Blood Glucose", "mg/dL"},
	{196, "nerve_response_score", "Nerve Response Score", "score"},
	{204, "urinary_ketones", "Urinary Ketones", "mmol/L"},
	{205, "urinary_vitamin_c", "Urinary Vitamin C", "mmol/L"},
	{226, "basal_metabolic_rate", "Basal Metabolic Rate", "kcal/day"},
	{227, "metabolic_age", "Metabolic Age", "years"},
	{229, "electrochemical_skin_conductance", "Electrochemical Skin Conductance", ""},
	{248, "urinary_calcium", "Urinary Calcium", "mmol/L"},
	{249, "urinary_creatinine", "Urinary Creatinine", "mmol/L"},
	{251, "urinary_calcium_creatinine_ratio", "Urinary Calcium/Creatinine Ratio", "mmol/mmol"},
	{302, "spo2_smart_meter", "SpO2 (Smart Meter pulse oximeter)", "%"},
	{303, "heart_pulse_smart_meter", "Heart Pulse (Smart Meter pulse oximeter)", "bpm"},
}

// Type sets behind the curated shortcuts.
var (
	WeightTypes = []int{1}
	BodyTypes   = []int{1, 5, 6, 8, 76, 77, 88, 170, 226, 227, 168, 169}
	BPTypes     = []int{9, 10, 11}
)

// afibMeanings decodes meastype 130, whose value is a classification code.
var afibMeanings = map[int64]string{
	0: "Negative", 1: "Positive", 2: "Inconclusive", 3: "No signal", 4: "Other", 5: "Noise",
	6: "Low Heart Rate", 7: "High Heart Rate", 8: "Inconclusive US", 9: "Negative normal HR",
	10: "Negative high HR", 11: "Positive normal HR", 12: "Positive high HR", 13: "No Diagnosis",
}

// MeasureTypeByID returns the type for an id. Unknown ids (they do appear in
// responses) get the key "type_<id>" and no unit.
func MeasureTypeByID(id int) MeasureType {
	for _, t := range MeasureTypes {
		if t.ID == id {
			return t
		}
	}
	return MeasureType{ID: id, Key: "type_" + strconv.Itoa(id)}
}

// MeasureTypeKeys lists the valid --types names.
func MeasureTypeKeys() []string {
	out := make([]string, len(MeasureTypes))
	for i, t := range MeasureTypes {
		out[i] = t.Key
	}
	return out
}

// ResolveMeasureTypes turns a comma-separated list of type keys and/or ids
// into ids. Numeric ids are passed through even when unknown.
func ResolveMeasureTypes(csv string, label string) ([]int, error) {
	var out []int
	for _, item := range splitCSV(csv) {
		if n, err := strconv.Atoi(item); err == nil && n > 0 {
			out = append(out, n)
			continue
		}
		idx := slices.IndexFunc(MeasureTypes, func(t MeasureType) bool { return t.Key == strings.ToLower(item) })
		if idx < 0 {
			return nil, usageErr("unknown_measure_type",
				"valid types (or pass a numeric meastype id): "+strings.Join(MeasureTypeKeys(), ", "),
				"invalid %s value %q: not a measure type", label, item)
		}
		out = append(out, MeasureTypes[idx].ID)
	}
	return out, nil
}

// RawMeasure keeps the undecoded pair, so nothing is lost to the conversion.
type RawMeasure struct {
	Value    json.Number `json:"value"`
	Exponent int         `json:"exponent"`
}

// Measure is one decoded measure: a `measure getmeas` group flattened to one
// record per value, with value = raw value x 10^exponent already applied.
type Measure struct {
	Time     string      `json:"time"` // RFC 3339, in the measure's timezone when Withings names one
	Type     int         `json:"type"`
	Key      string      `json:"key"`
	Value    json.Number `json:"value"`
	Unit     string      `json:"unit"`
	Meaning  string      `json:"meaning,omitempty"` // decoded classification, for "code" units
	GrpID    json.Number `json:"grpid"`
	DeviceID any         `json:"deviceid"`
	Category int         `json:"category"` // 1 real measure, 2 user objective (goal)
	Attrib   *int        `json:"attrib,omitempty"`
	Model    any         `json:"model,omitempty"`
	Position *int        `json:"position,omitempty"`
	Raw      RawMeasure  `json:"raw"`

	date int64
}

type measureGroup struct {
	GrpID        json.Number `json:"grpid"`
	Attrib       *int        `json:"attrib"`
	Date         int64       `json:"date"`
	Category     int         `json:"category"`
	DeviceID     any         `json:"deviceid"`
	HashDeviceID any         `json:"hash_deviceid"`
	Model        any         `json:"model"`
	Timezone     string      `json:"timezone"`
	Measures     []struct {
		Value    json.Number `json:"value"`
		Type     int         `json:"type"`
		Unit     int         `json:"unit"`
		Position *int        `json:"position"`
	} `json:"measures"`
}

// maxExponent bounds the power of ten Decimal applies (Withings uses -9..3).
const maxExponent = 64

// Decimal returns value x 10^exponent as an exact JSON number (65750, -3 is
// 65.75), with no floating-point rounding.
func Decimal(value json.Number, exponent int) json.Number {
	n, ok := new(big.Int).SetString(value.String(), 10)
	if exponent > maxExponent || exponent < -maxExponent {
		// Nothing real is near this; refuse to build a gigabyte-long number
		// from a corrupt response. The raw pair is still in the record.
		return value
	}
	if !ok {
		// Not an integer (never documented); scale as a float rather than fail.
		f, err := value.Float64()
		if err != nil {
			return value
		}
		for range max(exponent, -exponent) {
			if exponent > 0 {
				f *= 10
			} else {
				f /= 10
			}
		}
		return json.Number(strconv.FormatFloat(f, 'f', -1, 64))
	}
	if exponent >= 0 {
		n.Mul(n, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil))
		return json.Number(n.String())
	}
	neg := n.Sign() < 0
	digits := n.Abs(n).String()
	places := -exponent
	if len(digits) <= places {
		digits = strings.Repeat("0", places-len(digits)+1) + digits
	}
	whole, frac := digits[:len(digits)-places], strings.TrimRight(digits[len(digits)-places:], "0")
	s := whole
	if frac != "" {
		s += "." + frac
	}
	if neg && s != "0" {
		s = "-" + s
	}
	return json.Number(s)
}

// flattenGroup decodes one measuregrps element into its measures. fallbackTZ
// is the response-level timezone.
func flattenGroup(raw json.RawMessage, fallbackTZ string) ([]Measure, error) {
	var g measureGroup
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&g); err != nil {
		return nil, badResponse("could not decode a measure group: " + err.Error())
	}
	tz := g.Timezone
	if tz == "" {
		tz = fallbackTZ
	}
	loc := time.UTC
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	device := g.DeviceID
	if device == nil {
		device = g.HashDeviceID
	}
	out := make([]Measure, 0, len(g.Measures))
	for _, m := range g.Measures {
		t := MeasureTypeByID(m.Type)
		rec := Measure{
			Time:     time.Unix(g.Date, 0).In(loc).Format(time.RFC3339),
			Type:     m.Type,
			Key:      t.Key,
			Value:    Decimal(m.Value, m.Unit),
			Unit:     t.Unit,
			GrpID:    g.GrpID,
			DeviceID: device,
			Category: g.Category,
			Attrib:   g.Attrib,
			Model:    g.Model,
			Position: m.Position,
			Raw:      RawMeasure{Value: m.Value, Exponent: m.Unit},
			date:     g.Date,
		}
		if m.Type == 130 {
			if code, err := rec.Value.Int64(); err == nil {
				rec.Meaning = afibMeanings[code]
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

// latestPerType keeps the newest measure of each type (and body position).
func latestPerType(all []Measure) []Measure {
	type slot struct{ typ, pos int }
	best := map[slot]int{}
	var order []slot
	for i, m := range all {
		s := slot{m.Type, -1}
		if m.Position != nil {
			s.pos = *m.Position
		}
		j, seen := best[s]
		if !seen {
			order = append(order, s)
			best[s] = i
		} else if m.date > all[j].date {
			best[s] = i
		}
	}
	out := make([]Measure, 0, len(order))
	for _, s := range order {
		out = append(out, all[best[s]])
	}
	return out
}

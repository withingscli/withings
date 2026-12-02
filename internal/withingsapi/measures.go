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

type MeasureType struct {
	ID   int    `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Unit string `json:"unit"`
}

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
	{158, "nerve_health_score_left_foot", "Nerve Health Score left foot", "score"},
	{159, "nerve_health_score_right_foot", "Nerve Health Score right foot", "score"},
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

var (
	WeightTypes = []int{1}
	BodyTypes   = []int{1, 5, 6, 8, 76, 77, 88, 11, 173, 174, 175, 169, 168, 170, 226, 227, 155, 91}
	BPTypes     = []int{9, 10, 11}
)

var positionNames = map[int]string{
	0: "right_wrist", 1: "left_wrist", 2: "right_arm", 3: "left_arm", 4: "right_foot", 5: "left_foot",
	6: "between_legs", 8: "left_body", 9: "right_body", 10: "left_leg", 11: "right_leg", 12: "torso",
	13: "left_hand", 14: "right_hand",
	15: "cardiovascular_aortic_area", 16: "cardiovascular_pulmonic_area", 17: "cardiovascular_tricuspid_area",
	18: "cardiovascular_mitral_area", 19: "cardiovascular_apex_area",
	20: "pulmonary_front_upper_right_area", 21: "pulmonary_front_upper_left_area",
	22: "pulmonary_front_bottom_right_area", 23: "pulmonary_front_bottom_left_area",
	24: "pulmonary_back_upper_left_area", 25: "pulmonary_back_upper_right_area",
	26: "pulmonary_back_bottom_left_area", 27: "pulmonary_back_bottom_right_area",
	28: "wide_mode_area", 29: "between_arms", 30: "hold_right", 31: "hold_left",
}

const (
	afibECGType = 130
	afibPPGType = 139
)

const afibPPGNote = "undocumented code: Withings publishes no value table for meastype 139 (atrial fibrillation from PPG), " +
	"so the value is passed through as received and must not be read with the table of type 130"

const attribAmbiguous = 1

var attribNames = map[int]string{
	0: "device", 1: "device_ambiguous", 2: "manual", 4: "manual_at_creation",
	5: "bpm_auto", 7: "confirmed", 8: "device", 15: "guided_conditions",
}

var afibMeanings = map[int64]string{
	0: "Negative", 1: "Positive", 2: "Inconclusive", 3: "No signal", 4: "Other", 5: "Noise",
	6: "Low Heart Rate", 7: "High Heart Rate", 8: "Inconclusive US", 9: "Negative normal HR",
	10: "Negative high HR", 11: "Positive normal HR", 12: "Positive high HR", 13: "No Diagnosis",
}

func MeasureTypeByID(id int) MeasureType {
	for _, t := range MeasureTypes {
		if t.ID == id {
			return t
		}
	}
	return MeasureType{ID: id, Key: "type_" + strconv.Itoa(id)}
}

func MeasureTypeKeys() []string {
	out := make([]string, len(MeasureTypes))
	for i, t := range MeasureTypes {
		out[i] = t.Key
	}
	return out
}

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

type RawMeasure struct {
	Value    json.Number `json:"value"`
	Exponent int         `json:"exponent"`
}

type Measure struct {
	Time         string       `json:"time"`
	Type         int          `json:"type"`
	Key          string       `json:"key"`
	Value        json.Number  `json:"value"`
	Unit         string       `json:"unit"`
	Meaning      string       `json:"meaning,omitempty"`
	Note         string       `json:"note,omitempty"`
	GrpID        json.Number  `json:"grpid"`
	DeviceID     any          `json:"deviceid"`
	Category     int          `json:"category"`
	Attrib       *int         `json:"attrib,omitempty"`
	AttribName   string       `json:"attrib_name,omitempty"`
	Ambiguous    bool         `json:"ambiguous"`
	Model        any          `json:"model,omitempty"`
	ModelID      any          `json:"model_id,omitempty"`
	ModelName    string       `json:"model_name,omitempty"`
	Position     *int         `json:"position,omitempty"`
	PositionName string       `json:"position_name,omitempty"`
	Metric       *MetricValue `json:"metric,omitempty"`
	FeetInches   *FeetInches  `json:"feet_inches,omitempty"`
	Raw          RawMeasure   `json:"raw"`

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
	ModelID      any         `json:"model_id"`
	ModelIDGuide any         `json:"modelid"`
	Timezone     string      `json:"timezone"`
	Measures     []struct {
		Value    json.Number `json:"value"`
		Type     int         `json:"type"`
		Unit     int         `json:"unit"`
		Position *int        `json:"position"`
	} `json:"measures"`
}

const maxExponent = 64

func Decimal(value json.Number, exponent int) json.Number {
	n, ok := new(big.Int).SetString(value.String(), 10)
	if exponent > maxExponent || exponent < -maxExponent {
		return value
	}
	if !ok {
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
	modelID := g.ModelID
	if modelID == nil {
		modelID = g.ModelIDGuide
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
			ModelID:  modelID,
			Position: m.Position,
			Raw:      RawMeasure{Value: m.Value, Exponent: m.Unit},
			date:     g.Date,
		}
		if g.Attrib != nil {
			rec.AttribName = attribNames[*g.Attrib]
			rec.Ambiguous = *g.Attrib == attribAmbiguous
		}
		if m.Position != nil {
			rec.PositionName = positionNames[*m.Position]
		}
		rec.ModelName = ModelName(modelID)
		switch m.Type {
		case afibECGType:
			if code, err := rec.Value.Int64(); err == nil {
				rec.Meaning = afibMeanings[code]
			}
		case afibPPGType:
			rec.Note = afibPPGNote
		}
		out = append(out, rec)
	}
	return out, nil
}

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

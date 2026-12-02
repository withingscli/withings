package withingsapi

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

type documentedReading struct {
	Name   string `json:"name"`
	Source struct {
		Endpoint      string   `json:"endpoint"`
		Field         string   `json:"field"`
		Meastype      int      `json:"meastype"`
		Positions     []int    `json:"positions"`
		AlsoEndpoints []string `json:"also_endpoints"`
	} `json:"source"`
	Unit       string `json:"unit"`
	PerSegment bool   `json:"per_segment"`
	Verified   bool   `json:"verified"`
}

type documentedDevice struct {
	Device     string              `json:"device"`
	ModelIDs   []int               `json:"model_ids"`
	ModelNames []string            `json:"model_names"`
	Readings   []documentedReading `json:"readings"`
}

var readingsWithingsDoesNotConfirm = map[string]string{
	"Body Scan / ECG Signal (6-lead)":   "support pages describe a 6-lead ECG on the scale; no developer page says heart list returns it for a scale",
	"Body Scan 2 / ECG Signal (6-lead)": "support pages describe a 6-lead ECG on the scale; no developer page says heart list returns it for a scale",
	"Body Scan 2 / SpO2":                "support pages describe SpO2 on the scale; the per-device developer table lists type 54 for no scale",
	"BodyFit / Fat Ratio":               "type 6 is in the vendor type list, but the per-device table has no fat ratio row for any scale",
	"BodyFit / Metabolic Age":           "the BodyFit FAQ lists metabolic age, but no developer page ties type 227 to BodyFit",
}

var readingsWithoutADecodedCommand = map[string]string{
	"BPM Pro 2 / Survey Feature": "answers get returns a partner programme's survey answers, needs a partner plan and has no coded values " +
		"or units to decode; it stays a raw command",
}

var devicesWithoutADocumentedModel = map[string]string{
	"Body Smart":     "absent from the vendor model table; pass the model through unchanged",
	"Body Scan 2":    "absent from the vendor model table; pass the model through unchanged",
	"BodyFit":        "absent from the vendor model table (it stops at 18 Body Comp); pass the model through unchanged",
	"Sleep Analyzer": "its model id is not documented (probably 63, unconfirmed)",
	"Sleep Rx":       "its model id is not documented",
	"BeamO Pro":      "absent from the vendor model table; pass the model through unchanged",
}

var measureTypesWithoutAUnit = map[int]string{
	148: "specific gravity is a ratio of densities",
	170: "visceral fat is an index; the vendor document says \"without unity\"",
	229: "the vendor document states no unit for electrochemical skin conductance",
}

var unitsCarriedInTheKey = []string{"s", "m", "kcal", "bpm", "ms", "°C", "%", "breaths/min", "events/min"}

var decodedFixtures = map[string]struct {
	body string
	in   map[string]string
}{
	"measure getactivity":         {activityFixture, nil},
	"measure getintradayactivity": {intradayFixture, nil},
	"measure getworkouts":         {workoutsFixture, nil},
	"sleep getsummary":            {nightsFixture, nil},
	"sleep get":                   {sleepStagesFixture, nil},
	"heart list":                  {ecgFixture, nil},
	"heart get":                   {ecgSignalFixture, map[string]string{"signalid": "558"}},
	"stetho list":                 {stethoscopeFixture, nil},
	"stetho get":                  {stethoscopeSignalFixture, map[string]string{"signalid": "801"}},
}

func loadDocumentedDevices(t *testing.T) []documentedDevice {
	t.Helper()
	raw, err := os.ReadFile("data/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	var devices []documentedDevice
	if err := json.Unmarshal(raw, &devices); err != nil {
		t.Fatal(err)
	}
	return devices
}

func decodedCommandFor(endpoint string) *Curated {
	for i := range CuratedCommands {
		if CuratedCommands[i].Endpoint == endpoint && len(CuratedCommands[i].Fields) > 0 {
			return &CuratedCommands[i]
		}
	}
	return nil
}

func decodedFieldOf(cu *Curated, source string) (DecodedField, bool) {
	i := slices.IndexFunc(cu.Fields, func(f DecodedField) bool { return f.Source == source })
	if i < 0 {
		return DecodedField{}, false
	}
	return cu.Fields[i], true
}

func unitTheRegistryShouldCarry(documented string) string {
	switch {
	case strings.Contains(documented, "classification code"):
		return "code"
	case strings.Contains(documented, "unitless"), documented == "not stated":
		return ""
	}
	return documented
}

type readingChecker struct {
	t        *testing.T
	measured map[string]string
	decoded  map[string]decodedOutcome
}

type decodedOutcome struct {
	records    []any
	dataFields string
}

func (rc *readingChecker) measure(id string, r documentedReading) {
	t := rc.t
	meastype := r.Source.Meastype
	mt := MeasureTypeByID(meastype)
	if mt.Key == "" || strings.HasPrefix(mt.Key, "type_") {
		t.Errorf("%s: meastype %d has no key of its own (it would print as %q)", id, meastype, mt.Key)
		return
	}
	if want := unitTheRegistryShouldCarry(r.Unit); mt.Unit != want {
		t.Errorf("%s: meastype %d (%s) has unit %q, the device table says %q", id, meastype, mt.Key, mt.Unit, r.Unit)
	}
	if mt.Unit == "" && measureTypesWithoutAUnit[meastype] == "" {
		t.Errorf("%s: meastype %d (%s) has no unit and no stated reason for having none", id, meastype, mt.Key)
	}
	if r.PerSegment != (len(r.Source.Positions) > 0) {
		t.Errorf("%s: a per-segment reading must list its positions, and only a per-segment reading may", id)
	}
	signature := fmt.Sprint(meastype, r.Source.Positions)
	if problem, done := rc.measured[signature]; done {
		if problem != "" {
			t.Errorf("%s: %s", id, problem)
		}
		return
	}
	rc.measured[signature] = rc.measureProblem(mt, r.Source.Positions)
	if problem := rc.measured[signature]; problem != "" {
		t.Errorf("%s: %s", id, problem)
	}
}

func (rc *readingChecker) measureProblem(mt MeasureType, positions []int) string {
	t := rc.t
	var measures []string
	for _, position := range positions {
		measures = append(measures, fmt.Sprintf(`{"value":1500,"type":%d,"unit":-3,"position":%d}`, mt.ID, position))
	}
	if len(positions) == 0 {
		measures = append(measures, fmt.Sprintf(`{"value":1,"type":%d,"unit":0}`, mt.ID))
	}
	body := `{"more":0,"offset":0,"measuregrps":[{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"d","model":"A model nobody documented",` +
		`"model_id":4242,"measures":[` + strings.Join(measures, ",") + `]}]}`
	page, raw, sent := decodedRun(t, "measures", body, nil)
	if filter := sent.calls[0].form.Get("meastypes") + sent.calls[0].form.Get("meastype"); filter != "" {
		return "measures must ask for every type by default, it sent a filter: " + filter
	}
	records, _ := page["measures"].([]any)
	if len(records) != len(measures) {
		return "measures returned " + raw
	}
	for i, rec := range records {
		m := rec.(map[string]any)
		if m["key"] != mt.Key || m["unit"] != mt.Unit || m["type"] != float64(mt.ID) || m["raw"] == nil {
			return fmt.Sprintf("measures does not name type %d: %v", mt.ID, m)
		}
		if len(positions) > 0 && (m["position"] != float64(positions[i]) || m["position_name"] == nil || m["position_name"] == "") {
			return fmt.Sprintf("position %d of type %d comes back without a name: %v", positions[i], mt.ID, m)
		}
		if mt.Unit == "code" && m["meaning"] == nil && m["note"] == nil {
			return fmt.Sprintf("type %d is a code with neither a meaning nor a note saying it is undocumented: %v", mt.ID, m)
		}
	}
	weighins, raw, _ := decodedRun(t, "weighins", body, map[string]string{"types": fmt.Sprint(mt.ID)})
	reading, _ := at(t, weighins, "weighins", 0, "readings").(map[string]any)[mt.Key].(map[string]any)
	if reading == nil {
		return "weighins does not key the reading by " + mt.Key + ": " + raw
	}
	if len(positions) == 0 {
		return ""
	}
	segments, _ := reading["segments"].(map[string]any)
	for _, position := range positions {
		if segments[positionNames[position]] == nil {
			return fmt.Sprintf("weighins has no segment named for position %d: %s", position, raw)
		}
	}
	for name := range segments {
		if strings.HasPrefix(name, "position_") {
			return "weighins left a documented position unnamed: " + name
		}
	}
	return ""
}

func (rc *readingChecker) run(endpoint string) (*Curated, decodedOutcome, bool) {
	t := rc.t
	cu := decodedCommandFor(endpoint)
	fixture, hasFixture := decodedFixtures[endpoint]
	if cu == nil || !hasFixture {
		return cu, decodedOutcome{}, false
	}
	if outcome, done := rc.decoded[endpoint]; done {
		return cu, outcome, true
	}
	page, _, sent := decodedRun(t, cu.Name, fixture.body, fixture.in)
	outcome := decodedOutcome{records: []any{page}, dataFields: sent.calls[0].form.Get("data_fields")}
	if cu.Records != "" {
		list, _ := page[cu.Records].([]any)
		if len(list) == 0 {
			t.Errorf("%s: the fixture decodes to no record under %q", cu.Name, cu.Records)
			return cu, outcome, false
		}
		outcome.records = list
	}
	rc.decoded[endpoint] = outcome
	return cu, outcome, true
}

func (o decodedOutcome) value(dotted string) any {
	for _, record := range o.records {
		current := record
		for _, part := range strings.Split(dotted, ".") {
			object, _ := current.(map[string]any)
			current = object[part]
		}
		if current != nil {
			return current
		}
	}
	return nil
}

func (rc *readingChecker) field(id string, r documentedReading) {
	t := rc.t
	endpoint, field := r.Source.Endpoint, r.Source.Field
	service, action, _ := strings.Cut(endpoint, " ")
	ep, known := Find(service, action)
	if !known {
		t.Errorf("%s: the registry has no endpoint %q", id, endpoint)
		return
	}
	cu, outcome, ran := rc.run(endpoint)
	if cu == nil {
		t.Errorf("%s: no decoded command reads %s", id, endpoint)
		return
	}
	if !ran {
		t.Errorf("%s: %s has no fixture to prove its output with", id, cu.Name)
		return
	}
	if field == ep.ListKey {
		if cu.Records == "" {
			t.Errorf("%s: %s does not say which key holds the %s list", id, cu.Name, field)
		}
		return
	}
	decoded, mapped := decodedFieldOf(cu, field)
	if !mapped {
		t.Errorf("%s: %s does not decode the field %q of %s", id, cu.Name, field, endpoint)
		return
	}
	if dataFields, selectable := ep.Param("data_fields"); selectable {
		if !slices.Contains(dataFields.EnumStrings(), field) {
			t.Errorf("%s: %q is not a documented data field of %s", id, field, endpoint)
		}
		if !slices.Contains(strings.Split(outcome.dataFields, ","), field) {
			t.Errorf("%s: %s does not request %q by default (data_fields=%s)", id, cu.Name, field, outcome.dataFields)
		}
	}
	if outcome.value(decoded.Key) == nil {
		t.Errorf("%s: %s returned no %q for the field %q: %v", id, cu.Name, decoded.Key, field, outcome.records)
	}
	leaf := decoded.Key[strings.LastIndex(decoded.Key, ".")+1:]
	if !strings.Contains(cu.Long, leaf) {
		t.Errorf("%s: the description of %s never mentions %q", id, cu.Name, leaf)
	}
	wantUnit := ""
	if slices.Contains(unitsCarriedInTheKey, r.Unit) {
		wantUnit = r.Unit
	}
	if decoded.Unit != wantUnit {
		t.Errorf("%s: %s decodes %q with unit %q, the device table says %q", id, cu.Name, field, decoded.Unit, r.Unit)
	}
	if decoded.Unit != "" && !strings.HasSuffix(decoded.Key, unitSuffixes[decoded.Unit]) {
		t.Errorf("%s: the key %q does not carry its unit %q", id, decoded.Key, decoded.Unit)
	}
	for _, other := range r.Source.AlsoEndpoints {
		otherCommand := decodedCommandFor(other)
		if otherCommand == nil {
			t.Errorf("%s: no decoded command reads %s, where the reading is also found", id, other)
			continue
		}
		otherService, otherAction, _ := strings.Cut(other, " ")
		dataFields, selectable := MustFind(otherService, otherAction).Param("data_fields")
		if !selectable || !slices.Contains(dataFields.EnumStrings(), field) {
			continue
		}
		if _, mapped := decodedFieldOf(otherCommand, field); !mapped {
			t.Errorf("%s: %s does not decode the field %q of %s", id, otherCommand.Name, field, other)
		}
	}
}

func TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand(t *testing.T) {
	devices := loadDocumentedDevices(t)
	rc := &readingChecker{t: t, measured: map[string]string{}, decoded: map[string]decodedOutcome{}}
	usedExpectations := map[string]bool{}
	readings := 0
	for _, device := range devices {
		reason, undocumented := devicesWithoutADocumentedModel[device.Device]
		if undocumented != (len(device.ModelIDs) == 0) {
			t.Errorf("%s: model ids %v, listed as undocumented: %t (%s)", device.Device, device.ModelIDs, undocumented, reason)
		}
		usedExpectations[device.Device] = undocumented
		for _, modelID := range device.ModelIDs {
			if name := ModelName(modelID); name == "" || !slices.Contains(device.ModelNames, name) {
				t.Errorf("%s: model id %d resolves to %q, the device table names %v", device.Device, modelID, name, device.ModelNames)
			}
		}
		for _, r := range device.Readings {
			readings++
			id := device.Device + " / " + r.Name
			if _, listed := readingsWithingsDoesNotConfirm[id]; listed != !r.Verified {
				t.Errorf("%s: verified=%t in devices.json, listed among the unconfirmed readings: %t", id, r.Verified, listed)
			}
			usedExpectations[id] = usedExpectations[id] || !r.Verified
			if reason, excused := readingsWithoutADecodedCommand[id]; excused {
				usedExpectations[id] = true
				if cu := decodedCommandFor(r.Source.Endpoint); cu != nil {
					t.Errorf("%s is excused (%s) but %s now decodes %s: check it like every other reading", id, reason, cu.Name, r.Source.Endpoint)
				}
				service, action, _ := strings.Cut(r.Source.Endpoint, " ")
				if _, raw := Find(service, action); !raw {
					t.Errorf("%s: not even a raw command reads %s", id, r.Source.Endpoint)
				}
				continue
			}
			if r.Source.Endpoint == "measure getmeas" {
				rc.measure(id, r)
				continue
			}
			rc.field(id, r)
		}
	}
	if len(devices) != 27 || readings != 331 {
		t.Errorf("devices.json has %d devices and %d readings; the device table has 27 and 331", len(devices), readings)
	}
	for _, expectations := range []map[string]string{readingsWithingsDoesNotConfirm, readingsWithoutADecodedCommand, devicesWithoutADocumentedModel} {
		for id, reason := range expectations {
			if !usedExpectations[id] || reason == "" {
				t.Errorf("expectation %q matches nothing in devices.json, or states no reason", id)
			}
		}
	}
	for _, mt := range MeasureTypes {
		if (mt.Unit == "") != (measureTypesWithoutAUnit[mt.ID] != "") {
			t.Errorf("meastype %d (%s): unit %q, stated reason for having none: %q", mt.ID, mt.Key, mt.Unit, measureTypesWithoutAUnit[mt.ID])
		}
	}
}

func TestEveryFieldADecodedCommandDocumentsIsRequestedAndReturned(t *testing.T) {
	rc := &readingChecker{t: t, measured: map[string]string{}, decoded: map[string]decodedOutcome{}}
	for endpoint := range decodedFixtures {
		cu, outcome, ran := rc.run(endpoint)
		if !ran {
			t.Errorf("%s: no decoded command with a fixture", endpoint)
			continue
		}
		service, action, _ := strings.Cut(endpoint, " ")
		documented := map[string]bool{}
		if dataFields, selectable := MustFind(service, action).Param("data_fields"); selectable {
			for _, name := range dataFields.EnumStrings() {
				documented[name] = true
				if _, mapped := decodedFieldOf(cu, name); !mapped {
					t.Errorf("%s: the data field %q of %s is not decoded", cu.Name, name, endpoint)
				}
			}
			if len(cu.Fields) != len(documented) {
				t.Errorf("%s decodes %d fields, %s documents %d", cu.Name, len(cu.Fields), endpoint, len(documented))
			}
		}
		keys := map[string]bool{}
		for _, f := range cu.Fields {
			if keys[f.Key] || (f.ImperialKey != "" && keys[f.ImperialKey]) {
				t.Errorf("%s: the key %q is produced twice", cu.Name, f.Key)
			}
			keys[f.Key] = true
			leaf := f.Key[strings.LastIndex(f.Key, ".")+1:]
			if outcome.value(f.Key) == nil {
				t.Errorf("%s: the fixture decodes to no %q", cu.Name, f.Key)
			}
			if !strings.Contains(cu.Long, leaf) {
				t.Errorf("%s: the description never mentions %q", cu.Name, leaf)
			}
		}
	}
	for i := range CuratedCommands {
		cu := &CuratedCommands[i]
		if len(cu.Fields) > 0 && decodedFixtures[cu.Endpoint].body == "" {
			t.Errorf("%s decodes %s but has no fixture here", cu.Name, cu.Endpoint)
		}
	}
}

package withingsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

func segmentMeasures(typ int, extra string) string {
	return fmt.Sprintf(`{"value":3100,"type":%[1]d,"unit":-3,"position":2},{"value":3050,"type":%[1]d,"unit":-3,"position":3},`+
		`{"value":9800,"type":%[1]d,"unit":-3,"position":10},{"value":9900,"type":%[1]d,"unit":-3,"position":11},`+
		`{"value":27000,"type":%[1]d,"unit":-3,"position":12}%[2]s`, typ, extra)
}

var bodyFitWeighInBody = `{"updatetime":1764590400,"timezone":"Europe/Paris","more":0,"offset":0,"measuregrps":[` +
	`{"grpid":101,"attrib":0,"date":1764576000,"category":1,"deviceid":"bf-1","model":"Body Fit","measures":[` +
	`{"value":72345,"type":1,"unit":-3},{"value":15200,"type":8,"unit":-3},{"value":57145,"type":5,"unit":-3},` +
	`{"value":54300,"type":76,"unit":-3},{"value":2845,"type":88,"unit":-3},{"value":41200,"type":77,"unit":-3},` +
	`{"value":61,"type":11,"unit":0},{"value":45,"type":170,"unit":-1},{"value":1650,"type":226,"unit":0}]},` +
	`{"grpid":102,"attrib":0,"date":1764576000,"category":1,"deviceid":"bf-1","model":"Body Fit","measures":[` +
	segmentMeasures(173, "") + "," + segmentMeasures(174, "") + "," +
	segmentMeasures(175, `,{"value":1234,"type":175,"unit":-3,"position":99}`) + "," +
	`{"value":25100,"type":169,"unit":-3},{"value":16100,"type":168,"unit":-3},{"value":38,"type":155,"unit":0},` +
	`{"value":7200,"type":91,"unit":-3},{"value":9,"type":999,"unit":0}]},` +
	`{"grpid":103,"attrib":1,"date":1764489600,"category":1,"deviceid":"bf-1","model":"Body Fit","measures":[{"value":81000,"type":1,"unit":-3}]},` +
	`{"grpid":104,"attrib":1,"date":1764489600,"category":1,"deviceid":"bf-1","model":"Body Fit","measures":[{"value":55000,"type":1,"unit":-3}]},` +
	`{"grpid":105,"attrib":2,"date":1764403200,"category":1,"deviceid":null,"model":null,"measures":[{"value":72000,"type":1,"unit":-3}]},` +
	`{"grpid":106,"attrib":2,"date":1764403200,"category":1,"deviceid":null,"model":null,"measures":[{"value":1780,"type":4,"unit":-3}]}]}`

func runCurated(t *testing.T, name, body string, in map[string]string, o BuildOpts) (map[string]any, string) {
	t.Helper()
	f := newFake(t, func(call) string { return ok(body) })
	cu, found := FindCurated(name)
	if !found {
		t.Fatalf("no curated command %s", name)
	}
	if o.Now.IsZero() {
		o.Now = testNow
	}
	doc, err := cu.Run(context.Background(), f.client(), in, o)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	raw, _ := json.Marshal(doc)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out, string(raw)
}

func at(t *testing.T, doc any, path ...any) any {
	t.Helper()
	cur := doc
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, isMap := cur.(map[string]any)
			if !isMap {
				t.Fatalf("path %v: %v is not an object", path, cur)
			}
			cur = m[k]
		case int:
			l, isList := cur.([]any)
			if !isList || k >= len(l) {
				t.Fatalf("path %v: no index %d in %v", path, k, cur)
			}
			cur = l[k]
		}
	}
	return cur
}

func TestEveryDocumentedAttributionHasAStableName(t *testing.T) {
	want := map[int]string{0: "device", 1: "device_ambiguous", 2: "manual", 4: "manual_at_creation",
		5: "bpm_auto", 7: "confirmed", 8: "device", 15: "guided_conditions"}
	for code, name := range want {
		group := fmt.Sprintf(`{"grpid":1,"attrib":%d,"date":1,"category":1,"measures":[{"value":1,"type":1,"unit":0}]}`, code)
		records, err := flattenGroup(json.RawMessage(group), "UTC")
		if err != nil {
			t.Fatal(err)
		}
		if records[0].AttribName != name || records[0].Ambiguous != (code == 1) {
			t.Errorf("attrib %d: name %q ambiguous %t, want %q %t", code, records[0].AttribName, records[0].Ambiguous, name, code == 1)
		}
	}
}

func TestUnknownOrMissingAttributionKeepsItsNumberWithoutAName(t *testing.T) {
	records, _ := flattenGroup(json.RawMessage(`{"grpid":1,"attrib":42,"date":1,"category":1,"measures":[{"value":1,"type":1,"unit":0}]}`), "UTC")
	raw, _ := json.Marshal(records[0])
	if !strings.Contains(string(raw), `"attrib":42`) || strings.Contains(string(raw), "attrib_name") || !strings.Contains(string(raw), `"ambiguous":false`) {
		t.Errorf("record = %s", raw)
	}
	records, _ = flattenGroup(json.RawMessage(`{"grpid":1,"date":1,"category":1,"measures":[{"value":1,"type":1,"unit":0}]}`), "UTC")
	raw, _ = json.Marshal(records[0])
	if strings.Contains(string(raw), "attrib") || !strings.Contains(string(raw), `"ambiguous":false`) {
		t.Errorf("record without attrib = %s", raw)
	}
}

func TestAmbiguousGroupsRaiseAWarningNamingTheToolThatResolvesThem(t *testing.T) {
	page, raw := runCurated(t, "weight", bodyFitWeighInBody, nil, BuildOpts{})
	if at(t, page, "measures", 0, "ambiguous") != false || at(t, page, "measures", 0, "attrib_name") != "device" {
		t.Errorf("first record = %v", at(t, page, "measures", 0))
	}
	warnings, _ := page["warnings"].([]any)
	if len(warnings) != 1 {
		t.Fatalf("want one warning, got %s", raw)
	}
	w := warnings[0].(map[string]any)
	if w["code"] != "ambiguous_attribution" || fmt.Sprint(w["grpids"]) != "[103 104]" {
		t.Errorf("warning = %v", w)
	}
	resolve, _ := w["resolve"].(string)
	if !strings.Contains(resolve, "withings_measure_confirmuser") || !strings.Contains(resolve, "grpid") ||
		!strings.Contains(resolve, "is_confirmed") || strings.Contains(resolve, "--") || strings.Contains(resolve, "wcli ") {
		t.Errorf("resolve = %q, want the MCP tool and its arguments, no CLI wording", resolve)
	}
}

func TestAmbiguityWarningNamesTheCallersOwnCommand(t *testing.T) {
	invoke := func(ep *Endpoint, args [][2]string) string {
		return fmt.Sprintf("CLI %s %v", ep.Name(), args)
	}
	page, _ := runCurated(t, "measures", bodyFitWeighInBody, nil, BuildOpts{Invoke: invoke})
	resolve := at(t, page, "warnings", 0, "resolve").(string)
	if !strings.Contains(resolve, "CLI measure confirmuser [[grpid 103] [is_confirmed true]]") {
		t.Errorf("resolve = %q", resolve)
	}
}

func TestPageWithoutAmbiguousGroupsCarriesNoWarning(t *testing.T) {
	_, raw := runCurated(t, "weight", getmeasBody, nil, BuildOpts{})
	if strings.Contains(raw, "warnings") {
		t.Errorf("page = %s", raw)
	}
}

func TestWeighinsMergesTheGroupsOfOneStepOnTheScale(t *testing.T) {
	page, raw := runCurated(t, "weighins", bodyFitWeighInBody, nil, BuildOpts{})
	if page["count"] != float64(5) || page["units"] != "metric" || page["timezone"] != "Europe/Paris" {
		t.Fatalf("page = %s", raw)
	}
	first := at(t, page, "weighins", 0).(map[string]any)
	if first["time"] != "2025-12-01T09:00:00+01:00" || first["deviceid"] != "bf-1" || first["model"] != "Body Fit" ||
		first["attrib"] != float64(0) || first["attrib_name"] != "device" || first["ambiguous"] != false ||
		fmt.Sprint(first["grpids"]) != "[101 102]" {
		t.Errorf("weigh-in = %v", first)
	}
	readings := first["readings"].(map[string]any)
	scalars := map[string]float64{"weight": 72.345, "fat_mass_weight": 15.2, "fat_free_mass": 57.145, "muscle_mass": 54.3,
		"bone_mass": 2.845, "hydration": 41.2, "heart_pulse": 61, "visceral_fat": 4.5, "basal_metabolic_rate": 1650,
		"intracellular_water": 25.1, "extracellular_water": 16.1, "vascular_age": 38, "pulse_wave_velocity": 7.2, "type_999": 9}
	for key, want := range scalars {
		r, _ := readings[key].(map[string]any)
		if r == nil || r["value"] != want {
			t.Errorf("reading %s = %v, want value %v", key, readings[key], want)
		}
	}
	if len(readings) != len(scalars)+3 {
		t.Errorf("%d readings, want %d: %s", len(readings), len(scalars)+3, raw)
	}
	if at(t, readings, "weight", "unit") != "kg" || at(t, readings, "weight", "type") != float64(1) ||
		at(t, readings, "weight", "raw", "value") != float64(72345) || at(t, readings, "weight", "grpid") != float64(101) {
		t.Errorf("weight reading = %v", readings["weight"])
	}
	limbs := map[string]float64{"right_arm": 3.1, "left_arm": 3.05, "left_leg": 9.8, "right_leg": 9.9, "torso": 27}
	for _, key := range []string{"fat_free_mass_segments", "fat_mass_segments", "muscle_mass_segments"} {
		if at(t, readings, key, "unit") != "kg" || at(t, readings, key, "value") != nil {
			t.Errorf("%s = %v", key, readings[key])
		}
		segments := at(t, readings, key, "segments").(map[string]any)
		for limb, want := range limbs {
			if at(t, segments, limb, "value") != want {
				t.Errorf("%s.%s = %v, want %v", key, limb, segments[limb], want)
			}
		}
	}
	if !strings.Contains(raw, `"readings":{"weight":`) {
		t.Errorf("readings must keep the order Withings sent them in, weight first: %s", raw)
	}
}

func TestWeighinsKeepsAReadingAtAnUnknownPosition(t *testing.T) {
	page, _ := runCurated(t, "weighins", bodyFitWeighInBody, nil, BuildOpts{})
	segments := at(t, page, "weighins", 0, "readings", "muscle_mass_segments", "segments").(map[string]any)
	if len(segments) != 6 {
		t.Fatalf("%d muscle segments, want the five limbs and position 99: %v", len(segments), segments)
	}
	unknown := segments["position_99"].(map[string]any)
	if unknown["value"] != 1.234 || unknown["position"] != float64(99) || unknown["position_name"] != nil {
		t.Errorf("position 99 = %v", unknown)
	}
	if at(t, segments, "torso", "position") != float64(12) || at(t, segments, "torso", "position_name") != "torso" {
		t.Errorf("torso = %v", segments["torso"])
	}
}

func TestFlatRecordsAndLatestKeepAReadingAtAnUnknownPosition(t *testing.T) {
	page, _ := runCurated(t, "body", bodyFitWeighInBody, map[string]string{"latest": "true"}, BuildOpts{})
	positions := map[float64]bool{}
	for _, m := range page["measures"].([]any) {
		rec := m.(map[string]any)
		if rec["key"] == "muscle_mass_segments" {
			positions[rec["position"].(float64)] = true
		}
	}
	if len(positions) != 6 || !positions[99] {
		t.Errorf("muscle segment positions after latest = %v, want five limbs and 99", positions)
	}
}

func TestWeighinsNeverMergesAmbiguousOrDevicelessGroups(t *testing.T) {
	page, raw := runCurated(t, "weighins", bodyFitWeighInBody, nil, BuildOpts{})
	var got []string
	for _, w := range page["weighins"].([]any) {
		got = append(got, fmt.Sprint(w.(map[string]any)["grpids"]))
	}
	if strings.Join(got, " ") != "[101 102] [103] [104] [105] [106]" {
		t.Errorf("weigh-ins = %v", got)
	}
	if at(t, page, "weighins", 1, "ambiguous") != true || at(t, page, "weighins", 1, "attrib_name") != "device_ambiguous" ||
		at(t, page, "weighins", 3, "deviceid") != nil || at(t, page, "weighins", 3, "attrib_name") != "manual" {
		t.Errorf("page = %s", raw)
	}
	if fmt.Sprint(at(t, page, "warnings", 0, "grpids")) != "[103 104]" {
		t.Errorf("warnings = %v", page["warnings"])
	}
}

func TestWeighinsKeepsGroupsOfDifferentDevicesOrAttributionApart(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[` +
		`{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"a","measures":[{"value":70,"type":1,"unit":0}]},` +
		`{"grpid":2,"attrib":0,"date":500,"category":1,"deviceid":"b","measures":[{"value":71,"type":1,"unit":0}]},` +
		`{"grpid":3,"attrib":7,"date":500,"category":1,"deviceid":"a","measures":[{"value":72,"type":1,"unit":0}]},` +
		`{"grpid":4,"attrib":0,"date":501,"category":1,"deviceid":"a","measures":[{"value":73,"type":1,"unit":0}]},` +
		`{"grpid":5,"attrib":0,"date":500,"category":1,"deviceid":null,"hash_deviceid":"a","measures":[{"value":20,"type":6,"unit":0}]}]}`
	page, _ := runCurated(t, "weighins", body, nil, BuildOpts{})
	var got []string
	for _, w := range page["weighins"].([]any) {
		got = append(got, fmt.Sprint(w.(map[string]any)["grpids"]))
	}
	if strings.Join(got, " ") != "[1 5] [2] [3] [4]" {
		t.Errorf("weigh-ins = %v", got)
	}
}

func TestWeighinsKeepsASecondValueForTheSameReading(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[` +
		`{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"a","measures":[{"value":70,"type":1,"unit":0},{"value":5,"type":175,"unit":0,"position":12}]},` +
		`{"grpid":2,"attrib":0,"date":500,"category":1,"deviceid":"a","measures":[{"value":71,"type":1,"unit":0},{"value":6,"type":175,"unit":0,"position":12},{"value":7,"type":175,"unit":0}]}]}`
	page, raw := runCurated(t, "weighins", body, nil, BuildOpts{})
	w := at(t, page, "weighins", 0).(map[string]any)
	if at(t, w, "readings", "weight", "value") != float64(70) ||
		at(t, w, "readings", "muscle_mass_segments", "segments", "torso", "value") != float64(5) {
		t.Errorf("first values must stay in readings: %s", raw)
	}
	dups, _ := w["duplicates"].([]any)
	if len(dups) != 3 {
		t.Fatalf("want three duplicates, got %s", raw)
	}
	if at(t, dups, 0, "key") != "weight" || at(t, dups, 0, "value") != float64(71) || at(t, dups, 0, "grpid") != float64(2) ||
		at(t, dups, 1, "position_name") != "torso" || at(t, dups, 2, "value") != float64(7) {
		t.Errorf("duplicates = %v", dups)
	}
}

func TestWeighinsDefaultsToTheBodyTypeSetAndWindow(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{"measuregrps":[],"more":0,"offset":0}`) })
	weighins, _ := FindCurated("weighins")
	body, _ := FindCurated("body")
	for _, cu := range []*Curated{weighins, body} {
		if _, err := cu.Run(context.Background(), f.client(), nil, BuildOpts{Now: testNow}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := f.calls[0].form, f.calls[1].form
	if a.Get("meastypes") != b.Get("meastypes") || a.Get("startdate") != b.Get("startdate") || a.Get("enddate") != b.Get("enddate") || a.Get("meastypes") == "" {
		t.Errorf("weighins form %v differs from body form %v", a, b)
	}
	if weighins.ToolName() != "withings_weighins" || !weighins.Streamable || weighins.Endpoint != "measure getmeas" {
		t.Errorf("weighins = %+v", weighins)
	}
	if _, err := weighins.Run(context.Background(), f.client(), map[string]string{"types": "weight,type_x"}, BuildOpts{}); envelope.From(err).Reason != "unknown_measure_type" {
		t.Errorf("weighins must accept types and validate them; err = %v", err)
	}
	if _, err := weighins.Run(context.Background(), f.client(), map[string]string{"types": "weight"}, BuildOpts{Now: testNow}); err != nil || f.calls[len(f.calls)-1].form.Get("meastypes") != "1" {
		t.Errorf("types override: err %v form %v", err, f.calls[len(f.calls)-1].form)
	}
}

var straddlingPages = map[string]string{
	"": `{"more":1,"offset":1,"measuregrps":[` +
		`{"grpid":1,"attrib":0,"date":300,"category":1,"deviceid":"a","measures":[{"value":70,"type":1,"unit":0}]},` +
		`{"grpid":2,"attrib":0,"date":200,"category":1,"deviceid":"a","measures":[{"value":71,"type":1,"unit":0}]}]}`,
	"1": `{"more":0,"offset":0,"measuregrps":[` +
		`{"grpid":3,"attrib":0,"date":200,"category":1,"deviceid":"a","measures":[{"value":20,"type":6,"unit":0}]},` +
		`{"grpid":4,"attrib":0,"date":100,"category":1,"deviceid":"a","measures":[{"value":72,"type":1,"unit":0}]}]}`,
}

func TestWeighinsStreamMergesAWeighInSplitAcrossPages(t *testing.T) {
	f := newFake(t, func(c call) string { return ok(straddlingPages[c.form.Get("offset")]) })
	cu, _ := FindCurated("weighins")
	var got []string
	requests, err := cu.Stream(context.Background(), f.client(), nil, BuildOpts{Now: testNow}, func(rec any) error {
		got = append(got, fmt.Sprint(rec.(Weighin).GrpIDs))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || strings.Join(got, " ") != "[1] [2 3] [4]" {
		t.Errorf("stream: %v in %d requests", got, requests)
	}
	if _, err := cu.Stream(context.Background(), f.client(), map[string]string{"latest": "true"}, BuildOpts{}, func(any) error { return nil }); envelope.From(err).Reason != "conflicting_params" {
		t.Errorf("latest with --all: err = %v", err)
	}
	stop := fmt.Errorf("stop")
	if _, err := cu.Stream(context.Background(), f.client(), nil, BuildOpts{Now: testNow}, func(any) error { return stop }); err != stop {
		t.Errorf("an emit failure must end the stream; err = %v", err)
	}
}

func TestWeighinsLatestReturnsTheNewestWholeWeighIn(t *testing.T) {
	pages := map[string]string{
		"":  straddlingPages["1"],
		"1": straddlingPages[""],
	}
	pages[""] = strings.Replace(pages[""], `"more":0,"offset":0`, `"more":1,"offset":1`, 1)
	pages["1"] = strings.Replace(pages["1"], `"more":1,"offset":1`, `"more":0,"offset":0`, 1)
	f := newFake(t, func(c call) string { return ok(pages[c.form.Get("offset")]) })
	cu, _ := FindCurated("weighins")
	doc, err := cu.Run(context.Background(), f.client(), map[string]string{"latest": "true"}, BuildOpts{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	page := doc.(*WeighinsPage)
	if page.Count != 1 || fmt.Sprint(page.Weighins[0].GrpIDs) != "[1]" || page.More {
		raw, _ := json.Marshal(page)
		t.Errorf("latest = %s", raw)
	}
	f2 := newFake(t, func(c call) string { return ok(`{"measuregrps":[],"more":0,"offset":0}`) })
	doc, err = cu.Run(context.Background(), f2.client(), map[string]string{"latest": "true"}, BuildOpts{Now: testNow})
	if raw, _ := json.Marshal(doc); err != nil || !strings.Contains(string(raw), `"weighins":[],"count":0`) {
		t.Errorf("latest of nothing = %s, %v", raw, err)
	}
}

func TestWeighinsPageReportsMoreAndOffset(t *testing.T) {
	f := newFake(t, func(c call) string { return ok(straddlingPages[""]) })
	cu, _ := FindCurated("weighins")
	doc, err := cu.Run(context.Background(), f.client(), nil, BuildOpts{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	page := doc.(*WeighinsPage)
	if !page.More || page.Offset != int64(1) || page.Count != 2 || page.Window["start"] == "" {
		t.Errorf("page = %+v", page)
	}
}

func TestImperialUnitsConvertAndKeepTheMetricValue(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"a","measures":[` +
		`{"value":72345,"type":1,"unit":-3},{"value":1780,"type":4,"unit":-3},{"value":366,"type":71,"unit":-1},` +
		`{"value":7200,"type":91,"unit":-3},{"value":2150,"type":6,"unit":-2},{"value":61,"type":11,"unit":0},` +
		`{"value":120,"type":10,"unit":0},{"value":45,"type":170,"unit":-1},{"value":-40,"type":12,"unit":0},` +
		`{"value":3100,"type":175,"unit":-3,"position":2},{"value":9,"type":999,"unit":0},{"value":5,"type":1,"unit":-3}]}]}`
	page, raw := runCurated(t, "measures", body, map[string]string{"units": "imperial"}, BuildOpts{})
	if page["units"] != "imperial" {
		t.Errorf("page units = %v", page["units"])
	}
	want := []struct {
		key, unit, metricUnit string
		value, metric         float64
	}{
		{"weight", "lb", "kg", 159.49, 72.345}, {"height", "in", "m", 70.08, 1.78}, {"body_temperature", "°F", "°C", 97.88, 36.6},
		{"pulse_wave_velocity", "m/s", "", 7.2, 0}, {"fat_ratio", "%", "", 21.5, 0}, {"heart_pulse", "bpm", "", 61, 0},
		{"systolic_bp", "mmHg", "", 120, 0}, {"visceral_fat", "", "", 4.5, 0}, {"temperature", "°F", "°C", -40, -40},
		{"muscle_mass_segments", "lb", "kg", 6.83, 3.1}, {"type_999", "", "", 9, 0}, {"weight", "lb", "kg", 0.01, 0.005},
	}
	for i, w := range want {
		m := at(t, page, "measures", i).(map[string]any)
		if m["key"] != w.key || m["unit"] != w.unit || m["value"] != w.value {
			t.Errorf("measure %d = %v, want %s %v %s", i, m, w.key, w.value, w.unit)
		}
		metric, converted := m["metric"].(map[string]any)
		if converted != (w.metricUnit != "") {
			t.Errorf("measure %d (%s): metric = %v", i, w.key, m["metric"])
		}
		if converted && (metric["value"] != w.metric || metric["unit"] != w.metricUnit) {
			t.Errorf("measure %d (%s): metric = %v, want %v %s", i, w.key, metric, w.metric, w.metricUnit)
		}
		if m["raw"] == nil {
			t.Errorf("measure %d lost its raw value", i)
		}
	}
	if fmt.Sprint(at(t, page, "measures", 1, "feet_inches")) != "map[feet:5 inches:10.08]" {
		t.Errorf("height = %v", at(t, page, "measures", 1))
	}

	metricPage, metricRaw := runCurated(t, "measures", body, map[string]string{"units": "metric"}, BuildOpts{})
	if strings.Contains(metricRaw, `"metric":`) || strings.Contains(metricRaw, "feet_inches") || metricPage["units"] != "metric" ||
		at(t, metricPage, "measures", 0, "value") != 72.345 {
		t.Errorf("metric page = %s", metricRaw)
	}
	_ = raw
}

func TestImperialUnitsApplyInsideWeighins(t *testing.T) {
	page, raw := runCurated(t, "weighins", bodyFitWeighInBody, map[string]string{"units": "imperial"}, BuildOpts{})
	readings := at(t, page, "weighins", 0, "readings").(map[string]any)
	if at(t, readings, "weight", "value") != 159.49 || at(t, readings, "weight", "unit") != "lb" ||
		at(t, readings, "weight", "metric", "value") != 72.345 || at(t, readings, "weight", "metric", "unit") != "kg" ||
		at(t, readings, "weight", "raw", "exponent") != float64(-3) {
		t.Errorf("weight = %v", readings["weight"])
	}
	if at(t, readings, "muscle_mass_segments", "unit") != "lb" ||
		at(t, readings, "muscle_mass_segments", "segments", "torso", "value") != 59.52 ||
		at(t, readings, "muscle_mass_segments", "segments", "torso", "metric", "value") != float64(27) {
		t.Errorf("segments = %v", readings["muscle_mass_segments"])
	}
	if at(t, readings, "heart_pulse", "value") != float64(61) || at(t, readings, "heart_pulse", "metric") != nil || page["units"] != "imperial" {
		t.Errorf("page = %s", raw)
	}
}

func TestUnitsIsOfferedByEveryDecodedMeasureCommandAndRejectsOtherValues(t *testing.T) {
	for _, name := range []string{"measures", "weight", "body", "bp", "weighins", "goals"} {
		cu, _ := FindCurated(name)
		f := newFake(t, func(call) string { return ok(`{"measuregrps":[],"more":0,"offset":0,"goals":{}}`) })
		if _, err := cu.Run(context.Background(), f.client(), map[string]string{"units": "imperial"}, BuildOpts{Now: testNow}); err != nil {
			t.Errorf("%s: units=imperial: %v", name, err)
		}
		_, err := cu.Run(context.Background(), f.client(), map[string]string{"units": "stone"}, BuildOpts{Now: testNow})
		if env := envelope.From(err); env.Reason != "invalid_value" || !strings.Contains(env.Hint, "metric, imperial") {
			t.Errorf("%s: units=stone: %+v", name, env)
		}
		if f.calls[0].form.Get("units") != "" {
			t.Errorf("%s: units was sent to Withings: %v", name, f.calls[0].form)
		}
	}
}

func TestImperialStreamConvertsEachRecord(t *testing.T) {
	f := newFake(t, func(call) string { return ok(bodyFitWeighInBody) })
	cu, _ := FindCurated("weight")
	var first Measure
	if _, err := cu.Stream(context.Background(), f.client(), map[string]string{"units": "imperial"}, BuildOpts{Now: testNow}, func(rec any) error {
		if first.Key == "" {
			first = rec.(Measure)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if first.Unit != "lb" || first.Value != "159.49" || first.Metric == nil || first.Metric.Value != "72.345" {
		t.Errorf("first streamed record = %+v", first)
	}
}

func TestGoalsHonourImperialUnits(t *testing.T) {
	goals := `{"goals":{"steps":10000,"sleep":28800,"weight":{"value":70500,"unit":-3}}}`
	_, raw := runCurated(t, "goals", goals, map[string]string{"units": "imperial"}, BuildOpts{})
	want := `{"goals":{"sleep_seconds":28800,"steps":10000,"weight":{"metric":{"value":70.5,"unit":"kg"},"raw":{"value":70500,"exponent":-3},"unit":"lb","value":155.43}}}`
	if raw != want {
		t.Errorf("goals = %s\nwant    %s", raw, want)
	}
}

func TestConversionLeavesAValueItCannotParseUntouched(t *testing.T) {
	m := Measure{Type: 1, Value: json.Number("not-a-number"), Unit: "kg"}
	convertMeasure(&m, UnitsImperial)
	if m.Unit != "kg" || m.Value != "not-a-number" || m.Metric != nil {
		t.Errorf("measure = %+v", m)
	}
}

var liveShapedWeighInBody = `{"updatetime":1764590400,"timezone":"America/Denver","more":0,"offset":0,"measuregrps":[` +
	`{"grpid":201,"attrib":0,"date":1764576000,"category":1,"deviceid":"bf-1","model":"BodyFit","modelid":20,"measures":[` +
	`{"value":97110,"type":1,"unit":-3},{"value":2104,"type":6,"unit":-2},` +
	`{"value":7668,"type":5,"unit":-2,"position":6},{"value":2700,"type":169,"unit":-2,"position":7},` +
	segmentMeasures(173, "") + `]}]}`

func TestWeighinsShowsAWholeBodyReadingSentWithOnePositionAsAValue(t *testing.T) {
	page, raw := runCurated(t, "weighins", liveShapedWeighInBody, nil, BuildOpts{})
	readings := at(t, page, "weighins", 0, "readings").(map[string]any)
	lean := readings["fat_free_mass"].(map[string]any)
	if lean["value"] != 76.68 || lean["unit"] != "kg" || lean["position"] != float64(6) ||
		lean["position_name"] != "between_legs" || lean["segments"] != nil {
		t.Errorf("fat_free_mass = %v in %s", lean, raw)
	}
	water := readings["intracellular_water"].(map[string]any)
	if water["value"] != float64(27) || water["position"] != float64(7) || water["position_name"] != nil || water["segments"] != nil {
		t.Errorf("intracellular_water = %v", water)
	}
	if segments := at(t, readings, "fat_free_mass_segments", "segments").(map[string]any); len(segments) != 5 {
		t.Errorf("fat_free_mass_segments = %v", readings["fat_free_mass_segments"])
	}
	if !strings.Contains(raw, `"readings":{"weight":{`) || strings.Index(raw, `"fat_free_mass":`) > strings.Index(raw, `"intracellular_water":`) {
		t.Errorf("readings must keep the order Withings sent them in: %s", raw)
	}
}

func TestBodyFitIsNamedFromTheModelIDALiveAccountReturned(t *testing.T) {
	if got := ModelName(20); got != "BodyFit" {
		t.Errorf("ModelName(20) = %q, want BodyFit", got)
	}
}

func TestWeighinsSegmentsAnyReadingThatArrivesAtTwoPositions(t *testing.T) {
	body := `{"updatetime":1764590400,"timezone":"UTC","more":0,"offset":0,"measuregrps":[` +
		`{"grpid":301,"attrib":0,"date":1764576000,"category":1,"deviceid":"bs-1","model":"Body Scan","measures":[` +
		`{"value":310,"type":168,"unit":-2,"position":2},{"value":305,"type":168,"unit":-2,"position":7}]}]}`
	page, raw := runCurated(t, "weighins", body, nil, BuildOpts{})
	segments := at(t, page, "weighins", 0, "readings", "extracellular_water", "segments").(map[string]any)
	if at(t, segments, "right_arm", "value") != 3.1 || at(t, segments, "position_7", "value") != 3.05 {
		t.Errorf("extracellular_water = %s", raw)
	}
}

func TestWeighinsLatestPrefersTheFullerOfTwoWeighInsInTheSameSecond(t *testing.T) {
	body := `{"updatetime":1764590400,"timezone":"UTC","more":0,"offset":0,"measuregrps":[` +
		`{"grpid":401,"attrib":10009,"date":1764576000,"category":1,"deviceid":"bf-1","model":"BodyFit","measures":[` +
		`{"value":7668,"type":5,"unit":-2,"position":6}]},` +
		`{"grpid":402,"attrib":0,"date":1764576000,"category":1,"deviceid":"bf-1","model":"BodyFit","measures":[` +
		`{"value":97110,"type":1,"unit":-3},{"value":7668,"type":5,"unit":-2,"position":6}]}]}`
	page, raw := runCurated(t, "weighins", body, map[string]string{"latest": "true"}, BuildOpts{})
	if page["count"] != float64(1) || at(t, page, "weighins", 0, "attrib") != float64(0) ||
		at(t, page, "weighins", 0, "readings", "weight", "value") != 97.11 {
		t.Errorf("latest = %s", raw)
	}
}

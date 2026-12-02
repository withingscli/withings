package withingsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestImperialUnitsLeavePulseWaveVelocityInMetresPerSecond(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"a","measures":[` +
		`{"value":7200,"type":91,"unit":-3},{"value":72345,"type":1,"unit":-3}]}]}`
	for _, name := range []string{"measures", "weighins"} {
		_, raw := runCurated(t, name, body, map[string]string{"units": "imperial"}, BuildOpts{})
		if strings.Contains(raw, "ft/s") || !strings.Contains(raw, `"value":7.2,"unit":"m/s"`) || !strings.Contains(raw, `"unit":"lb"`) {
			t.Errorf("%s with imperial units = %s", name, raw)
		}
	}
	if doc := unitsParam.Doc() + fmt.Sprint(unitsParam.Enum); strings.Contains(doc, "ft/s") {
		t.Errorf("the units parameter still promises ft/s: %s", doc)
	}
	for _, name := range []string{"measures", "weighins"} {
		if cu, _ := FindCurated(name); strings.Contains(cu.Long, "ft/s") || !strings.Contains(cu.Long, "pulse wave velocity stays in m/s") {
			t.Errorf("%s description does not say pulse wave velocity stays in m/s: %s", name, cu.Long)
		}
	}
}

var olderAmbiguousThenNewerClean = `{"more":0,"offset":0,"measuregrps":[` +
	`{"grpid":21,"attrib":1,"date":100,"category":1,"deviceid":"a","measures":[{"value":81000,"type":1,"unit":-3}]},` +
	`{"grpid":22,"attrib":0,"date":200,"category":1,"deviceid":"a","measures":[{"value":72000,"type":1,"unit":-3}]}]}`

func TestLatestWarnsAboutAnOlderAmbiguousGroupItDidNotReturn(t *testing.T) {
	for name, list := range map[string]string{"weight": "measures", "weighins": "weighins"} {
		page, raw := runCurated(t, name, olderAmbiguousThenNewerClean, map[string]string{"latest": "true"}, BuildOpts{})
		if records := page[list].([]any); len(records) != 1 || strings.Contains(raw, `"ambiguous":true`) {
			t.Fatalf("%s latest must return only the newest, unambiguous record: %s", name, raw)
		}
		warnings, _ := page["warnings"].([]any)
		if len(warnings) != 1 {
			t.Fatalf("%s latest: want one warning about the older ambiguous group, got %s", name, raw)
		}
		w := warnings[0].(map[string]any)
		message, _ := w["message"].(string)
		if w["code"] != "ambiguous_attribution" || fmt.Sprint(w["grpids"]) != "[21]" ||
			!strings.Contains(message, "not among the records returned") {
			t.Errorf("%s latest warning = %v", name, w)
		}
	}
}

func TestWarningForReturnedAmbiguousRecordsDoesNotClaimTheyAreMissing(t *testing.T) {
	page, _ := runCurated(t, "weight", bodyFitWeighInBody, nil, BuildOpts{})
	message, _ := at(t, page, "warnings", 0, "message").(string)
	if message == "" || strings.Contains(message, "not among the records returned") {
		t.Errorf("message = %q", message)
	}
	latest, raw := runCurated(t, "weighins", strings.Replace(olderAmbiguousThenNewerClean, `"date":100`, `"date":300`, 1),
		map[string]string{"latest": "true"}, BuildOpts{})
	message, _ = at(t, latest, "warnings", 0, "message").(string)
	if message == "" || strings.Contains(message, "not among the records returned") || !strings.Contains(raw, `"ambiguous":true`) {
		t.Errorf("latest returning the ambiguous weigh-in = %s", raw)
	}
}

func TestAfibFromPPGSaysItsCodeIsUndocumented(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"w","measures":[` +
		`{"value":1,"type":139,"unit":0},{"value":1,"type":130,"unit":0},{"value":61,"type":11,"unit":0}]}]}`
	page, raw := runCurated(t, "measures", body, nil, BuildOpts{})
	ppg := at(t, page, "measures", 0).(map[string]any)
	note, _ := ppg["note"].(string)
	if ppg["key"] != "afib_ppg_result" || ppg["value"] != float64(1) || ppg["meaning"] != nil ||
		!strings.Contains(note, "undocumented") || !strings.Contains(note, "139") {
		t.Errorf("type 139 record = %v", ppg)
	}
	if at(t, page, "measures", 1, "meaning") != "Positive" || at(t, page, "measures", 1, "note") != nil || at(t, page, "measures", 2, "note") != nil {
		t.Errorf("only type 139 carries the note: %s", raw)
	}
	weighins, _ := runCurated(t, "weighins", body, map[string]string{"types": "139,130,11"}, BuildOpts{})
	inWeighin, _ := at(t, weighins, "weighins", 0, "readings", "afib_ppg_result", "note").(string)
	if !strings.Contains(inWeighin, "undocumented") {
		t.Errorf("weigh-in reading = %v", at(t, weighins, "weighins", 0, "readings"))
	}
	if cu, _ := FindCurated("measures"); !strings.Contains(cu.Long, "note") || !strings.Contains(cu.Long, "139") {
		t.Errorf("measures description does not explain the note on type 139: %s", cu.Long)
	}
}

func TestEveryDocumentedPositionHasAName(t *testing.T) {
	want := map[int]string{
		0: "right_wrist", 1: "left_wrist", 2: "right_arm", 3: "left_arm", 4: "right_foot", 5: "left_foot", 6: "between_legs",
		8: "left_body", 9: "right_body", 10: "left_leg", 11: "right_leg", 12: "torso", 13: "left_hand", 14: "right_hand",
		15: "cardiovascular_aortic_area", 16: "cardiovascular_pulmonic_area", 17: "cardiovascular_tricuspid_area",
		18: "cardiovascular_mitral_area", 19: "cardiovascular_apex_area", 20: "pulmonary_front_upper_right_area",
		21: "pulmonary_front_upper_left_area", 22: "pulmonary_front_bottom_right_area", 23: "pulmonary_front_bottom_left_area",
		24: "pulmonary_back_upper_left_area", 25: "pulmonary_back_upper_right_area", 26: "pulmonary_back_bottom_left_area",
		27: "pulmonary_back_bottom_right_area", 28: "wide_mode_area", 29: "between_arms", 30: "hold_right", 31: "hold_left",
	}
	for code, name := range want {
		if positionNames[code] != name {
			t.Errorf("position %d = %q, want %q", code, positionNames[code], name)
		}
	}
	if len(positionNames) != len(want) || positionNames[7] != "" {
		t.Errorf("positionNames has %d entries, want %d; 7 is not documented", len(positionNames), len(want))
	}
}

func TestDeviceModelNamesComeFromOneTable(t *testing.T) {
	for id, name := range map[int]string{5: "Body+", 10: "Body Scan", 18: "Body Comp", 44: "BPM Core", 63: "Aura Sensor V2",
		71: "BeamO", 91: "Move ECG", 93: "ScanWatch", 94: "ScanWatch 2", 102: "WPA02", 1066: "iPulse OX", 13: "Body+", 1064: "Health Assistant"} {
		if got := ModelName(json.Number(fmt.Sprint(id))); got != name {
			t.Errorf("model %d = %q, want %q", id, got, name)
		}
	}
	for _, unknown := range []any{json.Number("999"), "Body Fit", nil, json.Number("1.5"), true} {
		if got := ModelName(unknown); got != "" {
			t.Errorf("ModelName(%v) = %q, want no name", unknown, got)
		}
	}
	if ModelName("94") != "ScanWatch 2" || ModelName(94) != "ScanWatch 2" {
		t.Error("a model id is recognised as a number, a JSON number or a digit string")
	}
}

func TestDevicesNameKnownModelsAndPassUnknownOnesThrough(t *testing.T) {
	body := `{"devices":[{"type":"Scale","model":"Body Comp","model_id":18,"deviceid":"a"},` +
		`{"type":"Scale","model":"Body Fit","model_id":4242,"deviceid":"b"},{"type":"Scale","model":"Body Fit","deviceid":"c"}]}`
	page, raw := runCurated(t, "devices", body, nil, BuildOpts{})
	if at(t, page, "devices", 0, "model_name") != "Body Comp" || at(t, page, "devices", 0, "model_id") != float64(18) {
		t.Errorf("known device = %v", at(t, page, "devices", 0))
	}
	for _, i := range []int{1, 2} {
		d := at(t, page, "devices", i).(map[string]any)
		if d["model"] != "Body Fit" || d["model_name"] != nil {
			t.Errorf("undocumented model must pass through unnamed: %v", d)
		}
	}
	if at(t, page, "devices", 1, "model_id") != float64(4242) || page["count"] != float64(3) {
		t.Errorf("devices = %s", raw)
	}
}

func TestMeasuresKeepTheModelIdAndNameItWhenDocumented(t *testing.T) {
	body := `{"more":0,"offset":0,"measuregrps":[` +
		`{"grpid":1,"attrib":0,"date":500,"category":1,"deviceid":"a","model":"Body Comp","model_id":18,"measures":[{"value":72345,"type":1,"unit":-3}]},` +
		`{"grpid":2,"attrib":0,"date":600,"category":1,"deviceid":"b","model":"Body Comp Pro","modelid":17,"measures":[{"value":72345,"type":1,"unit":-3}]},` +
		`{"grpid":3,"attrib":0,"date":700,"category":1,"deviceid":"c","model":"Body Fit","model_id":4242,"measures":[{"value":72345,"type":1,"unit":-3}]},` +
		`{"grpid":4,"attrib":0,"date":800,"category":1,"deviceid":"d","model":"Body Fit","measures":[{"value":72345,"type":1,"unit":-3}]}]}`
	page, raw := runCurated(t, "measures", body, nil, BuildOpts{})
	want := []struct {
		model   string
		id      any
		named   any
		weighin string
	}{{"Body Comp", float64(18), "Body Comp", "Body Comp"}, {"Body Comp Pro", float64(17), "Body Pro 2", "Body Pro 2"},
		{"Body Fit", float64(4242), nil, ""}, {"Body Fit", nil, nil, ""}}
	weighins, _ := runCurated(t, "weighins", body, nil, BuildOpts{})
	for i, w := range want {
		m := at(t, page, "measures", i).(map[string]any)
		if m["model"] != w.model || m["model_id"] != w.id || m["model_name"] != w.named || m["key"] != "weight" || m["value"] != 72.345 {
			t.Errorf("measure %d = %v", i, m)
		}
		wi := at(t, weighins, "weighins", i).(map[string]any)
		if wi["model"] != w.model || wi["model_id"] != w.id || wi["model_name"] != w.named {
			t.Errorf("weigh-in %d = %v", i, wi)
		}
	}
	if strings.Count(raw, `"model_name"`) != 2 {
		t.Errorf("measures = %s", raw)
	}
	cu, _ := FindCurated("body")
	f := newFake(t, func(call) string { return ok(body) })
	doc, err := cu.Run(context.Background(), f.client(), map[string]string{"latest": "true"}, BuildOpts{Now: testNow})
	if latest, _ := json.Marshal(doc); err != nil || !strings.Contains(string(latest), `"model":"Body Fit"`) {
		t.Errorf("latest of an undocumented model = %s, %v", latest, err)
	}
}

package withingsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

func TestDecimal(t *testing.T) {
	cases := []struct {
		value    string
		exponent int
		want     string
	}{
		{"65750", -3, "65.75"},
		{"20", -1, "2"},
		{"72345", -3, "72.345"},
		{"7", -3, "0.007"},
		{"-1234", -2, "-12.34"},
		{"0", -3, "0"},
		{"120", 0, "120"},
		{"12", 2, "1200"},
		{"1000", -3, "1"},
		{"9007199254740993", -1, "900719925474099.3"}, // beyond float64 precision
	}
	for _, tc := range cases {
		if got := Decimal(json.Number(tc.value), tc.exponent); got.String() != tc.want {
			t.Errorf("Decimal(%s, %d) = %s, want %s", tc.value, tc.exponent, got, tc.want)
		}
	}
}

func TestResolveMeasureTypes(t *testing.T) {
	ids, err := ResolveMeasureTypes("weight, FAT_RATIO,76,158", "--types")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 4 || ids[0] != 1 || ids[1] != 6 || ids[2] != 76 || ids[3] != 158 {
		t.Errorf("ids = %v", ids)
	}
	_, err = ResolveMeasureTypes("wieght", "--types")
	env := envelope.From(err)
	if env.Kind != envelope.KindUsage || env.Reason != "unknown_measure_type" || !strings.Contains(env.Hint, "weight, height") {
		t.Errorf("err = %+v", env)
	}
}

const getmeasBody = `{"updatetime":1764590400,"timezone":"Europe/Paris","more":1,"offset":2,"measuregrps":[
 {"grpid":9007199254740993,"attrib":0,"date":1764576000,"created":1764576010,"modified":1764576010,"category":1,
  "deviceid":"dev-1","hash_deviceid":"dev-1","model":"Body+","modelid":5,"timezone":"Europe/Paris","comment":null,
  "measures":[{"value":72345,"type":1,"unit":-3,"algo":3,"fm":131},{"value":2150,"type":6,"unit":-2},{"value":9,"type":999,"unit":0}]},
 {"grpid":12,"attrib":2,"date":1764489600,"category":1,"deviceid":null,"hash_deviceid":null,"model":null,
  "measures":[{"value":73000,"type":1,"unit":-3},{"value":1,"type":130,"unit":0},{"value":5500,"type":174,"unit":-2,"position":10}]}]}`

func TestMeasuresCommandDecodes(t *testing.T) {
	f := newFake(t, func(call) string { return ok(getmeasBody) })
	cu, _ := FindCurated("measures")
	doc, err := cu.Run(context.Background(), f.client(),
		map[string]string{"types": "weight,fat_ratio", "start": "2026-11-01", "end": "2026-12-01"},
		BuildOpts{Now: testNow, Label: flagLabel})
	if err != nil {
		t.Fatal(err)
	}
	form := f.calls[0].form
	if form.Get("action") != "getmeas" || form.Get("meastypes") != "1,6" || form.Get("category") != "1" ||
		form.Get("startdate") != epoch(2026, 11, 1, 0, 0, 0) || form.Get("enddate") != epoch(2026, 12, 1, 23, 59, 59) {
		t.Errorf("request form = %v", form)
	}

	raw, _ := json.Marshal(doc)
	var page struct {
		Measures []map[string]any `json:"measures"`
		Count    int              `json:"count"`
		More     bool             `json:"more"`
		Offset   int              `json:"offset"`
		Timezone string           `json:"timezone"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	if page.Count != 6 || len(page.Measures) != 6 || !page.More || page.Offset != 2 || page.Timezone != "Europe/Paris" {
		t.Fatalf("page = %s", raw)
	}
	// The exact JSON of the first record: decoded value, unit string, grpid
	// beyond 2^53 intact, and the raw pair kept.
	first, _ := json.Marshal(doc.(*MeasuresPage).Measures[0])
	want := `{"time":"2025-12-01T09:00:00+01:00","type":1,"key":"weight","value":72.345,"unit":"kg",` +
		`"grpid":9007199254740993,"deviceid":"dev-1","category":1,"attrib":0,"model":"Body+","raw":{"value":72345,"exponent":-3}}`
	if string(first) != want {
		t.Errorf("first record =\n%s\nwant\n%s", first, want)
	}
	checks := []struct {
		i         int
		key, unit string
		value     float64
	}{{1, "fat_ratio", "%", 21.5}, {2, "type_999", "", 9}, {3, "weight", "kg", 73}, {4, "afib_result", "code", 1}, {5, "fat_mass_segments", "kg", 55}}
	for _, c := range checks {
		m := page.Measures[c.i]
		if m["key"] != c.key || m["unit"] != c.unit || m["value"] != c.value {
			t.Errorf("measure %d = %v, want key %s unit %q value %v", c.i, m, c.key, c.unit, c.value)
		}
	}
	if page.Measures[4]["meaning"] != "Positive" {
		t.Errorf("AFib code not decoded: %v", page.Measures[4])
	}
	if page.Measures[5]["position"] != float64(10) {
		t.Errorf("segment position lost: %v", page.Measures[5])
	}
	if page.Measures[3]["deviceid"] != nil {
		t.Errorf("a manual entry has no device: %v", page.Measures[3])
	}
}

func TestMeasureShortcutsAndDefaults(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{"measuregrps":[],"more":0,"offset":0}`) })
	for name, wantTypes := range map[string]string{"weight": "1", "bp": "9,10,11", "body": "1,5,6,8,76,77,88,170,226,227,168,169"} {
		cu, found := FindCurated(name)
		if !found {
			t.Fatalf("no curated command %s", name)
		}
		if _, err := cu.Run(context.Background(), f.client(), nil, BuildOpts{Now: testNow}); err != nil {
			t.Fatal(err)
		}
		form := f.calls[len(f.calls)-1].form
		if form.Get("meastypes") != wantTypes {
			t.Errorf("%s: meastypes = %q, want %q", name, form.Get("meastypes"), wantTypes)
		}
		// Default window: the last 30 days.
		if form.Get("startdate") != epoch(2026, 11, 1, 12, 0, 0) || form.Get("enddate") != epoch(2026, 12, 1, 12, 0, 0) {
			t.Errorf("%s: default window = %s..%s", name, form.Get("startdate"), form.Get("enddate"))
		}
		if _, err := cu.Run(context.Background(), f.client(), map[string]string{"types": "weight"}, BuildOpts{}); name != "measures" && envelope.From(err).Reason != "unknown_param" {
			t.Errorf("%s: types must not be selectable on a shortcut; err = %v", name, err)
		}
	}

	cu, _ := FindCurated("measures")
	if _, err := cu.Run(context.Background(), f.client(), map[string]string{"last_update": "2026-11-30", "category": "goals"}, BuildOpts{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	form := f.calls[len(f.calls)-1].form
	if form.Get("lastupdate") != epoch(2026, 11, 30, 0, 0, 0) || form.Get("startdate") != "" || form.Get("category") != "2" || form.Get("meastypes") != "" {
		t.Errorf("last_update form = %v", form)
	}
	_, err := cu.Run(context.Background(), f.client(), map[string]string{"last_update": "1", "start": "2"}, BuildOpts{Label: flagLabel})
	if env := envelope.From(err); env.Reason != "conflicting_params" || !strings.Contains(env.Message, "--last-update") {
		t.Errorf("err = %+v", env)
	}
	_, err = cu.Run(context.Background(), f.client(), map[string]string{"category": "both"}, BuildOpts{})
	if env := envelope.From(err); env.Reason != "invalid_value" || !strings.Contains(env.Hint, "real, goals") {
		t.Errorf("err = %+v", env)
	}
}

func TestMeasuresLatestAndStream(t *testing.T) {
	pages := map[string]string{
		"": `{"more":1,"offset":1,"measuregrps":[{"grpid":1,"date":100,"category":1,"measures":[{"value":70000,"type":1,"unit":-3},{"value":20,"type":6,"unit":0}]}]}`,
		"1": `{"more":0,"offset":0,"measuregrps":[{"grpid":2,"date":300,"category":1,"measures":[{"value":71000,"type":1,"unit":-3}]},
			{"grpid":3,"date":200,"category":1,"measures":[{"value":72000,"type":1,"unit":-3}]}]}`,
	}
	f := newFake(t, func(c call) string { return ok(pages[c.form.Get("offset")]) })
	cu, _ := FindCurated("measures")

	doc, err := cu.Run(context.Background(), f.client(), map[string]string{"latest": "true"}, BuildOpts{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	page := doc.(*MeasuresPage)
	if page.Count != 2 || page.Measures[0].Key != "weight" || page.Measures[0].Value != "71" || page.Measures[1].Key != "fat_ratio" {
		raw, _ := json.Marshal(page)
		t.Errorf("latest = %s, want the newest weight (71) and the only fat_ratio", raw)
	}

	var keys []string
	requests, err := cu.Stream(context.Background(), f.client(), nil, BuildOpts{Now: testNow}, func(rec any) error {
		keys = append(keys, rec.(Measure).Key+"="+rec.(Measure).Value.String())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || strings.Join(keys, " ") != "weight=70 fat_ratio=20 weight=71 weight=72" {
		t.Errorf("stream: %v in %d requests", keys, requests)
	}
	if _, err := cu.Stream(context.Background(), f.client(), map[string]string{"latest": "true"}, BuildOpts{}, func(any) error { return nil }); envelope.From(err).Reason != "conflicting_params" {
		t.Errorf("latest with --all: err = %v", err)
	}
}

func TestDevicesAndGoals(t *testing.T) {
	f := newFake(t, func(c call) string {
		if c.form.Get("action") == "getdevice" {
			return ok(`{"devices":[{"type":"Scale","model":"Body+","model_id":5,"battery":"medium","deviceid":"abc","hash_deviceid":"abc","timezone":"Europe/Paris","last_session_date":1764576000}]}`)
		}
		return ok(`{"goals":{"steps":10000,"sleep":28800,"weight":{"value":70500,"unit":-3}}}`)
	})
	cu, _ := FindCurated("devices")
	doc, err := cu.Run(context.Background(), f.client(), nil, BuildOpts{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	if !strings.Contains(string(raw), `"last_session_time":"2025-12-01T08:00:00Z"`) || !strings.Contains(string(raw), `"count":1`) || !strings.Contains(string(raw), `"model_id":5`) {
		t.Errorf("devices = %s", raw)
	}

	cu, _ = FindCurated("goals")
	doc, err = cu.Run(context.Background(), f.client(), nil, BuildOpts{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(doc)
	want := `{"goals":{"sleep_seconds":28800,"steps":10000,"weight":{"raw":{"value":70500,"exponent":-3},"unit":"kg","value":70.5}}}`
	if string(raw) != want {
		t.Errorf("goals = %s\nwant    %s", raw, want)
	}
}

// A corrupt exponent must not make Decimal build an enormous number.
func TestDecimalRefusesAbsurdExponents(t *testing.T) {
	for _, exp := range []int{1 << 30, -(1 << 30), 65, -65} {
		if got := Decimal(json.Number("12"), exp); got.String() != "12" {
			t.Errorf("Decimal(12, %d) = %.40s..., want the raw value back", exp, got)
		}
	}
	if got := Decimal(json.Number("12"), -64); !strings.HasPrefix(got.String(), "0.000") {
		t.Errorf("Decimal(12, -64) = %s", got)
	}
}

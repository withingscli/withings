package withingsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

const activityFixture = `{"activities":[{"date":"2025-11-30","timezone":"Europe/Paris","deviceid":"w1","hash_deviceid":"w1","brand":1,` +
	`"is_tracker":true,"modified":1764576000,"model":"ScanWatch 2","modelid":94,"steps":8123,"distance":6100.5,"elevation":12,` +
	`"soft":3600,"moderate":1800,"intense":600,"active":2400,"calories":410.2,"totalcalories":2350.7,"hr_average":68,"hr_min":49,` +
	`"hr_max":141,"hr_zone_0":50000,"hr_zone_1":1200,"hr_zone_2":300,"hr_zone_3":0,"mystery":7},` +
	`{"date":"2025-12-01","timezone":"Europe/Paris","deviceid":null,"brand":18,"is_tracker":false,"modified":1764576000,` +
	`"model":"Body Fit","modelid":4242,"steps":120,"distance":null}],"more":true,"offset":2}`

const intradayFixture = `{"series":{` +
	`"1764576120":{"deviceid":"w1","model":"ScanWatch 2","model_id":94,"heart_rate":64,"duration":60,"mystery":1},` +
	`"1764576000":{"deviceid":"w1","model":"ScanWatch 2","model_id":94,"steps":40,"elevation":1,"calories":2.5,"distance":30.5,` +
	`"stroke":3,"pool_lap":1,"duration":60,"heart_rate":61,"spo2_auto":97,"rmssd":42,"sdnn1":55,"hrv_quality":2,` +
	`"core_body_temperature":36.6,"rr":14,"chest_movement_rate":15},` +
	`"1764576060":{"deviceid":"w1","model":"Body Fit","model_id":4242,"steps":12,"duration":60}}}`

const workoutsFixture = `{"series":[{"id":9001,"category":7,"timezone":"Europe/Paris","model":93,"attrib":7,"startdate":1764576000,` +
	`"enddate":1764579600,"date":"2025-12-01","modified":1764580000,"deviceid":"w1","data":{"calories":310.5,"intensity":50,` +
	`"manual_intensity":40,"manual_distance":1500,"manual_calories":300,"hr_average":120,"hr_min":80,"hr_max":160,"hr_zone_0":600,` +
	`"hr_zone_1":1500,"hr_zone_2":1200,"hr_zone_3":300,"pause_duration":120,"algo_pause_duration":60,"spo2_average":96,` +
	`"core_body_temperature_avg":37.1,"core_body_temperature_min":36.8,"core_body_temperature_max":37.6,` +
	`"core_body_temperature_status":"usual","steps":0,"distance":1609.344,"elevation":0,"pool_laps":40,"strokes":900,"pool_length":25,"mystery":4}},` +
	`{"id":9002,"category":99999,"timezone":"Nowhere/Invalid","model":4242,"attrib":42,"startdate":1764583200,"enddate":1764583800,` +
	`"date":"2025-12-01","modified":1764584000,"deviceid":null,"data":{"calories":20}}],"more":false,"offset":0}`

const nightsFixture = `{"series":[{"id":7001,"timezone":"Europe/Paris","model":32,"model_id":63,"startdate":1764543600,"enddate":1764572400,` +
	`"date":"2025-12-01","created":1764573000,"modified":1764574000,"hash_deviceid":"s1","completed":true,"data":{` +
	`"total_timeinbed":28800,"total_sleep_time":25200,"asleepduration":25200,"lightsleepduration":14400,"remsleepduration":5400,` +
	`"deepsleepduration":5400,"sleep_efficiency":0.875,"sleep_latency":900,"wakeup_latency":300,"wakeupduration":2400,"wakeupcount":3,` +
	`"waso":1200,"nb_rem_episodes":4,"breathing_disturbances_intensity":12,"apnea_hypopnea_index":4,"withings_index":6,` +
	`"durationtosleep":900,"durationtowakeup":300,"out_of_bed_count":1,"hr_average":54,"hr_min":47,"hr_max":71,"rr_average":14,` +
	`"rr_min":11,"rr_max":18,"breathing_quality_assessment":2,"snoring":1260,"snoringepisodecount":5,"sleep_score":82,` +
	`"night_events":{"2":[900],"1":[0],"3":[27000],"4":[28800],"9":[100,200]},"mvt_score_avg":20,"mvt_active_duration":600,` +
	`"rmssd_start_avg":38,"rmssd_end_avg":51,"chest_movement_rate_wellness_average":14,"chest_movement_rate_wellness_min":11,` +
	`"chest_movement_rate_wellness_max":18,"breathing_sounds":300,"breathing_sounds_episode_count":2,"chest_movement_rate_average":15,` +
	`"chest_movement_rate_min":12,"chest_movement_rate_max":19,"core_body_temperature_min":36.1,"core_body_temperature_max":36.9,` +
	`"core_body_temperature_avg":36.5,"core_body_temperature_status":"usual","mystery":3}},` +
	`{"id":7002,"timezone":"Europe/Paris","model":16,"model_id":4242,"startdate":1764630000,"enddate":1764658800,"date":"2025-12-02",` +
	`"modified":1764660000,"data":{"total_sleep_time":20000,"night_events":"unexpected"}}],"more":false,"offset":0}`

const sleepStagesFixture = `{"model":32,"series":[` +
	`{"startdate":1764547200,"enddate":1764549000,"state":2,"model":"Aura Sensor V2","model_id":63,` +
	`"hr":{"1764548400":50,"1764547200":52,"1764547800":51},"rr":{"1764547200":13},"snoring":{"1764547200":0},"sdnn_1":{"1764547200":60},` +
	`"rmssd":{"1764547200":45},"hrv_quality":{"1764547200":3},"mvt_score":{"1764547200":4},"chest_movement_rate":{"1764547200":14},` +
	`"withings_index":{"1764547200":2},"breathing_sounds":{"1764547200":30},"future_series":{"1764547800":9,"1764547200":8},"mystery":"kept"},` +
	`{"startdate":1764543600,"enddate":1764547200,"state":1,"model":"Aura Sensor V2","model_id":63,"hr":{"1764543600":58}},` +
	`{"startdate":1764549000,"enddate":1764549600,"state":77,"model":"Body Fit","model_id":4242}]}`

const ecgFixture = `{"series":[{"deviceid":"bpm1","model":44,"ecg":{"signalid":555,"afib":1,"afib_details":11},` +
	`"bloodpressure":{"diastole":80,"systole":121},"stetho":{"signalid":556,"vhd":0},"heart_rate":78,"modified":1764576100,"timestamp":1764576000},` +
	`{"deviceid":"w1","model":4242,"ecg":{"signalid":557,"afib":9,"afib_details":-1,"mystery":1},"heart_rate":60,"timestamp":1764579600},` +
	`{"deviceid":"w1","model":93,"ecg":{"signalid":558,"afib":0,"afib_details":99},"heart_rate":61,"timestamp":1764583200}],"more":true,"offset":3}`

const ecgSignalFixture = `{"signal":[10,-20,30,-40,50,-60],"sampling_frequency":300,"wearposition":1,"model":93,` +
	`"heart_rate":{"grpid":4001,"value":66,"date":1764576000,"is_deleted":false},"filtered_signal":[1,2,3]}`

const stethoscopeFixture = `{"series":[{"hash_deviceid":"b1","signalid":801,"vhd":0,"timestamp":1764576000,"timezone":"Europe/Paris","mystery":2},` +
	`{"hash_deviceid":"b1","signalid":802,"vhd":1,"timestamp":1764579600}],"more":false,"offset":0}`

const stethoscopeSignalFixture = `{"signal":[213,85,84,212],"frequency":4000,"duration":20,"format":1,"size":80000,"resolution":8,` +
	`"channel":1,"model":71,"position":18,"vhd":0,"mystery":5}`

func decodedRun(t *testing.T, name, body string, in map[string]string) (page map[string]any, raw string, sent *fake) {
	t.Helper()
	sent = newFake(t, func(call) string { return ok(body) })
	cu, found := FindCurated(name)
	if !found {
		t.Fatalf("no decoded command %s", name)
	}
	doc, err := cu.Run(context.Background(), sent.client(), in, BuildOpts{Now: testNow})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	encoded, err := marshalJSON(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &page); err != nil {
		t.Fatal(err)
	}
	return page, string(encoded), sent
}

func decodedError(t *testing.T, name string, in map[string]string, o BuildOpts) *envelope.Error {
	t.Helper()
	f := newFake(t, func(call) string { return ok(`{}`) })
	cu, found := FindCurated(name)
	if !found {
		t.Fatalf("no decoded command %s", name)
	}
	o.Now = testNow
	_, err := cu.Run(context.Background(), f.client(), in, o)
	if err == nil {
		t.Fatalf("%s %v: want an error", name, in)
	}
	return envelope.From(err)
}

func decodedStream(t *testing.T, name string, in map[string]string, handle func(c call) string) (records []string, requests int, sent *fake) {
	t.Helper()
	sent = newFake(t, handle)
	cu, found := FindCurated(name)
	if !found {
		t.Fatalf("no decoded command %s", name)
	}
	requests, err := cu.Stream(context.Background(), sent.client(), in, BuildOpts{Now: testNow}, func(rec any) error {
		encoded, err := marshalJSON(rec)
		records = append(records, string(encoded))
		return err
	})
	if err != nil {
		t.Fatalf("%s --all: %v", name, err)
	}
	return records, requests, sent
}

func TestActivityNamesEveryFieldWithItsUnitAndKeepsWhatItDoesNotKnow(t *testing.T) {
	page, raw, sent := decodedRun(t, "activity", activityFixture, nil)
	want := `{"date":"2025-11-30","timezone":"Europe/Paris","deviceid":"w1","hash_deviceid":"w1","brand":1,"brand_name":"withings",` +
		`"is_tracker":true,"model":"ScanWatch 2","model_id":94,"model_name":"ScanWatch 2","modified":"2025-12-01T09:00:00+01:00",` +
		`"steps":8123,"distance_m":6100.5,"elevation_floors":12,"soft_seconds":3600,"moderate_seconds":1800,"intense_seconds":600,` +
		`"active_seconds":2400,"calories_kcal":410.2,"totalcalories_kcal":2350.7,"hr_average_bpm":68,"hr_min_bpm":49,"hr_max_bpm":141,` +
		`"hr_zone_0_light_seconds":50000,"hr_zone_1_moderate_seconds":1200,"hr_zone_2_intense_seconds":300,"hr_zone_3_maximal_seconds":0,"mystery":7}`
	if !strings.Contains(raw, `"activities":[`+want+`,`) {
		t.Errorf("first day =\n%s\nwant\n%s", raw, want)
	}
	second := at(t, page, "activities", 1).(map[string]any)
	if second["brand_name"] != "external" || second["model"] != "Body Fit" || second["model_id"] != float64(4242) || second["model_name"] != nil ||
		second["steps"] != float64(120) {
		t.Errorf("a day from an undocumented model = %v", second)
	}
	if _, present := second["distance_m"]; present {
		t.Errorf("a null field must be absent, not invented: %v", second)
	}
	if page["count"] != float64(2) || page["more"] != true || page["offset"] != float64(2) || page["units"] != "metric" ||
		fmt.Sprint(page["window"]) != "map[end:2026-12-01 start:2026-11-24]" {
		t.Errorf("page = %s", raw)
	}
	form := sent.calls[0].form
	if form.Get("action") != "getactivity" || form.Get("startdateymd") != "2026-11-24" || form.Get("enddateymd") != "2026-12-01" ||
		form.Get("data_fields") != strings.Join(mustParam(t, "measure", "getactivity", "data_fields").EnumStrings(), ",") || form.Get("units") != "" {
		t.Errorf("request = %v", form)
	}
}

func TestActivityImperialAddsMilesAndKeepsMetres(t *testing.T) {
	page, raw, _ := decodedRun(t, "activity", activityFixture, map[string]string{"units": "imperial"})
	day := at(t, page, "activities", 0).(map[string]any)
	if day["distance_m"] != 6100.5 || day["distance_mi"] != 3.79 || page["units"] != "imperial" {
		t.Errorf("imperial day = %v", day)
	}
	if !strings.Contains(raw, `"distance_m":6100.5,"distance_mi":3.79,"elevation_floors":12`) {
		t.Errorf("the converted value sits beside the metric one: %s", raw)
	}
	if env := decodedError(t, "activity", map[string]string{"units": "stone"}, BuildOpts{}); env.Reason != "invalid_value" {
		t.Errorf("units=stone: %+v", env)
	}
}

func TestDecodedWindowsAcceptDatesTimestampsAndUnixSeconds(t *testing.T) {
	for _, name := range []string{"activity", "workouts", "nights"} {
		_, raw, sent := decodedRun(t, name, `{}`, map[string]string{"start": "2025-11-01T10:00:00Z", "end": "1764576000"})
		form := sent.calls[0].form
		if form.Get("startdateymd") != "2025-11-01" || form.Get("enddateymd") != "2025-12-01" || form.Get("lastupdate") != "" {
			t.Errorf("%s: request = %v", name, form)
		}
		if !strings.Contains(raw, `"window":{"end":"2025-12-01","start":"2025-11-01"}`) || !strings.Contains(raw, `"count":0`) {
			t.Errorf("%s: page = %s", name, raw)
		}
		_, raw, sent = decodedRun(t, name, `{}`, map[string]string{"last_update": "2025-12-01", "offset": "40"})
		form = sent.calls[0].form
		if form.Get("lastupdate") != "1764547200" || form.Get("startdateymd") != "" || form.Get("offset") != "40" {
			t.Errorf("%s: last_update request = %v", name, form)
		}
		if !strings.Contains(raw, `"window":{"last_update":"2025-12-01T00:00:00Z"}`) {
			t.Errorf("%s: last_update page = %s", name, raw)
		}
		env := decodedError(t, name, map[string]string{"last_update": "2025-12-01", "start": "2025-11-01"}, BuildOpts{Label: flagLabel})
		if env.Reason != "conflicting_params" || !strings.Contains(env.Message, "--last-update") || !strings.Contains(env.Message, "--start") {
			t.Errorf("%s: conflict = %+v", name, env)
		}
		if env := decodedError(t, name, map[string]string{"start": "soon"}, BuildOpts{Label: flagLabel}); env.Reason != "bad_date" || !strings.Contains(env.Message, "--start") {
			t.Errorf("%s: bad date = %+v", name, env)
		}
	}
	for _, name := range []string{"intraday", "sleep-stages", "ecg", "stethoscope"} {
		_, raw, sent := decodedRun(t, name, `{}`, map[string]string{"start": "2025-12-01", "end": "2025-12-01"})
		form := sent.calls[0].form
		if form.Get("startdate") != "1764547200" || form.Get("enddate") != "1764633599" {
			t.Errorf("%s: request = %v", name, form)
		}
		if !strings.Contains(raw, `"window":{"end":"2025-12-01T23:59:59Z","start":"2025-12-01T00:00:00Z"}`) {
			t.Errorf("%s: page = %s", name, raw)
		}
		if env := decodedError(t, name, map[string]string{"start": "2025-12-02", "end": "2025-12-01"}, BuildOpts{Label: flagLabel}); env.Reason != "bad_window" || !strings.Contains(env.Message, "--start") {
			t.Errorf("%s: reversed window = %+v", name, env)
		}
	}
}

func TestPagedDecodedCommandsStreamEveryPageDecoded(t *testing.T) {
	cases := []struct{ name, list, first, second, wantFirst, wantSecond string }{
		{"activity", "activities", `{"date":"2025-11-30","soft":60}`, `{"date":"2025-12-01","soft":120}`, `"soft_seconds":60`, `"soft_seconds":120`},
		{"workouts", "series", `{"id":1,"category":2,"startdate":10,"enddate":70}`, `{"id":2,"category":1,"startdate":80,"enddate":90}`, `"category_name":"Run"`, `"category_name":"Walk"`},
		{"nights", "series", `{"id":1,"model":32,"data":{"waso":60}}`, `{"id":2,"model":16,"data":{"waso":90}}`, `"waso_seconds":60`, `"model_type":"tracker"`},
		{"ecg", "series", `{"timestamp":10,"ecg":{"signalid":1,"afib":0}}`, `{"timestamp":20,"ecg":{"signalid":2,"afib":1}}`, `"afib_name":"negative"`, `"afib_name":"positive"`},
		{"stethoscope", "series", `{"signalid":1,"timestamp":10}`, `{"signalid":2,"timestamp":20}`, `"time":"1970-01-01T00:00:10Z"`, `"time":"1970-01-01T00:00:20Z"`},
	}
	for _, tc := range cases {
		records, requests, sent := decodedStream(t, tc.name, nil, func(c call) string {
			if c.form.Get("offset") == "" {
				return ok(`{"` + tc.list + `":[` + tc.first + `],"more":true,"offset":1}`)
			}
			return ok(`{"` + tc.list + `":[` + tc.second + `],"more":false,"offset":0}`)
		})
		if requests != 2 || len(records) != 2 || !strings.Contains(records[0], tc.wantFirst) || !strings.Contains(records[1], tc.wantSecond) {
			t.Errorf("%s --all: %d requests, records %v", tc.name, requests, records)
		}
		if sent.calls[1].form.Get("offset") != "1" {
			t.Errorf("%s --all: second request = %v", tc.name, sent.calls[1].form)
		}
	}
}

func TestIntradayTurnsTheEpochKeyedSeriesIntoSamplesSortedByTime(t *testing.T) {
	page, raw, sent := decodedRun(t, "intraday", intradayFixture, map[string]string{"start": "2025-12-01T08:00:00Z", "end": "2025-12-01T09:00:00Z"})
	want := `{"time":"2025-12-01T08:00:00Z","timestamp":1764576000,"deviceid":"w1","model":"ScanWatch 2","model_id":94,"model_name":"ScanWatch 2",` +
		`"steps":40,"elevation_floors":1,"calories_kcal":2.5,"distance_m":30.5,"strokes":3,"pool_laps":1,"duration_seconds":60,` +
		`"heart_rate_bpm":61,"spo2_auto_percent":97,"rmssd_ms":42,"sdnn1_ms":55,"hrv_quality":2,"core_body_temperature_celsius":36.6,` +
		`"rr_breaths_per_min":14,"chest_movement_rate_per_min":15}`
	if !strings.Contains(raw, `"samples":[`+want+`,`) {
		t.Errorf("first sample =\n%s\nwant\n%s", raw, want)
	}
	var order []string
	for i := range 3 {
		order = append(order, at(t, page, "samples", i, "time").(string))
	}
	if strings.Join(order, " ") != "2025-12-01T08:00:00Z 2025-12-01T08:01:00Z 2025-12-01T08:02:00Z" || page["count"] != float64(3) {
		t.Errorf("samples are not in time order: %v", order)
	}
	if _, isList := page["samples"].([]any); !isList || strings.Contains(raw, `"1764576000":`) {
		t.Errorf("the series must be a list, never an object keyed by epoch: %s", raw)
	}
	if at(t, page, "samples", 1, "model") != "Body Fit" || at(t, page, "samples", 1, "model_name") != nil || at(t, page, "samples", 2, "mystery") != float64(1) {
		t.Errorf("undocumented model or field was not passed through: %s", raw)
	}
	form := sent.calls[0].form
	if form.Get("action") != "getintradayactivity" || form.Get("startdate") != "1764576000" || form.Get("enddate") != "1764579600" ||
		form.Get("data_fields") != strings.Join(mustParam(t, "measure", "getintradayactivity", "data_fields").EnumStrings(), ",") {
		t.Errorf("request = %v", form)
	}

	imperial, _, _ := decodedRun(t, "intraday", intradayFixture, map[string]string{"units": "imperial"})
	first := at(t, imperial, "samples", 0).(map[string]any)
	if first["distance_ft"] != 100.07 || first["distance_m"] != 30.5 || first["core_body_temperature_fahrenheit"] != 97.88 ||
		first["core_body_temperature_celsius"] != 36.6 {
		t.Errorf("imperial sample = %v", first)
	}
}

func TestIntradayWithoutAWindowAsksForTheMostRecentDataAndHalfAWindowIsCompletedToOneDay(t *testing.T) {
	_, raw, sent := decodedRun(t, "intraday", `{"series":{}}`, nil)
	if form := sent.calls[0].form; form.Get("startdate") != "" || form.Get("enddate") != "" {
		t.Errorf("request = %v", form)
	}
	if !strings.Contains(raw, `"samples":[],"count":0,"window":{}`) {
		t.Errorf("page = %s", raw)
	}
	_, _, sent = decodedRun(t, "intraday", `{"series":{}}`, map[string]string{"start": "1764576000"})
	if form := sent.calls[0].form; form.Get("startdate") != "1764576000" || form.Get("enddate") != "1764662400" {
		t.Errorf("start only: request = %v", form)
	}
	_, _, sent = decodedRun(t, "intraday", `{"series":{}}`, map[string]string{"end": "1764662400"})
	if form := sent.calls[0].form; form.Get("startdate") != "1764576000" || form.Get("enddate") != "1764662400" {
		t.Errorf("end only: request = %v", form)
	}
}

func TestDayLimitedCommandsRefuseAWiderWindowAndStreamItInDayChunks(t *testing.T) {
	bodies := map[string]string{
		"intraday":     `{"series":{"%d":{"steps":1}}}`,
		"sleep-stages": `{"series":[{"startdate":%d,"enddate":%d,"state":1}]}`,
	}
	for name, body := range bodies {
		wide := map[string]string{"start": "2025-12-01T00:00:00Z", "end": "2025-12-03T00:00:00Z"}
		env := decodedError(t, name, wide, BuildOpts{Label: flagLabel, WideWindowHint: "or pass --all to fetch the whole window in chunks"})
		if env.Reason != "window_too_large" || !strings.Contains(env.Hint, "--all") || !strings.Contains(env.Hint, "--start") {
			t.Errorf("%s: wide window = %+v", name, env)
		}
		records, requests, sent := decodedStream(t, name, wide, func(c call) string {
			start := c.form.Get("startdate")
			return ok(strings.ReplaceAll(body, "%d", start))
		})
		if requests != 2 || len(records) != 2 || len(sent.calls) != 2 {
			t.Fatalf("%s --all over two days: %d requests, records %v", name, requests, records)
		}
		if sent.calls[0].form.Get("startdate") != "1764547200" || sent.calls[0].form.Get("enddate") != "1764633600" ||
			sent.calls[1].form.Get("startdate") != "1764633601" || sent.calls[1].form.Get("enddate") != "1764720000" {
			t.Errorf("%s --all: windows %v then %v", name, sent.calls[0].form, sent.calls[1].form)
		}
		if !strings.Contains(records[0], `"2025-12-01T00:00:00Z"`) || !strings.Contains(records[1], `"2025-12-02T00:00:01Z"`) {
			t.Errorf("%s --all: records %v", name, records)
		}
	}
}

func TestWorkoutsNameTheCategoryTheDeviceAndEveryMetric(t *testing.T) {
	page, raw, sent := decodedRun(t, "workouts", workoutsFixture, nil)
	want := `{"id":9001,"category":7,"category_name":"Swimming","date":"2025-12-01","timezone":"Europe/Paris",` +
		`"start":"2025-12-01T09:00:00+01:00","end":"2025-12-01T10:00:00+01:00","duration_seconds":3600,"deviceid":"w1",` +
		`"model":93,"model_name":"ScanWatch","attrib":7,"attrib_name":"confirmed","modified":"2025-12-01T10:06:40+01:00",` +
		`"calories_kcal":310.5,"intensity":50,"manual_intensity":40,"manual_distance_m":1500,"manual_calories_kcal":300,` +
		`"hr_average_bpm":120,"hr_min_bpm":80,"hr_max_bpm":160,"hr_zone_0_light_seconds":600,"hr_zone_1_moderate_seconds":1500,` +
		`"hr_zone_2_intense_seconds":1200,"hr_zone_3_maximal_seconds":300,"pause_duration_seconds":120,"algo_pause_duration_seconds":60,` +
		`"spo2_average_percent":96,"core_body_temperature_avg_celsius":37.1,"core_body_temperature_min_celsius":36.8,` +
		`"core_body_temperature_max_celsius":37.6,"core_body_temperature_status":"usual","steps":0,"distance_m":1609.344,` +
		`"elevation_floors":0,"pool_laps":40,"strokes":900,"pool_length_m":25,"mystery":4}`
	if !strings.Contains(raw, `"workouts":[`+want+`,`) {
		t.Errorf("first workout =\n%s\nwant\n%s", raw, want)
	}
	unknown := at(t, page, "workouts", 1).(map[string]any)
	if unknown["category"] != float64(99999) || unknown["category_name"] != nil || unknown["model"] != float64(4242) || unknown["model_name"] != nil ||
		unknown["attrib"] != float64(42) || unknown["attrib_name"] != nil || unknown["start"] != "2025-12-01T10:00:00Z" ||
		unknown["timezone"] != "Nowhere/Invalid" || unknown["duration_seconds"] != float64(600) || unknown["calories_kcal"] != float64(20) {
		t.Errorf("a workout with unknown codes keeps them and gains no invented name: %v", unknown)
	}
	if page["count"] != float64(2) || page["more"] != false || page["units"] != "metric" {
		t.Errorf("page = %s", raw)
	}
	form := sent.calls[0].form
	if form.Get("action") != "getworkouts" || form.Get("startdateymd") != "2026-11-24" ||
		form.Get("data_fields") != strings.Join(mustParam(t, "measure", "getworkouts", "data_fields").EnumStrings(), ",") {
		t.Errorf("request = %v", form)
	}

	imperial, _, _ := decodedRun(t, "workouts", workoutsFixture, map[string]string{"units": "imperial"})
	swim := at(t, imperial, "workouts", 0).(map[string]any)
	if swim["distance_mi"] != float64(1) || swim["manual_distance_mi"] != 0.93 || swim["pool_length_yd"] != 27.34 || swim["pool_length_m"] != float64(25) ||
		swim["core_body_temperature_avg_fahrenheit"] != 98.78 || swim["core_body_temperature_avg_celsius"] != 37.1 {
		t.Errorf("imperial workout = %v", swim)
	}
}

func TestEveryDocumentedWorkoutCategoryHasAName(t *testing.T) {
	if len(workoutCategoryNames) != 159 {
		t.Errorf("%d workout categories, the vendor document lists 159", len(workoutCategoryNames))
	}
	for id, name := range map[int]string{1: "Walk", 7: "Swimming", 36: "Other", 128: "No activity", 272: "Multi-sport",
		308: "Indoor cycling", 506: "Pétanque", 550: "HIIT", 597: "Australian Rules Football"} {
		if workoutCategoryNames[id] != name {
			t.Errorf("category %d = %q, want %q", id, workoutCategoryNames[id], name)
		}
	}
}

func TestNightsNameEveryDurationTheDeviceAndTheNightEvents(t *testing.T) {
	page, raw, sent := decodedRun(t, "nights", nightsFixture, nil)
	want := `{"id":7001,"date":"2025-12-01","timezone":"Europe/Paris","start":"2025-12-01T00:00:00+01:00","end":"2025-12-01T08:00:00+01:00",` +
		`"model":32,"model_type":"sleep_monitor","model_id":63,"model_name":"Aura Sensor V2","hash_deviceid":"s1","completed":true,` +
		`"created":"2025-12-01T08:10:00+01:00","modified":"2025-12-01T08:26:40+01:00",` +
		`"total_timeinbed_seconds":28800,"total_sleep_time_seconds":25200,"asleepduration_seconds":25200,"lightsleepduration_seconds":14400,` +
		`"remsleepduration_seconds":5400,"deepsleepduration_seconds":5400,"sleep_efficiency":0.875,"sleep_latency_seconds":900,` +
		`"wakeup_latency_seconds":300,"wakeupduration_seconds":2400,"wakeupcount":3,"waso_seconds":1200,"nb_rem_episodes":4,` +
		`"breathing_disturbances_intensity":12,"apnea_hypopnea_index":4,"withings_index":6,"durationtosleep_seconds":900,` +
		`"durationtowakeup_seconds":300,"out_of_bed_count":1,"hr_average_bpm":54,"hr_min_bpm":47,"hr_max_bpm":71,` +
		`"rr_average_breaths_per_min":14,"rr_min_breaths_per_min":11,"rr_max_breaths_per_min":18,"breathing_quality_assessment":2,` +
		`"snoring_seconds":1260,"snoringepisodecount":5,"sleep_score":82,` +
		`"night_events":[{"time":"2025-12-01T00:00:00+01:00","event":1,"event_name":"got_in_bed","offset_seconds":0},` +
		`{"time":"2025-12-01T00:01:40+01:00","event":9,"offset_seconds":100},` +
		`{"time":"2025-12-01T00:05:00+01:00","event":9,"offset_seconds":300},` +
		`{"time":"2025-12-01T00:15:00+01:00","event":2,"event_name":"fell_asleep","offset_seconds":900},` +
		`{"time":"2025-12-01T07:30:00+01:00","event":3,"event_name":"woke_up","offset_seconds":27000},` +
		`{"time":"2025-12-01T08:00:00+01:00","event":4,"event_name":"got_out_of_bed","offset_seconds":28800}],` +
		`"mvt_score_avg":20,"mvt_active_duration_seconds":600,"rmssd_start_avg_ms":38,"rmssd_end_avg_ms":51,` +
		`"chest_movement_rate_wellness_average_per_min":14,"chest_movement_rate_wellness_min_per_min":11,` +
		`"chest_movement_rate_wellness_max_per_min":18,"breathing_sounds_seconds":300,"breathing_sounds_episode_count":2,` +
		`"chest_movement_rate_average_per_min":15,"chest_movement_rate_min_per_min":12,"chest_movement_rate_max_per_min":19,` +
		`"core_body_temperature_min_celsius":36.1,"core_body_temperature_max_celsius":36.9,"core_body_temperature_avg_celsius":36.5,` +
		`"core_body_temperature_status":"usual","mystery":3}`
	if !strings.Contains(raw, `"nights":[`+want+`,`) {
		t.Errorf("first night =\n%s\nwant\n%s", raw, want)
	}
	watch := at(t, page, "nights", 1).(map[string]any)
	if watch["model_type"] != "tracker" || watch["model_id"] != float64(4242) || watch["model_name"] != nil ||
		watch["night_events"] != "unexpected" || watch["total_sleep_time_seconds"] != float64(20000) {
		t.Errorf("second night = %v", watch)
	}
	form := sent.calls[0].form
	if form.Get("action") != "getsummary" || form.Get("enddateymd") != "2026-12-01" ||
		form.Get("data_fields") != strings.Join(mustParam(t, "sleep", "getsummary", "data_fields").EnumStrings(), ",") {
		t.Errorf("request = %v", form)
	}
	imperial, _, _ := decodedRun(t, "nights", nightsFixture, map[string]string{"units": "imperial"})
	if at(t, imperial, "nights", 0, "core_body_temperature_avg_fahrenheit") != 97.7 || at(t, imperial, "nights", 0, "core_body_temperature_avg_celsius") != 36.5 {
		t.Errorf("imperial night = %v", at(t, imperial, "nights", 0))
	}
}

func TestSleepStagesNameTheStateAndTurnEveryEpochKeyedMapIntoASortedList(t *testing.T) {
	page, raw, sent := decodedRun(t, "sleep-stages", sleepStagesFixture, map[string]string{"start": "2025-12-01T00:00:00Z", "end": "2025-12-01T08:00:00Z"})
	want := `{"start":"2025-12-01T00:00:00Z","end":"2025-12-01T00:30:00Z","duration_seconds":1800,"state":2,"state_name":"deep",` +
		`"model":"Aura Sensor V2","model_id":63,"model_name":"Aura Sensor V2",` +
		`"hr_bpm":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":52},{"time":"2025-12-01T00:10:00Z","timestamp":1764547800,"value":51},` +
		`{"time":"2025-12-01T00:20:00Z","timestamp":1764548400,"value":50}],` +
		`"rr_breaths_per_min":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":13}],` +
		`"snoring_seconds":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":0}],` +
		`"sdnn_1_ms":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":60}],` +
		`"rmssd_ms":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":45}],` +
		`"hrv_quality":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":3}],` +
		`"mvt_score":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":4}],` +
		`"chest_movement_rate_per_min":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":14}],` +
		`"withings_index":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":2}],` +
		`"breathing_sounds_seconds":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":30}],` +
		`"future_series":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":8},{"time":"2025-12-01T00:10:00Z","timestamp":1764547800,"value":9}],` +
		`"mystery":"kept"}`
	if !strings.Contains(raw, want) {
		t.Errorf("deep segment =\n%s\nwant\n%s", raw, want)
	}
	var states []string
	for i := range 3 {
		states = append(states, fmt.Sprint(at(t, page, "segments", i, "start"), "=", at(t, page, "segments", i, "state_name")))
	}
	if strings.Join(states, " ") != "2025-11-30T23:00:00Z=light 2025-12-01T00:00:00Z=deep 2025-12-01T00:30:00Z=<nil>" {
		t.Errorf("segments are not in time order, or an unknown state was named: %v", states)
	}
	last := at(t, page, "segments", 2).(map[string]any)
	if last["state"] != float64(77) || last["model"] != "Body Fit" || last["model_name"] != nil {
		t.Errorf("unknown state and model pass through: %v", last)
	}
	if page["model"] != float64(32) || page["model_type"] != "sleep_monitor" || page["count"] != float64(3) {
		t.Errorf("page = %s", raw)
	}
	if strings.Contains(raw, `"1764547200":`) {
		t.Errorf("no epoch may remain an object key: %s", raw)
	}
	form := sent.calls[0].form
	if form.Get("action") != "get" || sent.calls[0].path != "/v2/sleep" || form.Get("startdate") != "1764547200" ||
		form.Get("data_fields") != strings.Join(mustParam(t, "sleep", "get", "data_fields").EnumStrings(), ",") {
		t.Errorf("request = %v", form)
	}
}

func TestSleepStagesNameEveryDocumentedStateAndAcceptASingleSegmentObject(t *testing.T) {
	want := map[int]string{0: "awake", 1: "light", 2: "deep", 3: "rem", 4: "manual", 5: "unspecified", 15: "out_of_bed"}
	for code, name := range want {
		body := fmt.Sprintf(`{"series":{"startdate":100,"enddate":160,"state":%d,"hr":{"100":50}}}`, code)
		page, raw, _ := decodedRun(t, "sleep-stages", body, nil)
		if at(t, page, "segments", 0, "state_name") != name || at(t, page, "segments", 0, "hr_bpm", 0, "value") != float64(50) {
			t.Errorf("state %d: %s", code, raw)
		}
	}
	if len(sleepStateNames) != len(want) {
		t.Errorf("%d sleep states named, the vendor document lists %d", len(sleepStateNames), len(want))
	}
	_, raw, sent := decodedRun(t, "sleep-stages", `{"series":[]}`, nil)
	if form := sent.calls[0].form; form.Get("startdate") != "1796040000" || form.Get("enddate") != "1796126400" {
		t.Errorf("default window must be the last 24 hours: %v", form)
	}
	if !strings.Contains(raw, `"segments":[],"count":0`) {
		t.Errorf("empty page = %s", raw)
	}
}

func TestECGListNamesTheAfibCodesAndTheDevice(t *testing.T) {
	page, raw, sent := decodedRun(t, "ecg", ecgFixture, nil)
	want := `{"time":"2025-12-01T08:00:00Z","timestamp":1764576000,"deviceid":"bpm1","model":44,"model_name":"BPM Core",` +
		`"ecg":{"signalid":555,"afib":1,"afib_name":"positive","afib_details":11,"afib_details_name":"positive_normal_hr"},` +
		`"bloodpressure":{"diastole_mmhg":80,"systole_mmhg":121},"stetho":{"signalid":556,"vhd":0},"heart_rate_bpm":78,` +
		`"modified":"2025-12-01T08:01:40Z"}`
	if !strings.Contains(raw, `"recordings":[`+want+`,`) {
		t.Errorf("first recording =\n%s\nwant\n%s", raw, want)
	}
	second := at(t, page, "recordings", 1).(map[string]any)
	ecg := second["ecg"].(map[string]any)
	if ecg["afib"] != float64(9) || ecg["afib_name"] != nil || ecg["afib_details"] != float64(-1) || ecg["afib_details_name"] != "not_processed" ||
		ecg["mystery"] != float64(1) || second["model"] != float64(4242) || second["model_name"] != nil {
		t.Errorf("unknown afib code or model must keep its number unnamed: %v", second)
	}
	if at(t, page, "recordings", 2, "ecg", "afib_name") != "negative" || at(t, page, "recordings", 2, "ecg", "afib_details_name") != nil ||
		at(t, page, "recordings", 2, "model_name") != "ScanWatch" {
		t.Errorf("third recording = %v", at(t, page, "recordings", 2))
	}
	if page["count"] != float64(3) || page["more"] != true || page["offset"] != float64(3) || fmt.Sprint(page["window"]) != "map[]" {
		t.Errorf("page = %s", raw)
	}
	if form := sent.calls[0].form; form.Get("action") != "list" || sent.calls[0].path != "/v2/heart" || form.Get("startdate") != "" {
		t.Errorf("request = %v", form)
	}
}

func TestEveryDocumentedAfibCodeHasAName(t *testing.T) {
	if fmt.Sprint(afibNames) != "map[0:negative 1:positive 2:inconclusive]" {
		t.Errorf("afib names = %v", afibNames)
	}
	want := map[int]string{-1: "not_processed", 0: "negative", 1: "positive", 2: "inconclusive", 5: "noise", 6: "low_heart_rate",
		7: "high_heart_rate", 9: "negative_normal_hr", 10: "negative_high_hr", 11: "positive_normal_hr", 12: "positive_high_hr", 13: "no_diagnosis"}
	if fmt.Sprint(afibDetailNames) != fmt.Sprint(want) {
		t.Errorf("afib detail names = %v\nwant %v", afibDetailNames, want)
	}
}

func TestECGSignalNamesTheWearPositionAndSaysWhatTheSamplesAre(t *testing.T) {
	page, raw, sent := decodedRun(t, "ecg-signal", ecgSignalFixture, map[string]string{"signalid": "558"})
	want := `{"signalid":558,"signal":[10,-20,30,-40,50,-60],"signal_unit":"µV","sample_count":6,"sampling_frequency_hz":300,` +
		`"duration_seconds":0.02,"wearposition":1,"wearposition_name":"left_wrist","model":93,"model_name":"ScanWatch",` +
		`"heart_rate":{"grpid":4001,"value":66,"unit":"bpm","time":"2025-12-01T08:00:00Z","is_deleted":false},"filtered_signal":[1,2,3]}`
	if raw != want {
		t.Errorf("signal =\n%s\nwant\n%s", raw, want)
	}
	form := sent.calls[0].form
	if form.Get("action") != "get" || sent.calls[0].path != "/v2/heart" || form.Get("signalid") != "558" || form.Get("signal_token") != "" ||
		sent.calls[0].header.Get("Authorization") != "Bearer tok-1" {
		t.Errorf("request = %v", form)
	}
	_, _, sent = decodedRun(t, "ecg-signal", `{"signal":[],"wearposition":77,"model":4242}`,
		map[string]string{"signalid": "1", "with_filtered": "true", "with_intervals": "true"})
	if form := sent.calls[0].form; form.Get("with_filtered") != "true" || form.Get("with_intervals") != "true" {
		t.Errorf("request = %v", form)
	}
	page, raw, _ = decodedRun(t, "ecg-signal", `{"signal":[],"wearposition":77,"model":4242}`, map[string]string{"signalid": "1"})
	if page["wearposition"] != float64(77) || page["wearposition_name"] != nil || page["model_name"] != nil || page["duration_seconds"] != nil ||
		page["sample_count"] != float64(0) {
		t.Errorf("unknown position and model = %s", raw)
	}
	if env := decodedError(t, "ecg-signal", nil, BuildOpts{Label: flagLabel}); env.Reason != "missing_required" || !strings.Contains(env.Message, "--signalid") {
		t.Errorf("missing signalid = %+v", env)
	}
}

func TestStethoscopeListGivesEachRecordingATimeInItsOwnZone(t *testing.T) {
	page, raw, sent := decodedRun(t, "stethoscope", stethoscopeFixture, nil)
	want := `{"recordings":[{"time":"2025-12-01T09:00:00+01:00","timestamp":1764576000,"timezone":"Europe/Paris","hash_deviceid":"b1",` +
		`"signalid":801,"vhd":0,"mystery":2},{"time":"2025-12-01T09:00:00Z","timestamp":1764579600,"hash_deviceid":"b1","signalid":802,"vhd":1}],` +
		`"count":2,"more":false,"offset":0,"window":{}}`
	if raw != want {
		t.Errorf("recordings =\n%s\nwant\n%s", raw, want)
	}
	if form := sent.calls[0].form; form.Get("action") != "list" || sent.calls[0].path != "/v2/stetho" || page["count"] != float64(2) {
		t.Errorf("request = %v", form)
	}
}

func TestStethoscopeSignalNamesThePositionAndTheDevice(t *testing.T) {
	_, raw, sent := decodedRun(t, "stethoscope-signal", stethoscopeSignalFixture, map[string]string{"signalid": "801"})
	want := `{"signalid":801,"signal":[213,85,84,212],"signal_encoding":"G.711 A-law","sample_count":4,"frequency_hz":4000,"duration":20,` +
		`"format":1,"size":80000,"resolution":8,"channel":1,"model":71,"model_name":"BeamO","position":18,` +
		`"position_name":"cardiovascular_mitral_area","vhd":0,"mystery":5}`
	if raw != want {
		t.Errorf("signal =\n%s\nwant\n%s", raw, want)
	}
	if form := sent.calls[0].form; form.Get("action") != "get" || sent.calls[0].path != "/v2/stetho" || form.Get("signalid") != "801" {
		t.Errorf("request = %v", form)
	}
	if env := decodedError(t, "stethoscope-signal", nil, BuildOpts{}); env.Reason != "missing_required" {
		t.Errorf("missing signalid = %+v", env)
	}
}

func TestDecodedCommandsReportWithingsFailuresAndUndecodableBodies(t *testing.T) {
	for _, name := range []string{"activity", "intraday", "workouts", "nights", "sleep-stages", "ecg", "ecg-signal", "stethoscope", "stethoscope-signal"} {
		cu, found := FindCurated(name)
		if !found {
			t.Fatalf("no decoded command %s", name)
		}
		in := map[string]string{}
		if strings.HasSuffix(name, "-signal") {
			in["signalid"] = "1"
		}
		refused := newFake(t, func(call) string { return `{"status":401,"error":"nope"}` })
		if _, err := cu.Run(context.Background(), refused.client(), in, BuildOpts{Now: testNow}); envelope.From(err).Kind != envelope.KindAuth {
			t.Errorf("%s: a Withings refusal = %v", name, err)
		}
		garbled := newFake(t, func(call) string { return ok(`{"series":[7],"activities":[7],"signal":"x","heart_rate":7}`) })
		_, err := cu.Run(context.Background(), garbled.client(), in, BuildOpts{Now: testNow})
		if name == "intraday" || strings.HasSuffix(name, "-signal") {
			continue
		}
		if envelope.From(err).Reason != "bad_response" {
			t.Errorf("%s: a record that is not an object = %v", name, err)
		}
		if cu.Streamable {
			if _, err := cu.Stream(context.Background(), garbled.client(), in, BuildOpts{Now: testNow}, func(any) error { return nil }); envelope.From(err).Reason != "bad_response" {
				t.Errorf("%s --all: a record that is not an object = %v", name, err)
			}
			if _, err := cu.Stream(context.Background(), refused.client(), in, BuildOpts{Now: testNow}, func(any) error { return nil }); envelope.From(err).Kind != envelope.KindAuth {
				t.Errorf("%s --all: a Withings refusal = %v", name, err)
			}
			if _, err := cu.Stream(context.Background(), refused.client(), map[string]string{"start": "soon"}, BuildOpts{Now: testNow}, func(any) error { return nil }); envelope.From(err).Reason != "bad_date" {
				t.Errorf("%s --all: a bad date = %v", name, err)
			}
		}
	}
}

func TestDecodedCommandNamesDoNotCollideWithRawServiceGroups(t *testing.T) {
	services := Services()
	seen := map[string]bool{}
	for _, cu := range CuratedCommands {
		for _, service := range services {
			if cu.Name == service {
				t.Errorf("decoded command %s collides with the raw service group", cu.Name)
			}
		}
		if seen[cu.ToolName()] || strings.ContainsAny(cu.ToolName(), "- ") {
			t.Errorf("tool name %q is duplicated or not a plain identifier", cu.ToolName())
		}
		seen[cu.ToolName()] = true
		for i := range Endpoints {
			if Endpoints[i].ToolName() == cu.ToolName() {
				t.Errorf("tool %s collides with an endpoint tool", cu.ToolName())
			}
		}
	}
	for name, tool := range map[string]string{"sleep-stages": "withings_sleep_stages", "ecg-signal": "withings_ecg_signal",
		"stethoscope-signal": "withings_stethoscope_signal", "activity": "withings_activity"} {
		if cu, found := FindCurated(name); !found || cu.ToolName() != tool {
			t.Errorf("%s: tool = %v", name, cu)
		}
	}
}

func TestValuesOfAnUnexpectedTypeArePassedThroughInsteadOfFailingOrVanishing(t *testing.T) {
	workouts := `{"series":[{"id":1,"category":"swim","model":"a string model","attrib":1.5,"startdate":"yesterday","enddate":1764579600,` +
		`"modified":"just now","data":{"distance":"far","core_body_temperature_avg":"warm"}},{"id":2,"data":"not an object"}]}`
	page, raw, _ := decodedRun(t, "workouts", workouts, map[string]string{"units": "imperial"})
	first := at(t, page, "workouts", 0).(map[string]any)
	if first["category"] != "swim" || first["category_name"] != nil || first["model"] != "a string model" || first["model_name"] != nil ||
		first["attrib"] != 1.5 || first["attrib_name"] != nil || first["start"] != "yesterday" || first["end"] != "2025-12-01T09:00:00Z" ||
		first["duration_seconds"] != nil || first["modified"] != "just now" || first["distance_m"] != "far" || first["distance_mi"] != nil ||
		first["core_body_temperature_avg_celsius"] != "warm" {
		t.Errorf("workout = %s", raw)
	}
	if at(t, page, "workouts", 1, "data") != "not an object" {
		t.Errorf("second workout = %s", raw)
	}

	nights := `{"series":[{"id":1,"startdate":100,"data":{"night_events":{"1":"soon"}}},{"id":2,"startdate":100,"data":{"night_events":{"x":[1]}}},` +
		`{"id":3,"startdate":100,"data":{"night_events":{"1":["late"]}}},{"id":4,"startdate":100,"data":{"night_events":{"2":[5],"1":[5]}}}]}`
	page, raw, _ = decodedRun(t, "nights", nights, nil)
	for i, want := range []string{"map[1:soon]", "map[x:[1]]", "map[1:[late]]"} {
		if got := fmt.Sprint(at(t, page, "nights", i, "night_events")); got != want {
			t.Errorf("night %d events = %s, want them untouched (%s)", i+1, got, want)
		}
	}
	if !strings.Contains(raw, `"night_events":[{"time":"1970-01-01T00:01:45Z","event":1,"event_name":"got_in_bed","offset_seconds":5},`+
		`{"time":"1970-01-01T00:01:45Z","event":2,"event_name":"fell_asleep","offset_seconds":5}]`) {
		t.Errorf("events at the same second are ordered by event type: %s", raw)
	}

	stages := `{"model":"sensor","series":[{"startdate":100,"enddate":160,"state":1,"hr":{"soon":50},"rr":7,"notes":{"a":"b"},"empty":{}}]}`
	page, raw, _ = decodedRun(t, "sleep-stages", stages, nil)
	segment := at(t, page, "segments", 0).(map[string]any)
	if fmt.Sprint(segment["hr_bpm"]) != "map[soon:50]" || segment["rr_breaths_per_min"] != float64(7) || fmt.Sprint(segment["notes"]) != "map[a:b]" ||
		fmt.Sprint(segment["empty"]) != "map[]" || page["model"] != "sensor" || page["model_type"] != nil {
		t.Errorf("segment = %s", raw)
	}
	for _, body := range []string{`{"series":"nonsense"}`, `[1]`} {
		f := newFake(t, func(call) string { return ok(body) })
		cu, _ := FindCurated("sleep-stages")
		if _, err := cu.Run(context.Background(), f.client(), nil, BuildOpts{Now: testNow}); envelope.From(err).Reason != "bad_response" {
			t.Errorf("sleep-stages with body %s: %v", body, err)
		}
	}
	_, raw, _ = decodedRun(t, "sleep-stages", `{"series":null}`, nil)
	if !strings.Contains(raw, `"segments":[],"count":0`) {
		t.Errorf("a null series = %s", raw)
	}

	_, raw, _ = decodedRun(t, "ecg-signal", `{"signal":"compressed","sampling_frequency":300,"heart_rate":61}`, map[string]string{"signalid": "1"})
	if raw != `{"signalid":1,"signal":"compressed","sampling_frequency_hz":300,"heart_rate":61}` {
		t.Errorf("ecg signal = %s", raw)
	}
	_, raw, _ = decodedRun(t, "stethoscope-signal", `{"frequency":4000}`, map[string]string{"signalid": "1"})
	if raw != `{"signalid":1,"frequency_hz":4000}` {
		t.Errorf("stethoscope signal without samples = %s", raw)
	}
	_, raw, _ = decodedRun(t, "ecg", `{"series":[{"timestamp":"noon","ecg":{"afib":"maybe"}}]}`, nil)
	if !strings.Contains(raw, `{"timestamp":"noon","ecg":{"afib":"maybe"}}`) {
		t.Errorf("ecg = %s", raw)
	}
}

func TestADecodedStreamStopsWhenItsConsumerFails(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{"series":[{"id":1},{"id":2}],"more":true,"offset":1}`) })
	cu, _ := FindCurated("workouts")
	emitted := 0
	requests, err := cu.Stream(context.Background(), f.client(), nil, BuildOpts{Now: testNow}, func(any) error {
		emitted++
		return fmt.Errorf("the pipe closed")
	})
	if err == nil || emitted != 1 || requests != 1 {
		t.Errorf("emitted %d records in %d requests, err = %v", emitted, requests, err)
	}
}

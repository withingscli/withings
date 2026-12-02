package withingsapi

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func epoch(y int, m time.Month, d, hh, mm, ss int) string {
	return strconv.FormatInt(time.Date(y, m, d, hh, mm, ss, 0, time.UTC).Unix(), 10)
}

func flagLabel(name string) string { return "--" + strings.ReplaceAll(name, "_", "-") }

func build(t *testing.T, service, action string, in map[string]string) (url.Values, *envelope.Error) {
	t.Helper()
	form, err := MustFind(service, action).BuildParams(in, BuildOpts{Now: testNow, Label: flagLabel})
	if err != nil {
		return nil, envelope.From(err)
	}
	return form, nil
}

func TestBuildParamsConvertsDates(t *testing.T) {
	allActivity := strings.Join(mustParam(t, "measure", "getactivity", "data_fields").EnumStrings(), ",")
	cases := []struct {
		name            string
		service, action string
		in              map[string]string
		want            map[string]string
	}{
		{"epoch endpoint, plain dates: start of day and end of day",
			"measure", "getmeas", map[string]string{"startdate": "2026-11-01", "enddate": "2026-11-02"},
			map[string]string{"startdate": epoch(2026, 11, 1, 0, 0, 0), "enddate": epoch(2026, 11, 2, 23, 59, 59)}},
		{"epoch endpoint, RFC 3339 with offset",
			"measure", "getmeas", map[string]string{"startdate": "2026-11-01T08:00:00+02:00"},
			map[string]string{"startdate": epoch(2026, 11, 1, 6, 0, 0)}},
		{"epoch endpoint, unix seconds pass through",
			"measure", "getmeas", map[string]string{"lastupdate": "1700000000"},
			map[string]string{"lastupdate": "1700000000"}},
		{"ymd endpoint, plain dates pass through",
			"measure", "getactivity", map[string]string{"startdateymd": "2026-11-01", "enddateymd": "2026-11-07"},
			map[string]string{"startdateymd": "2026-11-01", "enddateymd": "2026-11-07", "data_fields": allActivity}},
		{"ymd endpoint, unix seconds and RFC 3339 become dates",
			"sleep", "getsummary", map[string]string{"startdateymd": epoch(2026, 11, 1, 15, 0, 0), "enddateymd": "2026-11-03T01:00:00Z"},
			map[string]string{"startdateymd": "2026-11-01", "enddateymd": "2026-11-03"}},
		{"ymd endpoint, default window is the last 7 days",
			"measure", "getworkouts", nil,
			map[string]string{"startdateymd": "2026-11-24", "enddateymd": "2026-12-01"}},
		{"ymd endpoint, start defaults to 7 days before an explicit end",
			"measure", "getactivity", map[string]string{"enddateymd": "2026-10-10"},
			map[string]string{"startdateymd": "2026-10-03", "enddateymd": "2026-10-10"}},
		{"lastupdate replaces the default window",
			"measure", "getactivity", map[string]string{"lastupdate": "2026-11-30"},
			map[string]string{"lastupdate": epoch(2026, 11, 30, 0, 0, 0), "startdateymd": "", "enddateymd": ""}},
		{"sleep get defaults to the last 24 hours",
			"sleep", "get", nil,
			map[string]string{"startdate": epoch(2026, 11, 30, 12, 0, 0), "enddate": epoch(2026, 12, 1, 12, 0, 0)}},
		{"sleep get, only start: end is 24 hours later",
			"sleep", "get", map[string]string{"startdate": "2026-11-10"},
			map[string]string{"startdate": epoch(2026, 11, 10, 0, 0, 0), "enddate": epoch(2026, 11, 11, 0, 0, 0)}},
		{"getmeas has no default window",
			"measure", "getmeas", nil, map[string]string{"startdate": "", "enddate": "", "lastupdate": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form, env := build(t, tc.service, tc.action, tc.in)
			if env != nil {
				t.Fatalf("unexpected error: %v", env)
			}
			for k, want := range tc.want {
				if got := form.Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
		})
	}
}

func mustParam(t *testing.T, service, action, name string) Param {
	t.Helper()
	p, ok := MustFind(service, action).Param(name)
	if !ok {
		t.Fatalf("%s %s has no parameter %s", service, action, name)
	}
	return p
}

func TestBuildParamsDataFieldsDefaultsToAll(t *testing.T) {
	for _, name := range [][2]string{
		{"measure", "getactivity"}, {"measure", "getintradayactivity"}, {"measure", "getworkouts"},
		{"sleep", "get"}, {"sleep", "getsummary"},
	} {
		all := mustParam(t, name[0], name[1], "data_fields").EnumStrings()
		form, env := build(t, name[0], name[1], nil)
		if env != nil {
			t.Fatalf("%v: %v", name, env)
		}
		if got := form.Get("data_fields"); got != strings.Join(all, ",") {
			t.Errorf("%v: data_fields = %q, want all %d documented fields", name, got, len(all))
		}
	}
	form, env := build(t, "sleep", "getsummary", map[string]string{"data_fields": "sleep_score, hr_average"})
	if env != nil {
		t.Fatal(env)
	}
	if got := form.Get("data_fields"); got != "sleep_score,hr_average" {
		t.Errorf("explicit data_fields = %q, want exactly what was asked for", got)
	}
}

func TestBuildParamsValues(t *testing.T) {
	cases := []struct {
		name            string
		service, action string
		in              map[string]string
		key, want       string
	}{
		{"comma list becomes a JSON array of strings", "user", "link",
			map[string]string{"mac_addresses": "00:24:e4:00:00:01, 00:24:e4:00:00:02"},
			"mac_addresses", `["00:24:e4:00:00:01","00:24:e4:00:00:02"]`},
		{"comma list becomes a JSON array of integers", "survey", "activate",
			map[string]string{"surveyid": "s1", "userids": "12,9007199254740993"},
			"userids", `[12,9007199254740993]`},
		{"JSON array passes through", "survey", "activate",
			map[string]string{"surveyid": "s1", "userids": "[1, 2]"}, "userids", "[1, 2]"},
		{"boolean literal", "heart", "get",
			map[string]string{"signalid": "5", "with_filtered": "1"}, "with_filtered", "true"},
		{"postgres boolean literal", "dropshipment", "getorderstatus",
			map[string]string{"order_ids": `["a"]`, "enrich": "true"}, "enrich", "t"},
		{"open enum accepts an undocumented meastype", "measure", "getmeas",
			map[string]string{"meastype": "158"}, "meastype", "158"},
		{"a constant required parameter fills itself in", "oauth2", "authorize2",
			map[string]string{"state": "s", "scope": "user.info,user.metrics", "redirect_uri": "http://localhost/cb"},
			"response_type", "code"},
		{"64-bit ids survive", "measure", "confirmuser",
			map[string]string{"grpid": "9007199254740993", "is_confirmed": "false"}, "grpid", "9007199254740993"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form, env := build(t, tc.service, tc.action, tc.in)
			if env != nil {
				t.Fatalf("unexpected error: %v", env)
			}
			if got := form.Get(tc.key); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

func TestBuildParamsRejectsBadInput(t *testing.T) {
	cases := []struct {
		name            string
		service, action string
		in              map[string]string
		reason          string
		hintHas         string
	}{
		{"unknown parameter", "measure", "getmeas", map[string]string{"bogus": "1"}, "unknown_param", "--meastype"},
		{"credential parameters are not caller input", "oauth2", "revoke", map[string]string{"userid": "1", "signature": "x"}, "unknown_param", "--userid"},
		{"bad date", "measure", "getmeas", map[string]string{"startdate": "yesterday"}, "bad_date", "YYYY-MM-DD"},
		{"bad integer", "measure", "getmeas", map[string]string{"offset": "ten"}, "bad_value", "whole number"},
		{"closed enum", "measure", "getmeas", map[string]string{"category": "3"}, "invalid_value", "valid values: 1, 2"},
		{"string enum", "nudge", "create", map[string]string{"iconids": "1", "content": "a,b", "model": "17", "position": "middle"}, "invalid_value", "first, last"},
		{"data_fields typo lists the valid names", "sleep", "get", map[string]string{"data_fields": "hr,sdnn1"}, "invalid_value", "sdnn_1"},
		{"scope typo", "oauth2", "authorize2", map[string]string{"state": "s", "scope": "user.metric", "redirect_uri": "x"}, "invalid_value", "user.metrics"},
		{"bad boolean", "measure", "confirmuser", map[string]string{"grpid": "1", "is_confirmed": "maybe"}, "bad_value", "true or false"},
		{"bad JSON", "user", "activate", map[string]string{"unit_pref": "{weight:1}"}, "bad_json", "valid JSON"},
		{"bad integer list item", "survey", "activate", map[string]string{"surveyid": "s", "userids": "1,x"}, "bad_value", "comma-separated integers"},
		{"missing required", "notify", "subscribe", map[string]string{"callbackurl": "https://example.com/hook"}, "missing_required", "--appli"},
		{"missing one-of", "user", "get", nil, "missing_one_of", "--email | --userid"},
		{"heart get needs a signal reference", "heart", "get", nil, "missing_one_of", "--signalid | --signal-token"},
		{"notify update needs a change", "notify", "update", map[string]string{"callbackurl": "https://e.com", "appli": "1"}, "missing_one_of", "--new-callbackurl"},
		// A window flag next to lastupdate is a conflict naming both flags, not
		// "half of a start/end pair".
		{"half a window with lastupdate", "measure", "getactivity", map[string]string{"lastupdate": "1", "startdateymd": "2026-11-01"}, "conflicting_params", "only one of --startdateymd and --lastupdate"},
		{"end of a window with lastupdate", "sleep", "getsummary", map[string]string{"lastupdate": "1", "enddateymd": "2026-11-01"}, "conflicting_params", "only one of --enddateymd and --lastupdate"},
		{"conflicting groups", "measure", "getactivity", map[string]string{"lastupdate": "1", "startdateymd": "2026-11-01", "enddateymd": "2026-11-02"}, "conflicting_params", "only one"},
		{"getmeas window or lastupdate", "measure", "getmeas", map[string]string{"lastupdate": "1", "startdate": "2"}, "conflicting_params", "only one"},
		{"inverted window", "measure", "getmeas", map[string]string{"startdate": "2026-11-02", "enddate": "2026-11-01"}, "bad_window", "swap"},
		{"inverted ymd window", "measure", "getactivity", map[string]string{"startdateymd": "2026-11-02", "enddateymd": "2026-11-01"}, "bad_window", "swap"},
		{"sleep get beyond 24 hours", "sleep", "get", map[string]string{"startdate": "2026-11-01", "enddate": "2026-11-03"}, "window_too_large", "at most 24 hours"},
		{"intraday beyond 24 hours", "measure", "getintradayactivity", map[string]string{"startdate": "2026-11-01", "enddate": "2026-11-02"}, "window_too_large", "at most 24 hours"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, env := build(t, tc.service, tc.action, tc.in)
			if env == nil {
				t.Fatal("expected a usage error")
			}
			if env.Kind != envelope.KindUsage || env.Code != envelope.ExitUsage {
				t.Errorf("kind/code = %s/%d, want usage/3", env.Kind, env.Code)
			}
			if env.Reason != tc.reason {
				t.Errorf("reason = %q, want %q (message: %s)", env.Reason, tc.reason, env.Message)
			}
			if !strings.Contains(env.Hint, tc.hintHas) {
				t.Errorf("hint %q does not mention %q", env.Hint, tc.hintHas)
			}
		})
	}
}

func TestBuildParamsWideWindowAllowedForChunking(t *testing.T) {
	ep := MustFind("sleep", "get")
	in := map[string]string{"startdate": "2026-11-01", "enddate": "2026-11-03"}
	form, err := ep.BuildParams(in, BuildOpts{Now: testNow, AllowWideWindow: true})
	if err != nil {
		t.Fatal(err)
	}
	wins := ep.windows(form)
	if len(wins) != 3 {
		t.Fatalf("got %d windows, want 3 (72 hours less one second, in 24-hour chunks)", len(wins))
	}
	prevEnd := int64(0)
	for i, w := range wins {
		s, _ := strconv.ParseInt(w.Get("startdate"), 10, 64)
		e, _ := strconv.ParseInt(w.Get("enddate"), 10, 64)
		if e-s > ep.MaxWindowSeconds {
			t.Errorf("window %d spans %d seconds", i, e-s)
		}
		if i > 0 && s != prevEnd+1 {
			t.Errorf("window %d starts at %d, want %d", i, s, prevEnd+1)
		}
		prevEnd = e
	}
	if wins[0].Get("startdate") != form.Get("startdate") || wins[2].Get("enddate") != form.Get("enddate") {
		t.Error("the chunks do not cover the requested window exactly")
	}
}

func TestParseTime(t *testing.T) {
	// 20261101 would otherwise be read as unix seconds (August 1970).
	for _, bad := range []string{"", "tomorrow", "2026-13-01", "11/01/2026", "-5", "20261101"} {
		if _, _, err := ParseTime(bad, false); err == nil {
			t.Errorf("ParseTime(%q) succeeded, want an error", bad)
		}
	}
	for _, secs := range []string{"0", "1793491200", "99999999", "20261301"} { // not calendar dates: plain seconds
		if _, _, err := ParseTime(secs, false); err != nil {
			t.Errorf("ParseTime(%q) = %v, want unix seconds", secs, err)
		}
	}
	got, dateOnly, err := ParseTime("2026-11-01", true)
	if err != nil || !dateOnly || got.Unix() != time.Date(2026, 11, 1, 23, 59, 59, 0, time.UTC).Unix() {
		t.Errorf("end-of-day date = %v (dateOnly=%v, err=%v)", got, dateOnly, err)
	}
}

// The default YYYY-MM-DD window is counted in calendar days. Subtracting a
// 168-hour duration from local midnight crosses the spring daylight-saving
// change one hour short and yields an eight-day window.
func TestDefaultYMDWindowAcrossDaylightSaving(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tzdata: ", err)
	}
	orig := time.Local
	time.Local = ny
	t.Cleanup(func() { time.Local = orig })

	// US clocks go forward on 2026-03-08; the window ends a week after.
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, ny)
	form, err := MustFind("measure", "getactivity").BuildParams(map[string]string{}, BuildOpts{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if s, e := form.Get("startdateymd"), form.Get("enddateymd"); s != "2026-03-08" || e != "2026-03-15" {
		t.Errorf("window = %s..%s, want 2026-03-08..2026-03-15", s, e)
	}
}

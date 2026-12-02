package withingsapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

type BuildOpts struct {
	Now             time.Time
	AllowWideWindow bool
	Label           func(name string) string
	WideWindowHint  string
	Invoke          func(ep *Endpoint, args [][2]string) string
}

func (o BuildOpts) invoke(ep *Endpoint, args ...[2]string) string {
	if o.Invoke != nil {
		return o.Invoke(ep, args)
	}
	pairs := make([]string, len(args))
	for i, a := range args {
		pairs[i] = a[0] + "=" + a[1]
	}
	return "the " + ep.ToolName() + " tool with " + strings.Join(pairs, ", ")
}

func (o BuildOpts) label(name string) string {
	if o.Label == nil {
		return name
	}
	return o.Label(name)
}

func (o BuildOpts) labels(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = o.label(n)
	}
	return strings.Join(out, ", ")
}

func (o BuildOpts) now() time.Time {
	if o.Now.IsZero() {
		return time.Now()
	}
	return o.Now
}

func usageErr(reason, hint, format string, args ...any) *envelope.Error {
	return envelope.New(envelope.KindUsage, reason, fmt.Sprintf(format, args...), hint)
}

func (ep *Endpoint) BuildParams(in map[string]string, o BuildOpts) (url.Values, error) {
	params := ep.UserParams()
	form, err := NormalizeParams(params, in, o)
	if err != nil {
		return nil, err
	}
	has := func(name string) bool { return form.Get(name) != "" }

	ep.applyDefaultWindow(form, o)

	var missing []string
	for _, p := range params {
		if has(p.Name) {
			continue
		}
		switch {
		case p.Name == "data_fields" && len(p.Enum) > 0:
			form.Set(p.Name, strings.Join(p.EnumStrings(), ","))
		case p.Required && len(p.Enum) == 1:
			form.Set(p.Name, p.Enum[0].String())
		case p.Required:
			missing = append(missing, p.Name)
		}
	}
	if len(missing) > 0 {
		return nil, usageErr("missing_required",
			"pass "+o.labels(missing)+"; 'wcli schema "+ep.Name()+"' describes every parameter",
			"%s: missing required parameter(s): %s", ep.Name(), o.labels(missing))
	}

	for _, p := range params {
		if !has(p.Name) {
			continue
		}
		for _, other := range p.ConflictsWith {
			if op, ok := ep.Param(other); ok && !op.AuthParam && has(other) {
				return nil, usageErr("conflicting_params",
					"pass only one of "+o.label(p.Name)+" and "+o.label(other),
					"%s: %s and %s are mutually exclusive", ep.Name(), o.label(p.Name), o.label(other))
			}
		}
	}

	if groups := ep.OneOf(); len(groups) > 0 {
		var alts []string
		satisfied := false
		for _, g := range groups {
			alts = append(alts, strings.Join(strings.Split(o.labels(g), ", "), " + "))
			given := 0
			for _, name := range g {
				if has(name) {
					given++
				}
			}
			if given == len(g) {
				satisfied = true
			} else if given > 0 {
				return nil, usageErr("incomplete_params", "pass all of: "+o.labels(g),
					"%s: %s must be given together", ep.Name(), o.labels(g))
			}
		}
		if !satisfied {
			return nil, usageErr("missing_one_of", "pass one of: "+strings.Join(alts, " | "),
				"%s: one of these is required: %s", ep.Name(), strings.Join(alts, " | "))
		}
	}

	if err := ep.checkWindow(form, o); err != nil {
		return nil, err
	}
	return form, nil
}

func (ep *Endpoint) applyDefaultWindow(form url.Values, o BuildOpts) {
	if ep.DefaultWindowSeconds <= 0 {
		return
	}
	window := time.Duration(ep.DefaultWindowSeconds) * time.Second
	if _, ymd := ep.Param("startdateymd"); ymd {
		if form.Get("lastupdate") != "" {
			return
		}
		end := form.Get("enddateymd")
		if end == "" {
			end = o.now().Format(time.DateOnly)
			form.Set("enddateymd", end)
		}
		if form.Get("startdateymd") == "" {
			endT, err := time.ParseInLocation(time.DateOnly, end, time.Local)
			if err != nil {
				return
			}
			form.Set("startdateymd", endT.AddDate(0, 0, -int(window/(24*time.Hour))).Format(time.DateOnly))
		}
		return
	}
	start, end := form.Get("startdate"), form.Get("enddate")
	switch {
	case start == "" && end == "":
		now := o.now().Unix()
		form.Set("enddate", strconv.FormatInt(now, 10))
		form.Set("startdate", strconv.FormatInt(now-ep.DefaultWindowSeconds, 10))
	case start == "":
		e, _ := strconv.ParseInt(end, 10, 64)
		form.Set("startdate", strconv.FormatInt(e-ep.DefaultWindowSeconds, 10))
	case end == "":
		s, _ := strconv.ParseInt(start, 10, 64)
		form.Set("enddate", strconv.FormatInt(s+ep.DefaultWindowSeconds, 10))
	}
}

func (ep *Endpoint) checkWindow(form url.Values, o BuildOpts) error {
	if s, e := form.Get("startdateymd"), form.Get("enddateymd"); s != "" && e != "" && s > e {
		return usageErr("bad_window", "swap them, or widen the window",
			"%s: %s (%s) is after %s (%s)", ep.Name(), o.label("startdateymd"), s, o.label("enddateymd"), e)
	}
	start, end := form.Get("startdate"), form.Get("enddate")
	if start == "" || end == "" {
		return nil
	}
	s, _ := strconv.ParseInt(start, 10, 64)
	e, _ := strconv.ParseInt(end, 10, 64)
	if e < s {
		return usageErr("bad_window", "swap them, or widen the window",
			"%s: %s is after %s", ep.Name(), o.label("startdate"), o.label("enddate"))
	}
	if ep.MaxWindowSeconds > 0 && e-s > ep.MaxWindowSeconds && !o.AllowWideWindow {
		hours := ep.MaxWindowSeconds / 3600
		hint := fmt.Sprintf("Withings silently returns only the first %d hours after %s; narrow the window to at most %d hours",
			hours, o.label("startdate"), hours)
		if o.WideWindowHint != "" {
			hint += ", " + o.WideWindowHint
		}
		return usageErr("window_too_large", hint,
			"%s: the window is %s but the endpoint returns at most %d hours per call",
			ep.Name(), (time.Duration(e-s) * time.Second).String(), hours)
	}
	return nil
}

func NormalizeParams(params []Param, in map[string]string, o BuildOpts) (url.Values, error) {
	form := url.Values{}
	known := map[string]Param{}
	var names []string
	for _, p := range params {
		known[p.Name] = p
		names = append(names, p.Name)
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, name := range keys {
		raw := strings.TrimSpace(in[name])
		if raw == "" {
			continue
		}
		p, ok := known[name]
		if !ok {
			hint := "valid parameters: " + o.labels(names)
			if len(names) == 0 {
				hint = "this command takes no parameters"
			}
			return nil, usageErr("unknown_param", hint, "unknown parameter %s", o.label(name))
		}
		v, err := normalizeValue(p, raw, o)
		if err != nil {
			return nil, err
		}
		form.Set(name, v)
	}
	return form, nil
}

func normalizeValue(p Param, raw string, o BuildOpts) (string, error) {
	label := o.label(p.Name)
	switch p.Kind() {
	case KindDatetime:
		t, dateOnly, err := ParseTime(raw, strings.HasPrefix(p.Name, "end"))
		if err != nil {
			return "", usageErr("bad_date",
				"use YYYY-MM-DD, RFC 3339 (2026-11-30T08:00:00Z) or unix seconds",
				"invalid %s %q: not a date or time", label, raw)
		}
		if p.Format == FormatYMD {
			if dateOnly {
				return raw, nil
			}
			return t.In(time.Local).Format(time.DateOnly), nil
		}
		return strconv.FormatInt(t.Unix(), 10), nil
	case KindInt:
		if _, err := strconv.ParseInt(raw, 10, 64); err != nil {
			return "", usageErr("bad_value", enumHint(p, "pass a whole number"), "invalid %s %q: not an integer", label, raw)
		}
		return raw, checkEnum(p, label, raw)
	case KindBool:
		b, err := parseBool(raw)
		if err != nil {
			return "", usageErr("bad_value", "pass true or false", "invalid %s %q: not a boolean", label, raw)
		}
		if p.Type == "pgboolean" {
			return map[bool]string{true: "t", false: "f"}[b], nil
		}
		return strconv.FormatBool(b), nil
	case KindCSV:
		items := splitCSV(raw)
		for _, it := range items {
			if p.Type == "list of integers" {
				if _, err := strconv.ParseInt(it, 10, 64); err != nil {
					return "", usageErr("bad_value", "pass comma-separated integers, e.g. 1,6,76",
						"invalid %s %q: %q is not an integer", label, raw, it)
				}
			}
			if err := checkEnum(p, label, it); err != nil {
				return "", err
			}
		}
		return strings.Join(items, ","), nil
	case KindJSON:
		if p.isArray() && !strings.HasPrefix(raw, "[") {
			items := splitCSV(raw)
			arr := make([]any, len(items))
			for i, it := range items {
				if p.intItems() {
					if _, err := strconv.ParseInt(it, 10, 64); err != nil {
						return "", usageErr("bad_value", "pass comma-separated integers or a JSON array",
							"invalid %s %q: %q is not an integer", label, raw, it)
					}
					arr[i] = json.Number(it)
				} else {
					arr[i] = it
				}
			}
			b, _ := marshalJSON(arr)
			raw = string(b)
		}
		if !json.Valid([]byte(raw)) {
			return "", usageErr("bad_json", "pass valid JSON text (quote it for the shell)",
				"invalid %s: not valid JSON", label)
		}
		if len(p.Enum) > 0 && p.isArray() {
			var items []any
			if err := json.Unmarshal([]byte(raw), &items); err == nil {
				for _, it := range items {
					if err := checkEnum(p, label, scalarString(it)); err != nil {
						return "", err
					}
				}
			}
		}
		return raw, nil
	}
	return raw, checkEnum(p, label, raw)
}

func checkEnum(p Param, label, v string) error {
	if len(p.Enum) == 0 || p.EnumOpen || slices.Contains(p.EnumStrings(), v) {
		return nil
	}
	return usageErr("invalid_value", enumHint(p, ""), "invalid %s value %q", label, v)
}

func enumHint(p Param, fallback string) string {
	if len(p.Enum) == 0 {
		return fallback
	}
	return "valid values: " + strings.Join(p.EnumStrings(), ", ")
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "true", "t", "1", "yes", "y", "on":
		return true, nil
	case "false", "f", "0", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("not a boolean")
}

func splitCSV(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func ParseTime(s string, endOfDay bool) (t time.Time, dateOnly bool, err error) {
	s = strings.TrimSpace(s)
	if n, perr := strconv.ParseInt(s, 10, 64); perr == nil && n >= 0 {
		if _, cerr := time.Parse("20060102", s); cerr == nil && len(s) == 8 {
			return time.Time{}, false, fmt.Errorf("ambiguous compact date %q", s)
		}
		return time.Unix(n, 0), false, nil
	}
	if t, perr := time.Parse(time.RFC3339, s); perr == nil {
		return t, false, nil
	}
	d, perr := time.ParseInLocation(time.DateOnly, s, time.Local)
	if perr != nil {
		return time.Time{}, false, perr
	}
	if endOfDay {
		d = time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, time.Local)
	}
	return d, true, nil
}

func ArgString(v any) string {
	switch v.(type) {
	case []any, map[string]any:
		b, err := marshalJSON(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
	return scalarString(v)
}

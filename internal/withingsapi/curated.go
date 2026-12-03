package withingsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

type Curated struct {
	Name       string
	Short      string
	Long       string
	Endpoint   string
	Scopes     []string
	Params     []Param
	Streamable bool
	Fields     []DecodedField
	Records    string

	run    func(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error)
	stream func(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, []Warning, error)
}

func (cu *Curated) ToolName() string { return "withings_" + strings.ReplaceAll(cu.Name, "-", "_") }

func (cu *Curated) Run(ctx context.Context, c *Client, in map[string]string, o BuildOpts) (any, error) {
	form, err := NormalizeParams(cu.Params, in, o)
	if err != nil {
		return nil, err
	}
	return cu.run(ctx, c, form, o)
}

func (cu *Curated) Stream(ctx context.Context, c *Client, in map[string]string, o BuildOpts, emit func(any) error) (int, error) {
	requests, _, err := cu.StreamWithWarnings(ctx, c, in, o, emit)
	return requests, err
}

func (cu *Curated) StreamWithWarnings(ctx context.Context, c *Client, in map[string]string, o BuildOpts, emit func(any) error) (int, []Warning, error) {
	form, err := NormalizeParams(cu.Params, in, o)
	if err != nil {
		return 0, nil, err
	}
	return cu.stream(ctx, c, form, o, emit)
}

const defaultMeasureWindow = 30 * 24 * time.Hour

func measureParams(typesDefault, latest string) []Param {
	ps := []Param{
		{Name: "start", Type: "integer", Format: FormatEpoch,
			Description: "Start of the window: YYYY-MM-DD, RFC 3339 or unix seconds. Default: 30 days before end."},
		{Name: "end", Type: "integer", Format: FormatEpoch,
			Description: "End of the window: YYYY-MM-DD (the whole day), RFC 3339 or unix seconds. Default: now."},
		{Name: "last_update", Type: "integer", Format: FormatEpoch,
			Description: "Return everything created or modified since this time instead of a start/end window (for incremental sync)."},
		{Name: "category", Type: "string", Default: "real",
			Enum:        []EnumValue{{Value: "real", Description: "measurements"}, {Value: "goals", Description: "user objectives"}},
			Description: "real = measurements (default), goals = the user's objectives."},
		{Name: "offset", Type: "integer",
			Description: "Resume from the offset a previous page returned when more was true."},
		{Name: "latest", Type: "boolean", Description: latest},
		unitsParam,
	}
	if typesDefault != "" {
		ps = append([]Param{{Name: "types", Type: "string", Format: "comma-separated measure types",
			Description: "Measure types by key or numeric id, e.g. weight,fat_ratio,76. Default: " + typesDefault + ". Keys: " +
				strings.Join(MeasureTypeKeys(), ", ") + "."}}, ps...)
	}
	return ps
}

const latestMeasureDoc = "Return only the newest measure of each type within the window (follows every page itself)."

const measuresLong = "Reads `measure getmeas` and flattens it to one record per measure:\n" +
	"{time (RFC 3339), type (id), key (e.g. \"weight\"), value (raw value x 10^exponent, already applied),\n" +
	"unit, grpid, deviceid, category, attrib, attrib_name? (device, device_ambiguous, manual, manual_at_creation, bpm_auto, confirmed, guided_conditions),\n" +
	"ambiguous (true when the device could not tell which user it measured), model, model_id?, model_name? (the product name of a documented model_id), position?, position_name? (e.g. \"left_arm\" for a body segment;\n" +
	"absent for a position code without a known name, the number is always kept), meaning?, note?, metric?:{value,unit}, feet_inches?, raw:{value,exponent}}.\n" +
	"A unit of \"code\" is a classification: type 130 (atrial fibrillation from ECG) carries its meaning; type 139 (atrial fibrillation from PPG)\n" +
	"has no published value table, so its record carries a note saying the code is undocumented instead of a meaning.\n" +
	"One call returns one page: {measures:[...], count, more, offset, timezone, updatetime, window, units, warnings?}.\n" +
	"warnings is present when the page holds an ambiguous group; it lists the grpids and says how to confirm or reject them.\n" +
	"With latest it also covers an ambiguous group of the window that is older than the records returned.\n" +
	"units=imperial converts kg to lb, m to in and °C to °F (rounded to 2 decimals) and keeps the metric value in metric;\n" +
	"pulse wave velocity stays in m/s, the unit it is quoted in clinically.\n" +
	"The default window is the last 30 days; pass start/end or last_update to change it."

const weighinsLong = "Reads `measure getmeas` and returns one record per weigh-in instead of one per value:\n" +
	"{time (RFC 3339), deviceid, model, model_id?, model_name?, category, attrib, attrib_name?, ambiguous, grpids:[...], readings:{<key>:...}, duplicates?:[...]}.\n" +
	"A reading is {type, position?, position_name?, value, unit, meaning?, note?, metric?, feet_inches?, grpid, raw:{value,exponent}}; a per-segment reading\n" +
	"(fat_free_mass_segments, fat_mass_segments, muscle_mass_segments) is {type, unit, segments:{<limb>:{position, position_name?, value, ...}}}\n" +
	"keyed by limb (right_arm, left_arm, right_leg, left_leg, torso) or position_<code> for a code without a known name.\n" +
	"A whole-body reading the scale tags with one position (BodyFit sends 6 between_legs, and 7 for the water masses) stays a plain reading that carries that position.\n" +
	"An unknown measure type is kept as type_<id>. A second value for a reading the weigh-in already has is kept in duplicates.\n" +
	"Measure groups are one weigh-in when they share device, second, category and attribution. A group without a device (manual entry)\n" +
	"and an ambiguous group (attrib 1) are never merged with another group: each is its own weigh-in.\n" +
	"One call returns one page: {weighins:[...], count, more, offset, timezone, updatetime, window, units, warnings?}; when more is true\n" +
	"the last weigh-in of the page can continue on the next one. latest returns the single newest weigh-in of the window, whole.\n" +
	"warnings is present when a weigh-in is ambiguous; it lists the grpids and says how to confirm or reject them.\n" +
	"With latest it also covers an ambiguous weigh-in of the window that is older than the one returned.\n" +
	"units=imperial converts kg to lb, m to in and °C to °F (rounded to 2 decimals) and keeps the metric value in metric;\n" +
	"pulse wave velocity stays in m/s, the unit it is quoted in clinically.\n" +
	"The default window is the last 30 days; pass start/end or last_update to change it."

func typeKeys(types []int) string {
	keys := make([]string, len(types))
	for i, id := range types {
		keys[i] = MeasureTypeByID(id).Key
	}
	return strings.Join(keys, ", ")
}

func conflictsWithStream(form url.Values, o BuildOpts) error {
	if form.Get("latest") == "true" {
		return usageErr("conflicting_params", "drop one of them",
			"%s already follows every page; it cannot be combined with --all", o.label("latest"))
	}
	return nil
}

func weighinsCommand() Curated {
	cu := Curated{
		Name: "weighins", Short: "Scale weigh-ins, one record per step on the scale with every reading it produced, decoded.",
		Long:     weighinsLong + "\nTypes requested by default: " + typeKeys(BodyTypes) + ".",
		Endpoint: "measure getmeas", Scopes: []string{"user.metrics"},
		Params: measureParams("the body composition set",
			"Return only the newest weigh-in within the window, complete (follows every page itself)."),
		Streamable: true,
	}
	cu.run = func(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
		return runWeighins(ctx, c, form, o)
	}
	cu.stream = func(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, []Warning, error) {
		ep := MustFind("measure", "getmeas")
		params, _, err := measuresRequest(form, o, BodyTypes)
		if err != nil {
			return 0, nil, err
		}
		if err := conflictsWithStream(form, o); err != nil {
			return 0, nil, err
		}
		var (
			held  []Measure
			noted ambiguity
		)
		pages, err := walkMeasures(ctx, c, ep, params, unitsOf(form.Get("units")), func(head measuresHead, ms []Measure) error {
			ms = append(held, ms...)
			held = nil
			if head.more {
				ms, held = splitTrailingSecond(ms)
			}
			noted.note(ms)
			for _, w := range groupWeighins(ms) {
				if err := emit(w); err != nil {
					return err
				}
			}
			return nil
		})
		return pages, noted.warnings(o), err
	}
	return cu
}

func runWeighins(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
	ep := MustFind("measure", "getmeas")
	params, window, err := measuresRequest(form, o, BodyTypes)
	if err != nil {
		return nil, err
	}
	units := unitsOf(form.Get("units"))
	page := &WeighinsPage{Window: window, Units: units}
	var noted ambiguity
	finish := func(ws []Weighin, fetched []Measure) (any, error) {
		page.Weighins = ws
		page.Count = len(ws)
		for _, w := range ws {
			if w.Ambiguous {
				noted.note([]Measure{{GrpID: w.GrpIDs[0], Ambiguous: true}})
			}
		}
		noted.noteOutside(fetched)
		page.Warnings = noted.warnings(o)
		return page, nil
	}

	if form.Get("latest") == "true" {
		var all []Measure
		if _, err := walkMeasures(ctx, c, ep, params, units, func(head measuresHead, ms []Measure) error {
			page.Timezone, page.UpdateTime = head.Timezone, head.updateTime()
			all = append(all, ms...)
			return nil
		}); err != nil {
			return nil, err
		}
		return finish(newestWeighin(groupWeighins(all)), all)
	}

	head, ms, err := measuresPage(ctx, c, ep, params, units)
	if err != nil {
		return nil, err
	}
	page.Timezone, page.UpdateTime = head.Timezone, head.updateTime()
	page.More = head.more
	if n, err := strconv.ParseInt(head.offset, 10, 64); err == nil {
		page.Offset = n
	}
	return finish(groupWeighins(ms), nil)
}

func measuresCommand(name, short string, types []int) Curated {
	long := measuresLong
	typesDefault := "all types"
	if types != nil {
		long += "\nTypes returned: " + typeKeys(types) + "."
		typesDefault = ""
	}
	cu := Curated{
		Name: name, Short: short, Long: long,
		Endpoint: "measure getmeas", Scopes: []string{"user.metrics"},
		Params: measureParams(typesDefault, latestMeasureDoc), Streamable: true,
	}
	cu.run = func(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
		return runMeasures(ctx, c, form, o, types)
	}
	cu.stream = func(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, []Warning, error) {
		ep := MustFind("measure", "getmeas")
		params, _, err := measuresRequest(form, o, types)
		if err != nil {
			return 0, nil, err
		}
		if err := conflictsWithStream(form, o); err != nil {
			return 0, nil, err
		}
		var noted ambiguity
		pages, err := walkMeasures(ctx, c, ep, params, unitsOf(form.Get("units")), func(_ measuresHead, ms []Measure) error {
			noted.note(ms)
			for _, m := range ms {
				if err := emit(m); err != nil {
					return err
				}
			}
			return nil
		})
		return pages, noted.warnings(o), err
	}
	return cu
}

type MeasuresPage struct {
	Measures   []Measure         `json:"measures"`
	Count      int               `json:"count"`
	More       bool              `json:"more"`
	Offset     any               `json:"offset"`
	Timezone   string            `json:"timezone,omitempty"`
	UpdateTime string            `json:"updatetime,omitempty"`
	Window     map[string]string `json:"window"`
	Units      string            `json:"units"`
	Warnings   []Warning         `json:"warnings,omitempty"`
}

func (p *MeasuresPage) finish(o BuildOpts, fetched []Measure) *MeasuresPage {
	var noted ambiguity
	noted.note(p.Measures)
	noted.noteOutside(fetched)
	p.Count = len(p.Measures)
	p.Warnings = noted.warnings(o)
	return p
}

func measuresRequest(form url.Values, o BuildOpts, fixedTypes []int) (url.Values, map[string]string, error) {
	in := map[string]string{}
	window := map[string]string{}
	types := fixedTypes
	if v := form.Get("types"); v != "" {
		ids, err := ResolveMeasureTypes(v, o.label("types"))
		if err != nil {
			return nil, nil, err
		}
		types = ids
	}
	if len(types) > 0 {
		strs := make([]string, len(types))
		for i, id := range types {
			strs[i] = strconv.Itoa(id)
		}
		in["meastypes"] = strings.Join(strs, ",")
	}
	in["category"] = "1"
	if form.Get("category") == "goals" {
		in["category"] = "2"
	}
	if v := form.Get("offset"); v != "" {
		in["offset"] = v
	}
	rfc := func(epoch string) string {
		n, _ := strconv.ParseInt(epoch, 10, 64)
		return time.Unix(n, 0).Format(time.RFC3339)
	}
	if lu := form.Get("last_update"); lu != "" {
		if form.Get("start") != "" || form.Get("end") != "" {
			return nil, nil, usageErr("conflicting_params", "pass either a window or "+o.label("last_update"),
				"%s cannot be combined with %s/%s", o.label("last_update"), o.label("start"), o.label("end"))
		}
		in["lastupdate"] = lu
		window["last_update"] = rfc(lu)
	} else {
		end := form.Get("end")
		if end == "" {
			end = strconv.FormatInt(o.now().Unix(), 10)
		}
		start := form.Get("start")
		if start == "" {
			e, _ := strconv.ParseInt(end, 10, 64)
			start = strconv.FormatInt(e-int64(defaultMeasureWindow/time.Second), 10)
		}
		in["startdate"], in["enddate"] = start, end
		window["start"], window["end"] = rfc(start), rfc(end)
	}
	labels := map[string]string{"startdate": "start", "enddate": "end", "lastupdate": "last_update", "meastypes": "types"}
	inner := o
	inner.Label = func(name string) string {
		if l, ok := labels[name]; ok {
			name = l
		}
		return o.label(name)
	}
	params, err := MustFind("measure", "getmeas").BuildParams(in, inner)
	return params, window, err
}

func runMeasures(ctx context.Context, c *Client, form url.Values, o BuildOpts, fixedTypes []int) (any, error) {
	ep := MustFind("measure", "getmeas")
	params, window, err := measuresRequest(form, o, fixedTypes)
	if err != nil {
		return nil, err
	}
	units := unitsOf(form.Get("units"))
	page := &MeasuresPage{Measures: []Measure{}, Window: window, Units: units}

	if form.Get("latest") == "true" {
		var all []Measure
		if _, err := walkMeasures(ctx, c, ep, params, units, func(head measuresHead, ms []Measure) error {
			page.setHead(head)
			all = append(all, ms...)
			return nil
		}); err != nil {
			return nil, err
		}
		page.Measures = append(page.Measures, latestPerType(all)...)
		return page.finish(o, all), nil
	}

	head, ms, err := measuresPage(ctx, c, ep, params, units)
	if err != nil {
		return nil, err
	}
	page.setHead(head)
	page.Measures = append(page.Measures, ms...)
	page.More = head.more
	if n, err := strconv.ParseInt(head.offset, 10, 64); err == nil {
		page.Offset = n
	}
	return page.finish(o, nil), nil
}

type measuresHead struct {
	Timezone   string `json:"timezone"`
	UpdateTime int64  `json:"updatetime"`
	more       bool
	offset     string
}

func (h measuresHead) updateTime() string {
	if h.UpdateTime <= 0 {
		return ""
	}
	return time.Unix(h.UpdateTime, 0).UTC().Format(time.RFC3339)
}

func (p *MeasuresPage) setHead(h measuresHead) {
	p.Timezone, p.UpdateTime = h.Timezone, h.updateTime()
}

func measuresPage(ctx context.Context, c *Client, ep *Endpoint, params url.Values, units string) (measuresHead, []Measure, error) {
	var head measuresHead
	body, err := c.Call(ctx, ep, params)
	if err != nil {
		return head, nil, err
	}
	_ = json.Unmarshal(body, &head)
	head.more, head.offset = MoreOffset(body)
	groups, err := Records(body, ep.ListKey)
	if err != nil {
		return head, nil, err
	}
	var out []Measure
	for _, g := range groups {
		ms, err := flattenGroup(g, head.Timezone)
		if err != nil {
			return head, nil, err
		}
		for i := range ms {
			convertMeasure(&ms[i], units)
		}
		out = append(out, ms...)
	}
	return head, out, nil
}

func walkMeasures(ctx context.Context, c *Client, ep *Endpoint, params url.Values, units string, fn func(measuresHead, []Measure) error) (int, error) {
	pages := 0
	seen := map[string]bool{params.Get("offset"): true}
	for {
		pages++
		head, ms, err := measuresPage(ctx, c, ep, params, units)
		if err != nil {
			return pages, err
		}
		if err := fn(head, ms); err != nil {
			return pages, err
		}
		if !head.more {
			return pages, nil
		}
		if seen[head.offset] || pages >= maxPages {
			return pages, envelope.New(envelope.KindAPI, "pagination_stuck",
				"measure getmeas: Withings reported more data but did not advance the offset", "retry later, or narrow the window")
		}
		seen[head.offset] = true
		params = cloneValues(params)
		params.Set("offset", head.offset)
	}
}

func decodeBody(body json.RawMessage, out any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return badResponse("could not decode the response body: " + err.Error())
	}
	return nil
}

func badResponse(msg string) *envelope.Error {
	return envelope.New(envelope.KindAPI, "bad_response", msg, "retry; report it if it persists")
}

func runDevices(ctx context.Context, c *Client, _ url.Values, _ BuildOpts) (any, error) {
	body, err := c.Call(ctx, MustFind("user", "getdevice"), url.Values{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Devices []map[string]any `json:"devices"`
	}
	if err := decodeBody(body, &out); err != nil {
		return nil, err
	}
	if out.Devices == nil {
		out.Devices = []map[string]any{}
	}
	for _, d := range out.Devices {
		if name := ModelName(d["model_id"]); name != "" {
			d["model_name"] = name
		}
		if n, ok := d["last_session_date"].(json.Number); ok {
			if secs, err := n.Int64(); err == nil && secs > 0 {
				d["last_session_time"] = time.Unix(secs, 0).UTC().Format(time.RFC3339)
			}
		}
	}
	return map[string]any{"devices": out.Devices, "count": len(out.Devices)}, nil
}

func runGoals(ctx context.Context, c *Client, form url.Values, _ BuildOpts) (any, error) {
	body, err := c.Call(ctx, MustFind("user", "getgoals"), url.Values{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Goals struct {
			Steps  *json.Number `json:"steps"`
			Sleep  *json.Number `json:"sleep"`
			Weight *struct {
				Value json.Number `json:"value"`
				Unit  int         `json:"unit"`
			} `json:"weight"`
		} `json:"goals"`
	}
	if err := decodeBody(body, &out); err != nil {
		return nil, err
	}
	goals := map[string]any{"steps": out.Goals.Steps, "sleep_seconds": out.Goals.Sleep, "weight": nil}
	if w := out.Goals.Weight; w != nil {
		target := Measure{Value: Decimal(w.Value, w.Unit), Unit: "kg"}
		convertMeasure(&target, unitsOf(form.Get("units")))
		weight := map[string]any{
			"value": target.Value, "unit": target.Unit,
			"raw": RawMeasure{Value: w.Value, Exponent: w.Unit},
		}
		if target.Metric != nil {
			weight["metric"] = target.Metric
		}
		goals["weight"] = weight
	}
	return map[string]any{"goals": goals}, nil
}

func runWhoami(context.Context, *Client, url.Values, BuildOpts) (any, error) {
	st := cliauth.CurrentStatus()
	if !st.Authenticated {
		return nil, cliauth.Envelope(cliauth.ErrNotFound)
	}
	return map[string]any{
		"userid":     st.UserID,
		"method":     st.Method,
		"scopes":     st.Scopes,
		"demo":       st.Demo,
		"expires_at": st.ExpiresAt,
		"note": "Withings exposes no profile (name, email, birthdate) to public applications; " +
			"the user id is the only identity. It is null when an explicitly supplied access token is in use instead of a stored login.",
	}, nil
}

var CuratedCommands = slices.Concat(measureAndAccountCommands, decodedCommands())

var measureAndAccountCommands = []Curated{
	measuresCommand("measures", "Measures decoded to one record per value (weight, body composition, blood pressure, ...).", nil),
	measuresCommand("weight", "Weight history, decoded to kilograms.", WeightTypes),
	measuresCommand("body", "Body composition from the scale (weight, fat, muscle, bone, water, ...), decoded.", BodyTypes),
	measuresCommand("bp", "Blood pressure (systolic, diastolic) and pulse, decoded.", BPTypes),
	weighinsCommand(),
	{
		Name: "devices", Short: "The user's devices (model, type, battery, last sync).",
		Long: "Reads `user getdevice` and prints {devices:[...], count}; each device gains last_session_time (RFC 3339) and,\n" +
			"when its model_id is in the documented model table, model_name. A model Withings has not documented passes through unchanged.",
		Endpoint: "user getdevice", Scopes: []string{"user.info"}, run: runDevices,
	},
	{
		Name: "goals", Short: "The user's goals: daily steps, sleep duration, target weight (decoded to kg).",
		Long: "Reads `user getgoals` and prints {goals:{steps, sleep_seconds, weight:{value, unit, metric?, raw}}}.\n" +
			"units=imperial gives the target weight in lb (2 decimals) and keeps the kg value in metric.",
		Endpoint: "user getgoals", Scopes: []string{"user.metrics", "user.info"}, Params: []Param{unitsParam}, run: runGoals,
	},
	{
		Name: "whoami", Short: "Who the stored credentials belong to (user id, scopes, demo flag). No network call.",
		Long: "Prints {userid, method, scopes, demo, expires_at, note}. Withings offers public applications no profile endpoint.",
		run:  runWhoami,
	},
}

func FindCurated(name string) (*Curated, bool) {
	for i := range CuratedCommands {
		if CuratedCommands[i].Name == name {
			return &CuratedCommands[i], true
		}
	}
	return nil, false
}

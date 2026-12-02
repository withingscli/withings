package withingsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

// Curated is a high-level command built on a registry endpoint: it decodes
// what the raw endpoint returns (units, exponents, timestamps) so a caller
// never has to. Like Endpoint, it is the one definition behind a CLI command,
// its schema entry and its MCP tool.
type Curated struct {
	Name     string   // CLI command and, prefixed with withings_, the MCP tool
	Short    string   // one line
	Long     string   // what the output looks like
	Endpoint string   // the registry endpoint it calls ("" when it calls none)
	Scopes   []string // OAuth scopes needed
	Params   []Param
	// Streamable commands page; the CLI adds --all for them.
	Streamable bool

	run    func(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error)
	stream func(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, error)
}

// ToolName is the MCP tool name.
func (cu *Curated) ToolName() string { return "withings_" + cu.Name }

// Run executes the command for raw caller input and returns the document to print.
func (cu *Curated) Run(ctx context.Context, c *Client, in map[string]string, o BuildOpts) (any, error) {
	form, err := NormalizeParams(cu.Params, in, o)
	if err != nil {
		return nil, err
	}
	return cu.run(ctx, c, form, o)
}

// Stream executes a Streamable command across every page, emitting one record
// at a time, and returns the number of requests made.
func (cu *Curated) Stream(ctx context.Context, c *Client, in map[string]string, o BuildOpts, emit func(any) error) (int, error) {
	form, err := NormalizeParams(cu.Params, in, o)
	if err != nil {
		return 0, err
	}
	return cu.stream(ctx, c, form, o, emit)
}

// defaultMeasureWindow is how far back the measure commands look when the
// caller gives no start and no last_update.
const defaultMeasureWindow = 30 * 24 * time.Hour

func measureParams(withTypes bool) []Param {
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
		{Name: "latest", Type: "boolean",
			Description: "Return only the newest measure of each type within the window (follows every page itself)."},
	}
	if withTypes {
		ps = append([]Param{{Name: "types", Type: "string", Format: "comma-separated measure types",
			Description: "Measure types by key or numeric id, e.g. weight,fat_ratio,76. Default: all types. Keys: " +
				strings.Join(MeasureTypeKeys(), ", ") + "."}}, ps...)
	}
	return ps
}

const measuresLong = "Reads `measure getmeas` and flattens it to one record per measure:\n" +
	"{time (RFC 3339), type (id), key (e.g. \"weight\"), value (raw value x 10^exponent, already applied),\n" +
	"unit, grpid, deviceid, category, attrib, model, position?, meaning?, raw:{value,exponent}}.\n" +
	"One call returns one page: {measures:[...], count, more, offset, timezone, updatetime, window}.\n" +
	"The default window is the last 30 days; pass start/end or last_update to change it."

func measuresCommand(name, short string, types []int) Curated {
	long := measuresLong
	if types != nil {
		keys := make([]string, len(types))
		for i, id := range types {
			keys[i] = MeasureTypeByID(id).Key
		}
		long += "\nTypes returned: " + strings.Join(keys, ", ") + "."
	}
	cu := Curated{
		Name: name, Short: short, Long: long,
		Endpoint: "measure getmeas", Scopes: []string{"user.metrics"},
		Params: measureParams(types == nil), Streamable: true,
	}
	cu.run = func(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
		return runMeasures(ctx, c, form, o, types)
	}
	cu.stream = func(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, error) {
		ep := MustFind("measure", "getmeas")
		params, _, err := measuresRequest(form, o, types)
		if err != nil {
			return 0, err
		}
		if form.Get("latest") == "true" {
			return 0, usageErr("conflicting_params", "drop one of them",
				"%s already follows every page; it cannot be combined with --all", o.label("latest"))
		}
		return walkMeasures(ctx, c, ep, params, func(_ measuresHead, ms []Measure) error {
			for _, m := range ms {
				if err := emit(m); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return cu
}

// MeasuresPage is the document the measure commands print.
type MeasuresPage struct {
	Measures   []Measure         `json:"measures"`
	Count      int               `json:"count"`
	More       bool              `json:"more"`
	Offset     any               `json:"offset"` // pass as offset for the next page when more is true
	Timezone   string            `json:"timezone,omitempty"`
	UpdateTime string            `json:"updatetime,omitempty"`
	Window     map[string]string `json:"window"`
}

// measuresRequest maps the curated parameters onto `measure getmeas`.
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
	page := &MeasuresPage{Measures: []Measure{}, Window: window}

	if form.Get("latest") == "true" {
		var all []Measure
		if _, err := walkMeasures(ctx, c, ep, params, func(head measuresHead, ms []Measure) error {
			page.setHead(head)
			all = append(all, ms...)
			return nil
		}); err != nil {
			return nil, err
		}
		page.Measures = append(page.Measures, latestPerType(all)...)
		page.Count = len(page.Measures)
		return page, nil
	}

	head, ms, err := measuresPage(ctx, c, ep, params)
	if err != nil {
		return nil, err
	}
	page.setHead(head)
	page.Measures = append(page.Measures, ms...)
	page.Count = len(page.Measures)
	page.More = head.more
	if n, err := strconv.ParseInt(head.offset, 10, 64); err == nil {
		page.Offset = n
	}
	return page, nil
}

// measuresHead is the response-level part of a getmeas body.
type measuresHead struct {
	Timezone   string `json:"timezone"`
	UpdateTime int64  `json:"updatetime"`
	more       bool
	offset     string
}

func (p *MeasuresPage) setHead(h measuresHead) {
	p.Timezone = h.Timezone
	if h.UpdateTime > 0 {
		p.UpdateTime = time.Unix(h.UpdateTime, 0).UTC().Format(time.RFC3339)
	}
}

// measuresPage fetches and decodes one getmeas page.
func measuresPage(ctx context.Context, c *Client, ep *Endpoint, params url.Values) (measuresHead, []Measure, error) {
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
		out = append(out, ms...)
	}
	return head, out, nil
}

// walkMeasures follows more/offset across every getmeas page, handing each
// page's decoded measures to fn. It returns the number of calls made,
// including one that failed.
func walkMeasures(ctx context.Context, c *Client, ep *Endpoint, params url.Values, fn func(measuresHead, []Measure) error) (int, error) {
	pages := 0
	seen := map[string]bool{params.Get("offset"): true}
	for {
		pages++ // the request counts whether or not it succeeds
		head, ms, err := measuresPage(ctx, c, ep, params)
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
		if n, ok := d["last_session_date"].(json.Number); ok {
			if secs, err := n.Int64(); err == nil && secs > 0 {
				d["last_session_time"] = time.Unix(secs, 0).UTC().Format(time.RFC3339)
			}
		}
	}
	return map[string]any{"devices": out.Devices, "count": len(out.Devices)}, nil
}

func runGoals(ctx context.Context, c *Client, _ url.Values, _ BuildOpts) (any, error) {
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
		goals["weight"] = map[string]any{
			"value": Decimal(w.Value, w.Unit), "unit": "kg",
			"raw": RawMeasure{Value: w.Value, Exponent: w.Unit},
		}
	}
	return map[string]any{"goals": goals}, nil
}

// runWhoami reports the identity behind the stored credentials. Withings has
// no profile endpoint for public applications (`user get` is partner-only),
// so the user id from the token response is all there is; nothing is fetched.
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

// CuratedCommands are the high-level commands, in help order.
var CuratedCommands = []Curated{
	measuresCommand("measures", "Measures decoded to one record per value (weight, body composition, blood pressure, ...).", nil),
	measuresCommand("weight", "Weight history, decoded to kilograms.", WeightTypes),
	measuresCommand("body", "Body composition from the scale (weight, fat, muscle, bone, water, ...), decoded.", BodyTypes),
	measuresCommand("bp", "Blood pressure (systolic, diastolic) and pulse, decoded.", BPTypes),
	{
		Name: "devices", Short: "The user's devices (model, type, battery, last sync).",
		Long:     "Reads `user getdevice` and prints {devices:[...], count}; each device gains last_session_time (RFC 3339).",
		Endpoint: "user getdevice", Scopes: []string{"user.info"}, run: runDevices,
	},
	{
		Name: "goals", Short: "The user's goals: daily steps, sleep duration, target weight (decoded to kg).",
		Long:     "Reads `user getgoals` and prints {goals:{steps, sleep_seconds, weight:{value, unit, raw}}}.",
		Endpoint: "user getgoals", Scopes: []string{"user.metrics", "user.info"}, run: runGoals,
	},
	{
		Name: "whoami", Short: "Who the stored credentials belong to (user id, scopes, demo flag). No network call.",
		Long: "Prints {userid, method, scopes, demo, expires_at, note}. Withings offers public applications no profile endpoint.",
		run:  runWhoami,
	},
}

// FindCurated returns the curated command with that name.
func FindCurated(name string) (*Curated, bool) {
	for i := range CuratedCommands {
		if CuratedCommands[i].Name == name {
			return &CuratedCommands[i], true
		}
	}
	return nil, false
}

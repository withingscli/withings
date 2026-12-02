package withingsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type DecodedField struct {
	Source       string
	Key          string
	Unit         string
	ImperialKey  string
	ImperialUnit string

	base string
}

var unitSuffixes = map[string]string{
	"s": "_seconds", "m": "_m", "kcal": "_kcal", "bpm": "_bpm", "ms": "_ms", "°C": "_celsius", "%": "_percent",
	"floors": "_floors", "breaths/min": "_breaths_per_min", "events/min": "_per_min", "mmHg": "_mmhg", "Hz": "_hz",
	"mi": "_mi", "ft": "_ft", "yd": "_yd", "°F": "_fahrenheit",
}

func field(source, unit string) DecodedField {
	return DecodedField{Source: source, Unit: unit, base: source, Key: source + unitSuffixes[unit]}
}

func (f DecodedField) named(base string) DecodedField {
	f.base, f.Key = base, base+unitSuffixes[f.Unit]
	return f
}

func (f DecodedField) imperial(unit string) DecodedField {
	f.ImperialUnit, f.ImperialKey = unit, f.base+unitSuffixes[unit]
	return f
}

func heartRateZones() []DecodedField {
	return []DecodedField{
		field("hr_zone_0", "s").named("hr_zone_0_light"), field("hr_zone_1", "s").named("hr_zone_1_moderate"),
		field("hr_zone_2", "s").named("hr_zone_2_intense"), field("hr_zone_3", "s").named("hr_zone_3_maximal"),
	}
}

func heartRateSummary() []DecodedField {
	return []DecodedField{field("hr_average", "bpm"), field("hr_min", "bpm"), field("hr_max", "bpm")}
}

func coreBodyTemperature(order ...string) []DecodedField {
	out := make([]DecodedField, 0, len(order)+1)
	for _, which := range order {
		out = append(out, field("core_body_temperature_"+which, "°C").imperial("°F"))
	}
	return append(out, field("core_body_temperature_status", ""))
}

func joinFields(groups ...[]DecodedField) []DecodedField {
	return slices.Concat(groups...)
}

var activityFields = joinFields(
	[]DecodedField{
		field("steps", ""), field("distance", "m").imperial("mi"), field("elevation", "floors"),
		field("soft", "s"), field("moderate", "s"), field("intense", "s"), field("active", "s"),
		field("calories", "kcal"), field("totalcalories", "kcal"),
	},
	heartRateSummary(), heartRateZones(),
)

var intradayFields = []DecodedField{
	field("steps", ""), field("elevation", "floors"), field("calories", "kcal"), field("distance", "m").imperial("ft"),
	field("stroke", "").named("strokes"), field("pool_lap", "").named("pool_laps"), field("duration", "s"),
	field("heart_rate", "bpm"), field("spo2_auto", "%"), field("rmssd", "ms"), field("sdnn1", "ms"), field("hrv_quality", ""),
	field("core_body_temperature", "°C").imperial("°F"), field("rr", "breaths/min"), field("chest_movement_rate", "events/min"),
}

var workoutFields = joinFields(
	[]DecodedField{
		field("calories", "kcal"), field("intensity", ""), field("manual_intensity", ""),
		field("manual_distance", "m").imperial("mi"), field("manual_calories", "kcal"),
	},
	heartRateSummary(), heartRateZones(),
	[]DecodedField{field("pause_duration", "s"), field("algo_pause_duration", "s"), field("spo2_average", "%")},
	coreBodyTemperature("avg", "min", "max"),
	[]DecodedField{
		field("steps", ""), field("distance", "m").imperial("mi"), field("elevation", "floors"),
		field("pool_laps", ""), field("strokes", ""), field("pool_length", "m").imperial("yd"),
	},
)

const nightEventsField = "night_events"

var nightFields = joinFields(
	[]DecodedField{
		field("total_timeinbed", "s"), field("total_sleep_time", "s"), field("asleepduration", "s"),
		field("lightsleepduration", "s"), field("remsleepduration", "s"), field("deepsleepduration", "s"),
		field("sleep_efficiency", ""), field("sleep_latency", "s"), field("wakeup_latency", "s"), field("wakeupduration", "s"),
		field("wakeupcount", ""), field("waso", "s"), field("nb_rem_episodes", ""), field("breathing_disturbances_intensity", ""),
		field("apnea_hypopnea_index", ""), field("withings_index", ""), field("durationtosleep", "s"), field("durationtowakeup", "s"),
		field("out_of_bed_count", ""),
	},
	heartRateSummary(),
	[]DecodedField{
		field("rr_average", "breaths/min"), field("rr_min", "breaths/min"), field("rr_max", "breaths/min"),
		field("breathing_quality_assessment", ""), field("snoring", "s"), field("snoringepisodecount", ""), field("sleep_score", ""),
		field(nightEventsField, ""), field("mvt_score_avg", ""), field("mvt_active_duration", "s"),
		field("rmssd_start_avg", "ms"), field("rmssd_end_avg", "ms"),
		field("chest_movement_rate_wellness_average", "events/min"), field("chest_movement_rate_wellness_min", "events/min"),
		field("chest_movement_rate_wellness_max", "events/min"), field("breathing_sounds", "s"),
		field("breathing_sounds_episode_count", ""), field("chest_movement_rate_average", "events/min"),
		field("chest_movement_rate_min", "events/min"), field("chest_movement_rate_max", "events/min"),
	},
	coreBodyTemperature("min", "max", "avg"),
)

var sleepStageFields = []DecodedField{
	field("hr", "bpm"), field("rr", "breaths/min"), field("snoring", "s"), field("sdnn_1", "ms"), field("rmssd", "ms"),
	field("hrv_quality", ""), field("mvt_score", ""), field("chest_movement_rate", "events/min"), field("withings_index", ""),
	field("breathing_sounds", "s"),
}

var ecgFields = []DecodedField{
	field("ecg.signalid", ""), field("ecg.afib", ""), field("ecg.afib_details", ""),
	field("bloodpressure.diastole", "mmHg"), field("bloodpressure.systole", "mmHg"),
	field("stetho.signalid", ""), field("heart_rate", "bpm"),
}

var ecgSignalFields = []DecodedField{
	field("signal", ""), field("sampling_frequency", "Hz"), field("wearposition", ""), field("heart_rate", ""),
}

var stethoscopeFields = []DecodedField{field("signalid", ""), field("vhd", "")}

var stethoscopeSignalFields = []DecodedField{
	field("signal", ""), field("frequency", "Hz"), field("duration", ""), field("position", ""), field("vhd", ""),
}

type imperialFactor struct{ factor, offset *big.Rat }

var imperialTargets = map[string]imperialFactor{
	"mi": {new(big.Rat).Inv(rat("1609.344")), new(big.Rat)},
	"ft": {new(big.Rat).Inv(rat("0.3048")), new(big.Rat)},
	"yd": {new(big.Rat).Inv(rat("0.9144")), new(big.Rat)},
	"°F": {rat("9/5"), rat("32")},
}

func convertTo(value any, target string) (json.Number, bool) {
	number, isNumber := value.(json.Number)
	conv, known := imperialTargets[target]
	if !isNumber || !known {
		return "", false
	}
	r, parsed := new(big.Rat).SetString(number.String())
	if !parsed {
		return "", false
	}
	r.Mul(r, conv.factor).Add(r, conv.offset)
	return Decimal(json.Number(roundedHundredths(r).String()), -imperialPlaces), true
}

type rawRecord map[string]any

func decodeRecord(raw json.RawMessage, what string) (rawRecord, error) {
	var rec rawRecord
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&rec); err != nil || rec == nil {
		return nil, badResponse("could not decode " + what + ": Withings sent something that is not a JSON object")
	}
	return rec, nil
}

func (r rawRecord) take(key string) (any, bool) {
	v, present := r[key]
	delete(r, key)
	return v, present && v != nil
}

func (r rawRecord) object(key string) (rawRecord, bool) {
	nested, isObject := r[key].(map[string]any)
	if !isObject {
		return nil, false
	}
	delete(r, key)
	return nested, true
}

func (r rawRecord) keep(rec *orderedObject, keys ...string) {
	for _, key := range keys {
		if v, present := r.take(key); present {
			rec.set(key, v)
		}
	}
}

func (r rawRecord) keepAs(rec *orderedObject, source, key string) {
	if v, present := r.take(source); present {
		rec.set(key, v)
	}
}

func (r rawRecord) keepCode(rec *orderedObject, key, nameKey string, names map[int]string) {
	code, present := r.take(key)
	if !present {
		return
	}
	rec.set(key, code)
	if name := codeName(names, code); name != "" {
		rec.set(nameKey, name)
	}
}

func (r rawRecord) keepTime(rec *orderedObject, source, key string, loc *time.Location) {
	v, present := r.take(source)
	if !present {
		return
	}
	if secs, isEpoch := epochOf(v); isEpoch {
		rec.set(key, timeIn(secs, loc))
		return
	}
	rec.set(key, v)
}

func (r rawRecord) keepModel(rec *orderedObject, idKey string) {
	model, hasModel := r.take("model")
	if hasModel {
		rec.set("model", model)
	}
	named := model
	if idKey != "" {
		id, hasID := r.take(idKey)
		if hasID {
			rec.set("model_id", id)
		}
		named = id
	}
	if _, isNumber := named.(json.Number); !isNumber {
		return
	}
	if name := ModelName(named); name != "" {
		rec.set("model_name", name)
	}
}

func (r rawRecord) keepSleepModel(rec *orderedObject) {
	model, present := r.take("model")
	if present {
		rec.set("model", model)
		if kind := codeName(sleepModelTypes, model); kind != "" {
			rec.set("model_type", kind)
		}
	}
	if id, hasID := r.take("model_id"); hasID {
		rec.set("model_id", id)
		if name := ModelName(id); name != "" {
			rec.set("model_name", name)
		}
	}
}

func (r rawRecord) keepFields(rec *orderedObject, fields []DecodedField, units string, special func(f DecodedField, v any) any) {
	for _, f := range fields {
		v, present := r.take(f.Source)
		if !present {
			continue
		}
		if special != nil {
			v = special(f, v)
		}
		rec.set(f.Key, v)
		if units != UnitsImperial || f.ImperialKey == "" {
			continue
		}
		if converted, done := convertTo(v, f.ImperialUnit); done {
			rec.set(f.ImperialKey, converted)
		}
	}
}

func (r rawRecord) keepRest(rec *orderedObject) {
	keys := make([]string, 0, len(r))
	for key := range r {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if v := r[key]; v != nil {
			rec.set(key, v)
		}
		delete(r, key)
	}
}

func epochOf(v any) (int64, bool) {
	n, isNumber := v.(json.Number)
	if !isNumber {
		return 0, false
	}
	secs, err := n.Int64()
	return secs, err == nil
}

func timeIn(secs int64, loc *time.Location) string {
	return time.Unix(secs, 0).In(loc).Format(time.RFC3339)
}

func locationOf(tz any) *time.Location {
	name, _ := tz.(string)
	if name == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func (r rawRecord) keepSpan(rec *orderedObject, loc *time.Location) {
	start, startKnown := epochOf(r["startdate"])
	end, endKnown := epochOf(r["enddate"])
	r.keepTime(rec, "startdate", "start", loc)
	r.keepTime(rec, "enddate", "end", loc)
	if startKnown && endKnown {
		rec.set("duration_seconds", end-start)
	}
}

func decodeActivity(raw rawRecord, units string) *orderedObject {
	rec := newOrderedObject()
	loc := locationOf(raw["timezone"])
	raw.keep(rec, "date", "timezone", "deviceid", "hash_deviceid")
	raw.keepCode(rec, "brand", "brand_name", brandNames)
	raw.keep(rec, "is_tracker")
	raw.keepModel(rec, "modelid")
	raw.keepTime(rec, "modified", "modified", loc)
	raw.keepFields(rec, activityFields, units, nil)
	raw.keepRest(rec)
	return rec
}

func decodeIntradaySample(raw rawRecord, units string) *orderedObject {
	rec := newOrderedObject()
	if stamp, present := raw.take("timestamp"); present {
		if secs, isEpoch := epochOf(stamp); isEpoch {
			rec.set("time", timeIn(secs, time.UTC))
		}
		rec.set("timestamp", stamp)
	}
	raw.keep(rec, "deviceid")
	raw.keepModel(rec, "model_id")
	raw.keepFields(rec, intradayFields, units, nil)
	raw.keepRest(rec)
	return rec
}

func decodeWorkout(raw rawRecord, units string) *orderedObject {
	rec := newOrderedObject()
	loc := locationOf(raw["timezone"])
	raw.keep(rec, "id")
	raw.keepCode(rec, "category", "category_name", workoutCategoryNames)
	raw.keep(rec, "date", "timezone")
	raw.keepSpan(rec, loc)
	raw.keep(rec, "deviceid")
	raw.keepModel(rec, "")
	raw.keepCode(rec, "attrib", "attrib_name", attribNames)
	raw.keepTime(rec, "modified", "modified", loc)
	if data, nested := raw.object("data"); nested {
		data.keepFields(rec, workoutFields, units, nil)
		data.keepRest(rec)
	}
	raw.keepRest(rec)
	return rec
}

func decodeNight(raw rawRecord, units string) *orderedObject {
	rec := newOrderedObject()
	loc := locationOf(raw["timezone"])
	raw.keep(rec, "id", "date", "timezone")
	start, _ := epochOf(raw["startdate"])
	raw.keepTime(rec, "startdate", "start", loc)
	raw.keepTime(rec, "enddate", "end", loc)
	raw.keepSleepModel(rec)
	raw.keep(rec, "hash_deviceid", "completed")
	raw.keepTime(rec, "created", "created", loc)
	raw.keepTime(rec, "modified", "modified", loc)
	if data, nested := raw.object("data"); nested {
		data.keepFields(rec, nightFields, units, func(f DecodedField, v any) any {
			if f.Source != nightEventsField {
				return v
			}
			return decodeNightEvents(v, start, loc)
		})
		data.keepRest(rec)
	}
	raw.keepRest(rec)
	return rec
}

type nightEvent struct {
	Time   string `json:"time"`
	Event  int64  `json:"event"`
	Name   string `json:"event_name,omitempty"`
	Offset int64  `json:"offset_seconds"`
}

func decodeNightEvents(v any, start int64, loc *time.Location) any {
	byType, isObject := v.(map[string]any)
	if !isObject {
		return v
	}
	events := []nightEvent{}
	for code, list := range byType {
		event, err := strconv.ParseInt(code, 10, 64)
		offsets, isList := list.([]any)
		if err != nil || !isList {
			return v
		}
		elapsed := int64(0)
		for _, raw := range offsets {
			step, isEpoch := epochOf(raw)
			if !isEpoch {
				return v
			}
			elapsed += step
			events = append(events, nightEvent{
				Time: timeIn(start+elapsed, loc), Event: event, Name: nightEventNames[int(event)], Offset: elapsed,
			})
		}
	}
	slices.SortFunc(events, func(a, b nightEvent) int {
		if a.Offset != b.Offset {
			return int(min(max(a.Offset-b.Offset, -1), 1))
		}
		return int(min(max(a.Event-b.Event, -1), 1))
	})
	return events
}

type seriesSample struct {
	Time      string `json:"time"`
	Timestamp int64  `json:"timestamp"`
	Value     any    `json:"value"`
}

func samplesOf(v any) (any, bool) {
	keyed, isObject := v.(map[string]any)
	if !isObject {
		return v, false
	}
	samples := make([]seriesSample, 0, len(keyed))
	for key, value := range keyed {
		secs, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return v, false
		}
		samples = append(samples, seriesSample{Time: timeIn(secs, time.UTC), Timestamp: secs, Value: value})
	}
	slices.SortFunc(samples, func(a, b seriesSample) int { return int(min(max(a.Timestamp-b.Timestamp, -1), 1)) })
	return samples, true
}

func decodeSleepSegment(raw rawRecord, units string) *orderedObject {
	rec := newOrderedObject()
	raw.keepSpan(rec, time.UTC)
	raw.keepCode(rec, "state", "state_name", sleepStateNames)
	raw.keepSleepModel(rec)
	raw.keepFields(rec, sleepStageFields, units, func(_ DecodedField, v any) any {
		samples, _ := samplesOf(v)
		return samples
	})
	for key, value := range raw {
		if samples, isSeries := samplesOf(value); isSeries && len(value.(map[string]any)) > 0 {
			raw[key] = samples
		}
	}
	raw.keepRest(rec)
	return rec
}

func decodeECG(raw rawRecord, _ string) *orderedObject {
	rec := newOrderedObject()
	if stamp, present := raw.take("timestamp"); present {
		if secs, isEpoch := epochOf(stamp); isEpoch {
			rec.set("time", timeIn(secs, time.UTC))
		}
		rec.set("timestamp", stamp)
	}
	raw.keep(rec, "deviceid")
	raw.keepModel(rec, "")
	if ecg, nested := raw.object("ecg"); nested {
		decoded := newOrderedObject()
		ecg.keep(decoded, "signalid")
		ecg.keepCode(decoded, "afib", "afib_name", afibNames)
		ecg.keepCode(decoded, "afib_details", "afib_details_name", afibDetailNames)
		ecg.keepRest(decoded)
		rec.set("ecg", decoded)
	}
	if pressure, nested := raw.object("bloodpressure"); nested {
		decoded := newOrderedObject()
		pressure.keepAs(decoded, "diastole", "diastole_mmhg")
		pressure.keepAs(decoded, "systole", "systole_mmhg")
		pressure.keepRest(decoded)
		rec.set("bloodpressure", decoded)
	}
	raw.keep(rec, "stetho")
	raw.keepAs(rec, "heart_rate", "heart_rate_bpm")
	raw.keepTime(rec, "modified", "modified", time.UTC)
	raw.keepRest(rec)
	return rec
}

func decodeStethoscope(raw rawRecord, _ string) *orderedObject {
	rec := newOrderedObject()
	loc := locationOf(raw["timezone"])
	if stamp, present := raw.take("timestamp"); present {
		if secs, isEpoch := epochOf(stamp); isEpoch {
			rec.set("time", timeIn(secs, loc))
		}
		rec.set("timestamp", stamp)
	}
	raw.keep(rec, "timezone", "hash_deviceid", "signalid", "vhd")
	raw.keepRest(rec)
	return rec
}

func (r rawRecord) keepSignal(rec *orderedObject, describe func()) (samples int, counted bool) {
	signal, present := r.take("signal")
	if !present {
		return 0, false
	}
	rec.set("signal", signal)
	list, isList := signal.([]any)
	if !isList {
		return 0, false
	}
	describe()
	rec.set("sample_count", len(list))
	return len(list), true
}

func decodeECGSignal(raw rawRecord, signalid string) *orderedObject {
	rec := newOrderedObject()
	rec.set("signalid", json.Number(signalid))
	samples, counted := raw.keepSignal(rec, func() { rec.set("signal_unit", "µV") })
	if frequency, present := raw.take("sampling_frequency"); present {
		rec.set("sampling_frequency_hz", frequency)
		if hz, isNumber := epochOf(frequency); isNumber && hz > 0 && counted && samples > 0 {
			seconds := new(big.Rat).SetFrac64(int64(samples), hz)
			rec.set("duration_seconds", Decimal(json.Number(roundedHundredths(seconds).String()), -imperialPlaces))
		}
	}
	raw.keepCode(rec, "wearposition", "wearposition_name", positionNames)
	raw.keepModel(rec, "")
	if rate, nested := raw.object("heart_rate"); nested {
		decoded := newOrderedObject()
		rate.keep(decoded, "grpid")
		if value, present := rate.take("value"); present {
			decoded.set("value", value)
			decoded.set("unit", "bpm")
		}
		rate.keepTime(decoded, "date", "time", time.UTC)
		rate.keepRest(decoded)
		rec.set("heart_rate", decoded)
	}
	raw.keepRest(rec)
	return rec
}

func decodeStethoscopeSignal(raw rawRecord, signalid string) *orderedObject {
	rec := newOrderedObject()
	rec.set("signalid", json.Number(signalid))
	raw.keepSignal(rec, func() { rec.set("signal_encoding", "G.711 A-law") })
	raw.keepAs(rec, "frequency", "frequency_hz")
	raw.keep(rec, "duration", "format", "size", "resolution", "channel")
	raw.keepModel(rec, "")
	raw.keepCode(rec, "position", "position_name", positionNames)
	raw.keep(rec, "vhd")
	raw.keepRest(rec)
	return rec
}

var decodedLabels = map[string]string{
	"startdateymd": "start", "enddateymd": "end", "startdate": "start", "enddate": "end", "lastupdate": "last_update",
}

func decodedRequest(ep *Endpoint, form url.Values, o BuildOpts, passed ...string) (url.Values, map[string]string, error) {
	in := map[string]string{}
	startName, endName := "startdate", "enddate"
	if _, dated := ep.Param("startdateymd"); dated {
		startName, endName = "startdateymd", "enddateymd"
	}
	start, end := form.Get("start"), form.Get("end")
	if ep.MaxWindowSeconds > 0 && ep.DefaultWindowSeconds == 0 && (start == "") != (end == "") {
		start, end = completedWindow(start, end, ep.MaxWindowSeconds)
	}
	for name, value := range map[string]string{startName: start, endName: end, "lastupdate": form.Get("last_update"), "offset": form.Get("offset")} {
		if value != "" {
			in[name] = value
		}
	}
	for _, name := range passed {
		if value := form.Get(name); value != "" {
			in[name] = value
		}
	}
	inner := o
	inner.Label = func(name string) string {
		if label, renamed := decodedLabels[name]; renamed {
			name = label
		}
		return o.label(name)
	}
	params, err := ep.BuildParams(in, inner)
	if err != nil {
		return nil, nil, err
	}
	return params, windowOf(params, startName, endName), nil
}

func completedWindow(start, end string, span int64) (string, string) {
	if start == "" {
		e, _ := strconv.ParseInt(end, 10, 64)
		return strconv.FormatInt(e-span, 10), end
	}
	s, _ := strconv.ParseInt(start, 10, 64)
	return start, strconv.FormatInt(s+span, 10)
}

func windowOf(params url.Values, startName, endName string) map[string]string {
	window := map[string]string{}
	show := func(value string) string {
		secs, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return value
		}
		return time.Unix(secs, 0).Format(time.RFC3339)
	}
	for key, name := range map[string]string{"start": startName, "end": endName, "last_update": "lastupdate"} {
		if value := params.Get(name); value != "" {
			window[key] = show(value)
		}
	}
	return window
}

type listCommand struct {
	name, short, shape, notes string
	service, action           string
	records                   string
	fields                    []DecodedField
	decode                    func(raw rawRecord, units string) *orderedObject
	extract                   func(body json.RawMessage) ([]rawRecord, error)
	head                      func(body json.RawMessage, page *orderedObject)
}

func (lc *listCommand) endpoint() *Endpoint { return MustFind(lc.service, lc.action) }

func (lc *listCommand) convertible() bool {
	return slices.ContainsFunc(lc.fields, func(f DecodedField) bool { return f.ImperialKey != "" })
}

func (lc *listCommand) recordsOf(body json.RawMessage) ([]rawRecord, error) {
	if lc.extract != nil {
		return lc.extract(body)
	}
	ep := lc.endpoint()
	raws, err := Records(body, ep.ListKey)
	if err != nil {
		return nil, err
	}
	out := make([]rawRecord, 0, len(raws))
	for _, raw := range raws {
		rec, err := decodeRecord(raw, "a record of "+ep.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func (lc *listCommand) run(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
	ep := lc.endpoint()
	params, window, err := decodedRequest(ep, form, o)
	if err != nil {
		return nil, err
	}
	body, err := c.Call(ctx, ep, params)
	if err != nil {
		return nil, err
	}
	raws, err := lc.recordsOf(body)
	if err != nil {
		return nil, err
	}
	units := unitsOf(form.Get("units"))
	records := make([]*orderedObject, 0, len(raws))
	for _, raw := range raws {
		records = append(records, lc.decode(raw, units))
	}
	page := newOrderedObject()
	if lc.head != nil {
		lc.head(body, page)
	}
	page.set(lc.records, records)
	page.set("count", len(records))
	if ep.Paginated() {
		more, offset := MoreOffset(body)
		next, _ := strconv.ParseInt(offset, 10, 64)
		page.set("more", more)
		page.set("offset", next)
	}
	page.set("window", window)
	if lc.convertible() {
		page.set("units", units)
	}
	return page, nil
}

func (lc *listCommand) stream(ctx context.Context, c *Client, form url.Values, o BuildOpts, emit func(any) error) (int, []Warning, error) {
	ep := lc.endpoint()
	o.AllowWideWindow = true
	params, _, err := decodedRequest(ep, form, o)
	if err != nil {
		return 0, nil, err
	}
	units := unitsOf(form.Get("units"))
	requests, err := c.walk(ctx, ep, params, func(body json.RawMessage) error {
		raws, err := lc.recordsOf(body)
		if err != nil {
			return err
		}
		for _, raw := range raws {
			if err := emit(lc.decode(raw, units)); err != nil {
				return err
			}
		}
		return nil
	})
	return requests, nil, err
}

var decodedUnitsParam = Param{Name: "units", Type: "string",
	Enum: []EnumValue{
		{Value: UnitsMetric, Description: "metres and °C as Withings sends them"},
		{Value: UnitsImperial, Description: "adds miles, feet, yards and °F beside the metric values"},
	},
	Description: "Unit system. Default: metric. With imperial, every distance and temperature gains a second key with the converted " +
		"value (rounded to 2 decimals); the metric key is always kept. Durations, counts, bpm and percentages are never converted."}

func (lc *listCommand) params() []Param {
	ep := lc.endpoint()
	_, dated := ep.Param("startdateymd")
	var ps []Param
	switch {
	case dated:
		ps = append(ps,
			Param{Name: "start", Type: "string", Format: FormatYMD,
				Description: "First day of the window. Default: 7 days before end."},
			Param{Name: "end", Type: "string", Format: FormatYMD,
				Description: "Last day of the window. Default: today."},
			Param{Name: "last_update", Type: "integer", Format: FormatEpoch,
				Description: "Return everything created or modified since this time instead of a start/end window (for incremental sync)."})
	case ep.MaxWindowSeconds > 0 && ep.DefaultWindowSeconds > 0:
		ps = append(ps,
			Param{Name: "start", Type: "integer", Format: FormatEpoch,
				Description: "Start of the window. Default: 24 hours before end. One call covers at most 24 hours."},
			Param{Name: "end", Type: "integer", Format: FormatEpoch,
				Description: "End of the window (a plain date means the whole day). Default: now, or 24 hours after start."})
	case ep.MaxWindowSeconds > 0:
		ps = append(ps,
			Param{Name: "start", Type: "integer", Format: FormatEpoch,
				Description: "Start of the window. Without start and end, Withings returns the most recent data. One call covers at most 24 hours."},
			Param{Name: "end", Type: "integer", Format: FormatEpoch,
				Description: "End of the window (a plain date means the whole day). Given alone, the window is the 24 hours before it."})
	default:
		ps = append(ps,
			Param{Name: "start", Type: "integer", Format: FormatEpoch,
				Description: "Start of the window. Default: no lower bound."},
			Param{Name: "end", Type: "integer", Format: FormatEpoch,
				Description: "End of the window (a plain date means the whole day). Default: no upper bound."})
	}
	if ep.Paginated() {
		ps = append(ps, Param{Name: "offset", Type: "integer",
			Description: "Resume from the offset a previous page returned when more was true."})
	}
	if lc.convertible() {
		ps = append(ps, decodedUnitsParam)
	}
	return ps
}

func fieldsDoc(fields []DecodedField) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		part := f.Key
		if f.Source != f.Key {
			part = f.Source + " -> " + f.Key
		}
		if f.ImperialKey != "" {
			part += " (imperial adds " + f.ImperialKey + ")"
		}
		parts[i] = part
	}
	return strings.Join(parts, ", ")
}

func (lc *listCommand) long() string {
	ep := lc.endpoint()
	var b strings.Builder
	b.WriteString("Reads `" + ep.Name() + "` with every documented data field requested and decodes it.\n")
	b.WriteString(lc.shape + "\n")
	b.WriteString("Withings field -> key in the record (the unit is in the key): " + fieldsDoc(lc.fields) + ".\n")
	b.WriteString("A field Withings left out or sent as null is absent. A field or code this table does not know is kept under Withings' own name, " +
		"and a numeric code always keeps its number; a name is added beside it only when Withings documents one.\n")
	b.WriteString(lc.notes)
	return strings.TrimRight(b.String(), "\n")
}

func (lc *listCommand) curated() Curated {
	ep := lc.endpoint()
	return Curated{
		Name: lc.name, Short: lc.short, Long: lc.long(), Endpoint: ep.Name(), Scopes: ep.Scopes,
		Params: lc.params(), Streamable: true, Fields: lc.fields, Records: lc.records,
		run: lc.run, stream: lc.stream,
	}
}

func sleepSegments(body json.RawMessage) ([]rawRecord, error) {
	var page struct {
		Series json.RawMessage `json:"series"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, badResponse("could not decode the sleep get body: " + err.Error())
	}
	series := bytes.TrimSpace(page.Series)
	if len(series) == 0 || string(series) == "null" {
		return nil, nil
	}
	var raws []json.RawMessage
	if series[0] == '[' {
		if err := json.Unmarshal(series, &raws); err != nil {
			return nil, badResponse("could not decode the sleep series: " + err.Error())
		}
	} else {
		raws = []json.RawMessage{series}
	}
	segments := make([]rawRecord, 0, len(raws))
	for _, raw := range raws {
		segment, err := decodeRecord(raw, "a sleep segment")
		if err != nil {
			return nil, err
		}
		segments = append(segments, segment)
	}
	slices.SortStableFunc(segments, func(a, b rawRecord) int {
		as, _ := epochOf(a["startdate"])
		bs, _ := epochOf(b["startdate"])
		return int(min(max(as-bs, -1), 1))
	})
	return segments, nil
}

func sleepHead(body json.RawMessage, page *orderedObject) {
	head, err := decodeRecord(body, "the sleep get body")
	if err != nil {
		return
	}
	delete(head, "model_id")
	head.keepSleepModel(page)
}

const windowNote = "start, end and last_update accept YYYY-MM-DD, RFC 3339 or unix seconds. "

var listCommands = []listCommand{
	{
		name: "activity", short: "Daily activity totals (steps, distance, calories, active time, heart rate), one record per day, decoded.",
		service: "measure", action: "getactivity", records: "activities", fields: activityFields, decode: decodeActivity,
		shape: "One call returns one page: {activities:[...], count, more, offset, window, units}. A day is\n" +
			"{date (YYYY-MM-DD), timezone, deviceid, hash_deviceid, brand, brand_name? (withings, external), is_tracker, model,\n" +
			"model_id (Withings calls it modelid here), model_name? (the product name of a documented model_id), modified (RFC 3339 in the day's timezone), fields...}.",
		notes: windowNote + "The default window is the last 7 days.",
	},
	{
		name: "intraday", short: "Intraday activity samples (steps, heart rate, SpO2, HRV, ...) as a time-ordered list, decoded.",
		service: "measure", action: "getintradayactivity", records: "samples", fields: intradayFields, decode: decodeIntradaySample,
		shape: "Withings returns an object keyed by epoch seconds; this returns a list sorted by time: {samples:[...], count, window, units}.\n" +
			"A sample is {time (RFC 3339, UTC: the endpoint reports no timezone), timestamp (the epoch key), deviceid, model, model_id, model_name?, fields...}.",
		notes: windowNote + "One call covers at most 24 hours; a wider window is refused instead of being silently cut short. " +
			"Without a window Withings returns the most recent data.",
	},
	{
		name: "workouts", short: "Workouts with the activity named, start, end, duration and every metric, decoded.",
		service: "measure", action: "getworkouts", records: "workouts", fields: workoutFields, decode: decodeWorkout,
		shape: "One call returns one page: {workouts:[...], count, more, offset, window, units}. A workout is\n" +
			"{id, category, category_name? (e.g. \"Swimming\", from the 159 documented categories), date, timezone, start, end (RFC 3339 in the workout's timezone),\n" +
			"duration_seconds (end minus start), deviceid, model, model_name?, attrib, attrib_name?, modified, fields...}; the metrics Withings nests under data are lifted into the record.",
		notes: windowNote + "The default window is the last 7 days. Swimming has no steps, distance or elevation; pool_laps, strokes and pool_length_m are swimming only.",
	},
	{
		name: "nights", short: "Sleep summaries, one record per night (durations, score, heart and breathing rates, events), decoded.",
		service: "sleep", action: "getsummary", records: "nights", fields: nightFields, decode: decodeNight,
		shape: "One call returns one page: {nights:[...], count, more, offset, window, units}. A night is\n" +
			"{id, date, timezone, start, end (RFC 3339 in the night's timezone), model, model_type? (16 tracker, 32 sleep_monitor), model_id, model_name?,\n" +
			"hash_deviceid, completed, created, modified, fields...}; the metrics Withings nests under data are lifted into the record.\n" +
			"night_events becomes a list sorted by time: [{time, event, event_name? (got_in_bed, fell_asleep, woke_up, got_out_of_bed,\n" +
			"manual_asleep_start, manual_awake_start), offset_seconds (from start; Withings' chained offsets are already summed)}].",
		notes: windowNote + "The default window is the last 7 days. apnea_hypopnea_index and withings_index are events per hour: " +
			"0-15 none or mild, 15-30 moderate, over 30 severe.",
	},
	{
		name: "sleep-stages", short: "Sleep detail: the stages of a night in order, each with its heart rate, breathing and movement samples as lists.",
		service: "sleep", action: "get", records: "segments", fields: sleepStageFields, decode: decodeSleepSegment,
		extract: sleepSegments, head: sleepHead,
		shape: "{model?, model_type? (16 tracker, 32 sleep_monitor), segments:[...], count, window}; segments are sorted by start. A segment is\n" +
			"{start, end (RFC 3339, UTC: the endpoint reports no timezone), duration_seconds, state, state_name? (awake, light, deep, rem, manual,\n" +
			"unspecified, out_of_bed), model, model_id, model_name?, fields...}. Withings sends each field as an object keyed by epoch seconds;\n" +
			"every one of them, known or not, becomes a list sorted by time: [{time, timestamp, value}].",
		notes: windowNote + "The default window is the last 24 hours and one call covers at most 24 hours; " +
			"a wider window is refused instead of being silently cut short. The nights command gives the timezone and the totals of a night.",
	},
	{
		name: "ecg", short: "ECG recordings with the atrial fibrillation result named, heart rate and blood pressure, decoded.",
		service: "heart", action: "list", records: "recordings", fields: ecgFields, decode: decodeECG,
		shape: "One call returns one page: {recordings:[...], count, more, offset, window}. A recording is\n" +
			"{time (RFC 3339, UTC: the endpoint reports no timezone), timestamp, deviceid, model, model_name?,\n" +
			"ecg:{signalid, afib, afib_name? (negative, positive, inconclusive), afib_details, afib_details_name? (not_processed, negative, positive,\n" +
			"inconclusive, noise, low_heart_rate, high_heart_rate, negative_normal_hr, negative_high_hr, positive_normal_hr, positive_high_hr, no_diagnosis)},\n" +
			"bloodpressure?:{diastole_mmhg, systole_mmhg} (BPM Core only), stetho?:{signalid, vhd}, heart_rate_bpm, modified}.\n" +
			"vhd is a code Withings does not document; it is passed through unnamed.",
		notes: windowNote + "Without a window Withings returns every recording. Pass ecg.signalid to the ECG signal command for the waveform.",
	},
	{
		name: "stethoscope", short: "Stethoscope recordings (BeamO, BPM Core), each with its time and signal id, decoded.",
		service: "stetho", action: "list", records: "recordings", fields: stethoscopeFields, decode: decodeStethoscope,
		shape: "One call returns one page: {recordings:[...], count, more, offset, window}. A recording is\n" +
			"{time (RFC 3339 in the recording's timezone, UTC when it has none), timestamp, timezone?, hash_deviceid, signalid, vhd}.\n" +
			"vhd is a code Withings does not document; it is passed through unnamed.",
		notes: windowNote + "Without a window Withings returns every recording. Pass signalid to the stethoscope signal command for the audio samples.",
	},
}

type signalCommand struct {
	name, short, long string
	service, action   string
	fields            []DecodedField
	options           []Param
	decode            func(raw rawRecord, signalid string) *orderedObject
}

var signalIDParam = Param{Name: "signalid", Type: "integer", Required: true,
	Description: "Id of the signal, as listed by the matching list command."}

func (sc *signalCommand) run(ctx context.Context, c *Client, form url.Values, o BuildOpts) (any, error) {
	ep := MustFind(sc.service, sc.action)
	if form.Get("signalid") == "" {
		return nil, usageErr("missing_required", "pass "+o.label("signalid")+", taken from the matching list command",
			"%s: missing required parameter(s): %s", sc.name, o.label("signalid"))
	}
	passed := []string{"signalid"}
	for _, p := range sc.options {
		passed = append(passed, p.Name)
	}
	params, _, err := decodedRequest(ep, form, o, passed...)
	if err != nil {
		return nil, err
	}
	body, err := c.Call(ctx, ep, params)
	if err != nil {
		return nil, err
	}
	raw, err := decodeRecord(body, "the "+ep.Name()+" body")
	if err != nil {
		return nil, err
	}
	return sc.decode(raw, form.Get("signalid")), nil
}

func (sc *signalCommand) curated() Curated {
	ep := MustFind(sc.service, sc.action)
	return Curated{
		Name: sc.name, Short: sc.short, Long: sc.long, Endpoint: ep.Name(), Scopes: ep.Scopes,
		Params: append([]Param{signalIDParam}, sc.options...), Fields: sc.fields, run: sc.run,
	}
}

var signalCommands = []signalCommand{
	{
		name: "ecg-signal", short: "One ECG waveform with its sampling rate, duration, wear position and device named.",
		service: "heart", action: "get", fields: ecgSignalFields, decode: decodeECGSignal,
		options: []Param{
			{Name: "with_filtered", Type: "boolean", Description: "Also request the filtered version of the signal."},
			{Name: "with_intervals", Type: "boolean", Description: "Also request the interval features, inactive ones included."},
		},
		long: "Reads `heart get` for one signal id (from the ECG list) with the user's token and prints\n" +
			"{signalid, signal:[integers], signal_unit (\"µV\"), sample_count, sampling_frequency_hz, duration_seconds (sample_count / sampling_frequency_hz),\n" +
			"wearposition, wearposition_name? (e.g. \"left_wrist\"), model, model_name?, heart_rate:{grpid, value, unit (\"bpm\"), time (RFC 3339, UTC), is_deleted}}.\n" +
			"A wear position or model without a documented name keeps its number and gains no name; any other field Withings sends is kept as it is.\n" +
			"BPM Core records 20 seconds at 500 Hz, Move ECG and ScanWatch 30 seconds at 300 Hz, so signal holds about 10,000 integers.",
	},
	{
		name: "stethoscope-signal", short: "One stethoscope recording: the audio samples, their encoding and rate, the chest position and device named.",
		service: "stetho", action: "get", fields: stethoscopeSignalFields, decode: decodeStethoscopeSignal,
		long: "Reads `stetho get` for one signal id (from the stethoscope list) and prints\n" +
			"{signalid, signal:[integers], signal_encoding (\"G.711 A-law\": 8-bit companded audio, not PCM), sample_count, frequency_hz (usually 4000),\n" +
			"duration, format, size, resolution, channel, model, model_name? (e.g. \"BeamO\"), position, position_name? (e.g. \"cardiovascular_mitral_area\"), vhd}.\n" +
			"Withings documents no unit for duration and no meaning for format, size, resolution, channel and vhd; they are passed through unnamed.\n" +
			"A position or model without a documented name keeps its number and gains no name; any other field Withings sends is kept as it is.",
	},
}

func decodedCommands() []Curated {
	var out []Curated
	for i := range listCommands {
		out = append(out, listCommands[i].curated())
		for j := range signalCommands {
			if signalCommands[j].service == listCommands[i].service && listCommands[i].action == "list" {
				out = append(out, signalCommands[j].curated())
			}
		}
	}
	return out
}

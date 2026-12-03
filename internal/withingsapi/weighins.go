package withingsapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

type Warning struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	GrpIDs  []json.Number `json:"grpids"`
	Resolve string        `json:"resolve"`
}

type ambiguity struct {
	seen    map[json.Number]bool
	grpids  []json.Number
	outside int
}

func (a *ambiguity) note(ms []Measure) {
	for _, m := range ms {
		if !m.Ambiguous || a.seen[m.GrpID] {
			continue
		}
		if a.seen == nil {
			a.seen = map[json.Number]bool{}
		}
		a.seen[m.GrpID] = true
		a.grpids = append(a.grpids, m.GrpID)
	}
}

func (a *ambiguity) noteOutside(fetched []Measure) {
	returned := len(a.grpids)
	a.note(fetched)
	a.outside = len(a.grpids) - returned
}

func (a *ambiguity) warnings(o BuildOpts) []Warning {
	if len(a.grpids) == 0 {
		return nil
	}
	ep := MustFind("measure", "confirmuser")
	first := a.grpids[0].String()
	message := strconv.Itoa(len(a.grpids)) + " measure group(s) here were captured by a device that could not tell which user it measured " +
		"(attrib 1, device_ambiguous). They may belong to someone else: do not report them as this user's until they are confirmed."
	if a.outside > 0 {
		message += " " + strconv.Itoa(a.outside) + " of them are in the window that was read but not among the records returned, " +
			"which are only the newest; the newest record may therefore not be the latest thing the device captured for this user."
	}
	return []Warning{{
		Code:    "ambiguous_attribution",
		Message: message,
		GrpIDs:  a.grpids,
		Resolve: "for each grpid listed, run " + o.invoke(ep, [2]string{"grpid", first}, [2]string{"is_confirmed", "true"}) +
			" if the measurement is this user's, or " + o.invoke(ep, [2]string{"grpid", first}, [2]string{"is_confirmed", "false"}) +
			" if it is not. It writes to Withings, takes one group per call and is a partner-plan operation.",
	}}
}

type orderedObject struct {
	keys   []string
	values map[string]any
}

func newOrderedObject() *orderedObject { return &orderedObject{values: map[string]any{}} }

func (o *orderedObject) set(key string, v any) {
	if _, seen := o.values[key]; !seen {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
}

func (o *orderedObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	buf.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := enc.Encode(k); err != nil {
			return nil, err
		}
		buf.Truncate(buf.Len() - 1)
		buf.WriteByte(':')
		if err := enc.Encode(o.values[k]); err != nil {
			return nil, err
		}
		buf.Truncate(buf.Len() - 1)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type Reading struct {
	Key          string       `json:"key,omitempty"`
	Type         int          `json:"type"`
	Position     *int         `json:"position,omitempty"`
	PositionName string       `json:"position_name,omitempty"`
	Value        json.Number  `json:"value"`
	Unit         string       `json:"unit"`
	Meaning      string       `json:"meaning,omitempty"`
	Note         string       `json:"note,omitempty"`
	Metric       *MetricValue `json:"metric,omitempty"`
	FeetInches   *FeetInches  `json:"feet_inches,omitempty"`
	GrpID        json.Number  `json:"grpid"`
	Raw          RawMeasure   `json:"raw"`
}

type SegmentedReading struct {
	Type     int            `json:"type"`
	Unit     string         `json:"unit"`
	Segments *orderedObject `json:"segments"`
}

type Weighin struct {
	Time       string         `json:"time"`
	DeviceID   any            `json:"deviceid"`
	Model      any            `json:"model"`
	ModelID    any            `json:"model_id,omitempty"`
	ModelName  string         `json:"model_name,omitempty"`
	Category   int            `json:"category"`
	Attrib     *int           `json:"attrib,omitempty"`
	AttribName string         `json:"attrib_name,omitempty"`
	Ambiguous  bool           `json:"ambiguous"`
	GrpIDs     []json.Number  `json:"grpids"`
	Readings   *orderedObject `json:"readings"`
	Duplicates []Reading      `json:"duplicates,omitempty"`

	date int64
}

func readingOf(m Measure) Reading {
	return Reading{
		Type: m.Type, Position: m.Position, PositionName: m.PositionName, Value: m.Value, Unit: m.Unit,
		Meaning: m.Meaning, Note: m.Note, Metric: m.Metric, FeetInches: m.FeetInches, GrpID: m.GrpID, Raw: m.Raw,
	}
}

func segmentKey(m Measure) string { return positionKey(m.Position, m.PositionName) }

func positionKey(position *int, name string) string {
	if name != "" {
		return name
	}
	return "position_" + strconv.Itoa(*position)
}

var segmentalTypes = []int{173, 174, 175}

func startsSegmented(m Measure) bool {
	return m.Position != nil && slices.Contains(segmentalTypes, m.Type)
}

func segmentsOf(key string, r Reading) SegmentedReading {
	segmented := SegmentedReading{Type: r.Type, Unit: r.Unit, Segments: newOrderedObject()}
	segmented.Segments.set(key, r)
	return segmented
}

func (w *Weighin) add(m Measure) {
	if !slices.Contains(w.GrpIDs, m.GrpID) {
		w.GrpIDs = append(w.GrpIDs, m.GrpID)
	}
	existing, taken := w.Readings.values[m.Key]
	switch {
	case !taken && !startsSegmented(m):
		w.Readings.set(m.Key, readingOf(m))
		return
	case !taken:
		existing = SegmentedReading{Type: m.Type, Unit: m.Unit, Segments: newOrderedObject()}
		w.Readings.set(m.Key, existing)
	}
	if whole, isWhole := existing.(Reading); isWhole && whole.Position != nil && m.Position != nil && *whole.Position != *m.Position {
		existing = segmentsOf(positionKey(whole.Position, whole.PositionName), whole)
		w.Readings.set(m.Key, existing)
	}
	if segmented, isSegmented := existing.(SegmentedReading); isSegmented && m.Position != nil {
		if _, occupied := segmented.Segments.values[segmentKey(m)]; !occupied {
			segmented.Segments.set(segmentKey(m), readingOf(m))
			return
		}
	}
	dup := readingOf(m)
	dup.Key = m.Key
	w.Duplicates = append(w.Duplicates, dup)
}

func weighinIdentity(m Measure) string {
	attrib := "none"
	if m.Attrib != nil {
		attrib = strconv.Itoa(*m.Attrib)
	}
	if m.DeviceID == nil || m.Ambiguous {
		return "group " + m.GrpID.String()
	}
	return fmt.Sprintf("%d %d %s %v", m.date, m.Category, attrib, m.DeviceID)
}

func groupWeighins(ms []Measure) []Weighin {
	index := map[string]int{}
	out := []Weighin{}
	for _, m := range ms {
		id := weighinIdentity(m)
		i, open := index[id]
		if !open {
			i = len(out)
			index[id] = i
			out = append(out, Weighin{
				Time: m.Time, DeviceID: m.DeviceID, Model: m.Model, ModelID: m.ModelID, ModelName: m.ModelName, Category: m.Category, Attrib: m.Attrib,
				AttribName: m.AttribName, Ambiguous: m.Ambiguous, Readings: newOrderedObject(), date: m.date,
			})
		}
		out[i].add(m)
	}
	return out
}

func newestWeighin(ws []Weighin) []Weighin {
	if len(ws) == 0 {
		return ws
	}
	best := 0
	for i, w := range ws {
		if w.date > ws[best].date || (w.date == ws[best].date && len(w.Readings.keys) > len(ws[best].Readings.keys)) {
			best = i
		}
	}
	return ws[best : best+1]
}

func splitTrailingSecond(ms []Measure) (whole, trailing []Measure) {
	if len(ms) == 0 {
		return ms, nil
	}
	cut := len(ms)
	for cut > 0 && ms[cut-1].date == ms[len(ms)-1].date {
		cut--
	}
	return ms[:cut], append([]Measure(nil), ms[cut:]...)
}

type WeighinsPage struct {
	Weighins   []Weighin         `json:"weighins"`
	Count      int               `json:"count"`
	More       bool              `json:"more"`
	Offset     any               `json:"offset"`
	Timezone   string            `json:"timezone,omitempty"`
	UpdateTime string            `json:"updatetime,omitempty"`
	Window     map[string]string `json:"window"`
	Units      string            `json:"units"`
	Warnings   []Warning         `json:"warnings,omitempty"`
}

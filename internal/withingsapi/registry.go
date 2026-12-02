package withingsapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed data/endpoints.json
var endpointsJSON []byte

const (
	AuthBearer    = "bearer"
	AuthSignature = "client_signature"
	AuthNone      = "none"
)

const (
	AudiencePublic  = "public"
	AudiencePartner = "partner"
)

const (
	FormatEpoch = "unix_epoch_seconds"
	FormatYMD   = "YYYY-MM-DD"
	FormatJSON  = "JSON encoded as a string"
)

type EnumValue struct {
	Value       any    `json:"value"`
	Description string `json:"description"`
}

func (e EnumValue) String() string { return scalarString(e.Value) }

type Param struct {
	Name          string      `json:"name"`
	In            string      `json:"in"`
	Type          string      `json:"type"`
	Format        string      `json:"format"`
	Required      bool        `json:"required"`
	Description   string      `json:"description"`
	Default       any         `json:"default"`
	Enum          []EnumValue `json:"enum_values"`
	EnumOpen      bool        `json:"enum_open"`
	AuthParam     bool        `json:"auth_param"`
	ConflictsWith []string    `json:"conflicts_with"`
}

const (
	KindString   = "string"
	KindInt      = "int"
	KindBool     = "bool"
	KindDatetime = "datetime"
	KindCSV      = "csv"
	KindJSON     = "json"
)

func (p Param) Kind() string {
	switch {
	case p.Format == FormatEpoch || p.Format == FormatYMD:
		return KindDatetime
	case p.Format == FormatJSON || strings.HasPrefix(p.Type, "json") || strings.HasPrefix(p.Type, "array of"):
		return KindJSON
	case strings.HasPrefix(p.Format, "comma-separated") || p.Type == "list of integers":
		return KindCSV
	case p.Type == "boolean" || p.Type == "pgboolean":
		return KindBool
	case p.Type == "string" || p.Type == "email" || p.Type == "timezone" || p.Type == "macaddress" || p.Type == "partner_redirect_uri":
		return KindString
	}
	return KindInt
}

func (p Param) Doc() string {
	doc := strings.TrimSpace(p.Description)
	if doc != "" && !strings.HasSuffix(doc, ".") {
		doc += "."
	}
	switch {
	case p.Kind() == KindDatetime:
		doc += " Accepts YYYY-MM-DD, RFC 3339 or unix seconds."
	case p.Kind() == KindJSON && p.isArray():
		doc += " A JSON array, or comma-separated values."
	case p.Kind() == KindJSON:
		doc += " JSON text."
	}
	return strings.TrimSpace(doc)
}

func (p Param) isArray() bool {
	return strings.HasPrefix(p.Type, "array of") || p.Name == "mac_addresses"
}

func (p Param) intItems() bool {
	return strings.Contains(p.Type, "integer")
}

func (p Param) EnumStrings() []string {
	out := make([]string, 0, len(p.Enum))
	for _, e := range p.Enum {
		out = append(out, e.String())
	}
	return out
}

type Pagination struct {
	Style   string `json:"style"`
	Details string `json:"details"`
}

type SignatureWhen struct {
	Param  string `json:"param"`
	Equals string `json:"equals"`
}

type Endpoint struct {
	ID                   string         `json:"id"`
	Service              string         `json:"service"`
	Path                 string         `json:"path"`
	Action               string         `json:"action"`
	HTTPMethod           string         `json:"http_method"`
	URL                  string         `json:"url"`
	Summary              string         `json:"summary"`
	Short                string         `json:"short"`
	Description          string         `json:"description"`
	Auth                 string         `json:"auth"`
	AuthAlternatives     []string       `json:"auth_alternatives"`
	Scopes               []string       `json:"oauth_scopes"`
	ScopesMode           string         `json:"oauth_scopes_mode"`
	Audience             string         `json:"audience"`
	AudienceReason       string         `json:"audience_reason"`
	Deprecated           bool           `json:"deprecated"`
	Mutating             bool           `json:"mutating"`
	ReturnsSecrets       string         `json:"returns_secrets"`
	Params               []Param        `json:"params"`
	ParamOneOf           [][]string     `json:"param_one_of"`
	Pagination           Pagination     `json:"pagination"`
	ListKey              string         `json:"response_list_key"`
	ResponseShape        string         `json:"response_body_shape"`
	Notes                string         `json:"notes"`
	SignatureInputs      []string       `json:"signature_inputs"`
	SignatureWhen        *SignatureWhen `json:"signature_when"`
	MaxWindowSeconds     int64          `json:"max_window_seconds"`
	DefaultWindowSeconds int64          `json:"default_window_seconds"`
}

var Endpoints = mustLoad()

func mustLoad() []Endpoint {
	var eps []Endpoint
	if err := json.Unmarshal(endpointsJSON, &eps); err != nil {
		panic(fmt.Sprintf("withingsapi: embedded endpoints.json is invalid: %v", err))
	}
	seen := map[string]bool{}
	for _, ep := range eps {
		if seen[ep.Name()] {
			panic("withingsapi: duplicate endpoint " + ep.Name())
		}
		seen[ep.Name()] = true
	}
	return eps
}

func (ep *Endpoint) Name() string { return ep.Service + " " + ep.Action }

func (ep *Endpoint) ToolName() string { return "withings_" + ep.Service + "_" + ep.Action }

func (ep *Endpoint) RPC() bool { return ep.Auth != AuthNone }

func (ep *Endpoint) Partner() bool { return ep.Audience == AudiencePartner }

func (ep *Endpoint) Secret() bool { return ep.ReturnsSecrets != "" }

func (ep *Endpoint) Paginated() bool { return ep.Pagination.Style == "more+offset" }

func (ep *Endpoint) Streamable() bool { return ep.Paginated() || ep.MaxWindowSeconds > 0 }

func (ep *Endpoint) UserParams() []Param {
	out := make([]Param, 0, len(ep.Params))
	for _, p := range ep.Params {
		if !p.AuthParam {
			out = append(out, p)
		}
	}
	return out
}

func (ep *Endpoint) Param(name string) (Param, bool) {
	for _, p := range ep.Params {
		if p.Name == name {
			return p, true
		}
	}
	return Param{}, false
}

func (ep *Endpoint) OneOf() [][]string {
	var out [][]string
	for _, group := range ep.ParamOneOf {
		var g []string
		for _, name := range group {
			if p, ok := ep.Param(name); ok && !p.AuthParam {
				g = append(g, name)
			}
		}
		if len(g) == 0 {
			return nil
		}
		out = append(out, g)
	}
	return out
}

func (ep *Endpoint) Tags() string {
	var tags []string
	if ep.Partner() {
		tags = append(tags, "[partner]")
	}
	if ep.Mutating {
		tags = append(tags, "[mutating]")
	}
	if ep.Deprecated {
		tags = append(tags, "[deprecated]")
	}
	if ep.Secret() {
		tags = append(tags, "[prints secrets]")
	}
	return strings.Join(tags, " ")
}

func (ep *Endpoint) Title() string {
	if t := ep.Tags(); t != "" {
		return ep.Short + " " + t
	}
	return ep.Short
}

func (ep *Endpoint) Doc() string {
	var b strings.Builder
	b.WriteString(ep.Title() + ".")
	fmt.Fprintf(&b, "\nWithings: %s, action=%s (%s %s).", ep.Summary, ep.Action, ep.HTTPMethod, ep.URL)
	if ep.Partner() {
		b.WriteString("\nAudience: partner. Needs a Withings partner/enterprise plan (a signed contract); a self-serve developer app is rejected.")
	}
	if ep.Deprecated {
		b.WriteString("\nDeprecated by Withings: prefer the replacement named above.")
	}
	if ep.Secret() {
		fmt.Fprintf(&b, "\nWARNING: the response contains %s, printed on stdout as received. Keep the output out of logs "+
			"and out of a model's context; this endpoint is never exposed as an MCP tool.", ep.ReturnsSecrets)
		if !ep.Partner() {
			b.WriteString(" 'withings auth login' is the managed path: it stores tokens in the keyring and prints none.")
		}
	}
	if ep.Mutating {
		b.WriteString("\nMutating: changes state at Withings and is never retried. Use dry-run to see the exact request first.")
	}
	switch {
	case ep.Auth == AuthSignature:
		b.WriteString("\nAuth: signed with the application's client id and secret (nonce + HMAC), no user token.")
	case ep.Auth == AuthBearer && len(ep.Scopes) > 0:
		mode := "all of"
		if ep.ScopesMode == "any_of" {
			mode = "one of"
		}
		fmt.Fprintf(&b, "\nAuth: user access token with %s the scopes %s.", mode, strings.Join(ep.Scopes, ", "))
	case ep.Auth == AuthBearer:
		b.WriteString("\nAuth: user access token.")
	}
	if ep.ResponseShape != "" {
		b.WriteString("\nReturns " + ep.ResponseShape)
	}
	if ep.Paginated() {
		b.WriteString("\nPagination: when the body has a truthy `more`, repeat the call with offset set to the body's `offset`.")
	}
	if ep.Notes != "" {
		b.WriteString("\nNotes: " + ep.Notes)
	}
	return b.String()
}

func Find(service, action string) (*Endpoint, bool) {
	for i := range Endpoints {
		if Endpoints[i].Service == service && Endpoints[i].Action == action {
			return &Endpoints[i], true
		}
	}
	return nil, false
}

func MustFind(service, action string) *Endpoint {
	ep, ok := Find(service, action)
	if !ok {
		panic("withingsapi: no endpoint " + service + " " + action)
	}
	return ep
}

func Services() []string {
	var out []string
	seen := map[string]bool{}
	for _, ep := range Endpoints {
		if !seen[ep.Service] {
			seen[ep.Service] = true
			out = append(out, ep.Service)
		}
	}
	return out
}

func scalarString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%v", t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	b, err := marshalJSON(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

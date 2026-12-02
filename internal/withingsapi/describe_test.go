package withingsapi

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func TestEndpointTagsMarkPartnerMutatingDeprecatedAndSecretEndpoints(t *testing.T) {
	cases := []struct {
		ep   Endpoint
		want string
	}{
		{Endpoint{Short: "Plain"}, ""},
		{Endpoint{Short: "P", Audience: AudiencePartner}, "[partner]"},
		{Endpoint{Short: "M", Mutating: true}, "[mutating]"},
		{Endpoint{Short: "D", Deprecated: true}, "[deprecated]"},
		{Endpoint{Short: "S", ReturnsSecrets: "tokens"}, "[prints secrets]"},
		{
			Endpoint{Short: "All", Audience: AudiencePartner, Mutating: true, Deprecated: true, ReturnsSecrets: "tokens"},
			"[partner] [mutating] [deprecated] [prints secrets]",
		},
	}
	for _, tc := range cases {
		if got := tc.ep.Tags(); got != tc.want {
			t.Errorf("%s: Tags = %q, want %q", tc.ep.Short, got, tc.want)
		}
		wantTitle := strings.TrimSpace(tc.ep.Short + " " + tc.want)
		if got := tc.ep.Title(); got != wantTitle {
			t.Errorf("%s: Title = %q, want %q", tc.ep.Short, got, wantTitle)
		}
	}
}

func TestEveryRegistryEndpointDocumentsItselfWithoutMentioningCLIFlags(t *testing.T) {
	for i := range Endpoints {
		ep := &Endpoints[i]
		doc := ep.Doc()
		if !strings.HasPrefix(doc, ep.Title()+".") || !strings.Contains(doc, "action="+ep.Action) {
			t.Errorf("%s: Doc does not open with the title and name the action: %q", ep.Name(), doc)
		}
		if ep.Partner() != strings.Contains(doc, "Audience: partner") {
			t.Errorf("%s: partner=%t but Doc says otherwise", ep.Name(), ep.Partner())
		}
		if ep.Deprecated != strings.Contains(doc, "Deprecated by Withings") {
			t.Errorf("%s: deprecated=%t but Doc says otherwise", ep.Name(), ep.Deprecated)
		}
		if ep.Secret() != (ep.ReturnsSecrets != "") {
			t.Errorf("%s: Secret disagrees with ReturnsSecrets", ep.Name())
		}
		if ep.Streamable() != (ep.Paginated() || ep.MaxWindowSeconds > 0) {
			t.Errorf("%s: Streamable disagrees with pagination and window limits", ep.Name())
		}
	}
}

func TestSleepGetIsStreamableByWindowAlthoughItDoesNotPage(t *testing.T) {
	ep := MustFind("sleep", "get")
	if ep.Paginated() || !ep.Streamable() {
		t.Errorf("sleep get: paginated=%t streamable=%t, want a window-walked stream", ep.Paginated(), ep.Streamable())
	}
}

func TestServicesListsEachServiceOnceInRegistryOrder(t *testing.T) {
	services := Services()
	if len(services) == 0 || services[0] != Endpoints[0].Service {
		t.Fatalf("Services = %v", services)
	}
	sorted := slices.Clone(services)
	slices.Sort(sorted)
	if len(slices.Compact(sorted)) != len(services) {
		t.Errorf("Services has duplicates: %v", services)
	}
	for _, ep := range Endpoints {
		if !slices.Contains(services, ep.Service) {
			t.Errorf("service %q is missing", ep.Service)
		}
	}
}

func TestMustFindPanicsForAnEndpointTheRegistryLacks(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "no endpoint nope nothing") {
			t.Errorf("recovered %v, want a panic naming the endpoint", r)
		}
	}()
	MustFind("nope", "nothing")
}

func TestParamDocEndsTheSentenceAndSaysHowToSpellTheValue(t *testing.T) {
	cases := []struct {
		param Param
		want  string
	}{
		{Param{Description: " Plain text. ", Type: "string"}, "Plain text."},
		{Param{Description: "No full stop", Type: "string"}, "No full stop."},
		{Param{Type: "string"}, ""},
	}
	for _, tc := range cases {
		if got := tc.param.Doc(); got != tc.want {
			t.Errorf("Doc(%q) = %q, want %q", tc.param.Description, got, tc.want)
		}
	}
	for i := range Endpoints {
		for _, p := range Endpoints[i].Params {
			doc := p.Doc()
			switch {
			case p.Kind() == KindDatetime && !strings.HasSuffix(doc, "Accepts YYYY-MM-DD, RFC 3339 or unix seconds."):
				t.Errorf("%s %s: datetime doc = %q", Endpoints[i].Name(), p.Name, doc)
			case p.Kind() == KindJSON && p.isArray() && !strings.HasSuffix(doc, "A JSON array, or comma-separated values."):
				t.Errorf("%s %s: array doc = %q", Endpoints[i].Name(), p.Name, doc)
			case p.Kind() == KindJSON && !p.isArray() && !strings.HasSuffix(doc, "JSON text."):
				t.Errorf("%s %s: json doc = %q", Endpoints[i].Name(), p.Name, doc)
			}
		}
	}
}

func TestScalarsAreRenderedAsTheWireSendsThem(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"text", "text"},
		{json.Number("9007199254740993"), "9007199254740993"},
		{float64(53), "53"},
		{1.5, "1.5"},
		{true, "true"},
		{false, "false"},
		{[]any{"a&b", float64(1)}, `["a&b",1]`},
		{map[string]any{"k": "<v>"}, `{"k":"<v>"}`},
	}
	for _, tc := range cases {
		if got := scalarString(tc.in); got != tc.want {
			t.Errorf("scalarString(%#v) = %q, want %q", tc.in, got, tc.want)
		}
		if got := ArgString(tc.in); got != tc.want {
			t.Errorf("ArgString(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := (EnumValue{Value: float64(53)}).String(); got != "53" {
		t.Errorf("EnumValue.String = %q", got)
	}
}

func TestValuesJSONCannotEncodeBecomeEmptyArgumentsNotPanics(t *testing.T) {
	if got := ArgString([]any{math.Inf(1)}); got != "" {
		t.Errorf("ArgString of an unencodable array = %q, want empty", got)
	}
	if got := scalarString(math.Inf(1)); got != "+Inf" {
		t.Errorf("scalarString(+Inf) = %q", got)
	}
}

func TestDecimalScalesNonIntegerValuesAsFloatsAndLeavesGarbageAlone(t *testing.T) {
	cases := []struct {
		value    string
		exponent int
		want     string
	}{
		{"65.5", -1, "6.55"},
		{"1.5", 2, "150"},
		{"2.5", 0, "2.5"},
		{"not-a-number", -2, "not-a-number"},
		{"-5", -3, "-0.005"},
		{"0", -3, "0"},
		{"-0", -3, "0"},
		{"7", 3, "7000"},
		{"1200", -2, "12"},
	}
	for _, tc := range cases {
		if got := Decimal(json.Number(tc.value), tc.exponent); got.String() != tc.want {
			t.Errorf("Decimal(%s, %d) = %s, want %s", tc.value, tc.exponent, got, tc.want)
		}
	}
}

func TestWhoamiReportsTheStoredIdentityWithoutCallingWithings(t *testing.T) {
	t.Setenv(cliauth.EnvConfigDir, t.TempDir())
	t.Setenv(cliauth.EnvKeyringBackend, "file")
	t.Setenv(cliauth.EnvToken, "")
	f := newFake(t, func(call) string {
		t.Error("whoami called Withings")
		return ok(`{}`)
	})
	whoami, found := FindCurated("whoami")
	if !found || whoami.ToolName() != "withings_whoami" {
		t.Fatalf("whoami = %+v, %v", whoami, found)
	}

	_, err := whoami.Run(context.Background(), f.client(), nil, BuildOpts{})
	if env := envelope.From(err); err == nil || env.Kind != envelope.KindAuth || env.Reason != "no_credentials" {
		t.Fatalf("logged out: err = %v, want auth/no_credentials", err)
	}

	stored := cliauth.Credentials{
		Method: cliauth.MethodOAuth, UserID: "363", AccessToken: "secret-access", RefreshToken: "secret-refresh",
		Expiry: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Scopes: []string{"user.info"}, Demo: true,
	}
	if err := cliauth.Open(cliauth.ConfigDir()).Save(stored); err != nil {
		t.Fatal(err)
	}
	doc, err := whoami.Run(context.Background(), f.client(), nil, BuildOpts{})
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	raw, _ := marshalJSON(doc)
	for _, want := range []string{`"userid":"363"`, `"method":"oauth"`, `"scopes":["user.info"]`, `"demo":true`, `"expires_at":"2027-01-01T00:00:00Z"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("whoami lacks %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "secret-") {
		t.Errorf("whoami printed a token: %s", raw)
	}
	if _, found := FindCurated("no-such-command"); found {
		t.Error("FindCurated found a command that does not exist")
	}
}

func TestRegistryTextNamesTheBinaryAsWcli(t *testing.T) {
	sawManagedPath := false
	for i := range Endpoints {
		ep := &Endpoints[i]
		for _, text := range []string{ep.Short, ep.Doc()} {
			if strings.Contains(text, "'withings ") {
				t.Errorf("%s: text still tells the user to run the old binary: %s", ep.Name(), text)
			}
			sawManagedPath = sawManagedPath || strings.Contains(text, "'wcli auth")
		}
	}
	if !sawManagedPath {
		t.Error("no secret-returning endpoint points at 'wcli auth' as the managed path")
	}
	_, err := MustFind("notify", "subscribe").BuildParams(map[string]string{"callbackurl": "https://example.com/hook"}, BuildOpts{})
	if env := envelope.From(err); !strings.Contains(env.Hint, "'wcli schema notify subscribe'") {
		t.Errorf("missing_required hint = %q", env.Hint)
	}
}

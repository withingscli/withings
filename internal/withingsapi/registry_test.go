package withingsapi

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/withingscli/withings/internal/cliauth"
)

func TestMain(m *testing.M) {
	// Date-only inputs are interpreted in the local zone; pin it so expected
	// epochs are stable wherever the tests run.
	time.Local = time.UTC
	// Error hints consult the stored grant (cliauth.ScopesWith); keep that
	// away from the developer's own keyring and config directory.
	dir, err := os.MkdirTemp("", "withingsapi-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv(cliauth.EnvKeyringBackend, "file")
	os.Setenv(cliauth.EnvConfigDir, dir)
	os.Unsetenv(cliauth.EnvToken)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var actionRe = regexp.MustCompile("Must take the (?:string )?value ```([a-z0-9]+)```")

type specOp struct {
	id, url, method, action string
}

// loadSpecOps reads every operation from the vendor OpenAPI document. The
// document keys each operation by its URL padded with spaces (several actions
// share one URL), and names the action in the description of its `action`
// parameter.
func loadSpecOps(t *testing.T) []specOp {
	t.Helper()
	raw, err := os.ReadFile("testdata/withings-openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parsing the OpenAPI document: %v", err)
	}
	var ops []specOp
	for path, node := range doc.Paths {
		var item map[string]yaml.Node
		if err := node.Decode(&item); err != nil {
			continue // an empty placeholder entry ("[]")
		}
		for method, opNode := range item {
			var op struct {
				OperationID string `yaml:"operationId"`
			}
			if err := opNode.Decode(&op); err != nil || op.OperationID == "" {
				continue
			}
			text, err := yaml.Marshal(&opNode)
			if err != nil {
				t.Fatal(err)
			}
			so := specOp{id: op.OperationID, url: strings.TrimSpace(path), method: strings.ToUpper(method)}
			if m := actionRe.FindSubmatch(text); m != nil {
				so.action = string(m[1])
			}
			ops = append(ops, so)
		}
	}
	return ops
}

// TestRegistryCoversVendorSpec is the 100%-coverage proof: every operation in
// the vendor OpenAPI document has a registry endpoint with the same URL,
// method and action, and the registry has nothing the document lacks.
func TestRegistryCoversVendorSpec(t *testing.T) {
	ops := loadSpecOps(t)
	if len(ops) != 63 {
		t.Errorf("the vendor document has %d operations, want 63 (did the spec change?)", len(ops))
	}
	byID := map[string]*Endpoint{}
	for i := range Endpoints {
		byID[Endpoints[i].ID] = &Endpoints[i]
	}
	seen := map[string]bool{}
	for _, op := range ops {
		ep, ok := byID[op.id]
		if !ok {
			t.Errorf("vendor operation %s (%s %s action=%s) has no registry endpoint", op.id, op.method, op.url, op.action)
			continue
		}
		seen[op.id] = true
		if ep.URL != op.url {
			t.Errorf("%s: registry URL %q, vendor %q", op.id, ep.URL, op.url)
		}
		if ep.HTTPMethod != op.method {
			t.Errorf("%s: registry method %q, vendor %q", op.id, ep.HTTPMethod, op.method)
		}
		if ep.RPC() {
			if op.action == "" {
				t.Errorf("%s: could not find the action in the vendor document", op.id)
			} else if ep.Action != op.action {
				t.Errorf("%s: registry action %q, vendor %q", op.id, ep.Action, op.action)
			}
			if want := DefaultBaseURL + "/" + ep.Path; ep.URL != want {
				t.Errorf("%s: path %q does not rebuild its URL %q", op.id, ep.Path, ep.URL)
			}
		}
	}
	for id := range byID {
		if !seen[id] {
			t.Errorf("registry endpoint %s is not in the vendor document", id)
		}
	}
}

func TestRegistryInvariants(t *testing.T) {
	var rpc, public, mutating int
	tools := map[string]bool{}
	for i := range Endpoints {
		ep := &Endpoints[i]
		name := ep.Name()
		if tools[ep.ToolName()] {
			t.Errorf("%s: duplicate tool name %s", name, ep.ToolName())
		}
		tools[ep.ToolName()] = true
		if ep.Short == "" || strings.HasSuffix(ep.Short, ".") {
			t.Errorf("%s: short description missing or ends with a period: %q", name, ep.Short)
		}
		if ep.Audience != AudiencePublic && ep.Audience != AudiencePartner {
			t.Errorf("%s: audience %q", name, ep.Audience)
		}
		if !slices.Contains([]string{AuthBearer, AuthSignature, AuthNone}, ep.Auth) {
			t.Errorf("%s: auth %q", name, ep.Auth)
		}
		if ep.RPC() {
			rpc++
		}
		if !ep.Partner() {
			public++
		}
		if ep.Mutating {
			mutating++
		}
		if ep.Paginated() {
			if _, ok := ep.Param("offset"); !ok {
				t.Errorf("%s: paginated but has no offset parameter", name)
			}
		}
		if ep.Auth == AuthSignature {
			for _, p := range []string{"client_id", "signature"} {
				if pp, ok := ep.Param(p); !ok || !pp.AuthParam {
					t.Errorf("%s: signed but %s is not an auth parameter", name, p)
				}
			}
		}
		for _, p := range ep.UserParams() {
			if p.Name == "client_secret" || p.Name == "nonce" || p.Name == "signature" {
				t.Errorf("%s: credential parameter %s is exposed to callers", name, p.Name)
			}
			if p.Name == "data_fields" && len(p.Enum) == 0 {
				t.Errorf("%s: data_fields has no documented values to default to", name)
			}
			for _, c := range p.ConflictsWith {
				if c != "access_token" {
					if _, ok := ep.Param(c); !ok {
						t.Errorf("%s: %s conflicts with unknown parameter %s", name, p.Name, c)
					}
				}
			}
		}
		for _, g := range ep.OneOf() {
			for _, n := range g {
				if p, _ := ep.Param(n); p.Required {
					t.Errorf("%s: %s is in a one-of group but also required", name, n)
				}
			}
		}
	}
	if len(Endpoints) != 63 || rpc != 62 || public != 22 || mutating != 31 {
		t.Errorf("endpoints=%d rpc=%d public=%d mutating=%d, want 63/62/22/31", len(Endpoints), rpc, public, mutating)
	}
}

// TestMeasureTypesMatchRegistry keeps the decoded-measure table in step with
// the meastype values the registry documents.
func TestMeasureTypesMatchRegistry(t *testing.T) {
	p, ok := MustFind("measure", "getmeas").Param("meastype")
	if !ok {
		t.Fatal("measure getmeas has no meastype parameter")
	}
	want := p.EnumStrings()
	var got []string
	keys := map[string]bool{}
	for _, mt := range MeasureTypes {
		got = append(got, scalarString(float64(mt.ID)))
		if keys[mt.Key] || mt.Key == "" {
			t.Errorf("measure type %d: empty or duplicate key %q", mt.ID, mt.Key)
		}
		keys[mt.Key] = true
	}
	if !slices.Equal(got, want) {
		t.Errorf("MeasureTypes ids = %v\nregistry meastype enum = %v", got, want)
	}
	for _, set := range [][]int{WeightTypes, BodyTypes, BPTypes} {
		for _, id := range set {
			if strings.HasPrefix(MeasureTypeByID(id).Key, "type_") {
				t.Errorf("shortcut type %d is not in MeasureTypes", id)
			}
		}
	}
}

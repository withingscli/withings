package withingsapi

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

var (
	htmlTag      = regexp.MustCompile(`<[^>]+>`)
	markdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	nonWord      = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	conflictNote = regexp.MustCompile("(?i)^\\s*(<[^>]+>\\s*)*do not use with following params[^<]*(<[^>]+>|$)")
)

var paraphrasedParams = map[string]bool{
	"measure-getmeas/meastype":  true,
	"measure-getmeas/signature": true,
}

func paraphrased(endpointID, param string) bool {
	return param == "data_fields" || paraphrasedParams[endpointID+"/"+param]
}

func comparableText(s string) string {
	s = htmlTag.ReplaceAllString(s, " ")
	s = markdownLink.ReplaceAllString(s, "$1")
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

func vendorParamDescriptions(t *testing.T) map[string]map[string]string {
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
	byOperation := map[string]map[string]string{}
	for _, path := range doc.Paths {
		var item map[string]yaml.Node
		if err := path.Decode(&item); err != nil {
			continue
		}
		for _, node := range item {
			var op struct {
				OperationID string `yaml:"operationId"`
				Parameters  []struct {
					Name        string `yaml:"name"`
					Description string `yaml:"description"`
				} `yaml:"parameters"`
			}
			if err := node.Decode(&op); err != nil || op.OperationID == "" {
				continue
			}
			params := map[string]string{}
			for _, p := range op.Parameters {
				params[p.Name] = p.Description
			}
			byOperation[op.OperationID] = params
		}
	}
	return byOperation
}

func TestParameterDescriptionsStartWithTheVendorText(t *testing.T) {
	vendor := vendorParamDescriptions(t)
	compared := 0
	for i := range Endpoints {
		ep := &Endpoints[i]
		for _, p := range ep.Params {
			description, ok := vendor[ep.ID][p.Name]
			if !ok || paraphrased(ep.ID, p.Name) {
				continue
			}
			compared++
			got, want := comparableText(p.Description), comparableText(conflictNote.ReplaceAllString(description, ""))
			if !strings.HasPrefix(got, want) {
				t.Errorf("%s --%s:\n registry: %s\n vendor:   %s", ep.Name(), p.Name, got, want)
			}
		}
	}
	if compared == 0 {
		t.Fatal("no parameter was compared with the vendor document")
	}
}

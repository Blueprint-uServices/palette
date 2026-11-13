package workflowgen

import "testing"

// A generated name reaching a .proto must not contain an underscore followed by
// a lowercase letter; protoc-gen-go rewrites that pair and Blueprint's gRPC
// codegen then references a type that does not exist.
func TestExportedName(t *testing.T) {
	cases := map[string]string{
		"rate_service":     "RateService",
		"frontend_service": "FrontendService",
		"geo":              "Geo",
	}
	for in, want := range cases {
		if got := ExportedName(in); got != want {
			t.Errorf("ExportedName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestServiceIfaceName(t *testing.T) {
	if got := ServiceIfaceName("rate_service"); got != "RateServiceInterface" {
		t.Errorf("got %q", got)
	}
}

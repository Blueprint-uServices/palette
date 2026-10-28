package workflowgen

import (
	"sort"
	"strings"
	"unicode"
)

// ExportedName converts a snake_case service name into an exported Go
// identifier.
//
// Underscores are removed rather than kept, because protoc-gen-go rewrites an
// underscore followed by a lowercase letter into that letter capitalised when
// it generates Go types from a .proto, while Blueprint's gRPC codegen expects
// the proto name verbatim. A generated type name containing "_x" therefore
// compiles to undefined symbols: the .proto declares
// Rate_serviceInterface_..., the .pb.go declares RateServiceInterface_...
//
//	rate_service -> RateService
func ExportedName(name string) string {
	var b strings.Builder
	upper := true
	for _, r := range name {
		if r == '_' {
			upper = true
			continue
		}
		if upper {
			r = unicode.ToUpper(r)
			upper = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func ServiceIfaceName(name string) string {
	return ExportedName(name) + "Interface"
}

func OrderDependencies(deps map[string]bool) []string {
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

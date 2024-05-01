package workflowgen

import (
	"sort"
	"strings"
)

func ServiceIfaceName(name string) string {
	return strings.Title(name) + "Interface"
}

func OrderDependencies(deps map[string]bool) []string {
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

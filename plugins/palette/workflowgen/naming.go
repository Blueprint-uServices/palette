package workflowgen

import "strings"

func ServiceIfaceName(name string) string {
	return strings.Title(name) + "Interface"
}

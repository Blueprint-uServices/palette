package specs

import (
	"errors"
	"flag"
	"log"
	"path/filepath"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/plugins/palette/opentelemetry"
)

var sanitized_dir_ptr = flag.String("sanitized_dir", "", "Where sanitize writes the traces of -trace_dirs as the topology sees them (one subdirectory per trace dir)")

var Sanitize = cmdbuilder.SpecOption{
	Name:        "sanitize",
	Description: "Writes the traces of -trace_dirs as process parses them (clock skew corrected, unusable traces and FOLLOWS_FROM-only spans left out), for comparing against",
	Build:       makeSanitizeSpec,
}

func makeSanitizeSpec(spec wiring.WiringSpec) ([]string, error) {
	var services []string // exists only to satisfy the SpecOption signature
	if *input_files_ptr == "" || *sanitized_dir_ptr == "" {
		return services, errors.New("sanitize needs -trace_dirs and -sanitized_dir")
	}
	for _, d := range strings.Split(*input_files_ptr, ",") {
		out := filepath.Join(*sanitized_dir_ptr, filepath.Base(filepath.Clean(d)))
		st, err := opentelemetry.SanitizeTraces(d, out, *skew_overlap_us_ptr)
		if err != nil {
			return services, err
		}
		log.Printf("%s -> %s: %s", d, out, st)
	}
	return services, nil
}

package palette

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/blueprint/ioutil"
	"github.com/blueprint-uservices/blueprint/blueprint/pkg/ir"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"golang.org/x/exp/slog"
)

// Wraps a goproc.Process in order to control its artifact generation
type dynamicWorkloadGenerator struct {
	ir.ArtifactGenerator

	WorkloadName string // The name of the service impl for the workload generator
	ProcName     string // The name of the proc of the workload generator
	ProcNode     *goproc.Process
}

func newWorkloadGenerator(name string, procName string) *dynamicWorkloadGenerator {
	wlgen := &dynamicWorkloadGenerator{
		WorkloadName: name,
		ProcName:     procName,
	}
	return wlgen
}

// Implements [ir.IRNode]
func (w *dynamicWorkloadGenerator) Name() string {
	return w.WorkloadName
}

// Implements [ir.IRNode]
func (w *dynamicWorkloadGenerator) String() string {
	return ir.PrettyPrintNamespace(w.WorkloadName, "DynamicWorkloadGenerator", w.ProcNode.Edges, w.ProcNode.Nodes)
}

// Implements [ir.ArtifactGenerator]
func (w *dynamicWorkloadGenerator) GenerateArtifacts(workspaceDir string) error {
	// Create a subdir for the actual process artifacts
	procDir, err := ioutil.CreateNodeDir(workspaceDir, w.ProcName)
	if err != nil {
		return err
	}

	// Generate process artifacts into the subdir
	err = w.ProcNode.GenerateArtifacts(procDir)
	if err != nil {
		return err
	}

	// Build the process
	mainPath := filepath.Join(procDir, w.ProcNode.ProcName)
	cmd := exec.Command("go", "build", "-C", mainPath)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	slog.Info(fmt.Sprintf("go build -C %s\n", mainPath))
	if err := cmd.Run(); err != nil {
		slog.Error(out.String())
		return err
	}
	return nil
}

package workflowspec

import "github.com/blueprint-uservices/blueprint/plugins/workflow/workflowspec"

type DynamicWorkflowSpec struct {
	workflowspec.WorkflowSpec
}

// Parse the specified module directory and load workflow specs from there
//
// This will return an error if the srcDir is not a valid Go module
func NewDynamicWorkflowSpec(srcDir string) (*DynamicWorkflowSpec, error) {
	parsed, err := ParseDynamicModule(srcDir)
	if err != nil {
		return nil, err
	}
	spec := &DynamicWorkflowSpec{}
	spec.Modules = parsed
	return spec, nil
}

func (spec *DynamicWorkflowSpec) Get(pkgName, name string) (*workflowspec.Service, error) {
	return workflowspec.GetServiceByName(pkgName, name)
}

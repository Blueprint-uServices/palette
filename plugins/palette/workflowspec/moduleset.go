package workflowspec

import "github.com/blueprint-uservices/blueprint/plugins/golang/goparser"

func ParseDynamicModule(srcDir string) (*goparser.ParsedModuleSet, error) {
	set := &goparser.ParsedModuleSet{}
	set.Modules = make(map[string]*goparser.ParsedModule)
	set.ModuleDirs = make(map[string]*goparser.ParsedModule)

	// Load the module
	_, err := set.AddModule(srcDir)
	if err != nil {
		return nil, err
	}

	for _, mod := range set.Modules {
		for _, pkg := range mod.Packages {
			err := pkg.Parse()
			if err != nil {
				return nil, err
			}
		}
	}

	return set, nil
}

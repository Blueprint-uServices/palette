package workflowgen

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// CompositeGenerator generates Go service implementations based on combination of PFAs and GCMs from specifications.
// It uses Go templates to create service code with different execution modes.
type CompositeGenerator struct {
	Generator
}

func NewCompositeGenerator(outdir string, packageName string) *CompositeGenerator {
	return &CompositeGenerator{Generator{Outdir: outdir, PackageName: packageName}}
}

// Generate generates a service implementation combining Probabilistic Finite Automate and Graphical Causal Model pattern.
// APIs are structured as state machines where each state can have probabilistic transitions.
// Causal models are utilised to sample the work performed by each state.
func (g *CompositeGenerator) Generate(s *ServiceSpec, info *topology.GCMServiceInfo, overheads []topology.GCMNetworkOverheadInfo, workloadMechanism string, noiseMechanism string) error {
	sargs := serviceArgs{}
	sargs.Spec = *s
	sargs.Name = ExportedName(s.Name)
	sargs.FullName = s.FullName
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	sargs.WorkloadMechanism = workloadMechanism
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"
	apiInfos := make(map[string]topology.GCMAPIInfo)
	for _, apiInfo := range info.APIs {
		apiInfos[apiInfo.Name] = apiInfo
	}
	args := compositeArgs{serviceGCMArgs{sargs, info, apiInfos, workloadMechanism, noiseMechanism, overheads}}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenComposite", compositeServiceTemplate, &args, filename)
}

// CompositeArgs wraps serviceArgs with additional specific template context for composite workflowgen pattern.
type compositeArgs struct {
	serviceGCMArgs
}

// StateBernoulliInfo represents the information needed to generate Bernoulli samplers for each state and its outcalls.
type stateBernoulliInfo struct {
	StateFuncName string
	Index         int
	Probability   int
}

// StateFuncMap holds the mapping from state IDs to generated function names for a given API.
func (f *compositeArgs) stateFuncMap(apiName string) map[string]string {
	info := f.Spec.APIConfigs[apiName]
	stateLocalFunMap := make(map[string]string)
	for i, state := range info.States {
		if state.ID == "start" {
			stateLocalFunMap["start"] = apiName + "_start"
		} else {
			stateLocalFunMap[state.ID] = fmt.Sprintf("%s_state_%d", apiName, i)
		}
	}
	return stateLocalFunMap
}

// StateBernoullis generates a list of stateBernoulliInfo for all states and their outcalls across all APIs in the service specification.
func (f *compositeArgs) StateBernoullis() []stateBernoulliInfo {
	var result []stateBernoulliInfo
	for _, apiName := range f.sortedAPINames() {
		info := f.Spec.APIConfigs[apiName]
		stateLocalFunMap := f.stateFuncMap(apiName)
		for _, state := range info.States {
			stateFuncName := stateLocalFunMap[state.ID]
			for i, oc := range state.Outcalls {
				if _, ok := info.OutcallMap[oc.Name]; ok {
					result = append(result, stateBernoulliInfo{
						StateFuncName: stateFuncName,
						Index:         i,
						Probability:   int(oc.Probability * 100),
					})
				}
			}
		}
	}
	return result
}

func (f *compositeArgs) sortedAPINames() []string {
	names := make([]string, 0, len(f.Spec.APIConfigs))
	for name := range f.Spec.APIConfigs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// GenerateStates generates Go code for all states in a PFA state machine for a given API.
// Each state becomes a separate function with outcalls and transitions.
// The function uses bernoulli samplers for probabilistic outcalls and random number generation for transition probabilities.
func (f *compositeArgs) GenerateStates(apiName string) (string, error) {
	var stateStrs []string
	info := f.Spec.APIConfigs[apiName]
	log.Println("Generating GCM states for ", apiName, "with", len(info.States), "states")
	states := info.States
	stateLocalFunMap := f.stateFuncMap(apiName)
	for _, state := range states {
		args := &stateArgs{}
		args.Receiver = f.Name
		args.Name = stateLocalFunMap[state.ID]
		args.ID = state.ID
		args.ResultSize = info.ResultSize
		args.IsConcurrent = state.IsConcurrent
		for _, oc := range state.Outcalls {
			if v, ok := info.OutcallMap[oc.Name]; !ok {
				return "", errors.New(fmt.Sprintf("Outcall %s not found", oc.Name))
			} else {
				var newOc Outcall
				newOc.APIName = v.APIName
				newOc.Probability = int(oc.Probability * 100)
				newOc.ServiceName = v.ServiceName
				newOc.MsgSize = v.MsgSize
				newOc.IsLocal = v.IsLocal
				newOc.InjectOverhead = v.InjectOverhead
				args.Outcalls = append(args.Outcalls, newOc)
			}
		}
		prevCutoff := int64(0)
		for _, t := range state.Transitions {
			tinfo := transitionInfo{}
			tinfo.Name = stateLocalFunMap[t.NextState]
			tinfo.PrevCutoff = prevCutoff
			tinfo.Cutoff = int64(t.Probability*1000) + prevCutoff
			prevCutoff = tinfo.Cutoff
			args.Transitions = append(args.Transitions, tinfo)
		}
		args.HasTransitions = (len(state.Transitions) != 0)

		stateStr, err := executeTemplateToString("gcm_state_template", compositeStateTemplate, args)
		if err != nil {
			return "", err
		}
		stateStrs = append(stateStrs, stateStr)
	}
	return strings.Join(stateStrs, "\n"), nil
}

// GenerateGCMExecution generates the Go code for executing outcalls in a state function based on whether the state is concurrent or sequential.
func (s *stateArgs) GenerateGCMExecution() (string, error) {
	var templateName string
	if s.IsConcurrent {
		templateName = compositeConcurrentTemplate
	} else {
		templateName = compositeSeqTemplate
	}
	return executeTemplateToString("gcm_state_exec_template", templateName, s)
}

var compositeServiceTemplate = `// Blueprint: Workflow service generated by Palette plugin
package {{.Package}}

import (
	"context"
	"math/rand"
	"time"
	{{if .Spec.HasConcurrentStates -}}
	"sync"
	{{- end}}
	"github.com/blueprint-uservices/palette/runtime/gcm"
)

{{if $.FullName -}}
// {{$.FullName}}
{{end -}}


var {{.Name}}OverheadTable = {{.OverheadTable}}

type {{.IfaceName}} interface {
	{{range $_, $f := .Spec.APIConfigs -}}
	{{$f.Name}}(ctx context.Context, args []byte) ([]byte, error)
	{{end}}
}

type {{.Name}} struct {
	{{range $_, $d := .Spec.DepFields -}}
	{{$d.Name}} {{$d.Iface}}
	{{end}}
	{{$A := . -}}
	{{range $_, $f := .Spec.APIConfigs -}}
	work_{{$f.Name}} {{$A.SamplerType $f.Name}}
	{{end}}
	{{range $b := .StateBernoullis -}}
	bernoulli_{{$b.StateFuncName}}_{{$b.Index}} *gcm.BernoulliSampler
	{{end}}
}

func New{{.Name}}({{.ConstructorString}}) ({{.IfaceName}}, error) {
	handler := &{{.Name}}{}
	{{range $d, $_ := .Spec.Dependencies -}}
	handler.{{$d}} = {{$d}}
	{{end}}
	{{$A := . -}}
	{{range $_, $f := .Spec.APIConfigs -}}
	{{$A.GetSamplerString $f.Name}}
	handler.work_{{$f.Name}} = work_{{$f.Name}}
	{{end}}
	{{range $b := .StateBernoullis -}}
	bernoulli_{{$b.StateFuncName}}_{{$b.Index}}, err := gcm.NewBernoulliSampler(ctx, {{$b.Probability}}.0 / 100.0)
	if err != nil {
		return nil, err
	}
	handler.bernoulli_{{$b.StateFuncName}}_{{$b.Index}} = bernoulli_{{$b.StateFuncName}}_{{$b.Index}}
	{{end}}
	return handler, nil
}

{{$receiver := .Name -}}
{{$fsm := . -}}
{{$mechanism := .WorkloadMechanism -}}
{{range $_, $f := .Spec.APIConfigs -}}
func (handler *{{$receiver}}) {{$f.Name -}} (ctx context.Context, args []byte) ([]byte, error) {
	api_start := time.Now()
	baggage, err := gcm.CopyBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	ctx = gcm.SetBaggage(ctx, baggage)
	res, err := handler.{{$f.Name -}}_start(ctx, args)
	if err != nil {
		return []byte{}, err
	}
	api_dur := time.Since(api_start).Nanoseconds()
	baggage.Set("exec", float64(api_dur) / 1e3)
	ctx = gcm.SetBaggage(ctx, baggage)
	sample_work := handler.work_{{$f.Name}}.Rand(ctx)
	{{- if eq $mechanism "mmul" }}
	gcm.DoWorkMMul(sample_work)
	{{- else if eq $mechanism "mmul_noalloc" }}
	gcm.DoWorkMMulNoAlloc(sample_work)
	{{- else if eq $mechanism "sleep" }}
	gcm.DoWorkSleep(sample_work)
	{{- end }}
	return res, nil
}

{{$fsm.GenerateStates $f.Name}}

{{end}}
`

var compositeStateTemplate = `
// Represents state {{.ID}}
func (handler *{{.Receiver}}) {{.Name -}} (ctx context.Context, args []byte) ([]byte, error) {
	{{- .GenerateGCMExecution -}}
	{{- .GenerateTransitions -}}

	res := make([]byte, {{.ResultSize}})
	return res, nil
}
`

var compositeSeqTemplate = `
	{{$length := len .Outcalls -}}
	{{ if $length }}
	baggage, err := gcm.GetBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	{{range $i, $o := .Outcalls -}}
	choice_{{$i}} := handler.bernoulli_{{$.Name}}_{{$i}}.Rand(ctx)
	outcall_name_{{$i}} := "{{$o.APIName}}"
	if choice_{{$i}} == 1 {
		start := time.Now()
		args_{{$i}} := make([]byte, {{$o.MsgSize}})
		_, err := handler.{{if $o.IsLocal}}{{$o.APIName}}{{else}}{{$o.ServiceName}}.{{$o.APIName}}{{end}}(ctx, args_{{$i}})
		duration := time.Since(start).Nanoseconds()
		if err != nil {
			return []byte{}, err
		}
		baggage.Set(outcall_name_{{$i}} + "_called", 1)
		baggage.Set(outcall_name_{{$i}} + "_call_latency", float64(duration) / 1e3{{if $o.InjectOverhead}} + gcm.SampleOverhead({{$.Receiver}}OverheadTable, outcall_name_{{$i}}){{end}})
	} else {
		baggage.Set(outcall_name_{{$i}} + "_called", 0)
		baggage.Set(outcall_name_{{$i}} + "_call_latency", 0)
	}
	{{end}}
	ctx = gcm.SetBaggage(ctx, baggage)
	{{end}}
`

var compositeConcurrentTemplate = `
	{{$length := len .Outcalls -}}
	{{ if $length }}
	baggage, err := gcm.GetBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	called := make([]float64, {{$length}})
	latency := make([]float64, {{$length}})
	err_chan := make(chan error, {{$length}})
	var wg sync.WaitGroup
	wg.Add({{$length}})
	{{range $i, $o := .Outcalls -}}
	go func() {
		defer wg.Done()
		choice_{{$i}} := handler.bernoulli_{{$.Name}}_{{$i}}.Rand(ctx)
		if choice_{{$i}} == 1 {
			start := time.Now()
			args_{{$i}} := make([]byte, {{$o.MsgSize}})
			_, err := handler.{{if $o.IsLocal}}{{$o.APIName}}{{else}}{{$o.ServiceName}}.{{$o.APIName}}{{end}}(ctx, args_{{$i}})
			duration := time.Since(start).Nanoseconds()
			if err != nil {
				err_chan <- err
				return
			}
			called[{{$i}}] = 1
			latency[{{$i}}] = float64(duration) / 1e3
		}
	}()
	{{end}}
	wg.Wait()
	select {
	case err := <-err_chan:
		return []byte{}, err
	default:
	}
	{{range $i, $o := .Outcalls -}}
	outcall_name_{{$i}} := "{{$o.APIName}}"
	{{if $o.InjectOverhead -}}
	if called[{{$i}}] == 1 {
		latency[{{$i}}] += gcm.SampleOverhead({{$.Receiver}}OverheadTable, outcall_name_{{$i}})
	}
	{{end -}}
	baggage.Set(outcall_name_{{$i}} + "_called", called[{{$i}}])
	baggage.Set(outcall_name_{{$i}} + "_call_latency", latency[{{$i}}])
	{{end}}
	ctx = gcm.SetBaggage(ctx, baggage)
	{{end}}
`

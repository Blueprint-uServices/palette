package workflowgen

import (
	"fmt"
	"hash/fnv"
	"log"
	"sort"
	"strconv"
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// StateCompositeGenerator generates services that walk the PFA like
// CompositeGenerator, but with state-level causal models. Each state samples
// its cost from its calls, and the API's work at the end is sampled from its
// start model over those costs.
type StateCompositeGenerator struct {
	Generator
	ClassP map[string]float64 // per entry API, the share of its requests in class 1
}

func NewStateCompositeGenerator(outdir string, packageName string) *StateCompositeGenerator {
	return &StateCompositeGenerator{Generator: Generator{Outdir: outdir, PackageName: packageName}}
}

func (g *StateCompositeGenerator) Generate(s *ServiceSpec, info *topology.GCMStateServiceInfo, overheads []topology.GCMNetworkOverheadInfo, workloadMechanism string, noiseMechanism string) error {
	if info == nil {
		return fmt.Errorf("no state-level models for service %s", s.Name)
	}
	sargs := serviceArgs{}
	sargs.Spec = *s
	sargs.Name = ExportedName(s.Name)
	sargs.FullName = s.FullName
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	sargs.WorkloadMechanism = workloadMechanism
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"

	// The start models stand in for the API-level models, so that
	// GetSamplerString and SamplerType work unchanged.
	starts := make(map[string]topology.GCMAPIInfo)
	states := make(map[string]map[string]topology.GCMAPIInfo)
	choices := make(map[string]map[string]topology.GCMTransitionInfo)
	for _, api := range info.APIs {
		choices[api.Name] = make(map[string]topology.GCMTransitionInfo)
		for _, t := range api.Transitions {
			choices[api.Name][t.State] = t
		}
		start := api.Start
		start.Name = api.Name
		starts[api.Name] = start
		states[api.Name] = make(map[string]topology.GCMAPIInfo)
		for _, st := range api.States {
			states[api.Name][st.Name] = st
		}
	}
	args := stateCompositeArgs{compositeArgs{serviceGCMArgs{sargs, nil, starts, workloadMechanism, noiseMechanism, overheads}}, states, choices, g.ClassP}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenStateComposite", stateCompositeServiceTemplate, &args, filename)
}

type stateCompositeArgs struct {
	compositeArgs
	StateInfos map[string]map[string]topology.GCMAPIInfo        // api -> state id -> cost model
	Choices    map[string]map[string]topology.GCMTransitionInfo // api -> state id -> chain-conditioned transition
	ClassP     map[string]float64                               // entry api -> share of its requests in class 1
}

// EntryClassP is the class probability a request entering at the API draws
// with, or -1 to leave it unclassed: the fit saw none of that API's requests
// reach the class's service, so its tables don't describe them.
func (f *stateCompositeArgs) EntryClassP(name string) string {
	if p, ok := f.ClassP[name]; ok {
		return strconv.FormatFloat(p, 'g', -1, 64)
	}
	return "-1"
}

// apiID matches gcm.APIID in the runtime: the FNV-1a hash of the API name.
func apiID(name string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(name))
	return h.Sum32()
}

// choiceOption is one possible next state: its score as a Go expression over
// the chain, and the state function to enter, or "" for leaving the API.
type choiceOption struct {
	Score string
	Func  string
}

type choiceArgs struct {
	Options []choiceOption
}

func newChoice(t topology.GCMTransitionInfo, funcs map[string]string, apiName string) (*choiceArgs, error) {
	if len(t.Next) != len(t.Intercept) || len(t.Next) != len(t.Weights) {
		return nil, fmt.Errorf("transition model of state %s of %s is malformed", t.State, apiName)
	}
	c := &choiceArgs{}
	for i, next := range t.Next {
		var b strings.Builder
		b.WriteString(strconv.FormatFloat(t.Intercept[i], 'g', -1, 64))
		for j, w := range t.Weights[i] {
			if w == 0 {
				continue
			}
			fmt.Fprintf(&b, " + %s*chain.Has(%d)", strconv.FormatFloat(w, 'g', -1, 64), apiID(t.Indicators[j]))
		}
		opt := choiceOption{Score: b.String()}
		if next != "__end" {
			fn, ok := funcs[next]
			if !ok {
				return nil, fmt.Errorf("transition of state %s of %s leads to unknown state %s", t.State, apiName, next)
			}
			opt.Func = fn
		}
		c.Options = append(c.Options, opt)
	}
	return c, nil
}

// stateCall is one call of a state, with the node name it is recorded under.
type stateCall struct {
	Node string
	Outcall
}

type stateCompositeStateArgs struct {
	stateArgs
	Calls  []stateCall
	OwnID  uint32      // the API's id, appended to the chain of every call it makes
	Choice *choiceArgs // the next state conditioned on the chain; nil keeps the PFA cutoffs
}

type stateCostModel struct {
	FuncName string
	Sampler  string
}

// CostModels returns the generated sampler of every state with a cost model,
// across all APIs. start and leaf have none.
// CallerNoiseString swaps an API's work noise for one that draws from its
// caller's table: the whole work of a "normal" model, the local exec of the
// others. Empty when the fit gave no caller its own table.
func (f *stateCompositeArgs) CallerNoiseString(name string) string {
	v, ok := f.ApiInfos[name]
	if !ok {
		return ""
	}
	tables, target := v.LocalExec.ByCaller, "work_"+name+".LocalExec"
	if v.Model == "normal" {
		tables, target = v.ByCaller, "work_"+name
	}
	if len(tables) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "if %s, err = gcm.WithCallerQuantiles(%q, %s, %s); err != nil {\n\t\treturn nil, err\n\t}", target, f.NoiseMechanism, target, callerTables(tables))
	return b.String()
}

// ClassNoiseString wraps an API's work noise, as CallerNoiseString leaves it,
// in one that draws from the request class's tables. Empty when the fit found
// no class.
func (f *stateCompositeArgs) ClassNoiseString(name string) string {
	v, ok := f.ApiInfos[name]
	if !ok || len(f.ClassP) == 0 {
		return ""
	}
	tables, target := v.LocalExec.ByClass, "work_"+name+".LocalExec"
	if v.Model == "normal" {
		tables, target = v.ByClass, "work_"+name
	}
	if len(tables) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "if %s, err = gcm.WithClassQuantiles(%q, %s, []gcm.ClassTables{\n", target, f.NoiseMechanism, target)
	for c := 0; c < 2; c++ {
		t, ok := tables[strconv.Itoa(c)]
		if !ok {
			fmt.Fprintf(&b, "\t\t{}, // class %d: pooled\n", c)
			continue
		}
		fmt.Fprintf(&b, "\t\t{Quantiles: []float64{%s}, ByCaller: %s}, // class %d\n", floats(t.Quantiles), callerTables(t.ByCaller), c)
	}
	b.WriteString("\t}); err != nil {\n\t\treturn nil, err\n\t}")
	return b.String()
}

func floats(xs []float64) string {
	qs := make([]string, len(xs))
	for i, q := range xs {
		qs[i] = strconv.FormatFloat(q, 'g', -1, 64)
	}
	return strings.Join(qs, ", ")
}

// callerTables renders per-caller tables as a map literal keyed by APIID.
func callerTables(tables map[string][]float64) string {
	callers := make([]string, 0, len(tables))
	for c := range tables {
		callers = append(callers, c)
	}
	sort.Strings(callers)
	var b strings.Builder
	b.WriteString("map[uint32][]float64{\n")
	for _, c := range callers {
		fmt.Fprintf(&b, "\t\t%d: {%s}, // %s\n", apiID(c), floats(tables[c]), c)
	}
	b.WriteString("\t}")
	return b.String()
}

func (f *stateCompositeArgs) CostModels() ([]stateCostModel, error) {
	var result []stateCostModel
	for _, apiName := range f.sortedAPINames() {
		funcs := f.stateFuncMap(apiName)
		for _, state := range f.Spec.APIConfigs[apiName].States {
			v, ok := f.StateInfos[apiName][state.ID]
			if !ok {
				continue
			}
			margs := modelArgs{Name: funcs[state.ID], Model: v.Model, Mean: v.ErrMean, Std: v.ErrStddev,
				Intercept: v.Intercept, Predecessors: v.Predecessors, Quantiles: v.Quantiles, NoiseMechanism: f.NoiseMechanism}
			code, err := executeTemplateToString("stateCostSampler", state_cost_model_template, &margs)
			if err != nil {
				return nil, err
			}
			result = append(result, stateCostModel{funcs[state.ID], code})
		}
	}
	return result, nil
}

func (f *stateCompositeArgs) GenerateStates(apiName string) (string, error) {
	var stateStrs []string
	info := f.Spec.APIConfigs[apiName]
	log.Println("Generating state-level GCM states for ", apiName, "with", len(info.States), "states")
	funcs := f.stateFuncMap(apiName)
	for _, state := range info.States {
		args := &stateCompositeStateArgs{}
		args.Receiver = f.Name
		args.Name = funcs[state.ID]
		args.ID = state.ID
		args.ResultSize = info.ResultSize
		args.OwnID = apiID(apiName)
		if t, ok := f.Choices[apiName][state.ID]; ok {
			choice, err := newChoice(t, funcs, apiName)
			if err != nil {
				return "", err
			}
			args.Choice = choice
		}
		// The state's calls are the nodes of its graph that feed __cost.
		for _, n := range state.GCM {
			if len(n.Links) != 1 || n.Links[0].Target != "__cost" {
				continue
			}
			callee, _, _ := strings.Cut(strings.TrimSuffix(n.Name, "_call_latency"), "#")
			oc, ok := info.OutcallMap[callee]
			if !ok {
				return "", fmt.Errorf("outcall %s of state %s not found", callee, state.ID)
			}
			args.Calls = append(args.Calls, stateCall{Node: n.Name, Outcall: oc})
		}
		if _, ok := f.StateInfos[apiName][state.ID]; len(args.Calls) > 0 && !ok {
			return "", fmt.Errorf("no fitted cost model for state %s of %s", state.ID, apiName)
		}
		prevCutoff := int64(0)
		for _, t := range state.Transitions {
			tinfo := transitionInfo{Name: funcs[t.NextState], PrevCutoff: prevCutoff, Cutoff: int64(t.Probability*1000) + prevCutoff}
			prevCutoff = tinfo.Cutoff
			args.Transitions = append(args.Transitions, tinfo)
		}
		args.HasTransitions = len(state.Transitions) != 0

		stateStr, err := executeTemplateToString("state_composite_state_template", stateCompositeStateTemplate, args)
		if err != nil {
			return "", err
		}
		stateStrs = append(stateStrs, stateStr)
	}
	return strings.Join(stateStrs, "\n"), nil
}

var stateCompositeServiceTemplate = `// Blueprint: Workflow service generated by Palette plugin
package {{.Package}}

import (
	"context"
	"math/rand"
	"time"
	{{if .Spec.HasOutcalls -}}
	"sync"
	{{- end}}
	"github.com/blueprint-uservices/palette/runtime/gcm"
)

// Referenced so a service whose states make no calls or transitions still compiles.
var _ = rand.Intn
{{if .Spec.HasOutcalls -}}
var _ sync.WaitGroup
{{- end}}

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
	{{range $c := .CostModels -}}
	cost_{{$c.FuncName}} *gcm.CausalSampler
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
	{{$A.CallerNoiseString $f.Name}}
	{{$A.ClassNoiseString $f.Name}}
	handler.work_{{$f.Name}} = work_{{$f.Name}}
	{{end}}
	{{range $c := .CostModels -}}
	{{$c.Sampler}}
	handler.cost_{{$c.FuncName}} = cost_{{$c.FuncName}}
	{{end}}
	return handler, nil
}

{{$receiver := .Name -}}
{{$fsm := . -}}
{{$mechanism := .WorkloadMechanism -}}
{{range $_, $f := .Spec.APIConfigs -}}
func (handler *{{$receiver}}) {{$f.Name -}} (ctx context.Context, args []byte) ([]byte, error) {
	api_start := time.Now()
	baggage := gcm.NewCausalBaggage()
	ctx = gcm.SetBaggage(ctx, baggage)
	ctx = gcm.WithChain(ctx, gcm.EntryChain(args, {{$fsm.EntryClassP $f.Name}}))
	res, err := handler.{{$f.Name -}}_start(ctx, args)
	if err != nil {
		return []byte{}, err
	}
	api_dur := time.Since(api_start).Nanoseconds()
	baggage.Set("exec", float64(api_dur) / 1e3)
	sample_work := handler.work_{{$f.Name}}.Rand(ctx)
	{{- if eq $mechanism "mmul" }}
	gcm.DoWorkMMul(sample_work)
	{{- else if eq $mechanism "sleep" }}
	gcm.DoWorkSleep(sample_work)
	{{- end }}
	// Report the modelled duration, not the wall time, so the caller absorbs
	// the runtime's overhead instead of passing it up
	return gcm.WithDuration(res, float64(api_dur) / 1e3 + max(0, sample_work)), nil
}

{{$fsm.GenerateStates $f.Name}}

{{end}}
`

var stateCompositeStateTemplate = `
// Represents state {{.ID}}
func (handler *{{.Receiver}}) {{.Name -}} (ctx context.Context, args []byte) ([]byte, error) {
	{{- $length := len .Calls}}
	{{- if $length}}
	baggage, err := gcm.GetBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	latency := make([]float64, {{$length}})
	err_chan := make(chan error, {{$length}})
	var wg sync.WaitGroup
	wg.Add({{$length}})
	{{range $i, $c := .Calls -}}
	go func() {
		defer wg.Done()
		start := time.Now()
		resp, err := handler.{{if $c.IsLocal}}{{$c.APIName}}{{else}}{{$c.ServiceName}}.{{$c.APIName}}{{end}}(ctx, gcm.ChainArgs(ctx, {{$.OwnID}}, {{$c.MsgSize}}))
		if err != nil {
			err_chan <- err
			return
		}
		latency[{{$i}}] = gcm.ReadDuration(resp, float64(time.Since(start).Nanoseconds()) / 1e3){{if $c.InjectOverhead}} + gcm.SampleOverhead({{$.Receiver}}OverheadTable, "{{$c.APIName}}"){{end}}
	}()
	{{end -}}
	wg.Wait()
	select {
	case err := <-err_chan:
		return []byte{}, err
	default:
	}
	{{range $i, $c := .Calls -}}
	baggage.Set("{{$c.Node}}", latency[{{$i}}])
	{{end -}}
	baggage.Set("{{.ID}}__cost", handler.cost_{{.Name}}.Rand(ctx))
	{{- end}}
	{{- if .Choice}}
	chain := gcm.ChainFrom(ctx)
	switch gcm.SampleSoftmax(rand.Float64(), []float64{
		{{range .Choice.Options}}{{.Score}},
		{{end -}}
	}) {
	{{range $i, $o := .Choice.Options}}{{if $o.Func}}case {{$i}}:
		return handler.{{$o.Func}}(ctx, args)
	{{end}}{{end -}}
	}
	{{- else}}
	{{- .GenerateTransitions}}
	{{- end}}

	res := make([]byte, {{.ResultSize}})
	return res, nil
}
`

var state_cost_model_template = `
	noise_mean_{{.Name}} := {{formatFloat .Mean}}
	noise_std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}
	eqn_{{.Name}} := func(baggage *gcm.CausalBaggage) float64 {
		return {{.PredecessorString .Model}} + {{formatFloat .Intercept}}
	}
	cost_{{.Name}}, err := gcm.NewStateSampler(ctx, eqn_{{.Name}}, "{{.NoiseMechanism}}", noise_mean_{{.Name}}, noise_std_{{.Name}}, quantiles_{{.Name}})
	if err != nil {
		return nil, err
	}
	{{- if eq .Model "concurrent_share"}}
	cost_{{.Name}}.NoiseScale = func(baggage *gcm.CausalBaggage) float64 {
		return {{.SpreadString}}
	}
	{{- end}}
`

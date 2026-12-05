package workflowgen

import (
	"fmt"
	"hash/fnv"
	"log"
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
	// ChainTransitions routes a state on the call chain wherever the fit has a
	// model for it; off, every state keeps its fixed PFA probabilities.
	ChainTransitions bool
	ChainExecs       bool
	SlowShare        float64 // share of requests that draw the slow level
	Recalibrated     bool // static: work = own part + its recalibration param (gcm.Param), no live correction
	RecordWork       bool // add each call's books to its span (gcm.RecordWork)
	WallClock        bool // a call's cost input is its measured wall time, not the callee's reported latency
	AddOverhead      bool // a remote call's cost input adds a draw of its learned overhead, as static does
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
		start := api.Start
		start.Name = api.Name
		if !g.ChainExecs {
			start.Terms, start.LocalExec.Terms = nil, nil
		}
		starts[api.Name] = start
		states[api.Name] = make(map[string]topology.GCMAPIInfo)
		for _, st := range api.States {
			states[api.Name][st.Name] = st
		}

		if !g.ChainTransitions {
			continue
		}
		choices[api.Name] = make(map[string]topology.GCMTransitionInfo)
		for _, t := range api.Transitions {
			choices[api.Name][t.State] = t
		}
	}
	slowShare := g.SlowShare
	if !g.ChainExecs {
		slowShare = 0
	}
	args := stateCompositeArgs{compositeArgs{serviceGCMArgs{sargs, nil, starts, workloadMechanism, noiseMechanism, overheads}}, states, choices, slowShare, g.Recalibrated, g.RecordWork, g.WallClock, g.AddOverhead}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenStateComposite", stateCompositeServiceTemplate, &args, filename)
}

type stateCompositeArgs struct {
	compositeArgs
	StateInfos map[string]map[string]topology.GCMAPIInfo        // api -> state id -> cost model
	Choices      map[string]map[string]topology.GCMTransitionInfo // api -> state id -> chain-conditioned transition
	SlowShare    float64
	Recalibrated bool
	RecordWork   bool
	WallClock    bool
	AddOverhead  bool
}

// apiID matches gcm.APIID in the runtime: the FNV-1a hash of the API name.
func apiID(name string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(name))
	return h.Sum32()
}

// APIID is apiID for the templates: the id an API's invocations record as
// __self, so their callees can append it to their chain.
func (f *stateCompositeArgs) APIID(apiName string) uint32 {
	return apiID(apiName)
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
	WorkMech string // how a merged call spends its gap: the run's work mechanism
	Static   bool   // add the state's modelled cost to gcm.Children; its calls' inputs are their reported
	// model latency + a draw of the model's network for the hop (the fit's call latency is the caller's
	// client span), added to the number only, so the own part keeps none of the calls' window
	Calls     []stateCall
	Choice    *choiceArgs // the next state conditioned on the chain; nil keeps the PFA cutoffs
	API       string      // the API the state belongs to: static mode keys the state's window mapping by it
	WallClock   bool
	AddOverhead bool
}

type stateCostModel struct {
	FuncName string
	Sampler  string
}

// CostModels returns the generated sampler of every state with a cost model,
// across all APIs. start and leaf have none.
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

// TargetExpr: a "normal" model's work is the whole target, a causal sampler's excludes exec.
func (f *stateCompositeArgs) TargetExpr(name string) string {
	if f.ApiInfos[name].Model == "normal" {
		return "sample_work"
	}
	return "sample_work + exec"
}

// ChildrenExpr: what static mode takes off the model's latency for the API's own part, the modelled
// cost of its states' calls. A "normal" model's sample is the API's own work only, so nothing.
func (f *stateCompositeArgs) ChildrenExpr(name string) string {
	if f.ApiInfos[name].Model == "normal" {
		return "0.0"
	}
	return "gcm.Children(ctx)"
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
		args.API = apiName
		args.ResultSize = info.ResultSize
		args.WorkMech = f.WorkloadMechanism
		args.Static = f.Recalibrated
		args.WallClock = f.WallClock
		args.AddOverhead = f.AddOverhead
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
{{if .Recalibrated}}
var _ = time.Now // a leaf uses time only for the live correction
{{end}}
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
	{{- if .Recalibrated}}
	{{range $_, $f := .Spec.APIConfigs -}}
	param_{{$f.Name}} *gcm.Param
	{{end}}
	{{- end}}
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
	{{- if $A.Recalibrated}}
	handler.param_{{$f.Name}} = gcm.LoadParam("{{$f.Name}}")
	{{- end}}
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
	{{- if not $fsm.Recalibrated}}
	api_start := time.Now()
	{{- end}}
	in, err := gcm.GetBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	baggage := gcm.NewCausalBaggage()
	gcm.EnterRequest(in, baggage, {{$fsm.APIID $f.Name}})
	{{- if $fsm.SlowShare}}
	gcm.EnterLevel(in, baggage, {{$fsm.SlowShare}})
	{{- end}}
	ctx = gcm.WithOutgoing(gcm.SetBaggage(ctx, baggage), gcm.Outgoing(baggage))
	res, err := handler.{{$f.Name -}}_start(ctx, args)
	if err != nil {
		return []byte{}, err
	}
	{{- if $fsm.Recalibrated}}
	model_latency := handler.work_{{$f.Name}}.Rand(ctx) // exec unset: the model's latency, its children's reported model latencies as inputs
	own_part := model_latency - {{$fsm.ChildrenExpr $f.Name}}
	sample_work := own_part + handler.param_{{$f.Name}}.At(own_part) + gcm.WindowAdjust(ctx) // its calls' windows, as the model's
	{{- else}}
	exec := float64(time.Since(api_start).Nanoseconds()) / 1e3
	baggage.Set("exec", exec)
	sample_work := handler.work_{{$f.Name}}.Rand(ctx)
	{{- end}}
	{{- if $fsm.RecordWork}}
	work_start := time.Now()
	{{- end}}
	{{- if eq $mechanism "mmul" }}
	gcm.DoWorkMMul(sample_work)
	{{- else if eq $mechanism "mmul_noalloc" }}
	gcm.DoWorkMMulNoAlloc(sample_work)
	{{- else if eq $mechanism "sleep" }}
	gcm.DoWorkSleep(sample_work)
	{{- end }}
	{{- if $fsm.Recalibrated}}
	gcm.ReportDuration(ctx, max(0, model_latency))
	{{- if $fsm.RecordWork}}
	gcm.RecordWork(ctx, "{{$f.Name}}", model_latency, own_part, sample_work, float64(time.Since(work_start).Nanoseconds())/1e3)
	{{- end}}
	{{- else}}
	gcm.ReportDuration(ctx, max(0, {{$fsm.TargetExpr $f.Name}}))
	{{- if $fsm.RecordWork}}
	gcm.RecordWork(ctx, "{{$f.Name}}", {{$fsm.TargetExpr $f.Name}}, sample_work, sample_work, float64(time.Since(work_start).Nanoseconds())/1e3)
	{{- end}}
	{{- end}}
	return res, nil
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
	{{if .Static -}}
	state_start := time.Now()
	{{end -}}
	{{range $i, $c := .Calls -}}
	call_{{$i}} := func() error {
		start := time.Now()
		call_ctx, {{if $.WallClock}}_{{else}}reply{{end}} := gcm.WithReply(ctx)
		{{if and $c.IsLocal $c.OriginIface -}}
		{{if $.WallClock}}_{{else}}gap{{end}}, err := gcm.LocalCall(call_ctx, "{{$c.OriginIface}}", "{{$c.APIName}}", {{$.Receiver}}OverheadTable, {{if eq $.WorkMech "mmul"}}gcm.DoWorkMMul{{else if eq $.WorkMech "mmul_noalloc"}}gcm.DoWorkMMulNoAlloc{{else}}gcm.DoWorkSleep{{end}}, func(ctx context.Context) error {
			_, err := handler.{{$c.APIName}}(ctx, make([]byte, {{$c.MsgSize}}))
			return err
		})
		{{- else if and $c.IsLocal $c.OwnIface -}}
		err := gcm.LocalSpan(call_ctx, "{{$c.OwnIface}}", "{{$c.APIName}}", func(ctx context.Context) error {
			_, err := handler.{{$c.APIName}}(ctx, make([]byte, {{$c.MsgSize}}))
			return err
		})
		{{- else -}}
		_, err := handler.{{if $c.IsLocal}}{{$c.APIName}}{{else}}{{$c.ServiceName}}.{{$c.APIName}}{{end}}(call_ctx, make([]byte, {{$c.MsgSize}}))
		{{- end}}
		if err != nil {
			return err
		}
		{{if $.WallClock -}}
		latency[{{$i}}] = float64(time.Since(start).Nanoseconds()) / 1e3{{if $c.InjectOverhead}} + gcm.SampleOverheadIn(ctx, {{$.Receiver}}OverheadTable, "{{$c.APIName}}"){{end}}
		{{- else if and $c.IsLocal $c.OriginIface -}}
		latency[{{$i}}] = gcm.ReadDuration(reply, float64(time.Since(start).Nanoseconds()) / 1e3 - gap) + gap
		{{- else -}}
		latency[{{$i}}] = gcm.ReadDuration(reply, float64(time.Since(start).Nanoseconds()) / 1e3){{if or $c.InjectOverhead (and (or $.Static $.AddOverhead) (not $c.IsLocal))}} + gcm.SampleOverheadIn(ctx, {{$.Receiver}}OverheadTable, "{{$c.APIName}}"){{end}}
		{{- end}}
		return nil
	}
	{{end -}}
	{{if eq $length 1 -}}
	if err := call_0(); err != nil {
		return []byte{}, err
	}
	{{- else -}}
	err_chan := make(chan error, {{$length}})
	var wg sync.WaitGroup
	wg.Add({{$length}})
	{{range $i, $_ := .Calls -}}
	go func() {
		defer wg.Done()
		if err := call_{{$i}}(); err != nil {
			err_chan <- err
		}
	}()
	{{end -}}
	wg.Wait()
	select {
	case err := <-err_chan:
		return []byte{}, err
	default:
	}
	{{- end}}
	{{range $i, $c := .Calls -}}
	baggage.Set("{{$c.Node}}", latency[{{$i}}])
	{{end -}}
	{{if .Static -}}
	state_window := float64(time.Since(state_start).Nanoseconds()) / 1e3
	state_cost := handler.cost_{{.Name}}.Rand(ctx)
	baggage.Set("{{.ID}}__cost", state_cost)
	gcm.AddChildren(baggage, state_cost)
	gcm.CorrectWindow(ctx, baggage, "{{.API}}", "{{.ID}}", state_window, state_cost)
	{{- else -}}
	baggage.Set("{{.ID}}__cost", handler.cost_{{.Name}}.Rand(ctx))
	{{- end}}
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

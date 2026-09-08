package workflowgen

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type GCMGenerator struct {
	Generator
}

func NewGCMGenerator(outdir string, packageName string) *GCMGenerator {
	return &GCMGenerator{Generator{Outdir: outdir, PackageName: packageName}}
}

func (g *GCMGenerator) Generate(s *ServiceSpec, info *topology.GCMServiceInfo, overheads []topology.GCMNetworkOverheadInfo, executionMode string, workload_mechanism string, noise_mechanism string) error {
	sargs := serviceArgs{}
	sargs.Spec = *s
	sargs.Name = strings.Title(s.Name)
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	filename := g.Outdir + "/" + strings.Title(s.Name) + ".go"
	api_infos := make(map[string]topology.GCMAPIInfo)
	for _, api_info := range info.APIs {
		api_infos[api_info.Name] = api_info
	}
	state_infos := make(map[string]topology.GCMStateInfo)
	for _, api_info := range info.APIs {
		for _, st := range api_info.States {
			state_infos[StateKey(api_info.Name, st.State)] = st
		}
	}
	args := serviceGCMArgs{
		serviceArgs:       sargs,
		Info:              info,
		ApiInfos:          api_infos,
		StateInfos:        state_infos,
		WorkloadMechanism: workload_mechanism,
		NoiseMechanism:    noise_mechanism,
		Overheads:         overheads,
	}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenGCM", pfaGCMServiceTemplate, &args, filename)
}

type serviceGCMArgs struct {
	serviceArgs
	Info              *topology.GCMServiceInfo
	ApiInfos          map[string]topology.GCMAPIInfo
	StateInfos        map[string]topology.GCMStateInfo
	WorkloadMechanism string
	NoiseMechanism    string
	Overheads         []topology.GCMNetworkOverheadInfo
}

func (s *serviceGCMArgs) OverheadTable() string {
	entries := make([]topology.GCMNetworkOverheadInfo, 0, len(s.Overheads))
	for _, o := range s.Overheads {
		// fewer than two points is not a distribution to interpolate over
		if len(o.Quantiles) >= 2 {
			entries = append(entries, o)
		}
	}

	// sorted so regenerating from the same gcm.json produces the same file
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })

	var b strings.Builder
	b.WriteString("map[string][]float64{\n")
	for _, o := range entries {
		fmt.Fprintf(&b, "\t%q: {", o.Name)
		for i, q := range o.Quantiles {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%v", q)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}")
	return b.String()
}

func (s *serviceGCMArgs) GetMean(name string) (string, error) {
	if v, ok := s.ApiInfos[name]; ok {
		var val float64
		if v.Model == "normal" {
			val = v.Mean
		} else if v.Model == "linear_reg" {
			val = v.ErrMean
		}
		return fmt.Sprintf("%v", val), nil
	}
	return "", errors.New(fmt.Sprintf("Unknown api name: %s", name))
}

func (s *serviceGCMArgs) GetStd(name string) (string, error) {
	if v, ok := s.ApiInfos[name]; ok {
		var val float64
		if v.Model == "normal" {
			val = v.Stddev
		} else if v.Model == "linear_reg" {
			val = v.ErrStddev
		}
		return fmt.Sprintf("%v", val), nil
	}
	return "", errors.New(fmt.Sprintf("Unknown api name: %s", name))
}

func StateKey(apiName string, stateID string) string {
	return apiName + "::" + stateID
}

func (s *serviceGCMArgs) StateSamplerType(apiName string, stateID string) (string, error) {
	v, ok := s.StateInfos[StateKey(apiName, stateID)]
	if !ok || v.Model == "normal" {
		// A state with no observations, or one that is pure own work, samples
		// from its own durations rather than from anything its calls did.
		return "gcm.Noise", nil
	}
	return "*gcm.CausalSampler", nil
}

func (s *serviceGCMArgs) StateSamplerString(apiName string, stateID string) (string, error) {
	name := SanitizeStateFieldName(apiName, stateID)
	v, ok := s.StateInfos[StateKey(apiName, stateID)]
	margs := modelArgs{}
	margs.Name = name
	margs.NoiseMechanism = s.NoiseMechanism
	if !ok {
		// Nothing was observed for this state, so it costs nothing and sleeps
		// nothing. Emitted rather than skipped so the field is always assigned.
		margs.Quantiles = []float64{0}
		return executeTemplateToString("normalSampler", normal_model_template, &margs)
	}
	margs.Quantiles = v.Quantiles
	if v.Model == "normal" {
		margs.Mean = v.Mean
		margs.Std = v.Stddev
		return executeTemplateToString("normalSampler", normal_model_template, &margs)
	}
	margs.Mean = v.ErrMean
	margs.Std = v.ErrStddev
	margs.Intercept = v.Intercept
	margs.Predecessors = v.Predecessors
	if v.Model == "concurrent_max" {
		return executeTemplateToString("concurrentMaxSampler", concurrent_max_model_template, &margs)
	}
	return executeTemplateToString("linearRegSampler", lreg_model_template, &margs)
}

// SanitizeStateFieldName turns an api and state id into a Go identifier. A state
// id is a "||"-joined list of outcall ids, which cannot appear in a field name.
func SanitizeStateFieldName(apiName string, stateID string) string {
	var b strings.Builder
	b.WriteString(apiName)
	b.WriteString("_")
	for _, r := range stateID {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (s *serviceGCMArgs) SamplerType(name string) (string, error) {
	if v, ok := s.ApiInfos[name]; ok {
		if v.Model == "normal" {
			return "gcm.Noise", nil
		} else if v.Model == "linear_reg" || v.Model == "concurrent_max" {
			return "*gcm.CausalSampler", nil
		}
	}
	return "", errors.New(fmt.Sprintf("Unknown api name: %s", name))
}

type modelArgs struct {
	Name           string
	Mean           float64
	Std            float64
	Intercept      float64
	Predecessors   []topology.GCMPredecessorInfo
	NoiseMechanism string
	Quantiles      []float64
}

func (m *modelArgs) PredecessorString(model string) (string, error) {

	if model == "linear_reg" {
		var predecessors []string
		for _, p := range m.Predecessors {
			predecessors = append(predecessors, fmt.Sprintf("%v * baggage.Get(\"%s\")", p.Coefficient, p.Name))
		}
		return strings.Join(predecessors, "+"), nil
	} else if model == "concurrent_max" {
		var predecessors []string

		for _, p := range m.Predecessors {
			predecessors = append(
				predecessors,
				fmt.Sprintf(
					"%v * baggage.Get(\"%s\")",
					p.Coefficient,
					p.Name,
				),
			)
		}

		return fmt.Sprintf(
			"max(%s)",
			strings.Join(predecessors, ","),
		), nil
	} else {
		return "", errors.New(fmt.Sprintf("Unknown model: %s", model))
	}
}

func (s *serviceGCMArgs) GetSamplerString(name string) (string, error) {
	if v, ok := s.ApiInfos[name]; ok {
		if v.Model == "normal" {
			margs := modelArgs{}
			margs.Mean = v.Mean
			margs.Name = name
			margs.Std = v.Stddev
			margs.Quantiles = v.Quantiles
			margs.NoiseMechanism = s.NoiseMechanism
			return executeTemplateToString("normalSampler", normal_model_template, &margs)
		} else if v.Model == "linear_reg" {
			margs := modelArgs{}
			margs.Mean = v.ErrMean
			margs.Name = name
			margs.Std = v.ErrStddev
			margs.Intercept = v.Intercept
			margs.Predecessors = v.Predecessors
			margs.Quantiles = v.Quantiles
			margs.NoiseMechanism = s.NoiseMechanism
			return executeTemplateToString("linearRegSampler", lreg_model_template, &margs)
		} else if v.Model == "concurrent_max" {
			margs := modelArgs{}
			margs.Mean = v.ErrMean
			margs.Name = name
			margs.Std = v.ErrStddev
			margs.Intercept = v.Intercept
			margs.Predecessors = v.Predecessors
			margs.Quantiles = v.Quantiles
			margs.NoiseMechanism = s.NoiseMechanism
			return executeTemplateToString("concurrentMaxSampler", concurrent_max_model_template, &margs)
		}
	}
	return "", errors.New(fmt.Sprintf("Unknown api name: %s", name))
}

var pfaGCMServiceTemplate = ` // Blueprint: Workflow service generated by Palette plugin
package {{.Package}}

import (
	"context"
	"time"
	"github.com/blueprint-uservices/palette/runtime/gcm"
)

var {{.Name}}OverheadTable = {{.OverheadTable}}

type {{.IfaceName}} interface {
	{{range $_, $f := .Spec.APIConfigs -}}
	{{$f.Name}}(ctx context.Context, args []byte)([]byte, error)
	{{end}}
}

type {{.Name}} struct {
	{{range $d, $_ := .Spec.Dependencies -}}
	{{$d}} {{Title $d}}Interface
	{{end}}
	{{$A := . -}}
	{{range $_, $f := .Spec.APIConfigs -}}
	work_{{$f.Name}} {{$A.SamplerType $f.Name}}
	{{range $i, $o := $f.Outcalls -}}
	bernoulli_{{$f.Name}}_{{$i}} *gcm.BernoulliSampler
	{{end}}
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
	{{range $i, $o := $f.Outcalls -}}
	bernoulli_{{$f.Name}}_{{$i}}, err := gcm.NewBernoulliSampler(ctx, {{$o.Probability}}.0 / 100.0)
	if err != nil {
		return nil, err
	}
	handler.bernoulli_{{$f.Name}}_{{$i}} = bernoulli_{{$f.Name}}_{{$i}}
	{{end}}
	{{end}}
	return handler, nil
}

{{$receiver := .Name -}}
{{$mechanism := .WorkloadMechanism -}}
{{range $_, $f := .Spec.APIConfigs -}}
func (handler *{{$receiver}}) {{$f.Name -}} (ctx context.Context, args []byte) ([]byte, error) {
	api_start := time.Now()
	baggage, err := gcm.CopyBaggage(ctx)
	if err != nil {
		return []byte{}, err
	}
	{{range $i, $o := $f.Outcalls -}}
	choice_{{$i}} := handler.bernoulli_{{$f.Name}}_{{$i}}.Rand(ctx)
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
		baggage.Set(outcall_name_{{$i}} + "_call_latency", float64(duration) / 1e3{{if $o.InjectOverhead}} + gcm.SampleOverhead({{$receiver}}OverheadTable, outcall_name_{{$i}}){{end}})
	} else {
		baggage.Set(outcall_name_{{$i}} + "_called", 0)
		baggage.Set(outcall_name_{{$i}} + "_call_latency", 0)
	}
	{{end}}
	api_dur := time.Since(api_start).Nanoseconds()
	baggage.Set("exec", float64(api_dur) / 1e3)
	ctx = gcm.SetBaggage(ctx, baggage)
	sample_work := handler.work_{{$f.Name}}.Rand(ctx)
	{{- if eq $mechanism "mmul" }}
    gcm.DoWorkMMul(sample_work)
    {{- else if eq $mechanism "sleep" }}
    gcm.DoWorkSleep(sample_work)
    {{- end }}
	res := make([]byte, {{$f.ResultSize}})
	return res, nil
}
{{end}}

`

var normal_model_template = `
	mean_{{.Name}} := {{formatFloat .Mean}}
	std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}
	work_{{.Name}}, err := gcm.NewNoise(ctx, "{{.NoiseMechanism}}", mean_{{.Name}}, std_{{.Name}}, quantiles_{{.Name}})
	if err != nil {
		return nil, err
	}
`

var lreg_model_template = `
	noise_mean_{{.Name}} := {{formatFloat .Mean}}
	noise_std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}
	eqn_{{.Name}} := func(baggage *gcm.CausalBaggage) float64 {
		var val float64
		val = {{.PredecessorString "linear_reg"}}
		val += {{.Intercept}}
		// Subtract the currently observed latency
		return val - baggage.Get("exec")
	}
	work_{{.Name}}, err := gcm.NewCausalSampler(ctx, eqn_{{.Name}}, "{{.NoiseMechanism}}", noise_mean_{{.Name}}, noise_std_{{.Name}}, quantiles_{{.Name}})
	if err != nil {
		return nil, err
	}
`

var concurrent_max_model_template = `
	noise_mean_{{.Name}} := {{formatFloat .Mean}}
	noise_std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}
	eqn_{{.Name}} := func(baggage *gcm.CausalBaggage) float64 {
		var val float64
		val = {{.PredecessorString "concurrent_max"}}
		val += {{.Intercept}}
		// Subtract the currently observed latency
		return val - baggage.Get("exec")
	}
	work_{{.Name}}, err := gcm.NewCausalSampler(ctx, eqn_{{.Name}}, "{{.NoiseMechanism}}", noise_mean_{{.Name}}, noise_std_{{.Name}}, quantiles_{{.Name}})
	if err != nil {
		return nil, err
	}
`

package workflowgen

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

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
	sargs.Name = ExportedName(s.Name)
	sargs.IfaceName = ServiceIfaceName(s.Name)
	sargs.Package = g.PackageName
	sargs.ConstructorString = s.ConsString()
	filename := g.Outdir + "/" + ExportedName(s.Name) + ".go"
	api_infos := make(map[string]topology.GCMAPIInfo)
	for _, api_info := range info.APIs {
		api_infos[api_info.Name] = api_info
	}
	args := serviceGCMArgs{sargs, info, api_infos, workload_mechanism, noise_mechanism, overheads}
	return gogen.ExecuteTemplateToFile("PaletteWorkflowGenGCM", pfaGCMServiceTemplate, &args, filename)
}

type serviceGCMArgs struct {
	serviceArgs
	Info              *topology.GCMServiceInfo
	ApiInfos          map[string]topology.GCMAPIInfo
	WorkloadMechanism string
	NoiseMechanism    string
	Overheads         []topology.GCMNetworkOverheadInfo
}

// slowOverheadSuffix matches the runtime's (gcm.SampleOverheadIn): a callee's overhead in slow requests.
const slowOverheadSuffix = "__slow"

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
	table := func(name string, quantiles []float64) {
		fmt.Fprintf(&b, "\t%q: {", name)
		for i, q := range quantiles {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%v", q)
		}
		b.WriteString("},\n")
	}
	for _, o := range entries {
		table(o.Name, o.Quantiles)
		if len(o.SlowQuantiles) >= 2 {
			table(o.Name+slowOverheadSuffix, o.SlowQuantiles) // read by gcm.SampleOverheadIn in a slow request
		}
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
	LocalExec      topology.GCMLocalExecInfo
	Predecessors   []topology.GCMPredecessorInfo
	NoiseMechanism string
	Quantiles      []float64
	Model          string
	Base           []float64
	Terms          []topology.GCMQuantileTerm
}

// TermsString renders quantile terms as a []gcm.QuantileTerm literal, each
// API named by the id the chain carries for it.
func (m *modelArgs) TermsString(terms []topology.GCMQuantileTerm) string {
	var b strings.Builder
	b.WriteString("[]gcm.QuantileTerm{")
	for _, t := range terms {
		q := make([]string, len(t.Quantiles))
		for i, v := range t.Quantiles {
			q[i] = strconv.FormatFloat(v, 'g', -1, 64)
		}
		fmt.Fprintf(&b, "\n\t\t{ID: %d, Back: %d, Slow: %t, Quantiles: []float64{%s}}, // %s", apiID(t.API), t.Back, t.Slow, strings.Join(q, ", "), t.API)
	}
	b.WriteString("\n\t}")
	return b.String()
}

func (m *modelArgs) PredecessorString(model string) (string, error) {

	if model == "linear_reg" {
		var predecessors []string
		for _, p := range m.Predecessors {
			predecessors = append(predecessors, fmt.Sprintf("%v * baggage.Get(\"%s\")", p.Coefficient, p.Name))
		}
		return strings.Join(predecessors, "+"), nil
	} else if model == "concurrent_max" || model == "concurrent_share" {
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

// SpreadString is Σ calls - max(calls) of a concurrent_share state: how far
// its cost can sit above max(calls), which its noise is a share of.
func (m *modelArgs) SpreadString() string {
	var terms []string
	for _, p := range m.Predecessors {
		terms = append(terms, fmt.Sprintf("%v * baggage.Get(\"%s\")", p.Coefficient, p.Name))
	}
	return fmt.Sprintf("%s - max(%s)", strings.Join(terms, "+"), strings.Join(terms, ","))
}

func (m *modelArgs) LocalExecCoefficient(apiName string) (float64, error) {
	for _, p := range m.Predecessors {
		if p.Name == apiName+"_local_exec" {
			return p.Coefficient, nil
		}
	}

	return 0, nil
}

func (s *serviceGCMArgs) GetSamplerString(name string) (string, error) {
	if v, ok := s.ApiInfos[name]; ok {
		if v.Model == "normal" {
			margs := modelArgs{}
			margs.Mean = v.Mean
			margs.Name = name
			margs.Std = v.Stddev
			margs.Quantiles = v.Quantiles
			margs.Base = v.Base
			margs.Terms = v.Terms
			margs.NoiseMechanism = s.NoiseMechanism
			return executeTemplateToString("normalSampler", normal_model_template, &margs)
		} else if v.Model == "linear_reg" {
			margs := modelArgs{}
			margs.Mean = v.ErrMean
			margs.Name = name
			margs.Std = v.ErrStddev
			margs.Intercept = v.Intercept
			margs.LocalExec = v.LocalExec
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
			margs.LocalExec = v.LocalExec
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
	{{range $_, $d := .Spec.DepFields -}}
	{{$d.Name}} {{$d.Iface}}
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
    {{- else if eq $mechanism "mmul_noalloc" }}
    gcm.DoWorkMMulNoAlloc(sample_work)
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
    {{- if and .Terms (eq .NoiseMechanism "empirical")}}
	// The caller and grandparent change the whole distribution
	work_{{.Name}} = &gcm.ChainQuantiles{Base: {{formatFloatSlice .Base}}, Terms: {{.TermsString .Terms}}}
	{{- end}}
	if err != nil {
		return nil, err
	}
`

var lreg_model_template = `
	noise_mean_{{.Name}} := {{formatFloat .Mean}}
	noise_std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}

    local_exec_mean_{{.Name}} := {{formatFloat .LocalExec.Mean}}
	local_exec_std_{{.Name}} := {{formatFloat .LocalExec.Stddev}}
	local_exec_quantiles_{{.Name}} := {{formatFloatSlice .LocalExec.Quantiles}}

	eqn_{{.Name}} := func(baggage *gcm.CausalBaggage) float64 {
		var val float64
		val = {{.PredecessorString "linear_reg"}}
		val += {{.Intercept}}
		// Subtract the currently observed latency
		return val - baggage.Get("exec")
	}
	work_{{.Name}}, err := gcm.NewCausalSampler(ctx, eqn_{{.Name}}, "{{.NoiseMechanism}}", noise_mean_{{.Name}}, noise_std_{{.Name}}, quantiles_{{.Name}}, local_exec_mean_{{.Name}}, local_exec_std_{{.Name}}, local_exec_quantiles_{{.Name}}, {{.LocalExecCoefficient .Name}})
	if err != nil {
		return nil, err
	}
    
    {{- if and .LocalExec.Terms (eq .NoiseMechanism "empirical")}}
	// The caller and grandparent change the whole local-exec distribution
	work_{{.Name}}.LocalExec = &gcm.ChainQuantiles{Base: {{formatFloatSlice .LocalExec.Base}}, Terms: {{.TermsString .LocalExec.Terms}}}
	{{- end}}
`

var concurrent_max_model_template = `
	noise_mean_{{.Name}} := {{formatFloat .Mean}}
	noise_std_{{.Name}} := {{formatFloat .Std}}
	quantiles_{{.Name}} := {{formatFloatSlice .Quantiles}}

    local_exec_mean_{{.Name}} := {{formatFloat .LocalExec.Mean}}
	local_exec_std_{{.Name}} := {{formatFloat .LocalExec.Stddev}}
	local_exec_quantiles_{{.Name}} := {{formatFloatSlice .LocalExec.Quantiles}}    

	eqn_{{.Name}} := func(baggage *gcm.CausalBaggage) float64 {
		var val float64
		val = {{.PredecessorString "concurrent_max"}}
		val += {{.Intercept}}
		// Subtract the currently observed latency
		return val - baggage.Get("exec")
	}
	work_{{.Name}}, err := gcm.NewCausalSampler(ctx, eqn_{{.Name}}, "{{.NoiseMechanism}}", noise_mean_{{.Name}}, noise_std_{{.Name}}, quantiles_{{.Name}}, local_exec_mean_{{.Name}}, local_exec_std_{{.Name}}, local_exec_quantiles_{{.Name}}, {{.LocalExecCoefficient .Name}})
	if err != nil {
		return nil, err
	}
    {{- if and .LocalExec.Terms (eq .NoiseMechanism "empirical")}}
	// The caller and grandparent change the whole local-exec distribution
	work_{{.Name}}.LocalExec = &gcm.ChainQuantiles{Base: {{formatFloatSlice .LocalExec.Base}}, Terms: {{.TermsString .LocalExec.Terms}}}
	{{- end}}
`

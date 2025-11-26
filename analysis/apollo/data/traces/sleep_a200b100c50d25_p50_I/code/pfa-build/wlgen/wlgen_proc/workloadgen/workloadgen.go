// Workload generator generated for Blueprint using the Cerulean plugin
package workloadgen

import (
	"workflow"
	"context"
	"time"
	"flag"
	"math/rand"
	"github.com/blueprint-uservices/blueprint/runtime/core/workload"
)

// Workload specific flags
var outfile = flag.String("outfile", "stats.csv", "Outfile where individual request information will be stored")
var duration = flag.String("duration", "1m", "Duration for which the workload should be run")
var tput = flag.Int64("tput", 1000, "Desired throughput")
// API specific flags
var flag_ServiceAServer_Multiple_Conc_Downstream = flag.Int("ServiceAServer_Multiple_Conc_Downstream", 0, "Proportion for ServiceAServer_Multiple_Conc_Downstream")
var flag_ServiceAServer_Multiple_MuEx_Downstream = flag.Int("ServiceAServer_Multiple_MuEx_Downstream", 0, "Proportion for ServiceAServer_Multiple_MuEx_Downstream")
var flag_ServiceAServer_Multiple_Serial_Downstream = flag.Int("ServiceAServer_Multiple_Serial_Downstream", 0, "Proportion for ServiceAServer_Multiple_Serial_Downstream")
var flag_ServiceAServer_Single_Downstream = flag.Int("ServiceAServer_Single_Downstream", 0, "Proportion for ServiceAServer_Single_Downstream")
var flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream = flag.Int("ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream", 0, "Proportion for ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream")
var flag_ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream = flag.Int("ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream", 0, "Proportion for ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream")
var flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream = flag.Int("ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream", 0, "Proportion for ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream")
var flag_ServiceaInterfaceServer_ServiceAServer_Single_Downstream = flag.Int("ServiceaInterfaceServer_ServiceAServer_Single_Downstream", 0, "Proportion for ServiceaInterfaceServer_ServiceAServer_Single_Downstream")
var flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream = flag.Int("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream", 0, "Proportion for ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream")
var flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream = flag.Int("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream", 0, "Proportion for ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream")
var flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream = flag.Int("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream", 0, "Proportion for ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream")
var flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream = flag.Int("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream", 0, "Proportion for ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream")


func GenData(length int) []byte {
	res := make([]byte, length)
	rand.Read(res)
	return res
}

type WorkloadProcess interface {
	ImplementsRunWorkload(ctx context.Context) error
}

type workloadImpl struct {
	WorkloadProcess

	frontend workflow.ServiceaInterface
}

func NewWlgen(ctx context.Context, frontend workflow.ServiceaInterface) (WorkloadProcess, error){
	w := &workloadImpl{frontend: frontend}
	return w, nil	
}

type FnType func() error

func statWrapper(fn FnType) workload.Stat {
	start := time.Now()
	err := fn()
	duration := time.Since(start)
	s := workload.Stat{}
	s.Start = start.UnixNano()
	s.Duration = duration.Nanoseconds()
	s.IsError = (err != nil)
	return s
}



func (w *workloadImpl) RunServiceAServer_Multiple_Conc_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceAServer_Multiple_Conc_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceAServer_Multiple_MuEx_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceAServer_Multiple_MuEx_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceAServer_Multiple_Serial_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceAServer_Multiple_Serial_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceAServer_Single_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceAServer_Single_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterfaceServer_ServiceAServer_Single_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterfaceServer_ServiceAServer_Single_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream(ctx, data)

		return err
	})
}

func (w *workloadImpl) RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream(ctx context.Context) workload.Stat {
	data := GenData(64)
	return statWrapper(func() error {
		_, err := w.frontend.ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream(ctx, data)

		return err
	})
}


func (w *workloadImpl) Run(ctx context.Context) error {
	wrk := workload.NewWorkload()
	// Configure the workload with the client side generators for the various APIs and their respective proportions
	
	if *flag_ServiceAServer_Multiple_Conc_Downstream != 0 {
		wrk.AddAPI("ServiceAServer_Multiple_Conc_Downstream", w.RunServiceAServer_Multiple_Conc_Downstream, *flag_ServiceAServer_Multiple_Conc_Downstream)
	}
	
	if *flag_ServiceAServer_Multiple_MuEx_Downstream != 0 {
		wrk.AddAPI("ServiceAServer_Multiple_MuEx_Downstream", w.RunServiceAServer_Multiple_MuEx_Downstream, *flag_ServiceAServer_Multiple_MuEx_Downstream)
	}
	
	if *flag_ServiceAServer_Multiple_Serial_Downstream != 0 {
		wrk.AddAPI("ServiceAServer_Multiple_Serial_Downstream", w.RunServiceAServer_Multiple_Serial_Downstream, *flag_ServiceAServer_Multiple_Serial_Downstream)
	}
	
	if *flag_ServiceAServer_Single_Downstream != 0 {
		wrk.AddAPI("ServiceAServer_Single_Downstream", w.RunServiceAServer_Single_Downstream, *flag_ServiceAServer_Single_Downstream)
	}
	
	if *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream != 0 {
		wrk.AddAPI("ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream", w.RunServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream, *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Conc_Downstream)
	}
	
	if *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream != 0 {
		wrk.AddAPI("ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream", w.RunServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream, *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream)
	}
	
	if *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream != 0 {
		wrk.AddAPI("ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream", w.RunServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream, *flag_ServiceaInterfaceServer_ServiceAServer_Multiple_Serial_Downstream)
	}
	
	if *flag_ServiceaInterfaceServer_ServiceAServer_Single_Downstream != 0 {
		wrk.AddAPI("ServiceaInterfaceServer_ServiceAServer_Single_Downstream", w.RunServiceaInterfaceServer_ServiceAServer_Single_Downstream, *flag_ServiceaInterfaceServer_ServiceAServer_Single_Downstream)
	}
	
	if *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream != 0 {
		wrk.AddAPI("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream", w.RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream, *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Conc_Downstream)
	}
	
	if *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream != 0 {
		wrk.AddAPI("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream", w.RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream, *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_MuEx_Downstream)
	}
	
	if *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream != 0 {
		wrk.AddAPI("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream", w.RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream, *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Multiple_Serial_Downstream)
	}
	
	if *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream != 0 {
		wrk.AddAPI("ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream", w.RunServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream, *flag_ServiceaInterface_GCMServerWrapperInterfaceServer_ServiceAServer_Single_Downstream)
	}
	
	// Initialize the engine
	engine, err := workload.NewEngine(*outfile, *tput, *duration, wrk)
	if err != nil {
		return err
	}
	// Run the workload
	engine.RunOpenLoop(ctx)
	// Print statistics from the workload
	return engine.PrintStats()
}

func (w * workloadImpl) ImplementsRunWorkload(ctx context.Context) error {
    return nil
}

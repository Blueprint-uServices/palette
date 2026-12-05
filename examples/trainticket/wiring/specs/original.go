package specs

import (
	"fmt"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/examples/trainticket/cmplx_workload/workloadgen"
	"github.com/blueprint-uservices/blueprint/examples/trainticket/workflow/trainticket"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/blueprint/plugins/goproc"
	"github.com/blueprint-uservices/blueprint/plugins/grpc"
	"github.com/blueprint-uservices/blueprint/plugins/http"
	"github.com/blueprint-uservices/blueprint/plugins/jaeger"
	"github.com/blueprint-uservices/blueprint/plugins/linuxcontainer"
	"github.com/blueprint-uservices/blueprint/plugins/mongodb"
	"github.com/blueprint-uservices/blueprint/plugins/opentelemetry"
	"github.com/blueprint-uservices/blueprint/plugins/rabbitmq"
	"github.com/blueprint-uservices/blueprint/plugins/workflow"
	"github.com/blueprint-uservices/blueprint/plugins/workload"
)

// Wiring spec for the original configuration of TrainTicket (the services the dashboard reaches).
// Each service is deployed in its own container and services talk over GRPC.
// The dashboard is the HTTP frontend. All services export spans to a central Jaeger collector.
var Original = cmdbuilder.SpecOption{
	Name:        "original",
	Description: "Deploys the original configuration of TrainTicket, instrumented with opentelemetry.",
	Build:       makeOriginalSpec,
}

func makeOriginalSpec(spec wiring.WiringSpec) ([]string, error) {
	var cntrs []string
	trace_collector := jaeger.Collector(spec, "jaeger")

	deploy := func(service string) string {
		ctr := applyDefaults(spec, service, trace_collector)
		cntrs = append(cntrs, ctr)
		return service
	}

	user_service := deploy(workflow.Service[trainticket.UserService](spec, "user_service", mongodb.Container(spec, "user_db")))
	contacts_service := deploy(workflow.Service[trainticket.ContactsService](spec, "contacts_service", mongodb.Container(spec, "contacts_db")))
	price_service := deploy(workflow.Service[trainticket.PriceService](spec, "price_service", mongodb.Container(spec, "price_db")))
	station_service := deploy(workflow.Service[trainticket.StationService](spec, "station_service", mongodb.Container(spec, "station_db")))
	assurance_service := deploy(workflow.Service[trainticket.AssuranceService](spec, "assurance_service", mongodb.Container(spec, "assurance_db")))
	config_service := deploy(workflow.Service[trainticket.ConfigService](spec, "config_service", mongodb.Container(spec, "config_db")))
	consignprice_service := deploy(workflow.Service[trainticket.ConsignPriceService](spec, "consignprice_service", mongodb.Container(spec, "consignprice_db")))
	trainfood_service := deploy(workflow.Service[trainticket.TrainFoodService](spec, "trainfood_service", mongodb.Container(spec, "trainfood_db")))
	train_service := deploy(workflow.Service[trainticket.TrainService](spec, "train_service", mongodb.Container(spec, "train_db")))
	route_service := deploy(workflow.Service[trainticket.RouteService](spec, "route_service", mongodb.Container(spec, "route_db")))
	stationfood_service := deploy(workflow.Service[trainticket.StationFoodService](spec, "stationfood_service", mongodb.Container(spec, "stationfood_db")))

	delivery_queue := rabbitmq.Container(spec, "delivery_queue", "delivery_queue")
	delivery_service := deploy(workflow.Service[trainticket.DeliveryService](spec, "delivery_service", delivery_queue, mongodb.Container(spec, "delivery_db")))
	payment_service := deploy(workflow.Service[trainticket.PaymentService](spec, "payment_service", mongodb.Container(spec, "payment_db"), mongodb.Container(spec, "money_db")))
	consign_service := deploy(workflow.Service[trainticket.ConsignService](spec, "consign_service", consignprice_service, mongodb.Container(spec, "consign_db")))
	order_service := deploy(workflow.Service[trainticket.OrderService](spec, "order_service", mongodb.Container(spec, "order_db")))
	seat_service := deploy(workflow.Service[trainticket.SeatService](spec, "seat_service", order_service, config_service))
	// travel_service is defined below; food_service refers to it by its client name
	food_service := deploy(workflow.Service[trainticket.FoodService](spec, "food_service", mongodb.Container(spec, "food_db"), delivery_queue, trainfood_service, "travel_service.client", stationfood_service))
	inside_payment_service := deploy(workflow.Service[trainticket.InsidePaymentService](spec, "inside_payment_service", mongodb.Container(spec, "inside_payment_db"), payment_service, order_service))
	execute_service := deploy(workflow.Service[trainticket.ExecuteService](spec, "execute_service", order_service))
	basic_service := deploy(workflow.Service[trainticket.BasicService](spec, "basic_service", station_service, train_service, route_service, price_service))
	travel_service := deploy(workflow.Service[trainticket.TravelService](spec, "travel_service", basic_service, seat_service, route_service, train_service, mongodb.Container(spec, "travel_db")))

	email_queue := rabbitmq.Container(spec, "email_queue", "email_queue")
	preserve_service := deploy(workflow.Service[trainticket.PreserveService](spec, "preserve_service",
		assurance_service, basic_service, consign_service, contacts_service, food_service, order_service,
		seat_service, station_service, travel_service, user_service, email_queue))
	cancel_service := deploy(workflow.Service[trainticket.CancelService](spec, "cancel_service", order_service, user_service, inside_payment_service, email_queue))
	rebook_service := deploy(workflow.Service[trainticket.RebookService](spec, "rebook_service", seat_service, travel_service, order_service, train_service, route_service, inside_payment_service))

	dashboard := workflow.Service[trainticket.Dashboard](spec, "dashboard",
		basic_service, config_service, contacts_service, payment_service, preserve_service, execute_service, cancel_service, rebook_service, price_service,
		assurance_service, order_service, food_service, consign_service, delivery_service)
	cntrs = append(cntrs, applyHTTPDefaults(spec, dashboard, trace_collector))

	wlgen := workload.Generator[workloadgen.ComplexWorkload](spec, "wlgen", dashboard)
	cntrs = append(cntrs, wlgen)

	return cntrs, nil
}

func applyDefaults(spec wiring.WiringSpec, serviceName string, collectorName string) string {
	procName := fmt.Sprintf("%s_process", serviceName)
	ctrName := fmt.Sprintf("%s_container", serviceName)
	opentelemetry.Instrument(spec, serviceName, collectorName)
	grpc.Deploy(spec, serviceName)
	goproc.CreateProcess(spec, procName, serviceName)
	return linuxcontainer.CreateContainer(spec, ctrName, procName)
}

// applyHTTPDefaults is used for the dashboard, whose only caller is the workload generator.
// InstrumentWithoutClientSpans keeps the dashboard's server span but no client span for that call,
// so the workload generator never shows up in the collected traces.
func applyHTTPDefaults(spec wiring.WiringSpec, serviceName string, collectorName string) string {
	procName := fmt.Sprintf("%s_process", serviceName)
	ctrName := fmt.Sprintf("%s_container", serviceName)
	opentelemetry.InstrumentWithoutClientSpans(spec, serviceName, collectorName)
	http.Deploy(spec, serviceName)
	goproc.CreateProcess(spec, procName, serviceName)
	return linuxcontainer.CreateContainer(spec, ctrName, procName)
}

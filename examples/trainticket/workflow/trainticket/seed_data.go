package trainticket

import (
	"context"
	"strconv"

	"github.com/blueprint-uservices/blueprint/runtime/core/backend"
)

// Data the services seed their databases with when they start. The workload generator
// (cmplx_workload/workloadgen/datagen.go) builds its requests from the same layout.
//
//	Route i (i < NUM_ROUTES) stops at Station_i ... Station_{i+ROUTE_LEN-1}, 100 km apart.
//	Trip i runs on route i; its ID starts with TRIP_PREFIXES[i%5] (G and D trips look up sold tickets).
//	User i has UserID user_i and one contact, contact_i.
const (
	NUM_ROUTES = 10
	ROUTE_LEN  = 5
	NUM_USERS  = 500
)

const TRIP_PREFIXES = "GDZTK"

var trainTypeOfPrefix = map[byte]TrainType{
	'G': {ID: "train_G", Name: "GaoTieOne", EconomyClass: 100000, ComfortClass: 100000, AvgSpeed: 250},
	'D': {ID: "train_D", Name: "DongCheOne", EconomyClass: 100000, ComfortClass: 100000, AvgSpeed: 200},
	'Z': {ID: "train_Z", Name: "ZhiDa", EconomyClass: 100000, ComfortClass: 100000, AvgSpeed: 120},
	'T': {ID: "train_T", Name: "TeKuai", EconomyClass: 100000, ComfortClass: 100000, AvgSpeed: 120},
	'K': {ID: "train_K", Name: "KuaiSu", EconomyClass: 100000, ComfortClass: 100000, AvgSpeed: 100},
}

func seedStationName(i int) string { return "Station_" + strconv.Itoa(i) }
func seedRouteID(i int) string     { return "route_" + strconv.Itoa(i) }
func seedTripID(i int) string {
	return string(TRIP_PREFIXES[i%len(TRIP_PREFIXES)]) + strconv.Itoa(1000+i)
}
func seedTrainType(i int) TrainType { return trainTypeOfPrefix[TRIP_PREFIXES[i%len(TRIP_PREFIXES)]] }

func initStationDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "station_db", "station")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_ROUTES+ROUTE_LEN-1; i++ {
		err = c.InsertOne(ctx, Station{ID: "station_" + strconv.Itoa(i), Name: seedStationName(i), StayTime: 5})
		if err != nil {
			return err
		}
	}
	return nil
}

func initTrainDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "train_db", "train")
	if err != nil {
		return err
	}
	for i := 0; i < len(TRIP_PREFIXES); i++ {
		err = c.InsertOne(ctx, trainTypeOfPrefix[TRIP_PREFIXES[i]])
		if err != nil {
			return err
		}
	}
	return nil
}

func initRouteDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "route_db", "route")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_ROUTES; i++ {
		var stations []string
		var distances []int64
		for j := 0; j < ROUTE_LEN; j++ {
			stations = append(stations, seedStationName(i+j))
			distances = append(distances, int64(100*j))
		}
		route := Route{ID: seedRouteID(i), Stations: stations, Distances: distances, StartStation: stations[0], EndStation: stations[ROUTE_LEN-1]}
		err = c.InsertOne(ctx, route)
		if err != nil {
			return err
		}
	}
	return nil
}

func initPriceDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "price_db", "price_config")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_ROUTES; i++ {
		pc := PriceConfig{ID: "price_" + strconv.Itoa(i), TrainType: seedTrainType(i).Name, RouteID: seedRouteID(i), BasicPriceRate: 0.38, FirstClassPriceRate: 1.0}
		err = c.InsertOne(ctx, pc)
		if err != nil {
			return err
		}
	}
	return nil
}

func initTravelDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "travel_db", "trip")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_ROUTES; i++ {
		trip := Trip{
			ID:                  "trip_" + strconv.Itoa(i),
			TripID:              seedTripID(i),
			TrainTypeName:       seedTrainType(i).Name,
			RouteID:             seedRouteID(i),
			StartStationName:    seedStationName(i),
			TerminalStationName: seedStationName(i + ROUTE_LEN - 1),
			StartTime:           "2013-05-04 09:00:00",
			EndTime:             "2013-05-04 15:00:00",
		}
		err = c.InsertOne(ctx, trip)
		if err != nil {
			return err
		}
	}
	return nil
}

func initConfigDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "config_db", "config")
	if err != nil {
		return err
	}
	return c.InsertOne(ctx, Config{Name: "DirectTicketAllocationProportion", Value: "0.5", Description: "Allocation Proportion Of The Direct Ticket - From Start To End"})
}

func initUserDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "user_db", "user")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_USERS; i++ {
		suffix := strconv.Itoa(i)
		user := User{UserID: "user_" + suffix, Username: "user_" + suffix, Password: "password_" + suffix, Gender: 1, DocumentType: 1, DocumentNum: "doc_" + suffix, Email: "user_" + suffix + "@trainticket.com"}
		err = c.InsertOne(ctx, user)
		if err != nil {
			return err
		}
	}
	return nil
}

func initContactsDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "contacts_db", "contacts")
	if err != nil {
		return err
	}
	for i := 0; i < NUM_USERS; i++ {
		suffix := strconv.Itoa(i)
		contact := Contact{ID: "contact_" + suffix, AccountID: "user_" + suffix, Name: "Contact_" + suffix, DocumentType: 1, DocumentNumber: "doc_" + suffix, PhoneNumber: "1000" + suffix}
		err = c.InsertOne(ctx, contact)
		if err != nil {
			return err
		}
	}
	return nil
}

func initConsignPriceDB(ctx context.Context, db backend.NoSQLDatabase) error {
	c, err := db.GetCollection(ctx, "consignprice_db", "consign")
	if err != nil {
		return err
	}
	return c.InsertOne(ctx, ConsignPrice{ID: "consign_price_0", Index: 0, InitialWeight: 1, InitialPrice: 8, WithinPrice: 2, BeyondPrice: 4})
}

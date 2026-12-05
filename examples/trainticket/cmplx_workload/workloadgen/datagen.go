package workloadgen

import (
	"strconv"
	"time"

	"github.com/blueprint-uservices/blueprint/examples/trainticket/workflow/trainticket"
	"golang.org/x/exp/rand"
)

// Requests use only the data the services seed (workflow/trainticket/seed_data.go):
// a seeded trip, two of its route's stations in travel order, a seeded user and contact,
// and a travel date in the next 30 days. Each optional branch is taken by half the requests.
func GenPreserveTicketConfirm() trainticket.OrderTicketsInfo {
	trip := rand.Intn(trainticket.NUM_ROUTES)
	from := rand.Intn(trainticket.ROUTE_LEN - 1)
	to := from + 1 + rand.Intn(trainticket.ROUTE_LEN-1-from)
	user := strconv.Itoa(rand.Intn(trainticket.NUM_USERS))
	date := time.Now().AddDate(0, 0, 1+rand.Intn(30)).Format("2006-01-02") + " 00:00:00"

	oti := trainticket.OrderTicketsInfo{
		AccountID:  "user_" + user,
		ContactsID: "contact_" + user,
		TripID:     string(trainticket.TRIP_PREFIXES[trip%len(trainticket.TRIP_PREFIXES)]) + strconv.Itoa(1000+trip),
		SeatType:   1 + rand.Intn(2),
		Date:       date,
		From:       "Station_" + strconv.Itoa(trip+from),
		To:         "Station_" + strconv.Itoa(trip+to),
	}
	if rand.Intn(2) == 0 {
		oti.Assurance = 1
	}
	if rand.Intn(2) == 0 {
		oti.FoodType = 1 + rand.Intn(2)
		oti.FoodName = "Bone Soup"
		oti.FoodPrice = 2.5
		if oti.FoodType == 2 {
			oti.StationName = oti.From
			oti.StoreName = "Store_" + oti.From
		}
	}
	if rand.Intn(2) == 0 {
		oti.HandleDate = date
		oti.ConsigneeName = "Consignee_" + user
		oti.ConsigneePhone = "1000" + user
		oti.ConsigneeWeight = 1 + 9*rand.Float64()
		oti.IsWithin = rand.Intn(2) == 0
	}
	return oti
}

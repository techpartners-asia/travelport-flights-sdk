package tickets_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelporttest"
	"github.com/techpartners-asia/travelport-flights-sdk/tickets"
)

const number = "0019905446534"

func TestGetReadsCouponsAndPrice(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodGet, "/tickets/"+number, "testdata/ticket.json")

	tk, err := tickets.NewService(srv.Client()).Get(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Locator != "DVZ11L" || tk.PassengerName != "TESTFIRST TESTLAST" || tk.Total.String() != "872.80 AUD" || tk.IssuedOn.IsZero() {
		t.Errorf("ticket = %+v", tk)
	}
	if !tk.Open() || len(tk.Coupons) != 1 || tk.Coupons[0].Flight != "AA2833" || tk.Coupons[0].From != "ORD" {
		t.Errorf("coupons = %+v", tk.Coupons)
	}
}

func TestVoidSendsTheUpdate(t *testing.T) {
	srv := travelporttest.New(t)
	srv.Handle(http.MethodPut, "/updatestatus/"+number, travelporttest.Reply{Status: http.StatusOK, Body: `{}`})
	if err := tickets.NewService(srv.Client()).Void(context.Background(), number); err != nil {
		t.Fatal(err)
	}
	if got := srv.Calls()[0].Body; got != `{"TicketQueryUpdateTicket":{}}` {
		t.Errorf("void body = %s", got)
	}
	if err := tickets.NewService(srv.Client()).Void(context.Background(), "12"); !errors.Is(err, apierr.ErrValidation) {
		t.Errorf("short number err = %v", err)
	}
}

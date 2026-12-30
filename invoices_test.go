package main

import (
	"testing"
	"time"
)

func TestInvoices(t *testing.T) {
	found, err := parseInvoices([]byte(`{"data":[{"sessionId":7,"siteLocationName":"Springfield, OR","chargeStartDateTime":"2026-03-02T10:15:00-08:00","chargeStopDateTime":"2026-03-02T10:36:00-08:00",
		"fees":[{"feeType":"CHARGING","currencyCode":"USD","usageBase":29.25,"totalDue":14.34,"uom":"kwh"},{"feeType":"CONGESTION","currencyCode":"USD","usageBase":3,"totalDue":1.5,"uom":"min"}],"invoices":[{"fileName":"INV0001_EN-US.pdf","contentId":"a1b2c3d4","invoiceType":"IMMEDIATE"}]}]}`))
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	inv := found[0]
	if inv.ID != 7 || inv.Cost != 15.84 || inv.KWh != 29.25 || inv.Currency != "USD" || inv.Site != "Springfield, OR" || inv.ContentID != "a1b2c3d4" || inv.File != "INV0001_EN-US.pdf" {
		t.Errorf("invoice: %+v", inv)
	}
	f := func(v float64) *float64 { return &v }
	end := inv.Stop.Add(2 * time.Minute)
	later := inv.Start.Add(48 * time.Hour)
	sessions := []Charge{
		{Start: inv.Start.Add(-3 * time.Minute), End: &end, Cost: f(13)},
		{Start: later, Cost: f(4)},
	}
	bill(sessions, found)
	if *sessions[0].Cost != 15.84 || !sessions[0].Billed {
		t.Errorf("the billed session: %v %v", *sessions[0].Cost, sessions[0].Billed)
	}
	if *sessions[1].Cost != 4 || sessions[1].Billed {
		t.Errorf("a session Tesla did not bill keeps its estimate: %v", *sessions[1].Cost)
	}
}

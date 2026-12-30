package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// invoice is one paid charging session as Tesla billed it.
type invoice struct {
	ID       int64     `json:"-"`
	Start    time.Time `json:"start"`
	Stop     time.Time `json:"-"`
	Site     string    `json:"site"`
	KWh      float64   `json:"kwh"`
	Cost     float64   `json:"cost"`
	Currency string    `json:"-"`
	// ContentID is Tesla's id for the invoice's PDF, and File the name it
	// gives it. Both are empty when Tesla issued none.
	ContentID string `json:"id"`
	File      string `json:"-"`
}

// parseInvoices reads a page of Tesla's charging history. A session's cost
// is everything due for it: the energy, and any idle or congestion fee.
func parseInvoices(raw []byte) ([]invoice, error) {
	var page struct {
		Data []struct {
			ID    int64     `json:"sessionId"`
			Site  string    `json:"siteLocationName"`
			Start time.Time `json:"chargeStartDateTime"`
			Stop  time.Time `json:"chargeStopDateTime"`
			Fees  []struct {
				Type     string  `json:"feeType"`
				Currency string  `json:"currencyCode"`
				Due      float64 `json:"totalDue"`
				Usage    float64 `json:"usageBase"`
				Unit     string  `json:"uom"`
			} `json:"fees"`
			Invoices []struct {
				File      string `json:"fileName"`
				ContentID string `json:"contentId"`
			} `json:"invoices"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	var out []invoice
	for _, d := range page.Data {
		inv := invoice{ID: d.ID, Start: d.Start, Stop: d.Stop, Site: d.Site}
		if len(d.Invoices) > 0 {
			inv.ContentID, inv.File = d.Invoices[0].ContentID, d.Invoices[0].File
		}
		for _, f := range d.Fees {
			inv.Cost += f.Due
			if f.Type == "CHARGING" && f.Unit == "kwh" {
				inv.KWh += f.Usage
			}
			if f.Currency != "" {
				inv.Currency = f.Currency
			}
		}
		if inv.ID != 0 && !inv.Start.IsZero() {
			out = append(out, inv)
		}
	}
	return out, nil
}

const (
	// Invoices change only when the car has charged somewhere paid.
	invoiceEvery = 6 * time.Hour
	// One page from the sender. A shorter page is the last.
	invoicePage = 25
	// The car's own clock and Tesla's billing differ by a minute or two.
	invoiceSlack = 15 * time.Minute
)

// pullInvoices asks the sender for Tesla's charging history, newest first,
// and keeps what is new. It stops at the first page that holds nothing new.
// A PDF Tesla issues after the charge was first recorded counts as new.
func (a *api) pullInvoices(ctx context.Context) {
	if a.sender == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// ponytail: at most 20 pages a pull, 500 sessions. A longer history
	// fills in over later pulls only if nothing new has been billed since.
	for page := 1; page <= 20; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.sender+"/invoices?page="+strconv.Itoa(page), nil)
		if err != nil {
			return
		}
		req.Header.Set("X-Vin", a.vin)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			slog.Error("invoices", "err", err)
			return
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			// A login without the charging scope is refused here; the
			// estimated prices stay in use.
			slog.Warn("invoices refused", "status", res.StatusCode)
			return
		}
		found, err := parseInvoices(raw)
		if err != nil {
			slog.Error("invoices", "err", err)
			return
		}
		added := int64(0)
		for _, inv := range found {
			tag, err := a.pool.Exec(ctx, `INSERT INTO invoices (id, vin, start, stop, site, kwh, cost, currency, content_id, file_name) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
				ON CONFLICT (id) DO UPDATE SET content_id = EXCLUDED.content_id, file_name = EXCLUDED.file_name WHERE invoices.content_id = '' AND EXCLUDED.content_id <> ''`,
				inv.ID, a.vin, inv.Start, inv.Stop, inv.Site, inv.KWh, inv.Cost, inv.Currency, inv.ContentID, inv.File)
			if err != nil {
				slog.Error("invoices", "err", err)
				return
			}
			added += tag.RowsAffected()
		}
		if added == 0 || len(found) < invoicePage {
			return
		}
	}
}

// invoices returns what Tesla billed between from and to, pulling the
// record again when the last pull is old.
func (a *api) invoices(ctx context.Context, from, to time.Time) []invoice {
	if last := a.invoicesAsked.Load(); time.Now().Unix()-last > int64(invoiceEvery.Seconds()) && a.invoicesAsked.CompareAndSwap(last, time.Now().Unix()) {
		a.pullInvoices(ctx)
	}
	rows, err := a.pool.Query(ctx, `SELECT id, start, stop, site, kwh, cost, currency, content_id, file_name FROM invoices WHERE vin = $1 AND stop >= $2 AND start <= $3 ORDER BY start`, a.vin, from.Add(-invoiceSlack), to.Add(invoiceSlack))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []invoice
	for rows.Next() {
		var inv invoice
		if rows.Scan(&inv.ID, &inv.Start, &inv.Stop, &inv.Site, &inv.KWh, &inv.Cost, &inv.Currency, &inv.ContentID, &inv.File) == nil {
			out = append(out, inv)
		}
	}
	return out
}

// bill puts Tesla's own figure on each session it billed, in place of the
// estimate: the invoice whose charge overlaps the session.
func bill(sessions []Charge, invoices []invoice) {
	for i := range sessions {
		s := &sessions[i]
		end := time.Now()
		if s.End != nil {
			end = *s.End
		}
		for _, inv := range invoices {
			if inv.Start.Before(end.Add(invoiceSlack)) && inv.Stop.After(s.Start.Add(-invoiceSlack)) {
				cost := inv.Cost
				s.Cost, s.Billed = &cost, true
				break
			}
		}
	}
}

package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The fixed search host can use the deployment proxy. Signed requests never do.
var searchClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: marketClient.CheckRedirect}

type DiscoverRequest struct {
	Query string `json:"query" required:"true" description:"Public Agentic Market keyword or service domain"`
}
type MarketEndpoint struct {
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	URL         string `json:"url,omitempty"`
	Method      string `json:"method,omitempty"`
	Description string `json:"description"`
	Price       string `json:"price,omitempty" description:"Indicative USDC price only; check the live quote"`
}
type DiscoverResponse struct {
	Results       []MarketEndpoint `json:"results"`
	TotalServices int              `json:"total_services"`
}

func (Server) Discover(ctx context.Context, in *DiscoverRequest, out *DiscoverResponse) error {
	if _, err := caller(ctx); err != nil {
		return err
	}
	q := strings.TrimSpace(in.Query)
	if q == "" || len(q) > 200 {
		return errors.New("enter up to 200 bytes of public search terms")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.agentic.market/v1/services/search?q="+url.QueryEscape(q), nil)
	if err != nil {
		return err
	}
	res, err := searchClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var page struct {
		Total    int
		Services []struct {
			Name, Domain, Description string
			Endpoints                 []struct {
				URL, Description, Method string
				Pricing                  struct{ Amount, Currency, Network, Scheme string }
			}
		}
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&page) != nil || page.Services == nil {
		return errors.New("Agentic Market search unavailable")
	}
	out.TotalServices = page.Total
	out.Results = []MarketEndpoint{}
	for _, svc := range page.Services {
		count := 0
		for _, e := range svc.Endpoints {
			p := e.Pricing
			if !strings.EqualFold(p.Currency, "USDC") || !strings.EqualFold(p.Network, "Base") || p.Scheme != "exact" || !strings.HasPrefix(e.URL, "https://") {
				continue
			}
			out.Results = append(out.Results, MarketEndpoint{Name: svc.Name, Domain: svc.Domain, URL: e.URL, Method: e.Method, Description: e.Description, Price: p.Amount})
			count++
			if count == 3 {
				break
			}
		}
		if len(svc.Endpoints) == 0 {
			out.Results = append(out.Results, MarketEndpoint{Name: svc.Name, Domain: svc.Domain, Description: svc.Description})
		}
	}
	return nil
}

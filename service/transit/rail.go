package transit

// Trains, from National Rail's Live Departure Boards.
//
// The other half of "what is due". TfL answers for London and the published
// timetable answers everywhere, and between them there was no live answer for a
// train outside the M25 — which is most trains.
//
// # Why this and not the Darwin feed
//
// Darwin's real-time feed is the same data upstream and is a Kafka consumer
// group: a firehose of every movement on the network, with offsets to manage
// and a connection to hold open, which you then have to store and index before
// it can answer a question. That is a different kind of program from this one.
// Everything in this repository is request in, response out — see "What a
// service is" in AGENTS.md — and a service that only works while a background
// consumer has been running is one that answers differently depending on how
// long the process has been up.
//
// LDBWS is the same information shaped as a question: which trains are leaving
// this station, now. It is SOAP, which is unfashionable and completely fine —
// encoding/xml reads it, there is nothing to keep running between calls, and a
// restart loses nothing.
//
// The trade is real and worth writing down: this cannot answer "where is
// 1A23 right now" across the whole network, because nothing here is watching the
// whole network. It answers about a station. That is what a departure board is.

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mu/internal/service"
	"mu/internal/settings"
)

// ldbEndpoint is the Live Departure Boards staff-free service.
const ldbEndpoint = "https://lite.realtime.nationalrail.co.uk/OpenLDBWS/ldb12.asmx"

// The public board now also has a JSON API through National Rail's Rail Data
// Marketplace. Both hosts are fixed, documented HTTPS rail-data providers.
const rdmDepartureEndpoint = "https://api1.raildata.org.uk/1010-live-departure-board-dep1_2/LDBWS/api/20220120/GetDepartureBoard"

var errRailAuth = errors.New("rail provider rejected credential")

// RailConfigured reports whether this instance can ask about trains.
func RailConfigured() bool { return settings.Get("LDBWS_TOKEN") != "" }

// train is one service on a board.
type train struct {
	When      string // scheduled time, "14:32"
	Expected  string // "On time", "14:38", "Cancelled"
	Platform  string
	Operator  string
	Where     string // destination for a departure, origin for an arrival
	Late      bool
	Cancelled bool
}

// ldbEnvelope is the SOAP response, read down to the fields a board shows.
//
// Named by the XML rather than by the wire namespaces, because encoding/xml
// matches on local names here and the namespace has been revised four times
// without the fields changing.
type ldbEnvelope struct {
	Body struct {
		Departures struct {
			Result *stationBoard `xml:"GetStationBoardResult"`
		} `xml:"GetDepartureBoardResponse"`
		Arrivals struct {
			Result *stationBoard `xml:"GetStationBoardResult"`
		} `xml:"GetArrivalBoardResponse"`
		Fault struct {
			Reason string `xml:"faultstring"`
		} `xml:"Fault"`
	} `xml:"Body"`
}

// stationBoard is one board, and it is one type on purpose: departures and
// arrivals come back in the same shape and were briefly written out twice,
// which is how the two copies had already drifted by a field before either was
// ever read.
type stationBoard struct {
	LocationName string   `xml:"locationName"`
	CRS          string   `xml:"crs"`
	NRCCMessages []string `xml:"nrccMessages>message"`
	Services     []struct {
		STD      string `xml:"std"`
		ETD      string `xml:"etd"`
		STA      string `xml:"sta"`
		ETA      string `xml:"eta"`
		Platform string `xml:"platform"`
		Operator string `xml:"operator"`
		Origin   []struct {
			Name string `xml:"locationName"`
		} `xml:"origin>location"`
		Destination []struct {
			Name string `xml:"locationName"`
		} `xml:"destination>location"`
	} `xml:"trainServices>service"`
}

// railBoard asks for departures or arrivals at a station.
//
// One function for both because the request differs by a word and the response
// differs by which time field is filled in — two nearly identical functions
// would drift, and the drift would be in the error handling nobody reads.
func railBoard(ctx context.Context, crs string, rows int, arrivals bool) (string, []train, []string, error) {
	crs = strings.ToUpper(strings.TrimSpace(crs))
	if len(crs) != 3 || strings.IndexFunc(crs, func(r rune) bool { return r < 'A' || r > 'Z' }) >= 0 {
		return "", nil, nil, service.Fail(http.StatusBadRequest, fmt.Sprintf("%q is not a station code — use three letters, like KGX for King's Cross or MAN for Manchester Piccadilly", crs))
	}
	token := strings.TrimSpace(settings.Get("LDBWS_TOKEN"))
	if token == "" {
		return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "National Rail is not configured — an admin can set LDBWS_TOKEN under Transit in Settings")
	}
	if rows <= 0 || rows > 20 {
		rows = 10
	}
	// Share a single deadline between the two providers, and never follow a
	// redirect carrying the rail credential.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return railBoardProviders(ctx, client, ldbEndpoint, rdmDepartureEndpoint, token, crs, rows, arrivals, strings.ToLower(strings.TrimSpace(settings.Get("LDBWS_PROVIDER"))))
}

// railBoardProviders keeps working legacy boards unchanged. In auto mode,
// only an explicit authentication rejection can trigger a second, read-only
// departure request with the configured rail token to the Marketplace.
// Arrivals use their existing SOAP path; Marketplace arrival boards are a
// separate subscription, not necessarily covered by a departure consumer key.
func railBoardProviders(ctx context.Context, client *http.Client, soapURL, rdmURL, token, crs string, rows int, arrivals bool, provider string) (string, []train, []string, error) {
	if provider != "" && provider != "auto" && provider != "soap" && provider != "rdm" {
		return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "Set LDBWS_PROVIDER to auto, soap or rdm under Transit in Settings")
	}
	if provider == "rdm" && arrivals {
		return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "Rail Data Marketplace arrivals require a separate Live Arrival Board subscription; the rdm provider currently supports departures")
	}
	if provider != "rdm" {
		name, trains, notices, err := requestRailBoard(ctx, client, soapURL, token, crs, rows, arrivals)
		if !errors.Is(err, errRailAuth) {
			return name, trains, notices, err
		}
		if arrivals || provider == "soap" {
			return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "National Rail SOAP rejected LDBWS_TOKEN — check the legacy token and subscription under Transit in Settings")
		}
	}
	name, trains, notices, err := requestRDMDepartureBoard(ctx, client, rdmURL, token, crs, rows)
	if errors.Is(err, errRailAuth) {
		if provider == "rdm" {
			return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "Rail Data Marketplace rejected LDBWS_TOKEN — use the Live Departure Board consumer key (not the consumer secret)")
		}
		return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "Both National Rail SOAP and Rail Data Marketplace rejected LDBWS_TOKEN — check your Live Departure Board subscription and consumer key")
	}
	return name, trains, notices, err
}

// requestRailBoard uses the endpoint and request namespace from the same
// 2021-11-01 WSDL. The SOAPAction retains the 2012-01-13 URI in that WSDL.
func requestRailBoard(ctx context.Context, client *http.Client, endpoint, token, crs string, rows int, arrivals bool) (string, []train, []string, error) {
	op := "GetDepartureBoard"
	if arrivals {
		op = "GetArrivalBoard"
	}
	var escaped strings.Builder
	if err := xml.EscapeText(&escaped, []byte(token)); err != nil {
		return "", nil, nil, service.Fail(http.StatusServiceUnavailable, "Invalid National Rail token")
	}
	body := fmt.Sprintf(soapRequest, escaped.String(), op, rows, crs, op)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return "", nil, nil, err
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `"http://thalesgroup.com/RTTI/2012-01-13/ldb/`+op+`"`)

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Could not reach National Rail")
	}
	defer resp.Body.Close() //nolint:errcheck

	// A gateway can reject a token with an HTML or empty body rather than a
	// SOAP fault; inspect the status before attempting an XML decode.
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, nil, errRailAuth
	}
	var env ldbEnvelope
	if err := xml.NewDecoder(resp.Body).Decode(&env); err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Could not read the National Rail board")
	}
	if f := strings.TrimSpace(env.Body.Fault.Reason); f != "" {
		// The one worth translating: an expired or wrong token comes back as a
		// SOAP fault about validation, which tells an operator nothing.
		if strings.Contains(strings.ToLower(f), "token") {
			return "", nil, nil, errRailAuth
		}
		return "", nil, nil, service.Fail(http.StatusBadGateway, "National Rail returned a SOAP fault")
	}

	if resp.StatusCode != http.StatusOK {
		return "", nil, nil, service.Fail(http.StatusBadGateway, fmt.Sprintf("National Rail returned HTTP %d", resp.StatusCode))
	}
	result := env.Body.Departures.Result
	if arrivals {
		result = env.Body.Arrivals.Result
	}
	if result == nil || strings.TrimSpace(result.LocationName) == "" || !strings.EqualFold(result.CRS, crs) {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "National Rail did not return the requested station board")
	}

	out := make([]train, 0, len(result.Services))
	for _, s := range result.Services {
		t := train{Platform: s.Platform, Operator: s.Operator}
		if arrivals {
			t.When, t.Expected = s.STA, s.ETA
			if len(s.Origin) > 0 {
				t.Where = s.Origin[0].Name
			}
		} else {
			t.When, t.Expected = s.STD, s.ETD
			if len(s.Destination) > 0 {
				t.Where = s.Destination[0].Name
			}
		}
		// "On time" and a time are different states and read differently; a
		// board that says "14:38" where the timetable says 14:32 is the one
		// somebody needs to notice.
		e := strings.ToLower(strings.TrimSpace(t.Expected))
		t.Cancelled = e == "cancelled"
		t.Late = e != "on time" && e != "" && !t.Cancelled
		out = append(out, t)
	}
	return result.LocationName, out, result.NRCCMessages, nil
}

// soapRequest is the envelope. The namespaces are the current ones and are not
// worth abstracting: when National Rail revises them it is a one-line change
// here and a compile-time nothing anywhere else.
const soapRequest = `<?xml version="1.0" encoding="utf-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"
 xmlns:typ="http://thalesgroup.com/RTTI/2013-11-28/Token/types"
 xmlns:ldb="http://thalesgroup.com/RTTI/2021-11-01/ldb/">
 <soap:Header><typ:AccessToken><typ:TokenValue>%s</typ:TokenValue></typ:AccessToken></soap:Header>
 <soap:Body><ldb:%sRequest><ldb:numRows>%d</ldb:numRows><ldb:crs>%s</ldb:crs></ldb:%sRequest></soap:Body>
</soap:Envelope>`

// renderBoard is a departure board as text.
func renderBoard(station string, trains []train, notices []string, arrivals bool) string {
	word := "Departures from "
	if arrivals {
		word = "Arrivals at "
	}
	if len(trains) == 0 {
		return "No trains " + strings.ToLower(strings.TrimSpace(word)) + " " + station + " right now."
	}

	var b strings.Builder
	b.WriteString(word + station + ":\n")
	for _, t := range trains {
		line := "- " + t.When + " " + t.Where
		switch {
		case t.Cancelled:
			line += " — CANCELLED"
		case t.Late:
			line += " — expected " + t.Expected
		default:
			line += " — on time"
		}
		if t.Platform != "" {
			line += ", platform " + t.Platform
		}
		if t.Operator != "" {
			line += " (" + t.Operator + ")"
		}
		b.WriteString(line + "\n")
	}
	// Disruption notices last, because they are prose and the board is the
	// answer. They are worth carrying: "no service between X and Y" is the
	// thing that makes every time above it wrong.
	for _, n := range notices {
		if n = strings.TrimSpace(stripTags(n)); n != "" {
			b.WriteString("\n" + n + "\n")
		}
	}
	return b.String()
}

// stripTags removes the markup National Rail puts in disruption messages.
//
// They arrive as HTML — links to the operator's site, mostly — and this answer
// goes to an agent and to a text renderer, neither of which wants an anchor
// tag. The text inside is the message.
func stripTags(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

package transit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"mu/internal/service"
)

// The 2021-11-01 National Rail WSDL uses ldb12, but its operation actions
// retain the 2012 URI. Both board modes use GetStationBoardResult.
func TestRailRequestAndBoard(t *testing.T) {
	if !strings.HasSuffix(ldbEndpoint, "/ldb12.asmx") {
		t.Fatal("2021-11-01 WSDL requires ldb12.asmx")
	}
	for _, arrivals := range []bool{false, true} {
		op, where, fields := "GetDepartureBoard", "Edinburgh", "<std>09:00</std><etd>09:03</etd><destination><location><locationName>Edinburgh</locationName></location></destination>"
		if arrivals {
			op, where, fields = "GetArrivalBoard", "York", "<sta>09:00</sta><eta>09:03</eta><origin><location><locationName>York</locationName></location></origin>"
		}
		t.Run(op, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("SOAPAction") != `"http://thalesgroup.com/RTTI/2012-01-13/ldb/`+op+`"` {
					t.Errorf("unexpected request: %s %s", r.Method, r.Header.Get("SOAPAction"))
				}
				b, _ := io.ReadAll(r.Body)
				for _, expected := range []string{"http://thalesgroup.com/RTTI/2021-11-01/ldb/", "<ldb:" + op + "Request>", "<ldb:crs>KGX</ldb:crs>", "<ldb:numRows>5</ldb:numRows>", "a&amp;b"} {
					if !strings.Contains(string(b), expected) {
						t.Errorf("missing %q in SOAP request", expected)
					}
				}
				fmt.Fprintf(w, `<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><%sResponse xmlns="http://thalesgroup.com/RTTI/2021-11-01/ldb/"><GetStationBoardResult><locationName>London Kings Cross</locationName><crs>KGX</crs><trainServices><service>%s<platform>4</platform><operator>LNER</operator></service></trainServices></GetStationBoardResult></%sResponse></soap:Body></soap:Envelope>`, op, fields, op)
			}))
			defer srv.Close()
			name, trains, _, err := requestRailBoard(context.Background(), srv.Client(), srv.URL, "a&b", "KGX", 5, arrivals)
			if err != nil || name != "London Kings Cross" || len(trains) != 1 || trains[0].Where != where || trains[0].When != "09:00" || trains[0].Expected != "09:03" || !trains[0].Late || trains[0].Platform != "4" {
				t.Fatalf("unexpected board: %s %+v %v", name, trains, err)
			}
		})
	}
}

func TestRailMissingBoardIsUpstreamFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<Envelope><Body><GetDepartureBoardResponse/></Body></Envelope>`)
	}))
	defer srv.Close()
	_, _, _, err := requestRailBoard(context.Background(), srv.Client(), srv.URL, "token", "KGX", 5, false)
	var failure *service.Failure
	if !errors.As(err, &failure) || failure.Status != http.StatusBadGateway {
		t.Fatalf("expected upstream failure, not an invalid station: %v", err)
	}
}

func TestRailRejectsInvalidStationBeforeProvider(t *testing.T) {
	for _, code := range []string{"", "London", "<x>", "A1C"} {
		_, _, _, err := railBoard(context.Background(), code, 5, false)
		var failure *service.Failure
		if !errors.As(err, &failure) || failure.Status != http.StatusBadRequest {
			t.Fatalf("expected invalid station for %q, got %v", code, err)
		}
	}
}

// The same configured rail token is tried against the fixed Marketplace API
// only when the older SOAP service explicitly rejects authentication.
func TestRailMarketplaceProvider(t *testing.T) {
	const sample = `{"locationName":"London Kings Cross","crs":"KGX","nrccMessages":[{"Value":"<p>Disruption</p>"}],"trainServices":[{"std":"09:00","etd":"09:03","platform":"4","operator":"LNER","destination":[{"locationName":"Edinburgh"}]},{"std":"09:05","etd":"On time","isCancelled":true,"destination":[{"locationName":"York"}]}]}`
	for _, tc := range []struct {
		name, provider, authReply                        string
		soapCode, rdmCode, wantSOAP, wantRDM, wantStatus int
		arrivals                                         bool
	}{
		{"legacy success", "auto", "", 200, 200, 1, 0, 0, false},
		{"legacy 401 fallback", "auto", "not XML", 401, 200, 1, 1, 0, false},
		{"legacy 403 fallback", "auto", "", 403, 200, 1, 1, 0, false},
		{"legacy SOAP fault fallback", "auto", `<Envelope><Body><Fault><faultstring>Invalid token</faultstring></Fault></Body></Envelope>`, 500, 200, 1, 1, 0, false},
		{"malformed 200 no fallback", "auto", "not XML", 200, 200, 1, 0, 502, false},
		{"generic 500 no fallback", "auto", `<Envelope><Body><Fault><faultstring>Provider error</faultstring></Fault></Body></Envelope>`, 500, 200, 1, 0, 502, false},
		{"both reject", "auto", "", 401, 401, 1, 1, 503, false},
		{"explicit legacy no fallback", "soap", "", 401, 200, 1, 0, 503, false},
		{"explicit marketplace", "rdm", "", 401, 200, 0, 1, 0, false},
		{"explicit marketplace rejects", "rdm", "", 401, 403, 0, 1, 503, false},
		{"arrivals legacy only", "auto", "", 401, 200, 1, 0, 503, true},
		{"marketplace arrivals unsupported", "rdm", "", 401, 200, 0, 0, 503, true},
		{"invalid provider", "other", "", 401, 200, 0, 0, 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var soapCalls, rdmCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/soap":
					soapCalls.Add(1)
					if r.Header.Get("x-apikey") != "" {
						t.Error("unexpected JSON credential header on SOAP request")
					}
					w.WriteHeader(tc.soapCode)
					if tc.authReply != "" {
						fmt.Fprint(w, tc.authReply)
					} else if tc.soapCode == 200 {
						fmt.Fprint(w, `<Envelope><Body><GetDepartureBoardResponse><GetStationBoardResult><locationName>London Kings Cross</locationName><crs>KGX</crs></GetStationBoardResult></GetDepartureBoardResponse></Body></Envelope>`)
					}
				case "/market/KGX":
					rdmCalls.Add(1)
					if r.Method != http.MethodGet || r.URL.Query().Get("numRows") != "5" || r.Header.Get("x-apikey") != "test-secret" || strings.Contains(r.URL.String(), "test-secret") {
						t.Errorf("unexpected marketplace request: %s %s", r.Method, r.URL.Path)
					}
					w.WriteHeader(tc.rdmCode)
					if tc.rdmCode == 200 {
						fmt.Fprint(w, sample)
					} else {
						fmt.Fprint(w, `{"fault":{"faultstring":"test-secret"}}`)
					}
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			name, trains, notices, err := railBoardProviders(context.Background(), srv.Client(), srv.URL+"/soap", srv.URL+"/market", "test-secret", "KGX", 5, tc.arrivals, tc.provider)
			if int(soapCalls.Load()) != tc.wantSOAP || int(rdmCalls.Load()) != tc.wantRDM {
				t.Errorf("requests SOAP %d Marketplace %d, expected %d/%d", soapCalls.Load(), rdmCalls.Load(), tc.wantSOAP, tc.wantRDM)
			}
			if tc.wantStatus != 0 {
				var f *service.Failure
				if !errors.As(err, &f) || f.Status != tc.wantStatus || strings.Contains(err.Error(), "test-secret") {
					t.Fatalf("expected safe HTTP %d failure, got %v", tc.wantStatus, err)
				}
				return
			}
			if err != nil || name != "London Kings Cross" {
				t.Fatalf("invalid board: %s %v", name, err)
			}
			if tc.wantRDM == 1 && (len(trains) != 2 || trains[0].Where != "Edinburgh" || trains[0].When != "09:00" || trains[0].Expected != "09:03" || trains[0].Platform != "4" || trains[0].Operator != "LNER" || !trains[0].Late || !trains[1].Cancelled || trains[1].Late || len(notices) != 1 || notices[0] != "<p>Disruption</p>") {
				t.Fatalf("unexpected marketplace board: %+v %v", trains, notices)
			}
		})
	}
}

func TestRDMRejectsInvalidBoard(t *testing.T) {
	for _, body := range []string{`{"fault":{"faultstring":"error"}}`, `{"locationName":"London Kings Cross","crs":"PAD"}`, "invalid JSON"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, _, _, err := requestRDMDepartureBoard(context.Background(), srv.Client(), srv.URL, "token", "KGX", 5)
		srv.Close()
		var failure *service.Failure
		if !errors.As(err, &failure) || failure.Status != http.StatusBadGateway {
			t.Fatalf("expected upstream failure for %q: %v", body, err)
		}
	}
}

package transit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

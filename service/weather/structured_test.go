package weather

import (
	"encoding/json"
	"testing"
)

func TestPrecipitationDistinguishesMissingFromZero(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		have bool
	}{{`{}`, false}, {`{"qpfMillimeters":null}`, false}, {`{"qpfMillimeters":0}`, true}, {`{"qpfMillimeters":1.5}`, true}} {
		var p googlePrecipitation
		if err := json.Unmarshal([]byte(tt.raw), &p); err != nil {
			t.Fatal(err)
		}
		if (p.QpfMillimeters != nil) != tt.have {
			t.Fatalf("%s: presence lost", tt.raw)
		}
	}
	var om openMeteoResponse
	if err := json.Unmarshal([]byte(`{"hourly":{"precipitation":[null,0,1.5]}}`), &om); err != nil {
		t.Fatal(err)
	}
	if om.Hourly.Precipitation[0] != nil || om.Hourly.Precipitation[1] == nil || *om.Hourly.Precipitation[1] != 0 {
		t.Fatal("missing and dry became indistinguishable")
	}
}

func TestStructuredForecastPreservesSummaryAndAvailability(t *testing.T) {
	r := ForecastResponse{Summary: "Existing text", Forecast: &WeatherForecast{HourlyItems: []HourlyItem{{PrecipAvailable: true}, {PrecipAvailable: false}}}}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Summary  string          `json:"summary"`
		Forecast WeatherForecast `json:"forecast"`
	}
	if err = json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Summary != "Existing text" || !decoded.Forecast.HourlyItems[0].PrecipAvailable || decoded.Forecast.HourlyItems[1].PrecipAvailable {
		t.Fatalf("lost wire semantics: %s", b)
	}
}

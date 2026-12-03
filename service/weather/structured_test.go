package weather

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestGoogleCurrentQPF(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want float64
		have bool
	}{
		{`{"qpf":{"quantity":0,"unit":"MILLIMETERS"}}`, 0, true},
		{`{"qpf":{"quantity":1,"unit":"INCHES"}}`, 25.4, true},
		{`{"qpf":{"quantity":2,"unit":"UNKNOWN"}}`, 0, false},
		{`{"qpf":{"quantity":null,"unit":"MILLIMETERS"}}`, 0, false},
		{`{"qpf":{"quantity":-2,"unit":"MILLIMETERS"}}`, 0, false},
		{`{}`, 0, false},
	} {
		var p googlePrecipitation
		if err := json.Unmarshal([]byte(tt.raw), &p); err != nil {
			t.Fatal(err)
		}
		v, have := p.millimeters()
		if v != tt.want || have != tt.have {
			t.Fatalf("%s: got %v %v", tt.raw, v, have)
		}
	}
}

func TestOpenMeteoIntervalsAndDaylight(t *testing.T) {
	zone, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().In(zone).Truncate(time.Hour).Add(time.Hour)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("daily"), "sunrise,sunset") {
			t.Error("missing daylight request")
		}
		json.NewEncoder(w).Encode(map[string]any{
			"timezone": "Asia/Tokyo",
			"hourly":   map[string]any{"time": []string{start.Format("2006-01-02T15:04"), start.Add(time.Hour).Format("2006-01-02T15:04"), start.Add(2 * time.Hour).Format("2006-01-02T15:04")}, "precipitation": []any{3, 0, nil}},
			"daily":    map[string]any{"time": []string{start.Format("2006-01-02")}, "sunrise": []string{start.Format("2006-01-02T15:04")}, "sunset": []string{start.Add(8 * time.Hour).Format("2006-01-02T15:04")}},
		})
	}))
	defer ts.Close()
	old := openMeteoBaseURL
	openMeteoBaseURL = ts.URL
	t.Cleanup(func() { openMeteoBaseURL = old })
	f, err := fetchOpenMeteoWeather(35, 139)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.HourlyItems) != 3 {
		t.Fatalf("hours: %d", len(f.HourlyItems))
	}
	if !f.HourlyItems[0].Time.Equal(start) || !f.HourlyItems[0].PrecipAvailable || f.HourlyItems[0].PrecipMM != 0 || f.HourlyItems[1].PrecipAvailable || f.HourlyItems[2].PrecipAvailable {
		t.Fatalf("incorrect alignment: %+v", f.HourlyItems)
	}
	if !f.DailyItems[0].Sunrise.Equal(start) || !f.DailyItems[0].Sunset.Equal(start.Add(8*time.Hour)) {
		t.Fatalf("daylight: %+v", f.DailyItems)
	}
}

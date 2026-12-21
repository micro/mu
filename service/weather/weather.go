package weather

import (
	"context"
	"html"
	"math"
	"net/http"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/service"
)

// Load initialises the weather package and registers its go-micro service.
func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("weather", "service register failed: %v", err)
	}
}

// GuestForecastAllowed reports the existing weather page's access policy,
// without fetching a location or a forecast. Public Home uses this only to
// decide whether a weather shortcut will be usable without signing in.
func GuestForecastAllowed() bool {
	return googleAPIKey() == "" || !quota.Metered(quota.OpWeatherForecast)
}

// CardHTML returns the weather card.
//
// Two renders, and which one you get depends on whether this instance knows
// where you are.
//
// It does now, for anybody who has set a place — see account/place.go — and
// that is the better half: the forecast is fetched here, server-side, and
// arrives as text. No geolocation prompt, no JavaScript, nothing kept in a
// browser, and it works everywhere a card can go, including a page rendered
// into an email at seven in the morning with nobody watching.
//
// The browser render is the fallback and is what everybody used to get: ask
// for geolocation, keep the coordinates in localStorage, fetch. It stays
// because a signed-out reader is a real case and most of these pages are
// public — but it is the lesser answer, and it is the reason the weather agent
// could not say whether you needed a coat while the home screen showed your
// forecast.
func CardHTML(who service.Viewer) string {
	lat, lon, located := auth.Located(who.Account)
	if !located {
		// Nobody has told us where they are, so the browser is the only one who
		// knows. This is also the signed-out path, and most of these pages are
		// public.
		return browserCard()
	}

	f, err := FetchWeather(context.Background(), lat, lon)
	if err == nil && f != nil && f.Current != nil {
		return serverCard(f, auth.PlaceName(who.Account))
	}

	// Located, and the forecast did not come back.
	//
	// This used to fall through to browserCard, which asks the browser for a
	// location we already have and then, if the reader has not granted that
	// permission, shows nothing at all. So an instance whose weather provider
	// was misconfigured or out of quota looked exactly like an instance that
	// had stopped showing the forecast, on the page named after it.
	//
	// Say what happened instead. The place is known, so it is named: that is
	// what tells a reader the setting worked and the fetch did not.
	where := strings.TrimSpace(auth.PlaceName(who.Account))
	if where == "" {
		where = "your location"
	}
	return `<div class="wx"><p class="wx-none">No forecast for ` +
		html.EscapeString(where) + ` right now — the weather provider did not answer. ` +
		`It is set in <a href="/admin/config">configuration</a>.</p></div>`
}

// serverCard is the forecast for somebody whose place we know, as plain markup.
func serverCard(f *WeatherForecast, place string) string {
	where := strings.TrimSpace(place)
	if where == "" {
		where = f.Location
	}
	c := f.Current
	var b strings.Builder
	b.WriteString(`<div class="wx"><div class="wx-now">`)
	b.WriteString(`<span class="wx-temp">` + strconv.Itoa(int(math.Round(c.TempC))) + `°C</span>`)
	b.WriteString(`<span class="wx-desc">` + html.EscapeString(c.Description) + `</span></div>`)
	if where != "" {
		b.WriteString(`<div class="wx-where">` + html.EscapeString(where) + `</div>`)
	}
	if len(f.DailyItems) > 0 {
		b.WriteString(`<div class="wx-days">`)
		// Five days. It was three, which is right for a card in a column on
		// Home and wrong for the page named after the forecast — that page is
		// the one place somebody came to look further ahead than tomorrow.
		for i, d := range f.DailyItems {
			if i >= 5 {
				break
			}
			b.WriteString(`<span class="wx-day">` + html.EscapeString(d.Date.Format("Mon")) + ` ` +
				strconv.Itoa(int(math.Round(d.MaxTempC))) + `°/` +
				strconv.Itoa(int(math.Round(d.MinTempC))) + `°</span>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func browserCard() string {
	return `<div id="weather-card">
<div id="weather-card-content" class="text-sm text-muted">
<span id="weather-card-loading"></span>
</div>
<script>
(function(){
var el=document.getElementById('weather-card-content');
var load=document.getElementById('weather-card-loading');
var KEY='mu_weather',KEY_TS='mu_weather_ts',KEY_LAT='mu_weather_lat',KEY_LON='mu_weather_lon',TTL=3600000;
function isLoggedIn(){return document.cookie.indexOf('csrf_token=')!==-1}
if(!isLoggedIn()){load.innerHTML='<a href="/login" class="text-muted">Log in</a> for weather';return}
var cached=localStorage.getItem(KEY);
var ts=parseInt(localStorage.getItem(KEY_TS)||'0');
var stale=!cached||(Date.now()-ts)>=TTL;
if(cached){el.innerHTML=cached}
if(!stale){return}
var savedLat=localStorage.getItem(KEY_LAT);
var savedLon=localStorage.getItem(KEY_LON);
if(savedLat&&savedLon){fetchWeather(savedLat,savedLon);return}
if(!navigator.geolocation){if(!cached){load.textContent='Location not available'};return}
if(!cached){
load.innerHTML='<a href="#" onclick="muWeatherEnable();return false" class="text-secondary">Enable location for weather</a>';
window.muWeatherEnable=function(){load.textContent='Checking weather...';getLocation()};
return}
getLocation();
function getLocation(){
navigator.geolocation.getCurrentPosition(function(pos){
var lat=pos.coords.latitude.toFixed(4);
var lon=pos.coords.longitude.toFixed(4);
localStorage.setItem(KEY_LAT,lat);
localStorage.setItem(KEY_LON,lon);
fetchWeather(lat,lon);
},function(){},{timeout:5000});
}
function renderWeather(h){
h='<div class="relative">'+h+'<a href="#" onclick="muWeatherRefresh();return false" class="corner-tr text-2xs text-faint">Refresh</a></div>';
el.innerHTML=h;
localStorage.setItem(KEY,h);
localStorage.setItem(KEY_TS,String(Date.now()));
}
window.muWeatherRefresh=function(){
localStorage.removeItem(KEY);localStorage.removeItem(KEY_TS);localStorage.removeItem(KEY_LAT);localStorage.removeItem(KEY_LON);
el.innerHTML='<span class="text-muted">Refreshing weather...</span>';
if(navigator.geolocation){navigator.geolocation.getCurrentPosition(function(pos){
var lat=pos.coords.latitude.toFixed(4);var lon=pos.coords.longitude.toFixed(4);
localStorage.setItem(KEY_LAT,lat);localStorage.setItem(KEY_LON,lon);
fetchWeather(lat,lon);
},function(){el.innerHTML='<span class="text-muted">Location not available</span>'},{timeout:5000})}
};
function fetchWeather(lat,lon){
fetch('/weather?lat='+lat+'&lon='+lon,{headers:{'Accept':'application/json'}})
.then(function(r){if(!r.ok)throw new Error(r.status);return r.json()})
.then(function(d){
var f=d.forecast;
if(!f||!f.Current){return}
var c=f.Current;
try{localStorage.setItem('mu_weather_now',JSON.stringify({temp:Math.round(c.TempC),desc:c.Description||''}))}catch(e){}
var h='<div class="d-flex items-center gap-2">';
h+='<span class="text-22 semibold">'+Math.round(c.TempC)+'°C</span>';
h+='<span class="text-secondary">'+c.Description+'</span>';
h+='</div>';
if(f.Location)h+='<div class="text-xs text-muted mt-px">'+f.Location+'</div>';
if(f.DailyItems&&f.DailyItems.length>0){
h+='<div class="d-flex gap-3 mt-half text-xs text-muted">';
for(var i=0;i<Math.min(3,f.DailyItems.length);i++){
var day=f.DailyItems[i];
var name=new Date(day.Date).toLocaleDateString('en',{weekday:'short'});
h+='<span>'+name+' '+Math.round(day.MaxTempC)+'°/'+Math.round(day.MinTempC)+'°</span>';
}
h+='</div>';
}
renderWeather(h);
}).catch(function(){if(!cached){el.innerHTML='<span class="text-muted">Weather unavailable</span>';}});
}
})();
</script>
</div>`
}

// Handler handles /weather requests.
func Handler(w http.ResponseWriter, r *http.Request) {
	if app.WantsJSON(r) {
		handleJSON(w, r)
		return
	}
	// And a page for a person.
	//
	// This was http.NotFound. The reasoning was that the service draws no page
	// of its own and /services/weather — the derived rendering, with the card
	// and a form per method — is where somebody should go. That is right for a
	// service with nothing particular to show and wrong for this one: the
	// answer here is a shape, now and the days after, and the second question
	// everybody has is "what about somewhere else", which a form built from a
	// method signature asks for as a pair of decimal coordinates.
	//
	// Reported as: there is no /weather, so I cannot get a forecast for any
	// location. See page.go.
	PageHandler(w, r)
}

// handleJSON handles JSON API requests for weather data.
func handleJSON(w http.ResponseWriter, r *http.Request) {
	latStr := r.URL.Query().Get("lat")
	lonStr := r.URL.Query().Get("lon")
	if latStr == "" || lonStr == "" {
		app.RespondError(w, http.StatusBadRequest, "lat and lon are required")
		return
	}

	lat, err := strconv.ParseFloat(latStr, 64)
	if err != nil {
		app.RespondError(w, http.StatusBadRequest, "invalid lat")
		return
	}
	lon, err := strconv.ParseFloat(lonStr, 64)
	if err != nil {
		app.RespondError(w, http.StatusBadRequest, "invalid lon")
		return
	}
	if !validCoordinates(lat, lon) {
		app.RespondError(w, http.StatusBadRequest, "lat must be between -90 and 90 and lon must be between -180 and 180")
		return
	}

	includePollen := r.URL.Query().Get("pollen") == "1"

	// Who pays, if anybody does. A forecast is free on an instance that cannot
	// charge, so a guest gets one rather than a sign-in page.
	caller := ""
	if _, acc := auth.TrySession(r); acc != nil {
		caller = acc.ID
	}
	if googleAPIKey() != "" {
		var ok bool
		caller, ok = app.BillableCaller(w, r, quota.OpWeatherForecast)
		if !ok {
			return
		}
	}

	// Fetch weather
	forecast, err := paidForecast(r.Context(), caller, lat, lon)
	if err != nil {
		app.RespondError(w, http.StatusServiceUnavailable, weatherUnavailableMessage)
		return
	}

	result := map[string]interface{}{
		"forecast": forecast,
	}

	// Air quality comes free with the same coordinates, so it is not a toggle
	// and not a second charge — a toggle only earns its place when saying yes
	// costs the reader something. If the model is down the forecast still
	// stands, which is why this failure is silent.
	if air, err := airQuality(lat, lon); err == nil {
		a := map[string]interface{}{
			"pm25": air.PM25, "pm10": air.PM10,
			"ozone": air.Ozone, "no2": air.NO2, "uv": air.UV,
		}
		if air.HaveEuropeanAQI {
			a["aqi"] = air.EuropeanAQI
			a["aqi_scale"] = "European AQI"
			a["aqi_word"] = aqiWord(air.EuropeanAQI)
		} else if air.HaveUSAQIReading {
			a["aqi"] = air.USAQI
			a["aqi_scale"] = "US AQI"
		}
		result["air"] = a
	}

	// Pollen is a second charge and a second question, asked only if the first
	// one was answered. A caller who cannot afford it still keeps the forecast.
	if includePollen {
		ctx, cached := service.Measure(r.Context())
		var pollen []PollenForecast
		if err := quota.Run(caller, quota.OpWeatherPollen, func() error {
			var e error
			pollen, e = FetchPollen(ctx, lat, lon)
			return e
		}, cached); err == nil {
			result["pollen"] = pollen
		}
	}

	app.RespondJSON(w, result)
}

// handleHTML sends /weather to the page it has, which is its reference.
//
// It was 297 lines of hand-written HTML — a location box, a forecast table, an
// hourly strip, a pollen panel, a guest variant — and none of it said anything
// the card does not, in a layout only this page used. See
// internal/api/service_page.go for the argument; the short version is that a
// service you look at and leave should be shown by its card, and one you do
// something in is an app.
//
// That derived page turned out to be /services/weather — the card, every
// method with its arguments and its price, and a form that calls it. Two
// derived renderings of one service would be the drift that argument exists to
// stop, so there is one, and this is the way to it from the old address.

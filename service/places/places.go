package places

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/geo"
	"mu/internal/quota"
	"mu/internal/service"
)

var mutex sync.RWMutex

// parseRequestParams returns a function that retrieves a named parameter from
// either the URL-encoded form data or a JSON request body, preferring form values.
// It is used by handlers that accept both HTML form submissions and JSON API calls.
func parseRequestParams(r *http.Request) func(string) string {
	r.ParseForm() //nolint:errcheck
	var jsonBody map[string]interface{}
	if app.SendsJSON(r) {
		json.NewDecoder(r.Body).Decode(&jsonBody) //nolint:errcheck
	}
	return func(key string) string {
		if v := r.Form.Get(key); v != "" {
			return v
		}
		if jsonBody != nil {
			if v, ok := jsonBody[key]; ok {
				return fmt.Sprintf("%v", v)
			}
		}
		return ""
	}
}

// Place represents a geographic place
type Place struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Category     string  `json:"category"`
	Type         string  `json:"type"`
	Address      string  `json:"address"`
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	DisplayName  string  `json:"display_name"`
	Distance     float64 `json:"distance,omitempty"` // metres, set when sorting by proximity
	Phone        string  `json:"phone,omitempty"`
	Website      string  `json:"website,omitempty"`
	OpeningHours string  `json:"opening_hours,omitempty"`
	// Open is whether it is open right now: "open", "closed", or empty when
	// nobody knows.
	//
	// The question a person standing on a street actually asks, answered rather
	// than described. OpeningHours above is a raw OpenStreetMap tag —
	// "Mo-Fr 09:00-17:00; Sa 10:00-16:00; PH off" — and handing that to a
	// caller is handing them a specification to implement. Google resolves it
	// and we were already asking for the answer and throwing it away: the field
	// mask has requested regularOpeningHours since this was written.
	//
	// Three states, not two, because "we do not know" is the common one and a
	// bare false would say the shop is shut.
	//
	// Nothing derives this from the OSM tag. That syntax has public holidays,
	// seasons, sunset-relative times and exceptions, and a parser that is right
	// most of the time is worse here than no parser: being told a place is open
	// when it is not is the failure that matters, and it is the one a partial
	// implementation produces.
	Open    string `json:"open,omitempty"`
	Cuisine string `json:"cuisine,omitempty"`
}

// nominatimResult represents a result from the Nominatim API
type nominatimResult struct {
	PlaceID     int64  `json:"place_id"`
	DisplayName string `json:"display_name"`
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	Type        string `json:"type"`
	Class       string `json:"class"`
	Address     struct {
		Road        string `json:"road"`
		City        string `json:"city"`
		Town        string `json:"town"`
		Village     string `json:"village"`
		Country     string `json:"country"`
		Postcode    string `json:"postcode"`
		HouseNumber string `json:"house_number"`
	} `json:"address"`
	ExtraTags map[string]string `json:"extratags"`
}

// overpassCenter holds the computed centre of a way element
type overpassCenter struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// overpassElement represents a POI from the Overpass API
type overpassElement struct {
	ID     int64             `json:"id"`
	Type   string            `json:"type"`
	Lat    float64           `json:"lat"`
	Lon    float64           `json:"lon"`
	Center *overpassCenter   `json:"center,omitempty"`
	Tags   map[string]string `json:"tags"`
}

type overpassResponse struct {
	Elements []overpassElement `json:"elements"`
}

// httpClient is the shared HTTP client with timeout.
// 35s accommodates Overpass queries which use a 25s server-side timeout.
var httpClient = &http.Client{Timeout: 35 * time.Second}

// defaultRadiusM is how far the pages mean by "nearby" when nobody has said.
//
// A kilometre, which is walking distance and what the form preselects. It was
// written out as 1000 at each of the places that needed it, so a city link and
// the form could have disagreed about what nearby meant without either of them
// looking wrong.
//
// The pages, not the whole service. places_search defaults to 2000, places_near
// to 1000, and the web nearby handler to 500 when a caller sends no radius at
// all — three answers to one question, each of them documented. Unifying those
// changes what an API call returns, so they are left alone and named here
// rather than quietly folded in.
const defaultRadiusM = 1000

// Load initialises the places package
func Load() {
	initCities()
	if err := service.Register(Spec); err != nil {
		app.Log("places", "service register failed: %v", err)
	}
	if googleAPIKey() == "" {
		loaded := loadCityCaches()
		app.Log("places", "Places loaded: %d/%d cities in quadtree", loaded, len(cities))
		go fetchMissingCities()
		startHourlyRefresh()
	}
	loadSavedSearches()
}

// searchNominatim searches for places using the Nominatim API
func searchNominatim(query string) ([]*Place, error) {
	apiURL := fmt.Sprintf(
		"https://nominatim.openstreetmap.org/search?q=%s&format=json&limit=20&addressdetails=1&extratags=1",
		url.QueryEscape(query),
	)

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mu/1.0 (https://your-instance.com)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nominatim request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nominatim returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var results []nominatimResult
	if err := json.Unmarshal(body, &results); err != nil {
		return nil, err
	}

	places := make([]*Place, 0, len(results))
	for _, r := range results {
		lat, err := strconv.ParseFloat(r.Lat, 64)
		if err != nil {
			continue
		}
		lon, err := strconv.ParseFloat(r.Lon, 64)
		if err != nil {
			continue
		}

		addr := buildAddress(r)
		name := extractDisplayName(r)

		p := &Place{
			ID:          fmt.Sprintf("%d", r.PlaceID),
			Name:        name,
			Category:    r.Class,
			Type:        r.Type,
			Address:     addr,
			Lat:         lat,
			Lon:         lon,
			DisplayName: r.DisplayName,
		}
		if r.ExtraTags != nil {
			p.Phone = r.ExtraTags["phone"]
			if p.Phone == "" {
				p.Phone = r.ExtraTags["contact:phone"]
			}
			p.Website = r.ExtraTags["website"]
			if p.Website == "" {
				p.Website = r.ExtraTags["contact:website"]
			}
			p.OpeningHours = r.ExtraTags["opening_hours"]
			p.Cuisine = r.ExtraTags["cuisine"]
		}
		places = append(places, p)
	}

	return places, nil
}

// searchNearbyKeyword searches for POIs near a location whose name, category,
// or cuisine matches the given keyword.
// When a Google API key is configured, queries Google Places directly and
// indexes the results into SQLite. Otherwise falls back to Overpass.
func searchNearbyKeyword(ctx context.Context, query string, lat, lon float64, radiusM int) ([]*Place, error) {
	if radiusM <= 0 {
		radiusM = defaultRadiusM
	}

	// Google Places (primary when key is configured)
	if googleAPIKey() != "" {
		gPlaces, err := googleSearch(ctx, query, lat, lon, radiusM)
		if err != nil {
			app.Log("places", "google places search error: %v", err)
			// Fall through to Overpass on error
		} else {
			filtered := make([]*Place, 0, len(gPlaces))
			for _, p := range gPlaces {
				p.Distance = haversine(lat, lon, p.Lat, p.Lon)
				if p.Distance <= float64(radiusM) {
					filtered = append(filtered, p)
				}
			}
			sort.Slice(filtered, func(i, j int) bool {
				return filtered[i].Distance < filtered[j].Distance
			})
			go indexPlaces(filtered)
			return filtered, nil
		}
	}

	// Overpass fallback
	if ovPlaces, err := searchOverpassByName(query, lat, lon, radiusM); err != nil {
		app.Log("places", "overpass name search error: %v", err)
	} else if len(ovPlaces) > 0 {
		go indexPlaces(ovPlaces)
		return ovPlaces, nil
	}

	return nil, nil
}

// findNearbyPlaces finds POIs near a location.
// When a Google API key is configured, queries Google Places directly and
// indexes the results into SQLite. Otherwise falls back to SQLite/quadtree/Overpass.
func findNearbyPlaces(ctx context.Context, lat, lon float64, radiusM int) ([]*Place, error) {
	// Google Places (primary when key is configured)
	if googleAPIKey() != "" {
		gPlaces, err := googleNearby(ctx, lat, lon, radiusM)
		if err != nil {
			app.Log("places", "google places nearby error: %v", err)
			// Fall through to local/Overpass on error
		} else {
			filtered := make([]*Place, 0, len(gPlaces))
			for _, p := range gPlaces {
				p.Distance = haversine(lat, lon, p.Lat, p.Lon)
				if p.Distance <= float64(radiusM) {
					filtered = append(filtered, p)
				}
			}
			sort.Slice(filtered, func(i, j int) bool {
				return filtered[i].Distance < filtered[j].Distance
			})
			go indexPlaces(filtered)
			return filtered, nil
		}
	}

	// No Google key: try local SQLite FTS index, then quadtree, then Overpass
	if local, err := searchPlacesFTS("", lat, lon, radiusM, true); err == nil && len(local) >= minLocalResults {
		return local, nil
	}
	if local := queryLocal(lat, lon, radiusM); len(local) >= minLocalResults {
		return local, nil
	}
	if ovPlaces, err := fetchCityFromOverpass(lat, lon, radiusM); err != nil {
		app.Log("places", "overpass nearby error: %v", err)
	} else if len(ovPlaces) > 0 {
		go indexPlaces(ovPlaces)
		return ovPlaces, nil
	}
	if local, err := searchPlacesFTS("", lat, lon, radiusM, true); err == nil && len(local) > 0 {
		return local, nil
	}
	return queryLocal(lat, lon, radiusM), nil
}

// geocode resolves an address, postcode or place name to lat/lon.
//
// The geocoder itself is internal/geo, because more than one service needs a
// name turned into a point and the one that needed it second should not have to
// import the one that needed it first. This kept its own for a while, and
// flights imported places to reach it.
func geocode(address string) (float64, float64, error) {
	return geo.Geocode(address)
}

// haversine returns the great-circle distance in metres between two lat/lon
// points. The formula is internal/geo's; flights had written it out again in
// nautical miles.
func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	return geo.DistanceM(lat1, lon1, lat2, lon2)
}

// buildAddress constructs a short address string from a nominatim result
func buildAddress(r nominatimResult) string {
	parts := []string{}
	if r.Address.HouseNumber != "" && r.Address.Road != "" {
		parts = append(parts, r.Address.HouseNumber+" "+r.Address.Road)
	} else if r.Address.Road != "" {
		parts = append(parts, r.Address.Road)
	}
	city := r.Address.City
	if city == "" {
		city = r.Address.Town
	}
	if city == "" {
		city = r.Address.Village
	}
	if city != "" {
		parts = append(parts, city)
	}
	if r.Address.Postcode != "" {
		parts = append(parts, r.Address.Postcode)
	}
	if r.Address.Country != "" {
		parts = append(parts, r.Address.Country)
	}
	return strings.Join(parts, ", ")
}

// extractDisplayName gets a short name from a nominatim result
func extractDisplayName(r nominatimResult) string {
	parts := strings.SplitN(r.DisplayName, ",", 2)
	if len(parts) > 0 && parts[0] != "" {
		return strings.TrimSpace(parts[0])
	}
	return r.DisplayName
}

// Handler handles /places requests
func Handler(w http.ResponseWriter, r *http.Request) {
	// Handle sub-routes
	switch r.URL.Path {
	case "/places/search":
		handleSearch(w, r)
		return
	case "/places/nearby":
		handleNearby(w, r)
		return
	case "/places/save/delete":
		handleDeleteSavedSearch(w, r)
		return
	}

	// Handle JSON API requests for /places
	if app.WantsJSON(r) {
		q := r.URL.Query().Get("q")
		if q != "" {
			results, err := searchNominatim(q)
			if err != nil {
				app.RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			app.RespondJSON(w, map[string]interface{}{"results": results})
			return
		}
		app.RespondJSON(w, map[string]interface{}{"results": []*Place{}})
		return
	}

	// Default: show the places page
	body := renderPlacesPage(r)
	app.Respond(w, r, app.Response{
		Title:       "Places",
		Description: "Search and discover places near you",
		HTML:        body,
	})
}

// handleSearch handles place search requests (POST /places/search)
func handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}

	// Public data needs no account when nothing is being charged for it.
	caller, ok := billableCaller(w, r, quota.OpPlacesSearch)
	if !ok {
		return
	}

	formValue := parseRequestParams(r)

	// "query" first, "q" second. The tool declares "query" — every search tool
	// does, and internal/api/mcp.go says so — and this handler read only "q",
	// so places_search over MCP always answered "Search query required" no
	// matter what was sent. The web form posts "q", hence both.
	query := strings.TrimSpace(formValue("query"))
	if query == "" {
		query = strings.TrimSpace(formValue("q"))
	}
	if query == "" {
		app.BadRequest(w, r, "Search query required")
		return
	}

	// Optional location for proximity-based search
	var nearLat, nearLon float64
	hasNearLoc := false
	nearAddr := strings.TrimSpace(formValue("near"))
	nearLatStr := formValue("near_lat")
	nearLonStr := formValue("near_lon")
	if nearLatStr != "" && nearLonStr != "" {
		parsedLat, latErr := strconv.ParseFloat(nearLatStr, 64)
		parsedLon, lonErr := strconv.ParseFloat(nearLonStr, 64)
		if latErr == nil && lonErr == nil {
			nearLat, nearLon, hasNearLoc = parsedLat, parsedLon, true
		} else {
			app.Log("places", "Invalid near_lat/near_lon: %v %v", latErr, lonErr)
		}
	} else if nearAddr != "" {
		if glat, glon, gerr := geocode(nearAddr); gerr == nil {
			nearLat, nearLon, hasNearLoc = glat, glon, true
		} else {
			app.Log("places", "Geocode of near=%q failed: %v", nearAddr, gerr)
		}
	}

	// Parse radius (used when doing a nearby keyword search)
	radiusM := defaultRadiusM
	if rs := formValue("radius"); rs != "" {
		if v, perr := strconv.Atoi(rs); perr == nil && v >= 100 && v <= 50000 {
			radiusM = v
		}
	}

	// Perform search: use keyword search near the given location when provided,
	// otherwise fall back to a global Nominatim search.
	var results []*Place
	err := quota.Run(caller, quota.OpPlacesSearch, func() error {
		var err error
		if hasNearLoc {
			results, err = searchNearbyKeyword(context.Background(), query, nearLat, nearLon, radiusM)
		} else {
			results, err = searchNominatim(query)
		}
		return err
	})
	if err != nil {
		app.Log("places", "Search error: %v", err)
		app.ServerError(w, r, fmt.Sprintf("Search failed: %v", err))
		return
	}

	// Apply sort order
	sortBy := formValue("sort")
	sortPlaces(results, sortBy)

	// Charge, if there is anything to charge and anyone to charge it to.

	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]interface{}{
			"results": results,
			"count":   len(results),
		})
		return
	}

	// Remembered because it happened, not because somebody pressed a star. See
	// saved.go. From the session rather than from caller, which can be an agent
	// holding a token — a tool call is not somebody's recent search.
	if _, acc := auth.TrySession(r); acc != nil {
		Remember(acc.ID, "search", query, nearAddr, nearLat, nearLon, radiusM, sortBy)
	}

	// Render results page
	html := renderSearchResults(query, results, hasNearLoc, nearAddr, nearLat, nearLon, sortBy, radiusM)
	app.Respond(w, r, app.Response{
		Title:       "Places - " + query,
		Description: fmt.Sprintf("Search results for %s", query),
		HTML:        html,
	})
}

// handleNearby handles nearby place requests (GET and POST /places/nearby)
func handleNearby(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		r.ParseForm()
		hasLocation := r.Form.Get("address") != "" || r.Form.Get("lat") != "" || r.Form.Get("lon") != ""
		if !hasLocation {
			// No location: redirect to main places page
			http.Redirect(w, r, "/places", http.StatusSeeOther)
			return
		}
		// Has location params in URL: fall through to perform the search
	} else if r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}

	// Public data needs no account when nothing is being charged for it.
	caller, ok := billableCaller(w, r, quota.OpPlacesNearby)
	if !ok {
		return
	}
	var err error

	formValue := parseRequestParams(r)

	// One form serves both verbs, so this reads the names it posts as well as
	// its own. address/lat/lon are what the tool and the old form send; near
	// and near_lat/near_lon are what the shared form sends, because to a person
	// filling it in the field is "near" whichever button they then press.
	var lat, lon float64
	address := strings.TrimSpace(formValue("address"))
	if address == "" {
		address = strings.TrimSpace(formValue("near"))
	}
	latStr := formValue("lat")
	if latStr == "" {
		latStr = formValue("near_lat")
	}
	lonStr := formValue("lon")
	if lonStr == "" {
		lonStr = formValue("near_lon")
	}

	if latStr != "" && lonStr != "" {
		var parseErr error
		lat, parseErr = strconv.ParseFloat(latStr, 64)
		if parseErr != nil {
			app.BadRequest(w, r, "Invalid latitude value.")
			return
		}
		lon, parseErr = strconv.ParseFloat(lonStr, 64)
		if parseErr != nil {
			app.BadRequest(w, r, "Invalid longitude value.")
			return
		}
	} else if address != "" {
		lat, lon, err = geocode(address)
		if err != nil {
			app.BadRequest(w, r, "Could not find that location. Please try a different address or postcode.")
			return
		}
	} else {
		app.BadRequest(w, r, "Please provide an address, postcode, or location coordinates.")
		return
	}

	radius := 500 // default 500m
	if radiusStr := formValue("radius"); radiusStr != "" {
		if v, parseErr := strconv.Atoi(radiusStr); parseErr == nil {
			radius = v
		}
		if radius < 100 {
			radius = 100
		}
		if radius > 50000 {
			radius = 50000
		}
	}

	var results []*Place
	err = quota.Run(caller, quota.OpPlacesNearby, func() error {
		var e error
		results, e = findNearbyPlaces(context.Background(), lat, lon, radius)
		return e
	})
	if err != nil {
		app.Log("places", "Nearby error: %v", err)
		app.ServerError(w, r, fmt.Sprintf("Nearby search failed: %v", err))
		return
	}

	// Apply sort order
	sortBy := formValue("sort")
	sortPlaces(results, sortBy)

	// Deduct credits

	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]interface{}{
			"results": results,
			"count":   len(results),
			"lat":     lat,
			"lon":     lon,
			"radius":  radius,
		})
		return
	}

	// Render results page
	label := address
	if label == "" {
		label = fmt.Sprintf("%.4f, %.4f", lat, lon)
	}

	// See saved.go. The label rather than the raw address, because it is what
	// the row will read as and a nearby search with no address has coordinates
	// for a name.
	if _, acc := auth.TrySession(r); acc != nil {
		Remember(acc.ID, "nearby", "", label, lat, lon, radius, sortBy)
	}

	html := renderNearbyResults(label, lat, lon, radius, results)
	app.Respond(w, r, app.Response{
		Title:       "Nearby - " + label,
		Description: fmt.Sprintf("Places near %s", label),
		HTML:        html,
	})
}

// renderPlacesPage renders the main places page HTML
func renderPlacesPage(r *http.Request) string {
	_, acc := auth.TrySession(r)
	isLoggedIn := acc != nil

	authNote := ""
	if !isLoggedIn {
		authNote = `<p class="text-muted">Search requires an account. <a href="/login">Login</a> or <a href="/signup">sign up</a> to search places.</p>`
	}

	savedHTML := ""
	if isLoggedIn {
		savedHTML = renderSavedSearchesSection(acc.ID)
	}

	cityCardsHTML := renderCitiesSection()

	// No <h4>Places</h4>. The page is already titled Places by app.Respond, and
	// a card headed with the name of the page it is the only card on says the
	// same word twice.
	return fmt.Sprintf(`<div class="places-page page-stack">
%s
%s
%s
%s
%s
</div>`, authNote, renderSearchFormHTML("", "", "", "", "", ""), savedHTML, cityCardsHTML, renderPlacesPageJS())
}

// renderCitiesSection renders a grid of city cards as direct nearby links.
//
// Links, not onclick handlers. These called selectCity, which recentred the map
// and then submitted the form — so with the map gone the handler was a
// roundabout way of writing a URL. A link is what it always was underneath: it
// works before the page's JavaScript has run, it can be opened in a new tab,
// and the address it goes to is the one you would share.
func renderCitiesSection() string {
	cs := Cities()
	if len(cs) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(`<h3>Browse by city</h3><div class="discovery-grid">`)
	for _, c := range cs {
		href := fmt.Sprintf("/places/nearby?lat=%f&lon=%f&radius=%d&address=%s",
			c.Lat, c.Lon, defaultRadiusM,
			url.QueryEscape(c.Name+", "+c.Country))
		sb.WriteString(fmt.Sprintf(
			`<a href="%s" class="discovery-option">%s<span>%s <small class="text-muted">%s</small></span></a>`,
			escapeHTML(href), discoveryIcon("pin"), escapeHTML(c.Name), escapeHTML(c.Country),
		))
	}
	sb.WriteString(`</div>`)
	return sb.String()
}

// renderSearchFormHTML returns the shared search form HTML, pre-filled with the given values.
// Used on the main page and on results pages.
func renderSearchFormHTML(q, near, nearLat, nearLon, radius, sortBy string) string {
	if radius == "" {
		radius = strconv.Itoa(defaultRadiusM)
	}
	radiusOptions := ""
	for _, opt := range []struct {
		val, label string
	}{
		{"500", "Nearby (~500m)"},
		{"1000", "Walking distance (~1km)"},
		{"2000", "Local area (~2km)"},
		{"5000", "City area (~5km)"},
		{"10000", "Wider city (~10km)"},
		{"25000", "Regional (~25km)"},
		{"50000", "Province (~50km)"},
	} {
		sel := ""
		if opt.val == radius {
			sel = " selected"
		}
		radiusOptions += fmt.Sprintf(`<option value="%s"%s>%s</option>`, opt.val, sel, opt.label)
	}
	sortDistSel, sortNameSel := " selected", ""
	if sortBy == "name" {
		sortDistSel, sortNameSel = "", " selected"
	}
	return fmt.Sprintf(`<form id="places-form" class="form lookup-form" action="/places/search" method="POST">
    %s
    <label for="places-q">Find a place</label><input type="text" class="field field-wide" name="q" id="places-q" placeholder="What are you looking for? (leave empty for whatever is nearby)" value="%s">
    <div class="form-row">
      <input type="text" class="field field-wide" name="near" id="places-near" aria-label="Location" placeholder="Location (optional)" value="%s">
      <input type="hidden" name="near_lat" id="places-near-lat" value="%s">
      <input type="hidden" name="near_lon" id="places-near-lon" value="%s">
      <button type="button" onclick="usePlacesLocation(this)" class="btn btn-quiet">Use my location</button>
    </div>
    <div class="form-row">
      <select class="field field-wide" name="radius" id="places-radius" aria-label="Search radius">%s</select>
      <select class="field field-wide" name="sort" id="places-sort" aria-label="Sort results">
        <option value="distance"%s>Sort by distance</option>
        <option value="name"%s>Sort by name</option>
      </select>
    </div>
    <div class="form-actions">
      <button type="submit">Search</button>
      <button type="submit" formaction="/places/nearby" class="btn-secondary">What is nearby</button>
    </div>
  </form>`,
		renderCategories(), escapeHTML(q), escapeHTML(near), escapeHTML(nearLat), escapeHTML(nearLon),
		radiusOptions, sortDistSel, sortNameSel)
}

// renderSavedSearchesSection returns HTML for the recent searches list
func renderSavedSearchesSection(userID string) string {
	searches := getUserSavedSearches(userID)
	if len(searches) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(`<div class="page-stack compact-stack"><h3>Recent searches</h3><div class="form-actions">`)
	for _, s := range searches {
		options := normalizedSearch(s)
		label := fmt.Sprintf("%s · %g km · %s", s.Label, float64(options.Radius)/1000, options.SortBy)
		latStr := fmt.Sprintf("%f", s.Lat)
		lonStr := fmt.Sprintf("%f", s.Lon)
		if s.Lat == 0 && s.Lon == 0 {
			latStr, lonStr = "", ""
		}
		sb.WriteString(fmt.Sprintf(
			`<div class="recent-search-item"><button type="button" class="recent-search-label" onclick="runSavedSearch(%s,%s,%s,%s,%s,%s,%s);">%s</button> `+
				`<form class="form-action d-inline" action="/places/save/delete" method="POST">`+
				`<input type="hidden" name="id" value="%s">`+
				`<button type="submit" class="btn-link recent-search-close" aria-label="Remove search" title="Remove">&times;</button></form></div>`,
			escapeHTML(jsonStr(s.Type)), escapeHTML(jsonStr(s.Query)), escapeHTML(jsonStr(s.Location)),
			escapeHTML(jsonStr(latStr)), escapeHTML(jsonStr(lonStr)),
			escapeHTML(jsonStr(fmt.Sprintf("%d", s.Radius))), escapeHTML(jsonStr(s.SortBy)),
			escapeHTML(label), escapeHTML(s.ID),
		))
	}
	sb.WriteString(`</div></div>`)
	return sb.String()
}

// renderSearchResults renders search results as a list
func renderSearchResults(query string, places []*Place, nearLocation bool, nearAddr string, nearLat, nearLon float64, sortBy string, radiusM int) string {
	var sb strings.Builder

	nearLatStr, nearLonStr := "", ""
	if nearLocation {
		nearLatStr = fmt.Sprintf("%f", nearLat)
		nearLonStr = fmt.Sprintf("%f", nearLon)
	}
	radiusStr := fmt.Sprintf("%d", radiusM)

	sb.WriteString(`<div class="places-page page-stack">`)
	sb.WriteString(`<p><a href="/places">All places</a></p>`)
	sb.WriteString(renderSearchFormHTML(query, nearAddr, nearLatStr, nearLonStr, radiusStr, sortBy))
	sb.WriteString(renderPlacesPageJS())

	sb.WriteString(fmt.Sprintf(`<h2>Results for &#34;%s&#34;</h2>`, escapeHTML(query)))

	if nearLocation {
		locLabel := nearAddr
		if locLabel == "" {
			locLabel = fmt.Sprintf("%.6f, %.6f", nearLat, nearLon)
		}
		sb.WriteString(fmt.Sprintf(`<p class="text-muted">Near <strong>%s</strong></p>`, escapeHTML(locLabel)))
	}

	if len(places) == 0 {
		if nearLocation {
			sb.WriteString(`<p class="text-muted">No places found nearby. Try a larger radius or different search term.</p>`)
		} else {
			sb.WriteString(`<p class="text-muted">No places found. Try a different search term or add a location.</p>`)
		}
	} else {
		sortLabel := sortBy
		if sortLabel == "" || sortLabel == "distance" {
			sortLabel = "distance"
		}
		sb.WriteString(fmt.Sprintf(`<p class="text-muted">%d result(s) &middot; sorted by %s</p>`, len(places), sortLabel))
	}

	sb.WriteString(`<div class="places-results compact-list">`)
	for _, p := range places {
		sb.WriteString(renderPlaceCard(p))
	}
	sb.WriteString(`</div></div>`)

	return sb.String()
}

// renderNearbyResults renders nearby search results as a list
func renderNearbyResults(label string, lat, lon float64, radius int, places []*Place) string {
	var sb strings.Builder

	radiusLabel := radiusName(radius)
	radiusStr := fmt.Sprintf("%d", radius)
	latStr := fmt.Sprintf("%f", lat)
	lonStr := fmt.Sprintf("%f", lon)

	sb.WriteString(`<div class="places-page page-stack">`)
	sb.WriteString(`<p><a href="/places">All places</a></p>`)
	sb.WriteString(renderSearchFormHTML("", label, latStr, lonStr, radiusStr, ""))
	sb.WriteString(renderPlacesPageJS())

	sb.WriteString(`<h2>Nearby</h2>`)
	sb.WriteString(fmt.Sprintf(`<p class="text-muted"><strong>%s</strong> &middot; %s</p>`, escapeHTML(label), escapeHTML(radiusLabel)))

	if len(places) == 0 {
		sb.WriteString(`<p class="text-muted">No places found. Try increasing the radius.</p>`)
	} else {
		sb.WriteString(fmt.Sprintf(`<p class="text-muted">%d place(s) found</p>`, len(places)))
		sb.WriteString(renderTypeFilter(places))
	}

	sb.WriteString(`<div class="places-results compact-list">`)
	for _, p := range places {
		sb.WriteString(renderPlaceCard(p))
	}
	sb.WriteString(`</div></div>`)

	return sb.String()
}

// renderPlacesPageJS returns the shared JavaScript used on all places pages
func renderPlacesPageJS() string {
	return `<script>
function usePlacesLocation(btn) {
  if (!navigator.geolocation) { showToast('Geolocation is not supported by your browser', 'error'); return; }
  if (btn) { btn.textContent = 'Getting location…'; btn.disabled = true; }
  navigator.geolocation.getCurrentPosition(function(pos) {
    var lat = pos.coords.latitude, lon = pos.coords.longitude;
    document.getElementById('places-near-lat').value = lat;
    document.getElementById('places-near-lon').value = lon;
    document.getElementById('places-near').value = lat.toFixed(4) + ', ' + lon.toFixed(4);
    if (btn) { btn.textContent = 'Use my location'; btn.disabled = false; }
  }, function(err) {
    if (btn) { btn.textContent = 'Use my location'; btn.disabled = false; }
    showToast('Could not get your location: ' + err.message, 'error');
  }, {timeout: 10000, maximumAge: 60000});
}
// One form, so anything that knows a location writes into its fields and
// anything that wants the nearby verb posts that form to the nearby action —
// the same thing the second button does.
function fillLocation(lat, lon, label) {
  var f = ['places-near-lat', 'places-near-lon', 'places-near'];
  var v = [lat, lon, label];
  for (var i = 0; i < f.length; i++) {
    var el = document.getElementById(f[i]);
    if (el) { el.value = v[i]; }
  }
}
function askNearby() {
  var form = document.getElementById('places-form');
  if (!form) { return; }
  form.action = '/places/nearby';
  form.submit();
}
function runSavedSearch(type, q, near, nearLat, nearLon, radius, sortBy) {
  if (type === 'nearby') {
    var u = '/places/nearby?radius=' + radius;
    if (nearLat && nearLon) { u += '&lat=' + nearLat + '&lon=' + nearLon; }
    if (near) { u += '&address=' + encodeURIComponent(near); }
    window.location = u;
  } else {
    document.getElementById('places-q').value = q;
    document.getElementById('places-near').value = near;
    document.getElementById('places-near-lat').value = nearLat;
    document.getElementById('places-near-lon').value = nearLon;
    if (document.getElementById('places-radius')) document.getElementById('places-radius').value = radius;
    if (document.getElementById('places-sort')) document.getElementById('places-sort').value = sortBy;
    document.getElementById('places-form').submit();
  }
}
function filterByType(btn) {
  var cat = btn.dataset.filter || '';
  document.querySelectorAll('.place-card').forEach(function(c) {
    c.hidden = !!cat && c.dataset.category !== cat;
  });
  document.querySelectorAll('.type-filter-btn').forEach(function(b) {
    b.classList.toggle('active', b === btn);
  });
}
</script>`
}

// renderPlaceCard renders a single place card with rich details and map links
func renderPlaceCard(p *Place) string {
	cat := ""
	if p.Category != "" {
		label := strings.ReplaceAll(p.Category, "_", " ")
		if p.Type != "" && p.Type != p.Category {
			label += " · " + strings.ReplaceAll(p.Type, "_", " ")
		}
		cat = fmt.Sprintf(` <span class="text-muted text-sm">%s</span>`, escapeHTML(label))
	}

	addr := p.Address
	if addr == "" && p.DisplayName != "" {
		addr = p.DisplayName
	}
	addrHTML := ""
	if addr != "" {
		addrHTML = fmt.Sprintf(`<p class="place-address text-muted">%s</p>`, escapeHTML(addr))
	}

	distHTML := ""
	if p.Distance > 0 {
		if p.Distance >= 1000 {
			distHTML = fmt.Sprintf(`<span class="text-muted"> &middot; %.1f km away</span>`, p.Distance/1000)
		} else {
			distHTML = fmt.Sprintf(`<span class="text-muted"> &middot; %.0f m away</span>`, p.Distance)
		}
	}

	gmapsQuery := p.Name
	if p.Address != "" {
		gmapsQuery += ", " + p.Address
	}
	gmapsViewURL := "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(gmapsQuery)
	gmapsDirURL := "https://www.google.com/maps/dir/?api=1&destination=" + url.QueryEscape(gmapsQuery)

	extraHTML := ""
	if p.Cuisine != "" {
		extraHTML += fmt.Sprintf(`<p class="place-info text-muted">Cuisine: %s</p>`, escapeHTML(p.Cuisine))
	}
	if p.OpeningHours != "" {
		extraHTML += fmt.Sprintf(`<p class="place-info text-muted">Hours: %s</p>`, escapeHTML(p.OpeningHours))
	} else {
		extraHTML += fmt.Sprintf(`<p class="place-info text-muted">Hours: <a href="%s" target="_blank" rel="noopener noreferrer">check on Google Maps</a></p>`, gmapsViewURL)
	}
	if p.Phone != "" {
		extraHTML += fmt.Sprintf(`<p class="place-info"><a href="tel:%s">%s</a></p>`, escapeHTML(p.Phone), escapeHTML(p.Phone))
	}
	if p.Website != "" {
		extraHTML += fmt.Sprintf(`<p class="place-info"><a href="%s" target="_blank" rel="noopener noreferrer">Website</a></p>`, escapeHTML(p.Website))
	}

	return fmt.Sprintf(`<div class="place-card compact-list-item page-stack compact-stack" data-category="%s">
  <h4><a href="%s" target="_blank" rel="noopener">%s</a>%s%s</h4>
  %s%s
  <p class="place-links"><a href="%s" target="_blank" rel="noopener">Get Directions</a></p>
</div>`, escapeHTML(p.Category), gmapsViewURL, escapeHTML(p.Name), cat, distHTML, addrHTML, extraHTML, gmapsDirURL)
}

// renderTypeFilter renders category filter buttons for a set of places.
// Returns an empty string if there are fewer than 2 distinct categories.
func renderTypeFilter(places []*Place) string {
	seen := map[string]struct{}{}
	var cats []string
	for _, p := range places {
		if p.Category != "" {
			if _, ok := seen[p.Category]; !ok {
				seen[p.Category] = struct{}{}
				cats = append(cats, p.Category)
			}
		}
	}
	if len(cats) < 2 {
		return ""
	}
	sort.Strings(cats)
	var sb strings.Builder
	sb.WriteString(`<div class="places-type-filter">`)
	sb.WriteString(`<button class="type-filter-btn active" data-filter="" onclick="filterByType(this)">All</button>`)
	for _, cat := range cats {
		label := strings.ReplaceAll(cat, "_", " ")
		sb.WriteString(fmt.Sprintf(
			`<button class="type-filter-btn" data-filter="%s" onclick="filterByType(this)">%s</button>`,
			escapeHTML(cat), escapeHTML(label),
		))
	}
	sb.WriteString(`</div>`)
	return sb.String()
}

// sortPlaces sorts places in-place according to sortBy ("name" or "distance").
// Distance sort is a no-op since places are already sorted by distance from the API.
func sortPlaces(places []*Place, sortBy string) {
	if sortBy == "name" {
		sort.Slice(places, func(i, j int) bool {
			return strings.ToLower(places[i].Name) < strings.ToLower(places[j].Name)
		})
	} else {
		// Default: sort by distance (closest first); places without distance keep their order
		sort.SliceStable(places, func(i, j int) bool {
			if places[i].Distance == 0 && places[j].Distance == 0 {
				return false
			}
			if places[i].Distance == 0 {
				return false
			}
			if places[j].Distance == 0 {
				return true
			}
			return places[i].Distance < places[j].Distance
		})
	}
}

// radiusName returns a human-friendly name for a radius in metres.
func radiusName(radiusM int) string {
	switch {
	case radiusM <= 500:
		return "Nearby (~500m)"
	case radiusM <= 1000:
		return "Walking distance (~1km)"
	case radiusM <= 2000:
		return "Local area (~2km)"
	case radiusM <= 5000:
		return "City area (~5km)"
	case radiusM <= 10000:
		return "Wider city (~10km)"
	case radiusM <= 25000:
		return "Regional (~25km)"
	default:
		return "Province (~50km)"
	}
}

// jsonStr returns a JSON-encoded string for use in JavaScript
func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// escapeHTML escapes text for HTML.
//
// Delegated rather than hand-rolled. This one was correct; being correct in
// five separate copies is how the sixth comes to be wrong.
func escapeHTML(s string) string { return html.EscapeString(s) }

// billableCaller names who to charge for a places lookup, or reports that the
// request has already been refused.
//
// The rule it used to hold is now app.BillableCaller, which is where the rest
// of the instance reads it from. It lived here alone for a while, and every
// handler that did not know about it — weather, news search, web search, web
// fetch, article reading — demanded a session for calls that cost nobody
// anything.
func billableCaller(w http.ResponseWriter, r *http.Request, op string) (string, bool) {
	return app.BillableCaller(w, r, op)
}

// Category shortcuts submit the same location/radius form as a typed search.
func renderCategories() string {
	var b strings.Builder
	b.WriteString(`<div class="discovery-grid" role="group" aria-label="Explore places">`)
	for _, c := range []struct{ query, label, icon string }{
		{"restaurants", "Restaurants", "food"}, {"coffee", "Coffee", "coffee"},
		{"bakeries", "Bakeries", "food"}, {"shops", "Shopping", "shop"},
		{"parks", "Parks", "park"}, {"museums", "Museums", "museum"},
	} {
		b.WriteString(`<button type="submit" class="discovery-option" name="query" value="` + c.query + `">` + discoveryIcon(c.icon) + `<span>` + c.label + `</span></button>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func discoveryIcon(name string) string {
	paths := map[string]string{
		"pin":    `<path d="M20 10c0 6-8 12-8 12S4 16 4 10a8 8 0 1 1 16 0Z"/><circle cx="12" cy="10" r="2.5"/>`,
		"food":   `<path d="M4 3v6a3 3 0 0 0 6 0V3M7 3v18M20 3c-4 3-5 7-5 10h5M20 3v18"/>`,
		"coffee": `<path d="M3 8h14v8a4 4 0 0 1-4 4H7a4 4 0 0 1-4-4ZM17 9h2a3 3 0 0 1 0 6h-2M6 2v3M10 2v3M14 2v3"/>`,
		"shop":   `<path d="M4 7h16l1 14H3ZM8 7V5a4 4 0 0 1 8 0v2"/>`,
		"park":   `<path d="m12 2-7 9h4l-5 6h16l-5-6h4ZM12 17v5"/>`,
		"museum": `<path d="m2 8 10-6 10 6ZM4 10v9M9 10v9M15 10v9M20 10v9M2 22h20"/>`,
	}
	return `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` + paths[name] + `</svg>`
}

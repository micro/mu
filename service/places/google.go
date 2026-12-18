package places

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/settings"
)

const googlePlacesBaseURL = "https://places.googleapis.com/v1/places"

// googleFieldMask lists the fields requested from the Places API (New).
const googleFieldMask = "places.id,places.displayName,places.types,places.primaryType,places.formattedAddress,places.location,places.regularOpeningHours,places.nationalPhoneNumber,places.websiteUri"

// googleMaxResults is the maximum number of results to request from the Places API (New).
const googleMaxResults = 20

// googleAPIKey returns the Google Places API key from the environment.
func googleAPIKey() string {
	return settings.Get("GOOGLE_API_KEY")
}

// googlePlaceResult represents a single place from the Places API (New).
type googlePlaceResult struct {
	ID               string   `json:"id"`
	Types            []string `json:"types"`
	PrimaryType      string   `json:"primaryType"`
	FormattedAddress string   `json:"formattedAddress"`
	Location         struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"location"`
	DisplayName *struct {
		Text string `json:"text"`
	} `json:"displayName"`
	RegularOpeningHours *struct {
		OpenNow bool `json:"openNow"`
	} `json:"regularOpeningHours,omitempty"`
	NationalPhoneNumber string `json:"nationalPhoneNumber,omitempty"`
	WebsiteUri          string `json:"websiteUri,omitempty"`
}

type googlePlacesResponse struct {
	Places []googlePlaceResult `json:"places"`
}

// googleNearby fetches POIs near a location using the Places API (New) Nearby Search.
// Returns nil, nil when GOOGLE_API_KEY is not set.
func googleNearby(ctx context.Context, lat, lon float64, radiusM int, types ...string) ([]*Place, error) {
	key := googleAPIKey()
	if key == "" {
		return nil, nil
	}
	body := map[string]interface{}{
		"maxResultCount": googleMaxResults,
		// Rank before the provider truncates the response, not just afterwards.
		"rankPreference": "DISTANCE",
		"locationRestriction": map[string]interface{}{
			"circle": map[string]interface{}{
				"center": map[string]interface{}{
					"latitude":  lat,
					"longitude": lon,
				},
				"radius": float64(radiusM),
			},
		},
	}
	if len(types) > 0 {
		body["includedTypes"] = types
	}
	return googleDo(ctx, googlePlacesBaseURL+":searchNearby", key, body)
}

// googleSearch searches for POIs near a location matching a keyword using the
// Places API (New) Text Search. Returns nil, nil when GOOGLE_API_KEY is not set.
func googleSearch(ctx context.Context, query string, lat, lon float64, radiusM int) ([]*Place, error) {
	// Category searches need the nearest matching candidates, not a relevance shortlist.
	types := map[string][]string{"cafe": {"cafe"}, "cafes": {"cafe"}, "café": {"cafe"}, "coffee": {"cafe", "coffee_shop"}, "coffee shop": {"coffee_shop", "cafe"}, "restaurant": {"restaurant"}, "restaurants": {"restaurant"}, "pub": {"bar"}, "pharmacy": {"pharmacy"}, "supermarket": {"supermarket"}}
	if kinds := types[strings.ToLower(strings.TrimSpace(query))]; len(kinds) > 0 {
		return googleNearby(ctx, lat, lon, radiusM, kinds...)
	}

	key := googleAPIKey()
	if key == "" {
		return nil, nil
	}
	body := map[string]interface{}{
		"textQuery":      query,
		"maxResultCount": googleMaxResults,
		// Rank before the provider truncates the response, not just afterwards.
		"rankPreference": "DISTANCE",
		"locationBias": map[string]interface{}{
			"circle": map[string]interface{}{
				"center": map[string]interface{}{
					"latitude":  lat,
					"longitude": lon,
				},
				"radius": float64(radiusM),
			},
		},
	}
	return googleDo(ctx, googlePlacesBaseURL+":searchText", key, body)
}

// googleDo executes a Places API (New) POST request and returns parsed places.
func googleDo(ctx context.Context, apiURL, key string, payload interface{}) ([]*Place, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	reqBody := string(bodyBytes)

	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", key)
	req.Header.Set("X-Goog-FieldMask", googleFieldMask)

	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		app.RecordAPICall("google_places", "POST", apiURL, 0, time.Since(start), err, reqBody, "")
		return nil, fmt.Errorf("google places request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		app.RecordAPICall("google_places", "POST", apiURL, resp.StatusCode, time.Since(start), err, reqBody, "")
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		callErr := fmt.Errorf("google places returned status %d: %s", resp.StatusCode, string(respBody))
		app.RecordAPICall("google_places", "POST", apiURL, resp.StatusCode, time.Since(start), callErr, reqBody, string(respBody))
		return nil, callErr
	}

	app.RecordAPICall("google_places", "POST", apiURL, resp.StatusCode, time.Since(start), nil, reqBody, string(respBody))
	app.RecordUsage("google", "places", 3.5, nil) // Enterprise Places search, $35/1,000 requests
	app.RecordRequestCost(ctx, app.ProviderCost{Provider: "google_places", Cents: 3.5})

	var gResp googlePlacesResponse
	if err := json.Unmarshal(respBody, &gResp); err != nil {
		return nil, err
	}

	return parseGooglePlaces(gResp.Places), nil
}

// parseGooglePlaces converts Places API (New) results into Place structs.
func parseGooglePlaces(results []googlePlaceResult) []*Place {
	places := make([]*Place, 0, len(results))
	for _, r := range results {
		if r.DisplayName == nil || r.DisplayName.Text == "" {
			continue
		}
		lat := r.Location.Latitude
		lon := r.Location.Longitude
		if lat == 0 && lon == 0 {
			continue
		}

		category := r.PrimaryType
		if category == "" && len(r.Types) > 0 {
			// Filter out generic types to get the most specific category
			for _, t := range r.Types {
				if t != "point_of_interest" && t != "establishment" {
					category = t
					break
				}
			}
		}
		category = strings.ReplaceAll(category, "_", " ")

		// Whether it is open, which Google has already worked out and this was
		// dropping on the floor — regularOpeningHours has been in the field
		// mask since this file was written. See Place.Open.
		open := ""
		if r.RegularOpeningHours != nil {
			open = "closed"
			if r.RegularOpeningHours.OpenNow {
				open = "open"
			}
		}

		places = append(places, &Place{
			ID:       "gpl:" + r.ID,
			Name:     r.DisplayName.Text,
			Category: category,
			Address:  r.FormattedAddress,
			Lat:      lat,
			Lon:      lon,
			Phone:    r.NationalPhoneNumber,
			Website:  r.WebsiteUri,
			Open:     open,
		})
	}
	return places
}

package transit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"mu/internal/service"
)

// rdmStationBoard is the StationBoard response in National Rail's 20220120
// OpenAPI specification. A nil service list is valid for an empty station board.
type rdmStationBoard struct {
	LocationName string `json:"locationName"`
	CRS          string `json:"crs"`
	Messages     []struct {
		Value string `json:"Value"`
	} `json:"nrccMessages"`
	Services []struct {
		STD         string `json:"std"`
		ETD         string `json:"etd"`
		Platform    string `json:"platform"`
		Operator    string `json:"operator"`
		Cancelled   bool   `json:"isCancelled"`
		Destination []struct {
			Name string `json:"locationName"`
		} `json:"destination"`
	} `json:"trainServices"`
}

// requestRDMDepartureBoard makes a single GET with the consumer key in a
// header, never the URL. A board must match the requested station; API errors
// or malformed responses are never presented as zero trains.
func requestRDMDepartureBoard(ctx context.Context, client *http.Client, endpoint, token, crs string, rows int) (string, []train, []string, error) {
	target, err := url.JoinPath(endpoint, crs)
	if err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Invalid Rail Data Marketplace endpoint")
	}
	u, err := url.Parse(target)
	if err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Invalid Rail Data Marketplace endpoint")
	}
	q := u.Query()
	q.Set("numRows", strconv.Itoa(rows))
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Could not construct Rail Data Marketplace request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-apikey", token)
	req.Header.Set("User-Agent", "Mu/rail")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Could not reach Rail Data Marketplace")
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, nil, errRailAuth
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, nil, service.Fail(http.StatusBadGateway, fmt.Sprintf("Rail Data Marketplace returned HTTP %d", resp.StatusCode))
	}
	var board rdmStationBoard
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&board); err != nil {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Could not read the Rail Data Marketplace board")
	}
	if strings.TrimSpace(board.LocationName) == "" || !strings.EqualFold(board.CRS, crs) {
		return "", nil, nil, service.Fail(http.StatusBadGateway, "Rail Data Marketplace did not return the requested station board")
	}
	trains := make([]train, 0, len(board.Services))
	for _, item := range board.Services {
		t := train{When: item.STD, Expected: item.ETD, Platform: item.Platform, Operator: item.Operator}
		if len(item.Destination) > 0 {
			t.Where = item.Destination[0].Name
		}
		expected := strings.ToLower(strings.TrimSpace(t.Expected))
		t.Cancelled = item.Cancelled || expected == "cancelled"
		t.Late = expected != "on time" && expected != "" && !t.Cancelled
		trains = append(trains, t)
	}
	var notices []string
	for _, n := range board.Messages {
		notices = append(notices, n.Value)
	}
	return board.LocationName, trains, notices, nil
}

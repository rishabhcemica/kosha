package pricer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

const DefaultMFAPIBaseURL = "https://api.mfapi.in"

type MFAPIClient struct {
	baseURL string
	http    *http.Client
}

func NewMFAPIClient(baseURL string) *MFAPIClient {
	return &MFAPIClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type mfapiResp struct {
	Status string `json:"status"`
	Data   []struct {
		Date string `json:"date"`
		NAV  string `json:"nav"`
	} `json:"data"`
}

func (c *MFAPIClient) LatestNAV(ctx context.Context, schemeCode string) (int64, time.Time, error) {
	url := fmt.Sprintf("%s/mf/%s/latest", c.baseURL, schemeCode)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return 0, time.Time{}, fmt.Errorf("mfapi %s status %d: %s", schemeCode, resp.StatusCode, body)
	}
	var parsed mfapiResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, time.Time{}, fmt.Errorf("decode: %w", err)
	}
	if len(parsed.Data) == 0 {
		return 0, time.Time{}, fmt.Errorf("no nav data for scheme %s", schemeCode)
	}
	nav, err := strconv.ParseFloat(parsed.Data[0].NAV, 64)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("parse nav: %w", err)
	}
	pricePaise := int64(math.Round(nav * 100))
	when, err := time.Parse("02-01-2006", parsed.Data[0].Date)
	if err != nil {
		return pricePaise, time.Time{}, fmt.Errorf("parse date: %w", err)
	}
	return pricePaise, when, nil
}

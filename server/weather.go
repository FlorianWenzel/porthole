package main

// The weather for the enchanted ceiling, from open-meteo.com: free, and
// needs no account. Fetched every ten minutes for the place set on the page.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	weatherEvery = 10 * time.Minute
	// Weather older than this is no longer shown as the sky.
	weatherKeeps = 2 * time.Hour
)

type Place struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	// Where the place is, for telling several of one name apart.
	Region string `json:"region,omitempty"`
}

type Weather struct {
	// Forecast and Search are where to ask; set to the real service by
	// NewWeather, and to a pretend one in the tests.
	Forecast string
	Search   string
	Client   *http.Client

	mu        sync.Mutex
	sky       Sky
	place     Place
	fetchedAt time.Time
}

func NewWeather() *Weather {
	return &Weather{
		Forecast: "https://api.open-meteo.com/v1/forecast",
		Search:   "https://geocoding-api.open-meteo.com/v1/search",
		Client:   &http.Client{Timeout: 15 * time.Second},
	}
}

// Sky gives the weather as last fetched; not Known if there is none, or
// none recent enough.
func (w *Weather) Sky() Sky {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Since(w.fetchedAt) > weatherKeeps {
		return Sky{}
	}
	return w.sky
}

func (w *Weather) get(ctx context.Context, address string, into any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	response, err := w.Client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the weather service answered %d", response.StatusCode)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, response.Body, 1<<20)).Decode(into)
}

// Fetch gets the weather for a place and keeps it.
func (w *Weather) Fetch(ctx context.Context, place Place) error {
	query := url.Values{
		"latitude": {fmt.Sprint(place.Lat)}, "longitude": {fmt.Sprint(place.Lon)},
		"current": {"temperature_2m,weather_code,is_day,cloud_cover"},
		"daily":   {"sunrise,sunset"}, "timezone": {"auto"}, "forecast_days": {"1"},
	}
	var answer struct {
		Offset  int `json:"utc_offset_seconds"`
		Current struct {
			Temperature float64 `json:"temperature_2m"`
			Code        int     `json:"weather_code"`
			IsDay       int     `json:"is_day"`
			Clouds      float64 `json:"cloud_cover"`
		} `json:"current"`
		Daily struct {
			Sunrise []string `json:"sunrise"`
			Sunset  []string `json:"sunset"`
		} `json:"daily"`
	}
	if err := w.get(ctx, w.Forecast+"?"+query.Encode(), &answer); err != nil {
		return err
	}
	sky := Sky{Known: true, Code: answer.Current.Code, Day: answer.Current.IsDay != 0,
		Temperature: answer.Current.Temperature, Clouds: answer.Current.Clouds / 100}
	// Sunrise and sunset come in the place's own time, without saying so.
	zone := time.FixedZone("", answer.Offset)
	if len(answer.Daily.Sunrise) > 0 && len(answer.Daily.Sunset) > 0 {
		sky.Sunrise, _ = time.ParseInLocation("2006-01-02T15:04", answer.Daily.Sunrise[0], zone)
		sky.Sunset, _ = time.ParseInLocation("2006-01-02T15:04", answer.Daily.Sunset[0], zone)
	}
	w.mu.Lock()
	w.sky, w.place, w.fetchedAt = sky, place, time.Now()
	w.mu.Unlock()
	return nil
}

// Keep fetches the weather for whatever place `where` names, now and every
// ten minutes, and at once when the place changes. It does not return.
func (w *Weather) Keep(where func() Place, logf func(string, ...any), changed func()) {
	for {
		place := where()
		w.mu.Lock()
		due := place != w.place || time.Since(w.fetchedAt) >= weatherEvery
		w.mu.Unlock()
		if due {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			err := w.Fetch(ctx, place)
			cancel()
			if err != nil {
				logf("the weather for %s: %v", place.Name, err)
				// Not again at once: remember that it was tried.
				w.mu.Lock()
				if w.place != place {
					w.sky, w.fetchedAt = Sky{}, time.Time{}
				}
				w.place = place
				w.mu.Unlock()
				time.Sleep(time.Minute)
			} else {
				changed()
			}
		}
		time.Sleep(5 * time.Second)
	}
}

// Places finds the places of a name.
func (w *Weather) Places(ctx context.Context, name, lang string) ([]Place, error) {
	if lang == "" {
		lang = "en"
	}
	query := url.Values{"name": {name}, "count": {"6"}, "language": {lang}, "format": {"json"}}
	var answer struct {
		Results []struct {
			Name    string  `json:"name"`
			Lat     float64 `json:"latitude"`
			Lon     float64 `json:"longitude"`
			Admin   string  `json:"admin1"`
			Country string  `json:"country"`
		} `json:"results"`
	}
	if err := w.get(ctx, w.Search+"?"+query.Encode(), &answer); err != nil {
		return nil, err
	}
	places := []Place{}
	for _, result := range answer.Results {
		region := result.Admin
		if result.Country != "" && region != "" {
			region += ", "
		}
		places = append(places, Place{Name: result.Name, Lat: result.Lat, Lon: result.Lon, Region: region + result.Country})
	}
	return places, nil
}

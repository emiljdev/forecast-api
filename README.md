# Forecast API

This Go API returns air temperature (°C) and wind speed (m/s) at the start of an event.
The forecasts come from [MET Norway Locationforecast](https://api.met.no/weatherapi/locationforecast/2.0/documentation).

## Run locally

Run the offline demo with Go 1.27+ and Make.

```sh
git clone https://github.com/emiljdev/forecast-api.git
cd forecast-api
make run
```

For live forecasts, set `MET_CONTACT` to your email or website.

```sh
MET_CONTACT='<contact>' go run ./cmd/forecast-api
```

## Try the live API

Try two matches at the same venue in Oslo tomorrow.

```sh
tomorrow=$(date -u -d tomorrow +%F 2>/dev/null || date -u -v+1d +%F)
venue='http://127.0.0.1:8080/v1/weather?lat=59.9123&lon=10.75'

curl -sS "$venue&start=${tomorrow}T16:00:00Z"
curl -sS "$venue&start=${tomorrow}T18:00:00Z"
curl -i "$venue"
```

In live mode, the two forecasts share `checked_at` because the second request uses the cache.
The last request omits `start` and returns `400 Bad Request`.

## Run the tests

- `make test` runs tests with coverage.
- `make verify` also runs lint, race detection and the build. It requires golangci-lint v2.

## API

`GET /v1/weather` requires `lat` and `lon` in decimal degrees and `start` in UTC (RFC 3339).
The event must start within the next seven days.

Example from the demo

```json
{
  "air_temperature_c": 17,
  "wind_speed_m_s": 2,
  "forecast_at": "2026-12-18T16:00:00Z",
  "updated_at": "2026-12-17T23:00:00Z",
  "checked_at": "2026-12-17T23:24:56.698062689Z",
  "attribution": "Synthetic demo data"
}
```

Show the `attribution` with the weather. If there's no forecast (`404`) or the service is unavailable (`503`), hide the weather.

## Why use the start time?

The event page shows one forecast, so I chose the one closest to the start. Ties go to the earlier forecast.
[Forecast times](https://docs.api.met.no/doc/locationforecast/datamodel.html) can be six hours apart, so I allow a gap of up to three hours.

## The two-hour limit

I count two hours from the last successful check with MET (`checked_at`).
A `304 Not Modified` from MET renews `checked_at` and keeps the original publication time (`updated_at`).

MET asks for 30 minutes between identical requests in the Nordic region and three hours elsewhere.
For Sydney, a check at 09:00 UTC lets us show the forecast until 11:00.
The API then returns `404` until the next successful check at 12:00 or later.

## 80 views per second

The service caches forecasts by location, using coordinates truncated to four decimal places.
Events at the same location share one MET request. Fresh forecasts stay available during a refresh.

The [traffic test](internal/metno/client_test.go) simulates 80 views per second for ten seconds.
With eight views per location, all 800 requests succeed with 100 simulated MET calls.
I limited calls to 15 per second on average to stay below [MET's limit](https://api.met.no/doc/TermsOfService) of 20.
If every view needs a new location, some requests get `503`.

## Deployment

I'd start with one instance behind the app's gateway and track cache hits, MET calls and errors.
A restart clears the in-memory cache. Before adding more instances, I'd share the cache and rate limit across them.

## How I used Codex

I used Codex to write the code and tests. [AGENTS.md](AGENTS.md) lists the project rules.

I dropped `next_check_at` during review. The `Retry-After` header already tells the app when to retry a `503`.

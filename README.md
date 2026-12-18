# Forecast API

This Go API returns air temperature (°C) and wind speed (m/s) at the start of an event.
It uses [MET Norway Locationforecast](https://api.met.no/weatherapi/locationforecast/2.0/documentation).

## Run locally

Start the offline demo with Go 1.27+ and Make.

```sh
git clone https://github.com/emiljdev/forecast-api.git
cd forecast-api
make run
```

Get tomorrow's forecast for Oslo.

```sh
tomorrow=$(date -u -d tomorrow +%F 2>/dev/null || date -u -v+1d +%F)
curl "http://localhost:8080/v1/weather?lat=59.91&lon=10.75&start=${tomorrow}T16:00:00Z"
```

The demo always returns **17 °C** and **2 m/s**.

For live forecasts, replace `make run` with the command below. Use your email or website for `MET_CONTACT`.

```sh
MET_CONTACT='<contact>' go run ./cmd/forecast-api
```

## Run the tests

- `make test` runs tests with coverage.
- `make verify` also runs lint, race detection and the build. It requires golangci-lint v2.

## API

`GET /v1/weather` requires `lat` and `lon` in decimal degrees and `start` in UTC (RFC 3339).
The event must start within the next seven days. Missing or invalid parameters return `400`.
The API picks the closest forecast within three hours of the start time.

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

Show `attribution` with the forecast. On `404` or `503`, hide the weather.

## How it works

At 80 event views per second, asking MET for a forecast on every view would exceed [MET's limit](https://api.met.no/doc/TermsOfService).
The API caches forecasts by location so events at the same venue can share one request.

With eight views per venue, the [traffic test](internal/metno/client_test.go) needed just 10 requests to MET per second.
If too many new locations come in at once, some requests get `503`.

The API can reuse a forecast for two hours after MET last confirmed it.
For some locations, [MET asks for three hours between checks](https://api.met.no/weatherapi/locationforecast/2.0/documentation).
That leaves an hour when the app has to hide the weather.

The cache and request limit live in memory. Start with one instance behind the app's gateway.
If you add more instances, share the cache and limit across them.

## Use of AI

The implementation was fully agentic. Codex followed my instructions on what to change and how to implement it.

Codex used `make test` and `make verify` to check its work and fix issues along the way.
[GitHub Actions](.github/workflows/verify.yml) runs the same checks on every push.

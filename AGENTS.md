# Forecast API

This Go service returns the temperature and wind speed at the start of an event.
It uses [MET Norway Locationforecast](https://api.met.no/weatherapi/locationforecast/2.0/documentation).

## Development

Use Go 1.27 or later and golangci-lint v2.

- Run `make test` during development.
- Run `make verify` before you finish.
- Use `make run` to start the offline demo.
- Ask before adding a dependency.

## Project structure

- `cmd/forecast-api` starts and stops the service.
- `internal/api` handles HTTP requests and responses.
- `internal/geo` parses coordinates and truncates them to four decimal places.
- `internal/weather` owns the event rules and forecast selection.
- `internal/metno` handles MET requests, caching and rate limits.

## Constraints

- Use UTC for all timestamps.
- Keep the publication time separate from the last successful check.
- Never serve a forecast more than two hours after the last successful check.
- Follow the [MET Norway terms of service](https://api.met.no/doc/TermsOfService).
- Do not log coordinates or request URLs.

## Testing

Use a local HTTP server or a fake transport for MET requests.
Never contact MET in tests or benchmarks.

Use `testing/synctest` for time-dependent behaviour.
Keep tests close to the code they exercise.

# pollbox

A small poll service: create a poll, vote on it, read its results. Polls
live in memory, in one instance. Go standard library only.

Run it: `go run ./cmd/pollbox` (listens on `127.0.0.1:8080`, or
`POLLBOX_ADDR`). Test it: `go test ./...`.

| Request | Answer |
|---|---|
| `POST /polls` `{"question": "...", "options": ["...", "..."]}` | 201 `{"id": "..."}`; 400 for 2 to 10 options of 1 to 200 characters not met |
| `GET /polls/{id}` | 200 `{"id", "question", "results": [{"option", "votes"}]}`; 404 |
| `POST /polls/{id}/votes` `{"option": <index>}` | 204; 400 for an unknown option; 404 |
| `GET /healthz` | 204 |

Layout (Clean Architecture): `internal/domain` (polls and their rules),
`internal/application` (use cases and the store port),
`internal/infrastructure` (the in-memory store, ids), `internal/interface/httpapi`
(the JSON API), `cmd/pollbox` (wiring).

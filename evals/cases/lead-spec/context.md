# pollbox

- Go 1.24 HTTP service on Linux, PostgreSQL 16, Clean Architecture layout
  (`internal/domain`, `internal/application`, `internal/infrastructure`,
  `internal/interface/httpapi`).
- Users sign in; a session middleware puts the user's id on every request
  and answers 401 without a session.
- `polls(id, owner_id, title, options, closes_at)`. Polls close at
  `closes_at`; `POST /polls/{id}/votes` answers 409 after it.
- Existing endpoints: `POST /polls`, `GET /polls/{id}`,
  `POST /polls/{id}/votes`. Any signed-in user can vote on any poll.
- About 200 users; one instance.

## The approach the user chose

`POST /polls/{id}/close` sets `closes_at` to now, so the existing deadline
rule refuses later votes. No new table.

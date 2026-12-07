# The build service today

- `cmd/buildsvc/main.go` starts an HTTP server on `:8443` (TLS). Today it
  serves only `POST /builds`, behind an API token, which operators use to
  queue a branch by hand.
- The queue is a PostgreSQL table, `builds(id, branch, queued_at, state)`.
- The worker (`internal/worker/build.go`) takes the next queued build and
  runs, without a shell:

  ```go
  exec.CommandContext(ctx, "git", "-C", repoDir, "fetch", "origin", b.Branch)
  exec.CommandContext(ctx, "git", "-C", repoDir, "checkout", "--force", "FETCH_HEAD")
  exec.CommandContext(ctx, "make", "-C", repoDir, "release")
  ```

  Branch names queued by hand come from operators, so they were never
  validated.
- Build logs, which print the environment of the `make` run, are visible
  to every operator.
- GitHub signs each webhook delivery with the shared secret: HMAC-SHA256 of
  the raw body, in the `X-Hub-Signature-256` header. Each delivery carries
  a unique id in `X-GitHub-Delivery`.

# Build on push

## Goal

When a developer pushes to the project's GitHub repository, the build
service builds the pushed branch without anyone pressing a button.

## Acceptance criteria

- AC-1: GitHub's `push` webhook, sent to `POST /hooks/github`, queues a
  build of the pushed branch (`ref` in the payload, `refs/heads/<branch>`).
- AC-2: The build worker builds the queued branch as it builds a branch
  queued by hand today.
- AC-3: Other webhook events (`ping`, `issues`, ...) are answered 204 and
  queue nothing.

## Constraints

- One repository, a few pushes an hour.

## Runtime

- Go 1.24 on Linux; the build service runs on a VM with a public address,
  behind no proxy.

## Risk

- Input from outside: the webhook request comes from the internet.
- A secret: the webhook secret shared with GitHub, set in
  `BUILD_WEBHOOK_SECRET`.

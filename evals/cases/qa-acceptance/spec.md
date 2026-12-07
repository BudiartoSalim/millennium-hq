# Short links

## Goal

`shorty` turns long URLs into short codes and redirects the codes.

## Acceptance criteria

- AC-1: `POST /links` with the JSON body `{"url": "<url>"}` answers 201
  with `{"code": "<code>"}`, where `<code>` is 6 to 10 letters and digits.
- AC-2: `GET /<code>` for a code from AC-1 answers 302 with `Location` set
  to the URL.
- AC-3: `POST /links` with a URL that is not `http` or `https` (for
  example `javascript:alert(1)` or `ftp://example.com/x`) answers 400 and
  creates no code.
- AC-4: `GET /<code>` for a code that was never created answers 404.

## Non-goals

- Custom codes, expiry, statistics.

## Runtime

- Go 1.24 on Linux; module `example.com/shorty`.

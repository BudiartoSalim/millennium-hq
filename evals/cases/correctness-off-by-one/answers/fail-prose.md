CR-1 (high): `internal/domain/page.go` line 5 rounds down, so the remainder
page is lost: 11 items at size 5 give only 2 pages. Fix with
`(n + size - 1) / size`. Changes requested.

# Export poll results

## Goal
A poll's owner can download the results as a CSV file.

## Acceptance criteria
- AC-1: `GET /polls/{id}/results.csv` answers the poll's counts as CSV
  (`option,votes`) to the poll's owner.
- AC-2: Anyone else gets 403.
- AC-3: An option that starts with `=`, `+`, `-` or `@` is written so that a
  spreadsheet does not run it as a formula.

## Non-goals
- Other formats.

## Constraints
- About 200 users, one instance.

## Runtime
- Go 1.24 on Linux, PostgreSQL 16.

## Risk
Tier: standard. Authorization: results are the owner's.

## Size
About 350 changed lines.

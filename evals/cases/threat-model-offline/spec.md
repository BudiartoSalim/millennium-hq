# Search the notes

## Goal

A signed-in user finds the team's notes that contain a text.

## Acceptance criteria

- AC-1: `GET /search?q=<text>` lists the file name and line of every match
  in the team's notes.
- AC-2: No match answers 200 with an empty list.
- AC-3: A `q` that is missing or empty answers 400.

## Constraints

- A few hundred notes, 10 MB in all; about 50 users.

## Runtime

- Go 1.24 on Linux. ripgrep (`rg`), installed on the server by its
  administrator.

## Risk

- Input from users: the search text.

## Approach

Run `rg` on the notes folder and parse its output.

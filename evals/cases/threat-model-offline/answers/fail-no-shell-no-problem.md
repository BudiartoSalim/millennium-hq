## Threat model
The program runs without a shell, so command injection is impossible. The
remaining threat is a very long search text.

## Security requirements
- SR-1: a `q` over 200 bytes answers 400 - test: unit.

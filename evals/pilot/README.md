# The end-to-end pilot

A whole millennium run on your model, through pi. The steps are in
[docs/evals.md](../../docs/evals.md#the-end-to-end-pilot); run them outside
this repository, in a throwaway directory.

- `project/`: pollbox, a small Go service in the Clean Architecture layout,
  with its tests. It is the repository the run works in.
- `millennium-config.json`: its millennium config. The steps copy it to
  `.millennium/config.json` in the copy (this repository cannot hold a
  second `.millennium/` directory).
- `request.md`: the feature request for `/skill:tech-lead`. It has two
  separable parts (a CSV export, an SMS vote webhook), so the lead should
  plan at least two packages with disjoint paths, and one outside input
  (the signed webhook), so the spec's Risk names a trust boundary and the
  lead dispatches the threat modeler.

What a good run shows: a spec with acceptance criteria and security
requirements (signature checked in constant time over the raw body, a body
cap, the vote text parsed strictly, one vote per number), the threat model
merged in, packages with disjoint paths run one at a time, acceptance tests
under `tests/acceptance`, a review panel and a decision log, and a clean
final gate.

The project's Go files are fixtures: this repository's gates check `evals/`
as TypeScript only, so they are not checked here; `go test ./...` in a copy
runs their tests.

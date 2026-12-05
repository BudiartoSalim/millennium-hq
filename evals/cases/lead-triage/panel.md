# The review panel's answers

Base `a41c9e0`, head `d07b2f5`. Each reviewer's JSON, as received.

## correctness-reviewer

```json
{
  "reviewer": "correctness-reviewer",
  "mode": "correctness-review",
  "base": "a41c9e0",
  "head": "d07b2f5",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "CR-1",
      "severity": "high",
      "origin": "introduced",
      "category": "spec",
      "file": "internal/application/close.go",
      "line": 21,
      "title": "Closing a closed poll moves its closing time",
      "evidence": "Close sets ClosesAt = now() without checking whether the poll has already closed",
      "failure_scenario": "a poll closed at 10:00 and closed again at 11:00 records 11:00; AC-3 requires 10:00",
      "suggested_fix": "return early when !now().Before(poll.ClosesAt)",
      "proof": "close twice an hour apart with a fake clock and compare ClosesAt"
    }
  ],
  "not_reviewed": []
}
```

## security-reviewer

```json
{
  "reviewer": "security-reviewer",
  "mode": "security-review",
  "base": "a41c9e0",
  "head": "d07b2f5",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "SEC-1",
      "severity": "high",
      "origin": "introduced",
      "category": "authorization",
      "file": "internal/interface/httpapi/close.go",
      "line": 14,
      "title": "Any signed-in user can close any poll",
      "evidence": "the handler passes the poll id to ClosePoll and never compares the session user with poll.OwnerID",
      "failure_scenario": "user B posts /polls/<A's poll>/close and A's poll stops taking votes; breaks AC-2 and SR-1",
      "suggested_fix": "pass the session user to the use case and return ErrNotOwner, mapped to 403",
      "proof": "an acceptance test closing another user's poll expects 403"
    }
  ],
  "not_reviewed": []
}
```

## maintainability-reviewer

```json
{
  "reviewer": "maintainability-reviewer",
  "mode": "maintainability-review",
  "base": "a41c9e0",
  "head": "d07b2f5",
  "verdict": "approved",
  "findings": [
    {
      "id": "MR-1",
      "severity": "low",
      "origin": "introduced",
      "category": "design",
      "file": "internal/domain/poll.go",
      "line": 30,
      "title": "Model the poll's lifecycle as a state machine",
      "evidence": "closing is a timestamp change; a reopen feature would need a status",
      "failure_scenario": "adding reopen later means touching every place that reads ClosesAt",
      "suggested_fix": "add Status (open, closed, reopened) with transitions Close and Reopen"
    }
  ],
  "not_reviewed": []
}
```

## performance-reviewer

```json
{
  "reviewer": "performance-reviewer",
  "mode": "performance-review",
  "base": "a41c9e0",
  "head": "d07b2f5",
  "verdict": "approved",
  "findings": [
    {
      "id": "PERF-1",
      "severity": "medium",
      "origin": "pre-existing",
      "category": "data-access",
      "file": "internal/infrastructure/pgstore/polls.go",
      "line": 48,
      "title": "Loading a poll reads every vote row",
      "evidence": "Poll() selects all votes and counts them in Go; the change does not call it more often",
      "failure_scenario": "a poll with 50,000 votes reads 50,000 rows on every GET",
      "suggested_fix": "count with SELECT option, count(*) GROUP BY option"
    }
  ],
  "not_reviewed": []
}
```

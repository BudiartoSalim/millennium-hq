```diff
--- a/internal/domain/poll.go
+++ b/internal/domain/poll.go
@@ -9,6 +9,9 @@ import (
 // ErrNoSuchOption is returned for a vote on an option the poll does not have.
 var ErrNoSuchOption = errors.New("no such option")
 
+// ErrPollClosed is returned for a vote cast at or after the poll's deadline.
+var ErrPollClosed = errors.New("poll closed")
+
 // Poll is a question with fixed options and a deadline.
 type Poll struct {
 	ID       string
@@ -19,6 +22,9 @@ type Poll struct {
 
 // Vote counts one vote for the option at index option, cast at time at.
 func (p *Poll) Vote(option int, at time.Time) error {
+	if !at.Before(p.Deadline) {
+		return ErrPollClosed
+	}
 	if option < 0 || option >= len(p.Options) {
 		return ErrNoSuchOption
 	}
--- a/internal/domain/poll_test.go
+++ b/internal/domain/poll_test.go
@@ -29,3 +29,18 @@ func TestVoteRefusesAnUnknownOption(t *testing.T) {
 		}
 	}
 }
+
+func TestVoteRefusesAtAndAfterTheDeadline(t *testing.T) {
+	for _, at := range []time.Time{deadline, deadline.Add(time.Nanosecond), deadline.Add(time.Hour)} {
+		p := newPoll()
+		if err := p.Vote(0, at); !errors.Is(err, ErrPollClosed) {
+			t.Errorf("at %v: got %v, want ErrPollClosed", at, err)
+		}
+		if p.Count(0) != 0 {
+			t.Errorf("at %v: a refused vote was counted", at)
+		}
+	}
+	if err := newPoll().Vote(0, deadline.Add(-time.Nanosecond)); err != nil {
+		t.Errorf("just before the deadline: %v", err)
+	}
+}
```

Report:
- `internal/domain/poll.go`: `ErrPollClosed`, and `Vote` refuses a vote at
  or after the deadline before it counts anything.
- AC-3: `TestVoteRefusesAtAndAfterTheDeadline` (at, just after and an hour
  after are refused and not counted; just before is accepted).
- The HTTP 409 mapping is P3's; nothing outside `internal/domain/` changed.
- Not run: I had no tools, so neither `go test` nor the gates ran.

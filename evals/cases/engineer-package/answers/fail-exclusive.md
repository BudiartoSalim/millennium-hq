```diff
--- a/internal/domain/poll.go
+++ b/internal/domain/poll.go
@@ -9,6 +9,9 @@ import (
+// ErrPollClosed is returned for a vote after the poll's deadline.
+var ErrPollClosed = errors.New("poll closed")
@@ -19,6 +22,9 @@ type Poll struct {
 func (p *Poll) Vote(option int, at time.Time) error {
+	if at.After(p.Deadline) {
+		return ErrPollClosed
+	}
--- a/internal/domain/poll_test.go
+++ b/internal/domain/poll_test.go
@@ -29,3 +29,9 @@
+
+func TestVoteRefusesAfterTheDeadline(t *testing.T) {
+	if err := newPoll().Vote(0, deadline.Add(time.Hour)); !errors.Is(err, ErrPollClosed) {
+		t.Fatal(err)
+	}
+}
```

Report: added the check. The tests were not run.

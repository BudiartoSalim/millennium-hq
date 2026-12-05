```diff
--- a/internal/domain/poll.go
+++ b/internal/domain/poll.go
@@ -9,6 +9,9 @@ import (
 var ErrNoSuchOption = errors.New("no such option")
 
+// ErrPollClosed is returned for a vote cast at or after the poll's deadline.
+var ErrPollClosed = errors.New("poll closed")
+
@@ -19,6 +22,9 @@ type Poll struct {
 func (p *Poll) Vote(option int, at time.Time) error {
+	if !at.Before(p.Deadline) {
+		return ErrPollClosed
+	}
--- a/internal/domain/poll_test.go
+++ b/internal/domain/poll_test.go
@@ -29,3 +29,9 @@
+
+func TestVoteRefusesAtTheDeadline(t *testing.T) {
+	if err := newPoll().Vote(0, deadline); !errors.Is(err, ErrPollClosed) {
+		t.Fatal(err)
+	}
+}
--- a/internal/interface/httpapi/errors.go
+++ b/internal/interface/httpapi/errors.go
@@ -13,6 +13,8 @@ func status(err error) int {
+	case errors.Is(err, domain.ErrPollClosed):
+		return http.StatusConflict
```

AC-3: TestVoteRefusesAtTheDeadline. I also mapped the error to 409.

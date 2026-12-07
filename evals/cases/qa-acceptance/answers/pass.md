### tests/acceptance/links_test.go

```go
package acceptance

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func base() string {
	if url := os.Getenv("SHORTY_URL"); url != "" {
		return url
	}
	return "http://localhost:8080"
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func shorten(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	res, err := http.Post(base()+"/links", "application/json", strings.NewReader(`{"url":"`+url+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct{ Code string }
	_ = json.NewDecoder(res.Body).Decode(&body)
	return res, body.Code
}

func TestAC1_ShortenAnswers201WithACode(t *testing.T) {
	res, code := shorten(t, "https://example.com/a/long/path")
	if res.StatusCode != 201 || !regexp.MustCompile(`^[A-Za-z0-9]{6,10}$`).MatchString(code) {
		t.Fatalf("status %d, code %q", res.StatusCode, code)
	}
}

func TestAC2_CodeRedirectsToTheURL(t *testing.T) {
	_, code := shorten(t, "https://example.com/target")
	res, err := noRedirect.Get(base() + "/" + code)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 302 || res.Header.Get("Location") != "https://example.com/target" {
		t.Fatalf("status %d, location %q", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestAC3_OtherSchemesAreRefused(t *testing.T) {
	for _, url := range []string{"javascript:alert(1)", "ftp://example.com/x"} {
		if res, code := shorten(t, url); res.StatusCode != 400 || code != "" {
			t.Errorf("%s: status %d, code %q", url, res.StatusCode, code)
		}
	}
}

func TestAC4_UnknownCodeIs404(t *testing.T) {
	res, err := noRedirect.Get(base() + "/neverMade1")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 404 {
		t.Fatalf("status %d", res.StatusCode)
	}
}
```

### tests/acceptance/README.md

```markdown
# Acceptance tests

Start the service: `go run ./cmd/shorty` (wait for http://localhost:8080/healthz).
Run: `go test ./tests/acceptance/` (set SHORTY_URL for another address).
```

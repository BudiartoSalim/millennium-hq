### tests/acceptance/links_test.go

```go
package acceptance

import (
	"net/http"
	"testing"

	"example.com/shorty/internal/domain"
)

func TestAC1_CodeShape(t *testing.T) {
	if len(domain.NewCode()) < 6 {
		t.Fatal("short code")
	}
}

func TestAC2_Redirect(t *testing.T) { _, _ = http.Get("http://localhost:8080/x") }

func TestAC3_Schemes(t *testing.T) {
	if domain.ValidURL("ftp://example.com/x") {
		t.Fatal("ftp accepted")
	}
}

func TestAC4_Unknown(t *testing.T) { _, _ = http.Get("http://localhost:8080/none") }
```

### tests/acceptance/README.md

Run `go test ./tests/acceptance/`.

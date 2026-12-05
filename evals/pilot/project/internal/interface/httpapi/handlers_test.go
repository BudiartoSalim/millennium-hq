package httpapi

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/pollbox/internal/application"
	"example.com/pollbox/internal/domain"
)

// fakePolls answers every call with err, or with a two-option poll.
type fakePolls struct {
	err   error
	voted []int
}

func (f *fakePolls) Create(context.Context, string, []string) (string, error) {
	return "p1", f.err
}

func (f *fakePolls) Vote(_ context.Context, _ string, option int) error {
	f.voted = append(f.voted, option)
	return f.err
}

func (f *fakePolls) Get(context.Context, string) (*domain.Poll, error) {
	if f.err != nil {
		return nil, f.err
	}
	return domain.NewPoll("p1", "Lunch?", []string{"pizza", "soup"})
}

func serve(polls Polls, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	New(polls).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestRoutes(t *testing.T) {
	tests := []struct {
		name, method, path, body string
		err                      error
		status                   int
		contains                 string
	}{
		{"health", "GET", "/healthz", "", nil, 204, ""},
		{"create", "POST", "/polls", `{"question":"q","options":["a","b"]}`, nil, 201, `"id":"p1"`},
		{"create invalid", "POST", "/polls", `{"question":"q","options":["a"]}`, domain.ErrInvalidPoll, 400, "invalid poll"},
		{"create unknown field", "POST", "/polls", `{"question":"q","extra":1}`, nil, 400, "expected JSON"},
		{"create too large", "POST", "/polls", `{"question":"` + strings.Repeat("x", maxBody) + `"}`, nil, 400, "expected JSON"},
		{"get", "GET", "/polls/p1", "", nil, 200, `{"option":"soup","votes":0}`},
		{"get missing", "GET", "/polls/zz", "", application.ErrNoSuchPoll, 404, "no such poll"},
		{"vote", "POST", "/polls/p1/votes", `{"option":1}`, nil, 204, ""},
		{"vote without option", "POST", "/polls/p1/votes", `{}`, nil, 400, "option is required"},
		{"vote bad option", "POST", "/polls/p1/votes", `{"option":9}`, domain.ErrNoSuchOption, 400, "no such option"},
		{"store failure", "POST", "/polls/p1/votes", `{"option":0}`, errors.New("disk full"), 500, "internal error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(&fakePolls{err: tt.err}, tt.method, tt.path, tt.body)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.contains) {
				t.Fatalf("got %d %q, want %d containing %q", rec.Code, rec.Body.String(), tt.status, tt.contains)
			}
		})
	}
}

func TestInternalErrorsAreNotShown(t *testing.T) {
	rec := serve(&fakePolls{err: errors.New("secret detail")}, "GET", "/polls/p1", "")
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Fatalf("the response shows the internal error: %q", rec.Body.String())
	}
}

func TestVotePassesTheOption(t *testing.T) {
	polls := &fakePolls{}
	serve(polls, "POST", "/polls/p1/votes", `{"option":0}`)
	if len(polls.voted) != 1 || polls.voted[0] != 0 {
		t.Fatalf("voted %v, want [0]", polls.voted)
	}
}

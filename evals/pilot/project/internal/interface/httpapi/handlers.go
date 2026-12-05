// Package httpapi serves pollbox's JSON API over HTTP.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"example.com/pollbox/internal/application"
	"example.com/pollbox/internal/domain"
)

// maxBody caps every request body.
const maxBody = 64 << 10

// Polls is what the handlers need from the use cases.
type Polls interface {
	Create(ctx context.Context, question string, options []string) (string, error)
	Vote(ctx context.Context, id string, option int) error
	Get(ctx context.Context, id string) (*domain.Poll, error)
}

// New returns the API's routes.
func New(polls Polls) http.Handler {
	h := handlers{polls: polls}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /polls", h.create)
	mux.HandleFunc("GET /polls/{id}", h.get)
	mux.HandleFunc("POST /polls/{id}/votes", h.vote)
	return mux
}

type handlers struct{ polls Polls }

type createRequest struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

type voteRequest struct {
	Option *int `json:"option"`
}

type result struct {
	Option string `json:"option"`
	Votes  int    `json:"votes"`
}

type pollResponse struct {
	ID       string   `json:"id"`
	Question string   `json:"question"`
	Results  []result `json:"results"`
}

func (h handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if !decode(w, r, &req) {
		return
	}
	id, err := h.polls.Create(r.Context(), req.Question, req.Options)
	if err != nil {
		fail(w, err)
		return
	}
	write(w, http.StatusCreated, map[string]string{"id": id})
}

func (h handlers) get(w http.ResponseWriter, r *http.Request) {
	poll, err := h.polls.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	resp := pollResponse{ID: poll.ID, Question: poll.Question}
	for _, res := range poll.Results() {
		resp.Results = append(resp.Results, result{Option: res.Option, Votes: res.Votes})
	}
	write(w, http.StatusOK, resp)
}

func (h handlers) vote(w http.ResponseWriter, r *http.Request) {
	var req voteRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Option == nil {
		http.Error(w, "option is required", http.StatusBadRequest)
		return
	}
	if err := h.polls.Vote(r.Context(), r.PathValue("id"), *req.Option); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decode reads a bounded JSON body with no unknown fields, answering 400
// itself when it cannot.
func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		http.Error(w, "the body is not the expected JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrNoSuchPoll):
		http.Error(w, "no such poll", http.StatusNotFound)
	case errors.Is(err, domain.ErrInvalidPoll), errors.Is(err, domain.ErrNoSuchOption):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		log.Printf("pollbox: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("pollbox: write response: %v", err)
	}
}

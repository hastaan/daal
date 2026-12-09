package ghpages

// How far a failed Put got (lane 2G, G2).

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"daal/publisher/deploy/freshness"
)

func stageOf(err error) freshness.PutStage {
	var pe *freshness.PutError
	if errors.As(err, &pe) {
		return pe.Stage
	}
	return 0
}

func stageBackend(t *testing.T, h http.HandlerFunc) *Backend {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	b, err := New(Config{Owner: "o", Repo: "r", Path: "freshness.json", PAT: []byte("token"),
		PublicReadURL: "https://o.github.io/r/freshness.json"})
	if err != nil {
		t.Fatal(err)
	}
	b.cfg.HTTPClient = &http.Client{Transport: rewritingTransport{base: ts.URL}}
	return b
}

func TestPut_StageOfAFailure(t *testing.T) {
	puts := 0
	getFails := stageBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts++
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	if err := getFails.Put(context.Background(), []byte("x")); stageOf(err) != freshness.PutNotSent || puts != 0 {
		t.Fatalf("GET 500: %v (stage %d, puts %d), want NotSent", err, stageOf(err), puts)
	}

	refused := stageBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, `{"message":"sha wasn't supplied"}`, http.StatusUnprocessableEntity)
	})
	if err := refused.Put(context.Background(), []byte("x")); stageOf(err) != freshness.PutRefused {
		t.Fatalf("PUT 422: %v (stage %d), want Refused", err, stageOf(err))
	}

	// A 5xx on the PUT may come after the commit was made: not proof.
	busy := stageBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
	})
	if err := busy.Put(context.Background(), []byte("x")); err == nil || stageOf(err) != 0 {
		t.Fatalf("PUT 503: %v (stage %d), want an unmarked error", err, stageOf(err))
	}

	lost := stageBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	if err := lost.Put(context.Background(), []byte("x")); err == nil || stageOf(err) != 0 {
		t.Fatalf("PUT lost: %v (stage %d), want an unmarked error", err, stageOf(err))
	}
}

package r2

// How far a failed Put got (lane 2G, G2): a refusal is Refused, a
// failure before the PUT is NotSent, a lost answer is left unmarked (the
// bucket may hold the object).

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

func stageBackend(t *testing.T, h http.HandlerFunc, secret []byte) *Backend {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	b, err := New(Config{AccountID: "acc", Bucket: "bucket", ObjectKey: "freshness.json",
		AccessKeyID: "AKIA_TEST", SecretAccessKey: secret,
		PublicReadURL: "https://cdn.example.com/freshness.json",
		HTTPClient:    &http.Client{Transport: rewriteR2{base: ts.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPut_StageOfAFailure(t *testing.T) {
	refused := stageBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "AccessDenied", http.StatusForbidden)
	}, []byte("secret"))
	if err := refused.Put(context.Background(), []byte("x")); stageOf(err) != freshness.PutRefused {
		t.Fatalf("403: %v (stage %d), want Refused", err, stageOf(err))
	}

	// A 5xx can come from a front after the bucket stored the object:
	// not proof, so sent with no answer heard.
	busy := stageBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
	}, []byte("secret"))
	if err := busy.Put(context.Background(), []byte("x")); err == nil || stageOf(err) != 0 {
		t.Fatalf("503: %v (stage %d), want an unmarked error", err, stageOf(err))
	}

	lost := stageBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}, []byte("secret"))
	if err := lost.Put(context.Background(), []byte("x")); err == nil || stageOf(err) != 0 {
		t.Fatalf("closed connection: %v (stage %d), want an unmarked error", err, stageOf(err))
	}

	called := false
	noSecret := stageBackend(t, func(http.ResponseWriter, *http.Request) { called = true }, nil)
	if err := noSecret.Put(context.Background(), []byte("x")); stageOf(err) != freshness.PutNotSent || called {
		t.Fatalf("no secret: %v (stage %d, called %v), want NotSent", err, stageOf(err), called)
	}
}

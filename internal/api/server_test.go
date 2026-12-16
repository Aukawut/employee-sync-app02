package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"employee-sync/internal/syncer"
)

type fakeRunner struct {
	busy    bool
	gotDry  bool
	last    *syncer.Report
	calls   int
	failErr string
}

func (f *fakeRunner) Run(_ context.Context, _ string, dry bool) (*syncer.Report, error) {
	if f.busy {
		return nil, syncer.ErrBusy
	}
	f.calls++
	f.gotDry = dry
	f.last = &syncer.Report{Inserted: 2, DryRun: dry, Err: f.failErr}
	return f.last, nil
}
func (f *fakeRunner) Last() *syncer.Report { return f.last }
func (f *fakeRunner) Running() bool        { return f.busy }

func do(h http.Handler, method, path, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSyncRequiresKey(t *testing.T) {
	r := &fakeRunner{}
	h := Handler(r, "secret", nil)
	for _, key := range []string{"", "wrong"} {
		if rec := do(h, "POST", "/api/sync", key); rec.Code != http.StatusUnauthorized {
			t.Fatalf("key %q: got %d", key, rec.Code)
		}
	}
	if r.calls != 0 {
		t.Fatal("sync ran without valid key")
	}
	if rec := do(h, "GET", "/api/sync/last", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("last without key: %d", rec.Code)
	}
}

func TestSyncOK(t *testing.T) {
	r := &fakeRunner{}
	h := Handler(r, "secret", nil)
	rec := do(h, "POST", "/api/sync?dry_run=true", "secret")
	if rec.Code != http.StatusOK || !r.gotDry {
		t.Fatalf("code %d dry %v", rec.Code, r.gotDry)
	}
	var rep syncer.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rep.Inserted != 2 {
		t.Fatalf("body %s", rec.Body)
	}
	if rec := do(h, "GET", "/api/sync/last", "secret"); rec.Code != http.StatusOK {
		t.Fatalf("last: %d", rec.Code)
	}
}

func TestSyncFatalErrorIs500(t *testing.T) {
	h := Handler(&fakeRunner{failErr: "source returned 0 rows"}, "secret", nil)
	if rec := do(h, "POST", "/api/sync", "secret"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestSyncBusy(t *testing.T) {
	h := Handler(&fakeRunner{busy: true}, "secret", nil)
	if rec := do(h, "POST", "/api/sync", "secret"); rec.Code != http.StatusConflict {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestHealthAndWrongMethod(t *testing.T) {
	h := Handler(&fakeRunner{}, "secret", nil)
	if rec := do(h, "GET", "/api/health", ""); rec.Code != http.StatusOK {
		t.Fatalf("health %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/sync", "secret"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/sync should be 405, got %d", rec.Code)
	}
}

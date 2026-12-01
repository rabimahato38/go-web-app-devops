// Test the main function

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMain(t *testing.T) {
	req, err := http.NewRequest("GET", "/home", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(homePage)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	// Just verify the code not html content
	expected := "text/html; charset=utf-8"
	if contentType := rr.Header().Get("Content-Type"); contentType != expected {
		t.Errorf("handler returned unexpected content type: got %v want %v",
			contentType, expected)
	}
}

func TestHealthz(t *testing.T) {
	rr := httptest.NewRecorder()
	newMux().ServeHTTP(rr, httptest.NewRequest("GET", "/healthz", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("/healthz: got %d want 200", rr.Code)
	}
}

func TestReadyz(t *testing.T) {
	t.Cleanup(func() { shuttingDown.Store(false) })

	rr := httptest.NewRecorder()
	newMux().ServeHTTP(rr, httptest.NewRequest("GET", "/readyz", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("/readyz when ready: got %d want 200 (%s)", rr.Code, rr.Body)
	}

	// During shutdown readiness must fail, so the pod leaves Service endpoints...
	shuttingDown.Store(true)
	rr = httptest.NewRecorder()
	newMux().ServeHTTP(rr, httptest.NewRequest("GET", "/readyz", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("/readyz when shutting down: got %d want 503", rr.Code)
	}

	// ...while liveness stays OK, so the kubelet does not restart it mid-drain.
	rr = httptest.NewRecorder()
	newMux().ServeHTTP(rr, httptest.NewRequest("GET", "/healthz", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("/healthz when shutting down: got %d want 200", rr.Code)
	}
}

func TestReadyzMissingFile(t *testing.T) {
	orig := requiredFiles
	t.Cleanup(func() { requiredFiles = orig })
	requiredFiles = append([]string{}, orig...)
	requiredFiles = append(requiredFiles, "static/does-not-exist.html")

	rr := httptest.NewRecorder()
	newMux().ServeHTTP(rr, httptest.NewRequest("GET", "/readyz", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("/readyz with missing file: got %d want 503", rr.Code)
	}
}

func TestRootRedirect(t *testing.T) {
	cases := map[string]int{"/": http.StatusFound, "/nope": http.StatusNotFound}
	for path, want := range cases {
		rr := httptest.NewRecorder()
		rootPage(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code != want {
			t.Errorf("%s: got %d want %d", path, rr.Code, want)
		}
	}
	rr := httptest.NewRecorder()
	rootPage(rr, httptest.NewRequest("GET", "/", nil))
	if got := rr.Header().Get("Location"); got != "/home" {
		t.Errorf("redirect to %q, want /home", got)
	}
}

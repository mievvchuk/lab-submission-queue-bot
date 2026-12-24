package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeDatabase struct{ err error }

func (f fakeDatabase) Ping(context.Context) error { return f.err }

func TestHealth(t *testing.T) {
	broken := errors.New("connection refused")
	cases := []struct {
		name, method, path string
		database           error
		want               int
	}{
		{"live", "GET", "/api/health/live", nil, http.StatusOK},
		{"live without database", "GET", "/api/health/live", broken, http.StatusOK},
		{"ready", "GET", "/api/health/ready", nil, http.StatusOK},
		{"not ready without database", "GET", "/api/health/ready", broken, http.StatusServiceUnavailable},
		{"read only", "POST", "/api/health/live", nil, http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			router := NewRouter(Dependencies{Database: fakeDatabase{tc.database}})
			router.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d", response.Code, tc.want)
			}
		})
	}
}

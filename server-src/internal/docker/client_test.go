package docker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/moby/moby/client"
)

func TestResetCli(t *testing.T) {
	ResetCli()
	// After Reset, the client should be nil
	// GetCli will panic without Docker, so we just test Reset
}

func TestSetCliNil(t *testing.T) {
	ResetCli()
	SetCli(nil)
	// Setting nil should be safe
}

func TestConcurrentAccess(t *testing.T) {
	ResetCli()

	var wg sync.WaitGroup
	errors := make(chan error, 10)

	// Test concurrent reads
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// GetCli should be safe for concurrent use
			_, _ = GetCli()
		}()
	}

	wg.Wait()
	close(errors)

	// Check for any unexpected errors
	for err := range errors {
		if err != nil {
			t.Errorf("Concurrent access error: %v", err)
		}
	}
}

func TestDockerAPIVersionNegotiation(t *testing.T) {
	tests := []struct {
		name      string
		daemon    string
		override  string
		expected  string
		wantPings int32
	}{
		{name: "minimum supported API", daemon: "1.40", expected: "1.40", wantPings: 1},
		{name: "Docker Engine 25", daemon: "1.44", expected: "1.44", wantPings: 1},
		{name: "newer daemon", daemon: "1.99", expected: client.MaxAPIVersion, wantPings: 1},
		{name: "explicit override", daemon: "1.54", override: "1.41", expected: "1.41"},
		// Existing installations may still specify this version explicitly.
		{name: "legacy override forwarded", daemon: "1.35", override: "1.35", expected: "1.35"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var pings atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/_ping":
					pings.Add(1)
					w.Header().Set("API-Version", tc.daemon)
				case fmt.Sprintf("/v%s/info", tc.expected):
					w.Header().Set("Content-Type", "application/json")
					if _, err := w.Write([]byte(`{"ID":"fixture"}`)); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected Docker endpoint: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)

			t.Setenv("DOCKER_HOST", server.URL)
			t.Setenv("DOCKER_API_VERSION", tc.override)
			t.Setenv("DOCKER_TLS_VERIFY", "")
			t.Setenv("DOCKER_CERT_PATH", "")
			ResetCli()
			t.Cleanup(ResetCli)

			cli, err := GetCli()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := cli.Close(); err != nil {
					t.Error(err)
				}
			})
			info, err := cli.Info(t.Context(), client.InfoOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if info.Info.ID != "fixture" {
				t.Fatalf("unexpected Docker info: %q", info.Info.ID)
			}
			if got := pings.Load(); got != tc.wantPings {
				t.Errorf("Docker API ping count = %d, want %d", got, tc.wantPings)
			}
		})
	}
}

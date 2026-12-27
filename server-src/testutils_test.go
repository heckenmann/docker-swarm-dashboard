package main

import (
	"net/http"
	"testing"

	"github.com/gorilla/mux"
	dockclient "github.com/moby/moby/client"
)

// helper to create a docker client that points at serverURL
func makeClientForServer(t *testing.T, serverURL string) *dockclient.Client {
	c, err := dockclient.New(dockclient.WithHost(serverURL), dockclient.WithAPIVersion("1.35"))
	if err != nil {
		t.Fatalf("failed to create docker client: %v", err)
	}
	return c
}

// muxSetVars sets mux URL vars on a request
func muxSetVars(r *http.Request, vars map[string]string) *http.Request {
	return mux.SetURLVars(r, vars)
}

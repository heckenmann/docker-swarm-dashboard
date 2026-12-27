package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/swarm"
)

func TestGetDashboardNetworks_HostnameError(t *testing.T) {
	oldOsHostname := osHostname
	osHostname = func() (string, error) {
		return "", errors.New("mock hostname error")
	}
	defer func() { osHostname = oldOsHostname }()

	cli, _ := getCli()
	nets := getDashboardNetworks(context.Background(), cli)
	if len(nets) != 0 {
		t.Error("expected empty map on hostname error")
	}
}

func TestGetDashboardNetworks_InspectError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/containers/") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"inspect error"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))
	cli, _ := getCli()

	nets := getDashboardNetworks(context.Background(), cli)
	if len(nets) != 0 {
		t.Error("expected empty map on inspect error")
	}
}

func TestGetDashboardNetworks(t *testing.T) {
	cli, err := getCli()
	if err != nil {
		t.Skip("skipping test; docker client not available:", err)
	}

	// This will likely return empty map in test environment unless mocked
	nets := getDashboardNetworks(context.Background(), cli)
	if nets == nil {
		t.Error("expected non-nil map")
	}
}

func TestResolveServiceEndpoint(t *testing.T) {
	// Mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; path {
		case "/v1.35/tasks":
			tasks := []swarm.Task{
				{
					ID: "t1",
					Status: swarm.TaskStatus{
						State: swarm.TaskStateRunning,
					},
					NetworksAttachments: []swarm.NetworkAttachment{
						{
							Network:   swarm.Network{ID: "net1"},
							Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.1/24")},
						},
					},
					NodeID: "node1",
				},
			}
			_ = json.NewEncoder(w).Encode(tasks)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))
	cli, _ := getCli()

	service := &swarm.Service{
		ID: "s1",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "svc1"},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{
				{TargetPort: 9100},
			},
		},
	}

	endpoint, err := resolveServiceEndpoint(context.Background(), cli, service, "node1", 9100)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expected := "http://10.0.0.1:9100/metrics"
	if endpoint != expected {
		t.Errorf("expected %s, got %s", expected, endpoint)
	}
}

func TestClusterMetricsHandler_ErrorListingNodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/nodes" {
			w.WriteHeader(http.StatusInternalServerError)
			if _, err := w.Write([]byte(`{"message":"error"}`)); err != nil {
				t.Fatalf("failed to write response: %v", err)
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available to be false")
	}
}

func TestLoadMetricsLabelsFromEnv(t *testing.T) {
	origNode := nodeExporterLabel
	origCadvisor := cadvisorLabel
	origEnvNode, nodeSet := os.LookupEnv("DSD_NODE_EXPORTER_LABEL")
	origEnvCadvisor, cadvisorSet := os.LookupEnv("DSD_CADVISOR_LABEL")

	defer func() {
		nodeExporterLabel = origNode
		cadvisorLabel = origCadvisor
		if nodeSet {
			if err := os.Setenv("DSD_NODE_EXPORTER_LABEL", origEnvNode); err != nil {
				t.Fatalf("failed to set DSD_NODE_EXPORTER_LABEL: %v", err)
			}
		} else {
			if err := os.Unsetenv("DSD_NODE_EXPORTER_LABEL"); err != nil {
				t.Fatalf("failed to unset DSD_NODE_EXPORTER_LABEL: %v", err)
			}
		}
		if cadvisorSet {
			if err := os.Setenv("DSD_CADVISOR_LABEL", origEnvCadvisor); err != nil {
				t.Fatalf("failed to set DSD_CADVISOR_LABEL: %v", err)
			}
		} else {
			if err := os.Unsetenv("DSD_CADVISOR_LABEL"); err != nil {
				t.Fatalf("failed to unset DSD_CADVISOR_LABEL: %v", err)
			}
		}
	}()

	if err := os.Setenv("DSD_NODE_EXPORTER_LABEL", "test-node-label"); err != nil {
		t.Fatalf("failed to set DSD_NODE_EXPORTER_LABEL: %v", err)
	}
	if err := os.Setenv("DSD_CADVISOR_LABEL", "test-cadvisor-label"); err != nil {
		t.Fatalf("failed to set DSD_CADVISOR_LABEL: %v", err)
	}
	loadMetricsLabelsFromEnv()

	if nodeExporterLabel != "test-node-label" {
		t.Errorf("expected test-node-label, got %s", nodeExporterLabel)
	}
	if cadvisorLabel != "test-cadvisor-label" {
		t.Errorf("expected test-cadvisor-label, got %s", cadvisorLabel)
	}
}

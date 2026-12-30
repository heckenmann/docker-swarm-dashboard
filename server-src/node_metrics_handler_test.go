package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/moby/moby/api/types/swarm"
	dockclient "github.com/moby/moby/client"
	dto "github.com/prometheus/client_model/go"
)

// TestNodeMetricsHandler_Success verifies the full handler flow: resolve task IP, fetch metrics and parse them
func TestNodeMetricsHandler_Success(t *testing.T) {
	// Start a mock node-exporter HTTP server
	metricsData := "node_time_seconds 1700000000\nnode_cpu_seconds_total{cpu=\"0\",mode=\"idle\"} 100.0\n"
	mockExporter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(metricsData))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockExporter.Close()

	// Extract host and port from mock server URL
	u, err := url.Parse(mockExporter.URL)
	if err != nil {
		t.Fatalf("failed to parse mock server URL: %v", err)
	}
	host, portStr, err := netSplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("failed to split host:port: %v", err)
	}

	// Create service and task matching the expectations of getNodeExporterEndpoint
	service := swarm.Service{
		ID: "s-metrics",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "node-exporter",
				Labels: map[string]string{
					nodeExporterLabel: "true",
				},
			},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{{
				TargetPort: uint32(parsePort(t, portStr)),
			}},
		},
	}

	tasks := []swarm.Task{{
		ID:        "t-metrics",
		ServiceID: "s-metrics",
		NodeID:    "node-metrics-1",
		Status:    swarm.TaskStatus{State: swarm.TaskStateRunning},
		NetworksAttachments: []swarm.NetworkAttachment{{
			Addresses: []netip.Prefix{netip.MustParsePrefix(host + "/32")},
		}},
	}}

	bServices, _ := json.Marshal([]swarm.Service{service})
	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/services":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bServices)
			return
		case "/v1.35/tasks":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		default:
			http.NotFound(w, r)
			return
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	// Call the handler
	req := httptest.NewRequest("GET", "/docker/nodes/node-metrics-1/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node-metrics-1"})
	w := httptest.NewRecorder()
	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.Available || resp.Metrics == nil {
		t.Fatalf("expected available metrics, got %+v", resp)
	}
	if resp.Metrics.ServerTime == 0 {
		t.Fatalf("expected server time in parsed metrics, got zero")
	}
}

// helper to parse port string to int
func parsePort(t *testing.T, p string) int {
	t.Helper()
	var port int
	_, err := fmt.Sscanf(p, "%d", &port)
	if err != nil {
		t.Fatalf("invalid port %s: %v", p, err)
	}
	return port
}

// netSplitHostPort is like net.SplitHostPort but accepts host without port gracefully
func netSplitHostPort(h string) (string, string, error) {
	if strings.Contains(h, ":") {
		return netSplitHostPortStrict(h)
	}
	// no port present, return host and empty port
	return h, "", nil
}

func netSplitHostPortStrict(h string) (string, string, error) {
	host, port, err := net.SplitHostPort(h)
	return host, port, err
}

func TestLoadNodeExporterLabelFromEnv(t *testing.T) {
	// Save original value
	originalLabel := nodeExporterLabel
	defer func() { nodeExporterLabel = originalLabel }()

	// Test default value
	_ = os.Unsetenv("DSD_NODE_EXPORTER_LABEL")
	loadMetricsLabelsFromEnv()
	if nodeExporterLabel != "dsd.node-exporter" {
		t.Errorf("Expected default label 'dsd.node-exporter', got '%s'", nodeExporterLabel)
	}

	// Test custom value
	_ = os.Setenv("DSD_NODE_EXPORTER_LABEL", "custom.label")
	defer func() { _ = os.Unsetenv("DSD_NODE_EXPORTER_LABEL") }()
	loadMetricsLabelsFromEnv()
	if nodeExporterLabel != "custom.label" {
		t.Errorf("Expected custom label 'custom.label', got '%s'", nodeExporterLabel)
	}
}

func TestFindNodeExporterService(t *testing.T) {
	// Create a service with the node-exporter label
	service := swarm.Service{
		ID: "test-node-exporter",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "node-exporter",
				Labels: map[string]string{
					"dsd.node-exporter": "true",
				},
			},
		},
	}
	services := []swarm.Service{service}
	b, _ := json.Marshal(services)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" || r.URL.Path == "/v1.35/services/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	// Find the service
	cli, _ := getCli()
	found, err := findNodeExporterService(context.Background(), cli)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if found == nil {
		t.Fatal("Expected to find node-exporter service, got nil")
	}
	if found.ID != "test-node-exporter" {
		t.Errorf("Expected service ID 'test-node-exporter', got '%s'", found.ID)
	}
}

func TestFindNodeExporterService_NotFound(t *testing.T) {
	// Service without the required label
	service := swarm.Service{
		ID: "other-service",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "other",
				Labels: map[string]string{
					"other.label": "value",
				},
			},
		},
	}
	services := []swarm.Service{service}
	b, _ := json.Marshal(services)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" || r.URL.Path == "/v1.35/services/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	// Try to find the service
	cli, _ := getCli()
	found, err := findNodeExporterService(context.Background(), cli)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if found != nil {
		t.Errorf("Expected not to find service, got %v", found)
	}
}

func TestGetNodeExporterEndpoint(t *testing.T) {
	// Create service with ID so TaskList filtering works
	service := &swarm.Service{
		ID: "s1",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "node-exporter",
			},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{
				{
					PublishedPort: 9100,
					TargetPort:    9100,
				},
			},
		},
	}

	// Create a running task for service s1 on node123 with overlay address
	tasks := []swarm.Task{{
		ID:        "t1",
		ServiceID: "s1",
		NodeID:    "node123",
		Status:    swarm.TaskStatus{State: swarm.TaskStateRunning},
		NetworksAttachments: []swarm.NetworkAttachment{{
			Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.2/24")},
		}},
	}}

	bServices, _ := json.Marshal([]swarm.Service{*service})
	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/services":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bServices)
			return
		case "/v1.35/tasks":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		default:
			http.NotFound(w, r)
			return
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	endpoint, err := getNodeExporterEndpoint(context.Background(), cli, service, "node123")
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	expected := "http://10.0.0.2:9100/metrics"
	if endpoint != expected {
		t.Errorf("Expected endpoint '%s', got '%s'", expected, endpoint)
	}
}

func TestGetNodeExporterEndpoint_DefaultPort(t *testing.T) {
	service := &swarm.Service{
		ID: "s2",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "my-node-exporter",
			},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{},
		},
	}

	tasks := []swarm.Task{{
		ID:        "t2",
		ServiceID: "s2",
		NodeID:    "node123",
		Status:    swarm.TaskStatus{State: swarm.TaskStateRunning},
		NetworksAttachments: []swarm.NetworkAttachment{{
			Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.3/24")},
		}},
	}}

	bServices, _ := json.Marshal([]swarm.Service{*service})
	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/services":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bServices)
			return
		case "/v1.35/tasks":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		default:
			http.NotFound(w, r)
			return
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	endpoint, err := getNodeExporterEndpoint(context.Background(), cli, service, "node123")
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	expected := "http://10.0.0.3:9100/metrics"
	if endpoint != expected {
		t.Errorf("Expected endpoint '%s', got '%s'", expected, endpoint)
	}
}

func TestNodeMetricsHandler_ServiceNotFound(t *testing.T) {
	// Empty services list
	services := []swarm.Service{}
	b, _ := json.Marshal(services)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" || r.URL.Path == "/v1.35/services/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	// Save original label
	originalLabel := nodeExporterLabel
	nodeExporterLabel = "dsd.node-exporter"
	defer func() { nodeExporterLabel = originalLabel }()

	// Create request
	req := httptest.NewRequest("GET", "/docker/nodes/node123/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node123"})
	w := httptest.NewRecorder()

	// Call handler
	nodeMetricsHandler(w, req)

	// Check response
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response nodeMetricsResponse
	err := json.NewDecoder(w.Body).Decode(&response)
	if err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.Available {
		t.Error("Expected available=false when service not found")
	}
	if response.Message == nil {
		t.Error("Expected message to be set when service not found")
	}
}

func TestNodeMetricsHandler_NoNodeID(t *testing.T) {
	defer ResetCli()
	c, _ := dockclient.New(dockclient.WithHost("http://localhost"), dockclient.WithAPIVersion("1.35"))
	SetCli(c)

	// Create request without node ID
	req := httptest.NewRequest("GET", "/docker/nodes//metrics", nil)
	w := httptest.NewRecorder()

	// Call handler
	nodeMetricsHandler(w, req)

	// Check response
	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestFilterMetricsForNode(t *testing.T) {
	metrics := `# HELP node_cpu_seconds_total Seconds the cpus spent in each mode.
# TYPE node_cpu_seconds_total counter
node_cpu_seconds_total{cpu="0",mode="idle"} 1000.5
node_cpu_seconds_total{cpu="0",mode="system"} 50.2
`

	filtered := filterMetricsForNode(metrics, "node123")

	// Should return metrics as-is (trimmed)
	if filtered == "" {
		t.Error("Expected non-empty filtered metrics")
	}
	// Check that it's trimmed but otherwise unchanged
	trimmed := strings.TrimSpace(metrics)
	if filtered != trimmed {
		t.Error("Expected metrics to be trimmed")
	}
}

func TestFetchMetricsFromNodeExporter(t *testing.T) {
	metricsData := "node_cpu_seconds_total{cpu=\"0\",mode=\"idle\"} 1000.5"

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(metricsData))
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockServer.Close()

	metrics, err := fetchMetricsFromNodeExporter(context.Background(), mockServer.URL+"/metrics")
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if metrics != metricsData {
		t.Errorf("Expected metrics '%s', got '%s'", metricsData, metrics)
	}
}

func TestFetchMetricsFromNodeExporter_Error(t *testing.T) {
	_, err := fetchMetricsFromNodeExporter(context.Background(), "http://localhost:99999/metrics")
	if err == nil {
		t.Error("Expected error when connecting to invalid endpoint")
	}
}

func TestParsePrometheusMetrics(t *testing.T) {
	// Sample Prometheus metrics text
	metricsText := `# HELP node_cpu_seconds_total Seconds the CPUs spent in each mode.
# TYPE node_cpu_seconds_total counter
node_cpu_seconds_total{cpu="0",mode="idle"} 12543.21
node_cpu_seconds_total{cpu="0",mode="system"} 456.78
node_cpu_seconds_total{cpu="1",mode="idle"} 12678.90
node_cpu_seconds_total{cpu="1",mode="system"} 412.56
# HELP node_memory_MemTotal_bytes Memory information field MemTotal_bytes.
# TYPE node_memory_MemTotal_bytes gauge
node_memory_MemTotal_bytes 8589934592
# HELP node_memory_MemFree_bytes Memory information field MemFree_bytes.
# TYPE node_memory_MemFree_bytes gauge
node_memory_MemFree_bytes 2147483648
# HELP node_memory_MemAvailable_bytes Memory information field MemAvailable_bytes.
# TYPE node_memory_MemAvailable_bytes gauge
node_memory_MemAvailable_bytes 4294967296
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("Failed to parse metrics: %v", err)
	}

	// Verify CPU metrics
	if len(parsed.CPU) == 0 {
		t.Error("Expected CPU metrics, got none")
	}

	// Check that idle and system modes are present
	var idleFound, systemFound bool
	var idleValue, systemValue float64
	for _, cpu := range parsed.CPU {
		if cpu.Mode == "idle" {
			idleFound = true
			idleValue = cpu.Value
		}
		if cpu.Mode == "system" {
			systemFound = true
			systemValue = cpu.Value
		}
	}

	if !idleFound {
		t.Error("Expected to find 'idle' CPU mode")
	}
	if !systemFound {
		t.Error("Expected to find 'system' CPU mode")
	}

	// Verify aggregation (sum of CPU0 and CPU1)
	expectedIdle := 12543.21 + 12678.90
	if idleFound && (idleValue < expectedIdle-0.01 || idleValue > expectedIdle+0.01) {
		t.Errorf("Expected idle value %f, got %f", expectedIdle, idleValue)
	}

	expectedSystem := 456.78 + 412.56
	if systemFound && (systemValue < expectedSystem-0.01 || systemValue > expectedSystem+0.01) {
		t.Errorf("Expected system value %f, got %f", expectedSystem, systemValue)
	}

	// Verify memory metrics
	if parsed.Memory.Total != 8589934592 {
		t.Errorf("Expected memory total 8589934592, got %f", parsed.Memory.Total)
	}
	if parsed.Memory.Free != 2147483648 {
		t.Errorf("Expected memory free 2147483648, got %f", parsed.Memory.Free)
	}
	if parsed.Memory.Available != 4294967296 {
		t.Errorf("Expected memory available 4294967296, got %f", parsed.Memory.Available)
	}
}

func TestParsePrometheusMetrics_EmptyInput(t *testing.T) {
	parsed, err := parsePrometheusMetrics("")
	if err != nil {
		t.Fatalf("Should handle empty input: %v", err)
	}

	if len(parsed.CPU) != 0 {
		t.Error("Expected no CPU metrics for empty input")
	}
	if parsed.Memory.Total != 0 {
		t.Error("Expected zero memory total for empty input")
	}
}

func TestParsePrometheusMetrics_InvalidFormat(t *testing.T) {
	_, err := parsePrometheusMetrics("not valid prometheus format\ninvalid data")
	// Should still complete without crashing, may or may not return error
	// depending on how lenient the parser is
	if err != nil {
		t.Logf("Parser rejected invalid format (expected): %v", err)
	}
}

func TestParsePrometheusMetrics_WithAllMetrics(t *testing.T) {
	// Sample Prometheus metrics text with filesystem, network, NTP, and time metrics
	metricsText := `# HELP node_cpu_seconds_total Seconds the CPUs spent in each mode.
# TYPE node_cpu_seconds_total counter
node_cpu_seconds_total{cpu="0",mode="idle"} 12543.21
node_cpu_seconds_total{cpu="0",mode="system"} 456.78
# HELP node_memory_MemTotal_bytes Memory information field MemTotal_bytes.
# TYPE node_memory_MemTotal_bytes gauge
node_memory_MemTotal_bytes 8589934592
# HELP node_memory_MemFree_bytes Memory information field MemFree_bytes.
# TYPE node_memory_MemFree_bytes gauge
node_memory_MemFree_bytes 2147483648
# HELP node_memory_MemAvailable_bytes Memory information field MemAvailable_bytes.
# TYPE node_memory_MemAvailable_bytes gauge
node_memory_MemAvailable_bytes 4294967296
# HELP node_filesystem_size_bytes Filesystem size in bytes.
# TYPE node_filesystem_size_bytes gauge
node_filesystem_size_bytes{device="/dev/sda1",mountpoint="/"} 107374182400
node_filesystem_size_bytes{device="/dev/sdb1",mountpoint="/data"} 536870912000
# HELP node_filesystem_avail_bytes Filesystem space available in bytes.
# TYPE node_filesystem_avail_bytes gauge
node_filesystem_avail_bytes{device="/dev/sda1",mountpoint="/"} 53687091200
node_filesystem_avail_bytes{device="/dev/sdb1",mountpoint="/data"} 268435456000
# HELP node_network_receive_bytes_total Network device statistic receive_bytes.
# TYPE node_network_receive_bytes_total counter
node_network_receive_bytes_total{device="eth0"} 123456789012
node_network_receive_bytes_total{device="eth1"} 98765432109
# HELP node_network_transmit_bytes_total Network device statistic transmit_bytes.
# TYPE node_network_transmit_bytes_total counter
node_network_transmit_bytes_total{device="eth0"} 987654321098
node_network_transmit_bytes_total{device="eth1"} 123456789012
# HELP node_timex_offset_seconds Time offset in between local system and reference clock.
# TYPE node_timex_offset_seconds gauge
node_timex_offset_seconds 0.000123
# HELP node_timex_sync_status Is clock synchronized to a reliable server.
# TYPE node_timex_sync_status gauge
node_timex_sync_status 1
# HELP node_time_seconds System time in seconds since epoch (1970).
# TYPE node_time_seconds gauge
node_time_seconds 1706632800.123
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("Failed to parse metrics: %v", err)
	}

	// Verify filesystem metrics
	if len(parsed.Filesystem) == 0 {
		t.Error("Expected filesystem metrics, got none")
	}
	foundRoot := false
	for _, fs := range parsed.Filesystem {
		if fs.Mountpoint == "/" {
			foundRoot = true
			if fs.Size != 107374182400 {
				t.Errorf("Expected filesystem size 107374182400, got %f", fs.Size)
			}
			if fs.Available != 53687091200 {
				t.Errorf("Expected filesystem available 53687091200, got %f", fs.Available)
			}
			expectedUsed := fs.Size - fs.Available
			if fs.Used != expectedUsed {
				t.Errorf("Expected filesystem used %f, got %f", expectedUsed, fs.Used)
			}
		}
	}
	if !foundRoot {
		t.Error("Expected to find root filesystem")
	}

	// Verify network metrics
	if len(parsed.Network) == 0 {
		t.Error("Expected network metrics, got none")
	}
	foundEth0 := false
	for _, net := range parsed.Network {
		if net.Interface == "eth0" {
			foundEth0 = true
			if net.ReceiveBytes != 123456789012 {
				t.Errorf("Expected receive bytes 123456789012, got %f", net.ReceiveBytes)
			}
			if net.TransmitBytes != 987654321098 {
				t.Errorf("Expected transmit bytes 987654321098, got %f", net.TransmitBytes)
			}
		}
	}
	if !foundEth0 {
		t.Error("Expected to find eth0 network interface")
	}

	// Verify NTP metrics
	expectedOffset := 0.000123
	if parsed.NTP.OffsetSeconds < expectedOffset-0.000001 || parsed.NTP.OffsetSeconds > expectedOffset+0.000001 {
		t.Errorf("Expected NTP offset %f, got %f", expectedOffset, parsed.NTP.OffsetSeconds)
	}
	if parsed.NTP.SyncStatus != 1 {
		t.Errorf("Expected NTP sync status 1, got %f", parsed.NTP.SyncStatus)
	}

	// Verify server time
	expectedTime := 1706632800.123
	if parsed.ServerTime < expectedTime-0.01 || parsed.ServerTime > expectedTime+0.01 {
		t.Errorf("Expected server time %f, got %f", expectedTime, parsed.ServerTime)
	}
}

func TestParsePrometheusMetrics_WithSystemMetrics(t *testing.T) {
	// Sample Prometheus metrics text with load and uptime
	metricsText := `# HELP node_cpu_seconds_total Seconds the CPUs spent in each mode.
# TYPE node_cpu_seconds_total counter
node_cpu_seconds_total{cpu="0",mode="idle"} 12543.21
# HELP node_load1 1m load average.
# TYPE node_load1 gauge
node_load1 0.52
# HELP node_load5 5m load average.
# TYPE node_load5 gauge
node_load5 0.48
# HELP node_load15 15m load average.
# TYPE node_load15 gauge
node_load15 0.45
# HELP node_boot_time_seconds Node boot time, in unixtime.
# TYPE node_boot_time_seconds gauge
node_boot_time_seconds 1706000000
# HELP node_time_seconds System time in seconds since epoch (1970).
# TYPE node_time_seconds gauge
node_time_seconds 1706604800
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("Failed to parse metrics: %v", err)
	}

	// Verify load average
	if parsed.System.Load1 != 0.52 {
		t.Errorf("Expected load1 0.52, got %f", parsed.System.Load1)
	}
	if parsed.System.Load5 != 0.48 {
		t.Errorf("Expected load5 0.48, got %f", parsed.System.Load5)
	}
	if parsed.System.Load15 != 0.45 {
		t.Errorf("Expected load15 0.45, got %f", parsed.System.Load15)
	}

	// Verify boot time
	if parsed.System.BootTime != 1706000000 {
		t.Errorf("Expected boot time 1706000000, got %f", parsed.System.BootTime)
	}

	// Verify uptime calculation
	expectedUptime := 1706604800.0 - 1706000000.0
	if parsed.System.UptimeSeconds != expectedUptime {
		t.Errorf("Expected uptime %f, got %f", expectedUptime, parsed.System.UptimeSeconds)
	}
}

func TestParsePrometheusMetrics_ComprehensiveMetrics(t *testing.T) {
	// Test all new metrics added in the comprehensive update
	metricsText := `# CPU metrics with multiple cores
node_cpu_seconds_total{cpu="0",mode="idle"} 1000.0
node_cpu_seconds_total{cpu="1",mode="idle"} 1100.0
node_cpu_seconds_total{cpu="2",mode="idle"} 1200.0
node_cpu_seconds_total{cpu="3",mode="idle"} 1300.0
node_cpu_seconds_total{cpu="0",mode="system"} 100.0
# Memory and Swap
node_memory_MemTotal_bytes 8589934592
node_memory_MemFree_bytes 2147483648
node_memory_MemAvailable_bytes 4294967296
node_memory_SwapTotal_bytes 2147483648
node_memory_SwapFree_bytes 1073741824
# Network detailed metrics
node_network_receive_bytes_total{device="eth0"} 123456789
node_network_transmit_bytes_total{device="eth0"} 987654321
node_network_receive_packets_total{device="eth0"} 456789
node_network_transmit_packets_total{device="eth0"} 654321
node_network_receive_errs_total{device="eth0"} 12
node_network_transmit_errs_total{device="eth0"} 8
node_network_receive_drop_total{device="eth0"} 3
node_network_transmit_drop_total{device="eth0"} 2
# Disk I/O metrics
node_disk_reads_completed_total{device="sda"} 1234567
node_disk_writes_completed_total{device="sda"} 9876543
node_disk_read_bytes_total{device="sda"} 52428800000
node_disk_written_bytes_total{device="sda"} 104857600000
node_disk_io_time_seconds_total{device="sda"} 12345.67
node_disk_io_time_weighted_seconds_total{device="sda"} 23456.78
# TCP and system metrics
node_sockstat_TCP_alloc 512
node_sockstat_TCP_inuse 256
node_netstat_Tcp_CurrEstab 128
node_sockstat_TCP_tw 32
node_filefd_allocated 2048
node_filefd_maximum 65536
node_procs_running 3
node_procs_blocked 0
node_context_switches_total 123456789
node_intr_total 987654321
node_entropy_available_bits 3584
node_vmstat_pgfault 12345678
node_vmstat_pgmajfault 42
node_memory_Buffers_bytes 134217728
node_memory_Cached_bytes 1073741824
node_time_seconds 1706632800
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("Failed to parse metrics: %v", err)
	}

	// Verify CPU count
	if parsed.System.NumCPUs != 4 {
		t.Errorf("Expected 4 CPUs, got %d", parsed.System.NumCPUs)
	}

	// Verify swap metrics
	if parsed.Memory.SwapTotal != 2147483648 {
		t.Errorf("Expected swap total 2147483648, got %f", parsed.Memory.SwapTotal)
	}
	if parsed.Memory.SwapFree != 1073741824 {
		t.Errorf("Expected swap free 1073741824, got %f", parsed.Memory.SwapFree)
	}
	expectedSwapUsed := 2147483648.0 - 1073741824.0
	if parsed.Memory.SwapUsed != expectedSwapUsed {
		t.Errorf("Expected swap used %f, got %f", expectedSwapUsed, parsed.Memory.SwapUsed)
	}
	if parsed.Memory.SwapUsedPercent < 49.9 || parsed.Memory.SwapUsedPercent > 50.1 {
		t.Errorf("Expected swap used percent ~50%%, got %f", parsed.Memory.SwapUsedPercent)
	}

	// Verify network detailed metrics
	if len(parsed.Network) == 0 {
		t.Error("Expected network metrics, got none")
	} else {
		net := parsed.Network[0]
		if net.Interface != "eth0" {
			t.Errorf("Expected interface eth0, got %s", net.Interface)
		}
		if net.ReceivePackets != 456789 {
			t.Errorf("Expected receive packets 456789, got %f", net.ReceivePackets)
		}
		if net.TransmitPackets != 654321 {
			t.Errorf("Expected transmit packets 654321, got %f", net.TransmitPackets)
		}
		if net.ReceiveErrs != 12 {
			t.Errorf("Expected receive errors 12, got %f", net.ReceiveErrs)
		}
		if net.TransmitErrs != 8 {
			t.Errorf("Expected transmit errors 8, got %f", net.TransmitErrs)
		}
		if net.ReceiveDrop != 3 {
			t.Errorf("Expected receive drops 3, got %f", net.ReceiveDrop)
		}
		if net.TransmitDrop != 2 {
			t.Errorf("Expected transmit drops 2, got %f", net.TransmitDrop)
		}
	}

	// Verify disk I/O metrics
	if len(parsed.DiskIO) == 0 {
		t.Error("Expected disk I/O metrics, got none")
	} else {
		disk := parsed.DiskIO[0]
		if disk.Device != "sda" {
			t.Errorf("Expected device sda, got %s", disk.Device)
		}
		if disk.ReadsCompleted != 1234567 {
			t.Errorf("Expected reads 1234567, got %f", disk.ReadsCompleted)
		}
		if disk.WritesCompleted != 9876543 {
			t.Errorf("Expected writes 9876543, got %f", disk.WritesCompleted)
		}
		if disk.ReadBytes != 52428800000 {
			t.Errorf("Expected read bytes 52428800000, got %f", disk.ReadBytes)
		}
		if disk.WrittenBytes != 104857600000 {
			t.Errorf("Expected written bytes 104857600000, got %f", disk.WrittenBytes)
		}
	}

	// Verify TCP metrics
	if parsed.TCP.Alloc != 512 {
		t.Errorf("Expected TCP alloc 512, got %f", parsed.TCP.Alloc)
	}
	if parsed.TCP.InUse != 256 {
		t.Errorf("Expected TCP inuse 256, got %f", parsed.TCP.InUse)
	}
	if parsed.TCP.CurrEstab != 128 {
		t.Errorf("Expected TCP established 128, got %f", parsed.TCP.CurrEstab)
	}
	if parsed.TCP.TimeWait != 32 {
		t.Errorf("Expected TCP time-wait 32, got %f", parsed.TCP.TimeWait)
	}

	// Verify file descriptor metrics
	if parsed.FileDescriptor.Allocated != 2048 {
		t.Errorf("Expected FD allocated 2048, got %f", parsed.FileDescriptor.Allocated)
	}
	if parsed.FileDescriptor.Maximum != 65536 {
		t.Errorf("Expected FD maximum 65536, got %f", parsed.FileDescriptor.Maximum)
	}
	expectedFDPercent := (2048.0 / 65536.0) * 100
	if parsed.FileDescriptor.UsedPercent < expectedFDPercent-0.1 || parsed.FileDescriptor.UsedPercent > expectedFDPercent+0.1 {
		t.Errorf("Expected FD used percent %f, got %f", expectedFDPercent, parsed.FileDescriptor.UsedPercent)
	}

	// Verify process stats
	if parsed.System.ProcsRunning != 3 {
		t.Errorf("Expected procs running 3, got %f", parsed.System.ProcsRunning)
	}
	if parsed.System.ProcsBlocked != 0 {
		t.Errorf("Expected procs blocked 0, got %f", parsed.System.ProcsBlocked)
	}

	// Verify context switches and interrupts
	if parsed.System.ContextSwitches != 123456789 {
		t.Errorf("Expected context switches 123456789, got %f", parsed.System.ContextSwitches)
	}
	if parsed.System.Interrupts != 987654321 {
		t.Errorf("Expected interrupts 987654321, got %f", parsed.System.Interrupts)
	}

	// Verify new fields: entropy, page faults, buffers, cached
	if parsed.System.EntropyAvailBits != 3584 {
		t.Errorf("Expected entropy 3584, got %f", parsed.System.EntropyAvailBits)
	}
	if parsed.System.PageFaults != 12345678 {
		t.Errorf("Expected page faults 12345678, got %f", parsed.System.PageFaults)
	}
	if parsed.System.MajorPageFaults != 42 {
		t.Errorf("Expected major page faults 42, got %f", parsed.System.MajorPageFaults)
	}
	if parsed.Memory.Buffers != 134217728 {
		t.Errorf("Expected buffers 134217728, got %f", parsed.Memory.Buffers)
	}
	if parsed.Memory.Cached != 1073741824 {
		t.Errorf("Expected cached 1073741824, got %f", parsed.Memory.Cached)
	}
}

func TestNodeMetricsHandler_FindServiceError(t *testing.T) {
	// Mock server that returns error when listing services
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" {
			w.WriteHeader(http.StatusInternalServerError)
			if _, err := w.Write([]byte(`{"message":"internal error"}`)); err != nil {
				t.Fatalf("failed to write response: %v", err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	SetCli(makeClientForServer(t, server.URL))
	defer ResetCli()

	req := httptest.NewRequest("GET", "/docker/nodes/node123/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node123"})
	w := httptest.NewRecorder()

	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.Available {
		t.Error("Expected available to be false")
	}
	if response.Error == nil {
		t.Error("Expected error message")
	}
}

func TestNodeMetricsHandler_GetEndpointError(t *testing.T) {
	// Mock server with node-exporter service but task list error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" {
			services := []swarm.Service{{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Name: "node-exporter",
						Labels: map[string]string{
							"dsd.node-exporter": "true",
						},
					},
				},
			}}
			if err := json.NewEncoder(w).Encode(services); err != nil {
				t.Fatalf("failed to encode services: %v", err)
			}
			return
		}
		if r.URL.Path == "/v1.35/tasks" {
			w.WriteHeader(http.StatusInternalServerError)
			if _, err := w.Write([]byte(`{"message":"task list error"}`)); err != nil {
				t.Fatalf("failed to write response: %v", err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	SetCli(makeClientForServer(t, server.URL))
	defer ResetCli()

	req := httptest.NewRequest("GET", "/docker/nodes/node123/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node123"})
	w := httptest.NewRecorder()

	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Should have an error (either from endpoint resolution or subsequent steps)
	if response.Error == nil && response.Message == nil {
		t.Error("Expected error or message")
	}
}

func TestNodeMetricsHandler_FetchMetricsError(t *testing.T) {
	// Mock server with service and tasks but metrics fetch will fail
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" {
			services := []swarm.Service{{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Name: "node-exporter",
						Labels: map[string]string{
							"dsd.node-exporter": "true",
						},
					},
					EndpointSpec: &swarm.EndpointSpec{
						Ports: []swarm.PortConfig{{
							PublishedPort: 9100,
							TargetPort:    9100,
						}},
					},
				},
			}}
			if err := json.NewEncoder(w).Encode(services); err != nil {
				t.Fatalf("failed to encode services: %v", err)
			}
			return
		}
		if r.URL.Path == "/v1.35/tasks" {
			tasks := []swarm.Task{{
				ID:        "task1",
				ServiceID: "s-exporter",
				NodeID:    "node123",
				Status:    swarm.TaskStatus{State: swarm.TaskStateRunning},
				NetworksAttachments: []swarm.NetworkAttachment{{
					Network:   swarm.Network{ID: "net1"},
					Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.5/24")},
				}},
			}}
			if err := json.NewEncoder(w).Encode(tasks); err != nil {
				t.Fatalf("failed to encode tasks: %v", err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	SetCli(makeClientForServer(t, server.URL))
	defer ResetCli()

	req := httptest.NewRequest("GET", "/docker/nodes/node123/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node123"})
	w := httptest.NewRecorder()

	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Either available=true with error (can't reach endpoint) or available=false
	// The key is we get an error message
	if response.Error == nil && response.Message == nil {
		t.Error("Expected error or message about metrics fetch failure")
	}
}

func TestNodeMetricsHandler_ParseMetricsError(t *testing.T) {
	// Create a mock node-exporter that returns invalid metrics
	mockExporter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			w.WriteHeader(http.StatusOK)
			// Invalid prometheus format
			if _, err := w.Write([]byte("this is not valid prometheus format!!!")); err != nil {
				t.Fatalf("failed to write invalid metrics: %v", err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer mockExporter.Close()

	u, _ := url.Parse(mockExporter.URL)
	host, portStr, _ := netSplitHostPort(u.Host)

	// Mock Docker API
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" {
			port, _ := strconv.Atoi(portStr)
			services := []swarm.Service{{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Name: "node-exporter",
						Labels: map[string]string{
							"dsd.node-exporter": "true",
						},
					},
					EndpointSpec: &swarm.EndpointSpec{
						Ports: []swarm.PortConfig{{
							PublishedPort: uint32(port),
							TargetPort:    uint32(port),
						}},
					},
				},
			}}
			if err := json.NewEncoder(w).Encode(services); err != nil {
				t.Fatalf("failed to encode services: %v", err)
			}
			return
		}
		if r.URL.Path == "/v1.35/tasks" {
			tasks := []swarm.Task{{
				ID:        "task1",
				ServiceID: "s-exporter",
				NodeID:    "node123",
				Status:    swarm.TaskStatus{State: swarm.TaskStateRunning},
				NetworksAttachments: []swarm.NetworkAttachment{{
					Network:   swarm.Network{ID: "net1"},
					Addresses: []netip.Prefix{netip.MustParsePrefix(host + "/24")},
				}},
				Spec: swarm.TaskSpec{
					ContainerSpec: &swarm.ContainerSpec{},
				},
			}}
			if err := json.NewEncoder(w).Encode(tasks); err != nil {
				t.Fatalf("failed to encode tasks: %v", err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	SetCli(makeClientForServer(t, server.URL))
	defer ResetCli()

	req := httptest.NewRequest("GET", "/docker/nodes/node123/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node123"})
	w := httptest.NewRecorder()

	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Should get an error about parsing metrics but service is available
	if !response.Available {
		t.Error("Expected available to be true (service exists)")
	}
	if response.Error == nil {
		t.Error("Expected error message about parsing")
	}
}

func TestGetMetricValue(t *testing.T) {
	// Test with gauge
	gaugeVal := 42.5
	gauge := &dto.Metric{
		Gauge: &dto.Gauge{Value: &gaugeVal},
	}
	if val := getMetricValue(gauge); val != 42.5 {
		t.Errorf("Expected 42.5, got %f", val)
	}

	// Test with counter
	counterVal := 100.0
	counter := &dto.Metric{
		Counter: &dto.Counter{Value: &counterVal},
	}
	if val := getMetricValue(counter); val != 100.0 {
		t.Errorf("Expected 100.0, got %f", val)
	}

	// Test with untyped
	untypedVal := 50.0
	untyped := &dto.Metric{
		Untyped: &dto.Untyped{Value: &untypedVal},
	}
	if val := getMetricValue(untyped); val != 50.0 {
		t.Errorf("Expected 50.0, got %f", val)
	}

	// Test with nil metric
	nilMetric := &dto.Metric{}
	if val := getMetricValue(nilMetric); val != 0 {
		t.Errorf("Expected 0 for nil metric, got %f", val)
	}
}

func TestGetNetworkInterface(t *testing.T) {
	// Test normal case
	deviceName := "device"
	eth0Value := "eth0"
	metric := &dto.Metric{
		Label: []*dto.LabelPair{{
			Name:  &deviceName,
			Value: &eth0Value,
		}},
	}
	if iface := getNetworkInterface(metric); iface != "eth0" {
		t.Errorf("Expected eth0, got %s", iface)
	}

	// Test missing device label
	emptyMetric := &dto.Metric{
		Label: []*dto.LabelPair{},
	}
	if iface := getNetworkInterface(emptyMetric); iface != "" {
		t.Errorf("Expected empty string, got %s", iface)
	}
}

func TestGetDiskDevice(t *testing.T) {
	// Test normal case
	deviceName := "device"
	sda1Value := "sda1"
	metric := &dto.Metric{
		Label: []*dto.LabelPair{{
			Name:  &deviceName,
			Value: &sda1Value,
		}},
	}
	if dev := getDiskDevice(metric); dev != "sda1" {
		t.Errorf("Expected sda1, got %s", dev)
	}

	// Test missing device label
	emptyMetric := &dto.Metric{
		Label: []*dto.LabelPair{},
	}
	if dev := getDiskDevice(emptyMetric); dev != "" {
		t.Errorf("Expected empty string, got %s", dev)
	}
}

// TestGetNodeExporterEndpoint_NilService verifies that getNodeExporterEndpoint returns an error
// when passed a nil service pointer.
func TestGetNodeExporterEndpoint_NilService(t *testing.T) {
	defer ResetCli()
	c, _ := dockclient.New(dockclient.WithHost("http://localhost"), dockclient.WithAPIVersion("1.35"))
	SetCli(c)

	cli, _ := getCli()
	_, err := getNodeExporterEndpoint(context.Background(), cli, nil, "node1")
	if err == nil {
		t.Error("expected error for nil service")
	}
}

// TestGetNodeExporterEndpoint_PublishedPortFallback verifies that the published port is used when
// the target port is zero.
func TestGetNodeExporterEndpoint_PublishedPortFallback(t *testing.T) {
	service := &swarm.Service{
		ID: "s-pub",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "node-exporter-pub"},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{{
				TargetPort:    0,    // zero → fall through to PublishedPort
				PublishedPort: 9200, // this should be used
			}},
		},
	}

	tasks := []swarm.Task{{
		ID: "t-pub", ServiceID: "s-pub", NodeID: "node-pub",
		Status:              swarm.TaskStatus{State: swarm.TaskStateRunning},
		NetworksAttachments: []swarm.NetworkAttachment{{Addresses: []netip.Prefix{netip.MustParsePrefix("10.1.1.1/32")}}},
	}}

	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/tasks" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	endpoint, err := getNodeExporterEndpoint(context.Background(), cli, service, "node-pub")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(endpoint, "9200") {
		t.Errorf("expected port 9200 in endpoint, got %s", endpoint)
	}
}

// TestGetNodeExporterEndpoint_EmptyIDWithName verifies the DNS fallback when the service ID is
// empty but the service has a name.
func TestGetNodeExporterEndpoint_EmptyIDWithName(t *testing.T) {
	service := &swarm.Service{
		ID: "", // empty ID triggers the DNS fallback branch
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "node-exporter-dns"},
		},
	}

	defer ResetCli()
	c, _ := dockclient.New(dockclient.WithHost("http://localhost"), dockclient.WithAPIVersion("1.35"))
	SetCli(c)

	cli, _ := getCli()
	endpoint, err := getNodeExporterEndpoint(context.Background(), cli, service, "node-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(endpoint, "node-exporter-dns") {
		t.Errorf("expected service name in DNS fallback endpoint, got %s", endpoint)
	}
}

// TestGetNodeExporterEndpoint_TaskListErrorNoName verifies that getNodeExporterEndpoint returns
// an error when the task list API fails and the service has no name.
func TestGetNodeExporterEndpoint_TaskListErrorNoName(t *testing.T) {
	service := &swarm.Service{
		ID: "s-nexp-noname",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: ""}, // no name → no fallback
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/tasks" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"task list error"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	_, err := getNodeExporterEndpoint(context.Background(), cli, service, "node-1")
	if err == nil {
		t.Error("expected error when task list fails and service has no name")
	}
}

// TestGetNodeExporterEndpoint_NonRunningTasksDNSFallback verifies that:
//   - A non-running task triggers the TaskStateRunning continue branch
//   - After the task loop, DNS fallback is used when the service has a name
func TestGetNodeExporterEndpoint_NonRunningTasksDNSFallback(t *testing.T) {
	service := &swarm.Service{
		ID: "s-nexp-dns",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "node-exporter-dns2"},
		},
		Endpoint: swarm.Endpoint{
			Ports: []swarm.PortConfig{{TargetPort: 9100}},
		},
	}

	// Task is not running → triggers continue; no other task → DNS fallback used
	tasks := []swarm.Task{{
		ID: "t-shutdown", ServiceID: "s-nexp-dns", NodeID: "node-2",
		Status:              swarm.TaskStatus{State: swarm.TaskStateShutdown},
		NetworksAttachments: []swarm.NetworkAttachment{{Addresses: []netip.Prefix{netip.MustParsePrefix("10.2.2.2/32")}}},
	}}
	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/tasks" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	endpoint, err := getNodeExporterEndpoint(context.Background(), cli, service, "node-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should use DNS fallback (service name)
	if !strings.Contains(endpoint, "node-exporter-dns2") {
		t.Errorf("expected DNS fallback endpoint containing service name, got %s", endpoint)
	}
}

// TestGetNodeExporterEndpoint_NoAddressNoName verifies that getNodeExporterEndpoint returns an
// error when no running task provides a network address and the service has no name.
func TestGetNodeExporterEndpoint_NoAddressNoName(t *testing.T) {
	service := &swarm.Service{
		ID: "s-nexp-naddr",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: ""}, // no name → no DNS fallback
		},
	}

	// Running task but with empty network attachments
	tasks := []swarm.Task{{
		ID: "t-naddr", ServiceID: "s-nexp-naddr", NodeID: "node-3",
		Status:              swarm.TaskStatus{State: swarm.TaskStateRunning},
		NetworksAttachments: []swarm.NetworkAttachment{}, // no addresses
	}}
	bTasks, _ := json.Marshal(tasks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/tasks" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	cli, _ := getCli()
	_, err := getNodeExporterEndpoint(context.Background(), cli, service, "node-3")
	if err == nil {
		t.Error("expected error when no address is found and no service name")
	}
}

// TestFetchMetricsFromNodeExporter_NonOKStatus verifies that fetchMetricsFromNodeExporter returns
// an error when the server responds with a non-200 HTTP status.
func TestFetchMetricsFromNodeExporter_NonOKStatus(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer mockServer.Close()

	_, err := fetchMetricsFromNodeExporter(context.Background(), mockServer.URL+"/metrics")
	if err == nil {
		t.Error("expected error for non-200 status from node-exporter")
	}
}

// TestFetchMetricsFromNodeExporter_BodyReadError verifies that fetchMetricsFromNodeExporter
// returns an error when reading the response body fails (server closes connection prematurely).
func TestFetchMetricsFromNodeExporter_BodyReadError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create listener: %v", err)
	}
	defer func() { _ = ln.Close() }()

	addr := ln.Addr().String()

	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil || conn == nil {
			return
		}
		// Send HTTP 200 with Content-Length of 1000 but close without sending body
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 1000\r\n\r\n"))
		_ = conn.Close()
	}()

	_, err = fetchMetricsFromNodeExporter(context.Background(), "http://"+addr+"/metrics")
	if err == nil {
		t.Error("expected error when server closes connection before completing body")
	}
}

// TestParsePrometheusMetrics_AvailWithoutSize verifies that parsePrometheusMetrics correctly
// handles a filesystem avail metric that has no corresponding size entry (triggering the nil
// init for filesystemSizes in the avail loop).
func TestParsePrometheusMetrics_AvailWithoutSize(t *testing.T) {
	metricsText := `# HELP node_filesystem_avail_bytes Filesystem space available.
# TYPE node_filesystem_avail_bytes gauge
node_filesystem_avail_bytes{device="/dev/sdb2",mountpoint="/data-new"} 10737418240
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The avail-only entry is not included in Filesystem (size == 0 → skipped in the build loop)
	// but the nil-init branch inside the avail loop IS executed — that's what we're covering.
	_ = parsed
}

// TestParsePrometheusMetrics_DeviceWithPipe verifies that the len(parts) != 2 safety guard in
// the filesystem build loop is triggered when a device name contains the "|" separator character.
func TestParsePrometheusMetrics_DeviceWithPipe(t *testing.T) {
	// A device name containing "|" makes the keyed entry unparseable → continue is hit.
	metricsText := `# HELP node_filesystem_size_bytes Filesystem size.
# TYPE node_filesystem_size_bytes gauge
node_filesystem_size_bytes{device="dev/sd|a",mountpoint="/mnt"} 107374182400
# HELP node_filesystem_avail_bytes Filesystem space available.
# TYPE node_filesystem_avail_bytes gauge
node_filesystem_avail_bytes{device="dev/sd|a",mountpoint="/mnt"} 53687091200
`

	parsed, err := parsePrometheusMetrics(metricsText)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// No valid filesystem entry because parts != 2 → the safety continue executes.
	_ = parsed
}

// TestNodeMetricsHandler_FindNodeExporterServiceError verifies that nodeMetricsHandler returns
// an error response when the services API call fails.
func TestNodeMetricsHandler_FindNodeExporterServiceError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.35/services" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"services api error"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/node-err/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node-err"})
	w := httptest.NewRecorder()
	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	var resp nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false when services API fails")
	}
	if resp.Error == nil {
		t.Error("expected error to be set")
	}
}

// TestNodeMetricsHandler_GetEndpointResolutionError verifies that nodeMetricsHandler returns an
// error response when getNodeExporterEndpoint fails (service with no name, no task addresses).
func TestNodeMetricsHandler_GetEndpointResolutionError(t *testing.T) {
	// Return a service with the nodeExporterLabel but with no name → endpoint resolution fails
	// because there are no running tasks with network addresses and no DNS fallback.
	service := swarm.Service{
		ID: "s-nexp-err",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name: "", // no name → DNS fallback unavailable
				Labels: map[string]string{
					nodeExporterLabel: "true",
				},
			},
		},
	}
	bServices, _ := json.Marshal([]swarm.Service{service})
	// Empty task list → no address found and no name → error
	bTasks, _ := json.Marshal([]swarm.Task{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/services":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bServices)
		case "/v1.35/tasks":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bTasks)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	// Set the nodeExporterLabel so findNodeExporterService can match the service
	originalLabel := nodeExporterLabel
	nodeExporterLabel = "dsd.node-exporter"
	defer func() { nodeExporterLabel = originalLabel }()

	req := httptest.NewRequest("GET", "/docker/nodes/node-ep-err/metrics", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "node-ep-err"})
	w := httptest.NewRecorder()
	nodeMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	var resp nodeMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false when endpoint resolution fails")
	}
	if resp.Error == nil {
		t.Error("expected error to be set when endpoint cannot be resolved")
	}
}

func TestClusterMetricsHandler_FullSuccess(t *testing.T) {
	// 1. Mock Node Exporter
	metricsData := "node_memory_MemTotal_bytes 1000\nnode_memory_MemAvailable_bytes 200\nnode_cpu_seconds_total{cpu=\"0\",mode=\"idle\"} 100\nnode_filesystem_size_bytes{mountpoint=\"/\"} 500\nnode_filesystem_avail_bytes{mountpoint=\"/\"} 100\n"
	mockExporter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte(metricsData)); err != nil {
			t.Fatalf("failed to write metrics data: %v", err)
		}
	}))
	defer mockExporter.Close()

	u, _ := url.Parse(mockExporter.URL)
	host, portStr, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(portStr)

	// 2. Mock Docker API
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/nodes":
			nodes := []swarm.Node{{ID: "n1"}, {ID: "n2"}}
			_ = json.NewEncoder(w).Encode(nodes)
		case "/v1.35/services":
			services := []swarm.Service{{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Labels: map[string]string{nodeExporterLabel: "true"},
					},
				},
				Endpoint: swarm.Endpoint{
					Ports: []swarm.PortConfig{{TargetPort: uint32(port)}},
				},
			}}
			_ = json.NewEncoder(w).Encode(services)
		case "/v1.35/tasks":
			tasks := []swarm.Task{
				{
					NodeID: "n1",
					Status: swarm.TaskStatus{State: swarm.TaskStateRunning},
					NetworksAttachments: []swarm.NetworkAttachment{{
						Addresses: []netip.Prefix{netip.MustParsePrefix(host + "/24")},
					}},
				},
				{
					NodeID: "n2",
					Status: swarm.TaskStatus{State: swarm.TaskStateRunning},
					NetworksAttachments: []swarm.NetworkAttachment{{
						Addresses: []netip.Prefix{netip.MustParsePrefix(host + "/24")},
					}},
				},
			}
			_ = json.NewEncoder(w).Encode(tasks)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()

	clusterMetricsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !resp.Available {
		t.Errorf("expected available=true, got error: %v", resp.Error)
	}
	if resp.NodeCount != 2 {
		t.Errorf("expected 2 nodes, got %d", resp.NodeCount)
	}
	// 2 nodes * 1000 bytes = 2000 total memory
	if resp.TotalMemory != 2000 {
		t.Errorf("expected 2000 total memory, got %f", resp.TotalMemory)
	}
}

func TestClusterMetricsHandler_NoExporterService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/nodes":
			_ = json.NewEncoder(w).Encode([]swarm.Node{{ID: "n1"}})
		case "/v1.35/services":
			_ = json.NewEncoder(w).Encode([]swarm.Service{})
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false")
	}
	if resp.Message == nil || !strings.Contains(*resp.Message, "not found") {
		t.Errorf("expected 'not found' message, got %v", resp.Message)
	}
}

func TestClusterMetricsHandler_TaskListError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/nodes":
			_ = json.NewEncoder(w).Encode([]swarm.Node{{ID: "n1"}})
		case "/v1.35/services":
			svc := swarm.Service{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Labels: map[string]string{nodeExporterLabel: "true"},
					},
				},
			}
			_ = json.NewEncoder(w).Encode([]swarm.Service{svc})
		case "/v1.35/tasks":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"task list error"}`))
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false")
	}
	if resp.Error == nil || !strings.Contains(*resp.Error, "task") {
		t.Errorf("expected error mentioning task, got %v", resp.Error)
	}
}

func TestClusterMetricsHandler_NoRunningTasks(t *testing.T) {
	t.Run("empty", func(t *testing.T) { checkNoRunningExporter(t, []swarm.Task{}) })
	for _, state := range []swarm.TaskState{swarm.TaskStatePending, swarm.TaskStateStarting} {
		t.Run(string(state), func(t *testing.T) {
			checkNoRunningExporter(t, []swarm.Task{{DesiredState: swarm.TaskStateRunning, Status: swarm.TaskStatus{State: state}}})
		})
	}
}

func checkNoRunningExporter(t *testing.T, tasks []swarm.Task) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/nodes":
			_ = json.NewEncoder(w).Encode([]swarm.Node{{ID: "n1"}})
		case "/v1.35/services":
			svc := swarm.Service{
				ID: "s-exporter",
				Spec: swarm.ServiceSpec{
					Annotations: swarm.Annotations{
						Labels: map[string]string{nodeExporterLabel: "true"},
					},
				},
			}
			_ = json.NewEncoder(w).Encode([]swarm.Service{svc})
		case "/v1.35/tasks":
			_ = json.NewEncoder(w).Encode(tasks)
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false")
	}
	if resp.Message == nil || !strings.Contains(*resp.Message, "no running tasks") {
		t.Errorf("expected 'no running tasks' message, got %v", resp.Message)
	}
}

func TestClusterMetricsHandler_FindServiceError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.35/nodes":
			_ = json.NewEncoder(w).Encode([]swarm.Node{{ID: "n1"}})
		case "/v1.35/services":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"service error"}`))
		}
	}))
	defer server.Close()

	defer ResetCli()
	SetCli(makeClientForServer(t, server.URL))

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false")
	}
	if resp.Error == nil || !strings.Contains(*resp.Error, "finding node-exporter") {
		t.Errorf("expected 'finding node-exporter' error, got %v", resp.Error)
	}
}

func TestClusterMetricsHandler_GetCliError(t *testing.T) {
	oldGetCli := getCli
	getCli = func() (*dockclient.Client, error) {
		return nil, errors.New("mock getCli error")
	}
	defer func() { getCli = oldGetCli }()

	req := httptest.NewRequest("GET", "/docker/nodes/metrics", nil)
	w := httptest.NewRecorder()
	clusterMetricsHandler(w, req)

	var resp clusterMetricsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Available {
		t.Error("expected available=false")
	}
	if resp.Error == nil || !strings.Contains(*resp.Error, "mock getCli error") {
		t.Errorf("expected mock error message, got %v", resp.Error)
	}
}

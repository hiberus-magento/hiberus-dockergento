package dockerd

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// inspectDaemon poses as the Docker daemon for one thing: inspecting a container answers with
// the JSON it was given, as the daemon writes it.
func inspectDaemon(t *testing.T, inspected string) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/_ping"):
			w.Header().Set("Api-Version", "1.44")
			w.WriteHeader(http.StatusOK)
		case strings.Contains(path, "/containers/abc123/json"):
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(inspected)) //nolint:errcheck
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_API_VERSION", "")
}

// A network the container has no address on yet — it is stopped, or the network has just been
// attached — is written by the daemon as an empty string. The SDK reads that as the zero address,
// whose String is "invalid IP": printed as it comes, those ten characters would end up in the
// hosts file and in the address an environment reports.
func TestANetworkWithNoAddressAddsNothingToTheAddress(t *testing.T) {
	inspectDaemon(t, `{"Id":"abc123","NetworkSettings":{"Networks":{
		"a_waiting":{"IPAddress":""},
		"b_shop":{"IPAddress":"172.18.0.5"}
	}}}`)

	address, err := (Engine{}).Address("abc123")
	if err != nil {
		t.Fatalf("Address: %v", err)
	}

	if address != "172.18.0.5" {
		t.Fatalf("address = %q, want only the network that has one", address)
	}
}

func TestAContainerOnNoNetworkWithAnAddressHasNone(t *testing.T) {
	inspectDaemon(t, `{"Id":"abc123","NetworkSettings":{"Networks":{"a_waiting":{"IPAddress":""}}}}`)

	address, err := (Engine{}).Address("abc123")
	if err != nil {
		t.Fatalf("Address: %v", err)
	}

	if address != "" {
		t.Fatalf("address = %q, want nothing", address)
	}
}

// Ports are keys the SDK parses now ("80/tcp"), where they used to be the text itself: still the
// TCP ones only, by number.
func TestTheExposedPortsAreTheTCPOnesInOrder(t *testing.T) {
	inspectDaemon(t, `{"Id":"abc123","Config":{"ExposedPorts":{"9000/tcp":{},"53/udp":{},"80/tcp":{}}}}`)

	ports, err := (Engine{}).Exposed("abc123")
	if err != nil {
		t.Fatalf("Exposed: %v", err)
	}

	if !slices.Equal(ports, []int{80, 9000}) {
		t.Fatalf("exposed = %v, want [80 9000]", ports)
	}
}

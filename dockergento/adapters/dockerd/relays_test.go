package dockerd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

// relayDaemon poses as the Docker daemon for what starting a relay asks of it: the image is here,
// the container is created and started. It keeps every request it was sent, and the body of the
// create, which is where the port binding travels.
type relayDaemon struct {
	mu       sync.Mutex
	requests []string
	created  []byte
}

func (d *relayDaemon) serve(t *testing.T) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		d.requests = append(d.requests, r.Method+" "+r.URL.Path)
		d.mu.Unlock()

		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/_ping"):
			w.Header().Set("Api-Version", "1.44")
			w.WriteHeader(http.StatusOK)
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"Id":"sha256:relay"}`)) //nolint:errcheck
		case strings.HasSuffix(path, "/containers/create"):
			body, _ := io.ReadAll(r.Body)
			d.mu.Lock()
			d.created = body
			d.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"Id":"relay123","Warnings":[]}`)) //nolint:errcheck
		case strings.HasSuffix(path, "/start"):
			w.WriteHeader(http.StatusNoContent)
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

// binding is the host address the create asked port 22 to be published on, and whether the
// create carried a binding at all.
func (d *relayDaemon) binding(t *testing.T) (string, bool) {
	t.Helper()

	d.mu.Lock()
	defer d.mu.Unlock()

	var created struct {
		HostConfig struct {
			PortBindings map[string][]struct{ HostIP, HostPort string }
		}
	}

	if err := json.Unmarshal(d.created, &created); err != nil {
		t.Fatalf("the create body %q is not JSON: %v", d.created, err)
	}

	bindings := created.HostConfig.PortBindings["22/tcp"]
	if len(bindings) != 1 {
		return "", false
	}

	return bindings[0].HostIP, true
}

func relayOn(address string) core.Relay {
	return core.Relay{Name: "hm-tunnel", Image: "relay:1", ContainerPort: 22, HostPort: 2222, HostIP: address}
}

// The daemon used to reject an address that is not one; the SDK now takes a parsed address, and
// a parse failure turned into the zero address would publish the port on every interface — the
// opposite of what a relay bound to one address asked for.
func TestARelayOnAnAddressThatIsNotOneIsRefusedBeforeTheDaemonIsAsked(t *testing.T) {
	fake := &relayDaemon{}
	fake.serve(t)

	err := (Relays{}).Start(relayOn("localhost:2222"))
	if err == nil {
		t.Fatal("Start succeeded, want the address refused")
	}

	if !strings.Contains(err.Error(), "localhost:2222") {
		t.Fatalf("error = %q, want it to name the address", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if len(fake.requests) != 0 {
		t.Fatalf("the daemon was asked %v, want nothing pulled or created", fake.requests)
	}
}

// A port out of range used to reach the daemon as text and come back refused; parsed on this side,
// it must come back as an error too, not end the process.
func TestARelayOnAPortOutOfRangeIsRefusedBeforeTheDaemonIsAsked(t *testing.T) {
	fake := &relayDaemon{}
	fake.serve(t)

	relay := relayOn("127.0.0.1")
	relay.ContainerPort = 70000

	if err := (Relays{}).Start(relay); err == nil || !strings.Contains(err.Error(), "70000") {
		t.Fatalf("Start = %v, want the port refused by number", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if len(fake.requests) != 0 {
		t.Fatalf("the daemon was asked %v, want nothing pulled or created", fake.requests)
	}
}

func TestARelayPublishesOnTheAddressItNames(t *testing.T) {
	fake := &relayDaemon{}
	fake.serve(t)

	if err := (Relays{}).Start(relayOn("127.0.0.1")); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if address, bound := fake.binding(t); !bound || address != "127.0.0.1" {
		t.Fatalf("published on %q (bound %v), want 127.0.0.1", address, bound)
	}
}

// Empty was every interface before the SDK took parsed addresses, and still is: the zero address
// is serialised as nothing, which the daemon reads as all of them.
func TestARelayWithNoAddressPublishesOnEveryInterface(t *testing.T) {
	fake := &relayDaemon{}
	fake.serve(t)

	if err := (Relays{}).Start(relayOn("")); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if address, bound := fake.binding(t); !bound || address != "" {
		t.Fatalf("published on %q (bound %v), want every interface", address, bound)
	}
}

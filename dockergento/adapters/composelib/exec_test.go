package composelib

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

//
// Exec against a stand-in daemon on localhost. What is pinned is the shape of the answer, which
// the Compose library decides and hm reads: a command that ran and failed comes back as its exit
// code with an error beside it that says nothing (dockergento/app/after_start.go reads the code
// first for exactly that reason). Compose v5 moved Exec into its own package; this is where a
// change to that contract would show.
//

// execDaemon answers what one exec asks of the daemon: the service's container, the exec itself,
// its output on the attached stream, and the exit code it finished with.
type execDaemon struct {
	exitCode int
	output   string
}

func (d *execDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := apiPath.FindStringSubmatch(r.URL.Path)[2]

	w.Header().Set("Api-Version", "1.44")
	w.Header().Set("Content-Type", "application/json")

	labels := map[string]string{
		"com.docker.compose.project":          "shop",
		"com.docker.compose.service":          "nginx",
		"com.docker.compose.oneoff":           "False",
		"com.docker.compose.container-number": "1",
	}

	switch {
	case path == "/_ping":
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "OK")
	case path == "/containers/json":
		json.NewEncoder(w).Encode([]map[string]any{{ //nolint:errcheck
			"Id": "a1", "Names": []string{"/shop-nginx-1"}, "Labels": labels, "State": "running",
		}})
	case path == "/containers/a1/json":
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"Id": "a1", "Name": "/shop-nginx-1",
			"State":  map[string]any{"Running": true, "Status": "running"},
			"Config": map[string]any{"Labels": labels},
		})
	case path == "/containers/a1/exec":
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"Id":"e1"}`)
	case path == "/exec/e1/start":
		d.attach(w)
	case path == "/exec/e1/json":
		json.NewEncoder(w).Encode(map[string]any{"ID": "e1", "Running": false, "ExitCode": d.exitCode}) //nolint:errcheck
	default:
		http.NotFound(w, r)
	}
}

// attach is the daemon's side of `exec start` without a TTY: the connection is taken over, and the
// output goes back multiplexed — an eight-byte header naming the stream and the length, then the
// bytes — until the daemon closes it, which is how the client learns the command finished.
func (d *execDaemon) attach(w http.ResponseWriter) {
	conn, buffered, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()

	buffered.WriteString("HTTP/1.1 101 UPGRADED\r\n" + //nolint:errcheck
		"Content-Type: application/vnd.docker.multiplexed-stream\r\n" +
		"Connection: Upgrade\r\nUpgrade: tcp\r\n\r\n")

	header := make([]byte, 8)
	header[0] = 1
	binary.BigEndian.PutUint32(header[4:], uint32(len(d.output)))

	buffered.Write(header)         //nolint:errcheck
	buffered.WriteString(d.output) //nolint:errcheck
	buffered.Flush()               //nolint:errcheck

	// Closed the way the daemon closes it: the output side first, which is the end of the
	// command for the client, then the rest once the client is done with its side. Closing the
	// whole connection at once, with the client's stdin still unread, answers it with a reset —
	// "connection reset by peer" instead of the exit code, which is what -race's slower timing
	// turned up in CI
	if tcp, ok := conn.(*net.TCPConn); ok {
		tcp.CloseWrite()              //nolint:errcheck
		io.Copy(io.Discard, buffered) //nolint:errcheck
	}
}

// execOn runs `sh -c test` in the nginx service against daemon and returns what Exec answered and
// what the command wrote on stdout.
func execOn(t *testing.T, daemon *execDaemon) (int, string, error) {
	t.Helper()

	project, files := onFakeDaemon(t, daemon)

	stdout, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()

	stdin, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()

	status, failure := Orchestrator{Stdin: stdin, Stdout: stdout, Stderr: stdout}.
		Exec(project, files, "nginx", []string{"sh", "-c", "test"}, core.ExecOptions{User: "root"})

	written, err := os.ReadFile(stdout.Name())
	if err != nil {
		t.Fatal(err)
	}

	return status, string(written), failure
}

func TestACommandThatFailsInsideTheContainerComesBackAsItsCodeWithAnEmptyError(t *testing.T) {
	status, written, err := execOn(t, &execDaemon{exitCode: 3, output: "checked\n"})

	if status != 3 {
		t.Fatalf("status = %d (err %v), want the command's exit code 3", status, err)
	}

	// The error beside the code is there, and says nothing: printing it is a blank line
	if err == nil || err.Error() != "" {
		t.Fatalf("err = %#v, want an error with no message", err)
	}

	// The positive control: the command did run through the fake, its output reached stdout
	if !strings.Contains(written, "checked") {
		t.Fatalf("stdout = %q, want the command's output", written)
	}
}

func TestACommandThatSucceedsInsideTheContainerComesBackAsZeroAndNoError(t *testing.T) {
	status, written, err := execOn(t, &execDaemon{exitCode: 0, output: "checked\n"})

	if status != 0 || err != nil {
		t.Fatalf("Exec = (%d, %v), want (0, nil)", status, err)
	}

	if !strings.Contains(written, "checked") {
		t.Fatalf("stdout = %q, want the command's output", written)
	}
}

package dockerd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

// Relays are the containers that hold a tunnel or a forwarded port open: no environment's, found
// by name.
type Relays struct{}

// Remove takes away, forcing them, the containers named name, or whose name starts with it.
func (Relays) Remove(name string, prefix bool) (bool, error) {
	docker, err := connect()
	if err != nil {
		return false, err
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The name filter is a regular expression over the name, as `docker ps --filter name=` takes it
	pattern := "^/?" + name
	if !prefix {
		pattern += "$"
	}

	listed, err := docker.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("name", pattern),
	})
	if err != nil {
		return false, err
	}

	for _, one := range listed.Items {
		if _, err := docker.ContainerRemove(ctx, one.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			return true, err
		}
	}

	return len(listed.Items) > 0, nil
}

// Start creates and starts a relay, detached, pulling its image first when it is not here — which
// `docker run` does by itself and the API does not.
func (Relays) Start(relay core.Relay) error {
	config := &container.Config{Image: relay.Image, Cmd: relay.Command}
	host := &container.HostConfig{AutoRemove: relay.AutoRemove}

	// The port and the address are read before the daemon is reached, so a relay that cannot be
	// published where it asked to be neither pulls its image nor leaves a container behind. Both
	// used to travel as text for the daemon to reject; the SDK now parses them on this side, and
	// its MustParsePort would end the process over a port out of range instead of reporting it
	if relay.HostPort != 0 {
		port, err := network.ParsePort(strconv.Itoa(relay.ContainerPort) + "/tcp")
		if err != nil {
			return fmt.Errorf("the relay's container port: %w", err)
		}

		address, err := hostIP(relay.HostIP)
		if err != nil {
			return err
		}

		config.ExposedPorts = network.PortSet{port: struct{}{}}
		host.PortBindings = network.PortMap{port: []network.PortBinding{
			{HostIP: address, HostPort: strconv.Itoa(relay.HostPort)},
		}}
	}

	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	ctx := context.Background()

	if _, err := docker.ImageInspect(ctx, relay.Image); err != nil {
		pulled, err := docker.ImagePull(ctx, relay.Image, client.ImagePullOptions{})
		if err != nil {
			return err
		}

		io.Copy(io.Discard, pulled) //nolint:errcheck
		pulled.Close()              //nolint:errcheck
	}

	networks := map[string]*network.EndpointSettings{}
	if relay.Network != "" {
		networks[relay.Network] = &network.EndpointSettings{}
	}

	created, err := docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: config, HostConfig: host, Name: relay.Name,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: networks}})
	if err != nil {
		return err
	}

	if _, err := docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		docker.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true}) //nolint:errcheck

		return err
	}

	return nil
}

// Logs is what a relay has written so far, both streams together, as `docker logs name 2>&1`.
func (Relays) Logs(name string) (string, error) {
	docker, err := connect()
	if err != nil {
		return "", err
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	logs, err := docker.ContainerLogs(ctx, name, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", err
	}
	defer logs.Close()

	var both bytes.Buffer

	stdcopy.StdCopy(&both, &both, logs) //nolint:errcheck

	return both.String(), nil
}

// Wait returns when a relay stops, or is removed. A relay that is already gone is not an error:
// that is what closing it from somewhere else looks like.
func (Relays) Wait(name string) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	waited := docker.ContainerWait(context.Background(), name, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})

	select {
	case <-waited.Error:
		return nil
	case <-waited.Result:
		return nil
	}
}

// hostIP is the address a published port binds to; empty, as before, is every interface.
//
// The SDK takes a parsed address where it used to take the text and leave the daemon to reject
// what was not one. Turning a parse failure into the zero address would be the quiet version of
// that mistake: the zero address is how "every interface" is said, so a relay asked to listen on
// one address only — the tunnel binds to 127.0.0.1 so nothing else on the network can reach it —
// would be open to all of them. An address that does not parse is refused instead.
func hostIP(address string) (netip.Addr, error) {
	if address == "" {
		return netip.Addr{}, nil
	}

	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("the relay's host address is not an IP address: %w", err)
	}

	return parsed, nil
}

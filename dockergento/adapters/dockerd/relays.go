package dockerd

import (
	"bytes"
	"context"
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

	config := &container.Config{Image: relay.Image, Cmd: relay.Command}
	host := &container.HostConfig{AutoRemove: relay.AutoRemove}

	if relay.HostPort != 0 {
		port := network.MustParsePort(strconv.Itoa(relay.ContainerPort) + "/tcp")
		config.ExposedPorts = network.PortSet{port: struct{}{}}
		host.PortBindings = network.PortMap{port: []network.PortBinding{
			{HostIP: hostIP(relay.HostIP), HostPort: strconv.Itoa(relay.HostPort)},
		}}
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
// SPIKE: an address that does not parse also becomes every interface here, where the daemon used
// to reject it; a real migration should return the parse error instead.
func hostIP(address string) netip.Addr {
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return netip.Addr{}
	}

	return parsed
}

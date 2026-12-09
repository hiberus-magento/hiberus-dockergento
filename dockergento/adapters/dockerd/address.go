package dockerd

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

// Address is where a container can be reached: its address on every network it is attached to,
// one after the other in the order of the networks' names, which is what
// `docker inspect -f '{{range.NetworkSettings.Networks}}{{.IPAddress}}{{end}}'` prints — the
// template ranges over the map in key order and puts nothing between the addresses.
func (e Engine) Address(id string) (string, error) {
	docker, err := connect()
	if err != nil {
		return "", err
	}
	defer docker.Close()

	timeout := e.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	inspected, err := docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return "", err
	}

	if inspected.Container.NetworkSettings == nil {
		return "", nil
	}

	names := make([]string, 0, len(inspected.Container.NetworkSettings.Networks))
	for name := range inspected.Container.NetworkSettings.Networks {
		names = append(names, name)
	}

	sort.Strings(names)

	var address strings.Builder

	for _, name := range names {
		if endpoint := inspected.Container.NetworkSettings.Networks[name]; endpoint != nil {
			// The daemon writes a network the container has no address on as "", which the SDK
			// reads as the zero address — and that one prints as "invalid IP", not as nothing
			if endpoint.IPAddress.IsValid() {
				address.WriteString(endpoint.IPAddress.String())
			}
		}
	}

	return address.String(), nil
}

// Exposed are the TCP ports a container exposes, published or not.
func (e Engine) Exposed(id string) ([]int, error) {
	docker, err := connect()
	if err != nil {
		return nil, err
	}
	defer docker.Close()

	timeout := e.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	inspected, err := docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return nil, err
	}

	if inspected.Container.Config == nil {
		return nil, nil
	}

	ports := make([]int, 0, len(inspected.Container.Config.ExposedPorts))

	for port := range inspected.Container.Config.ExposedPorts {
		if port.Proto() == "tcp" {
			ports = append(ports, int(port.Num()))
		}
	}

	sort.Ints(ports)

	return ports, nil
}

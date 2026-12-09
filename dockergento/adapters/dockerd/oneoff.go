package dockerd

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

// OneOff runs a container that belongs to no environment and removes it afterwards.
type OneOff struct {
	// Out is where what it says goes. Empty means this process's output.
	Out io.Writer
}

// Run pulls the image if it is not here, runs it attached to the given network, and removes it.
func (o OneOff) Run(reference string, command []string, attached string, binds []core.Bind, tty bool) (int, error) {
	docker, err := connect()
	if err != nil {
		return 0, err
	}
	defer docker.Close()

	ctx := context.Background()

	// An image that is not here is not an error to report to somebody: it is a pull
	if _, err := docker.ImageInspect(ctx, reference); err != nil {
		pulled, err := docker.ImagePull(ctx, reference, client.ImagePullOptions{})
		if err != nil {
			return 0, err
		}

		io.Copy(io.Discard, pulled) //nolint:errcheck
		pulled.Close()              //nolint:errcheck
	}

	mounts := make([]mount.Mount, 0, len(binds))

	for _, bind := range binds {
		mounts = append(mounts, mount.Mount{
			Type: mount.TypeBind, Source: bind.Source, Target: bind.Target,
		})
	}

	networks := map[string]*network.EndpointSettings{}
	if attached != "" {
		networks[attached] = &network.EndpointSettings{}
	}

	created, err := docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: &container.Config{Image: reference, Cmd: command, Tty: tty,
		AttachStdout: true, AttachStderr: true},
		HostConfig:       &container.HostConfig{Mounts: mounts, AutoRemove: false},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: networks}})
	if err != nil {
		return 0, err
	}

	// Removed whatever happens, including when this returns early: a tool that runs for a minute
	// and leaves a container behind is a tool that fills a machine
	defer docker.ContainerRemove(ctx, created.ID, //nolint:errcheck
		client.ContainerRemoveOptions{Force: true})

	logs, err := docker.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{
		Stream: true, Stdout: true, Stderr: true,
	})
	if err != nil {
		return 0, err
	}
	defer logs.Close()

	if _, err := docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return 0, err
	}

	out := o.Out
	if out == nil {
		out = os.Stdout
	}

	if tty {
		io.Copy(out, logs.Reader) //nolint:errcheck
	} else {
		stdcopy.StdCopy(out, out, logs.Reader) //nolint:errcheck
	}

	waited := docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})

	select {
	case err := <-waited.Error:
		return 0, err
	case status := <-waited.Result:
		return int(status.StatusCode), nil
	}
}

// Volumes runs a container with volumes attached and gives back what it said.
//
// Volumes and not directories of this machine, because on macOS a volume lives inside a virtual
// machine and its mountpoint does not exist out here: measuring or copying a data directory has
// to happen from inside something that can see it.
func (o OneOff) Volumes(reference string, command []string, mounts map[string]string, out io.Writer) (int, error) {
	docker, err := connect()
	if err != nil {
		return 0, err
	}
	defer docker.Close()

	ctx := context.Background()

	attached := make([]mount.Mount, 0, len(mounts))

	for name, target := range mounts {
		readOnly := strings.HasSuffix(target, ":ro")

		attached = append(attached, mount.Mount{
			Type:     mount.TypeVolume,
			Source:   name,
			Target:   strings.TrimSuffix(target, ":ro"),
			ReadOnly: readOnly,
		})
	}

	created, err := docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: &container.Config{Image: reference, Cmd: command, Entrypoint: []string{"/bin/bash"},
		AttachStdout: true, AttachStderr: true},
		HostConfig: &container.HostConfig{Mounts: attached},
	})
	if err != nil {
		return 0, err
	}

	defer docker.ContainerRemove(ctx, created.ID, //nolint:errcheck
		client.ContainerRemoveOptions{Force: true})

	logs, err := docker.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{
		Stream: true, Stdout: true, Stderr: true,
	})
	if err != nil {
		return 0, err
	}
	defer logs.Close()

	if _, err := docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return 0, err
	}

	if out == nil {
		out = io.Discard
	}

	stdcopy.StdCopy(out, io.Discard, logs.Reader) //nolint:errcheck

	waited := docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})

	select {
	case err := <-waited.Error:
		return 0, err
	case status := <-waited.Result:
		return int(status.StatusCode), nil
	}
}

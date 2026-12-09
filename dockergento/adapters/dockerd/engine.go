// Package dockerd talks to the Docker daemon through its API.
//
// Through the API and not by running `docker` and reading its output: parsing the formatted
// output of a CLI is a contract nobody promised, and a single query here replaces the twelve
// column format string the shell implementation had to keep in step with three readers.
package dockerd

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

// Engine is the daemon.
type Engine struct {
	// Timeout bounds every call. A daemon that is starting, or a VM that is paused, answers
	// eventually or never — and a CLI that hangs is worse than one that fails.
	Timeout time.Duration
}

// Containers returns every container on the machine, running or not.
func (e Engine) Containers() ([]core.Container, error) {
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

	listed, err := docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}

	containers := make([]core.Container, 0, len(listed.Items))

	for _, item := range listed.Items {
		published := make([]string, 0, len(item.Ports))

		for _, port := range item.Ports {
			if port.PublicPort != 0 {
				published = append(published, strconv.Itoa(int(port.PublicPort)))
			}
		}

		name := ""
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}

		mounts := make([]core.Mount, 0, len(item.Mounts))

		for _, mount := range item.Mounts {
			mounts = append(mounts, core.Mount{
				Type:        string(mount.Type),
				Destination: mount.Destination,
			})
		}

		networks := make([]string, 0, len(item.NetworkSettings.Networks))

		for name := range item.NetworkSettings.Networks {
			networks = append(networks, name)
		}

		sort.Strings(networks)

		containers = append(containers, core.Container{
			Labels:         item.Labels,
			Networks:       networks,
			Mounts:         mounts,
			Name:           name,
			Published:      published,
			ID:             item.ID,
			Running:        item.State == container.StateRunning,
			StateName:      string(item.State),
			ComposeProject: item.Labels["com.docker.compose.project"],
			ComposeService: item.Labels["com.docker.compose.service"],
			Project:        item.Labels["hm.project"],
			Root:           item.Labels["hm.root"],
			Worktree:       item.Labels["hm.worktree"],
			Magento:        item.Labels["hm.magento"],
			WorkingDir:     item.Labels["com.docker.compose.project.working_dir"],
		})
	}

	return containers, nil
}

// Remove takes containers away, forcing them.
//
// Forcing, because what this removes has no directory left: there is no configuration to stop it
// politely with, and a running container of an environment nobody can reach is not something to
// wait for.
func (e Engine) Remove(ids []string) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	for _, id := range ids {
		if _, err := docker.ContainerRemove(ctx, id,
			client.ContainerRemoveOptions{Force: true, RemoveVolumes: false}); err != nil {
			return err
		}
	}

	return nil
}

// stopConcurrency is how many containers are asked to stop at once. Eight at a time and not one
// after another: the docker CLI stops the list concurrently, and hm start -s pays this on every
// start — a machine holding four environments of nine services would otherwise serialise
// thirty-six shutdowns.
const stopConcurrency = 8

// Stop stops containers by id, without removing them.
//
// It does not stop at the first one that refuses, the same as `docker stop a b c`: every id is
// asked, and the ones that would not die come back so they can be named. The deadline is per
// container rather than one budget for the whole batch, and failed is rebuilt in the order the
// ids came in, so the message this produces is the same every time.
func (e Engine) Stop(ids []string) ([]string, error) {
	docker, err := connect()
	if err != nil {
		return nil, err
	}
	defer docker.Close()

	refused := make([]bool, len(ids))
	semaphore := make(chan struct{}, stopConcurrency)

	var wg sync.WaitGroup

	for index, id := range ids {
		wg.Add(1)
		semaphore <- struct{}{}

		go func(index int, id string) {
			defer wg.Done()
			defer func() { <-semaphore }()

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if _, err := docker.ContainerStop(ctx, id, client.ContainerStopOptions{}); err != nil {
				refused[index] = true
			}
		}(index, id)
	}

	wg.Wait()

	failed := make([]string, 0, len(ids))

	for index, id := range ids {
		if refused[index] {
			failed = append(failed, id)
		}
	}

	return failed, nil
}

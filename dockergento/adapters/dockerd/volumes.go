package dockerd

import (
	"context"
	"sort"
	"time"

	"github.com/moby/moby/client"
)

// Volumes is the Docker volumes on this machine.
type Volumes struct {
	Timeout time.Duration
}

// Labelled returns every volume carrying a label, with the labels it carries and its name under
// the key "name".
func (v Volumes) Labelled(label string) ([]map[string]string, error) {
	docker, err := connect()
	if err != nil {
		return nil, err
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	listed, err := docker.VolumeList(ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", label),
	})
	if err != nil {
		return nil, err
	}

	found := make([]map[string]string, 0, len(listed.Items))

	for _, one := range listed.Items {
		labels := map[string]string{"name": one.Name}

		for key, value := range one.Labels {
			labels[key] = value
		}

		found = append(found, labels)
	}

	return found, nil
}

func (v Volumes) Exists(name string) bool {
	return v.Labels(name) != nil
}

// Labels of one volume, or nil when there is no such volume.
func (v Volumes) Labels(name string) map[string]string {
	docker, err := connect()
	if err != nil {
		return nil
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	found, err := docker.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if err != nil {
		return nil
	}

	labels := map[string]string{}
	for key, value := range found.Volume.Labels {
		labels[key] = value
	}

	return labels
}

func (v Volumes) Create(name string, labels map[string]string) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	_, err = docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: labels})

	return err
}

func (v Volumes) Remove(name string) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	_, err = docker.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})

	return err
}

// All is every volume on this machine, whether this tool made it or not.
func (v Volumes) All() ([]string, error) {
	docker, err := connect()
	if err != nil {
		return nil, err
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	listed, err := docker.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(listed.Items))

	for _, one := range listed.Items {
		names = append(names, one.Name)
	}

	sort.Strings(names)

	return names, nil
}

// Users are the containers holding a volume, of any state.
func (v Volumes) Users(name string) ([]string, error) {
	docker, err := connect()
	if err != nil {
		return nil, err
	}
	defer docker.Close()

	ctx, cancel := v.deadline()
	defer cancel()

	listed, err := docker.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("volume", name),
	})
	if err != nil {
		return nil, err
	}

	users := make([]string, 0, len(listed.Items))

	for _, one := range listed.Items {
		if len(one.Names) > 0 {
			users = append(users, trimSlash(one.Names[0]))
		}
	}

	return users, nil
}

func trimSlash(name string) string {
	if len(name) > 0 && name[0] == '/' {
		return name[1:]
	}

	return name
}

func (v Volumes) deadline() (context.Context, context.CancelFunc) {
	timeout := v.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}

	return context.WithTimeout(context.Background(), timeout)
}

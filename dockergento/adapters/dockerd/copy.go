package dockerd

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/moby/moby/client"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
	"github.com/hiberus-magento/hiberus-dockergento/dockergento/ports"
)

//
// Moving files between this machine and a container.
//
// Through the daemon's own copy, which takes and gives a tar stream: the same thing `docker cp`
// does, without the process. What it is for is the one case macOS makes necessary — the code lives
// in a volume for speed, so what is written on one side has to be carried to the other.
//

// Files copies between the host and a container.
type Files struct{}

var _ ports.MeteredFileTransfer = Files{}

// The skipping copy out app.Transfer looks for; said here so that a changed signature is a build
// error rather than a copy that quietly writes vendor twice.
var _ interface {
	FromSkipping(id, source, target string, skip []string, meter ports.CopyMeter) error
} = Files{}

// Into copies a file or a directory from this machine into a container.
//
// The target is a directory, as it is for `docker cp`: a file lands in it under its own name, and
// a directory lands in it as itself.
func (f Files) Into(id, source, target string) error {
	return f.IntoMetered(id, source, target, nil)
}

// IntoMetered is Into, telling meter how far it has got; a nil meter is Into.
func (Files) IntoMetered(id, source, target string, meter ports.CopyMeter) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	read, write := io.Pipe()

	go func() {
		write.CloseWithError(pack(write, source, meter)) //nolint:errcheck
	}()

	defer read.Close()

	_, err = docker.CopyToContainer(context.Background(), id, client.CopyToContainerOptions{
		DestinationPath: target,
		Content:         read,
	})

	return err
}

// From copies a path out of a container onto this machine.
func (f Files) From(id, source, target string) error {
	return f.FromMetered(id, source, target, nil)
}

// FromMetered is From, telling meter how far it has got; a nil meter is From.
func (f Files) FromMetered(id, source, target string, meter ports.CopyMeter) error {
	return f.FromSkipping(id, source, target, nil, meter)
}

// FromSkipping is FromMetered leaving unwritten the entries named in skip at the top of the
// copied tree: the daemon still sends them, but nothing of them lands on this machine.
func (Files) FromSkipping(id, source, target string, skip []string, meter ports.CopyMeter) error {
	docker, err := connect()
	if err != nil {
		return err
	}
	defer docker.Close()

	copied, err := docker.CopyFromContainer(context.Background(), id, client.CopyFromContainerOptions{SourcePath: source})
	if err != nil {
		return err
	}
	stream := copied.Content
	defer stream.Close()

	return unpackSkipping(stream, target, topOf(source), skip, meter)
}

// topOf is the name the daemon gives the top of the tree it sends for source: the path's own name,
// or "." for a copy of a directory's contents (`/var/www/html/.`), whose entries come as `./…`.
func topOf(source string) string {
	if strings.HasSuffix(source, "/.") {
		return "."
	}

	return filepath.Base(source)
}

// pack writes a path into a tar stream, as the daemon expects to receive it.
func pack(out io.Writer, source string, meter ports.CopyMeter) error {
	// "dir/." is what is in dir, as `docker cp dir/.` reads it; Clean would turn it into dir
	// itself, and its contents would land one level down, under dir's own name
	contents := strings.HasSuffix(filepath.ToSlash(source), "/.")
	source = filepath.Clean(source)

	info, err := os.Stat(source)
	if err != nil {
		return err
	}

	archive := tar.NewWriter(out)
	defer archive.Close()

	count := newTally(meter)

	// A file is sent under its own name; a directory is sent as itself with everything under it,
	// which is what makes the two behave the way `docker cp` behaves
	base := filepath.Dir(source)
	if contents && info.IsDir() {
		base = source
	}

	if !info.IsDir() {
		return add(archive, source, filepath.Base(source), count)
	}

	return filepath.Walk(source, func(path string, entry os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Judged against the tree being sent, not the directory that holds it: copying `.git`
		// itself by name is still a copy of what was named
		if under, err := filepath.Rel(source, path); err == nil && core.LeftOutOfCopies(filepath.ToSlash(under)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		name, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}

		// The directory whose contents are sent is the target itself: it has no entry of its own
		if name == "." {
			return nil
		}

		return add(archive, path, name, count)
	})
}

// add writes one entry, following what it finds rather than what it was told: a symbolic link
// carried across as a link is a link to somewhere that does not exist on the other side.
func add(archive *tar.Writer, path, name string, count *tally) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}

	if info.Mode()&os.ModeSymlink != 0 {
		if info, err = os.Stat(path); err != nil {
			// A link to nothing is skipped rather than failing the copy: it is somebody's
			// leftover, and the rest of the tree is what was asked for
			return nil //nolint:nilerr
		}
	}

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}

	header.Name = filepath.ToSlash(name)

	if err := archive.WriteHeader(header); err != nil {
		return err
	}

	count.entry(header)

	if info.IsDir() {
		return nil
	}

	file, err := os.Open(path) //nolint:gosec
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = io.Copy(archive, count.through(file))

	return err
}

// unpack writes a tar stream from the daemon onto this machine.
//
// The stream carries the copied path as its top-level entry. When the target is where that entry
// should land, its own name is stripped: `docker cp container:/x/y ./y` writes `./y`, not `./y/y`.
func unpack(stream io.Reader, target, top string, meter ports.CopyMeter) error {
	return unpackSkipping(stream, target, top, nil, meter)
}

// unpackSkipping is unpack leaving out the entries whose first name under the top is in skip.
func unpackSkipping(stream io.Reader, target, top string, skip []string, meter ports.CopyMeter) error {
	archive := tar.NewReader(stream)
	strip := filepath.Base(target) == top
	count := newTally(meter)

	for {
		header, err := archive.Next()
		if err == io.EOF {
			return nil
		}

		if err != nil {
			return err
		}

		name := header.Name
		if strip {
			name = strings.TrimPrefix(strings.TrimPrefix(name, top), "/")
		}

		under := underTop(name, top, strip)
		if core.LeftOutOfCopies(under) || skipped(under, skip) {
			continue
		}

		path := filepath.Join(target, filepath.Clean("/"+name))

		// Nothing is written outside the target, whatever the stream says its entries are called
		if !strings.HasPrefix(path, filepath.Clean(target)) {
			return fmt.Errorf("refusing to write outside %s: %s", target, header.Name)
		}

		count.entry(header)

		if err := restore(count.through(archive), header, path); err != nil {
			return err
		}
	}
}

// skipped is whether an entry is one of the paths in skip or under one: a name at the top, such as
// vendor, or a nested path, such as a bind mount at dev/tests/unit, which leaves its siblings alone.
func skipped(under string, skip []string) bool {
	for _, one := range skip {
		if one = pathpkg.Clean(one); under == one || strings.HasPrefix(under, one+"/") {
			return true
		}
	}

	return false
}

// underTop is an entry's name relative to the top of the copied tree. A stream whose top was not
// already stripped carries it as the first element, unless it is ".", which path.Clean removes.
func underTop(name, top string, stripped bool) string {
	under := pathpkg.Clean(name)

	if !stripped && top != "." {
		if first, rest, _ := strings.Cut(under, "/"); first == top {
			return rest
		}
	}

	return under
}

func restore(archive io.Reader, header *tar.Header, path string) error {
	switch header.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(path, os.FileMode(header.Mode))
	case tar.TypeReg:
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}

		file, err := create(path, os.FileMode(header.Mode))
		if err != nil {
			return err
		}
		defer file.Close()

		_, err = io.Copy(file, archive) //nolint:gosec

		return err
	case tar.TypeSymlink:
		os.Remove(path) //nolint:errcheck

		return os.Symlink(header.Linkname, path)
	}

	// Anything else — a device, a socket — is not something a project's code contains, and
	// recreating one is not something this should be doing
	return nil
}

// create opens path to be written from scratch. A read-only file already there is removed and
// written anew, as `docker cp` replaces it: git keeps its objects 0444, and a package installed
// from source carries them under vendor. That needs only its directory to be writable; when even
// that is not, the error names the file and why.
func create(path string, mode os.FileMode) (*os.File, error) {
	flags := os.O_CREATE | os.O_TRUNC | os.O_WRONLY

	file, err := os.OpenFile(path, flags, mode)
	if errors.Is(err, fs.ErrPermission) && os.Remove(path) == nil {
		file, err = os.OpenFile(path, flags, mode)
	}

	if err != nil {
		var failed *fs.PathError
		if errors.As(err, &failed) {
			err = failed.Err
		}

		return nil, fmt.Errorf("could not write %s: %w", path, err)
	}

	return file, nil
}

// tally counts what a copy carries, the contents of its files and how many there are, and tells
// the meter as it goes. A nil tally counts nothing, which is a copy without a meter.
type tally struct {
	meter        ports.CopyMeter
	bytes, files int64
}

func newTally(meter ports.CopyMeter) *tally {
	if meter == nil {
		return nil
	}

	return &tally{meter: meter}
}

// entry counts one entry of the archive; only a regular file is a file, a directory or a link is
// not what anybody is counting.
func (t *tally) entry(header *tar.Header) {
	if t == nil || header.Typeflag != tar.TypeReg {
		return
	}

	t.files++
	t.meter(t.bytes, t.files)
}

// through is what a file's contents are read through to be counted.
func (t *tally) through(contents io.Reader) io.Reader {
	if t == nil {
		return contents
	}

	return io.TeeReader(contents, t)
}

func (t *tally) Write(block []byte) (int, error) {
	t.bytes += int64(len(block))
	t.meter(t.bytes, t.files)

	return len(block), nil
}

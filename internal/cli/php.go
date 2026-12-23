package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hiberus-magento/hiberus-dockergento/dockergento"
	"github.com/hiberus-magento/hiberus-dockergento/dockergento/core"
)

// The service everything PHP runs in. Named once: three commands mean the same container by it.
const phpService = "phpfpm"

// magento is the Magento CLI, which is the command people run most of all.
func magento(args []string, stdout, stderr io.Writer, jsonOutput bool) int {
	project, code := codeProjectOr(stderr, jsonOutput, "magento")
	if code != 0 {
		return code
	}

	return inside(project, append([]string{"php", "./bin/magento"}, args...), "",
		stdout, stderr, jsonOutput, "magento")
}

// composer is Composer, with the two things it is not allowed to do said before it starts.
func composer(args []string, stdout, stderr io.Writer, jsonOutput bool) int {
	if len(args) > 0 && args[0] == "create-project" {
		return failure(stderr, jsonOutput, "composer", exitUsage, "wrong_command",
			fmt.Sprintf("create-project is not compatible with %s", binaryName()),
			binaryName()+" create-project")
	}

	project, code := codeProjectOr(stderr, jsonOutput, "composer")
	if code != 0 {
		return code
	}

	//
	// A worktree that reads the main checkout's dependencies cannot write to them.
	//
	// The mount is read-only, so Composer would fail on a read-only filesystem — an error about
	// permissions, three layers down, for something that is a decision rather than an accident.
	//
	if writesDependencies(args) && project.Worktree != nil && project.Worktree.SharedVendor {
		return failure(stderr, jsonOutput, "composer", exitBlocked, "shared_dependencies",
			fmt.Sprintf("This worktree reads the dependencies of %s, so Composer cannot write to them",
				project.Worktree.ParentRoot),
			fmt.Sprintf("Change composer.json in this branch and run %s worktree remove/add, or work on dependencies in the main checkout", binaryName()))
	}

	if mirrorsVendor(args) {
		return composerMirroringVendor(project, args, stdout, stderr, jsonOutput)
	}

	return composerInside(project, args, stdout, stderr, jsonOutput)
}

// composerInside runs Composer in the php container, as inside runs anything, with one thing
// added: when Composer could not resolve the dependencies, it is asked again, without installing
// anything, whether security advisories are why, and the advisories it names are said with the
// command that accepts them. Composer's own exit code is what comes back either way.
//
// Asked again rather than read as it runs: Composer's output goes straight from the container to
// the terminal, which is what keeps its colours, progress and width, and nothing in hm sees it
// pass. The second resolution costs time only when the first already failed.
func composerInside(project core.Project, args []string, stdout, stderr io.Writer, jsonOutput bool) int {
	status := inside(project, append([]string{"composer"}, args...), "", stdout, stderr, jsonOutput, "composer")

	// 2 is how Composer ends when the dependencies do not resolve; only the subcommands that
	// resolve them can be refused for advisories
	if status != 2 || !writesDependencies(args) {
		return status
	}

	if !jsonOutput {
		fmt.Fprintf(stderr, "\nChecking whether security advisories are why, without installing anything...\n")
	}

	dryRun := append(append([]string{"sh", "-c", `exec composer "$@" 2>&1`, "composer"}, args...),
		"--dry-run", "--no-interaction", "--no-scripts", "--no-ansi")

	printed, _, err := newEngine(stdout, stderr, jsonOutput).Capture(project.Root, phpService, dryRun)
	if err != nil {
		return status
	}

	ids, setting := core.BlockedAdvisories(printed)
	if len(ids) == 0 {
		return status
	}

	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = `"` + id + `"`
	}

	return failure(stderr, jsonOutput, "composer", status, "insecure_packages",
		"Composer did not install packages affected by security advisories: "+strings.Join(ids, ", "),
		fmt.Sprintf("Read them at https://packagist.org/security-advisories/ first. To accept them in this project: "+
			"%s exec composer config --json --merge %s '[%s]', then repeat %s composer %s",
			binaryName(), setting, strings.Join(quoted, ", "), binaryName(), strings.Join(args, " ")))
}

// composerMirroringVendor is Composer on macOS for the four subcommands that write the
// dependencies, where the code lives in a volume rather than a mount: the host's vendor is copied
// in, Composer runs, and the whole workdir is copied back out over the host's.
//
// Ported from composer.sh, step for step and in its order. A step that fails stops the rest with
// its own code, as set -e did there: copying back a tree Composer never finished writing, or
// clearing the host's vendor when nothing will replace it, is how a failed install becomes a lost
// one.
func composerMirroringVendor(project core.Project, args []string,
	stdout, stderr io.Writer, jsonOutput bool) int {
	//
	// From a worktree with no environment of its own the dance would restart phpfpm and rewrite
	// the dependencies of the main checkout.
	//
	// The engine refuses the restart anyway, but its way out says "repeat with --force", and after
	// `composer` that flag is Composer's: `hm composer install --force` never reaches hm. So it is
	// said here, before the restart, with the form hm does read.
	//
	if project.ServesAnotherCheckout() && os.Getenv("HM_FORCE") != "1" {
		return failure(stderr, jsonOutput, "composer", exitBlocked, "blocked_in_worktree",
			fmt.Sprintf("'composer %s' is refused from a worktree on macOS: it would restart phpfpm and rewrite the dependencies of %s",
				args[0], project.Root),
			fmt.Sprintf("Run it from %s, or repeat as %s --force composer %s",
				project.Root, binaryName(), strings.Join(args, " ")))
	}

	tool := newEngine(stdout, stderr, jsonOutput)
	dir := here()
	fail := func(err error) int { return report(stderr, jsonOutput, "composer", err) }

	if err := tool.Restart(dir, core.RestartOptions{Services: []string{phpService}}); err != nil {
		return fail(err)
	}

	if err := tool.CopyInto(dir, []string{"vendor"}, false); err != nil {
		return fail(err)
	}

	if code := composerInside(project, args, stdout, stderr, jsonOutput); code != 0 {
		return code
	}

	// The files a Magento project ships at its root go in too, so that the copy back out, which
	// covers the whole workdir, brings back the host's own and not whatever Composer left there
	files, err := tool.DefaultMagentoFiles()
	if err != nil {
		return fail(err)
	}

	if err := tool.CopyInto(dir, files, false); err != nil {
		return fail(err)
	}

	// Stopped for the copy back out, so that nothing writes to the tree while it is being read.
	// From here on phpfpm is started again whatever fails: composer.sh's set -e left it stopped,
	// and the next `hm exec` answered "service phpfpm is not running" on top of the real failure
	err = tool.Stop(dir, core.StopOptions{Services: []string{phpService}})

	cleared := err == nil
	if cleared {
		err = tool.ClearVendor(dir)
	}

	// Vendor first, then the rest of the workdir without it: a copy that fails later in the tree
	// then leaves the host with the vendor it just emptied already back
	if err == nil {
		err = tool.CopyFrom(dir, []string{"vendor", "."})
	}

	started := tool.Start(dir, dockergento.StartOptions{Services: []string{phpService}})
	if err == nil {
		return fail(started)
	}

	// What failed first is what is reported; a start that failed too is said beside it
	var hints []string
	if cleared && vendorIsEmpty(project) {
		hints = append(hints, fmt.Sprintf("the host's vendor is empty; the container has it: %s copy-from-container vendor",
			binaryName()))
	}

	if started != nil {
		hints = append(hints, fmt.Sprintf("phpfpm could not be started again: %v; run %s start", started, binaryName()))
	}

	return failHinted(stderr, jsonOutput, "composer", err, hints)
}

// vendorIsEmpty reports whether the host's vendor holds nothing ClearVendor would have removed.
// Judged on the disk rather than on which copy failed: vendor and the rest go in one call, and
// what to say is what is there.
func vendorIsEmpty(project core.Project) bool {
	entries, err := os.ReadDir(filepath.Join(project.Root, project.MagentoDir, "vendor"))
	if err != nil {
		return os.IsNotExist(err)
	}

	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			return false
		}
	}

	return true
}

// failHinted reports err as report does, with hints added to whatever way out it already had.
func failHinted(stderr io.Writer, jsonOutput bool, command string, err error, hints []string) int {
	var refusal core.Refusal
	if asRefusal(err, &refusal) {
		if refusal.Hint != "" {
			hints = append([]string{refusal.Hint}, hints...)
		}

		return failure(stderr, jsonOutput, command, refusal.Code, refusal.Kind, refusal.Message,
			strings.Join(hints, ". "))
	}

	return failure(stderr, jsonOutput, command, exitDocker, "docker_failed", err.Error(), strings.Join(hints, ". "))
}

// inside runs a command in the php container and answers with that command's own exit code.
func inside(project core.Project, command []string, user string,
	stdout, stderr io.Writer, jsonOutput bool, name string) int {
	status, err := newEngine(stdout, stderr, jsonOutput).
		Exec(project.Root, phpService, command, terminalOptions(user))
	if status != 0 {
		return status
	}

	return report(stderr, jsonOutput, name, err)
}

// terminalOptions asks for a terminal only when there is one, which is what the docker CLI does:
// asking for one where there is none is how a command that works by hand fails in CI.
func terminalOptions(user string) core.ExecOptions {
	return core.ExecOptions{
		User:        user,
		Interactive: true,
		Tty:         isTerminal(os.Stdin) && isTerminal(os.Stdout),
	}
}

// unattendedOptions runs a command that reads nothing from the keyboard: a terminal for its output
// when there is one, and no stdin. A command that holds stdin leaves the docker CLI's copy of it
// reading the terminal after the command ends, and whatever is typed next — the answer to the
// next question — goes to that copy instead of to hm.
func unattendedOptions(user string) core.ExecOptions {
	return core.ExecOptions{
		User: user,
		Tty:  isTerminal(os.Stdout),
	}
}

func writesDependencies(args []string) bool {
	if len(args) == 0 {
		return false
	}

	switch args[0] {
	case "install", "update", "require", "remove":
		return true
	}

	return false
}

// mirrorsVendor reports whether this is the Composer invocation that rewrites the host's
// dependency tree: one of the four subcommands that write the dependencies, on macOS.
//
// There they do not simply run in the container: the dependencies are copied in, Composer runs,
// and the whole tree is copied back out over the host's — which empties the host's vendor
// directory on the way. On Linux the code is a bind mount and the same four just run.
func mirrorsVendor(args []string) bool {
	return goos == "darwin" && writesDependencies(args)
}

// goos is the platform the vendor dance is decided on. A variable so that a test on Linux can
// pin both answers rather than skip one of them; production never sets it.
var goos = runtime.GOOS

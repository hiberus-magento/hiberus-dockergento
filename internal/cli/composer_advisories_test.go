package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// What Composer 2.10 printed for Magento 2.4.9, captured from a real `composer install --dry-run`.
const predisRefusedOutput = `Your requirements could not be resolved to an installable set of packages.

  Problem 1
    - magento/product-community-edition 2.4.9 requires predis/predis ^2.0 -> found predis/predis[v2.0.0, ..., v2.4.1] but these were not loaded, because they are affected by security advisories ("PKSA-b567-hr8h-6y87"). Go to https://packagist.org/security-advisories/ to find advisory details. To ignore the advisories, add their IDs to the "policy.advisories.ignore-id" config or add the package to "policy.advisories.ignore". To turn the feature off entirely, you can set "policy.advisories.block" to false.
`

const predisAccepted = `hm exec composer config --json --merge policy.advisories.ignore-id '["PKSA-b567-hr8h-6y87"]'`

// composerAnswering makes Composer itself end with status, and its dry run print printed and end
// with dryStatus.
func composerAnswering(status int, printed string, dryStatus int) func([]string) (outcome, bool) {
	return func(command []string) (outcome, bool) {
		switch {
		case len(command) > 0 && command[0] == "composer":
			return outcome{status: status}, true
		case slices.Contains(command, "--dry-run"):
			return outcome{status: dryStatus, captured: printed}, true
		}

		return outcome{}, false
	}
}

func dryRunOf(args ...string) []string {
	return append(append([]string{"sh", "-c", `exec composer "$@" 2>&1`, "composer"}, args...),
		"--dry-run", "--no-interaction", "--no-scripts", "--no-ansi")
}

func captures(calls []call) [][]string {
	var asked [][]string
	for _, one := range calls {
		if one.Method == "Capture" {
			asked = append(asked, one.Command)
		}
	}

	return asked
}

func TestComposerSaysWhichAdvisoriesBlockedTheInstallAndHowToAcceptThem(t *testing.T) {
	for _, platform := range []string{"linux", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			onPlatform(t, platform)
			fake := answering(t)
			fake.project = composerShop()
			fake.byCommand = composerAnswering(2, predisRefusedOutput, 2)

			var stderr bytes.Buffer
			if code := composer([]string{"install"}, io.Discard, &stderr, false); code != 2 {
				t.Fatalf("composer install = %d, want Composer's own 2", code)
			}

			if diff := cmp.Diff([][]string{dryRunOf("install")}, captures(fake.calls)); diff != "" {
				t.Errorf("asked again, without installing (-want +got):\n%s", diff)
			}

			for _, want := range []string{
				"Composer did not install packages affected by security advisories: PKSA-b567-hr8h-6y87",
				"https://packagist.org/security-advisories/",
				predisAccepted,
				"then repeat hm composer install",
			} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr misses %q:\n%s", want, stderr.String())
				}
			}

			// On macOS the dance stops where Composer failed: nothing is copied back out
			for _, one := range fake.calls {
				if one.Method == "Stop" || one.Method == "CopyFrom" {
					t.Errorf("after a failed Composer the dance went on to %s", one.Method)
				}
			}
		})
	}
}

func TestTheAdvisoryRefusalIsAnEnvelopeInJSON(t *testing.T) {
	onPlatform(t, "linux")
	fake := answering(t)
	fake.project = composerShop()
	fake.byCommand = composerAnswering(2, predisRefusedOutput, 2)

	var stderr bytes.Buffer
	if code := composer([]string{"update"}, io.Discard, &stderr, true); code != 2 {
		t.Fatalf("composer update = %d, want 2", code)
	}

	var envelope struct {
		OK    bool `json:"ok"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &envelope); err != nil {
		t.Fatalf("stderr is not one envelope: %v\n%s", err, stderr.String())
	}

	if envelope.OK || envelope.Error.Type != "insecure_packages" || !strings.Contains(envelope.Error.Hint, predisAccepted) {
		t.Errorf("envelope = %+v", envelope)
	}
}

func TestComposerFailuresThatAreNotAdvisoriesStayAsTheyWere(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		status    int
		printed   string
		dryStatus int
		dryErr    error
		asked     bool
	}{
		{name: "a conflict of another kind", args: []string{"install"}, status: 2, printed: "  Problem 1\n    - Root composer.json requires a/b ^9 -> no matching package found.\n", dryStatus: 2, asked: true},
		{name: "the dry run could not run", args: []string{"require", "a/b"}, status: 2, dryErr: errors.New("no daemon"), asked: true},
		{name: "a failure that is not a resolution", args: []string{"install"}, status: 1},
		{name: "a subcommand that resolves nothing", args: []string{"validate"}, status: 2},
		{name: "a success", args: []string{"install"}, status: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onPlatform(t, "linux")
			fake := answering(t)
			fake.project = composerShop()
			answer := composerAnswering(tc.status, tc.printed, tc.dryStatus)
			fake.byCommand = func(command []string) (outcome, bool) {
				out, ok := answer(command)
				if slices.Contains(command, "--dry-run") {
					out.err = tc.dryErr
				}

				return out, ok
			}

			var stderr bytes.Buffer
			if code := composer(tc.args, io.Discard, &stderr, false); code != tc.status {
				t.Fatalf("composer %v = %d, want Composer's own %d", tc.args, code, tc.status)
			}

			if asked := len(captures(fake.calls)) > 0; asked != tc.asked {
				t.Errorf("asked again = %v, want %v", asked, tc.asked)
			}

			if strings.Contains(stderr.String(), "affected by security advisories") || strings.Contains(stderr.String(), "→") {
				t.Errorf("an advisory hint where there is none:\n%s", stderr.String())
			}
		})
	}
}

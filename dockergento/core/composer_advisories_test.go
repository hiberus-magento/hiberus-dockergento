package core

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// What Composer 2.10 printed for Magento 2.4.9, captured from a real `composer install --dry-run`.
const predisRefused = `No composer.lock file present. Updating dependencies to latest instead of installing from lock file. See https://getcomposer.org/install for more information.
Loading composer repositories with package information
Updating dependencies
Your requirements could not be resolved to an installable set of packages.

  Problem 1
    - Root composer.json requires magento/product-community-edition 2.4.9 -> satisfiable by magento/product-community-edition[2.4.9].
    - magento/product-community-edition 2.4.9 requires predis/predis ^2.0 -> found predis/predis[v2.0.0, ..., v2.4.1] but these were not loaded, because they are affected by security advisories ("PKSA-b567-hr8h-6y87"). Go to https://packagist.org/security-advisories/ to find advisory details. To ignore the advisories, add their IDs to the "policy.advisories.ignore-id" config or add the package to "policy.advisories.ignore". To turn the feature off entirely, you can set "policy.advisories.block" to false.
`

func TestBlockedAdvisoriesReadsWhatComposerRefused(t *testing.T) {
	for _, tc := range []struct {
		name   string
		output string
		ids    []string
		key    string
	}{
		{
			name:   "the real refusal",
			output: predisRefused,
			ids:    []string{"PKSA-b567-hr8h-6y87"},
			key:    "policy.advisories.ignore-id",
		},
		{
			name: "several problems and several advisories, each id once in the order seen",
			output: `  Problem 1
    - a/a 1.0 requires b/b ^1 -> found b/b[1.0] but these were not loaded, because they are affected by security advisories ("GHSA-aaaa-bbbb-cccc", "CVE-2026-1234"). To ignore the advisories, add their IDs to the "policy.advisories.ignore-id" config or add the package to "policy.advisories.ignore".
  Problem 2
    - c/c 1.0 requires b/b ^1 -> found b/b[1.0] but these were not loaded, because they are affected by security advisories ("CVE-2026-1234", "PKSA-1111-2222-3333"). To ignore the advisories, add their IDs to the "policy.advisories.ignore-id" config or add the package to "policy.advisories.ignore".`,
			ids: []string{"GHSA-aaaa-bbbb-cccc", "CVE-2026-1234", "PKSA-1111-2222-3333"},
			key: "policy.advisories.ignore-id",
		},
		{
			name:   "colours from a terminal",
			output: "\x1b[37;41m - a/a requires b/b -> found b/b[1.0] but these were not loaded, because they are affected by security advisories (\"PKSA-b567-hr8h-6y87\"). To ignore the advisories, add their IDs to the \"\x1b[33mpolicy.advisories.ignore-id\x1b[39m\" config\x1b[39;49m",
			ids:    []string{"PKSA-b567-hr8h-6y87"},
			key:    "policy.advisories.ignore-id",
		},
		{
			name: "an ordinary conflict",
			output: `Your requirements could not be resolved to an installable set of packages.
  Problem 1
    - Root composer.json requires vendor/package ^9 -> no matching package found.`,
		},
		{
			name:   "advisories without the setting that ignores them",
			output: `found b/b[1.0] but these were not loaded, because they are affected by security advisories ("PKSA-b567-hr8h-6y87").`,
		},
		{
			name:   "an id that is not one is never put in a command",
			output: `found b/b[1.0] but these were not loaded, because they are affected by security advisories ("x'; rm -rf / #"). To ignore the advisories, add their IDs to the "policy.advisories.ignore-id" config`,
		},
		{
			name:   "a setting that is not one is never put in a command",
			output: `found b/b[1.0] but these were not loaded, because they are affected by security advisories ("PKSA-b567-hr8h-6y87"). To ignore the advisories, add their IDs to the "x' && rm -rf /" config`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids, key := BlockedAdvisories(tc.output)

			if diff := cmp.Diff(tc.ids, ids); diff != "" {
				t.Errorf("ids (-want +got):\n%s", diff)
			}

			if key != tc.key {
				t.Errorf("key = %q, want %q", key, tc.key)
			}
		})
	}
}

package core

import (
	"regexp"
	"slices"
)

var (
	// What Composer 2.10 says of the versions it would not load (Problem.php in Composer):
	// `affected by security advisories ("ID", "ID")`
	advisoryList = regexp.MustCompile(`affected by security advisories \(([^)]*)\)`)
	quotedValue  = regexp.MustCompile(`"([^"]*)"`)

	// And where it says to list them: `add their IDs to the "<setting>" config`
	advisorySetting = regexp.MustCompile(`add their IDs to the "([^"]*)" config`)

	// Both end up in a command for a shell, so only what they look like is let through: CVE,
	// GHSA and PKSA ids, and a dotted setting name
	advisoryID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)
	composerConfig = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)

	terminalEscape = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

// BlockedAdvisories reads Composer's output for the security advisories that kept packages from
// being loaded, and the setting Composer names for ignoring them. Each id comes once, in the order
// Composer gave it. Nothing comes back unless both are there: without the setting there is no
// command to say.
func BlockedAdvisories(output string) ([]string, string) {
	output = terminalEscape.ReplaceAllString(output, "")

	setting := advisorySetting.FindStringSubmatch(output)
	if setting == nil || !composerConfig.MatchString(setting[1]) {
		return nil, ""
	}

	var ids []string
	for _, list := range advisoryList.FindAllStringSubmatch(output, -1) {
		for _, quoted := range quotedValue.FindAllStringSubmatch(list[1], -1) {
			if id := quoted[1]; advisoryID.MatchString(id) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}

	if len(ids) == 0 {
		return nil, ""
	}

	return ids, setting[1]
}

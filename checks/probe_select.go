package checks

import (
	"regexp"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
)

// maxProbeCandidates bounds how many commands an input-validation probe
// tries before giving up (each candidate costs two subprocess runs).
const maxProbeCandidates = 5

// unsafeProbeNameRe matches command names that must never be executed by an
// active probe: destructive verbs, and commands with side effects outside the
// CLI (opening browsers or editors, starting shells, servers or login flows).
// It is checked on every path segment, so `mycli rm file` is unsafe too.
var unsafeProbeNameRe = regexp.MustCompile(`^(?:delete|del|rm|rmdir|remove|destroy|drop|purge|kill|reset|` +
	`uninstall|prune|wipe|erase|clean|clear|truncate|revoke|terminate|shred|nuke|flush|format|unlink|` +
	`open|browse|edit|shell|exec|run|ssh|console|serve|server|watch|attach|start|` +
	`login|logout|auth|signin|sign-in|signup|sign-up|help|completion|completions)$`)

// isProbeSafe reports whether cmd may be executed with crafted input: it must
// not be classified as mutating by the index, and no segment of its path may
// be a mutating, destructive or side-effecting verb.
func isProbeSafe(idx *discovery.CommandIndex, cmd *discovery.Command) bool {
	if cmd == nil || len(cmd.FullPath) == 0 {
		return false
	}
	if cmd.IsMutating || cmd.IsDestructive {
		return false
	}
	for _, m := range idx.Mutating() {
		if m == cmd {
			return false
		}
	}
	for i, seg := range cmd.FullPath {
		lower := strings.ToLower(seg)
		if i == 0 {
			// The binary name: only reject outright destructive tools (e.g. rm).
			if unsafeProbeNameRe.MatchString(lower) {
				return false
			}
			continue
		}
		if unsafeProbeNameRe.MatchString(lower) || discovery.IsMutatingName(lower) {
			return false
		}
		// Hyphenated operation names (aws "delete-bucket", "bucket-delete"):
		// any unsafe or mutating part makes the command unsafe to probe.
		for _, part := range strings.FieldsFunc(lower, func(r rune) bool { return r == '-' || r == '_' }) {
			if unsafeProbeNameRe.MatchString(part) || discovery.IsMutatingName(part) {
				return false
			}
		}
	}
	return true
}

// selectProbeCandidates returns up to maxProbeCandidates safe commands from
// cmds, read-only commands first, preserving the index's order otherwise.
func selectProbeCandidates(idx *discovery.CommandIndex, cmds []*discovery.Command) []*discovery.Command {
	var readOnly, other []*discovery.Command
	for _, cmd := range cmds {
		if !isProbeSafe(idx, cmd) {
			continue
		}
		if cmd.IsReadOnly || cmd.IsListLike {
			readOnly = append(readOnly, cmd)
		} else {
			other = append(other, cmd)
		}
	}
	out := make([]*discovery.Command, 0, len(readOnly)+len(other))
	out = append(out, readOnly...)
	out = append(out, other...)
	if len(out) > maxProbeCandidates {
		out = out[:maxProbeCandidates]
	}
	return out
}

// probeArgs builds the argument list for cmd (without the binary name), passing
// value either through flag f or as a positional argument when f is nil.
func probeArgs(cmd *discovery.Command, f *discovery.Flag, value string) []string {
	args := make([]string, 0, len(cmd.FullPath)+1)
	if len(cmd.FullPath) > 1 {
		// FullPath[0] is the binary name — the prober supplies it.
		args = append(args, cmd.FullPath[1:]...)
	}
	switch {
	case f != nil && f.Name != "":
		args = append(args, "--"+f.Name, value)
	case f != nil && f.ShortName != "":
		args = append(args, "-"+f.ShortName, value)
	default:
		args = append(args, value)
	}
	return args
}

func cmdLabel(cmd *discovery.Command) string {
	return strings.Join(cmd.FullPath, " ")
}

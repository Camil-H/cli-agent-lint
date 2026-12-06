package discovery

import (
	"regexp"
	"strings"
	"sync"
)

type FlagHit struct {
	Cmd  *Command
	Flag *Flag
}

// CommandIndex provides pre-computed lookups over a command tree,
// eliminating redundant full-tree walks across checks.
type CommandIndex struct {
	all           []*Command
	mutating      []*Command
	destructive   []*Command
	listLike      []*Command
	readOnly      []*Command
	fileAccepting []*Command
	stringInput   []*Command
	flags         map[string][]FlagHit
	cmds          map[string][]*Command
	lowerHelp     map[*Command]string // lazily populated by LowerHelp()
	lowerHelpMu   sync.RWMutex
	helpHits      map[string]*Command // keyword -> first command containing it (inverted index)
	helpHitsMu    sync.RWMutex
	helpMisses    map[string]bool // keywords confirmed absent from all help text
	cmdFlags      map[*Command]map[string]bool
}

func NewIndex(root *Command) *CommandIndex {
	idx := &CommandIndex{
		flags:      make(map[string][]FlagHit),
		cmds:       make(map[string][]*Command),
		lowerHelp:  make(map[*Command]string),
		helpHits:   make(map[string]*Command),
		helpMisses: make(map[string]bool),
		cmdFlags:   make(map[*Command]map[string]bool),
	}

	root.Walk(func(cmd *Command) {
		idx.all = append(idx.all, cmd)

		if cmd.IsMutating || cmd.IsDestructive || (isSubcommand(cmd) && IsMutatingName(cmd.Name)) {
			idx.mutating = append(idx.mutating, cmd)
		}
		if cmd.IsDestructive {
			idx.destructive = append(idx.destructive, cmd)
		}
		if cmd.IsListLike {
			idx.listLike = append(idx.listLike, cmd)
		}
		if cmd.IsReadOnly {
			idx.readOnly = append(idx.readOnly, cmd)
		}

		// Pre-compute file-accepting and string-input classifications.
		// The root of a multi-command CLI is excluded: its flags are global
		// options (config, profile, output...) rather than command input.
		// Walk order is deterministic, so both slices are too.
		if isInputCandidate(cmd) {
			if looksLikeFileCommand(cmd) || fileArgFlag(cmd) != nil {
				idx.fileAccepting = append(idx.fileAccepting, cmd)
			}
			if stringInputFlag(cmd) != nil {
				idx.stringInput = append(idx.stringInput, cmd)
			} else if len(cmd.Subcommands) == 0 && isSubcommand(cmd) {
				// Leaf command that might take positional arguments.
				idx.stringInput = append(idx.stringInput, cmd)
			}
		}

		cmdNameLower := strings.ToLower(cmd.Name)
		idx.cmds[cmdNameLower] = append(idx.cmds[cmdNameLower], cmd)

		flagSet := make(map[string]bool, len(cmd.Flags)+len(cmd.InheritedFlags))
		for _, flags := range [][]*Flag{cmd.Flags, cmd.InheritedFlags} {
			for _, f := range flags {
				hit := FlagHit{Cmd: cmd, Flag: f}
				if f.Name != "" {
					nameLower := strings.ToLower(f.Name)
					idx.flags[nameLower] = append(idx.flags[nameLower], hit)
					flagSet[nameLower] = true
				}
				if f.ShortName != "" {
					shortLower := strings.ToLower(f.ShortName)
					idx.flags[shortLower] = append(idx.flags[shortLower], hit)
					flagSet[shortLower] = true
				}
			}
		}
		idx.cmdFlags[cmd] = flagSet
	})

	return idx
}

// isSubcommand reports whether cmd is below the root. The root's name is the
// tool's own name, which says nothing about what it does.
func isSubcommand(cmd *Command) bool {
	return len(cmd.FullPath) > 1
}

// isInputCandidate excludes the root of a multi-command CLI from the
// file/string input classifications (its flags are global options).
func isInputCandidate(cmd *Command) bool {
	return isSubcommand(cmd) || len(cmd.Subcommands) == 0
}

// mutatingNameRe classifies state-changing command names. It is a superset
// of the parser's classifier: it adds create verbs such as "new" (needed by
// SA-5) and other obvious state-changing verbs, so active probes skip them.
var mutatingNameRe = regexp.MustCompile(`^(?:create|new|make|init|add|insert|put|post|register|upload|import|` +
	`update|set|unset|modify|edit|patch|write|apply|push|deploy|publish|merge|rename|move|mv|copy|cp|` +
	`install|uninstall|upgrade|migrate|restore|enable|disable|start|stop|restart|terminate|kill|send|` +
	`delete|del|remove|rm|rmdir|destroy|drop|purge|prune|reset|revoke|clean|clear|wipe|erase|truncate)$`)

// IsMutatingName reports whether a command name is a state-changing verb.
func IsMutatingName(name string) bool {
	return matchesNameOrVerb(mutatingNameRe, strings.ToLower(name))
}

// configFlagRe matches flags that select configuration, credentials or
// environment rather than command input. Probing them only tests config
// loading, and pointing them at crafted values can be harmful.
var configFlagRe = regexp.MustCompile(`^(?:config|configfile|config-file|config-dir|config-path|configuration|` +
	`profile|kubeconfig|context|kube-context|namespace|env|env-file|environment|` +
	`credentials|credentials-file|credential-file|token|token-file|auth|auth-file|api-key|key-file|` +
	`cert|cert-file|cacert|ca-cert|ca-file|tls-cert|tls-key|identity|identity-file|ssh-key|` +
	`home|data-dir|cache-dir|state-dir|log-file|log-dir|registry-config)$`)

// IsConfigStyleFlag reports whether a flag name selects config, profiles or
// credentials (e.g. --config, --profile, --kubeconfig).
func IsConfigStyleFlag(name string) bool {
	return configFlagRe.MatchString(strings.ToLower(name))
}

// hasNameToken reports whether name, split on - and _, has a token in kws.
func hasNameToken(name string, kws map[string]bool) bool {
	toks := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '-' || r == '_'
	})
	for _, tok := range toks {
		if kws[tok] {
			return true
		}
	}
	return false
}

var fileCommandTokens = map[string]bool{"file": true, "files": true, "open": true, "read": true, "load": true, "import": true}
var fileFlagTokens = map[string]bool{"file": true, "files": true, "path": true, "dir": true, "directory": true}

// looksLikeFileCommand returns true if a subcommand's name suggests file
// input. Names match on whole tokens ("file-upload" yes, "openssl" no).
func looksLikeFileCommand(cmd *Command) bool {
	return isSubcommand(cmd) && hasNameToken(cmd.Name, fileCommandTokens)
}

// takesValue reports whether f is a value-taking (non-boolean) flag.
func takesValue(f *Flag) bool {
	vt := strings.ToLower(strings.TrimSpace(f.ValueType))
	return vt != "" && vt != "bool" && vt != "boolean"
}

// fileArgFlag returns a value-taking flag whose name has a file/path/dir
// token (e.g. --file, --input-path, --output-dir), or nil. Descriptions are
// ignored, own flags are preferred over inherited ones, and config-style
// flags are never returned.
func fileArgFlag(cmd *Command) *Flag {
	for _, flags := range [][]*Flag{cmd.Flags, cmd.InheritedFlags} {
		for _, f := range flags {
			if f.Name == "" || !takesValue(f) || IsConfigStyleFlag(f.Name) {
				continue
			}
			if hasNameToken(f.Name, fileFlagTokens) {
				return f
			}
		}
	}
	return nil
}

var stringValueTypes = map[string]bool{"string": true, "str": true, "text": true, "name": true, "value": true}

// stringInputFlag returns a string-typed, non-config flag, or nil. Own flags
// are preferred over inherited ones, and free-form flags over enums.
func stringInputFlag(cmd *Command) *Flag {
	var enumFallback *Flag
	for _, flags := range [][]*Flag{cmd.Flags, cmd.InheritedFlags} {
		for _, f := range flags {
			if f.Name == "" || !stringValueTypes[strings.ToLower(f.ValueType)] || IsConfigStyleFlag(f.Name) {
				continue
			}
			if len(f.EnumValues) > 0 {
				if enumFallback == nil {
					enumFallback = f
				}
				continue
			}
			return f
		}
	}
	return enumFallback
}

func (idx *CommandIndex) All() []*Command           { return idx.all }
func (idx *CommandIndex) Mutating() []*Command      { return idx.mutating }
func (idx *CommandIndex) Destructive() []*Command   { return idx.destructive }
func (idx *CommandIndex) ListLike() []*Command      { return idx.listLike }
func (idx *CommandIndex) ReadOnly() []*Command      { return idx.readOnly }
func (idx *CommandIndex) FileAccepting() []*Command { return idx.fileAccepting }
func (idx *CommandIndex) StringInput() []*Command   { return idx.stringInput }

// FileArgFlag returns the flag name for a file-accepting flag on cmd, or "".
func (idx *CommandIndex) FileArgFlag(cmd *Command) string {
	if f := fileArgFlag(cmd); f != nil {
		return f.Name
	}
	return ""
}

// FileFlag returns the file-accepting flag on cmd, or nil.
func (idx *CommandIndex) FileFlag(cmd *Command) *Flag { return fileArgFlag(cmd) }

// StringInputFlag returns the flag name for a string-typed flag on cmd, or "".
func (idx *CommandIndex) StringInputFlag(cmd *Command) string {
	if f := stringInputFlag(cmd); f != nil {
		return f.Name
	}
	return ""
}

// StringFlag returns the string-input flag on cmd, or nil.
func (idx *CommandIndex) StringFlag(cmd *Command) *Flag { return stringInputFlag(cmd) }

// CmdHasFlag returns true if cmd has a flag matching any of the given names (O(1) per name).
func (idx *CommandIndex) CmdHasFlag(cmd *Command, names ...string) bool {
	fs := idx.cmdFlags[cmd]
	if fs == nil {
		return false
	}
	for _, n := range names {
		if fs[strings.ToLower(n)] {
			return true
		}
	}
	return false
}

func (idx *CommandIndex) HasFlag(names ...string) bool {
	for _, n := range names {
		if len(idx.flags[strings.ToLower(n)]) > 0 {
			return true
		}
	}
	return false
}

func (idx *CommandIndex) FindFlag(names ...string) (*Flag, *Command) {
	for _, n := range names {
		hits := idx.flags[strings.ToLower(n)]
		if len(hits) > 0 {
			return hits[0].Flag, hits[0].Cmd
		}
	}
	return nil, nil
}

func (idx *CommandIndex) FindFlagAll(names ...string) []FlagHit {
	var result []FlagHit
	seen := make(map[*Flag]bool)
	for _, n := range names {
		for _, hit := range idx.flags[strings.ToLower(n)] {
			if !seen[hit.Flag] {
				seen[hit.Flag] = true
				result = append(result, hit)
			}
		}
	}
	return result
}

// CommandsByName returns all commands matching the name (case-insensitive).
func (idx *CommandIndex) CommandsByName(name string) []*Command {
	return idx.cmds[strings.ToLower(name)]
}

func (idx *CommandIndex) LowerHelp(cmd *Command) string {
	idx.lowerHelpMu.RLock()
	if h, ok := idx.lowerHelp[cmd]; ok {
		idx.lowerHelpMu.RUnlock()
		return h
	}
	idx.lowerHelpMu.RUnlock()

	h := strings.ToLower(cmd.RawHelp)

	idx.lowerHelpMu.Lock()
	idx.lowerHelp[cmd] = h
	idx.lowerHelpMu.Unlock()
	return h
}

func (idx *CommandIndex) HelpContains(keyword string) (*Command, bool) {
	return idx.helpContainsOne(keyword)
}

func (idx *CommandIndex) HelpContainsAny(keywords ...string) (*Command, bool) {
	for _, kw := range keywords {
		if cmd, ok := idx.helpContainsOne(kw); ok {
			return cmd, true
		}
	}
	return nil, false
}

// helpContainsOne checks if any command's help text contains the keyword.
// Results are cached: first lookup scans all commands, subsequent lookups are O(1).
func (idx *CommandIndex) helpContainsOne(keyword string) (*Command, bool) {
	idx.helpHitsMu.RLock()
	if cmd, ok := idx.helpHits[keyword]; ok {
		idx.helpHitsMu.RUnlock()
		return cmd, true
	}
	if idx.helpMisses[keyword] {
		idx.helpHitsMu.RUnlock()
		return nil, false
	}
	idx.helpHitsMu.RUnlock()

	// Cache miss — scan all commands.
	for _, cmd := range idx.all {
		if strings.Contains(idx.LowerHelp(cmd), keyword) {
			idx.helpHitsMu.Lock()
			idx.helpHits[keyword] = cmd
			idx.helpHitsMu.Unlock()
			return cmd, true
		}
	}

	idx.helpHitsMu.Lock()
	idx.helpMisses[keyword] = true
	idx.helpHitsMu.Unlock()
	return nil, false
}

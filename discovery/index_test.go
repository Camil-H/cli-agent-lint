package discovery

import (
	"testing"
)

func idxTestSub(name string, flags ...*Flag) *Command {
	return &Command{Name: name, FullPath: []string{"mycli", name}, Flags: flags}
}

func idxTestNames(cmds []*Command) []string {
	out := make([]string, len(cmds))
	for i, c := range cmds {
		out[i] = c.Name
	}
	return out
}

func TestIsMutatingName(t *testing.T) {
	for _, n := range []string{"new", "create", "make", "add", "import", "deploy", "delete", "rm", "purge", "prune", "reset", "kill", "NEW"} {
		if !IsMutatingName(n) {
			t.Errorf("IsMutatingName(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"list", "get", "show", "news", "renew-info", "status", "version"} {
		if IsMutatingName(n) {
			t.Errorf("IsMutatingName(%q) = true, want false", n)
		}
	}
}

func TestIndex_MutatingIncludesNewAndDestructive(t *testing.T) {
	root := &Command{
		Name:     "push", // the binary's own name must not classify the root
		FullPath: []string{"push"},
		Subcommands: []*Command{
			{Name: "new", FullPath: []string{"push", "new"}},
			{Name: "purge", FullPath: []string{"push", "purge"}, IsDestructive: true},
			{Name: "list", FullPath: []string{"push", "list"}, IsListLike: true},
		},
	}
	got := idxTestNames(NewIndex(root).Mutating())
	if len(got) != 2 || got[0] != "new" || got[1] != "purge" {
		t.Errorf("Mutating() = %v, want [new purge]", got)
	}
}

func TestIsConfigStyleFlag(t *testing.T) {
	for _, n := range []string{"config", "Config-File", "profile", "kubeconfig", "context", "credentials"} {
		if !IsConfigStyleFlag(n) {
			t.Errorf("IsConfigStyleFlag(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"file", "input", "name", "profile-name-filter", "directory"} {
		if IsConfigStyleFlag(n) {
			t.Errorf("IsConfigStyleFlag(%q) = true, want false", n)
		}
	}
}

func TestFileArgFlag_NameTokensOnly(t *testing.T) {
	tests := []struct {
		flag *Flag
		want string
	}{
		{&Flag{Name: "file", ValueType: "string"}, "file"},
		{&Flag{Name: "input-path", ValueType: "PATH"}, "input-path"},
		{&Flag{Name: "out_dir", ValueType: "string"}, "out_dir"},
		{&Flag{Name: "directory", ValueType: "DIR"}, "directory"},
		{&Flag{Name: "force", Description: "ignore nonexistent files"}, ""},
		{&Flag{Name: "file"}, ""}, // boolean, takes no value
		{&Flag{Name: "file", ValueType: "bool"}, ""},
		{&Flag{Name: "profile", ValueType: "string", Description: "profile from the config file"}, ""},
		{&Flag{Name: "direction", ValueType: "string"}, ""},
		{&Flag{Name: "filename-filter", ValueType: "string"}, ""},
		{&Flag{Name: "config", ValueType: "FILE"}, ""},
		{&Flag{Name: "input", ValueType: "string", Description: "path to the input file"}, ""},
	}
	for _, tt := range tests {
		got := ""
		if f := fileArgFlag(&Command{Name: "x", FullPath: []string{"mycli", "x"}, Flags: []*Flag{tt.flag}}); f != nil {
			got = f.Name
		}
		if got != tt.want {
			t.Errorf("fileArgFlag(%+v) = %q, want %q", *tt.flag, got, tt.want)
		}
	}
}

func TestFileArgFlag_PrefersOwnFlags(t *testing.T) {
	cmd := &Command{
		Name:           "cat",
		FullPath:       []string{"mycli", "cat"},
		Flags:          []*Flag{{Name: "file", ValueType: "string"}},
		InheritedFlags: []*Flag{{Name: "log-path", ValueType: "string"}},
	}
	if f := fileArgFlag(cmd); f == nil || f.Name != "file" {
		t.Errorf("expected own --file, got %+v", f)
	}
}

func TestLooksLikeFileCommand_Tokens(t *testing.T) {
	for name, want := range map[string]bool{
		"open": true, "file-upload": true, "read": true, "load": true,
		"openssl": false, "reader": false, "download": false, "fileserver": false,
	} {
		if got := looksLikeFileCommand(idxTestSub(name)); got != want {
			t.Errorf("looksLikeFileCommand(%q) = %v, want %v", name, got, want)
		}
	}
	// The root is never classified by its (binary) name.
	if looksLikeFileCommand(&Command{Name: "open", FullPath: []string{"open"}}) {
		t.Error("root should not be classified by its name")
	}
}

func TestStringInputFlag_SkipsConfigAndPrefersFreeForm(t *testing.T) {
	cmd := &Command{
		Name:     "get",
		FullPath: []string{"mycli", "get"},
		Flags: []*Flag{
			{Name: "config", ValueType: "string"},
			{Name: "profile", ValueType: "string"},
			{Name: "output", ValueType: "string", EnumValues: []string{"json", "text"}},
			{Name: "filter", ValueType: "string"},
		},
	}
	if f := stringInputFlag(cmd); f == nil || f.Name != "filter" {
		t.Errorf("expected --filter, got %+v", f)
	}

	onlyConfig := &Command{
		Name:     "get",
		FullPath: []string{"mycli", "get"},
		Flags:    []*Flag{{Name: "kubeconfig", ValueType: "string"}},
	}
	if f := stringInputFlag(onlyConfig); f != nil {
		t.Errorf("expected no string flag for config-only command, got %+v", f)
	}
}

func TestIndex_RootExcludedFromInputClassifications(t *testing.T) {
	root := &Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*Flag{
			{Name: "config", ValueType: "string"},
			{Name: "log-file", ValueType: "string"},
			{Name: "name", ValueType: "string"},
		},
		Subcommands: []*Command{
			idxTestSub("cat", &Flag{Name: "file", ValueType: "string"}),
			idxTestSub("show", &Flag{Name: "path", ValueType: "string"}),
			idxTestSub("status"),
		},
	}
	idx := NewIndex(root)

	got := idxTestNames(idx.FileAccepting())
	if len(got) != 2 || got[0] != "cat" || got[1] != "show" {
		t.Errorf("FileAccepting() = %v, want [cat show] (root excluded, index order)", got)
	}
	for _, c := range idx.StringInput() {
		if len(c.FullPath) == 1 {
			t.Errorf("root of a multi-command CLI should not be a string-input candidate")
		}
	}

	// Determinism: building the index again yields the same order.
	again := idxTestNames(NewIndex(root).FileAccepting())
	if len(again) != len(got) || again[0] != got[0] || again[1] != got[1] {
		t.Errorf("FileAccepting() order changed: %v vs %v", got, again)
	}
}

func TestIndex_SingleCommandRootIsCandidate(t *testing.T) {
	root := &Command{
		Name:     "mytool",
		FullPath: []string{"mytool"},
		Flags: []*Flag{
			{Name: "config", ValueType: "FILE"},
			{Name: "input-file", ValueType: "FILE"},
		},
	}
	idx := NewIndex(root)
	if len(idx.FileAccepting()) != 1 || idx.FileArgFlag(root) != "input-file" {
		t.Errorf("single-command root with --input-file should be file-accepting via input-file, got %v / %q",
			idxTestNames(idx.FileAccepting()), idx.FileArgFlag(root))
	}

	onlyConfig := &Command{
		Name:     "mytool",
		FullPath: []string{"mytool"},
		Flags:    []*Flag{{Name: "config", ValueType: "FILE"}, {Name: "profile", ValueType: "string"}},
	}
	idx = NewIndex(onlyConfig)
	if len(idx.FileAccepting()) != 0 || len(idx.StringInput()) != 0 {
		t.Errorf("root matching only via config flags should be excluded, got file=%v string=%v",
			idxTestNames(idx.FileAccepting()), idxTestNames(idx.StringInput()))
	}
}

func TestClassify_HyphenatedOperationNames(t *testing.T) {
	cases := []struct {
		name                          string
		mutating, destructive, listly bool
	}{
		{"delete-bucket", true, true, false},
		{"create_user", true, false, false},
		{"list-objects", false, false, true},
		{"describe-instances", false, false, false},
	}
	for _, tc := range cases {
		c := &Command{Name: tc.name}
		classifyCommand(c)
		if c.IsMutating != tc.mutating || c.IsDestructive != tc.destructive || c.IsListLike != tc.listly {
			t.Errorf("%s: mutating=%v destructive=%v listlike=%v", tc.name, c.IsMutating, c.IsDestructive, c.IsListLike)
		}
	}
	if !IsMutatingName("put-object") {
		t.Errorf("put-object should be mutating")
	}
}

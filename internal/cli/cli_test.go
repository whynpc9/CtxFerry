package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestValidateChecksGrammarWithoutRunning(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "init", "--preview", "abc", "--data-dir", "/nonexistent/data"},
		{"doctor", "--json"},
		{"project", "list", "--all"},
		{"exec", "dotnet", "test", "--filter", "Foo", "--json"},
		{"exec", "--variant", "dameng", "--use", "src=db:app", "go", "test", "./..."},
		{"exec", "--json", "go", "test", "--", "-v"},
		{"exec", "--", "dotnet", "test"},
		{"context", "put", "note", "--scope", "device", "--body", "only here"},
	} {
		if err := Validate(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"sync", "init", "--no-such-flag"},
		{"project", "bind", "a", "b"},
		{"no-such-command"},
		{"doctor", "--format", "json"},
		{"exec"},
		{"exec", "--"},
		{"context", "put", "note", "--local", "--body", "removed"},
	} {
		if err := Validate(args); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

func TestDetectRequestedJSONIgnoresChildFlagsAfterExec(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"exec", "mytool", "--json"}, false},
		{[]string{"exec", "--variant", "dameng", "mytool", "--json"}, false},
		{[]string{"exec", "--use", "db=pg:app", "mytool", "--json"}, false},
		{[]string{"exec", "--", "mytool", "--json"}, false},
		{[]string{"exec", "--json", "mytool"}, true},
		{[]string{"--json", "exec", "mytool"}, true},
		{[]string{"exec", "--variant", "dameng", "--json", "mytool"}, true},
		{[]string{"context", "show", "--json"}, true},
	} {
		if got := detectRequestedJSON(tc.args); got != tc.want {
			t.Errorf("detectRequestedJSON(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// The embedded agent Skill names commands for agents and humans to run; each
// must still parse.
func TestAgentSkillCommandsParse(t *testing.T) {
	raw, err := os.ReadFile("../app/skill_entry.md")
	if err != nil {
		t.Fatal(err)
	}
	commands := regexp.MustCompile("`ctxferry ([^`]+)`").FindAllStringSubmatch(string(raw), -1)
	if len(commands) < 10 {
		t.Fatalf("found only %d commands", len(commands))
	}
	for _, m := range commands {
		line := strings.TrimSuffix(m[1], " ...")
		args := regexp.MustCompile(`"[^"]*"|\S+`).FindAllString(line, -1)
		for i, arg := range args {
			args[i] = strings.Trim(arg, `"`)
		}
		if err := Validate(args); err != nil {
			t.Errorf("%s: %v", m[0], err)
		}
	}
}

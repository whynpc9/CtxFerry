package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	ctxcli "github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/provider"
)

// Every CLI command the desktop prints for people to copy must parse with the
// CLI it names. Arguments that are not literals are replaced by a placeholder,
// so this checks command names, flag names and argument counts.
func TestDesktopCommandsMatchCLIGrammar(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var checked, spread int
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "desktopCommand" || len(call.Args) < 2 {
				return true
			}
			if call.Ellipsis.IsValid() {
				spread++
				return true
			}
			args := []string{}
			for _, arg := range call.Args[1:] {
				value := "placeholder"
				if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					value, _ = strconv.Unquote(lit.Value)
				}
				args = append(args, value)
			}
			args = append(args, "--data-dir", "/data")
			if err := ctxcli.Validate(args); err != nil {
				t.Errorf("%s: %v: %v", fset.Position(call.Pos()), args, err)
			}
			checked++
			return true
		})
	}
	if checked == 0 {
		t.Fatal("found no desktop commands")
	}
	// Commands built from a slice are covered by their builder's own test.
	if spread != 6 {
		t.Fatalf("%d desktop commands are built from slices; give each a builder test", spread)
	}
}

func TestJoinCommandMatchesCLIGrammar(t *testing.T) {
	for _, subscriptions := range []string{"", "alpha, beta"} {
		args := append(joinArgs("git@github.com:owner/repo.git", subscriptions), "--data-dir", "/data")
		if err := ctxcli.Validate(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestReformCommandBuildersMatchCLIGrammar(t *testing.T) {
	var all [][]string
	for _, mode := range []string{"none", "instructions", "hook", "both"} {
		add, remove := deliveryPlan(mode, mode == "hook" || mode == "both")
		for _, s := range append(add, remove...) {
			all = append(all, s.args, append(slices.Clone(s.args), "--dry-run"))
		}
	}
	for _, variant := range []string{"", "staging"} {
		p, e := trustArgs(variant, "tok")
		all = append(all, p, e)
	}
	spec := &app.ArtifactStoreSpec{AccountID: "0123456789abcdef0123456789abcdef", Bucket: "blobs", Endpoint: "https://r2.example.com",
		AccessKeyID:     app.SecretSource{Provider: provider.Profile{Provider: "infisical", Name: "team"}, Locator: provider.Locator{ProjectID: "p", Environment: "e", Path: "/", Key: "K"}},
		SecretAccessKey: app.SecretSource{Provider: provider.Profile{Provider: "infisical", Name: "team"}, Locator: provider.Locator{ProjectID: "p", Environment: "e", Path: "/", Key: "S"}},
		Site:            &app.ArtifactSite{Bucket: "site", URL: "https://reports.example.com"},
		Encryption:      &app.ArtifactEncryption{Recipient: "age1abc", Default: true, Identity: app.SecretSource{Provider: provider.Profile{Provider: "infisical", Name: "team"}, Locator: provider.Locator{ProjectID: "p", Environment: "e", Path: "/", Key: "I"}}},
	}
	d := desktop{}
	all = append(all, d.storeSetArgs(spec))
	endpointOnly := *spec
	endpointOnly.AccountID = ""
	if args := d.storeSetArgs(&endpointOnly); slices.Contains(args, "--account") {
		t.Errorf("an empty account is passed: %v", args)
	} else {
		all = append(all, args)
	}
	for _, args := range all {
		if err := ctxcli.Validate(append(slices.Clone(args), "--data-dir", "/data")); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const trustHelp = `Review and enable secret delivery for the Project in this repository.

Trust is kept per device, Project, variant and repository (the Git clone shared
by its worktrees). The reviewed definition covers the env templates (the base
env plus the variant's), the Project subdirectory and every SecretBinding they
can deliver, with its provider and locator. A synchronized change to any of these
blocks secret delivery with execution-definition-changed until it is previewed
and enabled again. Trust records and grants stay on this device.

Confirm-each-run bindings also need approval for each run: exec prompts on a
terminal, and otherwise fails with approval-required and a token for
ctxferry trust grant.

enable and grant are a human's decision: inside a coding agent's session they
fail with human-required, and exec does not prompt there. This guards against
an agent approving itself by mistake; it is not a security boundary.`

func trustCommand(ctx context.Context, invoke invoker, project *string) *cobra.Command {
	group := &cobra.Command{Use: "trust", Short: "Review, enable and grant secret delivery on this device", Long: trustHelp}
	for _, action := range []string{"preview", "enable"} {
		var variant, preview string
		cmd := &cobra.Command{Use: action, Args: cobra.NoArgs, Long: trustHelp}
		cmd.Short = "Show the execution definition and what changed since it was enabled"
		if action == "enable" {
			cmd.Short = "Enable the previewed execution definition on this device"
			cmd.Flags().StringVar(&preview, "preview", "", "Preview token from trust preview")
		}
		cmd.Flags().StringVar(&variant, "variant", "", "Variant (default: the one matching this branch, else none)")
		cmd.RunE = withCWD(invoke, func(a app.App, cwd string) (any, error) {
			if action == "enable" {
				if err := requireHuman("trust enable"); err != nil {
					return nil, err
				}
				return a.EnableTrust(ctx, *project, cwd, variant, preview)
			}
			return a.PreviewTrust(ctx, *project, cwd, variant)
		})
		group.AddCommand(cmd)
	}
	group.AddCommand(&cobra.Command{Use: "pending", Short: "List this device's outstanding approval requests", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.PendingTrust(ctx) })})
	var ttl time.Duration
	grant := &cobra.Command{Use: "grant [token]", Short: "Approve the confirm-each-run request named by an approval-required token", Args: cobra.MaximumNArgs(1)}
	grant.Flags().DurationVar(&ttl, "ttl", 0, "Approve these bindings for any command (at most 1h), default this exact command once")
	grant.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			if err := requireHuman("trust grant"); err != nil {
				return nil, err
			}
			if len(args) == 1 {
				return a.GrantPendingLease(ctx, args[0], ttl, os.Getenv("CTXFERRY_APPROVED_REQUESTED_AT"))
			}
			if !interactive(cmd) {
				return nil, app.Fail("usage", "trust grant without a token requires an interactive terminal")
			}
			pending, err := a.PendingTrust(ctx)
			if err != nil {
				return nil, err
			}
			selected, err := selectLease(cmd.InOrStdin(), cmd.ErrOrStderr(), pending.Leases, ttl)
			if err != nil {
				return nil, err
			}
			return a.GrantPendingLease(ctx, selected.Token, ttl, selected.RequestedAt)
		})(cmd, args)
	}
	group.AddCommand(grant)
	return group
}

func deviceCommand(ctx context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "device", Short: "Show devices and manage this device's tags"}
	list := &cobra.Command{Use: "list", Short: "List this workspace's devices and their tags", Args: cobra.NoArgs,
		RunE: invoke(func(a app.App) (any, error) { return a.ListDevices(ctx) })}
	tag := &cobra.Command{Use: "tag", Short: "Manage this device's capability tags (OS and arch tags are implicit)"}
	for _, action := range []string{"add", "remove"} {
		cmd := &cobra.Command{Use: action + " <tag...>", Short: "Add or remove tags", Args: cobra.MinimumNArgs(1)}
		if action == "add" {
			cmd.Short = "Add tags, e.g. corp-vpn or macos-gui"
		} else {
			cmd.Short = "Remove tags"
		}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) {
				if action == "add" {
					return a.ChangeDeviceTags(ctx, args, nil)
				}
				return a.ChangeDeviceTags(ctx, nil, args)
			})(cmd, args)
		}
		tag.AddCommand(cmd)
	}
	group.AddCommand(list, tag)
	return group
}

func selectLease(in io.Reader, w io.Writer, leases []app.PendingLease, ttl time.Duration) (app.PendingLease, error) {
	var empty app.PendingLease
	var recent []app.PendingLease
	now := time.Now()
	for _, l := range leases {
		at, err := time.Parse(time.RFC3339Nano, l.RequestedAt)
		if err != nil || at.After(now) || now.Sub(at) > 10*time.Minute {
			continue
		}
		recent = append(recent, l)
		fmt.Fprintf(w, "[%d] ", len(recent))
		if err := renderJSON(w, l); err != nil {
			return empty, err
		}
	}
	if len(recent) == 0 {
		return empty, app.Fail("lease-not-found", "no pending request in the last 10 minutes")
	}
	reader := bufio.NewReader(in)
	index := 1
	if len(recent) > 1 {
		fmt.Fprint(w, "Select a request number: ")
		line, err := reader.ReadString('\n')
		n, parseErr := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || parseErr != nil || n < 1 || n > len(recent) {
			return empty, app.Fail("usage", "select a listed request number")
		}
		index = n
	}
	scope := "this command once"
	if ttl > 0 {
		scope = "these bindings for any command for " + ttl.String()
	}
	if _, err := fmt.Fprintf(w, "Approve request %d for %s? [y/N] ", index, scope); err != nil {
		return empty, err
	}
	line, err := reader.ReadString('\n')
	reply := strings.ToLower(strings.TrimSpace(line))
	if err != nil || (reply != "y" && reply != "yes") {
		return empty, app.Fail("approval-denied", "request was not approved")
	}
	return recent[index-1], nil
}

package app

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// doctorDelivery reports the Skill, instruction blocks and hooks as found, and
// whether the context for cwd fits through each registered hook.
func (a App) doctorDelivery(ctx context.Context, cwd string) DoctorDelivery {
	found, err := a.ReadAgentDelivery()
	out := DoctorDelivery{AgentDelivery: found}
	if err != nil {
		out.DoctorCheck = DoctorCheck{"unknown", "Could not resolve the agents' configuration directories"}
		return out
	}
	_, pathErr := exec.LookPath("ctxferry")
	out.DoctorCheck = deliveryCheck(found, pathErr == nil)
	if injection, err := a.InjectContext(ctx, cwd); err == nil {
		out.ContextCharacters = characters(injection.Markdown)
		if out.Status == "available" {
			out.Evidence += hookLimitWarning(found, out.ContextCharacters)
		}
	}
	return out
}

// hookLimitWarning names the registered hooks that would cut the context.
func hookLimitWarning(d AgentDelivery, size int) string {
	out := ""
	for _, item := range d.Harnesses {
		h, err := findHarness(item.Name)
		if err == nil && item.HookPresent() && h.hook.limit > 0 && size > h.hook.limit {
			out += fmt.Sprintf("; the context here has %d characters and %s shows only a preview of hook output over %d, so move some overlay text to reference documents", size, h.label, h.hook.limit)
		}
	}
	return out
}

func deliveryCheck(d AgentDelivery, onPath bool) DoctorCheck {
	var delivered, waiting, caveats []string
	unreadable, stale := false, false
	for _, item := range d.Harnesses {
		for _, e := range item.Entries() {
			unreadable = unreadable || e.State == "unreadable" && !item.Delivered()
			stale = stale || e.State == "stale"
		}
		switch {
		case item.Delivered():
			delivered = append(delivered, item.Label)
		case item.Detected:
			waiting = append(waiting, item.Label)
		}
		if h, err := findHarness(item.Name); err == nil && item.HookPresent() && h.hook.caveat != "" {
			caveats = append(caveats, h.hook.caveat)
		}
	}
	skill := func(state string) bool {
		return slices.ContainsFunc(d.Skill, func(e DeliveryEntry) bool { return e.State == state })
	}
	switch {
	case unreadable || skill("unreadable"):
		return DoctorCheck{"unknown", "An agent configuration file could not be read"}
	case skill("foreign"):
		return DoctorCheck{"unavailable", "Another ctxferry Skill is installed; replace it with ctxferry skill bootstrap install --force"}
	case len(delivered) == 0 && !stale && !skill("stale"):
		return DoctorCheck{"unavailable", "No instructions or hook tell agents to run ctxferry context inject; see ctxferry skill bootstrap --help"}
	case !onPath:
		return DoctorCheck{"unavailable", "Agents are told to run ctxferry, which is not on PATH here"}
	case stale || skill("stale"):
		return DoctorCheck{"stale", "The Skill, an instruction block or a hook is from another CtxFerry version; rerun ctxferry skill bootstrap install, with --instructions for the blocks and --hook for the hooks"}
	case skill("missing"):
		return DoctorCheck{"unavailable", "The ctxferry Skill is missing; run ctxferry skill bootstrap install"}
	}
	evidence := "Set up for " + wordList(delivered, "and")
	if len(waiting) > 0 {
		evidence += ", not " + wordList(waiting, "or")
	}
	for _, c := range caveats {
		evidence += "; " + c
	}
	return DoctorCheck{"available", evidence}
}

// wordList joins words as in a sentence: a, b and c.
func wordList(words []string, last string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " " + last + " " + words[len(words)-1]
}

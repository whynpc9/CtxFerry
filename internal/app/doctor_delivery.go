package app

import (
	"os/exec"
	"slices"
)

// doctorDelivery reports the Skill, instruction blocks and hooks as found.
func (a App) doctorDelivery() DoctorDelivery {
	found, err := a.ReadAgentDelivery()
	out := DoctorDelivery{AgentDelivery: found}
	if err != nil {
		out.DoctorCheck = DoctorCheck{"unknown", "Could not resolve the agents' configuration directories"}
		return out
	}
	_, pathErr := exec.LookPath("ctxferry")
	out.DoctorCheck = deliveryCheck(found, pathErr == nil)
	return out
}

func deliveryCheck(d AgentDelivery, onPath bool) DoctorCheck {
	all := slices.Concat(d.Skill, d.Instructions, []DeliveryEntry{d.Hook, d.CodexHook})
	has := func(state string) bool {
		return slices.ContainsFunc(all, func(e DeliveryEntry) bool { return e.State == state })
	}
	present := func(e DeliveryEntry) bool { return e.State == "present" }
	// Instructions are Codex's AGENTS.md, then Claude Code's CLAUDE.md.
	codex := len(d.Instructions) > 0 && present(d.Instructions[0]) || present(d.CodexHook)
	claude := len(d.Instructions) > 1 && present(d.Instructions[1]) || present(d.Hook)
	skill := !slices.ContainsFunc(d.Skill, func(e DeliveryEntry) bool { return e.State != "installed" })
	switch {
	case has("unreadable"):
		return DoctorCheck{"unknown", "An agent configuration file could not be read"}
	case has("foreign"):
		return DoctorCheck{"unavailable", "Another ctxferry Skill is installed; replace it with ctxferry skill bootstrap install --force"}
	case !codex && !claude && !has("stale"):
		return DoctorCheck{"unavailable", "No instructions or hook tell agents to run ctxferry context inject; see ctxferry skill bootstrap --help"}
	case !onPath:
		return DoctorCheck{"unavailable", "Agents are told to run ctxferry, which is not on PATH here"}
	case has("stale"):
		return DoctorCheck{"stale", "The Skill or an instruction block is from another CtxFerry version; rerun ctxferry skill bootstrap install, with --instructions for the block"}
	case !skill:
		return DoctorCheck{"unavailable", "The ctxferry Skill is missing; run ctxferry skill bootstrap install"}
	}
	evidence := "Set up for Claude Code and Codex"
	if !codex {
		evidence = "Set up for Claude Code, not Codex"
	} else if !claude {
		evidence = "Set up for Codex, not Claude Code"
	}
	if present(d.CodexHook) {
		evidence += "; Codex runs its hook only once trusted in /hooks, which is not checked"
	}
	return DoctorCheck{"available", evidence}
}

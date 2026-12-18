package cli

import (
	"os"

	"github.com/whynpc9/CtxFerry/internal/app"
)

// agentMarkers are the variables coding agents set in the commands they run.
var agentMarkers = []struct{ variable, agent string }{
	{"CLAUDECODE", "Claude Code"},
	{"CLAUDE_CODE_SESSION_ID", "Claude Code"},
	{"CODEX_THREAD_ID", "Codex"},
	{"CURSOR_AGENT", "Cursor"},
	{"GEMINI_CLI", "Gemini CLI"},
	{"ANTIGRAVITY_AGENT", "Antigravity"},
	{"GROK_AGENT", "Grok Build"},
	{"HERMES_SESSION_KEY", "Hermes"},
	{"OPENCODE_SESSION_ID", "OpenCode"},
	{"PI_CODING_AGENT", "Pi"},
	{"AI_AGENT", "a coding agent"},
}

// AgentVariables are the variables that mark an agent's session, for tests
// that must behave the same when an agent runs them.
func AgentVariables() []string {
	out := make([]string, len(agentMarkers))
	for i, m := range agentMarkers {
		out[i] = m.variable
	}
	return out
}

// agentSession names the coding agent this process runs under, or "".
func agentSession() string {
	for _, m := range agentMarkers {
		if os.Getenv(m.variable) != "" {
			return m.agent
		}
	}
	return ""
}

// requireHuman refuses an approval inside an agent's session. It keeps the
// honest path clear and is not a security boundary: an agent runs as the
// user and can unset the variables.
func requireHuman(command string) error {
	if agent := agentSession(); agent != "" {
		return app.Fail("human-required", command+" is a human's decision and was refused inside "+agent+
			"; ask the user to run it in their own terminal, outside the agent")
	}
	return nil
}

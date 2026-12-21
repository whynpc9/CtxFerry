package cli

import "github.com/whynpc9/CtxFerry/internal/app"

// requireHuman refuses an approval inside an agent's session. It keeps the
// honest path clear and is not a security boundary: an agent runs as the
// user and can unset the variables.
func requireHuman(command string) error {
	if agent := app.AgentSession(); agent != "" {
		return app.Fail("human-required", command+" is a human's decision and was refused inside "+agent+
			"; ask the user to run it in their own terminal, outside the agent")
	}
	return nil
}

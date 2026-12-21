// ctxferry:managed
// Written by `ctxferry hook install pi`; `ctxferry hook uninstall pi` removes it.
// Edits here are overwritten. Adds the output of `ctxferry context inject` to
// the system prompt: once per session, and again after a compaction.

export default function (pi: any) {
	let context: Promise<string> | undefined;

	const load = async (ctx: any): Promise<string> => {
		let problem = "";
		try {
			const result = await pi.exec("ctxferry", ["context", "inject"], { cwd: ctx.cwd, timeout: 10000 });
			if (result.code === 0) return result.stdout.trim();
			problem = result.stderr.trim() || `exit status ${result.code}`;
		} catch (error) {
			problem = String(error);
		}
		context = undefined; // Try again on the next run.
		if (ctx.hasUI) ctx.ui.notify(`CtxFerry context was not loaded: ${problem}`, "warning");
		return "";
	};

	pi.on("session_start", (_event: any, ctx: any) => {
		context = load(ctx);
	});
	pi.on("session_compact", (_event: any, ctx: any) => {
		context = load(ctx);
	});
	pi.on("before_agent_start", async (event: any, ctx: any) => {
		const text = await (context ??= load(ctx));
		if (!text) return;
		const options = event.systemPromptOptions;
		options.sections = { ...(options.sections ?? {}), ctxferry: text };
	});
}

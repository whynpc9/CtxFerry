// ctxferry:managed
// Written by `ctxferry hook install pi`; `ctxferry hook uninstall pi` removes it.
// Edits here are overwritten. Adds the output of `ctxferry context inject` to
// the system prompt: once per session, and again after a compaction.

import { execFile } from "node:child_process";
import { promisify } from "node:util";

const AGENT_MARKERS: string[] = __CTXFERRY_AGENT_MARKERS__;
const execute = promisify(execFile);
const timeout = 5 * 60_000;
const fresh = 120_000;

async function cli(cwd: string, args: string[], decision = false) {
	const env = { ...process.env };
	if (decision) {
		for (const key of Object.keys(env)) {
			if (AGENT_MARKERS.includes(key.toUpperCase())) delete env[key];
		}
		env.CTXFERRY_APPROVED_VIA = "pi-ui";
	}
	const { stdout } = await execute("ctxferry", [...args, "--json"], { cwd, env, timeout: 10000, maxBuffer: 1 << 25 });
	const result = JSON.parse(stdout);
	if (result.ok !== true) throw new Error("CtxFerry request failed");
	return result.data;
}

// Quote control characters in argv, paths and synced metadata. Tool output
// is only a lookup key and never supplies the title or approval arguments.
const quote = (value: any) => JSON.stringify(value).replace(/[\u007f-\u009f\u2028-\u202e\u2066-\u2069]/g,
	(c) => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
const age = (r: any) => Date.now() - Date.parse(r.requestedAt);
const key = (r: any) => r.token ?? r.digest;
const project = (r: any) => quote(r.projectSlug) + " (" + r.projectId + ") / " + quote(r.variant || "(base)");
const bindings = (items: any[]) => items.map((b) =>
	quote(b.ref) + " via " + quote(b.providerProfile) + " " + quote(b.locator) + " " + quote(b.trustMode)).join("\n");

function title(r: any) {
	const lines = [
		"Project / variant: " + project(r),
		"Repo: " + quote(r.repoScope),
		"Dir: " + quote(r.dir ?? r.checkoutDir),
		"Requested " + Math.floor(age(r) / 1000) + "s ago",
	];
	if (r.token) {
		lines.push("Secrets:\n" + bindings(r.bindings), "Command (argv): " + quote(r.command));
	} else {
		lines.push("Persistent trust: " + r.state,
			"Subdir: " + quote(r.definition.subdir),
			"Env templates: " + quote(r.definition.env),
			"Auto-exec: " + quote(r.definition.autoExec ?? []),
			"Secrets:\n" + bindings(r.definition.bindings));
		for (const change of r.changes) {
			lines.push(quote(change.field) + ": " + quote(change.enabled ?? null) + " → " + quote(change.current ?? null));
		}
	}
	return lines.join("\n");
}

function lookup(text: string) {
	if (text.includes("approval-required")) {
		return text.match(/"token"\s*:\s*"([0-9a-f]{24})"/)?.[1] ??
			text.match(/ctxferry trust grant ([0-9a-f]{24})\b/)?.[1];
	}
	if (/trust-required|execution-definition-changed/.test(text)) {
		return text.match(/"preview"\s*:\s*"([0-9a-f]{64})"/)?.[1] ??
			text.match(/\(preview ([0-9a-f]{64})\)/)?.[1];
	}
}

export default function (pi: any) {
	let context: Promise<string> | undefined;

	const load = async (ctx: any): Promise<string> => {
		let problem = "";
		try {
			const result = await pi.exec("ctxferry", ["context", "inject", "--auto-sync"], { cwd: ctx.cwd, timeout: 10000 });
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

	let queue = Promise.resolve<any>(undefined);
	const unanswered = new Map<string, number>();
	function enqueue(ctx: any, action: () => Promise<any>) {
		queue = queue.then(action).catch(() => {
			ctx.ui.notify("CtxFerry could not verify this request. Check ctxferry trust pending.", "warning");
		});
		return queue;
	}

	async function pending(ctx: any) {
		const data = await cli(ctx.cwd, ["trust", "pending"]);
		return [...data.leases, ...data.reviews];
	}

	async function review(ctx: any, r: any) {
		const once = "Approve this command once";
		const short = "Approve these bindings for 15 min";
		const hour = "Approve these bindings for 1 hour";
		const enable = "Enable on this device (persistent)";
		const choices = r.token ? [once, short, hour, "Deny"] :
			r.state === "execution-definition-changed" ? ["Not now", enable] : [enable, "Not now"];
		const answer = await ctx.ui.select(title(r), choices, { timeout });
		let scope: string;
		if (r.token && [once, short, hour].includes(answer)) {
			const ttl = answer === short ? "15m" : answer === hour ? "1h" : "";
			const args = ["trust", "grant", r.token, "--request", r.requestId];
			if (ttl) args.push("--ttl", ttl);
			const receipt = await cli(ctx.cwd, args, true);
			if (receipt.token !== r.token) throw new Error("Wrong grant");
			scope = ttl || "once";
		} else if (!r.token && answer === enable) {
			const args = ["--project", r.projectId, "trust", "enable"];
			if (r.variant) args.push("--variant", r.variant);
			const receipt = await cli(r.checkoutDir, [...args, "--preview", r.digest], true);
			if (receipt.state !== "enabled" || receipt.preview !== r.digest) throw new Error("Wrong preview");
			scope = "persistent";
		} else if (answer === undefined) {
			// Dismissed or timed out: nobody decided, so nothing is recorded.
			unanswered.set(key(r), Date.now() + fresh);
			return "[CtxFerry: the user did not answer in Pi; do not retry.]";
		} else {
			await cli(ctx.cwd, ["trust", "deny", key(r), ...(r.token ? ["--request", r.requestId] : [])], true);
			return "[CtxFerry: denied by the user in Pi; do not retry.]";
		}
		unanswered.delete(key(r));
		return "[CtxFerry: the user approved this in Pi (" + scope + "). Retry the exact command now.]";
	}

	pi.on("tool_result", async (event: any, ctx: any) => {
		if (!ctx.hasUI || !["bash", "powershell"].includes(event.toolName)) return;
		const id = lookup(event.content.filter((p: any) => p.type === "text").map((p: any) => p.text).join("\n"));
		if (!id) return;
		return enqueue(ctx, async () => {
			for (const [k, until] of unanswered) if (until <= Date.now()) unanswered.delete(k);
			if (unanswered.has(id)) return;
			const r = (await pending(ctx)).find((item) => key(item) === id);
			if (!r || !(age(r) >= 0 && age(r) <= fresh)) return;
			const text = await review(ctx, r);
			return { content: [...event.content, { type: "text", text }] };
		});
	});

	pi.registerCommand("ctxferry-approve", {
		description: "Review pending CtxFerry requests on this device",
		handler: async (_args: string, ctx: any) => {
			if (!ctx.hasUI) return;
			await enqueue(ctx, async () => {
				const requests = await pending(ctx);
				if (!requests.length) return ctx.ui.notify("No pending CtxFerry requests.", "info");
				const labels = requests.map((r) => project(r) + " — " + (r.token ? quote(r.command) : r.state) + " " + key(r));
				const selected = await ctx.ui.select("Pending CtxFerry requests", labels, { timeout });
				const r = requests[labels.indexOf(selected)];
				if (r) ctx.ui.notify(await review(ctx, r), "info");
			});
		},
	});
}

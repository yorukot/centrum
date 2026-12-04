import { strToU8, zipSync } from 'fflate';
import { ApiError, api, notifyError, unwrap } from '$lib/api';
import { toast } from '$lib/components/ui/toast';
import { copyText } from '$lib/utils';
import { downloadBlob, type Agent, type AgentTokenCreated } from './agents';

/** Most agents one create dialog makes at once. */
export const MAX_BULK = 50;

/**
 * Default name prefix for a harness: `claude-code` → `claude`, `gemini-cli` → `gemini`,
 * `codex` → `codex`; empty or `custom` → `agent`.
 */
export function prefixFromHarness(harness: string): string {
	const h = harness.trim().toLowerCase();
	if (!h || h === 'custom') return 'agent';
	const base = h.replace(/[-_ ](code|cli)$/, '');
	return (
		base
			.replace(/[^a-z0-9]+/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 80) || 'agent'
	);
}

/** A typed prefix, tidied: trimmed, without trailing dashes. */
export function cleanPrefix(value: string): string {
	return value.trim().replace(/-+$/, '');
}

/** `claude-7` → `claude` (a single name reused as a prefix). */
export function prefixOf(name: string): string {
	return cleanPrefix(name.trim().replace(/-\d+$/, ''));
}

/**
 * `count` names `<prefix>-1`, `<prefix>-2`, … skipping any already in `taken`
 * (lower-cased names) by continuing the numbering.
 */
export function planNames(prefix: string, count: number, taken: ReadonlySet<string>): string[] {
	const base = cleanPrefix(prefix) || 'agent';
	const names: string[] = [];
	for (let n = 1; names.length < count; n++) {
		const name = `${base}-${n}`;
		if (!taken.has(name.toLowerCase())) names.push(name);
	}
	return names;
}

/** Lower-cased names, for case-insensitive "already taken" checks. */
export function takenNames(names: Iterable<string>): Set<string> {
	return new Set([...names].map((n) => n.toLowerCase()));
}

/** `<agent-name>.md`, with characters that are awkward in file names replaced. */
export function agentsMdFilename(agentName: string): string {
	const safe = agentName.replace(/[^A-Za-z0-9._-]+/g, '-').replace(/^[-.]+|-+$/g, '');
	return `${safe || 'agent'}.md`;
}

/**
 * The challenge for agent `index` of a run: round-robin over `ids` (agent i gets
 * challenge i mod n); one ID is shared by all; none means unassigned.
 */
export function assignmentFor(ids: readonly string[], index: number): string | null {
	return ids.length ? (ids[index % ids.length] ?? null) : null;
}

export interface CreateResult {
	name: string;
	agent: Agent | null;
	token: AgentTokenCreated | null;
	/** Set when a step failed; `agent` is still set when only the token failed. */
	error: string | null;
	/** Field errors of a failed agent create (single create shows them inline). */
	fieldErrors?: Record<string, string>;
}

function describe(e: unknown): { message: string; fieldErrors?: Record<string, string> } {
	if (!(e instanceof ApiError)) return { message: e instanceof Error ? e.message : 'Failed' };
	if (e.is('name-taken')) {
		const message = 'Another agent already uses this name.';
		return { message, fieldErrors: { name: message } };
	}
	if (e.is('validation')) {
		return {
			message: Object.values(e.fieldErrors).join(' ') || e.message,
			fieldErrors: e.fieldErrors
		};
	}
	return { message: e.message };
}

/**
 * Create the agents one after another (POST /agents, then its first token), carrying on
 * after a failure. Agent `i` is created assigned to `assign[i mod n]` (one ID: all share it;
 * none: unassigned). `onProgress` runs before each agent; `shouldStop` is checked between them.
 */
export async function createAgents(options: {
	names: string[];
	assign?: readonly string[];
	harness: string | null;
	model: string | null;
	description: string;
	onProgress?: (index: number, name: string) => void;
	onResult?: (result: CreateResult) => void;
	shouldStop?: () => boolean;
}): Promise<CreateResult[]> {
	const results: CreateResult[] = [];
	for (const [index, name] of options.names.entries()) {
		if (options.shouldStop?.()) break;
		options.onProgress?.(index, name);
		const result: CreateResult = { name, agent: null, token: null, error: null };
		try {
			result.agent = await unwrap(
				api.POST('/agents', {
					body: {
						name,
						harness: options.harness,
						model: options.model,
						description: options.description,
						assign_challenge_id: assignmentFor(options.assign ?? [], index)
					}
				})
			);
			result.token = await unwrap(
				api.POST('/agents/{agentId}/tokens', {
					params: { path: { agentId: result.agent.id } },
					body: { name: 'default' }
				})
			);
		} catch (e) {
			const { message, fieldErrors } = describe(e);
			result.error = result.agent ? `Created, but no token: ${message}` : message;
			if (!result.agent) result.fieldErrors = fieldErrors;
		}
		results.push(result);
		options.onResult?.(result);
	}
	return results;
}

/** One `<agent-name>.md` per agent (its AGENTS.md), flat in a zip, downloaded. */
export function downloadAgentsZip(
	filename: string,
	agents: readonly { name: string; content: string }[]
): void {
	const files: Record<string, Uint8Array> = {};
	for (const a of agents) {
		let name = agentsMdFilename(a.name);
		for (let n = 2; name in files; n++) name = agentsMdFilename(`${a.name}-${n}`);
		files[name] = strToU8(a.content);
	}
	const zipped = zipSync(files, { level: 6 });
	downloadBlob(
		filename,
		new Blob([zipped as Uint8Array<ArrayBuffer>], { type: 'application/zip' })
	);
}

/**
 * "Generate AGENTS.md": create a new token without revoking the others (an agent running
 * on an older token keeps working); the response carries the full AGENTS.md.
 */
export function generateAgentsMd(agentId: string): Promise<AgentTokenCreated> {
	return unwrap(
		api.POST('/agents/{agentId}/tokens', {
			params: { path: { agentId } },
			body: { name: 'agents-md' }
		})
	);
}

/**
 * The agent's full AGENTS.md (with its token): the stored one when the server can include
 * the credentials, else generated with a new token (`generated: true`; older tokens stay).
 */
export async function fullAgentsMd(
	agentId: string
): Promise<{ content: string; generated: boolean; created: AgentTokenCreated | null }> {
	const md = await unwrap(
		api.GET('/agents/{agentId}/agents-md', { params: { path: { agentId } } })
	);
	if (md.includes_credentials === true)
		return { content: md.content, generated: false, created: null };
	const created = await generateAgentsMd(agentId);
	return { content: created.agents_md, generated: true, created };
}

/** "Copy AGENTS.md" (row menus, agent page): fetch or generate the full file, copy, toast. */
export async function copyFullAgentsMd(
	agent: Pick<Agent, 'id' | 'name'>
): Promise<{ generated: boolean; created: AgentTokenCreated | null } | null> {
	let result;
	try {
		result = await fullAgentsMd(agent.id);
	} catch (e) {
		notifyError(e, `Could not get the AGENTS.md for ${agent.name}`);
		return null;
	}
	if (await copyText(result.content)) {
		toast.success(`AGENTS.md for ${agent.name} copied`, {
			description: result.generated
				? 'Generated with a new token; older tokens stay active. Keep it private.'
				: 'It contains the token: keep it private.'
		});
	} else {
		toast.error('Could not copy to the clipboard', {
			description: 'Open the agent and use the AGENTS.md section instead.'
		});
	}
	return result;
}

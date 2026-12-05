import type { Schema } from '$lib/api';
import { app } from '$lib/stores/app.svelte';

export type Agent = Schema<'Agent'>;
export type AgentToken = Schema<'AgentToken'>;
export type AgentTokenCreated = Schema<'AgentTokenCreated'>;

/** Common harness names offered as one-click suggestions (the field is free text). */
export const HARNESS_SUGGESTIONS = ['claude-code', 'codex', 'opencode', 'gemini-cli', 'custom'];

/** Owner or admin: may edit, archive and restore the agent, see and revoke its tokens. */
export function canManageAgent(agent: Pick<Agent, 'owner'>): boolean {
	return app.isAdmin || isOwnAgent(agent);
}

/**
 * The current user owns the agent: only the owner may get its AGENTS.md or issue tokens
 * (create, rotate, generate); the server answers 403 to anyone else, admins included.
 */
export function isOwnAgent(agent: Pick<Agent, 'owner'>): boolean {
	return !!app.user && agent.owner.id === app.user.id;
}

/** "claude-code · claude-opus-5-5 (high)", or whatever part is set. */
export function harnessModel(agent: Pick<Agent, 'harness' | 'model'>): string {
	return [agent.harness, agent.model].filter(Boolean).join(' · ');
}

export type TokenState = 'active' | 'revoked' | 'expired';

export function tokenState(token: AgentToken, now: number = Date.now()): TokenState {
	if (token.revoked_at) return 'revoked';
	if (token.expires_at && new Date(token.expires_at).getTime() <= now) return 'expired';
	return 'active';
}

/** Days between a token's creation and expiry (1–365), or null when it never expires. */
export function tokenLifetimeDays(
	token: Pick<AgentToken, 'created_at' | 'expires_at'>
): number | null {
	if (!token.expires_at) return null;
	const days = (Date.parse(token.expires_at) - Date.parse(token.created_at)) / 86_400_000;
	return Math.min(365, Math.max(1, Math.round(days)));
}

/** Save a blob as a file through a temporary object URL (works on plain-HTTP origins too). */
export function downloadBlob(filename: string, blob: Blob): void {
	const url = URL.createObjectURL(blob);
	const link = document.createElement('a');
	link.href = url;
	link.download = filename;
	document.body.append(link);
	link.click();
	link.remove();
	setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Save text as a file. */
export function downloadText(filename: string, content: string, type = 'text/markdown'): void {
	downloadBlob(filename, new Blob([content], { type: `${type};charset=utf-8` }));
}

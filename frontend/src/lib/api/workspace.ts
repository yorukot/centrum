import type { components } from './schema';

type Me = components['schemas']['Me'];
type ServerInfo = components['schemas']['ServerInfo'];

/** `GET /me` → `workspace`: the installation's one team and the user's role in it. */
export type MeWorkspace = components['schemas']['MeWorkspace'];

/** The workspace of a `GET /me` response, or null when the user is not a member. */
export function workspaceOf(me: Me): MeWorkspace | null {
	return me.workspace;
}

/**
 * `GET /info` → `setup_required`: no workspace exists yet, so the next registration creates
 * it and becomes its owner (any invite code is ignored).
 */
export function setupRequired(info: ServerInfo | null | undefined): boolean {
	return info?.setup_required === true;
}

import type { TeamRole } from '$lib/types/domain';

/**
 * Who may do what with workspace members. Mirrors the rules documented on
 * `updateTeamMember` / `removeTeamMember` in openapi.yaml so the UI only offers
 * allowed actions; the server still enforces them (e.g. 409 last-owner).
 */
export const ROLE_DESCRIPTION: Record<TeamRole, string> = {
	owner: 'Full control, including owners and the workspace itself',
	admin: 'Members, invites, competitions and every agent',
	member: 'Collaborate and manage their own agents'
};

export const ROLE_ORDER: readonly TeamRole[] = ['owner', 'admin', 'member'];

/** Roles `actor` may assign to a member that currently has `target`. Empty = read-only. */
export function assignableRoles(actor: TeamRole | null | undefined, target: TeamRole): TeamRole[] {
	if (actor === 'owner') return ['owner', 'admin', 'member'];
	if (actor === 'admin' && target !== 'owner') return ['admin', 'member'];
	return [];
}

/** Whether `actor` may remove a member with role `target` (self = leaving, always allowed). */
export function canRemove(
	actor: TeamRole | null | undefined,
	target: TeamRole,
	self: boolean
): boolean {
	if (self) return true;
	if (actor === 'owner') return true;
	return actor === 'admin' && target !== 'owner';
}

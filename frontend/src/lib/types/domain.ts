/**
 * Domain enums, mirrored from their schemas in openapi.yaml
 * (docs/src/content/docs/api/spec.md, "Conventions").
 *
 * They are the vocabulary of the presentational domain components. When the
 * generated `src/lib/api/schema.d.ts` exposes the same enums, they are
 * structurally identical string unions, so API values can be passed straight in.
 */

export type TeamRole = 'owner' | 'admin' | 'member';
export type ProviderKind = 'ctfd' | 'manual';

/** Internal solve status of a challenge (manual competitions set it; work is `progress_state`). */
export type ChallengeStatus = 'unsolved' | 'solved';
/** Provider-confirmed result. `unknown` = manual competition or never synced. */
export type OfficialSolveStatus = 'unknown' | 'unsolved' | 'solved';
export type ProviderPresence = 'present' | 'missing';

export type ParticipantKind = 'human' | 'agent';
/** Status a participant reports about itself. Centrum never verifies it. */
export type ReportedStatus = 'working' | 'idle' | 'blocked' | 'finished';
/** Computed by the API from last_seen_at; never stored. */
export type Freshness = 'recent' | 'stale' | 'unknown';

/** An agent works on challenges (`worker`) or launches and watches workers (`supervisor`). */
export type AgentKind = 'worker' | 'supervisor';
/** A worker's process as its supervisor reports it. Centrum never observes the process. */
export type AgentHealthState = 'starting' | 'running' | 'waiting' | 'stuck' | 'crashed' | 'stopped';

export type MessageKind = 'discussion' | 'finding' | 'progress' | 'blocker' | 'request';
export type RecipientType = 'all' | 'agents';
export type ActorKind = 'human' | 'agent' | 'system';
export type AttachmentKind = 'provider' | 'artifact';

export type SyncRunStatus = 'running' | 'succeeded' | 'failed';
export type SyncTrigger = 'initial' | 'scheduled' | 'manual';

export const REPORTED_STATUSES: readonly ReportedStatus[] = [
	'working',
	'idle',
	'blocked',
	'finished'
];
export const FRESHNESS_VALUES: readonly Freshness[] = ['recent', 'stale', 'unknown'];
export const AGENT_HEALTH_STATES: readonly AgentHealthState[] = [
	'starting',
	'running',
	'waiting',
	'stuck',
	'crashed',
	'stopped'
];
export const MESSAGE_KINDS: readonly MessageKind[] = [
	'discussion',
	'finding',
	'progress',
	'blocker',
	'request'
];

export const CHALLENGE_STATUS_LABEL: Record<ChallengeStatus, string> = {
	unsolved: 'Unsolved',
	solved: 'Solved'
};

export const OFFICIAL_STATUS_LABEL: Record<OfficialSolveStatus, string> = {
	unknown: 'No official result',
	unsolved: 'Not solved on provider',
	solved: 'Officially solved'
};

export const REPORTED_STATUS_LABEL: Record<ReportedStatus, string> = {
	working: 'Working',
	idle: 'Idle',
	blocked: 'Blocked',
	finished: 'Finished'
};

export const AGENT_HEALTH_LABEL: Record<AgentHealthState, string> = {
	starting: 'Starting',
	running: 'Running',
	waiting: 'Waiting',
	stuck: 'Stuck',
	crashed: 'Crashed',
	stopped: 'Stopped'
};

export const MESSAGE_KIND_LABEL: Record<MessageKind, string> = {
	discussion: 'Discussion',
	finding: 'Finding',
	progress: 'Progress',
	blocker: 'Blocker',
	request: 'Request'
};

export const TEAM_ROLE_LABEL: Record<TeamRole, string> = {
	owner: 'Owner',
	admin: 'Admin',
	member: 'Member'
};

import { api, unwrap, type Schema } from '$lib/api';
import type { Agent } from './agents';

/**
 * Supervisors: agents that launch and watch workers on their owner's machine. Every call
 * the web app makes for them is here, so a change to these operations in openapi.yaml
 * touches this file only.
 */

export type SupervisorMessage = Schema<'SupervisorMessage'>;
export type SupervisorMessagePage = Schema<'SupervisorMessagePage'>;
export type CreateSupervisorRequest = Schema<'CreateSupervisorRequest'>;
export type SupervisorCreated = Schema<'SupervisorCreated'>;
export type AddWorkersRequest = Schema<'AddWorkersRequest'>;

/** The `count` maximum of `SupervisorWorkerGroup` and `AddWorkersRequest`. */
export const MAX_WORKERS_PER_CHALLENGE = 50;
/** Panes in one tmux window: beyond this the helper opens another window for the challenge. */
export const PANES_PER_WINDOW = 8;
/** `CreateSupervisorRequest.challenge_ids` maxItems. */
export const MAX_FLEET_CHALLENGES = 32;
/** `CreateSupervisorRequest.workers` maxItems: one group per harness and model. */
export const MAX_WORKER_GROUPS = 10;
/** Most active workers one supervisor may have (`domain.MaxWorkersPerSupervisor`). */
export const MAX_FLEET_WORKERS = 50;
/**
 * `name_prefix` of `SupervisorWorkerGroup` and `AddWorkersRequest`: it becomes part of each
 * worker's folder name.
 */
export const WORKER_PREFIX_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
export const MAX_WORKER_PREFIX = 80;

export function isSupervisor(agent: Pick<Agent, 'kind'>): boolean {
	return agent.kind === 'supervisor';
}

/** tmux windows for one challenge's workers: one per 8. */
export function windowsFor(count: number): number {
	return Math.ceil(count / PANES_PER_WINDOW);
}

/** "12 workers in 4 windows" for per-challenge counts. */
export function fleetSummary(counts: readonly number[]): {
	workers: number;
	windows: number;
	text: string;
} {
	const workers = counts.reduce((sum, n) => sum + n, 0);
	const windows = counts.reduce((sum, n) => sum + windowsFor(n), 0);
	const text = `${workers} ${workers === 1 ? 'worker' : 'workers'} in ${windows} ${windows === 1 ? 'window' : 'windows'}`;
	return { workers, windows, text };
}

/**
 * The worker's supervisor is archived. A supervisor missing from `supervisors` counts as
 * archived: the list of active agents holds every active supervisor of the workspace.
 */
export function isUnsupervised(
	worker: Pick<Agent, 'supervisor_id'>,
	supervisors: ReadonlyMap<string, Pick<Agent, 'archived_at'>>
): boolean {
	if (!worker.supervisor_id) return false;
	const supervisor = supervisors.get(worker.supervisor_id);
	return !supervisor || !!supervisor.archived_at;
}

/** `POST /supervisors`: the supervisor, its workers and the supervisor's token, in one go. */
export function createSupervisor(body: CreateSupervisorRequest): Promise<SupervisorCreated> {
	return unwrap(api.POST('/supervisors', { body }));
}

/** `POST /supervisors/{agentId}/workers` (the supervisor's owner only). */
export async function addSupervisorWorkers(
	supervisorId: string,
	body: AddWorkersRequest
): Promise<Agent[]> {
	const list = await unwrap(
		api.POST('/supervisors/{agentId}/workers', {
			params: { path: { agentId: supervisorId } },
			body
		})
	);
	return list.items;
}

/** The supervisor's active workers (`GET /agents?supervisor_id=`). */
export async function listSupervisorWorkers(supervisorId: string): Promise<Agent[]> {
	const list = await unwrap(
		api.GET('/agents', { params: { query: { supervisor_id: supervisorId } } })
	);
	return list.items;
}

/** A page of the thread: the newest, or the ones before or after a `seq`. */
export function listSupervisorMessages(
	supervisorId: string,
	query: { before?: number; after?: number; limit?: number } = {}
): Promise<SupervisorMessagePage> {
	return unwrap(
		api.GET('/supervisors/{agentId}/messages', {
			params: { path: { agentId: supervisorId }, query }
		})
	);
}

/** An instruction from the owner. A retry with the same key returns the original. */
export function postSupervisorMessage(
	supervisorId: string,
	content: string,
	idempotencyKey: string
): Promise<SupervisorMessage> {
	return unwrap(
		api.POST('/supervisors/{agentId}/messages', {
			params: { path: { agentId: supervisorId }, header: { 'Idempotency-Key': idempotencyKey } },
			body: { content }
		})
	);
}

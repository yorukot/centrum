import type { components } from './schema';

/** RFC 9457 problem details as returned by the API (`application/problem+json`). */
export type ProblemDetails = components['schemas']['Problem'];
export type FieldError = components['schemas']['FieldError'];

const PREFIX = 'urn:centrum:problem:';

/**
 * Short problem codes (the part after `urn:centrum:problem:`), e.g. 'not-found',
 * 'validation', 'invalid-credentials', 'sync-in-progress'. See openapi.yaml `Problem`.
 * 'network' and 'unknown' are produced client-side.
 */
export type ProblemCode = string;

export function isProblem(value: unknown): value is ProblemDetails {
	return (
		typeof value === 'object' &&
		value !== null &&
		typeof (value as ProblemDetails).title === 'string' &&
		typeof (value as ProblemDetails).status === 'number'
	);
}

/** Error thrown by `unwrap()` for every failed request. */
export class ApiError extends Error {
	readonly problem: ProblemDetails;
	readonly response?: Response;

	constructor(problem: ProblemDetails, response?: Response) {
		super(problem.detail ?? problem.title);
		this.name = 'ApiError';
		this.problem = problem;
		this.response = response;
	}

	get status(): number {
		return this.problem.status;
	}

	/** Problem code without the URN prefix: 'not-found', 'validation', … */
	get code(): ProblemCode {
		return this.problem.type.startsWith(PREFIX)
			? this.problem.type.slice(PREFIX.length)
			: this.problem.type;
	}

	is(code: ProblemCode): boolean {
		return this.code === code;
	}

	/** Field errors of a 422 keyed by field path, for forms. */
	get fieldErrors(): Record<string, string> {
		return Object.fromEntries((this.problem.errors ?? []).map((e) => [e.field, e.message]));
	}
}

/** Normalize anything thrown or returned into problem details. */
export function toProblem(error: unknown, response?: Response): ProblemDetails {
	if (error instanceof ApiError) return error.problem;
	if (isProblem(error)) return error;
	if (error instanceof TypeError) {
		return {
			type: `${PREFIX}network`,
			title: 'Network error',
			status: 0,
			detail: 'Could not reach the Centrum server. Check your connection and try again.'
		};
	}
	const status = response?.status ?? 0;
	return {
		type: `${PREFIX}unknown`,
		title: status ? `Request failed (${status})` : 'Something went wrong',
		status,
		detail: error instanceof Error ? error.message : undefined
	};
}

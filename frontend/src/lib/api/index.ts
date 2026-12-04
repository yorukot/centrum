export { api, unwrap, notifyError, redirectToLogin, API_BASE, type UnwrapOptions } from './client';
export { ApiError, toProblem, isProblem, type ProblemDetails, type FieldError } from './problem';
export {
	realtime,
	REALTIME_EVENT_TYPES,
	type RealtimeEvent,
	type RealtimeEventOf,
	type RealtimeEventType,
	type ConnectionState
} from './events';
export type { paths, components, operations } from './schema';

import type { components } from './schema';
/** Shorthand for generated schema types: `Schema<'ChallengeSummary'>`. */
export type Schema<Name extends keyof components['schemas']> = components['schemas'][Name];

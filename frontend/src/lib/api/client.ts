import createClient, { type Middleware } from 'openapi-fetch';
import { goto } from '$app/navigation';
import { toast } from '$lib/components/ui/toast';
import { ApiError, toProblem } from './problem';
import type { paths } from './schema';

export const API_BASE = '/api/v1';

/** Endpoints where 401 is an expected answer (wrong password, invite preview…). */
const NO_REDIRECT = [/^\/auth\//, /^\/invites\//, /^\/info$/, /^\/health$/];

/** Navigate to /login, remembering where the user was. No-op on auth pages. */
export function redirectToLogin(): void {
	const here = location.pathname + location.search;
	if (/^\/(login|register|invite)(\/|$)/.test(location.pathname)) return;
	void goto(`/login?redirect=${encodeURIComponent(here)}`, { replaceState: true });
}

const authRedirect: Middleware = {
	onResponse({ request, response }) {
		if (response.status !== 401) return undefined;
		const path = new URL(request.url, location.origin).pathname.replace(API_BASE, '');
		if (!NO_REDIRECT.some((re) => re.test(path))) redirectToLogin();
		return undefined;
	}
};

/**
 * Typed API client (openapi-fetch) for `/api/v1`, generated from /openapi.yaml.
 * Sends the session cookie and the CSRF header on every request.
 *
 *   const { data, error } = await api.GET('/competitions/{competitionId}', {
 *     params: { path: { competitionId } }
 *   });
 *
 * Prefer `unwrap()` to get the data or a thrown ApiError.
 */
export const api = createClient<paths>({
	baseUrl: API_BASE,
	credentials: 'include',
	headers: { 'X-Centrum-Client': 'web' }
});

api.use(authRedirect);

type FetchResult = { data?: unknown; error?: unknown; response: Response };
type DataOf<R> = R extends { data?: infer D } ? Exclude<D, undefined> : never;

export interface UnwrapOptions {
	/** Show a toast on failure: `true` uses the problem title, a string overrides it. */
	toast?: boolean | string;
}

/**
 * Await an openapi-fetch call and return its data, or throw an `ApiError`
 * (network failures included). 401s are not toasted (the user is redirected).
 *
 *   const competition = await unwrap(api.GET('/competitions/{competitionId}', …));
 *   await unwrap(api.POST('/competitions/{competitionId}/sync', …), { toast: 'Could not start sync' });
 */
export async function unwrap<R extends FetchResult>(
	call: Promise<R>,
	options: UnwrapOptions = {}
): Promise<DataOf<R>> {
	let result: R;
	try {
		result = await call;
	} catch (error) {
		const failure = new ApiError(toProblem(error));
		if (options.toast)
			notifyError(failure, typeof options.toast === 'string' ? options.toast : undefined);
		throw failure;
	}
	if (result.error !== undefined || !result.response.ok) {
		const failure = new ApiError(toProblem(result.error, result.response), result.response);
		if (options.toast)
			notifyError(failure, typeof options.toast === 'string' ? options.toast : undefined);
		throw failure;
	}
	return result.data as DataOf<R>;
}

/** Show an API error as a toast (title + detail). Ignores 401 (redirect in progress). */
export function notifyError(error: unknown, title?: string): void {
	const problem = toProblem(error);
	if (problem.status === 401 && problem.type !== 'urn:centrum:problem:invalid-credentials') return;
	const detail = problem.errors?.length
		? problem.errors.map((e) => `${e.field}: ${e.message}`).join('\n')
		: problem.detail;
	toast.error(title ?? problem.title, {
		description: title ? (detail ?? problem.title) : detail
	});
}

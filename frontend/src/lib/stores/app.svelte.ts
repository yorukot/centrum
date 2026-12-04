import { untrack } from 'svelte';
import { api, ApiError, unwrap, type Schema } from '$lib/api';
import { workspaceOf, type MeWorkspace } from '$lib/api/workspace';
import type { ShellData } from '$lib/components/shell/types';
import { userAvatarUrl } from '$lib/utils/avatar';
import { selection } from './selection.svelte';

type Competition = Schema<'Competition'>;
type CategoryStats = Schema<'CategoryStats'>;
type ChallengeSummary = Schema<'ChallengeSummary'>;

/**
 * The signed-in session as the web UI sees it: user, the workspace (there is exactly one
 * per installation; the API still calls it a team), the
 * current competition (ID persisted in `selection`), and the current competition's
 * categories and challenges (sidebar). Loaded by `src/routes/(app)/+layout.ts`; pages read
 * it directly (`app.workspace`, `app.competition`, …) and call the `refresh*` methods
 * after mutations or realtime events.
 *
 * Everything here comes from the API; nothing is computed except picking defaults.
 */
class AppState {
	user = $state<Schema<'User'> | null>(null);
	/** The workspace and the user's role in it; null when the user is not a member. */
	workspace = $state.raw<MeWorkspace | null>(null);
	info = $state<Schema<'ServerInfo'> | null>(null);
	/** Non-archived competitions of the workspace, newest first. */
	competitions = $state.raw<Competition[]>([]);
	/** Set when the competition list could not be loaded (e.g. endpoint not available). */
	competitionsError = $state<ApiError | null>(null);
	competitionsLoaded = $state(false);
	/** Categories of the current competition (challenge form suggestions). */
	categories = $state.raw<CategoryStats[]>([]);
	/** Challenges of the current competition (sidebar list with progress states). */
	challenges = $state.raw<ChallengeSummary[]>([]);
	/**
	 * Flags waiting for a human in the whole workspace (`GET /flags` `counts.open`: pending,
	 * rate limited, error), the sidebar badge. Null until loaded, or when the server has no
	 * flag list.
	 */
	openFlagCount = $state<number | null>(null);
	loaded = $state(false);

	/** The workspace ID (`/teams/{teamId}` paths, realtime). */
	get teamId(): string | null {
		return this.workspace?.id ?? null;
	}

	/** Owner or admin of the workspace. */
	get isAdmin(): boolean {
		const role = this.workspace?.role;
		return role === 'owner' || role === 'admin';
	}

	/** The current competition (persisted choice, else the newest). */
	get competition(): Competition | null {
		const id = selection.competitionId;
		return this.competitions.find((c) => c.id === id) ?? this.competitions[0] ?? null;
	}

	/** Server thresholds for copy ("no progress for over 30m"); the server applies them. */
	get thresholds(): {
		stallAfterSeconds: number | null;
		unansweredRequestAfterSeconds: number | null;
	} {
		return {
			stallAfterSeconds: this.info?.stall_after_seconds ?? null,
			unansweredRequestAfterSeconds: this.info?.unanswered_request_after_seconds ?? null
		};
	}

	/** Where "home" is: the current competition's challenge list, else the competitions. */
	get home(): string {
		const competition = this.competition;
		return competition ? `/competitions/${competition.id}/challenges` : '/competitions';
	}

	/** What the sidebar and its workspace menu render. */
	get shell(): ShellData {
		const competition = this.competition;
		return {
			user: {
				id: this.user?.id ?? '',
				name: this.user?.display_name ?? '',
				email: this.user?.email ?? '',
				avatarUrl: userAvatarUrl(this.user)
			},
			workspace: { id: this.workspace?.id ?? '', name: this.workspace?.name ?? 'Centrum' },
			competitions: this.competitions.map((c) => ({ id: c.id, name: c.name })),
			openFlags: this.openFlagCount,
			competition: competition
				? {
						id: competition.id,
						name: competition.name,
						total: competition.challenge_count,
						manual: competition.provider_kind === 'manual',
						challenges: this.#challengesFor === competition.id ? this.challenges : []
					}
				: null
		};
	}

	/**
	 * Load the session (user, workspace) and the workspace's data. Throws ApiError.
	 * Pass the `fetch` of a SvelteKit load function when called from one.
	 */
	async load(fetchFn: typeof fetch = fetch): Promise<void> {
		const [me, info] = await Promise.all([
			unwrap(api.GET('/me', { fetch: fetchFn })),
			unwrap(api.GET('/info', { fetch: fetchFn })).catch(() => null)
		]);
		this.user = me.user;
		this.workspace = workspaceOf(me);
		this.info = info;
		if (this.workspace) await this.loadWorkspaceData(fetchFn);
		this.loaded = true;
	}

	/** Reload user and workspace (after renaming it, a role change, leaving). */
	async refreshMe(): Promise<void> {
		const me = await unwrap(api.GET('/me'));
		this.user = me.user;
		this.workspace = workspaceOf(me);
	}

	async loadWorkspaceData(fetchFn: typeof fetch = fetch): Promise<void> {
		await this.refreshCompetitions(fetchFn);
		await Promise.all([
			this.refreshCategories(fetchFn),
			this.refreshChallenges(fetchFn),
			this.refreshFlagCounts(fetchFn)
		]);
	}

	/** Reload the open flag count (after `flag.created` / `flag.updated`, or a reconnect). */
	async refreshFlagCounts(fetchFn: typeof fetch = fetch): Promise<void> {
		if (!this.teamId) return;
		try {
			const list = await unwrap(
				api.GET('/flags', { params: { query: { limit: 1 } }, fetch: fetchFn })
			);
			this.openFlagCount = list.counts.open;
		} catch (error) {
			// No flag list on this server (404/501): no badge. Otherwise keep the last count.
			if (error instanceof ApiError && (error.status === 404 || error.status === 501))
				this.openFlagCount = null;
		}
	}

	async refreshCompetitions(fetchFn: typeof fetch = fetch): Promise<void> {
		const teamId = this.teamId;
		if (!teamId) return;
		try {
			const list = await unwrap(api.GET('/competitions', { fetch: fetchFn }));
			if (teamId !== this.teamId) return;
			this.competitions = list.items.filter((c) => !c.archived_at);
			this.competitionsError = null;
		} catch (error) {
			this.competitions = [];
			this.competitionsError = error instanceof ApiError ? error : null;
		}
		this.competitionsLoaded = true;
	}

	/** Replace one competition in the list (after PATCH, sync, …). */
	patchCompetition(next: Competition): void {
		if (next.archived_at) {
			this.competitions = this.competitions.filter((c) => c.id !== next.id);
			return;
		}
		const exists = this.competitions.some((c) => c.id === next.id);
		this.competitions = exists
			? this.competitions.map((c) => (c.id === next.id ? next : c))
			: [next, ...this.competitions];
	}

	/** Competition whose categories `categories` holds (plain field: not reactive). */
	#categoriesFor: string | null = null;

	async refreshCategories(fetchFn: typeof fetch = fetch): Promise<void> {
		const competitionId = this.competition?.id;
		if (!competitionId) {
			this.categories = [];
			return;
		}
		try {
			const list = await unwrap(
				api.GET('/competitions/{competitionId}/categories', {
					params: { path: { competitionId } },
					fetch: fetchFn
				})
			);
			if (competitionId === this.competition?.id) {
				this.categories = list.items;
				this.#categoriesFor = competitionId;
			}
		} catch {
			// Keep the previous counts; the sidebar is not the place to report this.
		}
	}

	/** Competition whose challenges `challenges` holds (reactive: the sidebar checks it). */
	#challengesFor = $state<string | null>(null);

	async refreshChallenges(fetchFn: typeof fetch = fetch): Promise<void> {
		const competitionId = this.competition?.id;
		if (!competitionId) {
			this.challenges = [];
			return;
		}
		try {
			const list = await unwrap(
				api.GET('/competitions/{competitionId}/challenges', {
					params: { path: { competitionId } },
					fetch: fetchFn
				})
			);
			if (competitionId === this.competition?.id) {
				this.challenges = list.items;
				this.#challengesFor = competitionId;
			}
		} catch {
			// Keep the previous list; the sidebar is not the place to report this.
		}
	}

	/** Make a competition current (sidebar, overview defaults). */
	selectCompetition(id: string): void {
		// Untracked: pages call this from effects, which must not re-run on these reads.
		untrack(() => {
			if (
				selection.competitionId === id &&
				this.#categoriesFor === id &&
				this.#challengesFor === id
			)
				return;
			selection.competitionId = id;
			void this.refreshCategories();
			void this.refreshChallenges();
		});
	}

	reset(): void {
		this.user = null;
		this.workspace = null;
		this.competitions = [];
		this.categories = [];
		this.#categoriesFor = null;
		this.challenges = [];
		this.#challengesFor = null;
		this.openFlagCount = null;
		this.loaded = false;
		this.competitionsLoaded = false;
	}
}

export const app = new AppState();

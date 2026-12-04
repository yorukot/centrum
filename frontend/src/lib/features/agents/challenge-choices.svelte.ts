import { api, unwrap, type Schema } from '$lib/api';
import type { ComboboxOption } from '$lib/components/ui/combobox';
import { app } from '$lib/stores/app.svelte';

type ChallengeSummary = Schema<'ChallengeSummary'>;

export interface ChallengeChoice {
	id: string;
	name: string;
	category: string | null;
	points: number;
	competitionId: string;
	competitionName: string;
	/** Solved internally or officially (progress state `done`). */
	solved: boolean;
}

/** A choice as a combobox option (grouped by competition, category as description). */
export function choiceOption(c: ChallengeChoice): ComboboxOption {
	return {
		value: c.id,
		label: c.name,
		group: c.competitionName,
		description: c.category ?? undefined,
		keywords: [c.category ?? '', c.competitionName]
	};
}

/**
 * Challenges an agent can be assigned to: the current competition's (from the app store)
 * first, then those of the workspace's other active competitions, fetched once on demand.
 * Merged challenges are left out; their workspace primary is listed instead.
 */
export class ChallengeChoices {
	#others = $state.raw<ChallengeChoice[]>([]);
	#loadedFor = '';
	loading = $state(false);

	readonly choices = $derived.by(() => {
		const current = app.competition;
		const own = current
			? app.challenges.filter((c) => !c.merged_into_id).map((c) => choice(c, current.name))
			: [];
		return [...own, ...this.#others.filter((c) => c.competitionId !== current?.id)];
	});

	readonly options: ComboboxOption[] = $derived(this.choices.map(choiceOption));

	find(id: string): ChallengeChoice | undefined {
		return this.choices.find((c) => c.id === id);
	}

	/** Load the other competitions' challenges (once per set of competitions). */
	async loadOthers(): Promise<void> {
		const currentId = app.competition?.id;
		const others = app.competitions.filter((c) => c.id !== currentId);
		const key = others.map((c) => c.id).join(',');
		if (this.loading || key === this.#loadedFor) return;
		this.loading = true;
		try {
			const lists = await Promise.all(
				others.map(async (competition) => {
					try {
						const list = await unwrap(
							api.GET('/competitions/{competitionId}/challenges', {
								params: { path: { competitionId: competition.id } }
							})
						);
						return list.items
							.filter((c) => !c.merged_into_id)
							.map((c) => choice(c, competition.name));
					} catch {
						return [];
					}
				})
			);
			this.#others = lists.flat();
			this.#loadedFor = key;
		} finally {
			this.loading = false;
		}
	}
}

function choice(c: ChallengeSummary, competitionName: string): ChallengeChoice {
	return {
		id: c.id,
		name: c.name,
		category: c.category ?? null,
		points: c.points,
		competitionId: c.competition_id,
		competitionName,
		solved: c.progress_state === 'done'
	};
}

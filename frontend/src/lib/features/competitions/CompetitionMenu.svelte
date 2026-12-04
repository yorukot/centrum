<script lang="ts" module>
	import type { Schema } from '$lib/api';

	export interface CompetitionActions {
		open: (competition: Schema<'Competition'>) => void;
		settings: (competition: Schema<'Competition'>) => void;
		sync: (competition: Schema<'Competition'>) => void;
		archive: (competition: Schema<'Competition'>) => void;
		restore: (competition: Schema<'Competition'>) => void;
	}
</script>

<script lang="ts">
	import {
		Archive,
		ArchiveRestore,
		ArrowUpRight,
		Link,
		Pin,
		RefreshCw,
		Settings
	} from '@lucide/svelte';
	// Menu items are shared by DropdownMenu and ContextMenu (same components).
	import * as Menu from '$lib/components/ui/dropdown-menu';
	import { toast } from '$lib/components/ui/toast';
	import { app } from '$lib/stores/app.svelte';
	import { copyText } from '$lib/utils';

	/** Items shared by the row context menu and the row "…" menu. */
	interface Props {
		competition: Schema<'Competition'>;
		actions: CompetitionActions;
		canAdmin: boolean;
	}

	let { competition, actions, canAdmin }: Props = $props();
	const archived = $derived(!!competition.archived_at);
	const current = $derived(!archived && app.competition?.id === competition.id);

	function makeCurrent() {
		app.selectCompetition(competition.id);
		toast.success(`${competition.name} is now the current competition`);
	}

	async function copyLink() {
		const ok = await copyText(`${location.origin}/competitions/${competition.id}`);
		if (ok) toast.success('Link copied');
	}
</script>

<Menu.Item icon={ArrowUpRight} onSelect={() => actions.open(competition)}>Open</Menu.Item>
{#if !archived && !current}
	<Menu.Item icon={Pin} onSelect={makeCurrent}>Set as current</Menu.Item>
{/if}
<Menu.Item icon={Settings} onSelect={() => actions.settings(competition)}>
	Integration settings
</Menu.Item>
{#if competition.provider_kind === 'ctfd' && !archived}
	<Menu.Item icon={RefreshCw} onSelect={() => actions.sync(competition)}>Sync now</Menu.Item>
{/if}
<Menu.Item icon={Link} onSelect={copyLink}>Copy link</Menu.Item>
{#if canAdmin}
	<Menu.Separator />
	{#if archived}
		<Menu.Item icon={ArchiveRestore} onSelect={() => actions.restore(competition)}>
			Restore
		</Menu.Item>
	{:else}
		<Menu.Item icon={Archive} variant="danger" onSelect={() => actions.archive(competition)}>
			Archive…
		</Menu.Item>
	{/if}
{/if}

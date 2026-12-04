<script lang="ts">
	import { Bot, Lightbulb, ListFilter, Plus, Shapes, SlidersHorizontal } from '@lucide/svelte';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import ChallengeStatusIcon from '$lib/components/domain/ChallengeStatusIcon.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import AvatarStack from '$lib/components/ui/AvatarStack.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import FilterChip from '$lib/components/ui/FilterChip.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { MultiSelect } from '$lib/components/ui/combobox';
	import { useListNavigation } from '$lib/keyboard/list-navigation.svelte';
	import type { ChallengeStatus } from '$lib/types/domain';
	import { challenges, type DemoChallenge } from '../fixtures';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	const allCategories = [...new Set(challenges.map((c) => c.category))];
	let categories = $state<string[]>(['Web', 'Pwn', 'Reverse', 'Crypto']);
	let open = $state<Record<ChallengeStatus, boolean>>({
		unsolved: true,
		solved: true
	});

	const groups = $derived(
		(
			[
				['unsolved', 'Unsolved'],
				['solved', 'Solved']
			] as const
		).map(([status, label]) => ({
			status,
			label,
			items: challenges.filter(
				(c) => c.status === status && (categories.length === 0 || categories.includes(c.category))
			)
		}))
	);

	// Only rows of expanded groups take part in keyboard navigation.
	const visible = $derived(groups.flatMap((g) => (open[g.status] ? g.items : [])));

	const nav = useListNavigation<DemoChallenge>({
		items: () => visible,
		getId: (c) => c.id,
		onOpen: (c) => toast(`Open ${c.name}`, { description: `goto('/challenges/${c.id}')` })
	});

	const categorySummary = $derived(
		categories.length <= 2 ? categories.join(', ') || 'Any' : `${categories.length} categories`
	);
</script>

<Section
	id="lists"
	title="Lists"
	description="The challenge list pattern: 36 px rows, sticky collapsible group headers, filter chips, and keyboard navigation from useListNavigation. Click a row, then use j / k, x, Enter and Esc."
>
	<Specimen
		label="Challenge list (composition)"
		code="List · GroupHeader · ListRow · FilterChip · useListNavigation"
		flush
	>
		<div class="flex h-10 items-center gap-2 border-b border-border px-3">
			<MultiSelect
				options={allCategories.map((c) => ({ value: c, label: c }))}
				bind:value={categories}
				searchPlaceholder="Filter categories…"
			>
				{#snippet trigger({ props })}
					<FilterChip
						field="Category"
						icon={Shapes}
						operator={categories.length > 1 ? 'is any of' : 'is'}
						value={categorySummary}
						valueProps={props}
						onRemove={() => (categories = [])}
					/>
				{/snippet}
				{#snippet item({ option })}
					<CategoryBadge category={option.label} variant="dot" size="md" />
				{/snippet}
			</MultiSelect>
			<Button variant="ghost" size="xs" icon={ListFilter}>Filter</Button>
			<span class="flex-1"></span>
			{#if nav.selected.size > 0}
				<span class="tabular text-xs text-muted">{nav.selected.size} selected</span>
				<Kbd keys="esc" variant="subtle" />
			{/if}
			<Button size="sm" icon={SlidersHorizontal}>Display</Button>
		</div>

		<div class="max-h-[440px] overflow-y-auto">
			<List label="Challenges">
				{#each groups as group (group.status)}
					<GroupHeader
						label={group.label}
						count={group.items.length}
						bind:open={open[group.status]}
						controls="group-{group.status}"
					>
						{#snippet icon()}
							<ChallengeStatusIcon status={group.status} />
						{/snippet}
						{#snippet actions()}
							<Button variant="ghost" size="xs" icon={Plus} tooltip="Add challenge" />
						{/snippet}
					</GroupHeader>
					{#if open[group.status]}
						<div id="group-{group.status}">
							{#each group.items as c (c.id)}
								<ListRow
									{...nav.rowProps(c)}
									onclick={() => nav.focus(c.id)}
									ondblclick={() => nav.open(c)}
								>
									<span
										class="-ml-1 flex w-4 justify-center opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 group-data-selected/row:opacity-100"
									>
										<Checkbox
											checked={nav.isSelected(c.id)}
											onCheckedChange={() => nav.toggleSelected(c.id)}
											aria-label="Select {c.name}"
											tabindex={-1}
										/>
									</span>
									<ChallengeStatusIcon status={c.status} official={c.official} tooltip />
									<span class="min-w-0 truncate text-fg">{c.name}</span>
									<CategoryBadge category={c.category} />
									<span class="flex-1"></span>
									<span class="hidden w-20 items-center gap-1 text-xs text-muted md:flex">
										{#if c.lastFinding}
											<Lightbulb class="size-3.5 text-kind-finding" />
											<RelativeTime date={c.lastFinding} tooltip={false} />
										{/if}
									</span>
									<span
										class="flex w-9 items-center gap-1 tabular text-xs {c.activeAgents
											? 'text-muted'
											: 'text-faint'}"
										title="{c.activeAgents} recently active agents"
									>
										<Bot class="size-3.5" />{c.activeAgents}
									</span>
									<span class="flex w-16 justify-end">
										{#if c.humans.length}<AvatarStack people={c.humans} size="xs" max={3} />{/if}
									</span>
									<span class="w-14 text-right text-xs text-muted">
										<RelativeTime date={c.lastHumanUpdate} tooltip={false} />
									</span>
									<PointsLabel points={c.points} unit={false} class="w-9 justify-end" />
								</ListRow>
							{/each}
						</div>
					{/if}
				{/each}
			</List>
		</div>
	</Specimen>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="ListRow states" code="focused · selected · current · disabled" flush>
			<ListRow><ChallengeStatusIcon status="unsolved" /><span>Default</span></ListRow>
			<ListRow focused>
				<ChallengeStatusIcon status="unsolved" /><span>Focused (pointer / j-k)</span>
			</ListRow>
			<ListRow selected>
				<ChallengeStatusIcon status="unsolved" /><span>Selected (x)</span>
			</ListRow>
			<ListRow current>
				<ChallengeStatusIcon status="solved" /><span>Current (open in split view)</span>
			</ListRow>
			<ListRow disabled><ChallengeStatusIcon status="unsolved" /><span>Disabled</span></ListRow>
			<ListRow density="compact">
				<ChallengeStatusIcon status="unsolved" /><span>Compact (32 px)</span>
			</ListRow>
		</Specimen>
		<Specimen
			label="FilterChip"
			code="<FilterChip field operator value onRemove />"
			class="flex-col items-start"
		>
			<FilterChip field="Status" operator="is" value="In progress" onRemove={() => {}} />
			<FilterChip
				field="Category"
				icon={Shapes}
				operator="is any of"
				value="Web, Pwn"
				onRemove={() => {}}
			/>
			<FilterChip
				field="Agent"
				icon={Bot}
				operator="is not"
				value="kai-codex"
				onOperatorClick={() => {}}
				onRemove={() => {}}
			/>
			<FilterChip field="Points" value="≥ 300" />
		</Specimen>
	</div>
</Section>

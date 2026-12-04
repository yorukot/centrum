<script lang="ts">
	import {
		Bot,
		CircleCheck,
		CircleSlash,
		ExternalLink,
		GitMerge,
		Lightbulb,
		Link,
		RotateCcw,
		Split
	} from '@lucide/svelte';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import AvatarStack from '$lib/components/ui/AvatarStack.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import * as ContextMenu from '$lib/components/ui/context-menu';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { clock, cn, formatRelative, userAvatarUrl } from '$lib/utils';
	import type { ListEntry } from './listModel';
	import { app } from '$lib/stores/app.svelte';
	import { attentionText, progressTooltip } from './progress-state';
	import ProgressStateIcon from './ProgressStateIcon.svelte';

	interface Props {
		entry: ListEntry;
		/** Spread from `nav.rowProps(challenge)`. */
		rowProps: Record<string, unknown>;
		selected: boolean;
		/** Hide the category label (grouped by category or scoped to one). */
		hideCategory?: boolean;
		onOpen: () => void;
		onFocus: () => void;
		onToggleSelect: () => void;
		/** Manual competitions only: mark solved (true) or unsolved (false). */
		onMarkSolved?: (solved: boolean) => void;
		onMerge: () => void;
		onUnmerge: () => void;
		onCopyLink: () => void;
		onShowMergedInto?: (id: string) => void;
	}

	let {
		entry,
		rowProps,
		selected,
		hideCategory = false,
		onOpen,
		onFocus,
		onToggleSelect,
		onMarkSolved,
		onMerge,
		onUnmerge,
		onCopyLink,
		onShowMergedInto
	}: Props = $props();

	const c = $derived(entry.challenge);
	const merged = $derived(entry.depth === 1 || entry.mergedInto !== null);
	const humans = $derived(
		c.human_participants.map((h) => ({
			id: h.id,
			name: h.display_name,
			kind: 'human' as const,
			src: userAvatarUrl(h)
		}))
	);
	const state = $derived(c.progress_state);
	/** The server's newest meaningful activity; null when there was none. */
	const lastProgress = $derived(c.last_progress_at);
	const attention = $derived(attentionText(c, clock.now, app.thresholds));
	const done = $derived(state === 'done');
	const missing = $derived(c.provider_presence === 'missing');

	function stop(event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
	}
</script>

<ContextMenu.Root>
	<ContextMenu.Trigger>
		{#snippet child({ props })}
			<ListRow
				{...props}
				{...rowProps}
				href="/challenges/{c.id}"
				class="gap-2.5 pr-4 pl-4"
				onclick={(event: MouseEvent) => {
					// Plain click opens (it is a link); modifier clicks select like Linear.
					if (event.metaKey || event.ctrlKey || event.shiftKey) {
						event.preventDefault();
						onToggleSelect();
					} else onFocus();
				}}
			>
				<!-- The row is a link: controls inside it must not navigate. -->
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
				<span
					class={cn(
						'-ml-1 flex w-4 shrink-0 justify-center opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100',
						selected && 'opacity-100'
					)}
					onclick={stop}
				>
					<Checkbox
						checked={selected}
						onCheckedChange={onToggleSelect}
						aria-label="Select {c.name}"
						tabindex={-1}
					/>
				</span>

				{#if entry.depth === 1}
					<!-- Sub-row connector, like Linear's sub-issues. -->
					<span aria-hidden="true" class="relative -mr-1 h-full w-4 shrink-0">
						<span
							class={cn(
								'absolute top-0 left-[7px] w-px bg-border-strong',
								entry.lastChild ? 'h-1/2' : 'h-full'
							)}
						></span>
						<span class="absolute top-1/2 left-[7px] h-px w-[9px] bg-border-strong"></span>
					</span>
				{/if}

				<span class="flex shrink-0">
					<ProgressStateIcon
						{state}
						tooltip={progressTooltip(c, clock.now)}
						{attention}
						reasons={c.attention}
					/>
				</span>

				<span class="flex min-w-0 flex-1 items-center gap-2">
					<span
						class={cn(
							'min-w-0 truncate',
							missing ? 'text-muted line-through decoration-faint' : done ? 'text-muted' : 'text-fg'
						)}
					>
						{c.name}
					</span>
					{#if entry.childCount > 0}
						<span
							class="flex shrink-0 items-center gap-0.5 tabular text-2xs text-faint"
							title="Shared workspace with {entry.childCount} merged challenge{entry.childCount ===
							1
								? ''
								: 's'}"
						>
							<GitMerge class="size-3" />{entry.childCount}
						</span>
					{/if}
					{#if entry.mergedInto}
						<button
							type="button"
							tabindex={-1}
							class="flex min-w-0 shrink items-center gap-1 rounded-sm px-1 text-xs text-faint hover:bg-surface-active hover:text-muted"
							title="Merged into {entry.mergedInto.name}: messages and participants are shared"
							onclick={(e) => {
								e.preventDefault();
								e.stopPropagation();
								if (entry.mergedInto) onShowMergedInto?.(entry.mergedInto.id);
							}}
						>
							<GitMerge class="size-3 shrink-0" />
							<span class="truncate">merged into {entry.mergedInto.name}</span>
						</button>
					{/if}
					{#if missing}
						<span
							class="flex shrink-0 items-center gap-1 rounded-sm border border-border px-1 text-2xs text-muted"
							title="No longer listed by the provider; collaboration history is kept"
						>
							<CircleSlash class="size-3" />Missing
						</span>
					{/if}
					{#if !hideCategory}
						<CategoryBadge category={c.category} class="shrink-0" />
					{/if}
				</span>

				<span class="hidden w-[72px] shrink-0 items-center text-xs text-muted lg:flex">
					{#if c.last_finding_at}
						<Tooltip>
							{#snippet body()}
								<span class="flex max-w-72 flex-col gap-0.5">
									<span>Last finding {formatRelative(c.last_finding_at, clock.now)}</span>
									{#if c.last_finding?.excerpt}
										<span class="line-clamp-3 text-faint">{c.last_finding.excerpt}</span>
									{/if}
								</span>
							{/snippet}
							{#snippet trigger({ props })}
								<span {...props} class="flex items-center gap-1">
									<Lightbulb class="size-3.5 shrink-0 text-kind-finding" />
									<RelativeTime date={c.last_finding_at} tooltip={false} />
								</span>
							{/snippet}
						</Tooltip>
					{/if}
				</span>
				<span
					class={cn('flex w-9 shrink-0 items-center gap-1 tabular text-xs text-muted')}
					title="{c.active_agent_count} recently active agent{c.active_agent_count === 1
						? ''
						: 's'} (reported working, seen recently) of {c.agent_participant_count} participating"
				>
					{#if c.active_agent_count}<Bot class="size-3.5 shrink-0" />{c.active_agent_count}{/if}
				</span>
				<span class="flex w-[60px] shrink-0 justify-end">
					{#if humans.length}<AvatarStack people={humans} size="xs" max={3} />{/if}
				</span>
				<!-- Only real activity: nothing when no one has made progress (never created/updated). -->
				<span class="hidden w-14 shrink-0 justify-end text-xs text-muted md:flex">
					{#if lastProgress}
						<Tooltip content="Last progress {formatRelative(lastProgress, clock.now)}">
							{#snippet trigger({ props })}
								<span {...props}>
									<RelativeTime date={lastProgress} tooltip={false} />
								</span>
							{/snippet}
						</Tooltip>
					{/if}
				</span>
				<PointsLabel points={c.points} unit={false} class="w-9 shrink-0 justify-end" />
			</ListRow>
		{/snippet}
	</ContextMenu.Trigger>
	<ContextMenu.Content class="min-w-52">
		<ContextMenu.Item icon={ExternalLink} shortcut="enter" onSelect={onOpen}>Open</ContextMenu.Item>
		{#if onMarkSolved}
			{#if c.status === 'solved'}
				<ContextMenu.Item icon={RotateCcw} onSelect={() => onMarkSolved(false)}>
					Mark unsolved
				</ContextMenu.Item>
			{:else}
				<ContextMenu.Item icon={CircleCheck} onSelect={() => onMarkSolved(true)}>
					Mark solved
				</ContextMenu.Item>
			{/if}
		{/if}
		<ContextMenu.Separator />
		<ContextMenu.Item icon={GitMerge} shortcut="m" onSelect={onMerge}>Merge into…</ContextMenu.Item>
		{#if merged}
			<ContextMenu.Item icon={Split} onSelect={onUnmerge}>Unmerge from workspace</ContextMenu.Item>
		{/if}
		<ContextMenu.Item icon={Link} onSelect={onCopyLink}>Copy link</ContextMenu.Item>
	</ContextMenu.Content>
</ContextMenu.Root>

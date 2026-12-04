<script lang="ts">
	import { goto } from '$app/navigation';
	import {
		Ban,
		Check,
		ChevronDown,
		Copy,
		Ellipsis,
		ExternalLink,
		GitMerge,
		NotebookPen,
		RotateCcw,
		Send,
		X
	} from '@lucide/svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { plainExcerpt } from '$lib/features/challenge/format';
	import { app } from '$lib/stores/app.svelte';
	import { cn, copyText, userAvatarUrl } from '$lib/utils';
	import { toast } from '$lib/components/ui/toast';
	import type { FlagActions } from './actions.svelte';
	import FlagStatusBadge, { FLAG_STATUS_TONE } from './FlagStatusBadge.svelte';
	import { outcomeLine, proposerName, type Flag } from './flags';

	/**
	 * One flag: status chip, the value (monospace, copyable, full value in the details),
	 * challenge, outcome and note, proposer, age and the actions that apply now. Click the row
	 * (or Enter in the flag list) to show the details: full value, note, who did what.
	 */
	interface Props {
		flag: Flag;
		actions: FlagActions;
		/** Spread from `nav.rowProps(flag)` in keyboard-navigable lists. */
		rowProps?: Record<string, unknown>;
		/** Link the challenge (flag list). */
		showChallenge?: boolean;
		/** Also name the competition (more than one in the workspace). */
		showCompetition?: boolean;
		/** Name of the workspace member the flag belongs to, when it is not the page's challenge. */
		via?: string | null;
		expanded?: boolean;
		onToggle?: () => void;
		/** Multi-selection (flag list). */
		selected?: boolean;
		onToggleSelect?: (range: boolean) => void;
		/** Briefly emphasised (deep link). */
		highlighted?: boolean;
		/** Shorter action labels (challenge page). */
		compact?: boolean;
		/** Show the list shortcuts in the action tooltips. */
		shortcuts?: boolean;
	}

	let {
		flag,
		actions,
		rowProps,
		showChallenge = false,
		showCompetition = false,
		via = null,
		expanded = false,
		onToggle,
		selected = false,
		onToggleSelect,
		highlighted = false,
		compact = false,
		shortcuts = false
	}: Props = $props();

	const me = $derived(app.user?.id ?? null);
	const navigable = $derived(!!rowProps);
	const busy = $derived(actions.busyWith(flag));
	const agent = $derived(flag.proposed_by.kind === 'agent' ? flag.proposed_by.agent : null);
	const user = $derived(flag.proposed_by.kind === 'human' ? flag.proposed_by.user : null);
	const outcome = $derived(outcomeLine(flag, me));
	const tone = $derived(FLAG_STATUS_TONE[flag.status]);
	const retry = $derived(flag.status === 'rate_limited' || flag.status === 'error');
	const open = $derived(
		flag.status === 'pending' || flag.status === 'rate_limited' || flag.status === 'error'
	);
	const waiting = $derived(
		flag.status === 'pending'
			? flag.can_submit
				? 'Waiting for someone to submit it'
				: 'Waiting for a verdict: try it on the CTF'
			: null
	);
	const inner = $derived(navigable ? -1 : 0);
	const proposerTitle = $derived(
		agent
			? `Proposed by ${agent.name}${agent.harness ? ` (${agent.harness})` : ''}, an agent of ${agent.owner.display_name}`
			: `Entered by ${proposerName(flag, me)}`
	);

	function stop(event: Event) {
		event.stopPropagation();
	}

	async function copyValue() {
		if (await copyText(flag.value)) toast.success('Flag copied');
		else toast.error('Could not copy to clipboard');
	}
</script>

<div
	id="flag-{flag.id}"
	class={cn(
		'border-b border-border/60 transition-colors duration-700 last:border-0',
		highlighted && 'bg-accent-subtle duration-0'
	)}
>
	<ListRow
		{...rowProps}
		{selected}
		class={cn('h-auto min-h-[52px] cursor-default gap-3 py-2', compact && 'px-3')}
		onclick={(event: MouseEvent) => {
			if (onToggleSelect && (event.metaKey || event.ctrlKey || event.shiftKey)) {
				event.preventDefault();
				onToggleSelect(event.shiftKey);
				return;
			}
			onToggle?.();
		}}
	>
		{#if onToggleSelect}
			<!-- Selection must not toggle the details. -->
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
					onCheckedChange={() => onToggleSelect(false)}
					aria-label="Select flag {flag.value}"
					tabindex={-1}
				/>
			</span>
		{/if}

		<span class={cn('flex shrink-0', compact ? 'w-[96px]' : 'w-[104px]')}>
			<FlagStatusBadge status={flag.status} />
		</span>

		<span class="flex min-w-0 flex-1 flex-col gap-0.5">
			<span class="flex min-w-0 items-center gap-1">
				<Tooltip side="bottom" align="start" class="max-w-md">
					{#snippet body()}
						<span class="font-mono text-xs break-all">{flag.value}</span>
					{/snippet}
					{#snippet trigger({ props })}
						<code
							{...props}
							class="min-w-0 truncate font-mono text-[12.5px] leading-5 text-fg"
							data-flag-value
						>
							{flag.value}
						</code>
					{/snippet}
				</Tooltip>
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
				<span
					class="flex shrink-0 opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 focus-within:opacity-100"
					onclick={stop}
				>
					<CopyButton value={flag.value} label="Copy flag" />
				</span>
			</span>
			<span class="flex min-w-0 items-center gap-1.5 text-xs text-muted">
				{#if showChallenge}
					<a
						href="/challenges/{flag.challenge.id}"
						tabindex={inner}
						onclick={stop}
						class="max-w-[45%] shrink-0 truncate font-medium text-muted hover:text-fg hover:underline"
						title="Open {flag.challenge.name}"
					>
						{flag.challenge.name}
					</a>
					{#if showCompetition}
						<span class="max-w-40 shrink-0 truncate text-faint">{flag.competition.name}</span>
					{/if}
				{:else if via}
					<span
						class="flex max-w-40 shrink-0 items-center gap-1 text-faint"
						title="Proposed for {via}, merged into this workspace"
					>
						<GitMerge class="size-3 shrink-0" /><span class="truncate">{via}</span>
					</span>
				{/if}
				{#if compact}
					{#if via}<span class="text-faint">·</span>{/if}
					<span class="flex shrink-0 items-center gap-1 text-faint" title={proposerTitle}>
						{#if agent}
							<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="xs" />
							<span class="max-w-32 truncate text-muted">{agent.name}</span>
						{:else if user}
							<Avatar
								name={user.display_name}
								src={userAvatarUrl(user)}
								colorKey={user.id}
								size="xs"
							/>
							<span class="max-w-32 truncate text-muted">{proposerName(flag, me)}</span>
						{/if}
						<RelativeTime date={flag.created_at} class="text-xs text-faint" />
					</span>
				{/if}
				{#if outcome ?? waiting}
					{#if showChallenge || via || compact}<span class="text-faint">·</span>{/if}
					<span
						class={cn(
							'min-w-0 shrink-[3] truncate',
							outcome ? '' : 'text-faint',
							tone === 'danger' && 'text-danger',
							tone === 'success' && 'text-success'
						)}
					>
						{outcome ?? waiting}
					</span>
				{/if}
				{#if flag.note}
					{#if showChallenge || via || compact || outcome || waiting}<span class="text-faint">
							·
						</span>{/if}
					<span class="flex min-w-12 flex-1 items-center gap-1 text-faint" title="Note">
						<NotebookPen class="size-3 shrink-0" />
						<span class="truncate">{plainExcerpt(flag.note, 200)}</span>
					</span>
				{/if}
			</span>
		</span>

		{#if !compact}
			<span
				class="hidden w-44 shrink-0 items-center gap-1.5 text-xs text-muted md:flex"
				title={proposerTitle}
			>
				{#if agent}
					<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="xs" />
					<span class="min-w-0 truncate">{agent.name}</span>
					{#if agent.harness}
						<span class="min-w-0 shrink-[2] truncate text-faint">{agent.harness}</span>
					{/if}
				{:else if user}
					<Avatar name={user.display_name} src={userAvatarUrl(user)} colorKey={user.id} size="xs" />
					<span class="min-w-0 truncate">{proposerName(flag, me)}</span>
				{/if}
			</span>

			<RelativeTime
				date={flag.created_at}
				class="hidden w-14 shrink-0 text-right text-xs text-faint sm:block"
			/>
		{/if}

		<!-- Actions must not toggle the details. -->
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<span class="flex shrink-0 items-center justify-end gap-1" onclick={stop}>
			{#if open && flag.can_submit}
				<Button
					size="xs"
					icon={retry ? RotateCcw : Send}
					loading={busy === 'submit'}
					disabled={!!busy}
					tabindex={inner}
					tooltip={retry ? 'Submit it to the CTF again' : 'Send it to the CTF'}
					shortcut={shortcuts ? 's' : undefined}
					onclick={() => void actions.submit(flag)}
				>
					{retry ? 'Retry' : 'Submit'}
				</Button>
			{:else if open}
				<Button
					size="xs"
					icon={Check}
					loading={busy === 'correct'}
					disabled={!!busy}
					tabindex={inner}
					tooltip="You tried it on the CTF and it was accepted"
					shortcut={shortcuts ? 'y' : undefined}
					onclick={() => void actions.verdict(flag, 'correct')}
				>
					{compact ? 'Correct' : 'Mark correct'}
				</Button>
				<Button
					size="xs"
					icon={X}
					loading={busy === 'incorrect'}
					disabled={!!busy}
					tabindex={inner}
					tooltip="You tried it on the CTF and it was rejected"
					shortcut={shortcuts ? 'n' : undefined}
					onclick={() => void actions.verdict(flag, 'incorrect')}
				>
					{compact ? 'Incorrect' : 'Mark incorrect'}
				</Button>
			{/if}
			{#if open}
				<Button
					variant="ghost"
					size="xs"
					icon={Ban}
					loading={busy === 'dismiss'}
					disabled={!!busy}
					tabindex={inner}
					tooltip="Dismiss without sending it"
					shortcut={shortcuts ? 'd' : undefined}
					onclick={() => actions.askDismiss(flag)}
				>
					{#if !compact}Dismiss{/if}
				</Button>
			{/if}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="xs"
							icon={Ellipsis}
							tabindex={inner}
							aria-label="More actions for flag {flag.value}"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-52">
					<DropdownMenu.Item icon={Copy} onSelect={() => void copyValue()}>
						Copy flag
					</DropdownMenu.Item>
					<DropdownMenu.Item
						icon={ChevronDown}
						shortcut={shortcuts ? 'enter' : undefined}
						onSelect={() => onToggle?.()}
					>
						{expanded ? 'Hide details' : 'Show details'}
					</DropdownMenu.Item>
					{#if showChallenge}
						<DropdownMenu.Item
							icon={ExternalLink}
							shortcut={shortcuts ? 'o' : undefined}
							onSelect={() => goto(`/challenges/${flag.challenge.id}`)}
						>
							Open {flag.challenge.name}
						</DropdownMenu.Item>
					{/if}
					{#if flag.status === 'dismissed' && actions.can(flag, 'submit')}
						<DropdownMenu.Separator />
						<DropdownMenu.Item icon={Send} onSelect={() => void actions.submit(flag)}>
							Submit anyway
						</DropdownMenu.Item>
					{:else if flag.status === 'dismissed' && actions.can(flag, 'correct')}
						<DropdownMenu.Separator />
						<DropdownMenu.Item icon={Check} onSelect={() => void actions.verdict(flag, 'correct')}>
							Mark correct
						</DropdownMenu.Item>
						<DropdownMenu.Item icon={X} onSelect={() => void actions.verdict(flag, 'incorrect')}>
							Mark incorrect
						</DropdownMenu.Item>
					{/if}
					{#if actions.can(flag, 'dismiss')}
						<DropdownMenu.Separator />
						<DropdownMenu.Item icon={Ban} onSelect={() => actions.askDismiss(flag)}>
							Dismiss…
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</span>
	</ListRow>

	{#if expanded}
		<div
			class={cn(
				'flex flex-col gap-3 pr-4 pb-4 pl-4',
				compact ? 'sm:pl-[120px]' : onToggleSelect ? 'sm:pl-[160px]' : 'sm:pl-[132px]'
			)}
		>
			<div
				class="flex items-start gap-2 rounded-md border border-border bg-bg-muted py-1.5 pr-1.5 pl-2.5"
			>
				<code
					class="min-w-0 flex-1 font-mono text-[12.5px] leading-6 break-all whitespace-pre-wrap text-fg select-text"
				>
					{flag.value}
				</code>
				<CopyButton value={flag.value} label="Copy flag" toastMessage="Flag copied" />
			</div>

			{#if flag.note}
				<div class="flex flex-col gap-1">
					<p class="text-2xs font-medium text-faint">
						Note from {proposerName(flag, me) === 'You' ? 'you' : proposerName(flag, me)}
					</p>
					<Markdown content={flag.note} class="text-sm" />
				</div>
			{/if}

			<dl class="grid grid-cols-[88px_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
				<dt class="text-faint">Proposed</dt>
				<dd class="min-w-0 text-muted">
					by <span class="text-fg">{proposerName(flag, me)}</span>
					{#if agent}
						<span class="text-faint">
							({[agent.harness, `agent of ${agent.owner.display_name}`].filter(Boolean).join(', ')})
						</span>
					{/if}
					· <RelativeTime date={flag.created_at} format="long" />
				</dd>
				<dt class="text-faint">Challenge</dt>
				<dd class="min-w-0 truncate text-muted">
					<a href="/challenges/{flag.challenge.id}" class="text-fg hover:underline">
						{flag.challenge.name}
					</a>
					<span class="text-faint">· {flag.challenge.category} · {flag.competition.name}</span>
				</dd>
				{#if flag.submitted_at}
					<dt class="text-faint">
						{flag.checked_by === 'manual' ? 'Marked' : 'Submitted'}
					</dt>
					<dd class="min-w-0 text-muted">
						{#if flag.submitted_by}
							by <span class="text-fg">
								{flag.submitted_by.id === me ? 'you' : flag.submitted_by.display_name}
							</span>
						{/if}
						· <RelativeTime date={flag.submitted_at} format="long" />
						{#if flag.checked_by}
							<span class="text-faint">
								· {flag.checked_by === 'provider' ? 'checked by the CTF' : 'verdict set by hand'}
							</span>
						{/if}
					</dd>
				{/if}
				{#if flag.dismissed_at}
					<dt class="text-faint">Dismissed</dt>
					<dd class="min-w-0 text-muted">
						by <span class="text-fg">
							{flag.dismissed_by
								? flag.dismissed_by.id === me
									? 'you'
									: flag.dismissed_by.display_name
								: 'Centrum'}
						</span>
						· <RelativeTime date={flag.dismissed_at} format="long" />
					</dd>
				{/if}
				{#if flag.result_message}
					<dt class="text-faint">Result</dt>
					<dd class="min-w-0 break-words text-fg">{flag.result_message}</dd>
				{/if}
			</dl>
		</div>
	{/if}
</div>

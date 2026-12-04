<script lang="ts">
	import { BadgeCheck, CircleDashed, Clock, Minus } from '@lucide/svelte';
	import type { ChallengeStatus, OfficialSolveStatus } from '$lib/types/domain';
	import { cn, type DateInput } from '$lib/utils';
	import RelativeTime from '../ui/RelativeTime.svelte';

	interface Props {
		official: OfficialSolveStatus;
		/** Internal status, to flag "solved internally, awaiting confirmation". */
		status?: ChallengeStatus;
		/** When the provider confirmed the solve. */
		solvedAt?: DateInput;
		size?: 'sm' | 'md';
		class?: string;
	}

	let { official, status, solvedAt, size = 'sm', class: className }: Props = $props();

	const state = $derived(
		official === 'solved'
			? 'official'
			: official === 'unsolved' && status === 'solved'
				? 'pending'
				: official
	);
</script>

<span
	class={cn(
		'inline-flex max-w-full shrink-0 items-center gap-1 rounded-full font-medium whitespace-nowrap',
		size === 'sm' ? 'h-5 px-1.5 text-2xs' : 'h-6 px-2 text-xs',
		state === 'official' && 'bg-status-official/12 text-status-official',
		state === 'pending' && 'bg-status-in-progress/14 text-fg',
		(state === 'unsolved' || state === 'unknown') && 'bg-surface-active text-muted',
		className
	)}
>
	{#if state === 'official'}
		<BadgeCheck class="size-3.5" />
		Officially solved
		{#if solvedAt}
			<span class="font-normal opacity-75">·</span>
			<RelativeTime date={solvedAt} class="font-normal opacity-75" />
		{/if}
	{:else if state === 'pending'}
		<Clock class="size-3.5 text-status-in-progress" />
		Awaiting official confirmation
	{:else if state === 'unsolved'}
		<CircleDashed class="size-3.5" />
		Not solved on provider
	{:else}
		<Minus class="size-3.5" />
		No provider result
	{/if}
</span>

<script lang="ts" module>
	export interface StackPerson {
		name: string;
		kind?: 'human' | 'agent';
		src?: string | null;
		id?: string;
	}
</script>

<script lang="ts">
	import { cn } from '$lib/utils';
	import Avatar, { AVATAR_PX, type AvatarSize } from './Avatar.svelte';
	import Tooltip from './Tooltip.svelte';

	interface Props {
		people: StackPerson[];
		/** Avatars shown before "+N". */
		max?: number;
		size?: Extract<AvatarSize, 'xs' | 'sm' | 'md'>;
		/** Ring colour separating avatars; match the background they sit on. */
		ringClass?: string;
		/** Tooltip listing everyone. Default true. */
		tooltip?: boolean;
		class?: string;
	}

	let {
		people,
		max = 3,
		size = 'sm',
		ringClass = 'ring-bg',
		tooltip = true,
		class: className
	}: Props = $props();

	const shown = $derived(people.slice(0, max));
	const overflow = $derived(Math.max(0, people.length - max));
	const px = $derived(AVATAR_PX[size]);
	const summary = $derived(people.map((p) => p.name).join(', '));
</script>

{#snippet stack(props: Record<string, unknown>)}
	<span
		{...props}
		class={cn('inline-flex shrink-0 items-center', className)}
		aria-label={summary}
		role="group"
	>
		{#each shown as person, i (person.id ?? `${person.name}-${i}`)}
			<span
				class={cn(
					'relative inline-flex rounded-full ring-2',
					ringClass,
					i > 0 && '-ml-1',
					person.kind === 'agent' && 'rounded-[28%]'
				)}
				style:z-index={shown.length - i}
			>
				<Avatar
					name={person.name}
					kind={person.kind}
					src={person.src}
					colorKey={person.id}
					{size}
				/>
			</span>
		{/each}
		{#if overflow > 0}
			<span
				class={cn(
					'relative -ml-1 grid place-items-center rounded-full bg-surface-active tabular font-medium text-muted ring-2',
					ringClass
				)}
				style="width: {px}px; height: {px}px; font-size: {px <= 16 ? 8 : 10}px"
			>
				+{overflow}
			</span>
		{/if}
	</span>
{/snippet}

{#if tooltip && people.length > 0}
	<Tooltip>
		{#snippet trigger({ props })}
			{@render stack(props)}
		{/snippet}
		{#snippet body()}
			<div class="flex flex-col gap-1 py-0.5">
				{#each people as person, i (person.id ?? `${person.name}-${i}`)}
					<span class="flex items-center gap-1.5">
						<Avatar
							name={person.name}
							kind={person.kind}
							src={person.src}
							colorKey={person.id}
							size="xs"
						/>
						<span>{person.name}</span>
					</span>
				{/each}
			</div>
		{/snippet}
	</Tooltip>
{:else}
	{@render stack({})}
{/if}
